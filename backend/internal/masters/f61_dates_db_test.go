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
