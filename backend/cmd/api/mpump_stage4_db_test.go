package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestMovingPumpStage4: Final Reconciliation, shift close posting through the shared engines by Rajan's
// six rules, day close, and Day and Shift Correction Mode, on synthetic data.
func TestMovingPumpStage4(t *testing.T) {
	m := newMPWorld(t)
	w := m.w
	m.setupMasters(t)
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	var acc string
	if err := w.pool.QueryRow(t.Context(), `SELECT id::text FROM accounts WHERE company_id = $1 ORDER BY code LIMIT 1`, w.co).Scan(&acc); err != nil {
		t.Fatal(err)
	}
	q := "?branch=" + m.br
	w.must(200, "POST", m.base+"/mops/standard"+q, nil)
	var ms struct{ Mops []struct{ ID, Name string } }
	json.Unmarshal(w.must(200, "GET", m.base+"/money-masters"+q, nil), &ms)
	mop := map[string]string{}
	for _, x := range ms.Mops {
		mop[x.Name] = x.ID
	}
	cust := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": code, "name": name, "stateCode": "27",
			"address": map[string]string{"line1": "Site", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 15}), "id")
	}
	credit, cash := cust("SITE4", "Synthetic credit site"), cust("CASH4", "Synthetic cash party")
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000"})
	day := w.field(w.must(201, "POST", m.base+"/days", m.dayBody(today, 1)), "id")
	w.must(204, "PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}, {"unitId": m.tankerB, "opening": "500"}, {"unitId": m.fleetMeter, "opening": "0"}}})
	sh := w.field(w.must(201, "POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}), "id")
	version := func() int {
		var s struct{ Version int }
		json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s)
		return s.Version
	}
	w.must(200, "PUT", m.base+"/shifts/"+sh+"/tankers", map[string]any{"version": version(), "lines": []map[string]any{
		{"unitId": m.tankerA, "closing": "1112", "driverId": m.drvr}, {"unitId": m.tankerB, "closing": "500"}, {"unitId": m.fleetMeter, "closing": "0"}}})
	line := func(body map[string]any) string {
		t.Helper()
		return w.field(w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", body), "id")
	}
	// 100 L to the credit site at ₹100 actual, billed ₹110; a 5 L flush; 5 L to the cash party; 2 L to the driver.
	line(map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1000", "closing": "1100", "category": "customer", "partyId": credit, "vehicleNo": "XX01ZZ4001",
		"rateType": "day", "billedRateType": "manual", "billedRate": "110"})
	line(map[string]any{"kind": "test", "unitId": m.tankerA, "opening": "1100", "closing": "1105", "disposal": "flush"})
	line(map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1105", "closing": "1110", "category": "customer", "partyId": cash, "vehicleNo": "XX01ZZ4002", "rateType": "day", "billedRateType": "day"})
	line(map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1110", "closing": "1112", "category": "driver", "partyId": m.drvr, "vehicleNo": "XX01ZZ4003", "rateType": "day", "billedRateType": "day"})
	type recDoc struct {
		Blockers    []string
		Missing     []string
		Unaccounted string
		Postings    []struct {
			Round      int
			Kind       string
			DocNo      *string
			ReversedAt *string
		}
		Corrections []struct{ Round int }
	}
	rec := func() recDoc {
		var r recDoc
		if err := json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/reconciliation", nil), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	closeIt := func() (int, []byte) {
		return w.call("POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()})
	}
	// Before the accounts are set, the close names them.
	if r := rec(); len(r.Missing) == 0 || len(r.Blockers) == 0 {
		t.Fatalf("reconciliation before accounts: %+v", r)
	}
	if st, b := closeIt(); st != 409 || !strings.Contains(string(b), "money masters") {
		t.Fatalf("close before accounts: %d %s", st, b)
	}
	w.must(204, "PUT", m.base+"/branches/"+m.br+"/accounts", map[string]any{"fleetAccountId": acc, "ownCardAccountId": acc, "rateDiffAccountId": acc, "shortageAccountId": acc,
		"excessAccountId": acc, "flushAccountId": acc, "tdsAccountId": acc, "customerId": cash, "cashAccountId": acc, "bankAccountId": acc})
	// The cash party's ₹500 is not accounted for yet (the driver's ₹200 moves to salary advances).
	if r := rec(); r.Unaccounted != "500.00" {
		t.Fatalf("unaccounted: %+v", r)
	}
	if st, b := closeIt(); st != 409 || !strings.Contains(string(b), "₹500.00 of the Net Sale is not accounted for") {
		t.Fatalf("close before the money: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/shifts/"+sh+"/entries", map[string]any{"kind": "mop", "mopId": mop["Cash"], "amount": "400"})
	w.must(201, "POST", m.base+"/shifts/"+sh+"/entries", map[string]any{"kind": "dsm_shortage", "category": "driver", "partyId": m.drvr, "amount": "100"})
	if r := rec(); r.Unaccounted != "0.00" || len(r.Blockers) != 0 {
		t.Fatalf("reconciled: %+v", r)
	}
	if st, b := w.call("POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": 1}); st != 409 || !strings.Contains(string(b), "reload") {
		t.Fatalf("close on a stale version: %d %s", st, b)
	}
	var closed struct{ Posted []string }
	json.Unmarshal(w.must(200, "POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()}), &closed)
	if len(closed.Posted) != 5 { // three invoices, the flush adjustment, the shift journal
		t.Fatalf("posted: %v", closed.Posted)
	}
	stockOf := func() string {
		var s string
		w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND branch_id = $2`, m.hsd, w.br).Scan(&s)
		return s
	}
	unitOf := func() string {
		var s string
		w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM mpump_unit_moves WHERE unit_id = $1`, m.tankerA).Scan(&s)
		return s
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE status = 'posted' AND idempotency_key IS NOT NULL AND notes LIKE 'Moving Pump%'`); n != 3 {
		t.Fatalf("invoices: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE status = 'posted' AND total = 11000 AND customer_id = '` + credit + `'`); n != 1 {
		t.Fatalf("credit site invoice at billed amount: %d", n)
	}
	if got := stockOf(); got != "5888" { // 6,000 less 107 L invoiced and the 5 L flush
		t.Fatalf("branch stock after close: %s", got)
	}
	if got := unitOf(); got != "2888" { // 3,000 less 107 L sold and 5 L flushed
		t.Fatalf("tanker A after close: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM journal_entries WHERE source = 'mpump.shift' AND reversal_of IS NULL`); n != 1 {
		t.Fatalf("shift journal: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM (SELECT entry_id FROM journal_lines GROUP BY entry_id HAVING sum(debit) <> sum(credit)) x`); n != 0 {
		t.Fatalf("unbalanced journals: %d", n)
	}
	// MP-11: the Sales and Inventory screens cannot cancel what the closed shift posted; the shift's own
	// correction reverses it and posts afresh.
	var postedInv, postedAdj string
	w.pool.QueryRow(t.Context(), `SELECT doc_id::text FROM mpump_postings WHERE shift_id = $1 AND kind = 'invoice' LIMIT 1`, sh).Scan(&postedInv)
	w.pool.QueryRow(t.Context(), `SELECT doc_id::text FROM mpump_postings WHERE shift_id = $1 AND kind = 'adjustment' LIMIT 1`, sh).Scan(&postedAdj)
	if st, b := w.call("POST", w.base+"/sales/invoices/"+postedInv+"/cancel", map[string]any{"reason": "Wrong vehicle"}); st != 409 || !strings.Contains(string(b), "Moving Pump shift 1") || !strings.Contains(string(b), "credit note") {
		t.Fatalf("Sales cancel of a Moving Pump bill: %d %s", st, b)
	}
	if st, b := w.call("POST", w.base+"/inventory/adjustments/"+postedAdj+"/cancel", map[string]any{"reason": "Wrong"}); st != 409 || !strings.Contains(string(b), "Moving Pump shift 1") {
		t.Fatalf("Inventory cancel of a Moving Pump flush: %d %s", st, b)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE status = 'posted' AND id = '` + postedInv + `'`); n != 1 {
		t.Fatalf("the refused cancel changed the bill: %d", n)
	}
	// A closed shift takes no new lines or entries.
	if st, _ := w.call("POST", m.base+"/shifts/"+sh+"/entries", map[string]any{"kind": "mop", "mopId": mop["Cash"], "amount": "1"}); st != 409 {
		t.Fatalf("entry on a closed shift: %d", st)
	}
	// Day close, then Day and Shift Correction Mode.
	w.must(204, "POST", m.base+"/days/"+day+"/close", nil)
	if st, b := w.call("POST", m.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Wrong vehicle number"}); st != 409 || !strings.Contains(string(b), "open the day for correction") {
		t.Fatalf("shift correction in a closed day: %d %s", st, b)
	}
	if st, _ := w.call("POST", m.base+"/days/"+day+"/reopen", map[string]any{"reason": "x"}); st != 422 {
		t.Fatalf("day correction without a reason: %d", st)
	}
	w.must(204, "POST", m.base+"/days/"+day+"/reopen", map[string]any{"reason": "Driver's vehicle number was wrong"})
	if st, _ := w.call("POST", m.base+"/days/"+day+"/close", nil); st != 204 { // nothing reopened: the day recloses as it was
		t.Fatalf("day reclose with no change: %d", st)
	}
	w.must(204, "POST", m.base+"/days/"+day+"/reopen", map[string]any{"reason": "Driver's vehicle number was wrong"})
	var reopened struct{ Reversed map[string]any }
	json.Unmarshal(w.must(200, "POST", m.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Driver's vehicle number was wrong"}), &reopened)
	if len(reopened.Reversed["invoices"].([]any)) != 3 || len(reopened.Reversed["adjustments"].([]any)) != 1 || len(reopened.Reversed["journals"].([]any)) != 1 {
		t.Fatalf("reversed: %+v", reopened.Reversed)
	}
	if got, u := stockOf(), unitOf(); got != "6000" || u != "3000" {
		t.Fatalf("stock after the correction opened: branch %s, tanker %s", got, u)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE status = 'cancelled' AND notes LIKE 'Moving Pump%'`); n != 3 {
		t.Fatalf("cancelled invoices: %d", n)
	}
	if st, b := w.call("POST", m.base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "in correction") {
		t.Fatalf("day close with a shift in correction: %d %s", st, b)
	}
	// Reclose: the round's documents post afresh; the earlier ones stay, cancelled.
	json.Unmarshal(w.must(200, "POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()}), &closed)
	if len(closed.Posted) != 5 || !strings.HasSuffix(closed.Posted[4], "/C1") {
		t.Fatalf("reclose posted: %v", closed.Posted)
	}
	r := rec()
	if len(r.Postings) != 10 || len(r.Corrections) != 1 || r.Corrections[0].Round != 1 {
		t.Fatalf("postings after reclose: %+v", r)
	}
	if got, u := stockOf(), unitOf(); got != "5888" || u != "2888" {
		t.Fatalf("stock after reclose: branch %s, tanker %s", got, u)
	}
	w.must(204, "POST", m.base+"/days/"+day+"/close", nil)
	if n := w.count(`SELECT count(*) FROM mpump_corrections WHERE reclosed_at IS NOT NULL`); n != 3 {
		t.Fatalf("corrections reclosed: %d", n)
	}
}
