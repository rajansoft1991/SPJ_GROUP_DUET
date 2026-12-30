package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// TestCNFSaleOrder is the Warehouse Sale Order and its child screens (Rajan's acceptance list, 29 Dec),
// on synthetic data, through the same API calls the screens make: the three order types with their
// receipt and reference numbers, the order copy, two product lines of two bag sizes, a partial gate
// pass with its issue charge and transport details, then the lifting certificate, packing slip and
// delivery challan with different balances, and the reconciliation fields; and the refusals: another
// order's line or gate pass, a closed party or transporter, a bad truck number, a date before the
// order, a wrong attachment, too much at each step, a line in use, a repeated request, a header field
// a gate pass depends on, and a write without the right. The stock moves only on the lifting
// certificate (book) and packing slip (physical), as before.
func TestCNFSaleOrder(t *testing.T) {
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

	// Masters: a principal, two godowns, two products of two bag sizes, parties of each type (one
	// closed), a transporter with a truck, a closed transporter, an issue rate and the issue ledgers.
	pr := id(w.must(201, "POST", base+"/principals", map[string]any{"code": "SYNP", "name": "Synthetic Principal Ltd", "customerId": w.cust}))
	pr2 := id(w.must(201, "POST", base+"/principals", map[string]any{"code": "OTHP", "name": "Synthetic Other Principal", "customerId": w.cust}))
	g1 := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "W1", "name": "Synthetic warehouse 1"}))
	g2 := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "W2", "name": "Synthetic warehouse 2"}))
	urea := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "UREA45", "name": "Synthetic urea 45 kg", "bagKg": "45"}))
	dap := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "DAP50", "name": "Synthetic DAP 50 kg", "bagKg": "50"}))
	other := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr2, "code": "OTH", "name": "Synthetic other product", "bagKg": "50"}))
	party := func(code, name, typ string) string {
		return id(w.must(201, "POST", base+"/parties", map[string]any{"principalId": pr, "code": code, "name": name, "partyType": typ, "address": "1 Synthetic Road, " + name,
			"email": strings.ToLower(code) + "@example.invalid", "mobile": "9000000001", "state": "Jharkhand", "district": "Ranchi", "block": "Kanke", "foArea": "Ranchi FO"}))
	}
	firm := party("RF1", "Synthetic Krishi Kendra", "registered_firm")
	whp := party("WP1", "Synthetic Warehouse Party", "warehouse_party")
	dist := party("DP1", "Synthetic Distributor", "distribution_party")
	closed := party("RF2", "Synthetic Closed Firm", "registered_firm")
	w.must(204, "PUT", base+"/masters/parties/"+closed+"/active", map[string]any{"active": false})
	foreign := id(w.must(201, "POST", base+"/parties", map[string]any{"principalId": pr2, "code": "OP1", "name": "Synthetic other party"}))
	refuse(422, "10-digit mobile", "POST", base+"/parties", map[string]any{"principalId": pr, "code": "BAD", "name": "Synthetic", "mobile": "12345"})
	tr := id(w.must(201, "POST", base+"/transporters", map[string]any{"branchId": br, "code": "SYT", "name": "Synthetic Transport Co", "mobile": "9123456780"}))
	truck := id(w.must(201, "POST", base+"/trucks", map[string]any{"transporterId": tr, "truckNo": "jh01ab1234"}))
	trOff := id(w.must(201, "POST", base+"/transporters", map[string]any{"branchId": br, "code": "OFF", "name": "Synthetic closed carrier"}))
	w.must(204, "PUT", base+"/masters/transporters/"+trOff+"/active", map[string]any{"active": false})
	refuse(422, "like JH01AB1234", "POST", base+"/trucks", map[string]any{"transporterId": tr, "truckNo": "12-XYZ"})
	w.must(201, "POST", base+"/gp-rates", map[string]any{"godownId": g1, "productId": urea, "validFrom": day(-30), "rate": "2.50"})
	w.mustH(201, "POST", w.base+"/finance/accounts", map[string]any{"code": "GPCASH", "name": "Synthetic gate cash", "group": "cash_bank"}, uuid.NewString())
	w.mustH(201, "POST", w.base+"/finance/accounts", map[string]any{"code": "GPCRED", "name": "Synthetic gate credit", "group": "receivables"}, uuid.NewString())
	var setup struct{ Accounts []struct{ ID, Group string } }
	get(base+"/setup", &setup)
	var cash, recv string
	for _, a := range setup.Accounts {
		if a.Group == "cash_bank" && cash == "" {
			cash = a.ID
		}
		if a.Group == "receivables" && recv == "" {
			recv = a.ID
		}
	}
	if cash == "" || recv == "" {
		t.Fatalf("ledgers for the issue modes: %+v", setup.Accounts)
	}
	refuse(422, "cash or bank", "PUT", base+"/godowns/"+g1+"/issue-ledgers", map[string]any{"cashAccountId": recv})
	w.must(204, "PUT", base+"/godowns/"+g1+"/issue-ledgers", map[string]any{"cashAccountId": cash})

	// Stock in both godowns, as before.
	receipt := func(g, p, qty string, bags int, doc string) {
		w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": p, "receiptDate": day(-10),
			"quantity": qty, "bags": bags, "source": "Synthetic challan " + doc, "sourceDoc": doc, "receivedBy": "Synthetic in-charge"})
	}
	receipt(g1, urea, "45", 1000, "SO-CH-1")
	receipt(g1, dap, "50", 1000, "SO-CH-2")
	receipt(g2, urea, "9", 200, "SO-CH-3")

	// ---- Sale order: three types, numbers, header rules ----
	header := func(typ string, recon bool, no string) map[string]any {
		return map[string]any{"branchId": br, "principalId": pr, "godownId": g1, "receivedDate": day(-5), "orderType": typ, "reconApplicable": recon,
			"orderNo": no, "orderDate": day(-6), "partyId": firm}
	}
	refuse(422, "Select Type Of Order", "POST", base+"/sale-orders", header("cash_sale", false, "X"))
	refuse(422, "cannot be after the day it was received", "POST", base+"/sale-orders", func() map[string]any { h := header("manual_release", false, "X"); h["orderDate"] = day(-4); return h }())
	refuse(422, "invoice date with its number", "POST", base+"/sale-orders", func() map[string]any { h := header("manual_release", false, "X"); h["invoiceNo"] = "INV-1"; return h }())
	refuse(422, "active party", "POST", base+"/sale-orders", func() map[string]any { h := header("manual_release", false, "X"); h["partyId"] = closed; return h }())
	refuse(422, "party of this principal", "POST", base+"/sale-orders", func() map[string]any { h := header("manual_release", false, "X"); h["partyId"] = foreign; return h }())
	var next struct{ ReceiptNo string }
	get(base+"/sale-orders/next-no?godown="+g1+"&date="+day(-5), &next)
	key := uuid.NewString()
	b := w.mustH(201, "POST", base+"/sale-orders", header("delivery_order", true, "DO-SYN-1"), key)
	var so struct{ ID, RefNo, ReceiptNo string }
	json.Unmarshal(b, &so) //nolint:errcheck // checked below
	if so.RefNo == "" || so.ReceiptNo != next.ReceiptNo || so.RefNo == so.ReceiptNo {
		t.Fatalf("numbers: preview %q, saved %+v", next.ReceiptNo, so)
	}
	// The same request again (a double press) gives the first answer and saves nothing more.
	again := w.mustH(201, "POST", base+"/sale-orders", header("delivery_order", true, "DO-SYN-1"), key)
	if w.field(again, "id") != so.ID {
		t.Fatalf("repeated request made another order: %s", again)
	}
	mr := id(w.must(201, "POST", base+"/sale-orders", header("manual_release", false, "MR-SYN-1")))
	sto := id(w.must(201, "POST", base+"/sale-orders", header("stock_transfer", true, "STO-SYN-1")))
	refuse(422, "already entered", "POST", base+"/sale-orders", header("delivery_order", true, "do-syn-1"))
	if n := w.count(`SELECT count(*) FROM cnf_orders WHERE order_type IN ('manual_release', 'delivery_order', 'stock_transfer')`); n != 3 {
		t.Fatalf("orders saved: %d", n)
	}
	_ = sto

	// The order copy: a PDF of up to 100 KB, checked on the server.
	adminJar, _ := cookiejar.New(nil)
	admin := &http.Client{Jar: adminJar}
	if st, b := call(t, admin, w.baseURL, "POST", "/auth/login", map[string]string{"email": "admin.docid@example.invalid", "password": "Synthetic-Doc-Identity-1"}, nil); st != 200 {
		t.Fatalf("admin login: %d %s", st, b)
	}
	upload := func(order, name string, body []byte) (int, string) {
		req, _ := http.NewRequest("PUT", w.baseURL+"/api/v1"+base+"/sale-orders/"+order+"/attachment?filename="+name, bytes.NewReader(body))
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Content-Type", "application/pdf")
		res, err := admin.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out bytes.Buffer
		out.ReadFrom(res.Body) //nolint:errcheck // body is checked by the caller
		return res.StatusCode, out.String()
	}
	pdf := append([]byte("%PDF-1.4\n%synthetic\n"), bytes.Repeat([]byte("synthetic order copy "), 100)...)
	if st, msg := upload(so.ID, "order.txt", []byte("hello")); st != 422 {
		t.Fatalf("a text file as the order copy: %d %s", st, msg)
	}
	if st, msg := upload(so.ID, "big.pdf", append([]byte("%PDF-1.4\n"), make([]byte, 101*1024)...)); st != 422 || !strings.Contains(msg, "100 KB") {
		t.Fatalf("a big PDF: %d %s", st, msg)
	}
	if st, msg := upload(so.ID, "do-syn-1.pdf", pdf); st != 204 {
		t.Fatalf("the order copy: %d %s", st, msg)
	}
	if got := w.must(200, "GET", base+"/sale-orders/"+so.ID+"/attachment", nil); !bytes.HasPrefix(got, []byte("%PDF")) {
		t.Fatal("the order copy did not come back")
	}

	// ---- Product lines: two bag sizes, a line of each warehouse ----
	refuse(422, "whole number", "POST", base+"/sale-orders/"+so.ID+"/lines", map[string]any{"productId": urea, "godownId": g1, "quantity": "10.5"})
	refuse(422, "active product of this principal", "POST", base+"/sale-orders/"+so.ID+"/lines", map[string]any{"productId": other, "godownId": g1, "quantity": "10"})
	lu := id(w.must(201, "POST", base+"/sale-orders/"+so.ID+"/lines", map[string]any{"productId": urea, "batchDate": day(-5), "godownId": g1, "quantity": "400"}))
	ld := id(w.must(201, "POST", base+"/sale-orders/"+so.ID+"/lines", map[string]any{"productId": dap, "batchDate": day(-5), "godownId": g1, "quantity": "100"}))
	lu2 := id(w.must(201, "POST", base+"/sale-orders/"+so.ID+"/lines", map[string]any{"productId": urea, "godownId": g2, "quantity": "50"}))
	var o struct {
		Quantity string
		Lines    []struct {
			ID, Quantity, Issued string
			Bags                 int
		}
		UpdatedAt string `json:"updatedAtRaw"`
	}
	get(base+"/sale-orders/"+so.ID, &o)
	if o.Quantity != "25.250" || len(o.Lines) != 3 || o.Lines[0].Quantity != "18.000" || o.Lines[0].Bags != 400 || o.Lines[1].Quantity != "5.000" {
		t.Fatalf("lines: %+v", o)
	}
	var list []struct{ ID, Product, Quantity, OrderType, ReceiptNo string }
	get(base+"/sale-orders?branch="+br, &list)
	for _, x := range list {
		if x.ID == so.ID && (x.Product != "Multiple" || x.Quantity != "25.250") {
			t.Fatalf("records row: %+v", x)
		}
	}

	// ---- Gate pass on the urea line: charge, transport, limits ----
	tp := map[string]any{"source": "warehouse", "transporterId": tr, "truckMode": "master", "truckId": truck, "driverName": "Synthetic driver", "driverMobile": "9876543210",
		"receivedBy": "Synthetic receiver", "receiverMobile": "9876501234"}
	gp := func(line, doc, d, qty string, charge map[string]any, transport map[string]any) map[string]any {
		return map[string]any{"lineId": line, "docNo": doc, "gpDate": d, "quantity": qty, "remarks": "Synthetic", "transport": transport, "charge": charge}
	}
	refuse(422, "on or after the order was received", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-6), "100", nil, tp))
	refuse(422, "left for gate passes", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-4), "401", nil, tp))
	refuse(422, "product line of this order", "POST", base+"/sale-orders/"+mr+"/gate-passes", gp(lu, "GP-1", day(-4), "10", nil, tp))
	refuse(422, "active transporter", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-4), "10", nil, map[string]any{"source": "warehouse", "transporterId": trOff, "truckMode": "manual", "truckNo": "JH01AB9999"}))
	refuse(422, "like JH01AB1234", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-4), "10", nil, map[string]any{"source": "self_party", "transporterName": "Party's own", "truckNo": "bad truck"}))
	refuse(422, "Give the truck", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-4), "10", nil, nil))
	refuse(422, "Select Issue Mode", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-4), "200", map[string]any{}, tp))
	refuse(422, "No credit ledger", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-4), "200", map[string]any{"issueMode": "credit"}, tp))
	refuse(422, "cannot be more than the charge", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-1", day(-4), "200", map[string]any{"issueMode": "cash", "discount": "600"}, tp))
	refuse(422, "No gate pass issue rate", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(ld, "GP-1", day(-4), "10", map[string]any{"issueMode": "cash"}, tp))
	journals := w.count(`SELECT count(*) FROM journal_entries`)
	gpKey := uuid.NewString()
	gpBody := gp(lu, "GP-1", day(-4), "200", map[string]any{"issueMode": "cash", "mailReceipt": "20", "ewayReceipt": "30", "discount": "10", "remarks": "Synthetic receipt"}, tp)
	gp1 := w.field(w.mustH(201, "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gpBody, gpKey), "id")
	if w.field(w.mustH(201, "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gpBody, gpKey), "id") != gp1 {
		t.Fatal("a repeated gate pass request made a second gate pass")
	}
	refuse(422, "already on another gate pass", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "gp-1", day(-4), "10", nil, tp))
	var gps struct {
		GatePasses []struct {
			ID, GPNo, DocNo, Quantity, GPRate, GPAmount, TotalReceipt, IssueMode, Lifted string
			Bags                                                                         int
			Transport                                                                    map[string]any
		}
	}
	get(base+"/sale-orders/"+so.ID, &gps)
	g := gps.GatePasses[0]
	// 200 bags x Rs 2.50 = 500; + 20 + 30 - 10 = 540.
	if len(gps.GatePasses) != 1 || g.Quantity != "9.000" || g.Bags != 200 || g.GPRate != "2.50" || g.GPAmount != "500.00" || g.TotalReceipt != "540.00" || g.IssueMode != "cash" ||
		g.Transport["truckNo"] != "JH01AB1234" || g.Transport["transporterName"] != "Synthetic Transport Co" || g.Transport["transporterMobile"] != "9123456780" {
		t.Fatalf("gate pass: %+v", gps.GatePasses)
	}
	// A gate pass moves no stock; it posts nothing.
	if n := w.count(`SELECT count(*) FROM journal_entries`); n != journals {
		t.Fatalf("the issue charge posted %d entries", n-journals)
	}
	// The line holds 200 bags now: it cannot go below that, change product, or be removed.
	refuse(422, "cannot go below that", "PUT", base+"/sale-orders/"+so.ID+"/lines/"+lu, map[string]any{"productId": urea, "godownId": g1, "quantity": "150"})
	refuse(422, "its product stays", "PUT", base+"/sale-orders/"+so.ID+"/lines/"+lu, map[string]any{"productId": dap, "godownId": g1, "quantity": "300"})
	refuse(409, "cannot be removed", "DELETE", base+"/sale-orders/"+so.ID+"/lines/"+lu, nil)
	w.must(204, "DELETE", base+"/sale-orders/"+so.ID+"/lines/"+lu2, nil) // a line nothing was issued on goes
	// The header keeps what the gate pass depends on.
	h := header("delivery_order", true, "DO-SYN-1")
	h["partyId"], h["updatedAt"] = whp, ""
	refuse(422, "consignee stays", "PUT", base+"/sale-orders/"+so.ID, h)
	h["partyId"], h["godownId"] = firm, g2
	refuse(422, "warehouse stays", "PUT", base+"/sale-orders/"+so.ID, h)
	h["godownId"], h["receivedDate"] = g1, day(-3)
	refuse(422, "stays on or before it", "PUT", base+"/sale-orders/"+so.ID, h)
	h["receivedDate"], h["invoiceNo"], h["invoiceDate"] = day(-5), "SYN-INV-1", day(-5)
	w.must(200, "PUT", base+"/sale-orders/"+so.ID, h) // references may change
	// Edit a gate pass with nothing on it: its own allowance comes back (200 of 400 is its own).
	w.must(200, "PUT", base+"/sale-orders/"+so.ID+"/gate-passes/"+gp1, gp(lu, "GP-1", day(-4), "250", map[string]any{"issueMode": "cash"}, tp))
	refuse(422, "has 150 Bag", "POST", base+"/sale-orders/"+so.ID+"/gate-passes", gp(lu, "GP-2", day(-4), "151", nil, tp))

	// ---- Lift Certificate: partial, with its own transport ----
	refuse(422, "left for a lifting certificate", "POST", base+"/gate-passes/"+gp1+"/liftings", map[string]any{"lcDate": day(-3), "unitQuantity": "251", "docNo": "LC-1"})
	lcTp := map[string]any{"source": "self_party", "transporterName": "Synthetic party carrier", "truckNo": "JH02CD5678"}
	lc1 := w.field(w.must(201, "POST", base+"/gate-passes/"+gp1+"/liftings", map[string]any{"lcDate": day(-3), "unitQuantity": "150", "docNo": "LC-1", "remarks": "Synthetic", "transport": lcTp}), "id")
	refuse(422, "cancel this certificate", "PUT", base+"/liftings/"+lc1, map[string]any{"docNo": "LC-1A", "quantity": "100"})
	w.must(204, "PUT", base+"/liftings/"+lc1, map[string]any{"docNo": "LC-1A", "remarks": "Number corrected", "transport": lcTp})
	// Packing slip as before (its own screen), 100 bags.
	w.must(201, "POST", base+"/gate-passes/"+gp1+"/packing-slips", map[string]any{"psDate": day(-3), "quantity": "4.5", "bags": 100, "loadedBy": "Synthetic gang"})
	// A gate pass with children keeps its quantity.
	refuse(409, "stay", "PUT", base+"/sale-orders/"+so.ID+"/gate-passes/"+gp1, gp(lu, "GP-1", day(-4), "240", map[string]any{"issueMode": "cash"}, tp))

	// ---- Delivery Challan: within what is both lifted (150) and loaded (100) ----
	dc := func(doc, qty, ce, cr string) map[string]any {
		return map[string]any{"docNo": doc, "dcDate": day(-2), "quantity": qty, "consigneeId": ce, "consignorId": cr, "remarks": "Synthetic", "transport": lcTp}
	}
	refuse(422, "lifted and loaded but not yet", "POST", base+"/gate-passes/"+gp1+"/challans", dc("DC-1", "101", whp, dist))
	refuse(422, "party of this order's principal", "POST", base+"/gate-passes/"+gp1+"/challans", dc("DC-1", "50", foreign, dist))
	refuse(422, "active party", "POST", base+"/gate-passes/"+gp1+"/challans", dc("DC-1", "50", closed, dist))
	dcKey := uuid.NewString()
	dc1 := w.field(w.mustH(201, "POST", base+"/gate-passes/"+gp1+"/challans", dc("DC-1", "60", whp, dist), dcKey), "id")
	if w.field(w.mustH(201, "POST", base+"/gate-passes/"+gp1+"/challans", dc("DC-1", "60", whp, dist), dcKey), "id") != dc1 {
		t.Fatal("a repeated challan request made a second challan")
	}
	refuse(422, "40 Bag", "POST", base+"/gate-passes/"+gp1+"/challans", dc("DC-2", "41", whp, dist))
	w.must(200, "PUT", base+"/challans/"+dc1, dc("DC-1", "100", dist, whp)) // its own 60 comes back; roles swap independently
	var c struct {
		Challans []struct{ WhPartyName, ConsigneeName, ConsignorName, Quantity string }
	}
	get(base+"/sale-orders/"+so.ID, &c)
	if c.Challans[0].WhPartyName != "Synthetic Krishi Kendra" || c.Challans[0].ConsigneeName != "Synthetic Distributor" || c.Challans[0].ConsignorName != "Synthetic Warehouse Party" || c.Challans[0].Quantity != "4.500" {
		t.Fatalf("challan parties: %+v", c.Challans)
	}
	// The lifting certificate cannot be cancelled while the challan stands on it.
	refuse(409, "cancel them first", "POST", base+"/liftings/"+lc1+"/cancel", map[string]any{"reason": "Synthetic test"})

	// Stock: book down by the certificate (150 bags = 6.75 MT), physical by the packing slip (100 bags
	// = 4.5 MT); the gate pass and the challan moved nothing.
	var s struct {
		Lines []struct{ Godown, Product, Book, Physical string }
	}
	get(base+"/reports/stock?branch="+br, &s)
	for _, l := range s.Lines {
		if l.Godown == "Synthetic warehouse 1" && l.Product == "Synthetic urea 45 kg" && (l.Book != "38.250" || l.Physical != "40.500") {
			t.Fatalf("stock after the chain: %+v", l)
		}
	}

	// ---- Reconciliation: its fields only ----
	get(base+"/sale-orders/"+so.ID, &o)
	w.must(204, "PUT", base+"/sale-orders/"+so.ID+"/recon", map[string]any{"orderType": "delivery_order", "reconApplicable": false, "orderNo": "DO-SYN-1",
		"orderDate": day(-6), "invoiceNo": "SYN-INV-2", "invoiceDate": day(-4), "updatedAt": o.UpdatedAt})
	refuse(409, "after you opened it", "PUT", base+"/sale-orders/"+so.ID+"/recon", map[string]any{"orderType": "delivery_order", "reconApplicable": true, "orderNo": "DO-SYN-1",
		"orderDate": day(-6), "updatedAt": o.UpdatedAt})
	var after struct {
		ReconApplicable bool
		InvoiceNo       string
		Lines           []any
	}
	get(base+"/sale-orders/"+so.ID, &after)
	if after.ReconApplicable || after.InvoiceNo != "SYN-INV-2" || len(after.Lines) != 2 {
		t.Fatalf("after reconciliation: %+v", after)
	}

	// ---- A viewer may look, not write ----
	hash, err := auth.HashPassword("Synthetic-CNF-Pass-2")
	if err != nil {
		t.Fatal(err)
	}
	role, user := uuid.New(), uuid.New()
	w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'CNF_VIEW', 'CNF_VIEW')`, role, w.g)
	w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code IN ('cnf.order', 'cnf.stock') AND a.code = 'VIEW'`, role)
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'view.cnf@example.invalid', 'Synthetic viewer', $2)`, user, hash)
	w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), user, role, w.co)
	w.must(204, "PUT", base+"/godowns/"+g1+"/staff", map[string]any{"userIds": []string{user.String()}})
	jar, _ := cookiejar.New(nil)
	viewer := &http.Client{Jar: jar}
	if st, b := call(t, viewer, w.baseURL, "POST", "/auth/login", map[string]string{"email": "view.cnf@example.invalid", "password": "Synthetic-CNF-Pass-2"}, nil); st != 200 {
		t.Fatalf("viewer login: %d %s", st, b)
	}
	if st, _ := call(t, viewer, w.baseURL, "GET", base+"/sale-orders/"+so.ID, nil, nil); st != 200 {
		t.Fatalf("viewer cannot open the order: %d", st)
	}
	for _, x := range []struct{ method, path string }{{"POST", base + "/sale-orders"}, {"PUT", base + "/sale-orders/" + so.ID + "/recon"},
		{"POST", base + "/sale-orders/" + so.ID + "/gate-passes"}, {"POST", base + "/gate-passes/" + gp1 + "/challans"}, {"POST", base + "/sale-orders/" + so.ID + "/lines"}} {
		if st, b := call(t, viewer, w.baseURL, x.method, x.path, map[string]any{}, nil); st != 403 {
			t.Fatalf("viewer %s %s: %d %s", x.method, x.path, st, b)
		}
	}
}
