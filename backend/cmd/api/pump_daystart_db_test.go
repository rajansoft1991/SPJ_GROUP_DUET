package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestPumpDayStart: Day Start (Daily Update A1, Rajan's prompt of 30 Dec 2026). Every field is
// required; the EOD date is not in the future; the EOD number is once per pump; the manager is an
// employee working that day; 1 to 5 shifts; each product's rate equals the rate master's at the
// start (a new rate goes on the rate master, not here); an overnight day ends the next date; the
// reference number is the system's and never changes; a day opens no more shifts than it runs and
// closes only after all of them. Past Days Records carry the header, rates and who changed it.
func TestPumpDayStart(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	today := time.Now().In(ist).Format("2006-01-02")
	tomorrow := time.Now().In(ist).AddDate(0, 0, 1).Format("2006-01-02")
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank 1", "itemId": hsd, "capacity": "15000"}), "id")
	nozzle := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": tank}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90.50", "from": time.Now().Add(-48 * time.Hour).Format(time.RFC3339)})

	var n struct {
		Day                string
		EODNo              int
		StartTime, EndTime string
		Shifts             int
		Rates              []struct{ ItemID, Item, Rate string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/days/new?branch="+br, nil), &n); err != nil {
		t.Fatal(err)
	}
	if n.EODNo != 1 || n.StartTime != "06:00:00" || n.EndTime != "06:00:00" || len(n.Rates) != 1 || n.Rates[0].Rate != "90.50" {
		t.Fatalf("Day Start prefill: %+v", n)
	}
	body := pumpDayBody(t, w, br, today, 2)
	mgr := body["managerId"]
	send := func(change map[string]any) (int, string) {
		b := map[string]any{}
		for k, v := range body {
			b[k] = v
		}
		for k, v := range change {
			b[k] = v
		}
		st, out := w.call("POST", base+"/days", b)
		return st, string(out)
	}
	for _, c := range []struct {
		name   string
		change map[string]any
		want   string
	}{
		{"no EOD number", map[string]any{"eodNo": 0}, "EOD number"},
		{"no manager", map[string]any{"managerId": ""}, "day manager"},
		{"six shifts", map[string]any{"shifts": 6}, "1 to 5 shifts"},
		{"bad time", map[string]any{"startTime": "25:00"}, "HH:MM"},
		{"rate off the master", map[string]any{"rates": map[string]any{hsd: "91"}}, "Set a new rate in Petroleum masters"},
		{"rate missing", map[string]any{"rates": map[string]any{}}, "Give the High speed diesel rate"},
		{"future date", map[string]any{"day": tomorrow}, "up to today"},
	} {
		if st, b := send(c.change); st != 422 || !strings.Contains(b, c.want) {
			t.Fatalf("%s: %d %s", c.name, st, b)
		}
	}
	// Overnight: 06:00 to 05:59 ends on the next date.
	day := w.field(w.must(201, "POST", base+"/days", map[string]any{"branchId": br, "day": today, "eodNo": 7, "managerId": mgr, "startTime": "06:00", "endTime": "05:59",
		"shifts": 1, "rates": map[string]any{hsd: "90.5"}}), "id")
	var d struct {
		Days []struct {
			ID, Ref, Manager, Status string
			EODNo, ShiftsPlanned     int
			StartAt, EndAt           time.Time
			Rates                    []struct{ Item, Rate string }
			UpdatedBy                *string
		}
	}
	read := func() {
		if err := json.Unmarshal(w.must(200, "GET", base+"/days?branch="+br, nil), &d); err != nil || len(d.Days) != 1 {
			t.Fatalf("past days: %v %+v", err, d)
		}
	}
	read()
	x := d.Days[0]
	if x.EODNo != 7 || x.ShiftsPlanned != 1 || x.Manager == "" || !strings.Contains(x.Ref, "/DU/") || len(x.Rates) != 1 || x.Rates[0].Rate != "90.50" ||
		x.EndAt.Sub(x.StartAt) != 24*time.Hour-time.Minute || x.EndAt.In(ist).Format("2006-01-02") == today {
		t.Fatalf("past day: %+v", x)
	}
	ref := x.Ref
	// The EOD number is once per pump.
	if st, b := w.call("POST", base+"/days", map[string]any{"branchId": br, "day": today, "eodNo": 7, "managerId": mgr, "startTime": "06:00", "endTime": "05:59",
		"shifts": 1, "rates": map[string]any{hsd: "90.5"}}); st != 422 || !strings.Contains(string(b), "already") {
		t.Fatalf("second day: %d %s", st, b)
	}
	// Correction before the first shift: shifts 1 -> 2, EOD number 7 -> 8; the reference stays.
	w.must(204, "PUT", base+"/days/"+day, map[string]any{"branchId": br, "day": today, "eodNo": 8, "managerId": mgr, "startTime": "06:00", "endTime": "05:59",
		"shifts": 2, "rates": map[string]any{hsd: "90.50"}})
	read()
	if x = d.Days[0]; x.EODNo != 8 || x.ShiftsPlanned != 2 || x.Ref != ref || x.UpdatedBy == nil {
		t.Fatalf("corrected day: %+v", x)
	}
	// Two shifts, no third; the day closes only after both.
	w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0", "openings": map[string]string{nozzle: "1000"}})
	sh := w.count(`SELECT count(*) FROM pump_shifts`)
	if sh != 1 {
		t.Fatalf("shifts: %d", sh)
	}
	w.run(`UPDATE pump_shifts SET status = 'closed', closed_at = now()`)
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "runs 2 shift(s) and 1 are closed") {
		t.Fatalf("close after one of two shifts: %d %s", st, b)
	}
	w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0", "openings": map[string]string{nozzle: "1000"}})
	w.run(`UPDATE pump_shifts SET status = 'closed', closed_at = now()`)
	if st, b := w.call("POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0", "openings": map[string]string{nozzle: "1000"}}); st != 409 || !strings.Contains(string(b), "runs 2 shift(s)") {
		t.Fatalf("third shift: %d %s", st, b)
	}
	// With shifts made, the shift count cannot go below them.
	if st, b := w.call("PUT", base+"/days/"+day, map[string]any{"branchId": br, "day": today, "eodNo": 8, "managerId": mgr, "startTime": "06:00", "endTime": "05:59",
		"shifts": 1, "rates": map[string]any{hsd: "90.50"}}); st != 422 || !strings.Contains(string(b), "already open or closed") {
		t.Fatalf("shift count below the shifts: %d %s", st, b)
	}
}
