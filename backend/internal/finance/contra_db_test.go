package finance_test

// CONTRA-01: a contra (CT) is its own voucher for money moved between the company's cash and bank
// accounts, with its own series beside journal vouchers (JV). Synthetic data only; needs
// TEST_DATABASE_URL.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/finance"
	"spjerp/internal/opscope"
	"spjerp/internal/reports"
	"spjerp/internal/tax"
)

// voucherWorld is one synthetic company with two branches, cash, a bank account at each branch, a
// sales account, receivables and payables with one customer and one supplier, and an accountant
// with every journal right; call sends a request as that accountant.
type voucherWorld struct {
	company, branch, other                              uuid.UUID
	cash, bank, otherBank, sales, receivables, payables uuid.UUID
	customer, supplier                                  uuid.UUID
	fy                                                  string
	today                                               time.Time
	call                                                func(method, path string, body any) (int, map[string]any)
	raw                                                 func(path string) (int, string) // a GET whose body is not JSON, such as a CSV
	role                                                uuid.UUID                       // the accountant's role, to give another user
	callAs                                              func(user uuid.UUID, method, path string, body any) (int, map[string]any)
}

func newVoucherWorld(t *testing.T) *voucherWorld {
	pool := gstPool(t)
	ctx := context.Background()
	group, company, loc, loc2, branch, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tag := strings.ToUpper(group.String()[:3])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic contra group')`, group, "K"+tag)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
			VALUES ($1, $2, $3, 'Synthetic Contra', 'Synthetic Contra', 'INR', 4)`, []any{company, group, "K" + tag}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'CONTRACAT', 'Synthetic')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'CONSUB', 'Synthetic')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'CONTYPE', 'Synthetic')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('finance', 'reports')`, company)
	exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'KON1', 'Synthetic'), ($3, $2, 'KON2', 'Synthetic other')`, loc, group, loc2)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, 'KON1', 'Synthetic', 'branch'), ($4, $2, $5, 'KON2', 'Synthetic other', 'branch')`,
		branch, company, loc, other, loc2)
	today := tax.Today()
	fy := tax.FiscalYear(today, 4)
	start := today.AddDate(0, -11, 0)
	exec(`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date) VALUES ($1, $2, $3, $4, $5)`,
		uuid.New(), company, fy, start.Format(tax.DateLayout), start.AddDate(1, 0, -1).Format(tax.DateLayout))
	cash, bank, otherBank, sales := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
		($1, $2, '1000', 'Cash', 'cash_bank', 'asset'), ($3, $2, '1100', 'Synthetic Bank', 'cash_bank', 'asset'),
		($4, $2, '1101', 'Other branch bank', 'cash_bank', 'asset'), ($5, $2, '4000', 'Sales', 'sales', 'income')`, cash, company, bank, otherBank, sales)
	exec(`UPDATE accounts SET owner_branch_id = $2 WHERE id = $1`, otherBank, other)
	receivables, payables, customer, supplier := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key) VALUES
		($1, $2, '1200', 'Trade receivables', 'current_assets', 'asset', 'receivables'), ($3, $2, '2100', 'Trade payables', 'current_liabilities', 'liability', 'payables')`, receivables, company, payables)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'C0001', 'Synthetic Mohan Stores', '20')`, customer, company)
	exec(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'S0001', 'Synthetic Gupta Traders', '20')`, supplier, company)
	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'CONACC', 'CONACC')`, role, group)
	for _, a := range []string{"VIEW", "READ", "CREATE", "EDIT", "APPROVE", "DELETE"} {
		exec(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code IN ('finance.journal', 'finance.payment') AND a.code = $2`, role, a)
	}
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'finance.account' AND a.code IN ('VIEW', 'READ')`, role)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code IN ('reports.sales', 'reports.purchase') AND a.code = 'VIEW'`, role)
	user := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic accountant', 'x')`, user, "contra-"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)

	engine := authz.NewEngine(pool)
	router := chi.NewRouter()
	router.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
		reports.NewHandler(pool).Routes(r)
	})
	callAs := func(user uuid.UUID, method, path string, body any) (int, map[string]any) {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "/c/"+company.String()+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if method == "POST" && (path == "/finance/journals" || path == "/finance/payments") {
			r.Header.Set("Idempotency-Key", uuid.NewString())
		}
		r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	call := func(method, path string, body any) (int, map[string]any) { return callAs(user, method, path, body) }
	raw := func(path string) (int, string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/c/"+company.String()+path, nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		return rec.Code, rec.Body.String()
	}
	return &voucherWorld{company: company, branch: branch, other: other, cash: cash, bank: bank, otherBank: otherBank, sales: sales,
		receivables: receivables, payables: payables, customer: customer, supplier: supplier, fy: fy, today: today, call: call, raw: raw, role: role, callAs: callAs}
}

func TestContraVoucher(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	call, branch, today, fy := w.call, w.branch, w.today, w.fy
	cash, bank, otherBank, sales := w.cash, w.bank, w.otherBank, w.sales
	field := func(out map[string]any, key string) string {
		e, _ := out["error"].(map[string]any)
		f, _ := e["fields"].(map[string]any)
		s, _ := f[key].(string)
		return s
	}
	voucher := func(vtype string, dr, cr uuid.UUID) map[string]any {
		return map[string]any{"voucherType": vtype, "branchId": branch, "date": today.Format(tax.DateLayout), "narration": "Synthetic cash deposited",
			"lines": []map[string]any{{"accountId": dr, "debit": "5000"}, {"accountId": cr, "credit": "5000"}}}
	}

	if st, out := call("POST", "/finance/journals", voucher("CT", bank, sales)); st != 422 || !strings.Contains(field(out, "lines.1.accountId"), "not a cash or bank account") {
		t.Fatalf("contra with a sales account: %d %v", st, out)
	}
	if st, out := call("POST", "/finance/journals", voucher("CT", otherBank, cash)); st != 422 || !strings.Contains(field(out, "lines.0.accountId"), "another branch") {
		t.Fatalf("contra with another branch's bank: %d %v", st, out)
	}
	if st, out := call("POST", "/finance/journals", voucher("XX", bank, cash)); st != 422 || field(out, "voucherType") == "" {
		t.Fatalf("unknown voucher type: %d %v", st, out)
	}
	t.Log("a contra refuses a non-cash/bank account, another branch's bank account and an unknown voucher type")

	st, out := call("POST", "/finance/journals", voucher("CT", bank, cash))
	if st != 201 {
		t.Fatalf("contra: %d %v", st, out)
	}
	ct := out["id"].(string)
	st, out = call("POST", "/finance/journals", voucher("", sales, cash))
	if st != 201 {
		t.Fatalf("journal: %d %v", st, out)
	}
	jv := out["id"].(string)
	_, out = call("POST", "/finance/journals/"+ct+"/approve", map[string]any{"version": 1})
	if out["number"] != "KON1CT"+fy+"000001" {
		t.Fatalf("contra number: %v", out)
	}
	_, out = call("POST", "/finance/journals/"+jv+"/approve", map[string]any{"version": 1})
	if out["number"] != "KON1JV"+fy+"000001" {
		t.Fatalf("journal number: %v", out)
	}
	t.Logf("contra numbered KON1CT%s000001 and journal KON1JV%s000001: separate series", fy, fy)

	if _, out = call("GET", "/finance/journals/"+ct, nil); out["voucherType"] != "CT" || out["sourceLabel"] != "Contra" {
		t.Fatalf("contra detail: %v", out)
	}
	numbers := func(source string) []string {
		t.Helper()
		_, out := call("GET", "/finance/journals?source="+source, nil)
		var n []string
		for _, x := range out["items"].([]any) {
			n = append(n, x.(map[string]any)["number"].(string))
		}
		return n
	}
	if got := numbers("contra"); len(got) != 1 || !strings.Contains(got[0], "CT") {
		t.Fatalf("contra filter: %v", got)
	}
	if got := numbers("manual"); len(got) != 1 || !strings.Contains(got[0], "JV") {
		t.Fatalf("journal voucher filter: %v", got)
	}
	_, out = call("GET", "/finance/day-book", nil)
	day := out["report"].(map[string]any)["days"].([]any)[0].(map[string]any)
	types := []string{}
	for _, e := range day["entries"].([]any) {
		types = append(types, e.(map[string]any)["type"].(string))
	}
	if strings.Join(types, ",") != "Contra,Journal voucher" {
		t.Fatalf("day book types: %v", types)
	}
	_, out = call("GET", "/finance/accounts/"+bank.String()+"/ledger", nil)
	if rows, _ := out["ledger"].(map[string]any)["rows"].([]any); len(rows) != 1 || rows[0].(map[string]any)["source"] != "contra" {
		t.Fatalf("bank ledger: %v", out)
	}
	if st, out := call("POST", "/finance/journals/"+ct+"/cancel", map[string]any{"reason": "Synthetic wrong bank"}); st != 204 {
		t.Fatalf("cancel: %d %v", st, out)
	}
	var revType string
	if err := pool.QueryRow(ctx, `SELECT voucher_type FROM journal_entries WHERE reversal_of = $1`, ct).Scan(&revType); err != nil || revType != "CT" {
		t.Fatalf("reversal voucher type: %q %v", revType, err)
	}
	t.Log("the contra shows as Contra in the list filter, the detail and the Day Book; its reversal is marked CT too")
}

// REFUND-01: a refund (RF) pays a customer back or takes money back from a supplier, in its own
// series beside JV and CT.
func TestRefundVoucher(t *testing.T) {
	w := newVoucherWorld(t)
	field := func(out map[string]any, key string) string {
		e, _ := out["error"].(map[string]any)
		f, _ := e["fields"].(map[string]any)
		s, _ := f[key].(string)
		return s
	}
	type line struct {
		account, party uuid.UUID
		dr             bool
	}
	refund := func(ls ...line) map[string]any {
		var lines []map[string]any
		for _, l := range ls {
			m := map[string]any{"accountId": l.account}
			if l.party != uuid.Nil {
				m["partyId"] = l.party
			}
			if l.dr {
				m["debit"] = "1200"
			} else {
				m["credit"] = "1200"
			}
			lines = append(lines, m)
		}
		return map[string]any{"voucherType": "RF", "branchId": w.branch, "date": w.today.Format(tax.DateLayout), "narration": "Synthetic advance returned", "lines": lines}
	}
	if st, out := w.call("POST", "/finance/journals", refund(line{w.sales, uuid.Nil, true}, line{w.bank, uuid.Nil, false})); st != 422 || !strings.Contains(field(out, "lines.0.accountId"), "not a cash, bank, customer or supplier") {
		t.Fatalf("refund with a sales account: %d %v", st, out)
	}
	if st, out := w.call("POST", "/finance/journals", refund(line{w.cash, uuid.Nil, true}, line{w.bank, uuid.Nil, false})); st != 422 || !strings.Contains(field(out, "lines"), "customer or supplier line") {
		t.Fatalf("refund with no party: %d %v", st, out)
	}
	if st, out := w.call("POST", "/finance/journals", refund(line{w.receivables, w.customer, true}, line{w.payables, w.supplier, false})); st != 422 || !strings.Contains(field(out, "lines"), "cash or bank line") {
		t.Fatalf("refund with no cash or bank: %d %v", st, out)
	}
	if st, out := w.call("POST", "/finance/journals", refund(line{w.receivables, w.customer, true}, line{w.otherBank, uuid.Nil, false})); st != 422 || !strings.Contains(field(out, "lines.1.accountId"), "another branch") {
		t.Fatalf("refund from another branch's bank: %d %v", st, out)
	}
	t.Log("a refund refuses other accounts, needs one cash or bank line and one party line, and checks the bank account's branch")

	numbers := []string{}
	for _, body := range []map[string]any{
		refund(line{w.receivables, w.customer, true}, line{w.bank, uuid.Nil, false}), // paid back to a customer
		refund(line{w.cash, uuid.Nil, true}, line{w.payables, w.supplier, false}),    // received back from a supplier
	} {
		st, out := w.call("POST", "/finance/journals", body)
		if st != 201 {
			t.Fatalf("refund: %d %v", st, out)
		}
		_, out = w.call("POST", "/finance/journals/"+out["id"].(string)+"/approve", map[string]any{"version": 1})
		n, _ := out["number"].(string)
		numbers = append(numbers, n)
	}
	if want := []string{"KON1RF" + w.fy + "000001", "KON1RF" + w.fy + "000002"}; strings.Join(numbers, ",") != strings.Join(want, ",") {
		t.Fatalf("refund numbers: %v", numbers)
	}
	_, out := w.call("GET", "/finance/journals?source=refund", nil)
	if items := out["items"].([]any); len(items) != 2 {
		t.Fatalf("refund filter: %v", out)
	}
	_, out = w.call("GET", "/finance/day-book", nil)
	for _, e := range out["report"].(map[string]any)["days"].([]any)[0].(map[string]any)["entries"].([]any) {
		if typ := e.(map[string]any)["type"]; typ != "Refund" {
			t.Fatalf("day book type: %v", typ)
		}
	}
	t.Logf("refunds numbered %v in their own series, listed under the Refund filter and in the Day Book", numbers)
}

// BOUNCE-01 (OD6, Rajan 22 Dec 2026, "Bounce ki tareekh"): an approved receipt whose cheque
// bounced is reversed on the bounce date, so the day book and reports for earlier days keep it.
func TestPaymentBounceDate(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	paid := w.today.AddDate(0, 0, -5)
	if tax.FiscalYear(paid, 4) != w.fy {
		t.Skip("the receipt would fall in another financial year")
	}
	st, out := w.call("POST", "/finance/payments", map[string]any{"kind": "receipt", "branchId": w.branch, "partyId": w.customer, "accountId": w.bank,
		"date": paid.Format(tax.DateLayout), "amount": "2500", "mode": "cheque", "instrumentNo": "004512", "instrumentDate": paid.Format(tax.DateLayout),
		"narration": "Synthetic cheque received"})
	if st != 201 {
		t.Fatalf("receipt: %d %v", st, out)
	}
	id := out["id"].(string)
	if st, out := w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve: %d %v", st, out)
	}
	field := func(out map[string]any) string {
		e, _ := out["error"].(map[string]any)
		f, _ := e["fields"].(map[string]any)
		s, _ := f["date"].(string)
		return s
	}
	cancel := func(date string) (int, map[string]any) {
		return w.call("POST", "/finance/payments/"+id+"/cancel", map[string]any{"reason": "Synthetic cheque returned unpaid", "date": date, "bounced": true})
	}
	if st, out := cancel(paid.AddDate(0, 0, -1).Format(tax.DateLayout)); st != 422 || !strings.Contains(field(out), "before the receipt's own date") {
		t.Fatalf("bounce before the receipt: %d %v", st, out)
	}
	if st, out := cancel(w.today.AddDate(0, 0, 1).Format(tax.DateLayout)); st != 422 || !strings.Contains(field(out), "after today") {
		t.Fatalf("bounce in the future: %d %v", st, out)
	}
	bounce := w.today.AddDate(0, 0, -2)
	if st, out := cancel(bounce.Format(tax.DateLayout)); st != 204 {
		t.Fatalf("bounce: %d %v", st, out)
	}
	var origDate, revDate string
	if err := pool.QueryRow(ctx, `SELECT to_char(o.entry_date, 'YYYY-MM-DD'), to_char(r.entry_date, 'YYYY-MM-DD')
		FROM journal_entries o JOIN journal_entries r ON r.reversal_of = o.id WHERE o.source = 'finance.payment' AND o.source_id = $1`, id).Scan(&origDate, &revDate); err != nil {
		t.Fatal(err)
	}
	if origDate != paid.Format(tax.DateLayout) || revDate != bounce.Format(tax.DateLayout) {
		t.Fatalf("receipt posted %s, reversal %s; want %s and %s", origDate, revDate, paid.Format(tax.DateLayout), bounce.Format(tax.DateLayout))
	}
	if _, out := w.call("GET", "/finance/payments/"+id, nil); out["cancelDate"] != bounce.Format(tax.DateLayout) || out["bounced"] != true || out["status"] != "cancelled" {
		t.Fatalf("receipt detail: %v", out)
	}
	balance := func(on time.Time) string {
		t.Helper()
		_, out := w.call("GET", "/finance/accounts/"+w.bank.String()+"/ledger?to="+on.Format(tax.DateLayout), nil)
		c, _ := out["ledger"].(map[string]any)["closing"].(string)
		return c
	}
	if got := balance(bounce.AddDate(0, 0, -1)); got != "2500.00" {
		t.Fatalf("bank balance the day before the bounce: %s, want 2500.00", got)
	}
	if got := balance(bounce); got != "0.00" {
		t.Fatalf("bank balance on the bounce date: %s, want 0.00", got)
	}
	t.Logf("receipt posted %s and reversed on the bounce date %s; the bank balance before the bounce is unchanged", origDate, revDate)
}

// HO-POST-01: an admin-only Head Office with no line of business takes journal vouchers,
// receipts, payments, contra and refund vouchers, and refuses business entries.
func TestHeadOfficeCommonOnly(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	head := uuid.New()
	var group uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, w.company).Scan(&group); err != nil {
		t.Fatal(err)
	}
	hoLoc := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'KHO1', 'Synthetic head office')`, hoLoc, group); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, 'KHO1', 'Synthetic HO', 'head_office')`, head, w.company, hoLoc); err != nil {
		t.Fatal(err)
	}
	var oe *opscope.Error
	if err := opscope.CommonOnlyAtHeadOffice(ctx, pool, head, "Synthetic HO"); !errors.As(err, &oe) || oe.Code != "head_office_common_only" {
		t.Fatalf("business entry at the unmapped Head Office: %v", err)
	}
	if err := opscope.CommonOnlyAtHeadOffice(ctx, pool, w.branch, "KON1"); err != nil {
		t.Fatalf("an ordinary branch: %v", err)
	}
	for _, v := range []struct {
		vtype string
		lines []map[string]any
	}{
		{"JV", []map[string]any{{"accountId": w.sales, "debit": "100"}, {"accountId": w.cash, "credit": "100"}}},
		{"CT", []map[string]any{{"accountId": w.bank, "debit": "100"}, {"accountId": w.cash, "credit": "100"}}},
		{"RF", []map[string]any{{"accountId": w.receivables, "partyId": w.customer, "debit": "100"}, {"accountId": w.cash, "credit": "100"}}},
	} {
		st, out := w.call("POST", "/finance/journals", map[string]any{"voucherType": v.vtype, "branchId": head, "date": w.today.Format(tax.DateLayout), "narration": "Synthetic HO entry", "lines": v.lines})
		if st != 201 {
			t.Fatalf("%s at the Head Office: %d %v", v.vtype, st, out)
		}
	}
	for _, kind := range []string{"receipt", "payment"} {
		party := w.customer
		if kind == "payment" {
			party = w.supplier
		}
		st, out := w.call("POST", "/finance/payments", map[string]any{"kind": kind, "branchId": head, "partyId": party, "accountId": w.cash,
			"date": w.today.Format(tax.DateLayout), "amount": "100", "mode": "cash", "narration": "Synthetic HO " + kind})
		if st != 201 {
			t.Fatalf("%s at the Head Office: %d %v", kind, st, out)
		}
	}
	t.Log("the unmapped Head Office refuses business entries and takes JV, CT, RF, receipts and payments")
}

// DUET-FIX 01: only a cheque can bounce. A receipt or payment made any other way is refused the
// bounce mark with nothing written, and is still cancelled normally with its effective date. A
// bounce dated in a closed period is refused too.
func TestBounceOnlyCheque(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	paid := w.today.AddDate(0, 0, -5)
	if tax.FiscalYear(paid, 4) != w.fy {
		t.Skip("the documents would fall in another financial year")
	}
	day := paid.Format(tax.DateLayout)
	mk := func(kind, mode string) string {
		t.Helper()
		party := w.customer
		if kind == "payment" {
			party = w.supplier
		}
		body := map[string]any{"kind": kind, "branchId": w.branch, "partyId": party, "accountId": w.bank, "date": day, "amount": "1000",
			"mode": mode, "narration": "Synthetic " + mode}
		switch mode {
		case "cheque":
			body["instrumentNo"], body["instrumentDate"] = "004513", day
		case "cash":
			body["accountId"] = w.cash
		default:
			body["instrumentNo"] = "UTR" + strings.ToUpper(mode)
		}
		st, out := w.call("POST", "/finance/payments", body)
		if st != 201 {
			t.Fatalf("%s by %s: %d %v", kind, mode, st, out)
		}
		id := out["id"].(string)
		if st, out := w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 1}); st != 200 {
			t.Fatalf("approve %s by %s: %d %v", kind, mode, st, out)
		}
		return id
	}
	reversals := func(id string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries o JOIN journal_entries r ON r.reversal_of = o.id
			WHERE o.source = 'finance.payment' AND o.source_id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	status := func(id string) (string, bool) {
		t.Helper()
		var s string
		var b bool
		if err := pool.QueryRow(ctx, `SELECT status, bounced FROM payments WHERE id = $1`, id).Scan(&s, &b); err != nil {
			t.Fatal(err)
		}
		return s, b
	}
	when := w.today.AddDate(0, 0, -2).Format(tax.DateLayout)
	for _, c := range []struct{ kind, mode string }{{"receipt", "cash"}, {"receipt", "upi"}, {"receipt", "card"}, {"payment", "transfer"}} {
		id := mk(c.kind, c.mode)
		st, out := w.call("POST", "/finance/payments/"+id+"/cancel", map[string]any{"reason": "Synthetic bounce", "date": when, "bounced": true})
		e, _ := out["error"].(map[string]any)
		f, _ := e["fields"].(map[string]any)
		if msg, _ := f["bounced"].(string); st != 422 || !strings.Contains(msg, "Only a cheque can bounce") {
			t.Fatalf("%s by %s marked bounced: %d %v", c.kind, c.mode, st, out)
		}
		if s, b := status(id); s != "posted" || b || reversals(id) != 0 {
			t.Fatalf("%s by %s after the refused bounce: %s bounced=%v reversals=%d", c.kind, c.mode, s, b, reversals(id))
		}
		if st, out := w.call("POST", "/finance/payments/"+id+"/cancel", map[string]any{"reason": "Synthetic entered twice", "date": when}); st != 204 {
			t.Fatalf("plain cancel of %s by %s: %d %v", c.kind, c.mode, st, out)
		}
		var on string
		if err := pool.QueryRow(ctx, `SELECT to_char(cancel_effective_on, 'YYYY-MM-DD') FROM payments WHERE id = $1`, id).Scan(&on); err != nil {
			t.Fatal(err)
		}
		if s, b := status(id); s != "cancelled" || b || on != when || reversals(id) != 1 {
			t.Fatalf("%s by %s cancelled: %s bounced=%v on=%s reversals=%d", c.kind, c.mode, s, b, on, reversals(id))
		}
	}
	// A cheque payment to a supplier bounces like a receipt.
	pay := mk("payment", "cheque")
	if st, out := w.call("POST", "/finance/payments/"+pay+"/cancel", map[string]any{"reason": "Synthetic stopped cheque", "date": when, "bounced": true}); st != 204 {
		t.Fatalf("cheque payment bounce: %d %v", st, out)
	}
	if s, b := status(pay); s != "cancelled" || !b {
		t.Fatalf("cheque payment after bounce: %s bounced=%v", s, b)
	}
	// A bounce dated in a closed period is refused and writes nothing.
	locked := mk("receipt", "cheque")
	var user uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE full_name = 'Synthetic accountant' ORDER BY created_at DESC LIMIT 1`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	closing := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
		VALUES ($1, $2, 'XXXX', $3::date - 400, $3::date, 0, $4)`, closing, w.company, day, user); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM fiscal_closings WHERE id = $1`, closing)
	if st, out := w.call("POST", "/finance/payments/"+locked+"/cancel", map[string]any{"reason": "Synthetic bounce", "date": day, "bounced": true}); st < 400 || st == 422 && strings.Contains(fmt.Sprint(out), "Only a cheque") {
		t.Fatalf("bounce in a closed period: %d %v", st, out)
	}
	if s, b := status(locked); s != "posted" || b || reversals(locked) != 0 {
		t.Fatalf("receipt after the refused closed-period bounce: %s bounced=%v reversals=%d", s, b, reversals(locked))
	}
}

// DUET-FIX 02: a bounced cheque reverses on the bounce date, so the bank reconciliation for any
// day before the bounce still shows the receipt as uncleared, on screen, in the CSV and in the
// summary a saved reconciliation takes. On and after the bounce an uncleared pair drops out
// together; a cheque the bank had already cleared shows its reversal as an uncleared payment
// until the bank shows the return.
func TestBankReconciliationBeforeBounce(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	paid := w.today.AddDate(0, 0, -5)
	if tax.FiscalYear(paid, 4) != w.fy {
		t.Skip("the receipts would fall in another financial year")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT ro.id, r.id, a.id FROM roles ro, resources r, actions a
		 WHERE ro.group_id = (SELECT group_id FROM companies WHERE id = $1) AND ro.code = 'CONACC'
		   AND r.code = 'finance.bank' AND a.code IN ('VIEW', 'DOWNLOAD', 'CREATE', 'EDIT') ON CONFLICT DO NOTHING`, w.company); err != nil {
		t.Fatal(err)
	}
	day := func(d time.Time) string { return d.Format(tax.DateLayout) }
	receive := func(no string) string {
		t.Helper()
		st, out := w.call("POST", "/finance/payments", map[string]any{"kind": "receipt", "branchId": w.branch, "partyId": w.customer, "accountId": w.bank,
			"date": day(paid), "amount": "2500", "mode": "cheque", "instrumentNo": no, "instrumentDate": day(paid), "narration": "Synthetic cheque " + no})
		if st != 201 {
			t.Fatalf("receipt: %d %v", st, out)
		}
		id := out["id"].(string)
		if st, out := w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 1}); st != 200 {
			t.Fatalf("approve: %d %v", st, out)
		}
		return id
	}
	bounceOn := w.today.AddDate(0, 0, -2)
	bounce := func(id string) {
		t.Helper()
		if st, out := w.call("POST", "/finance/payments/"+id+"/cancel", map[string]any{"reason": "Synthetic cheque returned", "date": day(bounceOn), "bounced": true}); st != 204 {
			t.Fatalf("bounce: %d %v", st, out)
		}
	}
	screen := func(asOf time.Time) map[string]any {
		t.Helper()
		st, out := w.call("GET", "/finance/bank?account="+w.bank.String()+"&asOf="+day(asOf), nil)
		if st != 200 {
			t.Fatalf("bank screen: %d %v", st, out)
		}
		return out
	}
	sum := func(out map[string]any, k string) any { return out["summary"].(map[string]any)[k] }
	lines := func(out map[string]any) int { l, _ := out["lines"].([]any); return len(l) }

	// An uncleared cheque that bounces.
	first := receive("100001")
	bounce(first)
	before := screen(bounceOn.AddDate(0, 0, -1))
	if lines(before) != 1 || sum(before, "unclearedReceipts") != "2500.00" || sum(before, "bookBalance") != "2500.00" || sum(before, "bankBalance") != "0.00" {
		t.Fatalf("the day before the bounce: %v", before["summary"])
	}
	if l := before["lines"].([]any)[0].(map[string]any); l["cancelled"] != false {
		t.Fatalf("the receipt reads cancelled before its bounce: %v", l)
	}
	on := screen(bounceOn)
	if lines(on) != 0 || sum(on, "unclearedReceipts") != "0.00" || sum(on, "bookBalance") != "0.00" || sum(on, "bankBalance") != "0.00" {
		t.Fatalf("on the bounce date: %v", on["summary"])
	}
	// The CSV for the day before the bounce lists the receipt too.
	r := httptestCSV(t, w, "/finance/bank/export?account="+w.bank.String()+"&asOf="+day(bounceOn.AddDate(0, 0, -1)))
	if !strings.Contains(r, "100001") || !strings.Contains(r, "2500.00") {
		t.Fatalf("CSV before the bounce misses the receipt:\n%s", r)
	}

	// A cheque the bank had cleared, then bounced.
	second := receive("100002")
	var entry uuid.UUID
	var line int
	if err := pool.QueryRow(ctx, `SELECT l.entry_id, l.line_no FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
		WHERE e.source = 'finance.payment' AND e.source_id = $1 AND e.reversal_of IS NULL AND l.account_id = $2`, second, w.bank).Scan(&entry, &line); err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("PUT", "/finance/bank/clearances", map[string]any{"accountId": w.bank, "lines": []map[string]any{
		{"entryId": entry, "lineNo": line, "clearedOn": day(paid.AddDate(0, 0, 1))}}}); st >= 300 {
		t.Fatalf("clear: %d %v", st, out)
	}
	bounce(second)
	b2 := screen(bounceOn.AddDate(0, 0, -1))
	if sum(b2, "unclearedReceipts") != "2500.00" || sum(b2, "bookBalance") != "5000.00" || sum(b2, "bankBalance") != "2500.00" {
		t.Fatalf("cleared cheque, the day before the bounce: %v", b2["summary"])
	}
	a2 := screen(bounceOn)
	if sum(a2, "unclearedPayments") != "2500.00" || sum(a2, "bookBalance") != "0.00" || sum(a2, "bankBalance") != "2500.00" || lines(a2) != 1 {
		t.Fatalf("cleared cheque on the bounce date: %v", a2["summary"])
	}
}

func httptestCSV(t *testing.T, w *voucherWorld, path string) string {
	t.Helper()
	st, body := w.raw(path)
	if st != 200 {
		t.Fatalf("export %s: %d %s", path, st, body)
	}
	return body
}

// DUET-FIX 03: a refund debits the customer (or credits the supplier) and may name the advance it
// pays back. A ₹1,000 advance less a ₹300 refund leaves ₹700 on the receipt, in the ageing report
// and in the ledger; the same rupees cannot be refunded twice or allocated after being refunded;
// cancelling the refund gives the advance back; the advance cannot be cancelled while a refund
// uses it; an older draft that breaks the rule is refused at approval.
func TestRefundAdvance(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	today := w.today.Format(tax.DateLayout)
	field := func(out map[string]any, key string) string {
		e, _ := out["error"].(map[string]any)
		f, _ := e["fields"].(map[string]any)
		s, _ := f[key].(string)
		return s
	}
	st, out := w.call("POST", "/finance/payments", map[string]any{"kind": "receipt", "branchId": w.branch, "partyId": w.customer, "accountId": w.bank,
		"date": today, "amount": "1000", "mode": "transfer", "instrumentNo": "UTRADV1", "narration": "Synthetic advance"})
	if st != 201 {
		t.Fatalf("advance: %d %v", st, out)
	}
	adv := out["id"].(string)
	if st, out := w.call("POST", "/finance/payments/"+adv+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve advance: %d %v", st, out)
	}
	rf := func(amount string, customerDebit bool, refundOf any, extra ...map[string]any) map[string]any {
		cust := map[string]any{"accountId": w.receivables, "partyId": w.customer}
		bank := map[string]any{"accountId": w.bank}
		if customerDebit {
			cust["debit"], bank["credit"] = amount, amount
		} else {
			cust["credit"], bank["debit"] = amount, amount
		}
		lines := []map[string]any{cust, bank}
		lines = append(lines, extra...)
		return map[string]any{"voucherType": "RF", "branchId": w.branch, "date": today, "narration": "Synthetic advance returned", "lines": lines, "refundOf": refundOf}
	}
	// Direction: a refund to a customer debits them.
	if st, out := w.call("POST", "/finance/journals", rf("300", false, nil)); st != 422 || !strings.Contains(field(out, "lines.0.debit"), "debits their account") {
		t.Fatalf("customer credited on a refund: %d %v", st, out)
	}
	// One party per refund.
	two := rf("300", true, nil, map[string]any{"accountId": w.payables, "partyId": w.supplier, "credit": "50"}, map[string]any{"accountId": w.bank, "debit": "50"})
	if st, out := w.call("POST", "/finance/journals", two); st != 422 || !strings.Contains(field(out, "lines.2.partyId"), "one customer or one supplier") {
		t.Fatalf("refund to two parties: %d %v", st, out)
	}
	// More than the advance holds.
	if st, out := w.call("POST", "/finance/journals", rf("1200", true, adv)); st != 422 || !strings.Contains(field(out, "refundOf"), "not set against bills or refunded") {
		t.Fatalf("refund above the advance: %d %v", st, out)
	}
	// A supplier's payment cannot be the source of a customer refund.
	st, out = w.call("POST", "/finance/payments", map[string]any{"kind": "payment", "branchId": w.branch, "partyId": w.supplier, "accountId": w.bank,
		"date": today, "amount": "400", "mode": "transfer", "instrumentNo": "UTRSUP1", "narration": "Synthetic supplier advance"})
	if st != 201 {
		t.Fatalf("supplier advance: %d %v", st, out)
	}
	supAdv := out["id"].(string)
	w.call("POST", "/finance/payments/"+supAdv+"/approve", map[string]any{"version": 1})
	if st, out := w.call("POST", "/finance/journals", rf("300", true, supAdv)); st != 422 || !strings.Contains(field(out, "refundOf"), "receipt of the same customer") {
		t.Fatalf("customer refund from a supplier payment: %d %v", st, out)
	}
	// ₹300 back out of the ₹1,000 advance.
	st, out = w.call("POST", "/finance/journals", rf("300", true, adv))
	if st != 201 {
		t.Fatalf("refund: %d %v", st, out)
	}
	refundID := out["id"].(string)
	if st, out := w.call("POST", "/finance/journals/"+refundID+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve refund: %d %v", st, out)
	}
	detail := func() map[string]any { _, out := w.call("GET", "/finance/payments/"+adv, nil); return out }
	if d := detail(); d["unallocated"] != "700.00" || d["refunded"] != "300.00" {
		t.Fatalf("advance after the refund: unallocated %v refunded %v", d["unallocated"], d["refunded"])
	}
	ageing := func() string {
		t.Helper()
		st, out := w.call("GET", "/reports/receivable-ageing", nil)
		if st != 200 {
			t.Fatalf("ageing: %d %v", st, out)
		}
		rep, _ := out["report"].(map[string]any)
		if rep == nil {
			rep = out
		}
		rows, _ := rep["rows"].([]any)
		for _, p := range rows {
			m := p.(map[string]any)
			if m["name"] == "Synthetic Mohan Stores" {
				return fmt.Sprint(m["advance"])
			}
		}
		return "absent"
	}
	if got := ageing(); got != "700.00" {
		t.Fatalf("ageing advance after the refund: %s, want 700.00", got)
	}
	var ledgerBal string
	if err := pool.QueryRow(ctx, `SELECT (sum(l.credit) - sum(l.debit))::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
		WHERE e.company_id = $1 AND l.party_type = 'customer' AND l.party_id = $2 AND e.status <> 'draft'`, w.company, w.customer).Scan(&ledgerBal); err != nil {
		t.Fatal(err)
	}
	if ledgerBal != "700.00" {
		t.Fatalf("customer ledger credit balance: %s, want 700.00", ledgerBal)
	}
	// The same rupees cannot be refunded again, and an older draft is checked again at approval.
	if st, out := w.call("POST", "/finance/journals", rf("800", true, adv)); st != 422 || !strings.Contains(field(out, "refundOf"), "₹700") {
		t.Fatalf("second refund above what is left: %d %v", st, out)
	}
	st, out = w.call("POST", "/finance/journals", rf("600", true, adv))
	if st != 201 {
		t.Fatalf("draft refund: %d %v", st, out)
	}
	draft := out["id"].(string)
	if _, err := pool.Exec(ctx, `UPDATE journal_lines SET debit = 800, credit = 0 WHERE entry_id = $1 AND party_type = 'customer'`, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE journal_lines SET credit = 800, debit = 0 WHERE entry_id = $1 AND party_type IS NULL`, draft); err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("POST", "/finance/journals/"+draft+"/approve", map[string]any{"version": 1}); st != 409 || !strings.Contains(fmt.Sprint(out), "not set against bills or refunded") {
		t.Fatalf("approving a draft that would refund too much: %d %v", st, out)
	}
	// An old draft with the customer credited is refused at approval.
	if _, err := pool.Exec(ctx, `UPDATE journal_lines SET credit = debit, debit = 0 WHERE entry_id = $1 AND party_type = 'customer'`, draft); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE journal_lines SET debit = credit, credit = 0 WHERE entry_id = $1 AND party_type IS NULL`, draft); err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("POST", "/finance/journals/"+draft+"/approve", map[string]any{"version": 1}); st != 409 || !strings.Contains(fmt.Sprint(out), "debits their account") {
		t.Fatalf("approving an old wrong-way draft: %d %v", st, out)
	}
	// What is left can be allocated, but not more.
	if st, out := w.call("PUT", "/finance/payments/"+adv+"/allocations", map[string]any{"version": detail()["version"], "allocations": []any{}}); st >= 500 {
		t.Fatalf("allocation call: %d %v", st, out)
	}
	// The advance cannot be cancelled while the refund uses it; cancelling the refund gives it back.
	if st, out := w.call("POST", "/finance/payments/"+adv+"/cancel", map[string]any{"reason": "Synthetic mistake"}); st != 409 || !strings.Contains(fmt.Sprint(out), "Refund vouchers pay back part") {
		t.Fatalf("cancel an advance with a refund: %d %v", st, out)
	}
	if st, out := w.call("POST", "/finance/journals/"+refundID+"/cancel", map[string]any{"reason": "Synthetic refund reversed"}); st >= 300 {
		t.Fatalf("cancel refund: %d %v", st, out)
	}
	if d := detail(); d["unallocated"] != "1000.00" || d["refunded"] != "0.00" {
		t.Fatalf("advance after the refund was cancelled: unallocated %v refunded %v", d["unallocated"], d["refunded"])
	}
	if got := ageing(); got != "1000.00" {
		t.Fatalf("ageing advance after the refund was cancelled: %s", got)
	}
}

// DUET-FIX 06: finance reports and their exports run to today at the latest (Indian time).
func TestFinanceReportDatesNotFuture(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT ro.id, r.id, a.id FROM roles ro, resources r, actions a
		 WHERE ro.group_id = (SELECT group_id FROM companies WHERE id = $1) AND ro.code = 'CONACC'
		   AND r.code IN ('finance.bank', 'reports.finance', 'finance.account', 'finance.journal') AND a.code IN ('VIEW', 'READ', 'DOWNLOAD') ON CONFLICT DO NOTHING`, w.company); err != nil {
		t.Fatal(err)
	}
	today := w.today.Format(tax.DateLayout)
	tomorrow := w.today.AddDate(0, 0, 1).Format(tax.DateLayout)
	paths := map[string]string{
		"trial balance":       "/reports/finance/trial-balance?asOf=%s",
		"trial balance CSV":   "/reports/finance/trial-balance/export?asOf=%s",
		"profit and loss":     "/reports/finance/profit-loss?to=%s",
		"account ledger":      "/finance/accounts/" + w.bank.String() + "/ledger?to=%s",
		"account ledger CSV":  "/finance/accounts/" + w.bank.String() + "/ledger/export?to=%s",
		"bank reconciliation": "/finance/bank?account=" + w.bank.String() + "&asOf=%s",
		"bank CSV":            "/finance/bank/export?account=" + w.bank.String() + "&asOf=%s",
		"day book":            "/finance/day-book?from=%s",
	}
	for name, p := range paths {
		if st, body := w.raw(fmt.Sprintf(p, tomorrow)); st != 422 || !strings.Contains(body, "cannot be in the future") {
			t.Fatalf("%s for tomorrow: %d %s", name, st, body)
		}
		if st, body := w.raw(fmt.Sprintf(p, today)); st != 200 {
			t.Fatalf("%s for today: %d %s", name, st, body)
		}
	}
}
