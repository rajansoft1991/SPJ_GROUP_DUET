//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestPumpShiftReversal is the Duet D3 proof that a closed shift found wrong is taken back as a whole
// on synthetic data: its cash receipt and summary invoice are cancelled on today's date (stock comes
// back, journals reverse), its rows stay marked reversed, an earlier shift cannot be taken back past a
// later one, and the next shift corrects it from the same meter readings.
func TestPumpShiftReversal(t *testing.T) {
	w := newBillingWorld(t, "pump")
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
	onHand := func() string {
		t.Helper()
		var v string
		if err := w.pool.QueryRow(context.Background(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND branch_id = $2`, hsd, w.br).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank", "itemId": hsd, "capacity": "15000"}), "id")
	noz := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": tank}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})
	cash := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	var cashAcc string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co).Scan(&cashAcc); err != nil {
		t.Fatal(err)
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc})
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 3)), "id")

	type view struct {
		Version  int
		Status   string
		Readings []struct{ Opening string }
		Check    struct{ Problems []string }
	}
	runShift := func(closing, litres, amount string, openings map[string]string) string {
		t.Helper()
		body := map[string]any{"openingCash": "0", "supervisorId": pumpSup(t, w)}
		if openings != nil {
			body["openings"] = openings
		}
		id := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", body), "id")
		var v view
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+id, nil), &v); err != nil {
			t.Fatal(err)
		}
		save := map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": noz, "closing": closing, "operator": "Synthetic salesman"}},
			"allocations": []map[string]any{{"tankId": tank, "litres": litres}}, "tenders": []map[string]any{{"mode": "cash", "amount": amount, "salesman": "Synthetic salesman"}},
			"countedCash": amount, "resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": litres, "rate": "90", "reason": "Walk-in cash sales"}}}
		if err := json.Unmarshal(w.must(200, "PUT", base+"/shifts/"+id, save), &v); err != nil {
			t.Fatal(err)
		}
		w.must(204, "POST", base+"/shifts/"+id+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": amount, "counted": amount})
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+id, nil), &v); err != nil || len(v.Check.Problems) != 0 {
			t.Fatalf("shift before close: %v %+v", err, v.Check.Problems)
		}
		w.must(200, "POST", base+"/shifts/"+id+"/close", closeBody(t, w, base, id))
		return id
	}
	// Shift 1 sells 100 L at ₹90 (₹9,000 cash); shift 2 sells 50 L.
	s1 := runShift("100", "100", "9000", map[string]string{noz: "0"})
	s2 := runShift("150", "50", "4500", nil)
	if h := onHand(); h != "4850" {
		t.Fatalf("stock after two shifts: %s", h)
	}
	invoiceOf := func(shift string) (id, status string) {
		t.Helper()
		if err := w.pool.QueryRow(context.Background(), `SELECT i.id::text, i.status FROM pump_resolutions r JOIN sales_invoices i ON i.id = r.invoice_id WHERE r.shift_id = $1 LIMIT 1`, shift).Scan(&id, &status); err != nil {
			t.Fatal(err)
		}
		return
	}
	inv1, _ := invoiceOf(s1)
	// Shift 1 cannot be taken back while shift 2 stands on its readings; a reason is needed.
	if st, b := w.call("POST", base+"/shifts/"+s1+"/reverse", map[string]any{"reason": "Meter read wrong"}); st != 409 || !strings.Contains(string(b), "Shift 2 opened after this one") {
		t.Fatalf("reverse past a later shift: %d %s", st, b)
	}
	if st, _ := w.call("POST", base+"/shifts/"+s2+"/reverse", map[string]any{"reason": "x"}); st != 422 {
		t.Fatalf("reverse without a reason: %d", st)
	}
	// Shift 2 had the meter read as 150 where it showed 140: taken back as a whole.
	var rev struct {
		Receipts, Invoices []string
		Journals           int
	}
	if err := json.Unmarshal(w.must(200, "POST", base+"/shifts/"+s2+"/reverse", map[string]any{"reason": "Closing meter typed as 150, it read 140"}), &rev); err != nil ||
		len(rev.Receipts) != 1 || len(rev.Invoices) != 1 {
		t.Fatalf("reverse shift 2: %v %+v", err, rev)
	}
	inv2, st2 := invoiceOf(s2)
	if st2 != "cancelled" || onHand() != "4900" {
		t.Fatalf("after the reversal: invoice %s, stock %s", st2, onHand())
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries r JOIN journal_entries o ON o.id = r.reversal_of
		WHERE o.source_id IN ('%s', (SELECT payment_id FROM pump_tenders WHERE shift_id = '%s')) AND r.entry_date = '%s'`, inv2, s2, today)); n != 2 {
		t.Fatalf("reversal journals on the cancel date: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM pump_shifts WHERE id = '%s' AND status = 'reversed' AND reverse_reason LIKE 'Closing meter%%'`, s2)); n != 1 {
		t.Fatal("shift 2 is not marked reversed")
	}
	if _, st1 := invoiceOf(s1); st1 != "posted" || inv1 == "" {
		t.Fatalf("shift 1's invoice: %s", st1)
	}
	if st, b := w.call("POST", base+"/shifts/"+s2+"/reverse", map[string]any{"reason": "Again"}); st != 409 || !strings.Contains(string(b), "already taken back") {
		t.Fatalf("reverse twice: %d %s", st, b)
	}
	// Its invoice cannot be cancelled again from Sales, and its receipt stays cancelled.
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM payments p JOIN pump_tenders t ON t.payment_id = p.id WHERE t.shift_id = '%s' AND p.status = 'cancelled'`, s2)); n != 1 {
		t.Fatalf("shift 2 receipt: %d", n)
	}
	// The correcting shift opens from shift 1's closing (100), links back, and sells 40 L.
	s3 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	var v3 view
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+s3, nil), &v3); err != nil || len(v3.Readings) != 1 || v3.Readings[0].Opening != "100" {
		t.Fatalf("correcting shift opening: %v %+v", err, v3)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM pump_shifts WHERE id = '%s' AND corrects_shift_id = '%s'`, s3, s2)); n != 1 {
		t.Fatal("the correcting shift does not link to the shift it corrects")
	}
	w.must(200, "PUT", base+"/shifts/"+s3, map[string]any{"version": v3.Version, "readings": []map[string]any{{"nozzleId": noz, "closing": "140", "operator": "Synthetic salesman"}},
		"allocations": []map[string]any{{"tankId": tank, "litres": "40"}}, "tenders": []map[string]any{{"mode": "cash", "amount": "3600", "salesman": "Synthetic salesman"}},
		"countedCash": "3600", "resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "40", "rate": "90", "reason": "Walk-in cash sales"}}})
	w.must(204, "POST", base+"/shifts/"+s3+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": "3600", "counted": "3600"})
	w.must(200, "POST", base+"/shifts/"+s3+"/close", closeBody(t, w, base, s3))
	if h := onHand(); h != "4860" {
		t.Fatalf("stock after the correction: %s", h)
	}
	// The tank book counts shift 1 and the correction, never the reversed shift: 140 L sold.
	var sc []struct {
		Stock string
		Lines []struct{ Since string }
	}
	w.run(`INSERT INTO pump_dips (company_id, tank_id, measured_at, measured, book, status) VALUES ($1, $2, now() - interval '3 hours', 5000, 5000, 'matched')`, w.co, tank)
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/stock-check?branch="+br, nil), &sc); err != nil || len(sc) != 1 || sc[0].Stock != "4860.000" || sc[0].Lines[0].Since != "-140.000" {
		t.Fatalf("stock check after the correction: %v %+v", err, sc)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE company_id = '%s' AND action = 'pump.shift_reversed'`, w.co)); n != 1 {
		t.Fatalf("reversal audit: %d", n)
	}
}
