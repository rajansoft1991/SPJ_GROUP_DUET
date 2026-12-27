package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestPackConversion: classify keeps total stock, a replay returns the same conversion, loose sale
// cannot be turned off while loose stock remains, and a whole-pack sale is allowed after it is off.
func TestPackConversion(t *testing.T) {
	w := newBillingWorld(t)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", w.adjust), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	prod, pack := uuid.New(), uuid.New()
	w.run(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code) VALUES ($1, $2, 'PK1', 'One piece', 'Pack', 1, 'NOS')`, pack, w.g)
	w.run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, packing_size_id, approval_status, allow_loose_sale) VALUES ($1, $2, 'PKPROD', 'Packed goods', 'goods', '8418', 18, 'NOS', $3, 'approved', true)`, prod, w.g, pack)
	w.run(`UPDATE items SET product_id = $2 WHERE id = $1`, w.item, prod)
	var def string
	if err := w.pool.QueryRow(t.Context(), `SELECT column_default FROM information_schema.columns WHERE table_name = 'products' AND column_name = 'allow_loose_sale'`).Scan(&def); err != nil || def != "false" {
		t.Fatalf("new products must start with Allow Loose Sale No, default %q %v", def, err)
	}
	fresh := uuid.New()
	w.run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status) VALUES ($1, $2, 'NEWLOOSE', 'New goods', 'goods', '8418', 18, 'NOS', 'approved')`, fresh, w.g)
	var loose bool
	if err := w.pool.QueryRow(t.Context(), `SELECT allow_loose_sale FROM products WHERE id = $1`, fresh).Scan(&loose); err != nil || loose {
		t.Fatalf("a new product must start with Allow Loose Sale No: %v %v", loose, err)
	}

	if st, b := w.call("PUT", w.base+"/masters/products/"+prod.String()+"/loose-sale", map[string]any{"allowLooseSale": false, "reason": "Pack only"}); st != http.StatusConflict || !strings.Contains(string(b), "loose_stock") {
		t.Fatalf("loose stock still open: %d %s", st, b)
	}

	body := map[string]any{"branchId": w.br.String(), "itemId": w.item, "kind": "classify", "packs": "2"}
	key := uuid.NewString()
	first := w.field(w.mustH(http.StatusCreated, "POST", w.base+"/inventory/pack-conversions", body, key), "id")
	again := w.field(w.mustH(http.StatusOK, "POST", w.base+"/inventory/pack-conversions", body, key), "id")
	if first != again {
		t.Fatalf("replay %s then %s", first, again)
	}
	if w.count(`SELECT count(*) FROM pack_conversions`) != 1 {
		t.Fatal("replay wrote a second conversion")
	}
	if got := w.count(`SELECT COALESCE(sum(qty),0)::int FROM stock_moves WHERE item_id = '` + w.item + `'`); got != 2 {
		t.Fatalf("stock changed to %d", got)
	}

	w.must(http.StatusOK, "PUT", w.base+"/masters/products/"+prod.String()+"/loose-sale", map[string]any{"allowLooseSale": false, "reason": "Pack only"})
	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", w.invoice), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": doc["version"]})

	if st, b := w.call("GET", w.base+"/inventory/pack-conversions", nil); st != http.StatusOK || !strings.Contains(string(b), first) {
		t.Fatalf("history: %d %s", st, b)
	}
}

func (w *billingWorld) mustH(want int, method, path string, body any, key string) []byte {
	w.t.Helper()
	st, b := w.callH(method, path, body, map[string]string{"Idempotency-Key": key})
	if st != want {
		w.t.Fatalf("%s %s: %d %s", method, path, st, b)
	}
	return b
}
