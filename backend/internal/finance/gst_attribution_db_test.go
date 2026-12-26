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

func TestGSTAttributionUsesSavedGSTIN(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group, company := uuid.New(), uuid.New()
	locA, locB, brA, brB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	role, user, cust, item := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tag := group.String()[:8]
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic attribution group')`, group, "A"+strings.ToUpper(tag[:3]))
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
			VALUES ($1, $2, $3, 'Synthetic attribution', 'Synthetic attribution', 'INR', 4, '27AAAAA0000A1Z5')`, []any{company, group, "E" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, []any{cat, group, "KATT_" + strings.ToUpper(tag[:4])}},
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
		($1, $2, 'ATA1', 'Mumbai', '{"state":"Maharashtra"}'),
		($3, $2, 'ATB1', 'Ranchi', '{"state":"Jharkhand"}')`, locA, group, locB)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES
		($1, $2, $3, 'ATA1', 'Mumbai', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5'),
		($4, $2, $5, 'ATB1', 'Ranchi', 'branch', '{"state":"Jharkhand"}', '20AAAAA0000A1Z5')`,
		brA, company, locA, brB, locB)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, group, "GSTAT"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.gst' AND a.code IN ('VIEW', 'DOWNLOAD')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic attribution', 'x')`, user, "attr"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'ATCU', 'Synthetic customer', '27')`, cust, company)
	exec(`INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES ($1, $2, 'ATIT', 'Transfer item', '7306', 'NOS', 18)`, item, company)

	inv := uuid.New()
	exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
		place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
		SELECT $1, $2, $3, business_type_id, 'ATA1/2627/0001', '2026-01-15', '2026-01-15', $4, '{"name":"Synthetic customer","stateCode":"27"}',
		       '27', 'intra', 1000, 90, 90, 0, 0, 1180, 'posted', $5, '27AAAAA0000A1Z5'
		  FROM company_business_types WHERE company_id = $2 AND is_primary`, inv, company, brA, cust, user)
	exec(`INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, gst_rate, taxable, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, $3, 'Transfer item', '7306', 1, 'NOS', 1000, 18, 1000, 90, 90, 0, 1180)`, inv, company, item)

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
	taxable := func(body map[string]any) string {
		gstr1, _ := body["gstr1"].(map[string]any)
		summary, _ := gstr1["summary"].(map[string]any)
		b2cs, _ := summary["b2cs"].(map[string]any)
		s, _ := b2cs["taxable"].(string)
		return s
	}

	status, body, _ := call("/reports/gst?month=2026-01&state=27")
	if status != http.StatusOK || body["creditReview"] == true || taxable(body) != "1000.00" {
		t.Fatalf("valid saved GSTIN preview: %d %v", status, body)
	}
	status, _, raw := call("/reports/gst/export?return=gstr1&format=json&month=2026-01&state=27")
	if status != http.StatusOK || !strings.Contains(raw, "b2cs") {
		t.Fatalf("valid JSON export: %d %s", status, raw)
	}
	status, _, raw = call("/reports/gst/export?return=gstr1&month=2026-01&state=27")
	if status != http.StatusOK || !strings.Contains(raw, "GSTR-1") {
		t.Fatalf("valid CSV export: %d %s", status, raw)
	}

	exec(`UPDATE branches SET gstin = '27BBBBB0000B1Z5' WHERE id = $1`, brA)
	status, body, _ = call("/reports/gst?month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || taxable(body) != "1000.00" {
		t.Fatalf("posted GSTIN stays after the branch GSTIN changes: %d %v", status, body)
	}
	status, body, _ = call("/reports/gst?month=2026-01&state=27&gstin=27BBBBB0000B1Z5")
	if status != http.StatusOK || taxable(body) == "1000.00" {
		t.Fatalf("new branch GSTIN took the old voucher: %d %v", status, body)
	}

	blank := uuid.New()
	exec(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer,
		place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
		SELECT $1, $2, $3, business_type_id, 'ATA1/2627/0002', '2026-03-15', '2026-03-15', $4, '{"name":"Synthetic customer","stateCode":"27"}',
		       '27', 'intra', 500, 45, 45, 0, 0, 590, 'posted', $5, ''
		  FROM company_business_types WHERE company_id = $2 AND is_primary`, blank, company, brA, cust, user)
	exec(`SET session_replication_role = replica`)
	exec(`UPDATE sales_invoices SET gstin = '' WHERE id = $1`, blank)
	exec(`SET session_replication_role = origin`)
	exec(`INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, gst_rate, taxable, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, $3, 'Transfer item', '7306', 1, 'NOS', 500, 18, 500, 45, 45, 0, 590)`, blank, company, item)
	exec(`UPDATE branches SET gstin = '27AAAAA0000A1Z5' WHERE id = $1`, brA)
	status, body, _ = call("/reports/gst?month=2026-03&state=27")
	if status != http.StatusOK || body["creditReview"] != true || body["reviewReason"] == "" {
		t.Fatalf("blank GSTIN preview: %d %v", status, body)
	}
	if taxable(body) == "500.00" {
		t.Fatalf("blank GSTIN was assigned to the only registration: %v", body["gstr1"])
	}
	status, _, raw = call("/reports/gst/export?return=gstr1&format=json&month=2026-03&state=27")
	if status != http.StatusConflict {
		t.Fatalf("blank GSTIN JSON export: %d %s", status, raw)
	}
	status, _, raw = call("/reports/gst/export?return=gstr3b&month=2026-03&state=27")
	if status != http.StatusConflict {
		t.Fatalf("blank GSTIN CSV export: %d %s", status, raw)
	}
	status, body, _ = call("/reports/gst?month=2026-02&state=27")
	if status != http.StatusOK {
		t.Fatalf("other period preview: %d %v", status, body)
	}

	doc := uuid.New()
	exec(`INSERT INTO stock_docs (id, company_id, kind, branch_id, to_branch_id, doc_no, doc_date, status, created_by, supply_type, igst, from_gstin, to_gstin, received_date)
		VALUES ($1, $2, 'transfer', $3, $4, 'ATA1/TI/2627/0001', '2026-04-10', 'posted', $5, 'inter', 18, '', '20AAAAA0000A1Z5', '2026-04-11')`,
		doc, company, brA, brB, user)
	exec(`INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value, hsn_code, gst_rate, igst)
		VALUES ($1, 1, $2, $3, 1, 100, 100, '7306', 18, 18)`, doc, company, item)
	status, body, _ = call("/reports/gst?month=2026-04&state=27")
	if status != http.StatusOK || body["creditReview"] != true {
		t.Fatalf("outward transfer without GSTIN preview: %d %v", status, body)
	}
	status, _, raw = call("/reports/gst/export?return=gstr1&month=2026-04&state=27")
	if status != http.StatusConflict {
		t.Fatalf("outward transfer export: %d %s", status, raw)
	}
	exec(`UPDATE stock_docs SET from_gstin = '27AAAAA0000A1Z5', to_gstin = '' WHERE id = $1`, doc)
	status, _, raw = call("/reports/gst/export?return=gstr3b&month=2026-04&state=20")
	if status != http.StatusConflict {
		t.Fatalf("inward transfer export: %d %s", status, raw)
	}

	exec(`UPDATE branches SET address = '{"state":"Gujarat"}', gstin = '24AAAAA0000A1Z5' WHERE id = $1`, brA)
	status, body, _ = call("/reports/gst?month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || taxable(body) != "1000.00" {
		t.Fatalf("historical GSTIN with no current branch in the state: %d %v", status, body)
	}
	status, _, raw = call("/reports/gst/export?return=gstr1&month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || !strings.Contains(raw, "GSTR-1") {
		t.Fatalf("historical GSTIN export: %d %s", status, raw)
	}
	limited := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic limited', 'x')`, limited, "attrlim"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), limited, role, brB)
	reqState := "/reports/gst?month=2026-01&state=27&gstin=27AAAAA0000A1Z5"
	req := func() int {
		rreq := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+reqState, nil)
		rreq = rreq.WithContext(auth.WithPrincipal(rreq.Context(), &auth.Principal{UserID: limited}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, rreq)
		return rec.Code
	}
	if code := req(); code != http.StatusForbidden {
		t.Fatalf("branch permission on historical GSTIN: %d, want 403", code)
	}
}
