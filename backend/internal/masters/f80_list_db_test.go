package masters_test

import (
	"net/http"
	"testing"
)

// TestF80ListDatesLoad is the F80 list proof on a group master: Current Quarter
// and All Dates return permitted rows with no missing or repeated ids, and All
// Dates is a superset of the quarter list.
func TestF80ListDatesLoad(t *testing.T) {
	w := newWorld(t)
	ids := func(query string) []string {
		t.Helper()
		status, out := w.call("viewer", http.MethodGet, w.a1, "/masters/units"+query, nil)
		if status != http.StatusOK {
			t.Fatalf("list %s: %d %v", query, status, out)
		}
		seen := map[string]bool{}
		var got []string
		for _, u := range out["units"].([]any) {
			id := u.(map[string]any)["id"].(string)
			if seen[id] {
				t.Fatalf("repeated unit %s on %s", id, query)
			}
			seen[id] = true
			got = append(got, id)
		}
		return got
	}
	quarter := ids("?from=2026-10-01&to=2026-12-24")
	all := ids("")
	have := map[string]bool{}
	for _, id := range all {
		have[id] = true
	}
	for _, id := range quarter {
		if !have[id] {
			t.Fatalf("quarter unit %s missing from All Dates", id)
		}
	}
	if len(all) < len(quarter) {
		t.Fatalf("All Dates %d < quarter %d", len(all), len(quarter))
	}
}
