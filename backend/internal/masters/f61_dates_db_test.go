package masters_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestF61ListDates is the F61 proof for a group master list: a date range hides an
// older unit, a request with no dates still finds it, and both companies of the
// group use the same filter. Lookups that send no dates stay unfiltered.
func TestF61ListDates(t *testing.T) {
	w := newWorld(t)
	if status, out := w.call("groupEditor", http.MethodPost, w.a1, "/masters/units", map[string]any{"code": "OLDUNT", "name": "Old unit"}); status != http.StatusCreated {
		t.Fatalf("create unit: %d %v", status, out)
	}
	w.sql(`UPDATE units_of_measure SET created_at = $1 WHERE group_id = $2 AND code = 'OLDUNT'`,
		time.Date(2025, 1, 15, 6, 0, 0, 0, time.UTC), w.gA)

	listed := func(company uuid.UUID, query string) bool {
		t.Helper()
		status, out := w.call("viewer", http.MethodGet, company, "/masters/units"+query, nil)
		if status != http.StatusOK {
			t.Fatalf("list %s: %d %v", query, status, out)
		}
		for _, u := range out["units"].([]any) {
			if u.(map[string]any)["code"] == "OLDUNT" {
				return true
			}
		}
		return false
	}

	if !listed(w.a1, "") {
		t.Fatal("lookup without dates hid an old authorised unit")
	}
	if listed(w.a1, "?from=2026-10-01&to=2026-12-24") {
		t.Fatal("a quarter list still showed a unit created before the quarter")
	}
	if listed(w.a2, "?from=2026-10-01&to=2026-12-24") {
		t.Fatal("the other company of the group used a different date filter")
	}
	if !listed(w.a1, "?from=2025-01-01&to=2025-01-31") {
		t.Fatal("custom range missed the old unit")
	}
}

// TestF61PartyListDates: the Party View List takes the same dates (LIST-03 gap fix): a range hides
// a party created before it, and a request with no dates still lists it.
func TestF61PartyListDates(t *testing.T) {
	w := partyWorld(t)
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	if st != http.StatusCreated {
		t.Fatalf("party: %d %v", st, out)
	}
	w.sql(`UPDATE parties SET created_at = $1 WHERE id = $2`, time.Date(2025, 4, 2, 4, 0, 0, 0, time.UTC), out["id"])
	count := func(query string) int {
		t.Helper()
		st, out := w.call("ptyEditor", http.MethodGet, w.a1, "/masters/parties?status=all"+query, nil)
		if st != http.StatusOK {
			t.Fatalf("list %s: %d %v", query, st, out)
		}
		return len(parties(out))
	}
	if count("") != 1 {
		t.Fatal("a list without dates hid the party")
	}
	if count("&from=2026-04-01&to=2026-12-24") != 0 {
		t.Fatal("this year's list showed a party created last year")
	}
	if count("&from=2025-04-01&to=2026-03-31") != 1 {
		t.Fatal("last year's list missed the party")
	}
}
