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
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

// TestOpeningToYearCloseCycle opens one synthetic company, runs opening stock through
// settlement in the previous financial year, closes that year, and checks stock, party
// ledgers, trial balance, profit and loss, and the balance sheet. It also checks client
// opening, a print-only role, and invoice print. Synthetic data only.
func TestOpeningToYearCloseCycle(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "uat_cycle_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "UAT cycle"}); err != nil {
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

	g, cat, sub, typ, seed := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'CYCG', 'Cycle group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance', 'reports')`, cat)
	insertCompany(t, pool, seed, g, "CYCS", "Cycle seed", typ)
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance', 'reports')`, seed)

	const adminPass = "Synthetic-Cycle-Admin-1"
	const clerkPass = "Synthetic-Cycle-Clerk-1"
	adminHash, err := auth.HashPassword(adminPass)
	if err != nil {
		t.Fatal(err)
	}
	clerkHash, err := auth.HashPassword(clerkPass)
	if err != nil {
		t.Fatal(err)
	}
	clerkID := uuid.New()
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'cycle.admin@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), adminHash)
	run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'cycle.clerk@example.invalid', 'Synthetic clerk', $2)`, clerkID, clerkHash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "uat-cycle-test-secret-0123456789abcdef")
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

	login := func(email, password string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": password}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, b)
		}
		return cl
	}
	admin := login("cycle.admin@example.invalid", adminPass)
	must := func(cl *http.Client, want int, method, path string, body any, hdr map[string]string) []byte {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, path, body, hdr)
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

	today := tax.Today()
	current := tax.FiscalYear(today, 4)
	prevStart := time.Date(today.Year(), 4, 1, 0, 0, 0, 0, time.UTC)
	if int(today.Month()) < 4 {
		prevStart = time.Date(today.Year()-1, 4, 1, 0, 0, 0, 0, time.UTC)
	}
	prevStart = prevStart.AddDate(-1, 0, 0)
	prev := tax.FiscalYear(prevStart, 4)
	day := prevStart.AddDate(0, 11, 14).Format("2006-01-02")
	prevFrom := prevStart.Format("2006-01-02")
	prevEnd := prevStart.AddDate(1, 0, -1).Format("2006-01-02")
	yearHdr := map[string]string{"X-Fiscal-Year": prev}

	gstin := testGSTIN("27", 11)
	created := must(admin, http.StatusCreated, "POST", "/c/"+seed.String()+"/admin/group/companies", map[string]any{
		"code": "CYCL", "shortName": "Cycle company", "legalName": "Cycle company Pvt Ltd",
		"taxId": gstin, "fiscalYearStart": 4, "typeIds": []string{typ.String()}, "primaryTypeId": typ.String(), "headOffice": nil,
	}, nil)
	co := field(created, "id")
	if text(`SELECT count(*)::text FROM branches WHERE company_id = $1`, co) != "0" {
		t.Fatal("new company started with a branch")
	}
	branchBody := must(admin, http.StatusCreated, "POST", "/c/"+co+"/admin/branches", map[string]any{
		"code": "CYLB", "name": "Cycle branch", "kind": "branch", "gstin": testGSTIN("27", 12),
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "state": "Maharashtra", "postalCode": "400001"},
		"typeIds": []string{typ.String()},
	}, nil)
	branch := field(branchBody, "id")
	base := "/c/" + co

	startYear := func(fy string) {
		t.Helper()
		st, b := call(t, admin, ts.URL, "POST", base+"/finance/years/start", map[string]string{"fiscalYear": fy}, nil)
		if st != http.StatusCreated && !(st == http.StatusConflict && strings.Contains(string(b), "already_started")) {
			t.Fatalf("start %s: %d %s", fy, st, b)
		}
	}
	startYear(prev)
	startYear(current)

	role := field(must(admin, http.StatusCreated, "POST", base+"/admin/roles", map[string]any{"code": "CYPRINT", "name": "Cycle print"}, nil), "id")
	must(admin, http.StatusOK, "PUT", base+"/admin/roles/"+role+"/permissions", map[string]any{
		"permissions": map[string][]string{"sales.invoice": {"VIEW", "PRINT"}},
	}, nil)
	must(admin, http.StatusCreated, "POST", base+"/admin/grants", map[string]any{
		"userId": clerkID.String(), "roleId": role, "level": "company", "targetId": co,
	}, nil)

	item := field(must(admin, http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "CYITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "10.00", "purchasePrice": "6.00", "gstRate": "0", "reorderLevel": "0",
	}, yearHdr), "id")
	sup := field(must(admin, http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "CYSUP", "name": "Synthetic supplier", "stateCode": "27",
	}, yearHdr), "id")
	cust := field(must(admin, http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "CYCUS", "name": "Synthetic customer", "stateCode": "27",
	}, yearHdr), "id")

	approve := func(path string) {
		t.Helper()
		must(admin, http.StatusOK, "POST", path+"/approve", map[string]any{"version": atoi(t, field(must(admin, http.StatusOK, "GET", path, nil, yearHdr), "version"))}, yearHdr)
	}
	open := field(must(admin, http.StatusCreated, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": branch, "date": day, "reason": "opening",
		"lines": []map[string]any{{"itemId": item, "quantity": "10", "rate": "6.00"}},
	}, yearHdr), "id")
	approve(base + "/inventory/adjustments/" + open)

	bill := field(must(admin, http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch, "supplierId": sup, "supplierInvoiceNo": "CYSI1", "supplierInvoiceDate": day,
		"billDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "5", "rate": "6.00", "gstRate": "0", "description": "Synthetic item"}},
	}, yearHdr), "id")
	approve(base + "/purchase/bills/" + bill)
	dn := field(must(admin, http.StatusCreated, "POST", base+"/purchase/debit-notes", map[string]any{
		"docId": bill, "noteDate": day, "reason": "return", "notes": "Synthetic purchase return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "6.00"}},
	}, yearHdr), "id")
	approve(base + "/purchase/debit-notes/" + dn)
	payLeft := text(`SELECT (total - amount_paid - amount_credited)::text FROM purchase_bills WHERE id = $1`, bill)
	bank := text(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = '1110'`, co)
	pay := field(must(admin, http.StatusCreated, "POST", base+"/finance/payments", map[string]any{
		"kind": "payment", "branchId": branch, "partyId": sup, "accountId": bank,
		"date": day, "amount": payLeft, "mode": "transfer", "reference": "CYPV",
		"allocations": []map[string]any{{"docId": bill, "amount": payLeft}},
	}, yearHdr), "id")
	approve(base + "/finance/payments/" + pay)

	inv := field(must(admin, http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "2", "rate": "10.00", "gstRate": "0", "description": "Synthetic item"}},
	}, yearHdr), "id")
	approve(base + "/sales/invoices/" + inv)
	cn := field(must(admin, http.StatusCreated, "POST", base+"/sales/credit-notes", map[string]any{
		"docId": inv, "noteDate": day, "reason": "return", "notes": "Synthetic sales return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "10.00"}},
	}, yearHdr), "id")
	approve(base + "/sales/credit-notes/" + cn)
	recvLeft := text(`SELECT (total - amount_paid - amount_credited)::text FROM sales_invoices WHERE id = $1`, inv)
	rcpt := field(must(admin, http.StatusCreated, "POST", base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": branch, "partyId": cust, "accountId": bank,
		"date": day, "amount": recvLeft, "mode": "transfer", "reference": "CYRV",
		"allocations": []map[string]any{{"docId": inv, "amount": recvLeft}},
	}, yearHdr), "id")
	approve(base + "/finance/payments/" + rcpt)

	clerk := login("cycle.clerk@example.invalid", clerkPass)
	var printed struct {
		Invoice struct {
			ID     string `json:"id"`
			Number string `json:"number"`
		} `json:"invoice"`
	}
	if err := json.Unmarshal(must(clerk, http.StatusOK, "GET", base+"/sales/invoices/"+inv+"/print", nil, yearHdr), &printed); err != nil {
		t.Fatal(err)
	}
	if printed.Invoice.ID != inv || printed.Invoice.Number == "" {
		t.Fatalf("print %+v", printed.Invoice)
	}
	must(clerk, http.StatusOK, "POST", base+"/sales/invoices/"+inv+"/print", map[string]any{}, yearHdr)
	if st, b := call(t, clerk, ts.URL, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "10.00"}},
	}, yearHdr); st != http.StatusForbidden {
		t.Fatalf("print role created an invoice: %d %s", st, b)
	}
	if st, b := call(t, clerk, ts.URL, "GET", base+"/reports/finance/trial-balance", nil, nil); st != http.StatusForbidden {
		t.Fatalf("print role read the trial balance: %d %s", st, b)
	}

	type books struct {
		qty, stockValue, stockAcct, custClose, supClose, tbDebit, tbCredit, netProfit, profitToDate, assets string
		balanced                                                                                            bool
	}
	readBooks := func() books {
		t.Helper()
		var out books
		out.qty = text(`SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE company_id = $1 AND item_id = $2`, co, item)
		var stock struct {
			Items []struct {
				Total string `json:"total"`
				Value string `json:"value"`
			} `json:"items"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal(must(admin, http.StatusOK, "GET", base+"/inventory/stock", nil, nil), &stock); err != nil {
			t.Fatal(err)
		}
		if len(stock.Items) != 1 || text(`SELECT trim_scale($1::numeric)::text`, stock.Items[0].Total) != out.qty {
			t.Fatalf("stock %+v moves %s", stock.Items, out.qty)
		}
		out.stockValue = stock.Value
		out.stockAcct = text(`SELECT COALESCE(sum(l.debit - l.credit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id WHERE e.company_id = $1 AND e.status = 'posted' AND a.system_key = 'inventory'`, co)
		if text(`SELECT trim_scale($1::numeric)::text`, out.stockValue) != text(`SELECT trim_scale($1::numeric)::text`, out.stockAcct) {
			t.Fatalf("stock valuation %s, inventory account %s", out.stockValue, out.stockAcct)
		}
		recvAcct := text(`SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'receivables'`, co)
		payAcct := text(`SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'payables'`, co)
		var custLed, supLed struct {
			Ledger struct {
				Closing string `json:"closing"`
			} `json:"ledger"`
		}
		if err := json.Unmarshal(must(admin, http.StatusOK, "GET", base+"/finance/accounts/"+recvAcct+"/ledger?party="+cust+"&from=2008-01-01&to="+prevEnd, nil, nil), &custLed); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(must(admin, http.StatusOK, "GET", base+"/finance/accounts/"+payAcct+"/ledger?party="+sup+"&from=2008-01-01&to="+prevEnd, nil, nil), &supLed); err != nil {
			t.Fatal(err)
		}
		out.custClose, out.supClose = custLed.Ledger.Closing, supLed.Ledger.Closing
		var tb struct {
			Statement struct {
				Debit, Credit string
				Balanced      bool `json:"balanced"`
			} `json:"statement"`
		}
		if err := json.Unmarshal(must(admin, http.StatusOK, "GET", fmt.Sprintf("%s/reports/finance/trial-balance?from=%s&to=%s", base, prevFrom, prevEnd), nil, nil), &tb); err != nil {
			t.Fatal(err)
		}
		out.tbDebit, out.tbCredit, out.balanced = tb.Statement.Debit, tb.Statement.Credit, tb.Statement.Balanced
		var pl struct {
			Statement struct {
				NetProfit string `json:"netProfit"`
			} `json:"statement"`
		}
		if err := json.Unmarshal(must(admin, http.StatusOK, "GET", fmt.Sprintf("%s/reports/finance/profit-loss?from=%s&to=%s", base, prevFrom, prevEnd), nil, nil), &pl); err != nil {
			t.Fatal(err)
		}
		out.netProfit = pl.Statement.NetProfit
		var bs struct {
			Statement struct {
				ProfitToDate string `json:"profitToDate"`
				TotalAssets  string `json:"totalAssets"`
				Balanced     bool   `json:"balanced"`
			} `json:"statement"`
		}
		if err := json.Unmarshal(must(admin, http.StatusOK, "GET", base+"/reports/finance/balance-sheet?asOf="+prevEnd, nil, nil), &bs); err != nil {
			t.Fatal(err)
		}
		if !bs.Statement.Balanced {
			t.Fatalf("balance sheet %+v", bs.Statement)
		}
		out.profitToDate, out.assets = bs.Statement.ProfitToDate, bs.Statement.TotalAssets
		return out
	}

	before := readBooks()
	if before.qty != "13" {
		t.Fatalf("stock quantity %s", before.qty)
	}
	if before.custClose != "0.00" || (before.supClose != "0.00" && text(`SELECT trim_scale($1::numeric)::text`, before.supClose) != "0") {
		t.Fatalf("party ledgers customer %s supplier %s", before.custClose, before.supClose)
	}
	if !before.balanced || before.tbDebit != before.tbCredit || before.tbDebit == "0.00" {
		t.Fatalf("trial balance %+v", before)
	}
	if before.netProfit != before.profitToDate || before.netProfit == "0.00" {
		t.Fatalf("profit and loss %s, balance sheet profit %s", before.netProfit, before.profitToDate)
	}

	if st, b := call(t, admin, ts.URL, "POST", base+"/finance/closing", map[string]any{"fiscalYear": current}, map[string]string{"X-Fiscal-Year": current}); st != http.StatusConflict || !strings.Contains(string(b), "not_ended") {
		t.Fatalf("close current year: %d %s", st, b)
	}
	must(admin, http.StatusOK, "POST", base+"/finance/closing", map[string]any{"fiscalYear": prev}, map[string]string{"X-Fiscal-Year": current})

	after := readBooks()
	if after.qty != before.qty || after.stockValue != before.stockValue || after.custClose != before.custClose || after.supClose != before.supClose {
		t.Fatalf("close changed stock or party ledgers: before %+v after %+v", before, after)
	}
	if !after.balanced || after.tbDebit != after.tbCredit {
		t.Fatalf("trial balance after close %+v", after)
	}
	if after.netProfit != before.netProfit {
		t.Fatalf("profit and loss after close %s, before %s", after.netProfit, before.netProfit)
	}
	if after.profitToDate != "0.00" {
		t.Fatalf("balance sheet profit after close %s", after.profitToDate)
	}
	if st, b := call(t, admin, ts.URL, "POST", base+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "10.00", "gstRate": "0", "description": "Synthetic item"}},
	}, yearHdr); st != http.StatusConflict {
		t.Fatalf("invoice in the closed year: %d %s", st, b)
	}
}
