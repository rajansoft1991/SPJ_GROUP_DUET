package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestMovingPumpStage3: the money masters, the nine shift vouchers, the monetary summary and the
// posting preview by Rajan's six rules, on synthetic data.
func TestMovingPumpStage3(t *testing.T) {
	m := newMPWorld(t)
	w := m.w
	m.setupMasters(t)
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	var acc string
	if err := w.pool.QueryRow(t.Context(), `SELECT id::text FROM accounts WHERE company_id = $1 ORDER BY code LIMIT 1`, w.co).Scan(&acc); err != nil {
		t.Fatal(err)
	}
	q := "?branch=" + m.br
	// Masters: the standard modes, an expense head, a customer's card and an own card.
	var added struct{ Added int }
	json.Unmarshal(w.must(200, "POST", m.base+"/mops/standard"+q, nil), &added)
	if added.Added != 22 {
		t.Fatalf("standard modes: %d", added.Added)
	}
	json.Unmarshal(w.must(200, "POST", m.base+"/mops/standard"+q, nil), &added)
	if added.Added != 0 {
		t.Fatalf("standard modes twice: %d", added.Added)
	}
	w.must(204, "PUT", m.base+"/expense-items"+q, map[string]any{"items": []map[string]any{{"head": "Vehicle", "particular": "Toll", "accountId": acc}}})
	w.must(204, "PUT", m.base+"/fleet-cards"+q, map[string]any{"cards": []map[string]any{{"cardNo": "fc100", "cardName": "Synthetic fleet co"}, {"cardNo": "OWN1", "cardName": "Synthetic own card", "own": true}}})
	type masters struct {
		Mops         []struct{ ID, Name, Kind string }
		ExpenseItems []struct{ ID string }
	}
	var ms masters
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/money-masters"+q, nil), &ms); err != nil {
		t.Fatal(err)
	}
	mop := map[string]string{}
	for _, x := range ms.Mops {
		mop[x.Name] = x.ID
	}
	// The shift: tanker A dispenses 100 L to a customer, actual ₹100/L, billed ₹110/L.
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000"})
	customer := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "SITE3", "name": "Synthetic site customer", "stateCode": "27",
		"address": map[string]string{"line1": "Site", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 15}), "id")
	day := w.field(w.must(201, "POST", m.base+"/days", m.dayBody(today, 1)), "id")
	w.must(204, "PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}, {"unitId": m.tankerB, "opening": "500"}, {"unitId": m.fleetMeter, "opening": "0"}}})
	sh := w.field(w.must(201, "POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}), "id")
	var s struct{ Version int }
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s)
	w.must(204, "PUT", m.base+"/shifts/"+sh+"/tankers", map[string]any{"version": s.Version, "lines": []map[string]any{
		{"unitId": m.tankerA, "closing": "1110", "driverId": m.drvr}, {"unitId": m.tankerB, "closing": "500"}, {"unitId": m.fleetMeter, "closing": "0"}}})
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "test", "unitId": m.tankerA, "opening": "1100", "closing": "1105", "disposal": "flush", "remarks": "Flush after filter change"})
	delivery := w.field(w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1000", "closing": "1100", "category": "customer",
		"partyId": customer, "vehicleNo": "XX01ZZ3333", "rateType": "day", "billedRateType": "manual", "billedRate": "110"}), "id")
	entry := func(body map[string]any) (int, []byte) { return w.call("POST", m.base+"/shifts/"+sh+"/entries", body) }
	mustEntry := func(body map[string]any) string {
		t.Helper()
		return w.field(w.must(201, "POST", m.base+"/shifts/"+sh+"/entries", body), "id")
	}
	// Sales By MOP: tenders yes, an allocation mode no, a mode needing an account no.
	if st, b := entry(map[string]any{"kind": "mop", "mopId": mop["Credit Sales Party"], "amount": "100"}); st != 422 || !strings.Contains(string(b), "own screen") {
		t.Fatalf("allocation mode typed: %d %s", st, b)
	}
	if st, b := entry(map[string]any{"kind": "mop", "mopId": mop["Invoice Rate Difference"], "amount": "100"}); st != 422 || !strings.Contains(string(b), "no account yet") {
		t.Fatalf("adjustment mode with no account: %d %s", st, b)
	}
	mustEntry(map[string]any{"kind": "mop", "mopId": mop["Cash"], "amount": "5000"})
	mustEntry(map[string]any{"kind": "mop", "mopId": mop["PhonePe Received"], "amount": "1000"})
	mustEntry(map[string]any{"kind": "mop", "mopId": mop["Cash Loading"], "amount": "2000", "remarks": "Card top-up"})
	// Fleet Sale Customer: a card in the master must match its name, and a delivery is never settled twice.
	fleetBody := func(cardNo, name, amount string) map[string]any {
		return map[string]any{"kind": "fleet_customer", "cardNo": cardNo, "cardName": name, "vehicleNo": "XX01ZZ3333", "itemId": m.hsd, "rateType": "manual", "rate": "110", "amount": amount, "deliveryLineId": delivery}
	}
	if st, b := entry(fleetBody("FC100", "Someone else", "3300")); st != 422 || !strings.Contains(string(b), "Synthetic fleet co in the master") {
		t.Fatalf("card name unlike the master: %d %s", st, b)
	}
	mustEntry(fleetBody("FC100", "Synthetic fleet co", "3300"))
	if st, b := entry(fleetBody("FC100", "Synthetic fleet co", "8800")); st != 422 || !strings.Contains(string(b), "sell it twice") {
		t.Fatalf("delivery settled twice: %d %s", st, b)
	}
	// Fleet Sale Own Party and Apna Card Reconcile.
	if st, b := entry(map[string]any{"kind": "fleet_own", "cardNo": "FC100", "cardName": "Synthetic fleet co", "vehicleNo": "XX01ZZ4444", "itemId": m.hsd, "qty": "20", "amount": ""}); st != 422 || !strings.Contains(string(b), "customer's card") {
		t.Fatalf("customer card as own: %d %s", st, b)
	}
	own := mustEntry(map[string]any{"kind": "fleet_own", "cardNo": "OWN1", "cardName": "Synthetic own card", "vehicleNo": "XX01ZZ4444", "itemId": m.hsd, "qty": "20"})
	apna := func(amount string) map[string]any {
		return map[string]any{"kind": "apna", "sourceEntryId": own, "category": "mode", "partyId": mop["PhonePe Received"], "vehicleNo": "XX01ZZ4444", "itemId": m.hsd, "amount": amount}
	}
	mustEntry(apna("1500"))
	if st, b := entry(apna("600")); st != 422 || !strings.Contains(string(b), "too much") {
		t.Fatalf("apna above the own-card line: %d %s", st, b)
	}
	if st, b := w.call("POST", m.base+"/entries/"+own+"/cancel", map[string]any{"reason": "wrong card"}); st != 409 || !strings.Contains(string(b), "cancel them first") {
		t.Fatalf("own line with reconciliations cancelled: %d %s", st, b)
	}
	// DSM Shortage, Shift Expenses, Credit Receipt, Payment Made, Net Loading.
	if st, b := entry(map[string]any{"kind": "dsm_shortage", "category": "customer", "partyId": customer, "amount": "50"}); st != 422 || !strings.Contains(string(b), "category type") {
		t.Fatalf("customer charged a DSM shortage: %d %s", st, b)
	}
	mustEntry(map[string]any{"kind": "dsm_shortage", "category": "driver", "partyId": m.drvr, "amount": "50", "remarks": "Short in count"})
	mustEntry(map[string]any{"kind": "expense", "expenseItemId": ms.ExpenseItems[0].ID, "amount": "120"})
	mustEntry(map[string]any{"kind": "credit_receipt", "category": "customer", "partyId": customer, "mopId": mop["Cash"], "amount": "700"})
	if st, b := entry(map[string]any{"kind": "payment", "category": "driver", "partyId": m.drvr, "mopId": mop["Cash In Coin Received"], "amount": "100"}); st != 422 || !strings.Contains(string(b), "make payments") {
		t.Fatalf("payment by a receipt-only mode: %d %s", st, b)
	}
	mustEntry(map[string]any{"kind": "payment", "category": "driver", "partyId": m.drvr, "mopId": mop["Cash"], "amount": "200"})
	mustEntry(map[string]any{"kind": "net_loading", "cardNo": "NL9", "cardName": "Synthetic loading card", "mopId": mop["Cash"], "amount": "1000"})
	// The summary: Nozzle Sale is the actual amount; collection = nozzle + cash loading + dues; grand = collection − payments.
	var doc struct {
		Entries []struct{ Kind, Status string }
		Totals  map[string]string
		Money   map[string]string
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/entries", nil), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Entries) != 11 || doc.Totals["mop"] != "8000.00" || doc.Totals["apna"] != "1500.00" {
		t.Fatalf("entries: %d %+v", len(doc.Entries), doc.Totals)
	}
	if mo := doc.Money; mo["nozzleSale"] != "10000.00" || mo["billedSale"] != "11000.00" || mo["rateDifference"] != "-1000.00" || mo["cashLoading"] != "2000.00" ||
		mo["duesReceipt"] != "700.00" || mo["collection"] != "12700.00" || mo["paymentMade"] != "200.00" || mo["grandTotal"] != "12500.00" || mo["netLoading"] != "1000.00" {
		t.Fatalf("money: %+v", mo)
	}
	// Posting preview: every account the branch has not set is named; after setting them, none is missing.
	type pv struct {
		Vouchers []struct {
			Kind, What string
			Missing    []string
		}
	}
	var p pv
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/posting-preview", nil), &p)
	missing := 0
	kinds := map[string]int{}
	for _, v := range p.Vouchers {
		missing += len(v.Missing)
		kinds[v.Kind]++
	}
	if missing == 0 || kinds["sales_invoice"] != 1 || kinds["stock_adjustment"] != 1 {
		t.Fatalf("preview before accounts: %+v", p)
	}
	if st, b := w.call("PUT", m.base+"/branches/"+m.br+"/accounts", map[string]any{"fleetAccountId": "nope"}); st != 422 {
		t.Fatalf("bad account: %d %s", st, b)
	}
	w.must(204, "PUT", m.base+"/branches/"+m.br+"/accounts", map[string]any{"fleetAccountId": acc, "ownCardAccountId": acc, "rateDiffAccountId": acc, "shortageAccountId": acc,
		"excessAccountId": acc, "flushAccountId": acc, "tdsAccountId": acc, "customerId": customer, "cashAccountId": acc, "bankAccountId": acc})
	// Saving the RO settings keeps the summary party and accounts.
	w.must(204, "PUT", m.base+"/branches/"+m.br, map[string]any{"roCode": "RO-SYN-1", "roName": "Synthetic Fuel On Call", "products": []string{m.hsd, m.ms}})
	if n := w.count(`SELECT count(*) FROM mpump_branches WHERE customer_id IS NOT NULL AND cash_account_id IS NOT NULL AND fleet_account_id IS NOT NULL`); n != 1 {
		t.Fatalf("branch accounts after the RO save: %d", n)
	}
	p = pv{}
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/posting-preview", nil), &p)
	for _, v := range p.Vouchers {
		if len(v.Missing) > 0 {
			t.Fatalf("preview after accounts: %+v", v)
		}
	}
	// No entry moved stock: tanker A's book is the fill less nothing (moves post at close).
	if n := w.count(`SELECT count(*) FROM mpump_unit_moves WHERE source = 'mpump_entry'`); n != 0 {
		t.Fatalf("entries moved stock: %d", n)
	}
	// Cancel with its reason; a cancelled entry stays listed but leaves the totals.
	cr := w.field(w.must(201, "POST", m.base+"/shifts/"+sh+"/entries", map[string]any{"kind": "expense", "expenseItemId": ms.ExpenseItems[0].ID, "amount": "30"}), "id")
	if st, _ := w.call("POST", m.base+"/entries/"+cr+"/cancel", map[string]any{"reason": "x"}); st != 422 {
		t.Fatalf("cancel without a reason: %d", st)
	}
	w.must(204, "POST", m.base+"/entries/"+cr+"/cancel", map[string]any{"reason": "Entered twice"})
	doc.Totals = nil
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/entries", nil), &doc)
	if doc.Totals["expense"] != "120.00" || len(doc.Entries) != 12 {
		t.Fatalf("after cancel: %d %+v", len(doc.Entries), doc.Totals)
	}
}
