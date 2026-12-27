package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Duet D2.5 and D2.4 on the combined #121 + #122 build (Rajan, 27 Dec 2026). Synthetic data only.

type billableResp struct {
	Status  string
	CanBill bool
	Lines   []struct {
		LineNo                                int
		ItemID                                string
		Quantity, Billed, InDrafts, Remaining string
	}
}

// TestChallanCreateInvoice: Create Invoice from a posted delivery challan brings what is still to
// bill, the invoice keeps challanId and challanLineNo on save, reopen and save again, the linked
// invoice moves no stock, and billing the same challan quantity again is refused.
func TestChallanCreateInvoice(t *testing.T) {
	w := newBillingWorld(t)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", w.adjust), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "2"}},
	}), "id")
	billable := func() billableResp {
		var b billableResp
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch+"/billable", nil), &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	if b := billable(); b.CanBill || b.Status != "draft" {
		t.Fatalf("draft challan billable: %+v", b)
	}
	var saved map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &saved); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": saved["version"]})
	stockMoves := `SELECT count(*) FROM stock_moves WHERE item_id = '` + w.item + `'`
	movesAfterChallan := w.count(stockMoves)
	if b := billable(); !b.CanBill || len(b.Lines) != 1 || b.Lines[0].Remaining != "2" || b.Lines[0].Billed != "0" {
		t.Fatalf("posted challan billable: %+v", b)
	}

	line := func(qty string) map[string]any {
		return map[string]any{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": qty, "rate": "100", "gstRate": "18", "challanLineNo": 1}
	}
	inv := func(qty string) map[string]any {
		return map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
			"lines": []map[string]any{line(qty)}}
	}
	type invView struct {
		ChallanID *string
		Version   int
		Lines     []struct{ ChallanLineNo *int }
	}
	read := func(id string) invView {
		var v invView
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	first := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv("1")), "id")
	v := read(first)
	if v.ChallanID == nil || *v.ChallanID != ch || len(v.Lines) != 1 || v.Lines[0].ChallanLineNo == nil || *v.Lines[0].ChallanLineNo != 1 {
		t.Fatalf("reopen lost the challan link: %+v", v)
	}
	// Reopen and save again, as the form does, then the link is still there.
	again := inv("1")
	again["version"] = v.Version
	w.must(http.StatusOK, "PUT", w.base+"/sales/invoices/"+first, again)
	if v = read(first); v.ChallanID == nil || v.Lines[0].ChallanLineNo == nil {
		t.Fatalf("save after reopen lost the challan link: %+v", v)
	}
	if b := billable(); b.Lines[0].InDrafts != "1" || b.Lines[0].Remaining != "2" {
		t.Fatalf("a draft bills nothing: %+v", b)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+first+"/approve", map[string]any{"version": v.Version})
	if n := w.count(stockMoves); n != movesAfterChallan {
		t.Fatalf("linked invoice moved stock: %d moves, %d before", n, movesAfterChallan)
	}
	if b := billable(); b.Lines[0].Billed != "1" || b.Lines[0].Remaining != "1" || !b.CanBill {
		t.Fatalf("after one bill: %+v", b)
	}

	// Billing more than is left is refused; the rest bills once.
	over := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv("2")), "id")
	if st, body := w.call("POST", w.base+"/sales/invoices/"+over+"/approve", map[string]any{"version": read(over).Version}); st != http.StatusConflict || !strings.Contains(string(body), "challan_overbilled") {
		t.Fatalf("overbilling: %d %s", st, body)
	}
	rest := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv("1")), "id")
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+rest+"/approve", map[string]any{"version": read(rest).Version})
	if b := billable(); b.Lines[0].Remaining != "0" || b.CanBill {
		t.Fatalf("fully billed: %+v", b)
	}
	again2 := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv("1")), "id")
	if st, body := w.call("POST", w.base+"/sales/invoices/"+again2+"/approve", map[string]any{"version": read(again2).Version}); st != http.StatusConflict || !strings.Contains(string(body), "challan_overbilled") {
		t.Fatalf("billing again: %d %s", st, body)
	}
	if n := w.count(stockMoves); n != movesAfterChallan {
		t.Fatalf("invoices moved stock: %d moves, %d before", n, movesAfterChallan)
	}
}

// TestLineManufacturerPack: the picker offers the approved manufacturers, packs and exact units of
// an item (500 g = 0.5 kg); inward takes a zero-stock item; a line keeps the manufacturer and
// pack ids on save and reopen; Manufacturer Required needs a valid manufacturer on save and on
// approval.
func TestLineManufacturerPack(t *testing.T) {
	w := newBillingWorld(t)
	g := w.g
	w.run(`INSERT INTO units_of_measure (group_id, code, name, dimension, base_factor, decimals) VALUES
		($1, 'KGX', 'Kilogram test', 'mass', 1, 3), ($1, 'GMX', 'Gram test', 'mass', 0.001, 0), ($1, 'LTX', 'Litre test', 'volume', 1, 3)
		ON CONFLICT (group_id, code) DO NOTHING`, g)
	fert := uuid.New()
	w.run(`INSERT INTO product_groups (id, group_id, code, name) VALUES ($1, $2, 'FERT', 'Fertilizer')`, fert, g)
	makerA, makerB := uuid.New(), uuid.New()
	w.run(`INSERT INTO manufacturers (id, group_id, code, name) VALUES ($1, $3, 'MKA', 'Synthetic Maker A'), ($2, $3, 'MKB', 'Synthetic Maker B')`, makerA, makerB, g)
	p500, p1k := uuid.New(), uuid.New()
	w.run(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code) VALUES
		($1, $3, 'PKT500', 'Packet 500 g', 'Packet', 500, 'GMX'), ($2, $3, 'BAG1', 'Bag 1 kg', 'Bag', 1, 'KGX')`, p500, p1k, g)
	base := w.base + "/masters/products"
	pid := w.field(w.must(http.StatusCreated, "POST", base, map[string]any{"code": "D24SEED", "name": "Synthetic seed", "kind": "goods", "hsn": "1209",
		"gstRate": "0", "productGroupId": fert.String()}), "id")
	w.run(`UPDATE products SET approval_status = 'approved', unit_code = 'KGX' WHERE id = $1`, pid)
	w.must(http.StatusOK, "PUT", base+"/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{
		{"manufacturerId": makerA.String(), "packingSizeIds": []string{p500.String(), p1k.String()}},
	}})
	var ver int
	if err := w.pool.QueryRow(t.Context(), `SELECT version FROM products WHERE id = $1`, pid).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "PUT", base+"/"+pid+"/manufacturer-required", map[string]any{"manufacturerRequired": true, "reason": "Several makers"})
	item := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{"productId": pid, "code": "SEED1", "name": "Synthetic seed"}), "id")

	// Picker options: approved maker only, packs in the item's unit, grams convert exactly.
	var opt struct {
		Unit                 string
		ManufacturerRequired bool
		Manufacturers        []struct {
			ID    string
			Packs []struct {
				ID           string
				ItemQuantity *string
			}
		}
		Units []struct{ Code, Factor string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/pick-options/"+item, nil), &opt); err != nil {
		t.Fatal(err)
	}
	if opt.Unit != "KGX" || !opt.ManufacturerRequired || len(opt.Manufacturers) != 1 || opt.Manufacturers[0].ID != makerA.String() || len(opt.Manufacturers[0].Packs) != 2 {
		t.Fatalf("pick options: %+v", opt)
	}
	packQty := map[string]string{}
	for _, p := range opt.Manufacturers[0].Packs {
		if p.ItemQuantity != nil {
			packQty[p.ID] = *p.ItemQuantity
		}
	}
	if packQty[p500.String()] != "0.5" || packQty[p1k.String()] != "1" {
		t.Fatalf("pack in item unit: %v", packQty)
	}
	gram := ""
	for _, u := range opt.Units {
		if u.Code == "GMX" {
			gram = u.Factor
		}
		if u.Code == "LTX" {
			t.Fatalf("litre offered for a kilogram item: %+v", opt.Units)
		}
	}
	if gram != "0.001" {
		t.Fatalf("gram factor: %+v", opt.Units)
	}

	// Inward: a zero-stock item is offered, and a purchase line keeps its manufacturer and pack.
	var inward struct {
		Rows []struct{ ItemID, Quantity string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/product-stock?branch="+w.br.String()+"&purpose=inward&asOf="+w.day, nil), &inward); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range inward.Rows {
		found = found || (r.ItemID == item && r.Quantity == "0")
	}
	if !found {
		t.Fatalf("inward picker misses the zero-stock item: %+v", inward.Rows)
	}
	bline := func(maker, pack any) map[string]any {
		return map[string]any{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "5", "rate": "40", "gstRate": "0",
			"manufacturerId": maker, "packId": pack}
	}
	bill := func(l map[string]any, no string) map[string]any {
		return map[string]any{"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": no, "supplierInvoiceDate": w.day, "billDate": w.day, "dueDate": w.day,
			"lines": []map[string]any{l}}
	}
	if st, body := w.call("POST", w.base+"/purchase/bills", bill(bline(nil, nil), "D24B0")); st != http.StatusUnprocessableEntity || !strings.Contains(string(body), "lines.0.manufacturerId") {
		t.Fatalf("bill without required maker: %d %s", st, body)
	}
	billID := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", bill(bline(makerA.String(), p1k.String()), "D24B1")), "id")
	var bv struct {
		Version int
		Lines   []struct{ ManufacturerID, PackID *string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/purchase/bills/"+billID, nil), &bv); err != nil {
		t.Fatal(err)
	}
	if len(bv.Lines) != 1 || bv.Lines[0].ManufacturerID == nil || *bv.Lines[0].ManufacturerID != makerA.String() || bv.Lines[0].PackID == nil || *bv.Lines[0].PackID != p1k.String() {
		t.Fatalf("bill line ids: %+v", bv)
	}
	w.must(http.StatusOK, "POST", w.base+"/purchase/bills/"+billID+"/approve", map[string]any{"version": bv.Version})

	// Outward: a wrong maker or pack is refused on save; the approved pair is kept on reopen.
	iline := func(maker, pack any, qty string) map[string]any {
		return map[string]any{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": qty, "rate": "60", "gstRate": "0",
			"manufacturerId": maker, "packId": pack}
	}
	inv := func(l map[string]any) map[string]any {
		return map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "lines": []map[string]any{l}}
	}
	for name, l := range map[string]map[string]any{
		"no maker":         iline(nil, nil, "0.5"),
		"unapproved maker": iline(makerB.String(), nil, "0.5"),
		"pack, no maker":   iline(nil, p500.String(), "0.5"),
		"foreign pack":     iline(makerA.String(), uuid.NewString(), "0.5"),
	} {
		if st, body := w.call("POST", w.base+"/sales/invoices", inv(l)); st != http.StatusUnprocessableEntity || !strings.Contains(string(body), "lines.0.manufacturerId") {
			t.Fatalf("%s: %d %s", name, st, body)
		}
	}
	// 500 g typed in grams is 0.5 kg on the line (the picker's exact conversion, sent in the item unit).
	invID := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv(iline(makerA.String(), p500.String(), "0.5"))), "id")
	var iv struct {
		Version int
		Lines   []struct {
			Quantity               string
			ManufacturerID, PackID *string
		}
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+invID, nil), &iv); err != nil {
		t.Fatal(err)
	}
	if len(iv.Lines) != 1 || iv.Lines[0].ManufacturerID == nil || *iv.Lines[0].ManufacturerID != makerA.String() || iv.Lines[0].PackID == nil ||
		*iv.Lines[0].PackID != p500.String() || strings.TrimRight(strings.TrimRight(iv.Lines[0].Quantity, "0"), ".") != "0.5" {
		t.Fatalf("invoice line: %+v", iv)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+invID+"/approve", map[string]any{"version": iv.Version})

	// A draft that lacks the required maker (an older draft, or one made from an order) is
	// refused on approval, not posted.
	draft := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv(iline(makerA.String(), nil, "1"))), "id")
	w.run(`UPDATE sales_invoice_lines SET manufacturer_id = NULL, packing_size_id = NULL WHERE invoice_id = $1`, draft)
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+draft, nil), &iv); err != nil {
		t.Fatal(err)
	}
	if st, body := w.call("POST", w.base+"/sales/invoices/"+draft+"/approve", map[string]any{"version": iv.Version}); st != http.StatusConflict || !strings.Contains(string(body), "line_manufacturer") {
		t.Fatalf("approve without maker: %d %s", st, body)
	}
	// The database guard refuses a wrong pair written past the API.
	if err := func() error {
		_, err := w.pool.Exec(t.Context(), `UPDATE sales_invoice_lines SET manufacturer_id = $2 WHERE invoice_id = $1`, draft, makerB)
		return err
	}(); err == nil || !strings.Contains(err.Error(), "not approved") {
		t.Fatalf("guard: %v", err)
	}
	_ = ver
}
