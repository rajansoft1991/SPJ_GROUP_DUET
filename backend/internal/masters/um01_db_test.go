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
