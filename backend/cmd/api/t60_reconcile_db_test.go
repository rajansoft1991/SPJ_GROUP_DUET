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

// TestT60ClientFlowsReconcile is T60: opening stock, purchase to payment, sale to receipt and
// returns agree with stock, the party ledger and the trial balance.
func TestT60ClientFlowsReconcile(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "t60_reconcile_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "T60 reconcile"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'T60G', 'T60 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance', 'reports')`, cat)
	insertCompany(t, pool, co, g, "T60C", "T60 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, branch := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'T60B', 'T60B')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'T60B', 'T60B', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch, co, typ)

	const password = "Synthetic-T60-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.t60@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "t60-reconcile-test-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.t60@example.invalid", "password": password}, nil); st != 200 {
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
		"code": "T60ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "10.00", "purchasePrice": "6.00", "gstRate": "0", "reorderLevel": "0",
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "T60SUP", "name": "Synthetic supplier", "stateCode": "27",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "T60CUS", "name": "Synthetic customer", "stateCode": "27",
	}), "id")

	open := field(must(http.StatusCreated, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": branch.String(), "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": item, "quantity": "10", "rate": "6.00"}},
	}), "id")
	approve(base + "/inventory/adjustments/" + open)

	bill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch.String(), "supplierId": sup, "supplierInvoiceNo": "T60SI1", "supplierInvoiceDate": today,
		"billDate": today, "dueDate": today,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "5", "rate": "6.00", "gstRate": "0", "description": "Synthetic item"}},
	}), "id")
	approve(base + "/purchase/bills/" + bill)

	dn := field(must(http.StatusCreated, "POST", base+"/purchase/debit-notes", map[string]any{
		"docId": bill, "noteDate": today, "reason": "return", "notes": "Synthetic purchase return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "6.00"}},
	}), "id")
	approve(base + "/purchase/debit-notes/" + dn)

	payLeft := text(`SELECT (total - amount_paid - amount_credited)::text FROM purchase_bills WHERE id = $1`, bill)
	bank := text(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = '1110'`, co)
	pay := field(must(http.StatusCreated, "POST", base+"/finance/payments", map[string]any{
		"kind": "payment", "branchId": branch.String(), "partyId": sup, "accountId": bank,
		"date": today, "amount": payLeft, "mode": "transfer", "reference": "T60PV",
		"allocations": []map[string]any{{"docId": bill, "amount": payLeft}},
	}), "id")
	approve(base + "/finance/payments/" + pay)

	inv := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch.String(), "customerId": cust, "invoiceDate": today, "dueDate": today,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "2", "rate": "10.00", "gstRate": "0", "description": "Synthetic item"}},
	}), "id")
	approve(base + "/sales/invoices/" + inv)

	cn := field(must(http.StatusCreated, "POST", base+"/sales/credit-notes", map[string]any{
		"docId": inv, "noteDate": today, "reason": "return", "notes": "Synthetic sales return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "10.00"}},
	}), "id")
	approve(base + "/sales/credit-notes/" + cn)

	recvLeft := text(`SELECT (total - amount_paid - amount_credited)::text FROM sales_invoices WHERE id = $1`, inv)
	rcpt := field(must(http.StatusCreated, "POST", base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": branch.String(), "partyId": cust, "accountId": bank,
		"date": today, "amount": recvLeft, "mode": "transfer", "reference": "T60RV",
		"allocations": []map[string]any{{"docId": inv, "amount": recvLeft}},
	}), "id")
	approve(base + "/finance/payments/" + rcpt)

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

	qty := text(`SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE company_id = $1 AND item_id = $2`, co, item)
	var stock struct {
		Items []struct {
			Code  string `json:"code"`
			Total string `json:"total"`
			Value string `json:"value"`
		} `json:"items"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/stock", nil), &stock); err != nil {
		t.Fatal(err)
	}
	if len(stock.Items) != 1 || text(`SELECT trim_scale($1::numeric)::text`, stock.Items[0].Total) != qty {
		t.Fatalf("stock %+v moves %s", stock.Items, qty)
	}
	stockAcct := text(`SELECT COALESCE(sum(l.debit - l.credit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id WHERE e.company_id = $1 AND e.status = 'posted' AND a.system_key = 'inventory'`, co)
	if text(`SELECT trim_scale($1::numeric)::text`, stock.Value) != text(`SELECT trim_scale($1::numeric)::text`, stockAcct) {
		t.Fatalf("stock valuation %s, inventory account %s", stock.Value, stockAcct)
	}

	recvAcct := text(`SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'receivables'`, co)
	payAcct := text(`SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'payables'`, co)
	var custLed, supLed struct {
		Ledger struct {
			Opening string `json:"opening"`
			Closing string `json:"closing"`
		} `json:"ledger"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/finance/accounts/"+recvAcct+"/ledger?party="+cust+"&from=2008-01-01&to="+today, nil), &custLed); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/finance/accounts/"+payAcct+"/ledger?party="+sup+"&from=2008-01-01&to="+today, nil), &supLed); err != nil {
		t.Fatal(err)
	}
	if custLed.Ledger.Opening != "0.00" || custLed.Ledger.Closing != "0.00" {
		t.Fatalf("customer ledger opening %s closing %s", custLed.Ledger.Opening, custLed.Ledger.Closing)
	}
	if text(`SELECT trim_scale($1::numeric)::text`, supLed.Ledger.Closing) != "0" && supLed.Ledger.Closing != "0.00" {
		t.Fatalf("supplier ledger opening %s closing %s", supLed.Ledger.Opening, supLed.Ledger.Closing)
	}
	if text(`SELECT (total - amount_paid - amount_credited)::text FROM sales_invoices WHERE id = $1`, inv) != "0.00" {
		t.Fatal("invoice still outstanding after receipt")
	}
	if text(`SELECT (total - amount_paid - amount_credited)::text FROM purchase_bills WHERE id = $1`, bill) != "0.00" {
		t.Fatal("bill still outstanding after payment")
	}
}
