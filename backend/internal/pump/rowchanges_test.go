package pump

import "testing"

// Two unchanged tender rows of one mode by two salesmen, swapped, show no change; an edit shows one
// field change on that row; a deletion shows one deleted row.
func TestRowChangesRepeatedKeys(t *testing.T) {
	a := map[string]any{"mopId": "m1", "mode": "cash", "amount": "100.00", "salesman": "A"}
	b := map[string]any{"mopId": "m1", "mode": "cash", "amount": "200.00", "salesman": "B"}
	before := map[string][]map[string]any{"tenders": {a, b}}
	if c := rowChanges(before, map[string][]map[string]any{"tenders": {b, a}}); len(c) != 0 {
		t.Fatalf("swapped unchanged rows: %+v", c)
	}
	b2 := map[string]any{"mopId": "m1", "mode": "cash", "amount": "250.00", "salesman": "B"}
	c := rowChanges(before, map[string][]map[string]any{"tenders": {b2, a}})
	if len(c) != 1 || c[0].Action != "changed" || len(c[0].Fields) != 1 || c[0].Fields["amount"] != [2]any{"200.00", "250.00"} {
		t.Fatalf("edited row: %+v", c)
	}
	c = rowChanges(before, map[string][]map[string]any{"tenders": {b}})
	if len(c) != 1 || c[0].Action != "deleted" || c[0].Row["salesman"] != "A" {
		t.Fatalf("deleted row: %+v", c)
	}
	// An older record with no rows for a section reads without error.
	if c := rowChanges(map[string][]map[string]any{}, map[string][]map[string]any{}); len(c) != 0 {
		t.Fatalf("empty: %+v", c)
	}
}
