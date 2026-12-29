package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestHandlingRackPopups: Rajan's four Rack Receive popups (29 Dec 2026). Admin Charge lines; a
// wagon entry makes the wagon and its Direct and Indirect unloading (total = RR less shortage plus
// excess); Distribution with Transfer; Delivery Challans in Local and Rack Movement put trucks on the
// rake (Direct goods first, then the platform), cancel and activate, and godowns belong to their
// warehouse. Synthetic data only.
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
	rp := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "RP", "name": "Synthetic Rack Point", "kind": "rake_point"}), "id")
	wh1 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "CHT", "name": "Synthetic Chetna Warehouse", "kind": "warehouse"}), "id")
	wh2 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "PPA", "name": "Synthetic Agarwal Warehouse", "kind": "warehouse"}), "id")
	gd1 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "BZS", "name": "Bazar Samiti", "kind": "godown", "parentId": wh1}), "id")
	gd2 := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "PKH", "name": "Pokharaha", "kind": "godown", "parentId": wh2}), "id")
	refuse(422, "Only a godown", "POST", base+"/sites", map[string]any{"branchId": br, "code": "X", "name": "X", "kind": "warehouse", "parentId": wh1})
	w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SC", "name": "Synthetic contract",
		"validFrom": day(-10), "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}}})
	gt := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "RKPT", "name": "Rkpt"}), "id")
	gang := w.field(w.must(201, "POST", base+"/gangs", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic gang", "gangTypeId": gt, "supplierId": w.sup, "headcount": 10}), "id")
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
	job := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "customerId": w.cust, "siteId": rp, "rrNo": "RR-POP-1",
		"placedAt": time.Now().Add(-30 * time.Hour).UTC().Format(time.RFC3339)}), "id")
	jb := base + "/jobs/" + job
	line := w.field(w.must(201, "POST", jb+"/products", map[string]any{"itemId": item, "manufacturerId": maker.String(), "packingSizeId": bag.String(),
		"batchDate": day(-1), "quantity": "100", "wagons": 2}), "id")

	type rake struct {
		Problems []string
		Rack     struct {
			AdminCharges  []struct{ ID, Amount string }
			WagonEntries  []struct{ ID, WagonNo, Total, Direct, Indirect, AltQuantity string }
			Distributions []struct {
				ID, Quantity, Transporter string
			}
			Challans []struct{ ID, ChallanNo, Movement, Status, Total, Godown string }
			Totals   struct{ Received, Handled, HandledNet, Distributed, Moved, AdminAmount string }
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

	// Admin Charge.
	w.must(201, "POST", jb+"/admin-charges", map[string]any{"itemId": svcItem, "amount": "500", "remarks": "Synthetic siding fee"})
	a2 := w.field(w.must(201, "POST", jb+"/admin-charges", map[string]any{"itemId": svcItem, "amount": "250.50"}), "id")
	refuse(422, "amount above 0", "POST", jb+"/admin-charges", map[string]any{"itemId": svcItem, "amount": "0"})
	w.must(204, "DELETE", jb+"/admin-charges/"+a2, nil)
	if v := read(); v.Rack.Totals.AdminAmount != "500.00" || len(v.Rack.AdminCharges) != 1 {
		t.Fatalf("admin charges: %+v", v.Rack.Totals)
	}

	// Wagon Entry: W1 60 bags, 1 short, 10 Indirect; W2 40 bags, 2 excess, all Direct.
	w1 := w.field(w.must(201, "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "ec56177", "productId": line, "quantity": "60", "shortage": "1", "indirect": "10", "gangId": gang}), "id")
	refuse(422, "other wagons already take 60", "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "W2", "productId": line, "quantity": "41", "gangId": gang})
	refuse(422, "Indirect is more", "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "W2", "productId": line, "quantity": "40", "indirect": "41", "gangId": gang})
	w.must(201, "POST", jb+"/wagon-entries", map[string]any{"wagonNo": "W2", "productId": line, "quantity": "40", "excess": "2", "gangId": gang})
	v := read()
	if len(v.Rack.WagonEntries) != 2 || v.Rack.WagonEntries[0].WagonNo != "EC56177" || v.Rack.WagonEntries[0].Total != "59.000" || v.Rack.WagonEntries[0].Direct != "49.000" ||
		v.Rack.WagonEntries[0].Indirect != "10.000" || v.Rack.WagonEntries[0].AltQuantity != "2.700" || v.Rack.Totals.Handled != "100.000" || v.Rack.Totals.HandledNet != "101.000" {
		t.Fatalf("wagon entries: %+v %+v", v.Rack.WagonEntries, v.Rack.Totals)
	}
	refuse(409, "use this product line", "DELETE", jb+"/products/"+line, nil)

	// Distribution and Transfer.
	d1 := w.field(w.must(201, "POST", jb+"/distributions", map[string]any{"productId": line, "wagons": 2, "quantity": "100", "transporterId": t1, "warehouseId": wh1}), "id")
	refuse(422, "already distributed", "POST", jb+"/distributions", map[string]any{"productId": line, "quantity": "1", "transporterId": t2, "warehouseId": wh2})
	refuse(422, "active warehouse", "POST", jb+"/distributions", map[string]any{"productId": line, "quantity": "1", "transporterId": t2, "warehouseId": gd1})
	w.must(200, "POST", jb+"/distributions/"+d1+"/transfer", map[string]any{"quantity": "40", "wagons": 1, "transporterId": t2, "warehouseId": wh2})
	if v := read(); len(v.Rack.Distributions) != 2 || v.Rack.Distributions[0].Quantity != "60.000" || v.Rack.Distributions[1].Transporter != "Synthetic Agarwal" || v.Rack.Totals.Distributed != "100.000" {
		t.Fatalf("distribution: %+v", v.Rack.Distributions)
	}

	// Parties.
	pa := w.field(w.must(201, "POST", base+"/parties", map[string]any{"name": "Synthetic eBazar Store", "address": "1 Synthetic Road, Garhwa"}), "id")
	pb := w.field(w.must(201, "POST", base+"/parties", map[string]any{"name": "Synthetic PACS"}), "id")

	// Local Movement: 30 bags to Bazar Samiti of the Chetna warehouse, 1 short at the godown.
	refuse(422, "godown of the chosen warehouse", "POST", jb+"/challans", map[string]any{"movement": "local", "productId": line, "quantity": "30", "truckNo": "br09504",
		"transporterId": t1, "warehouseId": wh1, "godownId": gd2})
	refuse(422, "Select the party", "POST", jb+"/challans", map[string]any{"movement": "rack", "productId": line, "quantity": "30", "truckNo": "X1",
		"transporterId": t1, "warehouseId": wh1, "godownId": gd1})
	c1 := w.field(w.must(201, "POST", jb+"/challans", map[string]any{"movement": "local", "productId": line, "quantity": "30", "shortage": "1", "truckNo": "br09504",
		"transporterId": t1, "warehouseId": wh1, "godownId": gd1, "gangId": gang}), "id")
	// Rack Movement: 50 bags to the party.
	w.must(201, "POST", jb+"/challans", map[string]any{"movement": "rack", "productId": line, "quantity": "50", "truckNo": "JH19A3790", "transporterId": t1,
		"warehouseId": wh1, "godownId": gd1, "whPartyId": pa, "consigneeId": pa, "consignorId": pb})
	// 11 Direct bags and 10 on the platform are left: 25 is too many, 21 takes both.
	refuse(422, "unloaded and not yet on a truck", "POST", jb+"/challans", map[string]any{"movement": "local", "productId": line, "quantity": "25", "truckNo": "X2",
		"transporterId": t2, "warehouseId": wh2, "godownId": gd2})
	c3 := w.field(w.must(201, "POST", jb+"/challans", map[string]any{"movement": "local", "productId": line, "quantity": "21", "truckNo": "X2",
		"transporterId": t2, "warehouseId": wh2, "godownId": gd2}), "id")
	v = read()
	if len(v.Rack.Challans) != 3 || v.Rack.Challans[0].ChallanNo != "LMV01" || v.Rack.Challans[1].ChallanNo != "LMV02" || v.Rack.Challans[2].ChallanNo != "RMV01" ||
		v.Rack.Challans[0].Total != "29.000" || v.Rack.Challans[0].Godown != "Bazar Samiti (CHT)" || v.Rack.Totals.Moved != "100.000" {
		t.Fatalf("challans: %+v %+v", v.Rack.Challans, v.Rack.Totals)
	}
	if len(v.Loads) != 4 {
		t.Fatalf("loads: %+v", v.Loads)
	}
	for _, p := range v.Problems {
		if strings.Contains(p, "platform") || strings.Contains(p, "loaded on trucks") {
			t.Fatalf("goods left after the challans: %v", v.Problems)
		}
	}
	// Cutting W1's Indirect now would leave the platform truck short: refused.
	refuse(409, "Trucks already carry", "PUT", jb+"/wagon-entries/"+w1, map[string]any{"wagonNo": "EC56177", "productId": line, "quantity": "60", "shortage": "1", "indirect": "0", "gangId": gang})
	// Cancel and activate.
	w.must(204, "POST", jb+"/challans/"+c3+"/cancel", nil)
	refuse(409, "already cancelled", "POST", jb+"/challans/"+c3+"/cancel", nil)
	if v := read(); v.Rack.Totals.Moved != "79.000" || len(v.Loads) != 2 || v.Rack.Challans[1].Status != "cancelled" {
		t.Fatalf("cancelled: %+v %d", v.Rack.Totals, len(v.Loads))
	}
	w.must(204, "POST", jb+"/challans/"+c3+"/activate", nil)
	// Moved from Local to Rack Movement: the Rack series' next number.
	w.must(200, "PUT", jb+"/challans/"+c1, map[string]any{"movement": "rack", "productId": line, "quantity": "30", "shortage": "1", "truckNo": "br09504",
		"transporterId": t1, "warehouseId": wh1, "godownId": gd1, "whPartyId": pa, "consigneeId": pa, "consignorId": pb})
	v = read()
	if v.Rack.Totals.Moved != "100.000" || len(v.Loads) != 4 {
		t.Fatalf("after activate and move: %+v %d", v.Rack.Totals, len(v.Loads))
	}
	found := false
	for _, c := range v.Rack.Challans {
		found = found || (c.ID == c1 && c.ChallanNo == "RMV02" && c.Movement == "rack")
	}
	if !found {
		t.Fatalf("moved challan: %+v", v.Rack.Challans)
	}
	w.must(204, "DELETE", jb+"/challans/"+c3, nil)
	if v := read(); v.Rack.Totals.Moved != "79.000" {
		t.Fatalf("deleted: %+v", v.Rack.Totals)
	}
}
