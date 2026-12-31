package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestMovingPumpStage2: the shift, Tanker Detail and the four tanker vouchers on the prompt's synthetic
// scenario: tanker A's meter 1,000 to 1,500 (500 L), a 5 L pump test, a 200 L transfer to tanker B and
// 295 L delivered over three lines with different categories, actual and billed rates.
func TestMovingPumpStage2(t *testing.T) {
	m := newMPWorld(t)
	w := m.w
	m.setupMasters(t)
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000"})
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerB, "qty": "900"})
	customer := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "SITE1", "name": "Synthetic site customer", "stateCode": "27",
		"address": map[string]string{"line1": "Site", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 15}), "id")
	day := w.field(w.must(201, "POST", m.base+"/days", m.dayBody(today, 1)), "id")
	if st, b := w.call("POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}); st != 409 || !strings.Contains(string(b), "morning meter reading") {
		t.Fatalf("shift before the meter reading: %d %s", st, b)
	}
	w.must(204, "PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}, {"unitId": m.tankerB, "opening": "500"}, {"unitId": m.fleetMeter, "opening": "0"}}})
	if st, b := w.call("POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.drvr}); st != 422 || !strings.Contains(string(b), "supervisor of this branch") {
		t.Fatalf("shift with a driver as supervisor: %d %s", st, b)
	}
	sh := w.field(w.must(201, "POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}), "id")
	if st, b := w.call("POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}); st != 409 {
		t.Fatalf("second shift: %d %s", st, b)
	}
	if st, b := w.call("PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}}}); st != 409 || !strings.Contains(string(b), "readings are on the shift") {
		t.Fatalf("meter after the shift opened: %d %s", st, b)
	}
	type shiftDoc struct {
		Version int
		Tankers []struct {
			Code, Opening, Dispensed, PumpTest, Transfer, NetSales, Delivered, Difference, Amount, BilledAmount, DifferenceAmount, TransferIn, Book string
			Closing                                                                                                                                 *string
		}
		Totals map[string]string
	}
	var s shiftDoc
	load := func() {
		t.Helper()
		s = shiftDoc{}
		if err := json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s); err != nil {
			t.Fatal(err)
		}
	}
	load()
	if len(s.Tankers) != 3 || s.Tankers[0].Code != "TA" || s.Tankers[0].Opening != "1000.000" {
		t.Fatalf("tanker detail: %+v", s.Tankers)
	}
	line := func(body map[string]any) (int, []byte) { return w.call("POST", m.base+"/shifts/"+sh+"/lines", body) }
	if st, b := line(map[string]any{"kind": "test", "unitId": m.tankerA, "opening": "1000", "closing": "1005"}); st != 409 || !strings.Contains(string(b), "closing meter on Tanker Detail first") {
		t.Fatalf("line before the closing: %d %s", st, b)
	}
	if st, b := w.call("PUT", m.base+"/shifts/"+sh+"/tankers", map[string]any{"version": s.Version, "lines": []map[string]any{{"unitId": m.tankerA, "closing": "900"}}}); st != 422 || !strings.Contains(string(b), "below its opening") {
		t.Fatalf("closing below opening: %d %s", st, b)
	}
	w.must(204, "PUT", m.base+"/shifts/"+sh+"/tankers", map[string]any{"version": s.Version, "lines": []map[string]any{
		{"unitId": m.tankerA, "closing": "1500", "driverId": m.drvr}, {"unitId": m.tankerB, "closing": "500"}, {"unitId": m.fleetMeter, "closing": "0"}}})
	// Pump Test: within the meter, returned to the same unit; a flush waits for the owner's policy.
	if st, b := line(map[string]any{"kind": "test", "unitId": m.tankerA, "opening": "1000", "closing": "1005", "disposal": "flush"}); st != 422 || !strings.Contains(string(b), "owner's stock policy") {
		t.Fatalf("flush: %d %s", st, b)
	}
	if st, b := line(map[string]any{"kind": "test", "unitId": m.tankerA, "opening": "1000", "closing": "1005", "qty": "4"}); st != 422 || !strings.Contains(string(b), "reason for 4.000 L") {
		t.Fatalf("test quantity unlike the meter: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "test", "unitId": m.tankerA, "opening": "1000", "closing": "1005", "remarks": "Morning test"})
	// Transfer: to another stock unit of the same product, never overlapping, never to a meter.
	if st, b := line(map[string]any{"kind": "transfer", "unitId": m.tankerA, "toUnitId": m.fleetMeter, "opening": "1005", "closing": "1205"}); st != 422 || !strings.Contains(string(b), "cannot receive stock") {
		t.Fatalf("transfer to a meter: %d %s", st, b)
	}
	if st, b := line(map[string]any{"kind": "transfer", "unitId": m.tankerA, "toUnitId": m.tankerB, "opening": "1003", "closing": "1205"}); st != 422 || !strings.Contains(string(b), "overlaps") {
		t.Fatalf("overlapping transfer: %d %s", st, b)
	}
	if st, b := line(map[string]any{"kind": "transfer", "unitId": m.tankerA, "toUnitId": m.tankerB, "opening": "1450", "closing": "1550"}); st != 422 || !strings.Contains(string(b), "within TA's meter") {
		t.Fatalf("transfer beyond the meter: %d %s", st, b)
	}
	tr := w.field(w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "transfer", "unitId": m.tankerA, "toUnitId": m.tankerB, "opening": "1005", "closing": "1205"}), "id")
	// A transfer is taken back on both sides together, then recorded again.
	w.must(204, "POST", m.base+"/lines/"+tr+"/cancel", map[string]any{"reason": "Wrong receiving tanker noted"})
	if n := w.count(`SELECT count(*) FROM (SELECT unit_id, sum(qty) q FROM mpump_unit_moves GROUP BY unit_id) x WHERE (unit_id = '` + m.tankerA + `' AND q = 3000) OR (unit_id = '` + m.tankerB + `' AND q = 900)`); n != 2 {
		t.Fatal("a cancelled transfer leaves both units as they were")
	}
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "transfer", "unitId": m.tankerA, "toUnitId": m.tankerB, "opening": "1005", "closing": "1205", "remarks": "To B"})
	// Net Sale Qty: three deliveries, actual and billed kept apart; Difference = Actual − Billed.
	if st, b := line(map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1205", "closing": "1300", "category": "driver", "partyId": m.supervisor, "vehicleNo": "XX01ZZ1234"}); st != 422 || !strings.Contains(string(b), "Driver of this branch") {
		t.Fatalf("delivery to a supervisor named as driver: %d %s", st, b)
	}
	if st, b := line(map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1205", "closing": "1300", "category": "customer", "partyId": customer, "vehicleNo": strings.Repeat("V", 16)}); st != 422 || !strings.Contains(string(b), "15 characters") {
		t.Fatalf("long vehicle number: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1205", "closing": "1300", "category": "customer", "partyId": customer,
		"vehicleNo": "XX01ZZ1234", "rateType": "day", "billedRateType": "manual", "billedRate": "110", "challan": "CH-1"})
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1300", "closing": "1400", "category": "driver", "partyId": m.drvr,
		"vehicleNo": "XX01ZZ0002", "rateType": "up", "billedRateType": "day", "billedQty": "98"})
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "delivery", "unitId": m.tankerA, "opening": "1400", "closing": "1500", "category": "employee", "partyId": m.manager,
		"vehicleNo": "DG SET", "rateType": "manual", "rate": "105", "billedRateType": "day", "billedAmount": "10000", "remarks": "Generator at site"})
	// Shortage and excess are physical litres with their reason.
	if st, b := line(map[string]any{"kind": "shortage", "unitId": m.tankerA, "qty": "2"}); st != 422 || !strings.Contains(string(b), "reason for the shortage") {
		t.Fatalf("shortage without a reason: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "shortage", "unitId": m.tankerA, "qty": "2", "remarks": "Hose drained at site"})
	w.must(201, "POST", m.base+"/shifts/"+sh+"/lines", map[string]any{"kind": "excess", "unitId": m.tankerA, "qty": "2", "remarks": "Temperature gain on dip"})
	load()
	a := s.Tankers[0]
	if a.Dispensed != "500.000" || a.PumpTest != "5.000" || a.Transfer != "200.000" || a.NetSales != "295.000" || a.Delivered != "295.000" || a.Difference != "0.000" {
		t.Fatalf("tanker A quantities: %+v", a)
	}
	// 95 L × ₹100 = ₹9,500 billed 95 L × ₹110 = ₹10,450 (−₹950); 100 L × ₹100 billed 98 L × ₹100 (+₹200);
	// 100 L × ₹105 = ₹10,500 billed ₹10,000 (+₹500).
	if a.Amount != "30000.00" || a.BilledAmount != "30250.00" || a.DifferenceAmount != "-250.00" {
		t.Fatalf("tanker A amounts: %+v", a)
	}
	if b := s.Tankers[1]; b.TransferIn != "200.000" || b.Book != "1100.000" || b.Delivered != "0.000" {
		t.Fatalf("tanker B receives the transfer as stock, not a sale: %+v", b)
	}
	if s.Totals["pumpTest"] != "5.000" || s.Totals["transfer"] != "200.000" || s.Totals["sale"] != "295.000" || s.Totals["nozzleSaleAmount"] != "30000.00" {
		t.Fatalf("shift totals: %+v", s.Totals)
	}
	if n := w.count(`SELECT count(*) FROM mpump_lines WHERE kind = 'delivery' AND difference = amount - billed_amount AND difference IN (-950, 200, 500)`); n != 3 {
		t.Fatal("difference amounts")
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices`); n != 0 {
		t.Fatal("no invoice or revenue from an open shift's transfers or tests")
	}
	var bd struct {
		Units []struct {
			Tanker struct{ Code string }
			Groups map[string]struct {
				Total string
				Lines []json.RawMessage
			}
		}
		Products map[string]map[string]string
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/breakdown", nil), &bd); err != nil {
		t.Fatal(err)
	}
	if g := bd.Units[0].Groups; g["test"].Total != "5.000" || g["transfer"].Total != "200.000" || g["delivery"].Total != "295.000" || len(g["delivery"].Lines) != 3 || g["shortage"].Total != "2.000" {
		t.Fatalf("breakdown: %+v", bd.Units[0])
	}
	var ul struct {
		Available string
		Lines     []struct{ Kind, Status string }
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh+"/units/"+m.tankerA, nil), &ul); err != nil {
		t.Fatal(err)
	}
	// 3,000 − 200 out to B − 295 delivered − 2 short + 2 excess (the test went back in).
	if ul.Available != "2505.000" || len(ul.Lines) != 8 {
		t.Fatalf("tanker voucher: %+v", ul)
	}
	var recs struct {
		Shifts []struct {
			Litres map[string]string
			Amount string `json:"nozzleSaleAmount"`
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/shifts?branch="+m.br, nil), &recs); err != nil {
		t.Fatal(err)
	}
	if recs.Shifts[0].Litres["High speed diesel"] != "295.000" || recs.Shifts[0].Amount != "30000.00" {
		t.Fatalf("Shift Sale Records: %+v", recs.Shifts)
	}
}
