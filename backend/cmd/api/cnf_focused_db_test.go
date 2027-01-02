package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// TestCNFFocused is Rajan's focused check of the Warehouse (CNF) demo (29 Dec), on synthetic data:
//  1. stock and dispatch: backdated receipts, cancels, partial dispatch, short close; MT and bags per
//     principal, godown and product from the voucher date forward; a lifting certificate and a packing
//     slip on the same goods take the book and the physical stock once each, never one stock twice;
//     the unused quantity of a short gate pass goes back to its order;
//  2. billing: a late receipt or certificate from a billed period is charged once on the next bill, at
//     the fee in force on its own date; the posted bill stays as it was; duplicate challans; repeat and
//     simultaneous bill requests;
//  3. access: a gate clerk and a stock clerk see and choose only their assigned godown.
func TestCNFFocused(t *testing.T) {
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
	id := func(b []byte) string { t.Helper(); return w.field(b, "id") }

	// Masters.
	fee := id(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "CFFEE", "name": "C&F handling service", "kind": "service", "hsn": "996729",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"}))
	pr := id(w.must(201, "POST", base+"/principals", map[string]any{"code": "SYNF", "name": "Synthetic Fertilisers Ltd", "customerId": w.cust}))
	g1 := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic godown 1"}))
	g2 := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "G2", "name": "Synthetic godown 2"}))
	urea := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "UREA50", "name": "Synthetic urea 50 kg", "bagKg": "50"}))
	dap := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "DAP50", "name": "Synthetic DAP 50 kg", "bagKg": "50"}))
	party := id(w.must(201, "POST", base+"/parties", map[string]any{"principalId": pr, "code": "D1", "name": "Synthetic dealer"}))
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-30), "receiptRate": "40", "dispatchRate": "60", "itemId": fee})

	receipt := func(g, p, d, qty string, bags any, doc string) string {
		t.Helper()
		return id(w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": p, "receiptDate": d,
			"quantity": qty, "bags": bags, "source": "Synthetic challan " + doc, "sourceDoc": doc, "receivedBy": "Synthetic in-charge"}))
	}
	order := func(p, no, d, qty string) string {
		t.Helper()
		return id(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": no, "orderDate": d, "partyId": party, "productId": p, "quantity": qty}))
	}
	gatePass := func(o, g, d, qty string, bags any) string {
		t.Helper()
		return id(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o, "godownId": g, "gpDate": d, "truckNo": "JH01SY0001", "quantity": qty, "bags": bags}))
	}
	lc := func(gp, d, qty string, bags any) string {
		t.Helper()
		return id(w.must(201, "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": d, "quantity": qty, "bags": bags}))
	}
	ps := func(gp, d, qty string, bags any) string {
		t.Helper()
		return id(w.must(201, "POST", base+"/gate-passes/"+gp+"/packing-slips", map[string]any{"psDate": d, "quantity": qty, "bags": bags, "loadedBy": "Synthetic gang"}))
	}
	type line struct {
		Godown, Product, Book, Physical string
		BookBags, PhysBags              int
	}
	stockOf := func(godown, product string) line {
		t.Helper()
		var s struct{ Lines []line }
		get(base+"/reports/stock?branch="+br, &s)
		for _, l := range s.Lines {
			if l.Godown == godown && l.Product == product {
				return l
			}
		}
		return line{Godown: godown, Product: product, Book: "0", Physical: "0"}
	}
	want := func(godown, product, book, phys string, bb, pb int) {
		t.Helper()
		if s := stockOf(godown, product); s.Book != book || s.Physical != phys || s.BookBags != bb || s.PhysBags != pb {
			t.Fatalf("%s %s: want book %s/%d bags, physical %s/%d bags, got %+v", godown, product, book, bb, phys, pb, s)
		}
	}
	const g1n, g2n, un, dn = "Synthetic godown 1", "Synthetic godown 2", "Synthetic urea 50 kg", "Synthetic DAP 50 kg"

	// ---- 1. Stock and dispatch ----
	receipt(g1, urea, day(-10), "100", 2000, "CH-1")
	receipt(g2, urea, day(-10), "50", 1000, "CH-2")
	r3 := receipt(g1, urea, day(-12), "20", 400, "CH-3") // entered later, dated earlier
	want(g1n, un, "120.000", "120.000", 2400, 2400)
	want(g2n, un, "50.000", "50.000", 1000, 1000)
	refuse(422, "already saved", "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g2, "productId": urea, "receiptDate": day(-9),
		"quantity": "100", "source": "Same challan again", "sourceDoc": "ch-1", "receivedBy": "Synthetic in-charge"})

	o1 := order(urea, "SO-F-1", day(-9), "70")
	gp1 := gatePass(o1, g1, day(-8), "40", 800)
	want(g1n, un, "120.000", "120.000", 2400, 2400) // a gate pass moves no stock
	// Partial dispatch: 25 of 40 MT, certificate and packing slip on the same goods: each stock once.
	lc(gp1, day(-7), "25", 500)
	ps(gp1, day(-7), "25", 500)
	want(g1n, un, "95.000", "95.000", 1900, 1900)
	want(g2n, un, "50.000", "50.000", 1000, 1000)
	// Short close: the unused 15 MT go back to the order.
	w.must(204, "POST", base+"/gate-passes/"+gp1+"/close", map[string]any{"reason": "Truck took 25 MT"})
	var o struct{ Issued, Lifted, Packed, Status string }
	get(base+"/orders/"+o1, &o)
	if o.Issued != "25.000" || o.Status != "open" {
		t.Fatalf("order after a short gate pass: %+v", o)
	}
	refuse(422, "has 45.000 MT left", "POST", base+"/gate-passes", map[string]any{"orderId": o1, "godownId": g1, "gpDate": day(-6), "truckNo": "X", "quantity": "46"})
	gp2 := gatePass(o1, g1, day(-6), "45", 900)
	lc(gp2, day(-5), "20", 400)
	var rec struct {
		GatePasses []struct{ ID, Pending, Difference string }
	}
	get(base+"/reports/reconciliation?branch="+br, &rec)
	if len(rec.GatePasses) != 1 || rec.GatePasses[0].ID != gp2 || rec.GatePasses[0].Pending != "physical" || rec.GatePasses[0].Difference != "20.000" {
		t.Fatalf("reconciliation after a certificate alone: %+v", rec)
	}
	ps(gp2, day(-5), "20", 400)
	want(g1n, un, "75.000", "75.000", 1500, 1500)

	// A backdated certificate holds the earlier receipt: cancelling that receipt is refused until the
	// certificate is cancelled; then the gate pass is cancelled and the receipt goes.
	o2 := order(urea, "SO-F-2", day(-12), "10")
	gp3 := gatePass(o2, g1, day(-12), "10", 200)
	lc3 := lc(gp3, day(-11), "10", 200)
	refuse(409, "already gone out", "POST", base+"/receipts/"+r3+"/cancel", map[string]any{"reason": "Synthetic wrong receipt"})
	w.must(204, "POST", base+"/liftings/"+lc3+"/cancel", map[string]any{"reason": "Synthetic wrong certificate"})
	w.must(204, "POST", base+"/gate-passes/"+gp3+"/cancel", map[string]any{"reason": "Truck did not come"})
	w.must(204, "POST", base+"/receipts/"+r3+"/cancel", map[string]any{"reason": "Synthetic wrong receipt"})
	want(g1n, un, "55.000", "55.000", 1100, 1100)
	get(base+"/orders/"+o2, &o)
	if o.Issued != "0.000" {
		t.Fatalf("order after its gate pass was cancelled: %+v", o)
	}

	// Bags are counted like tonnes: goods received without bags give no bags to take out.
	receipt(g1, dap, day(-3), "10", nil, "CH-4")
	o3 := order(dap, "SO-F-3", day(-3), "10")
	gp4 := gatePass(o3, g1, day(-3), "10", nil)
	refuse(422, "receipts without bags count none", "POST", base+"/gate-passes/"+gp4+"/packing-slips", map[string]any{"psDate": day(-3), "quantity": "10", "bags": 200, "loadedBy": "Gang"})
	ps(gp4, day(-3), "10", nil)
	lc(gp4, day(-3), "10", nil)
	want(g1n, dn, "0.000", "0.000", 0, 0)

	// ---- 2. Billing ----
	// Bill 1 up to day -6: receipts 150 MT at 40, certificate 25 MT at 60 = 7,500 + GST 18% = 8,850.
	// Two requests at once: one bill.
	codes := make([]int, 2)
	bodies := make([][]byte, 2)
	var wg sync.WaitGroup
	reviewed := cnfPreviewed(t, w, base, map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-30), "periodTo": day(-6)})
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], bodies[i] = w.call("POST", base+"/bills", reviewed)
		}(i)
	}
	wg.Wait()
	first := 0
	if codes[0] != 201 {
		first = 1
	}
	// The second, sent from the same preview, finds the entries billed: it is refused as changed
	// since it was reviewed, and posts nothing (CNF-05).
	if codes[first] != 201 || codes[1-first] != 409 || !strings.Contains(string(bodies[1-first]), "preview_changed") {
		t.Fatalf("two bill requests at once: %v %s %s", codes, bodies[0], bodies[1])
	}
	b1 := w.field(bodies[first], "invoiceId")
	if total := w.field(bodies[first], "total"); total != "8850.00" {
		t.Fatalf("bill 1 total %s", total)
	}
	refuse(409, "Nothing of", "POST", base+"/bills", cnfPreviewed(t, w, base, map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-30), "periodTo": day(-6)}))
	// A new fee from day -5; a receipt dated day -8 (in bill 1's days) is entered late.
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-5), "receiptRate": "50", "dispatchRate": "70", "itemId": fee})
	late := receipt(g2, urea, day(-8), "10", 200, "CH-5")
	// Bill 2 (day -5 to today): the late receipt at the old fee (40), DAP 10 MT received at 50,
	// certificates 20 + 10 MT at 70 = 400 + 500 + 2,100 = 3,000 + GST = 3,540.
	var pv struct {
		Lines []struct {
			Kind, AgreementFrom, Quantity, Rate, Amount string
			Earlier                                     int
		}
		Taxable string
	}
	get(base+"/bills/preview?branchId="+br+"&principalId="+pr+"&periodFrom="+day(-5)+"&periodTo="+day(0), &pv)
	if pv.Taxable != "3000.00" || len(pv.Lines) != 3 || pv.Lines[0].Rate != "40.00" || pv.Lines[0].Earlier != 1 || pv.Lines[0].Quantity != "10.000" {
		t.Fatalf("bill 2 preview: %+v", pv)
	}
	bill2 := w.must(201, "POST", base+"/bills", cnfPreviewed(t, w, base, map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-5), "periodTo": day(0)}))
	if total := w.field(bill2, "total"); total != "3540.00" {
		t.Fatalf("bill 2 total %s", total)
	}
	var b1total string
	if err := w.pool.QueryRow(t.Context(), `SELECT total::text || ' ' || status FROM sales_invoices WHERE id = $1`, b1).Scan(&b1total); err != nil || b1total != "8850.00 posted" {
		t.Fatalf("bill 1 after bill 2: %q %v", b1total, err)
	}
	if n := w.count(`SELECT count(*) FROM cnf_receipts WHERE id = '` + late + `' AND bill_id = (SELECT id FROM cnf_bills WHERE invoice_id = '` + w.field(bill2, "invoiceId") + `')`); n != 1 {
		t.Fatalf("late receipt on bill 2: %d", n)
	}
	refuse(409, "Nothing of", "POST", base+"/bills", cnfPreviewed(t, w, base, map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-30), "periodTo": day(0)}))
	if n := w.count(`SELECT count(*) FROM cnf_receipts WHERE cancelled_at IS NULL AND bill_id IS NULL`) + w.count(`SELECT count(*) FROM cnf_liftings WHERE cancelled_at IS NULL AND bill_id IS NULL`); n != 0 {
		t.Fatalf("entries left unbilled: %d", n)
	}
	// A billed receipt cannot be cancelled (the bill stays as posted); a cancelled receipt's challan can
	// be received again.
	refuse(409, "on a fee bill", "POST", base+"/receipts/"+late+"/cancel", map[string]any{"reason": "Synthetic"})
	receipt(g1, urea, day(0), "20", 400, "CH-3")

	// ---- 3. Access: a gate clerk and a stock clerk at godown 1 only ----
	hash, err := auth.HashPassword("Synthetic-CNF-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	clerk := func(code, email string, perms map[string]string) (uuid.UUID, *http.Client) {
		role, user := uuid.New(), uuid.New()
		w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, w.g, code)
		for res, acts := range perms {
			w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = $2 AND a.code = ANY(string_to_array($3, ','))`, role, res, acts)
		}
		w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, user, email, "Synthetic "+code, hash)
		w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), user, role, w.co)
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-CNF-Pass-1"}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, b)
		}
		return user, cl
	}
	gateID, gate := clerk("CNF_GATE", "gate.cnf@example.invalid", map[string]string{"cnf.order": "VIEW,CREATE"})
	stockID, stk := clerk("CNF_STOCK", "stock.cnf@example.invalid", map[string]string{"cnf.stock": "VIEW,CREATE", "cnf.order": "VIEW"})
	w.must(204, "PUT", base+"/godowns/"+g1+"/staff", map[string]any{"userIds": []string{gateID.String(), stockID.String()}})
	as := func(cl *http.Client, wantSt int, method, path string, body any) []byte {
		t.Helper()
		st, b := call(t, cl, w.baseURL, method, path, body, nil)
		if st != wantSt {
			t.Fatalf("%s %s: want %d, got %d %s", method, path, wantSt, st, b)
		}
		return b
	}
	// A gate pass on godown 2 that the clerks must not see.
	o4 := order(urea, "SO-F-4", day(-1), "10")
	gp5 := gatePass(o4, g2, day(-1), "5", nil)

	var ch struct {
		Godowns    []struct{ Code string }
		Principals []map[string]any
		Agreements []any
	}
	if err := json.Unmarshal(as(gate, 200, "GET", base+"/choices", nil), &ch); err != nil {
		t.Fatal(err)
	}
	if len(ch.Godowns) != 1 || ch.Godowns[0].Code != "G1" || ch.Agreements != nil || ch.Principals[0]["customerId"] != nil {
		t.Fatalf("gate clerk's choices: %+v", ch)
	}
	var gps []struct{ Godown string }
	json.Unmarshal(as(gate, 200, "GET", base+"/gate-passes?status=", nil), &gps) //nolint:errcheck // checked below
	for _, g := range gps {
		if g.Godown != g1n {
			t.Fatalf("gate clerk sees a gate pass of %s", g.Godown)
		}
	}
	if st, b := call(t, gate, w.baseURL, "POST", base+"/gate-passes", map[string]any{"orderId": o4, "godownId": g2, "gpDate": day(0), "truckNo": "X", "quantity": "1"}, nil); st != 422 || !strings.Contains(string(b), "assigned to") {
		t.Fatalf("gate clerk at godown 2: %d %s", st, b)
	}
	as(gate, 201, "POST", base+"/gate-passes", map[string]any{"orderId": o4, "godownId": g1, "gpDate": day(0), "truckNo": "JH01SY0002", "quantity": "5"})
	as(gate, 403, "GET", base+"/receipts", nil)
	as(gate, 403, "GET", base+"/gate-passes/"+gp5, nil)

	var rs []struct{ ReceiptNo, Godown string }
	json.Unmarshal(as(stk, 200, "GET", base+"/receipts", nil), &rs) //nolint:errcheck // checked below
	if len(rs) == 0 {
		t.Fatal("stock clerk sees no receipts")
	}
	for _, x := range rs {
		if x.Godown != g1n {
			t.Fatalf("stock clerk sees receipt %s of %s", x.ReceiptNo, x.Godown)
		}
	}
	if st, b := call(t, stk, w.baseURL, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g2, "productId": urea, "receiptDate": day(0),
		"quantity": "1", "source": "Synthetic", "receivedBy": "Synthetic"}, nil); st != 422 || !strings.Contains(string(b), "assigned to") {
		t.Fatalf("stock clerk receipt at godown 2: %d %s", st, b)
	}
	as(stk, 403, "POST", base+"/gate-passes/"+gp5+"/liftings", map[string]any{"lcDate": day(0), "quantity": "1"})
	var st struct{ Lines []struct{ Godown string } }
	json.Unmarshal(as(stk, 200, "GET", base+"/reports/stock", nil), &st) //nolint:errcheck // checked below
	for _, l := range st.Lines {
		if l.Godown != g1n {
			t.Fatalf("stock clerk's stock statement shows %s", l.Godown)
		}
	}
	as(stk, 403, "GET", base+"/bills", nil)
	as(stk, 403, "GET", base+"/setup", nil)
	// Taken off the godown, the clerk sees nothing of it.
	w.must(204, "PUT", base+"/godowns/"+g1+"/staff", map[string]any{"userIds": []string{gateID.String()}})
	if b := as(stk, 200, "GET", base+"/receipts", nil); strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("stock clerk off the godown still sees %s", b)
	}
}
