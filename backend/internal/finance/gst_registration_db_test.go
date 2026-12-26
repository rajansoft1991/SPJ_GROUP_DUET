package finance_test

// DUET-FIX 07: the GST return is worked out for one company, one GSTIN and one month. Two GSTINs
// in the same state are two returns, each counting only the documents issued under it; a document
// with no recorded GSTIN, or with a GSTIN of another state, is listed as a hold and blocks the
// final CSV and JSON, never counted under a guessed registration. Synthetic data only.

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
	"spjerp/internal/tax"
)

func TestGSTOneRegistration(t *testing.T) {
	pool := gstPool(t)
	ctx := context.Background()
	group, company, user, role := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tag := strings.ToUpper(group.String()[:4])
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	gstin := func(first14 string) string { return first14 + string(tax.GSTINCheck(first14)) }
	gA, gB := gstin("20AAAAA0000A1Z"), gstin("20AAAAA0000A2Z") // two registrations in Jharkhand, one PAN
	gW := gstin("19AAAAA0000A1Z")                              // one registration in West Bengal
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic GST registrations')`, group, "R"+tag[:3])
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, cat, group, "KAT_R"+tag)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENER', 'Synthetic sub-category')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADE', 'Synthetic trading')`, typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id)
		VALUES ($1, $2, $3, 'Synthetic registrations', 'Synthetic registrations', 'INR', 4, $4)`, company, group, "C"+tag[:3], gA); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, company, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'reports'`, company)
	brA, brB, brC, brD, brE := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, b := range []struct {
		id                 uuid.UUID
		code, state, gstin string
	}{{brA, "RNA1", "Jharkhand", gA}, {brB, "RNB1", "Jharkhand", gB}, {brC, "PAT1", "Bihar", ""},
		{brD, "KOL1", "West Bengal", gW}, {brE, "KOL2", "West Bengal", ""}} {
		loc := uuid.New()
		exec(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, $4, $4)`, loc, group, company, b.code)
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin)
			VALUES ($1, $2, $3, $4, $4, 'branch', jsonb_build_object('state', $5::text), NULLIF($6, ''))`, b.id, company, loc, b.code, b.state, b.gstin)
	}
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, group, "GSTREG"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.gst' AND a.code IN ('VIEW', 'DOWNLOAD')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic GST', 'x')`, user, "gstreg"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)
	cust := uuid.New()
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'RCUST', 'Synthetic buyer', '20')`, cust, company)

	// Invoices as they would stand after posting, each with the GSTIN recorded at the time. The
	// legacy one has none, and the Bihar one carries the company's Jharkhand GSTIN as a fallback.
	invoice := func(branch uuid.UUID, no string, taxable int, recorded any) {
		t.Helper()
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
		tx, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		gst := float64(taxable) * 0.09
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, created_by, status, invoice_no, gstin)
			VALUES ($1, $2, $3, $4, '2026-11-10', '2026-11-10', $5, '{"name":"Synthetic buyer","stateCode":"20"}', '20', 'intra',
			        $6::numeric, $7::numeric, $7::numeric, 0, 0, $6::numeric + 2 * $7::numeric, $8, 'posted', $9, $10)`,
			id, company, branch, typ, cust, taxable, gst, user, no, recorded); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate,
			taxable, gst_rate, cgst, sgst, igst, total) VALUES ($1, 1, $2, 'Synthetic goods', '8418', 1, 'NOS', $3::numeric, $3::numeric, 18, $4::numeric, $4::numeric, 0, $3::numeric + 2 * $4::numeric)`,
			id, company, taxable, gst); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	invoice(brA, "RNA1/1", 1000, gA)
	invoice(brB, "RNB1/1", 2000, gB)

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	getAs := func(who uuid.UUID, path string) (int, []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+"/reports/gst"+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: who}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	get := func(path string) (int, []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+"/reports/gst"+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: user}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	type report struct {
		GSTIN  string
		States []struct {
			Code, GSTIN string
			Historical  bool
		}
		Exceptions []struct{ Kind, Number, Reason string }
		Final      bool
		GSTR3B     struct {
			Outward []struct{ Key, Taxable string }
		}
	}
	read := func(q string) report {
		t.Helper()
		st, b := get("/?month=2026-11" + q)
		if st != 200 {
			t.Fatalf("report %s: %d %s", q, st, b)
		}
		var out report
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	outward := func(x report) string {
		for _, o := range x.GSTR3B.Outward {
			if o.Key == "3.1(a)" {
				return o.Taxable
			}
		}
		return ""
	}

	// Two registrations in one state: two returns, each with its own invoice only.
	a, b := read("&gstin="+gA), read("&gstin="+gB)
	regs := 0
	for _, s := range a.States {
		if s.Code == "20" && s.GSTIN != "" {
			regs++
		}
	}
	if regs != 2 || a.GSTIN != gA || b.GSTIN != gB || outward(a) != "1000.00" || outward(b) != "2000.00" {
		t.Fatalf("two registrations: regs %d, A %s %s, B %s %s", regs, a.GSTIN, outward(a), b.GSTIN, outward(b))
	}
	if !a.Final || !b.Final || len(a.Exceptions) != 0 {
		t.Fatalf("clean month should be final: %+v %+v", a.Exceptions, b.Exceptions)
	}
	if st, body := get("/export?month=2026-11&return=gstr3b&gstin=" + gB); st != 200 || !strings.Contains(string(body), gB) || strings.Contains(string(body), gA) {
		t.Fatalf("export B: %d %s", st, body)
	}
	// An old address that names only the state still opens its first registration.
	if x := read("&state=20"); x.GSTIN != gA {
		t.Fatalf("state address: %s", x.GSTIN)
	}

	// A state with one registration: a branch there with no GSTIN of its own uses it, as before, so
	// its invoice counts in that return and holds nothing; no second, empty registration is listed.
	invoice(brD, "KOL1/1", 300, gW)
	invoice(brE, "KOL2/1", 400, nil)
	w := read("&gstin=" + gW)
	for _, s := range w.States {
		if s.Code == "19" && s.GSTIN == "" {
			t.Fatalf("an empty West Bengal registration is listed beside %s", gW)
		}
	}
	if outward(w) != "700.00" || !w.Final || len(w.Exceptions) != 0 {
		t.Fatalf("one registration: %s final %v %+v", outward(w), w.Final, w.Exceptions)
	}
	if st, body := get("/export?month=2026-11&return=gstr1&format=json&gstin=" + gW); st != 200 || !strings.Contains(string(body), "KOL2/1") {
		t.Fatalf("one registration JSON: %d %s", st, body)
	}

	// A legacy invoice with no recorded GSTIN and a Bihar invoice under the Jharkhand GSTIN: listed,
	// counted nowhere, and the final output waits.
	invoice(brA, "RNA1/2", 500, nil)
	invoice(brC, "PAT1/1", 700, gA)
	a, b = read("&gstin="+gA), read("&gstin="+gB)
	if outward(a) != "1000.00" || outward(b) != "2000.00" {
		t.Fatalf("a document without a known registration was counted: A %s B %s", outward(a), outward(b))
	}
	if a.Final || len(a.Exceptions) != 2 || b.Final || len(b.Exceptions) != 1 {
		t.Fatalf("holds: A %v %+v, B %v %+v", a.Final, a.Exceptions, b.Final, b.Exceptions)
	}
	for _, q := range []string{"return=gstr1", "return=gstr3b", "return=gstr1&format=json"} {
		if st, body := get("/export?month=2026-11&gstin=" + gA + "&" + q); st != http.StatusConflict || !strings.Contains(string(body), "attribution_exceptions") {
			t.Fatalf("final output while held (%s): %d %s", q, st, body)
		}
	}
	// Bihar has a branch and no registration: it is listed with no GSTIN, and has no final return.
	if x := read("&state=10"); x.GSTIN != "" || x.Final {
		t.Fatalf("state without a registration: %s final %v", x.GSTIN, x.Final)
	}
	// Other months are not held by this one.
	if st, _ := get("/export?month=2026-10&return=gstr3b&gstin=" + gA); st != 200 {
		t.Fatalf("another month held: %d", st)
	}

	// The branch on gB changes its GSTIN: its November invoice stays with gB, the GSTIN recorded
	// when it was posted, which is listed as a historical registration; the new GSTIN gets none.
	gB2 := gstin("20AAAAA0000A3Z")
	exec(`UPDATE branches SET gstin = $1 WHERE id = $2`, gB2, brB)
	old, now := read("&gstin="+gB), read("&gstin="+gB2)
	hist := false
	for _, s := range old.States {
		if s.GSTIN == gB && s.Historical {
			hist = true
		}
	}
	if !hist || old.GSTIN != gB || outward(old) != "2000.00" || now.GSTIN != gB2 || outward(now) == "2000.00" {
		t.Fatalf("branch GSTIN change: historical %v, %s %s, new %s %s", hist, old.GSTIN, outward(old), now.GSTIN, outward(now))
	}

	// A user whose right covers only the Ranchi branch on gA: that return is whole and opens; a
	// return covering a branch outside the right (the new gB2, the historical gB) is neither shown
	// nor exported, so a part of a return is never taken for the final one.
	user2 := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic GST branch', 'x')`, user2, "gstbr"+tag+"@example.invalid")
	exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user2, role, brA)
	if st, body := getAs(user2, "/?month=2026-11&gstin="+gA); st != 200 {
		t.Fatalf("whole return within the right: %d %s", st, body)
	}
	for _, q := range []string{"/?month=2026-11&gstin=" + gB2, "/?month=2026-11&gstin=" + gB,
		"/export?month=2026-10&return=gstr3b&gstin=" + gB2, "/export?month=2026-11&return=gstr1&format=json&gstin=" + gB} {
		if st, body := getAs(user2, q); st != http.StatusForbidden {
			t.Fatalf("part of a return (%s): %d %s", q, st, body)
		}
	}
}
