package masters_test

// LIST-03: a Universal Master View List can be limited to the masters created in a period, read as
// days in India; with no dates nothing is limited, so pickers and forms still see every master.
// Synthetic data only; needs TEST_DATABASE_URL.

import (
	"net/http"
	"strings"
	"testing"
)

func TestMasterListsCreatedPeriod(t *testing.T) {
	w := pmWorld(t)
	w.user("ptyEditor", w.role(w.gA, "L3PTY", "master.party:VIEW", "master.party:CREATE", "master.party:EDIT"), "group")
	old := w.create("pmEditor", "/masters/products", cement())
	edge := w.create("pmEditor", "/masters/products", map[string]any{"code": "SUGAR", "name": "Sugar", "kind": "goods", "hsn": "1701", "gstRate": "5", "unit": "KGS"})
	w.create("pmEditor", "/masters/products", map[string]any{"code": "SALT", "name": "Salt", "kind": "goods", "hsn": "2501", "gstRate": "5", "unit": "KGS"})
	// Old: a year back. Edge: 20:00 UTC on 31 March is 01:30 IST on 1 April, the first day of the year.
	w.sql(`UPDATE products SET created_at = '2025-05-10 10:00:00+05:30' WHERE id = $1`, old)
	w.sql(`UPDATE products SET created_at = '2026-03-31 20:00:00+00' WHERE id = $1`, edge)
	list := func(user, path string) []string {
		t.Helper()
		st, out := w.call(user, http.MethodGet, w.a1, path, nil)
		if st != http.StatusOK {
			t.Fatalf("%s: %d %v", path, st, out)
		}
		var c []string
		for _, key := range []string{"products", "entries", "units", "parties"} {
			if l, ok := out[key].([]any); ok {
				for _, x := range l {
					m := x.(map[string]any)
					if v, ok := m["code"].(string); ok {
						c = append(c, v)
					}
				}
			}
		}
		return c
	}
	if got := strings.Join(list("pmViewer", "/masters/products"), ","); got != "CEM-PPC,SALT,SUGAR" {
		t.Fatalf("no dates, every product: %s", got)
	}
	if got := strings.Join(list("pmViewer", "/masters/products?from=2026-04-01&to=2099-12-31"), ","); got != "SALT,SUGAR" {
		t.Fatalf("this year from 1 April, India's day: %s", got)
	}
	if got := strings.Join(list("pmViewer", "/masters/products?from=2025-04-01&to=2026-03-31"), ","); got != "CEM-PPC" {
		t.Fatalf("last year: %s", got)
	}
	t.Log("products: no dates lists all 3; 1 April onwards counts a product made at 01:30 IST on 1 April (20:00 UTC on 31 March); last year has only the old one")

	if st, out := w.call("pmViewer", http.MethodGet, w.a1, "/masters/products?from=2026-05-01&to=2026-04-01", nil); st != http.StatusUnprocessableEntity || fieldOf(out, "from") == "" {
		t.Fatalf("reversed dates: %d %v", st, out)
	}
	if st, out := w.call("pmViewer", http.MethodGet, w.a1, "/masters/products?to=31-03-2026", nil); st != http.StatusUnprocessableEntity || fieldOf(out, "to") == "" {
		t.Fatalf("bad date: %d %v", st, out)
	}

	pg := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"})
	w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "STL", "name": "Steel"})
	w.sql(`UPDATE product_groups SET created_at = '2025-06-01 12:00:00+05:30' WHERE id = $1`, pg)
	if got := strings.Join(list("pgViewer", "/masters/product-groups?from=2026-04-01"), ","); got != "STL" {
		t.Fatalf("product groups: %s", got)
	}
	if st, _ := w.call("groupEditor", http.MethodPost, w.a1, "/masters/units", map[string]any{"code": "MT", "name": "Metric tonnes"}); st != http.StatusCreated {
		t.Fatalf("unit: %d", st)
	}
	w.sql(`UPDATE units_of_measure SET created_at = '2024-01-01 00:00:00+05:30' WHERE group_id = $1 AND code <> 'MT'`, w.gA)
	if got := list("viewer", "/masters/units?from=2026-04-01"); len(got) != 1 || got[0] != "MT" {
		t.Fatalf("units: %v", got)
	}
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	if st != http.StatusCreated {
		t.Fatalf("party: %d %v", st, out)
	}
	w.sql(`UPDATE parties SET created_at = '2025-04-02 09:00:00+05:30' WHERE id = $1`, out["id"])
	if n := len(list("ptyEditor", "/masters/parties?status=all&from=2026-04-01")); n != 0 {
		t.Fatalf("parties this year: %d", n)
	}
	if n := len(list("ptyEditor", "/masters/parties?status=all&from=2025-04-01&to=2026-03-31")); n != 1 {
		t.Fatalf("parties last year: %d", n)
	}
	t.Log("product groups, units and parties follow the same dates")
}
