package finance_test

// CONTRA-01: a contra (CT) is its own voucher for money moved between the company's cash and bank
// accounts, with its own series beside journal vouchers (JV). Synthetic data only; needs
// TEST_DATABASE_URL.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/finance"
	"spjerp/internal/tax"
)

func TestContraVoucher(t *testing.T) {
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
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('finance')`, company)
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
	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'CONACC', 'CONACC')`, role, group)
	for _, a := range []string{"VIEW", "READ", "CREATE", "EDIT", "APPROVE", "DELETE"} {
		exec(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'finance.journal' AND a.code = $2`, role, a)
	}
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'finance.account' AND a.code IN ('VIEW', 'READ')`, role)
	user := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic accountant', 'x')`, user, "contra-"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)

	engine := authz.NewEngine(pool)
	router := chi.NewRouter()
	router.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	call := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "/c/"+company.String()+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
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
	_, out = call("POST", "/finance/journals/"+ct+"/approve", nil)
	if out["number"] != "KON1/CT/"+fy+"/0001" {
		t.Fatalf("contra number: %v", out)
	}
	_, out = call("POST", "/finance/journals/"+jv+"/approve", nil)
	if out["number"] != "KON1/JV/"+fy+"/0001" {
		t.Fatalf("journal number: %v", out)
	}
	t.Logf("contra numbered KON1/CT/%s/0001 and journal KON1/JV/%s/0001: separate series", fy, fy)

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
	if got := numbers("contra"); len(got) != 1 || !strings.Contains(got[0], "/CT/") {
		t.Fatalf("contra filter: %v", got)
	}
	if got := numbers("manual"); len(got) != 1 || !strings.Contains(got[0], "/JV/") {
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
