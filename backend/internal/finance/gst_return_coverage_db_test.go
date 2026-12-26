package finance_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/finance"
)

// GSTR-1 covers the chosen GSTIN and filing month. GSTR-3B also covers the carry-forward
// window from that GSTIN's opening credit. A user who can file March GSTR-1 is refused
// March GSTR-3B when a February branch in that window is outside their right. The
// company-period hold still stops both exports.
func TestGSTReturnBranchCoverageFollowsEachReturn(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group, company := uuid.New(), uuid.New()
	locM, locP, locR := uuid.New(), uuid.New(), uuid.New()
	brM, brP, brR := uuid.New(), uuid.New(), uuid.New()
	role, user, limited := uuid.New(), uuid.New(), uuid.New()
	cust := uuid.New()
	tag := group.String()[:8]
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic GST coverage group')`, group, "C"+strings.ToUpper(tag[:3]))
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
			VALUES ($1, $2, $3, 'Synthetic GST coverage', 'Synthetic GST coverage', 'INR', 4, '27AAAAA0000A1Z5')`, []any{company, group, "C" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, []any{cat, group, "KCOV_" + strings.ToUpper(tag[:4])}},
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
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'reports'`, company)
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES
		($1, $2, 'CMB1', 'Mumbai', '{"state":"Maharashtra"}'),
		($3, $2, 'CPN1', 'Pune', '{"state":"Maharashtra"}'),
		($4, $2, 'CRN1', 'Ranchi', '{"state":"Jharkhand"}')`, locM, group, locP, locR)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES
		($1, $2, $3, 'CMB1', 'Mumbai', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5'),
		($4, $2, $5, 'CPN1', 'Pune', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5'),
		($6, $2, $7, 'CRN1', 'Ranchi', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5')`,
		brM, company, locM, brP, locP, brR, locR)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, group, "GSTCOV"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.gst' AND a.code IN ('VIEW', 'DOWNLOAD')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES
		($1, $2, 'Synthetic coverage', 'x'), ($3, $4, 'Synthetic coverage limited', 'x')`,
		user, "cov"+tag+"@example.invalid", limited, "covlim"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4), ($5, $2, $3, $6)`,
		uuid.New(), limited, role, brM, uuid.New(), brP)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'COVCU', 'Synthetic customer', '27')`, cust, company)

	invoice := func(branch uuid.UUID, no, date, gstin string) {
		t.Helper()
		exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
			SELECT $1, $2, $3, business_type_id, $4, $5::date, $5::date, $6, '{"name":"Synthetic customer","stateCode":"27"}',
			       '27', 'intra', 100, 9, 9, 0, 0, 118, 'posted', $7, $8
			  FROM company_business_types WHERE company_id = $2 AND is_primary`,
			uuid.New(), company, branch, no, date, cust, user, gstin)
		if gstin == "" {
			exec(`SET session_replication_role = replica`)
			exec(`UPDATE sales_invoices SET gstin = '' WHERE company_id = $1 AND invoice_no = $2`, company, no)
			exec(`SET session_replication_role = origin`)
		}
	}

	invoice(brR, "CRN1/2627/0001", "2026-02-11", "27AAAAA0000A1Z5")
	exec(`UPDATE branches SET address = '{"state":"Jharkhand"}', gstin = '20AAAAA0000A1Z5' WHERE id = $1`, brR)
	exec(`INSERT INTO gst_credit_opening (company_id, state_code, gstin, from_month, igst, cgst, sgst, updated_by)
		VALUES ($1, '27', '27AAAAA0000A1Z5', '2026-02-01', 10, 0, 0, $2)`, company, user)
	invoice(brM, "CMB1/2627/0001", "2026-03-10", "27AAAAA0000A1Z5")

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	call := func(who uuid.UUID, path string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: who}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	status, raw := call(limited, "/reports/gst/export?return=gstr1&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || !strings.Contains(raw, "GSTR-1") {
		t.Fatalf("March GSTR-1 blocked by a February branch outside its calculation: %d %s", status, raw)
	}
	status, raw = call(limited, "/reports/gst/export?return=gstr1&format=json&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || !strings.Contains(raw, "27AAAAA0000A1Z5") {
		t.Fatalf("March GSTR-1 JSON blocked by a February branch outside its calculation: %d %s", status, raw)
	}
	status, raw = call(limited, "/reports/gst/export?return=gstr3b&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusForbidden {
		t.Fatalf("March GSTR-3B ignored the February branch in its carry-forward window: %d %s", status, raw)
	}
	status, raw = call(user, "/reports/gst/export?return=gstr3b&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || !strings.Contains(raw, "GSTR-3B") {
		t.Fatalf("March GSTR-3B for a user who covers the February branch: %d %s", status, raw)
	}

	invoice(brP, "CPN1/2627/0001", "2026-03-18", "")
	status, raw = call(limited, "/reports/gst/export?return=gstr1&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusConflict {
		t.Fatalf("March GSTR-1 skipped the company-period hold: %d %s", status, raw)
	}
	status, raw = call(user, "/reports/gst/export?return=gstr3b&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusConflict {
		t.Fatalf("March GSTR-3B skipped the company-period hold: %d %s", status, raw)
	}
}
