//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestPumpHandoverRetry is FP-26 on synthetic data. Handover A commits but its answer is lost; B then
// corrects the same salesman's handover, naming A; A's retry with its own key must neither replace B
// nor write another audit event. An exact retry of B returns B. A correction that does not name the
// handover on record, or names an older one, is refused; a key reused for other values is refused; a
// handover whose difference was resolved cannot be replaced.
func TestPumpHandoverRetry(t *testing.T) {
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

	_, _, _, _ = approve, emp, other, mgr
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": pumpSup(t, w), "openings": map[string]string{noz: "0"}}), "id")
	var v struct{ Version int }
	json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v)
	w.must(200, "PUT", base+"/shifts/"+sh, map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": noz, "closing": "10", "operator": "Synthetic salesman"}}})
	post := func(body map[string]any) (int, string) {
		t.Helper()
		st, b := w.call("POST", base+"/shifts/"+sh+"/cash-handovers", body)
		return st, string(b)
	}
	handover := func(amount, key, replaces string) map[string]any {
		return map[string]any{"salesman": "Synthetic salesman", "amount": amount, "counted": amount, "requestKey": key, "replaces": replaces}
	}
	audits := func() int {
		return w.count(`SELECT count(*) FROM audit_log WHERE action = 'pump.cash_handed_over' AND entity_id = '` + sh + `'`)
	}
	current := func() (string, string) {
		var id, amt string
		if err := w.pool.QueryRow(ctx, `SELECT id::text, amount::text FROM pump_cash_handovers WHERE shift_id = $1 AND stage = 'salesman'`, sh).Scan(&id, &amt); err != nil {
			t.Fatal(err)
		}
		return id, amt
	}
	ka, kb := uuid.NewString(), uuid.NewString()
	st, b := post(handover("1000", ka, ""))
	if st != 201 {
		t.Fatalf("A: %d %s", st, b)
	}
	a, _ := current()
	if st, b := post(handover("1200", kb, a)); st != 201 {
		t.Fatalf("B correcting A: %d %s", st, b)
	}
	bID, amt := current()
	if amt != "1200.00" || audits() != 2 {
		t.Fatalf("after B: %s %s, audits %d", bID, amt, audits())
	}
	// A's answer was lost; A is sent again with its own key: B stays, nothing is written.
	if st, b := post(handover("1000", ka, "")); st != 409 || !strings.Contains(b, "handover_replaced") {
		t.Fatalf("A retried after B: %d %s", st, b)
	}
	if id, amt := current(); id != bID || amt != "1200.00" || audits() != 2 {
		t.Fatalf("A's retry changed the record: %s %s, audits %d", id, amt, audits())
	}
	// An exact retry of B returns B.
	var rep struct {
		ID     string
		Replay bool
	}
	json.Unmarshal(w.must(200, "POST", base+"/shifts/"+sh+"/cash-handovers", handover("1200", kb, a)), &rep)
	if rep.ID != bID || !rep.Replay || audits() != 2 {
		t.Fatalf("B retried: %+v, audits %d", rep, audits())
	}
	// A correction must name the handover on record.
	if st, b := post(handover("1300", uuid.NewString(), "")); st != 409 || !strings.Contains(b, "handover_changed") {
		t.Fatalf("correction naming none: %d %s", st, b)
	}
	if st, b := post(handover("1300", uuid.NewString(), a)); st != 409 || !strings.Contains(b, "handover_changed") {
		t.Fatalf("correction naming the older one: %d %s", st, b)
	}
	// A key reused for other values is refused.
	if st, b := post(handover("1250", kb, a)); st != 409 || !strings.Contains(b, "request_conflict") {
		t.Fatalf("key reused: %d %s", st, b)
	}
	// A resolved difference stands on the handover: it cannot be replaced.
	w.run(`UPDATE pump_cash_handovers SET resolution = 'write_off', resolved_at = now(), resolved_by = (SELECT id FROM users ORDER BY created_at LIMIT 1) WHERE id = $1`, bID)
	if st, b := post(handover("1300", uuid.NewString(), bID)); st != 409 || !strings.Contains(b, "handover_settled") {
		t.Fatalf("replacing a resolved handover: %d %s", st, b)
	}
	if id, amt := current(); id != bID || amt != "1200.00" || audits() != 2 {
		t.Fatalf("refusals changed the record: %s %s, audits %d", id, amt, audits())
	}
}
