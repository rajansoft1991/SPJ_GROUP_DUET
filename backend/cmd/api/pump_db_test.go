package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestFixedPumpShift is the Duet D3 proof of the Fixed Pump shift on synthetic data, with the
// assignment's own numbers: two HSD nozzles pump 1,000 L, 5 L go back to the tank after testing,
// 995 L are sold, 700 L are already on bills and 295 L are left. The shift refuses to close until the
// 295 L are resolved (290 L as a summary sale at the pump rate settled by cash and UPI, 5 L as a
// documented variance), the tanks account for 995 L (600 L + 395 L, the billed litres counted once)
// and the counted cash matches. The day closes only after its shifts; a dip that differs from the
// book waits for a second person. The module is off unless enabled.
func TestFixedPumpShift(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	t1 := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank 1", "itemId": hsd, "capacity": "15000"}), "id")
	t2 := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T2", "name": "HSD tank 2", "itemId": hsd, "capacity": "15000"}), "id")
	n1 := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": t1}), "id")
	n2 := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N2", "tankId": t2}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})

	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	day := w.field(w.must(201, "POST", base+"/days", map[string]any{"branchId": br, "day": today}), "id")
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "at least one shift") {
		t.Fatalf("day without shift closed: %d %s", st, b)
	}
	// The first shift needs each nozzle's first meter reading.
	if st, b := w.call("POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "1000"}); st != 422 || !strings.Contains(string(b), "first meter reading") {
		t.Fatalf("first readings missing: %d %s", st, b)
	}
	shift := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "1000", "openings": map[string]string{n1: "10000", n2: "20000"}}), "id")
	var v struct {
		Version int
		Check   struct {
			Products []struct{ Sold, Left, Open, Tanks string }
			Problems []string
		}
	}
	save := func(body map[string]any) {
		t.Helper()
		body["version"] = v.Version
		if err := json.Unmarshal(w.must(200, "PUT", base+"/shifts/"+shift, body), &v); err != nil {
			t.Fatal(err)
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift, nil), &v); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{
		"readings":    []map[string]any{{"nozzleId": n1, "closing": "10600", "testing": "5", "operator": "Synthetic operator A"}, {"nozzleId": n2, "closing": "20400"}},
		"bills":       []map[string]any{{"itemId": hsd, "docRef": "DIBRSI2627000101", "litres": "700"}},
		"allocations": []map[string]any{{"tankId": t1, "litres": "600"}, {"tankId": t2, "litres": "395"}},
		"countedCash": "21000",
	}
	save(body)
	if p := v.Check.Products[0]; p.Sold != "995.000" || p.Left != "295.000" || p.Open != "295.000" || p.Tanks != "995.000" {
		t.Fatalf("picture: %+v", p)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift+"/close", nil); st != 409 || !strings.Contains(string(b), "295.000 L are not resolved") {
		t.Fatalf("unresolved close: %d %s", st, b)
	}
	// A summary sale must use the pump rate.
	body["resolutions"] = []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "290", "rate": "95", "reason": "Walk-in cash sales"}}
	body["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift, body); st != 422 || !strings.Contains(string(b), "pump rate in effect") {
		t.Fatalf("wrong rate: %d %s", st, b)
	}
	body["resolutions"] = []map[string]any{
		{"itemId": hsd, "kind": "summary_sale", "litres": "290", "rate": "90", "reason": "Walk-in sales without bills"},
		{"itemId": hsd, "kind": "variance", "litres": "5", "reason": "Meter drift, under review"},
	}
	body["tenders"] = []map[string]any{{"mode": "cash", "amount": "20000"}, {"mode": "upi", "amount": "6100", "reference": "UPI batch 1"}}
	save(body)
	if len(v.Check.Problems) != 0 {
		t.Fatalf("should reconcile: %v", v.Check.Problems)
	}
	w.must(200, "POST", base+"/shifts/"+shift+"/close", nil)
	if st, _ := w.call("PUT", base+"/shifts/"+shift, body); st != 409 {
		t.Fatalf("closed shift changed: %d", st)
	}
	// The register shows the closed shift by product, tank and tender.
	var rep struct {
		Rows    []struct{ Product, Sold, Billed, Summary, Variance, SummaryAmount string }
		Tanks   []struct{ Tank, Litres string }
		Tenders []struct{ Mode, Amount string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report?branch="+br+"&from="+today+"&to="+today, nil), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 1 || rep.Rows[0].Sold != "995" || rep.Rows[0].Billed != "700" || rep.Rows[0].Summary != "290" || rep.Rows[0].Variance != "5" ||
		rep.Rows[0].SummaryAmount != "26100.00" || len(rep.Tanks) != 2 || len(rep.Tenders) != 2 {
		t.Fatalf("register: %+v", rep)
	}
	// The next shift starts where the meters stopped.
	shift2 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{}), "id")
	var v2 struct {
		Readings []struct{ Nozzle, Opening string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift2, nil), &v2); err != nil {
		t.Fatal(err)
	}
	if v2.Readings[0].Opening != "10600" || v2.Readings[1].Opening != "20400" {
		t.Fatalf("next openings: %+v", v2.Readings)
	}
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "still open") {
		t.Fatalf("day with an open shift closed: %d %s", st, b)
	}

	// Dips: the first sets the book; a later one that differs waits for a second person.
	before := time.Now().Add(-2 * time.Hour).Format(time.RFC3339)
	w.must(201, "POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": before, "measured": "8000"})
	var dip struct{ ID, Book, Status, Difference string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "7390"}), &dip); err != nil {
		t.Fatal(err)
	}
	if dip.Book != "7400.000" || dip.Status != "pending" || dip.Difference != "-10.000" {
		t.Fatalf("dip: %+v", dip)
	}
	if st, b := w.call("POST", base+"/dips/"+dip.ID+"/check", map[string]any{"approve": true, "reason": "Suspected evaporation"}); st != 403 || !strings.Contains(string(b), "other than") {
		t.Fatalf("self check: %d %s", st, b)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE company_id = '%s' AND action LIKE 'pump.%%'`, w.co)); n < 12 {
		t.Fatalf("audit rows: %d", n)
	}
}
