package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestManufacturingCostHidden: without inventory.cost, BOM rates and production costs are blank.
// A save without that right keeps the stored overhead. The cost right still sees the amounts.
func TestManufacturingCostHidden(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "mfg_cost_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "manufacturing cost"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'MFGC', 'Synthetic cost')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'FERT_WHOLESALE', 'Fertilizer Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory', 'manufacturing', 'finance')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "MFGC", "Synthetic cost Co", typ)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory', 'manufacturing', 'finance')`, co)

	hash, err := auth.HashPassword("Synthetic-Cost-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'mfg.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	role, clerk := uuid.New(), uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'MFG_NO_COST', 'Manufacturing without cost')`, role, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		WHERE (r.code IN ('manufacturing.bom', 'manufacturing.production_order') AND a.code IN ('VIEW', 'READ', 'CREATE', 'EDIT'))
		   OR (r.code = 'inventory.item' AND a.code IN ('VIEW', 'READ'))`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'mfg.clerk@example.invalid', 'Synthetic clerk', $2)`, clerk, hash)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id, valid_from) VALUES ($1, $2, $3, $4, '2000-01-01')`, uuid.New(), clerk, role, co)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "mfg-cost-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	t.Cleanup(ts.Close)

	login := func(email string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-Cost-Pass-1"}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, b)
		}
		return cl
	}
	admin, noCost := login("mfg.super@example.invalid"), login("mfg.clerk@example.invalid")
	idOf := func(b []byte) string {
		var x struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &x)
		return x.ID
	}
	base := "/c/" + co.String()
	addr := map[string]string{"line1": "Station Road", "city": "Palamu", "state": "Jharkhand", "postalCode": "822101"}
	st, b := call(t, admin, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "MAIN", "name": "Main", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("branch: %d %s", st, b)
	}
	branch := idOf(b)
	mkItem := func(code, price string) string {
		st, b := call(t, admin, ts.URL, "POST", base+"/inventory/items", map[string]any{
			"code": code, "name": code, "kind": "goods", "hsn": "7306", "unit": "NOS",
			"salePrice": "100", "purchasePrice": price, "gstRate": "18", "reorderLevel": "0",
		}, nil)
		if st != 201 {
			t.Fatalf("item %s: %d %s", code, st, b)
		}
		return idOf(b)
	}
	fg, rm := mkItem("FGCOST", "0"), mkItem("RMCOST", "40")
	st, b = call(t, admin, ts.URL, "POST", base+"/manufacturing/boms", map[string]any{
		"code": "BOMCOST", "name": "Cost BOM", "itemId": fg, "outputQty": "1", "overhead": "25",
		"lines": []map[string]string{{"itemId": rm, "qty": "2"}},
	}, nil)
	if st != 201 {
		t.Fatalf("bom: %d %s", st, b)
	}
	bom := idOf(b)
	today := time.Now().Format("2006-01-02")
	st, b = call(t, admin, ts.URL, "POST", base+"/manufacturing/production", map[string]any{
		"branchId": branch, "bomId": bom, "qty": "1", "date": today,
	}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != 201 {
		t.Fatalf("order: %d %s", st, b)
	}
	order := idOf(b)

	mustHide := func(label, path string) {
		t.Helper()
		st, body := call(t, noCost, ts.URL, "GET", path, nil, nil)
		if st != 200 {
			t.Fatalf("%s: %d %s", label, st, body)
		}
		s := string(body)
		if strings.Contains(s, `"rate":"40`) || strings.Contains(s, `"overhead":"25`) {
			t.Fatalf("%s still shows cost: %s", label, body)
		}
		if strings.Contains(s, `"materialCost":"`) && !strings.Contains(s, `"materialCost":""`) {
			t.Fatalf("%s still shows material cost: %s", label, body)
		}
	}
	mustHide("bom list", base+"/manufacturing/boms")
	mustHide("bom detail", base+"/manufacturing/boms/"+bom)
	mustHide("order detail", base+"/manufacturing/production/"+order)

	st, b = call(t, admin, ts.URL, "GET", base+"/manufacturing/boms/"+bom, nil, nil)
	if st != 200 || !strings.Contains(string(b), `"overhead":"25`) {
		t.Fatalf("admin bom: %d %s", st, b)
	}

	st, b = call(t, noCost, ts.URL, "PUT", base+"/manufacturing/boms/"+bom, map[string]any{
		"code": "BOMCOST", "name": "Cost BOM renamed", "itemId": fg, "outputQty": "1", "overhead": "999",
		"lines": []map[string]string{{"itemId": rm, "qty": "2"}},
	}, nil)
	if st != 200 {
		t.Fatalf("clerk bom edit: %d %s", st, b)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT overhead::text FROM boms WHERE id = $1`, bom).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "25.00" && stored != "25" {
		t.Fatalf("overhead after edit without cost right: %s, want 25", stored)
	}
}
