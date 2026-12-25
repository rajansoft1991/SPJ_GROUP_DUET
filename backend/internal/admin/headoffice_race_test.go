package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
)

// ORG-01 correction round 1, item 2. These tests drive the real handlers (mapping in both
// directions, the branch edit and Make head office / Convert to branch) against PostgreSQL, with a
// synthetic group that they commit, because each handler runs its own transaction. They need
// TEST_DATABASE_URL (a throwaway database) and are skipped without it. Every step that stands for
// "another administrator" is a real committed request, so the order of events is fixed and the
// results do not depend on timing. The last test holds a company lock in a second transaction to
// put an edit exactly inside another administrator's unfinished change.

type raceOrg struct {
	t        *testing.T
	pool     *pgxpool.Pool
	h        *Handler
	user     uuid.UUID
	group    uuid.UUID
	a, b, c  uuid.UUID
	loc      map[string]uuid.UUID               // location code to id
	branches map[uuid.UUID]map[string]uuid.UUID // company to location code to branch id
}

func newRaceOrg(t *testing.T) *raceOrg {
	t.Helper()
	pool := testPool(t)
	ctx := context.Background()
	o := &raceOrg{t: t, pool: pool, h: NewHandler(pool, authz.NewEngine(pool), nil), user: uuid.New(), group: uuid.New(),
		a: uuid.New(), b: uuid.New(), c: uuid.New(), loc: map[string]uuid.UUID{}, branches: map[uuid.UUID]map[string]uuid.UUID{}}
	o.sql(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic race group')`, o.group, freeGroupCode(t, pool))
	for _, c := range []struct {
		id   uuid.UUID
		code string
	}{{o.a, "RCOA"}, {o.b, "RCOB"}, {o.c, "RCOC"}} {
		insertCompany(t, pool, c.id, o.group, c.code, "Synthetic "+c.code, uuid.Nil)
		o.branches[c.id] = map[string]uuid.UUID{}
	}
	for _, code := range []string{"LOCA", "LOCB", "LOCC", "LOCD"} {
		id := uuid.New()
		o.sql(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, $4, '{"state":"Bihar"}')`, id, o.group, code, "Synthetic "+code)
		o.loc[code] = id
	}
	_ = ctx
	return o
}

func (o *raceOrg) sql(q string, args ...any) {
	o.t.Helper()
	if _, err := o.pool.Exec(context.Background(), q, args...); err != nil {
		o.t.Fatal(err)
	}
}

// branch adds the company's branch at the location, committed.
func (o *raceOrg) branch(company uuid.UUID, loc, kind string) uuid.UUID {
	o.t.Helper()
	id := uuid.New()
	o.sql(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address)
		SELECT $1, $2, l.id, l.code, l.name, $3, l.address FROM locations l WHERE l.id = $4`, id, company, kind, o.loc[loc])
	o.branches[company][loc] = id
	return id
}

// state is "kind" or "kind closed" for the company's branch at the location.
func (o *raceOrg) state(company uuid.UUID, loc string) string {
	o.t.Helper()
	var kind string
	var active bool
	if err := o.pool.QueryRow(context.Background(), `SELECT kind, is_active FROM branches WHERE company_id = $1 AND location_id = $2`,
		company, o.loc[loc]).Scan(&kind, &active); err != nil {
		return "none"
	}
	if !active {
		kind += " closed"
	}
	return kind
}

func (o *raceOrg) audits(action string) int {
	o.t.Helper()
	var n int
	if err := o.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE user_id = $1 AND action = $2`, o.user, action).Scan(&n); err != nil {
		o.t.Fatal(err)
	}
	return n
}

// do runs a handler as a group administrator of the synthetic group, acting for company.
func (o *raceOrg) do(company uuid.UUID, params map[string]string, body any, fn func(w http.ResponseWriter, r *http.Request, q *req)) (int, map[string]any) {
	o.t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(raw))
	rc := chi.NewRouteContext()
	for k, v := range params {
		rc.URLParams.Add(k, v)
	}
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
	nodes, err := loadNodes(r.Context(), o.pool, company)
	if err != nil {
		o.t.Fatal(err)
	}
	p := &auth.Principal{UserID: o.user, SuperAdmin: true}
	q := &req{ctx: r.Context(), p: p, company: company, nodes: nodes, actor: &actor{p: p, nodes: nodes}, r: r}
	w := httptest.NewRecorder()
	fn(w, r, q)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (o *raceOrg) companyLocations(company uuid.UUID, keep []string, confirm []headRemoval) (int, map[string]any) {
	ids := []uuid.UUID{}
	for _, l := range keep {
		ids = append(ids, o.loc[l])
	}
	return o.do(company, map[string]string{"targetID": company.String()}, nil, func(w http.ResponseWriter, r *http.Request, q *req) {
		o.h.mapCompanyLocations(w, r, q, ids, confirm)
	})
}

func (o *raceOrg) locationCompanies(loc string, keep []uuid.UUID, confirm []headRemoval) (int, map[string]any) {
	return o.do(o.a, map[string]string{"locationID": o.loc[loc].String()}, nil, func(w http.ResponseWriter, r *http.Request, q *req) {
		o.h.mapLocationCompanies(w, r, q, keep, confirm)
	})
}

func (o *raceOrg) classify(company, branch uuid.UUID, body map[string]any) (int, map[string]any) {
	return o.do(company, map[string]string{"branchID": branch.String()}, body, o.h.setClassification)
}

func (o *raceOrg) edit(company, branch uuid.UUID, body map[string]any) (int, map[string]any) {
	return o.do(company, map[string]string{"branchID": branch.String()}, body, o.h.editBranch)
}

// removals reads the exact list a 409 head_office_confirm names.
func removals(t *testing.T, out map[string]any) (list []headRemoval, stale bool) {
	t.Helper()
	e, _ := out["error"].(map[string]any)
	if e["code"] != "head_office_confirm" {
		t.Fatalf("want head_office_confirm, got %v", out)
	}
	d, _ := e["details"].(map[string]any)
	raw, _ := json.Marshal(d["removals"])
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	stale, _ = d["stale"].(bool)
	return list, stale
}

func want(t *testing.T, what string, got, exp any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(exp) {
		t.Fatalf("%s: got %v, want %v", what, got, exp)
	}
}

// Rajan's example in the company-to-locations dialog: the locations of A and B are both to be
// unmapped; the warning names A; before confirmation another administrator moves the head office
// to B. The stale confirmation of A must not remove B's new designation.
func TestStaleConfirmationCompanyToLocations(t *testing.T) {
	o := newRaceOrg(t)
	ha := o.branch(o.c, "LOCA", "head_office")
	hb := o.branch(o.c, "LOCB", "branch")
	o.branch(o.c, "LOCC", "warehouse")

	code, out := o.companyLocations(o.c, []string{"LOCC"}, nil)
	want(t, "first save", code, http.StatusConflict)
	first, stale := removals(t, out)
	want(t, "first list", first, []headRemoval{{o.c, ha, removeByUnmap}})
	want(t, "first stale", stale, false)

	// Another administrator moves the head office from LA to LB.
	code, _ = o.classify(o.c, hb, map[string]any{"kind": "head_office", "replaceHeadOfficeId": ha})
	want(t, "transfer", code, http.StatusOK)
	audits := o.audits("group.company_locations")

	// The stale confirmation of A is refused with the revised list, and nothing changes.
	code, out = o.companyLocations(o.c, []string{"LOCC"}, first)
	want(t, "stale save", code, http.StatusConflict)
	revised, stale := removals(t, out)
	want(t, "revised list", revised, []headRemoval{{o.c, hb, removeByUnmap}})
	want(t, "revised stale", stale, true)
	want(t, "LA after refusal", o.state(o.c, "LOCA"), "branch")
	want(t, "LB after refusal", o.state(o.c, "LOCB"), "head_office")
	want(t, "LC after refusal", o.state(o.c, "LOCC"), "warehouse")
	want(t, "no mapping audit", o.audits("group.company_locations"), audits)

	// Confirming the revised list goes ahead; nothing is promoted.
	code, _ = o.companyLocations(o.c, []string{"LOCC"}, revised)
	want(t, "confirmed save", code, http.StatusNoContent)
	want(t, "LOCA", o.state(o.c, "LOCA"), "branch closed")
	want(t, "LOCB", o.state(o.c, "LOCB"), "branch closed")
	want(t, "LOCC", o.state(o.c, "LOCC"), "warehouse")
	want(t, "mapping audit", o.audits("group.company_locations"), audits+1)
	var how string
	if err := o.pool.QueryRow(context.Background(), `SELECT details->>'how' FROM audit_log WHERE user_id = $1 AND action = 'settings.branch_classification'
		AND entity_id = $2 ORDER BY id DESC LIMIT 1`, o.user, hb.String()).Scan(&how); err != nil {
		t.Fatal(err)
	}
	want(t, "audit of the removal", how, "unmapped")
}

// The location-to-companies dialog: A's head office is at LA and B has an ordinary branch there (a
// shared location from before G7, which 00071 leaves for review). Both are unticked; the warning
// names A. C is never added: another company cannot join a location under review. Before confirmation B's branch at LA
// becomes B's head office. Confirming A alone is refused with A and B named, and nothing else
// changes; confirming both goes ahead.
func TestStaleConfirmationLocationToCompanies(t *testing.T) {
	o := newRaceOrg(t)
	ha := o.branch(o.a, "LOCA", "head_office")
	hb := o.branch(o.b, "LOCA", "branch")

	code, out := o.locationCompanies("LOCA", []uuid.UUID{}, nil)
	want(t, "first save", code, http.StatusConflict)
	first, _ := removals(t, out)
	want(t, "first list", first, []headRemoval{{o.a, ha, removeByUnmap}})

	code, _ = o.classify(o.b, hb, map[string]any{"kind": "head_office"})
	want(t, "B designates", code, http.StatusOK)

	code, out = o.locationCompanies("LOCA", []uuid.UUID{}, first)
	want(t, "stale save", code, http.StatusConflict)
	revised, stale := removals(t, out)
	want(t, "revised has both", len(revised), 2)
	want(t, "stale", stale, true)
	want(t, "A untouched", o.state(o.a, "LOCA"), "head_office")
	want(t, "B untouched", o.state(o.b, "LOCA"), "head_office")
	want(t, "C not added", o.state(o.c, "LOCA"), "none")

	// A confirmation naming the right branch with another change is not the same confirmation.
	wrong := []headRemoval{{o.a, ha, removeByClose}, {o.b, hb, removeByUnmap}}
	code, _ = o.locationCompanies("LOCA", []uuid.UUID{}, wrong)
	want(t, "wrong change", code, http.StatusConflict)
	want(t, "C still not added", o.state(o.c, "LOCA"), "none")

	code, _ = o.locationCompanies("LOCA", []uuid.UUID{}, revised)
	want(t, "confirmed save", code, http.StatusNoContent)
	want(t, "A", o.state(o.a, "LOCA"), "branch closed")
	want(t, "B", o.state(o.b, "LOCA"), "branch closed")
	want(t, "C", o.state(o.c, "LOCA"), "none")
}

// A confirmation that no longer applies is refused too: here the head office was already taken
// away by another administrator, so the save is refused once with an empty list, then goes ahead
// unconfirmed. A valid, unchanged confirmation keeps working.
func TestConfirmationThatNoLongerApplies(t *testing.T) {
	o := newRaceOrg(t)
	ha := o.branch(o.a, "LOCA", "head_office")
	o.branch(o.a, "LOCB", "branch")
	code, out := o.companyLocations(o.a, []string{"LOCB"}, nil)
	want(t, "first save", code, http.StatusConflict)
	first, _ := removals(t, out)

	code, _ = o.classify(o.a, ha, map[string]any{"kind": "branch"})
	want(t, "converted elsewhere", code, http.StatusOK)

	code, out = o.companyLocations(o.a, []string{"LOCB"}, first)
	want(t, "stale save", code, http.StatusConflict)
	revised, stale := removals(t, out)
	want(t, "nothing to confirm now", len(revised), 0)
	want(t, "stale", stale, true)
	want(t, "LA kept open", o.state(o.a, "LOCA"), "branch")

	code, _ = o.companyLocations(o.a, []string{"LOCB"}, revised)
	want(t, "save", code, http.StatusNoContent)
	want(t, "LA closed", o.state(o.a, "LOCA"), "branch closed")
}

// The branch edit form: a stale form can neither restore nor remove a head office, and a stale
// close confirmation is refused.
func TestStaleBranchEdit(t *testing.T) {
	o := newRaceOrg(t)
	ha := o.branch(o.a, "LOCA", "head_office")
	hb := o.branch(o.a, "LOCB", "branch")
	form := func(code, kind string, extra map[string]any) map[string]any {
		m := map[string]any{"code": code, "name": "Synthetic " + code, "kind": kind, "address": map[string]any{"state": "Bihar"}, "gstin": ""}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// The form for LB was opened while LB was an ordinary branch; then LB became the head office.
	code, _ := o.classify(o.a, hb, map[string]any{"kind": "head_office", "replaceHeadOfficeId": ha})
	want(t, "move", code, http.StatusOK)
	code, out := o.edit(o.a, hb, form("LOCB", "branch", nil))
	want(t, "stale ordinary edit refused", code, http.StatusUnprocessableEntity)
	want(t, "message", fmt.Sprint(out["error"].(map[string]any)["fields"].(map[string]any)["kind"])[:39], "This location is the head office now. U")
	want(t, "LB stays head office", o.state(o.a, "LOCB"), "head_office")

	// The form for LA was opened while LA was the head office; it is now a branch.
	code, _ = o.edit(o.a, ha, form("LOCA", "head_office", nil))
	want(t, "stale head office edit refused", code, http.StatusUnprocessableEntity)
	want(t, "LA stays a branch", o.state(o.a, "LOCA"), "branch")
	want(t, "one head office", o.state(o.a, "LOCB"), "head_office")

	// Closing LB: the first save names LB; confirmed, it closes.
	closeLB := form("LOCB", "head_office", map[string]any{"isActive": false})
	code, out = o.edit(o.a, hb, closeLB)
	want(t, "close asks", code, http.StatusConflict)
	conf, _ := removals(t, out)
	want(t, "close list", conf, []headRemoval{{o.a, hb, removeByClose}})

	// Before confirming, the head office moves back to LA. The confirmation of LB is refused.
	code, _ = o.classify(o.a, ha, map[string]any{"kind": "head_office", "replaceHeadOfficeId": hb})
	want(t, "move back", code, http.StatusOK)
	closeLB["confirmHeadOfficeRemoval"] = conf
	code, _ = o.edit(o.a, hb, closeLB)
	want(t, "stale close refused", code, http.StatusUnprocessableEntity)
	want(t, "LB open", o.state(o.a, "LOCB"), "branch")
	want(t, "LA head office", o.state(o.a, "LOCA"), "head_office")

	// The confirmation is bound to the branch and the change: closing LA with LB's confirmation fails.
	closeLA := form("LOCA", "head_office", map[string]any{"isActive": false, "confirmHeadOfficeRemoval": conf})
	code, out = o.edit(o.a, ha, closeLA)
	want(t, "other branch's confirmation", code, http.StatusConflict)
	revised, stale := removals(t, out)
	want(t, "names LA", revised, []headRemoval{{o.a, ha, removeByClose}})
	want(t, "stale", stale, true)
	want(t, "LA still head office", o.state(o.a, "LOCA"), "head_office")

	closeLA["confirmHeadOfficeRemoval"] = revised
	code, _ = o.edit(o.a, ha, closeLA)
	want(t, "confirmed close", code, http.StatusNoContent)
	want(t, "LA closed branch", o.state(o.a, "LOCA"), "branch closed")
	want(t, "no promotion", o.state(o.a, "LOCB"), "branch")
}

// An ordinary edit that arrives while another administrator's designation change is still inside
// its transaction waits for the company lock, then reads the committed state and refuses, instead
// of writing back the kind it read earlier. Both directions: the change removes a head office
// (Convert to branch) or gives one (Make head office).
func TestEditWaitsForDesignation(t *testing.T) {
	for _, tc := range []struct {
		name, startKind, formKind, sql, after string
	}{
		{"convert to branch", "head_office", "head_office", `UPDATE branches SET kind = 'branch' WHERE id = $1`, "branch"},
		{"make head office", "branch", "branch", `UPDATE branches SET kind = 'head_office' WHERE id = $1`, "head_office"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newRaceOrg(t)
			b := o.branch(o.a, "LOCA", tc.startKind)
			ctx := context.Background()
			other, err := o.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = other.Rollback(ctx) }()
			if err := lockCompany(ctx, other, o.a); err != nil {
				t.Fatal(err)
			}
			if _, err := other.Exec(ctx, tc.sql, b); err != nil {
				t.Fatal(err)
			}
			done := make(chan int, 1)
			go func() {
				code, _ := o.edit(o.a, b, map[string]any{"code": "LOCA", "name": "Synthetic LOCA renamed", "kind": tc.formKind,
					"address": map[string]any{"state": "Bihar"}, "gstin": ""})
				done <- code
			}()
			waitForLockWait(t, o.pool)
			select {
			case c := <-done:
				t.Fatalf("the edit did not wait for the lock: %d", c)
			default:
			}
			if err := other.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			code := <-done
			want(t, "edit refused", code, http.StatusUnprocessableEntity)
			want(t, "designation kept", o.state(o.a, "LOCA"), tc.after)
			var name string
			_ = o.pool.QueryRow(ctx, `SELECT name FROM branches WHERE id = $1`, b).Scan(&name)
			want(t, "no partial edit", name, "Synthetic LOCA")
		})
	}
}

// waitForLockWait returns once a session of the test database is waiting for a lock.
func waitForLockWait(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("the edit never waited for the lock")
}
