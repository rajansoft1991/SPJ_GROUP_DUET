package masters_test

// PARTY-03 database tests: a new account joins its party by its GSTIN, and a party's balances are
// shown company by company, never netted, only where the user may read the company's ledgers.
// Synthetic data only.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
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
