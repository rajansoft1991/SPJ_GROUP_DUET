package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestPumpDayCorrection: the Day-level screens in Correction Mode (Rajan's yes of 31 Dec 2026), on
// synthetic data. A closed day reopens for correction with a reason when it is the latest; its Day
// Start header and MIS are corrected with their previous values audited; no new shift opens on it;
// its latest shift reopens though the day manager had taken its cash (the handover is kept in the
// round's record and made again); the day closes again with the usual checks; its history keeps the
// day before and after; a later day stops another reopen.
func TestPumpDayCorrection(t *testing.T) {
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
	w.must(200, "GET", w.base+"/finance/accounts", nil)
	var cashAcc, bankAcc string
	if err := w.pool.QueryRow(ctx, `SELECT (SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'cash'), (SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'bank')`, w.co).Scan(&cashAcc, &bankAcc); err != nil {
		t.Fatal(err)
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc, "bankAccountId": bankAcc})
	other := secondPumpUser(t, w)
	var dayMgr string
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM users WHERE email = 'checker.pump@example.invalid'`).Scan(&dayMgr); err != nil {
		t.Fatal(err)
	}

	// One shift: 100 L at ₹90, all cash.
	dayBody := pumpDayBody(t, w, br, today, 1)
	day := w.field(w.must(201, "POST", base+"/days", dayBody), "id")
	w.must(204, "PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "1000"}}})
	if st, b := w.call("POST", base+"/days/"+day+"/reopen", map[string]any{"reason": "Too early"}); st != 409 || !strings.Contains(string(b), "still open") {
		t.Fatalf("reopen an open day: %d %s", st, b)
	}
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	var v struct{ Version int }
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": nozzle, "closing": "1100", "operator": "Synthetic salesman A"}},
		"allocations": []map[string]any{{"tankId": tank, "litres": "100"}},
		"resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "100", "rate": "90", "reason": "Walk-in sales"}},
		"tenders":     []map[string]any{{"mode": "cash", "amount": "9000", "salesman": "Synthetic salesman A"}}, "countedCash": "9000"}
	w.must(200, "PUT", base+"/shifts/"+sh, body)
	w.must(204, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman A", "amount": "9000", "counted": "9000"})
	w.must(200, "POST", base+"/shifts/"+sh+"/close", nil)
	// The day closes on its closing dip, density, measure check and the day manager's count.
	closeDay := func() {
		t.Helper()
		w.must(201, "POST", base+"/dips", map[string]any{"tankId": tank, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "4900"})
		h := w.field(w.must(201, "POST", base+"/shifts/"+sh+"/cash-handovers/day", map[string]any{"amount": "9000", "toUserId": dayMgr}), "id")
		if st, b := other("POST", base+"/cash-handovers/"+h+"/accept", map[string]any{"counted": "9000"}); st != 204 {
			t.Fatalf("accept the cash: %d %s", st, b)
		}
		w.must(204, "POST", base+"/days/"+day+"/close", nil)
	}
	w.must(201, "POST", base+"/densities", map[string]any{"tankId": tank, "day": today, "observed": "830.0", "temperature": "30.0", "at15": "840.0"})
	w.must(201, "POST", base+"/measure-checks", map[string]any{"nozzleId": nozzle, "measuredMl": 5005})
	closeDay()

	type dayHist struct {
		Status, State   string
		CorrectionRound int
		Corrections     []struct {
			Round         int
			Reason        string
			Before, After map[string]any
		}
	}
	var hist dayHist
	load := func() {
		t.Helper()
		hist = dayHist{}
		if err := json.Unmarshal(w.must(200, "GET", base+"/days/"+day+"/corrections", nil), &hist); err != nil {
			t.Fatal(err)
		}
	}
	load()
	if hist.State != "Closed" || len(hist.Corrections) != 0 {
		t.Fatalf("closed day: %+v", hist)
	}
	// Level 1 and 2: a closed day's screens are locked until it is reopened.
	if st, b := w.call("PUT", base+"/days/"+day+"/mis", map[string]any{"narration": "Late note"}); st != 409 || !strings.Contains(string(b), "reopen it for correction") {
		t.Fatalf("MIS on a closed day: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/days/"+day+"/tanks", map[string]any{"lines": []map[string]any{{"tankId": tank, "manualStock": "5000"}}}); st != 409 || !strings.Contains(string(b), "reopen it for correction") {
		t.Fatalf("tank position on a closed day: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "1000"}}}); st != 409 || !strings.Contains(string(b), "reopen it for correction") {
		t.Fatalf("meter reading on a closed day: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Wrong salesman"}); st != 409 || !strings.Contains(string(b), "reopen the day") {
		t.Fatalf("shift reopen on a closed day: %d %s", st, b)
	}
	// Level 4: reopen the day.
	if st, b := w.call("POST", base+"/days/"+day+"/reopen", map[string]any{"reason": "x"}); st != 422 || !strings.Contains(string(b), "3 to 250") {
		t.Fatalf("day reopen without a reason: %d %s", st, b)
	}
	// A day in closed books is not reopened, and is left closed.
	if _, err := w.pool.Exec(ctx, `INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
		VALUES (gen_random_uuid(), $1, 'TEST', $2::date - 1, $2::date, 0, (SELECT id FROM users LIMIT 1))`, w.co, today); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", base+"/days/"+day+"/reopen", map[string]any{"reason": "Day manager was named wrong"}); st != 409 || !strings.Contains(string(b), "books closed up to") {
		t.Fatalf("reopen of a day in closed books: %d %s", st, b)
	}
	if n := w.count(`SELECT count(*) FROM pump_days WHERE id = '` + day + `' AND status = 'closed' AND correction_round = 0`); n != 1 {
		t.Fatal("a refused day reopen changed the day")
	}
	if _, err := w.pool.Exec(ctx, `DELETE FROM fiscal_closings WHERE company_id = $1 AND fiscal_year = 'TEST'`, w.co); err != nil {
		t.Fatal(err)
	}
	w.must(200, "POST", base+"/days/"+day+"/reopen", map[string]any{"reason": "Day manager was named wrong"})
	load()
	if hist.State != "Correction" || hist.CorrectionRound != 1 || len(hist.Corrections) != 1 || hist.Corrections[0].Before["manager"] == nil || hist.Corrections[0].After != nil {
		t.Fatalf("reopened day: %+v", hist)
	}
	if st, b := w.call("POST", base+"/days/"+day+"/reopen", map[string]any{"reason": "Again"}); st != 409 || !strings.Contains(string(b), "already open for correction") {
		t.Fatalf("day reopen twice: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}); st != 409 || !strings.Contains(string(b), "opens no new shift") {
		t.Fatalf("new shift on a day in correction: %d %s", st, b)
	}
	// Correct the Day Start header: another manager; the shift count stays.
	mgr2 := uuid.NewString()
	w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by)
		VALUES ($1, $2, $3, 'DM02', 'Synthetic day manager two', '2020-04-01', (SELECT id FROM users ORDER BY created_at LIMIT 1))`, mgr2, w.co, w.br)
	dayBody["managerId"] = mgr2
	dayBody["shifts"] = 2
	if st, b := w.call("PUT", base+"/days/"+day, dayBody); st != 422 || !strings.Contains(string(b), "opens no new shift") {
		t.Fatalf("more shifts on a day in correction: %d %s", st, b)
	}
	dayBody["shifts"] = 1
	w.must(204, "PUT", base+"/days/"+day, dayBody)
	w.must(204, "PUT", base+"/days/"+day+"/mis", map[string]any{"narration": "Corrected manager", "remark": "Synthetic"})
	// Meter openings belong to the shift once it has opened, in correction too.
	if st, b := w.call("PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "1000"}}}); st != 409 || !strings.Contains(string(b), "readings are on the shift") {
		t.Fatalf("meter reading on a day in correction: %d %s", st, b)
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE entity_id = '` + day + `' AND action = 'pump.day_updated' AND details->'previous'->>'managerId' IS NOT NULL AND details->>'status' = 'correction'`); n != 1 {
		t.Fatal("day header correction without its previous values in the audit")
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE entity_id = '` + day + `' AND action = 'pump.mis_saved' AND details->>'narration' = 'Corrected manager'`); n != 1 {
		t.Fatal("MIS correction not audited")
	}
	// The latest shift reopens though the day manager had taken its cash; that handover is kept in the
	// round's record and the cash is handed over again after the reclose.
	w.must(200, "POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Salesman name spelt wrong"})
	if n := w.count(`SELECT count(*) FROM pump_cash_handovers WHERE shift_id = '` + sh + `' AND stage = 'day'`); n != 0 {
		t.Fatal("the day handover stays on the reopened shift")
	}
	if n := w.count(`SELECT count(*) FROM pump_shift_corrections WHERE shift_id = '` + sh + `' AND before->>'cashAccepted' = 'true' AND jsonb_array_length(before->'dayHandover') = 1`); n != 1 {
		t.Fatal("the shift's correction round does not keep the day handover")
	}
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "still open") {
		t.Fatalf("day close with a shift in correction: %d %s", st, b)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
		t.Fatal(err)
	}
	body["version"] = v.Version
	body["readings"] = []map[string]any{{"nozzleId": nozzle, "closing": "1100", "operator": "Synthetic salesman A"}}
	w.must(200, "PUT", base+"/shifts/"+sh, body)
	w.must(200, "POST", base+"/shifts/"+sh+"/close", nil)
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "closing dip of tank T1") {
		t.Fatalf("day reclose without a dip after the reclosed shift: %d %s", st, b)
	}
	w.must(201, "POST", base+"/dips", map[string]any{"tankId": tank, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "4900"})
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "not accepted the cash of shift 1") {
		t.Fatalf("day reclose before the cash is counted again: %d %s", st, b)
	}
	closeDay()
	load()
	if hist.State != "Reclosed" || hist.Corrections[0].After == nil || hist.Corrections[0].After["manager"] != "Synthetic day manager two" || hist.Corrections[0].Before["manager"] == "Synthetic day manager two" {
		t.Fatalf("reclosed day: %+v", hist)
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE entity_id = '` + day + `' AND action IN ('pump.day_reopened', 'pump.day_reclosed')`); n != 2 {
		t.Fatal("day reopen and reclose audit")
	}
	// Ledger balanced, one summary invoice posted, stock out once.
	if n := w.count(`SELECT count(*) FROM (SELECT sum(debit) - sum(credit) AS d FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id WHERE j.company_id = '` + w.co.String() + `') x WHERE d <> 0`); n != 0 {
		t.Fatal("ledger not balanced after the day correction")
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `' AND status = 'posted' AND reference LIKE 'Fuel station%'`); n != 1 {
		t.Fatalf("%d posted summary invoices, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM (SELECT sum(qty) AS q FROM stock_moves WHERE company_id = '` + w.co.String() + `' AND item_id = '` + hsd + `') x WHERE q = 4900`); n != 1 {
		t.Fatal("stock after the day correction is not 4,900 L")
	}
	// A later day stops another reopen.
	w.run(`INSERT INTO pump_days (company_id, branch_id, day) VALUES ($1, $2, $3::date + 1)`, w.co, w.br, today)
	if st, b := w.call("POST", base+"/days/"+day+"/reopen", map[string]any{"reason": "One more change"}); st != 409 || !strings.Contains(string(b), "started after this one") {
		t.Fatalf("day reopen under a later day: %d %s", st, b)
	}
}
