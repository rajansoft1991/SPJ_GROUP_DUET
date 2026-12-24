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
	"spjerp/internal/db"
	"spjerp/internal/release"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

// TestF45LedgerStockReconcile posts a synthetic pack and checks that the trial balance,
// stock valuation, source totals and party balance agree with the current rounding rule:
// halves away from zero, and a document total rounded to the nearest rupee.
func TestF45LedgerStockReconcile(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "b07_f45_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F45 reconcile"}); err != nil {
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
	text := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F45G', 'F45 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance', 'reports')`, cat)
	insertCompany(t, pool, co, g, "F45C", "F45 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, branch := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'F45B', 'F45B')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'F45B', 'F45B', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch, co, typ)

	const password = "Synthetic-F45-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f45@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f45-reconcile-test-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.f45@example.invalid", "password": password}, nil); st != 200 {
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
		if f, ok := m[key].(float64); ok {
			v = fmt.Sprint(int(f))
		}
		if v == "" {
			t.Fatalf("missing %s in %s", key, b)
		}
		return v
	}
	approve := func(path string) {
		t.Helper()
		must(http.StatusOK, "POST", path+"/approve", map[string]any{"version": atoi(t, field(must(http.StatusOK, "GET", path, nil), "version"))})
	}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "F45ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "9.99", "purchasePrice": "6.00", "gstRate": "5", "reorderLevel": "0",
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "F45SUP", "name": "Synthetic supplier", "stateCode": "27", "gstin": testGSTIN("27", 3),
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "F45CUS", "name": "Synthetic customer", "stateCode": "27",
	}), "id")

	open := field(must(http.StatusCreated, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": branch.String(), "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": item, "quantity": "10", "rate": "6.00"}},
	}), "id")
	approve(base + "/inventory/adjustments/" + open)

	bill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch.String(), "supplierId": sup, "supplierInvoiceNo": "F45SI1", "supplierInvoiceDate": today,
		"billDate": today, "dueDate": today,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "5", "rate": "6.00", "gstRate": "5", "description": "Synthetic item"}},
	}), "id")
	approve(base + "/purchase/bills/" + bill)

	csv := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1,F45B,F45CUS,," + today + ",,,F45,,F45ITEM,,,1,,9.99,,5\n"
	must(http.StatusOK, "POST", base+"/sales/invoices/import", map[string]any{"csv": csv, "commit": false})
	st, imported := call(t, cl, ts.URL, "POST", base+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != http.StatusOK {
		t.Fatalf("import commit: %d %s", st, imported)
	}
	var invID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM sales_invoices WHERE company_id = $1 AND status = 'draft' ORDER BY created_at DESC LIMIT 1`, co).Scan(&invID); err != nil {
		t.Fatalf("import left no draft: %s (%v)", imported, err)
	}
	ver := atoi(t, field(must(http.StatusOK, "GET", base+"/sales/invoices/"+invID, nil), "version"))
	must(http.StatusOK, "PUT", base+"/sales/invoices/"+invID, map[string]any{
		"branchId": branch.String(), "customerId": cust, "invoiceDate": today, "dueDate": today, "version": ver,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "2", "rate": "9.99", "gstRate": "5", "description": "Synthetic item"}},
	})
	approve(base + "/sales/invoices/" + invID)

	line := tax.ComputeLine(2000, 999, 0, 500, true)
	tot := tax.ComputeTotals([]tax.Line{line})
	if text(`SELECT total::text FROM sales_invoices WHERE id = $1`, invID) != tax.Money(tot.Total) {
		t.Fatalf("invoice total %s, rounding rule %s", text(`SELECT total::text FROM sales_invoices WHERE id = $1`, invID), tax.Money(tot.Total))
	}

	cn := field(must(http.StatusCreated, "POST", base+"/sales/credit-notes", map[string]any{
		"docId": invID, "noteDate": today, "reason": "return", "notes": "Synthetic return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "9.99"}},
	}), "id")
	approve(base + "/sales/credit-notes/" + cn)

	paid := text(`SELECT (total - amount_paid - amount_credited)::text FROM sales_invoices WHERE id = $1`, invID)
	bank := text(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = '1110'`, co)
	rcpt := field(must(http.StatusCreated, "POST", base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": branch.String(), "partyId": cust, "accountId": bank,
		"date": today, "amount": paid, "mode": "transfer", "reference": "F45UTR",
		"allocations": []map[string]any{{"docId": invID, "amount": paid}},
	}), "id")
	approve(base + "/finance/payments/" + rcpt)

	before, err := db.CheckBaseline(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	draft := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch.String(), "customerId": cust, "invoiceDate": today, "dueDate": today,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "9.99", "gstRate": "5", "description": "Synthetic item"}},
	}), "id")
	run(`CREATE FUNCTION f45_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'f45 rollback'; END $$`)
	run(`CREATE TRIGGER f45_fail BEFORE INSERT ON stock_moves FOR EACH ROW EXECUTE FUNCTION f45_fail()`)
	st, body := call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+draft+"/approve", map[string]any{"version": atoi(t, field(must(http.StatusOK, "GET", base+"/sales/invoices/"+draft, nil), "version"))}, nil)
	if st < 400 {
		t.Fatalf("injected failure approved: %d %s", st, body)
	}
	run(`DROP TRIGGER f45_fail ON stock_moves`)
	run(`DROP FUNCTION f45_fail()`)
	afterFail, err := db.CheckBaseline(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if afterFail.Signature != before.Signature {
		t.Fatal("a rolled-back approval changed the signed baseline")
	}
	must(http.StatusNoContent, "DELETE", base+"/sales/invoices/"+draft, nil)

	fy := tax.FiscalYear(time.Now().In(time.FixedZone("IST", 5*3600+1800)), 4)
	st, body = call(t, cl, ts.URL, "POST", base+"/finance/closing", map[string]any{"fiscalYear": fy}, nil)
	if st < 400 {
		t.Fatalf("closing the open year succeeded: %d %s", st, body)
	}
	afterClose, err := db.CheckBaseline(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if afterClose.Signature != before.Signature {
		t.Fatal("a refused year close changed the signed baseline")
	}

	var tb struct {
		Statement struct {
			Debit    string `json:"debit"`
			Credit   string `json:"credit"`
			Balanced bool   `json:"balanced"`
		} `json:"statement"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/reports/finance/trial-balance", nil), &tb); err != nil {
		t.Fatal(err)
	}
	if !tb.Statement.Balanced || tb.Statement.Debit != tb.Statement.Credit || tb.Statement.Debit == "0.00" {
		t.Fatalf("trial balance %+v", tb.Statement)
	}
	var stock struct {
		Value string `json:"value"`
		Items []struct {
			Code  string `json:"code"`
			Total string `json:"total"`
			Value string `json:"value"`
		} `json:"items"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/stock", nil), &stock); err != nil {
		t.Fatal(err)
	}
	if len(stock.Items) != 1 || stock.Items[0].Code != "F45ITEM" {
		t.Fatalf("stock items %+v", stock.Items)
	}
	qty := text(`SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE company_id = $1 AND item_id = $2`, co, item)
	if stock.Items[0].Total != qty && stock.Items[0].Total != qty+".000" {
		// The view may keep three decimals.
		if text(`SELECT trim_scale($1::numeric)::text`, stock.Items[0].Total) != qty {
			t.Fatalf("stock qty view %s moves %s", stock.Items[0].Total, qty)
		}
	}
	stockAcct := text(`SELECT COALESCE(sum(l.debit - l.credit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id WHERE e.company_id = $1 AND e.status = 'posted' AND a.system_key = 'inventory'`, co)
	if text(`SELECT trim_scale($1::numeric)::text`, stock.Value) != text(`SELECT trim_scale($1::numeric)::text`, stockAcct) {
		t.Fatalf("stock valuation %s, inventory account %s", stock.Value, stockAcct)
	}
	var invoices struct {
		Outstanding string `json:"outstanding"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices", nil), &invoices); err != nil {
		t.Fatal(err)
	}
	recv := text(`SELECT COALESCE(sum(l.debit - l.credit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id WHERE e.company_id = $1 AND e.status = 'posted' AND a.system_key = 'receivables'`, co)
	if text(`SELECT trim_scale($1::numeric)::text`, invoices.Outstanding) != text(`SELECT trim_scale($1::numeric)::text`, recv) {
		t.Fatalf("party outstanding %s, receivables %s", invoices.Outstanding, recv)
	}
	salesSrc := text(`SELECT COALESCE(sum(i.subtotal), 0)::text FROM sales_invoices i WHERE i.company_id = $1 AND i.status = 'posted'`, co)
	creditSrc := text(`SELECT COALESCE(sum(n.subtotal), 0)::text FROM notes n WHERE n.company_id = $1 AND n.status = 'posted' AND n.kind = 'credit_note'`, co)
	salesLed := text(`SELECT COALESCE(sum(l.credit - l.debit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id WHERE e.company_id = $1 AND e.status = 'posted' AND a.system_key = 'sales_goods'`, co)
	if text(`SELECT trim_scale(($1::numeric - $2::numeric))::text`, salesSrc, creditSrc) != text(`SELECT trim_scale($1::numeric)::text`, salesLed) {
		t.Fatalf("sales source %s less credits %s, sales ledger %s", salesSrc, creditSrc, salesLed)
	}
}
