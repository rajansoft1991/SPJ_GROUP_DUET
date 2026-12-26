package masters_test

// PARTY-03 database tests: a new account joins its party by its GSTIN, and a party's balances are
// shown company by company, never netted, only where the user may read the company's ledgers.
// Synthetic data only.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// postParty posts one balanced journal on the company: debit for a customer, credit for a supplier.
func (w *world) postParty(company uuid.UUID, role string, party uuid.UUID, amount string) {
	w.t.Helper()
	ctx := context.Background()
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	run := func(q string, args ...any) {
		w.t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			w.t.Fatalf("%v\n%s", err, q)
		}
	}
	var group uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, company).Scan(&group); err != nil {
		w.t.Fatal(err)
	}
	loc, branch, partyAcct, other, entry := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	code := strings.ToUpper("L" + entry.String()[:3])
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, group, code)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, $4, $4, 'branch')`, branch, company, loc, code)
	grp, ogrp, onat := "receivables", "sales", "income"
	if role == "supplier" {
		grp, ogrp, onat = "payables", "direct_expenses", "expense"
	}
	nat := map[string]string{"receivables": "asset", "payables": "liability"}[grp]
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, $3, 'Party', $4, $5), ($6, $2, $7, 'Other', $8, $9)`,
		partyAcct, company, "P"+code, grp, nat, other, "O"+code, ogrp, onat)
	user := w.users["ptyEditor"]
	run(`INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, 'manual', '2026-06-01', $4::numeric, 'posted', $5, $5, now())`, entry, company, branch, amount, user)
	dr, cr := partyAcct, other
	if role == "supplier" {
		dr, cr = other, partyAcct
	}
	line := func(no int, acct uuid.UUID, side string) {
		w.t.Helper()
		var pt, pid any
		if acct == partyAcct {
			pt, pid = role, party
		}
		run(`INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, `+side+`)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric)`, entry, no, company, branch, acct, pt, pid, amount)
	}
	line(1, dr, "debit")
	line(2, cr, "credit")
	if err := tx.Commit(ctx); err != nil {
		w.t.Fatal(err)
	}
}

func TestPartyAutoLinkAndBalances(t *testing.T) {
	w := party02World(t)
	s := w.approvedParty(map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{"legalName": "Ram Traders", "pan": panR,
		"gstins": []map[string]any{{"gstin": gstinR, "validFrom": "2019-04-01"}}})
	if st != http.StatusCreated {
		t.Fatalf("R: %d %v", st, out)
	}

	// New accounts: a registration of an approved party links by itself; PAN only, a pending party
	// or another group never does.
	c1 := w.account("customers", w.a1, "N1", "Shiva Steel", gstinS1)
	c2 := w.account("customers", w.a1, "N2", "Shiva Steel Bihar", gstinS2)
	c3 := w.account("customers", w.a1, "N3", "Ram Traders", gstinR)
	s1 := w.account("suppliers", w.a2, "NS1", "Shiva Steel", gstinS1)
	b1 := w.account("customers", w.b1, "NB1", "Shiva Steel", gstinS1)
	for id, want := range map[uuid.UUID]string{c1: s, c2: "", c3: "", b1: ""} {
		var got *uuid.UUID
		if err := w.pool.QueryRow(context.Background(), `SELECT party_id FROM customers WHERE id = $1`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if (want == "") != (got == nil) || (got != nil && got.String() != want) {
			t.Fatalf("customer %s linked to %v, want %q", id, got, want)
		}
	}
	if n := w.count(`SELECT count(*) FROM suppliers WHERE id = $1 AND party_id = $2`, s1, s); n != 1 {
		t.Fatal("new supplier not linked by its registration")
	}

	// Balances: 1,000 receivable in A1, 400 payable in A2, shown apart and never netted.
	w.postParty(w.a1, "customer", c1, "1000.00")
	w.postParty(w.a2, "supplier", s1, "400.00")
	ledger := w.role(w.gA, "PTYLEDGER", "master.party:VIEW", "finance.account:VIEW", "finance.account:READ")
	w.user("ptyLedger", ledger, "group")
	w.sql(`INSERT INTO company_modules (company_id, module_id, enabled)
		SELECT c, id, true FROM modules, unnest($1::uuid[]) c WHERE code = 'finance' ON CONFLICT DO NOTHING`, []uuid.UUID{w.a1, w.a2})
	st, out = w.call("ptyLedger", http.MethodGet, w.a1, "/masters/parties/"+s+"/balances", nil)
	if st != http.StatusOK || out["hiddenCompanies"] != float64(0) {
		t.Fatalf("balances: %d %v", st, out)
	}
	got := map[string]string{}
	for _, x := range out["balances"].([]any) {
		b := x.(map[string]any)
		got[b["companyCode"].(string)+"/"+b["role"].(string)] = b["balance"].(string)
	}
	if got["COA1/customer"] != "1000.00" || got["COA2/supplier"] != "-400.00" || len(got) != 2 {
		t.Fatalf("balances: %v", got)
	}

	// Without the right to read ledgers, the companies are counted, not shown.
	st, out = w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties/"+s+"/balances", nil)
	if st != http.StatusOK || len(out["balances"].([]any)) != 0 || out["hiddenCompanies"] != float64(2) {
		t.Fatalf("no ledger right: %d %v", st, out)
	}
	if st, _ := w.call("ptyOther", http.MethodGet, w.b1, "/masters/parties/"+s+"/balances", nil); st != http.StatusNotFound {
		t.Fatalf("group B: %d", st)
	}
}

// PARTY-04: one ledger across the group, each line led by its company's code; each company keeps its
// own running balance; only companies whose ledgers the user may read.
func TestPartyLedger(t *testing.T) {
	w := party02World(t)
	s := w.approvedParty(map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	c1 := w.account("customers", w.a1, "N1", "Shiva Steel", gstinS1)
	s1 := w.account("suppliers", w.a2, "NS1", "Shiva Steel", gstinS1)
	w.postParty(w.a1, "customer", c1, "1000.00") // 2026-06-01
	w.postParty(w.a2, "supplier", s1, "400.00")  // 2026-06-01
	w.postParty(w.a1, "customer", c1, "250.00")
	ledger := w.role(w.gA, "PTYLEDGER", "master.party:VIEW", "finance.account:VIEW", "finance.account:READ")
	w.user("ptyLedger", ledger, "group")
	w.sql(`INSERT INTO company_modules (company_id, module_id, enabled)
		SELECT c, id, true FROM modules, unnest($1::uuid[]) c WHERE code = 'finance' ON CONFLICT DO NOTHING`, []uuid.UUID{w.a1, w.a2})

	st, out := w.call("ptyLedger", http.MethodGet, w.a1, "/masters/parties/"+s+"/ledger?from=2026-04-01&to=2027-03-31", nil)
	if st != http.StatusOK || out["hiddenCompanies"] != float64(0) || out["truncated"] != false {
		t.Fatalf("ledger: %d %v", st, out)
	}
	lines := out["lines"].([]any)
	if len(lines) != 3 {
		t.Fatalf("lines: %v", lines)
	}
	last := map[string]string{}
	for _, x := range lines {
		l := x.(map[string]any)
		if l["companyCode"] == "" || l["date"] != "2026-06-01" {
			t.Fatalf("line: %v", l)
		}
		last[l["companyCode"].(string)] = l["balance"].(string)
	}
	// Each company runs its own balance; 1,250 receivable in A1 is never netted with 400 payable in A2.
	if last["COA1"] != "1250.00" || last["COA2"] != "-400.00" {
		t.Fatalf("running balances: %v", last)
	}
	closing := map[string]string{}
	for _, x := range out["accounts"].([]any) {
		a := x.(map[string]any)
		closing[a["companyCode"].(string)] = a["opening"].(string) + "|" + a["closing"].(string)
	}
	if closing["COA1"] != "0.00|1250.00" || closing["COA2"] != "0.00|-400.00" {
		t.Fatalf("accounts: %v", closing)
	}
	// DUET-FIX 05: totals per company and role, and one group total per side, from the full
	// account summaries; customer and supplier sides are never set off; every line names its kind.
	totals := func(out map[string]any, key string) map[string]string {
		m := map[string]string{}
		for _, x := range out[key].([]any) {
			tt := x.(map[string]any)
			code, _ := tt["companyCode"].(string)
			m[code+"/"+tt["role"].(string)] = fmt.Sprint(tt["opening"], "|", tt["debit"], "|", tt["credit"], "|", tt["closing"])
		}
		return m
	}
	if g := totals(out, "groupTotals"); g["/customer"] != "0.00|1250.00|0.00|1250.00" || g["/supplier"] != "0.00|0.00|400.00|-400.00" || len(g) != 2 {
		t.Fatalf("group totals: %v", g)
	}
	if c := totals(out, "companyTotals"); c["COA1/customer"] != "0.00|1250.00|0.00|1250.00" || c["COA2/supplier"] != "0.00|0.00|400.00|-400.00" {
		t.Fatalf("company totals: %v", c)
	}
	w.sql(`UPDATE journal_entries e SET voucher_type = 'RF' FROM journal_lines l
		WHERE l.entry_id = e.id AND l.party_id = $1 AND l.debit = 250`, c1)
	_, out = w.call("ptyLedger", http.MethodGet, w.a1, "/masters/parties/"+s+"/ledger?from=2026-04-01&to=2027-03-31", nil)
	kinds := map[string]int{}
	for _, x := range out["lines"].([]any) {
		kinds[x.(map[string]any)["type"].(string)]++
	}
	if kinds["Refund"] != 1 || kinds["Journal voucher"] != 2 {
		t.Fatalf("line kinds: %v", kinds)
	}
	// A later period opens with the earlier balance and has no lines.
	_, out = w.call("ptyLedger", http.MethodGet, w.a1, "/masters/parties/"+s+"/ledger?from=2026-07-01&to=2026-07-31", nil)
	if len(out["lines"].([]any)) != 0 {
		t.Fatalf("July lines: %v", out["lines"])
	}
	for _, x := range out["accounts"].([]any) {
		if a := x.(map[string]any); a["companyCode"] == "COA1" && a["opening"] != "1250.00" {
			t.Fatalf("July opening: %v", a)
		}
	}
	// Bad period; no ledger right; group B.
	if st, out := w.call("ptyLedger", http.MethodGet, w.a1, "/masters/parties/"+s+"/ledger?from=2026-08-01&to=2026-07-01", nil); st != http.StatusUnprocessableEntity || fieldOf(out, "to") == "" {
		t.Fatalf("reversed period: %d %v", st, out)
	}
	if st, out := w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties/"+s+"/ledger?from=2026-04-01&to=2027-03-31", nil); st != http.StatusOK || len(out["lines"].([]any)) != 0 || out["hiddenCompanies"] != float64(2) {
		t.Fatalf("no ledger right: %d %v", st, out)
	}
	if st, _ := w.call("ptyOther", http.MethodGet, w.b1, "/masters/parties/"+s+"/ledger", nil); st != http.StatusNotFound {
		t.Fatalf("group B: %d", st)
	}
}

// PARTY-05: a company makes its own customer or supplier from a party's registration, linked at once;
// never twice for one GSTIN; needs the right to add accounts in the company.
func TestPartyNewAccount(t *testing.T) {
	w := party02World(t)
	maker := w.role(w.gA, "ACMAKE", "master.party:VIEW", "sales.customer:VIEW", "sales.customer:CREATE", "purchase.supplier:VIEW", "purchase.supplier:CREATE")
	w.user("acMaker", maker, "group")
	s := w.approvedParty(map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}, {"gstin": gstinS2, "validFrom": "2020-01-01"}}})
	_, out := w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties?q="+panS, nil)
	regs := map[string]string{}
	for _, x := range parties(out)[0]["gstins"].([]any) {
		g := x.(map[string]any)
		regs[g["gstin"].(string)] = g["id"].(string)
	}
	make := func(user string, company uuid.UUID, role, gstin string) (int, map[string]any) {
		return w.call(user, http.MethodPost, company, "/masters/parties/"+s+"/accounts/new", map[string]any{"role": role, "gstinId": regs[gstin], "creditDays": 45})
	}
	if st, _ := make("acLinker", w.a1, "customer", gstinS1); st != http.StatusForbidden {
		t.Fatalf("without the right to add customers: %d", st)
	}
	st, out := make("acMaker", w.a1, "customer", gstinS1)
	if st != http.StatusCreated || out["code"] != "C0001" {
		t.Fatalf("make customer: %d %v", st, out)
	}
	if n := w.count(`SELECT count(*) FROM customers WHERE id = $1 AND party_id = $2 AND name = 'Shiva Steel Private Limited' AND gstin = $3 AND state_code = '20' AND credit_days = 45`, out["id"], s, gstinS1); n != 1 {
		t.Fatal("customer not made from the party")
	}
	if st, out := make("acMaker", w.a1, "customer", gstinS1); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "gstinId"), "C0001") {
		t.Fatalf("second customer with the GSTIN: %d %v", st, out)
	}
	st, out = make("acMaker", w.a2, "supplier", gstinS2)
	if st != http.StatusCreated || out["code"] != "S0001" {
		t.Fatalf("make supplier: %d %v", st, out)
	}
	if n := w.count(`SELECT count(*) FROM suppliers WHERE id = $1 AND party_id = $2 AND pan = $3 AND state_code = '10'`, out["id"], s, panS); n != 1 {
		t.Fatal("supplier not made from the party")
	}
	if st, out := w.call("acMaker", http.MethodPost, w.a1, "/masters/parties/"+s+"/accounts/new", map[string]any{"role": "customer", "gstinId": uuid.New()}); st != http.StatusUnprocessableEntity || fieldOf(out, "gstinId") == "" {
		t.Fatalf("unknown registration: %d %v", st, out)
	}
	if st, _ := w.call("ptyOther", http.MethodPost, w.b1, "/masters/parties/"+s+"/accounts/new", map[string]any{"role": "customer", "gstinId": regs[gstinS1]}); st != http.StatusForbidden && st != http.StatusNotFound {
		t.Fatalf("group B: %d", st)
	}
}

// raw calls the router and returns the status, the body as text and the content type.
func (w *world) raw(user string, company uuid.UUID, path string) (int, string, string) {
	w.t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/c/"+company.String()+path, nil)
	r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: w.users[user]}))
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, r)
	return rec.Code, rec.Body.String(), rec.Header().Get("Content-Type")
}

// PARTY-06: the party ledger as CSV, only where the user may read and download ledgers; audited.
func TestPartyLedgerExport(t *testing.T) {
	w := party02World(t)
	s := w.approvedParty(map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	c1 := w.account("customers", w.a1, "N1", "Shiva Steel", gstinS1)
	s1 := w.account("suppliers", w.a2, "NS1", "Shiva Steel", gstinS1)
	w.postParty(w.a1, "customer", c1, "1000.00")
	w.postParty(w.a2, "supplier", s1, "400.00")
	w.sql(`INSERT INTO company_modules (company_id, module_id, enabled)
		SELECT c, id, true FROM modules, unnest($1::uuid[]) c WHERE code = 'finance' ON CONFLICT DO NOTHING`, []uuid.UUID{w.a1, w.a2})
	read := w.role(w.gA, "PTYREAD", "master.party:VIEW", "finance.account:VIEW", "finance.account:READ")
	w.user("ptyReader", read, "group")
	down := w.role(w.gA, "PTYDOWN", "master.party:VIEW", "finance.account:VIEW", "finance.account:READ", "finance.account:DOWNLOAD")
	w.user("ptyDownloader", down, "group")

	path := "/masters/parties/" + s + "/ledger/export?from=2026-04-01&to=2027-03-31"
	if st, _, _ := w.raw("ptyReader", w.a1, path); st != http.StatusForbidden {
		t.Fatalf("without download: %d", st)
	}
	st, body, ctype := w.raw("ptyDownloader", w.a1, path)
	if st != http.StatusOK || !strings.HasPrefix(ctype, "text/csv") {
		t.Fatalf("export: %d %s %s", st, ctype, body)
	}
	for _, want := range []string{"PTY00001 Shiva Steel Private Limited", "COA1,customer,N1", "COA2,supplier,NS1", "2026-06-01,COA1,customer,N1", ",1000.00", "-400.00",
		"All companies shown,customer,1,,0.00,1000.00,0.00,1000.00", "All companies shown,supplier,1,,0.00,0.00,400.00,-400.00", ",Journal voucher,"} {
		if !strings.Contains(body, want) {
			t.Fatalf("export lacks %q:\n%s", want, body)
		}
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE action = 'master.party_ledger_exported' AND entity_id = $1`, s); n != 1 {
		t.Fatalf("export audit: %d", n)
	}
	if st, _, _ := w.raw("ptyDownloader", w.a1, "/masters/parties/"+s+"/ledger/export?from=2026-08-01&to=2026-07-01"); st != http.StatusUnprocessableEntity {
		t.Fatalf("reversed period: %d", st)
	}

	// DUET-FIX 04: the shared download guard. A mandatory audit row that cannot be written
	// refuses the download before any business data is sent.
	w.sql(`CREATE OR REPLACE FUNCTION duet_fix04_refuse() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.action = 'master.party_ledger_exported' THEN RAISE EXCEPTION 'synthetic audit failure'; END IF; RETURN NEW; END $$`)
	w.sql(`CREATE TRIGGER duet_fix04_refuse BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION duet_fix04_refuse()`)
	st, body, _ = w.raw("ptyDownloader", w.a1, path)
	w.sql(`DROP TRIGGER duet_fix04_refuse ON audit_log`)
	w.sql(`DROP FUNCTION duet_fix04_refuse()`)
	if st == http.StatusOK || strings.Contains(body, "Shiva Steel") || strings.Contains(body, "1000.00") {
		t.Fatalf("export with the audit row refused: %d %s", st, body)
	}
	// Paused exports stop at the guard, with nothing recorded as exported.
	w.sql(`INSERT INTO security_incidents (kind, user_id, restricted_until) VALUES ('export_burst', $1, now() + interval '1 hour')`, w.users["ptyDownloader"])
	st, body, _ = w.raw("ptyDownloader", w.a1, path)
	if st != http.StatusTooManyRequests || !strings.Contains(body, "exports_paused") || strings.Contains(body, "Shiva Steel") {
		t.Fatalf("export while paused: %d %s", st, body)
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE action = 'master.party_ledger_exported' AND entity_id = $1`, s); n != 1 {
		t.Fatalf("export audit after the refused downloads: %d, want 1", n)
	}
}
