package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

type f56User func(method, path string, body any) (int, []byte)

// f56Login makes a synthetic user holding the given screen actions at a company or the group.
func f56Login(t *testing.T, w *billingWorld, name string, atGroup bool, company uuid.UUID, grants map[string][]string) f56User {
	t.Helper()
	hash, err := auth.HashPassword("Synthetic-F56-Remaining-1")
	if err != nil {
		t.Fatal(err)
	}
	role, user := uuid.New(), uuid.New()
	email := name + "@example.invalid"
	w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, w.g, strings.ToUpper(name))
	for res, acts := range grants {
		w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
			SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = $2 AND a.code = ANY($3)`, role, res, acts)
	}
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, user, email, name, hash)
	if atGroup {
		w.run(`INSERT INTO role_assignments (id, user_id, role_id, group_id, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), user, role, w.g)
	} else {
		w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, company)
	}
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-F56-Remaining-1"}, nil); st != 200 {
		t.Fatalf("login %s: %d %s", name, st, b)
	}
	return func(method, path string, body any) (int, []byte) {
		return call(t, cl, w.baseURL, method, path, body, nil)
	}
}

func f56Super(t *testing.T, w *billingWorld, name string) f56User {
	t.Helper()
	email := name + "@example.invalid"
	w.run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) SELECT $1, $2, $3, password_hash, true FROM users WHERE email = 'admin.docid@example.invalid'`, uuid.New(), email, name)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-Doc-Identity-1"}, nil); st != 200 {
		t.Fatalf("login %s: %d %s", name, st, b)
	}
	return func(method, path string, body any) (int, []byte) {
		return call(t, cl, w.baseURL, method, path, body, nil)
	}
}

func f56Want(t *testing.T, u f56User, want int, method, path string, body any, contains string) []byte {
	t.Helper()
	st, b := u(method, path, body)
	if st != want || (contains != "" && !strings.Contains(string(b), contains)) {
		t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, contains, st, b)
	}
	return b
}

func f56JSON(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func f56Text(t *testing.T, w *billingWorld, q string, args ...any) string {
	t.Helper()
	var s string
	if err := w.pool.QueryRow(t.Context(), q, args...).Scan(&s); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
	return s
}

func f56Approve(t *testing.T, w *billingWorld, path, id string) {
	t.Helper()
	doc := f56JSON(t, w.must(200, "GET", w.base+path+"/"+id, nil))
	w.must(200, "POST", w.base+path+"/"+id+"/approve", map[string]any{"version": doc["version"]})
}

func f56Stock(t *testing.T, w *billingWorld) {
	t.Helper()
	adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": w.item, "quantity": "50", "rate": "60"}}}), "id")
	f56Approve(t, w, "/inventory/adjustments", adj)
}

func f56Company(t *testing.T, w *billingWorld, code string) uuid.UUID {
	t.Helper()
	var typ uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT id FROM business_types LIMIT 1`).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	co := uuid.New()
	insertCompany(t, w.pool, co, w.g, code, code+" company", typ)
	w.run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, module_id, enabled FROM company_modules WHERE company_id = $2`, co, w.co)
	return co
}

// f56Party makes an approved group party and links the world's customer and supplier to it.
func f56Party(t *testing.T, w *billingWorld) (uuid.UUID, string) {
	t.Helper()
	gstin := testGSTIN("27", 77)
	party := uuid.New()
	w.run(`INSERT INTO parties (id, group_id, code, legal_name, pan, approval_status) VALUES ($1, $2, 'F56P', 'Synthetic Linked Party', $3, 'approved')`, party, w.g, gstin[2:12])
	w.run(`UPDATE customers SET gstin = $2, party_id = $3 WHERE id = $1`, w.cust, gstin, party)
	w.run(`UPDATE suppliers SET gstin = $2, party_id = $3 WHERE id = $1`, w.sup, gstin, party)
	return party, gstin
}

// TestF56PartyAliasReview is the T21 proof: aliases are proposed and decided by separate people
// with the existing party rights, duplicates are refused, every step is audited, a company alias
// stays in its company, and no party or document is changed.
func TestF56PartyAliasReview(t *testing.T) {
	w := newBillingWorld(t)
	admin := f56User(w.call)
	party, gstin := f56Party(t, w)
	other := uuid.New()
	w.run(`INSERT INTO parties (id, group_id, code, legal_name, approval_status) VALUES ($1, $2, 'F56O', 'Other Synthetic Traders', 'approved')`, other, w.g)
	co2 := f56Company(t, w, "F56B")
	base2 := "/c/" + co2.String()
	cust2 := w.field(w.must(201, "POST", base2+"/sales/customers", map[string]any{"code": "C2", "name": "Second company customer", "stateCode": "27",
		"address": map[string]string{"line1": "3 Road", "city": "Pune", "postalCode": "411001"}, "creditDays": 0}), "id")
	w.run(`UPDATE customers SET gstin = $2, party_id = $3 WHERE id = $1`, cust2, gstin, party)

	inv := w.field(w.must(201, "POST", w.base+"/sales/invoices", w.invoice), "id")
	before := f56Text(t, w, `SELECT customer::text FROM sales_invoices WHERE id = $1`, inv)
	parties := f56Text(t, w, `SELECT string_agg(row_to_json(p)::text, '|' ORDER BY code) FROM parties p`)

	all := []string{"VIEW", "CREATE", "EDIT", "APPROVE"}
	steward := f56Login(t, w, "steward", true, w.co, map[string][]string{"master.party": all})
	approver := f56Login(t, w, "approver", true, w.co, map[string][]string{"master.party": all})
	local := f56Login(t, w, "local", false, w.co, map[string][]string{"master.party": all})
	localApprover := f56Login(t, w, "localok", false, w.co, map[string][]string{"master.party": all})
	viewer := f56Login(t, w, "viewer", false, w.co, map[string][]string{"master.party": {"VIEW"}})
	outsider := f56Login(t, w, "outsider", false, w.co, map[string][]string{"master.uom": {"VIEW"}})

	p := w.base + "/masters/parties"
	one := p + "/" + party.String() + "/aliases"
	two := p + "/" + other.String() + "/aliases"
	f56Want(t, outsider, 403, "GET", p+"/aliases", nil, "")
	f56Want(t, viewer, 403, "POST", one, map[string]any{"alias": "Viewer name", "scope": "company"}, "")
	f56Want(t, local, 403, "POST", one, map[string]any{"alias": "Local group try", "scope": "group"}, "group")

	f56Want(t, steward, 422, "POST", one, map[string]any{"alias": gstin[2:12], "scope": "group"}, "PAN")
	f56Want(t, steward, 422, "POST", one, map[string]any{"alias": gstin, "scope": "group"}, "GSTIN")
	f56Want(t, steward, 422, "POST", one, map[string]any{"alias": "synthetic linked party", "scope": "group"}, "own name")
	f56Want(t, steward, 422, "POST", one, map[string]any{"alias": "Other Synthetic-Traders", "scope": "group"}, "F56O")

	g := w.field(f56Want(t, steward, 201, "POST", one, map[string]any{"alias": "Blue Harbour", "scope": "group", "note": "Old trade style"}, ""), "id")
	f56Want(t, steward, 422, "POST", two, map[string]any{"alias": "blue-harbour", "scope": "group"}, "F56P")
	f56Want(t, local, 422, "POST", two, map[string]any{"alias": "Blue Harbour", "scope": "company"}, "F56P")

	found := func(base, path, q string, id string) bool {
		return strings.Contains(string(w.must(200, "GET", base+path+q, nil)), id)
	}
	if found(w.base, "/sales/customers?q=", "Harbour", w.cust) {
		t.Fatal("a pending alias was used in search")
	}
	f56Want(t, steward, 403, "POST", one+"/"+g+"/approve", map[string]any{"version": 1}, "another approver")
	f56Want(t, localApprover, 403, "POST", one+"/"+g+"/approve", map[string]any{"version": 1}, "group")
	f56Want(t, approver, 409, "POST", one+"/"+g+"/approve", map[string]any{"version": 9}, "changed_meanwhile")
	f56Want(t, approver, 200, "POST", one+"/"+g+"/approve", map[string]any{"version": 1}, `"approved"`)
	for _, path := range []string{"/sales/customers?q=", "/sales/invoices/customers?q=", "/sales/orders/parties?q=", "/finance/parties?type=customer&q="} {
		if !found(w.base, path, "Harbour", w.cust) {
			t.Fatalf("approved alias not found by %s", path)
		}
	}
	for _, path := range []string{"/purchase/suppliers?q=", "/purchase/bills/suppliers?q=", "/purchase/orders/parties?q="} {
		if !found(w.base, path, "Harbour", w.sup) {
			t.Fatalf("approved alias not found by %s", path)
		}
	}
	if !found(w.base, "/masters/parties?q=", "Harbour", party.String()) || !found(base2, "/sales/customers?q=", "Harbour", cust2) {
		t.Fatal("group alias not found in the group")
	}

	r := w.field(f56Want(t, steward, 201, "POST", one, map[string]any{"alias": "Wrong Name", "scope": "group"}, ""), "id")
	f56Want(t, approver, 422, "POST", one+"/"+r+"/reject", map[string]any{"version": 1}, "reason")
	f56Want(t, approver, 200, "POST", one+"/"+r+"/reject", map[string]any{"version": 1, "reason": "Not this party"}, `"rejected"`)
	if found(w.base, "/sales/customers?q=", "Wrong", w.cust) {
		t.Fatal("a rejected alias was used in search")
	}

	c := w.field(f56Want(t, local, 201, "POST", one, map[string]any{"alias": "Private Nickname", "scope": "company"}, ""), "id")
	f56Want(t, localApprover, 200, "POST", one+"/"+c+"/approve", map[string]any{"version": 1}, `"approved"`)
	if !found(w.base, "/sales/customers?q=", "Nickname", w.cust) {
		t.Fatal("company alias not found in its company")
	}
	if found(base2, "/sales/customers?q=", "Nickname", cust2) || found(base2, "/masters/parties?q=", "Nickname", party.String()) {
		t.Fatal("company alias leaked into another company's search")
	}
	p2 := base2 + "/masters/parties"
	for _, path := range []string{p2 + "/aliases", p2 + "/" + party.String() + "/history"} {
		if strings.Contains(string(w.must(200, "GET", path, nil)), "Nickname") {
			t.Fatalf("company alias leaked through %s", path)
		}
	}
	f56Want(t, admin, 404, "GET", p2+"/"+party.String()+"/aliases/"+c+"/history", nil, "")
	f56Want(t, admin, 404, "POST", p2+"/"+party.String()+"/aliases/"+c+"/retire", map[string]any{"version": 2, "reason": "Not mine"}, "")
	// Another company may use the same private name without learning of this one.
	f56Want(t, admin, 201, "POST", p2+"/"+other.String()+"/aliases", map[string]any{"alias": "Private Nickname", "scope": "company"}, "")

	hist := string(f56Want(t, viewer, 200, "GET", one+"/"+g+"/history", nil, "master.party_alias_proposed"))
	if !strings.Contains(hist, "master.party_alias_approved") {
		t.Fatalf("group alias history: %s", hist)
	}
	f56Want(t, viewer, 200, "GET", one+"/"+c+"/history", nil, "master.party_alias_company_approved")
	f56Want(t, viewer, 200, "GET", one+"/"+r+"/history", nil, "Not this party")
	f56Want(t, viewer, 200, "GET", p+"/"+party.String()+"/history", nil, "master.party_alias_rejected")

	f56Want(t, approver, 200, "POST", one+"/"+g+"/retire", map[string]any{"version": 2, "reason": "No longer used"}, `"retired"`)
	if found(w.base, "/sales/customers?q=", "Harbour", w.cust) {
		t.Fatal("a retired alias was used in search")
	}
	if after := f56Text(t, w, `SELECT customer::text FROM sales_invoices WHERE id = $1`, inv); after != before {
		t.Fatal("an alias changed a saved document")
	}
	if after := f56Text(t, w, `SELECT string_agg(row_to_json(p)::text, '|' ORDER BY code) FROM parties p`); after != parties {
		t.Fatal("an alias changed a party")
	}
	if n := w.count(`SELECT count(*) FROM customers WHERE party_id = '` + party.String() + `'`); n != 2 {
		t.Fatalf("links changed: %d", n)
	}
}

// TestF56DatedTaxReferences is the T40 proof with synthetic rate fixtures: references resolve on
// the document's date, overlaps and ambiguous choices are refused, closed periods are honoured,
// only a super admin changes them, and posted documents keep their amounts.
func TestF56DatedTaxReferences(t *testing.T) {
	w := newBillingWorld(t)
	admin := f56User(w.call)
	f56Stock(t, w)
	w.run(`UPDATE suppliers SET gstin = $2 WHERE id = $1`, w.sup, testGSTIN("27", 78))
	tr := w.base + "/masters/tax-rules"
	ref := w.base + "/masters/ref"
	hsn := w.field(w.must(201, "POST", ref+"/hsn-sac", map[string]any{"code": "8418", "name": "Synthetic HSN"}), "id")
	w.must(201, "POST", ref+"/tds-sections", map[string]any{"code": "194C", "name": "Synthetic TDS"})
	w.must(201, "POST", ref+"/tds-sections", map[string]any{"code": "194J_PROF", "name": "Professional fixture"})

	if n := w.count(`SELECT count(*) FROM tax_reference_rules`); n != 0 {
		t.Fatalf("%d tax references were seeded", n)
	}
	reader := f56Login(t, w, "taxreader", true, w.co, map[string][]string{"master.tax_reference": {"VIEW", "CREATE", "EDIT"}})
	none := f56Login(t, w, "notax", false, w.co, map[string][]string{"master.uom": {"VIEW"}})
	rule := func(kind, code, rate, from, to string) map[string]any {
		m := map[string]any{"kind": kind, "code": code, "rate": rate, "effectiveFrom": from, "source": "Synthetic fixture"}
		if to != "" {
			m["effectiveTo"] = to
		}
		return m
	}
	f56Want(t, none, 403, "GET", tr, nil, "")
	f56Want(t, reader, 403, "POST", tr, rule("gst_hsn", "8418", "5", "2026-04-01", ""), "super admin")
	f56Want(t, admin, 422, "POST", tr, rule("gst_hsn", "8418", "7", "2026-04-01", ""), "rate")
	f56Want(t, admin, 422, "POST", tr, rule("gst_hsn", "9999", "5", "2026-04-01", ""), "reference list")

	h1 := w.field(w.must(201, "POST", tr, rule("gst_hsn", "8418", "5", "2026-04-01", "2026-06-30")), "id")
	f56Want(t, admin, 422, "POST", tr, rule("gst_hsn", "8418", "12", "2026-06-30", ""), "overlap")
	w.must(201, "POST", tr, rule("gst_hsn", "8418", "12", "2026-07-01", ""))
	resolve := func(kind, code, day string) string {
		m := f56JSON(t, w.must(200, "GET", tr+"/resolve?kind="+kind+"&code="+code+"&date="+day, nil))
		r, _ := m["rule"].(map[string]any)
		if r == nil {
			return ""
		}
		return r["rate"].(string)
	}
	if a, b, c := resolve("gst_hsn", "8418", "2026-03-31"), resolve("gst_hsn", "8418", "2026-06-30"), resolve("gst_hsn", "8418", "2026-07-01"); a != "" || b != "5.00" || c != "12.00" {
		t.Fatalf("hsn resolution %q %q %q", a, b, c)
	}
	f56Want(t, admin, 409, "DELETE", ref+"/hsn-sac/"+hsn+"?version=1", nil, "dated tax references")

	// A posted invoice before any slab window.
	posted := w.field(w.must(201, "POST", w.base+"/sales/invoices", w.invoice), "id")
	f56Approve(t, w, "/sales/invoices", posted)
	saved := func() string {
		return f56Text(t, w, `SELECT i.total::text || '|' || i.cgst::text || '|' || l.gst_rate::text FROM sales_invoices i JOIN sales_invoice_lines l ON l.invoice_id = i.id WHERE i.id = $1`, posted)
	}
	before := saved()
	draft := w.field(w.must(201, "POST", w.base+"/sales/invoices", w.invoice), "id")
	po := w.field(w.must(201, "POST", w.base+"/purchase/orders", map[string]any{"branchId": w.br.String(), "partyId": w.sup, "orderDate": w.day, "untilDate": "2026-06-30", "lines": w.line}), "id")
	earlyBill := w.field(w.must(201, "POST", w.base+"/purchase/bills", map[string]any{"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "TX0", "supplierInvoiceDate": w.day,
		"billDate": w.day, "dueDate": w.day, "lines": w.line}), "id")

	// 18% is in effect only from 1 July 2026 after a window that ended in May.
	slab := w.field(w.must(201, "POST", tr, rule("gst_rate", "", "18", "2026-05-01", "2026-05-31")), "id")
	w.must(201, "POST", tr, rule("gst_rate", "", "18", "2026-07-01", ""))
	f56Want(t, admin, 422, "POST", w.base+"/sales/invoices", w.invoice, "not in effect")
	f56Want(t, admin, 422, "POST", w.base+"/sales/quotations", w.quote, "not in effect")
	bill := map[string]any{"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "TX1", "supplierInvoiceDate": w.day,
		"billDate": "2026-07-02", "dueDate": "2026-07-02", "lines": w.line}
	f56Want(t, admin, 422, "POST", w.base+"/purchase/bills", bill, "not in effect")
	bill["supplierInvoiceDate"] = "2026-07-01"
	w.must(201, "POST", w.base+"/purchase/bills", bill)
	f56Want(t, admin, 409, "POST", w.base+"/sales/invoices/"+draft+"/approve", map[string]any{"version": 1}, "tax_reference")
	f56Want(t, admin, 409, "POST", w.base+"/purchase/orders/"+po+"/approve", map[string]any{"version": 1}, "tax_reference")
	f56Want(t, admin, 409, "POST", w.base+"/purchase/bills/"+earlyBill+"/approve", map[string]any{"version": 1}, "tax_reference")
	later := map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": "2026-07-01", "dueDate": "2026-07-01", "lines": w.line}
	w.must(201, "POST", w.base+"/sales/invoices", later)
	for _, path := range []string{"/sales/invoices/options", "/purchase/bills/options", "/sales/orders/options"} {
		f56Want(t, admin, 200, "GET", w.base+path, nil, `"taxRules":[{`)
	}

	// An HSN default whose slab is out of effect is ambiguous.
	w.must(201, "POST", tr, rule("gst_rate", "", "12", "2026-07-01", "2026-07-10"))
	f56Want(t, admin, 409, "GET", tr+"/resolve?kind=gst_hsn&code=8418&date=2026-07-11", nil, "ambiguous_tax_reference")
	later["invoiceDate"], later["dueDate"] = "2026-07-11", "2026-07-11"
	f56Want(t, admin, 422, "POST", w.base+"/sales/invoices", later, "cannot be used")

	// TDS: the dated suggestion fills a blank rate; an entered rate stays.
	tds := rule("tds_section", "194c", "3.5", "2026-04-01", "2026-06-30")
	tds["threshold"] = "Synthetic threshold"
	t1 := w.field(w.must(201, "POST", tr, tds), "id")
	w.must(201, "POST", tr, rule("tds_section", "194C", "4.25", "2026-07-01", ""))
	w.must(201, "POST", tr, rule("tds_section", "194J_PROF", "6", "2026-04-01", ""))
	if r := resolve("tds_section", "194J_prof", w.day); r != "6.00" {
		t.Fatalf("tds code resolution %q", r)
	}
	opts := f56JSON(t, f56Want(t, admin, 200, "GET", w.base+"/finance/payments/options", nil, "Synthetic threshold"))
	acct := opts["accounts"].([]any)[0].(map[string]any)["id"]
	pay := func(day, rate string) map[string]any {
		return map[string]any{"kind": "payment", "branchId": w.br.String(), "partyId": w.sup, "accountId": acct, "date": day,
			"amount": "1000", "mode": "cash", "tdsSection": "194C", "tdsRate": rate, "tdsBase": "1000"}
	}
	p1 := w.field(w.must(201, "POST", w.base+"/finance/payments", pay(w.day, "")), "id")
	p2 := w.field(w.must(201, "POST", w.base+"/finance/payments", pay("2026-07-01", "")), "id")
	p3 := w.field(w.must(201, "POST", w.base+"/finance/payments", pay(w.day, "1")), "id")
	rate := func(id string) string { return f56Text(t, w, `SELECT tds_rate::text FROM payments WHERE id = $1`, id) }
	if rate(p1) != "3.50" || rate(p2) != "4.25" || rate(p3) != "1.00" {
		t.Fatalf("tds rates %s %s %s", rate(p1), rate(p2), rate(p3))
	}
	f56Approve(t, w, "/finance/payments", p1)
	f56Want(t, reader, 403, "PUT", tr+"/"+t1, map[string]any{"version": 1, "withdraw": true, "reason": "Synthetic"}, "")
	w.must(200, "PUT", tr+"/"+t1, map[string]any{"version": 1, "withdraw": true, "reason": "Synthetic withdrawal"})
	f56Want(t, admin, 422, "POST", w.base+"/finance/payments", pay(w.day, ""), "tdsRate")
	if rate(p1) != "3.50" {
		t.Fatal("a posted deduction changed")
	}

	// Closed periods.
	w.run(`INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
		SELECT $1, $2, '2526', '2025-04-01', '2026-03-31', 0, id FROM users WHERE is_super_admin`, uuid.New(), w.co)
	f56Want(t, admin, 422, "POST", tr, rule("gst_rate", "", "28", "2026-03-01", ""), "closed its books")
	g := testGSTIN("27", 41)
	w.run(`DO $$ BEGIN
		PERFORM set_config('app.gst_filing_scope', '` + w.co.String() + `|` + g + `|2026-04-01|2026-04-30', true);
		INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		SELECT gen_random_uuid(), '` + w.co.String() + `', '` + g + `', '2026-04-01', '2026-04-30', '{}', id FROM users WHERE is_super_admin;
	END $$`)
	f56Want(t, admin, 422, "PUT", tr+"/"+h1, map[string]any{"version": 1, "withdraw": true, "reason": "Synthetic"}, "filed GST")
	w.must(200, "PUT", tr+"/"+h1, map[string]any{"version": 1, "effectiveTo": "2026-06-20", "reason": "Synthetic end"})
	f56Want(t, admin, 409, "PUT", tr+"/"+h1, map[string]any{"version": 1, "effectiveTo": "2026-06-21", "reason": "Synthetic end"}, "changed_meanwhile")

	w.must(200, "PUT", tr+"/"+slab, map[string]any{"version": 1, "withdraw": true, "reason": "Synthetic withdrawal"})
	if saved() != before {
		t.Fatal("a posted invoice changed")
	}
	f56Want(t, reader, 200, "GET", tr+"/"+slab+"/history", nil, "master.tax_rule_withdrawn")
	f56Want(t, reader, 200, "GET", tr+"/"+h1+"/history", nil, "master.tax_rule_ended")
	f56Want(t, none, 403, "GET", tr+"/"+h1+"/history", nil, "")
	f56Want(t, admin, 200, "GET", "/g/"+w.g.String()+"/masters/tax-rules?kind=gst_hsn", nil, "Synthetic fixture")
}

// TestF56PartySnapshots is the T50 proof: Common documents and their conversions keep the party
// contacts and addresses they were saved with, later master changes do not reach a posted
// document, its print or export, legacy rows are marked, and company details stay scoped.
func TestF56PartySnapshots(t *testing.T) {
	w := newBillingWorld(t)
	admin := f56User(w.call)
	f56Stock(t, w)
	party, gstin := f56Party(t, w)
	w.run(`UPDATE customers SET email = 'old@example.invalid', phone = '9000000001' WHERE id = $1`, w.cust)
	w.run(`UPDATE suppliers SET email = 'oldsup@example.invalid', phone = '9000000002' WHERE id = $1`, w.sup)
	w.run(`INSERT INTO party_addresses (group_id, party_id, purpose, line1, pin, valid_from) VALUES ($1, $2, 'billing', 'Saved group lane', '400001', '2026-04-01')`, w.g, party)
	w.run(`INSERT INTO party_contacts (group_id, party_id, purpose, name, mobile1, valid_from) VALUES ($1, $2, 'main', 'Saved Contact', '9876500001', '2026-04-01'),
		($1, $2, 'purchase', 'Buying Desk', '9876500002', '2026-04-01')`, w.g, party)

	make := func(path string, body any) string {
		t.Helper()
		id := w.field(w.must(201, "POST", w.base+path, body), "id")
		f56Approve(t, w, path, id)
		return id
	}
	quo := make("/sales/quotations", w.quote)
	so := w.field(w.must(201, "POST", w.base+"/sales/quotations/"+quo+"/convert", map[string]any{"documentDate": w.day}), "id")
	f56Approve(t, w, "/sales/orders", so)
	po := make("/purchase/orders", w.purchaseOrder)
	po2 := make("/purchase/orders", w.purchaseOrder)
	ch := make("/sales/delivery-challans", map[string]any{"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}}})
	inv := make("/sales/invoices", w.invoice)
	bill := make("/purchase/bills", w.bill)
	opts := f56JSON(t, w.must(200, "GET", w.base+"/finance/payments/options", nil))
	acct := opts["accounts"].([]any)[0].(map[string]any)["id"]
	payBody := map[string]any{"kind": "payment", "branchId": w.br.String(), "partyId": w.sup, "accountId": acct, "date": w.day,
		"amount": "1000", "mode": "cash", "tdsSection": "194C", "tdsRate": "2", "tdsBase": "1000"}
	pay := make("/finance/payments", payBody)
	ses := w.field(w.must(201, "POST", w.base+"/pos/sessions", map[string]any{"branchId": w.br.String(), "openingCash": "0"}), "id")
	sale := w.field(w.must(201, "POST", w.base+"/pos/sales", map[string]any{"idempotencyKey": uuid.NewString(), "sessionId": ses, "customerGstin": gstin, "customerName": "Synthetic buyer",
		"lines": []map[string]any{{"itemId": w.item, "qty": "1", "price": "118"}}, "cash": "118"}), "id")

	// The masters change before the conversions.
	w.run(`UPDATE customers SET name = 'Changed customer', email = 'new@example.invalid', address = '{"line1":"Changed road","city":"Mumbai","postalCode":"400001"}' WHERE id = $1`, w.cust)
	w.run(`UPDATE suppliers SET name = 'Changed supplier', pan = $2, address = '{"line1":"Changed road","city":"Mumbai","postalCode":"400001"}' WHERE id = $1`, w.sup, gstin[2:12])
	w.run(`UPDATE party_addresses SET line1 = 'Changed group lane'`)
	w.run(`UPDATE party_contacts SET name = 'Changed Contact'`)

	convInv := w.field(w.must(201, "POST", w.base+"/sales/orders/"+so+"/convert", map[string]any{"documentDate": w.day}), "id")
	w.must(200, "PUT", w.base+"/sales/invoices/"+convInv, map[string]any{"version": 1, "branchId": w.br.String(), "customerId": w.cust,
		"invoiceDate": w.day, "dueDate": w.day, "lines": w.line})
	f56Approve(t, w, "/sales/invoices", convInv)
	convBill := w.field(w.must(201, "POST", w.base+"/purchase/orders/"+po+"/convert", map[string]any{"documentDate": w.day, "supplierInvoiceNo": "SN1", "supplierInvoiceDate": w.day}), "id")
	w.must(200, "PUT", w.base+"/purchase/bills/"+convBill, map[string]any{"version": 1, "branchId": w.br.String(), "supplierId": w.sup,
		"supplierInvoiceNo": "SN1", "supplierInvoiceDate": w.day, "billDate": w.day, "dueDate": w.day, "lines": w.billLine})
	f56Approve(t, w, "/purchase/bills", convBill)
	gr := make("/purchase/receipts", map[string]any{"orderId": po2, "receiptDate": w.day, "challanNo": "CH-S", "lines": []map[string]any{{"orderLineNo": 1, "quantity": "1"}}})
	grBill := w.field(w.must(201, "POST", w.base+"/purchase/receipts/"+gr+"/bill", map[string]any{"documentDate": w.day, "supplierInvoiceNo": "SN2", "supplierInvoiceDate": w.day}), "id")
	f56Approve(t, w, "/purchase/bills", grBill)
	cn := make("/sales/credit-notes", map[string]any{"docId": inv, "noteDate": w.day, "reason": "return", "notes": "Synthetic",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "100"}}})
	dn := make("/purchase/debit-notes", map[string]any{"docId": bill, "noteDate": w.day, "reason": "return", "notes": "Synthetic",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "60"}}})
	chInv := make("/sales/invoices", map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18", "challanLineNo": 1}}})

	docs := []struct{ path, id string }{
		{"/sales/quotations", quo}, {"/sales/orders", so}, {"/sales/invoices", inv}, {"/sales/invoices", convInv}, {"/sales/invoices", chInv},
		{"/sales/credit-notes", cn}, {"/purchase/orders", po}, {"/purchase/bills", bill}, {"/purchase/bills", convBill}, {"/purchase/bills", grBill},
		{"/purchase/receipts", gr}, {"/purchase/debit-notes", dn}, {"/finance/payments", pay},
	}
	// Downloads are spread over several synthetic readers to stay inside each one's export budget.
	var readers []f56User
	for _, n := range []string{"reader1", "reader2", "reader3", "reader4"} {
		readers = append(readers, f56Super(t, w, n))
	}
	exported := map[string]bool{}
	for i, d := range docs {
		u := readers[i%len(readers)]
		for _, suffix := range []string{"", "/print"} {
			b := string(f56Want(t, u, 200, "GET", w.base+d.path+"/"+d.id+suffix, nil, ""))
			if !strings.Contains(b, "Saved group lane") || !strings.Contains(b, "Saved Contact") || strings.Contains(b, "Changed") {
				t.Fatalf("%s/%s%s snapshot: %s", d.path, d.id, suffix, b)
			}
		}
		if !exported[d.path] {
			exported[d.path] = true
			b := string(f56Want(t, u, 200, "GET", w.base+d.path+"/export", nil, "Synthetic"))
			if strings.Contains(b, "Changed") {
				t.Fatalf("%s export used the changed master", d.path)
			}
		}
	}
	for _, path := range []string{"/sales/delivery-challans/" + ch, "/sales/delivery-challans/" + ch + "/billable", "/pos/sales/" + sale} {
		b := string(w.must(200, "GET", w.base+path, nil))
		if !strings.Contains(b, "Saved Contact") || strings.Contains(b, "Changed") {
			t.Fatalf("%s snapshot: %s", path, b)
		}
	}
	if !strings.Contains(string(w.must(200, "GET", w.base+"/purchase/bills/"+bill, nil)), "Buying Desk") {
		t.Fatal("the purchase contact is missing from the bill")
	}
	if b := string(w.must(200, "GET", w.base+"/finance/tds?from=2026-06-01&to=2026-06-30", nil)); strings.Contains(b, `"pan":"`+gstin[2:12]) {
		t.Fatalf("TDS register used the later PAN: %s", b)
	}
	w.must(200, "GET", w.base+"/sales/invoices/"+inv+"/pdf", nil)
	if _, err := w.pool.Exec(t.Context(), `UPDATE sales_invoices SET customer = '{}' WHERE id = $1`, inv); err == nil {
		t.Fatal("a posted snapshot was rewritten")
	}

	// A new document takes today's masters; a draft edit takes them again.
	fresh := w.field(w.must(201, "POST", w.base+"/finance/payments", payBody), "id")
	f56Want(t, admin, 200, "GET", w.base+"/finance/payments/"+fresh, nil, "Changed Contact")
	w.run(`UPDATE party_contacts SET name = 'Edited Contact'`)
	payBody["version"] = 1
	w.must(200, "PUT", w.base+"/finance/payments/"+fresh, payBody)
	f56Want(t, admin, 200, "GET", w.base+"/finance/payments/"+fresh, nil, "Edited Contact")

	// Group party details are withheld from a reader without the party right.
	clerk := f56Login(t, w, "clerk", false, w.co, map[string][]string{"sales.invoice": {"VIEW", "READ", "PRINT"}})
	b := string(f56Want(t, clerk, 200, "GET", w.base+"/sales/invoices/"+inv, nil, `"withheld"`))
	if strings.Contains(b, "Saved Contact") || !strings.Contains(b, "old@example.invalid") {
		t.Fatalf("clerk view: %s", b)
	}

	// Legacy evidence is kept as it was and marked.
	legacy := w.field(w.must(201, "POST", w.base+"/sales/quotations", w.quote), "id")
	w.run(`ALTER TABLE orders DISABLE TRIGGER a_document_party_snapshot`)
	w.run(`UPDATE orders SET party = party - 'partySnapshot' WHERE id = $1`, legacy)
	w.run(`ALTER TABLE orders ENABLE TRIGGER a_document_party_snapshot`)
	f56Approve(t, w, "/sales/quotations", legacy)
	legacySO := w.field(w.must(201, "POST", w.base+"/sales/quotations/"+legacy+"/convert", map[string]any{"documentDate": w.day}), "id")
	w.must(200, "PUT", w.base+"/sales/orders/"+legacySO, map[string]any{"version": 1, "branchId": w.br.String(), "partyId": w.cust,
		"orderDate": w.day, "untilDate": "2026-06-30", "lines": w.line})
	f56Want(t, admin, 200, "GET", w.base+"/sales/orders/"+legacySO, nil, `"legacy"`)
	w.run(`ALTER TABLE payments DISABLE TRIGGER a_document_party_snapshot`)
	w.run(`UPDATE payments SET party_snapshot = NULL WHERE id = $1`, pay)
	w.run(`ALTER TABLE payments ENABLE TRIGGER a_document_party_snapshot`)
	f56Want(t, admin, 200, "GET", w.base+"/finance/payments/"+pay+"/print", nil, `"legacy"`)

	// Another company's account is never read into a snapshot.
	co2 := f56Company(t, w, "F56C")
	if n := w.count(`SELECT count(*) FROM (SELECT document_account_party('` + co2.String() + `', 'customer', '` + w.cust + `', '2026-06-15') s) x WHERE s IS NOT NULL`); n != 0 {
		t.Fatal("a snapshot read another company's customer")
	}
	outsider := f56Login(t, w, "elsewhere", false, co2, map[string][]string{"sales.invoice": {"VIEW", "READ"}, "master.party": {"VIEW"}})
	if st, b := outsider("GET", w.base+"/sales/invoices/"+inv, nil); st == 200 {
		t.Fatalf("another company read the invoice: %s", b)
	}
}

// TestF56BackdatedPartySnapshots: a backdated voucher takes only the addresses and contacts valid
// on its own date, both ends of a validity included, and a conversion keeps its source's snapshot.
func TestF56BackdatedPartySnapshots(t *testing.T) {
	w := newBillingWorld(t)
	f56Stock(t, w)
	party, _ := f56Party(t, w)
	addr := func(line, from string, to any) {
		w.run(`INSERT INTO party_addresses (group_id, party_id, purpose, line1, valid_from, valid_to) VALUES ($1, $2, 'billing', $3, $4, $5)`, w.g, party, line, from, to)
	}
	contact := func(name, from string, to any) {
		w.run(`INSERT INTO party_contacts (group_id, party_id, purpose, name, mobile1, valid_from, valid_to) VALUES ($1, $2, 'main', $3, '9876500001', $4, $5)`, w.g, party, name, from, to)
	}
	addr("StartsThatDay", w.day, nil)
	addr("EndsThatDay", "2026-04-01", w.day)
	addr("ExpiredBefore", "2026-04-01", "2026-06-14")
	addr("StartsAfter", "2026-06-16", nil)
	contact("StartsThatDayContact", w.day, w.day)
	contact("ExpiredContact", "2026-04-01", "2026-06-14")
	// Added later with the default validity, which is the day it is entered.
	w.run(`INSERT INTO party_contacts (group_id, party_id, purpose, name, mobile1) VALUES ($1, $2, 'main', 'LaterContact', '9876500002')`, w.g, party)

	check := func(what, snap string) {
		t.Helper()
		for _, want := range []string{"StartsThatDay\"", "EndsThatDay", "StartsThatDayContact"} {
			if !strings.Contains(snap, want) {
				t.Fatalf("%s lacks %s: %s", what, want, snap)
			}
		}
		for _, not := range []string{"ExpiredBefore", "StartsAfter", "ExpiredContact", "LaterContact", "AddedLater"} {
			if strings.Contains(snap, not) {
				t.Fatalf("%s holds %s: %s", what, not, snap)
			}
		}
	}
	create := func(path string, body any) string {
		t.Helper()
		return w.field(w.must(201, "POST", w.base+path, body), "id")
	}
	opts := f56JSON(t, w.must(200, "GET", w.base+"/finance/payments/options", nil))
	acct := opts["accounts"].([]any)[0].(map[string]any)["id"]
	quo := create("/sales/quotations", w.quote)
	po := create("/purchase/orders", w.purchaseOrder)
	inv := create("/sales/invoices", w.invoice)
	bill := create("/purchase/bills", w.bill)
	ch := create("/sales/delivery-challans", map[string]any{"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}}})
	pay := create("/finance/payments", map[string]any{"kind": "receipt", "branchId": w.br.String(), "partyId": w.cust, "accountId": acct,
		"date": w.day, "amount": "100", "mode": "cash"})
	for _, d := range []struct{ table, col, id string }{
		{"orders", "party", quo}, {"orders", "party", po}, {"sales_invoices", "customer", inv}, {"purchase_bills", "supplier", bill},
		{"delivery_challans", "customer", ch}, {"payments", "party_snapshot", pay},
	} {
		check(d.table, f56Text(t, w, `SELECT `+d.col+`::text FROM `+d.table+` WHERE id = $1`, d.id))
	}
	for _, d := range []struct{ path, id string }{{"/sales/quotations", quo}, {"/purchase/orders", po}, {"/sales/invoices", inv}, {"/purchase/bills", bill}} {
		f56Approve(t, w, d.path, d.id)
	}
	posted := f56Text(t, w, `SELECT customer::text FROM sales_invoices WHERE id = $1`, inv)

	// A contact entered afterwards with a validity reaching back does not reach posted or converted vouchers.
	contact("AddedLater", "2026-04-01", nil)
	later := "2026-06-20"
	so := create("/sales/quotations/"+quo+"/convert", map[string]any{"documentDate": later})
	f56Approve(t, w, "/sales/orders", so)
	convInv := create("/sales/orders/"+so+"/convert", map[string]any{"documentDate": later})
	convBill := create("/purchase/orders/"+po+"/convert", map[string]any{"documentDate": later, "supplierInvoiceNo": "BD1", "supplierInvoiceDate": later})
	cn := create("/sales/credit-notes", map[string]any{"docId": inv, "noteDate": later, "reason": "return", "notes": "Synthetic",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "100"}}})
	for _, d := range []struct{ table, col, id string }{
		{"orders", "party", so}, {"sales_invoices", "customer", convInv}, {"purchase_bills", "supplier", convBill}, {"notes", "party", cn},
	} {
		check("converted "+d.table, f56Text(t, w, `SELECT `+d.col+`::text FROM `+d.table+` WHERE id = $1`, d.id))
	}
	if f56Text(t, w, `SELECT customer::text FROM sales_invoices WHERE id = $1`, inv) != posted {
		t.Fatal("a posted snapshot changed")
	}

	// A new voucher on the later date takes what is valid then.
	fresh := create("/sales/invoices", map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": later, "dueDate": later, "lines": w.line})
	snap := f56Text(t, w, `SELECT customer::text FROM sales_invoices WHERE id = $1`, fresh)
	if !strings.Contains(snap, "StartsAfter") || !strings.Contains(snap, "AddedLater") || strings.Contains(snap, "EndsThatDay") || strings.Contains(snap, "StartsThatDayContact") {
		t.Fatalf("later voucher: %s", snap)
	}
}
