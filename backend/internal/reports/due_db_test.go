package reports_test

// AGEING-01 database tests: receivable and payable ageing from the due date, in the default or
// view-only buckets, with advances apart and nothing netted between customers and suppliers.
// Synthetic data only; needs TEST_DATABASE_URL.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/reports"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

var migrateOnce sync.Once

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := testdb.URL(t, "TEST_DATABASE_URL")
	var merr error
	migrateOnce.Do(func() { merr = db.Migrate(url) })
	if merr != nil {
		t.Fatal(merr)
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type dueWorld struct {
	t        *testing.T
	pool     *pgxpool.Pool
	router   http.Handler
	company  uuid.UUID
	branch   uuid.UUID
	typ      uuid.UUID
	account  uuid.UUID
	maker    uuid.UUID
	users    map[string]uuid.UUID
	customer uuid.UUID
	supplier uuid.UUID
}

func (w *dueWorld) sql(q string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), q, args...); err != nil {
		w.t.Fatalf("%v\n%s", err, q)
	}
}

func freeCode(t *testing.T, pool *pgxpool.Pool, table, prefix string) string {
	t.Helper()
	for range 200 {
		c := prefix + strings.ToUpper(uuid.NewString()[:4-len(prefix)])
		var taken bool
		if err := pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE upper(code) = $1)`, c).Scan(&taken); err != nil {
			t.Fatal(err)
		}
		if !taken && !strings.ContainsAny(c, "-") {
			return c
		}
	}
	t.Fatal("no free code")
	return ""
}

func newDueWorld(t *testing.T) *dueWorld {
	t.Helper()
	pool := testPool(t)
	ctx := context.Background()
	w := &dueWorld{t: t, pool: pool, company: uuid.New(), branch: uuid.New(), typ: uuid.New(), account: uuid.New(), maker: uuid.New(),
		users: map[string]uuid.UUID{}, customer: uuid.New(), supplier: uuid.New()}
	group, cat, sub, loc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	w.sql(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic ageing group')`, group, freeCode(t, pool, "company_groups", "T"))
	w.sql(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'AGECAT', 'Synthetic')`, cat, group)
	w.sql(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'AGESUB', 'Synthetic')`, sub, cat)
	w.sql(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'AGETYPE', 'Synthetic')`, w.typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
		VALUES ($1, $2, $3, 'Synthetic Ageing', 'Synthetic Ageing', 'INR', 4)`, w.company, group, freeCode(t, pool, "companies", "A")); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, w.company, w.typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	w.sql(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('sales', 'purchase', 'finance', 'reports')`, w.company)
	w.sql(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'AGE1', 'Synthetic')`, loc, group)
	w.sql(`INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, 'AGE1', 'Synthetic', 'branch')`, w.branch, w.company, loc)
	w.sql(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic maker', 'x')`, w.maker, "maker-"+w.company.String()[:8]+"@example.invalid")
	w.sql(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1000', 'Synthetic bank', 'cash_bank', 'asset')`, w.account, w.company)
	w.sql(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'C0001', 'Synthetic Ravi Traders', '20')`, w.customer, w.company)
	w.sql(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'S0001', 'Synthetic Ravi Traders', '20')`, w.supplier, w.company)
	role := func(code string, perms ...string) uuid.UUID {
		id := uuid.New()
		w.sql(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, id, group, code)
		for _, p := range perms {
			res, act, _ := strings.Cut(p, ":")
			w.sql(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = $2 AND a.code = $3`, id, res, act)
		}
		return id
	}
	user := func(name string, r uuid.UUID) {
		id := uuid.New()
		w.sql(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, 'x')`, id, name+"-"+w.company.String()[:8]+"@example.invalid", "Synthetic "+name)
		w.sql(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, r, w.company)
		w.users[name] = id
	}
	user("sales", role("AGESALES", "reports.sales:VIEW", "reports.sales:DOWNLOAD"))
	user("purchase", role("AGEPURCH", "reports.purchase:VIEW"))
	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		reports.NewHandler(pool).Routes(r)
	})
	w.router = r
	return w
}

// ago is the day n days before today in India, as the report counts it (negative: in the future).
func ago(n int) string { return tax.Today().AddDate(0, 0, -n).Format(tax.DateLayout) }

// invoice adds an approved sales invoice (or purchase bill) dated and due days ago, with settled
// already paid or credited.
func (w *dueWorld) invoice(table string, billAgo, dueAgo int, total, settled string) uuid.UUID {
	w.t.Helper()
	id := uuid.New()
	if table == "sales_invoices" {
		w.sql(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, amount_paid, status, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::date, $7::date, $8, '{"name":"Synthetic Ravi Traders"}', '20', 'intra',
			        $9, 0, 0, 0, 0, $9, $10, 'posted', $11)`,
			id, w.company, w.branch, w.typ, "INV/"+id.String()[:6], ago(billAgo), ago(dueAgo), w.customer, total, settled, w.maker)
	} else {
		w.sql(`INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, due_date, supplier_id, supplier,
			supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total,
			amount_paid, status, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::date, $7::date, $8, '{"name":"Synthetic Ravi Traders"}', $5, $6::date,
			        '2026-27', '20', 'intra', $9, 0, 0, 0, 0, $9, $10, 'posted', $11)`,
			id, w.company, w.branch, w.typ, "BIL/"+id.String()[:6], ago(billAgo), ago(dueAgo), w.supplier, total, settled, w.maker)
	}
	return id
}

// payment adds an approved receipt or payment, set against doc for allocated.
func (w *dueWorld) payment(kind, partyType string, party uuid.UUID, amount string, doc uuid.UUID, docType, allocated string) {
	w.t.Helper()
	id := uuid.New()
	w.sql(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_date, amount, mode, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, 'Synthetic Ravi Traders', $7, $10::date, $8, 'cash', 'posted', $9)`,
		id, w.company, w.branch, kind, partyType, party, w.account, amount, w.maker, ago(0))
	if doc != uuid.Nil {
		w.sql(`INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1, $2, $3, $4, $5)`, id, w.company, docType, doc, allocated)
	}
}

func (w *dueWorld) get(user, path string) (int, map[string]any, string) {
	w.t.Helper()
	r := httptest.NewRequest("GET", "/c/"+w.company.String()+path, nil)
	r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: w.users[user]}))
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, r)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if r, ok := out["report"].(map[string]any); ok {
		out = r
	}
	return rec.Code, out, rec.Body.String()
}

func amounts(t *testing.T, row map[string]any) []string {
	t.Helper()
	var out []string
	for _, a := range row["amounts"].([]any) {
		out = append(out, a.(string))
	}
	return out
}

func TestReceivableAndPayableAgeing(t *testing.T) {
	w := newDueWorld(t)
	// Receivables of one customer, overdue by: not due (due in 5 days), 15, 16, 30, 180, 181 days.
	w.invoice("sales_invoices", 10, -5, "100.00", "0")
	w.invoice("sales_invoices", 45, 15, "200.00", "0")
	part := w.invoice("sales_invoices", 46, 16, "300.00", "0")
	w.invoice("sales_invoices", 60, 30, "400.00", "0")
	w.invoice("sales_invoices", 200, 180, "500.00", "0")
	w.invoice("sales_invoices", 210, 181, "600.00", "0")
	w.invoice("sales_invoices", 30, 20, "50.00", "50.00") // settled, not open
	// The 16-day invoice is part paid by a receipt of 450: 100 against it, 350 left as advance.
	w.sql(`UPDATE sales_invoices SET amount_paid = 100 WHERE id = $1`, part)
	w.payment("receipt", "customer", w.customer, "450.00", part, "sales.invoice", "100.00")
	// The same name as a supplier: one bill overdue 40 days, paid nothing; an unallocated payment of 70.
	w.invoice("purchase_bills", 70, 40, "900.00", "0")
	w.payment("payment", "supplier", w.supplier, "70.00", uuid.Nil, "", "")

	st, out, body := w.get("sales", "/reports/receivable-ageing")
	if st != 200 {
		t.Fatalf("receivable ageing: %d %s", st, body)
	}
	var labels []string
	for _, b := range out["buckets"].([]any) {
		labels = append(labels, b.(map[string]any)["label"].(string))
	}
	if strings.Join(labels, ",") != "1-15 days,16-30 days,31-45 days,46-60 days,61-90 days,91-180 days,181+ days" || out["defaultBuckets"] != true {
		t.Fatalf("default buckets: %v %v", labels, out["defaultBuckets"])
	}
	if out["asOf"] != tax.Today().Format(tax.DateLayout) {
		t.Fatalf("as on %v", out["asOf"])
	}
	rows := out["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows: %s", body)
	}
	row := rows[0].(map[string]any)
	if got := strings.Join(amounts(t, row), ","); got != "200.00,600.00,0.00,0.00,0.00,500.00,600.00" {
		t.Fatalf("buckets: %s", got)
	}
	if row["notDue"] != "100.00" || row["total"] != "2000.00" || row["advance"] != "350.00" || row["bills"].(float64) != 6 || row["code"] != "C0001" {
		t.Fatalf("row: %v", row)
	}
	t.Log("receivable: 15 days in 1-15, 16 and 30 in 16-30, 180 in 91-180, 181 in 181+, a bill due in 5 days not due; 350 of a receipt left as advance; the settled invoice left out")

	// View-only buckets: 10,20 (1-10, 11-20, 21+); not saved, so the next request is the default again.
	st, out, body = w.get("sales", "/reports/receivable-ageing?buckets=10,20")
	if st != 200 || out["defaultBuckets"] != false {
		t.Fatalf("manual buckets: %d %s", st, body)
	}
	if got := strings.Join(amounts(t, out["rows"].([]any)[0].(map[string]any)), ","); got != "0.00,400.00,1500.00" {
		t.Fatalf("manual buckets: %s", got)
	}
	if _, out, _ = w.get("sales", "/reports/receivable-ageing"); out["defaultBuckets"] != true || len(out["buckets"].([]any)) != 7 {
		t.Fatal("manual buckets were kept")
	}
	for _, bad := range []string{"0,10", "20,10", "10,10", "a", "1,2,3,4,5,6,7,8,9,10", "4000"} {
		if st, _, b := w.get("sales", "/reports/receivable-ageing?buckets="+bad); st != 422 || !strings.Contains(b, "buckets") {
			t.Fatalf("buckets %q: %d %s", bad, st, b)
		}
	}
	if st, out, b := w.get("sales", "/reports/receivable-ageing?asOf=2020-01-01"); st != 200 || out["asOf"] != "2020-01-01" {
		t.Fatalf("earlier as-on date: %d %s", st, b)
	}
	if st, _, b := w.get("sales", "/reports/receivable-ageing?asOf="+ago(-1)); st != 422 || !strings.Contains(b, "asOf") {
		t.Fatalf("future as-on date: %d %s", st, b)
	}
	t.Log("view-only buckets 10,20 regroup the same bills; the next request shows the default; buckets with a gap, overlap, zero, words, too many or past 3650 days are refused")

	// Bill-wise detail of the customer, oldest due first.
	st, out, body = w.get("sales", "/reports/receivable-ageing?party="+w.customer.String())
	if st != 200 {
		t.Fatalf("bills: %d %s", st, body)
	}
	bills := out["bills"].([]any)
	if len(bills) != 6 || bills[0].(map[string]any)["days"].(float64) != 181 || bills[0].(map[string]any)["bucket"].(float64) != 6 ||
		bills[5].(map[string]any)["bucket"].(float64) != -1 {
		t.Fatalf("bills: %s", body)
	}
	b16 := bills[3].(map[string]any)
	if b16["days"].(float64) != 16 || b16["balance"] != "200.00" || b16["settled"] != "100.00" {
		t.Fatalf("part-paid bill: %v", b16)
	}

	// Payables are their own report: the supplier of the same name is not netted with the customer.
	if st, _, b := w.get("sales", "/reports/payable-ageing"); st != 403 {
		t.Fatalf("payable ageing without the purchase report right: %d %s", st, b)
	}
	st, out, body = w.get("purchase", "/reports/payable-ageing")
	if st != 200 {
		t.Fatalf("payable ageing: %d %s", st, body)
	}
	prow := out["rows"].([]any)[0].(map[string]any)
	if got := strings.Join(amounts(t, prow), ","); got != "0.00,0.00,900.00,0.00,0.00,0.00,0.00" || prow["advance"] != "70.00" || prow["code"] != "S0001" {
		t.Fatalf("payable row: %v", prow)
	}
	t.Log("payable: the supplier's 900 bill 40 days overdue in 31-45 and its 70 advance, apart from the customer's; the payable report needs the purchase report right")

	// Export: same figures, bucket note, needs download.
	if st, _, _ := w.get("purchase", "/reports/payable-ageing/export"); st != 403 {
		t.Fatalf("export without download: %d", st)
	}
	st, _, csv := w.get("sales", "/reports/receivable-ageing/export?buckets=10,20")
	if st != 200 || !strings.Contains(csv, "Buckets set for this view, not the default") || !strings.Contains(csv, "C0001,Synthetic Ravi Traders,6,100.00,0.00,400.00,1500.00,2000.00,350.00") {
		t.Fatalf("export: %d %s", st, csv)
	}
	var audited int
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE company_id = $1 AND action = 'reports.exported'`, w.company).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("export audit: %d %v", audited, err)
	}
}

// TestAgeingAsOfIgnoresLaterReceipt: a receipt dated today does not change yesterday's open balance.
func TestAgeingAsOfIgnoresLaterReceipt(t *testing.T) {
	w := newDueWorld(t)
	inv := w.invoice("sales_invoices", 10, 5, "300.00", "0")
	w.payment("receipt", "customer", w.customer, "100.00", inv, "sales.invoice", "100.00")
	w.sql(`UPDATE sales_invoices SET amount_paid = 100 WHERE id = $1`, inv)
	var pay uuid.UUID
	if err := w.pool.QueryRow(context.Background(), `SELECT id FROM payments WHERE company_id = $1`, w.company).Scan(&pay); err != nil {
		t.Fatal(err)
	}
	w.sql(`INSERT INTO payment_allocation_events (company_id, payment_id, doc_type, doc_id, amount, direction, effective_on)
		VALUES ($1, $2, 'sales.invoice', $3, 100, 1, $4::date)`, w.company, pay, inv, ago(0))

	st, out, body := w.get("sales", "/reports/receivable-ageing?asOf="+ago(1)+"&party="+w.customer.String())
	if st != 200 {
		t.Fatalf("yesterday: %d %s", st, body)
	}
	bills := out["bills"].([]any)
	if len(bills) != 1 || bills[0].(map[string]any)["balance"] != "300.00" {
		t.Fatalf("yesterday balance: %s", body)
	}
	st, out, body = w.get("sales", "/reports/receivable-ageing?party="+w.customer.String())
	if st != 200 {
		t.Fatalf("today: %d %s", st, body)
	}
	bills = out["bills"].([]any)
	if len(bills) != 1 || bills[0].(map[string]any)["balance"] != "200.00" {
		t.Fatalf("today balance: %s", body)
	}
}
