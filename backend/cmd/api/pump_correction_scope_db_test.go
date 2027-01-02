//go:build !commononly

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestPumpCorrectionScope is FP-24 on this branch's own base (no Common amendment): in correction, a
// change through any of the twelve Shift Update functions (Nozzle Sale, Sales By MOP, Credit Customer,
// Fleet Sale Customer, Fleet Sale Own Party, Apna Card Reconcile, DSM Shortage, Shift Expenses, Credit
// Receipt, Payment Made, Net Loading; the twelfth, Shift Final Reconciliation, only reads) goes
// through the one shift save and is refused as amend_pending with nothing changed, whatever it
// changes. Shift Details can still be corrected, with its version checked. A closed shift is read
// only. The posted invoice and receipt are not touched.
func TestPumpCorrectionScope(t *testing.T) {
	f := newFPRWorld(t)
	w := f.w
	day := f.day(t, 3)
	sh := f.openShift(t, day, map[string]string{f.nozM: "0", f.nozD: "0"})
	f.sell(t, sh, "10", "0", 10, 0)
	state := func() string {
		var s string
		if err := w.pool.QueryRow(t.Context(), `SELECT
			(SELECT string_agg(kind || ':' || litres::text, ',' ORDER BY kind) FROM pump_resolutions WHERE shift_id = $1) || '|' ||
			(SELECT string_agg(mode || ':' || amount::text, ',' ORDER BY mode) FROM pump_tenders WHERE shift_id = $1) || '|' ||
			(SELECT count(*) FROM pump_cash_lines WHERE shift_id = $1)::text || '|' ||
			(SELECT string_agg(i.total::text || ':' || i.version::text, ',') FROM sales_invoices i WHERE i.company_id = $2) || '|' ||
			(SELECT string_agg(p.amount::text || ':' || p.version::text, ',') FROM payments p WHERE p.company_id = $2)`, sh, w.co).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Closed: read only.
	if st, b := w.call("PUT", f.base+"/shifts/"+sh, map[string]any{"version": shiftVersion(t, w, f.base, sh)}); st != 409 || !strings.Contains(string(b), "shift_closed") {
		t.Fatalf("closed shift saved: %d %s", st, b)
	}
	w.must(200, "POST", f.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Meter slip read wrong"})
	pre := state()
	base := func() map[string]any {
		return map[string]any{"version": shiftVersion(t, w, f.base, sh),
			"readings":    []map[string]any{{"nozzleId": f.nozM, "closing": "10", "operator": "Synthetic salesman"}, {"nozzleId": f.nozD, "closing": "0", "operator": "Synthetic salesman"}},
			"allocations": []map[string]any{{"tankId": f.tankM, "litres": "10"}},
			"resolutions": []map[string]any{{"itemId": f.ms, "kind": "summary_sale", "litres": "10", "rate": "100", "reason": "Walk-in sales"}},
			"tenders":     []map[string]any{{"mode": "cash", "amount": "1000", "salesman": "Synthetic salesman"}}, "countedCash": "1000"}
	}
	changes := []struct {
		fn     string
		change func(map[string]any)
	}{
		{"Nozzle Sale", func(b map[string]any) {
			b["readings"] = []map[string]any{{"nozzleId": f.nozM, "closing": "15", "operator": "Synthetic salesman"}, {"nozzleId": f.nozD, "closing": "0", "operator": "Synthetic salesman"}}
		}},
		{"Sales By MOP", func(b map[string]any) {
			b["tenders"] = []map[string]any{{"mode": "upi", "amount": "1000", "reference": "SYN-UPI-1", "salesman": "Synthetic salesman"}}
		}},
		{"Credit Customer", func(b map[string]any) {
			b["slips"] = []map[string]any{{"customerId": w.cust, "itemId": f.ms, "litres": "5", "rate": "100"}}
		}},
		{"Fleet Sale Customer", func(b map[string]any) {
			b["fleetLines"] = []map[string]any{{"kind": "fleet_customer", "cardNo": "SYN0001", "amount": "100"}}
		}},
		{"Fleet Sale Own Party", func(b map[string]any) {
			b["fleetLines"] = []map[string]any{{"kind": "fleet_own", "cardNo": "SYN0002", "amount": "100"}}
		}},
		{"Apna Card Reconcile", func(b map[string]any) {
			b["fleetLines"] = []map[string]any{{"kind": "apna", "category": "customer", "partyId": w.cust, "amount": "100"}}
		}},
		{"Net Loading", func(b map[string]any) {
			b["fleetLines"] = []map[string]any{{"kind": "net_loading", "cardNo": "SYN0003", "amount": "100"}}
		}},
		{"DSM Shortage", func(b map[string]any) {
			b["cashLines"] = []map[string]any{{"kind": "shortage", "amount": "50", "note": "Short", "employeeId": pumpSup(t, w)}}
		}},
		{"Shift Expenses", func(b map[string]any) {
			b["cashLines"] = []map[string]any{{"kind": "expense", "amount": "10", "note": "Tea"}}
		}},
		{"Credit Receipt", func(b map[string]any) {
			b["cashLines"] = []map[string]any{{"kind": "receipt", "amount": "100", "customerId": w.cust}}
		}},
		{"Payment Made", func(b map[string]any) {
			b["cashLines"] = []map[string]any{{"kind": "payment", "amount": "100", "note": "Synthetic supplier"}}
		}},
		{"unchanged body", func(map[string]any) {}},
	}
	for _, c := range changes {
		b := base()
		c.change(b)
		if st, body := w.call("PUT", f.base+"/shifts/"+sh, b); st != 409 || !strings.Contains(string(body), "amend_pending") {
			t.Fatalf("%s in correction: %d %s", c.fn, st, body)
		}
		if post := state(); post != pre {
			t.Fatalf("%s in correction changed records:\n%s\n%s", c.fn, pre, post)
		}
	}
	// A stale version is refused before anything else.
	b := base()
	b["version"] = 1
	if st, body := w.call("PUT", f.base+"/shifts/"+sh, b); st != 409 || !strings.Contains(string(body), "changed_meanwhile") {
		t.Fatalf("stale save in correction: %d %s", st, body)
	}
	// The twelfth function reads: Final Reconciliation answers the shift's version.
	var rec struct{ Version int }
	if err := json.Unmarshal(w.must(200, "GET", f.base+"/shifts/"+sh+"/reconciliation", nil), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Version != shiftVersion(t, w, f.base, sh) {
		t.Fatalf("reconciliation version %d, shift %d", rec.Version, shiftVersion(t, w, f.base, sh))
	}
	if post := state(); post != pre {
		t.Fatalf("records changed in correction: %s to %s", pre, post)
	}
}
