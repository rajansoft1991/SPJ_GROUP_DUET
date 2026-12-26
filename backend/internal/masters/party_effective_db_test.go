package masters_test

// DUET-FIX 09: one rule for when a party's registration counts, the same in the automatic link,
// the review list, a manual link and a new account made from the party, judged on the Indian day.
// Synthetic data only.

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPartyRegistrationEffectiveDay(t *testing.T) {
	w := party02World(t)
	maker := w.role(w.gA, "ACMAKE", "master.party:VIEW", "sales.customer:VIEW", "sales.customer:CREATE", "purchase.supplier:VIEW", "purchase.supplier:CREATE")
	w.user("acMaker", maker, "group")
	s := w.approvedParty(map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	ist := time.Now().In(time.FixedZone("IST", 5*3600+1800))
	today, tomorrow := ist.Format("2006-01-02"), ist.AddDate(0, 0, 1).Format("2006-01-02")
	const (
		notYet = gstinS2           // takes effect tomorrow (Bihar)
		ended  = "27AABCS1234F1Z7" // cancelled from today (Maharashtra)
		fresh  = "21AABCS1234F1Z8" // took effect today (Odisha)
	)
	add := func(gstin, from string, cancelled any) {
		w.sql(`INSERT INTO party_gstins (group_id, party_id, gstin, state_code, valid_from, cancelled_from)
			SELECT group_id, id, $2, substr($2, 1, 2), $3::date, $4::date FROM parties WHERE id = $1`, s, gstin, from, cancelled)
	}
	add(notYet, tomorrow, nil)
	add(ended, "2019-04-01", today)
	add(fresh, today, nil)

	// The automatic link counts only a registration in effect on the Indian day.
	a := w.account("customers", w.a1, "E1", "Shiva Steel Bihar", notYet)
	b := w.account("customers", w.a1, "E2", "Shiva Steel Mumbai", ended)
	c := w.account("customers", w.a1, "E3", "Shiva Steel Odisha", fresh)
	for id, want := range map[uuid.UUID]int{a: 0, b: 0, c: 1} {
		if n := w.count(`SELECT count(*) FROM customers WHERE id = $1 AND party_id = $2`, id, s); n != want {
			t.Fatalf("auto link of %s: %d, want %d", id, n, want)
		}
	}

	// The review list offers the others as a PAN-only match, never as an exact one.
	st, out := w.call("acLooker", http.MethodGet, w.a1, "/masters/parties/account-review?role=customer", nil)
	if st != http.StatusOK {
		t.Fatalf("review: %d %v", st, out)
	}
	seen := map[string]string{}
	for _, x := range out["accounts"].([]any) {
		r := x.(map[string]any)
		if cand, ok := r["candidate"].(map[string]any); ok {
			seen[r["code"].(string)] = cand["match"].(string)
		}
	}
	if seen["E1"] != "pan" || seen["E2"] != "pan" {
		t.Fatalf("review matches: %v", seen)
	}

	// A manual link of such an account needs a master approver of parties, like any PAN-only match.
	link := func(user string, id uuid.UUID) (int, map[string]any) {
		return w.call(user, http.MethodPost, w.a1, "/masters/parties/"+s+"/accounts", map[string]any{"role": "customer", "accountId": id})
	}
	for _, id := range []uuid.UUID{a, b} {
		if st, out := link("acLinker", id); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "accountId"), "only its PAN matches") {
			t.Fatalf("plain linker on a registration not in effect: %d %v", st, out)
		}
	}
	if st, out := link("acConfirmer", a); st != http.StatusOK || out["match"] != "pan" {
		t.Fatalf("confirmed: %d %v", st, out)
	}

	// A new account is made only from a registration in effect today.
	_, out = w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties?q="+panS, nil)
	regs := map[string]string{}
	for _, x := range parties(out)[0]["gstins"].([]any) {
		g := x.(map[string]any)
		regs[g["gstin"].(string)] = g["id"].(string)
	}
	mk := func(gstin string) (int, map[string]any) {
		return w.call("acMaker", http.MethodPost, w.a2, "/masters/parties/"+s+"/accounts/new", map[string]any{"role": "supplier", "gstinId": regs[gstin], "creditDays": 30})
	}
	for _, g := range []string{notYet, ended} {
		if st, out := mk(g); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "gstinId"), "in effect today") {
			t.Fatalf("new account from %s: %d %v", g, st, out)
		}
	}
	if st, out := mk(fresh); st != http.StatusCreated {
		t.Fatalf("new account from a registration in effect today: %d %v", st, out)
	}

	// Links made earlier stay when a registration ends later.
	w.sql(`UPDATE party_gstins SET cancelled_from = $2::date WHERE party_id = $1 AND gstin = $3`, s, tomorrow, fresh)
	if n := w.count(`SELECT count(*) FROM customers WHERE id = $1 AND party_id = $2`, c, s); n != 1 {
		t.Fatal("an earlier link was dropped")
	}
}
