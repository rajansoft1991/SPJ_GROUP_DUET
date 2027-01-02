package main

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestCNFWarehouse walks the Warehouse (CNF) module on synthetic data: a principal's goods received,
// its sale order, gate passes that move no stock, lifting certificates that take the book stock down
// and packing slips that take the physical stock down; the two stocks drifting both ways and the
// reconciliation tracing each gate pass; a physical count; the limits (order balance, gate pass
// quantity, stock); two trucks racing for the last stock; cancels; and the fee bill to the principal.
func TestCNFWarehouse(t *testing.T) {
	w := newBillingWorld(t, "cnf")
	base := w.base + "/cnf"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	refuse := func(want int, text, method, path string, body any) {
		t.Helper()
		if st, b := w.call(method, path, body); st != want || !strings.Contains(string(b), text) {
			t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, text, st, b)
		}
	}
	get := func(path string, v any) {
		t.Helper()
		if err := json.Unmarshal(w.must(200, "GET", path, nil), v); err != nil {
			t.Fatal(err)
		}
	}
	type stockLine struct{ Godown, Product, Book, Physical, Difference, Received, Lifted, Packed string }
	stock := func() stockLine {
		t.Helper()
		var s struct{ Lines []stockLine }
		get(base+"/reports/stock?branch="+br, &s)
		for _, l := range s.Lines {
			if l.Product == "Synthetic urea 45 kg" {
				return l
			}
		}
		t.Fatalf("no stock line: %+v", s)
		return stockLine{}
	}
	want := func(book, phys string) {
		t.Helper()
		if s := stock(); s.Book != book || s.Physical != phys {
			t.Fatalf("stock: want book %s physical %s, got %+v", book, phys, s)
		}
	}
	type recon struct {
		GatePasses []struct{ GpNo, Pending, Difference string }
		Stock      []struct{ Product, Difference, ByGatePasses, ByAdjustments string }
	}
	reconOf := func(q string) recon {
		t.Helper()
		var r recon
		get(base+"/reports/reconciliation?branch="+br+q, &r)
		return r
	}

	// Masters.
	feeItem := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "CFFEE", "name": "C&F handling service", "kind": "service", "hsn": "996729",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"}), "id")
	pr := w.field(w.must(201, "POST", base+"/principals", map[string]any{"code": "SYNF", "name": "Synthetic Fertilisers Ltd", "customerId": w.cust}), "id")
	gd := w.field(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic godown 1", "capacityMt": "5000"}), "id")
	urea := w.field(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "UREA45", "name": "Synthetic urea 45 kg", "bagKg": "45"}), "id")
	dap := w.field(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "DAP50", "name": "Synthetic DAP 50 kg", "bagKg": "50"}), "id")
	party := w.field(w.must(201, "POST", base+"/parties", map[string]any{"principalId": pr, "code": "D1", "name": "Synthetic dealer one", "place": "Synthetic town"}), "id")
	refuse(422, "GSTIN has 15", "POST", base+"/parties", map[string]any{"principalId": pr, "code": "D2", "name": "Bad GSTIN", "gstin": "12AB"})
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-30), "receiptRate": "40", "dispatchRate": "60", "itemId": feeItem})

	// Stock in: 100 MT the H&T truck brought (named as text: the two modules share no table).
	rcpt := w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": gd, "productId": urea, "receiptDate": day(-5),
		"quantity": "100", "bags": 2222, "source": "H&T rake 1, challan CH-SYN-1", "sourceDoc": "CH-SYN-1", "truckNo": "jh01aa0001", "receivedBy": "Synthetic in-charge"})
	if no := w.field(rcpt, "receiptNo"); !strings.HasPrefix(no, "DIBR/WR/") || !strings.HasSuffix(no, "/1") {
		t.Fatalf("receipt number %s", no)
	}
	refuse(422, "already saved", "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": gd, "productId": urea, "receiptDate": day(-5),
		"quantity": "100", "source": "H&T rake 1 again", "sourceDoc": "ch-syn-1", "receivedBy": "Synthetic in-charge"})
	refuse(422, "godown in-charge", "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": gd, "productId": urea, "receiptDate": day(-5),
		"quantity": "1", "source": "Unsigned"})
	want("100.000", "100.000")

	// The principal's order for 60 MT; a gate pass moves no stock and stays within the order.
	order := w.field(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-SYN-1", "orderDate": day(-4),
		"partyId": party, "productId": urea, "quantity": "60", "validTill": day(10)}), "id")
	refuse(422, "already entered", "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "so-syn-1", "orderDate": day(-4),
		"partyId": party, "productId": urea, "quantity": "1"})
	gp := func(qty string) string {
		return w.field(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": order, "godownId": gd, "gpDate": day(-3), "truckNo": "BR02SY" + qty, "quantity": qty}), "id")
	}
	gp1 := gp("30")
	want("100.000", "100.000")
	refuse(422, "has 30.000 MT left", "POST", base+"/gate-passes", map[string]any{"orderId": order, "godownId": gd, "gpDate": day(-3), "truckNo": "X", "quantity": "31"})

	// Lifting certificate without the goods: book down, physical stays. Reconciliation: physical pending.
	lc := func(g, qty string) []byte {
		return w.must(201, "POST", base+"/gate-passes/"+g+"/liftings", map[string]any{"lcDate": day(-2), "quantity": qty, "invoiceNo": "SYN-INV", "ewayBillNo": "123456789012"})
	}
	ps := func(g, qty string) []byte {
		return w.must(201, "POST", base+"/gate-passes/"+g+"/packing-slips", map[string]any{"psDate": day(-2), "quantity": qty, "loadedBy": "Synthetic gang"})
	}
	lc(gp1, "30")
	want("70.000", "100.000")
	refuse(422, "has 0.000 MT left for a lifting certificate", "POST", base+"/gate-passes/"+gp1+"/liftings", map[string]any{"lcDate": day(-2), "quantity": "1"})
	// The reverse on another truck: goods loaded, no certificate yet. Reconciliation: LC pending.
	gp2 := gp("20")
	ps(gp2, "20")
	want("70.000", "80.000")
	r := reconOf("")
	if len(r.GatePasses) != 2 || r.GatePasses[0].Pending != "physical" || r.GatePasses[0].Difference != "30.000" || r.GatePasses[1].Pending != "lc" || r.GatePasses[1].Difference != "20.000" {
		t.Fatalf("reconciliation gate passes: %+v", r.GatePasses)
	}
	if len(reconOf("&pending=lc").GatePasses) != 1 {
		t.Fatal("LC-pending filter")
	}
	if s := r.Stock[0]; s.Difference != "10.000" || s.ByGatePasses != "10.000" || s.ByAdjustments != "0.000" {
		t.Fatalf("reconciliation stock: %+v", r.Stock)
	}
	// Closing short with LC and packing slip unequal is refused; complete the missing steps.
	refuse(409, "differ on this gate pass", "POST", base+"/gate-passes/"+gp1+"/close", map[string]any{"reason": "Synthetic short"})
	if st := w.field(ps(gp1, "30"), "gatePassStatus"); st != "done" {
		t.Fatalf("gate pass 1 after both steps: %s", st)
	}
	lc(gp2, "20")
	want("50.000", "50.000")
	if r := reconOf(""); len(r.GatePasses) != 0 || r.Stock[0].Difference != "0.000" {
		t.Fatalf("reconciliation after completing: %+v", r)
	}

	// A truck that took less: closed short, the rest back to the order. Then the last 5 MT: the order
	// closes itself as fully lifted, and reopens when a certificate is cancelled.
	gp3 := gp("8")
	lc(gp3, "5")
	ps(gp3, "5")
	refuse(409, "Nothing was lifted", "POST", base+"/gate-passes/"+gp("0.5")+"/close", map[string]any{"reason": "Synthetic"})
	w.must(204, "POST", base+"/gate-passes/"+gp3+"/close", map[string]any{"reason": "Truck took 5 MT only"})
	var o struct{ Status, Issued, Lifted, Packed string }
	get(base+"/orders/"+order, &o)
	if o.Status != "open" || o.Issued != "55.500" {
		t.Fatalf("order after a short gate pass: %+v", o)
	}
	refuse(409, "Finish, close or cancel the open gate passes", "POST", base+"/orders/"+order+"/close", map[string]any{"reason": "Synthetic"})
	var gps []struct{ ID, Status, Quantity string }
	get(base+"/gate-passes?order="+order+"&status=open", &gps)
	w.must(204, "POST", base+"/gate-passes/"+gps[0].ID+"/cancel", map[string]any{"reason": "Truck did not come"})
	gp4 := gp("5")
	lc(gp4, "5")
	lcNo := ""
	{
		b := ps(gp4, "5")
		_ = b
		var g struct{ Liftings []struct{ ID, No string } }
		get(base+"/gate-passes/"+gp4, &g)
		lcNo = g.Liftings[0].ID
	}
	get(base+"/orders/"+order, &o)
	if o.Status != "closed" || o.Lifted != "60.000" {
		t.Fatalf("order after the last truck: %+v", o)
	}
	refuse(422, "This order is closed", "POST", base+"/gate-passes", map[string]any{"orderId": order, "godownId": gd, "gpDate": day(-1), "truckNo": "X", "quantity": "1"})
	w.must(204, "POST", base+"/liftings/"+lcNo+"/cancel", map[string]any{"reason": "Synthetic wrong certificate"})
	get(base+"/orders/"+order, &o)
	if o.Status != "open" {
		t.Fatalf("order after a cancelled certificate: %+v", o)
	}
	lc(gp4, "5")

	// A physical count finds 1 MT short: physical only, with a reason, explained in the reconciliation.
	refuse(422, "Give the reason", "POST", base+"/adjustments", map[string]any{"branchId": br, "godownId": gd, "principalId": pr, "productId": urea, "adjDate": day(-1),
		"side": "physical", "kind": "shortage", "quantity": "1"})
	w.must(201, "POST", base+"/adjustments", map[string]any{"branchId": br, "godownId": gd, "principalId": pr, "productId": urea, "adjDate": day(-1),
		"side": "physical", "kind": "shortage", "quantity": "1", "reason": "Burst bags in the synthetic count"})
	want("40.000", "39.000")
	if s := reconOf("").Stock[0]; s.Difference != "-1.000" || s.ByAdjustments != "-1.000" || s.ByGatePasses != "0.000" {
		t.Fatalf("reconciliation with a count: %+v", s)
	}
	// The receipt cannot be cancelled once its goods went out.
	var rs []struct{ ID string }
	get(base+"/receipts?branch="+br, &rs)
	refuse(409, "already gone out", "POST", base+"/receipts/"+rs[0].ID+"/cancel", map[string]any{"reason": "Synthetic"})

	// Stock limits: a certificate cannot take more than the book stock, a packing slip more than the
	// physical. Two trucks racing for the last 10 MT of DAP: one wins.
	w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": gd, "productId": dap, "receiptDate": day(-2),
		"quantity": "10", "source": "Principal's transfer note STN-SYN-2", "receivedBy": "Synthetic in-charge"})
	o2 := w.field(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-SYN-2", "orderDate": day(-2),
		"partyId": party, "productId": dap, "quantity": "30"}), "id")
	gpDap := func() string {
		return w.field(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o2, "godownId": gd, "gpDate": day(-1), "truckNo": "BR02DAP", "quantity": "10"}), "id")
	}
	a, b, c := gpDap(), gpDap(), gpDap()
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, g := range []string{a, b} {
		wg.Add(1)
		go func(i int, g string) {
			defer wg.Done()
			codes[i], _ = w.call("POST", base+"/gate-passes/"+g+"/liftings", map[string]any{"lcDate": day(-1), "quantity": "10"})
		}(i, g)
	}
	wg.Wait()
	if !(codes[0] == 201 && codes[1] == 422 || codes[0] == 422 && codes[1] == 201) {
		t.Fatalf("two certificates for the last stock: %v", codes)
	}
	refuse(422, "book stock of this product is 0.000", "POST", base+"/gate-passes/"+c+"/liftings", map[string]any{"lcDate": day(-1), "quantity": "1"})
	w.must(201, "POST", base+"/gate-passes/"+c+"/packing-slips", map[string]any{"psDate": day(-1), "quantity": "10", "loadedBy": "Synthetic gang"}) // the goods are still there
	refuse(422, "physical stock of this product is 0.000", "POST", base+"/gate-passes/"+a+"/packing-slips", map[string]any{"psDate": day(-1), "quantity": "1", "loadedBy": "Gang"})

	// A backdated voucher cannot take the stock below zero on its own date: MOP arrives on day -1, so a
	// certificate dated day -2 is refused even though today's stock covers it. Bags stay within the gate pass.
	mop := w.field(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "MOP50", "name": "Synthetic MOP 50 kg", "bagKg": "50"}), "id")
	o3 := w.field(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-SYN-3", "orderDate": day(-3),
		"partyId": party, "productId": mop, "quantity": "5"}), "id")
	gpMop := w.field(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o3, "godownId": gd, "gpDate": day(-3), "truckNo": "BR02MOP", "quantity": "5", "bags": 100}), "id")
	w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": gd, "productId": mop, "receiptDate": day(-1),
		"quantity": "5", "bags": 100, "source": "Principal's transfer note STN-SYN-3", "receivedBy": "Synthetic in-charge"})
	refuse(422, "book stock of this product is 0.000 MT on", "POST", base+"/gate-passes/"+gpMop+"/liftings", map[string]any{"lcDate": day(-2), "quantity": "5"})
	refuse(422, "100 bags left", "POST", base+"/gate-passes/"+gpMop+"/packing-slips", map[string]any{"psDate": day(-1), "quantity": "5", "bags": 101, "loadedBy": "Gang"})
	w.must(201, "POST", base+"/gate-passes/"+gpMop+"/liftings", map[string]any{"lcDate": day(-1), "quantity": "5", "bags": 100})
	w.must(201, "POST", base+"/gate-passes/"+gpMop+"/packing-slips", map[string]any{"psDate": day(-1), "quantity": "5", "bags": 100, "loadedBy": "Gang"})
	// A gate clerk's screens read the masters as choices, without the masters page's agreements.
	var ch map[string]any
	get(base+"/choices", &ch)
	if _, ok := ch["agreements"]; ok || ch["godowns"] == nil {
		t.Fatalf("choices: %v", ch)
	}

	// Fee bill: receipts at 40 a tonne (110 MT), certificates at 60 a tonne (60 + 10 MT), GST 18%.
	var pv struct {
		Lines   []struct{ Kind, Quantity, Amount string }
		Taxable string
	}
	get(base+"/bills/preview?branchId="+br+"&principalId="+pr+"&periodFrom="+day(-30)+"&periodTo="+day(0), &pv)
	if pv.Taxable != "9100.00" || len(pv.Lines) != 2 { // + MOP 5 MT received (200) and dispatched (300)
		t.Fatalf("bill preview: %+v", pv)
	}
	bill := w.must(201, "POST", base+"/bills", cnfPreviewed(t, w, base, map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-30), "periodTo": day(0)}))
	if total := w.field(bill, "total"); total != "10738.00" {
		t.Fatalf("bill total %s", total)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE status = 'posted' AND notes LIKE 'Warehouse (C&F) handling fee%'`); n != 1 {
		t.Fatalf("posted fee invoices: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM journal_entries WHERE source_id = (SELECT invoice_id FROM cnf_bills)`); n != 1 {
		t.Fatalf("fee invoice journal entries: %d", n)
	}
	refuse(409, "Nothing of Synthetic Fertilisers Ltd is left to bill", "POST", base+"/bills", cnfPreviewed(t, w, base, map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-30), "periodTo": day(0)}))
	// An entry dated in the billed period but entered late is taken by the next bill, not lost.
	w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": gd, "productId": mop, "receiptDate": day(-10),
		"quantity": "2", "source": "Late synthetic challan", "receivedBy": "Synthetic in-charge"})
	var late struct {
		Lines []struct {
			Kind    string
			Earlier int
		}
		Taxable string
	}
	get(base+"/bills/preview?branchId="+br+"&principalId="+pr+"&periodFrom="+day(0)+"&periodTo="+day(0), &late)
	if late.Taxable != "80.00" || len(late.Lines) != 1 || late.Lines[0].Earlier != 1 {
		t.Fatalf("late entry preview: %+v", late)
	}
	refuse(409, "on a fee bill", "POST", base+"/liftings/"+w.field([]byte(`{"x":"`+lastLC(t, w, gp4)+`"}`), "x")+"/cancel", map[string]any{"reason": "Synthetic"})
	refuse(422, "Fees are billed up to", "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-1), "receiptRate": "45", "dispatchRate": "65", "itemId": feeItem})

	// The goods never touch the company's own stock or ledger, and nothing links to H&T.
	if n := w.count(`SELECT count(*) FROM stock_moves`); n != 0 {
		t.Fatalf("stock moves from warehouse vouchers: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM information_schema.table_constraints tc JOIN information_schema.constraint_column_usage cu ON cu.constraint_name = tc.constraint_name
		WHERE tc.table_name LIKE 'cnf\_%' AND tc.constraint_type = 'FOREIGN KEY' AND cu.table_name LIKE 'handling\_%'`); n != 0 {
		t.Fatalf("links from Warehouse to H&T: %d", n)
	}
	// The register lists every voucher.
	var reg []struct{ Kind, No string }
	get(base+"/reports/register?branch="+br, &reg)
	kinds := map[string]int{}
	for _, x := range reg {
		kinds[x.Kind]++
	}
	if kinds["Stock receipt"] != 4 || kinds["Stock adjustment"] != 1 || kinds["Packing slip"] < 5 || kinds["Lifting certificate"] < 6 {
		t.Fatalf("register: %v", kinds)
	}
	// CNF-20: every series this test issued (WR, GP, LC, PK, WA, and the module's own WO and WD) holds
	// distinct numbers whose serials run 1, 2, 3… with no gap and no repeat, in whichever form this
	// build issues (the module's own <branch>/<tag>/<FY>/<n>, or Common's 16 characters).
	for _, sr := range []struct{ tag, table, col string }{{"WR", "cnf_receipts", "receipt_no"}, {"GP", "cnf_gate_passes", "gp_no"}, {"LC", "cnf_liftings", "lc_no"},
		{"PK", "cnf_packing_slips", "ps_no"}, {"WA", "cnf_adjustments", "adj_no"}, {"WO", "cnf_orders", "receipt_no"}, {"WD", "cnf_challans", "dc_no"}} {
		rows, err := w.pool.Query(context.Background(), `SELECT `+sr.col+` FROM `+sr.table+` WHERE branch_id = $1 AND `+sr.col+` IS NOT NULL`, w.br)
		if err != nil {
			t.Fatal(err)
		}
		var serials []int
		seen := map[string]bool{}
		for rows.Next() {
			var no string
			rows.Scan(&no)
			if seen[no] {
				t.Fatalf("%s: number %s issued twice", sr.tag, no)
			}
			seen[no] = true
			if !strings.Contains(no, sr.tag) {
				t.Fatalf("%s: number %s is not in its series", sr.tag, no)
			}
			tail := no[strings.LastIndex(no, "/")+1:]
			if !strings.Contains(no, "/") {
				tail = no[len(no)-6:]
			}
			n, err := strconv.Atoi(tail)
			if err != nil {
				t.Fatalf("%s: number %s has no serial", sr.tag, no)
			}
			serials = append(serials, n)
		}
		rows.Close()
		sort.Ints(serials)
		for i, n := range serials {
			if n != i+1 {
				t.Fatalf("%s: serials %v do not run from 1 without a gap", sr.tag, serials)
			}
		}
	}
}

// lastLC is the id of the newest live lifting certificate on a gate pass.
func lastLC(t *testing.T, w *billingWorld, gp string) string {
	t.Helper()
	var id string
	if err := w.pool.QueryRow(t.Context(), `SELECT id::text FROM cnf_liftings WHERE gate_pass_id = $1 AND cancelled_at IS NULL ORDER BY created_at DESC LIMIT 1`, gp).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
