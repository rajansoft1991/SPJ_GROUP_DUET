package masters_test

// PM-04 database tests: other codes of a group product (barcodes, supplier, oil company and MFMS
// codes). Real handlers, PostgreSQL with every migration applied (TEST_DATABASE_URL, skipped without
// it). Synthetic data only.

import (
	"net/http"
	"testing"
)

func codesOf(out map[string]any) []map[string]any {
	list, _ := out["codes"].([]any)
	var res []map[string]any
	for _, e := range list {
		res = append(res, e.(map[string]any))
	}
	return res
}

// A code belongs to one product of the group for its kind; a duplicate is refused, the code never
// changes, a wrong one is made inactive and may then be added to the right product. The unit a code
// names is the product's unit or one of its other units. The product list finds a product by it.
func TestProductOtherCodes(t *testing.T) {
	w := pmWorld(t)
	cem := w.create("pmEditor", "/masters/products", cement()) // unit KGS
	sugar := w.create("pmEditor", "/masters/products", map[string]any{"code": "SUGAR", "name": "Sugar", "kind": "goods", "hsn": "1701", "gstRate": "5", "unit": "KGS"})
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products/"+cem+"/units", map[string]any{"unit": "BAG", "quantity": "50"}); st != http.StatusCreated {
		t.Fatalf("bag: %d %v", st, out)
	}
	path := "/masters/products/" + cem + "/codes"

	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"type": "qr", "code": "123"}, "type"},
		{map[string]any{"type": "barcode", "code": ""}, "code"},
		{map[string]any{"type": "barcode", "code": "89 01"}, "code"},
		{map[string]any{"type": "barcode", "code": "8901", "unit": "BOX"}, "unit"},
		{map[string]any{"type": "supplier", "code": "S1", "source": string(make([]byte, 61))}, "source"},
	} {
		if st, out := w.call("pmEditor", http.MethodPost, w.a1, path, c.body); st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	if st, _ := w.call("pmCompanyEditor", http.MethodPost, w.a1, path, map[string]any{"type": "barcode", "code": "8901"}); st != http.StatusForbidden {
		t.Fatalf("company-level editor: %d", st)
	}
	st, out := w.call("pmEditor", http.MethodPost, w.a1, path, map[string]any{"type": "barcode", "code": "8901234567890", "unit": "bag"})
	if st != http.StatusCreated || out["unit"] != "BAG" {
		t.Fatalf("barcode: %d %v", st, out)
	}
	bar := out["id"].(string)
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, path, map[string]any{"type": "supplier", "code": "acc-ppc-50", "source": "  ACC   Limited "}); st != http.StatusCreated || out["code"] != "ACC-PPC-50" || out["source"] != "ACC Limited" || out["unit"] != nil {
		t.Fatalf("supplier code: %d %v", st, out)
	}

	// The same barcode on another product is refused; the same text as another kind is allowed.
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products/"+sugar+"/codes", map[string]any{"type": "barcode", "code": "8901234567890"}); st != http.StatusUnprocessableEntity || fieldOf(out, "code") == "" {
		t.Fatalf("duplicate: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products/"+sugar+"/codes", map[string]any{"type": "mfms", "code": "8901234567890"}); st != http.StatusCreated {
		t.Fatalf("other kind: %d %v", st, out)
	}

	// Seen from company A2; group B neither sees the product nor finds it by code.
	st, out = w.call("pmViewer", http.MethodGet, w.a2, path, nil)
	if st != http.StatusOK || len(codesOf(out)) != 2 || len(out["units"].([]any)) != 2 {
		t.Fatalf("A2: %d %v", st, out)
	}
	if _, out := w.call("pmViewer", http.MethodGet, w.a2, "/masters/products?q=acc-ppc-50", nil); len(products(out)) != 1 || products(out)[0]["code"] != "CEM-PPC" {
		t.Fatalf("search by code: %v", out)
	}
	if st, _ := w.call("pmOther", http.MethodGet, w.b1, path, nil); st != http.StatusNotFound {
		t.Fatalf("group B: %d", st)
	}

	// The code never changes; a wrong barcode is made inactive, then added to the right product, and
	// can no longer be made active on the first.
	upath := path + "/" + bar
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"code": "1111", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "code") == "" {
		t.Fatalf("code change: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"isActive": false, "unit": "", "version": 1}); st != http.StatusOK || out["active"] != false || out["unit"] != nil {
		t.Fatalf("deactivate: %d %v", st, out)
	}
	if st, _ := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"isActive": true, "version": 1}); st != http.StatusConflict {
		t.Fatalf("stale: %d", st)
	}
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, path, map[string]any{"type": "barcode", "code": "8901234567890"}); st != http.StatusUnprocessableEntity || fieldOf(out, "code") == "" {
		t.Fatalf("re-add to same product: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products/"+sugar+"/codes", map[string]any{"type": "barcode", "code": "8901234567890"}); st != http.StatusCreated {
		t.Fatalf("move to right product: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, upath, map[string]any{"isActive": true, "version": 2}); st != http.StatusUnprocessableEntity || fieldOf(out, "isActive") == "" {
		t.Fatalf("reactivate taken code: %d %v", st, out)
	}

	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/"+cem+"/history", nil)
	n := 0
	for _, h := range out["history"].([]any) {
		switch h.(map[string]any)["action"] {
		case "master.product_code_added", "master.product_code_changed":
			n++
		}
	}
	if n != 3 {
		t.Fatalf("history: %v", out)
	}
}
