package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestPumpFleetCards: Fleet Customer, Own Party, Apna Card Reconcile, Net Loading and Cash Loading
// (Shift Update B4 to B6, B11; Rajan's answers of 30 Dec 2026). A fleet customer's fuel on the card
// settles summary sales into fleet card clearing; an own-card draw moves the own card balance to
// clearing and must be reconciled part by part; Cash Loading brings money in and owes clearing. A
// challan is used once at the branch, and a customer's card is not an own card.
func TestPumpFleetCards(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": br, "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": hsd, "quantity": "5000", "rate": "85"}}}), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(200, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(200, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})
	tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank 1", "itemId": hsd, "capacity": "15000"}), "id")
	nozzle := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": tank}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-48 * time.Hour).Format(time.RFC3339)})
	cash := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Pump forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash})
	w.must(200, "GET", w.base+"/finance/accounts", nil)
	accountID := func(key string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = $2`, w.co, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	cashAcc, bankAcc, clearing := accountID("cash"), accountID("bank"), accountID("pos_clearing")
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc, "bankAccountId": bankAcc, "fleetAccountId": clearing})
	var ownAcc string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND nature = 'asset' AND group_code = 'current_assets' AND is_active ORDER BY code LIMIT 1`, w.co).Scan(&ownAcc); err != nil {
		t.Fatal(err)
	}

	// Fleet cards.
	if st, b := w.call("PUT", base+"/fleet-cards?branch="+br, map[string]any{"ownCardAccountId": accountID("sales_goods"), "cards": []map[string]any{}}); st != 422 || !strings.Contains(string(b), "asset account") {
		t.Fatalf("own card account not an asset: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/fleet-cards?branch="+br, map[string]any{"cards": []map[string]any{{"cardNo": "12", "cardName": "X"}}}); st != 422 || !strings.Contains(string(b), "4 to 30") {
		t.Fatalf("short card number: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/fleet-cards?branch="+br, map[string]any{"ownCardAccountId": ownAcc, "cards": []map[string]any{
		{"cardNo": "FC10001", "cardName": "Synthetic Transport Co", "customerId": w.cust}, {"cardNo": "OWN0001", "cardName": "Own card 1", "own": true}}})
	var fc struct {
		Cards []struct {
			ID, CardNo string
			Own        bool
		}
		OwnCardAccountID *string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/fleet-cards?branch="+br, nil), &fc); err != nil || len(fc.Cards) != 2 || fc.OwnCardAccountID == nil || *fc.OwnCardAccountID != ownAcc {
		t.Fatalf("fleet cards: %v %+v", err, fc)
	}
	own, cust := fc.Cards[0].ID, fc.Cards[1].ID

	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 1)), "id")
	w.must(204, "PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "1000"}}})
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	var v struct {
		Version    int
		FleetLines []struct{ Kind, Amount string }
		Check      struct{ Problems []string }
	}
	load := func() {
		t.Helper()
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
			t.Fatal(err)
		}
	}
	load()
	// 100 L at ₹90 = ₹9,000: 20 L (₹1,800) a fleet customer's card; 30 L (₹2,700) drawn on an own card and
	// sold for ₹1,000 cash and ₹1,700 credit; the rest ₹7,200 by cash. A customer brings ₹5,000 cash to top
	// up their card (Cash Loading).
	fleet := map[string]any{"kind": "fleet", "cardId": cust, "vehicle": "jh01ab1234", "itemId": hsd, "litres": "20", "challanNo": "fc-1"}
	ownLine := map[string]any{"kind": "own", "cardId": own, "vehicle": "", "itemId": hsd, "litres": "30", "challanNo": "OC-1"}
	body := map[string]any{
		"version":     v.Version,
		"readings":    []map[string]any{{"nozzleId": nozzle, "closing": "1100", "operator": "Synthetic salesman A"}},
		"allocations": []map[string]any{{"tankId": tank, "litres": "100"}},
		"resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "100", "rate": "90", "reason": "Walk-in and fleet sales"}},
		"tenders":     []map[string]any{{"mode": "cash", "amount": "7200"}},
		"fleetLines":  []map[string]any{{"kind": "fleet", "cardId": own, "vehicle": "X1", "itemId": hsd, "litres": "20"}},
		"countedCash": "11700",
	}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 422 || !strings.Contains(string(b), "own card") {
		t.Fatalf("own card as a fleet customer's: %d %s", st, b)
	}
	body["fleetLines"] = []map[string]any{fleet, map[string]any{"kind": "fleet", "cardId": cust, "vehicle": "X2", "itemId": hsd, "litres": "1", "challanNo": "FC-1"}}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 422 || !strings.Contains(string(b), "given twice") {
		t.Fatalf("challan twice: %d %s", st, b)
	}
	body["fleetLines"] = []map[string]any{fleet, ownLine, {"kind": "loading", "cardId": cust, "amount": "5000", "mode": "cash"},
		{"kind": "reconcile", "particular": "Cash", "amount": "1000", "mode": "cash"}}
	w.must(200, "PUT", base+"/shifts/"+sh, body)
	load()
	if len(v.FleetLines) != 4 || !strings.Contains(strings.Join(v.Check.Problems, " "), "Apna Card Reconcile accounts for ₹1000.00") {
		t.Fatalf("own card not reconciled: %+v", v)
	}
	body["version"] = v.Version
	body["fleetLines"] = []map[string]any{fleet, ownLine, {"kind": "loading", "cardId": cust, "amount": "5000", "mode": "cash"},
		{"kind": "reconcile", "particular": "Cash", "amount": "1000", "mode": "cash"}, {"kind": "reconcile", "particular": "Synthetic credit customer", "amount": "1700", "mode": "credit"}}
	// Credit Receipt by PhonePe (not in the drawer) and Payment Made to a party in cash (out of it).
	supplier := w.field(w.must(201, "POST", w.base+"/purchase/suppliers", map[string]any{"code": "SUP1", "name": "Synthetic oil supplier", "stateCode": "27",
		"address": map[string]string{"line1": "Depot road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	body["cashLines"] = []map[string]any{{"kind": "expense", "amount": "100", "note": "Tea", "accountId": accountID("bank"), "mode": "upi"}}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 422 || !strings.Contains(string(b), "Only a credit receipt or a party payment") {
		t.Fatalf("expense by UPI: %d %s", st, b)
	}
	body["cashLines"] = []map[string]any{{"kind": "collection", "amount": "300", "note": "Old dues", "customerId": w.cust, "mode": "upi"},
		{"kind": "party_payment", "amount": "500", "note": "Lubricant bill", "supplierId": supplier, "mode": "cash"}}
	w.must(200, "PUT", base+"/shifts/"+sh, body)
	load()
	if p := strings.Join(v.Check.Problems, " "); strings.Contains(p, "Apna Card") || strings.Contains(p, "Tenders total") {
		t.Fatalf("problems after reconcile: %v", v.Check.Problems)
	}
	var rc struct {
		NozzleSale, CashLoading, DuesReceipt, CollectionTotal, PaymentMade, GrandTotal string
		Overview                                                                       []struct {
			Title, Total string
			Rows         []struct{ Particular, Amount string }
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh+"/reconciliation", nil), &rc); err != nil || rc.NozzleSale != "9000.00" || rc.CashLoading != "5000.00" ||
		rc.DuesReceipt != "300.00" || rc.CollectionTotal != "14300.00" || rc.PaymentMade != "500.00" || rc.GrandTotal != "13800.00" || len(rc.Overview) != 10 ||
		rc.Overview[2].Title != "Fleet Sale Customer" || rc.Overview[2].Total != "1800.00" || rc.Overview[4].Total != "2700.00" || rc.Overview[9].Total != "1800.00" {
		t.Fatalf("shift reconciliation: %v %+v", err, rc)
	}
	w.must(204, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman A", "amount": "11700", "counted": "11700"})
	w.must(200, "POST", base+"/shifts/"+sh+"/close", nil)
	if n := w.count(`SELECT count(*) FROM payments p JOIN pump_fleet_lines l ON l.payment_id = p.id WHERE p.account_id = '` + clearing + `' AND p.amount = 1800`); n != 1 {
		t.Fatal("the fleet customer's fuel did not post into fleet card clearing")
	}
	jl := func(acc string, dr, cr string) int {
		return w.count(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id WHERE j.source = 'pump.shift' AND j.source_id = '` + sh + `'
			AND l.account_id = '` + acc + `' AND l.debit = ` + dr + ` AND l.credit = ` + cr)
	}
	if jl(clearing, "2700", "0") != 1 || jl(ownAcc, "0", "2700") != 1 || jl(cashAcc, "5000", "0") != 1 || jl(clearing, "0", "5000") != 1 {
		t.Fatal("own card draw and Cash Loading journal lines")
	}
	if n := w.count(`SELECT count(*) FROM payments p JOIN pump_cash_lines l ON l.payment_id = p.id WHERE l.kind = 'collection' AND p.mode = 'upi' AND p.amount = 300`); n != 1 {
		t.Fatal("credit receipt by PhonePe")
	}
	if n := w.count(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id WHERE j.source = 'pump.shift' AND j.source_id = '` + sh + `'
		AND l.party_type = 'supplier' AND l.party_id = '` + supplier + `' AND l.debit = 500`); n != 1 {
		t.Fatal("payment made to the party")
	}
	// The challan stays used at the branch.
	if n := w.count(`SELECT count(*) FROM pump_fleet_lines WHERE challan_no = 'FC-1'`); n != 1 {
		t.Fatal("challan stored upper case once")
	}
}
