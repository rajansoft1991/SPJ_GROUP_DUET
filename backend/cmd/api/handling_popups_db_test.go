package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"spjerp/internal/auth"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestHandlingRackPopups: the whole Rack Receive voucher (Rajan's brief, 29 Dec 2026) on the
// synthetic suggestion: 1,000 bags on two wagons, 10 short and 2 excess = 992 net, 800 Direct and 192
// Indirect. Receive New Rack with a second DA/RR/CRR set; Admin Charge from the charge master;
// Wagon Entry; Distribution split by two godowns (Transfer); Local and Rack Movement challans with
// parties from the masters, Match across wagons (one challan on two wagons, one wagon on three
// challans), cancel and activate, no delete of an issued challan, a repeated Add counted once, and a reconciled Close Rack.
func TestHandlingRackPopups(t *testing.T) {
	w := newBillingWorld(t, "handling")
	base := w.base + "/handling"
	br := w.br.String()
	g := w.g
	refuse := func(want int, text, method, path string, body any) {
		t.Helper()
		if st, b := w.call(method, path, body); st != want || !strings.Contains(string(b), text) {
			t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, text, st, b)
		}
	}
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	svcItem := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSVC", "name": "Handling service", "kind": "service", "hsn": "996719",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"}), "id")
	direct := w.field(w.must(201, "POST", base+"/services", map[string]any{"code": "D", "name": "Direct unloading", "kind": "direct", "itemId": svcItem}), "id")
	indirect := w.field(w.must(201, "POST", base+"/services", map[string]any{"code": "I", "name": "Indirect unloading", "kind": "indirect", "itemId": svcItem}), "id")
	rp := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "RP", "name": "Synthetic Rack Point", "kind": "rake_point"}), "id")
	wh1 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "CHT", "name": "Synthetic Chetna Warehouse", "kind": "warehouse"}), "id")
	wh2 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "PPA", "name": "Synthetic Agarwal Warehouse", "kind": "warehouse"}), "id")
	gd1 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "BZS", "name": "Bazar Samiti", "kind": "godown", "parentId": wh1}), "id")
	gd2 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "PKH", "name": "Pokharaha", "kind": "godown", "parentId": wh1}), "id")
	gd3 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "AGW", "name": "Agarwal godown", "kind": "godown", "parentId": wh2}), "id")
	refuse(422, "Only a godown", "POST", base+"/sites", map[string]any{"branchId": br, "code": "X", "name": "X", "kind": "warehouse", "parentId": wh1})
	w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SC", "name": "Synthetic contract",
		"validFrom": day(-10), "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": indirect, "basis": "MT", "clientRate": "150"}}})
	gt := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "RKPT", "name": "Rkpt"}), "id")
	gang := w.field(w.must(201, "POST", base+"/gangs", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic gang", "gangTypeId": gt, "supplierId": w.sup, "headcount": 10}), "id")
	for _, op := range []string{"direct", "indirect"} {
		w.must(201, "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": gt, "operation": op, "basis": "MT", "rate": "40", "validFrom": day(-10)})
	}
	expItem := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "service", "hsn": "998519",
			"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"}), "id")
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"labourItemId": expItem("XLAB", "Labour charges"), "hireItemId": expItem("XHIRE", "Truck hire"),
		"demurrageItemId": expItem("XDEM", "Demurrage"), "wharfageItemId": expItem("XWHF", "Wharfage"), "railwaySupplierId": w.sup})
	rt := w.field(w.must(201, "POST", base+"/rake-lookups", map[string]any{"kind": "rake_type", "name": "01-21 Wagon"}), "id")
	siding := w.field(w.must(201, "POST", base+"/rake-lookups", map[string]any{"kind": "admin_charge", "name": "Siding admin charge"}), "id")
	t1 := w.field(w.must(201, "POST", base+"/transporters", map[string]any{"branchId": br, "code": "T1", "name": "Synthetic Chetna Enterprises", "supplierId": w.sup}), "id")
	t2 := w.field(w.must(201, "POST", base+"/transporters", map[string]any{"branchId": br, "code": "T2", "name": "Synthetic Agarwal", "supplierId": w.sup}), "id")
	// A product of 45 kg bags, 100 bags on a rake of 2 wagons.
	w.run(`INSERT INTO units_of_measure (group_id, code, name, dimension, base_factor, decimals) VALUES ($1, 'KGX', 'Kilogram test', 'mass', 1, 3) ON CONFLICT (group_id, code) DO NOTHING`, g)
	pg, maker, bag := uuid.New(), uuid.New(), uuid.New()
	w.run(`INSERT INTO product_groups (id, group_id, code, name) VALUES ($1, $2, 'FERT', 'Fertilizer')`, pg, g)
	w.run(`INSERT INTO manufacturers (id, group_id, code, name) VALUES ($1, $2, 'SYNF', 'Synthetic Fertiliser Co')`, maker, g)
	w.run(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code) VALUES ($1, $2, 'BAG45', 'Bag 45 kg', 'Bag', 45, 'KGX')`, bag, g)
	pid := w.field(w.must(201, "POST", w.base+"/masters/products", map[string]any{"code": "SYNUREA", "name": "Synthetic Neem Urea", "kind": "goods", "hsn": "3102",
		"gstRate": "5", "productGroupId": pg.String()}), "id")
	w.run(`UPDATE products SET approval_status = 'approved', unit_code = 'KGX' WHERE id = $1`, pid)
	w.must(http.StatusOK, "PUT", w.base+"/masters/products/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{
		{"manufacturerId": maker.String(), "packingSizeIds": []string{bag.String()}}}})
	item := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"productId": pid, "code": "SUREA", "name": "Synthetic Neem Urea (45 Kg)"}), "id")
	arrived := time.Now().Add(-30 * time.Hour).UTC()
	// Receive New Rack, with a second DA/RR/CRR set. An R.R. already on a live rake is refused.
	receive := map[string]any{"branchId": br, "customerId": w.cust, "siteId": rp, "rakeDate": day(-1), "placedAt": arrived.Format(time.RFC3339), "wagonCount": 2, "rakeTypeId": rt,
		"papers": []map[string]any{{"daNo": "26JD0042", "daDate": day(-2), "rrNo": "262010395", "rrDate": day(-1), "crrNo": "CJRN20000325", "crrDate": day(-1)},
			{"daNo": "26JD0043", "rrNo": "262010396", "crrNo": "CJRN20000326"}},
		"demurrageHours": "5", "demurrageAmount": "16538"}
	refuse(422, "given twice", "POST", base+"/jobs", map[string]any{"branchId": br, "customerId": w.cust, "siteId": rp, "rakeDate": day(-1), "placedAt": arrived.Format(time.RFC3339),
		"papers": []map[string]any{{"rrNo": "X1"}, {"rrNo": "x1"}}})
	job := w.field(w.must(201, "POST", base+"/jobs", receive), "id")
	receive["papers"] = []map[string]any{{"rrNo": "OTHER-1"}, {"rrNo": "262010396"}}
	refuse(422, "already on rack 1", "POST", base+"/jobs", receive)
	jb := base + "/jobs/" + job
	line := w.field(w.must(201, "POST", jb+"/products", map[string]any{"itemId": item, "manufacturerId": maker.String(), "packingSizeId": bag.String(),
		"batchDate": day(-1), "quantity": "1000", "wagons": 2}), "id")

	type rake struct {
		Version  int
		Status   string
		Problems []string
		Rack     struct {
			RefNo         string
			Papers        []struct{ RRNo string }
			AdminCharges  []struct{ ID, Amount, Particular string }
			WagonEntries  []struct{ ID, WagonNo, Total, Direct, Indirect, AltQuantity, Matched string }
			Distributions []struct {
				ID, Quantity, Total string
				Godowns             []struct{ Godown, Quantity string }
			}
			Challans []struct {
				ID, ChallanNo, Movement, Status, Total, Godown, Matched, Quantity string
			}
			Totals      struct{ Received, Handled, HandledNet, Distributed, Moved, MovedNet, AdminAmount string }
			Allocations []struct{ Godown, Allocated, Moved string }
			Problems    []string
		}
		Loads []struct{ Source, Quantity, To, ChallanNo string }
	}
	read := func() rake {
		t.Helper()
		var v rake
		if err := json.Unmarshal(w.must(200, "GET", jb, nil), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := read(); len(v.Rack.Papers) != 2 || v.Rack.Papers[1].RRNo != "262010396" || !strings.HasPrefix(v.Rack.RefNo, "RR") {
		t.Fatalf("papers: %+v", v.Rack)
	}

	// Admin Charge from the charge master.
	w.must(201, "POST", jb+"/admin-charges", map[string]any{"particularId": siding, "amount": "500", "remarks": "Synthetic siding fee"})
	refuse(422, "charge master", "POST", jb+"/admin-charges", map[string]any{"particularId": rt, "amount": "10"})
	refuse(422, "amount above 0", "POST", jb+"/admin-charges", map[string]any{"particularId": siding, "amount": "0"})
	if v := read(); v.Rack.Totals.AdminAmount != "500.00" || v.Rack.AdminCharges[0].Particular != "Siding admin charge" {
		t.Fatalf("admin charges: %+v", v.Rack.AdminCharges)
	}

	// Wagon Entry: W1 500 bags, 10 short, 192 Indirect; W2 500 bags, 2 excess, all Direct. The same Add
	// sent twice with one request key saves once.
	key := map[string]string{"Idempotency-Key": uuid.NewString()}
	we := map[string]any{"wagonNo": "ec56177", "productId": line, "quantity": "500", "shortage": "10", "indirect": "192", "gangId": gang}
	st, b1 := w.callH("POST", jb+"/wagon-entries", we, key)
	st2, b2 := w.callH("POST", jb+"/wagon-entries", we, key)
	if st != 201 || st2 != 200 || w.field(b1, "id") != w.field(b2, "id") {
		t.Fatalf("repeated Add: %d %s / %d %s", st, b1, st2, b2)
	}
	w1 := w.field(b1, "id")
	refuse(422, "other wagons already take 500", "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "W2", "productId": line, "quantity": "501", "gangId": gang})
	refuse(422, "Indirect is more", "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "W2", "productId": line, "quantity": "500", "indirect": "503", "gangId": gang})
	refuse(422, "leaves nothing", "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "W2", "productId": line, "quantity": "5", "shortage": "6", "gangId": gang})
	w2 := w.field(w.must(201, "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "CR17540", "productId": line, "quantity": "500", "excess": "2", "gangId": gang}), "id")
	v := read()
	if len(v.Rack.WagonEntries) != 2 || v.Rack.WagonEntries[1].WagonNo != "EC56177" || v.Rack.WagonEntries[1].Total != "490.000" || v.Rack.WagonEntries[1].Direct != "298.000" ||
		v.Rack.WagonEntries[1].Indirect != "192.000" || v.Rack.WagonEntries[1].AltQuantity != "22.500" || v.Rack.Totals.Handled != "1000.000" || v.Rack.Totals.HandledNet != "992.000" {
		t.Fatalf("wagon entries: %+v %+v", v.Rack.WagonEntries, v.Rack.Totals)
	}
	refuse(409, "use this product line", "DELETE", jb+"/products/"+line, nil)

	// Distribution: 1,000 to the Chetna warehouse, its 992 net split by two godowns (Transfer).
	refuse(422, "more than this distribution's net", "POST", jb+"/distributions", map[string]any{"productId": line, "wagons": 2, "quantity": "1000", "shortage": "10", "excess": "2",
		"transporterId": t1, "warehouseId": wh1, "godowns": []map[string]any{{"warehouseId": wh1, "godownId": gd1, "quantity": "993"}}})
	refuse(422, "given twice", "POST", jb+"/distributions", map[string]any{"productId": line, "quantity": "1000", "transporterId": t1, "warehouseId": wh1,
		"godowns": []map[string]any{{"warehouseId": wh1, "godownId": gd1, "quantity": "1"}, {"warehouseId": wh1, "godownId": gd1, "quantity": "1"}}})
	refuse(422, "godown of the chosen warehouse", "POST", jb+"/distributions", map[string]any{"productId": line, "quantity": "1000", "transporterId": t1, "warehouseId": wh1,
		"godowns": []map[string]any{{"warehouseId": wh1, "godownId": gd3, "quantity": "1"}}})
	refuse(422, "this distribution's warehouse", "POST", jb+"/distributions", map[string]any{"productId": line, "quantity": "1000", "transporterId": t1, "warehouseId": wh1,
		"godowns": []map[string]any{{"warehouseId": wh2, "godownId": gd3, "quantity": "1"}}})
	d1 := w.field(w.must(201, "POST", jb+"/distributions", map[string]any{"productId": line, "wagons": 2, "quantity": "1000", "shortage": "10", "excess": "2", "transporterId": t1, "warehouseId": wh1,
		"godowns": []map[string]any{{"warehouseId": wh1, "godownId": gd1, "quantity": "600"}, {"warehouseId": wh1, "godownId": gd2, "quantity": "392"}}}), "id")
	refuse(422, "already distributed", "POST", jb+"/distributions", map[string]any{"productId": line, "quantity": "1", "transporterId": t2, "warehouseId": wh2})
	// A saved line keeps its product, wagons, quantity, transporter and warehouse.
	refuse(409, "keeps its product", "PUT", jb+"/distributions/"+d1, map[string]any{"productId": line, "wagons": 2, "quantity": "999", "shortage": "10", "excess": "2", "transporterId": t1, "warehouseId": wh1})
	// Re-editing the line does not count its own split twice.
	w.must(200, "PUT", jb+"/distributions/"+d1, map[string]any{"productId": line, "wagons": 2, "quantity": "1000", "shortage": "10", "excess": "2", "transporterId": t1, "warehouseId": wh1,
		"godowns": []map[string]any{{"warehouseId": wh1, "godownId": gd1, "quantity": "600"}, {"warehouseId": wh1, "godownId": gd2, "quantity": "392"}}})
	if v := read(); len(v.Rack.Distributions) != 1 || v.Rack.Distributions[0].Total != "992.000" || len(v.Rack.Distributions[0].Godowns) != 2 || v.Rack.Totals.Distributed != "1000.000" {
		t.Fatalf("distribution: %+v", v.Rack.Distributions)
	}

	// Parties from the H&T masters, with roles; a party without the role is refused.
	pa := w.field(w.must(201, "POST", base+"/parties", map[string]any{"name": "Synthetic eBazar Store", "address": "1 Synthetic Road, Garhwa", "warehousing": true, "consignee": true, "consignor": true}), "id")
	pb := w.field(w.must(201, "POST", base+"/parties", map[string]any{"name": "Synthetic PACS", "consignee": true}), "id")
	refuse(422, "role", "POST", base+"/parties", map[string]any{"name": "No role"})

	ch := func(mv, qty string, godown, wh string, wagons []map[string]any, extra map[string]any) map[string]any {
		m := map[string]any{"movement": mv, "productId": line, "quantity": qty, "truckNo": "JH19A" + qty, "transporterId": t1, "warehouseId": wh, "godownId": godown, "gangId": gang, "wagons": wagons}
		for k, x := range extra {
			m[k] = x
		}
		return m
	}
	rackParties := map[string]any{"whPartyId": pa, "consigneeId": pa, "consignorId": pa}
	// L1: 600 bags, matched W1 490 + W2 110 (one challan on two wagons).
	refuse(422, "has 490.000 left to match", "POST", jb+"/challans", ch("local", "600", gd1, wh1, []map[string]any{{"wagonId": w1, "quantity": "491"}}, nil))
	refuse(422, "more than the challan's", "POST", jb+"/challans", ch("local", "600", gd1, wh1, []map[string]any{{"wagonId": w1, "quantity": "490"}, {"wagonId": w2, "quantity": "111"}}, nil))
	l1 := w.field(w.must(201, "POST", jb+"/challans", ch("local", "600", gd1, wh1, []map[string]any{{"wagonId": w1, "quantity": "490"}, {"wagonId": w2, "quantity": "110"}}, nil)), "id")
	// R1: 300 bags to the party, from W2; the consignor must be a party kept as consignor.
	refuse(422, "kept for this role", "POST", jb+"/challans", ch("rack", "300", gd2, wh1, nil, map[string]any{"whPartyId": pa, "consigneeId": pa, "consignorId": pb}))
	// Challan choices follow the rack's Distribution: another transporter, a warehouse or godown outside its split, or more than the godown's share, are refused.
	other := ch("rack", "300", gd2, wh1, nil, rackParties)
	other["transporterId"] = t2
	refuse(422, "transporter this rack's Distribution", "POST", jb+"/challans", other)
	refuse(422, "warehouse this rack's Distribution", "POST", jb+"/challans", ch("rack", "300", gd3, wh2, nil, rackParties))
	refuse(422, "At most 392.000 can move to this godown", "POST", jb+"/challans", ch("rack", "393", gd2, wh1, nil, rackParties))
	r1 := w.field(w.must(201, "POST", jb+"/challans", ch("rack", "300", gd2, wh1, []map[string]any{{"wagonId": w2, "quantity": "300"}}, rackParties)), "id")
	// L2: 92 bags to the other warehouse's godown, from W2 (one wagon on three challans).
	l2 := w.field(w.must(201, "POST", jb+"/challans", ch("local", "92", gd2, wh1, []map[string]any{{"wagonId": w2, "quantity": "92"}}, nil)), "id")
	refuse(422, "At most 0.000 can move to this godown", "POST", jb+"/challans", ch("local", "1", gd2, wh1, []map[string]any{{"wagonId": w2, "quantity": "1"}}, nil))
	v = read()
	if len(v.Rack.Challans) != 3 || v.Rack.Challans[0].ChallanNo != "LMV01" || v.Rack.Challans[1].ChallanNo != "LMV02" || v.Rack.Challans[2].ChallanNo != "RMV01" ||
		v.Rack.Totals.Moved != "992.000" || v.Rack.WagonEntries[0].Matched != "502.000" || v.Rack.Challans[0].Matched != "600.000" {
		t.Fatalf("challans: %+v %+v", v.Rack.Challans, v.Rack.Totals)
	}
	// A challan keeps its movement; editing it keeps its own matches.
	refuse(409, "keeps its movement", "PUT", jb+"/challans/"+l2, ch("rack", "92", gd2, wh1, []map[string]any{{"wagonId": w2, "quantity": "92"}}, rackParties))
	w.must(200, "PUT", jb+"/challans/"+l2, ch("local", "92", gd2, wh1, []map[string]any{{"wagonId": w2, "quantity": "92"}}, map[string]any{"remarks": "Edited"}))
	// Cutting W2 below what challans hold is refused.
	refuse(409, "more than its new total", "PUT", jb+"/wagon-entries/"+w2, map[string]any{"wagonNo": "CR17540", "productId": line, "quantity": "500", "gangId": gang})
	refuse(409, "matched to this wagon", "DELETE", jb+"/wagon-entries/"+w2, nil)
	// Cancel releases L2's wagon quantity and its truck; a repeated cancel changes nothing; delete only once cancelled.
	refuse(409, "cancel it instead", "DELETE", jb+"/challans/"+l2, nil)
	w.must(204, "POST", jb+"/challans/"+l2+"/cancel", nil)
	w.must(204, "POST", jb+"/challans/"+l2+"/cancel", nil)
	if v := read(); v.Rack.Totals.Moved != "900.000" || v.Rack.WagonEntries[0].Matched != "410.000" || v.Rack.Challans[1].Status != "cancelled" {
		t.Fatalf("cancelled: %+v %+v", v.Rack.Totals, v.Rack.WagonEntries)
	}
	refuse(409, "cancelled", "PUT", jb+"/challans/"+l2, ch("local", "92", gd2, wh1, nil, nil))
	// While L2 is cancelled, another challan takes W2's 92; activating L2 then finds its wagon taken.
	l3 := w.field(w.must(201, "POST", jb+"/challans", ch("local", "92", gd2, wh1, []map[string]any{{"wagonId": w2, "quantity": "92"}}, nil)), "id")
	refuse(409, "matched to other challans: Wagon ", "POST", jb+"/challans/"+l2+"/activate", nil)
	w.must(204, "POST", jb+"/challans/"+l3+"/cancel", nil)
	w.must(204, "POST", jb+"/challans/"+l3+"/cancel", nil)
	// The last challan, cancelled, cannot be deleted; the next challan takes a new number and the old row stays.
	refuse(409, "stays in the register", "DELETE", jb+"/challans/"+l3, nil)
	l4 := w.field(w.must(201, "POST", jb+"/challans", ch("local", "1", gd2, wh1, nil, nil)), "id")
	if v := read(); len(v.Rack.Challans) != 5 || v.Rack.Challans[2].ChallanNo != "LMV03" || v.Rack.Challans[2].Status != "cancelled" || v.Rack.Challans[3].ChallanNo != "LMV04" {
		t.Fatalf("numbers: %+v", v.Rack.Challans)
	}
	w.must(204, "POST", jb+"/challans/"+l4+"/cancel", nil)
	w.must(204, "POST", jb+"/challans/"+l2+"/activate", nil)
	_ = r1
	_ = l1

	// Close Rack: the departure, then a rake reconciled on original (1,000) and net (992) quantities.
	v = read()
	for _, p := range v.Problems {
		if strings.Contains(p, "Wagon Entry") || strings.Contains(p, "challans move") || strings.Contains(p, "matched to wagons") || strings.Contains(p, "platform") {
			t.Fatalf("not reconciled: %v", v.Problems)
		}
	}
	upd := map[string]any{"siteId": rp, "customerId": w.cust, "rakeDate": day(-1), "placedAt": arrived.Format(time.RFC3339), "releasedAt": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
		"wagonCount": 2, "rakeTypeId": rt, "papers": []map[string]any{{"daNo": "26JD0042", "rrNo": "262010395"}, {"daNo": "26JD0043", "rrNo": "262010396", "crrNo": "CJRN20000326"}}}
	w.must(204, "PUT", jb+"/rack", upd)
	if v := read(); len(v.Problems) != 0 {
		t.Fatalf("problems before close: %v", v.Problems)
	}
	// The refusal checks the rake's branch first: a user who edits rakes only at another branch of the
	// same company is denied without the challan number.
	{
		loc2, br2, role, uid := uuid.New(), uuid.New(), uuid.New(), uuid.New()
		w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIB2', 'Second branch')`, loc2, w.g, w.co)
		w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIB2', 'Second branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br2, w.co, loc2)
		w.run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) SELECT $1, $2, business_type_id FROM branch_business_types WHERE branch_id = $3`, br2, w.co, w.br)
		w.run(`INSERT INTO plugin_branches (company_id, branch_id, code, enabled) VALUES ($1, $2, 'handling', true)`, w.co, br2)
		w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'HT_B2', 'Synthetic H&T clerk, branch 2')`, role, w.g)
		w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'handling.job' AND a.code IN ('VIEW', 'EDIT')`, role)
		hash, err := auth.HashPassword("Synthetic-HT-Branch2-1")
		if err != nil {
			t.Fatal(err)
		}
		w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'ht.branch2@example.invalid', 'Synthetic branch 2 clerk', $2)`, uid, hash)
		w.run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), uid, role, br2)
		jar, _ := cookiejar.New(nil)
		other := &http.Client{Jar: jar}
		if st, b := call(t, other, w.baseURL, "POST", "/auth/login", map[string]string{"email": "ht.branch2@example.invalid", "password": "Synthetic-HT-Branch2-1"}, nil); st != 200 {
			t.Fatalf("branch 2 login: %d %s", st, b)
		}
		// The rake is not the user's: answered as for any rake out of scope, the same as reading it.
		if st, b := call(t, other, w.baseURL, "GET", jb, nil, nil); st != 403 && st != 404 {
			t.Fatalf("other branch's read: %d %s", st, b)
		}
		st, b := call(t, other, w.baseURL, "DELETE", jb+"/challans/"+l3, nil, nil)
		if (st != 403 && st != 404) || strings.Contains(string(b), "LMV") {
			t.Fatalf("other branch's delete: %d %s", st, b)
		}
		if v := read(); v.Rack.Challans[2].ChallanNo != "LMV03" || v.Rack.Challans[2].Status != "cancelled" {
			t.Fatalf("after the other branch's try: %+v", v.Rack.Challans[2])
		}
	}
	// Registered Vehicle: an edit keeps the truck it saved even after the Truck Master closes it; a new
	// challan cannot take a closed truck.
	{
		veh := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH03SYN7001", "kind": "own"}), "id")
		edit := ch("rack", "300", gd2, wh1, []map[string]any{{"wagonId": w2, "quantity": "300"}}, rackParties)
		edit["vehicleId"], edit["truckNo"] = veh, ""
		w.must(200, "PUT", jb+"/challans/"+r1, edit)
		w.must(204, "PUT", base+"/masters/vehicles/"+veh+"/active", map[string]any{"active": false})
		edit["remarks"] = "Same truck after it was closed"
		w.must(200, "PUT", jb+"/challans/"+r1, edit)
		fresh := ch("local", "1", gd1, wh1, nil, nil)
		fresh["vehicleId"], fresh["truckNo"] = veh, ""
		refuse(422, "active registered vehicle", "POST", jb+"/challans", fresh)
	}
	// Party master link: an H&T party may point to one approved Party of the group; the picker list
	// carries its code, current address's State, District, Block and PIN, and for a user who may view
	// the Party master its PAN, mobile and email.
	{
		ref := w.base + "/masters/ref"
		id := func(b []byte) string { return w.field(b, "id") }
		in := id(w.must(201, "POST", ref+"/countries", map[string]any{"code": "IN", "name": "India"}))
		jh := id(w.must(201, "POST", ref+"/states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in, "ref": "20"}))
		plm := id(w.must(201, "POST", ref+"/districts", map[string]any{"code": "PLM", "name": "Palamu", "parentId": jh}))
		dtg := id(w.must(201, "POST", ref+"/blocks", map[string]any{"code": "DTG", "name": "Daltonganj", "parentId": plm}))
		approved, pending := uuid.New(), uuid.New()
		w.run(`INSERT INTO parties (id, group_id, code, legal_name, pan, approval_status) VALUES ($1, $2, 'HTWP01', 'Synthetic Daltonganj Warehouse', 'AAAFS1002B', 'approved')`, approved, g)
		w.run(`INSERT INTO parties (id, group_id, code, legal_name, approval_status) VALUES ($1, $2, 'HTWP02', 'Synthetic pending firm', 'pending')`, pending, g)
		pm := w.base + "/masters/parties/" + approved.String()
		w.must(201, "POST", pm+"/addresses", map[string]any{"purpose": "registered", "line1": "Synthetic Godown Road", "area": "urban", "stateId": jh, "districtId": plm, "blockId": dtg, "pin": "822101"})
		w.must(201, "POST", pm+"/contacts", map[string]any{"name": "Synthetic contact", "mobile1": "9431000002", "email": "wh@synthetic.example"})
		refuse(422, "approved, active Party", "POST", base+"/parties", map[string]any{"name": "Synthetic pending", "warehousing": true, "partyId": pending.String()})
		refuse(422, "group", "POST", base+"/parties", map[string]any{"name": "Synthetic stray", "warehousing": true, "partyId": uuid.NewString()})
		linked := w.field(w.must(201, "POST", base+"/parties", map[string]any{"name": "Synthetic Daltonganj Warehouse", "address": "Synthetic Godown Road", "warehousing": true, "partyId": approved.String()}), "id")
		if st, _ := w.call("PUT", base+"/parties/"+pb+"/master", map[string]any{"partyId": approved.String()}); st != 409 && st != 422 {
			t.Fatalf("second H&T party on one Party: %d", st)
		}
		type pickerParty struct {
			ID, Name                                              string
			Code, Pan, Mobile, Email, State, District, Block, Pin *string
			StateID, DistrictID, BlockID                          *string
		}
		var list struct {
			Parties       []pickerParty
			ContactsShown bool
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/parties", nil), &list); err != nil {
			t.Fatal(err)
		}
		var got *pickerParty
		for i := range list.Parties {
			if list.Parties[i].ID == linked {
				got = &list.Parties[i]
			}
		}
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		if got == nil || !list.ContactsShown || str(got.Code) != "HTWP01" || str(got.Pan) != "AAAFS1002B" || str(got.Mobile) != "9431000002" || str(got.Email) != "wh@synthetic.example" ||
			str(got.State) != "Jharkhand" || str(got.District) != "Palamu" || str(got.Block) != "Daltonganj" || str(got.Pin) != "822101" || str(got.DistrictID) != plm {
			t.Fatalf("linked party: %+v shown=%v", got, list.ContactsShown)
		}
		// The link can be cleared; the challans that named the party keep their saved names.
		w.must(200, "PUT", base+"/parties/"+linked+"/master", map[string]any{"partyId": ""})
		w.must(200, "PUT", base+"/parties/"+linked+"/master", map[string]any{"partyId": approved.String()})
		// A rake clerk without the Party master's view right sees the place, not the PAN, mobile or email.
		role, uid := uuid.New(), uuid.New()
		w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'HT_VIEW', 'Synthetic H&T viewer')`, role, g)
		w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'handling.job' AND a.code = 'VIEW'`, role)
		hash, err := auth.HashPassword("Synthetic-HT-Viewer-1")
		if err != nil {
			t.Fatal(err)
		}
		w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'ht.viewer@example.invalid', 'Synthetic H&T viewer', $2)`, uid, hash)
		w.run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), uid, role, w.br)
		jar, _ := cookiejar.New(nil)
		viewer := &http.Client{Jar: jar}
		if st, b := call(t, viewer, w.baseURL, "POST", "/auth/login", map[string]string{"email": "ht.viewer@example.invalid", "password": "Synthetic-HT-Viewer-1"}, nil); st != 200 {
			t.Fatalf("viewer login: %d %s", st, b)
		}
		st, b := call(t, viewer, w.baseURL, "GET", base+"/parties", nil, nil)
		if st != 200 || strings.Contains(string(b), "AAAFS1002B") || strings.Contains(string(b), "9431000002") || strings.Contains(string(b), "wh@synthetic") ||
			!strings.Contains(string(b), "Daltonganj") || !strings.Contains(string(b), `"contactsShown":false`) {
			t.Fatalf("viewer list: %d %s", st, b)
		}
		if st, _ := call(t, viewer, w.baseURL, "PUT", base+"/parties/"+linked+"/master", map[string]any{"partyId": ""}, nil); st != 403 {
			t.Fatalf("viewer link: %d", st)
		}
	}
	// The Distribution cannot be cut or removed under the challans that move against it.
	refuse(409, "more than this change leaves", "DELETE", jb+"/distributions/"+d1, nil)
	refuse(409, "more than this change leaves", "PUT", jb+"/distributions/"+d1, map[string]any{"productId": line, "wagons": 2, "quantity": "1000", "shortage": "10", "excess": "2", "transporterId": t1, "warehouseId": wh1,
		"godowns": []map[string]any{{"warehouseId": wh1, "godownId": gd1, "quantity": "600"}, {"warehouseId": wh1, "godownId": gd2, "quantity": "391"}}})
	if v := read(); len(v.Rack.Allocations) != 2 || v.Rack.Allocations[1].Moved != "392.000" {
		t.Fatalf("allocations: %+v", v.Rack.Allocations)
	}
	// Export Local + Rack: both movements in one list, cancelled ones marked; ?format=xlsx is a real workbook.
	if st, b := w.call("GET", jb+"/challans/export", nil); st != 200 || !strings.Contains(string(b), "Local Movement,LMV01") || !strings.Contains(string(b), "Rack Movement,RMV01") ||
		!strings.Contains(string(b), "Cancelled") {
		t.Fatalf("export csv: %d %s", st, b)
	}
	if st, b := w.call("GET", jb+"/challans/export?format=xlsx", nil); st != 200 || !bytes.HasPrefix(b, []byte("PK")) {
		t.Fatalf("export xlsx: %d %.40q", st, b)
	}
	w.must(200, "POST", jb+"/close", nil)
	if v := read(); v.Status != "closed" {
		t.Fatalf("not closed: %s", v.Status)
	}
	refuse(409, "closed", "POST", jb+"/challans", ch("local", "1", gd2, wh1, nil, nil))
}
