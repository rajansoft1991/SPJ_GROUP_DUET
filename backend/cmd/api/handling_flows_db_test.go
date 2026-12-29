package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHandlingFlows walks the remaining H&T flows on synthetic data, from the rake to billing,
// settlement and Rake Profit: own-truck trip costs, a transit and a custody shortage claim (the
// vendor's claim and the transporter's recovery apart, approved, posted, cancelled), warehouse
// loading and warehouse-to-party transport billed on their own invoices (no delivery billed twice,
// even by two bills at once), demurrage as a railway cost, and two rakes' gang bills paid in one
// Common payment.
func TestHandlingFlows(t *testing.T) {
	w := newBillingWorld(t, "handling")
	base := w.base + "/handling"
	br := w.br.String()
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	today := time.Now().In(ist).Format("2006-01-02")
	yesterday := time.Now().In(ist).AddDate(0, 0, -1).Format("2006-01-02")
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
	whLoad, whCarry := svc("WL", "Warehouse loading", "wh_loading"), svc("WT", "Warehouse to party transport", "wh_transport")
	site := func(code, kind string) string {
		return w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": code, "name": "Synthetic " + code, "kind": kind}), "id")
	}
	rp, wh := site("RP", "rake_point"), site("WH", "warehouse")
	supplier := func(code string) string {
		return w.field(w.must(201, "POST", w.base+"/purchase/suppliers", map[string]any{"code": code, "name": "Synthetic " + code, "stateCode": "27"}), "id")
	}
	supGang, supRly, supTr, supFuel := supplier("SGANG"), supplier("SRLY"), supplier("STR"), supplier("SFUEL")
	gt := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "UNL", "name": "Unloading gang"}), "id")
	gang := w.field(w.must(201, "POST", base+"/gangs", map[string]any{"branchId": br, "code": "G1", "name": "Gang G1", "gangTypeId": gt, "supplierId": supGang}), "id")
	w.must(201, "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": gt, "operation": "direct", "basis": "MT", "rate": "40", "validFrom": threeDaysAgo})
	own := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH01FL0001", "kind": "own", "capacity": "30"}), "id")
	tr := w.field(w.must(201, "POST", base+"/transporters", map[string]any{"branchId": br, "code": "LT1", "name": "Synthetic transporter", "supplierId": supTr}), "id")
	hired := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "BR26FL7777", "kind": "transporter", "transporterId": tr}), "id")
	toWH := w.field(w.must(201, "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toSiteId": wh, "km": "10"}), "id")
	w.must(201, "POST", base+"/truck-rates", map[string]any{"branchId": br, "distanceId": toWH, "basis": "MT", "rate": "50", "validFrom": threeDaysAgo})
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"labourItemId": item("XLAB", "Labour", "998519"), "hireItemId": item("XHIRE", "Hire", "996791"),
		"demurrageItemId": item("XDEM", "Demurrage", "996719"), "wharfageItemId": item("XWHF", "Wharfage", "996719"), "railwaySupplierId": supRly})
	// Warehouse rates: loading Rs 2 a bag, transport to the party Rs 3 a tonne-km. A wrong basis is refused.
	refuse(422, "Warehouse loading is billed a tonne (MT) or a bag", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "BAD",
		"name": "Wrong basis", "validFrom": threeDaysAgo, "rates": []map[string]any{{"serviceId": whLoad, "basis": "TRIP", "clientRate": "1"}}})
	contract := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "FL1", "name": "Synthetic flows contract",
		"validFrom": threeDaysAgo, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": transport, "basis": "MT", "clientRate": "50"},
			{"serviceId": whLoad, "basis": "BAG", "clientRate": "2"}, {"serviceId": whCarry, "basis": "MTKM", "clientRate": "3"}}}), "id")

	// Rake 1: 60 MT rice in 1,200 bags, unloaded Direct; our own truck and a transporter's truck carry 30 MT each to the warehouse.
	placed := time.Now().Add(-50 * time.Hour).UTC().Format(time.RFC3339)
	rake := func(rr string, mt string, bags int) (string, string) {
		job := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": contract, "siteId": rp, "rrNo": rr, "placedAt": placed,
			"wagons": []map[string]any{{"wagonNo": "W1", "goods": "Rice", "rrQty": mt, "rrBags": bags}}}), "id")
		var v struct{ Wagons []struct{ ID string } }
		decode(w.must(200, "GET", base+"/jobs/"+job, nil), &v)
		w.must(201, "POST", base+"/jobs/"+job+"/unloads", map[string]any{"wagonId": v.Wagons[0].ID, "gangId": gang, "operation": "direct", "workDate": today, "quantity": mt, "bags": bags})
		return job, base + "/jobs/" + job
	}
	job, jp := rake("RR-SYN-FL1", "60", 1200)
	load := func(vehicle, truck string) string {
		return w.field(w.must(201, "POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": vehicle, "truckNo": truck, "goods": "Rice", "source": "wagon",
			"quantity": "30", "bags": 600, "toKind": "godown", "godownId": wh, "distanceId": toWH, "ewayExempt": "annexure"}), "id")
	}
	ownLoad, hiredLoad := load(own, "JH01FL0001"), load(hired, "BR26FL7777")
	w.must(204, "PUT", jp+"/loads/"+ownLoad+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "30", "receivedBags": 600, "receivedBy": "Synthetic keeper"})
	// The transporter's truck arrives 0.5 MT (10 bags) short.
	w.must(204, "PUT", jp+"/loads/"+hiredLoad+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "29.5", "receivedBags": 590, "receivedBy": "Synthetic keeper",
		"note": "Synthetic: 10 bags torn"})

	// Own-truck trip costs: diesel and toll on our truck's trip; a hired truck's cost is its hire, so refused.
	diesel, toll := item("XDSL", "Diesel", "996601"), item("XTOLL", "Toll", "996602")
	tripCost := func(loadID, kind, it, qty, rate string) (int, []byte) {
		return w.call("POST", jp+"/other-expenses", map[string]any{"supplierId": supFuel, "itemId": it, "expenseDate": today, "description": "Synthetic " + kind,
			"quantity": qty, "rate": rate, "loadId": loadID, "costKind": kind})
	}
	if st, b := tripCost(hiredLoad, "diesel", diesel, "40", "90"); st != 422 || !strings.Contains(string(b), "not one of our own trucks") {
		t.Fatalf("trip cost on a hired truck: %d %s", st, b)
	}
	if st, b := tripCost(ownLoad, "lunch", diesel, "1", "1"); st != 422 || !strings.Contains(string(b), "diesel, driver, toll, repair or other") {
		t.Fatalf("trip cost of an unknown kind: %d %s", st, b)
	}
	st, b := tripCost(ownLoad, "diesel", diesel, "40", "90")
	if st != 201 {
		t.Fatalf("diesel: %d %s", st, b)
	}
	st, b = tripCost(ownLoad, "toll", toll, "1", "300")
	if st != 201 {
		t.Fatalf("toll: %d %s", st, b)
	}
	tollID := w.field(b, "id")
	// A load with a trip cost on it is not deleted.
	refuse(409, "trip cost", "DELETE", jp+"/loads/"+ownLoad, nil)

	// Transit shortage claim on the transporter's truck: 0.5 MT at Rs 20,000 a tonne owed to the vendor,
	// Rs 6,000 recovered from the transporter. Evidence is required, and no more than the shortage.
	claim := func(body map[string]any) (int, []byte) {
		body["branchId"], body["claimDate"] = br, today
		return w.call("POST", base+"/claims", body)
	}
	if st, b := claim(map[string]any{"kind": "transit", "loadId": hiredLoad, "quantity": "0.5", "valueRate": "20000", "recoveryAmount": "6000"}); st != 422 || !strings.Contains(string(b), "evidence") {
		t.Fatalf("claim without evidence: %d %s", st, b)
	}
	if st, b := claim(map[string]any{"kind": "transit", "loadId": hiredLoad, "quantity": "0.6", "valueRate": "20000", "evidence": "Signed challan CH-1"}); st != 422 || !strings.Contains(string(b), "0.500 MT short") {
		t.Fatalf("claim over the shortage: %d %s", st, b)
	}
	if st, b := claim(map[string]any{"kind": "transit", "loadId": ownLoad, "quantity": "0.5", "valueRate": "20000", "evidence": "Signed challan CH-1"}); st != 422 || !strings.Contains(string(b), "arrived in full") {
		t.Fatalf("claim on a full truck: %d %s", st, b)
	}
	if st, b := claim(map[string]any{"kind": "transit", "loadId": ownLoad, "quantity": "0.5", "valueRate": "20000", "evidence": "x"}); st != 422 {
		t.Fatalf("short evidence: %d %s", st, b)
	}
	st, b = claim(map[string]any{"kind": "transit", "loadId": hiredLoad, "quantity": "0.5", "valueRate": "20000", "recoveryAmount": "6000",
		"evidence": "Signed challan CH-2: 10 bags torn, weighbridge slip WB-9"})
	if st != 201 {
		t.Fatalf("transit claim: %d %s", st, b)
	}
	transit := w.field(b, "id")
	if st, b := claim(map[string]any{"kind": "transit", "loadId": hiredLoad, "quantity": "0.1", "valueRate": "20000", "evidence": "Signed challan CH-2"}); st != 422 || !strings.Contains(string(b), "already made on this truck") {
		t.Fatalf("second claim on the truck: %d %s", st, b)
	}
	// Nothing posts until approval.
	ledgerOf := func(code string) string {
		t.Helper()
		var v string
		if err := w.pool.QueryRow(ctx, `SELECT COALESCE(sum(l.debit - l.credit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
			WHERE e.status <> 'draft' AND a.company_id = $1 AND a.code = $2`, w.co, code).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if ledgerOf("2300") != "0" && ledgerOf("2300") != "0.00" {
		t.Fatalf("draft claim posted: %s", ledgerOf("2300"))
	}
	w.must(204, "POST", base+"/claims/"+transit+"/approve", nil)
	refuse(409, "approved already", "POST", base+"/claims/"+transit+"/approve", nil)
	if ledgerOf("2300") != "-10000.00" || ledgerOf("1500") != "6000.00" || ledgerOf("5020") != "4000.00" {
		t.Fatalf("transit claim posted: payable %s, recoverable %s, losses %s", ledgerOf("2300"), ledgerOf("1500"), ledgerOf("5020"))
	}
	// The claim's receipt and load now stand: correcting the receipt or deleting the load is refused.
	refuse(409, "Shortage claim", "PUT", jp+"/loads/"+hiredLoad+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "30", "receivedBags": 600, "receivedBy": "Synthetic keeper"})

	// Custody shortage found at the warehouse: 0.2 MT; the claim is ours to pay, no transporter recovery.
	move := w.field(w.must(201, "POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "Rice", "kind": "shortage", "moveDate": today,
		"fromGodownId": wh, "quantity": "0.2", "bags": 4, "reason": "Synthetic stock check"}), "id")
	if st, b := claim(map[string]any{"kind": "custody", "moveId": move, "quantity": "0.2", "valueRate": "20000", "recoveryAmount": "100", "evidence": "Stock check sheet SC-1"}); st != 422 || !strings.Contains(string(b), "no transporter") {
		t.Fatalf("custody claim with recovery: %d %s", st, b)
	}
	st, b = claim(map[string]any{"kind": "custody", "moveId": move, "quantity": "0.2", "valueRate": "20000", "evidence": "Stock check sheet SC-1"})
	if st != 201 {
		t.Fatalf("custody claim: %d %s", st, b)
	}
	custody := w.field(b, "id")
	w.must(204, "POST", base+"/claims/"+custody+"/approve", nil)
	refuse(409, "Shortage claim", "POST", base+"/custody-moves/"+move+"/cancel", map[string]any{"reason": "Synthetic recount"})
	if ledgerOf("2300") != "-14000.00" {
		t.Fatalf("custody claim posted: %s", ledgerOf("2300"))
	}
	// Cancelled: reversed on the cancel date; a new claim may then be made on the same shortage.
	w.must(204, "POST", base+"/claims/"+custody+"/cancel", map[string]any{"reason": "Synthetic: stock found on recount"})
	refuse(409, "cancelled already", "POST", base+"/claims/"+custody+"/cancel", map[string]any{"reason": "Synthetic again"})
	if ledgerOf("2300") != "-10000.00" || ledgerOf("5020") != "4000.00" {
		t.Fatalf("custody claim reversed: payable %s, losses %s", ledgerOf("2300"), ledgerOf("5020"))
	}
	var rev int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source = 'handling.claim' AND source_id = $1 AND reversal_of IS NOT NULL`, custody).Scan(&rev); err != nil || rev != 1 {
		t.Fatalf("custody claim reversal entries: %d %v", rev, err)
	}
	// The transporter's recovery is tracked apart: recorded once.
	w.must(204, "PUT", base+"/claims/"+transit+"/recovered", map[string]any{"recoveredOn": today, "note": "Synthetic: set off against the transporter's hire"})
	refuse(409, "recorded already", "PUT", base+"/claims/"+transit+"/recovered", map[string]any{"recoveredOn": today, "note": "Synthetic again"})
	refuse(409, "cannot be cancelled", "POST", base+"/claims/"+transit+"/cancel", map[string]any{"reason": "Synthetic late"})
	var claims struct {
		Claims []struct{ ClaimNo, Kind, Status, VendorAmount, RecoveryAmount string }
	}
	decode(w.must(200, "GET", base+"/claims?branch="+br, nil), &claims)
	if len(claims.Claims) != 2 {
		t.Fatalf("claims: %+v", claims)
	}

	// Deliveries out of the warehouse: (a) 10 MT, 200 bags, loaded by us and carried 15 km; (b) 5 MT, 100 bags, loaded only;
	// (c) 4 MT, nothing done by us.
	deliver := func(qty string, bags any, loading, carry bool, km string) string {
		body := map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "Rice", "issueDate": today, "quantity": qty, "truckNo": "BR01FL1",
			"party": "Synthetic mill", "vendorOrder": "DO-SYN-FL", "ewayExempt": "annexure", "whLoading": loading, "whTransport": carry, "km": km}
		if bags != nil {
			body["bags"] = bags
		}
		return w.field(w.must(201, "POST", base+"/godown-issues", body), "id")
	}
	refuse(422, "km from the warehouse", "POST", base+"/godown-issues", map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "Rice", "issueDate": today,
		"quantity": "1", "truckNo": "BR01FL1", "party": "Synthetic mill", "vendorOrder": "DO-SYN-FL", "ewayExempt": "annexure", "whTransport": true})
	ia := deliver("10", 200, true, true, "15")
	deliver("5", 100, true, false, "")
	deliver("4", 80, false, false, "")
	type whBill struct {
		Kind, Amount, InvoiceNo, InvoiceID string
		Deliveries                         int
		Lines                              []struct{ Basis, Quantity, Rate, Amount string }
		Skipped                            []string
	}
	var pv struct{ Bills []whBill }
	decode(w.must(200, "GET", base+"/warehouse?branch="+br+"&customer="+w.cust+"&from="+today+"&to="+today, nil), &pv)
	if len(pv.Bills) != 2 || pv.Bills[0].Kind != "wh_loading" || pv.Bills[0].Amount != "600.00" || pv.Bills[0].Deliveries != 2 || len(pv.Bills[0].Skipped) != 0 ||
		pv.Bills[1].Amount != "450.00" || pv.Bills[1].Lines[0].Quantity != "150.000" {
		t.Fatalf("warehouse preview: %+v", pv)
	}
	var made struct{ Bills []whBill }
	decode(w.must(201, "POST", base+"/warehouse-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": today, "to": today}), &made)
	if len(made.Bills) != 2 || made.Bills[0].InvoiceNo == "" || made.Bills[1].InvoiceNo == "" || made.Bills[0].InvoiceID == made.Bills[1].InvoiceID {
		t.Fatalf("warehouse bills: %+v", made)
	}
	var sub0, sub1 string
	if err := w.pool.QueryRow(ctx, `SELECT (SELECT subtotal::text FROM sales_invoices WHERE id = $1), (SELECT subtotal::text FROM sales_invoices WHERE id = $2)`,
		made.Bills[0].InvoiceID, made.Bills[1].InvoiceID).Scan(&sub0, &sub1); err != nil || sub0 != "600.00" || sub1 != "450.00" {
		t.Fatalf("warehouse invoices: %s %s %v", sub0, sub1, err)
	}
	// Duplicate billing: the same period again finds nothing left; the billed delivery is not cancelled;
	// the warehouse invoice is not cancelled from Sales.
	refuse(409, "billed already", "POST", base+"/warehouse-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": today, "to": today})
	refuse(409, "warehouse bill", "POST", base+"/godown-issues/"+ia+"/cancel", map[string]any{"reason": "Synthetic late cancel"})
	if st, b := w.call("POST", w.base+"/sales/invoices/"+made.Bills[0].InvoiceID+"/cancel", map[string]any{"reason": "Synthetic"}); st != 409 || !strings.Contains(string(b), "warehouse loading") {
		t.Fatalf("warehouse invoice cancelled from Sales: %d %s", st, b)
	}
	// Two bills at the same moment for a new delivery: one bills it, the other finds it billed.
	deliver("3", 60, true, false, "")
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], _ = w.call("POST", base+"/warehouse-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": today, "to": today})
		}(i)
	}
	wg.Wait()
	if !((codes[0] == 201 && codes[1] == 409) || (codes[0] == 409 && codes[1] == 201)) {
		t.Fatalf("two warehouse bills at once: %v", codes)
	}
	var twice int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM handling_wh_bills WHERE customer_id = $1`, w.cust).Scan(&twice); err != nil || twice != 3 {
		t.Fatalf("warehouse bills after the race: %d %v", twice, err)
	}

	// Rake 1 is released, closed and billed; demurrage is paid to the railway.
	w.must(204, "POST", jp+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	w.must(200, "POST", jp+"/close", nil)
	w.must(200, "POST", jp+"/bill", nil)
	w.must(201, "POST", jp+"/railway-charges", map[string]any{"kind": "demurrage", "chargeDate": today, "units": "2", "period": "3.5", "rate": "150", "circular": "Synthetic circular", "receiptNo": "RLY-FL-1"})
	type profitRow struct{ RRNo, Billed, Labour, Hire, OwnTruck, Railway, Demurrage, Other, Claims, Profit string }
	profit := func(rr string) profitRow {
		t.Helper()
		var p struct{ Rows []profitRow }
		decode(w.must(200, "GET", base+"/reports/profit?branch="+br+"&from="+threeDaysAgo+"&to="+today, nil), &p)
		for _, r := range p.Rows {
			if r.RRNo == rr {
				return r
			}
		}
		t.Fatalf("profit: %+v", p)
		return profitRow{}
	}
	// Billed 60 MT x Rs 100 + 60 MT x Rs 50 = 9,000; gang 60 x 40 = 2,400; hire 29.5 MT x 50 = 1,475; own truck
	// diesel 3,600 + toll 300; demurrage 1,050; claims 10,000 to the vendor less 6,000 recovered = 4,000.
	p := profit("RR-SYN-FL1")
	if p.Billed != "9000.00" || p.Labour != "2400.00" || p.Hire != "1475.00" || p.OwnTruck != "3900.00" || p.Railway != "1050.00" || p.Demurrage != "1050.00" ||
		p.Other != "0" || p.Claims != "4000.00" || p.Profit != "-3825.00" {
		t.Fatalf("rake profit: %+v", p)
	}
	// The toll cancelled from H&T leaves Own trucks.
	w.must(204, "POST", base+"/other-expenses/"+tollID+"/cancel", map[string]any{"reason": "Synthetic toll entered twice"})
	if p := profit("RR-SYN-FL1"); p.OwnTruck != "3600.00" || p.Profit != "-3525.00" {
		t.Fatalf("rake profit after the toll cancel: %+v", p)
	}

	// Rake 2: 10 MT straight to a party, a second gang bill.
	_, jp2 := rake("RR-SYN-FL2", "10", 200)
	l2 := w.field(w.must(201, "POST", jp2+"/loads", map[string]any{"loadDate": today, "vehicleId": own, "truckNo": "JH01FL0001", "goods": "Rice", "source": "wagon",
		"quantity": "10", "bags": 200, "toKind": "party", "party": "Synthetic mill", "transport": false, "ewayExempt": "annexure"}), "id")
	_ = l2
	w.must(204, "POST", jp2+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	w.must(200, "POST", jp2+"/close", nil)

	// Weekly settlement: the gang's two rake bills (2,400 and 400) paid together in one Common payment.
	type settlement struct {
		SupplierID, Total, Paid, Due string
		Bills                        []struct {
			PurchaseBillID, Due string
			RakeNo              int
			Payments            []string
		}
	}
	var s settlement
	decode(w.must(200, "GET", base+"/gang-settlement?branch="+br+"&gang="+gang+"&from="+yesterday+"&to="+today, nil), &s)
	if len(s.Bills) != 2 || s.Due != "2800.00" || s.SupplierID != supGang {
		t.Fatalf("gang settlement before payment: %+v", s)
	}
	var cash string
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND code = '1100'`, w.co).Scan(&cash); err != nil {
		t.Fatal(err)
	}
	var allocs []map[string]any
	for _, x := range s.Bills {
		allocs = append(allocs, map[string]any{"docId": x.PurchaseBillID, "amount": x.Due})
	}
	pay := w.field(w.must(201, "POST", w.base+"/finance/payments", map[string]any{"kind": "payment", "branchId": br, "partyId": supGang, "accountId": cash, "date": today,
		"amount": "2800", "mode": "cash", "reference": "Synthetic week settlement", "narration": "Gang G1 weekly settlement", "allocations": allocs}), "id")
	var doc map[string]any
	decode(w.must(200, "GET", w.base+"/finance/payments/"+pay, nil), &doc)
	w.must(200, "POST", w.base+"/finance/payments/"+pay+"/approve", map[string]any{"version": doc["version"]})
	decode(w.must(200, "GET", base+"/gang-settlement?branch="+br+"&gang="+gang+"&from="+yesterday+"&to="+today, nil), &s)
	if s.Due != "0.00" || s.Paid != "2800.00" || len(s.Bills[0].Payments) != 1 || len(s.Bills[1].Payments) != 1 || s.Bills[0].Payments[0][:8] != s.Bills[1].Payments[0][:8] {
		t.Fatalf("gang settlement after payment: %+v", s)
	}
	// A paid gang bill is not cancelled.
	var eb struct {
		Bills []struct{ ID, Kind, PurchaseBillID string }
	}
	decode(w.must(200, "GET", base+"/expense-bills?branch="+br, nil), &eb)
	for _, x := range eb.Bills {
		if x.Kind == "labour" {
			if st, b := w.call("POST", base+"/labour/bills/"+x.ID+"/cancel", map[string]any{"reason": "Synthetic"}); st != 409 {
				t.Fatalf("paid gang bill cancelled: %d %s", st, b)
			}
		}
	}
	_ = job
}
