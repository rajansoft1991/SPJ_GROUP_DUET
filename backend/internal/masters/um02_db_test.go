package masters_test

// UM-02 database tests: unit dimension, exact base factor and precision, and their use on packing
// sizes, against PostgreSQL with every migration applied (TEST_DATABASE_URL, skipped without it).
// Each run commits its own synthetic groups, companies and users; no other data is read or changed.

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
)

// unitOf reads a unit of the units list by code.
func unitOf(t *testing.T, out map[string]any, code string) map[string]any {
	t.Helper()
	for _, u := range out["units"].([]any) {
		if m := u.(map[string]any); m["code"] == code {
			return m
		}
	}
	t.Fatalf("unit %s not listed", code)
	return nil
}

// setUnit changes a unit's definition as a user, naming the current version.
func (w *world) setUnit(user, code string, body map[string]any) (int, map[string]any) {
	w.t.Helper()
	id := unitID(w.t, w, w.gA, code)
	body["version"] = ver(w.t, w, id)
	return w.call(user, http.MethodPut, w.a1, "/masters/units/"+id.String(), body)
}

// itemIn adds an item with the given unit in one company, as the system would.
func (w *world) itemIn(company uuid.UUID, code, unit string) {
	w.t.Helper()
	ctx := context.Background()
	err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{company}, nil, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate)
			VALUES ($1, $2, $3, 'Synthetic item', '3401', $4, 18)`, uuid.New(), company, code, unit)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// A new group (fresh installation and every group made later) gets the standard definitions for the
// seeded units only; PCS, packaging units and custom units stay unknown, and a renamed seeded unit is
// never guessed.
func TestUnitStandardDefinitions(t *testing.T) {
	w := newWorld(t)
	st, out := w.call("viewer", http.MethodGet, w.a1, "/masters/units", nil)
	if st != http.StatusOK {
		t.Fatalf("list: %d %v", st, out)
	}
	want := map[string][2]string{"KGS": {"mass", "1"}, "GMS": {"mass", "0.001"}, "TON": {"mass", "1000"}, "QTL": {"mass", "100"},
		"LTR": {"volume", "1"}, "MLT": {"volume", "0.001"}, "MTR": {"length", "1"}, "CMS": {"length", "0.01"},
		"SQM": {"area", "1"}, "SQF": {"area", "0.09290304"}, "NOS": {"count", "1"}, "DOZ": {"count", "12"}}
	for _, code := range oldList {
		u := unitOf(t, out, code)
		if d, ok := want[code]; ok {
			if u["dimension"] != d[0] || u["baseFactor"] != d[1] || u["standard"] != true || u["decimals"] != nil {
				t.Fatalf("%s: %v", code, u)
			}
		} else if u["dimension"] != nil || u["baseFactor"] != nil || u["standard"] != false {
			t.Fatalf("%s should be unknown: %v", code, u)
		}
	}
	// A seeded unit a group renamed keeps no guessed meaning when the standard seed runs again.
	w.sql(`UPDATE units_of_measure SET name = 'Kilo bags', dimension = NULL, base_factor = NULL WHERE group_id = $1 AND code = 'KGS'`, w.gA)
	w.sql(`SELECT um02_seed_unit_dimensions($1)`, w.gA)
	if n := w.count(`SELECT count(*) FROM units_of_measure WHERE group_id = $1 AND code = 'KGS' AND dimension IS NULL`, w.gA); n != 1 {
		t.Fatal("a renamed seeded unit was given a dimension")
	}
	// A unit a group added itself is unknown.
	w.create("groupEditor", "/masters/units", map[string]any{"code": "PKT", "name": "Packets"})
	_, out = w.call("viewer", http.MethodGet, w.a1, "/masters/units", nil)
	if u := unitOf(t, out, "PKT"); u["dimension"] != nil {
		t.Fatalf("custom unit: %v", u)
	}
}

// Setting a dimension needs the unit edit right at the group, checks every value exactly and is
// recorded with old and new values and who set it.
func TestUnitDefinitionRightsAndAudit(t *testing.T) {
	w := newWorld(t)
	body := func() map[string]any { return map[string]any{"dimension": "mass", "baseFactor": "50"} }
	for _, u := range []string{"viewer", "companyEditor"} {
		if st, out := w.setUnit(u, "BAG", body()); st != http.StatusForbidden {
			t.Fatalf("%s: %d %v", u, st, out)
		}
	}
	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"dimension": "weight", "baseFactor": "1"}, "dimension"},
		{map[string]any{"dimension": "mass"}, "baseFactor"},
		{map[string]any{"baseFactor": "2"}, "dimension"},
		{map[string]any{"dimension": "mass", "baseFactor": "0"}, "baseFactor"},
		{map[string]any{"dimension": "mass", "baseFactor": "-1"}, "baseFactor"},
		{map[string]any{"dimension": "mass", "baseFactor": "1e3"}, "baseFactor"},
		{map[string]any{"dimension": "mass", "baseFactor": "0.0000000000001"}, "baseFactor"},
		{map[string]any{"dimension": "mass", "baseFactor": 50}, "baseFactor"},
		{map[string]any{"decimals": 4}, "decimals"},
		{map[string]any{"decimals": -1}, "decimals"},
	} {
		if st, out := w.setUnit("groupEditor", "BAG", c.body); st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	if n := w.count(`SELECT count(*) FROM units_of_measure WHERE group_id = $1 AND code = 'BAG' AND dimension IS NULL AND version = 1`, w.gA); n != 1 {
		t.Fatal("a refused change altered BAG")
	}
	st, out := w.setUnit("groupEditor", "BAG", map[string]any{"dimension": "mass", "baseFactor": "50.000000000000", "decimals": 0})
	if st != http.StatusOK || out["dimension"] != "mass" || out["baseFactor"] != "50" || out["decimals"] != float64(0) || out["standard"] != false {
		t.Fatalf("set BAG: %d %v", st, out)
	}
	if n := w.count(`SELECT count(*) FROM units_of_measure WHERE group_id = $1 AND code = 'BAG'
		AND dimension_set_by = $2 AND dimension_set_at IS NOT NULL AND base_factor = 50`, w.gA, w.users["groupEditor"]); n != 1 {
		t.Fatal("who set the dimension is not recorded")
	}
	id := unitID(t, w, w.gA, "BAG")
	_, out = w.call("viewer", http.MethodGet, w.a2, "/masters/units/"+id.String()+"/history", nil)
	d := out["history"].([]any)[0].(map[string]any)["details"].(map[string]any)
	if dim := d["dimension"].(map[string]any); dim["from"] != nil || dim["to"] != "mass" {
		t.Fatalf("history dimension: %v", d)
	}
	if f := d["baseFactor"].(map[string]any); f["to"] != "50" {
		t.Fatalf("history factor: %v", d)
	}
	// The same group sees it from company A2; group B's BAG is untouched.
	_, out = w.call("viewer", http.MethodGet, w.a2, "/masters/units", nil)
	if u := unitOf(t, out, "BAG"); u["dimension"] != "mass" {
		t.Fatalf("A2: %v", u)
	}
	if n := w.count(`SELECT count(*) FROM units_of_measure WHERE group_id = $1 AND code = 'BAG' AND dimension IS NULL`, w.gB); n != 1 {
		t.Fatal("group B's unit changed")
	}
}

// A known dimension and factor lock once an item in any company of the group, or a packing size,
// uses the unit. An unknown one can still be set once; decimals can still change while packs fit.
func TestUnitDefinitionLockedAfterUse(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	w.create("groupEditor", "/masters/units", map[string]any{"code": "PKT", "name": "Packets"})
	// Unused: set, change and clear freely.
	for _, b := range []map[string]any{{"dimension": "count", "baseFactor": "10"}, {"dimension": "count", "baseFactor": "12"}, {"dimension": nil}} {
		if st, out := w.setUnit("groupEditor", "PKT", b); st != http.StatusOK {
			t.Fatalf("unused %v: %d %v", b, st, out)
		}
	}
	// Used by an item of company A2 while still unknown: may be set once.
	w.itemIn(w.a2, "SOAP4", "PKT")
	if st, out := w.setUnit("groupEditor", "PKT", map[string]any{"dimension": "count", "baseFactor": "4"}); st != http.StatusOK || out["locked"] != true {
		t.Fatalf("first definition of a used unit: %d %v", st, out)
	}
	for _, b := range []map[string]any{{"dimension": "count", "baseFactor": "6"}, {"dimension": "mass", "baseFactor": "4"}, {"dimension": nil}} {
		st, out := w.setUnit("groupEditor", "PKT", b)
		if st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "dimension"), "1 items") {
			t.Fatalf("locked by an item %v: %d %v", b, st, out)
		}
	}
	// A standard unit used by a packing size is locked too; its decimals may still change.
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG50", "name": "Bag 50 kg", "packKind": "Bag", "quantity": "50", "unit": "KGS"})
	if st, out := w.setUnit("groupEditor", "KGS", map[string]any{"dimension": "mass", "baseFactor": "2"}); st != http.StatusUnprocessableEntity || fieldOf(out, "dimension") == "" {
		t.Fatalf("locked by a pack: %d %v", st, out)
	}
	if st, out := w.setUnit("groupEditor", "KGS", map[string]any{"decimals": 2}); st != http.StatusOK || out["decimals"] != float64(2) {
		t.Fatalf("decimals on a used unit: %d %v", st, out)
	}
	// Renaming or making inactive still works as before, with the definition kept.
	if st, out := w.setUnit("groupEditor", "PKT", map[string]any{"name": "Packets of four"}); st != http.StatusOK || out["dimension"] != "count" {
		t.Fatalf("rename: %d %v", st, out)
	}
	// No item, stock or pack quantity changed.
	if n := w.count(`SELECT count(*) FROM items WHERE company_id = $1 AND unit = 'PKT'`, w.a2); n != 1 {
		t.Fatalf("item: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM packing_sizes WHERE group_id = $1 AND quantity = 50 AND unit_code = 'KGS'`, w.gA); n != 1 {
		t.Fatal("pack changed")
	}
}

// Decimals limit pack quantities exactly; lowering them is refused while a pack needs more.
func TestUnitDecimalsOnPacks(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	w.setUnit("groupEditor", "GMS", map[string]any{"decimals": 0})
	if st, out := w.call("psEditor", http.MethodPost, w.a1, "/masters/packing-sizes", map[string]any{"code": "P1", "name": "Pouch", "packKind": "Pouch", "quantity": "0.5", "unit": "GMS"}); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "quantity"), "whole") {
		t.Fatalf("decimal grams: %d %v", st, out)
	}
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "P2", "name": "Pouch 500 g", "packKind": "Pouch", "quantity": "500", "unit": "GMS"})
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "B1", "name": "Bag", "packKind": "Bag", "quantity": "1.25", "unit": "KGS"})
	if st, out := w.setUnit("groupEditor", "KGS", map[string]any{"decimals": 1}); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "decimals"), "B1") {
		t.Fatalf("lower decimals below a pack: %d %v", st, out)
	}
	if st, _ := w.setUnit("groupEditor", "KGS", map[string]any{"decimals": 2}); st != http.StatusOK {
		t.Fatalf("decimals that fit: %d", st)
	}
	if st, out := w.call("psEditor", http.MethodPost, w.a1, "/masters/packing-sizes", map[string]any{"code": "B2", "name": "Bag fine", "packKind": "Box", "quantity": "1.255", "unit": "KGS"}); st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "quantity"), "2 decimals") {
		t.Fatalf("too many decimals: %d %v", st, out)
	}
	// Clearing decimals goes back to today's three.
	if st, _ := w.setUnit("groupEditor", "KGS", map[string]any{"decimals": nil}); st != http.StatusOK {
		t.Fatalf("clear decimals: %d", st)
	}
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "B3", "name": "Box fine", "packKind": "Box", "quantity": "1.255", "unit": "KGS"})
}

// Equal packs of the same kind are refused across units of one dimension; other kinds, unknown units
// and other groups are free. The list shows the dimension and the base quantity.
func TestPackEquivalence(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	id := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG50", "name": "Bag 50 kg", "packKind": "Bag", "quantity": "50", "unit": "KGS"})
	for _, b := range []map[string]any{
		{"code": "BAG50G", "name": "Bag in grams", "packKind": "Bag", "quantity": "50000", "unit": "GMS"},
		{"code": "BAG005T", "name": "Bag in tonnes", "packKind": "  bag ", "quantity": "0.05", "unit": "TON"},
		{"code": "BAGHALFQ", "name": "Bag in quintals", "packKind": "BAG", "quantity": "0.5", "unit": "QTL"},
	} {
		st, out := w.call("psEditor", http.MethodPost, w.a1, "/masters/packing-sizes", b)
		if st != http.StatusUnprocessableEntity || !strings.Contains(fieldOf(out, "quantity"), "BAG50") {
			t.Fatalf("%v: %d %v", b, st, out)
		}
	}
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BOT50", "name": "Bottle 50 kg", "packKind": "Bottle", "quantity": "50", "unit": "KGS"})
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG50P", "name": "Bag 50 pieces", "packKind": "Bag", "quantity": "50", "unit": "PCS"})
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG50N", "name": "Bag 50 numbers", "packKind": "Bag", "quantity": "50", "unit": "NOS"})
	w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BOX1D", "name": "Box dozen", "packKind": "Box", "quantity": "1", "unit": "DOZ"})
	if st, out := w.call("psEditor", http.MethodPost, w.a1, "/masters/packing-sizes", map[string]any{"code": "BOX12", "name": "Box twelve", "packKind": "Box", "quantity": "12", "unit": "NOS"}); st != http.StatusUnprocessableEntity {
		t.Fatalf("12 NOS against 1 DOZ: %d %v", st, out)
	}
	// A change into an equal pack is refused; a change of its own name is not.
	other := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "BAG25", "name": "Bag 25 kg", "packKind": "Bag", "quantity": "25", "unit": "KGS"})
	if st, out := w.call("psEditor", http.MethodPut, w.a1, "/masters/packing-sizes/"+other, map[string]any{"quantity": "50000", "unit": "GMS", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "quantity") == "" {
		t.Fatalf("change into an equal pack: %d %v", st, out)
	}
	if st, out := w.call("psEditor", http.MethodPut, w.a1, "/masters/packing-sizes/"+id, map[string]any{"name": "Cement bag 50 kg", "version": 1}); st != http.StatusOK {
		t.Fatalf("rename: %d %v", st, out)
	}
	_, out := w.call("psViewer", http.MethodGet, w.a1, "/masters/packing-sizes?status=all", nil)
	for _, e := range entries(out) {
		if e["code"] == "BAG50" && (e["unitDimension"] != "mass" || e["baseQuantity"] != "50" || e["sameAs"] != nil) {
			t.Fatalf("BAG50: %v", e)
		}
		if e["code"] == "BAG50P" && (e["unitDimension"] != nil || e["baseQuantity"] != nil) {
			t.Fatalf("BAG50P: %v", e)
		}
		if e["code"] == "BOX1D" && e["baseQuantity"] != "12" {
			t.Fatalf("BOX1D: %v", e)
		}
	}
	// The unit list for the form says what each unit measures.
	_, out = w.call("psViewer", http.MethodGet, w.a1, "/masters/packing-sizes/units", nil)
	if u := unitOf(t, out, "GMS"); u["dimension"] != "mass" || u["baseFactor"] != "0.001" {
		t.Fatalf("form unit: %v", u)
	}
	// Group B keeps its own packs.
	w.um01Roles("psb", "master.packing_size")
	if st, out := w.call("psbOther", http.MethodPost, w.b1, "/masters/packing-sizes", map[string]any{"code": "BAG50G", "name": "Bag", "packKind": "Bag", "quantity": "50000", "unit": "GMS"}); st != http.StatusCreated {
		t.Fatalf("group B: %d %v", st, out)
	}
}

// Two people adding equal packs of one kind at the same moment: exactly one is saved.
func TestPackEquivalenceConcurrent(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	for round := 0; round < 5; round++ {
		kind := "Sack" + string(rune('A'+round))
		var wg sync.WaitGroup
		res := make([]int, 2)
		outs := make([]map[string]any, 2)
		for i, b := range []map[string]any{
			{"code": "S" + string(rune('A'+round)) + "1", "name": kind + " kg", "packKind": kind, "quantity": "1", "unit": "KGS"},
			{"code": "S" + string(rune('A'+round)) + "2", "name": kind + " g", "packKind": kind, "quantity": "1000", "unit": "GMS"},
		} {
			wg.Add(1)
			go func(i int, b map[string]any) {
				defer wg.Done()
				res[i], outs[i] = w.call("psEditor", http.MethodPost, w.a1, "/masters/packing-sizes", b)
			}(i, b)
		}
		wg.Wait()
		if !((res[0] == http.StatusCreated) != (res[1] == http.StatusCreated)) {
			t.Fatalf("round %d: %v %v", round, res, outs)
		}
		if n := w.count(`SELECT count(*) FROM packing_sizes WHERE group_id = $1 AND pack_kind = $2`, w.gA, kind); n != 1 {
			t.Fatalf("round %d saved %d", round, n)
		}
	}
}

// Equal packs saved before UM-02 are kept as they are, flagged on each other for review, and can
// still be renamed or made inactive.
func TestHistoricalEquivalentPacksKept(t *testing.T) {
	w := newWorld(t)
	w.um01Roles("ps", "master.packing_size")
	a := w.create("psEditor", "/masters/packing-sizes", map[string]any{"code": "OLDA", "name": "Old bag kg", "packKind": "Bag", "quantity": "50", "unit": "KGS"})
	// The second is written straight to the table, as before this change.
	w.sql(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code)
		VALUES ($1, $2, 'OLDB', 'Old bag g', 'bag', 50000, 'GMS')`, uuid.New(), w.gA)
	_, out := w.call("psViewer", http.MethodGet, w.a1, "/masters/packing-sizes", nil)
	same := map[string]string{}
	for _, e := range entries(out) {
		if s, ok := e["sameAs"].([]any); ok && len(s) == 1 {
			same[e["code"].(string)] = s[0].(string)
		}
	}
	if same["OLDA"] != "OLDB" || same["OLDB"] != "OLDA" {
		t.Fatalf("flags: %v", same)
	}
	if st, out := w.call("psEditor", http.MethodPut, w.a1, "/masters/packing-sizes/"+a, map[string]any{"name": "Old bag 50 kg", "isActive": false, "version": 1}); st != http.StatusOK {
		t.Fatalf("change of a flagged pack: %d %v", st, out)
	}
	if n := w.count(`SELECT count(*) FROM packing_sizes WHERE group_id = $1 AND code IN ('OLDA', 'OLDB')`, w.gA); n != 2 {
		t.Fatalf("kept: %d", n)
	}
}

// The group-wide use count answers only for a group of the session's company.
func TestUnitUsesStaysInGroup(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	err := db.InCompanyTx(ctx, w.pool, w.users["otherGroup"], []uuid.UUID{w.b1}, nil, func(tx pgx.Tx) error {
		var items, packs int
		return tx.QueryRow(ctx, `SELECT items, packs FROM um02_unit_uses($1, 'KGS')`, w.gA).Scan(&items, &packs)
	})
	if err == nil || !strings.Contains(err.Error(), "outside the session") {
		t.Fatalf("another group's count: %v", err)
	}
	// The session's own company list is the same after a count.
	err = db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1}, nil, func(tx pgx.Tx) error {
		var items, packs int
		if err := tx.QueryRow(ctx, `SELECT items, packs FROM um02_unit_uses($1, 'KGS')`, w.gA).Scan(&items, &packs); err != nil {
			return err
		}
		var ids string
		if err := tx.QueryRow(ctx, `SELECT current_setting('app.company_ids')`).Scan(&ids); err != nil {
			return err
		}
		if ids != "{"+w.a1.String()+"}" {
			t.Errorf("company list after count: %s", ids)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
