package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// mpumpWorld sets up a synthetic Moving Pump branch: HSD and MS, rates, two tankers (A with its own
// chart), a yard storage tank, a fleet sale meter (no stock), staff by role and branch stock of HSD.
type mpWorld struct {
	w                         *billingWorld
	base, br                  string
	hsd, ms                   string
	tankerA, tankerB, yard    string
	fleetMeter, logical       string
	manager, supervisor, drvr string
}

func newMPWorld(t *testing.T) *mpWorld {
	t.Helper()
	w := newBillingWorld(t, "mpump")
	m := &mpWorld{w: w, base: w.base + "/mpump", br: w.br.String()}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	item := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "goods", "hsn": "2710",
			"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	}
	m.hsd, m.ms = item("HSD", "High speed diesel"), item("MS", "Motor spirit")
	adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": m.br, "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": m.hsd, "quantity": "6000", "rate": "85"}}}), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(200, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(200, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})
	emp := func(code, name string) string {
		id := uuid.NewString()
		w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by)
			VALUES ($1, $2, $3, $4, $5, '2020-04-01', (SELECT id FROM users ORDER BY created_at LIMIT 1))`, id, w.co, w.br, code, name)
		return id
	}
	m.manager, m.supervisor, m.drvr = emp("MDM1", "Synthetic day manager"), emp("MSV1", "Synthetic supervisor"), emp("MDR1", "Synthetic driver")
	return m
}

func (m *mpWorld) setupMasters(t *testing.T) {
	t.Helper()
	w := m.w
	w.must(204, "PUT", m.base+"/branches/"+m.br, map[string]any{"roCode": "RO-SYN-1", "roName": "Synthetic Fuel On Call", "products": []string{m.hsd, m.ms}})
	unit := func(body map[string]any) string {
		body["branchId"] = m.br
		return w.field(w.must(201, "POST", m.base+"/units", body), "id")
	}
	m.tankerA = unit(map[string]any{"code": "TA", "name": "Synthetic tanker A", "kind": "tanker", "vehicle": "XX00AA0001", "itemId": m.hsd, "capacity": "6000", "meterCode": "MTR-A"})
	m.tankerB = unit(map[string]any{"code": "TB", "name": "Synthetic tanker B", "kind": "tanker", "vehicle": "XX00AA0002", "itemId": m.hsd, "capacity": "4000", "compartments": 2, "meterCode": "MTR-B"})
	m.yard = unit(map[string]any{"code": "YARD", "name": "Synthetic yard tank", "kind": "storage", "itemId": m.hsd, "capacity": "10000"})
	m.fleetMeter = unit(map[string]any{"code": "FLEET", "name": "Synthetic fleet sale meter", "kind": "metered", "itemId": m.hsd, "meterCode": "MTR-F"})
	m.logical = unit(map[string]any{"code": "CO", "name": "Synthetic company account", "kind": "logical"})
	w.must(204, "PUT", m.base+"/units/"+m.tankerA+"/chart", map[string]any{"points": []map[string]any{{"dipMm": "0", "litres": "0"}, {"dipMm": "1000", "litres": "5000"}, {"dipMm": "1200", "litres": "6000"}}})
	w.must(204, "PUT", m.base+"/staff-roles", map[string]any{"branchId": m.br, "lines": []map[string]any{
		{"employeeId": m.manager, "role": "day_manager"}, {"employeeId": m.supervisor, "role": "supervisor"}, {"employeeId": m.drvr, "role": "driver"}}})
	from := time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
	w.must(201, "POST", m.base+"/rates", map[string]any{"branchId": m.br, "itemId": m.hsd, "rate": "100", "from": from})
	w.must(201, "POST", m.base+"/rates", map[string]any{"branchId": m.br, "itemId": m.ms, "rate": "105", "from": from})
}

func (m *mpWorld) dayBody(day string, eod int) map[string]any {
	return map[string]any{"branchId": m.br, "day": day, "eodNo": eod, "managerId": m.manager, "rates": map[string]any{m.hsd: "100", m.ms: "105"}}
}

// TestMovingPumpStage1: Moving Pump masters, unit stock and the Daily Update on synthetic data.
func TestMovingPumpStage1(t *testing.T) {
	m := newMPWorld(t)
	w := m.w
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	// Masters: the branch first; each unit by its kind.
	if st, b := w.call("POST", m.base+"/units", map[string]any{"branchId": m.br, "code": "TA", "name": "x", "kind": "tanker", "vehicle": "V1", "itemId": m.hsd, "capacity": "100"}); st != 409 || !strings.Contains(string(b), "settings and products first") {
		t.Fatalf("unit before the branch: %d %s", st, b)
	}
	m.setupMasters(t)
	for _, c := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"code": "T9", "name": "No vehicle", "kind": "tanker", "itemId": m.hsd, "capacity": "100"}, "vehicle number"},
		{map[string]any{"code": "L9", "name": "Logical with product", "kind": "logical", "itemId": m.hsd}, "carries no product"},
		{map[string]any{"code": "M9", "name": "Meter with capacity", "kind": "metered", "itemId": m.hsd, "meterCode": "X", "capacity": "10"}, "Only a tanker or storage tank has a capacity"},
		{map[string]any{"code": "M8", "name": "Meter without id", "kind": "metered", "itemId": m.hsd}, "meter's identification"},
		{map[string]any{"code": "TA", "name": "Duplicate", "kind": "storage", "itemId": m.hsd, "capacity": "10"}, "already used"},
	} {
		c.body["branchId"] = m.br
		if st, b := w.call("POST", m.base+"/units", c.body); st != 422 || !strings.Contains(string(b), c.want) {
			t.Fatalf("unit %v: %d %s", c.body["code"], st, b)
		}
	}
	if st, b := w.call("PUT", m.base+"/units/"+m.fleetMeter+"/chart", map[string]any{"points": []map[string]any{{"dipMm": "0", "litres": "0"}, {"dipMm": "1", "litres": "1"}}}); st != 409 {
		t.Fatalf("chart on a meter: %d %s", st, b)
	}
	if st, b := w.call("PUT", m.base+"/units/"+m.tankerB+"/chart", map[string]any{"points": []map[string]any{{"dipMm": "0", "litres": "0"}, {"dipMm": "100", "litres": "5000"}}}); st != 422 || !strings.Contains(string(b), "capacity") {
		t.Fatalf("chart above capacity: %d %s", st, b)
	}
	// Unit stock: filled from the branch's stock not yet in a unit, within capacity.
	if st, b := w.call("POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "6000.5"}); st != 422 || !strings.Contains(string(b), "does not fit") {
		t.Fatalf("fill beyond the pool: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.yard, "qty": "5000", "remarks": "Synthetic yard load"})
	if st, b := w.call("POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000"}); st != 422 || !strings.Contains(string(b), "1000.000 L of this product not yet in a unit") {
		t.Fatalf("fill beyond the pool: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.yard, "qty": "-4000", "remarks": "Synthetic yard back to branch"})
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000", "remarks": "Synthetic load"})
	if st, b := w.call("POST", m.base+"/fills", map[string]any{"unitId": m.tankerB, "qty": "4500"}); st != 422 || !strings.Contains(string(b), "does not fit") {
		t.Fatalf("fill beyond capacity: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerB, "qty": "1000"})
	if st, b := w.call("POST", m.base+"/fills", map[string]any{"unitId": m.fleetMeter, "qty": "10"}); st != 422 || !strings.Contains(string(b), "holds stock") {
		t.Fatalf("fill a meter: %d %s", st, b)
	}
	if st, b := w.call("POST", m.base+"/fills", map[string]any{"unitId": m.tankerB, "qty": "-100"}); st != 422 || !strings.Contains(string(b), "needs a reason") {
		t.Fatalf("unfill without a reason: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerB, "qty": "-100", "remarks": "Back to the branch stock"})
	var stock struct {
		Products []struct{ Item, Common, Held, Unassigned string }
		Units    []struct{ Code, Stock string }
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/stock?branch="+m.br, nil), &stock); err != nil {
		t.Fatal(err)
	}
	var hsd = stock.Products[0]
	if hsd.Item != "High speed diesel" || hsd.Common != "6000.000" || hsd.Held != "4900.000" || hsd.Unassigned != "1100.000" {
		t.Fatalf("pool: %+v", stock.Products)
	}
	if st, b := w.call("PUT", m.base+"/units/"+m.tankerB, map[string]any{"name": "Synthetic tanker B", "kind": "tanker", "vehicle": "XX00AA0002", "itemId": m.hsd, "capacity": "4000", "active": false}); st != 422 || !strings.Contains(string(b), "still holds 900.000 L") {
		t.Fatalf("switch off a unit with stock: %d %s", st, b)
	}
	// Day Start: the branch's day manager; the rate master's rates; one day open at a time.
	bad := m.dayBody(today, 1)
	bad["managerId"] = m.supervisor
	bad["rates"] = map[string]any{m.hsd: "101", m.ms: "105"}
	if st, b := w.call("POST", m.base+"/days", bad); st != 422 || !strings.Contains(string(b), "day manager of this branch") || !strings.Contains(string(b), "rate in force") {
		t.Fatalf("day start checks: %d %s", st, b)
	}
	two := m.dayBody(today, 1)
	two["shifts"] = 2
	if st, b := w.call("POST", m.base+"/days", two); st != 422 || !strings.Contains(string(b), "one full-day shift") {
		t.Fatalf("two shifts: %d %s", st, b)
	}
	if st, b := w.call("POST", m.base+"/days", m.dayBody(time.Now().AddDate(0, 0, 2).Format("2006-01-02"), 1)); st != 422 || !strings.Contains(string(b), "after today") {
		t.Fatalf("future day: %d %s", st, b)
	}
	day := w.field(w.must(201, "POST", m.base+"/days", m.dayBody(today, 7)), "id")
	if st, b := w.call("POST", m.base+"/days", m.dayBody(time.Now().AddDate(0, 0, 1).Format("2006-01-02"), 8)); st != 409 && st != 422 {
		t.Fatalf("second open day: %d %s", st, b)
	}
	var days struct {
		Days []struct {
			Ref, State, Manager  string
			EODNo, ShiftsPlanned int
			StartAt, EndAt       time.Time
			Rates                []struct{ Item, Rate string }
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/days?branch="+m.br, nil), &days); err != nil {
		t.Fatal(err)
	}
	d0 := days.Days[0]
	if d0.State != "Open" || d0.EODNo != 7 || d0.ShiftsPlanned != 1 || !strings.Contains(d0.Ref, "/MDU/") || len(d0.Rates) != 2 || d0.EndAt.Sub(d0.StartAt) != 24*time.Hour-2*time.Second {
		t.Fatalf("Past Days Records: %+v", d0)
	}
	if d0.StartAt.In(time.FixedZone("IST", 5*3600+1800)).Format("15:04:05") != "06:00:01" {
		t.Fatalf("day start: %v", d0.StartAt)
	}
	up := m.dayBody(today, 9)
	w.must(204, "PUT", m.base+"/days/"+day, up)
	if n := w.count(`SELECT count(*) FROM audit_log WHERE entity_id = '` + day + `' AND action = 'mpump.day_updated' AND details->'previous'->>'eodNo' = '7'`); n != 1 {
		t.Fatal("day update keeps the previous values in the audit")
	}
	// Tank Position: by the unit's own chart; typed where it has none; density required.
	if st, b := w.call("PUT", m.base+"/days/"+day+"/units", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "dipCm": "50"}}}); st != 422 || !strings.Contains(string(b), "morning density") {
		t.Fatalf("no density: %d %s", st, b)
	}
	if st, b := w.call("PUT", m.base+"/days/"+day+"/units", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "dipCm": "130", "density": "835"}}}); st != 422 || !strings.Contains(string(b), "Beyond TA's calibration chart") {
		t.Fatalf("beyond the chart: %d %s", st, b)
	}
	if st, b := w.call("PUT", m.base+"/days/"+day+"/units", map[string]any{"lines": []map[string]any{{"unitId": m.fleetMeter, "manualStock": "1", "density": "835"}}}); st != 422 || !strings.Contains(string(b), "Only an active tanker or storage tank") {
		t.Fatalf("position of a meter: %d %s", st, b)
	}
	w.must(204, "PUT", m.base+"/days/"+day+"/units", map[string]any{"lines": []map[string]any{
		{"unitId": m.tankerA, "atgTemp": "31.5", "atgHeight": "600", "dipCm": "59.4", "atgWater": "0", "density": "835.2"},
		{"unitId": m.tankerB, "manualStock": "895", "density": "834"}}})
	var pos struct {
		Units []struct {
			Code, Book            string
			ATGStock, ManualStock *string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/days/"+day+"/units", nil), &pos); err != nil {
		t.Fatal(err)
	}
	if *pos.Units[0].ATGStock != "3000.000" || *pos.Units[0].ManualStock != "2970.000" || pos.Units[0].Book != "3000.000" || *pos.Units[1].ManualStock != "895.000" || pos.Units[1].Book != "900.000" {
		t.Fatalf("tank position: %+v %+v", pos.Units[0], pos.Units[1])
	}
	// Morning Meter Reading: metered units only (tankers with a meter and the fleet sale meter).
	var meters struct{ Meters []struct{ Code string } }
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/days/"+day+"/meters", nil), &meters); err != nil {
		t.Fatal(err)
	}
	if len(meters.Meters) != 3 {
		t.Fatalf("meters: %+v", meters.Meters)
	}
	if st, b := w.call("PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.yard, "opening": "1"}}}); st != 422 {
		t.Fatalf("meter on a unit without one: %d %s", st, b)
	}
	w.must(204, "PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}, {"unitId": m.tankerB, "opening": "500"}, {"unitId": m.fleetMeter, "opening": "0"}}})
	// MIS: opening stock from the tank position; narration up to 250 characters.
	if st, b := w.call("PUT", m.base+"/days/"+day+"/mis", map[string]any{"narration": strings.Repeat("x", 251)}); st != 422 {
		t.Fatalf("long narration: %d %s", st, b)
	}
	w.must(204, "PUT", m.base+"/days/"+day+"/mis", map[string]any{"narration": "Synthetic day", "remark": "Stage 1"})
	var mis struct {
		ROCode   string
		Products []struct {
			Item, PreviousDaySale, OpeningStock, OpeningFrom string
			Rate                                             *string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/days/"+day+"/mis", nil), &mis); err != nil {
		t.Fatal(err)
	}
	if mis.ROCode != "RO-SYN-1" || mis.Products[0].OpeningStock != "4865.000" || mis.Products[0].OpeningFrom != "tank position and book" || *mis.Products[0].Rate != "100.00" || mis.Products[1].OpeningStock != "0.000" {
		t.Fatalf("MIS: %+v", mis)
	}
	// Another branch, where the module is off, is out of reach.
	other := uuid.NewString()
	if st, _ := w.call("GET", m.base+"/days?branch="+other, nil); st != 403 {
		t.Fatalf("branch where the module is off: %d", st)
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE action LIKE 'mpump.%'`); n < 15 {
		t.Fatalf("%d Moving Pump audit rows", n)
	}
	_ = context.Background()
}
