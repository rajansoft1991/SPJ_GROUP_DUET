package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/admin"
	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestPrimaryBusinessType (F16) proves the organisation integrity rule on a fresh database it
// creates on the disposable test server and drops afterwards, with synthetic data only:
//   - a company can be created with no branch, and only with valid types and one primary of them;
//   - the primary is replaced atomically, and the database refuses at commit any transaction that
//     leaves a company with no primary, two primaries, a deleted or out-of-group primary, or a
//     linked type whose sub-category or category is deleted or in another group;
//   - closing keeps the types, and closing or reopening a broken company is refused;
//   - a write that fails is rolled back whole with a field-level error, including when a type is
//     deleted while the edit is in flight, in either order;
//   - concurrent edits end with exactly one primary;
//   - nothing is selected or cleaned silently: a row that was already broken stays as it is,
//     the read-only preflight lists it without writing, and only an explicit edit fixes it.
func TestPrimaryBusinessType(t *testing.T) {
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	su, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer su.Close(ctx)
	name := "f16_primary_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := su.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer su.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	if err := testdb.Check(dbURL); err != nil {
		t.Fatal(err)
	}
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F16 primary type"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f16-primary-type-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false // admin two-step sign-in (on by default since B05 F25) is covered by f25_signin_db_test.go
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()

	w := seedG7World(t, pool) // groups G1 and G2 with types Trading, Petroleum, Fertilizer
	jar, _ := cookiejar.New(nil)
	super := &http.Client{Jar: jar}
	if st, body := call(t, super, ts.URL, "POST", "/auth/login", map[string]string{"email": w.superEmail, "password": g7Password}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, body)
	}

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	scalar := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}
	typeID := func(group, name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT t.id FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id
			JOIN business_categories k ON k.id = s.category_id WHERE k.group_id = $1 AND t.name = $2`, w.group[group], name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	types := func(company uuid.UUID) string { // the company's links, primary marked with *
		return scalar(`SELECT COALESCE(string_agg(t.name || CASE WHEN cbt.is_primary THEN '*' ELSE '' END, ',' ORDER BY t.name), '')
			FROM company_business_types cbt JOIN business_types t ON t.id = cbt.business_type_id WHERE cbt.company_id = $1`, company)
	}
	state := func() map[string]string {
		s := snapshot(t, pool)
		for k := range s {
			if strings.Contains(k, "session") {
				delete(s, k)
			}
		}
		return s
	}
	same := func(before map[string]string, when string) {
		t.Helper()
		if diff := changed(before, state()); len(diff) > 0 {
			t.Fatalf("%s: changed %v", when, diff)
		}
	}
	// refused runs fn in one transaction and expects the commit check (or the index) to refuse
	// it, with nothing written.
	refused := func(when, wantCode, wantDetail string, fn func(tx pgx.Tx) error) {
		t.Helper()
		before := state()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		err = fn(tx)
		if err == nil {
			err = tx.Commit(ctx)
		} else {
			_ = tx.Rollback(ctx)
		}
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != wantCode || (wantDetail != "" && pgErr.Detail != wantDetail) {
			t.Fatalf("%s: want %s %s, got %v", when, wantCode, wantDetail, err)
		}
		if wantCode == "23514" && pgErr.ConstraintName != "company_primary_business_type" {
			t.Fatalf("%s: constraint %q", when, pgErr.ConstraintName)
		}
		same(before, when)
		t.Logf("refused as expected: %s (%s %s)", when, pgErr.Code, pgErr.Detail)
	}
	sqlStep := func(q string, args ...any) func(pgx.Tx) error {
		return func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q, args...); return err }
	}
	api := func(method, path string, body any) (int, string) {
		t.Helper()
		st, b := call(t, super, ts.URL, method, fmt.Sprintf("/c/%s/admin/group%s", w.co["A"], path), body, nil)
		return st, string(b)
	}
	apiG2 := func(method, path string, body any) (int, string) {
		t.Helper()
		st, b := call(t, super, ts.URL, method, fmt.Sprintf("/c/%s/admin/group%s", w.co["C"], path), body, nil)
		return st, string(b)
	}
	trading, petroleum, fertilizer := typeID("G1", "Trading"), typeID("G1", "Petroleum"), typeID("G1", "Fertilizer")
	g2Trading := typeID("G2", "Trading")

	// The preflight is read-only and finds nothing in the consistent synthetic world.
	before := state()
	if err := runOrgCheck(ctx, dbURL); err != nil {
		t.Fatalf("preflight on consistent data: %v", err)
	}
	same(before, "preflight")

	// 1. A company with no branch, through the API; the app's own checks refuse bad input first.
	newCo := func(code string, typeIDs []uuid.UUID, primary uuid.UUID) (int, string) {
		return api("POST", "/companies", map[string]any{"code": code, "legalName": "Synthetic " + code + " Private Limited",
			"shortName": "Synthetic " + code, "fiscalYearStart": 4, "typeIds": typeIDs, "primaryTypeId": primary})
	}
	before = state()
	for _, c := range []struct {
		when, field string
		ids         []uuid.UUID
		primary     uuid.UUID
	}{
		{"no types", "typeIds", nil, uuid.Nil},
		{"primary not among the types", "primaryTypeId", []uuid.UUID{trading}, petroleum},
		{"a type of another group", "typeIds", []uuid.UUID{trading, g2Trading}, trading},
		{"a type listed twice", "typeIds", []uuid.UUID{trading, trading}, trading},
	} {
		st, b := newCo("BADC", c.ids, c.primary)
		if st != 422 || !strings.Contains(b, `"`+c.field+`"`) {
			t.Fatalf("create with %s: %d %s", c.when, st, b)
		}
	}
	same(before, "refused creations")
	st, b := newCo("NWCO", []uuid.UUID{trading, petroleum}, petroleum)
	if st != 201 {
		t.Fatalf("create: %d %s", st, b)
	}
	var newco uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM companies WHERE code = 'NWCO'`).Scan(&newco); err != nil {
		t.Fatal(err)
	}
	if got := types(newco); got != "Petroleum*,Trading" {
		t.Fatalf("new company types %q", got)
	}
	if n := scalar(`SELECT count(*)::text FROM branches WHERE company_id = $1`, newco); n != "0" {
		t.Fatalf("new company has %s branches", n)
	}
	t.Log("created NWCO with no branch: Petroleum*,Trading")

	// A company row alone, or a closed one alone, cannot commit.
	refused("company inserted without types", "23514", "no_primary", sqlStep(`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
		VALUES ($1, $2, 'BARE', 'Bare company', 'Bare', 'INR', 4)`, uuid.New(), w.group["G1"]))
	refused("closed company inserted without types", "23514", "no_primary", sqlStep(`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, status)
		VALUES ($1, $2, 'BARE', 'Bare company', 'Bare', 'INR', 4, 'inactive')`, uuid.New(), w.group["G1"]))

	// 2. Atomic replacement through the API: the old primary stays linked, its history kept.
	added := scalar(`SELECT added_at::text FROM company_business_types WHERE company_id = $1 AND business_type_id = $2`, newco, petroleum)
	if st, b := api("PUT", "/companies/"+newco.String()+"/types", map[string]any{"typeIds": []uuid.UUID{trading, petroleum}, "primaryTypeId": trading}); st != 204 {
		t.Fatalf("replace primary: %d %s", st, b)
	}
	if got := types(newco); got != "Petroleum,Trading*" {
		t.Fatalf("after replacement %q", got)
	}
	if got := scalar(`SELECT added_at::text FROM company_business_types WHERE company_id = $1 AND business_type_id = $2`, newco, petroleum); got != added {
		t.Fatalf("old primary's link was recreated: %s -> %s", added, got)
	}
	// Replacement in steps inside one transaction commits, because the check runs at commit.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE company_business_types SET is_primary = false WHERE company_id = $1`,
		`UPDATE company_business_types SET is_primary = true WHERE company_id = $1 AND business_type_id = $2`,
	} {
		args := []any{newco}
		if strings.Contains(q, "$2") {
			args = append(args, petroleum)
		}
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("replacement in steps: %v", err)
	}
	if got := types(newco); got != "Petroleum*,Trading" {
		t.Fatalf("after replacement in steps %q", got)
	}
	t.Log("replacement: API atomic, and in steps inside one transaction")

	// 3. Last-primary removal and other breaks are refused at commit, nothing written.
	refused("last primary deleted", "23514", "no_primary", sqlStep(`DELETE FROM company_business_types WHERE company_id = $1 AND is_primary`, newco))
	refused("primary flag cleared", "23514", "no_primary", sqlStep(`UPDATE company_business_types SET is_primary = false WHERE company_id = $1`, newco))
	refused("every type removed", "23514", "no_primary", sqlStep(`DELETE FROM company_business_types WHERE company_id = $1`, newco))
	refused("a second primary", "23505", "", sqlStep(`UPDATE company_business_types SET is_primary = true WHERE company_id = $1`, newco))
	refused("a type of another group linked", "P0001", "", sqlStep(`INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2)`, newco, g2Trading))
	refused("company moved to another group", "23514", "invalid_primary", sqlStep(`UPDATE companies SET group_id = $2 WHERE id = $1`, newco, w.group["G2"]))

	// 4. Invalid links: deleting or moving anything in a used chain is refused at commit.
	refused("primary type deleted", "23514", "invalid_primary", sqlStep(`UPDATE business_types SET deleted_at = now() WHERE id = $1`, petroleum))
	refused("linked type deleted", "23514", "invalid_link", sqlStep(`UPDATE business_types SET deleted_at = now() WHERE id = $1`, fertilizer))
	refused("sub-category deleted", "23514", "invalid_primary", sqlStep(`UPDATE business_sub_categories SET deleted_at = now() WHERE id = (SELECT sub_category_id FROM business_types WHERE id = $1)`, trading))
	refused("category deleted", "23514", "invalid_primary", sqlStep(`UPDATE business_categories SET deleted_at = now() WHERE id = (SELECT s.category_id FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id WHERE t.id = $1)`, trading))
	// The type keeps its code (CODE-LOCK-01), so it is moved to an empty synthetic sub-category of
	// the second group and the primary-type check is what refuses it.
	emptySub := uuid.New()
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name)
		SELECT $1, s.category_id, 'EMPTY_SUB', 'Synthetic empty sub-category' FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id WHERE t.id = $2`, emptySub, g2Trading)
	refused("type moved to another group", "23514", "", sqlStep(`UPDATE business_types SET sub_category_id = $2 WHERE id = $1`, fertilizer, emptySub))
	// Since CODE-LOCK-01 a category keeps its code, so it is moved to an empty synthetic group
	// (no TRADING category there to collide with) and the primary-type check is what refuses it.
	emptyGroup := uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic empty group')`, emptyGroup, freeGroupCode(t, pool))
	refused("category moved to another group", "23514", "", sqlStep(`UPDATE business_categories SET group_id = $2 WHERE id = (SELECT s.category_id FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id WHERE t.id = $1)`, trading, emptyGroup))
	// The API refuses a used type before it tries; an unused one is deleted.
	before = state()
	if st, b := api("DELETE", "/nodes/type/"+fertilizer.String(), nil); st != 409 || !strings.Contains(b, "in_use") {
		t.Fatalf("delete used type: %d %s", st, b)
	}
	same(before, "API delete of a used type")
	sub := scalar(`SELECT sub_category_id::text FROM business_types WHERE id = $1`, trading)
	spare, cement, lime := uuid.New(), uuid.New(), uuid.New()
	for _, x := range []struct {
		id         uuid.UUID
		code, name string
	}{{spare, "SPARE", "Spare"}, {cement, "CEMENT", "Cement"}, {lime, "LIMES", "Lime"}} {
		exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, $3, $4)`, x.id, sub, x.code, x.name)
	}
	if st, b := api("DELETE", "/nodes/type/"+spare.String(), nil); st != 204 {
		t.Fatalf("delete unused type: %d %s", st, b)
	}

	// 5. Closing keeps the types; a broken company can be neither closed nor reopened.
	if st, b := api("PUT", "/companies/"+newco.String()+"/status", map[string]string{"status": "inactive"}); st != 204 {
		t.Fatalf("close: %d %s", st, b)
	}
	if got := types(newco); got != "Petroleum*,Trading" {
		t.Fatalf("closing changed types: %q", got)
	}
	refused("closed company's primary deleted", "23514", "no_primary", sqlStep(`DELETE FROM company_business_types WHERE company_id = $1 AND is_primary`, newco))
	if st, b := api("PUT", "/companies/"+newco.String()+"/status", map[string]string{"status": "active"}); st != 204 {
		t.Fatalf("reopen: %d %s", st, b)
	}

	// 6. Failed updates through the API roll back whole with a field-level error, when a type is
	// deleted while the edit is in flight. Order 1: the deletion is first and still open; the
	// edit passes the app's checks, waits at commit, then sees the committed deletion.
	inFlight := func(when, field string, ids []uuid.UUID, primary, doomed uuid.UUID) {
		t.Helper()
		before := state()
		del, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer del.Rollback(ctx) //nolint:errcheck // committed below
		if _, err := del.Exec(ctx, `UPDATE business_types SET deleted_at = now() WHERE id = $1`, doomed); err != nil {
			t.Fatal(err)
		}
		type res struct {
			st int
			b  string
		}
		done := make(chan res, 1)
		go func() {
			st, b := call(t, super, ts.URL, "PUT", fmt.Sprintf("/c/%s/admin/group/companies/%s/types", w.co["A"], newco), map[string]any{"typeIds": ids, "primaryTypeId": primary}, nil)
			done <- res{st, string(b)}
		}()
		waitForLock(t, pool)
		if err := del.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		r := <-done
		if r.st != 422 || !strings.Contains(r.b, `"`+field+`"`) {
			t.Fatalf("%s: %d %s", when, r.st, r.b)
		}
		after := state()
		for _, k := range changed(before, after) {
			if k != "business_types" { // the deletion itself committed; nothing else changed
				t.Fatalf("%s: %s changed", when, k)
			}
		}
		t.Logf("%s: %d %s", when, r.st, r.b)
		exec(`UPDATE business_types SET deleted_at = NULL WHERE id = $1`, doomed)
	}
	inFlight("primary deleted during the edit", "primaryTypeId", []uuid.UUID{trading, cement}, cement, cement)
	inFlight("linked type deleted during the edit", "typeIds", []uuid.UUID{trading, cement}, trading, cement)
	// Order 2: the company edit is first and still open; the API deletion passes (it sees no
	// committed use), then the edit is refused at its commit.
	edit, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := edit.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2)`, newco, lime); err != nil {
		t.Fatal(err)
	}
	if st, b := api("DELETE", "/nodes/type/"+lime.String(), nil); st != 204 {
		t.Fatalf("delete during an open edit: %d %s", st, b)
	}
	var pgErr *pgconn.PgError
	if err := edit.Commit(ctx); !errors.As(err, &pgErr) || pgErr.Detail != "invalid_link" {
		t.Fatalf("open edit after the deletion: %v", err)
	}
	if got := types(newco); got != "Petroleum*,Trading" {
		t.Fatalf("after refused edit %q", got)
	}

	// 7. Concurrent edits through the API: all succeed one after another, one primary at the end.
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := []uuid.UUID{trading, petroleum, cement}[i%3]
			codes[i], _ = call(t, super, ts.URL, "PUT", fmt.Sprintf("/c/%s/admin/group/companies/%s/types", w.co["A"], newco),
				map[string]any{"typeIds": []uuid.UUID{trading, petroleum, cement}, "primaryTypeId": p}, nil)
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != 204 {
			t.Fatalf("concurrent edit %d: %d", i, c)
		}
	}
	if n := scalar(`SELECT count(*)::text FROM company_business_types WHERE company_id = $1 AND is_primary`, newco); n != "1" {
		t.Fatalf("after concurrent edits %s primaries", n)
	}
	t.Logf("8 concurrent edits: all 204, one primary (%s)", types(newco))

	// 8. Nothing is selected or cleaned silently. A row broken before the check existed (made here
	// by switching the check off as the server owner) stays broken; the preflight lists it and
	// writes nothing; an unrelated edit leaves it; only an explicit edit fixes it.
	d := w.co["D"]
	exec(`ALTER TABLE company_business_types DISABLE TRIGGER company_primary_on_types`)
	exec(`DELETE FROM company_business_types WHERE company_id = $1`, d)
	exec(`ALTER TABLE company_business_types ENABLE TRIGGER company_primary_on_types`)
	before = state()
	if err := runOrgCheck(ctx, dbURL); !errors.Is(err, errOrgProblems) {
		t.Fatalf("preflight with a broken company: %v", err)
	}
	problems, err := admin.PrimaryTypeProblems(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || problems[0].Company != d || problems[0].Problem != "no_primary" {
		t.Fatalf("preflight lists %+v", problems)
	}
	same(before, "preflight with a broken company")
	exec(`UPDATE companies SET short_name = 'Delta Agro Renamed' WHERE id = $1`, d)
	if st, b := apiG2("PUT", "/companies/"+w.co["C"].String()+"/types", map[string]any{"typeIds": []uuid.UUID{g2Trading}, "primaryTypeId": g2Trading}); st != 204 {
		t.Fatalf("unrelated edit: %d %s", st, b)
	}
	if got := types(d); got != "" {
		t.Fatalf("a primary was chosen silently: %q", got)
	}
	if st, b := apiG2("PUT", "/companies/"+d.String()+"/status", map[string]string{"status": "inactive"}); st != 422 || !strings.Contains(b, `"status"`) {
		t.Fatalf("closing a broken company: %d %s", st, b)
	}
	g2Fert := typeID("G2", "Fertilizer")
	if st, b := apiG2("PUT", "/companies/"+d.String()+"/types", map[string]any{"typeIds": []uuid.UUID{g2Fert}, "primaryTypeId": g2Fert}); st != 204 {
		t.Fatalf("explicit fix: %d %s", st, b)
	}
	if err := runOrgCheck(ctx, dbURL); err != nil {
		t.Fatalf("preflight after the fix: %v", err)
	}
	t.Log("pre-existing break kept until an explicit edit; preflight read-only")
}

// waitForLock waits until some backend of this database waits for a row lock.
func waitForLock(t *testing.T, pool *pgxpool.Pool) {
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
	t.Fatal("no backend waited for the lock")
}
