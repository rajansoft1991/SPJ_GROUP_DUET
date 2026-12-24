package masters_test

// PM-03 database tests: other units of a group product. Real handlers, PostgreSQL with every
// migration applied (TEST_DATABASE_URL, skipped without it). Synthetic data only.

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
)

func unitsOf(out map[string]any) []map[string]any {
	list, _ := out["units"].([]any)
	var res []map[string]any
	for _, e := range list {
		res = append(res, e.(map[string]any))
	}
	return res
}

// A product counted in KGS may also be counted in BAG (1 BAG = 50 KGS). The conversion is exact to
// 6 decimals, shared by every company of the group, needs the product edit right at the group, never
// pairs two units of one known dimension, and locks once an item of the group is linked.
func TestProductOtherUnits(t *testing.T) {
	w := pmWorld(t)
	id := w.approved(w.create("pmEditor", "/masters/products", cement())) // unit KGS
	path := "/masters/products/" + id + "/units"

	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"unit": "KGS", "quantity": "1"}, "unit"},             // its own unit
		{map[string]any{"unit": "TON", "quantity": "1000"}, "unit"},          // same dimension as KGS (UM-02)
		{map[string]any{"unit": "BAG", "quantity": "0"}, "quantity"},         // not above 0
		{map[string]any{"unit": "BAG", "quantity": "0.0000001"}, "quantity"}, // over 6 decimals
		{map[string]any{"unit": "ZZZ", "quantity": "5"}, "unit"},             // not a unit of the group
	} {
		if st, out := w.call("pmEditor", http.MethodPost, w.a1, path, c.body); st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	if st, _ := w.call("pmCompanyEditor", http.MethodPost, w.a1, path, map[string]any{"unit": "BAG", "quantity": "50"}); st != http.StatusForbidden {
		t.Fatalf("company-level editor: %d", st)
	}
	st, out := w.call("pmEditor", http.MethodPost, w.a1, path, map[string]any{"unit": "bag", "quantity": "50.000"})
	if st != http.StatusCreated || out["unit"] != "BAG" || out["quantity"] != "50" {
		t.Fatalf("add BAG: %d %v", st, out)
	}
	bag := out["id"].(string)
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, path, map[string]any{"unit": "BAG", "quantity": "45"}); st != http.StatusUnprocessableEntity || fieldOf(out, "unit") == "" {
		t.Fatalf("second BAG: %d %v", st, out)
	}

	// Seen the same from company A2, never from group B.
	st, out = w.call("pmViewer", http.MethodGet, w.a2, path, nil)
	if st != http.StatusOK || len(unitsOf(out)) != 1 || unitsOf(out)[0]["quantity"] != "50" || out["unit"] != "KGS" {
		t.Fatalf("A2: %d %v", st, out)
	}
	if st, _ := w.call("pmOther", http.MethodGet, w.b1, path, nil); st != http.StatusNotFound {
		t.Fatalf("group B: %d", st)
	}

	// Change from an old version is refused; the unit itself cannot change.
	upath := path + "/" + bag
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"quantity": "49.5", "version": 1}); st != http.StatusOK || out["quantity"] != "49.5" {
		t.Fatalf("change: %d %v", st, out)
	}
	if st, _ := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"quantity": "50", "version": 1}); st != http.StatusConflict {
		t.Fatalf("stale: %d", st)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"unit": "BOX", "version": 2}); st != http.StatusUnprocessableEntity || fieldOf(out, "unit") == "" {
		t.Fatalf("unit change: %d %v", st, out)
	}

	// Once an item of the group is linked, the quantity locks; making it inactive still works.
	ctx := context.Background()
	err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a2}, nil, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate, product_id)
			VALUES ($1, $2, 'PPC1', 'PPC Cement', '2523', 'KGS', 18, $3)`, uuid.New(), w.a2, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"quantity": "50", "version": 2}); st != http.StatusUnprocessableEntity || fieldOf(out, "quantity") == "" {
		t.Fatalf("locked change: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"isActive": false, "version": 2}); st != http.StatusOK || out["active"] != false {
		t.Fatalf("deactivate: %d %v", st, out)
	}

	// The product's history records each step.
	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/"+id+"/history", nil)
	n := 0
	for _, h := range out["history"].([]any) {
		switch h.(map[string]any)["action"] {
		case "master.product_unit_added", "master.product_unit_changed":
			n++
		}
	}
	if n != 3 {
		t.Fatalf("history: %v", out)
	}
}
