package masters_test

// MASTER-02 correction round 1, on PostgreSQL through the real handlers: no lost change between
// two companies or two windows, Hindi and long-name search, no-op saves that leave the record as
// it was, and units that items already use. Synthetic groups, companies, users and items only.

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
	"spjerp/internal/masters"
)

type unitRow struct {
	name      string
	active    bool
	version   int
	updatedAt string // exact database text, so two reads compare equal only if nothing was written
	updatedBy string
	events    int
}

// row reads a unit and how many audit entries it has, straight from the database.
func row(t *testing.T, w *world, id uuid.UUID) unitRow {
	t.Helper()
	var u unitRow
	if err := w.pool.QueryRow(context.Background(), `
		SELECT name, is_active, version, COALESCE(updated_at::text, ''), COALESCE(updated_by::text, ''),
		       (SELECT count(*) FROM audit_log WHERE entity = 'uom' AND entity_id = $2)
		  FROM units_of_measure WHERE id = $1`, id, id.String()).Scan(&u.name, &u.active, &u.version, &u.updatedAt, &u.updatedBy, &u.events); err != nil {
		t.Fatal(err)
	}
	return u
}

func errorOf(out map[string]any) map[string]any {
	e, _ := out["error"].(map[string]any)
	return e
}

// The reviewer's case: in company A1 BAG is renamed; in company A2 a confirmation opened before
// that makes BAG inactive. The stale request is refused and changes nothing; after a refresh the
// same change goes through and keeps the new name.
func TestUnitStaleStatusAfterRename(t *testing.T) {
	w := newWorld(t)
	w.user("secondEditor", w.role(w.gA, "UOMEDIT2", "master.uom:VIEW", "master.uom:EDIT"), "group")
	bag := unitID(t, w, w.gA, "BAG")
	opened := ver(t, w, bag) // both screens were opened at this version

	status, out := w.call("groupEditor", http.MethodPut, w.a1, "/masters/units/"+bag.String(), map[string]any{"name": "Large bags", "version": opened})
	if status != http.StatusOK || out["name"] != "Large bags" || out["version"].(float64) != float64(opened+1) {
		t.Fatalf("rename: %d %v", status, out)
	}
	before := row(t, w, bag)

	status, out = w.call("secondEditor", http.MethodPut, w.a2, "/masters/units/"+bag.String(), map[string]any{"isActive": false, "version": opened})
	now, _ := errorOf(out)["details"].(map[string]any)
	if status != http.StatusConflict || errorOf(out)["code"] != "changed_meanwhile" || now["name"] != "Large bags" || now["active"] != true {
		t.Fatalf("stale deactivation: %d %v", status, out)
	}
	if after := row(t, w, bag); after != before {
		t.Fatalf("a refused change changed the unit or its history: %+v -> %+v", before, after)
	}

	// Refresh (the 409 carries the current version) and confirm again.
	status, out = w.call("secondEditor", http.MethodPut, w.a2, "/masters/units/"+bag.String(), map[string]any{"isActive": false, "version": now["version"]})
	if status != http.StatusOK || out["name"] != "Large bags" || out["active"] != false {
		t.Fatalf("retry: %d %v", status, out)
	}
	if got := row(t, w, bag); got.name != "Large bags" || got.active || got.events != 2 {
		t.Fatalf("after retry: %+v", got)
	}
}

// The other order, two renames, a stale reactivation, and a status change that sends no name.
func TestUnitStaleOtherOrders(t *testing.T) {
	w := newWorld(t)
	put := func(company uuid.UUID, id uuid.UUID, body map[string]any) (int, map[string]any) {
		return w.call("groupEditor", http.MethodPut, company, "/masters/units/"+id.String(), body)
	}

	// Status first, then a rename typed in a window opened before it.
	box := unitID(t, w, w.gA, "BOX")
	v := ver(t, w, box)
	if status, out := put(w.a1, box, map[string]any{"isActive": false, "version": v}); status != http.StatusOK || out["name"] != "Boxes" {
		t.Fatalf("deactivate: %d %v", status, out)
	}
	before := row(t, w, box)
	status, out := put(w.a2, box, map[string]any{"name": "Cartons of 12", "version": v})
	if status != http.StatusConflict {
		t.Fatalf("stale rename after deactivation: %d %v", status, out)
	}
	if after := row(t, w, box); after != before {
		t.Fatalf("refused rename changed the unit: %+v -> %+v", before, after)
	}
	now := errorOf(out)["details"].(map[string]any)
	if status, out := put(w.a2, box, map[string]any{"name": "Cartons of 12", "version": now["version"]}); status != http.StatusOK || out["active"] != false || out["name"] != "Cartons of 12" {
		t.Fatalf("rename retry kept the status: %d %v", status, out)
	}

	// Two renames from the same version: the second is refused, the first stays.
	ctn := unitID(t, w, w.gA, "CTN")
	v = ver(t, w, ctn)
	if status, _ := put(w.a1, ctn, map[string]any{"name": "Cartons A", "version": v}); status != http.StatusOK {
		t.Fatal("first rename refused")
	}
	if status, _ := put(w.a2, ctn, map[string]any{"name": "Cartons B", "version": v}); status != http.StatusConflict {
		t.Fatalf("second stale rename: %d", status)
	}
	if got := row(t, w, ctn); got.name != "Cartons A" || got.events != 1 {
		t.Fatalf("after two renames: %+v", got)
	}

	// Stale reactivation: someone made it active again already, so asking for active changes
	// nothing and is not an error; asking for inactive from the old version is refused.
	if status, _ := put(w.a1, box, map[string]any{"isActive": true, "version": ver(t, w, box)}); status != http.StatusOK {
		t.Fatal("reactivate refused")
	}
	stale := ver(t, w, box) - 1
	before = row(t, w, box)
	if status, out := put(w.a2, box, map[string]any{"isActive": true, "version": stale}); status != http.StatusOK || row(t, w, box) != before {
		t.Fatalf("stale reactivation of an active unit: %d %v", status, out)
	}
	if status, _ := put(w.a2, box, map[string]any{"isActive": false, "version": stale}); status != http.StatusConflict || row(t, w, box) != before {
		t.Fatalf("stale deactivation: %d", status)
	}

	// A change must name its version, and a status change leaves the name as it is now.
	if status, out := put(w.a1, box, map[string]any{"isActive": false}); status != http.StatusBadRequest {
		t.Fatalf("change without a version: %d %v", status, out)
	}
	if status, out := put(w.a1, box, map[string]any{"isActive": false, "version": ver(t, w, box)}); status != http.StatusOK || out["name"] != "Cartons of 12" {
		t.Fatalf("status change touched the name: %d %v", status, out)
	}
}

// Two changes from the same version at the same moment: the row lock makes the check and the
// write one step, so exactly one wins and the other is told.
func TestUnitSimultaneousChanges(t *testing.T) {
	w := newWorld(t)
	w.user("secondEditor", w.role(w.gA, "UOMEDIT2", "master.uom:VIEW", "master.uom:EDIT"), "group")
	for round := range 5 {
		id := unitID(t, w, w.gA, "ROL")
		v := ver(t, w, id)
		var wg sync.WaitGroup
		codes := make([]int, 2)
		for i, who := range []string{"groupEditor", "secondEditor"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				company := []uuid.UUID{w.a1, w.a2}[i]
				codes[i], _ = w.call(who, http.MethodPut, company, "/masters/units/"+id.String(),
					map[string]any{"name": fmt.Sprintf("Rolls %d-%d", round, i), "version": v})
			}()
		}
		wg.Wait()
		slices.Sort(codes)
		if !slices.Equal(codes, []int{http.StatusOK, http.StatusConflict}) {
			t.Fatalf("round %d: %v", round, codes)
		}
		if got := row(t, w, id); got.version != v+1 {
			t.Fatalf("round %d: version %d, want %d", round, got.version, v+1)
		}
	}
}

// A save that changes nothing (same name, same name with other spaces, same status) writes
// nothing; a real change writes exactly one entry naming every field that changed.
func TestUnitNoOpSaves(t *testing.T) {
	w := newWorld(t)
	w.user("secondEditor", w.role(w.gA, "UOMEDIT2", "master.uom:VIEW", "master.uom:EDIT"), "group")
	tin := unitID(t, w, w.gA, "BTL")
	if status, _ := w.call("groupEditor", http.MethodPut, w.a1, "/masters/units/"+tin.String(), map[string]any{"name": "Glass bottles", "version": ver(t, w, tin)}); status != http.StatusOK {
		t.Fatal("rename refused")
	}
	before := row(t, w, tin)
	for _, body := range []map[string]any{
		{"name": "Glass bottles", "version": before.version},
		{"name": "  Glass   bottles ", "version": before.version},
		{"isActive": true, "version": before.version},
		{"name": "Glass bottles", "isActive": true, "version": before.version},
	} {
		status, out := w.call("secondEditor", http.MethodPut, w.a2, "/masters/units/"+tin.String(), body)
		if status != http.StatusOK || out["version"].(float64) != float64(before.version) {
			t.Fatalf("no-op %v: %d %v", body, status, out)
		}
		if after := row(t, w, tin); after != before {
			t.Fatalf("no-op %v changed the record: %+v -> %+v", body, before, after)
		}
	}
	// One request changing name and status: one entry, both fields, the new version.
	status, _ := w.call("secondEditor", http.MethodPut, w.a2, "/masters/units/"+tin.String(), map[string]any{"name": "Old bottles", "isActive": false, "version": before.version})
	if status != http.StatusOK {
		t.Fatal("combined change refused")
	}
	after := row(t, w, tin)
	if after.events != before.events+1 || after.updatedBy != w.users["secondEditor"].String() || after.version != before.version+1 {
		t.Fatalf("combined change: %+v", after)
	}
	_, out := w.call("viewer", http.MethodGet, w.a1, "/masters/units/"+tin.String()+"/history", nil)
	last := out["history"].([]any)[0].(map[string]any)
	d := last["details"].(map[string]any)
	name, _ := d["name"].(map[string]any)
	active, _ := d["active"].(map[string]any)
	if last["action"] != "master.uom_deactivated" || name["from"] != "Glass bottles" || name["to"] != "Old bottles" || active["to"] != false || d["version"].(float64) != float64(after.version) {
		t.Fatalf("combined entry: %v", last)
	}
}

// Search counts characters, not bytes: Hindi and long names are found whole, too long a search is
// refused plainly, and the characters LIKE treats specially match themselves.
func TestUnitSearchText(t *testing.T) {
	w := newWorld(t)
	prefix := "Synthetic unit with a forty char prefix" + "," // 40 characters
	if n := len([]rune(prefix)); n != 40 {
		t.Fatalf("prefix is %d characters", n)
	}
	names := map[string]string{
		"HIN":   strings.Repeat("ब", 14), // 14 Devanagari characters, 42 bytes
		"BORI":  "बोरी (पचास किलो)",      // a real Hindi name
		"MIX":   "Bags बोरी 50 kg",       // mixed text
		"LONGA": prefix + " alpha bags",
		"LONGB": prefix + " omega sacks",
		"PCT":   "Per cent_unit",
	}
	for code, name := range names {
		if status, out := w.call("groupEditor", http.MethodPost, w.a1, "/masters/units", map[string]any{"code": code, "name": name}); status != http.StatusCreated {
			t.Fatalf("add %s: %d %v", code, status, out)
		}
	}
	search := func(term string) (int, []string) {
		status, out := w.call("viewer", http.MethodGet, w.a1, "/masters/units?status=all&q="+urlQuery(term), nil)
		return status, codes(t, out)
	}
	for term, want := range map[string][]string{
		names["HIN"]:              {"HIN"},
		"बोरी":                    {"BORI", "MIX"},
		"पचास":                    {"BORI"},
		"बोरी 50":                 {"MIX"},
		names["LONGA"]:            {"LONGA"},
		names["LONGB"]:            {"LONGB"},
		prefix:                    {"LONGA", "LONGB"},
		"  " + names["MIX"] + " ": {"MIX"},
		"_unit":                   {"PCT"},
		"%":                       nil,
		"r_c":                     nil, // as a pattern it would match "Per cent"
	} {
		status, got := search(term)
		slices.Sort(got)
		if status != http.StatusOK || !slices.Equal(got, want) {
			t.Errorf("search %q: %d %v, want %v", term, status, got, want)
		}
	}
	if status, got := search(""); status != http.StatusOK || len(got) != 24+len(names) {
		t.Errorf("empty search: %d %d units", status, len(got))
	}
	if status, _ := search(strings.Repeat("ब", 60)); status != http.StatusOK {
		t.Errorf("60-character search refused: %d", status)
	}
	if status, _ := search(strings.Repeat("ब", 61)); status != http.StatusBadRequest {
		t.Errorf("61-character search: %d", status)
	}
	status, out := w.call("viewer", http.MethodGet, w.a1, "/masters/units?q=%FF%FE", nil)
	if status != http.StatusBadRequest || errorOf(out)["code"] != "bad_search" {
		t.Errorf("invalid text: %d %v", status, out)
	}
}

func urlQuery(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Items saved before the units list existed keep their code (here PKT, which is not one of the
// standard 24): it joins their own group's list only, counts are per company, the unit can be
// made inactive and active again, and no standard role holds the units right.
func TestUnitsAlreadyInUse(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1}, nil, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate)
			VALUES ($1, $2, 'OLD1', 'Synthetic soap, pack of 4', '3401', 'PKT', 18)`, uuid.New(), w.a1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	add := func() int64 {
		var n int64
		err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1, w.a2}, nil, func(tx pgx.Tx) error {
			var err error
			n, err = masters.AddUnitsInUse(ctx, tx, w.gA)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := add(); n != 1 {
		t.Fatalf("added %d units, want 1 (PKT)", n)
	}
	if n := add(); n != 0 {
		t.Fatalf("second run added %d", n)
	}
	items := func(company uuid.UUID) float64 {
		_, out := w.call("groupEditor", http.MethodGet, company, "/masters/units?q=PKT", nil)
		list := out["units"].([]any)
		if len(list) != 1 {
			t.Fatalf("PKT in %v", out)
		}
		return list[0].(map[string]any)["items"].(float64)
	}
	if items(w.a1) != 1 || items(w.a2) != 0 {
		t.Fatalf("PKT item counts: A1 %v, A2 %v", items(w.a1), items(w.a2))
	}
	if _, out := w.call("otherGroup", http.MethodGet, w.b1, "/masters/units?q=PKT", nil); len(codes(t, out)) != 0 {
		t.Fatalf("group B got PKT: %v", codes(t, out))
	}
	pkt := unitID(t, w, w.gA, "PKT")
	for _, active := range []bool{false, true} {
		if status, out := w.call("groupEditor", http.MethodPut, w.a1, "/masters/units/"+pkt.String(), map[string]any{"isActive": active, "version": ver(t, w, pkt)}); status != http.StatusOK || out["active"] != active {
			t.Fatalf("PKT active=%v: %d %v", active, status, out)
		}
	}
	item := map[string]any{"name": "Synthetic biscuits", "kind": "goods", "hsn": "1905", "unit": "PKT", "gstRate": "18"}
	if status, out := w.call("itemsOnly", http.MethodPost, w.a1, "/inventory/items", item); status != http.StatusCreated {
		t.Fatalf("PKT after reactivation: %d %v", status, out)
	}
	var n int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM role_permissions rp JOIN resources r ON r.id = rp.resource_id
		 JOIN roles ro ON ro.id = rp.role_id WHERE r.code = 'master.uom' AND ro.is_system`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d standard role permissions on master.uom", n)
	}
}
