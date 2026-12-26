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

// E-way bills use the GSTIN saved on the invoice or transfer. A historical e-invoice with no
// saved issuing GSTIN is not filled from the current branch. Sandbox generation is the check.
func TestEDocumentSavedGSTIN(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "edoc_gstin_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "edoc gstin"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'EDOC', 'Synthetic edoc')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GOODS_TRADER', 'Goods trader')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, cat)
	insertCompany(t, pool, co, g, "EDOC", "Synthetic edoc Co", typ)
	saved := testGSTIN("20", 1)
	later := testGSTIN("20", 2)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, saved)
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, co)

	hash, err := auth.HashPassword("Synthetic-Edoc-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'edoc.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "edoc-gstin-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "edoc.super@example.invalid", "password": "Synthetic-Edoc-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	must := func(want int, method, path string, body any) []byte {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, path, body, nil)
		if st != want {
			t.Fatalf("%s %s: %d %s", method, path, st, b)
		}
		return b
	}
	field := func(b []byte, key string) string {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		v, _ := m[key].(string)
		return v
	}
	base := "/c/" + co.String()
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	must(http.StatusNoContent, "PUT", base+"/admin/company/einvoice", map[string]any{"enabled": true, "appliesFrom": "2017-07-01", "mode": "sandbox"})
	must(http.StatusNoContent, "PUT", base+"/admin/company/ewaybill", map[string]any{"enabled": true, "threshold": "1", "mode": "sandbox"})
	addr := map[string]string{"line1": "Station Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}
	branch := field(must(http.StatusCreated, "POST", base+"/admin/branches", map[string]any{
		"code": "RANC", "name": "Ranchi", "kind": "branch", "address": addr, "gstin": saved, "typeIds": []string{typ.String()},
	}), "id")
	toAddr := map[string]string{"line1": "Station Road", "city": "Patna", "state": "Bihar", "postalCode": "800001"}
	toGSTIN := testGSTIN("10", 3)
	toBranch := field(must(http.StatusCreated, "POST", base+"/admin/branches", map[string]any{
		"code": "PATN", "name": "Patna", "kind": "branch", "address": toAddr, "gstin": toGSTIN, "typeIds": []string{typ.String()},
	}), "id")
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "EDOCITEM", "name": "Synthetic freezer", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "30000", "purchasePrice": "20000", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "EDOCSUP", "name": "Synthetic supplier", "stateCode": "20",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "EDOCCUS", "name": "Synthetic buyer", "stateCode": "27", "gstin": testGSTIN("27", 4),
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 30,
	}), "id")
	approve := func(path string) {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal(must(http.StatusOK, "GET", path, nil), &doc); err != nil {
			t.Fatal(err)
		}
		must(http.StatusOK, "POST", path+"/approve", map[string]any{"version": doc["version"]})
	}
	bill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch, "supplierId": sup, "supplierInvoiceNo": "EDOCSI1", "supplierInvoiceDate": today,
		"billDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "10", "rate": "20000", "gstRate": "0", "description": "Synthetic freezer"}},
	}), "id")
	approve(base + "/purchase/bills/" + bill)
	inv := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": cust, "invoiceDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic freezer", "hsn": "8418", "unit": "NOS", "quantity": "2", "rate": "30000", "gstRate": "18"}},
	}), "id")
	approve(base + "/sales/invoices/" + inv)
	var invoiceGSTIN string
	if err := pool.QueryRow(ctx, `SELECT gstin FROM sales_invoices WHERE id = $1`, inv).Scan(&invoiceGSTIN); err != nil || invoiceGSTIN != saved {
		t.Fatalf("saved invoice GSTIN %q %v", invoiceGSTIN, err)
	}
	run(`UPDATE branches SET gstin = $2 WHERE id = $1`, branch, later)
	ewb := map[string]any{"transMode": "1", "distanceKm": 400, "vehicleNo": "JH01AB1234", "vehicleType": "R"}
	must(http.StatusOK, "POST", base+"/sales/ewaybills/invoice/"+inv+"/generate", ewb)
	var fromGSTIN string
	if err := pool.QueryRow(ctx, `SELECT payload->>'fromGstin' FROM ewaybills WHERE doc_id = $1 AND status = 'generated'`, inv).Scan(&fromGSTIN); err != nil || fromGSTIN != saved {
		t.Fatalf("invoice e-way used %q, want saved %s (%v)", fromGSTIN, saved, err)
	}
	must(http.StatusOK, "POST", base+"/sales/einvoices/invoice/"+inv+"/generate", nil)
	var seller string
	if err := pool.QueryRow(ctx, `SELECT payload->'SellerDtls'->>'Gstin' FROM einvoices WHERE doc_id = $1 AND status = 'generated'`, inv).Scan(&seller); err != nil || seller != saved {
		t.Fatalf("e-invoice used %q, want saved %s (%v)", seller, saved, err)
	}
	issuedIRN := ""
	if err := pool.QueryRow(ctx, `SELECT irn FROM einvoices WHERE doc_id = $1`, inv).Scan(&issuedIRN); err != nil || len(issuedIRN) != 64 {
		t.Fatalf("issued IRN %q %v", issuedIRN, err)
	}

	blank := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": cust, "invoiceDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic freezer", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "30000", "gstRate": "18"}},
	}), "id")
	approve(base + "/sales/invoices/" + blank)
	run(`SET session_replication_role = replica`)
	run(`UPDATE sales_invoices SET gstin = '' WHERE id = $1`, blank)
	run(`SET session_replication_role = origin`)
	st, b := call(t, cl, ts.URL, "POST", base+"/sales/einvoices/invoice/"+blank+"/generate", nil, nil)
	if st < 400 {
		t.Fatalf("historical e-invoice with no saved GSTIN was generated: %d %s", st, b)
	}
	if !strings.Contains(string(b), "evidence") && !strings.Contains(string(b), "saved") {
		t.Fatalf("missing GSTIN refusal: %d %s", st, b)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM einvoices WHERE doc_id = $1 AND status = 'generated'`, blank).Scan(&n); err != nil || n != 0 {
		t.Fatalf("blank GSTIN wrote an e-invoice: %d %v", n, err)
	}
	var still string
	if err := pool.QueryRow(ctx, `SELECT irn FROM einvoices WHERE doc_id = $1`, inv).Scan(&still); err != nil || still != issuedIRN {
		t.Fatalf("issued e-invoice changed: %q %v", still, err)
	}

	tr := field(must(http.StatusCreated, "POST", base+"/inventory/transfers", map[string]any{
		"branchId": branch, "toBranchId": toBranch, "date": today,
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "20000"}},
	}), "id")
	approve(base + "/inventory/transfers/" + tr)
	var fromSaved, toSaved string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(from_gstin,''), COALESCE(to_gstin,'') FROM stock_docs WHERE id = $1`, tr).Scan(&fromSaved, &toSaved); err != nil {
		t.Fatal(err)
	}
	run(`UPDATE branches SET gstin = $2 WHERE id = $1`, branch, saved)
	run(`UPDATE branches SET gstin = $2 WHERE id = $1`, toBranch, testGSTIN("10", 8))
	if fromSaved == "" || toSaved == "" {
		t.Fatalf("transfer saved GSTINs %q %q", fromSaved, toSaved)
	}
	must(http.StatusOK, "POST", base+"/sales/ewaybills/transfer/"+tr+"/generate", ewb)
	var payloadFrom, payloadTo string
	if err := pool.QueryRow(ctx, `SELECT payload->>'fromGstin', payload->>'toGstin' FROM ewaybills WHERE doc_id = $1 AND status = 'generated'`, tr).Scan(&payloadFrom, &payloadTo); err != nil {
		t.Fatal(err)
	}
	if payloadFrom != fromSaved || payloadTo != toSaved {
		t.Fatalf("transfer e-way %s -> %s, want saved %s -> %s", payloadFrom, payloadTo, fromSaved, toSaved)
	}

	blankTo := field(must(http.StatusCreated, "POST", base+"/inventory/transfers", map[string]any{
		"branchId": branch, "toBranchId": toBranch, "date": today,
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "20000"}},
	}), "id")
	approve(base + "/inventory/transfers/" + blankTo)
	run(`SET session_replication_role = replica`)
	run(`UPDATE stock_docs SET to_gstin = '' WHERE id = $1`, blankTo)
	run(`SET session_replication_role = origin`)
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/ewaybills/transfer/"+blankTo+"/generate", ewb, nil)
	if st < 400 {
		t.Fatalf("interstate transfer with no saved destination GSTIN was generated: %d %s", st, b)
	}
	if !strings.Contains(string(b), "saved destination GSTIN") {
		t.Fatalf("missing destination GSTIN refusal: %d %s", st, b)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM ewaybills WHERE doc_id = $1 AND status = 'generated'`, blankTo).Scan(&n); err != nil || n != 0 {
		t.Fatalf("blank destination GSTIN wrote an e-way bill: %d %v", n, err)
	}

	plain := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "EDOCUNR", "name": "Synthetic unregistered", "stateCode": "20",
		"address": map[string]string{"line1": "2 Synthetic Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30,
	}), "id")
	plainInv := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": plain, "invoiceDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic freezer", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "30000", "gstRate": "18"}},
	}), "id")
	approve(base + "/sales/invoices/" + plainInv)
	must(http.StatusOK, "POST", base+"/sales/ewaybills/invoice/"+plainInv+"/generate", ewb)
	var plainTo string
	if err := pool.QueryRow(ctx, `SELECT payload->>'toGstin' FROM ewaybills WHERE doc_id = $1 AND status = 'generated'`, plainInv).Scan(&plainTo); err != nil || plainTo != "URP" {
		t.Fatalf("unregistered invoice e-way to GSTIN %q %v", plainTo, err)
	}
}
