package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestCNFBillRace (CNF-01): a fee bill links exactly the entries it invoices. A receipt entered and a
// lifting certificate cancelled from other sessions while the bill is being made must neither be
// linked without being invoiced nor invoiced without being linked; the late receipt goes on the next
// bill once; a billed certificate cannot then be cancelled; a failed invoice links nothing.
func TestCNFBillRace(t *testing.T) {
	w := newBillingWorld(t, "cnf")
	base := w.base + "/cnf"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	id := func(b []byte) string { t.Helper(); return w.field(b, "id") }
	ctx := context.Background()

	fee := id(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "CFFEE", "name": "C&F handling service", "kind": "service", "hsn": "996729",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"}))
	pr := id(w.must(201, "POST", base+"/principals", map[string]any{"code": "SYNF", "name": "Synthetic Fertilisers Ltd", "customerId": w.cust}))
	g := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic godown 1"}))
	urea := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "UREA50", "name": "Synthetic urea 50 kg", "bagKg": "50"}))
	party := id(w.must(201, "POST", base+"/parties", map[string]any{"principalId": pr, "code": "D1", "name": "Synthetic dealer"}))
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-30), "receiptRate": "40", "dispatchRate": "60", "itemId": fee})
	receipt := func(d, qty, doc string) string {
		t.Helper()
		return id(w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": urea, "receiptDate": d,
			"quantity": qty, "source": "Synthetic challan " + doc, "sourceDoc": doc, "receivedBy": "Synthetic in-charge"}))
	}
	receipt(day(-3), "100", "CH-1")
	o := id(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-1", "orderDate": day(-3), "partyId": party, "productId": urea, "quantity": "100"}))
	gp := id(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o, "godownId": g, "gpDate": day(-2), "truckNo": "JH01SY0001", "quantity": "60"}))
	lcA := id(w.must(201, "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": day(-2), "quantity": "20"}))
	lcB := id(w.must(201, "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": day(-2), "quantity": "20"}))

	// The bill is held after it chose its entries and posted its invoice, just before it records
	// itself, by another session's lock on the bills table.
	hold, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `LOCK TABLE cnf_bills IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	period := map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-10), "periodTo": day(0)}
	type res struct {
		st int
		b  []byte
	}
	billDone := make(chan res, 1)
	reviewed := cnfPreviewed(t, w, base, period)
	go func() { st, b := w.call("POST", base+"/bills", reviewed); billDone <- res{st, b} }()
	waitFor := func(what, sql string) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if w.count(sql) > 0 {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	waitFor("the bill to reach the bills table", `SELECT count(*) FROM pg_locks WHERE NOT granted AND relation = 'cnf_bills'::regclass`)

	// Meanwhile: a late receipt is entered, and certificate B is cancelled.
	late := receipt(day(-1), "10", "CH-2")
	cancelDone := make(chan res, 1)
	go func() {
		st, b := w.call("POST", base+"/liftings/"+lcB+"/cancel", map[string]any{"reason": "Synthetic stale cancel"})
		cancelDone <- res{st, b}
	}()
	var cancel res
	select {
	case cancel = <-cancelDone:
	case <-time.After(1500 * time.Millisecond): // waiting for the bill's lock on the certificate
	}
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	bill := <-billDone
	if cancel.st == 0 {
		cancel = <-cancelDone
	}
	if bill.st != 201 {
		t.Fatalf("bill: %d %s", bill.st, bill.b)
	}
	billID := w.field(bill.b, "id")

	// What was invoiced is exactly what is linked, at 40 a tonne received and 60 a tonne lifted.
	linked := w.count(`SELECT COALESCE((SELECT sum(quantity) * 40 FROM cnf_receipts WHERE bill_id = '`+billID+`'), 0) + COALESCE((SELECT sum(quantity) * 60 FROM cnf_liftings WHERE bill_id = '`+billID+`'), 0)`) * 100
	invoiced := w.count(`SELECT (s.subtotal * 100)::bigint FROM cnf_bills x JOIN sales_invoices s ON s.id = x.invoice_id WHERE x.id = '` + billID + `'`)
	if linked != invoiced {
		t.Fatalf("bill links entries worth %d paise but invoices %d paise", linked, invoiced)
	}
	if n := w.count(`SELECT count(*) FROM cnf_liftings WHERE bill_id = '` + billID + `' AND cancelled_at IS NOT NULL`); n != 0 {
		t.Fatalf("a cancelled certificate is on the bill: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM cnf_receipts WHERE id = '` + late + `' AND bill_id IS NOT NULL`); n != 0 {
		t.Fatal("the late receipt was linked to a bill that did not invoice it")
	}
	switch cancel.st {
	case 409: // the bill took certificate B first: it stays, billed
		if !strings.Contains(string(cancel.b), "on a fee bill") || w.count(`SELECT count(*) FROM cnf_liftings WHERE id = '`+lcB+`' AND bill_id = '`+billID+`' AND cancelled_at IS NULL`) != 1 {
			t.Fatalf("refused cancel left certificate B unbilled: %s", cancel.b)
		}
	case 204: // the cancel came first: B is off the bill (checked above)
	default:
		t.Fatalf("cancel of certificate B: %d %s", cancel.st, cancel.b)
	}
	// A billed certificate cannot be cancelled by a later (stale) request.
	if st, b := w.call("POST", base+"/liftings/"+lcA+"/cancel", map[string]any{"reason": "Synthetic stale cancel"}); st != 409 || !strings.Contains(string(b), "on a fee bill") {
		t.Fatalf("cancel of billed certificate A: %d %s", st, b)
	}

	// The next bill takes the late receipt once: 10 MT at 40 = 400 + GST 18% = 472.
	next := w.must(201, "POST", base+"/bills", cnfPreviewed(t, w, base, period))
	if total := w.field(next, "total"); total != "472.00" {
		t.Fatalf("next bill total %s", total)
	}
	if n := w.count(`SELECT count(*) FROM cnf_receipts WHERE id = '` + late + `' AND bill_id = '` + w.field(next, "id") + `'`); n != 1 {
		t.Fatal("late receipt not on the next bill")
	}

	// A bill whose invoice fails links nothing and leaves no bill.
	r3 := receipt(day(0), "5", "CH-3")
	billsBefore := w.count(`SELECT count(*) FROM cnf_bills`)
	if _, err := w.pool.Exec(ctx, `CREATE FUNCTION cnf_fail_line() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic posting failure'; END $$;
		CREATE TRIGGER cnf_fail_line BEFORE INSERT ON sales_invoice_lines FOR EACH ROW EXECUTE FUNCTION cnf_fail_line()`); err != nil {
		t.Fatal(err)
	}
	st, fb := w.call("POST", base+"/bills", cnfPreviewed(t, w, base, period))
	if _, err := w.pool.Exec(ctx, `DROP TRIGGER cnf_fail_line ON sales_invoice_lines; DROP FUNCTION cnf_fail_line()`); err != nil {
		t.Fatal(err)
	}
	if st < 400 {
		t.Fatalf("bill with a failing invoice: %d %s", st, fb)
	}
	if w.count(`SELECT count(*) FROM cnf_bills`) != billsBefore || w.count(`SELECT count(*) FROM cnf_receipts WHERE id = '`+r3+`' AND bill_id IS NOT NULL`) != 0 {
		t.Fatal("a failed bill left a bill or a link")
	}
	var pv struct{ Taxable string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/bills/preview?branchId="+br+"&principalId="+pr+"&periodFrom="+day(-10)+"&periodTo="+day(0), nil), &pv); err != nil || pv.Taxable != "200.00" {
		t.Fatalf("preview after the failed bill: %+v %v", pv, err)
	}
}

// TestCNFBookPhysical (CNF-03): Rajan's book and physical stock example in MT, bags kept alongside.
// Receipt 100 → Gate Pass 60 (no change) → LC 40 (book 60) → Packing Slip 25 (physical 75, 15 pending
// on the gate pass) → pack 15 more (both 60) → short close returns 20 to the order. The reverse order
// (packing first) meets at the same balances. No voucher may take either stock below zero on its date
// or later, and the principal's goods make no stock valuation or journal of the company.
func TestCNFBookPhysical(t *testing.T) {
	w := newBillingWorld(t, "cnf")
	base := w.base + "/cnf"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	id := func(b []byte) string { t.Helper(); return w.field(b, "id") }
	refuse := func(want int, text, method, path string, body any) {
		t.Helper()
		if st, b := w.call(method, path, body); st != want || !strings.Contains(string(b), text) {
			t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, text, st, b)
		}
	}
	pr := id(w.must(201, "POST", base+"/principals", map[string]any{"code": "SYNF", "name": "Synthetic Fertilisers Ltd", "customerId": w.cust}))
	g := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic godown 1"}))
	urea := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "UREA50", "name": "Synthetic urea 50 kg", "bagKg": "50"}))
	dap := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "DAP50", "name": "Synthetic DAP 50 kg", "bagKg": "50"}))
	party := id(w.must(201, "POST", base+"/parties", map[string]any{"principalId": pr, "code": "D1", "name": "Synthetic dealer"}))
	books := func() int {
		return w.count(`SELECT (SELECT count(*) FROM journal_entries WHERE company_id = '` + w.co.String() + `') + (SELECT count(*) FROM stock_docs WHERE company_id = '` + w.co.String() + `')`)
	}
	booksBefore := books()
	type line struct {
		Godown, Product, Book, Physical string
		BookBags, PhysBags              int
	}
	want := func(product, book, phys string, bb, pb int) {
		t.Helper()
		var s struct{ Lines []line }
		if err := json.Unmarshal(w.must(200, "GET", base+"/reports/stock?branch="+br, nil), &s); err != nil {
			t.Fatal(err)
		}
		got := line{Book: "0.000", Physical: "0.000"}
		for _, l := range s.Lines {
			if l.Product == product {
				got = l
			}
		}
		if got.Book != book || got.Physical != phys || got.BookBags != bb || got.PhysBags != pb {
			t.Fatalf("%s: want book %s/%d bags, physical %s/%d bags, got %+v", product, book, bb, phys, pb, got)
		}
	}
	gpOf := func(gp string) (lifted, packed string) {
		t.Helper()
		var v struct{ Lifted, Packed string }
		if err := json.Unmarshal(w.must(200, "GET", base+"/gate-passes/"+gp, nil), &v); err != nil {
			t.Fatal(err)
		}
		return v.Lifted, v.Packed
	}
	const un, dn = "Synthetic urea 50 kg", "Synthetic DAP 50 kg"

	w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": urea, "receiptDate": day(-5),
		"quantity": "100", "bags": 2000, "source": "Synthetic challan CH-1", "sourceDoc": "CH-1", "receivedBy": "Synthetic in-charge"})
	want(un, "100.000", "100.000", 2000, 2000)
	o := id(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-1", "orderDate": day(-5), "partyId": party, "productId": urea, "quantity": "100"}))
	gp := id(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o, "godownId": g, "gpDate": day(-4), "truckNo": "JH01SY0001", "quantity": "60", "bags": 1200}))
	want(un, "100.000", "100.000", 2000, 2000) // a gate pass moves no stock
	// An LC dated before the goods arrived would take book stock below zero on that day.
	refuse(422, "", "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": day(-6), "quantity": "40", "bags": 800})
	w.must(201, "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": day(-4), "quantity": "40", "bags": 800})
	want(un, "60.000", "100.000", 1200, 2000)
	w.must(201, "POST", base+"/gate-passes/"+gp+"/packing-slips", map[string]any{"psDate": day(-3), "quantity": "25", "bags": 500, "loadedBy": "Synthetic gang"})
	want(un, "60.000", "75.000", 1200, 1500)
	if l, p := gpOf(gp); l != "40.000" || p != "25.000" { // 15 MT lifted, still to be loaded
		t.Fatalf("gate pass after PS 25: lifted %s packed %s", l, p)
	}
	w.must(201, "POST", base+"/gate-passes/"+gp+"/packing-slips", map[string]any{"psDate": day(-2), "quantity": "15", "bags": 300, "loadedBy": "Synthetic gang"})
	want(un, "60.000", "60.000", 1200, 1200)
	w.must(204, "POST", base+"/gate-passes/"+gp+"/close", map[string]any{"reason": "Truck took 40 MT"})
	var ord struct{ Issued, Lifted, Packed string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/orders/"+o, nil), &ord); err != nil || ord.Issued != "40.000" || ord.Lifted != "40.000" || ord.Packed != "40.000" {
		t.Fatalf("order after short close (20 returned): %+v %v", ord, err)
	}
	want(un, "60.000", "60.000", 1200, 1200)

	// The reverse order: packing slip first, then the LC.
	w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": dap, "receiptDate": day(-5),
		"quantity": "100", "bags": 2000, "source": "Synthetic challan CH-2", "sourceDoc": "CH-2", "receivedBy": "Synthetic in-charge"})
	o2 := id(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-2", "orderDate": day(-5), "partyId": party, "productId": dap, "quantity": "50"}))
	gp2 := id(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o2, "godownId": g, "gpDate": day(-4), "truckNo": "JH01SY0002", "quantity": "30", "bags": 600}))
	w.must(201, "POST", base+"/gate-passes/"+gp2+"/packing-slips", map[string]any{"psDate": day(-4), "quantity": "30", "bags": 600, "loadedBy": "Synthetic gang"})
	want(dn, "100.000", "70.000", 2000, 1400)
	w.must(201, "POST", base+"/gate-passes/"+gp2+"/liftings", map[string]any{"lcDate": day(-3), "quantity": "30", "bags": 600})
	want(dn, "70.000", "70.000", 1400, 1400)

	if books() != booksBefore {
		t.Fatalf("the principal's goods made company stock documents or journals: %d to %d", booksBefore, books())
	}
}

// cnfPreviewed adds the preview's token to a fee bill request, as the screen does: the bill posts
// only what that preview showed (CNF-05).
func cnfPreviewed(t *testing.T, w *billingWorld, base string, body map[string]any) map[string]any {
	t.Helper()
	st, b := w.call("GET", base+"/bills/preview?branchId="+body["branchId"].(string)+"&principalId="+body["principalId"].(string)+
		"&periodFrom="+body["periodFrom"].(string)+"&periodTo="+body["periodTo"].(string), nil)
	if st != 200 {
		t.Fatalf("bill preview: %d %s", st, b)
	}
	var pv struct{ Token string }
	if err := json.Unmarshal(b, &pv); err != nil || pv.Token == "" {
		t.Fatalf("bill preview token: %s %v", b, err)
	}
	out := map[string]any{}
	for k, v := range body {
		out[k] = v
	}
	out["previewToken"] = pv.Token
	return out
}
