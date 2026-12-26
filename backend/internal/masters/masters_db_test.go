package masters_test

// MASTER-02 database tests. They drive the real handlers (Master Dashboard, units and the item
// form's unit check) through the real company scope, against PostgreSQL with every migration
// applied. They need TEST_DATABASE_URL (a throwaway database) and are skipped without it. Each run
// commits its own synthetic groups, companies and users with fresh codes; no other data is read
// or changed.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"spjerp/internal/testdb"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/inventory"
	"spjerp/internal/masters"
)

var migrateOnce sync.Once

var errDone = errors.New("done")

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := testdb.URL(t, "TEST_DATABASE_URL")
	var merr error
	migrateOnce.Do(func() { merr = db.Migrate(url) })
	if merr != nil {
		t.Fatal(merr)
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// The list the item form offered before MASTER-02 (backend/internal/inventory/items.go), in order.
var oldList = []string{"NOS", "PCS", "SET", "PRS", "DOZ", "KGS", "GMS", "TON", "QTL", "LTR", "MLT", "MTR", "CMS",
	"SQM", "SQF", "BOX", "CTN", "BAG", "PAC", "ROL", "BTL", "UNT", "JOB", "OTH"}

type world struct {
	t      *testing.T
	pool   *pgxpool.Pool
	router http.Handler
	tag    string
	gA, gB uuid.UUID
	a1, a2 uuid.UUID // companies of group A
	b1     uuid.UUID // company of group B
	users  map[string]uuid.UUID
	engine *authz.Engine
}

func (w *world) sql(q string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), q, args...); err != nil {
		w.t.Fatal(err)
	}
}

// role makes a group role with the given screen actions ("master.uom:VIEW").
func (w *world) role(group uuid.UUID, code string, perms ...string) uuid.UUID {
	w.t.Helper()
	id := uuid.New()
	w.sql(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, id, group, code+w.tag)
	for _, p := range perms {
		res, act, _ := strings.Cut(p, ":")
		w.sql(`INSERT INTO role_permissions (role_id, resource_id, action_id)
			SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = $2 AND a.code = $3`, id, res, act)
	}
	return id
}

// user makes a user holding role at one place: "group", "company" (a1) or "groupB".
func (w *world) user(name string, role uuid.UUID, where string) {
	w.t.Helper()
	id := uuid.New()
	w.sql(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, 'x')`, id, name+w.tag+"@example.invalid", "Synthetic "+name)
	switch where {
	case "group":
		w.sql(`INSERT INTO role_assignments (id, user_id, role_id, group_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, role, w.gA)
	case "groupB":
		w.sql(`INSERT INTO role_assignments (id, user_id, role_id, group_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, role, w.gB)
	case "company":
		w.sql(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, role, w.a1)
	}
	w.users[name] = id
}

func newWorld(t *testing.T) *world {
	t.Helper()
	pool := testPool(t)
	w := &world{t: t, pool: pool, gA: uuid.New(), gB: uuid.New(), a1: uuid.New(), a2: uuid.New(), b1: uuid.New(),
		users: map[string]uuid.UUID{}}
	w.tag = w.gA.String()[:6]
	w.sql(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic group A')`, w.gA, freeGroupCode(t, pool))
	w.sql(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic group B')`, w.gB, freeGroupCode(t, pool))
	for _, c := range []struct {
		id, g uuid.UUID
		code  string
	}{{w.a1, w.gA, "COA1"}, {w.a2, w.gA, "COA2"}, {w.b1, w.gB, "COB1"}} {
		insertCompany(t, pool, c.id, c.g, c.code, "Synthetic "+c.code, uuid.Nil)
		w.sql(`INSERT INTO company_modules (company_id, module_id, enabled)
			SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory')`, c.id)
	}
	edit := w.role(w.gA, "UOMEDIT", "master.uom:VIEW", "master.uom:CREATE", "master.uom:EDIT", "inventory.item:VIEW")
	view := w.role(w.gA, "UOMVIEW", "master.uom:VIEW")
	items := w.role(w.gA, "ITEMS", "inventory.item:VIEW", "inventory.item:CREATE", "inventory.item:EDIT", "inventory.item:IMPORT")
	editB := w.role(w.gB, "UOMEDITB", "master.uom:VIEW", "master.uom:CREATE", "master.uom:EDIT")
	w.user("groupEditor", edit, "group")
	w.user("companyEditor", edit, "company") // the same role, granted at one company only
	w.user("viewer", view, "group")
	w.user("itemsOnly", items, "company")
	w.user("otherGroup", editB, "groupB")

	engine := authz.NewEngine(pool)
	w.engine = engine
	r := chi.NewRouter()
	r.Route("/c/{companyID}", func(r chi.Router) {
		r.Use(engine.CompanyScope)
		masters.NewHandler(pool).Routes(r)
		inventory.NewHandler(pool).Routes(r)
	})
	r.Route("/g/{groupID}", func(r chi.Router) {
		r.Use(engine.GroupScope)
		masters.NewHandler(pool).GroupRoutes(r)
	})
	w.router = r
	return w
}

func needsRequestIdentity(path string) bool {
	p := strings.Split(path, "?")[0]
	for _, suffix := range []string{"/inventory/adjustments", "/inventory/transfers", "/manufacturing/boms", "/inventory/items", "/masters/parties"} {
		if strings.HasSuffix(p, suffix) {
			return true
		}
	}
	return false
}

// call sends one request as a user and decodes the JSON answer.
func (w *world) call(user string, method string, company uuid.UUID, path string, body any) (int, map[string]any) {
	w.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "/c/"+company.String()+path, bytes.NewReader(raw))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPost && needsRequestIdentity(path) {
		r.Header.Set("Idempotency-Key", uuid.NewString())
	}
	r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: w.users[user]}))
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, r)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (w *world) callKey(user string, method string, company uuid.UUID, path, key string, body any) (int, map[string]any) {
	w.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "/c/"+company.String()+path, bytes.NewReader(raw))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("Idempotency-Key", key)
	r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: w.users[user]}))
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, r)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (w *world) callGroup(user, method string, group uuid.UUID, path string, body any) (int, map[string]any) {
	w.t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "/g/"+group.String()+path, bytes.NewReader(raw))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPost && needsRequestIdentity(path) {
		r.Header.Set("Idempotency-Key", uuid.NewString())
	}
	r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: w.users[user]}))
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, r)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func codes(t *testing.T, out map[string]any) []string {
	t.Helper()
	list, _ := out["units"].([]any)
	var c []string
	for _, u := range list {
		c = append(c, u.(map[string]any)["code"].(string))
	}
	return c
}

func unitID(t *testing.T, w *world, group uuid.UUID, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.pool.QueryRow(context.Background(), `SELECT id FROM units_of_measure WHERE group_id = $1 AND code = $2`, group, code).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// ver is the unit's current version, which a change must name.
func ver(t *testing.T, w *world, id uuid.UUID) int {
	t.Helper()
	var v int
	if err := w.pool.QueryRow(context.Background(), `SELECT version FROM units_of_measure WHERE id = $1`, id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func can(out map[string]any) map[string]any {
	c, _ := out["can"].(map[string]any)
	return c
}

// A new group starts with exactly the list the item form offered before, same codes and order, and
// the item form now offers the group's list.
func TestUnitsSeededOneToOne(t *testing.T) {
	w := newWorld(t)
	for _, g := range []uuid.UUID{w.gA, w.gB} {
		rows, err := w.pool.Query(context.Background(), `SELECT code FROM units_of_measure WHERE group_id = $1 ORDER BY sort_order`, g)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, oldList) {
			t.Fatalf("seeded units = %v, want %v", got, oldList)
		}
	}
	status, out := w.call("itemsOnly", http.MethodGet, w.a1, "/inventory/items", nil)
	if status != http.StatusOK || !slices.Equal(codes(t, out), oldList) {
		t.Fatalf("item list units: %d %v", status, codes(t, out))
	}
}

// Master rights are their own screens: an item right opens no master, viewing gives no change,
// and a change needs the right held at the group, not only at one company.
func TestUnitRights(t *testing.T) {
	w := newWorld(t)
	if status, _ := w.call("itemsOnly", http.MethodGet, w.a1, "/masters/units", nil); status != http.StatusForbidden {
		t.Fatalf("item right alone opened units: %d", status)
	}
	if status, _ := w.call("itemsOnly", http.MethodGet, w.a1, "/masters", nil); status != http.StatusForbidden {
		t.Fatalf("item right alone opened the Master Dashboard: %d", status)
	}
	status, out := w.call("viewer", http.MethodGet, w.a1, "/masters/units", nil)
	if status != http.StatusOK || can(out)["create"] != false || can(out)["edit"] != false || len(codes(t, out)) != 24 {
		t.Fatalf("viewer: %d %v", status, out)
	}
	if status, _ := w.call("viewer", http.MethodPost, w.a1, "/masters/units", map[string]any{"code": "MT", "name": "Metric tonnes"}); status != http.StatusForbidden {
		t.Fatalf("viewer added a unit: %d", status)
	}
	status, out = w.call("companyEditor", http.MethodGet, w.a1, "/masters/units", nil)
	if status != http.StatusOK || can(out)["create"] != false || can(out)["edit"] != false {
		t.Fatalf("company-only editor: %d %v", status, can(out))
	}
	if status, _ := w.call("companyEditor", http.MethodPost, w.a1, "/masters/units", map[string]any{"code": "MT", "name": "Metric tonnes"}); status != http.StatusForbidden {
		t.Fatalf("a company grant changed a group master: %d", status)
	}
	bag := unitID(t, w, w.gA, "BAG")
	if status, _ := w.call("companyEditor", http.MethodPut, w.a1, "/masters/units/"+bag.String(), map[string]any{"name": "Sacks", "version": ver(t, w, bag)}); status != http.StatusForbidden {
		t.Fatalf("a company grant renamed a group unit: %d", status)
	}
	status, out = w.call("groupEditor", http.MethodGet, w.a1, "/masters", nil)
	masters, _ := out["masters"].([]any)
	if status != http.StatusOK || len(masters) != 1 || masters[0].(map[string]any)["active"].(float64) != 24 {
		t.Fatalf("dashboard: %d %v", status, out)
	}
}

// A unit added in one company is there for the group's other company, never for another group;
// another group cannot change it; deactivating hides it from new choices and is audited.
func TestUnitSharedInGroupOnly(t *testing.T) {
	w := newWorld(t)
	status, out := w.call("groupEditor", http.MethodPost, w.a1, "/masters/units", map[string]any{"code": " mt ", "name": "Metric  tonnes"})
	if status != http.StatusCreated {
		t.Fatalf("add: %d %v", status, out)
	}
	if status, out := w.call("groupEditor", http.MethodPost, w.a2, "/masters/units", map[string]any{"code": "MT", "name": "Again"}); status != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate in the group: %d %v", status, out)
	}
	_, out = w.call("groupEditor", http.MethodGet, w.a2, "/masters/units", nil)
	if !slices.Contains(codes(t, out), "MT") {
		t.Fatal("the other company of the group does not see MT")
	}
	_, out = w.call("otherGroup", http.MethodGet, w.b1, "/masters/units", nil)
	if slices.Contains(codes(t, out), "MT") || len(codes(t, out)) != 24 {
		t.Fatalf("group B sees group A's unit: %v", codes(t, out))
	}
	mt := unitID(t, w, w.gA, "MT")
	if status, _ := w.call("otherGroup", http.MethodPut, w.b1, "/masters/units/"+mt.String(), map[string]any{"name": "Taken", "isActive": false, "version": 1}); status != http.StatusNotFound {
		t.Fatalf("group B changed group A's unit: %d", status)
	}
	if status, _ := w.call("otherGroup", http.MethodGet, w.b1, "/masters/units/"+mt.String()+"/history", nil); status != http.StatusNotFound {
		t.Fatalf("group B read group A's history: %d", status)
	}
	if status, out := w.call("groupEditor", http.MethodPut, w.a1, "/masters/units/"+mt.String(), map[string]any{"code": "MTS", "name": "Metric tonnes", "version": ver(t, w, mt)}); status != http.StatusUnprocessableEntity {
		t.Fatalf("code change: %d %v", status, out)
	}
	if status, out := w.call("groupEditor", http.MethodPut, w.a2, "/masters/units/"+mt.String(), map[string]any{"name": "Metric tonnes", "isActive": false, "version": ver(t, w, mt)}); status != http.StatusOK {
		t.Fatalf("deactivate: %d %v", status, out)
	}
	_, out = w.call("itemsOnly", http.MethodGet, w.a1, "/inventory/items", nil)
	if slices.Contains(codes(t, out), "MT") {
		t.Fatal("the item form still offers a deactivated unit")
	}
	status, out = w.call("viewer", http.MethodGet, w.a1, "/masters/units/"+mt.String()+"/history", nil)
	history, _ := out["history"].([]any)
	if status != http.StatusOK || len(history) != 2 {
		t.Fatalf("history: %d %v", status, out)
	}
	last := history[0].(map[string]any)
	active, _ := last["details"].(map[string]any)["active"].(map[string]any)
	if last["action"] != "master.uom_deactivated" || active["from"] != true || active["to"] != false || last["company"] != "Synthetic COA2" {
		t.Fatalf("deactivation entry: %v", last)
	}
	if first := history[1].(map[string]any); first["action"] != "master.uom_created" || first["details"].(map[string]any)["name"] != "Metric tonnes" {
		t.Fatalf("creation entry: %v", first)
	}
}

// The item form takes only an active unit of the group for a new or changed unit, and an item keeps
// the unit it was saved with after that unit is deactivated.
func TestItemFormUsesUnits(t *testing.T) {
	w := newWorld(t)
	item := map[string]any{"name": "Synthetic urea", "kind": "goods", "hsn": "3102", "unit": "XYZ", "gstRate": "5"}
	if status, out := w.call("itemsOnly", http.MethodPost, w.a1, "/inventory/items", item); status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown unit accepted: %d %v", status, out)
	}
	item["unit"] = "BAG"
	status, out := w.call("itemsOnly", http.MethodPost, w.a1, "/inventory/items", item)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %v", status, out)
	}
	id := out["id"].(string)
	bag := unitID(t, w, w.gA, "BAG")
	if status, out := w.call("groupEditor", http.MethodPut, w.a1, "/masters/units/"+bag.String(), map[string]any{"name": "Bags", "isActive": false, "version": ver(t, w, bag)}); status != http.StatusOK {
		t.Fatalf("deactivate BAG: %d %v", status, out)
	}
	item["name"] = "Synthetic urea 45 kg"
	if status, out := w.call("itemsOnly", http.MethodPut, w.a1, "/inventory/items/"+id, item); status != http.StatusNoContent {
		t.Fatalf("keeping a deactivated unit was refused: %d %v", status, out)
	}
	item["unit"] = "OTH"
	if status, out := w.call("itemsOnly", http.MethodPut, w.a1, "/inventory/items/"+id, item); status != http.StatusNoContent {
		t.Fatalf("changing to an active unit: %d %v", status, out)
	}
	item["unit"] = "BAG"
	if status, out := w.call("itemsOnly", http.MethodPut, w.a1, "/inventory/items/"+id, item); status != http.StatusUnprocessableEntity {
		t.Fatalf("changing back to a deactivated unit was accepted: %d %v", status, out)
	}
	csv := "Code,Name,Kind,HSN/SAC,Unit,Sale price,Purchase price,GST %,Reorder level\n" +
		",Synthetic DAP,Goods,3105,BAG,0,,5,0\n,Synthetic potash,Goods,3104,KGS,0,,5,0\n"
	status, out = w.callKey("itemsOnly", http.MethodPost, w.a1, "/inventory/items/import", uuid.NewString(), map[string]any{"csv": csv, "commit": true})
	errs, _ := out["errors"].([]any)
	if status != http.StatusOK || out["committed"] == true || len(errs) != 1 || errs[0].(map[string]any)["column"] != "Unit" {
		t.Fatalf("import with a deactivated unit: %d %v", status, out)
	}
}

// The database itself keeps company transactions to their own group's units.
func TestUnitRowPolicy(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	err := db.InCompanyTx(ctx, w.pool, w.users["groupEditor"], []uuid.UUID{w.a1}, nil, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM units_of_measure WHERE group_id = $1`, w.gB).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("company of group A sees %d units of group B", n)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO units_of_measure (group_id, code, name) VALUES ($1, 'ZZ', 'Planted')`, w.gB); err == nil {
			t.Error("a company of group A wrote a unit into group B")
		}
		return errDone // the failed insert ends the transaction; nothing is kept
	})
	if err != nil && !errors.Is(err, errDone) {
		t.Fatal(err)
	}
}
