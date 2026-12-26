package finance_test

// DAYBOOK-01: the Day Book lists every voucher posted on a day or over a period, day by day with
// each day's debit and credit; a switch hides cancelled vouchers and their reversals; documents that
// post nothing show in their own section behind a switch, only of the kinds the person may view.
// Synthetic data only; needs TEST_DATABASE_URL.

import (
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
)

func TestDayBook(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group, company, loc, branch := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tag := strings.ToUpper(group.String()[:3])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic day book group')`, group, "D"+tag)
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
			VALUES ($1, $2, $3, 'Synthetic Day Book', 'Synthetic Day Book', 'INR', 4)`, []any{company, group, "B" + tag}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'DAYBOOKCAT', 'Synthetic')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'DAYSUB', 'Synthetic')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'DAYTYPE', 'Synthetic')`, []any{typ, sub}},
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
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('finance', 'sales', 'purchase')`, company)
	exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'DAY1', 'Synthetic')`, loc, group)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, 'DAY1', 'Synthetic', 'branch')`, branch, company, loc)
	cash, sales, cust := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1000', 'Cash', 'cash_bank', 'asset'), ($3, $2, '4000', 'Sales', 'sales', 'income')`,
		cash, company, sales)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'C0001', 'Synthetic Mohan Stores', '20')`, cust, company)
	users := map[string]uuid.UUID{}
	role := func(code string, perms ...string) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, id, group, code)
		for _, p := range perms {
			res, act, _ := strings.Cut(p, ":")
			exec(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = $2 AND a.code = $3`, id, res, act)
		}
		return id
	}
	user := func(name string, r uuid.UUID) {
		id := uuid.New()
		exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, 'x')`, id, name+"-"+tag+"@example.invalid", "Synthetic "+name)
		exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, r, company)
		users[name] = id
	}
	user("accountant", role("DAYACC", "finance.journal:VIEW", "finance.journal:DOWNLOAD", "sales.order:VIEW"))
	user("clerk", role("DAYCLERK", "sales.order:VIEW"))
	maker := users["accountant"]

	entry := func(no, date, source, status string, amount string, reversalOf *uuid.UUID, party bool) uuid.UUID {
		t.Helper()
		id := uuid.New()
		var src any
		if source != "manual" {
			src = uuid.New()
		}
		var pt, pid any
		if party {
			pt, pid = "customer", cust
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO journal_entries (id, company_id, branch_id, source, source_id, entry_no, entry_date, narration, total, status, reversal_of, created_by, posted_by, posted_at)
				VALUES ($1, $2, $3, $4, $11, $5, $6, 'Synthetic', $7::numeric, $8, $9, $10, $10, now())`,
				[]any{id, company, branch, source, no, date, amount, status, reversalOf, maker, src}},
			{`INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, debit) VALUES ($1, 1, $2, $3, $4, $5, $6, $7::numeric)`,
				[]any{id, company, branch, cash, pt, pid, amount}},
			{`INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, credit) VALUES ($1, 2, $2, $3, $4, $5::numeric)`,
				[]any{id, company, branch, sales, amount}},
		} {
			if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
				t.Fatalf("%v\n%s", err, q.sql)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return id
	}
	entry("SI/1", "2026-12-01", "manual", "posted", "1180.00", nil, true)
	orig := entry("JV/1", "2026-12-01", "manual", "cancelled", "500.00", nil, false)
	entry("JV/2", "2026-12-02", "manual", "posted", "500.00", &orig, false)
	entry("RC/1", "2026-12-02", "manual", "posted", "300.00", nil, true)
	exec(`INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by) VALUES ($1, $2, $3, 'manual', '2026-12-02', 99, 'draft', $4)`,
		uuid.New(), company, branch, maker)
	entry("JV/9", "2026-12-05", "manual", "posted", "70.00", nil, false) // outside the period
	exec(`INSERT INTO orders (id, company_id, branch_id, business_type_id, kind, order_no, order_date, until_date, customer_id, party, place_of_supply, supply_type,
		subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1, $2, $3, $4, 'sales_order', 'SO/1', '2026-12-02', '2026-12-31', $5, '{"name":"Synthetic Mohan Stores"}', '20', 'intra', 900, 0, 0, 0, 0, 900, 'posted', $6)`,
		uuid.New(), company, branch, typ, cust, maker)
	exec(`INSERT INTO orders (id, company_id, branch_id, business_type_id, kind, order_no, order_date, until_date, customer_id, party, place_of_supply, supply_type,
		subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1, $2, $3, $4, 'quotation', 'QT/1', '2026-12-02', '2026-12-31', $5, '{"name":"Synthetic Mohan Stores"}', '20', 'intra', 800, 0, 0, 0, 0, 800, 'posted', $6)`,
		uuid.New(), company, branch, typ, cust, maker)

	engine := authz.NewEngine(pool)
	router := chi.NewRouter()
	router.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	get := func(who, path string) (int, map[string]any, string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/c/"+company.String()+path, nil)
		r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: users[who]}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rep, ok := out["report"].(map[string]any); ok {
			out = rep
		}
		return rec.Code, out, rec.Body.String()
	}
	numbers := func(day map[string]any) []string {
		var n []string
		for _, e := range day["entries"].([]any) {
			n = append(n, e.(map[string]any)["number"].(string))
		}
		return n
	}

	st, out, body := get("accountant", "/finance/day-book?from=2026-12-01&to=2026-12-02")
	if st != 200 {
		t.Fatalf("day book: %d %s", st, body)
	}
	days := out["days"].([]any)
	if len(days) != 2 || out["entries"].(float64) != 4 || out["debit"] != "2480.00" || out["credit"] != "2480.00" {
		t.Fatalf("day book: %s", body)
	}
	d1, d2 := days[0].(map[string]any), days[1].(map[string]any)
	if strings.Join(numbers(d1), ",") != "SI/1,JV/1" || d1["debit"] != "1680.00" || strings.Join(numbers(d2), ",") != "JV/2,RC/1" || d2["credit"] != "800.00" {
		t.Fatalf("days: %s", body)
	}
	si := d1["entries"].([]any)[0].(map[string]any)
	if si["type"] != "Journal voucher" || si["party"] != "Synthetic Mohan Stores" {
		t.Fatalf("entry: %v", si)
	}
	if _, ok := out["orders"]; ok {
		t.Fatal("documents that post nothing shown without the switch")
	}
	t.Log("Day Book 1-2 Dec: 4 vouchers on two days with each day's debit and credit; a cancelled voucher on its day and its reversal on the next; drafts and other days left out")

	_, out, body = get("accountant", "/finance/day-book?from=2026-12-01&to=2026-12-02&hideCancelled=1")
	if out["entries"].(float64) != 2 || out["debit"] != "1480.00" {
		t.Fatalf("hide cancelled: %s", body)
	}

	_, out, body = get("accountant", "/finance/day-book?from=2026-12-02&nonAccounting=1")
	orders := out["orders"].([]any)
	if len(orders) != 1 || orders[0].(map[string]any)["number"] != "SO/1" || out["entries"].(float64) != 2 {
		t.Fatalf("non-accounting: %s", body)
	}
	t.Log("with the switch, the sales order shows in its own section; the quotation does not, because the person may not view quotations")

	if st, _, b := get("clerk", "/finance/day-book"); st != 403 {
		t.Fatalf("day book without the journal right: %d %s", st, b)
	}
	if st, _, b := get("accountant", "/finance/day-book?from=2026-12-05&to=2026-12-01"); st != 422 || !strings.Contains(b, "from") {
		t.Fatalf("reversed period: %d %s", st, b)
	}
	if st, _, b := get("accountant", "/finance/day-book?from=2025-01-01&to=2026-12-01"); st != 422 || !strings.Contains(b, "to") {
		t.Fatalf("more than a year: %d %s", st, b)
	}
	st, _, csv := get("accountant", "/finance/day-book/export?from=2026-12-01&to=2026-12-02&nonAccounting=1")
	if st != 200 || !strings.Contains(csv, "2026-12-01,,Day total,,,,,1680.00,1680.00") || !strings.Contains(csv, "SO/1") || !strings.Contains(csv, "JV/1,Journal voucher,Cancelled") {
		t.Fatalf("export: %d %s", st, csv)
	}
	var audited int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE company_id = $1 AND action = 'finance.day_book_exported'`, company).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("export audit: %d %v", audited, err)
	}

	// DUET-FIX 08: documents that post nothing have their own limit across kinds. At the limit the
	// section is whole; past it the screen says so and the CSV is refused, never cut short silently.
	restore := finance.SetDayBookOrderLimit(1)
	defer restore()
	_, out, body = get("accountant", "/finance/day-book?from=2026-12-02&nonAccounting=1")
	if len(out["orders"].([]any)) != 1 || out["ordersLimited"] == true || out["entries"].(float64) != 2 {
		t.Fatalf("at the limit: %s", body)
	}
	exec(`INSERT INTO orders (id, company_id, branch_id, business_type_id, kind, order_no, order_date, until_date, customer_id, party, place_of_supply, supply_type,
		subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1, $2, $3, $4, 'sales_order', 'SO/2', '2026-12-02', '2026-12-31', $5, '{"name":"Synthetic Mohan Stores"}', '20', 'intra', 100, 0, 0, 0, 0, 100, 'posted', $6)`,
		uuid.New(), company, branch, typ, cust, maker)
	_, out, body = get("accountant", "/finance/day-book?from=2026-12-02&nonAccounting=1")
	if len(out["orders"].([]any)) != 1 || out["ordersLimited"] != true || out["ordersLimit"].(float64) != 1 || out["debit"] != "800.00" {
		t.Fatalf("past the limit: %s", body)
	}
	if st, _, b := get("accountant", "/finance/day-book/export?from=2026-12-02&nonAccounting=1"); st != 422 || !strings.Contains(b, "documents that post nothing") {
		t.Fatalf("export past the limit: %d %s", st, b)
	}
	if st, _, b := get("accountant", "/finance/day-book/export?from=2026-12-02"); st != 200 || strings.Contains(b, "SO/2") {
		t.Fatalf("export without the section: %d %s", st, b)
	}
	t.Log("past the limit on documents that post nothing, the Day Book says so and the CSV is refused; the vouchers and their totals are untouched")
}
