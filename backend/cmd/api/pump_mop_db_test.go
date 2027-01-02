package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestPumpSalesMOP: Sales MOP and Credit Customer (Shift Update B2 and B3). A branch's MOPs are kept
// in order and switched off, never deleted; an account MOP names its account; a MOP tenders name
// keeps its kind. A tender as a MOP posts into the MOP's own account at close. The Sales MOP adds
// tenders and credit slips up to the nozzle sale; a slip at a customer's agreed rate reads as such.
func TestPumpSalesMOP(t *testing.T) {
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
	accountID := func(key string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = $2`, w.co, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	cash := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Pump forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash})
	w.must(200, "GET", w.base+"/finance/accounts", nil) // the company's standard chart
	cashAcc, bankAcc := accountID("cash"), accountID("bank")
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc, "bankAccountId": bankAcc})
	w.call("PUT", base+"/customer-discounts", map[string]any{"customerId": w.cust, "itemId": hsd, "discount": "1"})

	// MOP master.
	if st, b := w.call("PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Cash Reliance Office", "kind": "account"}}}); st != 422 || !strings.Contains(string(b), "names the account") {
		t.Fatalf("account MOP without account: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Office", "kind": "account", "accountId": accountID("receivables")}}}); st != 422 || !strings.Contains(string(b), "cash, bank or clearing") {
		t.Fatalf("account MOP on a receivable: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Cash", "kind": "cash"}, {"name": " cash ", "kind": "cash"}}}); st != 422 || !strings.Contains(string(b), "once") {
		t.Fatalf("MOP twice: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Cash", "kind": "cash"}, {"name": "PhonePe Received", "kind": "upi"},
		{"name": "Cash Reliance Office", "kind": "account", "accountId": bankAcc}, {"name": "Paytm", "kind": "upi"}}})
	var mops struct {
		Mops []struct {
			ID, Name, Kind string
			Active         bool
		}
	}
	load := func() {
		t.Helper()
		if err := json.Unmarshal(w.must(200, "GET", base+"/mops?branch="+br, nil), &mops); err != nil {
			t.Fatal(err)
		}
	}
	load()
	if len(mops.Mops) != 4 || mops.Mops[1].Name != "PhonePe Received" || !mops.Mops[3].Active {
		t.Fatalf("mops: %+v", mops)
	}
	id := map[string]string{}
	for _, m := range mops.Mops {
		id[m.Name] = m.ID
	}
	// Paytm left out is switched off, not deleted.
	w.must(204, "PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"id": id["Cash"], "name": "Cash", "kind": "cash"}, {"id": id["PhonePe Received"], "name": "PhonePe Received", "kind": "upi"},
		{"id": id["Cash Reliance Office"], "name": "Cash Reliance Office", "kind": "account", "accountId": bankAcc}}})
	load()
	if len(mops.Mops) != 4 || mops.Mops[3].Name != "Paytm" || mops.Mops[3].Active {
		t.Fatalf("Paytm after it was left out: %+v", mops)
	}

	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 1)), "id")
	w.must(204, "PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "1000"}}})
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	var v struct {
		Version int
		Tenders []struct{ Mop *string }
		Slips   []struct{ RateType string }
		Check   struct{ Problems []string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
		t.Fatal(err)
	}
	// 100 L at ₹90: 10 L on credit at the customer's ₹89, the rest ₹8,110 by MOP.
	body := map[string]any{
		"version":     v.Version,
		"readings":    []map[string]any{{"nozzleId": nozzle, "closing": "1100", "operator": "Synthetic salesman A"}},
		"allocations": []map[string]any{{"tankId": tank, "litres": "100"}},
		"slips":       []map[string]any{{"slipNo": "CH-1", "customerId": w.cust, "vehicle": "JH01AA0001", "itemId": hsd, "litres": "10"}},
		"resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "90", "rate": "90", "reason": "Walk-in sales"}},
		"tenders": []map[string]any{{"mopId": id["Cash"], "amount": "4995"}, {"mopId": id["PhonePe Received"], "amount": "1100"},
			{"mopId": id["Cash Reliance Office"], "amount": "2000"}},
		"countedCash": "4995",
	}
	roundOff := accountID("round_off")
	for _, c := range []struct {
		adj  map[string]any
		want string
	}{
		{map[string]any{"kind": "rounding", "amount": "15", "accountId": roundOff}, "up to ₹10"},
		{map[string]any{"kind": "difference", "amount": "5", "accountId": bankAcc}, "income or expense"},
		{map[string]any{"kind": "difference", "amount": "0", "accountId": roundOff}, "positive when less"},
	} {
		body["adjustments"] = []map[string]any{c.adj}
		if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 422 || !strings.Contains(string(b), c.want) {
			t.Fatalf("adjustment %v: %d %s", c.adj, st, b)
		}
	}
	// ₹5 less collected than the litres at the rate: rounding off.
	body["adjustments"] = []map[string]any{{"kind": "rounding", "amount": "5", "accountId": roundOff, "note": "Oil company system total"}}
	w.must(200, "PUT", base+"/shifts/"+sh, body)
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil || len(v.Tenders) != 3 || len(v.Slips) != 1 || v.Slips[0].RateType != "customer" {
		t.Fatalf("shift after MOP tenders: %v %+v", err, v)
	}
	var mop struct {
		Lines                              []struct{ Particular, Kind, Amount string }
		GrandTotal, NozzleSale, Difference string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh+"/mop", nil), &mop); err != nil || mop.NozzleSale != "9000.00" || mop.GrandTotal != "9000.00" ||
		mop.Difference != "0.00" || len(mop.Lines) != 6 || mop.Lines[1].Particular != "PhonePe Received" || mop.Lines[3].Particular != "Credit Sales Party" ||
		mop.Lines[4].Amount != "10.00" || mop.Lines[5].Particular != "Rounding Off" {
		t.Fatalf("sales MOP: %v %+v", err, mop)
	}
	// Tenders name the account MOP: its kind stays.
	if st, b := w.call("PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"id": id["Cash Reliance Office"], "name": "Cash Reliance Office", "kind": "cash"}}}); st != 422 || !strings.Contains(string(b), "kind stays") {
		t.Fatalf("kind change after use: %d %s", st, b)
	}
	// A switched-off MOP takes no tender.
	body["version"] = v.Version
	body["tenders"] = []map[string]any{{"mopId": id["Paytm"], "amount": "8095"}}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 422 || !strings.Contains(string(b), "active MOP") {
		t.Fatalf("switched-off MOP: %d %s", st, b)
	}
	body["tenders"] = []map[string]any{{"mopId": id["Cash"], "amount": "4995"}, {"mopId": id["PhonePe Received"], "amount": "1100"}, {"mopId": id["Cash Reliance Office"], "amount": "2000"}}
	w.must(200, "PUT", base+"/shifts/"+sh, body)
	w.must(201, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman A", "amount": "4995", "counted": "4995"})
	w.must(200, "POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh))
	// A one-shift day: the shift runs with the day, start to end.
	if n := w.count(`SELECT count(*) FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id = '` + sh + `' AND s.start_at = d.start_at AND s.end_at = d.end_at`); n != 1 {
		t.Fatal("the only shift does not run with the day")
	}
	if n := w.count(`SELECT count(*) FROM payments p JOIN pump_tenders t ON t.payment_id = p.id JOIN pump_mops m ON m.id = t.mop_id
		WHERE m.name = 'Cash Reliance Office' AND p.account_id = '` + bankAcc + `' AND p.mode = 'transfer' AND p.amount = 2000`); n != 1 {
		t.Fatal("the account MOP did not post into its account")
	}
	if n := w.count(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id WHERE j.source = 'pump.shift' AND j.source_id = '` + sh + `'
		AND ((l.account_id = '` + roundOff + `' AND l.debit = 5) OR (l.party_id = '` + cash + `' AND l.credit = 5))`); n != 2 {
		t.Fatalf("rounding off journal lines: %d", n)
	}
	// The summary party owes nothing: its invoice, tenders and the rounding off meet.
	if n := w.count(`SELECT count(*) FROM (SELECT sum(debit - credit) AS b FROM journal_lines WHERE party_id = '` + cash + `') x WHERE b = 0`); n != 1 {
		t.Fatal("the summary party is left with a balance")
	}
}
