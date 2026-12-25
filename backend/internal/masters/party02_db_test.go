package masters_test

// PARTY-02 database tests: customer and supplier roles of a group party. Real handlers, PostgreSQL
// with every migration applied (TEST_DATABASE_URL, skipped without it). Synthetic PANs and GSTINs
// only (valid shape and check character, made up for tests).

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func party02World(t *testing.T) *world {
	w := partyWorld(t)
	for _, c := range []uuid.UUID{w.a1, w.a2, w.b1} {
		w.sql(`INSERT INTO company_modules (company_id, module_id, enabled)
			SELECT $1, id, true FROM modules WHERE code IN ('sales', 'purchase') ON CONFLICT DO NOTHING`, c)
	}
	link := w.role(w.gA, "ACLINK", "master.party:VIEW", "sales.customer:VIEW", "sales.customer:EDIT", "purchase.supplier:VIEW", "purchase.supplier:EDIT")
	w.user("acLinker", link, "group")
	conf := w.role(w.gA, "ACCONF", "master.party:VIEW", "master.party:APPROVE", "sales.customer:VIEW", "sales.customer:EDIT")
	w.user("acConfirmer", conf, "group")
	look := w.role(w.gA, "ACLOOK", "master.party:VIEW", "sales.customer:VIEW")
	w.user("acLooker", look, "group")
	return w
}

// account adds a company's customer or supplier directly, as today's screens would.
func (w *world) account(table string, company uuid.UUID, code, name, gstin string) uuid.UUID {
	w.t.Helper()
	id := uuid.New()
	var g any
	state := "20"
	if gstin != "" {
		g, state = gstin, gstin[:2]
	}
	w.sql(`INSERT INTO `+table+` (id, company_id, code, name, gstin, state_code) VALUES ($1, $2, $3, $4, $5, $6)`, id, company, code, name, g, state)
	return id
}

func (w *world) approvedParty(body map[string]any) string {
	w.t.Helper()
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", body)
	if st != http.StatusCreated {
		w.t.Fatalf("party: %d %v", st, out)
	}
	id := out["id"].(string)
	if st, out := w.call("ptyApprover", http.MethodPost, w.a1, "/masters/parties/"+id+"/approve", map[string]any{"version": 1}); st != http.StatusOK {
		w.t.Fatalf("approve: %d %v", st, out)
	}
	return id
}

func TestPartyAccounts(t *testing.T) {
	w := party02World(t)
	// C1 exists before its party is approved, like every account today: it is not linked by itself
	// (PARTY-03 links only accounts created after the party).
	c1 := w.account("customers", w.a1, "C1", "Shiva Steel Jharkhand", gstinS1) // registration of S
	s1 := w.account("suppliers", w.a2, "S1", "Shiva Steel", gstinS1)
	s := w.approvedParty(map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	// R stays pending for now: an unapproved party takes no accounts.
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{"legalName": "Ram Traders", "pan": panR})
	if st != http.StatusCreated {
		t.Fatalf("R: %d %v", st, out)
	}
	r := out["id"].(string)

	c2 := w.account("customers", w.a1, "C2", "Shiva Steel Bihar office", gstinS2) // only S's PAN
	c4 := w.account("customers", w.a1, "C4", "Ram Traders", gstinR)               // PAN of R, R pending
	c5 := w.account("customers", w.a1, "C5", "Shiva Steel Private Limited", "")   // same name, no GSTIN
	// Review: only accounts with a GSTIN, each with its party and how it matches; nothing linked.
	st, out = w.call("acLooker", http.MethodGet, w.a1, "/masters/parties/account-review?role=customer", nil)
	if st != http.StatusOK || out["canLink"] != false || out["canConfirmPAN"] != false {
		t.Fatalf("review: %d %v", st, out)
	}
	seen := map[string]string{}
	for _, x := range out["accounts"].([]any) {
		a := x.(map[string]any)
		m := "none"
		if c, ok := a["candidate"].(map[string]any); ok {
			m = c["match"].(string) + ":" + c["code"].(string)
		}
		seen[a["code"].(string)] = m
	}
	if seen["C1"] != "gstin:PTY00001" || seen["C2"] != "pan:PTY00001" || seen["C4"] != "none" {
		t.Fatalf("review matches: %v", seen)
	}
	if _, ok := seen["C5"]; ok {
		t.Fatal("an account without a GSTIN was offered (would be a name match)")
	}
	if n := w.count(`SELECT count(*) FROM customers WHERE party_id IS NOT NULL AND company_id = $1`, w.a1); n != 0 {
		t.Fatalf("linked by review: %d", n)
	}

	link := func(user, party, role string, id uuid.UUID) (int, map[string]any) {
		return w.call(user, http.MethodPost, w.a1, "/masters/parties/"+party+"/accounts", map[string]any{"role": role, "accountId": id})
	}
	if st, _ := link("acLooker", s, "customer", c1); st != http.StatusForbidden {
		t.Fatalf("link without customer edit: %d", st)
	}
	if st, out := link("acLinker", s, "customer", c1); st != http.StatusOK || out["match"] != "gstin" {
		t.Fatalf("GSTIN match: %d %v", st, out)
	}
	// PAN only: needs a master approver of parties.
	if st, out := link("acLinker", s, "customer", c2); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "accountId"), "only its PAN matches") {
		t.Fatalf("PAN-only by a plain linker: %d %v", st, out)
	}
	if st, out := link("acConfirmer", s, "customer", c2); st != http.StatusOK || out["match"] != "pan" {
		t.Fatalf("PAN-only confirmed: %d %v", st, out)
	}
	// Pending party, name match, other company's account: refused.
	if st, out := link("acConfirmer", r, "customer", c4); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "partyId"), "not approved") {
		t.Fatalf("pending party: %d %v", st, out)
	}
	if st, out := link("acConfirmer", s, "customer", c5); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "accountId"), "Nothing is linked by name") {
		t.Fatalf("name only: %d %v", st, out)
	}
	if st, _ := link("acLinker", s, "supplier", s1); st != http.StatusUnprocessableEntity {
		t.Fatalf("A2 supplier from A1: %d", st)
	}
	if st, out := w.call("acLinker", http.MethodPost, w.a2, "/masters/parties/"+s+"/accounts", map[string]any{"role": "supplier", "accountId": s1}); st != http.StatusOK {
		t.Fatalf("supplier in A2: %d %v", st, out)
	}

	// The party's roles across the group: customer in A1, supplier in A2; group B sees nothing.
	st, out = w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties/"+s+"/accounts", nil)
	if st != http.StatusOK || out["customer"] != true || out["supplier"] != true || len(out["accounts"].([]any)) != 3 {
		t.Fatalf("accounts: %d %v", st, out)
	}
	if st, _ := w.call("ptyOther", http.MethodGet, w.b1, "/masters/parties/"+s+"/accounts", nil); st != http.StatusNotFound {
		t.Fatalf("group B accounts: %d", st)
	}

	// The database keeps a linked account's GSTIN on the party's PAN and inside its group.
	ctx := context.Background()
	if _, err := w.pool.Exec(ctx, `UPDATE customers SET gstin = $2 WHERE id = $1`, c1, gstinR); err == nil || !strings.Contains(err.Error(), "carry its party") {
		t.Fatalf("GSTIN of a linked customer changed: %v", err)
	}
	if _, err := w.pool.Exec(ctx, `UPDATE customers SET gstin = NULL WHERE id = $1`, c1); err == nil {
		t.Fatal("GSTIN of a linked customer removed")
	}
	bCust := w.account("customers", w.b1, "BC1", "Shiva Steel", gstinS1)
	if _, err := w.pool.Exec(ctx, `UPDATE customers SET party_id = $2 WHERE id = $1`, bCust, s); err == nil || !strings.Contains(err.Error(), "own group") {
		t.Fatalf("group B account linked to group A party: %v", err)
	}

	// Unlink a mistaken link: the account keeps its fields and may change its GSTIN again.
	if st, _ := w.call("acLinker", http.MethodPost, w.a1, "/masters/parties/"+s+"/accounts/customer/"+c2.String()+"/unlink", nil); st != http.StatusNoContent {
		t.Fatalf("unlink: %d", st)
	}
	if n := w.count(`SELECT count(*) FROM customers WHERE id = $1 AND party_id IS NULL AND gstin = $2`, c2, gstinS2); n != 1 {
		t.Fatal("unlink changed the customer")
	}
	if _, err := w.pool.Exec(ctx, `UPDATE customers SET gstin = $2 WHERE id = $1`, c2, gstinR); err != nil {
		t.Fatalf("GSTIN after unlink: %v", err)
	}

	// History on the party records each link with how it matched.
	_, out = w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties/"+s+"/history", nil)
	pan := false
	for _, x := range out["history"].([]any) {
		e := x.(map[string]any)
		if e["action"] == "master.party_customer_linked" && e["details"].(map[string]any)["match"] == "pan" {
			pan = true
		}
	}
	if !pan {
		t.Fatalf("history: %v", out)
	}
}
