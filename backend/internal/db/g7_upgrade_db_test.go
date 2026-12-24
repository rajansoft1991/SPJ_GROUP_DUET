package db

// G7-01: upgrade from migration 70 to 71 on a database that already holds shared, owned, unlinked,
// deleted-in-use, drifted and cross-group locations, then back to 70 and up again. Synthetic data
// in a scratch database.

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"spjerp/internal/testdb"
)

func TestG7UpgradeSplitsSharedLocations(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_g7_up_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	sqlDB, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(sqlDB, "migrations", 70); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v: %s", err, q)
		}
	}
	str := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v: %s", err, q)
		}
		return s
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%v: %s", err, q)
		}
		return n
	}

	// Two groups. G has Alpha and Beta; H has Gamma, which (wrongly) has a branch at a G location.
	g, h := uuid.New(), uuid.New()
	alpha, beta, gamma := uuid.New(), uuid.New(), uuid.New()
	for _, x := range []struct {
		group uuid.UUID
		code  string
	}{{g, "G7UP"}, {h, "G7UH"}} {
		must(`INSERT INTO company_groups (id, code, name) VALUES ($1,$2,$2)`, x.group, x.code)
	}
	company := func(id, group uuid.UUID, code string) {
		t.Helper()
		cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
		must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,$3,$3)`, cat, group, "CAT"+code)
		must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,$3,$3)`, sub, cat, "SUB"+code)
		must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,$3,$3)`, typ, sub, "TYP"+code)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
			VALUES ($1,$2,$3,$3,$3,'INR',4)`, id, group, code); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, id, typ); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	company(alpha, g, "ALPH")
	company(beta, g, "BETA")
	company(gamma, h, "GAMM")
	loc := func(group uuid.UUID, code, name, city string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1,$2,$3,$4,jsonb_build_object('city',$5::text))`, id, group, code, name, city)
		return id
	}
	branch := func(co, l uuid.UUID, kind string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address)
			SELECT $1, $2, l.id, l.code, l.name, $4, l.address FROM locations l WHERE l.id = $3`, id, co, l, kind)
		return id
	}
	rnc := loc(g, "RNCH", "Ranchi", "Ranchi")         // shared by Alpha and Beta
	plm := loc(g, "PALM", "Palamu", "Palamu")         // Alpha only
	hzb := loc(g, "HZBG", "Hazaribagh", "Hazaribagh") // no branch
	jsr := loc(g, "JSRX", "Jamshedpur", "Jamshedpur") // deleted, Beta still has a branch there
	bkr := loc(g, "BKRO", "Bokaro", "Bokaro")         // Alpha, branch name drifted
	oth := loc(g, "OTHR", "Other", "Gaya")            // Gamma of group H has a branch here
	aRnc, bRnc := branch(alpha, rnc, "head_office"), branch(beta, rnc, "branch")
	aPlm := branch(alpha, plm, "branch")
	bJsr := branch(beta, jsr, "branch")
	aBkr := branch(alpha, bkr, "branch")
	cOth := branch(gamma, oth, "branch")
	must(`UPDATE locations SET deleted_at = now() WHERE id = $1`, jsr)
	must(`UPDATE branches SET name = 'Bokaro Old' WHERE id = $1`, aBkr)
	must(`UPDATE branches SET is_active = false WHERE id = $1`, bRnc)

	snapLocations := `SELECT md5(string_agg(to_jsonb(l)::text, ',' ORDER BY id)) FROM (SELECT id, group_id, code, name, address, created_at, deleted_at FROM locations) l`
	snapBranches := `SELECT md5(string_agg(to_jsonb(b)::text, ',' ORDER BY id)) FROM branches b`
	snapBranchesNoLoc := `SELECT md5(string_agg((to_jsonb(b) - 'location_id')::text, ',' ORDER BY id)) FROM branches b`
	locBefore, brBefore, brNoLocBefore := str(snapLocations), str(snapBranches), str(snapBranchesNoLoc)
	auditBefore := count(`SELECT count(*) FROM audit_log`)

	if err := goose.UpTo(sqlDB, "migrations", 71); err != nil {
		t.Fatal(err)
	}

	// Ranchi: the original is retired history with no company; each company has its own copy.
	if n := count(`SELECT count(*) FROM locations WHERE id = $1 AND retired_at IS NOT NULL AND company_id IS NULL`, rnc); n != 1 {
		t.Fatalf("Ranchi original not retired")
	}
	for _, x := range []struct{ co, br uuid.UUID }{{alpha, aRnc}, {beta, bRnc}} {
		if n := count(`SELECT count(*) FROM branches b JOIN locations l ON l.id = b.location_id
			WHERE b.id = $1 AND l.company_id = $2 AND l.original_location_id = $3 AND l.code = 'RNCH' AND l.name = 'Ranchi'
			  AND l.address = (SELECT address FROM locations WHERE id = $3) AND l.retired_at IS NULL`, x.br, x.co, rnc); n != 1 {
			t.Fatalf("Ranchi branch %s not on its company's copy", x.br)
		}
	}
	if n := count(`SELECT count(*) FROM branches WHERE location_id = $1`, rnc); n != 0 {
		t.Fatalf("%d branch(es) still on the retired original", n)
	}
	// Owned and drifted locations keep their ids and gain their company.
	for _, x := range []struct{ l, co, br uuid.UUID }{{plm, alpha, aPlm}, {bkr, alpha, aBkr}} {
		if n := count(`SELECT count(*) FROM branches b JOIN locations l ON l.id = b.location_id WHERE b.id = $1 AND l.id = $2 AND l.company_id = $3`, x.br, x.l, x.co); n != 1 {
			t.Fatalf("location %s not owned in place", x.l)
		}
	}
	// Unlinked, deleted-in-use and cross-group locations stay as they were, and are listed.
	for _, x := range []struct {
		l    uuid.UUID
		kind string
	}{{hzb, "unlinked"}, {jsr, "left_deleted_in_use"}, {oth, "left_other_group"}, {rnc, "shared_split"}, {bkr, "drift"}} {
		if n := count(`SELECT count(*) FROM g7_review WHERE group_id = $1 AND location_id = $2 AND kind = $3`, g, x.l, x.kind); n != 1 {
			t.Fatalf("review entry %s for %s: %d", x.kind, x.l, n)
		}
	}
	if n := count(`SELECT count(*) FROM locations WHERE id = ANY($1) AND company_id IS NULL AND retired_at IS NULL`, []uuid.UUID{hzb, jsr, oth}); n != 3 {
		t.Fatalf("left-alone locations changed: %d", n)
	}
	if n := count(`SELECT count(*) FROM branches WHERE (id = $1 AND location_id = $2) OR (id = $3 AND location_id = $4)`, bJsr, jsr, cOth, oth); n != 2 {
		t.Fatalf("left-alone branches moved")
	}
	// Counts: 6 original rows + 2 copies; branches identical apart from location_id.
	if n := count(`SELECT count(*) FROM locations`); n != 8 {
		t.Fatalf("locations: %d", n)
	}
	if got := str(snapBranchesNoLoc); got != brNoLocBefore {
		t.Fatal("branch rows changed apart from location_id")
	}
	if n := count(`SELECT count(*) FROM g7_branch_moves`); n != 2 {
		t.Fatalf("moves: %d", n)
	}
	if n := count(`SELECT count(*) FROM g7_conversions`); n != 2 {
		t.Fatalf("conversions: %d", n)
	}
	if n := count(`SELECT count(*) FROM audit_log`) - auditBefore; n != 3 {
		t.Fatalf("audit entries added: %d, want 2 conversions and 1 split", n)
	}

	// Codes are unique per company: Beta may use Alpha's PALM; Alpha may not use it twice.
	betaPalm := uuid.New()
	must(`INSERT INTO locations (id, group_id, company_id, code, name, address) SELECT $1, $2, $3, 'PALM', 'Palamu', address FROM locations WHERE id = $4`,
		betaPalm, g, beta, plm)
	if _, err := pool.Exec(ctx, `INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1,$2,$3,'PALM','Palamu again')`, uuid.New(), g, alpha); err == nil {
		t.Fatal("Alpha could add PALM twice")
	}
	bPlm := branch(beta, betaPalm, "branch")

	// Down refuses, changing nothing, while a company copy was edited after the conversion.
	var aCopy uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT location_id FROM branches WHERE id = $1`, aRnc).Scan(&aCopy); err != nil {
		t.Fatal(err)
	}
	must(`UPDATE locations SET name = 'Ranchi Alpha' WHERE id = $1`, aCopy)
	if err := goose.DownTo(sqlDB, "migrations", 70); err == nil {
		t.Fatal("down ran over an edited company copy")
	}
	if n := count(`SELECT count(*) FROM locations WHERE company_id IS NOT NULL`); n != 5 {
		t.Fatalf("refused down changed rows: %d company-owned", n)
	}
	must(`UPDATE locations SET name = 'Ranchi' WHERE id = $1`, aCopy)
	// It refuses too when two companies hold one code and name at different addresses.
	conflict := uuid.New()
	must(`INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1,$2,$3,'HZBG','Hazaribagh','{"city":"Elsewhere"}')`, conflict, g, beta)
	if err := goose.DownTo(sqlDB, "migrations", 70); err == nil {
		t.Fatal("down folded two different addresses")
	}
	must(`DELETE FROM locations WHERE id = $1`, conflict)

	// Down restores the rows of version 70: Beta's later PALM, the same place as Alpha's, is folded
	// into the one shared row, as the old model kept it, and Beta's branch there follows it.
	if err := goose.DownTo(sqlDB, "migrations", 70); err != nil {
		t.Fatal(err)
	}
	if got := str(snapLocations); got != locBefore {
		t.Fatal("locations differ after down")
	}
	if got := str(`SELECT md5(string_agg(to_jsonb(b)::text, ',' ORDER BY id)) FROM branches b WHERE id <> $1`, bPlm); got != brBefore {
		t.Fatal("branches differ after down")
	}
	if n := count(`SELECT count(*) FROM branches WHERE id = $1 AND location_id = $2`, bPlm, plm); n != 1 {
		t.Fatal("Beta's later branch not on the folded Palamu row")
	}
	if n := count(`SELECT count(*) FROM pg_indexes WHERE indexname = 'locations_group_id_code_name_key'`); n != 1 {
		t.Fatal("group index not restored")
	}

	// And up again converts the same way.
	if err := goose.UpTo(sqlDB, "migrations", 71); err != nil {
		t.Fatal(err)
	}
	// Palamu is now shared by Alpha and Beta (the folded row), so it is split as well.
	if n := count(`SELECT count(*) FROM locations WHERE company_id IS NOT NULL`); n != 5 {
		t.Fatalf("second up: %d company-owned", n)
	}
	if n := count(`SELECT count(*) FROM locations WHERE id = $1 AND retired_at IS NOT NULL`, plm); n != 1 {
		t.Fatal("the shared Palamu row was not split on the second up")
	}
}
