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

// TestApproveRefusesInactiveParty checks that a draft saved for an active customer cannot be
// approved after that customer is marked inactive.
func TestApproveRefusesInactiveParty(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "approve_party_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "approve inactive party"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'APTG', 'Approve party group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, cat)
	insertCompany(t, pool, co, g, "APTC", "Approve party company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 31))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'APBR', 'Approve branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'APBR', 'Approve branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Party-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.party@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "approve-party-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.party@example.invalid", "password": "Synthetic-Party-Pass-1"}, nil); st != 200 {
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
		"code": "APTITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	custBody := map[string]any{
		"code": "APCU", "name": "Synthetic customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", custBody), "id")
	day := "2026-06-15"
	inv := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
		"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
	}), "id")
	quo := field(must(http.StatusCreated, "POST", base+"/sales/quotations", map[string]any{
		"branchId": br.String(), "partyId": cust, "orderDate": day, "untilDate": "2026-06-30",
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
	}), "id")
	supBody := map[string]any{
		"code": "APSU", "name": "Synthetic supplier", "stateCode": "27",
		"address": map[string]string{"line1": "2 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", supBody), "id")
	bankID := uuid.New()
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1110', 'Cash', 'cash_bank', 'asset')`, bankID, co)
	bank := bankID.String()
	rcpt := field(must(http.StatusCreated, "POST", base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": br.String(), "partyId": cust, "accountId": bank,
		"date": day, "amount": "10", "mode": "cash",
	}), "id")
	bill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": br.String(), "supplierId": sup, "supplierInvoiceNo": "APSI1", "supplierInvoiceDate": day,
		"billDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "60", "gstRate": "0"}},
	}), "id")

	custBody["isActive"] = false
	must(http.StatusNoContent, "PUT", base+"/sales/customers/"+cust, custBody)
	supBody["isActive"] = false
	must(http.StatusNoContent, "PUT", base+"/purchase/suppliers/"+sup, supBody)

	var invDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &invDoc); err != nil {
		t.Fatal(err)
	}
	st, b := call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": invDoc["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "party_inactive") {
		t.Fatalf("invoice approve: %d %s", st, b)
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &invDoc); err != nil {
		t.Fatal(err)
	}
	if invDoc["status"] != "draft" {
		t.Fatalf("invoice left draft: %v", invDoc["status"])
	}

	var quoDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/quotations/"+quo, nil), &quoDoc); err != nil {
		t.Fatal(err)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/quotations/"+quo+"/approve", map[string]any{"version": quoDoc["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "party_inactive") {
		t.Fatalf("quotation approve: %d %s", st, b)
	}

	var billDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/bills/"+bill, nil), &billDoc); err != nil {
		t.Fatal(err)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/bills/"+bill+"/approve", map[string]any{"version": billDoc["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "party_inactive") {
		t.Fatalf("bill approve: %d %s", st, b)
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/bills/"+bill, nil), &billDoc); err != nil {
		t.Fatal(err)
	}
	if billDoc["status"] != "draft" {
		t.Fatalf("bill left draft: %v", billDoc["status"])
	}

	var rcptDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/finance/payments/"+rcpt, nil), &rcptDoc); err != nil {
		t.Fatal(err)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/payments/"+rcpt+"/approve", map[string]any{"version": rcptDoc["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "party_inactive") {
		t.Fatalf("receipt approve: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": br.String(), "partyId": cust, "accountId": bank,
		"date": day, "amount": "10", "mode": "cash",
	}, nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "inactive") {
		t.Fatalf("receipt create: %d %s", st, b)
	}
}
