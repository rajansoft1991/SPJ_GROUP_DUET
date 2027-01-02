package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"spjerp/internal/plugin"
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

// billingWorld is one synthetic company with one branch, one item, a customer and a supplier,
// served by the real router and signed in as a synthetic super admin.
type billingWorld struct {
	t                                                       *testing.T
	pool                                                    *pgxpool.Pool
	co, g, br                                               uuid.UUID
	base, item, cust, sup, day                              string
	line, billLine                                          []map[string]any
	invoice, bill, quote, salesOrder, purchaseOrder, adjust map[string]any
	run                                                     func(q string, args ...any)
	count                                                   func(q string) int
	must                                                    func(want int, method, path string, body any) []byte
	field                                                   func(b []byte, key string) string
	call                                                    func(method, path string, body any) (int, []byte)
	callH                                                   func(method, path string, body any, hdr map[string]string) (int, []byte)
	backupDir, dbURL                                        string
	baseURL                                                 string
	client                                                  *http.Client
}

func newBillingWorld(t *testing.T, extraModules ...string) *billingWorld {
	ctx := context.Background()
	modules := append([]string{"admin", "sales", "purchase", "inventory", "pos", "masters", "finance"}, extraModules...)
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Close(context.Background()) })
	name := "billing_hold_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "billing holds"}); err != nil {
		t.Fatal(err)
	}
	// A plug-in business module asked for (Fuel station, Sample yard) is installed as the release
	// step would install it: its own schema, applied with the owner's rights.
	for _, m := range extraModules {
		if _, ok := plugin.Get(m); ok {
			if err := plugin.Apply(ctx, dbURL, m); err != nil {
				t.Fatal(err)
			}
		}
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'BHOG', 'Document identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code = ANY($2)`, cat, modules)
	insertCompany(t, pool, co, g, "BHOC", "Document identity company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 41))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = ANY($2)`, co, modules)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIBR', 'Identity branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIBR', 'Identity branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)
	for _, m := range extraModules {
		if _, ok := plugin.Get(m); ok { // switched on at the world's branch
			run(`INSERT INTO plugin_branches (company_id, branch_id, code, enabled) VALUES ($1, $2, $3, true)`, co, br, m)
		}
	}

	hash, err := auth.HashPassword("Synthetic-Doc-Identity-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.docid@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "document-identity-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	backupDir := t.TempDir()
	t.Setenv("BACKUP_DIR", backupDir)
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	// Backups of this world's own database, for the checks that need a real one (Duet D3 module remove).
	cfg.PGBin = os.Getenv("SPJ_PG_BIN")
	cfg.MaintenanceDatabaseURL = dbURL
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
		"code": "BHITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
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

	return &billingWorld{t: t, backupDir: backupDir, dbURL: dbURL, pool: pool, co: co, g: g, br: br, base: base, item: item, cust: cust, sup: sup, day: day,
		line: line, billLine: billLine, invoice: invoice, bill: bill, quote: quote, salesOrder: salesOrder, purchaseOrder: purchaseOrder, adjust: adjust,
		run: run, count: count, must: must, field: field,
		call: func(method, path string, body any) (int, []byte) { return call(t, cl, ts.URL, method, path, body, nil) },
		callH: func(method, path string, body any, hdr map[string]string) (int, []byte) {
			return call(t, cl, ts.URL, method, path, body, hdr)
		},
		baseURL: ts.URL, client: cl}
}

// TestBillingHolds is the DUET-FIX 14 proof for the explicit billing switches: Company All Billing,
// Branch All Billing and Product Stop Billing hold new bills and changes to unposted bills on the
// server, before anything is written; approved bills stay readable; turning a switch off needs a
// reason and the right, and is audited. Synthetic data only.
func TestBillingHolds(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	pool, co, g, br, base, item, cust, sup, day := w.pool, w.co, w.g, w.br, w.base, w.item, w.cust, w.sup, w.day
	line, invoice, bill, quote, salesOrder, purchaseOrder, adjust := w.line, w.invoice, w.bill, w.quote, w.salesOrder, w.purchaseOrder, w.adjust
	run, count, must, field := w.run, w.count, w.must, w.field
	_ = co
	_ = sup
	_ = bill
	_ = quote
	_ = purchaseOrder
	_ = salesOrder
	held := func(st int, b []byte, want string) {
		t.Helper()
		if st != http.StatusConflict || !strings.Contains(string(b), "billing_held") || !strings.Contains(string(b), want) {
			t.Fatalf("want a billing hold naming %q: %d %s", want, st, b)
		}
	}
	countInvoices := func() int { return count(`SELECT count(*) FROM sales_invoices`) }

	// Opening stock, then a draft and an approved invoice before any switch.
	adj := field(must(http.StatusCreated, "POST", base+"/inventory/adjustments", adjust), "id")
	var adjDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/adjustments/"+adj, nil), &adjDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": adjDoc["version"]})
	draft := field(must(http.StatusCreated, "POST", base+"/sales/invoices", invoice), "id")
	posted := field(must(http.StatusCreated, "POST", base+"/sales/invoices", invoice), "id")
	var doc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+posted, nil), &doc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/sales/invoices/"+posted+"/approve", map[string]any{"version": doc["version"]})

	// Turning billing off needs a reason.
	if st, b := w.call("PUT", base+"/admin/company/billing", map[string]any{"enabled": false}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "reason") {
		t.Fatalf("company switch without reason: %d %s", st, b)
	}
	must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	before := countInvoices()
	st, b := w.call("POST", base+"/sales/invoices", invoice)
	held(st, b, "Billing is turned off for")
	if countInvoices() != before {
		t.Fatal("a held invoice was written")
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+draft, nil), &doc); err != nil {
		t.Fatal(err)
	}
	st, b = w.call("POST", base+"/sales/invoices/"+draft+"/approve", map[string]any{"version": doc["version"]})
	held(st, b, "Billing is turned off for")
	edit := map[string]any{"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day, "lines": line, "version": doc["version"]}
	st, b = w.call("PUT", base+"/sales/invoices/"+draft, edit)
	held(st, b, "Billing is turned off for")
	// Approved bills stay readable and unchanged.
	must(http.StatusOK, "GET", base+"/sales/invoices/"+posted, nil)
	must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})

	// Branch All Billing holds only that branch.
	must(http.StatusNoContent, "PUT", base+"/admin/branches/"+br.String()+"/billing", map[string]any{"enabled": false, "reason": "Stock count"})
	st, b = w.call("POST", base+"/sales/invoices", invoice)
	held(st, b, "Billing is turned off at Identity branch")
	must(http.StatusNoContent, "PUT", base+"/admin/branches/"+br.String()+"/billing", map[string]any{"enabled": true})
	must(http.StatusCreated, "POST", base+"/sales/invoices", invoice)

	// Product Stop Billing holds every company item made from the product.
	prod := uuid.New()
	run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_loose_sale) VALUES ($1, $2, 'BHPROD', 'Synthetic product', 'goods', '8418', 18, 'NOS', 'approved', true)`, prod, g)
	func() {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
		tx, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE items SET product_id = $1 WHERE id = $2`, prod, item); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}()
	if st, b := w.call("PUT", base+"/masters/products/"+prod.String()+"/billing", map[string]any{"stopBilling": true}); st != http.StatusUnprocessableEntity {
		t.Fatalf("stop billing without reason: %d %s", st, b)
	}
	var p map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "PUT", base+"/masters/products/"+prod.String()+"/billing", map[string]any{"stopBilling": true, "reason": "Recall"}), &p); err != nil {
		t.Fatal(err)
	}
	if p["stopBilling"] != true || p["stopBillingReason"] != "Recall" {
		t.Fatalf("product after stop: %v", p)
	}
	st, b = w.call("POST", base+"/sales/invoices", invoice)
	held(st, b, "Synthetic product: billing of this product is stopped")
	// A bill without that product goes through.
	free := map[string]any{"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"description": "Service", "hsn": "998314", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}}}
	must(http.StatusCreated, "POST", base+"/sales/invoices", free)
	// A counter sale with the product is held before anything is written.
	ses := field(must(http.StatusCreated, "POST", base+"/pos/sessions", map[string]any{"branchId": br.String(), "openingCash": "0"}), "id")
	sales := count(`SELECT count(*) FROM pos_sales`)
	st, b = w.call("POST", base+"/pos/sales", map[string]any{"idempotencyKey": uuid.NewString(), "sessionId": ses, "lines": []map[string]any{{"itemId": item, "qty": "1", "price": "118"}}, "cash": "118"})
	held(st, b, "billing of this product is stopped")
	if count(`SELECT count(*) FROM pos_sales`) != sales {
		t.Fatal("a held counter sale was written")
	}
	must(http.StatusOK, "PUT", base+"/masters/products/"+prod.String()+"/billing", map[string]any{"stopBilling": false})

	if n := count(`SELECT count(*) FROM audit_log WHERE action IN ('settings.company_billing', 'settings.branch_billing', 'master.product_billing_stopped', 'master.product_billing_resumed')`); n != 6 {
		t.Fatalf("audit rows for the switches: %d", n)
	}
}
