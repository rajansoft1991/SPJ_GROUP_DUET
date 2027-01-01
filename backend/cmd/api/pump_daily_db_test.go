package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestPumpDailyUpdate: Tank Position, Meter Reading and Daily MIS (Daily Update A2 to A4). The manual
// stock is the tank's dip (book comparison and its check stay the dip's); ATG stock above capacity,
// negative readings and a dip in cm without a chart are refused; the morning opening equals the last
// closing and opens the first shift; the MIS reads yesterday's sale, today's opening stock and rate.
func TestPumpDailyUpdate(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank 1", "itemId": hsd, "capacity": "15000"}), "id")
	nozzle := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": tank}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-48 * time.Hour).Format(time.RFC3339)})
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 1)), "id")

	line := func(m map[string]any) map[string]any { m["tankId"] = tank; return m }
	for _, c := range []struct {
		name string
		l    map[string]any
		want string
	}{
		{"ATG above capacity", map[string]any{"atgStock": "16000", "manualStock": "9000"}, "holds 15000.000 L"},
		{"negative height", map[string]any{"atgHeight": "-1", "manualStock": "9000"}, "ATG height"},
		{"no dip or stock", map[string]any{"atgStock": "9000"}, "manual dip (cm) or the manual stock"},
		{"dip without a chart", map[string]any{"dipCm": "120.5"}, "chart"},
		{"density out of range", map[string]any{"manualStock": "9000", "density": "1200"}, "600 to 1000"},
	} {
		if st, b := w.call("PUT", base+"/days/"+day+"/tanks", map[string]any{"lines": []map[string]any{line(c.l)}}); st != 422 || !strings.Contains(string(b), c.want) {
			t.Fatalf("%s: %d %s", c.name, st, b)
		}
	}
	w.must(204, "PUT", base+"/days/"+day+"/tanks", map[string]any{"lines": []map[string]any{line(map[string]any{"atgTemp": "31.5", "atgHeight": "1450", "atgStock": "9020",
		"atgWater": "0", "manualStock": "9000", "density": "832.5"})}})
	var tp struct {
		Tanks []struct{ ATGStock, ManualStock, Density, DipStatus *string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/days/"+day+"/tanks", nil), &tp); err != nil || len(tp.Tanks) != 1 || tp.Tanks[0].ManualStock == nil ||
		*tp.Tanks[0].ManualStock != "9000.000" || *tp.Tanks[0].ATGStock != "9020.000" || tp.Tanks[0].DipStatus == nil {
		t.Fatalf("tank position: %v %+v", err, tp)
	}
	if n := w.count(`SELECT count(*) FROM pump_dips WHERE reason = 'Morning tank position'`); n != 1 {
		t.Fatalf("dips from the position: %d", n)
	}
	// Saving again replaces the unchecked dip, not adds one.
	w.must(204, "PUT", base+"/days/"+day+"/tanks", map[string]any{"lines": []map[string]any{line(map[string]any{"manualStock": "9005"})}})
	if n := w.count(`SELECT count(*) FROM pump_dips WHERE reason = 'Morning tank position'`); n != 1 {
		t.Fatalf("dips after a second save: %d", n)
	}
	// Once the morning dip is checked, a new dip or stock is refused (not kept beside the old stock);
	// the ATG readings and density may still change, and the dip and stock stay.
	if _, err := w.pool.Exec(context.Background(), `UPDATE pump_dips SET status = 'approved', cause = 'measuring_error', measured_by = NULL, checked_by = (SELECT id FROM users LIMIT 1), checked_at = now() WHERE reason = 'Morning tank position'`); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("PUT", base+"/days/"+day+"/tanks", map[string]any{"lines": []map[string]any{line(map[string]any{"manualStock": "9100"})}}); st != 422 || !strings.Contains(string(b), "is checked") {
		t.Fatalf("new stock over a checked dip: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/days/"+day+"/tanks", map[string]any{"lines": []map[string]any{line(map[string]any{"manualStock": "9005", "atgStock": "9010", "density": "833"})}})
	if n := w.count(`SELECT count(*) FROM pump_day_tanks WHERE manual_stock = 9005 AND atg_stock = 9010 AND density = 833`); n != 1 {
		t.Fatal("ATG readings over a checked dip")
	}
	// Meter Reading: the first reading of a never-read nozzle opens the first shift.
	if st, b := w.call("PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "-1"}}}); st != 422 || !strings.Contains(string(b), "not below zero") {
		t.Fatalf("negative opening: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "12345.5"}}})
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	if n := w.count(`SELECT count(*) FROM pump_readings WHERE shift_id = '` + sh + `' AND opening = 12345.5`); n != 1 {
		t.Fatal("the shift did not open from the morning reading")
	}
	if st, b := w.call("PUT", base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"nozzleId": nozzle, "opening": "12345.5"}}}); st != 409 || !strings.Contains(string(b), "first shift has opened") {
		t.Fatalf("meter reading after the shift opened: %d %s", st, b)
	}
	// Shift header: supervisor and times inside the day; Nozzle Sale amount against the company's.
	var hdr struct {
		Header struct {
			Ref, DayRef, Supervisor *string
			Sequence                int
		}
		Readings []struct {
			NozzleID, NetSale, Amount       string
			Rate, CompanyAmount, Difference *string
		}
		Version int
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &hdr); err != nil || hdr.Header.Ref == nil || hdr.Header.DayRef == nil ||
		!strings.HasPrefix(*hdr.Header.Ref, *hdr.Header.DayRef+"/S1") || hdr.Header.Supervisor == nil || hdr.Header.Sequence != 1 {
		t.Fatalf("shift header: %v %+v", err, hdr.Header)
	}
	if st, b := w.call("PUT", base+"/shifts/"+sh+"/header", map[string]any{"version": shiftVersion(t, w, base, sh), "supervisorId": pumpSup(t, w), "startTime": ""}); st != 422 || !strings.Contains(string(b), "start time") {
		t.Fatalf("header without start: %d %s", st, b)
	}
	w.must(200, "PUT", base+"/shifts/"+sh, map[string]any{"version": hdr.Version, "readings": []map[string]any{{"nozzleId": nozzle, "closing": "12445.5", "testing": "5", "companyAmount": "8500"}}})
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &hdr); err != nil || len(hdr.Readings) != 1 || hdr.Readings[0].NetSale != "95" ||
		hdr.Readings[0].Amount != "8550.00" || hdr.Readings[0].CompanyAmount == nil || hdr.Readings[0].Difference == nil || *hdr.Readings[0].Difference != "50.00" {
		t.Fatalf("nozzle sale: %v %+v", err, hdr.Readings)
	}
	var recs struct {
		Shifts []struct {
			Ref, Supervisor *string
			NozzleSale      string
			Products        []struct{ Item, Litres string }
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shift-records?branch="+br, nil), &recs); err != nil || len(recs.Shifts) != 1 || recs.Shifts[0].NozzleSale != "8550.00" ||
		len(recs.Shifts[0].Products) != 1 || recs.Shifts[0].Products[0].Litres != "95" {
		t.Fatalf("shift sale records: %v %+v", err, recs)
	}
	// Daily MIS.
	w.must(204, "PUT", base+"/days/"+day+"/mis", map[string]any{"narration": "Synthetic day", "remark": "No remark"})
	var mis struct {
		ROCode, Narration string
		Products          []struct {
			Item, PreviousDaySale string
			OpeningStock, Rate    *string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/days/"+day+"/mis", nil), &mis); err != nil || mis.ROCode == "" || mis.Narration != "Synthetic day" || len(mis.Products) != 1 ||
		mis.Products[0].OpeningStock == nil || *mis.Products[0].OpeningStock != "9005.000" || mis.Products[0].Rate == nil || *mis.Products[0].Rate != "90.00" || mis.Products[0].PreviousDaySale != "0" {
		t.Fatalf("daily MIS: %v %+v", err, mis)
	}
}
