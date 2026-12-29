package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHandlingCustodyFlow walks one synthetic rake end to end: trucks to the warehouse in transit,
// the signed receipts, deliveries checked in MT and bags, the e-way bill rules, a storage bill and a
// delivery saved at the same moment, the vendor's bill, and an expense bill cancelled from Purchase
// (refused, pointing to H&T) and from H&T (charge, payable, ledger and rake profit all follow).
func TestHandlingCustodyFlow(t *testing.T) {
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
	direct, transport, storage := svc("D", "Direct unloading", "direct"), svc("T", "Transport", "transport"), svc("S", "Storage", "storage")
	site := func(code, kind string) string {
		return w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": code, "name": "Synthetic " + code, "kind": kind}), "id")
	}
	rp, wh, gd := site("RP", "rake_point"), site("WH", "warehouse"), site("GD", "godown")
	small := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "SM", "name": "Synthetic SM", "kind": "godown", "capacityMt": "10"}), "id")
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
		"validFrom": threeDaysAgo, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": transport, "basis": "MT", "clientRate": "50"},
			{"serviceId": storage, "basis": "MTDAY", "clientRate": "2"}}}), "id")

	// The rake: one wagon of 60 MT rice in 1,200 bags, unloaded Direct.
	// One contract in force for a vendor on any day: an overlapping one is refused.
	refuse(422, "is in force for this vendor", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "CF2", "name": "Overlap",
		"validFrom": today, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "110"}}})
	placed := time.Now().Add(-50 * time.Hour).UTC().Format(time.RFC3339)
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

	// Case 1, goods in transit: nothing is held, billed for storage or delivered before the signed receipt.
	type godownRow struct {
		Godown, Goods, Balance, InTransit string
		Bags                              *int64
	}
	held := func(code string) godownRow {
		t.Helper()
		var c struct{ Godowns []godownRow }
		decode(w.must(200, "GET", base+"/custody?branch="+br, nil), &c)
		for _, g := range c.Godowns {
			if strings.HasPrefix(g.Godown, code+" ") && g.Goods == "Rice" {
				return g
			}
		}
		return godownRow{Balance: "0", InTransit: "0"}
	}
	if g := held("WH"); g.Balance != "0" || g.InTransit != "60" {
		t.Fatalf("in transit: %+v", g)
	}
	// The custody statement shows the same 60 MT in transit, outside the closing.
	var stmt struct {
		Rows []struct{ Closing, InTransit string }
	}
	decode(w.must(200, "GET", base+"/reports/custody?branch="+br+"&from="+today+"&to="+today, nil), &stmt)
	if len(stmt.Rows) != 1 || stmt.Rows[0].Closing != "0" || stmt.Rows[0].InTransit != "60" {
		t.Fatalf("custody statement in transit: %+v", stmt)
	}
	// A storage period crossing the start of the rate in force is billed in parts.
	refuse(422, "separately", "GET", base+"/storage?branch="+br+"&customer="+w.cust+"&from="+time.Now().In(ist).AddDate(0, 0, -4).Format("2006-01-02")+"&to="+today, nil)
	refuse(422, "held nothing in custody", "POST", base+"/storage-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": today, "to": today})
	deliver := func(qty string, bags any, eway string) (int, []byte) {
		body := map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "Rice", "issueDate": today, "quantity": qty, "truckNo": "BR01CF1",
			"party": "Synthetic mill", "goodsValue": "200000", "ewayBillNo": eway, "vendorOrder": "DO-SYN-CF"}
		if bags != nil {
			body["bags"] = bags
		}
		return w.call("POST", base+"/godown-issues", body)
	}
	if st, b := deliver("10", 200, "333333333333"); st != 422 || !strings.Contains(string(b), "still on its way there") {
		t.Fatalf("delivery before receipt: %d %s", st, b)
	}
	refuse(422, "still on its way there", "POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "Rice", "kind": "transfer",
		"moveDate": today, "fromGodownId": wh, "toGodownId": gd, "quantity": "5", "bags": 100, "truckNo": "JH01CF0001", "reason": "Synthetic shift", "ewayExempt": "annexure"})

	// The signed receipt: who signed, and the bags, are required; then what arrived is held.
	var loads struct{ Loads []struct{ ID string } }
	decode(w.must(200, "GET", jp, nil), &loads)
	la, lb := loads.Loads[0].ID, loads.Loads[1].ID
	refuse(422, "who signed the receipt", "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "29.5", "receivedBags": 590})
	refuse(422, "give the bags received", "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "29.5", "receivedBy": "Synthetic keeper"})
	w.must(204, "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "29.5", "receivedBags": 590, "receivedBy": "Synthetic keeper"})
	if g := held("WH"); g.Balance != "29.5" || g.InTransit != "30" || g.Bags == nil || *g.Bags != 590 {
		t.Fatalf("after one receipt: %+v", g)
	}

	// Case 2, MT and bags: both are checked, also on backdated changes and receipt corrections.
	// Goods go out only on the vendor's delivery order.
	refuse(422, "delivery order", "POST", base+"/godown-issues", map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "Rice", "issueDate": today,
		"quantity": "1", "bags": 20, "truckNo": "BR01CF3", "party": "Synthetic mill", "ewayExempt": "annexure"})
	if st, b := deliver("10", nil, "333333333333"); st != 422 || !strings.Contains(string(b), "held by the bag") {
		t.Fatalf("delivery without bags: %d %s", st, b)
	}
	if st, b := deliver("10", 600, "333333333333"); st != 422 || !strings.Contains(string(b), "only 590 bags") {
		t.Fatalf("delivery over the bags held: %d %s", st, b)
	}
	if st, b := deliver("10", 200, "333333333333"); st != 201 {
		t.Fatalf("delivery: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/godown-issues", map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "Rice", "issueDate": yesterday,
		"quantity": "1", "bags": 20, "truckNo": "BR01CF2", "party": "Synthetic mill", "ewayExempt": "annexure", "vendorOrder": "DO-SYN-CF"}); st != 422 || !strings.Contains(string(b), "only 0.000 MT") {
		t.Fatalf("backdated delivery before the receipt: %d %s", st, b)
	}
	refuse(422, "has gone out of that godown", "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "9", "receivedBags": 180, "receivedBy": "Synthetic keeper"})
	refuse(422, "has gone out of that godown", "PUT", jp+"/loads/"+la+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "20", "receivedBags": 150, "receivedBy": "Synthetic keeper"})
	w.must(204, "PUT", jp+"/loads/"+lb+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "30", "receivedBags": 600, "receivedBy": "Synthetic keeper"})
	if g := held("WH"); g.Balance != "49.5" || g.InTransit != "0" || *g.Bags != 990 {
		t.Fatalf("after both receipts and a delivery: %+v", g)
	}

	// A godown's room: no more is sent there than it can hold.
	refuse(422, "only 10.000 MT more can go", "POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "Rice", "kind": "transfer",
		"moveDate": today, "fromGodownId": wh, "toGodownId": small, "quantity": "11", "bags": 220, "truckNo": "JH01CF0001", "reason": "Synthetic shift", "ewayExempt": "annexure"})
	// A cancelled delivery reminds that its e-way bill is cancelled on the portal within 24 hours.
	var cx struct{ ID string }
	if st, b := deliver("1", 20, "666666666666"); st != 201 {
		t.Fatalf("delivery to cancel: %d %s", st, b)
	} else {
		decode(b, &cx)
	}
	if b := w.must(200, "POST", base+"/godown-issues/"+cx.ID+"/cancel", map[string]any{"reason": "Synthetic wrong party"}); !strings.Contains(string(b), "e-way bill portal") {
		t.Fatalf("e-way bill note: %s", b)
	}

	// Two dispatches saved at the same moment with one e-way bill: only one gets it.
	var wg sync.WaitGroup
	codes := make([]int, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		codes[0], _ = deliver("5", 100, "444444444444")
	}()
	go func() {
		defer wg.Done()
		codes[1], _ = w.call("POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "Rice", "kind": "transfer", "moveDate": today,
			"fromGodownId": wh, "toGodownId": gd, "quantity": "5", "bags": 100, "truckNo": "JH01CF0001", "reason": "Synthetic shift", "goodsValue": "100000", "ewayBillNo": "444444444444"})
	}()
	wg.Wait()
	if (codes[0] == 201) == (codes[1] == 201) || (codes[0] != 201 && codes[0] != 422) || (codes[1] != 201 && codes[1] != 422) {
		t.Fatalf("one e-way bill on two dispatches at once: %v", codes)
	}

	// Storage not yet billed is listed, so a month is not forgotten.
	var due struct {
		Due []struct{ MTDays, From, To string }
	}
	decode(w.must(200, "GET", base+"/storage-due?branch="+br, nil), &due)
	if len(due.Due) != 1 || due.Due[0].From != today || due.Due[0].MTDays == "0.000" {
		t.Fatalf("storage due: %+v", due)
	}
	// A storage bill and a delivery saved at the same moment: the bill's tonne-days match what is held.
	var bill struct{ MTDays, Amount string }
	var billBody, issueBody []byte
	var billCode, issueCode int
	wg.Add(2)
	go func() {
		defer wg.Done()
		billCode, billBody = w.call("POST", base+"/storage-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": today, "to": today})
	}()
	go func() {
		defer wg.Done()
		issueCode, issueBody = deliver("4", 80, "555555555555")
	}()
	wg.Wait()
	if billCode != 201 || (issueCode != 201 && !(issueCode == 409 && strings.Contains(string(issueBody), "billed up to"))) {
		t.Fatalf("storage and delivery at once: bill %d %s, delivery %d %s", billCode, billBody, issueCode, issueBody)
	}
	decode(billBody, &bill)
	var heldMT string
	if err := w.pool.QueryRow(ctx, `SELECT trim_scale(sum(x))::text FROM (
		SELECT sum(received_qty) AS x FROM handling_loads WHERE job_id = $1 AND received_on IS NOT NULL
		UNION ALL SELECT -sum(quantity) FROM handling_godown_issues WHERE customer_id = $2 AND cancelled_at IS NULL
		UNION ALL SELECT -sum(quantity) FROM handling_custody_moves WHERE customer_id = $2 AND cancelled_at IS NULL AND kind = 'transfer') t`, job, w.cust).Scan(&heldMT); err != nil {
		t.Fatal(err)
	}
	if bill.MTDays != heldMT+".000" && bill.MTDays != heldMT+"00" && bill.MTDays != heldMT {
		t.Fatalf("storage bill %s tonne-days, custody holds %s MT", bill.MTDays, heldMT)
	}
	// After the bill, today's custody is fixed: a delivery cancelled now is refused.
	var issues struct {
		Issues []struct {
			ID           string
			CancelReason *string
		}
	}
	decode(w.must(200, "GET", base+"/godown-issues?branch="+br, nil), &issues)
	live := issues.Issues[:0]
	for _, i := range issues.Issues {
		if i.CancelReason == nil {
			live = append(live, i)
		}
	}
	issues.Issues = live
	refuse(409, "billed up to", "POST", base+"/godown-issues/"+issues.Issues[0].ID+"/cancel", map[string]any{"reason": "Synthetic late cancel"})
	decode(w.must(200, "GET", base+"/storage-due?branch="+br, nil), &due)
	if len(due.Due) != 0 {
		t.Fatalf("storage due after the bill: %+v", due)
	}
	// The party's signed challan back closes our custody of that delivery: it can no longer be cancelled.
	refuse(422, "who signed", "PUT", base+"/godown-issues/"+issues.Issues[0].ID+"/pod", map[string]any{"podOn": today})
	w.must(204, "PUT", base+"/godown-issues/"+issues.Issues[0].ID+"/pod", map[string]any{"podOn": today, "podBy": "Synthetic mill clerk"})
	refuse(409, "signed for these goods", "POST", base+"/godown-issues/"+issues.Issues[0].ID+"/cancel", map[string]any{"reason": "Synthetic late cancel"})

	// The rake closes and is billed; the gang's wage bill is posted to the sardar's ledger.
	// The wagons leave with the release: it cannot be dated before the last wagon work.
	refuse(422, "after this release", "POST", jp+"/release", map[string]any{"releasedAt": time.Now().Add(-49 * time.Hour).UTC().Format(time.RFC3339)})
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
