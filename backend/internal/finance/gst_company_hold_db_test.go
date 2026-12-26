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

func TestGSTCompanyPeriodHoldIgnoresBranchLimit(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group := uuid.New()
	companyA, companyB := uuid.New(), uuid.New()
	locMH, locJH, locB := uuid.New(), uuid.New(), uuid.New()
	brMH, brJH, brB := uuid.New(), uuid.New(), uuid.New()
	roleWide, roleLimit, userWide, userLimit, userB := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	custA, custB, item := uuid.New(), uuid.New(), uuid.New()
	tag := group.String()[:8]
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic company hold group')`, group, "K"+strings.ToUpper(tag[:3]))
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
			VALUES ($1, $2, $3, 'Synthetic hold A', 'Synthetic hold A', 'INR', 4, '27AAAAA0000A1Z5')`, []any{companyA, group, "A" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id)
			VALUES ($1, $2, $3, 'Synthetic hold B', 'Synthetic hold B', 'INR', 4, '27BBBBB0000B1Z5')`, []any{companyB, group, "B" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, []any{cat, group, "KHOLD_" + strings.ToUpper(tag[:4])}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENER', 'Synthetic sub-category')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADE', 'Synthetic trading')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true), ($3, $2, true)`, []any{companyA, typ, companyB}},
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
		SELECT c.id, m.id, true FROM companies c, modules m WHERE c.id IN ($1, $2) AND m.code = 'reports'`, companyA, companyB)
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES
		($1, $2, 'HMH1', 'Mumbai', '{"state":"Maharashtra"}'),
		($3, $2, 'HJH1', 'Ranchi', '{"state":"Jharkhand"}'),
		($4, $2, 'HMB1', 'Mumbai B', '{"state":"Maharashtra"}')`, locMH, group, locJH, locB)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES
		($1, $2, $3, 'HMH1', 'Mumbai', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5'),
		($4, $2, $5, 'HJH1', 'Ranchi', 'branch', '{"state":"Jharkhand"}', '20AAAAA0000A1Z5'),
		($6, $7, $8, 'HMB1', 'Mumbai B', 'branch', '{"state":"Maharashtra"}', '27BBBBB0000B1Z5')`,
		brMH, companyA, locMH, brJH, locJH, brB, companyB, locB)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3), ($4, $2, $5, $5)`,
		roleWide, group, "GSTWIDE"+tag, roleLimit, "GSTLIM"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT r.id, res.id, a.id FROM roles r, resources res, actions a
		 WHERE r.id IN ($1, $2) AND res.code = 'reports.gst' AND a.code IN ('VIEW', 'DOWNLOAD')`, roleWide, roleLimit)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES
		($1, $2, 'Synthetic wide', 'x'), ($3, $4, 'Synthetic limited', 'x'), ($5, $6, 'Synthetic other', 'x')`,
		userWide, "wide"+tag+"@example.invalid", userLimit, "limit"+tag+"@example.invalid", userB, "other"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES
		($1, $2, $3, $4), ($5, $6, $7, $8)`,
		uuid.New(), userWide, roleWide, companyA, uuid.New(), userB, roleWide, companyB)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`,
		uuid.New(), userLimit, roleLimit, brMH)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES
		($1, $2, 'HCUA', 'Synthetic customer A', '27'),
		($3, $4, 'HCUB', 'Synthetic customer B', '27')`, custA, companyA, custB, companyB)
	exec(`INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES
		($1, $2, 'HITM', 'Hold item', '7306', 'NOS', 18)`, item, companyA)

	addInvoice := func(company, branch, cust, user uuid.UUID, no, date, gstin, taxable string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
			SELECT $1, $2, $3, business_type_id, $4, $5::date, $5::date, $6, '{"name":"Synthetic customer"}',
			       '27', 'intra', $7::numeric, 0, 0, 0, 0, $7::numeric, 'posted', $8, $9
			  FROM company_business_types WHERE company_id = $2 AND is_primary`,
			id, company, branch, no, date, cust, taxable, user, gstin)
		if gstin == "" {
			exec(`SET session_replication_role = replica`)
			exec(`UPDATE sales_invoices SET gstin = '' WHERE id = $1`, id)
			exec(`SET session_replication_role = origin`)
		}
		return id
	}
	addInvoice(companyA, brMH, custA, userWide, "HMH1/2627/0001", "2026-02-10", "27AAAAA0000A1Z5", "1000")
	addInvoice(companyA, brMH, custA, userWide, "HMH1/2627/0002", "2026-03-10", "27AAAAA0000A1Z5", "800")
	blank := addInvoice(companyA, brJH, custA, userWide, "HJH1/2627/0001", "2026-03-12", "", "500")
	addInvoice(companyB, brB, custB, userB, "HMB1/2627/0001", "2026-03-11", "27BBBBB0000B1Z5", "300")
	exec(`INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, gst_rate, taxable, cgst, sgst, igst, total)
		SELECT i.id, 1, i.company_id, $1, 'Hold item', '7306', 1, 'NOS', i.subtotal, 18, i.subtotal, 0, 0, 0, i.total
		  FROM sales_invoices i WHERE i.company_id = $2 AND i.invoice_no = 'HMH1/2627/0002'`, item, companyA)

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	call := func(company, user uuid.UUID, path string) (int, map[string]any, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out, rec.Body.String()
	}
	holdMessage := "Some posted documents or opening credit in this company and period have no saved issuing GSTIN."

	for _, who := range []struct {
		name string
		user uuid.UUID
	}{{"company-wide", userWide}, {"branch-limited", userLimit}} {
		status, body, raw := call(companyA, who.user, "/reports/gst?month=2026-03&state=27")
		if status != http.StatusOK || body["creditReview"] != true {
			t.Fatalf("%s March preview: %d %s", who.name, status, raw)
		}
		reason, _ := body["reviewReason"].(string)
		if !strings.Contains(reason, holdMessage) || strings.Contains(raw, blank.String()) {
			t.Fatalf("%s March preview: %s", who.name, raw)
		}
		// DUET-FIX round 4 (Rajan): the held document is listed as far as branch rights allow. The
		// company-wide user sees its number; the branch-limited user sees only that one more
		// document at another branch holds the period.
		if who.name == "branch-limited" && strings.Contains(raw, "HJH1/2627/0001") {
			t.Fatalf("%s March preview leaked voucher details: %s", who.name, raw)
		}
		if who.name == "company-wide" && !strings.Contains(raw, "HJH1/2627/0001") {
			t.Fatalf("%s March preview does not list the held document: %s", who.name, raw)
		}
		if who.name == "branch-limited" && !strings.Contains(raw, "1 more document") {
			t.Fatalf("%s March preview does not count the held document: %s", who.name, raw)
		}
		gstr1, _ := body["gstr1"].(map[string]any)
		summary, _ := gstr1["summary"].(map[string]any)
		b2cs, _ := summary["b2cs"].(map[string]any)
		if taxable, _ := b2cs["taxable"].(string); taxable == "500.00" || taxable == "1300.00" {
			t.Fatalf("%s March preview included the other branch voucher: %v", who.name, body["gstr1"])
		}
		for _, path := range []string{
			"/reports/gst/export?return=gstr1&month=2026-03&state=27",
			"/reports/gst/export?return=gstr1&format=json&month=2026-03&state=27",
			"/reports/gst/export?return=gstr3b&month=2026-03&state=27",
		} {
			status, _, raw = call(companyA, who.user, path)
			if status != http.StatusConflict || !strings.Contains(raw, "gstin_unattributed") || strings.Contains(raw, "HJH1/2627/0001") {
				t.Fatalf("%s March export %s: %d %s", who.name, path, status, raw)
			}
		}
		status, _, raw = call(companyA, who.user, "/reports/gst/export?return=gstr1&month=2026-02&state=27")
		if status != http.StatusOK || !strings.Contains(raw, "GSTR-1") {
			t.Fatalf("%s clean February export: %d %s", who.name, status, raw)
		}
	}

	status, _, raw := call(companyB, userB, "/reports/gst/export?return=gstr1&month=2026-03&state=27")
	if status != http.StatusOK || !strings.Contains(raw, "GSTR-1") {
		t.Fatalf("other company March export: %d %s", status, raw)
	}
	status, _, raw = call(companyA, userLimit, "/reports/gst?month=2026-03&state=20")
	if status != http.StatusForbidden {
		t.Fatalf("branch-limited user opened the other state: %d %s", status, raw)
	}
}
