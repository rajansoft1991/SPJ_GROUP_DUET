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

// TestDocumentsNeedRequestIdentity checks that a new invoice, bill, order, note,
// goods receipt or stock document without a UUID Idempotency-Key is refused and writes nothing.
func TestDocumentsNeedRequestIdentity(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "doc_identity_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "document request identity"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'DIDG', 'Document identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "DIDC", "Document identity company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 41))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIBR', 'Identity branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIBR', 'Identity branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Doc-Identity-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.docid@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "document-identity-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.docid@example.invalid", "password": "Synthetic-Doc-Identity-1"}, nil); st != 200 {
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
		"code": "DIDITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "DICU", "name": "Synthetic customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "DISU", "name": "Synthetic supplier", "stateCode": "27",
		"address": map[string]string{"line1": "2 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	day := "2026-06-15"
	line := []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}}
	billLine := []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "60", "gstRate": "0"}}
	invoice := map[string]any{"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day, "lines": line}
	bill := map[string]any{"branchId": br.String(), "supplierId": sup, "supplierInvoiceNo": "DISI1", "supplierInvoiceDate": day, "billDate": day, "dueDate": day, "lines": billLine}
	quote := map[string]any{"branchId": br.String(), "partyId": cust, "orderDate": day, "untilDate": "2026-06-30", "lines": line}
	salesOrder := map[string]any{"branchId": br.String(), "partyId": cust, "orderDate": day, "untilDate": "2026-06-30", "lines": line}
	purchaseOrder := map[string]any{"branchId": br.String(), "partyId": sup, "orderDate": day, "untilDate": "2026-06-30", "lines": billLine}
	adjust := map[string]any{"branchId": br.String(), "date": day, "reason": "opening", "lines": []map[string]any{{"itemId": item, "quantity": "2", "rate": "60"}}}

	refuse := func(path string, body any, table string) {
		t.Helper()
		before := count(`SELECT count(*) FROM ` + table)
		for _, key := range []string{"", "not-a-uuid"} {
			st, b := call(t, cl, ts.URL, "POST", path, body, map[string]string{"Idempotency-Key": key})
			if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "idempotencyKey") {
				t.Fatalf("%s key %q: %d %s", path, key, st, b)
			}
		}
		if count(`SELECT count(*) FROM `+table) != before {
			t.Fatalf("%s wrote a row without a request identity", path)
		}
	}
	refuse(base+"/sales/invoices", invoice, "sales_invoices")
	refuse(base+"/purchase/bills", bill, "purchase_bills")
	refuse(base+"/sales/quotations", quote, "orders")
	refuse(base+"/sales/orders", salesOrder, "orders")
	refuse(base+"/purchase/orders", purchaseOrder, "orders")
	refuse(base+"/inventory/adjustments", adjust, "stock_docs")

	adj := field(must(http.StatusCreated, "POST", base+"/inventory/adjustments", adjust), "id")
	var adjDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/adjustments/"+adj, nil), &adjDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": adjDoc["version"]})

	inv := field(must(http.StatusCreated, "POST", base+"/sales/invoices", invoice), "id")
	var invDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &invDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": invDoc["version"]})
	note := map[string]any{"docId": inv, "noteDate": day, "reason": "return", "lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "100"}}}
	refuse(base+"/sales/credit-notes", note, "notes")
	must(http.StatusCreated, "POST", base+"/sales/credit-notes", note)

	po := field(must(http.StatusCreated, "POST", base+"/purchase/orders", purchaseOrder), "id")
	var poDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/orders/"+po, nil), &poDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/purchase/orders/"+po+"/approve", map[string]any{"version": poDoc["version"]})
	receipt := map[string]any{"orderId": po, "receiptDate": day, "challanNo": "CH-1", "lines": []map[string]any{{"orderLineNo": 1, "quantity": "1"}}}
	refuse(base+"/purchase/receipts", receipt, "goods_receipts")
	must(http.StatusCreated, "POST", base+"/purchase/receipts", receipt)

	savedBill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", bill), "id")
	var billDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/purchase/bills/"+savedBill, nil), &billDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/purchase/bills/"+savedBill+"/approve", map[string]any{"version": billDoc["version"]})
	debit := map[string]any{"docId": savedBill, "noteDate": day, "reason": "return", "lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "60"}}}
	refuse(base+"/purchase/debit-notes", debit, "notes")
	must(http.StatusCreated, "POST", base+"/purchase/debit-notes", debit)

	must(http.StatusCreated, "POST", base+"/sales/quotations", quote)
	must(http.StatusCreated, "POST", base+"/sales/orders", salesOrder)
	must(http.StatusCreated, "POST", base+"/inventory/adjustments", adjust)
}
