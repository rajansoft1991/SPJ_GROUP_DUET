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

// TestVATBeforeGSTAndGSTFromJuly2017 checks an intra-state invoice dated 30 June 2017
// charges VAT, and the same invoice dated 1 July 2017 charges CGST and SGST.
func TestVATBeforeGSTAndGSTFromJuly2017(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "vat_gst_api_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "VAT GST split"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'VATG', 'VAT group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, cat)
	insertCompany(t, pool, co, g, "VATC", "VAT company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'MH04', 'MH04')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'MH04', 'MH04', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		br, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)
	for _, y := range []struct {
		fy, start, end string
	}{{"1718", "2017-04-01", "2018-03-31"}} {
		run(`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date) VALUES ($1, $2, $3, $4, $5)`, uuid.New(), co, y.fy, y.start, y.end)
	}

	hash, err := auth.HashPassword("Synthetic-VAT-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.vat@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "vat-gst-test-secret-0123456789abcdef")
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
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.vat@example.invalid", "password": "Synthetic-VAT-Pass-1"}, nil); st != 200 {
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
		"code": "VATITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "VATSUP", "name": "Synthetic supplier", "stateCode": "27", "gstin": testGSTIN("27", 3),
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "VATCUST", "name": "Synthetic customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	bill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": br.String(), "supplierId": sup, "supplierInvoiceNo": "VATB1", "supplierInvoiceDate": "2017-06-01",
		"billDate": "2017-06-01", "dueDate": "2017-06-01",
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "10", "rate": "60", "gstRate": "18", "description": "Synthetic item"}},
	}), "id")
	must(http.StatusOK, "POST", base+"/purchase/bills/"+bill+"/approve", map[string]any{"version": 1})

	invoice := func(day string) map[string]any {
		t.Helper()
		id := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
			"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day,
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic item", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
		}), "id")
		must(http.StatusOK, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": 1, "overrideNegativeStock": true})
		var got map[string]any
		if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+id, nil), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	vat := invoice("2017-06-30")
	if fmt.Sprint(vat["cgst"]) != "18.00" && fmt.Sprint(vat["cgst"]) != "18" {
		t.Fatalf("VAT cgst: %v", vat["cgst"])
	}
	if fmt.Sprint(vat["sgst"]) != "0.00" && fmt.Sprint(vat["sgst"]) != "0" {
		t.Fatalf("VAT sgst: %v", vat["sgst"])
	}
	gst := invoice("2017-07-01")
	if fmt.Sprint(gst["cgst"]) != "9.00" && fmt.Sprint(gst["cgst"]) != "9" {
		t.Fatalf("GST cgst: %v", gst["cgst"])
	}
	if fmt.Sprint(gst["sgst"]) != "9.00" && fmt.Sprint(gst["sgst"]) != "9" {
		t.Fatalf("GST sgst: %v", gst["sgst"])
	}

	var vatKey string
	if err := pool.QueryRow(ctx, `
		SELECT a.system_key FROM journal_lines l
		JOIN journal_entries e ON e.id = l.entry_id
		JOIN accounts a ON a.id = l.account_id
		WHERE e.source_id = $1 AND a.system_key IN ('output_vat', 'output_cgst') AND l.credit > 0`, vat["id"]).Scan(&vatKey); err != nil {
		t.Fatal(err)
	}
	if vatKey != "output_vat" {
		t.Fatalf("VAT invoice posted to %s", vatKey)
	}

	loc2, br2 := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'BR04', 'BR04')`, loc2, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'BR04', 'BR04', 'branch', '{"line1":"2 Synthetic Road","city":"Patna","state":"Bihar","postalCode":"800001"}'::jsonb)`,
		br2, co, loc2)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br2, co, typ)

	pre := field(must(http.StatusCreated, "POST", base+"/inventory/transfers", map[string]any{
		"branchId": br.String(), "toBranchId": br2.String(), "date": "2017-06-30",
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "60"}},
	}), "id")
	must(http.StatusOK, "POST", base+"/inventory/transfers/"+pre+"/approve", map[string]any{"version": 1, "overrideNegativeStock": true})
	var supply string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(supply_type, '') FROM stock_docs WHERE id = $1`, pre).Scan(&supply); err != nil {
		t.Fatal(err)
	}
	if supply == "inter" {
		t.Fatal("a transfer before 1 July 2017 must not become a tax invoice")
	}

	st, body := call(t, cl, ts.URL, "POST", base+"/inventory/transfers", map[string]any{
		"branchId": br.String(), "toBranchId": br2.String(), "date": "2017-07-01",
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "60"}},
	}, nil)
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("GST interstate transfer without GSTIN: %d %s", st, body)
	}
}
