package finance_test

import (
	"context"
	"encoding/json"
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

func TestGSTOpeningCreditCarryForwardHold(t *testing.T) {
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
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic opening hold group')`, group, "H"+strings.ToUpper(tag[:3]))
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
			VALUES ($1, $2, $3, 'Synthetic opening hold', 'Synthetic opening hold', 'INR', 4, '20AAAAA0000A1Z5')`, []any{company, group, "F" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, []any{cat, group, "KHOLD_" + strings.ToUpper(tag[:4])}},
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
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, group, "GSTHOLD"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.gst' AND a.code IN ('VIEW', 'DOWNLOAD')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic opening hold', 'x')`, user, "gsthold"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)

	cust := uuid.New()
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'GSTHD', 'Synthetic customer', '20')`, cust, company)
	exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
		place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
		SELECT $1, $2, $3, business_type_id, 'GST/2627/0101', '2026-01-15', '2026-01-15', $4, '{"name":"Synthetic customer"}',
		       '20', 'intra', 1, 0, 0, 0, 0, 1, 'posted', $5, ''
		  FROM company_business_types WHERE company_id = $2 AND is_primary`, uuid.New(), company, branch, cust, user)
	exec(`SET session_replication_role = replica`)
	exec(`UPDATE sales_invoices SET gstin = '' WHERE company_id = $1 AND invoice_no = 'GST/2627/0101'`, company)
	exec(`SET session_replication_role = origin`)
	exec(`INSERT INTO gst_credit_opening (company_id, state_code, gstin, from_month, igst, cgst, sgst, updated_by)
		VALUES ($1, '20', '20AAAAA0000A1Z5', '2026-02-01', 10, 0, 0, $2)`, company, user)

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	call := func(path string) (int, map[string]any, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out, rec.Body.String()
	}
	money := func(body map[string]any, path ...string) string {
		t.Helper()
		var cur any = body
		for _, p := range path {
			m, _ := cur.(map[string]any)
			cur = m[p]
		}
		s, _ := cur.(string)
		return s
	}

	status, body, raw := call("/reports/gst?month=2026-02&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusOK || body["creditReview"] == true {
		t.Fatalf("February preview with opening credit: %d %s", status, raw)
	}
	if money(body, "gstr3b", "broughtForward", "igst") != "10.00" {
		t.Fatalf("February opening credit: %v", body["gstr3b"])
	}
	status, _, raw = call("/reports/gst/export?return=gstr1&month=2026-02&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("February GSTR-1 after January unresolved voucher: %d %s", status, raw)
	}
	status, _, raw = call("/reports/gst/export?return=gstr3b&month=2026-02&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("February GSTR-3B held by a voucher before opening credit: %d %s", status, raw)
	}

	exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
		place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
		SELECT $1, $2, $3, business_type_id, 'GST/2627/0102', '2026-02-18', '2026-02-18', $4, '{"name":"Synthetic customer"}',
		       '20', 'intra', 1, 0, 0, 0, 0, 1, 'posted', $5, ''
		  FROM company_business_types WHERE company_id = $2 AND is_primary`, uuid.New(), company, branch, cust, user)
	exec(`SET session_replication_role = replica`)
	exec(`UPDATE sales_invoices SET gstin = '' WHERE company_id = $1 AND invoice_no = 'GST/2627/0102'`, company)
	exec(`SET session_replication_role = origin`)

	status, _, raw = call("/reports/gst/export?return=gstr1&month=2026-03&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("March GSTR-1 kept a February credit hold: %d %s", status, raw)
	}
	status, _, raw = call("/reports/gst/export?return=gstr3b&month=2026-03&state=20&gstin=20AAAAA0000A1Z5")
	if status != http.StatusConflict {
		t.Fatalf("March GSTR-3B after unresolved voucher following opening credit: %d %s, want 409", status, raw)
	}
}
