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

// TestConvertAndBillReplay checks that a lost reply can retry convert or
// receipt-to-bill and get the document the first request already made.
func TestConvertAndBillReplay(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "convert_replay_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "convert replay"}); err != nil {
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
	count := func(q string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return n
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'CRPG', 'Convert replay group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "CRPC", "Convert replay company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 61))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'CRBR', 'Replay branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'CRBR', 'Replay branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Convert-Replay-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.replay@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "convert-replay-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.replay@example.invalid", "password": "Synthetic-Convert-Replay-1"}, nil); st != 200 {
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
		"code": "CRITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "CRCU", "name": "Synthetic customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "CRSU", "name": "Synthetic supplier", "stateCode": "27",
		"address": map[string]string{"line1": "2 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	day := "2026-06-15"
	line := []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}}
	billLine := []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "60", "gstRate": "0"}}

	quo := field(must(http.StatusCreated, "POST", base+"/sales/quotations", map[string]any{
		"branchId": br.String(), "partyId": cust, "orderDate": day, "untilDate": "2026-06-30", "lines": line,
	}), "id")
	var quoDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/quotations/"+quo, nil), &quoDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/sales/quotations/"+quo+"/approve", map[string]any{"version": quoDoc["version"]})
	first := field(must(http.StatusCreated, "POST", base+"/sales/quotations/"+quo+"/convert", map[string]any{}), "id")
	again := field(must(http.StatusOK, "POST", base+"/sales/quotations/"+quo+"/convert", map[string]any{}), "id")
	if again != first {
		t.Fatalf("quotation convert retry: %s want %s", again, first)
	}
	if count(`SELECT count(*) FROM orders WHERE source_id = '`+quo+`'`) != 1 {
		t.Fatal("quotation convert retry wrote a second sales order")
	}

	po := field(must(http.StatusCreated, "POST", base+"/purchase/orders", map[string]any{
		"branchId": br.String(), "partyId": sup, "orderDate": day, "untilDate": "2026-06-30", "lines": billLine,
	}), "id")
	var poDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/orders/"+po, nil), &poDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/purchase/orders/"+po+"/approve", map[string]any{"version": poDoc["version"]})
	billBody := map[string]any{"supplierInvoiceNo": "CRSI1", "supplierInvoiceDate": day}
	bill := field(must(http.StatusCreated, "POST", base+"/purchase/orders/"+po+"/convert", billBody), "id")
	if field(must(http.StatusOK, "POST", base+"/purchase/orders/"+po+"/convert", billBody), "id") != bill {
		t.Fatal("purchase order convert retry made a different bill")
	}
	if count(`SELECT count(*) FROM purchase_bills WHERE order_id = '`+po+`'`) != 1 {
		t.Fatal("purchase order convert retry wrote a second bill")
	}
	st, b := call(t, cl, ts.URL, "POST", base+"/purchase/orders/"+po+"/convert", map[string]any{"supplierInvoiceNo": "CRSI9", "supplierInvoiceDate": day}, nil)
	if st != http.StatusConflict {
		t.Fatalf("changed supplier invoice: %d %s", st, b)
	}
	if count(`SELECT count(*) FROM purchase_bills WHERE order_id = '`+po+`'`) != 1 {
		t.Fatal("changed supplier invoice wrote a second bill")
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/orders/"+po+"/convert", map[string]any{
		"supplierInvoiceNo": "CRSI1", "supplierInvoiceDate": day, "documentDate": "2026-06-16",
	}, nil)
	if st != http.StatusConflict {
		t.Fatalf("changed document date: %d %s", st, b)
	}
	if count(`SELECT count(*) FROM purchase_bills WHERE order_id = '`+po+`'`) != 1 {
		t.Fatal("changed document date wrote a second bill")
	}

	po2 := field(must(http.StatusCreated, "POST", base+"/purchase/orders", map[string]any{
		"branchId": br.String(), "partyId": sup, "orderDate": day, "untilDate": "2026-06-30", "lines": billLine,
	}), "id")
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/orders/"+po2, nil), &poDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/purchase/orders/"+po2+"/approve", map[string]any{"version": poDoc["version"]})
	gr := field(must(http.StatusCreated, "POST", base+"/purchase/receipts", map[string]any{
		"orderId": po2, "receiptDate": day, "challanNo": "CH-R", "lines": []map[string]any{{"orderLineNo": 1, "quantity": "1"}},
	}), "id")
	var grDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/receipts/"+gr, nil), &grDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/purchase/receipts/"+gr+"/approve", map[string]any{"version": grDoc["version"]})
	receiptBill := map[string]any{"supplierInvoiceNo": "CRSI2", "supplierInvoiceDate": day}
	made := field(must(http.StatusCreated, "POST", base+"/purchase/receipts/"+gr+"/bill", receiptBill), "id")
	if field(must(http.StatusOK, "POST", base+"/purchase/receipts/"+gr+"/bill", receiptBill), "id") != made {
		t.Fatal("receipt bill retry made a different bill")
	}
	if count(`SELECT count(*) FROM purchase_bills WHERE receipt_id = '`+gr+`'`) != 1 {
		t.Fatal("receipt bill retry wrote a second bill")
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/receipts/"+gr+"/bill", map[string]any{"supplierInvoiceNo": "CRSI2", "supplierInvoiceDate": "2026-06-16"}, nil)
	if st != http.StatusConflict {
		t.Fatalf("changed receipt invoice date: %d %s", st, b)
	}
	if count(`SELECT count(*) FROM purchase_bills WHERE receipt_id = '`+gr+`'`) != 1 {
		t.Fatal("changed receipt invoice date wrote a second bill")
	}
}
