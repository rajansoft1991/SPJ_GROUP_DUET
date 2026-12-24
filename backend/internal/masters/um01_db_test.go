package masters_test

// UM-01 database tests: the product reference masters, driven through the real handlers and company
// scope against PostgreSQL with every migration applied (TEST_DATABASE_URL, skipped without it). Each
// run commits its own synthetic groups, companies and users; no other data is read or changed.

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"testing"
)

// um01Roles adds, for one master screen, a group editor, a group viewer, the same editor role granted
// at company A1 only, and an editor in group B. Names are prefixed with the screen's key.
func (w *world) um01Roles(key, res string) {
	w.t.Helper()
	edit := w.role(w.gA, key+"E", res+":VIEW", res+":CREATE", res+":EDIT")
	view := w.role(w.gA, key+"V", res+":VIEW")
	editB := w.role(w.gB, key+"B", res+":VIEW", res+":CREATE", res+":EDIT")
	w.user(key+"Editor", edit, "group")
	w.user(key+"CompanyEditor", edit, "company")
	w.user(key+"Viewer", view, "group")
	w.user(key+"Other", editB, "groupB")
}

func entries(out map[string]any) []map[string]any {
	list, _ := out["entries"].([]any)
	var res []map[string]any
	for _, e := range list {
		res = append(res, e.(map[string]any))
	}
	return res
}

func entryCodes(out map[string]any) []string {
	var c []string
	for _, e := range entries(out) {
		c = append(c, e["code"].(string))
	}
	return c
}

func fieldOf(out map[string]any, field string) string {
	f, _ := errorOf(out)["fields"].(map[string]any)
	s, _ := f[field].(string)
	return s
}

func (w *world) count(q string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) create(user, path string, body map[string]any) string {
	w.t.Helper()
	st, out := w.call(user, http.MethodPost, w.a1, path, body)
	if st != http.StatusCreated {
		w.t.Fatalf("create %s %v: %d %v", path, body, st, out)
	}
	return out["id"].(string)
}

// A product group added in company A1 is the same entry in company A2 of the same group, at a new
// branch and in any financial year; group B neither sees nor reaches it.
func TestProductGroupSharedInGroupOnly(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("pg", "master.product_group")
	id := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "cem", "name": "  Cement   सीमेंट "})

	st, out := w.call("pgViewer", http.MethodGet, w.a2, "/masters/product-groups", nil)
	if st != http.StatusOK || !slices.Equal(entryCodes(out), []string{"CEM"}) {
		t.Fatalf("A2 list: %d %v", st, out)
	}
	if e := entries(out)[0]; e["name"] != "Cement सीमेंट" || e["active"] != true {
		t.Fatalf("stored name or state: %v", e)
	}
	// One row, owned by the group only: no company, branch, type or year column exists to own it.
	if n := w.count(`SELECT count(*) FROM product_groups WHERE group_id = $1`, w.gA); n != 1 {
		t.Fatalf("rows in group A: %d", n)
	}
	br := w.branch(w.a2, w.gA, "BRA2")
	if st, out, _ := w.callAt("pgViewer", http.MethodGet, w.a2, &br, "/masters/product-groups", nil); st != http.StatusOK || len(entries(out)) != 1 {
		t.Fatalf("at a new branch: %d %v", st, out)
	}

	if st, out := w.call("pgOther", http.MethodGet, w.b1, "/masters/product-groups", nil); st != http.StatusOK || len(entries(out)) != 0 {
		t.Fatalf("group B sees: %d %v", st, out)
	}
	before := w.count(`SELECT version FROM product_groups WHERE id = $1`, id)
	if st, _ := w.call("pgOther", http.MethodPut, w.b1, "/masters/product-groups/"+id, map[string]any{"name": "Taken", "version": before}); st != http.StatusNotFound {
		t.Fatalf("group B change: %d", st)
	}
	if st, _ := w.call("pgOther", http.MethodGet, w.b1, "/masters/product-groups/"+id+"/history", nil); st != http.StatusNotFound {
		t.Fatalf("group B history: %d", st)
	}
	// Group B may use the same code for its own, separate entry.
	if st, out := w.call("pgOther", http.MethodPost, w.b1, "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"}); st != http.StatusCreated {
		t.Fatalf("group B own entry: %d %v", st, out)
	}
	if after := w.count(`SELECT version FROM product_groups WHERE id = $1`, id); after != before {
		t.Fatalf("group A entry changed by group B: %d → %d", before, after)
	}
}

// Changing a group master needs the right at the group. View alone, or the same role at one company,
// cannot add or change, and a refused change leaves the data as it was. A user with only this master
// needs no Unit of Measure right, and the dashboard shows exactly the masters the user may view.
func TestProductGroupRights(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("pg", "master.product_group")
	id := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "STEEL", "name": "Steel"})

	for _, u := range []string{"pgViewer", "pgCompanyEditor"} {
		if st, out := w.call(u, http.MethodPost, w.a1, "/masters/product-groups", map[string]any{"code": "PAINT", "name": "Paint"}); st != http.StatusForbidden {
			t.Fatalf("%s create: %d %v", u, st, out)
		}
		if st, out := w.call(u, http.MethodPut, w.a1, "/masters/product-groups/"+id, map[string]any{"name": "Iron", "version": 1}); st != http.StatusForbidden {
			t.Fatalf("%s edit: %d %v", u, st, out)
		}
	}
	if n := w.count(`SELECT count(*) FROM product_groups WHERE group_id = $1 AND name = 'Steel' AND version = 1`, w.gA); n != 1 {
		t.Fatal("a refused change altered the entry")
	}
	if n := w.count(`SELECT count(*) FROM product_groups WHERE group_id = $1`, w.gA); n != 1 {
		t.Fatal("a refused create added an entry")
	}
	_, out := w.call("pgViewer", http.MethodGet, w.a1, "/masters/product-groups", nil)
	if c := can(out); c["view"] != true || c["create"] != false || c["edit"] != false {
		t.Fatalf("viewer rights: %v", c)
	}

	// Only this master: no Unit of Measure right, yet the dashboard opens with this card alone.
	st, out := w.call("pgViewer", http.MethodGet, w.a1, "/masters", nil)
	if st != http.StatusOK {
		t.Fatalf("dashboard: %d %v", st, out)
	}
	var keys []string
	for _, m := range out["masters"].([]any) {
		keys = append(keys, m.(map[string]any)["key"].(string))
	}
	if !slices.Equal(keys, []string{"product-groups"}) {
		t.Fatalf("dashboard cards: %v", keys)
	}
	if st, _ := w.call("pgViewer", http.MethodGet, w.a1, "/masters/units", nil); st != http.StatusForbidden {
		t.Fatalf("units without the unit right: %d", st)
	}
	// A unit-only user does not get the product masters.
	if st, _ := w.call("viewer", http.MethodGet, w.a1, "/masters/product-groups", nil); st != http.StatusForbidden {
		t.Fatalf("product groups with only the unit right: %d", st)
	}
	if st, out := w.call("viewer", http.MethodGet, w.a1, "/masters", nil); st != http.StatusOK || len(out["masters"].([]any)) != 1 {
		t.Fatalf("unit viewer dashboard: %d %v", st, out)
	}
}

// Codes and names are unique in the group after normalisation, also for two creates at once; a bad
// code is refused, and the code cannot change afterwards, through the API or in the database.
func TestProductGroupDuplicatesAndLockedCode(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("pg", "master.product_group")
	id := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "HW", "name": "Hardware"})

	cases := []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"code": " hw ", "name": "Other"}, "code"},
		{map[string]any{"code": "HW2", "name": "  hardware "}, "name"},
		{map[string]any{"code": "H", "name": "Too short code"}, "code"},
		{map[string]any{"code": "HW 3", "name": "Spaced code"}, "code"},
		{map[string]any{"code": "HW4", "name": "x"}, "name"},
	}
	for _, c := range cases {
		st, out := w.call("pgEditor", http.MethodPost, w.a1, "/masters/product-groups", c.body)
		if st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}

	// Two creates of the same code at once: one is saved, the other gets the field error.
	var wg sync.WaitGroup
	results := make([]int, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], _ = w.call("pgEditor", http.MethodPost, w.a1, "/masters/product-groups", map[string]any{"code": "RACE", "name": fmt.Sprintf("Race %d", i)})
		}(i)
	}
	wg.Wait()
	slices.Sort(results)
	if !slices.Equal(results, []int{http.StatusCreated, http.StatusUnprocessableEntity}) {
		t.Fatalf("concurrent creates: %v", results)
	}

	if st, out := w.call("pgEditor", http.MethodPut, w.a1, "/masters/product-groups/"+id, map[string]any{"code": "HX", "name": "Hardware", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "code") == "" {
		t.Fatalf("code change: %d %v", st, out)
	}
	if _, err := w.pool.Exec(context.Background(), `UPDATE product_groups SET code = 'HX' WHERE id = $1`, id); err == nil {
		t.Fatal("the database let the code change")
	}
	// Renaming to a name another entry holds is refused on the name.
	w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "PL", "name": "Plumbing"})
	if st, out := w.call("pgEditor", http.MethodPut, w.a1, "/masters/product-groups/"+id, map[string]any{"name": "PLUMBING", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "name") == "" {
		t.Fatalf("rename to a taken name: %d %v", st, out)
	}
}

// Deactivating hides an entry from the active list without deleting it; reactivating brings it back.
// History keeps every step with old and new values, and a change from an older version is refused.
func TestProductGroupLifecycle(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("pg", "master.product_group")
	id := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "TILE", "name": "Tiles"})
	path := "/masters/product-groups/" + id

	if st, out := w.call("pgEditor", http.MethodPut, w.a1, path, map[string]any{"name": "Floor tiles", "version": 1}); st != http.StatusOK || out["version"] != float64(2) {
		t.Fatalf("rename: %d %v", st, out)
	}
	if st, out := w.call("pgEditor", http.MethodPut, w.a2, path, map[string]any{"isActive": false, "version": 1}); st != http.StatusConflict {
		t.Fatalf("stale change: %d %v", st, out)
	}
	if st, out := w.call("pgEditor", http.MethodPut, w.a2, path, map[string]any{"isActive": false, "version": 2}); st != http.StatusOK || out["active"] != false {
		t.Fatalf("deactivate: %d %v", st, out)
	}
	_, out := w.call("pgViewer", http.MethodGet, w.a1, "/masters/product-groups", nil)
	if len(entries(out)) != 0 {
		t.Fatalf("inactive entry in the active list: %v", out)
	}
	_, out = w.call("pgViewer", http.MethodGet, w.a1, "/masters/product-groups?status=inactive", nil)
	if !slices.Equal(entryCodes(out), []string{"TILE"}) {
		t.Fatalf("inactive list: %v", out)
	}
	if st, out := w.call("pgEditor", http.MethodPut, w.a1, path, map[string]any{"isActive": true, "version": 3}); st != http.StatusOK || out["active"] != true {
		t.Fatalf("reactivate: %d %v", st, out)
	}
	_, out = w.call("pgViewer", http.MethodGet, w.a2, path+"/history", nil)
	var actions []string
	for _, h := range out["history"].([]any) {
		actions = append(actions, h.(map[string]any)["action"].(string))
	}
	want := []string{"master.product_group_reactivated", "master.product_group_deactivated", "master.product_group_updated", "master.product_group_created"}
	if !slices.Equal(actions, want) {
		t.Fatalf("history: %v", actions)
	}
	rename := out["history"].([]any)[2].(map[string]any)["details"].(map[string]any)["name"].(map[string]any)
	if rename["from"] != "Tiles" || rename["to"] != "Floor tiles" {
		t.Fatalf("rename details: %v", rename)
	}
	if n := w.count(`SELECT count(*) FROM product_groups WHERE id = $1`, id); n != 1 {
		t.Fatal("the entry was deleted")
	}
}

// Search, the status filter and pagination.
func TestProductGroupListPaging(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("pg", "master.product_group")
	for i, n := range []string{"Alpha", "Beta", "Gamma"} {
		w.create("pgEditor", "/masters/product-groups", map[string]any{"code": fmt.Sprintf("P%d", i+1), "name": n})
	}
	_, out := w.call("pgViewer", http.MethodGet, w.a1, "/masters/product-groups?pageSize=2&page=2", nil)
	if out["total"] != float64(3) || !slices.Equal(entryCodes(out), []string{"P3"}) {
		t.Fatalf("page 2: %v", out)
	}
	_, out = w.call("pgViewer", http.MethodGet, w.a1, "/masters/product-groups?q=amm", nil)
	if !slices.Equal(entryCodes(out), []string{"P3"}) || out["total"] != float64(1) {
		t.Fatalf("search: %v", out)
	}
}

// A sub-group has exactly one parent product group of the same owning group. A missing, inactive or
// other group's parent is refused clearly; the list filters by parent; names are unique within a
// parent; a sub-group cannot be made active again under an inactive parent.
func TestProductSubGroupParent(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("pg", "master.product_group")
	w.um01Roles("sg", "master.product_sub_group")
	cem := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"})
	stl := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "STL", "name": "Steel"})
	st, out := w.call("pgOther", http.MethodPost, w.b1, "/masters/product-groups", map[string]any{"code": "BGRP", "name": "Group B products"})
	if st != http.StatusCreated {
		t.Fatalf("group B parent: %d %v", st, out)
	}
	other := out["id"].(string)

	// The sub-group form gets its parents with the sub-group right alone.
	st, out = w.call("sgViewer", http.MethodGet, w.a1, "/masters/product-sub-groups/parents", nil)
	if st != http.StatusOK || len(out["productGroups"].([]any)) != 2 {
		t.Fatalf("parents: %d %v", st, out)
	}
	if st, _ := w.call("sgViewer", http.MethodGet, w.a1, "/masters/product-groups", nil); st != http.StatusForbidden {
		t.Fatalf("product groups with the sub-group right only: %d", st)
	}

	ppc := w.create("sgEditor", "/masters/product-sub-groups", map[string]any{"code": "PPC", "name": "PPC cement", "productGroupId": cem})
	w.create("sgEditor", "/masters/product-sub-groups", map[string]any{"code": "TMT", "name": "TMT bars", "productGroupId": stl})
	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"code": "OPC", "name": "OPC cement"}, "productGroupId"},
		{map[string]any{"code": "OPC", "name": "OPC cement", "productGroupId": other}, "productGroupId"},
		{map[string]any{"code": "OPC", "name": "OPC cement", "productGroupId": "00000000-0000-0000-0000-000000000001"}, "productGroupId"},
		{map[string]any{"code": "PPC2", "name": "ppc  CEMENT", "productGroupId": cem}, "name"},
		{map[string]any{"code": "ppc", "name": "Another", "productGroupId": stl}, "code"},
	} {
		st, out := w.call("sgEditor", http.MethodPost, w.a1, "/masters/product-sub-groups", c.body)
		if st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	// The same name under another parent is a different sub-group.
	w.create("sgEditor", "/masters/product-sub-groups", map[string]any{"code": "PPCS", "name": "PPC cement", "productGroupId": stl})

	_, out = w.call("sgViewer", http.MethodGet, w.a2, "/masters/product-sub-groups?parent="+cem, nil)
	if !slices.Equal(entryCodes(out), []string{"PPC"}) {
		t.Fatalf("filter by parent: %v", out)
	}
	if pg := entries(out)[0]["productGroup"].(map[string]any); pg["code"] != "CEM" || pg["id"] != cem {
		t.Fatalf("parent in the list: %v", pg)
	}

	// Moving to another parent is recorded; an inactive parent cannot take a sub-group.
	if st, out := w.call("sgEditor", http.MethodPut, w.a1, "/masters/product-sub-groups/"+ppc, map[string]any{"productGroupId": stl, "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "name") == "" {
		t.Fatalf("move onto a parent holding the same name: %d %v", st, out)
	}
	if st, out := w.call("pgEditor", http.MethodPut, w.a1, "/masters/product-groups/"+stl, map[string]any{"isActive": false, "version": 1}); st != http.StatusOK {
		t.Fatalf("deactivate parent: %d %v", st, out)
	}
	if st, out := w.call("sgEditor", http.MethodPost, w.a1, "/masters/product-sub-groups", map[string]any{"code": "WIRE", "name": "Wire", "productGroupId": stl}); st != http.StatusUnprocessableEntity || fieldOf(out, "productGroupId") == "" {
		t.Fatalf("child under an inactive parent: %d %v", st, out)
	}
	if st, out := w.call("sgEditor", http.MethodPut, w.a1, "/masters/product-sub-groups/"+ppc, map[string]any{"isActive": false, "version": 1}); st != http.StatusOK {
		t.Fatalf("deactivate child: %d %v", st, out)
	}
	if st, out := w.call("sgEditor", http.MethodPut, w.a1, "/masters/product-sub-groups/"+ppc, map[string]any{"productGroupId": stl, "isActive": true, "version": 2}); st != http.StatusUnprocessableEntity {
		t.Fatalf("reactivate under an inactive parent: %d %v", st, out)
	}
	tmt := entries(func() map[string]any {
		_, o := w.call("sgViewer", http.MethodGet, w.a1, "/masters/product-sub-groups?status=all&q=TMT", nil)
		return o
	}())[0]["id"].(string)
	if st, out := w.call("sgEditor", http.MethodPut, w.a1, "/masters/product-sub-groups/"+tmt, map[string]any{"isActive": false, "version": 1}); st != http.StatusOK {
		t.Fatalf("deactivate TMT: %d %v", st, out)
	}
	if st, out := w.call("sgEditor", http.MethodPut, w.a1, "/masters/product-sub-groups/"+tmt, map[string]any{"isActive": true, "version": 2}); st != http.StatusUnprocessableEntity || fieldOf(out, "isActive") == "" {
		t.Fatalf("reactivate under its own inactive parent: %d %v", st, out)
	}
	// The database itself keeps a sub-group inside its parent's group.
	if _, err := w.pool.Exec(context.Background(), `UPDATE product_sub_groups SET product_group_id = $2 WHERE id = $1`, ppc, other); err == nil {
		t.Fatal("the database let a sub-group point into another group")
	}
	_, out = w.call("sgViewer", http.MethodGet, w.a1, "/masters/product-sub-groups/"+ppc+"/history", nil)
	if n := len(out["history"].([]any)); n != 2 {
		t.Fatalf("sub-group history: %v", out)
	}
}

// Product Category and Manufacturer: shared in the group, isolated from other groups, unique,
// locked codes, and nothing else is created (no company, customer, supplier or ledger).
func TestCategoryAndManufacturer(t *testing.T) {
	w := newWorld(t)
	for _, m := range []struct{ key, path, res, table string }{
		{"pc", "/masters/product-categories", "master.product_category", "product_categories"},
		{"mf", "/masters/manufacturers", "master.manufacturer", "manufacturers"},
	} {
		w.um01Roles(m.key, m.res)
		before := w.count(`SELECT (SELECT count(*) FROM companies) + (SELECT count(*) FROM customers) + (SELECT count(*) FROM suppliers) + (SELECT count(*) FROM accounts)`)
		id := w.create(m.key+"Editor", m.path, map[string]any{"code": "ACC", "name": "ACC Limited"})
		if after := w.count(`SELECT (SELECT count(*) FROM companies) + (SELECT count(*) FROM customers) + (SELECT count(*) FROM suppliers) + (SELECT count(*) FROM accounts)`); after != before {
			t.Fatalf("%s created companies, parties or ledgers: %d → %d", m.key, before, after)
		}
		if _, out := w.call(m.key+"Viewer", http.MethodGet, w.a2, m.path+"?q=acc", nil); !slices.Equal(entryCodes(out), []string{"ACC"}) {
			t.Fatalf("%s in A2: %v", m.key, out)
		}
		if _, out := w.call(m.key+"Other", http.MethodGet, w.b1, m.path, nil); len(entries(out)) != 0 {
			t.Fatalf("%s seen by group B: %v", m.key, out)
		}
		if st, out := w.call(m.key+"Editor", http.MethodPost, w.a1, m.path, map[string]any{"code": "ACC2", "name": "acc limited"}); st != http.StatusUnprocessableEntity || fieldOf(out, "name") == "" {
			t.Fatalf("%s duplicate name: %d %v", m.key, st, out)
		}
		if st, _ := w.call(m.key+"CompanyEditor", http.MethodPost, w.a1, m.path, map[string]any{"code": "UTC", "name": "UltraTech"}); st != http.StatusForbidden {
			t.Fatalf("%s company-level create: %d", m.key, st)
		}
		if _, err := w.pool.Exec(context.Background(), `UPDATE `+m.table+` SET code = 'ACX' WHERE id = $1`, id); err == nil {
			t.Fatalf("%s code changed in the database", m.key)
		}
		if st, out := w.call(m.key+"Editor", http.MethodPut, w.a1, m.path+"/"+id, map[string]any{"isActive": false, "version": 1}); st != http.StatusOK || out["active"] != false {
			t.Fatalf("%s deactivate: %d %v", m.key, st, out)
		}
	}
}

// A packing size is a named pack of an exact positive quantity of an active unit of the same group.
// The same pack written differently (50 and 50.000) is one pack; invalid packs are refused; the form
// gets its units with the packing size right alone.
func TestPackingSize(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	st, out := w.call("psViewer", http.MethodGet, w.a1, "/masters/packing-sizes/units", nil)
	if st != http.StatusOK || len(out["units"].([]any)) != len(oldList) {
		t.Fatalf("units for the form: %d %v", st, out)
	}
	if st, _ := w.call("psViewer", http.MethodGet, w.a1, "/masters/units", nil); st != http.StatusForbidden {
		t.Fatalf("unit screen with the packing right only: %d", st)
	}
	id := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG50", "name": "Cement bag 50 kg", "packKind": "Bag", "quantity": "50.000", "unit": "kgs"})
	_, out = w.call("psViewer", http.MethodGet, w.a2, "/masters/packing-sizes", nil)
	if e := entries(out)[0]; e["quantity"] != "50" || e["unit"] != "KGS" || e["packKind"] != "Bag" {
		t.Fatalf("stored pack: %v", e)
	}
	w.sql(`UPDATE units_of_measure SET is_active = false WHERE group_id = $1 AND code = 'GMS'`, w.gA)
	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"code": "BAG50B", "name": "Another bag", "packKind": "bag", "quantity": "50", "unit": "KGS"}, "quantity"},
		{map[string]any{"code": "ZERO", "name": "Zero pack", "packKind": "Bag", "quantity": "0", "unit": "KGS"}, "quantity"},
		{map[string]any{"code": "NEG", "name": "Negative pack", "packKind": "Bag", "quantity": "-5", "unit": "KGS"}, "quantity"},
		{map[string]any{"code": "FINE", "name": "Too fine", "packKind": "Bag", "quantity": "1.2345", "unit": "KGS"}, "quantity"},
		{map[string]any{"code": "NOUNIT", "name": "No unit", "packKind": "Bag", "quantity": "1", "unit": "XYZ"}, "unit"},
		{map[string]any{"code": "OLDUNIT", "name": "Inactive unit", "packKind": "Pouch", "quantity": "500", "unit": "GMS"}, "unit"},
		{map[string]any{"code": "NOKIND", "name": "No kind", "packKind": "", "quantity": "1", "unit": "KGS"}, "packKind"},
	} {
		st, out := w.call("psEditor", http.MethodPost, w.a1, "/masters/packing-sizes", c.body)
		if st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	// 25 KGS bag and 50 LTR drum are other packs.
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG25", "name": "Bag 25 kg", "packKind": "Bag", "quantity": "25", "unit": "KGS"})
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "DRUM50", "name": "Drum 50 litre", "packKind": "Drum", "quantity": "50", "unit": "LTR"})
	// A change to the pack is recorded with old and new values; it cannot become a duplicate.
	if st, out := w.call("psEditor", http.MethodPut, w.a1, "/masters/packing-sizes/"+id, map[string]any{"quantity": "25.0", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "quantity") == "" {
		t.Fatalf("change into a duplicate pack: %d %v", st, out)
	}
	if st, out := w.call("psEditor", http.MethodPut, w.a1, "/masters/packing-sizes/"+id, map[string]any{"quantity": "45.5", "version": 1}); st != http.StatusOK || out["quantity"] != "45.5" {
		t.Fatalf("change quantity: %d %v", st, out)
	}
	_, out = w.call("psViewer", http.MethodGet, w.a1, "/masters/packing-sizes/"+id+"/history", nil)
	q := out["history"].([]any)[0].(map[string]any)["details"].(map[string]any)["quantity"].(map[string]any)
	if q["from"] != "50" || q["to"] != "45.5" {
		t.Fatalf("history of the quantity: %v", q)
	}
	// No stock or item is touched by any of this.
	if n := w.count(`SELECT count(*) FROM stock_moves m JOIN companies c ON c.id = m.company_id WHERE c.group_id = $1`, w.gA); n != 0 {
		t.Fatalf("stock moves: %d", n)
	}
}

// Correction round 1, item 1: a stale rename, retried with the fresh version and only the name, keeps
// what someone else changed meanwhile (a pack's quantity, a sub-group's parent), and the history shows
// each person's own change only.
func TestStaleRetryKeepsConcurrentChange(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	w.um01Roles("pg", "master.product_group")
	w.um01Roles("sg", "master.product_sub_group")
	pack := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG50", "name": "Cement bag", "packKind": "Bag", "quantity": "50", "unit": "KGS"})
	path := "/masters/packing-sizes/" + pack
	// B changes the quantity; A, who opened version 1, renames.
	if st, out := w.call("psEditor", http.MethodPut, w.a2, path, map[string]any{"quantity": "45", "version": 1}); st != http.StatusOK {
		t.Fatalf("B: %d %v", st, out)
	}
	st, out := w.call("psEditor", http.MethodPut, w.a1, path, map[string]any{"name": "Cement bag big", "version": 1})
	if st != http.StatusConflict {
		t.Fatalf("A stale: %d %v", st, out)
	}
	now := errorOf(out)["details"].(map[string]any)
	if now["quantity"] != "45" || now["version"] != float64(2) {
		t.Fatalf("latest values in the conflict: %v", now)
	}
	if st, out := w.call("psEditor", http.MethodPut, w.a1, path, map[string]any{"name": "Cement bag big", "version": 2}); st != http.StatusOK || out["quantity"] != "45" || out["name"] != "Cement bag big" {
		t.Fatalf("A retry: %d %v", st, out)
	}
	_, out = w.call("psViewer", http.MethodGet, w.a1, path+"/history", nil)
	h := out["history"].([]any)
	last, prev := h[0].(map[string]any)["details"].(map[string]any), h[1].(map[string]any)["details"].(map[string]any)
	if _, ok := last["quantity"]; ok || last["name"] == nil {
		t.Fatalf("A's history entry: %v", last)
	}
	if q := prev["quantity"].(map[string]any); q["from"] != "50" || q["to"] != "45" {
		t.Fatalf("B's history entry: %v", prev)
	}

	cem := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"})
	stl := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "STL", "name": "Steel"})
	sub := w.create("sgEditor", "/masters/product-sub-groups", map[string]any{"code": "MIX", "name": "Mixed", "productGroupId": cem})
	spath := "/masters/product-sub-groups/" + sub
	if st, out := w.call("sgEditor", http.MethodPut, w.a2, spath, map[string]any{"productGroupId": stl, "version": 1}); st != http.StatusOK {
		t.Fatalf("B moves: %d %v", st, out)
	}
	if st, _ := w.call("sgEditor", http.MethodPut, w.a1, spath, map[string]any{"name": "Mixed goods", "version": 1}); st != http.StatusConflict {
		t.Fatalf("A stale rename: %d", st)
	}
	st, out = w.call("sgEditor", http.MethodPut, w.a1, spath, map[string]any{"name": "Mixed goods", "version": 2})
	if st != http.StatusOK || out["productGroup"].(map[string]any)["code"] != "STL" {
		t.Fatalf("A retry keeps B's parent: %d %v", st, out)
	}
}

// Correction round 1, item 2: an entry whose unit or parent is made inactive keeps its own active flag
// but is no longer available for new use; it is findable as blocked with the reason, and comes back by
// itself when the unit or parent is active again. An entry made inactive by hand stays inactive.
func TestAvailabilityFollowsDependencies(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	w.um01Roles("pg", "master.product_group")
	w.um01Roles("sg", "master.product_sub_group")
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "POUCH", "name": "Pouch 500 g", "packKind": "Pouch", "quantity": "500", "unit": "GMS"})
	manual := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "POUCH1K", "name": "Pouch 1000 g", "packKind": "Pouch", "quantity": "1000", "unit": "GMS"})
	if st, _ := w.call("psEditor", http.MethodPut, w.a1, "/masters/packing-sizes/"+manual, map[string]any{"isActive": false, "version": 1}); st != http.StatusOK {
		t.Fatal("manual deactivation")
	}
	list := func(user, path string) map[string]any {
		_, out := w.call(user, http.MethodGet, w.a1, path, nil)
		return out
	}
	w.sql(`UPDATE units_of_measure SET is_active = false WHERE group_id = $1 AND code = 'GMS'`, w.gA)
	if out := list("psViewer", "/masters/packing-sizes"); len(entries(out)) != 0 {
		t.Fatalf("a pack of an inactive unit is offered: %v", out)
	}
	out := list("psViewer", "/masters/packing-sizes?status=blocked")
	if !slices.Equal(entryCodes(out), []string{"POUCH"}) {
		t.Fatalf("blocked packs: %v", out)
	}
	if e := entries(out)[0]; e["active"] != true || e["available"] != false || e["blockedReason"] == "" || e["unitActive"] != false {
		t.Fatalf("blocked pack: %v", e)
	}
	if !slices.Equal(entryCodes(list("psViewer", "/masters/packing-sizes?status=inactive")), []string{"POUCH1K"}) {
		t.Fatal("the manually inactive pack is not listed as inactive")
	}
	if n := w.count(`SELECT count(*) FROM packing_sizes WHERE group_id = $1 AND is_active`, w.gA); n != 1 {
		t.Fatalf("the unit's state changed packs' own flags: %d active", n)
	}
	w.sql(`UPDATE units_of_measure SET is_active = true WHERE group_id = $1 AND code = 'GMS'`, w.gA)
	if !slices.Equal(entryCodes(list("psViewer", "/masters/packing-sizes")), []string{"POUCH"}) {
		t.Fatal("restoring the unit did not restore the pack, or restored the manually inactive one")
	}

	cem := w.create("pgEditor", "/masters/product-groups", map[string]any{"code": "CEM", "name": "Cement"})
	w.create("sgEditor", "/masters/product-sub-groups", map[string]any{"code": "PPC", "name": "PPC", "productGroupId": cem})
	if st, _ := w.call("pgEditor", http.MethodPut, w.a1, "/masters/product-groups/"+cem, map[string]any{"isActive": false, "version": 1}); st != http.StatusOK {
		t.Fatal("parent deactivation")
	}
	if out := list("sgViewer", "/masters/product-sub-groups"); len(entries(out)) != 0 {
		t.Fatalf("a sub-group of an inactive parent is offered: %v", out)
	}
	if e := entries(list("sgViewer", "/masters/product-sub-groups?status=blocked"))[0]; e["code"] != "PPC" || e["available"] != false || e["active"] != true {
		t.Fatalf("blocked sub-group: %v", e)
	}
	_, out = w.call("sgViewer", http.MethodGet, w.a1, "/masters", nil)
	for _, m := range out["masters"].([]any) {
		if card := m.(map[string]any); card["key"] == "product-sub-groups" && (card["blocked"] != float64(1) || card["active"] != float64(0)) {
			t.Fatalf("dashboard counts: %v", card)
		}
	}
	if st, _ := w.call("pgEditor", http.MethodPut, w.a1, "/masters/product-groups/"+cem, map[string]any{"isActive": true, "version": 2}); st != http.StatusOK {
		t.Fatal("parent reactivation")
	}
	if !slices.Equal(entryCodes(list("sgViewer", "/masters/product-sub-groups")), []string{"PPC"}) {
		t.Fatal("restoring the parent did not restore the sub-group")
	}
}
