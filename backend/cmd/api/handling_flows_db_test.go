package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestHandlingFlows walks the remaining H&T flows on synthetic data, from the rake to billing,
// settlement and Rake Profit: own-truck trip costs, transit shortage claims (the vendor's claim and the
// transporter's recovery apart, approved, posted, cancelled), demurrage as a railway cost, and two
// rakes' gang bills paid in one Common payment. Warehouse work (custody, deliveries, storage) is the
// Warehouse (CNF) module's.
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
	// HT-15: a transporter always names its party ledger: none, or one that is not a supplier of this
	// company, is refused, so a claim's recovery always has its supplier.
	refuse(422, "party ledger", "POST", base+"/transporters", map[string]any{"branchId": br, "code": "LT0", "name": "Synthetic transporter without a ledger"})
	if st, b := w.call("POST", base+"/transporters", map[string]any{"branchId": br, "code": "LT9", "name": "Synthetic transporter, wrong ledger", "supplierId": uuid.NewString()}); st != 422 || !strings.Contains(string(b), "supplierId") {
		t.Fatalf("transporter with an unknown ledger: %d %s", st, b)
	}
	tr := w.field(w.must(201, "POST", base+"/transporters", map[string]any{"branchId": br, "code": "LT1", "name": "Synthetic transporter", "supplierId": supTr}), "id")
	hired := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "BR26FL7777", "kind": "transporter", "transporterId": tr}), "id")
	toWH := w.field(w.must(201, "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toSiteId": wh, "km": "10"}), "id")
	w.must(201, "POST", base+"/truck-rates", map[string]any{"branchId": br, "distanceId": toWH, "basis": "MT", "rate": "50", "validFrom": threeDaysAgo})
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"labourItemId": item("XLAB", "Labour", "998519"), "hireItemId": item("XHIRE", "Hire", "996791"),
		"demurrageItemId": item("XDEM", "Demurrage", "996719"), "wharfageItemId": item("XWHF", "Wharfage", "996719"), "railwaySupplierId": supRly})
	contract := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "FL1", "name": "Synthetic flows contract",
		"validFrom": threeDaysAgo, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": transport, "basis": "MT", "clientRate": "50"}}}), "id")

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
	if st, b := claim(map[string]any{"loadId": hiredLoad, "quantity": "0.5", "valueRate": "20000", "recoveryAmount": "6000"}); st != 422 || !strings.Contains(string(b), "evidence") {
		t.Fatalf("claim without evidence: %d %s", st, b)
	}
	if st, b := claim(map[string]any{"loadId": hiredLoad, "quantity": "0.6", "valueRate": "20000", "evidence": "Signed challan CH-1"}); st != 422 || !strings.Contains(string(b), "0.500 MT short") {
		t.Fatalf("claim over the shortage: %d %s", st, b)
	}
	if st, b := claim(map[string]any{"loadId": ownLoad, "quantity": "0.5", "valueRate": "20000", "evidence": "Signed challan CH-1"}); st != 422 || !strings.Contains(string(b), "arrived in full") {
		t.Fatalf("claim on a full truck: %d %s", st, b)
	}
	if st, b := claim(map[string]any{"loadId": ownLoad, "quantity": "0.5", "valueRate": "20000", "evidence": "x"}); st != 422 {
		t.Fatalf("short evidence: %d %s", st, b)
	}
	st, b = claim(map[string]any{"loadId": hiredLoad, "quantity": "0.5", "valueRate": "20000", "recoveryAmount": "6000",
		"evidence": "Signed challan CH-2: 10 bags torn, weighbridge slip WB-9"})
	if st != 201 {
		t.Fatalf("transit claim: %d %s", st, b)
	}
	transit := w.field(b, "id")
	if st, b := claim(map[string]any{"loadId": hiredLoad, "quantity": "0.1", "valueRate": "20000", "evidence": "Signed challan CH-2"}); st != 422 || !strings.Contains(string(b), "already made on this truck") {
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
	// The claim journal names its parties: the vendor (customer) on the payable, the transporter's
	// party ledger (supplier) on the recovery.
	var named int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN handling_claims c ON c.id = e.source_id
		LEFT JOIN handling_transporters t ON t.id = c.transporter_id
		WHERE e.source = 'handling.claim' AND e.source_id = $1 AND ((l.party_type = 'customer' AND l.party_id = c.customer_id AND l.credit > 0)
		   OR (l.party_type = 'supplier' AND l.party_id = t.supplier_id AND l.debit > 0))`, transit).Scan(&named); err != nil || named != 2 {
		t.Fatalf("claim journal parties: %d %v", named, err)
	}
	// HT-15: every line of the claim journal is on the claim's own branch.
	if n := w.count(`SELECT count(*) FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN handling_claims c ON c.id = e.source_id
		WHERE e.source = 'handling.claim' AND e.source_id = '` + transit + `' AND l.branch_id IS DISTINCT FROM c.branch_id`); n != 0 {
		t.Fatalf("claim journal lines off the claim's branch: %d", n)
	}
	// The claim's receipt and load now stand: correcting the receipt or deleting the load is refused.
	refuse(409, "Shortage claim", "PUT", jp+"/loads/"+hiredLoad+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "30", "receivedBags": 600, "receivedBy": "Synthetic keeper"})
	refuse(409, "shortage claim", "DELETE", jp+"/loads/"+hiredLoad, nil)
	// Cancelled: reversed on the cancel date (one reversal entry); a new claim may then be made on the same truck.
	w.must(204, "POST", base+"/claims/"+transit+"/cancel", map[string]any{"reason": "Synthetic: wrong value rate"})
	refuse(409, "cancelled already", "POST", base+"/claims/"+transit+"/cancel", map[string]any{"reason": "Synthetic again"})
	if l := ledgerOf("2300"); l != "0.00" && l != "0" {
		t.Fatalf("claim reversed: payable %s", l)
	}
	var rev int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source = 'handling.claim' AND source_id = $1 AND reversal_of IS NOT NULL`, transit).Scan(&rev); err != nil || rev != 1 {
		t.Fatalf("claim reversal entries: %d %v", rev, err)
	}
	st, b = claim(map[string]any{"loadId": hiredLoad, "quantity": "0.5", "valueRate": "20000", "recoveryAmount": "6000", "evidence": "Signed challan CH-2: 10 bags torn, weighbridge slip WB-9"})
	if st != 201 {
		t.Fatalf("claim again: %d %s", st, b)
	}
	transit = w.field(b, "id")
	w.must(204, "POST", base+"/claims/"+transit+"/approve", nil)
	if ledgerOf("2300") != "-10000.00" || ledgerOf("1500") != "6000.00" || ledgerOf("5020") != "4000.00" {
		t.Fatalf("claim made again: payable %s, recoverable %s, losses %s", ledgerOf("2300"), ledgerOf("1500"), ledgerOf("5020"))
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
	// HT-04: a close that fails while making the gang and hire bills leaves nothing behind: the rake
	// stays open, no rate snapshot, bill or journal is kept, and the next close makes one set.
	ctx2 := context.Background()
	failDocs := `SELECT (SELECT count(*) FROM purchase_bills WHERE company_id = '` + w.co.String() + `') + (SELECT count(*) FROM journal_entries WHERE company_id = '` + w.co.String() + `') + (SELECT count(*) FROM handling_job_rates WHERE company_id = '` + w.co.String() + `')`
	beforeFail := w.count(failDocs)
	if _, err := w.pool.Exec(ctx2, `CREATE FUNCTION ht_fail_bill() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic posting failure'; END $$;
		CREATE TRIGGER ht_fail_bill BEFORE INSERT ON purchase_bills FOR EACH ROW EXECUTE FUNCTION ht_fail_bill()`); err != nil {
		t.Fatal(err)
	}
	st, fb := w.call("POST", jp2+"/close", nil)
	if _, err := w.pool.Exec(ctx2, `DROP TRIGGER ht_fail_bill ON purchase_bills; DROP FUNCTION ht_fail_bill()`); err != nil {
		t.Fatal(err)
	}
	if st < 400 {
		t.Fatalf("close with a failing bill: %d %s", st, fb)
	}
	var stillOpen struct{ Status string }
	decode(w.must(200, "GET", jp2, nil), &stillOpen)
	if stillOpen.Status == "closed" || w.count(failDocs) != beforeFail {
		t.Fatalf("failed close left status %q, documents %d to %d", stillOpen.Status, beforeFail, w.count(failDocs))
	}
	w.must(200, "POST", jp2+"/close", nil)
	// HT-04: closing the rake again (a retry after a lost answer) is refused and bills nothing twice.
	docsBefore := w.count(`SELECT (SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `') + (SELECT count(*) FROM purchase_bills WHERE company_id = '` + w.co.String() + `') + (SELECT count(*) FROM journal_entries WHERE company_id = '` + w.co.String() + `')`)
	if st, b := w.call("POST", jp2+"/close", nil); st != 409 {
		t.Fatalf("second rake close: %d %s", st, b)
	}
	if after := w.count(`SELECT (SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `') + (SELECT count(*) FROM purchase_bills WHERE company_id = '` + w.co.String() + `') + (SELECT count(*) FROM journal_entries WHERE company_id = '` + w.co.String() + `')`); after != docsBefore {
		t.Fatalf("second rake close made documents: %d to %d", docsBefore, after)
	}

	// Weekly settlement (HT-01): the gang's two rake bills, 2,400 and 400. Another operator pays the
	// 400 bill first; then the week's payment for the rest is created, its answer is lost and its
	// approval times out, and the retry with the same key gets the same payment back. Until it is
	// approved it is a draft: shown as such, not counted as paid, not payable again. Approved once,
	// nothing is due and no second payment exists.
	type settlement struct {
		SupplierID, Total, Paid, Due string
		Bills                        []struct {
			PurchaseBillID, Due, Pending, Payable string
			RakeNo                                int
			Payments                              []string
			Allocations                           []struct{ PaymentID, Status, Amount string }
		}
		Drafts []struct {
			PaymentID, Amount, Mode, Reference, CreatedBy, AccountID, PartyID, Account string
			InstrumentNo, InstrumentDate                                               string
			Version                                                                    int
			Bills                                                                      []string
			Complete                                                                   bool
			Allocations                                                                []struct {
				DocID, BillNo, Amount string
				Listed                bool
			}
		}
	}
	var s settlement
	read := func() {
		t.Helper()
		s = settlement{}
		decode(w.must(200, "GET", base+"/gang-settlement?branch="+br+"&gang="+gang+"&from="+yesterday+"&to="+today, nil), &s)
	}
	read()
	if len(s.Bills) != 2 || s.Due != "2800.00" || s.SupplierID != supGang || len(s.Drafts) != 0 {
		t.Fatalf("gang settlement before payment: %+v", s)
	}
	var cash string
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND code = '1100'`, w.co).Scan(&cash); err != nil {
		t.Fatal(err)
	}
	big, small := s.Bills[0], s.Bills[1]
	if big.Due == "400.00" {
		big, small = small, big
	}
	approve := func(id string) {
		t.Helper()
		var doc map[string]any
		decode(w.must(200, "GET", w.base+"/finance/payments/"+id, nil), &doc)
		w.must(200, "POST", w.base+"/finance/payments/"+id+"/approve", map[string]any{"version": doc["version"]})
	}
	other := w.field(w.must(201, "POST", w.base+"/finance/payments", map[string]any{"kind": "payment", "branchId": br, "partyId": supGang, "accountId": cash, "date": today,
		"amount": small.Due, "mode": "cash", "reference": "Synthetic single bill", "narration": "Another operator", "allocations": []map[string]any{{"docId": small.PurchaseBillID, "amount": small.Due}}}), "id")
	approve(other)
	read()
	for _, x := range s.Bills {
		if x.PurchaseBillID == small.PurchaseBillID && (x.Due != "0.00" || x.Payable != "0.00") {
			t.Fatalf("bill paid by the other operator: %+v", x)
		}
	}
	// HT-09: the week is paid by cheque. Finance refuses a cheque with no number; the number goes trimmed.
	week := map[string]any{"kind": "payment", "branchId": br, "partyId": supGang, "accountId": cash, "date": today, "amount": big.Due, "mode": "cheque",
		"reference": "Synthetic week settlement", "narration": "Gang G1 weekly settlement", "allocations": []map[string]any{{"docId": big.PurchaseBillID, "amount": big.Due}}}
	if st, b := w.call("POST", w.base+"/finance/payments", week); st != 422 || !strings.Contains(string(b), "instrumentNo") {
		t.Fatalf("cheque with no number: %d %s", st, b)
	}
	week["instrumentNo"], week["instrumentDate"] = "  CHQ-SYN-0001 ", today
	key := uuid.NewString()
	var made, again struct{ ID string }
	decode(w.mustH(201, "POST", w.base+"/finance/payments", week, key), &made)
	// The answer was lost: the same intent is sent again with the same key.
	decode(w.mustH(200, "POST", w.base+"/finance/payments", week, key), &again)
	if again.ID != made.ID {
		t.Fatalf("retry made a second payment: %s and %s", made.ID, again.ID)
	}
	read()
	if len(s.Drafts) != 1 || s.Drafts[0].PaymentID != made.ID || s.Paid != small.Due {
		t.Fatalf("draft payment after a lost approval: %+v", s)
	}
	// HT-05: the draft is shown whole, as Finance holds it, so it is approved only as shown.
	if d := s.Drafts[0]; d.Version < 1 || d.Amount != big.Due || d.Mode != "cheque" || d.InstrumentNo != "CHQ-SYN-0001" || d.InstrumentDate != today || d.Reference != "Synthetic week settlement" || d.CreatedBy == "" || d.AccountID != cash ||
		d.PartyID != supGang || !d.Complete || len(d.Allocations) != 1 || d.Allocations[0].DocID != big.PurchaseBillID || d.Allocations[0].Amount != big.Due || !d.Allocations[0].Listed {
		t.Fatalf("draft payment details: %+v", d)
	}
	for _, x := range s.Bills {
		if x.PurchaseBillID != big.PurchaseBillID {
			continue
		}
		if x.Pending != big.Due || x.Payable != "0.00" || len(x.Allocations) != 1 || x.Allocations[0].Status != "draft" || !strings.HasPrefix(x.Payments[0], "Draft, not approved") {
			t.Fatalf("bill with a draft payment: %+v", x)
		}
	}
	// HT-08: who sees Finance's details of that waiting draft.
	checkSettlementScope(t, w, base+"/gang-settlement?branch="+br+"&gang="+gang+"&from="+yesterday+"&to="+today, uuid.MustParse(br), made.ID)
	approve(made.ID)
	read()
	if s.Due != "0.00" || s.Paid != "2800.00" || len(s.Drafts) != 0 {
		t.Fatalf("gang settlement after payment: %+v", s)
	}
	if n := w.count(`SELECT count(*) FROM payments WHERE party_id = '` + supGang + `' AND status = 'posted'`); n != 2 {
		t.Fatalf("payments to the gang: %d, want 2 (one each operator)", n)
	}
	for _, x := range s.Bills {
		if len(x.Allocations) != 1 || x.Allocations[0].Status != "posted" || x.Payable != "0.00" {
			t.Fatalf("bill after payment: %+v", x)
		}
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
	// HT-11: the maker's own draft carries its request key; HT-12: a bill owes its total less what
	// payments settled (TDS withheld is part of a payment's settlement) and less what debit notes
	// credited; a new payment may take that less what drafts hold. Synthetic figures on one bill:
	// gross 1000, settled 220 (200 paid, 20 TDS withheld), credited 100, a draft of 80: 680 owed, 600 available.
	w.run(`UPDATE purchase_bills SET total = 1000, amount_paid = 220, amount_credited = 100 WHERE id = $1`, big.PurchaseBillID)
	dkey := uuid.NewString()
	var d80 struct{ ID string }
	decode(w.mustH(201, "POST", w.base+"/finance/payments", map[string]any{"kind": "payment", "branchId": br, "partyId": supGang, "accountId": cash, "date": today,
		"amount": "80.00", "mode": "cash", "reference": "Synthetic part payment", "narration": "HT-12", "allocations": []map[string]any{{"docId": big.PurchaseBillID, "amount": "80.00"}}}, dkey), &d80)
	var raw struct {
		Bills []struct {
			PurchaseBillID                               string `json:"purchaseBillId"`
			Total, Paid, Credited, Due, Pending, Payable string
		}
		Drafts []struct {
			PaymentID  string
			RequestKey *string
		}
	}
	decode(w.must(200, "GET", base+"/gang-settlement?branch="+br+"&gang="+gang+"&from="+yesterday+"&to="+today, nil), &raw)
	found := false
	for _, x := range raw.Bills {
		if x.PurchaseBillID == big.PurchaseBillID {
			found = true
			if x.Total != "1000.00" || x.Paid != "220.00" || x.Credited != "100.00" || x.Due != "680.00" || x.Pending != "80.00" || x.Payable != "600.00" {
				t.Fatalf("HT-12 due semantics: %+v", x)
			}
		}
	}
	if !found || len(raw.Drafts) != 1 || raw.Drafts[0].PaymentID != d80.ID || raw.Drafts[0].RequestKey == nil || *raw.Drafts[0].RequestKey != dkey {
		t.Fatalf("HT-11 own draft identity: %+v", raw.Drafts)
	}
	// HT-13: on this build a purchase bill carries no withholding of its own (TDS on a labour bill is
	// withheld on the payment, inside Paid), so each bill answers withheld 0.00 and its due is
	// Finance's outstanding: total less settled less credited.
	var withheld struct {
		Bills []struct {
			PurchaseBillID string `json:"purchaseBillId"`
			Withheld, Due  string
		}
	}
	decode(w.must(200, "GET", base+"/gang-settlement?branch="+br+"&gang="+gang+"&from="+yesterday+"&to="+today, nil), &withheld)
	for _, x := range withheld.Bills {
		if x.Withheld != "0.00" {
			t.Fatalf("HT-13 withheld on a labour bill: %+v", x)
		}
	}
	// HT-14: two operators each make a draft for the 600 still free on that bill and approve at once:
	// Finance posts exactly one; the other is refused and stays a draft. One authorised payment.
	mk := func(ref string) (string, int) {
		var d struct {
			ID      string
			Version int
		}
		decode(w.mustH(201, "POST", w.base+"/finance/payments", map[string]any{"kind": "payment", "branchId": br, "partyId": supGang, "accountId": cash, "date": today,
			"amount": "600.00", "mode": "cash", "reference": ref, "narration": "HT-14", "allocations": []map[string]any{{"docId": big.PurchaseBillID, "amount": "600.00"}}}, uuid.NewString()), &d)
		if d.Version == 0 {
			var doc struct{ Version int }
			decode(w.must(200, "GET", w.base+"/finance/payments/"+d.ID, nil), &doc)
			d.Version = doc.Version
		}
		return d.ID, d.Version
	}
	opA, av := mk("Operator A")
	opB, bv := mk("Operator B")
	var wg sync.WaitGroup
	codes := map[string]int{}
	var mu sync.Mutex
	for id, v := range map[string]int{opA: av, opB: bv} {
		wg.Add(1)
		go func(id string, v int) {
			defer wg.Done()
			st, _ := w.call("POST", w.base+"/finance/payments/"+id+"/approve", map[string]any{"version": v})
			mu.Lock()
			codes[id] = st
			mu.Unlock()
		}(id, v)
	}
	wg.Wait()
	if (codes[opA] < 300) == (codes[opB] < 300) {
		t.Fatalf("two approvals over one bill's 600: %v", codes)
	}
	if n := w.count(`SELECT count(*) FROM payments WHERE id IN ('` + opA + `', '` + opB + `') AND status = 'posted'`); n != 1 {
		t.Fatalf("posted payments over one bill's 600: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM purchase_bills WHERE id = '` + big.PurchaseBillID + `' AND amount_paid + amount_credited > total`); n != 0 {
		t.Fatal("a bill was paid beyond its total")
	}
}
