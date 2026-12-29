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
	stitch, storage := svc("STITCH", "Bag stitching", "other", unlItem), svc("STOR", "Storage in custody", "storage", unlItem)
	site := func(code, name, kind string) string {
		return w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": code, "name": name, "kind": kind}), "id")
	}
	// The railway gives this rake point 3 free hours to unload a rake.
	rp := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "RP1", "name": "Synthetic rake point", "kind": "rake_point", "railwayFreeHours": 3}), "id")
	refuse(422, "rake point only", "POST", base+"/sites", map[string]any{"branchId": br, "code": "WH9", "name": "X", "kind": "warehouse", "railwayFreeHours": 3})
	wh, gd := site("WH1", "Synthetic warehouse", "warehouse"), site("GD1", "Synthetic godown", "godown")
	refuse(422, "rake point, warehouse or godown", "POST", base+"/sites", map[string]any{"branchId": br, "code": "X1", "name": "X", "kind": "yard"})
	// Party ledgers (suppliers): the gangs, a local transporter, a truck owner and the railway.
	supplier := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/purchase/suppliers", map[string]any{"code": code, "name": name, "stateCode": "27",
			"address": map[string]string{"line1": "Synthetic road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 7}), "id")
	}
	supG1, supG2, supG3 := supplier("SG1", "Gang 1 sardar"), supplier("SG2", "Gang 2 sardar"), supplier("SG3", "Gang 3 sardar")
	supTr, supOwner, supRly := supplier("STR", "Synthetic local transporter"), supplier("SOWN", "Synthetic truck owner"), supplier("SRLY", "Synthetic railway")
	unloadType := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "UNLOAD", "name": "Unloading gang"}), "id")
	stackType := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "STACK", "name": "Stacking gang"}), "id")
	gang := func(code, gtype, sup string) string {
		return w.field(w.must(201, "POST", base+"/gangs", map[string]any{"branchId": br, "code": code, "name": "Gang " + code, "gangTypeId": gtype, "supplierId": sup,
			"leader": "Synthetic leader", "headcount": 12}), "id")
	}
	g1, g2, g3 := gang("G1", unloadType, supG1), gang("G2", unloadType, supG2), gang("G3", stackType, supG3)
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
	tr1 := w.field(w.must(201, "POST", base+"/transporters", map[string]any{"branchId": br, "code": "LT1", "name": "Synthetic local transporter", "supplierId": supTr,
		"pan": "AAAFT1234C", "gstMode": "rcm"}), "id")
	v2 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "BR26G7777", "kind": "transporter", "transporterId": tr1}), "id")
	refuse(422, "owner's party ledger", "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH03DR0001", "kind": "direct"})
	v4 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH03DR0001", "kind": "direct", "owner": "Synthetic owner", "supplierId": supOwner}), "id")
	toWH := w.field(w.must(201, "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toSiteId": wh, "km": "12"}), "id")
	toParty := w.field(w.must(201, "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toPlace": "Synthetic town", "km": "80"}), "id")
	refuse(422, "rake point of the same branch", "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": wh, "toSiteId": gd, "km": "5"})
	// Truck Rate Master: the local transporter gets Rs 6,000 a trip to the town; any hired truck Rs 50 a tonne to the warehouse.
	w.must(201, "POST", base+"/truck-rates", map[string]any{"branchId": br, "distanceId": toParty, "transporterId": tr1, "basis": "TRIP", "rate": "6000", "validFrom": yesterday})
	w.must(201, "POST", base+"/truck-rates", map[string]any{"branchId": br, "distanceId": toWH, "basis": "MT", "rate": "50", "validFrom": yesterday})
	refuse(422, "a tonne (MT), a bag or a trip", "POST", base+"/truck-rates", map[string]any{"branchId": br, "distanceId": toWH, "basis": "MTKM", "rate": "5", "validFrom": today})
	refuse(422, "not both", "POST", base+"/distances", map[string]any{"branchId": br, "fromSiteId": rp, "toSiteId": gd, "toPlace": "Both", "km": "5"})
	// The vendor's contract: Direct a tonne, Indirect a bag, transport a tonne-km.
	refuse(422, "a tonne (MT) or a bag", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "BAD", "name": "Bad", "validFrom": yesterday,
		"rates": []map[string]any{{"serviceId": direct, "basis": "TRIP", "clientRate": "100"}}})
	contract := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "VND1", "name": "Synthetic vendor contract",
		"validFrom": yesterday, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "120"}, {"serviceId": indirect, "basis": "BAG", "clientRate": "4"},
			{"serviceId": transport, "basis": "MTKM", "clientRate": "3.50"}}}), "id")
	// The expense items the bills use (labour and truck hire, demurrage and wharfage), and the railway's party.
	expItem := func(code, name, sac string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "service", "hsn": sac,
			"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"}), "id")
	}
	labItem, hireItem := expItem("XLAB", "Labour charges", "998519"), expItem("XHIRE", "Truck hire", "996791")
	demItem, whfItem := expItem("XDEM", "Demurrage", "996719"), expItem("XWHF", "Wharfage", "996719")
	refuse(422, "active service item", "PUT", base+"/branches/"+br, map[string]any{"labourItemId": w.item})
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"labourItemId": labItem, "hireItemId": hireItem, "demurrageItemId": demItem, "wharfageItemId": whfItem, "railwaySupplierId": supRly})
	refuse(422, "a tonne a day or a tonne a month", "PUT", base+"/contracts/"+contract+"/rates", map[string]any{"rates": []map[string]any{{"serviceId": storage, "basis": "MT", "clientRate": "2"}}})
	w.must(204, "PUT", base+"/contracts/"+contract+"/rates", map[string]any{"rates": []map[string]any{{"serviceId": stitch, "basis": "NOS", "clientRate": "2"},
		{"serviceId": storage, "basis": "MTDAY", "clientRate": "2"}}})
	// A truck whose insurance ran out is not loaded until its papers are renewed.
	v5 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH05PP0001", "kind": "own", "capacity": "30", "insuranceUpto": "2020-01-01"}), "id")
	var setup struct {
		Sites, Gangs, GangTypes, LabourRates, Vehicles, Distances, Transporters, TruckRates []map[string]any
	}
	decode(w.must(200, "GET", base+"/setup?branch="+br, nil), &setup)
	if len(setup.Sites) != 3 || len(setup.Gangs) != 3 || len(setup.GangTypes) != 2 || len(setup.LabourRates) != 3 || len(setup.Vehicles) != 4 || len(setup.Distances) != 2 ||
		len(setup.Transporters) != 1 || len(setup.TruckRates) != 2 {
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
	refuse(422, "already entered in this company", "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": contract, "siteId": rp, "rrNo": "rr-syn-1", "placedAt": placed,
		"wagons": []map[string]any{{"wagonNo": "W5", "goods": "Urea", "rrQty": "5"}}})
	var rake struct {
		Status           string
		Wagons           []struct{ ID, WagonNo string }
		Problems         []string
		RailwayOverHours *string
		Bill             []struct{ Kind, Basis, Quantity, Rate, Amount string }
		Amount           string
		Wages            string
		Position         []map[string]any
	}
	decode(w.must(200, "GET", jp, nil), &rake)
	w1, w2 := rake.Wagons[0].ID, rake.Wagons[1].ID
	refuse(422, "Labour Charges Master first", "POST", jp+"/unloads", map[string]any{"wagonId": w1, "gangId": g3, "operation": "direct", "workDate": today, "quantity": "10"})
	refuse(422, "paid by the bag", "POST", jp+"/unloads", map[string]any{"wagonId": w2, "gangId": g2, "operation": "indirect", "workDate": today, "quantity": "58"})
	refuse(422, "no more than the bags counted", "POST", jp+"/unloads", map[string]any{"wagonId": w1, "gangId": g1, "operation": "direct", "workDate": today, "quantity": "60", "bags": 10, "damagedBags": 11})
	w.must(201, "POST", jp+"/unloads", map[string]any{"wagonId": w1, "gangId": g1, "operation": "direct", "workDate": today, "quantity": "60", "bags": 1200, "damagedBags": 6})
	w.must(201, "POST", jp+"/unloads", map[string]any{"wagonId": w2, "gangId": g2, "operation": "indirect", "workDate": today, "quantity": "58", "bags": 1160})
	// Trucks: Urea straight from the wagon, half to the warehouse and half to the party; DAP off the platform.
	load := func(source, goods, qty, vehicle, toKind, godown, party, route string) (int, []byte) {
		return w.call("POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": vehicle, "goods": goods, "source": source, "quantity": qty,
			"toKind": toKind, "godownId": godown, "party": party, "distanceId": route, "goodsValue": "40000"})
	}
	if st, b := load("wagon", "Urea", "30", v1, "godown", wh, "", toParty); st != 422 || !strings.Contains(string(b), "route to that warehouse") {
		t.Fatalf("wrong route: %d %s", st, b)
	}
	if st, b := load("wagon", "Urea", "30", "", "godown", wh, "", toWH); st != 422 || !strings.Contains(string(b), "Vehicle Master") {
		t.Fatalf("no vehicle: %d %s", st, b)
	}
	if st, b := load("wagon", "Urea", "31", v1, "godown", wh, "", toWH); st != 422 || !strings.Contains(string(b), "at most 30.000 MT") {
		t.Fatalf("over the truck's capacity: %d %s", st, b)
	}
	v3 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH01VN0001", "kind": "vendor"}), "id")
	if st, b := load("wagon", "Urea", "10", v3, "godown", wh, "", toWH); st != 422 || !strings.Contains(string(b), "vendor's own vehicle") {
		t.Fatalf("vendor's truck billed as ours: %d %s", st, b)
	}
	refuse(422, "already in the Vehicle Master", "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH01 VN 0001", "kind": "own"})
	if st, b := load("wagon", "Urea", "10", v5, "godown", wh, "", toWH); st != 422 || !strings.Contains(string(b), "insurance ran out on 01/01/2020") {
		t.Fatalf("lapsed papers: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/vehicles/"+v5+"/papers", map[string]any{"insuranceUpto": "2030-03-31"})
	weighed := func(gross, tare string) (int, []byte) {
		return w.call("POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "Urea", "source": "wagon", "quantity": "30", "toKind": "godown", "godownId": wh,
			"distanceId": toWH, "grossWt": gross, "tareWt": tare, "driver": "Synthetic driver", "ewayBillNo": "123456789012"})
	}
	if st, b := weighed("40", "9"); st != 422 || !strings.Contains(string(b), "Gross less tare is 31.000 MT") {
		t.Fatalf("weighbridge mismatch: %d %s", st, b)
	}
	if st, b := weighed("39.5", "9.5"); st != 201 {
		t.Fatalf("weighed load: %d %s", st, b)
	}
	// Goods worth more than Rs 50,000 travel with an e-way bill, and one e-way bill covers one truck.
	ewb := func(value, no string) (int, []byte) {
		return w.call("POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v2, "goods": "Urea", "source": "wagon", "quantity": "30", "toKind": "party",
			"party": "Synthetic dealer", "distanceId": toParty, "goodsValue": value, "ewayBillNo": no, "consigneeGstin": "20AAACF5678C1Z1"})
	}
	if st, b := ewb("60000", ""); st != 422 || !strings.Contains(string(b), "travel with an e-way bill") {
		t.Fatalf("no e-way bill: %d %s", st, b)
	}
	if st, b := ewb("60000", "123456789012"); st != 422 || !strings.Contains(string(b), "already on another truck") {
		t.Fatalf("e-way bill twice: %d %s", st, b)
	}
	if st, b := w.call("POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v2, "goods": "Urea", "source": "wagon", "quantity": "30", "toKind": "party",
		"party": "Synthetic dealer", "distanceId": toParty, "consigneeGstin": "20AAACF5678C1Z2", "goodsValue": "40000"}); st != 422 || !strings.Contains(string(b), "does not match the rest") {
		t.Fatalf("bad consignee GSTIN: %d %s", st, b)
	}
	for _, l := range [][]string{{"wagon", "Urea", "30", v2, "party", "", "Synthetic dealer", toParty},
		{"platform", "DAP", "29", v4, "godown", wh, "", toWH}} {
		if st, b := load(l[0], l[1], l[2], l[3], l[4], l[5], l[6], l[7]); st != 201 {
			t.Fatalf("load %v: %d %s", l, st, b)
		}
	}
	if st, b := load("platform", "DAP", "30", v1, "godown", wh, "", toWH); st != 422 || !strings.Contains(string(b), "Only 29.000 MT of DAP is on the platform") {
		t.Fatalf("over the platform: %d %s", st, b)
	}
	refuse(409, "still on the platform", "POST", jp+"/close", nil)
	// A gang switched off takes no new work; switched on again, it does.
	w.must(204, "PUT", base+"/masters/gangs/"+g3+"/active", map[string]any{"active": false})
	refuse(422, "active gang", "POST", jp+"/unloads", map[string]any{"wagonId": w1, "gangId": g3, "operation": "direct", "workDate": today, "quantity": "1"})
	w.must(204, "PUT", base+"/masters/gangs/"+g3+"/active", map[string]any{"active": true})
	refuse(404, "not found", "PUT", base+"/masters/accounts/"+g3+"/active", map[string]any{"active": false})
	refuse(422, "already used on this rake", "POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "DAP", "source": "platform", "quantity": "29", "bags": 580,
		"toKind": "godown", "godownId": wh, "distanceId": toWH, "challanNo": "r1/1", "goodsValue": "40000"})
	w.must(201, "POST", jp+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "DAP", "source": "platform", "quantity": "29", "bags": 580,
		"toKind": "godown", "godownId": wh, "distanceId": toWH, "goodsValue": "40000"})
	refuse(409, "released", "POST", jp+"/close", nil)
	w.must(204, "POST", jp+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	// Bag stitching done for the vendor: 100 bags at Rs 2.
	refuse(422, "active other service", "POST", jp+"/extras", map[string]any{"serviceId": transport, "quantity": "1"})
	w.must(201, "POST", jp+"/extras", map[string]any{"serviceId": stitch, "quantity": "100", "note": "Torn bags restitched"})
	// Every truck into custody, and every hired truck, waits on its signed challan.
	refuse(409, "Enter the receipt", "POST", jp+"/close", nil)
	var loads struct {
		Loads []struct {
			ID, ChallanNo, TruckNo, ToKind string
			Hire                           *string
			Bags                           *int
		}
	}
	decode(w.must(200, "GET", jp, nil), &loads)
	if len(loads.Loads) != 4 || loads.Loads[0].ChallanNo != "R1/1" || loads.Loads[3].ChallanNo != "R1/4" {
		t.Fatalf("truck challans: %+v", loads)
	}
	for _, l := range loads.Loads {
		got := "30"
		if l.TruckNo == "JH03DR0001" { // the direct truck's DAP arrives half a tonne short
			got = "28.5"
		} else if l.ToKind == "godown" && l.TruckNo == "JH02 AB 1234" && l.ChallanNo == "R1/4" {
			got = "29"
		} else if l.TruckNo == "BR26G7777" {
			got = "30"
		}
		if l.ToKind == "party" && l.Hire == nil {
			continue // our own truck to the party: its signed challan can come later
		}
		if l.TruckNo == "JH03DR0001" {
			refuse(422, "No more than the 29.000 MT", "PUT", jp+"/loads/"+l.ID+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "30", "receivedBy": "Synthetic keeper"})
		}
		rc := map[string]any{"receivedOn": today, "receivedQty": got, "note": "Signed challan", "receivedBy": "Synthetic keeper"}
		if l.Bags != nil {
			rc["receivedBags"] = *l.Bags
		}
		w.must(204, "PUT", jp+"/loads/"+l.ID+"/receipt", rc)
	}
	decode(w.must(200, "GET", jp, nil), &rake)
	// Direct 60 MT x 120 = 7,200; Indirect 1,160 bags x 4 = 4,640; transport (30x12 + 30x80 + 58x12 =
	// 3,456 MT-km) x 3.50 = 12,096. Wages: G1 60 MT x 40 = 2,400; G2 at RP1 1,160 bags x 1.50 = 1,740.
	// Placed 6 hours ago, released 1 hour ago: 5 hours at the siding, 2 past the railway's free time.
	if rake.RailwayOverHours == nil || *rake.RailwayOverHours != "2.00" {
		t.Fatalf("railway hours over the free time: %v", rake.RailwayOverHours)
	}
	if len(rake.Problems) != 0 || rake.Amount != "24136.00" || rake.Wages != "4140.00" || len(rake.Bill) != 4 ||
		rake.Bill[1].Basis != "BAG" || rake.Bill[1].Quantity != "1160.000" || rake.Bill[2].Basis != "MTKM" || rake.Bill[2].Quantity != "3456.000" {
		t.Fatalf("rake before close: %+v", rake)
	}
	w.must(200, "POST", jp+"/close", nil)
	// A rate changed after closing does not reach the rake: it is billed at the rates it closed with.
	w.must(204, "PUT", base+"/contracts/"+contract+"/rates", map[string]any{"rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "999"}}})
	var bill struct{ InvoiceID, InvoiceNo, Total string }
	decode(w.must(200, "POST", jp+"/bill", nil), &bill)
	var sub, cg, sg, tot string
	if err := w.pool.QueryRow(context.Background(), `SELECT subtotal::text, cgst::text, sgst::text, total::text FROM sales_invoices WHERE id = $1 AND status = 'posted'`, bill.InvoiceID).
		Scan(&sub, &cg, &sg, &tot); err != nil {
		t.Fatal(err)
	}
	if sub != "24136.00" || cg != "2172.24" || sg != "2172.24" || tot != "28480.00" {
		t.Fatalf("invoice: %s %s %s %s", sub, cg, sg, tot)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoice_lines WHERE invoice_id = '` + bill.InvoiceID + `' AND hsn_code = '996719'`); n != 4 {
		t.Fatalf("invoice lines: %d", n)
	}
	refuse(409, "already billed", "POST", jp+"/bill", nil)
	// A vendor in another state (Bihar) is billed IGST.
	// Reverse charge on transport applies only to a GST-registered vendor.
	unreg := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "VNG", "name": "Synthetic unregistered vendor", "stateCode": "10",
		"address": map[string]string{"line1": "Synthetic road", "city": "Patna", "postalCode": "800001"}, "creditDays": 7}), "id")
	refuse(422, "registered under GST", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": unreg, "code": "VNG1", "name": "Unregistered", "validFrom": yesterday,
		"transportGst": "rcm", "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}}})
	far := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "VBR", "name": "Synthetic vendor in Bihar", "stateCode": "10", "gstin": "10AAACS1234B1ZF",
		"address": map[string]string{"line1": "Synthetic road", "city": "Patna", "postalCode": "800001"}, "creditDays": 7}), "id")
	farC := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": far, "code": "VBR1", "name": "Bihar vendor", "validFrom": yesterday,
		"transportGst": "rcm", "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": transport, "basis": "MT", "clientRate": "80"}}}), "id")
	j2 := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": farC, "siteId": rp, "rrNo": "RR-SYN-BR", "placedAt": placed,
		"wagons": []map[string]any{{"wagonNo": "W1", "goods": "Cement", "rrQty": "10"}}}), "id")
	var r2 struct{ Wagons []struct{ ID string } }
	decode(w.must(200, "GET", base+"/jobs/"+j2, nil), &r2)
	w.must(201, "POST", base+"/jobs/"+j2+"/unloads", map[string]any{"wagonId": r2.Wagons[0].ID, "gangId": g1, "operation": "direct", "workDate": today, "quantity": "10", "bags": 200})
	w.must(201, "POST", base+"/jobs/"+j2+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "Cement", "source": "wagon", "quantity": "10",
		"toKind": "party", "party": "Synthetic dealer", "distanceId": toParty, "goodsValue": "40000"})
	w.must(204, "POST", base+"/jobs/"+j2+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	w.must(200, "POST", base+"/jobs/"+j2+"/close", nil)
	// A closed rake reopened to correct it: its gang bill is reversed and made again at the next close.
	var reopened struct{ CancelledBills []string }
	decode(w.must(200, "POST", base+"/jobs/"+j2+"/reopen", map[string]any{"reason": "Synthetic wrong gang entry"}), &reopened)
	if len(reopened.CancelledBills) != 1 {
		t.Fatalf("reopen: %+v", reopened)
	}
	w.must(200, "POST", base+"/jobs/"+j2+"/close", nil)
	var bill2 struct{ InvoiceID, TransportInvoiceID string }
	decode(w.must(200, "POST", base+"/jobs/"+j2+"/bill", nil), &bill2)
	if err := w.pool.QueryRow(context.Background(), `SELECT subtotal::text, cgst::text, igst::text FROM sales_invoices WHERE id = $1`, bill2.InvoiceID).Scan(&sub, &cg, &tot); err != nil {
		t.Fatal(err)
	}
	if sub != "1000.00" || cg != "0.00" || tot != "180.00" {
		t.Fatalf("inter-state invoice: %s %s %s", sub, cg, tot)
	}
	// Transport under reverse charge (GTA): its own bill, 10 MT x 80, no tax, with the RCM note.
	var notes string
	if err := w.pool.QueryRow(context.Background(), `SELECT subtotal::text, igst::text, notes FROM sales_invoices WHERE id = $1`, bill2.TransportInvoiceID).Scan(&sub, &tot, &notes); err != nil {
		t.Fatal(err)
	}
	if sub != "800.00" || tot != "0.00" || !strings.Contains(notes, "reverse charge") {
		t.Fatalf("RCM transport bill: %s %s %q", sub, tot, notes)
	}
	// Goods whose handling and transport are exempt from GST (agricultural produce, food grains): no tax.
	refuse(422, "cannot be under reverse charge", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": far, "code": "VBR2", "name": "Bad", "validFrom": yesterday,
		"transportGst": "rcm", "transportExempt": true, "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}}})
	agri := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": unreg, "code": "VNG2", "name": "Synthetic wheat contract", "validFrom": yesterday,
		"transportExempt": true, "handlingExempt": true, "workOrderNo": "WO-SYN-7",
		"rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": transport, "basis": "MT", "clientRate": "80"}}}), "id")
	w.must(201, "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": stackType, "operation": "direct", "basis": "MT", "rate": "30", "validFrom": yesterday})
	j3 := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": agri, "siteId": rp, "rrNo": "RR-SYN-WHEAT", "placedAt": placed,
		"wagons": []map[string]any{{"wagonNo": "W1", "goods": "Wheat", "rrQty": "5"}}}), "id")
	var r3 struct{ Wagons []struct{ ID string } }
	decode(w.must(200, "GET", base+"/jobs/"+j3, nil), &r3)
	w.must(201, "POST", base+"/jobs/"+j3+"/unloads", map[string]any{"wagonId": r3.Wagons[0].ID, "gangId": g3, "operation": "direct", "workDate": today, "quantity": "5"})
	w.must(201, "POST", base+"/jobs/"+j3+"/loads", map[string]any{"loadDate": today, "vehicleId": v1, "goods": "Wheat", "source": "wagon", "quantity": "5", "toKind": "party",
		"party": "Synthetic mill", "distanceId": toParty, "ewayExempt": "annexure"})
	w.must(204, "POST", base+"/jobs/"+j3+"/release", map[string]any{"releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)})
	w.must(200, "POST", base+"/jobs/"+j3+"/close", nil)
	var bill3 struct{ InvoiceID string }
	decode(w.must(200, "POST", base+"/jobs/"+j3+"/bill", nil), &bill3)
	var ref3 string
	if err := w.pool.QueryRow(context.Background(), `SELECT subtotal::text, igst::text, notes, reference FROM sales_invoices WHERE id = $1`, bill3.InvoiceID).Scan(&sub, &tot, &notes, &ref3); err != nil {
		t.Fatal(err)
	}
	if sub != "900.00" || tot != "0.00" || !strings.Contains(notes, "Exempt from GST") || !strings.Contains(ref3, "WO-SYN-7") {
		t.Fatalf("exempt bill: %s %s %q %q", sub, tot, notes, ref3)
	}

	// Closing made the expense bills, posted to each party's ledger: G1 60 MT x 40 = 2,400; G2 at RP1
	// 1,160 bags x 1.50 = 1,740; the local transporter one trip Rs 6,000; the truck owner 29 MT x 50 =
	// 1,450. The second rake's gang bill (G1, 10 MT x 40 = 400) came with its close.
	billOf := func(code string) string {
		t.Helper()
		var total string
		if err := w.pool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(p.total::text, ',' ORDER BY p.created_at), '') FROM purchase_bills p JOIN suppliers s ON s.id = p.supplier_id
			WHERE s.code = $1 AND p.status = 'posted'`, code).Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	// The direct truck is paid on the 28.5 MT that arrived (x Rs 50 = 1,425).
	if b1, b2, bt, bo := billOf("SG1"), billOf("SG2"), billOf("STR"), billOf("SOWN"); b1 != "2400.00,400.00" || b2 != "1740.00" || bt != "6000.00" || bo != "1425.00" {
		t.Fatalf("expense bills: G1 %s, G2 %s, transporter %s, owner %s", b1, b2, bt, bo)
	}
	// The local transporter is a GTA not charging GST: its hire bill is under reverse charge, GST 5%
	// (Rs 300) recorded and paid by us, the transporter owed Rs 6,000; the RCM payable carries the tax.
	var rcGST, rcmPayable string
	var rcFlag bool
	if err := w.pool.QueryRow(context.Background(), `SELECT p.reverse_charge, (p.cgst + p.sgst + p.igst)::text,
		(SELECT COALESCE(sum(l.credit - l.debit), 0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		  WHERE e.source_id = p.id AND a.name = 'GST payable under reverse charge')
		FROM purchase_bills p JOIN suppliers s ON s.id = p.supplier_id WHERE s.code = 'STR' AND p.status = 'posted'`).Scan(&rcFlag, &rcGST, &rcmPayable); err != nil {
		t.Fatal(err)
	}
	if !rcFlag || rcGST != "300.00" || rcmPayable != "300.00" {
		t.Fatalf("GTA hire under RCM: rc %v, GST %s, RCM payable %s", rcFlag, rcGST, rcmPayable)
	}
	// TDS guide: the transporter (a firm by its PAN) at 2%, below the 194C limits.
	var tdsRep struct {
		Rows []struct {
			Party, Rate, TDS string
			Applies          bool
		}
	}
	decode(w.must(200, "GET", base+"/reports/tds?branch="+br+"&from="+yesterday+"&to="+today, nil), &tdsRep)
	var trRow bool
	for _, r := range tdsRep.Rows {
		if strings.HasPrefix(r.Party, "STR ") {
			trRow = r.Rate == "2" && !r.Applies && r.TDS == "0"
		}
	}
	if !trRow {
		t.Fatalf("TDS guide: %+v", tdsRep)
	}
	if n := w.count(`SELECT count(*) FROM purchase_bills WHERE status = 'cancelled'`); n != 1 {
		t.Fatalf("reversed bills: %d", n)
	}
	var eb struct {
		Bills []struct {
			ID, Kind, Party, Amount string
			CancelReason            *string
		}
	}
	decode(w.must(200, "GET", base+"/expense-bills?branch="+br, nil), &eb)
	if len(eb.Bills) != 7 { // six live (the wheat rake's gang too) and the one reversed by the reopening
		t.Fatalf("expense bill list: %+v", eb)
	}
	// A wrong gang bill is cancelled (reversed) and made again from the rake.
	var g2bill string
	for _, b := range eb.Bills {
		if b.Kind == "labour" && b.Amount == "1740.00" && b.CancelReason == nil {
			g2bill = b.ID
		}
	}
	w.must(204, "POST", base+"/labour/bills/"+g2bill+"/cancel", map[string]any{"reason": "Synthetic wrong gang"})
	if billOf("SG2") != "" {
		t.Fatal("cancelled gang bill still posted")
	}
	var again struct{ Bills []string }
	decode(w.must(201, "POST", jp+"/expenses", nil), &again)
	if len(again.Bills) != 1 || billOf("SG2") != "1740.00" {
		t.Fatalf("gang bill made again: %+v %s", again, billOf("SG2"))
	}
	refuse(409, "billed already", "POST", jp+"/expenses", nil)
	// Demurrage paid to the railway: 2 wagons x 3.5 hours x Rs 150 = Rs 1,050, a bill to the railway's ledger.
	var dem struct{ PurchaseBillNo, Amount string }
	decode(w.must(201, "POST", jp+"/railway-charges", map[string]any{"kind": "demurrage", "chargeDate": today, "units": "2", "period": "3.5", "rate": "150",
		"circular": "Synthetic circular 1/2026", "receiptNo": "RLY-MR-1"}), &dem)
	if dem.Amount != "1050.00" || billOf("SRLY") != "1050.00" {
		t.Fatalf("demurrage: %+v %s", dem, billOf("SRLY"))
	}
	// A loader hired for the rake: 3 hours at Rs 1,200, a bill to the loader's owner; a wrong one is cancelled.
	supJCB := supplier("SJCB", "Synthetic loader owner")
	jcbItem := expItem("XJCB", "Loader hire", "997319")
	var jcb struct{ ID, Amount, PurchaseBillNo string }
	decode(w.must(201, "POST", jp+"/other-expenses", map[string]any{"supplierId": supJCB, "itemId": jcbItem, "expenseDate": today, "description": "JCB loader hire",
		"quantity": "3", "rate": "1200"}), &jcb)
	if jcb.Amount != "3600.00" || billOf("SJCB") != "3600.00" {
		t.Fatalf("loader hire: %+v", jcb)
	}
	w.must(204, "POST", base+"/other-expenses/"+jcb.ID+"/cancel", map[string]any{"reason": "Synthetic entered twice"})
	if billOf("SJCB") != "" {
		t.Fatal("cancelled loader bill still posted")
	}
	refuse(422, "already posted", "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": unloadType, "operation": "direct", "basis": "MT", "rate": "45", "validFrom": today})
	refuse(422, "already billed on or after", "POST", base+"/truck-rates", map[string]any{"branchId": br, "distanceId": toWH, "basis": "MT", "rate": "55", "validFrom": today})

	// Custody: the warehouse holds 30 MT Urea and 58 MT DAP for the vendor and hands out no more.
	var cust struct {
		Godowns []struct{ Goods, Balance string }
	}
	decode(w.must(200, "GET", base+"/custody?branch="+br, nil), &cust)
	held := map[string]string{}
	for _, g := range cust.Godowns {
		held[g.Goods] = g.Balance
	}
	if held["Urea"] != "30" || held["DAP"] != "57.5" {
		t.Fatalf("custody: %+v", cust)
	}
	issue := func(qty string) (int, []byte) {
		return w.call("POST", base+"/godown-issues", map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "DAP", "issueDate": today,
			"quantity": qty, "bags": 400, "truckNo": "BR01X1", "party": "Synthetic dealer", "goodsValue": "40000", "vendorOrder": "DO-SYN-1"})
	}
	if st, b := issue("20"); st != 201 {
		t.Fatalf("issue: %d %s", st, b)
	}
	if st, b := issue("50"); st != 422 {
		t.Fatalf("over-issue: %d %s", st, b)
	}
	// Nothing goes out on a day before the goods arrived.
	if st, b := w.call("POST", base+"/godown-issues", map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "DAP", "issueDate": yesterday,
		"quantity": "1", "bags": 20, "truckNo": "BR01X1", "party": "Synthetic dealer", "goodsValue": "40000", "vendorOrder": "DO-SYN-1"}); st != 422 || !strings.Contains(string(b), "only 0.000 MT") {
		t.Fatalf("delivery before arrival: %d %s", st, b)
	}
	// A wrong delivery is cancelled and the goods count as held again.
	var wrong struct{ ID string }
	decode(w.must(201, "POST", base+"/godown-issues", map[string]any{"branchId": br, "godownId": wh, "customerId": w.cust, "goods": "DAP", "issueDate": today,
		"quantity": "1", "bags": 20, "truckNo": "BR01X2", "party": "Synthetic dealer", "goodsValue": "40000", "vendorOrder": "DO-SYN-2"}), &wrong)
	w.must(204, "POST", base+"/godown-issues/"+wrong.ID+"/cancel", map[string]any{"reason": "Synthetic wrong truck"})
	// Inside custody: 5 MT Urea shifted to the godown; 0.5 MT DAP found short at the warehouse check.
	refuse(422, "only 30.000 MT", "POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "Urea", "kind": "transfer", "moveDate": today,
		"fromGodownId": wh, "toGodownId": gd, "quantity": "31", "truckNo": "JH02AB1234", "reason": "Synthetic shift", "goodsValue": "40000"})
	shift := w.field(w.must(201, "POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "Urea", "kind": "transfer", "moveDate": today,
		"fromGodownId": wh, "toGodownId": gd, "quantity": "5", "truckNo": "JH02AB1234", "reason": "Synthetic space in the warehouse", "goodsValue": "40000"}), "id")
	w.must(204, "PUT", base+"/custody-moves/"+shift+"/receipt", map[string]any{"receivedOn": today, "receivedQty": "5", "receivedBy": "Synthetic godown keeper"})
	w.must(201, "POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "DAP", "kind": "shortage", "moveDate": today,
		"fromGodownId": wh, "quantity": "0.5", "bags": 10, "reason": "Synthetic monthly physical check"})
	// Storage: today custody ends with 30 MT Urea (25 + 5 shifted) and 37 MT DAP = 67 tonne-days at Rs 2.
	var stor struct{ MTDays, Amount, InvoiceNo string }
	decode(w.must(200, "GET", base+"/storage?branch="+br+"&customer="+w.cust+"&from="+today+"&to="+today, nil), &stor)
	if stor.MTDays != "67.000" || stor.Amount != "134.00" {
		t.Fatalf("storage preview: %+v", stor)
	}
	decode(w.must(201, "POST", base+"/storage-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": today, "to": today}), &stor)
	if stor.InvoiceNo == "" || stor.Amount != "134.00" {
		t.Fatalf("storage bill: %+v", stor)
	}
	// Once storage is billed for today, today's custody can no longer change.
	refuse(409, "billed up to", "POST", base+"/custody-moves", map[string]any{"branchId": br, "customerId": w.cust, "goods": "DAP", "kind": "shortage", "moveDate": today,
		"fromGodownId": wh, "quantity": "0.1", "reason": "Synthetic late check"})
	refuse(422, "is billed already", "POST", base+"/storage-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": yesterday, "to": today})

	// Reports.
	var veh struct {
		Rows []struct {
			VehicleNo, Quantity, MTKm string
			Trips                     int
		}
	}
	decode(w.must(200, "GET", base+"/reports/vehicles?branch="+br+"&from="+today+"&to="+today, nil), &veh)
	if len(veh.Rows) != 3 || veh.Rows[1].VehicleNo != "JH02 AB 1234" || veh.Rows[1].Trips != 4 || veh.Rows[1].MTKm != "1908" {
		t.Fatalf("vehicle report: %+v", veh)
	}
	for _, rep := range []string{"jobs", "clients", "gangs", "turnaround", "vouchers", "railway", "profit", "custody"} {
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
