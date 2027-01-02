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

// TestPumpShiftTimes is the correction follow-up's overnight-time proof on synthetic data, on a day
// of 06:00 to 06:00 the next date with three shifts. A blank start follows on from the day's start or
// the previous shift's end, never the clock now; a start leaving a gap is refused; the last shift's
// end of 06:00 is the next date's 06:00; a closed final shift reopened keeps 06:00 when only its
// supervisor changes; an end before the start is refused; and an earlier shift corrected with its end
// left blank keeps its end at the reclose, so the day's coverage and the later shift stay as they were.
func TestPumpShiftTimes(t *testing.T) {
	w := newBillingWorld(t, "pump")
	ctx := context.Background()
	base := w.base + "/pump"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	today := time.Now().In(ist).Format("2006-01-02")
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
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-48 * time.Hour).Format(time.RFC3339)})
	cust := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	var cashAcc string
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co).Scan(&cashAcc); err != nil {
		t.Fatal(err)
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cust, "cashAccountId": cashAcc})
	body := pumpDayBody(t, w, br, today, 3)
	body["startTime"], body["endTime"] = "06:00", "06:00"
	day := w.field(w.must(201, "POST", base+"/days", body), "id")
	sup := pumpSup(t, w)
	sup2 := uuid.NewString()
	w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'SV02', 'Synthetic supervisor two', '2020-04-01', (SELECT id FROM users ORDER BY created_at LIMIT 1))`, sup2, w.co, w.br)

	times := func(sh string) (start, end string) {
		t.Helper()
		var s, e *time.Time
		if err := w.pool.QueryRow(ctx, `SELECT start_at, end_at FROM pump_shifts WHERE id = $1`, sh).Scan(&s, &e); err != nil {
			t.Fatal(err)
		}
		f := func(x *time.Time) string {
			if x == nil {
				return ""
			}
			return x.In(ist).Format("01-02 15:04")
		}
		return f(s), f(e)
	}
	d := func(offset int, clock string) string {
		x, _ := time.ParseInLocation("2006-01-02", today, ist)
		return x.AddDate(0, 0, offset).Format("01-02") + " " + clock
	}
	run := func(sh, opening, closing, litres string) {
		t.Helper()
		var v struct{ Version int }
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
			t.Fatal(err)
		}
		amt := map[string]string{"10": "900", "20": "1800", "30": "2700"}[litres]
		w.must(200, "PUT", base+"/shifts/"+sh, map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": noz, "closing": closing, "operator": "Synthetic salesman"}},
			"allocations": []map[string]any{{"tankId": tank, "litres": litres}}, "tenders": []map[string]any{{"mode": "cash", "amount": amt, "salesman": "Synthetic salesman"}},
			"countedCash": amt, "resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": litres, "rate": "90", "reason": "Walk-in sales"}}})
		w.must(201, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": amt, "counted": amt})
	}
	header := func(sh, supervisor, start, end string) (int, []byte) {
		return w.call("PUT", base+"/shifts/"+sh+"/header", map[string]any{"version": shiftVersion(t, w, base, sh), "supervisorId": supervisor, "startTime": start, "endTime": end})
	}

	// Shift 1 starts with the day and ends at 14:00.
	s1 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": sup, "openings": map[string]string{noz: "0"}}), "id")
	if st, en := times(s1); st != d(0, "06:00") || en != "" {
		t.Fatalf("shift 1 times: %s %s", st, en)
	}
	if st, b := header(s1, sup, "06:00", "14:00"); st != 204 && st != 200 {
		t.Fatalf("shift 1 header: %d %s", st, b)
	}
	run(s1, "0", "10", "10")
	w.must(200, "POST", base+"/shifts/"+s1+"/close", closeBody(t, w, base, s1))
	// Shift 2: a start leaving a gap after 14:00 is refused; blank, it starts at 14:00, not now.
	if st, b := w.call("POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": sup, "startTime": "15:00"}); st != 422 || !strings.Contains(string(b), "a gap leaves time") {
		t.Fatalf("shift 2 with a gap: %d %s", st, b)
	}
	s2 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": sup}), "id")
	if st, _ := times(s2); st != d(0, "14:00") {
		t.Fatalf("shift 2 starts at %s", st)
	}
	header(s2, sup, "14:00", "22:00")
	run(s2, "10", "30", "20")
	w.must(200, "POST", base+"/shifts/"+s2+"/close", closeBody(t, w, base, s2))
	// Shift 3 runs over midnight to 06:00, the day's end on the next date; an end before its start is refused.
	s3 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": sup}), "id")
	if st, b := header(s3, sup, "22:00", "21:00"); st != 422 {
		t.Fatalf("shift 3 ending before it starts: %d %s", st, b)
	}
	if st, b := header(s3, sup, "22:00", "06:00"); st != 204 && st != 200 {
		t.Fatalf("shift 3 to 06:00: %d %s", st, b)
	}
	if st, en := times(s3); st != d(0, "22:00") || en != d(1, "06:00") {
		t.Fatalf("shift 3 times: %s %s", st, en)
	}
	run(s3, "30", "60", "30")
	w.must(200, "POST", base+"/shifts/"+s3+"/close", closeBody(t, w, base, s3))
	// The closed final shift reopened: only its supervisor changes, its 06:00 end is kept.
	w.must(200, "POST", base+"/shifts/"+s3+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	if st, b := header(s3, sup2, "22:00", "06:00"); st != 204 && st != 200 {
		t.Fatalf("final shift, supervisor only, 06:00 kept: %d %s", st, b)
	}
	w.must(200, "POST", base+"/shifts/"+s3+"/close", closeBody(t, w, base, s3))
	if st, en := times(s3); st != d(0, "22:00") || en != d(1, "06:00") {
		t.Fatalf("final shift after reclose: %s %s", st, en)
	}
	// An earlier shift corrected with its end left blank keeps 14:00 at the reclose; shift 2 still
	// starts there and the day's coverage is whole.
	w.must(200, "POST", base+"/shifts/"+s1+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	if st, b := header(s1, sup2, "06:00", ""); st != 204 && st != 200 {
		t.Fatalf("earlier shift, end blank: %d %s", st, b)
	}
	w.must(200, "POST", base+"/shifts/"+s1+"/close", closeBody(t, w, base, s1))
	if st, en := times(s1); st != d(0, "06:00") || en != d(0, "14:00") {
		t.Fatalf("earlier shift after reclose: %s %s", st, en)
	}
	if st, _ := times(s2); st != d(0, "14:00") {
		t.Fatalf("shift 2 moved: %s", st)
	}
	if n := w.count(`SELECT count(*) FROM pump_shifts WHERE day_id = '` + day + `' AND status = 'closed'`); n != 3 {
		t.Fatalf("closed shifts: %d", n)
	}
}

// TestPumpStaleWrites is the correction follow-up's stale-save proof on synthetic data: the shift
// header, the declared totals and the close name the version the form was read at. A second tab's
// save makes the first tab's header, declared totals and close refused, with nothing changed; a form
// with no version is refused.
func TestPumpStaleWrites(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank", "itemId": hsd, "capacity": "15000"}), "id")
	noz := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": tank}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 3)), "id")
	sup := pumpSup(t, w)
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": sup, "openings": map[string]string{noz: "0"}}), "id")
	state := func() string {
		var s string
		if err := w.pool.QueryRow(context.Background(), `SELECT s.version || ':' || COALESCE(s.supervisor_id::text, '') || ':' || s.status || ':' ||
			COALESCE((SELECT string_agg(field || '=' || amount::text, ',') FROM pump_shift_declared WHERE shift_id = s.id), '') FROM pump_shifts s WHERE s.id = $1`, sh).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	tab1 := shiftVersion(t, w, base, sh)
	// Tab 2 saves the header: tab 1's header, declared totals and close are now stale.
	if st, b := w.call("PUT", base+"/shifts/"+sh+"/header", map[string]any{"version": tab1, "supervisorId": sup, "startTime": "06:00", "endTime": ""}); st >= 300 {
		t.Fatalf("tab 2 header: %d %s", st, b)
	}
	before := state()
	for _, c := range []struct {
		name, method, path string
		body               map[string]any
		want               string
	}{
		{"header", "PUT", "/header", map[string]any{"version": tab1, "supervisorId": sup}, "changed_meanwhile"},
		{"declared", "PUT", "/declared", map[string]any{"version": tab1, "totals": []map[string]any{{"field": "nozzle_sale", "amount": "100", "reason": "Paper sheet"}}}, "changed_meanwhile"},
		{"close", "POST", "/close", map[string]any{"version": tab1}, "changed_meanwhile"},
		{"header with no version", "PUT", "/header", map[string]any{"supervisorId": sup}, "version_required"},
		{"declared with no version", "PUT", "/declared", map[string]any{"totals": []map[string]any{}}, "version_required"},
	} {
		if st, b := w.call(c.method, base+"/shifts/"+sh+c.path, c.body); st != 409 || !strings.Contains(string(b), c.want) {
			t.Fatalf("stale %s: %d %s", c.name, st, b)
		}
		if after := state(); after != before {
			t.Fatalf("stale %s changed the shift: %s -> %s", c.name, before, after)
		}
	}
	// With the version the screen has now, the declared totals save.
	w.must(200, "PUT", base+"/shifts/"+sh+"/declared", map[string]any{"version": shiftVersion(t, w, base, sh), "totals": []map[string]any{{"field": "nozzle_sale", "amount": "100", "reason": "Paper sheet"}}})
}
