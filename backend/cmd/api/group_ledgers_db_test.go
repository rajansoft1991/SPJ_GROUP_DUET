package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestGroupLedgersNarrowing is the Duet D2.6 proof for group common income and expense ledgers on
// synthetic data: a common ledger is open at every branch by default, an optional one is closed
// until the company opens it; a company may close a ledger or open it for chosen branches only, a
// branch added later is not taken in, a closed company wins; every change needs a reason and is
// audited; opening links one company account, and the group and kind of a ledger never change.
func TestGroupLedgersNarrowing(t *testing.T) {
	w := newBillingWorld(t, "finance")
	base := w.base + "/masters/ledgers"
	open := func(ledger string, branch uuid.UUID) bool {
		t.Helper()
		var ok bool
		if err := w.pool.QueryRow(t.Context(), `SELECT group_ledger_open($1, $2, $3)`, w.co, branch, ledger).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	rent := w.field(w.must(201, "POST", base, map[string]any{"code": "RENT", "name": "Rent", "groupCode": "indirect_expenses", "kind": "common"}), "id")
	freight := w.field(w.must(201, "POST", base, map[string]any{"code": "FUELFRT", "name": "Fuel freight", "groupCode": "direct_expenses", "kind": "optional"}), "id")
	if st, b := w.call("POST", base, map[string]any{"code": "CASH2", "name": "Cash two", "groupCode": "cash_bank", "kind": "common"}); st != 422 || !strings.Contains(string(b), "groupCode") {
		t.Fatalf("non income/expense group: %d %s", st, b)
	}
	if st, _ := w.call("POST", base, map[string]any{"code": "RENT2", "name": "rent", "groupCode": "indirect_expenses", "kind": "common"}); st != 422 {
		t.Fatalf("duplicate name: %d", st)
	}
	if !open(rent, w.br) || open(freight, w.br) {
		t.Fatal("defaults: common open, optional closed")
	}
	// A reason is needed; opening the optional ledger for one branch only.
	if st, b := w.call("PUT", base+"/"+freight+"/scope", map[string]any{"enabled": true}); st != 422 || !strings.Contains(string(b), "reason") {
		t.Fatalf("no reason: %d %s", st, b)
	}
	var sc struct {
		Enabled bool
		Account *string
	}
	if err := json.Unmarshal(w.must(200, "PUT", base+"/"+freight+"/scope", map[string]any{"enabled": true, "branchMode": "selected", "branchIds": []string{w.br.String()}, "reason": "Pump delivery branch"}), &sc); err != nil {
		t.Fatal(err)
	}
	if !sc.Enabled || sc.Account == nil || *sc.Account != "FUELFRT" || !open(freight, w.br) {
		t.Fatalf("opened: %+v", sc)
	}
	// A branch added later is not taken in by the chosen list.
	loc2, br2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'GLB2', 'Later branch')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'GLB2', 'Later branch', 'branch', '{}'::jsonb)`, br2, w.co, loc2)
	if open(freight, br2) || !open(rent, br2) {
		t.Fatal("later branch: chosen list must not take it in; common stays open")
	}
	// Closing the company wins over any branch; reopening keeps the one linked account.
	w.must(200, "PUT", base+"/"+rent+"/scope", map[string]any{"enabled": false, "reason": "Rent booked at head office only"})
	if open(rent, w.br) || open(rent, br2) {
		t.Fatal("closed company must close every branch")
	}
	w.must(200, "PUT", base+"/"+freight+"/scope", map[string]any{"enabled": true, "reason": "All branches now"})
	w.must(200, "PUT", base+"/"+freight+"/scope", map[string]any{"enabled": true, "branchMode": "selected", "branchIds": []string{br2.String()}, "reason": "Only the later branch"})
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM accounts WHERE company_id = '%s' AND group_ledger_id = '%s'`, w.co, freight)); n != 1 {
		t.Fatalf("linked accounts: %d", n)
	}
	// The group and kind stay; the scope list shows the company's choice and the default.
	if st, _ := w.call("PUT", base+"/"+rent, map[string]any{"name": "Rent", "kind": "optional", "version": 1}); st != 422 {
		t.Fatalf("kind change: %d", st)
	}
	var list struct {
		Ledgers []struct {
			Ledger     struct{ Code string }
			Enabled    bool
			Default    bool
			BranchMode string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/scope", nil), &list); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range list.Ledgers {
		got[l.Ledger.Code] = fmt.Sprintf("%v/%v/%s", l.Enabled, l.Default, l.BranchMode)
	}
	if got["RENT"] != "false/false/all" || got["FUELFRT"] != "true/false/selected" {
		t.Fatalf("scope list: %v", got)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE action = 'master.ledger_scope_changed' AND company_id = '%s'`, w.co)); n != 4 {
		t.Fatalf("scope audit: %d", n)
	}
}

// TestGroupLedgerPosting is the Duet D2.6 posting proof: a common ledger has its own account in each
// company by default; once the company closes it, a journal on it is refused on create and a draft
// saved while it was open is refused on approve; a posted entry stays in the ledger and its cancel
// still goes through; reopening lets entries in again.
func TestGroupLedgerPosting(t *testing.T) {
	w := newBillingWorld(t, "finance")
	base := w.base + "/masters/ledgers"
	rent := w.field(w.must(201, "POST", base, map[string]any{"code": "RENTX", "name": "Shop rent", "groupCode": "indirect_expenses", "kind": "common"}), "id")
	var rentAcc uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT id FROM accounts WHERE company_id = $1 AND group_ledger_id = $2`, w.co, rent).Scan(&rentAcc); err != nil {
		t.Fatalf("common ledger has no company account by default: %v", err)
	}
	cash := uuid.New()
	w.run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1198', 'Ledger test cash', 'cash_bank', 'asset')`, cash, w.co)
	journal := func(amount string) map[string]any {
		return map[string]any{"branchId": w.br.String(), "date": w.day, "narration": "Synthetic rent",
			"lines": []map[string]any{{"accountId": rentAcc.String(), "debit": amount}, {"accountId": cash.String(), "credit": amount}}}
	}
	approve := func(id string) (int, []byte) {
		return w.call("POST", w.base+"/finance/journals/"+id+"/approve", map[string]any{})
	}
	// Open by default: a journal posts.
	posted := w.field(w.must(201, "POST", w.base+"/finance/journals", journal("500.00")), "id")
	if st, b := approve(posted); st != 200 {
		t.Fatalf("approve on open ledger: %d %s", st, b)
	}
	draft := w.field(w.must(201, "POST", w.base+"/finance/journals", journal("300.00")), "id")
	// The company closes the ledger.
	w.must(200, "PUT", base+"/"+rent+"/scope", map[string]any{"enabled": false, "reason": "Rent booked at head office only"})
	if st, b := w.call("POST", w.base+"/finance/journals", journal("200.00")); st != 409 || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("create on closed ledger: %d %s", st, b)
	}
	if st, b := approve(draft); st != 409 || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("approve old draft on closed ledger: %d %s", st, b)
	}
	// The posted entry stays and its cancel goes through.
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE l.account_id = '%s' AND e.status = 'posted'`, rentAcc)); n != 1 {
		t.Fatalf("posted rent lines: %d", n)
	}
	w.must(204, "POST", w.base+"/finance/journals/"+posted+"/cancel", map[string]any{"reason": "Booked twice"})
	// Reopened: the old draft posts.
	w.must(200, "PUT", base+"/"+rent+"/scope", map[string]any{"enabled": true, "reason": "Branch pays its own rent again"})
	if st, b := approve(draft); st != 200 {
		t.Fatalf("approve after reopening: %d %s", st, b)
	}
	// Each company keeps its own account: a second company of the group gets one too.
	co2 := uuid.New()
	insertCompany(t, w.pool, co2, w.g, "GLC2", "Second synthetic company", uuid.Nil)
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM accounts WHERE company_id = '%s' AND group_ledger_id = '%s'`, co2, rent)); n != 1 {
		t.Fatalf("new company account: %d", n)
	}
}
