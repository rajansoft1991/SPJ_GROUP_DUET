package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestMakerPackStock keeps two manufacturers and two packs apart on receipt, issue, transfer,
// cancel and pack opening. Unnamed stock stays unnamed. A linked challan invoice moves no stock.
// Synthetic data only.
func TestMakerPackStock(t *testing.T) {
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

	godown, other := uuid.New(), uuid.New()
	w.run(`INSERT INTO godowns (id, company_id, branch_id, code, name) VALUES ($1, $2, $3, 'GA', 'Source'), ($4, $2, $3, 'GB', 'Dest')`,
		godown, w.co, w.br, other)

	approve := func(path, id string) {
		t.Helper()
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+path+"/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+path+"/"+id+"/approve", map[string]any{"version": doc.Version})
	}
	bill := func(maker, pack any, qty, no string) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
			"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": no,
			"supplierInvoiceDate": w.day, "billDate": w.day, "dueDate": w.day,
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209",
				"unit": "KGX", "quantity": qty, "rate": "40", "gstRate": "0", "manufacturerId": maker, "packId": pack}},
		}), "id")
		approve("/purchase/bills", id)
	}
	adjust := func(line map[string]any) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
			"branchId": w.br.String(), "date": w.day, "reason": "opening", "lines": []map[string]any{line},
		}), "id")
		approve("/inventory/adjustments", id)
	}
	qty := func(where string, args ...any) string {
		t.Helper()
		var n string
		if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND `+where, append([]any{item}, args...)...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	reconcile := func() {
		t.Helper()
		var branch, identities, godowns, placed string
		if err := w.pool.QueryRow(t.Context(), `
			SELECT trim_scale(COALESCE(sum(qty), 0))::text,
			       trim_scale(COALESCE((SELECT sum(s.qty) FROM (
			         SELECT sum(qty) AS qty FROM stock_moves WHERE item_id = $1
			          GROUP BY manufacturer_id, packing_size_id) s), 0))::text,
			       trim_scale(COALESCE(sum(qty) FILTER (WHERE godown_id IS NOT NULL), 0))::text,
			       trim_scale(COALESCE((SELECT sum(s.qty) FROM (
			         SELECT sum(qty) AS qty FROM stock_moves WHERE item_id = $1 AND godown_id IS NOT NULL
			          GROUP BY godown_id, manufacturer_id, packing_size_id) s), 0))::text
			  FROM stock_moves WHERE item_id = $1`, item).Scan(&branch, &identities, &godowns, &placed); err != nil {
			t.Fatal(err)
		}
		if branch != identities {
			t.Fatalf("branch %s identities %s", branch, identities)
		}
		if godowns != placed {
			t.Fatalf("godown %s identities %s", godowns, placed)
		}
	}

	w.run(`UPDATE products SET manufacturer_required = false WHERE id = $1`, pid)
	adjust(map[string]any{"itemId": item, "quantity": "2", "rate": "40"})
	w.run(`UPDATE products SET manufacturer_required = true WHERE id = $1`, pid)

	bill(mw.makerA.String(), mw.p1k.String(), "5", "MK1")
	bill(mw.makerB.String(), mw.p1k.String(), "3", "MK2")
	if qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerA, mw.p1k) != "5" || qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerB, mw.p1k) != "3" || qty("manufacturer_id IS NULL") != "2" {
		t.Fatalf("receipt A %s B %s unnamed %s", qty("manufacturer_id = $2", mw.makerA), qty("manufacturer_id = $2", mw.makerB), qty("manufacturer_id IS NULL"))
	}
	reconcile()
	var read struct {
		Rows []struct {
			ItemID                 string
			ManufacturerID, PackID *string
			Quantity               string
			Unassigned             bool
		}
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/maker-stock?branch="+w.br.String()+"&asOf="+w.day, nil), &read); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range read.Rows {
		if row.ItemID != item {
			continue
		}
		k := "none"
		if row.ManufacturerID != nil {
			k = *row.ManufacturerID
		}
		if row.PackID != nil {
			k += "/" + *row.PackID
		}
		got[k] = row.Quantity
		if row.Unassigned != (row.ManufacturerID == nil) {
			t.Fatalf("unassigned flag: %+v", row)
		}
	}
	if got[mw.makerA.String()+"/"+mw.p1k.String()] != "5" || got[mw.makerB.String()+"/"+mw.p1k.String()] != "3" || got["none"] != "2" {
		t.Fatalf("maker stock read: %v", got)
	}

	challan := func(maker, pack, quantity string) string {
		return w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
			"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
			"lines": []map[string]any{{"itemId": item, "quantity": quantity, "manufacturerId": maker, "packId": pack}},
		}), "id")
	}
	wrong := challan(mw.makerA.String(), mw.p500.String(), "1")
	var wrongDoc struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+wrong, nil), &wrongDoc); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/sales/delivery-challans/"+wrong+"/approve", map[string]any{"version": wrongDoc.Version}); st != http.StatusConflict {
		t.Fatalf("500 g pack has no stock: %d %s", st, b)
	}

	ch := challan(mw.makerA.String(), mw.p1k.String(), "1")
	approve("/sales/delivery-challans", ch)
	if qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerA, mw.p1k) != "4" || qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerB, mw.p1k) != "3" || qty("true") != "9" {
		t.Fatalf("after issue A %s B %s branch %s", qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerA, mw.p1k), qty("manufacturer_id = $2", mw.makerB), qty("true"))
	}

	before := qty("true")
	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "1", "rate": "100", "gstRate": "0", "challanLineNo": 1}},
	}), "id")
	approve("/sales/invoices", inv)
	if qty("true") != before {
		t.Fatalf("linked invoice moved stock: %s", qty("true"))
	}

	cancelCh := challan(mw.makerA.String(), mw.p1k.String(), "1")
	approve("/sales/delivery-challans", cancelCh)
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+cancelCh+"/cancel", map[string]any{})
	if qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerA, mw.p1k) != "4" || qty("manufacturer_id IS NULL") != "2" || qty("true") != "9" {
		t.Fatalf("cancel A %s unnamed %s branch %s", qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerA, mw.p1k), qty("manufacturer_id IS NULL"), qty("true"))
	}
	reconcile()

	var wg sync.WaitGroup
	results := make([]int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := challan(mw.makerA.String(), mw.p1k.String(), "4")
			var doc struct{ Version int }
			if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+id, nil), &doc); err != nil {
				results[i] = 0
				return
			}
			st, _ := w.call("POST", w.base+"/sales/delivery-challans/"+id+"/approve", map[string]any{"version": doc.Version})
			results[i] = st
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, st := range results {
		if st == http.StatusOK {
			ok++
		}
	}
	if ok != 1 || qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerA, mw.p1k) != "0" {
		t.Fatalf("concurrent outward ok %d left %s results %v", ok, qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerA, mw.p1k), results)
	}
	if qty("manufacturer_id = $2 AND packing_size_id = $3", mw.makerB, mw.p1k) != "3" || qty("manufacturer_id IS NULL") != "2" {
		t.Fatalf("other stock changed B %s unnamed %s", qty("manufacturer_id = $2", mw.makerB), qty("manufacturer_id IS NULL"))
	}
	reconcile()

	adjust(map[string]any{"itemId": item, "quantity": "2", "rate": "40", "godownId": godown.String(), "manufacturerId": mw.makerA.String(), "packId": mw.p500.String()})
	move := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/godown-transfers", map[string]any{
		"branchId": w.br.String(), "date": w.day, "fromGodownId": godown.String(), "toGodownId": other.String(),
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "manufacturerId": mw.makerA.String(), "packId": mw.p500.String()}},
	}), "id")
	approve("/inventory/godown-transfers", move)
	if qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", godown, mw.makerA, mw.p500) != "1" ||
		qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", other, mw.makerA, mw.p500) != "1" {
		t.Fatalf("transfer source %s dest %s", qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", godown, mw.makerA, mw.p500), qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", other, mw.makerA, mw.p500))
	}
	if qty("true") != "7" {
		t.Fatalf("branch after transfer %s", qty("true"))
	}
	var godownRead struct {
		Rows []struct {
			ItemID   string
			GodownID *string
			Quantity string
		}
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/maker-stock?branch="+w.br.String()+"&asOf="+w.day+"&godown="+other.String(), nil), &godownRead); err != nil {
		t.Fatal(err)
	}
	dest := ""
	for _, row := range godownRead.Rows {
		if row.ItemID == item {
			dest = row.Quantity
			if row.GodownID == nil || *row.GodownID != other.String() {
				t.Fatalf("godown maker stock: %+v", row)
			}
		}
	}
	if dest != "1" {
		t.Fatalf("godown maker stock dest %s", dest)
	}
	reconcile()

	w.mustH(http.StatusCreated, "POST", w.base+"/inventory/pack-conversions", map[string]any{
		"branchId": w.br.String(), "itemId": item, "kind": "classify", "packs": "2",
		"manufacturerId": mw.makerA.String(), "packId": mw.p500.String(),
	}, uuid.NewString())
	var packedA, looseA, packedB string
	if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(packed_packs)::text, trim_scale(loose_qty)::text FROM pack_buckets
		WHERE item_id = $1 AND manufacturer_id = $2 AND packing_size_id = $3`, item, mw.makerA, mw.p500).Scan(&packedA, &looseA); err != nil {
		t.Fatal(err)
	}
	if packedA != "2" || looseA != "1" {
		t.Fatalf("maker A packed %s loose %s", packedA, looseA)
	}
	if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(packed_packs), 0))::text FROM pack_buckets
		WHERE item_id = $1 AND manufacturer_id = $2`, item, mw.makerB).Scan(&packedB); err != nil {
		t.Fatal(err)
	}
	if packedB != "0" {
		t.Fatalf("maker B packed changed: %s", packedB)
	}
	w.mustH(http.StatusCreated, "POST", w.base+"/inventory/pack-conversions", map[string]any{
		"branchId": w.br.String(), "itemId": item, "kind": "break", "packs": "1",
		"manufacturerId": mw.makerA.String(), "packId": mw.p500.String(),
	}, uuid.NewString())
	if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(packed_packs)::text, trim_scale(loose_qty)::text FROM pack_buckets
		WHERE item_id = $1 AND manufacturer_id = $2 AND packing_size_id = $3`, item, mw.makerA, mw.p500).Scan(&packedA, &looseA); err != nil {
		t.Fatal(err)
	}
	if packedA != "1" || looseA != "1.5" || qty("true") != "7" {
		t.Fatalf("after open packed %s loose %s branch %s", packedA, looseA, qty("true"))
	}
	reconcile()
}
