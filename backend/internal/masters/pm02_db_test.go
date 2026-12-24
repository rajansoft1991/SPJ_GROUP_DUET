package masters_test

// PM-02 database tests: a company item made from a group product, and how a linked item shows and
// edits on the Items screen. Real handlers, PostgreSQL with every migration applied
// (TEST_DATABASE_URL, skipped without it). Synthetic groups, companies, users and items only.

import (
	"net/http"
	"testing"
)

func itemsOf(out map[string]any) []map[string]any {
	list, _ := out["items"].([]any)
	var res []map[string]any
	for _, e := range list {
		res = append(res, e.(map[string]any))
	}
	return res
}

// An item made from a group product takes the product's name, kind, HSN, GST rate and unit,
// whatever the form sent, and is linked to it. The company keeps its own code and prices. One item
// per product in a company; another group's product or an inactive one is refused.
func TestItemFromGroupProduct(t *testing.T) {
	w := pmWorld(t)
	itemsB := w.role(w.gB, "ITEMSB", "inventory.item:VIEW", "inventory.item:CREATE")
	w.user("itemsB", itemsB, "groupB")
	id := w.approved(w.create("pmEditor", "/masters/products", cement()))
	old := w.approved(w.create("pmEditor", "/masters/products", map[string]any{"code": "OLD", "name": "Old cement", "kind": "goods", "hsn": "2523", "gstRate": "28", "unit": "KGS"}))
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+old, map[string]any{"isActive": false, "version": 1}); st != http.StatusOK {
		t.Fatalf("deactivate: %d %v", st, out)
	}

	// The picker lists active products of the group, with the item right only.
	st, out := w.call("itemsOnly", http.MethodGet, w.a1, "/inventory/items/group-products?q=PPC", nil)
	if st != http.StatusOK || len(products(out)) != 1 || products(out)[0]["code"] != "CEM-PPC" || products(out)[0]["gstRate"] != "18.00" {
		t.Fatalf("picker: %d %v", st, out)
	}
	if st, out := w.call("itemsOnly", http.MethodGet, w.a1, "/inventory/items/group-products?q=OLD", nil); st != http.StatusOK || len(products(out)) != 0 {
		t.Fatalf("inactive in picker: %d %v", st, out)
	}
	if st, _ := w.call("pmViewer", http.MethodGet, w.a1, "/inventory/items/group-products", nil); st != http.StatusForbidden {
		t.Fatalf("product viewer without item right: %d", st)
	}

	body := map[string]any{"productId": id, "name": "Something else", "kind": "service", "hsn": "9954", "gstRate": "5", "unit": "NOS",
		"salePrice": "350", "reorderLevel": "100"}
	st, out = w.call("itemsOnly", http.MethodPost, w.a1, "/inventory/items", body)
	if st != http.StatusCreated {
		t.Fatalf("create from product: %d %v", st, out)
	}
	itemID := out["id"].(string)
	_, out = w.call("itemsOnly", http.MethodGet, w.a1, "/inventory/items?q=PPC", nil)
	list := itemsOf(out)
	if len(list) != 1 {
		t.Fatalf("items: %v", out)
	}
	it := list[0]
	pr, _ := it["product"].(map[string]any)
	if it["name"] != "PPC Cement" || it["kind"] != "goods" || it["hsn"] != "2523" || it["gstRate"] != "18.00" || it["unit"] != "KGS" ||
		it["salePrice"] != "350.00" || pr == nil || pr["code"] != "CEM-PPC" || pr["id"] != id {
		t.Fatalf("item from product: %v", it)
	}

	// One item per product in a company; the picker no longer offers it.
	if st, out := w.call("itemsOnly", http.MethodPost, w.a1, "/inventory/items", body); st != http.StatusUnprocessableEntity || fieldOf(out, "productId") == "" {
		t.Fatalf("second item: %d %v", st, out)
	}
	if _, out := w.call("itemsOnly", http.MethodGet, w.a1, "/inventory/items/group-products", nil); len(products(out)) != 0 {
		t.Fatalf("picker after: %v", out)
	}
	if st, out := w.call("itemsOnly", http.MethodPost, w.a1, "/inventory/items", map[string]any{"productId": old, "salePrice": "1"}); st != http.StatusUnprocessableEntity || fieldOf(out, "productId") == "" {
		t.Fatalf("inactive product: %d %v", st, out)
	}
	if st, out := w.call("itemsB", http.MethodPost, w.b1, "/inventory/items", map[string]any{"productId": id}); st != http.StatusUnprocessableEntity || fieldOf(out, "productId") == "" {
		t.Fatalf("group B: %d %v", st, out)
	}
	if st, out := w.call("itemsB", http.MethodGet, w.b1, "/inventory/items/group-products", nil); st != http.StatusOK || len(products(out)) != 0 {
		t.Fatalf("group B picker: %d %v", st, out)
	}

	// The linked item keeps the product's fields; its prices are the company's.
	edit := map[string]any{"name": "PPC Cement", "kind": "goods", "hsn": "2523", "gstRate": "18", "unit": "KGS", "salePrice": "360", "reorderLevel": "100"}
	if st, out := w.call("itemsOnly", http.MethodPut, w.a1, "/inventory/items/"+itemID, edit); st != http.StatusNoContent {
		t.Fatalf("price change: %d %v", st, out)
	}
	edit["name"] = "My cement"
	if st, out := w.call("itemsOnly", http.MethodPut, w.a1, "/inventory/items/"+itemID, edit); st != http.StatusUnprocessableEntity || fieldOf(out, "name") == "" {
		t.Fatalf("name change: %d %v", st, out)
	}

	// The product's history names the company's new item; the product's identity is now locked.
	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/"+id+"/history", nil)
	found := false
	for _, h := range out["history"].([]any) {
		if h.(map[string]any)["action"] == "master.product_item_created" {
			found = true
		}
	}
	if !found {
		t.Fatalf("history: %v", out)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"gstRate": "28", "version": 1}); st != http.StatusUnprocessableEntity {
		t.Fatalf("GST after item: %d %v", st, out)
	}
}
