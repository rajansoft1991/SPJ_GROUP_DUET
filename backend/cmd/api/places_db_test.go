package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestGodownsBinsCostCentres is the Duet D2.5 proof for the company storage and cost masters on
// synthetic data: a godown lives inside a branch of the company, its code is unique in that branch
// and fixed, a bin sits inside an active godown, a used entry is made inactive rather than deleted,
// a stale edit is refused; a cost centre may sit under one top-level category, never under itself
// or under a child; every change is audited.
func TestGodownsBinsCostCentres(t *testing.T) {
	w := newBillingWorld(t, "finance")
	base := w.base + "/places"
	var g struct {
		ID, Code, Name, StorageType string
		Version                     int
		Active                      bool
	}
	if st, b := w.call("POST", base+"/godowns", map[string]any{"branchId": w.br.String(), "code": "g", "name": "x"}); st != 422 || !strings.Contains(string(b), "code") || !strings.Contains(string(b), "name") {
		t.Fatalf("bad godown: %d %s", st, b)
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": w.br.String(), "code": "gd1", "name": "Main  godown", "storageType": "shed", "capacity": "500 bags"}), &g); err != nil {
		t.Fatal(err)
	}
	if g.Code != "GD1" || g.Name != "Main godown" || g.StorageType != "shed" || !g.Active {
		t.Fatalf("godown: %+v", g)
	}
	if st, b := w.call("POST", base+"/godowns", map[string]any{"branchId": w.br.String(), "code": "GD1", "name": "Other"}); st != 422 || !strings.Contains(string(b), "this code") {
		t.Fatalf("duplicate code: %d %s", st, b)
	}
	if st, _ := w.call("POST", base+"/godowns", map[string]any{"branchId": "00000000-0000-0000-0000-000000000001", "code": "GD2", "name": "Nowhere"}); st != 422 {
		t.Fatalf("foreign branch: %d", st)
	}
	bin := w.field(w.must(201, "POST", base+"/godowns/"+g.ID+"/bins", map[string]any{"code": "a1", "name": "Rack A1"}), "id")
	if st, _ := w.call("POST", base+"/godowns/"+g.ID+"/bins", map[string]any{"code": "A1", "name": "Again"}); st != 422 {
		t.Fatalf("duplicate bin: %d", st)
	}
	w.must(200, "PUT", base+"/godowns/"+g.ID+"/bins/"+bin, map[string]any{"name": "Rack A1 (left)", "version": 1})
	// A stale version is refused; making it inactive keeps it in the list.
	if st, _ := w.call("PUT", base+"/godowns/"+g.ID, map[string]any{"name": "Renamed", "version": 9}); st != 409 {
		t.Fatalf("stale edit: %d", st)
	}
	w.must(200, "PUT", base+"/godowns/"+g.ID, map[string]any{"name": "Main godown", "storageType": "shed", "capacity": "500 bags", "active": false, "version": g.Version})
	if st, b := w.call("POST", base+"/godowns/"+g.ID+"/bins", map[string]any{"code": "B1", "name": "Rack B1"}); st != 422 || !strings.Contains(string(b), "inactive") {
		t.Fatalf("bin in inactive godown: %d %s", st, b)
	}
	var list struct {
		Godowns []struct {
			Code   string
			Active bool
			Bins   int
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/godowns?branch="+w.br.String(), nil), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Godowns) != 1 || list.Godowns[0].Active || list.Godowns[0].Bins != 1 {
		t.Fatalf("list: %+v", list)
	}
	if _, err := w.pool.Exec(t.Context(), `UPDATE godowns SET code = 'GD9' WHERE id = $1`, g.ID); err == nil {
		t.Fatal("a godown code changed")
	}

	// Cost centres: one category level.
	cat := w.field(w.must(201, "POST", base+"/cost-centres", map[string]any{"code": "OPS", "name": "Operations"}), "id")
	child := w.field(w.must(201, "POST", base+"/cost-centres", map[string]any{"code": "FLEET", "name": "Fleet", "parentId": cat}), "id")
	if st, b := w.call("POST", base+"/cost-centres", map[string]any{"code": "TRUCK1", "name": "Truck 1", "parentId": child}); st != 422 || !strings.Contains(string(b), "top-level") {
		t.Fatalf("grandchild: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/cost-centres/"+cat, map[string]any{"name": "Operations", "parentId": child, "version": 1}); st != 422 || !strings.Contains(string(b), "parentId") {
		t.Fatalf("category under its child: %d %s", st, b)
	}
	if st, _ := w.call("POST", base+"/cost-centres", map[string]any{"code": "OPS2", "name": "operations"}); st != 422 {
		t.Fatalf("duplicate name: %d", st)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE company_id = '%s' AND action IN ('inventory.godown_created', 'inventory.godown_updated', 'inventory.bin_created', 'inventory.bin_updated', 'finance.cost_centre_created')`, w.co)); n != 6 {
		t.Fatalf("audit rows: %d", n)
	}
}
