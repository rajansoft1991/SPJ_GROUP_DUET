package masters_test

// PM-01 database tests: the group Product Master and linking company items to it, through the real
// handlers against PostgreSQL with every migration applied (TEST_DATABASE_URL, skipped without it).
// Synthetic groups, companies, users and items only.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
)

func products(out map[string]any) []map[string]any {
	list, _ := out["products"].([]any)
	var res []map[string]any
	for _, e := range list {
		res = append(res, e.(map[string]any))
	}
	return res
}

// pmWorld adds product roles: an editor and a viewer at the group, the editor role at company A1
// only, a group B editor, and an item editor in each company of group A who may view products.
func pmWorld(t *testing.T) *world {
	w := newWorld(t)
	w.um01Roles("pm", "master.product")
	w.um01Roles("pg", "master.product_group")
	w.um01Roles("sg", "master.product_sub_group")
	w.um01Roles("ps", "master.packing_size")
	link := w.role(w.gA, "PMLINK", "master.product:VIEW", "inventory.item:VIEW", "inventory.item:EDIT")
	w.user("linker", link, "group")
	look := w.role(w.gA, "PMLOOK", "master.product:VIEW", "inventory.item:VIEW")
	w.user("looker", look, "group")
	return w
}

func cement() map[string]any {
	return map[string]any{"code": "CEM-PPC", "name": "PPC Cement", "kind": "goods", "hsn": "2523", "gstRate": "18", "unit": "KGS"}
}

// A product is one group-wide entry: added once, seen from every company of the group, never by
// group B. Adding and changing needs the right at the group; every value is checked.
func TestProductMasterRightsAndValidation(t *testing.T) {
	w := pmWorld(t)
	for _, u := range []string{"pmViewer", "pmCompanyEditor"} {
		if st, out := w.call(u, http.MethodPost, w.a1, "/masters/products", cement()); st != http.StatusForbidden {
			t.Fatalf("%s: %d %v", u, st, out)
		}
	}
	pg := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"})
	stl := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "STL", "name": "Steel"})
	sub := w.create("sgEditor", "/masters/product-sub-groups", map[string]any{"code": "TMT", "name": "TMT bars", "productGroupId": stl})
	bag := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG50", "name": "Bag 50 kg", "packKind": "Bag", "quantity": "50", "unit": "KGS"})
	tin := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "TIN1L", "name": "Tin 1 litre", "packKind": "Tin", "quantity": "1", "unit": "LTR"})
	with := func(extra map[string]any) map[string]any {
		b := cement()
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{with(map[string]any{"code": "x"}), "code"},
		{with(map[string]any{"hsn": "25"}), "hsn"},
		{with(map[string]any{"hsn": "9954"}), "hsn"},
		{with(map[string]any{"kind": "service"}), "hsn"},
		{with(map[string]any{"gstRate": "17"}), "gstRate"},
		{with(map[string]any{"unit": "XYZ"}), "unit"},
		{with(map[string]any{"productGroupId": pg, "productSubGroupId": sub}), "productSubGroupId"},
		// Duet D2.4: a sub-group chosen alone now selects its own product group (TestProductStockSettings).
		{with(map[string]any{"packingSizeId": tin}), "packingSizeId"},
		{with(map[string]any{"categoryId": uuid.NewString()}), "categoryId"},
	} {
		if st, out := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products", c.body); st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	id := w.create("pmEditor", "/masters/products", with(map[string]any{"productGroupId": pg, "packingSizeId": bag}))
	// A pack in another unit of the same dimension is fine (GMS against a KGS product).
	pouch := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "POUCH", "name": "Pouch 500 g", "packKind": "Pouch", "quantity": "500", "unit": "GMS"})
	w.create("pmEditor", "/masters/products", map[string]any{"code": "SUGAR", "name": "Sugar", "kind": "goods", "hsn": "1701", "gstRate": "5", "unit": "KGS", "packingSizeId": pouch})
	for _, b := range []map[string]any{with(map[string]any{"name": "Other"}), with(map[string]any{"code": "OTHER", "name": "ppc cement"})} {
		if st, out := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products", b); st != http.StatusUnprocessableEntity {
			t.Fatalf("duplicate %v: %d %v", b, st, out)
		}
	}
	st, out := w.call("pmViewer", http.MethodGet, w.a2, "/masters/products?q=CEM", nil)
	if st != http.StatusOK || len(products(out)) != 1 {
		t.Fatalf("A2: %d %v", st, out)
	}
	p := products(out)[0]
	if p["gstRate"] != "18" || p["unit"] != "KGS" || p["productGroup"].(map[string]any)["code"] != "CEM" || p["packingSize"].(map[string]any)["code"] != "BAG50" {
		t.Fatalf("stored: %v", p)
	}
	if st, out := w.call("pmOther", http.MethodGet, w.b1, "/masters/products", nil); st != http.StatusOK || len(products(out)) != 0 {
		t.Fatalf("group B: %d %v", st, out)
	}
	if st, _ := w.call("pmOther", http.MethodPut, w.b1, "/masters/products/"+id, map[string]any{"name": "Taken", "version": 1}); st != http.StatusNotFound {
		t.Fatalf("group B change: %d", st)
	}
	// Code locked; a change from an old version is refused with the product as it is now.
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"code": "NEW", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "code") == "" {
		t.Fatalf("code change: %d %v", st, out)
	}
	if st, _ := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"name": "PPC Cement 43", "version": 1}); st != http.StatusOK {
		t.Fatalf("rename: %d", st)
	}
	if st, _ := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"name": "PPC Cement 53", "version": 1}); st != http.StatusConflict {
		t.Fatalf("stale: %d", st)
	}
	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/"+id+"/history", nil)
	if h := out["history"].([]any); len(h) != 2 {
		t.Fatalf("history: %v", h)
	}
	// The form's choices, with View on products only.
	st, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/choices", nil)
	if st != http.StatusOK || len(out["units"].([]any)) == 0 || len(out["productGroups"].([]any)) != 2 || len(out["packingSizes"].([]any)) != 3 {
		t.Fatalf("choices: %d %v", st, out)
	}
}

// Company items are linked one at a time from the review list; nothing is linked by name. The item
// takes the product's name, and the product's identity locks once any item of the group is linked.
func TestProductItemLinking(t *testing.T) {
	w := pmWorld(t)
	id := w.approved(w.create("pmEditor", "/masters/products", cement()))
	w.itemIn(w.a1, "C1", "KGS") // hsn 3401, gst 18: differs from the product
	ctx := context.Background()
	addItem := func(company uuid.UUID, code, name string) uuid.UUID {
		iid := uuid.New()
		err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{company}, nil, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate) VALUES ($1, $2, $3, $4, '2523', 'KGS', 18)`,
				iid, company, code, name)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return iid
	}
	a1 := addItem(w.a1, "CEM1", "ppc cement")
	a2 := addItem(w.a2, "CEMENT", "Cement bag PPC")

	st, out := w.call("looker", http.MethodGet, w.a1, "/masters/products/link-review", nil)
	if st != http.StatusOK || out["canLink"] != false {
		t.Fatalf("review: %d %v", st, out)
	}
	found := false
	for _, x := range out["items"].([]any) {
		it := x.(map[string]any)
		c := it["candidates"].([]any)
		switch it["code"] {
		case "CEM1":
			found = len(c) == 1 && c[0].(map[string]any)["sameName"] == true
		case "C1":
			if len(c) != 0 {
				t.Fatalf("C1 candidates: %v", c)
			}
		}
	}
	if !found {
		t.Fatalf("CEM1 not offered: %v", out)
	}
	// Nothing was linked by the review itself.
	if n := w.count(`SELECT count(*) FROM items WHERE product_id IS NOT NULL AND company_id IN ($1, $2)`, w.a1, w.a2); n != 0 {
		t.Fatalf("linked by review: %d", n)
	}
	if st, _ := w.call("looker", http.MethodPost, w.a1, "/masters/products/"+id+"/links", map[string]any{"itemId": a1}); st != http.StatusForbidden {
		t.Fatalf("link without item edit: %d", st)
	}
	var c1ID uuid.UUID
	if err := w.pool.QueryRow(ctx, `SELECT id FROM items WHERE company_id = $1 AND code = 'C1'`, w.a1).Scan(&c1ID); err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+id+"/links", map[string]any{"itemId": c1ID}); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "itemId"), "HSN 3401") {
		t.Fatalf("mismatch: %d %v", st, out)
	}
	// An item of another company cannot be linked from A1.
	if st, _ := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+id+"/links", map[string]any{"itemId": a2}); st != http.StatusUnprocessableEntity {
		t.Fatalf("other company's item: %d", st)
	}
	if st, out := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+id+"/links", map[string]any{"itemId": a1}); st != http.StatusOK || out["name"] != "PPC Cement" {
		t.Fatalf("link: %d %v", st, out)
	}
	if st, _ := w.call("linker", http.MethodPost, w.a2, "/masters/products/"+id+"/links", map[string]any{"itemId": a2}); st != http.StatusOK {
		t.Fatalf("link A2: %d", st)
	}
	// A company links one item to each product: a second matching item of A1 is refused.
	a1b := addItem(w.a1, "CEM2", "PPC cement loose")
	if st, out := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+id+"/links", map[string]any{"itemId": a1b}); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "itemId"), "CEM1") {
		t.Fatalf("second item for the product: %d %v", st, out)
	}
	if n := w.count(`SELECT count(*) FROM items WHERE id = $1 AND product_id = $2 AND name = 'PPC Cement'`, a1, id); n != 1 {
		t.Fatal("A1 item not linked or renamed")
	}
	// The review no longer offers a product that this company already linked to another item.
	_, out = w.call("linker", http.MethodGet, w.a1, "/masters/products/link-review", nil)
	for _, x := range out["items"].([]any) {
		if it := x.(map[string]any); it["code"] == "CEM2" && len(it["candidates"].([]any)) != 0 {
			t.Fatalf("CEM2 still offered a product already linked in A1: %v", it["candidates"])
		}
	}
	// The database itself refuses a second item of A1 for the product, and any change to a linked
	// item's name, kind, HSN, GST rate or unit, whoever writes it. Its price may still change.
	sqlA1 := func(stmt string, args ...any) error {
		return db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1}, nil, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, stmt, args...)
			return err
		})
	}
	if err := sqlA1(`UPDATE items SET product_id = $2 WHERE id = $1`, a1b, id); err == nil || !strings.Contains(err.Error(), "items_company_product_key") {
		t.Fatalf("second link in the database: %v", err)
	}
	for _, set := range []string{"name = 'My cement'", "kind = 'service'", "hsn_code = '252321'", "gst_rate = 28", "unit = 'TON'"} {
		if err := sqlA1(`UPDATE items SET `+set+` WHERE id = $1`, a1); err == nil || !strings.Contains(err.Error(), "keeps its product") {
			t.Fatalf("linked item %s in the database: %v", set, err)
		}
	}
	if err := sqlA1(`UPDATE items SET sale_price = 390 WHERE id = $1`, a1); err != nil {
		t.Fatalf("price of a linked item in the database: %v", err)
	}
	// Counted across the group; identity locked, classification and status still change.
	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products", nil)
	if p := products(out)[0]; p["linkedItems"] != float64(2) || p["locked"] != true {
		t.Fatalf("lock: %v", p)
	}
	ver := w.count(`SELECT version FROM products WHERE id = $1`, id)
	for _, b := range []map[string]any{{"name": "Cement"}, {"gstRate": "28"}, {"hsn": "252321"}, {"unit": "TON"}} {
		b["version"] = ver
		if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, b); st != http.StatusUnprocessableEntity {
			t.Fatalf("locked %v: %d %v", b, st, out)
		}
	}
	cat := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"})
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+id, map[string]any{"productGroupId": cat, "version": ver}); st != http.StatusOK {
		t.Fatalf("classification: %d %v", st, out)
	}
	// The company may change the linked item's price, not its name or GST.
	itemBody := func(name, gst, price string) map[string]any {
		return map[string]any{"name": name, "kind": "goods", "hsn": "2523", "unit": "KGS", "gstRate": gst, "salePrice": price}
	}
	if st, out := w.call("linker", http.MethodPut, w.a1, "/inventory/items/"+a1.String(), itemBody("My cement", "18", "400")); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "name"), "CEM-PPC") {
		t.Fatalf("rename linked item: %d %v", st, out)
	}
	if st, out := w.call("linker", http.MethodPut, w.a1, "/inventory/items/"+a1.String(), itemBody("PPC Cement", "28", "400")); st != http.StatusUnprocessableEntity || fieldOf(out, "gstRate") == "" {
		t.Fatalf("GST of linked item: %d %v", st, out)
	}
	if st, out := w.call("linker", http.MethodPut, w.a1, "/inventory/items/"+a1.String(), itemBody("PPC Cement", "18", "415.50")); st >= 300 {
		t.Fatalf("price of linked item: %d %v", st, out)
	}
	// History records the link with the name change; unlink keeps the name.
	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/"+id+"/history", nil)
	linked := false
	for _, x := range out["history"].([]any) {
		e := x.(map[string]any)
		if e["action"] == "master.product_item_linked" {
			if n, ok := e["details"].(map[string]any)["itemName"].(map[string]any); ok && n["from"] == "ppc cement" {
				linked = true
			}
		}
	}
	if !linked {
		t.Fatalf("history: %v", out)
	}
	if st, _ := w.call("linker", http.MethodPost, w.a1, "/masters/products/"+id+"/links/"+a1.String()+"/unlink", nil); st != http.StatusNoContent {
		t.Fatalf("unlink: %d", st)
	}
	if n := w.count(`SELECT count(*) FROM items WHERE id = $1 AND product_id IS NULL AND name = 'PPC Cement'`, a1); n != 1 {
		t.Fatal("unlink")
	}
	// Once unlinked, the item is the company's own again.
	if err := sqlA1(`UPDATE items SET name = 'PPC cement bag' WHERE id = $1`, a1); err != nil {
		t.Fatalf("rename after unlink: %v", err)
	}
	// No stock moved.
	if n := w.count(`SELECT count(*) FROM stock_moves m JOIN companies c ON c.id = m.company_id WHERE c.group_id = $1`, w.gA); n != 0 {
		t.Fatalf("stock moves: %d", n)
	}
}

// The database keeps a link inside the item's group, and the group-wide count answers only for the
// session's own group.
func TestProductLinkStaysInGroup(t *testing.T) {
	w := pmWorld(t)
	id := w.approved(w.create("pmEditor", "/masters/products", cement()))
	ctx := context.Background()
	err := db.InCompanyTx(ctx, w.pool, w.users["otherGroup"], []uuid.UUID{w.b1}, nil, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate, product_id)
			VALUES ($1, $2, 'X1', 'Cement', '2523', 'KGS', 18, $3)`, uuid.New(), w.b1, id)
		return err
	})
	if err == nil {
		t.Fatal("a group B item linked to a group A product")
	}
	err = db.InCompanyTx(ctx, w.pool, w.users["otherGroup"], []uuid.UUID{w.b1}, nil, func(tx pgx.Tx) error {
		var n int
		return tx.QueryRow(ctx, `SELECT pm01_product_items($1, $2)`, w.gA, id).Scan(&n)
	})
	if err == nil || !strings.Contains(err.Error(), "outside the session") {
		t.Fatalf("count for another group: %v", err)
	}
}

// approved marks a product approved directly, for tests about what comes after approval (PM-06 has
// its own test of the approval itself).
func (w *world) approved(id string) string {
	w.t.Helper()
	w.sql(`UPDATE products SET approval_status = 'approved', approved_at = now() WHERE id = $1`, id)
	return id
}
