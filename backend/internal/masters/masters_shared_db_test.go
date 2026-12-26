// F17: one shared definition, used across companies, financial years and a new branch.
package masters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
)

// grant gives an existing role to a user at exactly one place: a company or a branch.
func (w *world) grant(name string, role uuid.UUID, company, branch *uuid.UUID) {
	w.t.Helper()
	id, ok := w.users[name]
	if !ok {
		id = uuid.New()
		w.sql(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, 'x')`, id, name+w.tag+"@example.invalid", "Synthetic "+name)
		w.users[name] = id
	}
	w.sql(`INSERT INTO role_assignments (id, user_id, role_id, company_id, branch_id) VALUES ($1, $2, $3, $4, $5)`,
		uuid.New(), id, role, company, branch)
}

// branch opens a branch of a company at a location of its own, mapped to the company's primary type.
func (w *world) branch(company, group uuid.UUID, code string) uuid.UUID {
	w.t.Helper()
	id, loc := uuid.New(), uuid.New()
	w.sql(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, $4, '{"state":"Jharkhand"}')`,
		loc, group, code, "Synthetic "+code)
	w.sql(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address)
		VALUES ($1, $2, $3, $4, $5, 'branch', '{"state":"Jharkhand"}')`, id, company, loc, code, "Synthetic "+code)
	w.sql(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id)
		SELECT $1, company_id, business_type_id FROM company_business_types WHERE company_id = $2 AND is_primary`, id, company)
	w.engine.BumpEpoch() // as the admin screens do when a branch is opened
	return id
}

// callAt is call with a working branch, as the client sends it.
func (w *world) callAt(user string, method string, company uuid.UUID, branch *uuid.UUID, path string, body any) (int, map[string]any, string) {
	w.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "/c/"+company.String()+path, bytes.NewReader(raw))
	if method == http.MethodPost && needsRequestIdentity(path) {
		r.Header.Set("Idempotency-Key", uuid.NewString())
	}
	if branch != nil {
		r.Header.Set("X-Branch-ID", branch.String())
	}
	r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: w.users[user]}))
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, r)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

// sharedUnit is everything stored about one definition, to show that using it changes none of it.
type sharedUnit struct {
	ID        uuid.UUID
	Group     uuid.UUID
	Code      string
	Name      string
	Active    bool
	Version   int
	UpdatedAt *time.Time
}

func (w *world) unitRows(code string) []sharedUnit {
	w.t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT id, group_id, code, name, is_active, version, updated_at
		FROM units_of_measure WHERE code = $1 AND group_id IN ($2, $3) ORDER BY group_id = $2 DESC`, code, w.gA, w.gB)
	if err != nil {
		w.t.Fatal(err)
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sharedUnit, error) {
		var u sharedUnit
		err := r.Scan(&u.ID, &u.Group, &u.Code, &u.Name, &u.Active, &u.Version, &u.UpdatedAt)
		return u, err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// unitIn is the unit as one company's master screen shows it.
func unitIn(t *testing.T, out map[string]any, code string) map[string]any {
	t.Helper()
	list, _ := out["units"].([]any)
	for _, u := range list {
		if m := u.(map[string]any); m["code"] == code {
			return m
		}
	}
	return nil
}

// One unit of measure, defined once in group A, serves two companies, two financial years and a
// branch opened after it was defined, with no copy made. Company, branch and year are not part of
// its identity. Using it needs only the item and document rights; changing it needs the master
// right held at the group. Each company keeps its own item settings and branch reorder levels.
// Group B never sees it, cannot change it, and keeps a definition of its own with the same code.
func TestUnitSharedAcrossCompaniesYearsAndBranch(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()

	// 1. Identity: the table has no company, branch or year in it, and its key is group and code.
	rows, err := w.pool.Query(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'units_of_measure' ORDER BY ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		for _, bad := range []string{"company", "branch", "location", "fiscal", "year"} {
			if strings.Contains(c, bad) {
				t.Fatalf("units_of_measure has column %q: %s is part of a shared definition", c, bad)
			}
		}
	}
	var keys []string
	rows, err = w.pool.Query(ctx, `
		SELECT string_agg(a.attname, ',' ORDER BY k.ord)
		  FROM pg_constraint c
		  CROSS JOIN LATERAL unnest(c.conkey) WITH ORDINALITY AS k(attnum, ord)
		  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum
		 WHERE c.conrelid = 'units_of_measure'::regclass AND c.contype IN ('u', 'p')
		 GROUP BY c.oid ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	if keys, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(keys, []string{"group_id,code", "id"}) {
		t.Fatalf("unique keys of units_of_measure = %v, want [group_id,code id]", keys)
	}
	var idx int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE tablename = 'units_of_measure' AND indexdef ILIKE '%UNIQUE%'
		AND indexdef !~* '\((id|group_id, code)\)$'`).Scan(&idx); err != nil {
		t.Fatal(err)
	}
	if idx != 0 {
		t.Fatalf("units_of_measure has %d other unique indexes", idx)
	}

	// The places and people. Branch X1 is in company A1, Y2 in A2, Z1 in B1.
	x1 := w.branch(w.a1, w.gA, "BRX1")
	y2 := w.branch(w.a2, w.gA, "BRY2")
	z1 := w.branch(w.b1, w.gB, "BRZ1")
	for _, c := range []uuid.UUID{w.a1, w.a2, w.b1} {
		w.sql(`UPDATE companies SET fiscal_year_start = 4 WHERE id = $1`, c)
	}
	stock := w.role(w.gA, "STOCK", "inventory.item:VIEW", "inventory.item:CREATE", "inventory.item:EDIT",
		"inventory.stock_adjustment:VIEW", "inventory.stock_adjustment:READ", "inventory.stock_adjustment:CREATE",
		"inventory.stock_adjustment:APPROVE")
	stockB := w.role(w.gB, "STOCKB", "inventory.item:VIEW", "inventory.item:CREATE", "inventory.item:EDIT")
	w.grant("stockA1", stock, &w.a1, nil)
	w.grant("stockA2", stock, &w.a2, nil)
	w.grant("stockB1", stockB, &w.b1, nil)

	// 2. Defined once, by an editor whose master right is held at the group.
	status, out := w.call("groupEditor", http.MethodPost, w.a1, "/masters/units", map[string]any{"code": "BRL", "name": "Barrels"})
	if status != http.StatusCreated {
		t.Fatalf("define BRL: %d %v", status, out)
	}
	defined := w.unitRows("BRL")
	if len(defined) != 1 || defined[0].Group != w.gA {
		t.Fatalf("after defining BRL: %+v", defined)
	}
	brl := defined[0]

	// 3. Usage in two companies: an item right is enough, and no definition is copied.
	item := func(user string, company uuid.UUID, name string) string {
		t.Helper()
		status, out := w.call(user, http.MethodPost, company, "/inventory/items",
			map[string]any{"name": name, "kind": "goods", "hsn": "2710", "unit": "BRL", "gstRate": "18", "salePrice": "100"})
		if status != http.StatusCreated {
			t.Fatalf("%s item with BRL: %d %v", user, status, out)
		}
		return out["id"].(string)
	}
	oilA1 := item("stockA1", w.a1, "Synthetic lube oil")
	oilA2 := item("stockA2", w.a2, "Synthetic lube oil")
	for _, u := range []string{"stockA1", "itemsOnly"} {
		if status, _ := w.call(u, http.MethodGet, w.a1, "/masters/units", nil); status != http.StatusForbidden {
			t.Fatalf("%s used BRL and also opened the master: %d", u, status)
		}
	}

	// 4. Two financial years, in both companies: the same definition on each document.
	approved := map[string]string{}
	adjust := func(user string, company, branch uuid.UUID, itemID, date string) {
		t.Helper()
		status, out, _ := w.callAt(user, http.MethodPost, company, &branch, "/inventory/adjustments", map[string]any{
			"branchId": branch, "date": date, "reason": "opening",
			"lines": []map[string]any{{"itemId": itemID, "quantity": "10", "rate": "50"}}})
		if status != http.StatusCreated {
			t.Fatalf("%s adjustment on %s: %d %v", user, date, status, out)
		}
		id := out["id"].(string)
		status, out, _ = w.callAt(user, http.MethodPost, company, &branch, "/inventory/adjustments/"+id+"/approve", nil)
		if status != http.StatusOK {
			t.Fatalf("%s approve on %s: %d %v", user, date, status, out)
		}
		approved[id] = out["number"].(string)
	}
	adjust("stockA1", w.a1, x1, oilA1, "2026-03-20") // financial year 2025-26
	adjust("stockA1", w.a1, x1, oilA1, "2026-04-10") // financial year 2026-27
	adjust("stockA2", w.a2, y2, oilA2, "2026-03-25")
	adjust("stockA2", w.a2, y2, oilA2, "2026-05-02")
	years := map[string]bool{}
	for id, number := range approved {
		var unit uuid.UUID
		var fy string
		if err := w.pool.QueryRow(ctx, `
			SELECT u.id, d.doc_no FROM stock_docs d
			  JOIN stock_doc_lines l ON l.doc_id = d.id JOIN items i ON i.id = l.item_id
			  JOIN companies c ON c.id = d.company_id
			  JOIN units_of_measure u ON u.group_id = c.group_id AND u.code = i.unit
			 WHERE d.id = $1 AND d.status = 'posted'`, id).Scan(&unit, &fy); err != nil {
			t.Fatalf("document %s: %v", number, err)
		}
		fy = stockDocYear(fy)
		if unit != brl.ID {
			t.Fatalf("document %s resolves to unit %s, want the one definition %s", number, unit, brl.ID)
		}
		years[fy] = true
	}
	if len(approved) != 4 || !years["2526"] || !years["2627"] || len(years) != 2 {
		t.Fatalf("documents and years: %v %v", approved, years)
	}

	// 5. A branch opened after BRL was defined, with a user granted at that branch only.
	nb := w.branch(w.a1, w.gA, "BRNB")
	w.grant("newBranch", stock, nil, &nb)
	status, out, _ = w.callAt("newBranch", http.MethodGet, w.a1, &nb, "/inventory/items", nil)
	if status != http.StatusOK || !slices.Contains(codes(t, out), "BRL") {
		t.Fatalf("new branch item form: %d %v", status, codes(t, out))
	}
	adjust("newBranch", w.a1, nb, oilA1, "2026-06-15")
	if status, _, _ := w.callAt("newBranch", http.MethodGet, w.a1, &nb, "/masters/units", nil); status != http.StatusForbidden {
		t.Fatalf("a branch user without the master right opened it: %d", status)
	}
	if got := w.unitRows("BRL"); len(got) != 1 || got[0] != brl {
		t.Fatalf("using BRL in two companies, two years and a new branch changed or copied it: %+v, want %+v", got, brl)
	}

	// 6. Editing is a separate right: item, branch and company-level grants cannot change it.
	rename := map[string]any{"name": "Barrels (200 L)", "isActive": true, "version": brl.Version}
	for _, u := range []struct {
		user    string
		company uuid.UUID
		branch  *uuid.UUID
	}{{"stockA1", w.a1, nil}, {"itemsOnly", w.a1, nil}, {"companyEditor", w.a1, nil}, {"newBranch", w.a1, &nb}, {"viewer", w.a2, nil}} {
		if status, _, _ := w.callAt(u.user, http.MethodPut, u.company, u.branch, "/masters/units/"+brl.ID.String(), rename); status != http.StatusForbidden {
			t.Fatalf("%s changed the group's BRL: %d", u.user, status)
		}
	}
	if got := w.unitRows("BRL"); len(got) != 1 || got[0] != brl {
		t.Fatalf("a refused change left a mark: %+v", got)
	}

	// 7. Group B: does not see it, cannot read, change or use it, and keeps its own BRL apart.
	status, out, body := w.callAt("otherGroup", http.MethodGet, w.b1, nil, "/masters/units?status=all", nil)
	if status != http.StatusOK || slices.Contains(codes(t, out), "BRL") || strings.Contains(body, brl.ID.String()) {
		t.Fatalf("group B sees group A's BRL: %d %v", status, codes(t, out))
	}
	for _, p := range []string{"", "/history"} {
		method := http.MethodGet
		var send any
		if p == "" {
			method, send = http.MethodPut, rename
		}
		if status, _, _ := w.callAt("otherGroup", method, w.b1, nil, "/masters/units/"+brl.ID.String()+p, send); status != http.StatusNotFound {
			t.Fatalf("group B %s on group A's BRL%s: %d", method, p, status)
		}
	}
	status, out = w.call("stockB1", http.MethodPost, w.b1, "/inventory/items",
		map[string]any{"name": "Synthetic diesel", "kind": "goods", "hsn": "2710", "unit": "BRL", "gstRate": "18"})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("group B used group A's BRL: %d %v", status, out)
	}
	// Through group A's company, or with group A's branch as the working branch, group B gets nothing.
	for _, br := range []*uuid.UUID{nil, &x1} {
		if status, _, _ := w.callAt("otherGroup", http.MethodGet, w.a1, br, "/masters/units", nil); status != http.StatusForbidden && status != http.StatusNotFound {
			t.Fatalf("group B reached group A's master through A1: %d", status)
		}
	}
	if status, _, _ := w.callAt("otherGroup", http.MethodGet, w.b1, &x1, "/masters/units", nil); status == http.StatusOK {
		t.Fatalf("group B worked with group A's branch as its own: %d", status)
	}
	if status, out, _ := w.callAt("otherGroup", http.MethodGet, w.b1, &z1, "/masters/units", nil); status != http.StatusOK || slices.Contains(codes(t, out), "BRL") {
		t.Fatalf("group B at its own branch: %d %v", status, codes(t, out))
	}
	if status, out := w.call("otherGroup", http.MethodPost, w.b1, "/masters/units", map[string]any{"code": "BRL", "name": "Barrels of group B"}); status != http.StatusCreated {
		t.Fatalf("group B's own BRL: %d %v", status, out)
	}
	item("stockB1", w.b1, "Synthetic diesel")
	both := w.unitRows("BRL")
	if len(both) != 2 || both[0] != brl || both[1].Group != w.gB || both[1].ID == brl.ID || both[1].Name != "Barrels of group B" {
		t.Fatalf("after group B's own BRL: %+v", both)
	}

	// 8. What each company sees of the shared definition is its own use, not the other's.
	countOf := func(user string, company uuid.UUID) (float64, string) {
		t.Helper()
		_, out, body := w.callAt(user, http.MethodGet, company, nil, "/masters/units", nil)
		u := unitIn(t, out, "BRL")
		if u == nil {
			t.Fatalf("%s does not see BRL in its master", user)
		}
		return u["items"].(float64), body
	}
	item("stockA1", w.a1, "Synthetic hydraulic oil") // A1 now uses BRL on two items, A2 on one
	if n, _ := countOf("groupEditor", w.a1); n != 2 {
		t.Fatalf("A1 sees %v items on BRL, want its own 2", n)
	}
	if n, body := countOf("groupEditor", w.a2); n != 1 || strings.Contains(body, "Synthetic hydraulic oil") || strings.Contains(body, w.a1.String()) {
		t.Fatalf("A2 sees %v items on BRL (want its own 1), or A1's facts", n)
	}
	if n, body := countOf("otherGroup", w.b1); n != 1 || strings.Contains(body, w.gA.String()) {
		t.Fatalf("B1 sees %v items on its BRL, want 1, or group A's facts", n)
	}

	// 9. Local settings stay local: A1 changes its price and the new branch's reorder level; A2's
	// item and the definition are untouched, and an override at another company's branch is refused.
	var a2Before string
	if err := w.pool.QueryRow(ctx, `SELECT row_to_json(i)::text FROM items i WHERE id = $1`, oilA2).Scan(&a2Before); err != nil {
		t.Fatal(err)
	}
	local := map[string]any{"name": "Synthetic lube oil", "kind": "goods", "hsn": "2710", "unit": "BRL", "gstRate": "18",
		"salePrice": "135", "reorderLevel": "5", "branchLevels": map[string]string{nb.String(): "12"}}
	if status, out := w.call("stockA1", http.MethodPut, w.a1, "/inventory/items/"+oilA1, local); status != http.StatusNoContent {
		t.Fatalf("A1 local settings: %d %v", status, out)
	}
	var price, level string
	if err := w.pool.QueryRow(ctx, `SELECT i.sale_price::text, l.reorder_level::text FROM items i
		JOIN item_branch_levels l ON l.item_id = i.id AND l.branch_id = $2 WHERE i.id = $1`, oilA1, nb).Scan(&price, &level); err != nil {
		t.Fatal(err)
	}
	if price != "135.00" || level != "12.000" {
		t.Fatalf("A1 local settings saved as price %s, level %s", price, level)
	}
	local["branchLevels"] = map[string]string{y2.String(): "7"}
	if status, _ := w.call("stockA1", http.MethodPut, w.a1, "/inventory/items/"+oilA1, local); status != http.StatusUnprocessableEntity {
		t.Fatalf("A1 set a level at A2's branch: %d", status)
	}
	var a2After string
	if err := w.pool.QueryRow(ctx, `SELECT row_to_json(i)::text FROM items i WHERE id = $1`, oilA2).Scan(&a2After); err != nil {
		t.Fatal(err)
	}
	var a2Levels int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM item_branch_levels WHERE company_id = $1`, w.a2).Scan(&a2Levels); err != nil {
		t.Fatal(err)
	}
	if a2After != a2Before || a2Levels != 0 {
		t.Fatalf("A1's local settings reached A2: %s -> %s, %d levels", a2Before, a2After, a2Levels)
	}
	if got := w.unitRows("BRL"); got[0] != brl {
		t.Fatalf("local settings changed the shared definition: %+v", got[0])
	}

	// 10. The authorised change happens once and reaches every user of the definition.
	status, out = w.call("groupEditor", http.MethodPut, w.a2, "/masters/units/"+brl.ID.String(), rename)
	if status != http.StatusOK {
		t.Fatalf("group editor rename: %d %v", status, out)
	}
	after := w.unitRows("BRL")
	if after[0].ID != brl.ID || after[0].Name != "Barrels (200 L)" || after[0].Version != brl.Version+1 || after[1] != both[1] {
		t.Fatalf("after the rename: %+v", after)
	}
	for _, at := range []struct {
		user    string
		company uuid.UUID
		branch  *uuid.UUID
	}{{"groupEditor", w.a1, nil}, {"groupEditor", w.a2, nil}, {"newBranch", w.a1, &nb}} {
		_, out, _ := w.callAt(at.user, http.MethodGet, at.company, at.branch, "/inventory/items", nil)
		found := false
		for _, u := range out["units"].([]any) {
			if m := u.(map[string]any); m["code"] == "BRL" {
				found = m["name"] == "Barrels (200 L)"
			}
		}
		if !found {
			t.Fatalf("%s at %s does not see the renamed BRL: %v", at.user, at.company, out["units"])
		}
	}
	_, out = w.call("otherGroup", http.MethodGet, w.b1, "/masters/units", nil)
	if u := unitIn(t, out, "BRL"); u == nil || u["name"] != "Barrels of group B" {
		t.Fatalf("group A's rename reached group B: %v", u)
	}
}

// stockDocYear reads the financial year from a stock document number in either series:
// BRX1/SA/2526/0001 or BRX1SA2526000001.
func stockDocYear(number string) string {
	if parts := strings.Split(number, "/"); len(parts) == 4 {
		return parts[2]
	}
	if len(number) == 16 {
		return number[6:10]
	}
	return ""
}
