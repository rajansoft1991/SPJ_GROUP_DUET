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
	"spjerp/internal/authz"
	"spjerp/internal/config"
	"spjerp/internal/opscope"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF48BranchReadiness is the F48 proof: setup without a head office, empty mapping,
// explicit All stored as today's types, G5 share for Retail and Wholesale of one business,
// separate branches for Palamu Fertilizer and Palamu Cement, and head office conversion.
func TestF48BranchReadiness(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f48_ready_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F48 readiness"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Cleanup(func() {
		opscope.SetEnforce(false)
		authz.OperationalScope = func() string { return "off" }
	})
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g, cat, sub := uuid.New(), uuid.New(), uuid.New()
	fertW, fertR, cement := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F48G', 'Synthetic F48')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES
		($1, $4, 'FERT_WHOLESALE', 'Fertilizer Wholesale'),
		($2, $4, 'FERT_RETAIL', 'Fertilizer Retail'),
		($3, $4, 'CEMENT_WHOLESALE', 'Cement Wholesale')`, fertW, fertR, cement, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'reports', 'finance')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "F48C", "Synthetic Palamu", fertW)
	exec(`INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2), ($1, $3)`, co, fertR, cement)
	exec(`UPDATE companies SET tax_id = '20AAAAA0000A1Z5' WHERE id = $1`, co)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'inventory')`, co)

	hash, err := auth.HashPassword("Synthetic-F48-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'f48.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'BR_EDIT', 'Branch editor')`, role, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'admin.branch' AND a.code = ANY($2)`, role, []string{"VIEW", "READ", "CREATE", "EDIT"})
	editor := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'f48.editor@example.invalid', 'Synthetic editor', $2)`, editor, hash)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), editor, role, co)

	serve := func(enforce bool) *httptest.Server {
		t.Helper()
		opscope.SetEnforce(enforce)
		if enforce {
			authz.OperationalScope = func() string { return "enforce" }
		} else {
			authz.OperationalScope = func() string { return "off" }
		}
		t.Setenv("DATABASE_URL", dbURL)
		t.Setenv("JWT_SECRET", "f48-readiness-secret-0123456789abcdef")
		t.Setenv("APP_ENV", "development")
		t.Setenv("BACKUP_DIR", t.TempDir())
		if enforce {
			t.Setenv("OPERATIONAL_SCOPE", "enforce")
		} else {
			t.Setenv("OPERATIONAL_SCOPE", "off")
		}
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
		return ts
	}
	login := func(ts *httptest.Server, email string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-F48-Pass-1"}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, b)
		}
		return cl
	}
	idOf := func(b []byte) string {
		var x struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &x)
		return x.ID
	}

	ts := serve(false)
	admin := login(ts, "f48.super@example.invalid")
	base := "/c/" + co.String() + "/admin"
	addr := map[string]string{"line1": "Station Road", "city": "Palamu", "state": "Jharkhand", "postalCode": "822101"}

	st, b := call(t, admin, ts.URL, "POST", base+"/branches", map[string]any{
		"code": "PLMF", "name": "Palamu Fertilizer", "kind": "branch", "address": addr, "typeIds": []string{fertW.String(), fertR.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("Palamu Fertilizer: %d %s", st, b)
	}
	fertBr := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/branches", map[string]any{
		"code": "PLMC", "name": "Palamu Cement", "kind": "branch", "address": addr, "typeIds": []string{cement.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("Palamu Cement: %d %s", st, b)
	}
	cemBr := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/branches", map[string]any{
		"code": "UNMP", "name": "Unmapped Palamu", "kind": "branch", "address": addr, "typeIds": []string{},
	}, nil)
	if st != 201 {
		t.Fatalf("unmapped: %d %s", st, b)
	}
	unm := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/branches", map[string]any{
		"code": "ALLB", "name": "All types now", "kind": "branch", "address": addr, "allTypes": true,
	}, nil)
	if st != 201 {
		t.Fatalf("explicit All: %d %s", st, b)
	}
	allBr := idOf(b)
	var mapped int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM branch_business_types WHERE branch_id = $1`, allBr).Scan(&mapped); err != nil || mapped != 3 {
		t.Fatalf("All stored %d types, want 3 (%v)", mapped, err)
	}

	later := uuid.New()
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'LATER_GOODS', 'Later goods')`, later, sub)
	exec(`INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2)`, co, later)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM branch_business_types WHERE branch_id = $1`, allBr).Scan(&mapped); err != nil || mapped != 3 {
		t.Fatalf("later type was included: %d %v", mapped, err)
	}

	ed := login(ts, "f48.editor@example.invalid")
	st, b = call(t, ed, ts.URL, "PUT", base+"/branches/"+unm, map[string]any{
		"name": "Unmapped Palamu", "kind": "branch", "address": addr, "allTypes": true,
	}, nil)
	if st != 422 {
		t.Fatalf("branch editor All: %d %s, want 422", st, b)
	}

	st, b = call(t, admin, ts.URL, "PUT", base+"/branches/"+fertBr+"/classification", map[string]any{"kind": "head_office"}, nil)
	if st != 204 && st != 200 {
		t.Fatalf("make head office: %d %s", st, b)
	}
	var kind string
	if err := pool.QueryRow(ctx, `SELECT kind FROM branches WHERE id = $1`, fertBr).Scan(&kind); err != nil || kind != "head_office" {
		t.Fatalf("head office conversion: %s %v", kind, err)
	}

	st, b = call(t, admin, ts.URL, "POST", "/c/"+co.String()+"/inventory/items", map[string]any{"code": "F48ITEM", "name": "Synthetic item", "kind": "goods",
		"hsn": "7306", "unit": "NOS", "salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0"}, nil)
	if st != 201 {
		t.Fatalf("item: %d %s", st, b)
	}
	item := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", "/c/"+co.String()+"/sales/customers", map[string]any{"code": "F48CUST", "name": "Synthetic customer", "stateCode": "20",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Palamu", "postalCode": "822101"}, "creditDays": 30}, nil)
	if st != 201 {
		t.Fatalf("customer: %d %s", st, b)
	}
	cust := idOf(b)
	today := time.Now().Format("2006-01-02")
	invoice := func(cl *http.Client, url, br, typ string) (int, []byte) {
		t.Helper()
		body := map[string]any{"branchId": br, "customerId": cust, "invoiceDate": today, "dueDate": today,
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic line", "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}}}
		if typ != "" {
			body["businessTypeId"] = typ
		}
		return call(t, cl, url, "POST", "/c/"+co.String()+"/sales/invoices", body, nil)
	}

	ts.Close()
	ts = serve(true)
	admin = login(ts, "f48.super@example.invalid")
	if st, b := invoice(admin, ts.URL, unm, ""); st != 422 || !strings.Contains(string(b), "branch_not_ready") {
		t.Fatalf("unmapped enforce: %d %s", st, b)
	}
	if st, b := invoice(admin, ts.URL, unm, fertW.String()); st != 422 || !strings.Contains(string(b), "branch_not_ready") {
		t.Fatalf("unmapped typed enforce: %d %s", st, b)
	}
	if st, b := invoice(admin, ts.URL, fertBr, fertR.String()); st != 201 {
		t.Fatalf("Retail on shared Fertilizer branch: %d %s", st, b)
	}
	if st, b := invoice(admin, ts.URL, fertBr, cement.String()); st != 422 {
		t.Fatalf("Cement on Fertilizer branch: %d %s, want 422", st, b)
	}
	if st, b := invoice(admin, ts.URL, cemBr, cement.String()); st != 201 {
		t.Fatalf("Cement on Cement branch: %d %s", st, b)
	}
	if st, b := invoice(admin, ts.URL, allBr, later.String()); st != 422 {
		t.Fatalf("later type on All branch: %d %s, want 422", st, b)
	}
	if st, b := invoice(admin, ts.URL, fertBr, ""); st != 422 {
		t.Fatalf("implicit primary on multi-type branch: %d %s, want 422", st, b)
	}
}
