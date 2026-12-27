package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// TestMakerPackKeepsOtherBuckets checks that a named dispatch and its reversal change packed
// and loose only for that manufacturer and pack. Synthetic data only.
func TestMakerPackKeepsOtherBuckets(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	pid := ""
	if err := w.pool.QueryRow(t.Context(), `SELECT product_id::text FROM items WHERE id = $1`, item).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "PUT", w.base+"/masters/products/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{
		{"manufacturerId": mw.makerA.String(), "packingSizeIds": []string{mw.p500.String(), mw.p1k.String()}},
		{"manufacturerId": mw.makerB.String(), "packingSizeIds": []string{mw.p1k.String()}},
	}})
	approve := func(path, id string) {
		t.Helper()
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+path+"/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+path+"/"+id+"/approve", map[string]any{"version": doc.Version})
	}
	adjust := func(line map[string]any) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
			"branchId": w.br.String(), "date": w.day, "reason": "opening", "lines": []map[string]any{line},
		}), "id")
		approve("/inventory/adjustments", id)
	}
	bucket := func(maker, pack any) (string, string) {
		t.Helper()
		var packed, loose string
		err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(packed_packs)::text, trim_scale(loose_qty)::text
			FROM pack_buckets WHERE item_id = $1 AND manufacturer_id IS NOT DISTINCT FROM $2 AND packing_size_id IS NOT DISTINCT FROM $3`,
			item, maker, pack).Scan(&packed, &loose)
		if err != nil {
			t.Fatal(err)
		}
		return packed, loose
	}

	w.run(`UPDATE products SET manufacturer_required = false WHERE id = $1`, pid)
	adjust(map[string]any{"itemId": item, "quantity": "2", "rate": "40"})
	w.run(`UPDATE products SET manufacturer_required = true WHERE id = $1`, pid)
	w.run(`INSERT INTO pack_buckets (company_id, branch_id, item_id, packed_packs, loose_qty, pack_size, pack_unit, base_unit)
		VALUES ($1, $2, $3, 2, 1, 0.5, 'GMX', 'KGX')`, w.co, w.br, item)

	bill := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
		"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "MKF1",
		"supplierInvoiceDate": w.day, "billDate": w.day, "dueDate": w.day,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209",
			"unit": "KGX", "quantity": "5", "rate": "40", "gstRate": "0", "manufacturerId": mw.makerA.String(), "packId": mw.p1k.String()}},
	}), "id")
	approve("/purchase/bills", bill)
	w.mustH(http.StatusCreated, "POST", w.base+"/inventory/pack-conversions", map[string]any{
		"branchId": w.br.String(), "itemId": item, "kind": "classify", "packs": "2",
		"manufacturerId": mw.makerA.String(), "packId": mw.p1k.String(),
	}, uuid.NewString())

	beforePacked, beforeLoose := bucket(nil, nil)
	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "manufacturerId": mw.makerA.String(), "packId": mw.p1k.String()}},
	}), "id")
	approve("/sales/delivery-challans", ch)
	packed, loose := bucket(nil, nil)
	if packed != beforePacked || loose != beforeLoose {
		t.Fatalf("dispatch changed unassigned packed %s loose %s, want %s %s", packed, loose, beforePacked, beforeLoose)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/cancel", map[string]any{})
	packed, loose = bucket(nil, nil)
	if packed != beforePacked || loose != beforeLoose {
		t.Fatalf("reversal changed unassigned packed %s loose %s, want %s %s", packed, loose, beforePacked, beforeLoose)
	}
	var unnamedMoves int
	if err := w.pool.QueryRow(t.Context(), `SELECT count(*) FROM stock_moves
		WHERE item_id = $1 AND doc_type = 'sales.delivery_challan' AND manufacturer_id IS NULL`, item).Scan(&unnamedMoves); err != nil {
		t.Fatal(err)
	}
	if unnamedMoves != 0 {
		t.Fatalf("named challan moves left unnamed: %d", unnamedMoves)
	}
}

// TestMakerPackBackdated checks manufacturer and pack stock on the document date and keeps a
// later outward move of that same stock covered. Synthetic data only.
func TestMakerPackBackdated(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	pid := ""
	if err := w.pool.QueryRow(t.Context(), `SELECT product_id::text FROM items WHERE id = $1`, item).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "PUT", w.base+"/masters/products/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{
		{"manufacturerId": mw.makerA.String(), "packingSizeIds": []string{mw.p1k.String()}},
		{"manufacturerId": mw.makerB.String(), "packingSizeIds": []string{mw.p1k.String()}},
	}})
	approve := func(path, id string) (int, []byte) {
		t.Helper()
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+path+"/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		return w.call("POST", w.base+path+"/"+id+"/approve", map[string]any{"version": doc.Version})
	}
	bill := func(day, maker, qty, no string) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
			"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": no,
			"supplierInvoiceDate": day, "billDate": day, "dueDate": day,
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209",
				"unit": "KGX", "quantity": qty, "rate": "40", "gstRate": "0", "manufacturerId": maker, "packId": mw.p1k.String()}},
		}), "id")
		if st, b := approve("/purchase/bills", id); st != http.StatusOK {
			t.Fatalf("bill %s: %d %s", no, st, b)
		}
	}
	challan := func(day, maker, qty string) string {
		return w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
			"branchId": w.br.String(), "customerId": w.cust, "challanDate": day,
			"lines": []map[string]any{{"itemId": item, "quantity": qty, "manufacturerId": maker, "packId": mw.p1k.String()}},
		}), "id")
	}

	have := func(maker uuid.UUID) string {
		t.Helper()
		var qty string
		if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves
			WHERE item_id = $1 AND manufacturer_id = $2 AND packing_size_id = $3`, item, maker, mw.p1k).Scan(&qty); err != nil {
			t.Fatal(err)
		}
		return qty
	}

	bill("2026-06-14", mw.makerB.String(), "2", "MKB0")
	bill("2026-06-16", mw.makerA.String(), "2", "MKB1")
	early := challan("2026-06-15", mw.makerA.String(), "1")
	if st, b := approve("/sales/delivery-challans", early); st != http.StatusConflict {
		t.Fatalf("backdated sale covered by a later receipt: %d %s", st, b)
	}
	if have(mw.makerA) != "2" || have(mw.makerB) != "2" {
		t.Fatalf("refused backdated sale changed maker stock A %s B %s", have(mw.makerA), have(mw.makerB))
	}

	clear := challan("2026-06-16", mw.makerA.String(), "2")
	if st, b := approve("/sales/delivery-challans", clear); st != http.StatusOK {
		t.Fatalf("same-day sale of the later receipt: %d %s", st, b)
	}
	bill("2026-06-14", mw.makerA.String(), "2", "MKB2")
	later := challan("2026-06-16", mw.makerA.String(), "2")
	if st, b := approve("/sales/delivery-challans", later); st != http.StatusOK {
		t.Fatalf("later sale: %d %s", st, b)
	}
	mid := challan("2026-06-15", mw.makerA.String(), "1")
	if st, b := approve("/sales/delivery-challans", mid); st != http.StatusConflict {
		t.Fatalf("backdated sale took stock a later entry already used: %d %s", st, b)
	}
	if have(mw.makerA) != "0" || have(mw.makerB) != "2" {
		t.Fatalf("later maker balance after refused backdated sale A %s B %s", have(mw.makerA), have(mw.makerB))
	}
	other := challan("2026-06-15", mw.makerB.String(), "3")
	if st, b := approve("/sales/delivery-challans", other); st != http.StatusConflict {
		t.Fatalf("other manufacturer covered the shortage: %d %s", st, b)
	}
}
