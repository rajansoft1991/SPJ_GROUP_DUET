//go:build !commononly

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"spjerp/internal/tax"
)

func mpFixed(t *testing.T, v string, places int) int64 {
	t.Helper()
	n, err := tax.ParseFixed(v, places)
	if err != nil {
		t.Fatalf("%q: %v", v, err)
	}
	return n
}

// TestMovingPumpReview covers MP-03 and MP-05 of the independent review on synthetic data.
//
// MP-03: tanker A's meter 1,000 to 1,120 is 120 L dispensed; a 5 L returned pump test and a 15 L
// transfer to tanker B leave 100 L net; 98 L delivered and a 2 L shortage leave no difference
// (Difference = Net - Delivered - Shortage + Excess, the documented Duet convention). An unexplained
// 2 L excess leaves a difference of 2 and holds the close. The transfer creates no sale and no branch
// stock move; the returned test moves no stock; stock is conserved across both tankers.
//
// MP-05: a close that fails part way (one posting refused) leaves nothing posted and the shift open;
// put right, it closes once. Two correction cycles each reverse the round's postings and post them
// afresh, with the live documents, branch stock and tanker stock after each as after the first close.
func TestMovingPumpReview(t *testing.T) {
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
	cust := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": code, "name": name, "stateCode": "27",
			"address": map[string]string{"line1": "Site", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 15}), "id")
	}
	credit, cash := cust("SITER", "Synthetic credit site"), cust("CASHR", "Synthetic cash party")
	w.must(204, "PUT", m.base+"/branches/"+m.br+"/accounts", map[string]any{"fleetAccountId": acc, "ownCardAccountId": acc, "rateDiffAccountId": acc, "shortageAccountId": acc,
		"excessAccountId": acc, "flushAccountId": acc, "tdsAccountId": acc, "customerId": cash, "cashAccountId": acc, "bankAccountId": acc})
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000"})
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerB, "qty": "900"})
	branchStock := func() string {
		var s string
		w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND branch_id = $2`, m.hsd, w.br).Scan(&s)
		return s
	}
	unit := func(id string) string {
		var s string
		w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM mpump_unit_moves WHERE unit_id = $1`, id).Scan(&s)
		return s
	}
	startStock := branchStock()
	day := w.field(w.must(201, "POST", m.base+"/days", m.dayBody(today, 1)), "id")
	w.must(204, "PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}, {"unitId": m.tankerB, "opening": "500"}, {"unitId": m.fleetMeter, "opening": "0"}}})
	sh := w.field(w.must(201, "POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}), "id")
	version := func() int {
		var s struct{ Version int }
		json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s)
		return s.Version
	}
	var saved struct{ Version int }
	json.Unmarshal(w.must(200, "PUT", m.base+"/shifts/"+sh+"/tankers", map[string]any{"version": version(), "lines": []map[string]any{
		{"unitId": m.tankerA, "closing": "1120", "driverId": m.drvr}, {"unitId": m.tankerB, "closing": "500"}, {"unitId": m.fleetMeter, "closing": "0"}}}), &saved)
	if saved.Version != version() {
		t.Fatalf("Tanker Detail answered version %d, shift reads %d", saved.Version, version())
	}
	line := func(body map[string]any) string {
		t.Helper()
		return w.field(w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", body), "id")
	}
	line(map[string]any{"kind": "test", "unitId": m.tankerA, "opening": "1000", "closing": "1005", "disposal": "returned", "remarks": "Morning test"})
	line(map[string]any{"kind": "transfer", "unitId": m.tankerA, "toUnitId": m.tankerB, "opening": "1005", "closing": "1020", "remarks": "To B"})
	line(map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1020", "closing": "1118", "category": "customer", "partyId": credit, "vehicleNo": "XX01ZZ9001",
		"rateType": "day", "billedRateType": "day"})
	line(map[string]any{"kind": "shortage", "unitId": m.tankerA, "qty": "2", "remarks": "Hose drained at site"})
	type tk struct{ Code, Dispensed, PumpTest, Transfer, NetSales, Delivered, Shortage, Excess, Difference string }
	tanker := func() tk {
		var s struct{ Tankers []tk }
		json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s)
		return s.Tankers[0]
	}
	if a := tanker(); a.Dispensed != "120.000" || a.PumpTest != "5.000" || a.Transfer != "15.000" || a.NetSales != "100.000" || a.Delivered != "98.000" || a.Difference != "0.000" {
		t.Fatalf("MP-03 quantities: %+v", a)
	}
	// An unexplained 2 L excess leaves 2 L of difference and holds the close; cancelled, it is gone.
	ex := line(map[string]any{"kind": "excess", "unitId": m.tankerA, "qty": "2", "remarks": "Dip reads high"})
	if a := tanker(); a.Difference != "2.000" {
		t.Fatalf("difference with an excess: %+v", a)
	}
	if st, b := w.call("POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()}); st != 409 {
		t.Fatalf("close with a tanker difference: %d %s", st, b)
	}
	w.must(204, "POST", m.base+"/lines/"+ex+"/cancel", map[string]any{"reason": "Dip misread"})
	// The transfer and the returned test move no branch stock: the transfer moves 15 L from A to B at
	// once; deliveries and the shortage move A's stock at the close.
	if got, a, b := branchStock(), unit(m.tankerA), unit(m.tankerB); got != startStock || a != "2985" || b != "915" {
		t.Fatalf("before close: branch %s (from %s), A %s, B %s", got, startStock, a, b)
	}

	// MP-05: a close whose shortage posting is refused posts nothing at all.
	w.run(`CREATE FUNCTION mp_refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic posting failure'; END $$`)
	w.run(`CREATE TRIGGER mp_refuse BEFORE INSERT ON stock_docs FOR EACH ROW EXECUTE FUNCTION mp_refuse()`)
	docs := func() int {
		return w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `' AND status = 'posted'`)
	}
	if st, _ := w.call("POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()}); st < 400 {
		t.Fatalf("close with a failing posting answered %d", st)
	}
	if n, s, got := docs(), w.count(`SELECT count(*) FROM mpump_shifts WHERE id = '`+sh+`' AND status = 'open'`), branchStock(); n != 0 || s != 1 || got != startStock {
		t.Fatalf("after a failed close: %d invoices, open %d, branch stock %s", n, s, got)
	}
	w.run(`DROP TRIGGER mp_refuse ON stock_docs`)
	w.run(`DROP FUNCTION mp_refuse()`)

	closeIt := func() {
		t.Helper()
		w.must(200, "POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()})
	}
	after := func(when string, wantDocs int) {
		t.Helper()
		// 98 L out on the invoice at actual litres and 2 L out by the shortage adjustment; 15 L
		// moved A to B; the returned test moved nothing.
		want := mpFixed(t, startStock, 3) - 100000
		if got := mpFixed(t, branchStock(), 3); got != want {
			t.Fatalf("%s: branch stock %d, want %d", when, got, want)
		}
		if a, b := unit(m.tankerA), unit(m.tankerB); a != "2885" || b != "915" {
			t.Fatalf("%s: tanker A %s, B %s (want 2885 and 915)", when, a, b)
		}
		if n := docs(); n != wantDocs {
			t.Fatalf("%s: %d live invoices, want %d", when, n, wantDocs)
		}
		if n := w.count(`SELECT count(*) FROM (SELECT l.entry_id FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id WHERE j.company_id = '` + w.co.String() + `'
			GROUP BY l.entry_id HAVING sum(l.debit) <> sum(l.credit)) x`); n != 0 {
			t.Fatalf("%s: %d unbalanced journals", when, n)
		}
	}
	closeIt()
	after("first close", 1)
	if st, _ := w.call("POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": version()}); st != 409 {
		t.Fatalf("second close: %d", st)
	}
	w.must(204, "POST", m.base+"/days/"+day+"/close", nil)
	for round := 1; round <= 2; round++ {
		w.must(204, "POST", m.base+"/days/"+day+"/reopen", map[string]any{"reason": "Synthetic correction"})
		w.must(200, "POST", m.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Synthetic correction"})
		if n := docs(); n != 0 {
			t.Fatalf("round %d: %d live invoices while in correction", round, n)
		}
		if got := branchStock(); got != startStock {
			t.Fatalf("round %d: branch stock %s in correction, want %s", round, got, startStock)
		}
		closeIt()
		after("reclose", 1)
		w.must(204, "POST", m.base+"/days/"+day+"/close", nil)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `' AND status = 'cancelled' AND cancel_reason IS NOT NULL AND cancel_reason <> ''`); n != 2 {
		t.Fatalf("cancelled invoices with a reason after two cycles: %d", n)
	}
	var rec struct{ Corrections []struct{ Round int } }
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/reconciliation", nil), &rec)
	if len(rec.Corrections) != 2 || !strings.Contains(string(w.must(200, "GET", m.base+"/shifts/"+sh, nil)), `"correctionRound":2`) {
		t.Fatalf("correction rounds: %+v", rec.Corrections)
	}
}
