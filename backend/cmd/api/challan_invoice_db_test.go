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
// makerWorld is a product-linked item (unit KGX) whose product needs its manufacturer: maker A is
// approved with a 500 g packet and a 1 kg bag, maker B is not. Synthetic data only.
type makerWorld struct {
	*billingWorld
	item                      string
	makerA, makerB, p500, p1k uuid.UUID
}

func newMakerWorld(t *testing.T) makerWorld {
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

	return makerWorld{billingWorld: w, item: item, makerA: makerA, makerB: makerB, p500: p500, p1k: p1k}
}

func TestLineManufacturerPack(t *testing.T) {
	mw := newMakerWorld(t)
	w, item, makerA, makerB, p500, p1k := mw.billingWorld, mw.item, mw.makerA, mw.makerB, mw.p500, mw.p1k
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
}

// TestManufacturerPackChallanToInvoice (Rajan, 27 Dec 2026 09:51 IST): the manufacturer and pack
// picked on a delivery challan and a godown transfer are kept on save and reopen; an invoice made
// from the posted challan carries the same ids on its line; Manufacturer Required still holds;
// old lines are not filled by guess; the linked invoice moves no stock again.
func TestManufacturerPackChallanToInvoice(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	makerA, makerB, p500, p1k := mw.makerA.String(), mw.makerB.String(), mw.p500.String(), mw.p1k.String()
	from, to := uuid.New(), uuid.New()
	w.run(`INSERT INTO godowns (id, company_id, branch_id, code, name) VALUES ($1, $2, $3, 'GA', 'Source godown'), ($4, $2, $3, 'GB', 'Second godown')`, from, w.co, w.br, to)

	// Stock in: 10 kg from maker A, in 1 kg bags, into godown GA.
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": item, "quantity": "10", "rate": "40", "godownId": from.String(), "manufacturerId": makerA, "packId": p1k}},
	}), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	type lineIDs struct {
		LineNo                 int
		ManufacturerID, PackID *string
	}
	same := func(got *string, want string) bool { return got != nil && *got == want }

	// Godown transfer: required maker refused, then the picked pair is kept on reopen.
	gt := func(l map[string]any) (int, []byte) {
		return w.call("POST", w.base+"/inventory/godown-transfers", map[string]any{
			"branchId": w.br.String(), "date": w.day, "fromGodownId": from.String(), "toGodownId": to.String(), "lines": []map[string]any{l}})
	}
	if st, b := gt(map[string]any{"itemId": item, "quantity": "1"}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "lines.0.manufacturerId") {
		t.Fatalf("transfer without required maker: %d %s", st, b)
	}
	if st, b := gt(map[string]any{"itemId": item, "quantity": "1", "manufacturerId": makerB}); st != http.StatusUnprocessableEntity {
		t.Fatalf("transfer with unapproved maker: %d %s", st, b)
	}
	st, b := gt(map[string]any{"itemId": item, "quantity": "1", "manufacturerId": makerA, "packId": p1k})
	if st != http.StatusCreated {
		t.Fatalf("transfer: %d %s", st, b)
	}
	gtID := w.field(b, "id")
	var gtDoc struct {
		Version int
		Lines   []lineIDs
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/godown-transfers/"+gtID, nil), &gtDoc); err != nil {
		t.Fatal(err)
	}
	if len(gtDoc.Lines) != 1 || !same(gtDoc.Lines[0].ManufacturerID, makerA) || !same(gtDoc.Lines[0].PackID, p1k) {
		t.Fatalf("transfer reopen: %+v", gtDoc)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/godown-transfers/"+gtID+"/approve", map[string]any{"version": gtDoc.Version})

	// Delivery challan: picked 3 packets of 500 g (1.5 kg) from maker A; kept on reopen.
	dc := func(l map[string]any) (int, []byte) {
		return w.call("POST", w.base+"/sales/delivery-challans", map[string]any{
			"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day, "lines": []map[string]any{l}})
	}
	if st, b := dc(map[string]any{"itemId": item, "quantity": "1.5", "godownId": from.String()}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "lines.0.manufacturerId") {
		t.Fatalf("challan without required maker: %d %s", st, b)
	}
	if st, b := dc(map[string]any{"itemId": item, "quantity": "1.5", "godownId": from.String(), "manufacturerId": makerA, "packId": uuid.NewString()}); st != http.StatusUnprocessableEntity {
		t.Fatalf("challan with a foreign pack: %d %s", st, b)
	}
	st, b = dc(map[string]any{"itemId": item, "quantity": "1.5", "godownId": from.String(), "manufacturerId": makerA, "packId": p500})
	if st != http.StatusCreated {
		t.Fatalf("challan: %d %s", st, b)
	}
	ch := w.field(b, "id")
	var dcDoc struct {
		Version int
		Lines   []lineIDs
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &dcDoc); err != nil {
		t.Fatal(err)
	}
	if len(dcDoc.Lines) != 1 || !same(dcDoc.Lines[0].ManufacturerID, makerA) || !same(dcDoc.Lines[0].PackID, p500) {
		t.Fatalf("challan reopen: %+v", dcDoc)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": dcDoc.Version})
	stockMoves := `SELECT count(*) FROM stock_moves WHERE item_id = '` + item + `'`
	movesAfterChallan := w.count(stockMoves)

	// Create Invoice reads the same pair from the challan line.
	var bill struct {
		Lines []struct {
			LineNo                 int
			Remaining              string
			ManufacturerID, PackID *string
		}
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch+"/billable", nil), &bill); err != nil {
		t.Fatal(err)
	}
	if len(bill.Lines) != 1 || bill.Lines[0].Remaining != "1.5" || !same(bill.Lines[0].ManufacturerID, makerA) || !same(bill.Lines[0].PackID, p500) {
		t.Fatalf("billable: %+v", bill)
	}
	inv := func(extra map[string]any) map[string]any {
		l := map[string]any{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "1.5", "rate": "60", "gstRate": "0", "challanLineNo": 1}
		for k, v := range extra {
			l[k] = v
		}
		return map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch, "lines": []map[string]any{l}}
	}
	// Another pair than the challan line's is refused.
	if st, b := w.call("POST", w.base+"/sales/invoices", inv(map[string]any{"manufacturerId": makerA, "packId": p1k})); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "delivery challan line") {
		t.Fatalf("invoice with another pack: %d %s", st, b)
	}
	// The form sends the challan line's pair; a line that sends none gets it from the challan line.
	type invDoc struct {
		Version   int
		ChallanID *string
		Lines     []struct {
			ChallanLineNo          *int
			ManufacturerID, PackID *string
		}
	}
	for name, extra := range map[string]map[string]any{
		"sent":   {"manufacturerId": makerA, "packId": p500},
		"filled": {},
	} {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv(extra)), "id")
		var v invDoc
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &v); err != nil {
			t.Fatal(err)
		}
		if v.ChallanID == nil || *v.ChallanID != ch || len(v.Lines) != 1 || v.Lines[0].ChallanLineNo == nil ||
			!same(v.Lines[0].ManufacturerID, makerA) || !same(v.Lines[0].PackID, p500) {
			t.Fatalf("%s: invoice line ids: %+v", name, v)
		}
		if name == "sent" {
			// Reopen and save again: still the same ids; then approve.
			again := inv(extra)
			again["version"] = v.Version
			w.must(http.StatusOK, "PUT", w.base+"/sales/invoices/"+id, again)
			if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &v); err != nil {
				t.Fatal(err)
			}
			if !same(v.Lines[0].ManufacturerID, makerA) || !same(v.Lines[0].PackID, p500) {
				t.Fatalf("invoice save after reopen: %+v", v)
			}
			w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": v.Version})
		}
	}
	if n := w.count(stockMoves); n != movesAfterChallan {
		t.Fatalf("linked invoice moved stock: %d moves, %d before", n, movesAfterChallan)
	}

	// Old lines are not filled by guess: a challan line saved before the columns existed stays empty,
	// and the invoice from it carries nothing either.
	old := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}), "id")
	if n := w.count(`SELECT count(*) FROM delivery_challan_lines WHERE challan_id = '` + old + `' AND (manufacturer_id IS NOT NULL OR packing_size_id IS NOT NULL)`); n != 0 {
		t.Fatalf("old line filled: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoice_lines WHERE manufacturer_id IS NOT NULL AND item_id = '` + w.item + `'`); n != 0 {
		t.Fatalf("lines of an item without maker filled: %d", n)
	}
}

// TestOldChallanChooseManufacturer (Rajan, 27 Dec 2026 10:46 IST): a challan posted before the
// product needed its manufacturer has none on its line. The challan stays as it is; the invoice
// from it takes an approved manufacturer and pack chosen by the user, is saved and approved,
// moves no stock again, and the same challan quantity cannot be billed twice.
func TestOldChallanChooseManufacturer(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	makerA, makerB, p500, p1k := mw.makerA.String(), mw.makerB.String(), mw.p500.String(), mw.p1k.String()
	pid := ""
	if err := w.pool.QueryRow(t.Context(), `SELECT product_id::text FROM items WHERE id = $1`, item).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	// Before the rule: the product did not need its manufacturer, and stock and a challan were saved without one.
	w.run(`UPDATE products SET manufacturer_required = false WHERE id = $1`, pid)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening", "lines": []map[string]any{{"itemId": item, "quantity": "5", "rate": "40"}},
	}), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})
	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day, "lines": []map[string]any{{"itemId": item, "quantity": "2"}},
	}), "id")
	var dcDoc struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &dcDoc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": dcDoc.Version})
	// Now the product needs its manufacturer.
	w.run(`UPDATE products SET manufacturer_required = true WHERE id = $1`, pid)
	stockMoves := `SELECT count(*) FROM stock_moves WHERE item_id = '` + item + `'`
	movesAfterChallan := w.count(stockMoves)
	oldLine := `SELECT count(*) FROM delivery_challan_lines WHERE challan_id = '` + ch + `' AND manufacturer_id IS NULL AND packing_size_id IS NULL`

	var bill struct {
		Lines []struct{ ManufacturerID, PackID *string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch+"/billable", nil), &bill); err != nil {
		t.Fatal(err)
	}
	if len(bill.Lines) != 1 || bill.Lines[0].ManufacturerID != nil || bill.Lines[0].PackID != nil {
		t.Fatalf("old challan line shows ids: %+v", bill)
	}
	inv := func(extra map[string]any) map[string]any {
		l := map[string]any{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "2", "rate": "60", "gstRate": "0", "challanLineNo": 1}
		for k, v := range extra {
			l[k] = v
		}
		return map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch, "lines": []map[string]any{l}}
	}
	for name, extra := range map[string]map[string]any{
		"no maker":         {},
		"unapproved maker": {"manufacturerId": makerB},
		"foreign pack":     {"manufacturerId": makerA, "packId": uuid.NewString()},
	} {
		if st, b := w.call("POST", w.base+"/sales/invoices", inv(extra)); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "lines.0.manufacturerId") {
			t.Fatalf("%s: %d %s", name, st, b)
		}
	}
	// The user chooses maker A and its 1 kg bag on the invoice.
	id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv(map[string]any{"manufacturerId": makerA, "packId": p1k})), "id")
	var v struct {
		Version int
		Lines   []struct{ ManufacturerID, PackID *string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Lines) != 1 || v.Lines[0].ManufacturerID == nil || *v.Lines[0].ManufacturerID != makerA || v.Lines[0].PackID == nil || *v.Lines[0].PackID != p1k {
		t.Fatalf("invoice ids: %+v", v)
	}
	// Reopen and change to another approved pack, then approve.
	again := inv(map[string]any{"manufacturerId": makerA, "packId": p500})
	again["version"] = v.Version
	w.must(http.StatusOK, "PUT", w.base+"/sales/invoices/"+id, again)
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &v); err != nil {
		t.Fatal(err)
	}
	if v.Lines[0].PackID == nil || *v.Lines[0].PackID != p500 {
		t.Fatalf("invoice save after reopen: %+v", v)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": v.Version})
	if n := w.count(stockMoves); n != movesAfterChallan {
		t.Fatalf("invoice from the old challan moved stock: %d moves, %d before", n, movesAfterChallan)
	}
	if n := w.count(oldLine); n != 1 {
		t.Fatalf("the old challan line was changed")
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE action = 'sales.challan_line_manufacturer_chosen' AND entity_id = '` + id + `'`); n < 1 {
		t.Fatalf("choice not audited: %d", n)
	}
	// The same quantity cannot be billed again.
	dup := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv(map[string]any{"manufacturerId": makerA, "packId": p1k})), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+dup, nil), &v); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/sales/invoices/"+dup+"/approve", map[string]any{"version": v.Version}); st != http.StatusConflict || !strings.Contains(string(b), "challan_overbilled") {
		t.Fatalf("billing the old challan again: %d %s", st, b)
	}
	if n := w.count(stockMoves); n != movesAfterChallan {
		t.Fatalf("stock moved: %d moves, %d before", n, movesAfterChallan)
	}
}

// TestDispatchedPairInactiveLater (Rajan, 27 Dec 2026 10:49 IST): a challan dispatched with a
// manufacturer and pack is billed with that pair even after the pack and the approval are made
// inactive; a new dispatch still needs an active approval. The linked invoice moves no stock and
// the challan quantity cannot be billed twice.
func TestDispatchedPairInactiveLater(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	makerA, p500 := mw.makerA.String(), mw.p500.String()
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": item, "quantity": "5", "rate": "40", "manufacturerId": makerA, "packId": p500}},
	}), "id")
	var doc struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc.Version})
	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": item, "quantity": "1.5", "manufacturerId": makerA, "packId": p500}},
	}), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": doc.Version})
	moves := `SELECT count(*) FROM stock_moves WHERE item_id = '` + item + `'`
	before := w.count(moves)

	// Later the 500 g packet is made inactive and maker A's approval is withdrawn.
	w.run(`UPDATE packing_sizes SET is_active = false WHERE id = $1`, mw.p500)
	w.run(`UPDATE product_manufacturers SET is_active = false WHERE manufacturer_id = $1`, mw.makerA)

	// A new dispatch needs an active approval.
	if st, b := w.call("POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "manufacturerId": makerA, "packId": p500}},
	}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "lines.0.manufacturerId") {
		t.Fatalf("new dispatch with an inactive pair: %d %s", st, b)
	}
	// The old dispatch still bills, with its own pair.
	inv := map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "1.5", "rate": "60", "gstRate": "0", "challanLineNo": 1}}}
	id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	var v struct {
		Version int
		Lines   []struct{ ManufacturerID, PackID *string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &v); err != nil {
		t.Fatal(err)
	}
	if v.Lines[0].ManufacturerID == nil || *v.Lines[0].ManufacturerID != makerA || v.Lines[0].PackID == nil || *v.Lines[0].PackID != p500 {
		t.Fatalf("dispatched pair: %+v", v)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": v.Version})
	if n := w.count(moves); n != before {
		t.Fatalf("linked invoice moved stock: %d, %d before", n, before)
	}
	dup := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+dup, nil), &v); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/sales/invoices/"+dup+"/approve", map[string]any{"version": v.Version}); st != http.StatusConflict || !strings.Contains(string(b), "challan_overbilled") {
		t.Fatalf("billing again: %d %s", st, b)
	}
}

// TestOrderDraftChooseManufacturer (Rajan, 27 Dec 2026 10:49 IST): a sales invoice and a purchase
// bill made from an order carry no manufacturer; approval asks for it; the draft line takes the
// manufacturer and pack in place, keeping the order link, item, quantity and rate, and approves.
func TestOrderDraftChooseManufacturer(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	makerA, p1k := mw.makerA.String(), mw.p1k.String()
	line := func(rate string) map[string]any {
		return map[string]any{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "2", "rate": rate, "gstRate": "0"}
	}
	order := func(path string, party string, rate string) string {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+path, map[string]any{"branchId": w.br.String(), "partyId": party, "orderDate": w.day, "untilDate": "2026-06-30",
			"lines": []map[string]any{line(rate)}}), "id")
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+path+"/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+path+"/"+id+"/approve", map[string]any{"version": doc.Version})
		return id
	}
	type draft struct {
		Version int
		Linked  bool
		Lines   []map[string]any
	}
	fix := func(kind, id string) {
		var d draft
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+kind+"/"+id, nil), &d); err != nil {
			t.Fatal(err)
		}
		if st, b := w.call("POST", w.base+kind+"/"+id+"/approve", map[string]any{"version": d.Version}); st != http.StatusConflict || !strings.Contains(string(b), "line_manufacturer") {
			t.Fatalf("%s approve without maker: %d %s", kind, st, b)
		}
		// Choose in place: the saved draft sent back with the pair added, nothing else changed.
		var full map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+kind+"/"+id, nil), &full); err != nil {
			t.Fatal(err)
		}
		body := map[string]any{"version": d.Version}
		for _, k := range []string{"invoiceDate", "dueDate", "placeOfSupply", "reference", "notes", "supplierInvoiceNo", "supplierInvoiceDate", "billDate", "reverseCharge"} {
			if val, ok := full[k]; ok {
				body[k] = val
			}
		}
		body["branchId"] = w.br.String()
		if kind == "/sales/invoices" {
			body["customerId"] = full["customerId"]
		} else {
			body["supplierId"] = full["supplierId"]
			if body["supplierInvoiceNo"] == "" || body["supplierInvoiceNo"] == nil {
				body["supplierInvoiceNo"] = "D24PO1"
			}
		}
		var lines []map[string]any
		for _, l := range d.Lines {
			nl := map[string]any{}
			for _, k := range []string{"itemId", "description", "hsn", "quantity", "unit", "rate", "discountPct", "gstRate", "receiptLineNo"} {
				if val, ok := l[k]; ok && val != nil {
					nl[k] = val
				}
			}
			nl["manufacturerId"], nl["packId"] = makerA, p1k
			lines = append(lines, nl)
		}
		body["lines"] = lines
		w.must(http.StatusOK, "PUT", w.base+kind+"/"+id, body)
		var after draft
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+kind+"/"+id, nil), &after); err != nil {
			t.Fatal(err)
		}
		l := after.Lines[0]
		if !after.Linked && kind == "/sales/invoices" {
			t.Fatalf("%s lost its order link", kind)
		}
		if l["itemId"] != item || !strings.HasPrefix(l["quantity"].(string), "2") || l["manufacturerId"] != makerA || l["packId"] != p1k {
			t.Fatalf("%s line after choosing: %+v", kind, l)
		}
		w.must(http.StatusOK, "POST", w.base+kind+"/"+id+"/approve", map[string]any{"version": after.Version})
	}

	// Purchase first, so the branch has stock to sell.
	po := order("/purchase/orders", w.sup, "40")
	bill := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/orders/"+po+"/convert", map[string]any{"documentDate": w.day, "supplierInvoiceNo": "D24PO1", "supplierInvoiceDate": w.day}), "id")
	if n := w.count(`SELECT count(*) FROM purchase_bills WHERE id = '` + bill + `' AND order_id IS NOT NULL`); n != 1 {
		t.Fatalf("bill not linked to its order")
	}
	fix("/purchase/bills", bill)
	if n := w.count(`SELECT count(*) FROM purchase_bills WHERE id = '` + bill + `' AND order_id IS NOT NULL AND status = 'posted'`); n != 1 {
		t.Fatalf("bill lost its order link or was not posted")
	}

	so := order("/sales/orders", w.cust, "60")
	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/orders/"+so+"/convert", map[string]any{"documentDate": w.day}), "id")
	fix("/sales/invoices", inv)
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE id = '` + inv + `' AND order_id IS NOT NULL AND status = 'posted'`); n != 1 {
		t.Fatalf("invoice lost its order link or was not posted")
	}
}

// TestPickerStockByManufacturer (Rajan, 27 Dec 2026 10:49 IST): the picker's stock by
// manufacturer and pack comes from the stock moves, not from the catalogue: two manufacturers
// with different pack stock, older stock that names none, and sales out of one of them.
func TestPickerStockByManufacturer(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	makerA, makerB, p500, p1k := mw.makerA.String(), mw.makerB.String(), mw.p500.String(), mw.p1k.String()
	pid := ""
	if err := w.pool.QueryRow(t.Context(), `SELECT product_id::text FROM items WHERE id = $1`, item).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	// Both makers approved; B only for the 1 kg bag.
	w.must(http.StatusOK, "PUT", w.base+"/masters/products/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{
		{"manufacturerId": makerA, "packingSizeIds": []string{p500, p1k}},
		{"manufacturerId": makerB, "packingSizeIds": []string{p1k}},
	}})
	// Older stock with no manufacturer (before the rule), then two named purchases.
	w.run(`UPDATE products SET manufacturer_required = false WHERE id = $1`, pid)
	adjust := func(lines []map[string]any) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": w.br.String(), "date": w.day, "reason": "opening", "lines": lines}), "id")
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+id+"/approve", map[string]any{"version": doc.Version})
	}
	adjust([]map[string]any{{"itemId": item, "quantity": "2", "rate": "40"}})
	w.run(`UPDATE products SET manufacturer_required = true WHERE id = $1`, pid)
	bill := func(maker, pack any, qty, no string) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": no,
			"supplierInvoiceDate": w.day, "billDate": w.day, "dueDate": w.day, "lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209",
				"unit": "KGX", "quantity": qty, "rate": "40", "gstRate": "0", "manufacturerId": maker, "packId": pack}}}), "id")
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/purchase/bills/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+"/purchase/bills/"+id+"/approve", map[string]any{"version": doc.Version})
	}
	bill(makerA, p1k, "5", "D24S1")
	bill(makerB, nil, "3", "D24S2")

	type bal struct {
		ItemID                 string
		ManufacturerID, PackID *string
		Quantity               string
	}
	read := func() map[string]string {
		var r struct {
			Manufacturers []struct{ ID string }
			Approvals     []struct {
				ItemID, ManufacturerID string
				PackIDs                []string
			}
			Balances []bal
		}
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/pick-stock?branch="+w.br.String()+"&asOf="+w.day, nil), &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Manufacturers) != 2 || len(r.Approvals) != 2 {
			t.Fatalf("catalogue: %+v", r)
		}
		out := map[string]string{}
		for _, b := range r.Balances {
			if b.ItemID != item {
				continue
			}
			k := "none"
			if b.ManufacturerID != nil {
				k = *b.ManufacturerID
			}
			if b.PackID != nil {
				k += "/" + *b.PackID
			}
			out[k] = b.Quantity
		}
		return out
	}
	got := read()
	if got[makerA+"/"+p1k] != "5" || got[makerB] != "3" || got["none"] != "2" || len(got) != 3 {
		t.Fatalf("stock by manufacturer: %v", got)
	}
	// Maker A's 500 g packet is approved but has no stock: approval is not availability.
	if _, ok := got[makerA+"/"+p500]; ok {
		t.Fatalf("approved pack shown as stock: %v", got)
	}
	// Selling 2 kg of maker A's bags and dispatching 1 kg of maker B moves only those balances.
	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "2", "rate": "60", "gstRate": "0",
			"manufacturerId": makerA, "packId": p1k}}}), "id")
	var doc struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": doc.Version})
	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "manufacturerId": makerB}}}), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": doc.Version})
	got = read()
	if got[makerA+"/"+p1k] != "3" || got[makerB] != "2" || got["none"] != "2" {
		t.Fatalf("after sales: %v", got)
	}
	// The named and unnamed balances add up to the branch stock of Cursor's read.
	var ps struct {
		Rows []struct{ ItemID, Quantity string }
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/product-stock?branch="+w.br.String()+"&purpose=inward&asOf="+w.day, nil), &ps); err != nil {
		t.Fatal(err)
	}
	for _, r := range ps.Rows {
		if r.ItemID == item && r.Quantity != "7" {
			t.Fatalf("branch stock %s, want 7", r.Quantity)
		}
	}
}
