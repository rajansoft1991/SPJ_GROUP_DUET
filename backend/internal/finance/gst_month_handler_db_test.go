package finance_test

// The GST return handler uses the same month rule as gstReturnMonth. These tests call the real
// handler on a throwaway database. They need TEST_DATABASE_URL and are skipped without it.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/finance"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

var gstMigrateOnce sync.Once

func gstPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := testdb.URL(t, "TEST_DATABASE_URL")
	var merr error
	gstMigrateOnce.Do(func() { merr = db.Migrate(url) })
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

func TestGSTHandlerMonth(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group, company, loc, branch, role, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tag := group.String()[:8]
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	code := "G" + strings.ToUpper(tag[:3])
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic GST group')`, group, code)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id)
			VALUES ($1, $2, $3, 'Synthetic GST', 'Synthetic GST', 'INR', 4, '20AAAAA0000A1Z5')`, []any{company, group, "C" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, []any{cat, group, "KATEG_" + strings.ToUpper(tag[:4])}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENER', 'Synthetic sub-category')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADE', 'Synthetic trading')`, []any{typ, sub}},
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
	exec(`INSERT INTO company_modules (company_id, module_id, enabled)
		SELECT $1, id, true FROM modules WHERE code = 'reports'`, company)
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'HO01', 'Synthetic HO', '{"state":"Jharkhand"}')`, loc, group)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin)
		VALUES ($1, $2, $3, 'HO01', 'Synthetic HO', 'branch', '{"state":"Jharkhand"}', '20AAAAA0000A1Z5')`, branch, company, loc)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, group, "GSTVIEW"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.gst' AND a.code IN ('VIEW', 'DOWNLOAD')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic GST', 'x')`, user, "gst"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})

	get := func(query string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+"/reports/gst/"+query, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	today := tax.Today()
	want, _, err := func() (string, time.Time, error) {
		first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		start := first.AddDate(0, -1, 0)
		return start.Format("2006-01"), start, nil
	}()
	if err != nil {
		t.Fatal(err)
	}
	status, body := get("")
	if status != http.StatusOK {
		t.Fatalf("omitted month: %d %v", status, body)
	}
	if body["month"] != want {
		t.Fatalf("omitted month %v, want %s (today %s)", body["month"], want, today.Format("2006-01-02"))
	}

	status, body = get("?month=2026-01")
	if status != http.StatusOK || body["month"] != "2026-01" {
		t.Fatalf("explicit month: %d %v", status, body)
	}

	future := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0).Format("2006-01")
	status, body = get("?month=" + future)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("future month %s: %d %v, want 422", future, status, body)
	}

	status, body = get("?month=March")
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid month: %d %v, want 422", status, body)
	}

	loc2, branch2 := uuid.New(), uuid.New()
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'BR02', 'Synthetic second', '{"state":"Jharkhand"}')`, loc2, group)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin)
		VALUES ($1, $2, $3, 'BR02', 'Synthetic second', 'branch', '{"state":"Jharkhand"}', '20BBBBB0000B1Z5')`, branch2, company, loc2)
	status, body = get("?month=2026-01&state=20")
	if status != http.StatusOK || body["chooseGstin"] != true {
		t.Fatalf("two registrations in one state: %d %v, want a GSTIN choice", status, body)
	}
	status, body = get("?month=2026-01&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusOK || body["gstin"] != "20AAAAA0000A1Z5" || body["chooseGstin"] == true {
		t.Fatalf("selected registration: %d %v", status, body)
	}
	status, body = get("?month=2026-01&state=20&gstin=20CCCCC0000C1Z5")
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown registration: %d %v, want 422", status, body)
	}
	cust := uuid.New()
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'GSTCU', 'Synthetic customer', '20')`, cust, company)
	exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
		place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
		SELECT $1, $2, $3, business_type_id, 'GST/2627/0001', '2026-01-15', '2026-01-15', $4, '{"name":"Synthetic customer"}',
		       '20', 'intra', 1, 0, 0, 0, 0, 1, 'posted', $5, ''
		  FROM company_business_types WHERE company_id = $2 AND is_primary`, uuid.New(), company, branch, cust, user)
	exec(`SET session_replication_role = replica`)
	exec(`UPDATE sales_invoices SET gstin = '' WHERE company_id = $1 AND invoice_no = 'GST/2627/0001'`, company)
	exec(`SET session_replication_role = origin`)
	status, body = get("?month=2026-01&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusOK || body["creditReview"] != true {
		t.Fatalf("unattributed January preview: %d %v, want 200 for review", status, body)
	}
	req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+"/reports/gst/export?return=gstr1&month=2026-01&state=20&gstin=20AAAAA0000A1Z5", nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("unattributed January export: %d %s, want 409", rec.Code, rec.Body.String())
	}
	status, body = get("?month=2026-02&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("unrelated February period: %d %v", status, body)
	}
	req = httptest.NewRequest(http.MethodGet, "/c/"+company.String()+"/reports/gst/export?return=gstr1&month=2026-02&state=20&gstin=20AAAAA0000A1Z5", nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("February GSTR-1 export kept the January hold: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/c/"+company.String()+"/reports/gst/export?return=gstr3b&month=2026-02&state=20&gstin=20AAAAA0000A1Z5", nil)
	req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("February GSTR-3B export: %d %s, want 409 while January credit is unresolved", rec.Code, rec.Body.String())
	}
	exec(`UPDATE branches SET gstin = '20AAAAA0000A1Z5' WHERE id = $1`, branch2)
	status, body = get("?month=2026-01&state=20")
	if status != http.StatusOK || body["creditReview"] != true || body["reviewReason"] == "" {
		t.Fatalf("one registration still does not assign a blank GSTIN: %d %v", status, body)
	}
}
