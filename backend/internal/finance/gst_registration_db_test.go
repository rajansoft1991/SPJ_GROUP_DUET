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
	invoiceOn := func(co, buyer, branch uuid.UUID, date, no string, taxable int, recorded any) {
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
			VALUES ($1, $2, $3, $4, $11::date, $11::date, $5, '{"name":"Synthetic buyer","stateCode":"20"}', '20', 'intra',
			        $6::numeric, $7::numeric, $7::numeric, 0, 0, $6::numeric + 2 * $7::numeric, $8, 'posted', $9, $10)`,
			id, co, branch, typ, buyer, taxable, gst, user, no, recorded, date); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate,
			taxable, gst_rate, cgst, sgst, igst, total) VALUES ($1, 1, $2, 'Synthetic goods', '8418', 1, 'NOS', $3::numeric, $3::numeric, 18, $4::numeric, $4::numeric, 0, $3::numeric + 2 * $4::numeric)`,
			id, co, taxable, gst); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	invoice := func(branch uuid.UUID, no string, taxable int, recorded any) {
		t.Helper()
		invoiceOn(company, cust, branch, "2026-11-10", no, taxable, recorded)
	}
	invoice(brA, "RNA1/1", 1000, gA)
	invoice(brB, "RNB1/1", 2000, gB)

	engine := authz.NewEngine(pool)
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		finance.NewHandler(pool).Routes(r)
	})
	getIn := func(co, who uuid.UUID, path string) (int, []byte) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/c/"+co.String()+"/reports/gst"+path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: who}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	getAs := func(who uuid.UUID, path string) (int, []byte) { return getIn(company, who, path) }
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
			Code, GSTIN   string
			Registrations []string
		}
		Exceptions  []struct{ Kind, Number, Reason string }
		Final       bool
		ChooseGstin bool
		GSTR3B      struct {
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
		if s.Code == "20" {
			regs = len(s.Registrations)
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
	// Naming only the state, with two GSTINs there, asks for the GSTIN first (#117): no figures,
	// no file, and no final mark.
	if x := read("&state=20"); x.GSTIN != "" || !x.ChooseGstin || x.Final {
		t.Fatalf("state with two GSTINs and none chosen: %s choose %v final %v", x.GSTIN, x.ChooseGstin, x.Final)
	}
	if st, body := get("/export?month=2026-11&return=gstr1&format=json&state=20"); st != http.StatusConflict || !strings.Contains(string(body), "gstin_required") {
		t.Fatalf("export with no GSTIN chosen: %d %s", st, body)
	}

	// One registration in a state, and a voucher of that state with no GSTIN recorded (October): it
	// is not given to the one GSTIN; it is listed, counted nowhere, and the company's October final
	// returns wait, for every GSTIN. No empty West Bengal registration is listed.
	invoiceOn(company, cust, brD, "2026-10-10", "KOL1/1", 300, gW)
	invoiceOn(company, cust, brE, "2026-10-10", "KOL2/1", 400, nil)
	readM := func(month, q string) report {
		t.Helper()
		st, b := get("/?month=" + month + q)
		if st != 200 {
			t.Fatalf("report %s %s: %d %s", month, q, st, b)
		}
		var out report
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	w := readM("2026-10", "&gstin="+gW)
	for _, s := range w.States {
		if s.Code == "19" && (len(s.Registrations) != 1 || s.GSTIN != gW) {
			t.Fatalf("West Bengal registrations: %v (%s), want only %s", s.Registrations, s.GSTIN, gW)
		}
	}
	if outward(w) != "300.00" || w.Final || len(w.Exceptions) != 1 || w.Exceptions[0].Number != "KOL2/1" ||
		!strings.Contains(w.Exceptions[0].Reason, "No GSTIN was recorded") {
		t.Fatalf("one registration with a voucher of no GSTIN: %s final %v %+v", outward(w), w.Final, w.Exceptions)
	}
	for _, q := range []string{"gstin=" + gW + "&return=gstr1&format=json", "gstin=" + gW + "&return=gstr1", "gstin=" + gA + "&return=gstr3b"} {
		if st, body := get("/export?month=2026-10&" + q); st != http.StatusConflict || !strings.Contains(string(body), "gstin_unattributed") {
			t.Fatalf("October final output while held (%s): %d %s", q, st, body)
		}
	}
	if st, body := get("/export?month=2026-09&return=gstr1&format=json&gstin=" + gW); st != 200 {
		t.Fatalf("September held by October: %d %s", st, body)
	}

	// Another company of the group, with its own registration, is not held by this one.
	company2, loc2, br2, cust2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	gZ := gstin("20BBBBB0000B1Z")
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx2.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
		VALUES ($1, $2, $3, 'Synthetic other company', 'Synthetic other company', 'INR', 4)`, company2, group, "D"+tag[:3]); err != nil {
		t.Fatal(err)
	}
	if _, err := tx2.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, company2, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'reports'`, company2)
	exec(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DHN1', 'DHN1')`, loc2, group, company2)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin)
		VALUES ($1, $2, $3, 'DHN1', 'DHN1', 'branch', jsonb_build_object('state', 'Jharkhand'), $4)`, br2, company2, loc2, gZ)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company2)
	exec(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'DCUST', 'Synthetic buyer', '20')`, cust2, company2)
	invoiceOn(company2, cust2, br2, "2026-10-12", "DHN1/1", 900, gZ)
	if st, body := getIn(company2, user, "/export?month=2026-10&return=gstr1&format=json&gstin="+gZ); st != 200 || !strings.Contains(string(body), "DHN1/1") {
		t.Fatalf("another company's October: %d %s", st, body)
	}

	// November: a legacy invoice with no recorded GSTIN, and an invoice recorded under gA by a branch
	// that is in Bihar today (it moved after posting). The legacy one is listed for every
	// registration of the company, counted nowhere, and the final output waits; the other keeps the
	// GSTIN it was posted under and counts in gA's return.
	invoice(brA, "RNA1/2", 500, nil)
	invoice(brC, "PAT1/1", 700, gA)
	a, b = read("&gstin="+gA), read("&gstin="+gB)
	if outward(a) != "1700.00" || outward(b) != "2000.00" {
		t.Fatalf("November outward: A %s (want 1700.00) B %s", outward(a), outward(b))
	}
	if a.Final || len(a.Exceptions) != 1 || a.Exceptions[0].Number != "RNA1/2" || b.Final || len(b.Exceptions) != 1 {
		t.Fatalf("holds: A %v %+v, B %v %+v", a.Final, a.Exceptions, b.Final, b.Exceptions)
	}
	for _, q := range []string{"return=gstr1", "return=gstr3b", "return=gstr1&format=json"} {
		if st, body := get("/export?month=2026-11&gstin=" + gA + "&" + q); st != http.StatusConflict || !strings.Contains(string(body), "gstin_unattributed") {
			t.Fatalf("final output while held (%s): %d %s", q, st, body)
		}
	}
	// Bihar has a branch and no registration: it is listed with no GSTIN, and has no final return.
	if x := read("&state=10"); x.GSTIN != "" || x.Final {
		t.Fatalf("state without a registration: %s final %v", x.GSTIN, x.Final)
	}

	// The branch on gB moves to a new GSTIN, gB2, and gB goes to another branch, Ranchi F. The old
	// invoice stays with gB, the GSTIN recorded when it was posted, though gB now sits on another
	// branch; gB2 gets none of it.
	gB2 := gstin("20AAAAA0000A3Z")
	brF, locF := uuid.New(), uuid.New()
	exec(`UPDATE branches SET gstin = $1 WHERE id = $2`, gB2, brB)
	exec(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'RNF1', 'RNF1')`, locF, group, company)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin)
		VALUES ($1, $2, $3, 'RNF1', 'RNF1', 'branch', jsonb_build_object('state', 'Jharkhand'), $4)`, brF, company, locF, gB)
	old, now := read("&gstin="+gB), read("&gstin="+gB2)
	if old.GSTIN != gB || outward(old) != "2000.00" || now.GSTIN != gB2 || outward(now) == "2000.00" {
		t.Fatalf("branch GSTIN change: %s %s, new %s %s", old.GSTIN, outward(old), now.GSTIN, outward(now))
	}

	// Branch coverage (#117 with #118): a return covers every branch of its state, and every branch
	// whose documents carry a GSTIN of that state, also one in another state today (Patna holds the
	// November invoice under gA). A right that misses one of them gets no part of the return.
	clerk := func(email string, branches ...uuid.UUID) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic GST branch', 'x')`, id, email+tag+"@example.invalid")
		for _, b := range branches {
			exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, role, b)
		}
		return id
	}
	atF, atA := clerk("gstf", brF), clerk("gsta", brA)
	atJH := clerk("gstjh", brA, brB, brC, brF) // every branch of Jharkhand's returns, not West Bengal
	atJHnoC := clerk("gstjn", brA, brB, brF)   // Jharkhand's branches today, without Patna
	for _, c := range []struct {
		who  uuid.UUID
		path string
		want int
	}{
		{atF, "/?month=2026-11&gstin=" + gB, http.StatusForbidden},
		{atF, "/export?month=2026-11&return=gstr3b&gstin=" + gB, http.StatusForbidden},
		{atF, "/export?month=2026-11&return=gstr1&format=json&gstin=" + gB, http.StatusForbidden},
		{atA, "/?month=2026-10&gstin=" + gA, http.StatusForbidden},
		{atA, "/?month=2026-11&gstin=" + gA, http.StatusForbidden},
		{atJHnoC, "/?month=2026-11&gstin=" + gA, http.StatusForbidden},
		{atJH, "/?month=2026-11&gstin=" + gA, 200},
		{atJH, "/?month=2026-10&gstin=" + gA, 200},
		{atJH, "/export?month=2026-10&return=gstr1&format=json&gstin=" + gA, http.StatusConflict},
	} {
		if st, body := getAs(c.who, c.path); st != c.want {
			t.Fatalf("coverage %s: %d, want %d: %s", c.path, st, c.want, body)
		}
	}
	// The Jharkhand clerk cannot open West Bengal's KOL2/1, which has no GSTIN, yet October is held
	// for them too: the preview counts it without naming it, and the file waits.
	st, body := getAs(atJH, "/?month=2026-10&gstin="+gA)
	var oct report
	if err := json.Unmarshal(body, &oct); err != nil || st != 200 {
		t.Fatalf("clerk's October: %d %s", st, body)
	}
	if oct.Final || len(oct.Exceptions) != 1 || oct.Exceptions[0].Kind != "Other branches" || oct.Exceptions[0].Number != "" ||
		!strings.Contains(oct.Exceptions[0].Reason, "1 more document") || strings.Contains(string(body), "KOL2/1") {
		t.Fatalf("clerk's October holds: final %v %+v", oct.Final, oct.Exceptions)
	}
	if st, body := getAs(atJH, "/export?month=2026-10&return=gstr3b&gstin="+gA); st != http.StatusConflict || strings.Contains(string(body), "KOL2/1") {
		t.Fatalf("clerk's October export: %d %s", st, body)
	}

	// August: a branch moves to another state. Its invoice, posted in Jharkhand under gM, keeps gM
	// and gM's return, which is listed as a historical registration; the branch's new Bihar GSTIN
	// gets none of it.
	gM, gMB := gstin("20AAAAA0000A4Z"), gstin("10AAAAA0000A1Z")
	brM, locM := uuid.New(), uuid.New()
	exec(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'RNM1', 'RNM1')`, locM, group, company)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin)
		VALUES ($1, $2, $3, 'RNM1', 'RNM1', 'branch', jsonb_build_object('state', 'Jharkhand'), $4)`, brM, company, locM, gM)
	invoiceOn(company, cust, brM, "2026-08-05", "RNM1/1", 600, gM)
	exec(`UPDATE branches SET address = jsonb_build_object('state', 'Bihar'), gstin = $1 WHERE id = $2`, gMB, brM)
	m, mb := readM("2026-08", "&gstin="+gM), readM("2026-08", "&gstin="+gMB)
	histM := false
	for _, s := range m.States {
		for _, g := range s.Registrations {
			if g == gM && s.Code == "20" {
				histM = true // still listed in Jharkhand, though no branch there uses it now
			}
		}
	}
	if !histM || m.GSTIN != gM || outward(m) != "600.00" || !m.Final || mb.GSTIN != gMB || outward(mb) == "600.00" {
		t.Fatalf("branch moved state: historical %v, %s %s final %v %+v; new %s %s", histM, m.GSTIN, outward(m), m.Final, m.Exceptions, mb.GSTIN, outward(mb))
	}

	// An inter-state stock transfer from Ranchi A (gA) to Kolkata 1 (gW), sent on 28 July and
	// received on 3 August: July's gA return has it outward, August's gW return has it inward, by
	// its receipt date and destination GSTIN. A second transfer received in August with no
	// destination GSTIN holds August for the company, and not July.
	var item uuid.UUID
	exec(`INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES ($1, $2, 'RITEM', 'Synthetic goods', '8418', 'NOS', 18)`, uuid.New(), company)
	if err := pool.QueryRow(ctx, `SELECT id FROM items WHERE company_id = $1 AND code = 'RITEM'`, company).Scan(&item); err != nil {
		t.Fatal(err)
	}
	transfer := func(no string, from, to uuid.UUID, fromG, toG any) {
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
		if _, err := tx.Exec(ctx, `INSERT INTO stock_docs (id, company_id, kind, branch_id, to_branch_id, doc_date, status, created_by, supply_type, igst,
			doc_no, from_gstin, to_gstin, received_at, received_date)
			VALUES ($1, $2, 'transfer', $3, $4, '2026-07-28', 'posted', $5, 'inter', 180, $6, $7, $8, '2026-08-03 10:00+05:30', '2026-08-03')`,
			id, company, from, to, user, no, fromG, toG); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, value, gst_rate, igst, hsn_code)
			VALUES ($1, 1, $2, $3, -1, 1000, 18, 180, '8418')`, id, company, item); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	transfer("RNA1/T1", brA, brD, gA, gW)
	rawReport := func(month, gst string) string {
		t.Helper()
		st, body := get("/?month=" + month + "&gstin=" + gst)
		if st != 200 {
			t.Fatalf("report %s %s: %d %s", month, gst, st, body)
		}
		return string(body)
	}
	if jul, aug := rawReport("2026-07", gA), rawReport("2026-08", gW); !strings.Contains(jul, "180.00") || !strings.Contains(aug, "180.00") || !strings.Contains(aug, `"final":true`) {
		t.Fatalf("transfer by dispatch and receipt: July gA %s; August gW %s", jul, aug)
	}
	if aug := rawReport("2026-08", gA); strings.Contains(aug, "180.00") {
		t.Fatalf("the transfer counted in August's gA return: %s", aug)
	}
	transfer("RNA1/T2", brA, brD, gA, nil)
	w8 := readM("2026-08", "&gstin="+gW)
	if w8.Final || len(w8.Exceptions) != 1 || w8.Exceptions[0].Kind != "Stock transfer received" || w8.Exceptions[0].Number != "RNA1/T2" {
		t.Fatalf("August with a receipt of no GSTIN: final %v %+v", w8.Final, w8.Exceptions)
	}
	if st, body := get("/export?month=2026-07&return=gstr1&format=json&gstin=" + gA); st != 200 {
		t.Fatalf("July held by August's receipt: %d %s", st, body)
	}
}
