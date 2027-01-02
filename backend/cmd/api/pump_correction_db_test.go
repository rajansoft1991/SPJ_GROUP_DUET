package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestPumpCorrectionMode: the Correction Mode rework (Rajan's prompt of 31 Dec 2026) on synthetic data,
// on four levels.
//   - Masters: transaction modes (tender, adjustment, allocation), staff roles, expense heads.
//   - Forms and logic: credit to staff and customers with rate types and an amount given in place of
//     litres, Sales By MOP with an adjustment mode, an allocation mode refused, Credit Receipt from a
//     driver, Payment Made to a customer by PhonePe, a Shift Expense by head and particular, declared
//     totals that hold the close until they meet the entries.
//   - Accounting: what each line posts (staff credit to Salary advances, receipts by mode).
//   - Correction lifecycle: close, reopen with a reason (everything cancelled, links cleared), correct,
//     reclose under the next round (new vouchers only, no duplicates), history with before and after,
//     a later shift stopping a reopen, and the ledger balanced throughout.
func TestPumpCorrectionMode(t *testing.T) {
	w := newBillingWorld(t, "pump")
	ctx := context.Background()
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
	acc := func(where string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND `+where, w.co).Scan(&id); err != nil {
			t.Fatal(where, err)
		}
		return id
	}
	cashAcc, bankAcc, officeExp, roundOff := acc(`system_key = 'cash'`), acc(`system_key = 'bank'`), acc(`code = '5230'`), acc(`system_key = 'round_off'`)
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc, "bankAccountId": bankAcc})
	emp := func(code, name string) string {
		id := uuid.NewString()
		w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by)
			VALUES ($1, $2, $3, $4, $5, '2020-04-01', (SELECT id FROM users ORDER BY created_at LIMIT 1))`, id, w.co, w.br, code, name)
		return id
	}
	dsm, driver := emp("DSM01", "Synthetic DSM"), emp("DRV01", "Synthetic driver")

	// ---- Level 1 and 2: masters ----
	if st, b := w.call("PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Rounding Off", "kind": "adjustment", "accountId": cashAcc}}}); st != 422 || !strings.Contains(string(b), "income or expense") {
		t.Fatalf("adjustment mode on a cash account: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Credit Sales Party", "kind": "allocation"}}}); st != 422 || !strings.Contains(string(b), "screen its amount comes from") {
		t.Fatalf("allocation mode without its screen: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Cash", "kind": "cash", "payment": true},
		{"name": "PhonePe Received", "kind": "upi", "payment": true}, {"name": "Rounding Off", "kind": "adjustment", "accountId": roundOff},
		{"name": "Credit Sales Party", "kind": "allocation", "source": "credit"}}})
	var std struct{ Added int }
	if err := json.Unmarshal(w.must(200, "POST", base+"/mops/standard?branch="+br, nil), &std); err != nil || std.Added < 15 {
		t.Fatalf("standard transaction modes: %v %+v", err, std)
	}
	if err := json.Unmarshal(w.must(200, "POST", base+"/mops/standard?branch="+br, nil), &std); err != nil || std.Added != 0 {
		t.Fatalf("standard modes added twice: %v %+v", err, std)
	}
	var mops struct {
		Mops []struct {
			ID, Name, Kind, Class string
			Receipt, Payment      bool
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/mops?branch="+br, nil), &mops); err != nil {
		t.Fatal(err)
	}
	mop := map[string]string{}
	active := 0
	for _, m := range mops.Mops {
		mop[m.Name] = m.ID
	}
	for _, m := range mops.Mops {
		if m.Name == "Credit Sales Party" && (m.Class != "allocation" || m.Receipt || m.Payment) || m.Name == "Rounding Off" && m.Class != "adjustment" {
			t.Fatalf("mode classes: %+v", m)
		}
	}
	_ = active
	if st, b := w.call("PUT", base+"/staff-roles?branch="+br, map[string]any{"roles": []map[string]any{{"employeeId": dsm, "role": "cashier"}}}); st != 422 || !strings.Contains(string(b), "day manager, supervisor, DSM or driver") {
		t.Fatalf("unknown staff role: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/staff-roles?branch="+br, map[string]any{"roles": []map[string]any{{"employeeId": dsm, "role": "dsm"}, {"employeeId": driver, "role": "driver"}}})
	var people struct{ Options []struct{ ID, Name string } }
	if err := json.Unmarshal(w.must(200, "GET", base+"/people?branch="+br+"&category=driver", nil), &people); err != nil || len(people.Options) != 1 || people.Options[0].ID != driver {
		t.Fatalf("drivers of the branch: %v %+v", err, people)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/people?branch="+br+"&category=mode&use=payment", nil), &people); err != nil || len(people.Options) < 2 || !strings.Contains(string(w.must(200, "GET", base+"/people?branch="+br+"&category=mode&use=payment", nil)), "PhonePe Received") {
		t.Fatalf("payment modes: %v %+v", err, people)
	}
	if st, b := w.call("PUT", base+"/expense-items", map[string]any{"items": []map[string]any{{"head": "Office", "particular": "Tea", "accountId": cashAcc}}}); st != 422 || !strings.Contains(string(b), "expense account") {
		t.Fatalf("expense particular on a cash account: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/expense-items", map[string]any{"items": []map[string]any{{"head": "Office", "particular": "Tea", "accountId": officeExp}, {"head": "Office", "particular": "Stationery", "accountId": officeExp}}})
	var ex struct {
		Items []struct{ ID, Head, Particular string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/expense-items", nil), &ex); err != nil || len(ex.Items) != 2 {
		t.Fatalf("expense items: %v %+v", err, ex)
	}
	tea := ex.Items[1].ID // ordered by particular: Stationery, Tea

	// ---- A shift: 100 L at ₹90 ----
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 2)), "id")
	w.must(204, "PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "1000"}}})
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	type shiftV struct {
		Version, CorrectionRound int
		MetersLocked             bool
		Status, State            string
		Slips                    []struct {
			Category, Customer, RateType, Litres, Rate, Amount string
			DayRate, Rounding                                  *string
		}
		Adjustments []struct{ Kind, Amount string }
		CashLines   []struct{ Kind, For, Mode, Note string }
		Corrections []struct {
			Round         int
			Reason        string
			Before, After map[string]any
		}
		Declared []struct{ Field, Amount, Calculated, Difference string }
		Check    struct{ Problems []string }
	}
	var v shiftV
	load := func() {
		t.Helper()
		v = shiftV{}
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
			t.Fatal(err)
		}
	}
	load()
	// Credit to the driver at a manual rate of ₹89 for ₹890 (10 L from the amount); credit to a customer,
	// 10 L at the pump rate (old rate type); the rest 80 L a summary sale of ₹7,200, collected ₹7,195 in
	// cash with ₹5 rounding off (an adjustment mode in Sales By MOP).
	slips := []map[string]any{
		{"slipNo": "c-1", "category": "driver", "employeeId": driver, "vehicle": "jh02cd5678", "itemId": hsd, "rateType": "manual", "rate": "89", "amount": "890", "salesman": "Synthetic salesman A"},
		{"slipNo": "c-2", "customerId": w.cust, "vehicle": "jh01ab1234", "itemId": hsd, "litres": "10", "salesman": "Synthetic salesman A"},
	}
	body := map[string]any{
		"version":     v.Version,
		"readings":    []map[string]any{{"nozzleId": nozzle, "closing": "1100", "operator": "Synthetic salesman A"}},
		"allocations": []map[string]any{{"tankId": tank, "litres": "100"}},
		"slips":       []map[string]any{{"slipNo": "c-1", "category": "dsm", "employeeId": driver, "vehicle": "X", "itemId": hsd, "litres": "1", "salesman": "Synthetic salesman A"}},
		"resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "80", "rate": "90", "reason": "Walk-in sales"}},
		"tenders":     []map[string]any{{"mopId": mop["Credit Sales Party"], "amount": "5", "salesman": "Synthetic salesman A"}},
		"countedCash": "7295",
	}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 422 || !strings.Contains(string(b), "staff roles") || !strings.Contains(string(b), "filled from its own screen") {
		t.Fatalf("a driver as a DSM, and an allocation mode typed: %d %s", st, b)
	}
	body["slips"] = []map[string]any{{"slipNo": strings.Repeat("9", 51), "customerId": w.cust, "vehicle": "jh01ab1234", "itemId": hsd, "litres": "1", "salesman": "Synthetic salesman A"}}
	body["tenders"] = []map[string]any{{"mode": "cash", "amount": "7195", "salesman": "Synthetic salesman A"}}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 422 || !strings.Contains(string(b), "up to 50") {
		t.Fatalf("challan over 50: %d %s", st, b)
	}
	body["slips"] = slips
	body["tenders"] = []map[string]any{{"mode": "cash", "amount": "7095", "salesman": "Synthetic salesman A"}, {"mode": "upi", "amount": "100", "reference": "UPI 1", "salesman": "Synthetic salesman A"},
		{"mopId": mop["Rounding Off"], "amount": "5", "salesman": "Synthetic salesman A"}}
	body["countedCash"] = "7195"
	// Credit Receipt ₹200 cash from the driver; Payment Made ₹300 to the customer by PhonePe; a ₹100 tea
	// expense by head and particular.
	body["cashLines"] = []map[string]any{
		{"kind": "collection", "category": "driver", "partyId": driver, "amount": "200", "mopId": mop["Cash"]},
		{"kind": "party_payment", "category": "customer", "partyId": w.cust, "amount": "300", "mopId": mop["PhonePe Received"], "note": "Refund of advance"},
		{"kind": "expense", "expenseId": tea, "amount": "100"},
	}
	w.must(200, "PUT", base+"/shifts/"+sh, body)
	load()
	if len(v.Slips) != 2 || v.Slips[0].Category != "driver" || v.Slips[0].Litres != "10" || v.Slips[0].Rate != "89.00" || v.Slips[0].RateType != "manual" ||
		len(v.Adjustments) != 1 || v.Adjustments[0].Kind != "mop" || len(v.CashLines) != 3 {
		t.Fatalf("saved shift: %+v", v)
	}
	// The manual rate's difference from the pump rate is shown apart: 10 L at ₹90 would be ₹900, the
	// slip is ₹890; the customer's slip at the pump rate shows none.
	if v.Slips[0].DayRate == nil || *v.Slips[0].DayRate != "90.00" || *v.Slips[0].Rounding != "-10.00" || v.Slips[1].Rounding != nil {
		t.Fatalf("slip rounding: %+v", v.Slips)
	}
	if p := strings.Join(v.Check.Problems, " "); strings.Contains(p, "Tenders total") || strings.Contains(p, "expected") {
		t.Fatalf("problems: %v", v.Check.Problems)
	}
	// Declared totals hold the close until they meet the entries.
	if st, b := w.call("PUT", base+"/shifts/"+sh+"/declared", map[string]any{"version": shiftVersion(t, w, base, sh), "totals": []map[string]any{{"field": "nozzle_sale", "amount": "9100"}}}); st != 422 || !strings.Contains(string(b), "Say why") {
		t.Fatalf("declared total without a reason: %d %s", st, b)
	}
	w.must(200, "PUT", base+"/shifts/"+sh+"/declared", map[string]any{"version": shiftVersion(t, w, base, sh), "totals": []map[string]any{{"field": "nozzle_sale", "amount": "9100", "reason": "Paper sheet shows 9100"}}})
	w.must(201, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman A", "amount": "7195", "counted": "7195"})
	if st, b := w.call("POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh)); st != 409 || !strings.Contains(string(b), "Nozzle Sale is declared ₹9100.00") {
		t.Fatalf("close over a declared total: %d %s", st, b)
	}
	load()
	if len(v.Declared) != 1 || v.Declared[0].Difference != "100.00" || v.Declared[0].Calculated != "9000.00" {
		t.Fatalf("declared total: %+v", v.Declared)
	}
	w.must(200, "PUT", base+"/shifts/"+sh+"/declared", map[string]any{"version": shiftVersion(t, w, base, sh), "totals": []map[string]any{{"field": "nozzle_sale", "amount": "9000", "reason": "Rechecked the sheet"}}})
	w.must(200, "POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh))

	// ---- Level 3: accounting of the first close ----
	posted := func(sql string) int { return w.count(sql) }
	invoices := func(status string) int {
		return posted(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `' AND status = '` + status + `' AND (reference LIKE 'Fuel station%' OR reference LIKE 'Slip %')`)
	}
	if n := invoices("posted"); n != 3 {
		t.Fatalf("first close: %d invoices posted, want 3 (summary, customer slip, staff slip)", n)
	}
	jline := func(where string) int {
		return posted(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id JOIN accounts a ON a.id = l.account_id
			WHERE j.source = 'pump.shift' AND j.status <> 'cancelled' AND j.reversal_of IS NULL AND j.company_id = '` + w.co.String() + `' AND ` + where)
	}
	if jline(`a.system_key = 'salary_advances' AND l.debit = 890`) != 1 || jline(`a.system_key = 'salary_advances' AND l.credit = 200`) != 1 ||
		jline(`a.id = '`+roundOff+`' AND l.debit = 5`) != 1 || jline(`a.system_key = 'receivables' AND l.party_id = '`+w.cust+`' AND l.debit = 300`) != 1 ||
		jline(`a.id = '`+officeExp+`' AND l.debit = 100`) != 1 {
		t.Fatal("first close journal lines: staff credit, staff receipt, rounding, payment to customer, expense")
	}
	balanced := func(when string) {
		t.Helper()
		if n := posted(`SELECT count(*) FROM (SELECT sum(debit) - sum(credit) AS d FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id
			WHERE j.company_id = '` + w.co.String() + `') x WHERE d <> 0`); n != 0 {
			t.Fatalf("ledger not balanced %s", when)
		}
	}
	balanced("after the first close")

	// ---- Level 4: reopen and reclose, keeping the posted vouchers ----
	// Rajan's rule (31 Dec 2026): a posted sale is corrected on the same voucher, on its pump day.
	// Until Common can amend a posted voucher (C-AMEND-1), a reopen cancels nothing and a change to
	// the posted entries is refused before anything changes.
	vouchers := func() string {
		var s string
		if err := w.pool.QueryRow(context.Background(), `SELECT string_agg(id::text || ':' || COALESCE(invoice_no, '') || ':' || status || ':' || total::text || ':' || invoice_date::text, ',' ORDER BY id)
			FROM sales_invoices WHERE company_id = $1 AND (reference LIKE 'Fuel station%' OR reference LIKE 'Slip %')`, w.co).Scan(&s); err != nil {
			t.Fatal(err)
		}
		var j string
		if err := w.pool.QueryRow(context.Background(), `SELECT string_agg(id::text || ':' || entry_date::text, ',' ORDER BY id) FROM journal_entries
			WHERE company_id = $1 AND source = 'pump.shift' AND reversal_of IS NULL`, w.co).Scan(&j); err != nil {
			t.Fatal(err)
		}
		var p string
		if err := w.pool.QueryRow(context.Background(), `SELECT string_agg(id::text || ':' || status || ':' || amount::text, ',' ORDER BY id) FROM payments WHERE company_id = $1`, w.co).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return s + "|" + j + "|" + p
	}
	stock := func(want string) {
		t.Helper()
		if n := posted(`SELECT count(*) FROM (SELECT sum(qty) AS q FROM stock_moves WHERE company_id = '` + w.co.String() + `' AND item_id = '` + hsd + `') x WHERE q = ` + want); n != 1 {
			t.Fatalf("stock is not %s L", want)
		}
	}
	// The pump day is yesterday and the correction is today (synthetic: the closed day and its first
	// close's vouchers are moved one day back, as a correction on a later date finds them).
	yesterday := time.Now().In(time.FixedZone("IST", 5*3600+1800)).AddDate(0, 0, -1).Format("2006-01-02")
	for _, q := range []string{
		`UPDATE pump_days SET day = day - 1, start_at = start_at - interval '1 day', end_at = end_at - interval '1 day' WHERE id = '` + day + `'`,
		`UPDATE sales_invoices SET invoice_date = invoice_date - 1, due_date = due_date - 1 WHERE company_id = '` + w.co.String() + `' AND (reference LIKE 'Fuel station%' OR reference LIKE 'Slip %')`,
		`UPDATE journal_entries SET entry_date = entry_date - 1 WHERE company_id = '` + w.co.String() + `' AND entry_date = '` + today + `'`,
		`UPDATE stock_docs SET doc_date = doc_date - 1 WHERE company_id = '` + w.co.String() + `' AND doc_date = '` + today + `'`,
		`UPDATE stock_moves SET move_date = move_date - 1 WHERE company_id = '` + w.co.String() + `' AND move_date = '` + today + `'`,
	} {
		if _, err := w.pool.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	first := vouchers()
	if !strings.Contains(first, yesterday) {
		t.Fatal("the first close's vouchers are not on the pump day")
	}
	// The posted pump reports, tank book and the day's voucher list, as one string.
	reports := func() string {
		var b strings.Builder
		for _, u := range []string{
			"/report?branch=" + br + "&from=" + yesterday + "&to=" + today, "/report/salesmen?branch=" + br + "&from=" + yesterday + "&to=" + today,
			"/report/dsr?branch=" + br + "&from=" + yesterday + "&to=" + today, "/report/margin?branch=" + br + "&from=" + yesterday + "&to=" + today,
			"/report/statement?customer=" + w.cust + "&from=" + yesterday + "&to=" + today, "/report/shortages?branch=" + br + "&from=" + yesterday + "&to=" + today,
			"/report/stock-check?branch=" + br, "/days/" + day + "/vouchers",
		} {
			b.Write(w.must(200, "GET", base+u, nil))
			b.WriteByte('\n')
		}
		return b.String()
	}
	posted0 := reports()
	if !strings.Contains(posted0, "Shift cash lines") {
		t.Fatal("the day's voucher list does not show the shift's journal")
	}
	if st, b := w.call("POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "x"}); st != 422 || !strings.Contains(string(b), "3 to 250") {
		t.Fatalf("reopen without a reason: %d %s", st, b)
	}
	// A pump day in closed books stops the reopen, and nothing changes.
	if _, err := w.pool.Exec(context.Background(), `INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
		VALUES (gen_random_uuid(), $1, 'TEST', $2::date - 1, $2::date, 0, (SELECT id FROM users LIMIT 1))`, w.co, yesterday); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Customer slip c-2 was 15 L, not 10 L"}); st != 409 || !strings.Contains(string(b), "corrected on its pump day") {
		t.Fatalf("reopen with the pump day in closed books: %d %s", st, b)
	}
	if _, err := w.pool.Exec(context.Background(), `DELETE FROM fiscal_closings WHERE company_id = $1 AND fiscal_year = 'TEST'`, w.co); err != nil {
		t.Fatal(err)
	}
	if posted(`SELECT count(*) FROM pump_shifts WHERE id = '`+sh+`' AND status = 'closed' AND correction_round = 0`) != 1 || vouchers() != first {
		t.Fatal("a refused reopen changed the shift or its vouchers")
	}
	// Two reopen requests at once: one reopens the shift, the other is refused.
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			st, _ := w.call("POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Customer slip c-2 was 15 L, not 10 L"})
			codes <- st
		}()
	}
	if a, b := <-codes, <-codes; a+b != 200+409 {
		t.Fatalf("concurrent reopens: %d %d", a, b)
	}
	load()
	if v.Status != "correction" || v.State != "Correction" || v.CorrectionRound != 1 || len(v.Corrections) != 1 || v.Corrections[0].After != nil ||
		v.Corrections[0].Before["vouchersKept"] != true || len(v.Corrections[0].Before["invoices"].([]any)) != 3 {
		t.Fatalf("reopened shift: %+v", v)
	}
	// The reopen cancelled nothing: same invoices, receipts and journal, still linked; stock as it was.
	if vouchers() != first || posted(`SELECT count(*) FROM pump_credit_slips WHERE shift_id = '`+sh+`' AND invoice_id IS NOT NULL`) != 2 ||
		posted(`SELECT count(*) FROM journal_entries WHERE company_id = '`+w.co.String()+`' AND reversal_of IS NOT NULL`) != 0 {
		t.Fatal("the reopen changed the posted vouchers")
	}
	stock("4900")
	balanced("after the reopen")
	// A shift in correction is still posted: reports, tank book and voucher list read as before.
	if got := reports(); got != posted0 {
		bl, gl := strings.Split(posted0, "\n"), strings.Split(got, "\n")
		for i := range bl {
			if i < len(gl) && bl[i] != gl[i] {
				t.Errorf("report %d before: %s", i, bl[i])
				t.Errorf("report %d during: %s", i, gl[i])
			}
		}
		t.FailNow()
	}
	// Its UPI money still waits in the clearing account: a settlement may take it, once.
	var cashAccID string
	if err := w.pool.QueryRow(context.Background(), `SELECT cash_account_id::text FROM pump_branches WHERE company_id = $1`, w.co).Scan(&cashAccID); err != nil {
		t.Fatal(err)
	}
	var sets struct {
		Pending []struct{ Mode, Outstanding string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/settlements?branch="+br+"&from="+today+"&to="+today, nil), &sets); err != nil {
		t.Fatal(err)
	}
	for _, p := range sets.Pending {
		if p.Mode == "upi" && p.Outstanding != "100.00" {
			t.Fatalf("UPI outstanding while the shift is in correction: %+v", sets.Pending)
		}
	}
	set0 := w.field(w.must(201, "POST", base+"/settlements", map[string]any{"branchId": br, "day": today, "mode": "upi", "toAccountId": cashAccID, "gross": "100", "reference": "UPI-SET-C0"}), "id")
	if st, b := w.call("POST", base+"/settlements", map[string]any{"branchId": br, "day": today, "mode": "upi", "toAccountId": cashAccID, "gross": "100", "reference": "UPI-SET-C0B"}); st != 422 {
		t.Fatalf("second settlement of the same UPI money: %d %s", st, b)
	}
	w.must(204, "POST", base+"/settlements/"+set0+"/reverse", map[string]any{"reason": "Synthetic check only"})
	if st, b := w.call("POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Again"}); st != 409 || !strings.Contains(string(b), "already open for correction") {
		t.Fatalf("reopen twice: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "91", "from": time.Now().Add(-time.Minute).Format(time.RFC3339)}); st != 422 || !strings.Contains(string(b), "after the last closed shift") {
		t.Fatalf("rate into a shift in correction: %d %s", st, b)
	}
	// 10 L to 15 L on customer slip c-2 waits on C-AMEND-1: refused before anything changes.
	slips[1]["litres"] = "15"
	body["version"], body["slips"] = v.Version, slips
	body["resolutions"] = []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "75", "rate": "90", "reason": "Walk-in sales"}}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 409 || !strings.Contains(string(b), "C-AMEND-1") {
		t.Fatalf("posted sale change in correction: %d %s", st, b)
	}
	if vouchers() != first || posted(`SELECT count(*) FROM pump_credit_slips WHERE shift_id = '`+sh+`' AND slip_no = 'c-2' AND litres = 10`) != 1 {
		t.Fatal("a refused correction changed the shift")
	}
	// A form saved before the reopen (an older version) is refused too.
	body["version"] = v.Version - 1
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 409 || !strings.Contains(string(b), "Someone else saved") {
		t.Fatalf("stale form during correction: %d %s", st, b)
	}
	// What touches no posting is corrected: the declared total's reason.
	w.must(200, "PUT", base+"/shifts/"+sh+"/declared", map[string]any{"version": shiftVersion(t, w, base, sh), "totals": []map[string]any{{"field": "nozzle_sale", "amount": "9000", "reason": "Sheet rechecked by the manager"}}})
	w.must(200, "POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh))
	load()
	if v.Status != "closed" || v.State != "Reclosed" || v.CorrectionRound != 1 || v.Corrections[0].After == nil {
		t.Fatalf("reclosed shift: %+v", v)
	}
	// The reclose posted nothing: the same vouchers, one live shift journal, stock and ledger as before.
	if vouchers() != first {
		t.Fatal("the reclose changed the posted vouchers")
	}
	if got := reports(); got != posted0 {
		t.Fatal("posted reports changed after the reclose")
	}
	stock("4900")
	balanced("after the reclose")
	changes, _ := v.Corrections[0].After["changes"].([]any)
	has := func(section, action, field, to string) bool {
		for _, c := range changes {
			m := c.(map[string]any)
			if m["section"] != section || m["action"] != action {
				continue
			}
			if f, ok := m["fields"].(map[string]any)[field].([]any); ok && fmt.Sprint(f[1]) == to {
				return true
			}
		}
		return false
	}
	if !has("declared", "changed", "reason", "Sheet rechecked by the manager") {
		t.Fatalf("the round's record does not show the declared reason: %v", changes)
	}
	for _, c := range changes {
		if m := c.(map[string]any); m["section"] != "declared" {
			t.Fatalf("the round's record shows a change that was not made: %v", m)
		}
	}
	if posted(`SELECT count(*) FROM audit_log WHERE action IN ('pump.shift_reopened', 'pump.shift_reclosed') AND entity_id = '`+sh+`'`) != 2 {
		t.Fatal("audit trail of the correction")
	}
	// A settlement and a reopen at once: both go through, the settlement posts once and the reopen
	// cancels nothing it took.
	done := make(chan int, 2)
	go func() {
		st, _ := w.call("POST", base+"/settlements", map[string]any{"branchId": br, "day": today, "mode": "upi", "toAccountId": cashAccID, "gross": "100", "reference": "UPI-SET-C1"})
		done <- st
	}()
	go func() {
		st, _ := w.call("POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Check the UPI line"})
		done <- st
	}()
	if a, b := <-done, <-done; a+b != 201+200 {
		t.Fatalf("settlement and reopen at once: %d %d", a, b)
	}
	if posted(`SELECT count(*) FROM pump_settlements WHERE reference = 'UPI-SET-C1' AND reversed_at IS NULL`) != 1 ||
		posted(`SELECT count(*) FROM payments p JOIN pump_tenders t ON t.payment_id = p.id WHERE t.shift_id = '`+sh+`' AND t.mode = 'upi' AND p.status = 'posted'`) != 1 {
		t.Fatal("settlement or the shift's UPI receipt after both at once")
	}
	// The second round's record names the same original journal as the first round's.
	load()
	if len(v.Corrections) != 2 || fmt.Sprint(v.Corrections[1].Before["journals"]) != fmt.Sprint(v.Corrections[0].Before["journals"]) ||
		len(v.Corrections[1].Before["journals"].([]any)) != 1 {
		t.Fatalf("original journal across rounds: %v / %v", v.Corrections[0].Before["journals"], v.Corrections[1].Before["journals"])
	}
	w.must(200, "POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh))
	if got := reports(); !strings.Contains(got, "Shift cash lines") {
		t.Fatal("the voucher list lost the shift's journal after two rounds")
	}
	balanced("after the settlement and the second round")

	// A new shift and the reopen of the shift before it at once (Rajan, 31 Dec 2026: an earlier shift is
	// corrected too, money only): both go through, the new shift opens from shift 1's closing meters,
	// which cannot change while shift 1 is in correction.
	done2 := make(chan string, 2)
	go func() {
		st, b := w.call("POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"})
		done2 <- fmt.Sprintf("open %d %s", st, b)
	}()
	go func() {
		st, b := w.call("POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Third look at the tea expense"})
		done2 <- fmt.Sprintf("reopen %d %s", st, b)
	}()
	r1, r2 := <-done2, <-done2
	opened := strings.HasPrefix(r1, "open 201") || strings.HasPrefix(r2, "open 201")
	refused := strings.Contains(r1+r2, "open 409") && strings.Contains(r1+r2, "Close the open shift")
	if !(strings.HasPrefix(r1, "reopen 200") || strings.HasPrefix(r2, "reopen 200")) || opened == refused {
		t.Fatalf("new shift and reopen at once: %s | %s", r1, r2)
	}
	// Whichever came first, one shift is active at a time: if the reopen won, the new shift opens after
	// the reclose, from the same closing meters.
	if !opened {
		w.must(200, "POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh))
		w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"})
		w.must(200, "POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Third look at the tea expense"})
	}
	var sh2 string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM pump_shifts WHERE day_id = $1 AND shift_no = 2`, day).Scan(&sh2); err != nil {
		t.Fatal(err)
	}
	if posted(`SELECT count(*) FROM pump_readings WHERE shift_id = '`+sh2+`' AND opening = 1100`) != 1 {
		t.Fatal("the new shift did not open from shift 1's closing")
	}
	load()
	if !v.MetersLocked || v.Status != "correction" {
		t.Fatalf("shift 1 in correction with a shift after it does not lock its meters: %+v", v)
	}
	if st, b := w.call("PUT", base+"/shifts/"+sh, body); st != 409 {
		t.Fatalf("change to the earlier shift in correction: %d %s", st, b)
	}
	w.must(200, "POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh))
	var v2 struct{ Version int }
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh2, nil), &v2); err != nil {
		t.Fatal(err)
	}
	w.must(200, "PUT", base+"/shifts/"+sh2, map[string]any{"version": v2.Version, "readings": []map[string]any{{"nozzleId": nozzle, "closing": "1100", "operator": "Synthetic salesman B"}}, "countedCash": "0"})
	w.must(200, "POST", base+"/shifts/"+sh2+"/close", closeBody(t, w, base, sh2))
	if vouchers() != first {
		t.Fatal("the earlier shift's correction changed its posted vouchers")
	}
	stock("4900")
	balanced("after the earlier shift's correction")
}
