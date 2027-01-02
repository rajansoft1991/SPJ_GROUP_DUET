package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHandlingTransitFlow walks one synthetic rake end to end up to the warehouse door: trucks to the
// local warehouse in transit, the e-way bill rules (one e-way bill one truck, even saved at the same
// moment), the warehouse's signed receipt that hands the goods over, the vendor's bill, and an expense
// bill cancelled from Purchase (refused, pointing to H&T) and from H&T (charge, payable, ledger and
// rake profit all follow). What the warehouse holds after the receipt is the Warehouse (CNF) module's.
func TestHandlingTransitFlow(t *testing.T) {
	w := newBillingWorld(t, "handling")
	base := w.base + "/handling"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	today := time.Now().In(ist).Format("2006-01-02")
	yesterday := time.Now().In(ist).AddDate(0, 0, -1).Format("2006-01-02")
	ctx := context.Background()
	threeDaysAgo := time.Now().In(ist).AddDate(0, 0, -3).Format("2006-01-02")
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	refuse := func(want int, text, method, path string, body any) {
		t.Helper()
		if st, b := w.call(method, path, body); st != want || !strings.Contains(string(b), text) {
			t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, text, st, b)
		}
	}
	item := func(code, name, sac string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "service", "hsn": sac,
			"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"}), "id")
	}
	svcItem := item("HSVC", "Handling service", "996719")
	svc := func(code, name, kind string) string {
		return w.field(w.must(201, "POST", base+"/services", map[string]any{"code": code, "name": name, "kind": kind, "itemId": svcItem}), "id")
	}
	direct, transport := svc("D", "Direct unloading", "direct"), svc("T", "Transport", "transport")
	site := func(code, kind string) string {
		return w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": code, "name": "Synthetic " + code, "kind": kind}), "id")
	}
	rp, wh := site("RP", "rake_point"), site("WH", "warehouse")
	supplier := func(code string) string {
		return w.field(w.must(201, "POST", w.base+"/purchase/suppliers", map[string]any{"code": code, "name": "Synthetic " + code, "stateCode": "27"}), "id")
	}
	supGang, supRly := supplier("SGANG"), supplier("SRLY")
	gt := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "UNL", "name": "Unloading gang"}), "id")
	gang := w.field(w.must(201, "POST", base+"/gangs", map[string]any{"branchId": br, "code": "G1", "name": "Gang G1", "gangTypeId": gt, "supplierId": supGang}), "id")
	w.must(201, "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": gt, "operation": "direct", "basis": "MT", "rate": "40", "validFrom": yesterday})
	v1 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH01CF0001", "kind": "own", "capacity": "30"}), "id")
	toWH := w.field(w.must(201, "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toSiteId": wh, "km": "10"}), "id")
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"labourItemId": item("XLAB", "Labour", "998519"), "hireItemId": item("XHIRE", "Hire", "996791"),
		"demurrageItemId": item("XDEM", "Demurrage", "996719"), "wharfageItemId": item("XWHF", "Wharfage", "996719"), "railwaySupplierId": supRly})
	contract := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "CF1", "name": "Synthetic custody contract",
		"validFrom": threeDaysAgo, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": transport, "basis": "MT", "clientRate": "50"}}}), "id")

	// The rake: one wagon of 60 MT rice in 1,200 bags, unloaded Direct.
	// One contract in force for a vendor on any day: an overlapping one is refused.
	refuse(422, "is in force for this vendor", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "CF2", "name": "Overlap",
		"validFrom": today, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "110"}}})
	placed := time.Now().Add(-36 * time.Hour).UTC().Format(time.RFC3339) // one or two days back in India time, after the contract starts three days back
	job := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": contract, "siteId": rp, "rrNo": "RR-SYN-CF1", "placedAt": placed,
		"wagons": []map[string]any{{"wagonNo": "W1", "goods": "Rice", "rrQty": "60", "rrBags": 1200}}}), "id")
	jp := base + "/jobs/" + job
	var rake struct{ Wagons []struct{ ID string } }
	decode(w.must(200, "GET", jp, nil), &rake)
	w.must(201, "POST", jp+"/unloads", map[string]any{"wagonId": rake.Wagons[0].ID, "gangId": gang, "operation": "direct", "workDate": today, "quantity": "60", "bags": 1200})

	// E-way bill: a blank goods value no longer passes; above the limit the number is needed.
	truck := func(extra map[string]any) (int, []byte) {
		body := map[string]any{"loadDate": today, "vehicleId": v1, "goods": "Rice", "source": "wagon", "quantity": "30", "bags": 600, "toKind": "godown", "godownId": wh, "distanceId": toWH}
		for k, v := range extra {
			body[k] = v
		}
		return w.call("POST", jp+"/loads", body)
	}
	if st, b := truck(nil); st != 422 || !strings.Contains(string(b), "or the reason none is needed") {
		t.Fatalf("blank goods value: %d %s", st, b)
	}
	if st, b := truck(map[string]any{"goodsValue": "600000"}); st != 422 || !strings.Contains(string(b), "travel with an e-way bill") {
		t.Fatalf("no e-way bill above the limit: %d %s", st, b)
	}
	if st, b := truck(map[string]any{"ewayExempt": "other"}); st != 422 || !strings.Contains(string(b), "Write the reason") {
		t.Fatalf("other exemption without a reason: %d %s", st, b)
	}
	w.must(201, "POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "Rice", "source": "wagon", "quantity": "30", "bags": 600, "toKind": "godown",
		"godownId": wh, "distanceId": toWH, "goodsValue": "600000", "ewayBillNo": "111111111111"})
	if st, b := truck(map[string]any{"goodsValue": "600000", "ewayBillNo": "111111111111"}); st != 422 || !strings.Contains(string(b), "already on another truck") {
		t.Fatalf("e-way bill reused: %d %s", st, b)
	}
	w.must(201, "POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "Rice", "source": "wagon", "quantity": "30", "bags": 600, "toKind": "godown",
		"godownId": wh, "distanceId": toWH, "goodsValue": "600000", "ewayBillNo": "222222222222"})

	// The warehouse's signed receipt hands the goods over: who signed, and the bags, are required.
	var loads struct{ Loads []struct{ ID string } }
	decode(w.must(200, "GET", jp, nil), &loads)
	la, lb := loads.Loads[0].ID, loads.Loads[1].ID
	refuse(422, "who signed the receipt", "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "29.5", "receivedBags": 590})
	refuse(422, "give the bags received", "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "29.5", "receivedBy": "Synthetic keeper"})
	refuse(422, "No more than the 30.000 MT", "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "31", "receivedBags": 600, "receivedBy": "Synthetic keeper"})
	w.must(204, "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "29.5", "receivedBags": 590, "receivedBy": "Synthetic keeper"})
	// A truck the warehouse signed for is not removed; one still on the way is, with the e-way bill note.
	refuse(409, "warehouse signed for this truck", "DELETE", jp+"/loads/"+la, nil)
	if b := w.must(200, "DELETE", jp+"/loads/"+lb, nil); !strings.Contains(string(b), "e-way bill portal") {
		t.Fatalf("e-way bill note on removing a truck: %s", b)
	}
	// Two trucks saved at the same moment with one e-way bill: only one gets it.
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], _ = truck(map[string]any{"quantity": "15", "bags": 300, "goodsValue": "300000", "ewayBillNo": "444444444444"})
		}(i)
	}
	wg.Wait()
	if !((codes[0] == 201 && codes[1] == 422) || (codes[0] == 422 && codes[1] == 201)) {
		t.Fatalf("one e-way bill on two trucks at once: %v", codes)
	}
	w.must(201, "POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "Rice", "source": "wagon", "quantity": "15", "bags": 300, "toKind": "godown",
		"godownId": wh, "distanceId": toWH, "goodsValue": "300000", "ewayBillNo": "555555555555"})
	decode(w.must(200, "GET", jp, nil), &loads)
	for _, l := range loads.Loads[1:] {
		w.must(204, "PUT", jp+"/loads/"+l.ID+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "15", "receivedBags": 300, "receivedBy": "Synthetic keeper"})
	}
	// H&T keeps no warehouse records: no custody, delivery or storage route.
	for _, path := range []string{"/custody?branch=" + br, "/godown-issues?branch=" + br, "/storage-due?branch=" + br} {
		if st, _ := w.call("GET", base+path, nil); st != 404 && st != 405 {
			t.Fatalf("H&T %s: %d", path, st)
		}
	}

	// The rake closes and is billed; the gang's wage bill is posted to the sardar's ledger.
	// The wagons leave with the release: it cannot be dated before the last wagon work.
	refuse(422, "after this release", "POST", jp+"/release", map[string]any{"releasedAt": time.Now().Add(-35 * time.Hour).UTC().Format(time.RFC3339)})
	w.must(204, "POST", jp+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	w.must(200, "POST", jp+"/close", nil)
	// A closed rake waits for its tax invoice, due within 30 days of the service (Rule 47).
	var listed struct {
		Jobs []struct{ RRNo, BillBy string }
	}
	decode(w.must(200, "GET", base+"/jobs?branch="+br+"&status=closed", nil), &listed)
	if len(listed.Jobs) != 1 {
		t.Fatalf("closed rakes: %+v", listed)
	}
	if listed.Jobs[0].BillBy != time.Now().In(ist).AddDate(0, 0, 30).Format("2006-01-02") {
		t.Fatalf("bill by: %+v", listed.Jobs)
	}
	w.must(200, "POST", jp+"/bill", nil)
	payable := func() string {
		t.Helper()
		var v string
		if err := w.pool.QueryRow(ctx, `SELECT COALESCE(sum(l.credit - l.debit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
			WHERE e.status <> 'draft' AND l.party_type = 'supplier' AND l.party_id = $1`, supGang).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	profit := func() (string, string) {
		t.Helper()
		var p struct {
			Rows []struct{ RRNo, Labour, Profit string }
		}
		decode(w.must(200, "GET", base+"/reports/profit?branch="+br+"&from="+threeDaysAgo+"&to="+today, nil), &p)
		for _, r := range p.Rows {
			if r.RRNo == "RR-SYN-CF1" {
				return r.Labour, r.Profit
			}
		}
		t.Fatalf("profit: %+v", p)
		return "", ""
	}
	var eb struct {
		Bills []struct{ ID, Kind, PurchaseBillID, Amount string }
	}
	decode(w.must(200, "GET", base+"/expense-bills?branch="+br, nil), &eb)
	if len(eb.Bills) != 1 || eb.Bills[0].Kind != "labour" || eb.Bills[0].Amount != "2400.00" || payable() != "2400.00" {
		t.Fatalf("gang bill: %+v, payable %s", eb, payable())
	}
	if l, _ := profit(); l != "2400.00" {
		t.Fatalf("profit before cancel: labour %s", l)
	}
	// Cancelled from Common Purchase: refused, naming the H&T screen, with no stock message.
	if st, b := w.call("POST", w.base+"/purchase/bills/"+eb.Bills[0].PurchaseBillID+"/cancel", map[string]any{"reason": "Synthetic wrong gang"}); st != 409 ||
		!strings.Contains(string(b), "Gang and truck bills") || strings.Contains(strings.ToLower(string(b)), "stock") {
		t.Fatalf("cancel from Purchase: %d %s", st, b)
	}
	// Cancelled from H&T: the source charge, the bill, the payable (original plus its reversal on the
	// cancel date) and the rake's profit all follow.
	w.must(204, "POST", base+"/labour/bills/"+eb.Bills[0].ID+"/cancel", map[string]any{"reason": "Synthetic wrong gang"})
	var status string
	var srcCancelled bool
	if err := w.pool.QueryRow(ctx, `SELECT p.status, b.cancelled_at IS NOT NULL FROM purchase_bills p JOIN handling_labour_bills b ON b.purchase_bill_id = p.id WHERE b.id = $1`,
		eb.Bills[0].ID).Scan(&status, &srcCancelled); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || !srcCancelled || payable() != "0.00" {
		t.Fatalf("after cancel: bill %s, source cancelled %v, payable %s", status, srcCancelled, payable())
	}
	if l, _ := profit(); l != "0.00" && l != "0" {
		t.Fatalf("profit after cancel: labour %s", l)
	}
	// A contract is given its last day (not before its rake), then a renewal may follow.
	refuse(422, "dated", "PUT", base+"/contracts/"+contract+"/end", map[string]any{"validTo": threeDaysAgo})
	w.must(204, "PUT", base+"/contracts/"+contract+"/end", map[string]any{"validTo": today})
	w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "CF2", "name": "Synthetic renewal",
		"validFrom": time.Now().In(ist).AddDate(0, 0, 1).Format("2006-01-02"), "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "110"}}})
}
