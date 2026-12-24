package admin

import (
	"context"
	"errors"
	"spjerp/internal/testdb"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
)

// These tests need a PostgreSQL database with the migrations applied (they apply them). Set
// TEST_DATABASE_URL to a throwaway database; without it they are skipped. They use synthetic data
// only and roll their changes back, except the concurrency test, which commits a synthetic group.

var migrateOnce sync.Once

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

// orgFixture is a synthetic group with two companies (A and B) and six locations.
type orgFixture struct {
	group, a, b uuid.UUID
	locs        []uuid.UUID
}

func newOrg(t *testing.T, ctx context.Context, tx pgx.Tx) orgFixture {
	t.Helper()
	f := orgFixture{group: uuid.New(), a: uuid.New(), b: uuid.New()}
	exec(t, ctx, tx, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic group')`, f.group, freeGroupCode(t, tx))
	for _, c := range []struct {
		id         uuid.UUID
		code, name string
	}{{f.a, "COMA", "Company A"}, {f.b, "COMB", "Company B"}} {
		insertCompany(t, tx, c.id, f.group, c.code, c.name, uuid.Nil)
	}
	for _, code := range []string{"LOC1", "LOC2", "LOC3", "LOC4", "LOC5", "LOC6"} {
		l := uuid.New()
		exec(t, ctx, tx, `INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, $4, '{"state":"Jharkhand"}')`,
			l, f.group, code, "Synthetic "+code)
		f.locs = append(f.locs, l)
	}
	return f
}

func exec(t *testing.T, ctx context.Context, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

func begin(t *testing.T, pool *pgxpool.Pool) (context.Context, pgx.Tx) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	return ctx, tx
}

// kinds maps the company's location codes to "kind" or "kind closed".
func kinds(t *testing.T, ctx context.Context, tx pgx.Tx, company uuid.UUID) map[string]string {
	t.Helper()
	rows, err := tx.Query(ctx, `SELECT code, kind, is_active FROM branches WHERE company_id = $1`, company)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for rows.Next() {
		var code, kind string
		var active bool
		if err := rows.Scan(&code, &kind, &active); err != nil {
			t.Fatal(err)
		}
		if !active {
			kind += " closed"
		}
		out[code] = kind
	}
	return out
}

func heads(t *testing.T, ctx context.Context, tx pgx.Tx, company uuid.UUID) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM branches WHERE company_id = $1 AND kind = 'head_office' AND is_active`, company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func open(t *testing.T, ctx context.Context, tx pgx.Tx, company, loc uuid.UUID) *headChange {
	t.Helper()
	_, taken, err := attach(ctx, tx, company, loc)
	if err != nil {
		t.Fatal(err)
	}
	return taken
}

// Cases 02, 03, 04 and 12: creating, mapping one or five locations, in any order, and reopening
// never make a head office. Before ORG-01 the first mapped location became the head office.
func TestMappingNeverMakesHeadOffice(t *testing.T) {
	ctx, tx := begin(t, testPool(t))
	f := newOrg(t, ctx, tx)
	open(t, ctx, tx, f.a, f.locs[0])
	if got := kinds(t, ctx, tx, f.a); got["LOC1"] != "branch" {
		t.Fatalf("first mapped location became %q, want branch", got["LOC1"])
	}
	for _, l := range []uuid.UUID{f.locs[5], f.locs[2], f.locs[4], f.locs[1], f.locs[3]} { // any order
		open(t, ctx, tx, f.b, l)
	}
	for code, k := range kinds(t, ctx, tx, f.b) {
		if k != "branch" {
			t.Errorf("company B %s = %q, want branch", code, k)
		}
	}
	if heads(t, ctx, tx, f.a)+heads(t, ctx, tx, f.b) != 0 {
		t.Fatal("a head office appeared")
	}
	// Case 12: close and reopen an ordinary branch with no head office: still a branch. LOC1 is
	// company A's own location since A opened it (G7), so A closes and reopens it.
	if _, _, err := detach(ctx, tx, f.a, f.locs[0], false); err != nil {
		t.Fatal(err)
	}
	if taken := open(t, ctx, tx, f.a, f.locs[0]); taken != nil {
		t.Fatal("reopening an ordinary branch reported a head office change")
	}
	if k := kinds(t, ctx, tx, f.a)["LOC1"]; k != "branch" {
		t.Fatalf("reopened branch is %q, want branch", k)
	}
}

// Case 15: plant, warehouse, store and office keep their kind through closing and reopening.
func TestReopenKeepsOtherKinds(t *testing.T) {
	ctx, tx := begin(t, testPool(t))
	f := newOrg(t, ctx, tx)
	want := map[string]string{"LOC1": "plant", "LOC2": "warehouse", "LOC3": "store", "LOC4": "office"}
	for i, code := range []string{"LOC1", "LOC2", "LOC3", "LOC4"} {
		open(t, ctx, tx, f.a, f.locs[i])
		exec(t, ctx, tx, `UPDATE branches SET kind = $3 WHERE company_id = $1 AND code = $2`, f.a, code, want[code])
		if _, _, err := detach(ctx, tx, f.a, f.locs[i], false); err != nil {
			t.Fatal(err)
		}
		open(t, ctx, tx, f.a, f.locs[i])
	}
	got := kinds(t, ctx, tx, f.a)
	for code, k := range want {
		if got[code] != k {
			t.Errorf("%s = %q, want %q", code, got[code], k)
		}
	}
}

// Cases 09 and 12: closing the head office needs confirmation, removes the designation and
// promotes no other branch; reopening that branch makes it an ordinary branch.
func TestClosingHeadOffice(t *testing.T) {
	ctx, tx := begin(t, testPool(t))
	f := newOrg(t, ctx, tx)
	for _, l := range f.locs[:3] {
		open(t, ctx, tx, f.a, l)
	}
	exec(t, ctx, tx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC1'`, f.a)
	_, _, err := detach(ctx, tx, f.a, f.locs[0], false)
	var hc errHeadConfirm
	if !errors.As(err, &hc) {
		t.Fatalf("closing the head office without confirmation: %v, want errHeadConfirm", err)
	}
	if k := kinds(t, ctx, tx, f.a)["LOC1"]; k != "head_office" {
		t.Fatalf("refused close changed the head office to %q", k)
	}
	_, taken, err := detach(ctx, tx, f.a, f.locs[0], true)
	if err != nil || taken == nil || taken.How != "unmapped" {
		t.Fatalf("confirmed close: %v %+v", err, taken)
	}
	got := kinds(t, ctx, tx, f.a)
	if got["LOC1"] != "branch closed" || got["LOC2"] != "branch" || got["LOC3"] != "branch" || heads(t, ctx, tx, f.a) != 0 {
		t.Fatalf("after closing the head office: %v", got)
	}
	// A former head office that is still marked head office while closed (data from before
	// ORG-01) reopens as an ordinary branch.
	exec(t, ctx, tx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC1'`, f.a)
	if taken := open(t, ctx, tx, f.a, f.locs[0]); taken == nil || taken.How != "reopened as a branch" {
		t.Fatalf("reopened former head office: %+v", taken)
	}
	if k := kinds(t, ctx, tx, f.a)["LOC1"]; k != "branch" || heads(t, ctx, tx, f.a) != 0 {
		t.Fatalf("former head office reopened as %q", k)
	}
}

// Cases 10 and 14: the database refuses a second open head office in a company, and a head office
// in one company does not affect another company at the same place. Since G7 each company keeps
// its own location row there, with the same code if it likes.
func TestOneOpenHeadOfficePerCompany(t *testing.T) {
	ctx, tx := begin(t, testPool(t))
	f := newOrg(t, ctx, tx)
	open(t, ctx, tx, f.a, f.locs[0])
	open(t, ctx, tx, f.a, f.locs[1])
	for _, code := range []string{"LOC1", "LOC2"} {
		l := uuid.New()
		exec(t, ctx, tx, `INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, $4, $5, '{"state":"Jharkhand"}')`,
			l, f.group, f.b, code, "Synthetic "+code)
		open(t, ctx, tx, f.b, l)
	}
	exec(t, ctx, tx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC1'`, f.a)
	if k := kinds(t, ctx, tx, f.b)["LOC1"]; k != "branch" {
		t.Fatalf("company B at the same location became %q", k)
	}
	exec(t, ctx, tx, `SAVEPOINT s`)
	_, err := tx.Exec(ctx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC2'`, f.a)
	if !isHeadClash(err) {
		t.Fatalf("second open head office: %v, want the one-head-office index", err)
	}
	exec(t, ctx, tx, `ROLLBACK TO SAVEPOINT s`)
	// Company B may have its own head office at the same location.
	exec(t, ctx, tx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC1'`, f.b)
	// A closed head office does not count.
	exec(t, ctx, tx, `UPDATE branches SET is_active = false WHERE company_id = $1 AND code = 'LOC1'`, f.a)
	exec(t, ctx, tx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC2'`, f.a)
}

// Case 20: a replacement that fails half way leaves the old head office as it was.
func TestFailedReplacementRollsBack(t *testing.T) {
	pool := testPool(t)
	ctx, tx := begin(t, pool)
	f := newOrg(t, ctx, tx)
	open(t, ctx, tx, f.a, f.locs[0])
	open(t, ctx, tx, f.a, f.locs[1])
	exec(t, ctx, tx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC1'`, f.a)
	err := pgx.BeginFunc(ctx, tx, func(sub pgx.Tx) error { // a savepoint, like one request's transaction
		if _, err := sub.Exec(ctx, `UPDATE branches SET kind = 'branch' WHERE company_id = $1 AND code = 'LOC1'`, f.a); err != nil {
			return err
		}
		return errors.New("simulated failure before the new head office is set")
	})
	if err == nil {
		t.Fatal("simulated failure was not returned")
	}
	if got := kinds(t, ctx, tx, f.a); got["LOC1"] != "head_office" || got["LOC2"] != "branch" {
		t.Fatalf("after a failed replacement: %v", got)
	}
}

// Case 17: many simultaneous requests to make a head office, each doing what setClassification
// does (lock the company, look for a head office, set one), leave exactly one head office.
func TestSimultaneousHeadOffice(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var f orgFixture
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		f = newOrg(t, ctx, tx)
		for _, l := range f.locs {
			if _, _, err := attach(ctx, tx, f.a, l); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	made := make(chan string, len(f.locs))
	for i := range f.locs {
		wg.Add(1)
		go func(code string) {
			defer wg.Done()
			_ = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				if err := lockCompany(ctx, tx, f.a); err != nil {
					return err
				}
				if cur, err := currentHead(ctx, tx, f.a); err != nil || cur != nil {
					return errors.New("taken")
				}
				if _, err := tx.Exec(ctx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = $2`, f.a, code); err != nil {
					return err
				}
				made <- code
				return nil
			})
		}([]string{"LOC1", "LOC2", "LOC3", "LOC4", "LOC5", "LOC6"}[i])
	}
	wg.Wait()
	close(made)
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM branches WHERE company_id = $1 AND kind = 'head_office' AND is_active`, f.a).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 || len(made) != 1 {
		t.Fatalf("simultaneous requests made %d head offices (%d succeeded), want 1", n, len(made))
	}
}

// Case 17, without the lock: two transactions that both saw no head office cannot both commit one.
func TestIndexStopsRaceWithoutLock(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var f orgFixture
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		f = newOrg(t, ctx, tx)
		for _, l := range f.locs[:2] {
			if _, _, err := attach(ctx, tx, f.a, l); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer t1.Rollback(ctx)
	if _, err := t1.Exec(ctx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC1'`, f.a); err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() {
		errc <- pgx.BeginFunc(ctx, pool, func(t2 pgx.Tx) error {
			_, err := t2.Exec(ctx, `UPDATE branches SET kind = 'head_office' WHERE company_id = $1 AND code = 'LOC2'`, f.a)
			return err
		})
	}()
	if err := t1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; !isHeadClash(err) {
		t.Fatalf("second transaction: %v, want the one-head-office index", err)
	}
}
