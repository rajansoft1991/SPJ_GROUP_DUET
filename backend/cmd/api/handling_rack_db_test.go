package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestHandlingRackReceive: Rajan's Rack Receive screens (29 Dec 2026). A rake entered by the vendor
// company takes its contract in force; it gets a Rack Receive Reference No and a Rack Sequence No;
// Rack Details save with rake and demurrage types; the CRR copy is a PDF of up to 100 KB; product
// lines work out MT from the pack's weight (29642 bags of 45 kg = 1333.890 MT), keep the wagon count
// within the rake's wagons, edit and delete while the rake is open. Synthetic data only.
func TestHandlingRackReceive(t *testing.T) {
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

	// Masters: service, rake point, the vendor's contract, rake and demurrage types.
	svcItem := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSVC", "name": "Handling service", "kind": "service", "hsn": "996719",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"}), "id")
	direct := w.field(w.must(201, "POST", base+"/services", map[string]any{"code": "D", "name": "Direct unloading", "kind": "direct", "itemId": svcItem}), "id")
	rp := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "RP", "name": "Synthetic Rack Point", "kind": "rake_point"}), "id")
	w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SC", "name": "Synthetic contract",
		"validFrom": day(-10), "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}}})
	rt := w.field(w.must(201, "POST", base+"/rake-lookups", map[string]any{"kind": "rake_type", "name": "01-21 Wagon"}), "id")
	dt := w.field(w.must(201, "POST", base+"/rake-lookups", map[string]any{"kind": "demurrage_type", "name": "Round O Clock DC"}), "id")
	refuse(422, "kind", "POST", base+"/rake-lookups", map[string]any{"kind": "colour", "name": "X"})

	// A product whose 45 kg bag of one maker is approved.
	w.run(`INSERT INTO units_of_measure (group_id, code, name, dimension, base_factor, decimals) VALUES ($1, 'KGX', 'Kilogram test', 'mass', 1, 3)
		ON CONFLICT (group_id, code) DO NOTHING`, g)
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

	// The rake by vendor company: no contract id given.
	arrived := time.Now().Add(-30 * time.Hour).UTC()
	job := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "customerId": w.cust, "siteId": rp, "rrNo": "262010395",
		"placedAt": arrived.Format(time.RFC3339)}), "id")
	type rack struct {
		RefNo, SeqNo, DemurrageAmount, CustomerAddress string
		DANo, CRRNo, RakeType, DemurrageType, CRRFile  *string
		WagonCount                                     *int
		Products                                       []struct {
			ID, Quantity string
			AltQuantity  *string
			Wagons       int
		}
		ProductTotal struct {
			Quantity, AltQuantity string
			Wagons                int
		}
	}
	read := func() (rack, int) {
		t.Helper()
		var v struct {
			Version int
			Rack    rack
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/jobs/"+job, nil), &v); err != nil {
			t.Fatal(err)
		}
		return v.Rack, v.Version
	}
	k, ver := read()
	if !strings.HasPrefix(k.RefNo, "RR") || len(k.RefNo) != 10 || !strings.Contains(k.SeqNo, "/1/") {
		t.Fatalf("numbers: %+v", k)
	}
	// Rack Details.
	details := map[string]any{"version": ver, "siteId": rp, "customerId": w.cust, "rrNo": "262010395", "rrDate": day(-1), "rakeDate": day(-1),
		"daNo": "26JD0042", "daDate": day(-2), "crrNo": "CJRN20000325", "crrDate": day(0), "placedAt": arrived.Format(time.RFC3339),
		"wagonCount": 21, "rakeTypeId": rt, "demurrageTypeId": dt, "demurrageHours": "5", "wharfageHours": "0", "demurrageAmount": "16538", "wharfageAmount": "0"}
	w.must(204, "PUT", base+"/jobs/"+job+"/rack", details)
	refuse(409, "changed this rake", "PUT", base+"/jobs/"+job+"/rack", details) // the old version
	k, ver = read()
	if k.DANo == nil || *k.DANo != "26JD0042" || k.RakeType == nil || *k.RakeType != "01-21 Wagon" || k.DemurrageAmount != "16538.00" || k.WagonCount == nil || *k.WagonCount != 21 {
		t.Fatalf("details: %+v", k)
	}
	// CRR copy: PDF only, 100 KB at most.
	upload := func(name string, body []byte) (int, []byte) {
		req, _ := http.NewRequest("PUT", w.baseURL+"/api/v1"+base+"/jobs/"+job+"/crr?filename="+name, bytes.NewReader(body))
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := w.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	if st, b := upload("crr.png", []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1}); st != 422 || !strings.Contains(string(b), "PDF") {
		t.Fatalf("png CRR: %d %s", st, b)
	}
	if st, b := upload("crr.pdf", append([]byte("%PDF-1.4 "), make([]byte, 101*1024)...)); st != 422 || !strings.Contains(string(b), "100 KB") {
		t.Fatalf("big CRR: %d %s", st, b)
	}
	if st, b := upload("crr.pdf", []byte("%PDF-1.4 synthetic crr")); st != 204 {
		t.Fatalf("CRR: %d %s", st, b)
	}
	if st, b := w.call("GET", base+"/jobs/"+job+"/crr", nil); st != 200 || !strings.HasPrefix(string(b), "%PDF") {
		t.Fatalf("CRR download: %d %s", st, b)
	}

	// Product lines: MT from the 45 kg bag; wagons within the rake's 21.
	line := map[string]any{"itemId": item, "manufacturerId": maker.String(), "packingSizeId": bag.String(), "batchDate": day(-1), "quantity": "29642", "wagons": 21}
	refuse(422, "Give the batch date", "POST", base+"/jobs/"+job+"/products", map[string]any{"itemId": item, "quantity": "1", "batchDate": day(1)})
	l1 := w.field(w.must(201, "POST", base+"/jobs/"+job+"/products", line), "id")
	refuse(422, "other lines already count 21", "POST", base+"/jobs/"+job+"/products", map[string]any{"itemId": item, "manufacturerId": maker.String(),
		"packingSizeId": bag.String(), "batchDate": day(-1), "quantity": "10", "wagons": 1})
	refuse(422, "product lines already count 21", "PUT", base+"/jobs/"+job+"/rack", func() map[string]any {
		d := map[string]any{}
		for a, b := range details {
			d[a] = b
		}
		d["version"] = 0
		d["wagonCount"] = 20
		return d
	}())
	k, _ = read()
	if len(k.Products) != 1 || k.Products[0].AltQuantity == nil || *k.Products[0].AltQuantity != "1333.890" || k.ProductTotal.Quantity != "29642.000" || k.ProductTotal.Wagons != 21 {
		t.Fatalf("product line: %+v", k)
	}
	// Edit to 20 wagons, add a second line of 1 wagon, then delete it.
	line["wagons"], line["quantity"] = 20, "28000"
	w.must(200, "PUT", base+"/jobs/"+job+"/products/"+l1, line)
	l2 := w.field(w.must(201, "POST", base+"/jobs/"+job+"/products", map[string]any{"itemId": item, "manufacturerId": maker.String(), "packingSizeId": bag.String(),
		"batchDate": day(-1), "quantity": "1642", "wagons": 1}), "id")
	k, _ = read()
	if k.ProductTotal.Quantity != "29642.000" || k.ProductTotal.AltQuantity != "1333.890" || k.ProductTotal.Wagons != 21 {
		t.Fatalf("two lines: %+v", k.ProductTotal)
	}
	w.must(204, "DELETE", base+"/jobs/"+job+"/products/"+l2, nil)
	refuse(404, "", "DELETE", base+"/jobs/"+job+"/products/"+l2, nil)
	// A cancelled rake's lines no longer change.
	w.must(204, "POST", base+"/jobs/"+job+"/cancel", map[string]any{"reason": "Synthetic test"})
	refuse(409, "cancelled", "POST", base+"/jobs/"+job+"/products", line)
}
