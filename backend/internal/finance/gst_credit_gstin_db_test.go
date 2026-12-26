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

func TestGSTTwoRegistrationsPOSAndCredit(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group, company, locA, locB, locC := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	brA, brB, brC := uuid.New(), uuid.New(), uuid.New()
	role, user, item := uuid.New(), uuid.New(), uuid.New()
	tag := group.String()[:8]
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	code := "P" + strings.ToUpper(tag[:3])
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic POS GST group')`, group, code)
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
			VALUES ($1, $2, $3, 'Synthetic POS GST', 'Synthetic POS GST', 'INR', 4, '27AAAAA0000A1Z5')`, []any{company, group, "D" + strings.ToUpper(tag[:3])}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, []any{cat, group, "KPOS_" + strings.ToUpper(tag[:4])}},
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
		($1, $2, 'MHA1', 'Mumbai A', '{"state":"Maharashtra"}'),
		($3, $2, 'MHB1', 'Mumbai B', '{"state":"Maharashtra"}'),
		($4, $2, 'BRC1', 'Ranchi', '{"state":"Jharkhand"}')`, locA, group, locB, locC)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES
		($1, $2, $3, 'MHA1', 'Mumbai A', 'branch', '{"state":"Maharashtra"}', '27AAAAA0000A1Z5'),
		($4, $2, $5, 'MHB1', 'Mumbai B', 'branch', '{"state":"Maharashtra"}', '27BBBBB0000B1Z5'),
		($6, $2, $7, 'BRC1', 'Ranchi', 'branch', '{"state":"Jharkhand"}', '20AAAAA0000A1Z5')`,
		brA, company, locA, brB, locB, brC, locC)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, group, "GSTPOS"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		 WHERE r.code = 'reports.gst' AND a.code IN ('VIEW', 'EDIT', 'DOWNLOAD')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic POS GST', 'x')`, user, "posgst"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)
	exec(`INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES ($1, $2, 'POSI', 'Counter item', '7306', 'NOS', 18)`, item, company)

	sesA, sesB := uuid.New(), uuid.New()
	exec(`INSERT INTO pos_sessions (id, company_id, branch_id, session_no, session_date, opening_cash, opened_by)
		VALUES ($1, $2, $3, 'MHA1/SES/2627/0001', '2026-01-10', 0, $4),
		       ($5, $2, $6, 'MHB1/SES/2627/0001', '2026-01-10', 0, $4)`, sesA, company, brA, user, sesB, brB)
	saleA, saleB, retA := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO pos_sales (id, company_id, branch_id, session_id, sale_no, sale_date, place_of_supply, customer_name,
		subtotal, cgst, sgst, igst, round_off, total, cash, created_by, gstin)
		VALUES ($1, $2, $3, $4, 'MHA1/POS/2627/0001', '2026-01-12', '27', 'Walk-in', 1000, 90, 90, 0, 0, 1180, 1180, $5, '27AAAAA0000A1Z5'),
		       ($6, $2, $7, $8, 'MHB1/POS/2627/0001', '2026-01-12', '27', 'Walk-in', 200, 18, 18, 0, 0, 236, 236, $5, '27BBBBB0000B1Z5')`,
		saleA, company, brA, sesA, user, saleB, brB, sesB)
	exec(`INSERT INTO pos_sale_lines (sale_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, price, gst_rate, taxable, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, $3, 'Counter item', '7306', 1, 'NOS', 1180, 18, 1000, 90, 90, 0, 1180),
		       ($4, 1, $2, $3, 'Counter item', '7306', 1, 'NOS', 236, 18, 200, 18, 18, 0, 236)`, saleA, company, item, saleB)
	exec(`INSERT INTO pos_returns (id, company_id, branch_id, session_id, sale_id, return_no, return_date, place_of_supply, reason,
		subtotal, cgst, sgst, igst, round_off, total, cash, created_by, gstin)
		VALUES ($1, $2, $3, $4, $5, 'MHA1/PRT/2627/0001', '2026-01-13', '27', 'Synthetic return', 400, 36, 36, 0, 0, 472, 472, $6, '27AAAAA0000A1Z5')`,
		retA, company, brA, sesA, saleA, user)
	exec(`INSERT INTO pos_return_lines (return_id, line_no, company_id, sale_line_no, item_id, description, hsn_code, quantity, unit, price, gst_rate, taxable, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, 1, $3, 'Counter item', '7306', 1, 'NOS', 472, 18, 400, 36, 36, 0, 472)`, retA, company, item)

	exec(`INSERT INTO gst_credit_opening (company_id, state_code, gstin, from_month, igst, cgst, sgst, updated_by)
		VALUES ($1, '27', '', '2026-01-01', 100, 0, 0, $2)`, company, user)

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	call := func(method, path string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, "/c/"+company.String()+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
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

	status, body := call(http.MethodGet, "/reports/gst?month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || body["creditReview"] != true {
		t.Fatalf("historical state credit preview: %d %v", status, body)
	}
	if money(body, "gstr3b", "broughtForward", "igst") == "100.00" {
		t.Fatalf("state credit was applied to one GSTIN: %v", body["gstr3b"])
	}
	status, _ = call(http.MethodGet, "/reports/gst/export?return=gstr1&month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("GSTR-1 export held for unreviewed state credit: %d, want 200", status)
	}
	status, _ = call(http.MethodGet, "/reports/gst/export?return=gstr3b&month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusConflict {
		t.Fatalf("GSTR-3B export with unreviewed state credit: %d, want 409", status)
	}
	var kept string
	if err := pool.QueryRow(ctx, `SELECT igst::text FROM gst_credit_opening WHERE company_id = $1 AND state_code = '27' AND gstin = ''`, company).Scan(&kept); err != nil || kept != "100.00" {
		t.Fatalf("historical credit changed: %s %v", kept, err)
	}
	status, body = call(http.MethodGet, "/reports/gst?month=2026-01&state=20")
	if status != http.StatusOK || body["creditReview"] == true {
		t.Fatalf("other state preview: %d %v", status, body)
	}

	exec(`INSERT INTO gst_credit_opening (company_id, state_code, gstin, from_month, igst, cgst, sgst, updated_by)
		VALUES ($1, '27', '27AAAAA0000A1Z5', '2026-01-01', 10, 0, 0, $2),
		       ($1, '27', '27BBBBB0000B1Z5', '2026-01-01', 25, 0, 0, $2)`, company, user)

	status, body = call(http.MethodGet, "/reports/gst?month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || body["creditReview"] == true {
		t.Fatalf("GSTIN A preview: %d %v", status, body)
	}
	if money(body, "gstr3b", "broughtForward", "igst") != "10.00" {
		t.Fatalf("GSTIN A opening credit: %v", body["gstr3b"])
	}
	if money(body, "gstr1", "summary", "b2cs", "taxable") != "600.00" {
		t.Fatalf("GSTIN A POS sale and return: %v", body["gstr1"])
	}
	status, body = call(http.MethodGet, "/reports/gst?month=2026-01&state=27&gstin=27BBBBB0000B1Z5")
	if status != http.StatusOK {
		t.Fatalf("GSTIN B preview: %d %v", status, body)
	}
	if money(body, "gstr3b", "broughtForward", "igst") != "25.00" {
		t.Fatalf("GSTIN B opening credit: %v", body["gstr3b"])
	}
	if money(body, "gstr1", "summary", "b2cs", "taxable") != "200.00" {
		t.Fatalf("GSTIN B POS sale: %v", body["gstr1"])
	}
	status, body = call(http.MethodGet, "/reports/gst?month=2026-02&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK || body["creditReview"] == true {
		t.Fatalf("later period: %d %v", status, body)
	}
	status, _ = call(http.MethodGet, "/reports/gst/export?return=gstr3b&month=2026-01&state=27&gstin=27AAAAA0000A1Z5")
	if status != http.StatusOK {
		t.Fatalf("export after registration credit: %d", status)
	}
}
