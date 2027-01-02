//go:build !commononly

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestMovingPumpStaleClose is MP-08 on synthetic data. Adding or cancelling a tanker line moves the
// shift's version on exactly once, in the same transaction, and a retried add does not move it again.
// Supervisor A reads a balanced reconciliation; B then replaces the 2 L shortage (adds a new one,
// cancels the old), so the shift is balanced again at a later revision. A's close from the
// reviewed revision is refused and posts no stock, invoice or journal; the reconciliation always
// answers the same revision as the shift, and a close at the current revision closes once.
func TestMovingPumpStaleClose(t *testing.T) {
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
	state := func() string {
		var out string
		if err := w.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM sales_invoices WHERE company_id = '`+w.co.String()+`')::text || '/' ||
			(SELECT count(*) FROM journal_entries WHERE company_id = '`+w.co.String()+`')::text || '/' ||
			(SELECT count(*) FROM stock_moves WHERE company_id = '`+w.co.String()+`')::text || '/' ||
			(SELECT count(*) FROM stock_docs WHERE company_id = '`+w.co.String()+`')::text`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	type recon struct {
		Version  int
		Blockers []string
	}
	readRecon := func() recon {
		var r recon
		if err := json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/reconciliation", nil), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	seen := readRecon()
	if len(seen.Blockers) != 0 || seen.Version != version() {
		t.Fatalf("A's reconciliation: %+v at shift version %d", seen, version())
	}
	var shortage string
	if err := w.pool.QueryRow(t.Context(), `SELECT id::text FROM mpump_lines WHERE shift_id = $1 AND kind = 'shortage' AND status = 'active'`, sh).Scan(&shortage); err != nil {
		t.Fatal(err)
	}
	// B replaces the shortage: each step moves the version on by one, and a replayed add by none.
	v0 := version()
	key := "5b0d2f3e-0000-4000-8000-00000000b001"
	body := map[string]any{"kind": "shortage", "unitId": m.tankerA, "qty": "2", "remarks": "Hose drained at site (corrected)"}
	w.mustH(201, "POST", m.base+"/shifts/"+sh+"/lines", body, key)
	if v := version(); v != v0+1 {
		t.Fatalf("an added line moved the version %d to %d", v0, v)
	}
	if r := readRecon(); r.Version != v0+1 || len(r.Blockers) == 0 {
		t.Fatalf("with both shortages the reconciliation reads %+v", r)
	}
	if st, b := w.callH("POST", m.base+"/shifts/"+sh+"/lines", body, map[string]string{"Idempotency-Key": key}); st != 200 || version() != v0+1 {
		t.Fatalf("a replayed add: %d %s, version %d", st, b, version())
	}
	w.must(204, "POST", m.base+"/lines/"+shortage+"/cancel", map[string]any{"reason": "Replaced by the corrected line"})
	if v := version(); v != v0+2 {
		t.Fatalf("a cancelled line moved the version %d to %d", v0+1, v)
	}
	now := readRecon()
	if len(now.Blockers) != 0 || now.Version != v0+2 {
		t.Fatalf("after the replacement the reconciliation reads %+v", now)
	}
	// A closes from the reconciliation A reviewed: refused, nothing posted, the shift still open.
	pre := state()
	if st, b := w.call("POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": seen.Version}); st != 409 || !strings.Contains(string(b), "version_conflict") {
		t.Fatalf("stale close: %d %s", st, b)
	}
	if post := state(); post != pre || w.count(`SELECT count(*) FROM mpump_shifts WHERE id = '`+sh+`' AND status = 'open'`) != 1 {
		t.Fatalf("a refused close changed records: %s to %s", pre, post)
	}
	_, _ = unit, startStock
	// At the revision now on screen it closes, once.
	w.must(200, "POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": now.Version})
	if st, _ := w.call("POST", m.base+"/shifts/"+sh+"/close", map[string]any{"version": now.Version}); st != 409 {
		t.Fatalf("a second close answered %d", st)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `' AND status = 'posted'`); n != 1 {
		t.Fatalf("posted invoices after one close: %d", n)
	}
}
