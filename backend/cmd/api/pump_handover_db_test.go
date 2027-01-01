//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/tax"
)

// TestPumpHandoverEligibility is the correction follow-up's cash handover proof on synthetic data.
// The day summary lists every shift with its state but totals only posted shifts (closed, or a
// retained correction whose postings stand), once, with open shifts apart and reversed or recovery
// shifts in neither, reconciled to the register and the settlement. Accepting, naming the employee
// and resolving are checked against the day and shift at the time of the write: a closed day, a
// reversed shift or one needing recovery is refused and posts nothing. A count of 100 and 100.00
// agree; a shortage is recovered from the employee chosen (or named later by another manager, never
// inferred from a name) with one journal, and a retry posts none.
func TestPumpHandoverEligibility(t *testing.T) {
	w := newBillingWorld(t, "pump")
	ctx := context.Background()
	base := w.base + "/pump"
	br := w.br.String()
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	approve := func(path string) {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal(w.must(200, "GET", path, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(200, "POST", path+"/approve", map[string]any{"version": doc["version"]})
	}
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": br, "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": hsd, "quantity": "5000", "rate": "85"}}}), "id")
	approve(w.base + "/inventory/adjustments/" + adj)
	tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank", "itemId": hsd, "capacity": "15000"}), "id")
	noz := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": tank}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})
	cust := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	w.must(200, "GET", w.base+"/finance/accounts", nil)
	acc := func(key string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = $2`, w.co, key).Scan(&id); err != nil {
			t.Fatal(key, err)
		}
		return id
	}
	cashAcc, bankAcc := acc("cash"), acc("bank")
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cust, "cashAccountId": cashAcc, "bankAccountId": bankAcc})
	w.must(204, "PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Cash", "kind": "cash", "payment": true}, {"name": "PhonePe Received", "kind": "upi", "payment": true}}})
	emp := uuid.New()
	w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'E001', 'Synthetic salesman', '2020-04-01', (SELECT id FROM users ORDER BY created_at LIMIT 1))`, emp, w.co, w.br)
	other := secondPumpUser(t, w) // the day manager
	var mgr string
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM users WHERE email = 'checker.pump@example.invalid'`).Scan(&mgr); err != nil {
		t.Fatal(err)
	}
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 5)), "id")

	// save puts a shift's sale in: litres from the meters at ₹90, the UPI ₹100 and the rest cash.
	save := func(sh, closing, litres string, openings map[string]string) {
		t.Helper()
		var v struct{ Version int }
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
			t.Fatal(err)
		}
		amt := map[string]string{"100": "8900", "50": "4400", "40": "3500", "20": "1700"}[litres]
		w.must(200, "PUT", base+"/shifts/"+sh, map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": noz, "closing": closing, "operator": "Synthetic salesman"}},
			"allocations": []map[string]any{{"tankId": tank, "litres": litres}},
			"tenders":     []map[string]any{{"mode": "cash", "amount": amt, "salesman": "Synthetic salesman"}, {"mode": "upi", "amount": "100", "reference": "UPI " + sh[:4], "salesman": "Synthetic salesman"}},
			"countedCash": amt, "resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": litres, "rate": "90", "reason": "Walk-in sales"}}})
		w.must(204, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": amt, "counted": amt})
	}
	open := func(openings map[string]string) string {
		body := map[string]any{"openingCash": "0", "supervisorId": pumpSup(t, w)}
		if openings != nil {
			body["openings"] = openings
		}
		return w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", body), "id")
	}
	s1 := open(map[string]string{noz: "0"})
	save(s1, "100", "100", nil)
	w.must(200, "POST", base+"/shifts/"+s1+"/close", closeBody(t, w, base, s1))
	s2 := open(nil)
	save(s2, "150", "50", nil)
	w.must(200, "POST", base+"/shifts/"+s2+"/close", closeBody(t, w, base, s2))
	w.must(200, "POST", base+"/shifts/"+s2+"/reverse", map[string]any{"reason": "Closing meter typed as 150, it read 140"})
	s3 := open(nil) // the replacement, from shift 1's 100
	save(s3, "140", "40", nil)
	w.must(200, "POST", base+"/shifts/"+s3+"/close", closeBody(t, w, base, s3))
	s4 := open(nil)
	save(s4, "160", "20", nil) // open: saved, not closed

	type line struct {
		No             int
		Status, Counts string
		Litres         string
	}
	type tot struct{ Litres, Tendered, Cash, Counted, Accepted string }
	var sum struct {
		Shifts             []line
		Totals, OpenTotals tot
	}
	summary := func() {
		t.Helper()
		if err := json.Unmarshal(w.must(200, "GET", base+"/days/"+day+"/summary", nil), &sum); err != nil {
			t.Fatal(err)
		}
	}
	counts := func() string {
		var b []string
		for _, s := range sum.Shifts {
			b = append(b, s.Status+":"+s.Counts)
		}
		return strings.Join(b, ",")
	}
	summary()
	if c := counts(); c != "closed:posted,reversed:none,closed:posted,open:open" {
		t.Fatalf("summary counts: %s", c)
	}
	if sum.Totals.Litres != "140" || sum.Totals.Tendered != "12600.00" || sum.Totals.Cash != "12400.00" || sum.OpenTotals.Litres != "20" || sum.OpenTotals.Tendered != "1800.00" {
		t.Fatalf("summary totals: %+v open %+v", sum.Totals, sum.OpenTotals)
	}
	// The register and the settlement count the same shifts: report tenders and tank litres, and the
	// UPI waiting for settlement.
	register := func() (litres, tendered, upi string) {
		t.Helper()
		var rep struct {
			Tanks   []struct{ Litres string }
			Tenders []struct{ Mode, Amount string }
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/report?branch="+br+"&from="+today+"&to="+today, nil), &rep); err != nil {
			t.Fatal(err)
		}
		var l, tn int64
		for _, x := range rep.Tanks {
			l += mustFixed(t, x.Litres, 3)
		}
		for _, x := range rep.Tenders {
			tn += mustFixed(t, x.Amount, 2)
		}
		var sets struct {
			Pending []struct{ Mode, Tendered string }
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/settlements?branch="+br+"&from="+today+"&to="+today, nil), &sets); err != nil {
			t.Fatal(err)
		}
		for _, p := range sets.Pending {
			if p.Mode == "upi" {
				upi = p.Tendered
			}
		}
		return tax.FormatFixed(l, 3), tax.FormatFixed(tn, 2), upi
	}
	reconcile := func(when string) {
		t.Helper()
		l, tn, upi := register()
		if mustFixed(t, l, 3) != mustFixed(t, sum.Totals.Litres, 3) || mustFixed(t, tn, 2) != mustFixed(t, sum.Totals.Tendered, 2) ||
			mustFixed(t, upi, 2) != mustFixed(t, sum.Totals.Tendered, 2)-mustFixed(t, sum.Totals.Cash, 2) {
			t.Fatalf("%s: summary %+v against register litres %s, tenders %s, UPI %s", when, sum.Totals, l, tn, upi)
		}
	}
	reconcile("with a reversed and an open shift")

	// Shift 4 closes, its cash goes to the day manager, and it is reopened: a retained correction,
	// counted once.
	w.must(200, "POST", base+"/shifts/"+s4+"/close", closeBody(t, w, base, s4))
	h4 := w.field(w.must(201, "POST", base+"/shifts/"+s4+"/cash-handovers/day", map[string]any{"amount": "1700", "toUserId": mgr}), "id")
	// The day manager accepts (1700.00 agrees with 1700) while the shift is reopened: both go through,
	// in either order, and the cash is accepted once.
	var racing sync.WaitGroup
	var acc4, re4 int
	racing.Add(2)
	go func() {
		defer racing.Done()
		acc4, _ = other("POST", base+"/cash-handovers/"+h4+"/accept", map[string]any{"counted": "1700.00"})
	}()
	go func() {
		defer racing.Done()
		re4, _ = w.call("POST", base+"/shifts/"+s4+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	}()
	racing.Wait()
	if acc4 != 204 || re4 != 200 || w.count(`SELECT count(*) FROM pump_cash_handovers WHERE id = '`+h4+`' AND accepted_at IS NOT NULL AND difference = 0`) != 1 {
		t.Fatalf("accept and reopen at once: %d %d", acc4, re4)
	}
	summary()
	if c := counts(); c != "closed:posted,reversed:none,closed:posted,correction:posted" || sum.Totals.Litres != "160" || sum.Totals.Tendered != "14400.00" {
		t.Fatalf("with a retained correction: %s %+v", c, sum.Totals)
	}
	reconcile("with a retained correction")

	// Shift 3's cash: the day manager counts ₹100 short and names a person, not an employee.
	h3 := w.field(w.must(201, "POST", base+"/shifts/"+s3+"/cash-handovers/day", map[string]any{"amount": "3500", "toUserId": mgr}), "id")
	if st, b := other("POST", base+"/cash-handovers/"+h3+"/accept", map[string]any{"counted": "3400", "note": "₹100 short in the bundle", "responsible": "Synthetic salesman"}); st != 204 {
		t.Fatalf("accept short by name: %d %s", st, b)
	}
	journals := func() int {
		return w.count(`SELECT count(*) FROM journal_entries WHERE source = 'pump.cashdiff' AND company_id = '` + w.co.String() + `'`)
	}
	if st, b := w.call("POST", base+"/cash-handovers/"+h3+"/resolve", map[string]any{"resolution": "recover", "note": "Recover from salary"}); st != 422 || !strings.Contains(string(b), "Name the employee") {
		t.Fatalf("recover with a name only: %d %s", st, b)
	}
	if st, b := other("POST", base+"/cash-handovers/"+h3+"/responsible", map[string]any{"employeeId": emp.String(), "note": "He ran nozzle 1"}); st != 403 {
		t.Fatalf("employee named by the manager who counted: %d %s", st, b)
	}
	w.must(204, "POST", base+"/cash-handovers/"+h3+"/responsible", map[string]any{"employeeId": emp.String(), "note": "E001 ran nozzle 1 on shift 3"})
	if st, b := w.call("POST", base+"/cash-handovers/"+h3+"/responsible", map[string]any{"employeeId": emp.String(), "note": "Again"}); st != 409 {
		t.Fatalf("employee named twice: %d %s", st, b)
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE action = 'pump.cash_difference_employee_named'`); n != 1 {
		t.Fatalf("naming the employee audited %d times", n)
	}
	w.must(204, "POST", base+"/cash-handovers/"+h3+"/resolve", map[string]any{"resolution": "recover", "note": "Recover ₹100 from E001's salary"})
	if st, _ := w.call("POST", base+"/cash-handovers/"+h3+"/resolve", map[string]any{"resolution": "recover", "note": "Again"}); st != 409 || journals() != 1 {
		t.Fatalf("retry of a resolve: %d, %d journals", st, journals())
	}
	if n := w.count(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE j.source = 'pump.cashdiff' AND a.system_key = 'salary_advances' AND l.debit = 100`); n != 1 {
		t.Fatal("the shortage is not under Salary advances")
	}

	// Ineligible writes post nothing: a closed day, a reversed shift, a shift needing recovery.
	h1 := w.field(w.must(201, "POST", base+"/shifts/"+s1+"/cash-handovers/day", map[string]any{"amount": "8900", "toUserId": mgr}), "id")
	w.run(`UPDATE pump_days SET status = 'closed', closed_by = (SELECT id FROM users ORDER BY created_at LIMIT 1), closed_at = now() WHERE id = $1`, day)
	if st, b := other("POST", base+"/cash-handovers/"+h1+"/accept", map[string]any{"counted": "8900"}); st != 409 || !strings.Contains(string(b), "day_closed") {
		t.Fatalf("accept on a closed day: %d %s", st, b)
	}
	w.run(`UPDATE pump_days SET status = 'open', closed_by = NULL, closed_at = NULL WHERE id = $1`, day)
	h2 := uuid.New()
	w.run(`INSERT INTO pump_cash_handovers (id, company_id, shift_id, stage, from_name, from_user, to_user, amount) SELECT $1, $2, $3, 'day', 'Synthetic', id, $4, 4400 FROM users ORDER BY created_at LIMIT 1`, h2, w.co, s2, mgr)
	if st, b := other("POST", base+"/cash-handovers/"+h2.String()+"/accept", map[string]any{"counted": "4300", "note": "Short", "employeeId": emp.String()}); st != 409 || !strings.Contains(string(b), "shift_reversed") {
		t.Fatalf("accept on a reversed shift: %d %s", st, b)
	}
	// Shift 4's accepted cash, counted ₹100 short later (a historical row), then the shift reads recovery.
	w.run(`UPDATE pump_cash_handovers SET counted = 1600, note = 'Short', responsible_employee_id = $2 WHERE id = $1`, h4, emp)
	w.run(`UPDATE pump_shift_corrections SET before = before - 'vouchersKept' WHERE shift_id = $1`, s4)
	w.run(`UPDATE pump_shifts SET status = 'correction' WHERE id = $1`, s4)
	if n := w.count(`SELECT count(*) FROM pump_shifts WHERE id = '` + s4 + `' AND status = 'recovery'`); n != 1 {
		t.Fatal("shift 4 is not in recovery")
	}
	if st, b := w.call("POST", base+"/cash-handovers/"+h4+"/resolve", map[string]any{"resolution": "recover", "note": "Recover"}); st != 409 || !strings.Contains(string(b), "recovery_required") || journals() != 1 {
		t.Fatalf("resolve on a shift in recovery: %d %s, %d journals", st, b, journals())
	}
	w.run(`UPDATE pump_cash_handovers SET counted = NULL, accepted_at = NULL, note = NULL, responsible_employee_id = NULL WHERE id = $1`, h4)
	if st, b := other("POST", base+"/cash-handovers/"+h4+"/accept", map[string]any{"counted": "1700"}); st != 409 || !strings.Contains(string(b), "recovery_required") {
		t.Fatalf("accept on a shift in recovery: %d %s", st, b)
	}
	summary()
	if c := counts(); c != "closed:posted,reversed:none,closed:posted,recovery:none" || sum.Totals.Litres != "140" {
		t.Fatalf("with a shift in recovery: %s %+v", c, sum.Totals)
	}
	reconcile("with a shift in recovery")

	// Accept racing a day close: one outcome or the other, never half.
	var wg sync.WaitGroup
	var accd, cls int
	wg.Add(2)
	go func() {
		defer wg.Done()
		accd, _ = other("POST", base+"/cash-handovers/"+h1+"/accept", map[string]any{"counted": "8900"})
	}()
	go func() { defer wg.Done(); cls, _ = w.call("POST", base+"/days/"+day+"/close", nil) }()
	wg.Wait()
	if accd >= 500 || cls >= 500 || cls == 200 {
		t.Fatalf("accept and day close at once: %d %d", accd, cls)
	}
	if n := w.count(`SELECT count(*) FROM pump_cash_handovers WHERE id = '` + h1 + `' AND accepted_at IS NOT NULL`); (accd == 204) != (n == 1) {
		t.Fatalf("accept answered %d, accepted rows %d", accd, n)
	}
}

func mustFixed(t *testing.T, v string, places int) int64 {
	t.Helper()
	n, err := tax.ParseFixed(v, places)
	if err != nil {
		t.Fatalf("%q: %v", v, err)
	}
	return n
}
