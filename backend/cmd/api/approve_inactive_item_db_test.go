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

// TestApproveRefusesInactiveStockItem checks that a stock adjustment or production
// order saved while its items were active cannot be approved or completed after an
// item is marked inactive.
func TestApproveRefusesInactiveStockItem(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "approve_item_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "approve inactive item"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'AITG', 'Approve item group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory', 'manufacturing', 'purchase')`, cat)
	insertCompany(t, pool, co, g, "AITC", "Approve item company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 71))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory', 'manufacturing', 'purchase')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'AIBR', 'Item branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'AIBR', 'Item branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Approve-Item-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.approveitem@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "approve-item-secret-0123456789abcdef")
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
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.approveitem@example.invalid", "password": "Synthetic-Approve-Item-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	must := func(want int, method, path string, body any) []byte {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, path, body, nil)
		if st != want {
			t.Fatalf("%s %s: %d %s", method, path, st, b)
		}
		return b
	}
	field := func(b []byte, key string) string {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		v, _ := m[key].(string)
		if v == "" {
			t.Fatalf("missing %s in %s", key, b)
		}
		return v
	}
	mkItem := func(code, name string) string {
		t.Helper()
		return field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
			"code": code, "name": name, "kind": "goods", "hsn": "8418", "unit": "NOS",
			"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
		}), "id")
	}
	fg, rm := mkItem("AIFG", "Finished goods"), mkItem("AIRM", "Raw material")
	day := "2026-06-15"

	adj := field(must(http.StatusCreated, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": br.String(), "date": day, "reason": "opening",
		"lines": []map[string]any{{"itemId": fg, "quantity": "2", "rate": "60"}},
	}), "id")
	var adjDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/adjustments/"+adj, nil), &adjDoc); err != nil {
		t.Fatal(err)
	}
	run(`UPDATE items SET is_active = false WHERE id = $1`, fg)
	st, b := call(t, cl, ts.URL, "POST", base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": adjDoc["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "item_inactive") {
		t.Fatalf("adjustment approve: %d %s", st, b)
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/adjustments/"+adj, nil), &adjDoc); err != nil {
		t.Fatal(err)
	}
	if adjDoc["status"] != "draft" {
		t.Fatalf("adjustment left draft: %v", adjDoc["status"])
	}
	run(`UPDATE items SET is_active = true WHERE id = $1`, fg)

	openRM := field(must(http.StatusCreated, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": br.String(), "date": day, "reason": "opening",
		"lines": []map[string]any{{"itemId": rm, "quantity": "10", "rate": "60"}},
	}), "id")
	var openDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/adjustments/"+openRM, nil), &openDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/inventory/adjustments/"+openRM+"/approve", map[string]any{"version": openDoc["version"]})

	bom := field(must(http.StatusCreated, "POST", base+"/manufacturing/boms", map[string]any{
		"code": "AIBOM", "name": "Approve item BOM", "itemId": fg, "outputQty": "1", "overhead": "0",
		"lines": []map[string]string{{"itemId": rm, "qty": "2"}},
	}), "id")
	st, b = call(t, cl, ts.URL, "POST", base+"/manufacturing/production", map[string]any{
		"branchId": br.String(), "bomId": bom, "qty": "1", "date": day,
	}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != http.StatusCreated {
		t.Fatalf("production order: %d %s", st, b)
	}
	ord := field(b, "id")
	var prod map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/manufacturing/production/"+ord, nil), &prod); err != nil {
		t.Fatal(err)
	}
	order, _ := prod["order"].(map[string]any)
	run(`UPDATE items SET is_active = false WHERE id = $1`, rm)
	st, b = call(t, cl, ts.URL, "POST", base+"/manufacturing/production/"+ord+"/complete", map[string]any{"version": order["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "item_inactive") {
		t.Fatalf("production complete: %d %s", st, b)
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/manufacturing/production/"+ord, nil), &prod); err != nil {
		t.Fatal(err)
	}
	order, _ = prod["order"].(map[string]any)
	if order["status"] != "draft" {
		t.Fatalf("production order left draft: %v", order["status"])
	}
}
