package main

import (
	"context"
	"encoding/json"
	"fmt"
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

// TestBranchGSTINTax checks that a branch registered in another state charges CGST and SGST
// to a customer in that state, and that a draft quotation blocks year-end close.
func TestBranchGSTINTax(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "branch_gstin_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "branch GSTIN tax"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'BGTG', 'Branch GSTIN group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'finance')`, cat)
	insertCompany(t, pool, co, g, "BGTC", "Branch GSTIN company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 21))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'finance')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'KABR', 'Karnataka branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'KABR', 'Karnataka branch', 'branch', '{}'::jsonb, $4)`,
		br, co, loc, testGSTIN("29", 22))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-GSTIN-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.gstin@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "branch-gstin-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.gstin@example.invalid", "password": "Synthetic-GSTIN-Pass-1"}, nil); st != 200 {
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
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "BGTITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	ka := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "BGKA", "name": "Synthetic Karnataka customer", "stateCode": "29",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Bengaluru", "postalCode": "560001"}, "creditDays": 0,
	}), "id")
	mh := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "BGMH", "name": "Synthetic Maharashtra customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	day := "2026-06-15"
	invoice := func(customer string) map[string]any {
		t.Helper()
		id := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
			"branchId": br.String(), "customerId": customer, "invoiceDate": day, "dueDate": day,
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
		}), "id")
		var got map[string]any
		if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+id, nil), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	intra := invoice(ka)
	if fmt.Sprint(intra["igst"]) != "0" && fmt.Sprint(intra["igst"]) != "0.00" {
		t.Fatalf("Karnataka customer at Karnataka branch charged IGST: %v", intra["igst"])
	}
	if fmt.Sprint(intra["cgst"]) == "0" || fmt.Sprint(intra["cgst"]) == "0.00" || fmt.Sprint(intra["cgst"]) == "" {
		t.Fatalf("Karnataka customer at Karnataka branch missed CGST: %v", intra)
	}
	inter := invoice(mh)
	if fmt.Sprint(inter["igst"]) == "0" || fmt.Sprint(inter["igst"]) == "0.00" || fmt.Sprint(inter["igst"]) == "" {
		t.Fatalf("Maharashtra customer at Karnataka branch missed IGST: %v", inter)
	}

	must(http.StatusCreated, "POST", base+"/sales/quotations", map[string]any{
		"branchId": br.String(), "partyId": ka, "orderDate": "2022-06-15", "untilDate": "2022-06-30",
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
	})
	st, b := call(t, cl, ts.URL, "GET", base+"/finance/closing", nil, nil)
	if st != 200 || !strings.Contains(string(b), "Quotations") {
		t.Fatalf("draft quotation not listed before close: %d %s", st, b)
	}
}
