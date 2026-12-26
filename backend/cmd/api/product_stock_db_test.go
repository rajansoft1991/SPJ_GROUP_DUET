package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestProductStockSettings is the Duet D2.4 proof on synthetic data: a sub-group chosen alone
// selects its product group and a mismatched pair fails; a product may wait for its base unit and
// cannot become a company item until it has one, and a set base unit stays; Allow Negative Stock,
// Allow Loose Sale and Manufacturer Required are off by default, change only with a reason and are
// audited; a product names several manufacturers with their own packs, a pack of another dimension
// fails and a dropped manufacturer becomes inactive; company and branch Allow Negative Stock are
// off by default and change with a reason.
func TestProductStockSettings(t *testing.T) {
	w := newBillingWorld(t)
	g := w.g
	w.run(`INSERT INTO units_of_measure (group_id, code, name, dimension, base_factor, decimals) VALUES ($1, 'KGX', 'Kilogram test', 'mass', 1, 3), ($1, 'LTX', 'Litre test', 'volume', 1, 3) ON CONFLICT (group_id, code) DO NOTHING`, g)
	fert, cem := uuid.New(), uuid.New()
	w.run(`INSERT INTO product_groups (id, group_id, code, name) VALUES ($1, $3, 'FERT', 'Fertilizer'), ($2, $3, 'CEM', 'Cement')`, fert, cem, g)
	urea := uuid.New()
	w.run(`INSERT INTO product_sub_groups (id, group_id, product_group_id, code, name) VALUES ($1, $2, $3, 'UREA', 'Urea')`, urea, g, fert)
	iffco, kribh := uuid.New(), uuid.New()
	w.run(`INSERT INTO manufacturers (id, group_id, code, name) VALUES ($1, $3, 'IFFCO', 'Synthetic Maker A'), ($2, $3, 'KRIBH', 'Synthetic Maker B')`, iffco, kribh, g)
	b45, b50, l5 := uuid.New(), uuid.New(), uuid.New()
	w.run(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code) VALUES
		($1, $4, 'BAG45', 'Bag 45 kg', 'Bag', 45, 'KGX'), ($2, $4, 'BAG50', 'Bag 50 kg', 'Bag', 50, 'KGX'), ($3, $4, 'CAN5', 'Can 5 L', 'Can', 5, 'LTX')`, b45, b50, l5, g)

	base := w.base + "/masters/products"
	// Sub-group first selects its group; no unit yet.
	var p struct {
		ID                                                       string
		Unit                                                     string
		Version                                                  int
		ProductGroup                                             *struct{ Code string }
		AllowNegativeStock, AllowLooseSale, ManufacturerRequired bool
		Manufacturers                                            int
	}
	if err := json.Unmarshal(w.must(201, "POST", base, map[string]any{"code": "D24UREA", "name": "Synthetic urea", "kind": "goods", "hsn": "3102",
		"gstRate": "5", "productSubGroupId": urea.String()}), &p); err != nil {
		t.Fatal(err)
	}
	var grp string
	var unit *string
	var neg, loose, mreq bool
	if err := w.pool.QueryRow(t.Context(), `SELECT g.code, p.unit_code, p.version, p.allow_negative_stock, p.allow_loose_sale, p.manufacturer_required
		FROM products p JOIN product_groups g ON g.id = p.product_group_id WHERE p.id = $1`, p.ID).Scan(&grp, &unit, &p.Version, &neg, &loose, &mreq); err != nil {
		t.Fatal(err)
	}
	if grp != "FERT" || unit != nil || neg || loose || mreq {
		t.Fatalf("new product: %s %v %v %v %v", grp, unit, neg, loose, mreq)
	}
	if st, b := w.call("POST", base, map[string]any{"code": "D24BAD", "name": "Mismatch", "kind": "goods", "hsn": "3102", "gstRate": "5",
		"productGroupId": cem.String(), "productSubGroupId": urea.String()}); st != 422 || !strings.Contains(string(b), "another product group") {
		t.Fatalf("mismatched pair: %d %s", st, b)
	}
	pid := p.ID
	w.run(`UPDATE products SET approval_status = 'approved' WHERE id = $1`, pid)
	// No base unit: no company item.
	if st, b := w.call("POST", w.base+"/inventory/items", map[string]any{"productId": pid, "code": "UREA1", "name": "Synthetic urea"}); st != 422 || !strings.Contains(string(b), "base unit") {
		t.Fatalf("item without base unit: %d %s", st, b)
	}
	// Confirm the base unit; it does not send the product back for approval.
	if err := json.Unmarshal(w.must(200, "PUT", base+"/"+pid, map[string]any{"version": p.Version, "unit": "KGX"}), &p); err != nil {
		t.Fatal(err)
	}
	var approval string
	if err := w.pool.QueryRow(t.Context(), `SELECT approval_status FROM products WHERE id = $1`, pid).Scan(&approval); err != nil || approval != "approved" || p.Unit != "KGX" {
		t.Fatalf("base unit confirm: %s %+v %v", approval, p, err)
	}
	if st, b := w.call("PUT", base+"/"+pid, map[string]any{"version": p.Version, "unit": ""}); st != 422 || !strings.Contains(string(b), "cannot be removed") {
		t.Fatalf("unset base unit: %d %s", st, b)
	}

	// Stock switches need a reason and are audited.
	if st, b := w.call("PUT", base+"/"+pid+"/stock-rules", map[string]any{"allowLooseSale": true}); st != 422 || !strings.Contains(string(b), "reason") {
		t.Fatalf("no reason: %d %s", st, b)
	}
	if err := json.Unmarshal(w.must(200, "PUT", base+"/"+pid+"/stock-rules", map[string]any{"allowLooseSale": true, "manufacturerRequired": true, "reason": "Sold loose at counter"}), &p); err != nil {
		t.Fatal(err)
	}
	if !p.AllowLooseSale || !p.ManufacturerRequired || p.AllowNegativeStock {
		t.Fatalf("stock rules: %+v", p)
	}
	// Several manufacturers with their own packs; a litre pack does not fit a kilogram product.
	if st, b := w.call("PUT", base+"/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{{"manufacturerId": iffco.String(), "packingSizeIds": []string{l5.String()}}}}); st != 422 || !strings.Contains(string(b), "does not measure") {
		t.Fatalf("litre pack: %d %s", st, b)
	}
	w.must(200, "PUT", base+"/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{
		{"manufacturerId": iffco.String(), "packingSizeIds": []string{b45.String(), b50.String()}},
		{"manufacturerId": kribh.String(), "packingSizeIds": []string{b45.String()}},
	}})
	w.must(200, "PUT", base+"/"+pid+"/manufacturers", map[string]any{"manufacturers": []map[string]any{
		{"manufacturerId": iffco.String(), "packingSizeIds": []string{b50.String()}},
	}})
	var list struct {
		Manufacturers []struct {
			Manufacturer struct{ Code string }
			Active       bool
			Packs        []struct{ Code string }
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/"+pid+"/manufacturers", nil), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Manufacturers) != 2 || list.Manufacturers[0].Manufacturer.Code != "IFFCO" || !list.Manufacturers[0].Active ||
		len(list.Manufacturers[0].Packs) != 1 || list.Manufacturers[0].Packs[0].Code != "BAG50" || list.Manufacturers[1].Active {
		t.Fatalf("manufacturers: %+v", list)
	}

	// Company and branch Allow Negative Stock: off by default, a reason for each change.
	var co, br bool
	if err := w.pool.QueryRow(t.Context(), `SELECT c.allow_negative_stock, b.allow_negative_stock FROM companies c JOIN branches b ON b.company_id = c.id WHERE b.id = $1`, w.br).Scan(&co, &br); err != nil || co || br {
		t.Fatalf("defaults: %v %v %v", co, br, err)
	}
	if st, b := w.call("PUT", w.base+"/admin/company/allow-negative-stock", map[string]any{"allow": true}); st != 422 {
		t.Log(string(b))
		t.Fatalf("company switch without reason: %d", st)
	}
	w.must(204, "PUT", w.base+"/admin/company/allow-negative-stock", map[string]any{"allow": true, "reason": "Fuel delivered before the bill"})
	w.must(204, "PUT", fmt.Sprintf("%s/admin/branches/%s/allow-negative-stock", w.base, w.br), map[string]any{"allow": true, "reason": "Same"})
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE action IN ('settings.company_negative_stock', 'settings.branch_negative_stock') AND entity_id IN ('%s', '%s')`, w.co, w.br)); n != 2 {
		t.Fatalf("switch audit: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE entity_id = '%s' AND action IN ('master.product_stock_rules_changed', 'master.product_manufacturers_changed')`, pid)); n != 3 {
		t.Fatalf("product audit: %d", n)
	}
}
