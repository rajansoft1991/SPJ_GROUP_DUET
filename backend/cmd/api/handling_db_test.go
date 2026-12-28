//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	_ "spjerp/internal/handling"
)

// TestHandlingRake is the local Handling services demo proof on synthetic data (Rajan, 28 Dec):
// a vendor's rake of two wagons at a rake point. Wagon 1 (Urea) is unloaded Direct into trucks;
// wagon 2 (DAP) Indirect, dumped on the platform and lifted from it. Trucks from the Vehicle Master
// carry the goods over Distance Master routes to a warehouse (custody stays with the business) or to
// the vendor's party. Each place bills its own way: this vendor pays Direct a tonne, Indirect a bag
// and transport a tonne-km; the gangs earn the Labour Charges Master rate of their group type, the
// rake point's own rate (a bag) beating the branch's (a tonne). Closing needs every wagon unloaded,
// every tonne on a truck and the release time; billing posts one GST sales invoice; wages post one
// journal a gang; the warehouse hands out only what it holds for the vendor. The module refuses to
// switch off while a rake is open.
func TestHandlingRake(t *testing.T) {
	w := newBillingWorld(t, "handling")
	base := w.base + "/handling"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	today := time.Now().In(ist).Format("2006-01-02")
	yesterday := time.Now().In(ist).AddDate(0, 0, -1).Format("2006-01-02")
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	refuse := func(want int, text, method, path string, body any) {
		t.Helper()
		if st, b := w.call(method, path, body); st != want || !strings.Contains(string(b), text) {
			t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, text, st, b)
		}
	}

	// Masters. Service items carry the SAC and GST rate the bill uses.
	svcItem := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "service", "hsn": "996719",
			"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"}), "id")
	}
	svc := func(code, name, kind, item string) string {
		return w.field(w.must(201, "POST", base+"/services", map[string]any{"code": code, "name": name, "kind": kind, "itemId": item}), "id")
	}
	unlItem, trnItem := svcItem("HUNL", "Rake handling service"), svcItem("HTRN", "Goods transport service")
	direct, indirect := svc("UNL-D", "Direct unloading", "direct", unlItem), svc("UNL-I", "Indirect unloading", "indirect", unlItem)
	transport := svc("TRN", "Transport", "transport", trnItem)
	site := func(code, name, kind string) string {
		return w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": code, "name": name, "kind": kind}), "id")
	}
	rp, wh, gd := site("RP1", "Synthetic rake point", "rake_point"), site("WH1", "Synthetic warehouse", "warehouse"), site("GD1", "Synthetic godown", "godown")
	refuse(422, "rake point, warehouse or godown", "POST", base+"/sites", map[string]any{"branchId": br, "code": "X1", "name": "X", "kind": "yard"})
	unloadType := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "UNLOAD", "name": "Unloading gang"}), "id")
	stackType := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "STACK", "name": "Stacking gang"}), "id")
	gang := func(code, gtype string) string {
		return w.field(w.must(201, "POST", base+"/gangs", map[string]any{"branchId": br, "code": code, "name": "Gang " + code, "gangTypeId": gtype, "leader": "Synthetic leader", "headcount": 12}), "id")
	}
	g1, g2, g3 := gang("G1", unloadType), gang("G2", unloadType), gang("G3", stackType)
	refuse(422, "group type", "POST", base+"/gangs", map[string]any{"branchId": br, "code": "G9", "name": "No type", "headcount": 5})
	// Labour Charges: the branch pays unloading gangs a tonne; rake point RP1 pays Indirect a bag.
	labour := func(siteID, op, basis, rate string) {
		w.must(201, "POST", base+"/labour-rates", map[string]any{"branchId": br, "siteId": siteID, "gangTypeId": unloadType, "operation": op, "basis": basis, "rate": rate, "validFrom": yesterday})
	}
	labour("", "direct", "MT", "40")
	labour("", "indirect", "MT", "65")
	labour(rp, "indirect", "BAG", "1.50")
	refuse(422, "rake point of the same branch", "POST", base+"/labour-rates", map[string]any{"branchId": br, "siteId": wh, "gangTypeId": unloadType, "operation": "direct", "basis": "MT", "rate": "1", "validFrom": today})
	refuse(422, "a tonne (MT) or a bag", "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": unloadType, "operation": "direct", "basis": "TRIP", "rate": "1", "validFrom": today})
	v1 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "jh02 ab 1234", "kind": "own", "capacity": "30"}), "id")
	v2 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "BR26G7777", "kind": "hired", "owner": "Synthetic transporter"}), "id")
	toWH := w.field(w.must(201, "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toSiteId": wh, "km": "12"}), "id")
	toParty := w.field(w.must(201, "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toPlace": "Synthetic town", "km": "80"}), "id")
	refuse(422, "rake point of the same branch", "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": wh, "toSiteId": gd, "km": "5"})
	refuse(422, "not both", "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toSiteId": gd, "toPlace": "Both", "km": "5"})
	// The vendor's contract: Direct a tonne, Indirect a bag, transport a tonne-km.
	refuse(422, "a tonne (MT) or a bag", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "BAD", "name": "Bad", "validFrom": yesterday,
		"rates": []map[string]any{{"serviceId": direct, "basis": "TRIP", "clientRate": "100"}}})
	contract := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "VND1", "name": "Synthetic vendor contract",
		"validFrom": yesterday, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "120"}, {"serviceId": indirect, "basis": "BAG", "clientRate": "4"},
			{"serviceId": transport, "basis": "MTKM", "clientRate": "3.50"}}}), "id")
	w.must(200, "GET", base+"/setup?branch="+br, nil) // makes the chart of accounts
	accountOf := func(cond string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND is_active AND `+cond+` ORDER BY code LIMIT 1`, w.co).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"labourAccountId": accountOf(`group_code IN ('direct_expenses', 'indirect_expenses')`),
		"payableAccountId": accountOf(`group_code IN ('payables', 'current_liabilities')`)})
	var setup struct {
		Sites, Gangs, GangTypes, LabourRates, Vehicles, Distances []map[string]any
	}
	decode(w.must(200, "GET", base+"/setup?branch="+br, nil), &setup)
	if len(setup.Sites) != 3 || len(setup.Gangs) != 3 || len(setup.GangTypes) != 2 || len(setup.LabourRates) != 3 || len(setup.Vehicles) != 2 || len(setup.Distances) != 2 {
		t.Fatalf("setup: %+v", setup)
	}
	if setup.Vehicles[0]["vehicleNo"] != "BR26G7777" || setup.Vehicles[1]["vehicleNo"] != "JH02 AB 1234" {
		t.Fatalf("vehicles: %+v", setup.Vehicles)
	}

	// The rake: two wagons, placed six hours ago.
	placed := time.Now().Add(-6 * time.Hour).UTC().Format(time.RFC3339)
	job := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": contract, "siteId": rp, "rrNo": "RR-SYN-1", "placedAt": placed,
		"wagons": []map[string]any{{"wagonNo": "W1", "goods": "Urea", "rrQty": "60", "rrBags": 1200}, {"wagonNo": "W2", "goods": "DAP", "rrQty": "58", "rrBags": 1160}}}), "id")
	jp := base + "/jobs/" + job
	var rake struct {
		Status   string
		Wagons   []struct{ ID, WagonNo string }
		Problems []string
		Bill     []struct{ Kind, Basis, Quantity, Rate, Amount string }
		Amount   string
		Wages    string
		Position []map[string]any
	}
	decode(w.must(200, "GET", jp, nil), &rake)
	w1, w2 := rake.Wagons[0].ID, rake.Wagons[1].ID
	refuse(422, "Labour Charges Master first", "POST", jp+"/unloads", map[string]any{"wagonId": w1, "gangId": g3, "operation": "direct", "workDate": today, "quantity": "10"})
	refuse(422, "paid by the bag", "POST", jp+"/unloads", map[string]any{"wagonId": w2, "gangId": g2, "operation": "indirect", "workDate": today, "quantity": "58"})
	w.must(201, "POST", jp+"/unloads", map[string]any{"wagonId": w1, "gangId": g1, "operation": "direct", "workDate": today, "quantity": "60", "bags": 1200})
	w.must(201, "POST", jp+"/unloads", map[string]any{"wagonId": w2, "gangId": g2, "operation": "indirect", "workDate": today, "quantity": "58", "bags": 1160})
	// Trucks: Urea straight from the wagon, half to the warehouse and half to the party; DAP off the platform.
	load := func(source, goods, qty, vehicle, toKind, godown, party, route string) (int, []byte) {
		return w.call("POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": vehicle, "goods": goods, "source": source, "quantity": qty,
			"toKind": toKind, "godownId": godown, "party": party, "distanceId": route})
	}
	if st, b := load("wagon", "Urea", "30", v1, "godown", wh, "", toParty); st != 422 || !strings.Contains(string(b), "route to that warehouse") {
		t.Fatalf("wrong route: %d %s", st, b)
	}
	if st, b := load("wagon", "Urea", "30", "", "godown", wh, "", toWH); st != 422 || !strings.Contains(string(b), "Vehicle Master") {
		t.Fatalf("no vehicle: %d %s", st, b)
	}
	for _, l := range [][]string{{"wagon", "Urea", "30", v1, "godown", wh, "", toWH}, {"wagon", "Urea", "30", v2, "party", "", "Synthetic dealer", toParty},
		{"platform", "DAP", "29", v1, "godown", wh, "", toWH}} {
		if st, b := load(l[0], l[1], l[2], l[3], l[4], l[5], l[6], l[7]); st != 201 {
			t.Fatalf("load %v: %d %s", l, st, b)
		}
	}
	if st, b := load("platform", "DAP", "30", v1, "godown", wh, "", toWH); st != 422 || !strings.Contains(string(b), "Only 29.000 MT of DAP is on the platform") {
		t.Fatalf("over the platform: %d %s", st, b)
	}
	refuse(409, "still on the platform", "POST", jp+"/close", nil)
	w.must(201, "POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "DAP", "source": "platform", "quantity": "29", "bags": 580,
		"toKind": "godown", "godownId": wh, "distanceId": toWH})
	refuse(409, "released", "POST", jp+"/close", nil)
	w.must(204, "POST", jp+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	decode(w.must(200, "GET", jp, nil), &rake)
	// Direct 60 MT x 120 = 7,200; Indirect 1,160 bags x 4 = 4,640; transport (30x12 + 30x80 + 58x12 =
	// 3,456 MT-km) x 3.50 = 12,096. Wages: G1 60 MT x 40 = 2,400; G2 at RP1 1,160 bags x 1.50 = 1,740.
	if len(rake.Problems) != 0 || rake.Amount != "23936.00" || rake.Wages != "4140.00" || len(rake.Bill) != 3 ||
		rake.Bill[1].Basis != "BAG" || rake.Bill[1].Quantity != "1160.000" || rake.Bill[2].Basis != "MTKM" || rake.Bill[2].Quantity != "3456.000" {
		t.Fatalf("rake before close: %+v", rake)
	}
	w.must(200, "POST", jp+"/close", nil)
	var bill struct{ InvoiceID, InvoiceNo, Total string }
	decode(w.must(200, "POST", jp+"/bill", nil), &bill)
	var sub, cg, sg, tot string
	if err := w.pool.QueryRow(context.Background(), `SELECT subtotal::text, cgst::text, sgst::text, total::text FROM sales_invoices WHERE id = $1 AND status = 'posted'`, bill.InvoiceID).
		Scan(&sub, &cg, &sg, &tot); err != nil {
		t.Fatal(err)
	}
	if sub != "23936.00" || cg != "2154.24" || sg != "2154.24" || tot != "28244.00" {
		t.Fatalf("invoice: %s %s %s %s", sub, cg, sg, tot)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoice_lines WHERE invoice_id = '` + bill.InvoiceID + `' AND hsn_code = '996719'`); n != 3 {
		t.Fatalf("invoice lines: %d", n)
	}
	refuse(409, "already billed", "POST", jp+"/bill", nil)

	// Gang wages: one journal a gang; a new rate may not reach back over posted work.
	var prev struct {
		Gangs []struct{ Gang, Wages string }
	}
	decode(w.must(200, "GET", base+"/labour?branch="+br+"&from="+yesterday+"&to="+today, nil), &prev)
	if len(prev.Gangs) != 2 || prev.Gangs[0].Wages != "2400.00" || prev.Gangs[1].Wages != "1740.00" {
		t.Fatalf("wage preview: %+v", prev)
	}
	for _, g := range []string{g1, g2} {
		w.must(201, "POST", base+"/labour", map[string]any{"branchId": br, "gangId": g, "from": yesterday, "to": today})
	}
	if n := w.count(`SELECT count(*) FROM journal_entries WHERE source = 'handling.labour'`); n != 2 {
		t.Fatalf("wage journals: %d", n)
	}
	refuse(422, "already posted", "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": unloadType, "operation": "direct", "basis": "MT", "rate": "45", "validFrom": today})

	// Custody: the warehouse holds 30 MT Urea and 58 MT DAP for the vendor and hands out no more.
	var cust struct {
		Godowns []struct{ Goods, Balance string }
	}
	decode(w.must(200, "GET", base+"/custody?branch="+br, nil), &cust)
	held := map[string]string{}
	for _, g := range cust.Godowns {
		held[g.Goods] = g.Balance
	}
	if held["Urea"] != "30" || held["DAP"] != "58" {
		t.Fatalf("custody: %+v", cust)
	}
	issue := func(qty string) (int, []byte) {
		return w.call("POST", base+"/godown-issues", map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "DAP", "issueDate": today,
			"quantity": qty, "truckNo": "BR01X1", "party": "Synthetic dealer"})
	}
	if st, b := issue("20"); st != 201 {
		t.Fatalf("issue: %d %s", st, b)
	}
	if st, b := issue("50"); st != 422 {
		t.Fatalf("over-issue: %d %s", st, b)
	}

	// Reports.
	var veh struct {
		Rows []struct {
			VehicleNo, Quantity, MTKm string
			Trips                     int
		}
	}
	decode(w.must(200, "GET", base+"/reports/vehicles?branch="+br+"&from="+today+"&to="+today, nil), &veh)
	if len(veh.Rows) != 2 || veh.Rows[1].VehicleNo != "JH02 AB 1234" || veh.Rows[1].Trips != 3 || veh.Rows[1].MTKm != "1056" {
		t.Fatalf("vehicle report: %+v", veh)
	}
	for _, rep := range []string{"jobs", "clients", "gangs", "turnaround", "vouchers"} {
		w.must(200, "GET", base+"/reports/"+rep+"?branch="+br+"&from="+yesterday+"&to="+today, nil)
	}

	// The module stays on while a rake is open.
	open := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": contract, "siteId": rp, "rrNo": "RR-SYN-2", "placedAt": placed,
		"wagons": []map[string]any{{"wagonNo": "W9", "goods": "Urea", "rrQty": "10"}}}), "id")
	modules := func(on bool) (int, []byte) {
		return w.call("PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"handling": on}})
	}
	if st, b := modules(false); st != 409 {
		t.Fatalf("off with an open rake: %d %s", st, b)
	}
	w.must(204, "POST", base+"/jobs/"+open+"/cancel", map[string]any{"reason": "Synthetic rake diverted"})
	if st, b := modules(false); st != 204 {
		t.Fatalf("off: %d %s", st, b)
	}
	if st, _ := w.call("GET", base+"/setup?branch="+br, nil); st != 403 && st != 404 {
		t.Fatalf("handling with the module off: %d", st)
	}
	if st, b := modules(true); st != 204 {
		t.Fatalf("on: %d %s", st, b)
	}
	w.must(200, "GET", jp, nil)
}
