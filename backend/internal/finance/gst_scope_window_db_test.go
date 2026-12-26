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

// GST scope and carry-forward must use the filing period and the actual carry-forward window.
// A former branch or a malformed saved GSTIN outside that window must not change selection or
// permissions. Inside the window, a malformed saved GSTIN and an inward transfer judged by its
// receipt date hold GSTR-3B the same way the filing period holds a final return. An unresolved
// entry before a valid opening credit does not hold the later return.
func TestGSTScopeWindowAndCarryForward(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group, company := uuid.New(), uuid.New()
	locM, locP, locR := uuid.New(), uuid.New(), uuid.New()
	brM, brP, brR := uuid.New(), uuid.New(), uuid.New()
	role, user, limited := uuid.New(), uuid.New(), uuid.New()
	cust, item := uuid.New(), uuid.New()
	tag := group.String()[:8]
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic GST window group')`, group, "W"+strings.ToUpper(tag[:3]))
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
			VALUES ($1, $2, $3, 'Synthetic GST window', 'Synthetic GST window', 'INR', 4, '27AAAAA0000A1Z5')`, []any{company, group, "W" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, []any{cat, group, "KWIN_" + strings.ToUpper(tag[:4])}},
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
		($1, $2, 'WMB1', 'Mumbai', '{"state":"Maharashtra"}'),
		($3, $2, 'WPN1', 'Pune', '{"state":"Maharashtra"}'),
		($4, $2, 'WRN1', 'Ranchi', '{"state":"Jharkhand"}')`, locM, group, locP, locR)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES
		($1, $2, $3, 'WMB1', 'Mumbai', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5'),
		($4, $2, $5, 'WPN1', 'Pune', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5'),
		($6, $2, $7, 'WRN1', 'Ranchi', 'branch', '{"state":"Jharkhand"}', '20AAAAA0000A1Z5')`,
		brM, company, locM, brP, locP, brR, locR)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, group, "GSTWIN"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.gst' AND a.code IN ('VIEW', 'DOWNLOAD')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES
		($1, $2, 'Synthetic window', 'x'), ($3, $4, 'Synthetic window limited', 'x')`,
		user, "win"+tag+"@example.invalid", limited, "winlim"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4), ($5, $2, $3, $6)`,
		uuid.New(), limited, role, brM, uuid.New(), brP)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'WINCU', 'Synthetic customer', '27')`, cust, company)
	exec(`INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES ($1, $2, 'WINIT', 'Window item', '7306', 'NOS', 18)`, item, company)

	invoice := func(branch uuid.UUID, no, date, gstin string) {
		t.Helper()
		exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
			SELECT $1, $2, $3, business_type_id, $4, $5::date, $5::date, $6, '{"name":"Synthetic customer","stateCode":"27"}',
			       '27', 'intra', 100, 9, 9, 0, 0, 118, 'posted', $7, $8
			  FROM company_business_types WHERE company_id = $2 AND is_primary`,
			uuid.New(), company, branch, no, date, cust, user, gstin)
		if gstin == "" || gstin == "27NOT-A-GSTIN" {
			exec(`SET session_replication_role = replica`)
			exec(`UPDATE sales_invoices SET gstin = $2 WHERE company_id = $1 AND invoice_no = $3`, company, gstin, no)
			exec(`SET session_replication_role = origin`)
		}
	}

	invoice(brM, "WMB1/2627/0001", "2026-01-12", "27AAAAA0000A1Z5")
	invoice(brR, "WRN1/2627/0001", "2026-01-14", "27AAAAA0000A1Z5")
	invoice(brP, "WPN1/2627/0001", "2026-01-16", "27NOT-A-GSTIN")
	exec(`UPDATE branches SET address = '{"state":"Jharkhand"}', gstin = '20AAAAA0000A1Z5' WHERE id = $1`, brR)
	exec(`INSERT INTO gst_credit_opening (company_id, state_code, gstin, from_month, igst, cgst, sgst, updated_by)
		VALUES ($1, '27', '27AAAAA0000A1Z5', '2026-02-01', 10, 0, 0, $2)`, company, user)
	invoice(brM, "WMB1/2627/0002", "2026-03-10", "27AAAAA0000A1Z5")

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	call := func(who uuid.UUID, path string) (int, map[string]any, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: who}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out, rec.Body.String()
	}
	regs := func(body map[string]any) []string {
		states, _ := body["states"].([]any)
		var out []string
		for _, s := range states {
			m, _ := s.(map[string]any)
			if m["code"] != "27" {
				continue
			}
			list, _ := m["registrations"].([]any)
			for _, g := range list {
				if v, ok := g.(string); ok {
					out = append(out, v)
				}
			}
		}
		return out
	}

	status, body, raw := call(user, "/reports/gst?month=2026-03&state=27")
	if status != http.StatusOK || body["chooseGstin"] == true || body["gstin"] != "27AAAAA0000A1Z5" {
		t.Fatalf("March selection used a record outside the window: %d %s", status, raw)
	}
	for _, g := range regs(body) {
		if g != "27AAAAA0000A1Z5" {
			t.Fatalf("March registrations include %s: %s", g, raw)
		}
	}
	status, _, raw = call(limited, "/reports/gst?month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("March permission blocked by a former branch outside the window: %d %s", status, raw)
	}
	status, _, raw = call(user, "/reports/gst/export?return=gstr3b&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("March GSTR-3B held by a record before opening credit: %d %s", status, raw)
	}

	status, _, raw = call(limited, "/reports/gst?month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusForbidden {
		t.Fatalf("January permission ignored the former branch in the filing period: %d %s", status, raw)
	}

	invoice(brR, "WRN1/2627/0002", "2026-02-11", "27AAAAA0000A1Z5")
	status, _, raw = call(limited, "/reports/gst/export?return=gstr1&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("March GSTR-1 used a February branch outside its calculation: %d %s", status, raw)
	}
	status, _, raw = call(limited, "/reports/gst?month=2026-03&state=27&gstin=27AAAAA0000A1Z5&return=gstr3b")
	if status != http.StatusForbidden {
		t.Fatalf("March GSTR-3B permission ignored the former branch inside the carry-forward window: %d %s", status, raw)
	}
	invoice(brM, "WMB1/2627/0003", "2026-02-18", "27NOT-A-GSTIN")
	status, _, raw = call(user, "/reports/gst/export?return=gstr1&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("March GSTR-1 kept a February hold: %d %s", status, raw)
	}
	status, _, raw = call(user, "/reports/gst/export?return=gstr3b&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusConflict {
		t.Fatalf("March GSTR-3B ignored a malformed GSTIN in the carry-forward window: %d %s", status, raw)
	}

	doc := uuid.New()
	exec(`INSERT INTO stock_docs (id, company_id, kind, branch_id, to_branch_id, doc_no, doc_date, status, created_by, supply_type, igst, from_gstin, to_gstin, received_date)
		VALUES ($1, $2, 'transfer', $3, $4, 'WRN1/TI/2627/0001', '2026-02-20', 'posted', $5, 'inter', 18, '20AAAAA0000A1Z5', '27NOT-A-GSTIN', '2026-02-22')`,
		doc, company, brR, brM, user)
	exec(`INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value, hsn_code, gst_rate, igst)
		VALUES ($1, 1, $2, $3, 1, 100, 100, '7306', 18, 18)`, doc, company, item)
	status, _, raw = call(user, "/reports/gst/export?return=gstr3b&month=2026-03&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusConflict {
		t.Fatalf("March GSTR-3B ignored an inward transfer received in the carry-forward window: %d %s", status, raw)
	}
}
