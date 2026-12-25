package admin

import (
	"context"
	"fmt"
	"net/url"
	"spjerp/internal/testdb"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/seed"
)

// ORG-01 correction round 1, item 3: the first-company setup (api -setup) on an empty database.
// Each case makes its own throwaway database next to TEST_DATABASE_URL, runs the migrations and the
// real setup, checks the result and drops the database. Synthetic answers only.

func emptyDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_setup_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := db.Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	return pool
}

func setupInput() seed.SetupInput {
	return seed.SetupInput{GroupCode: "SYNG", GroupName: "Synthetic group", CompanyCode: "SYNT", LegalName: "Synthetic Traders",
		State: "Bihar", GSTIN: "10ABCDE1234F1ZF", Types: []string{"WHOLESALE"}, AdminEmail: "owner@example.com", AdminName: "Synthetic Owner"}
}

func poolExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// By default the first company has no head office, no dummy branch and no location; the admin,
// accounts, roles and types are made as before, and the state and GSTIN are still checked. A city
// alone does not make a head office.
func TestSetupDefaultHasNoHeadOffice(t *testing.T) {
	pool := emptyDatabase(t)
	ctx := context.Background()
	in := setupInput()
	in.City = "Patna" // an address is never taken as a yes
	res, err := seed.Setup(ctx, pool, in)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "result says no head office", res.HeadOffice, false)
	want(t, "no head office designation event", count(t, pool, `SELECT count(*) FROM audit_log WHERE action = 'settings.branch_classification'`), 0)
	want(t, "branches", count(t, pool, `SELECT count(*) FROM branches`), 0)
	want(t, "locations", count(t, pool, `SELECT count(*) FROM locations`), 0)
	want(t, "company", count(t, pool, `SELECT count(*) FROM companies WHERE id = $1 AND tax_id = '10ABCDE1234F1ZF'`, res.CompanyID), 1)
	want(t, "primary type", count(t, pool, `SELECT count(*) FROM company_business_types WHERE company_id = $1 AND is_primary`, res.CompanyID), 1)
	want(t, "super admin", count(t, pool, `SELECT count(*) FROM users WHERE email = 'owner@example.com' AND is_super_admin AND must_change_password`), 1)
	if count(t, pool, `SELECT count(*) FROM accounts WHERE company_id = $1`, res.CompanyID) == 0 {
		t.Fatal("no chart of accounts")
	}
	if count(t, pool, `SELECT count(*) FROM roles`) == 0 {
		t.Fatal("no roles")
	}

	// The first branch, added later by mapping a new location, is an ordinary branch.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	loc := uuid.New()
	exec(t, ctx, tx, `INSERT INTO locations (id, group_id, code, name, address) SELECT $1, group_id, 'PATN', 'Patna', '{"state":"Bihar"}' FROM companies WHERE id = $2`,
		loc, res.CompanyID)
	if err := lockCompany(ctx, tx, res.CompanyID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := attach(ctx, tx, res.CompanyID, loc); err != nil {
		t.Fatal(err)
	}
	want(t, "first branch", kinds(t, ctx, tx, res.CompanyID), map[string]string{"PATN": "branch"})
	want(t, "head offices", heads(t, ctx, tx, res.CompanyID), 0)

	// The state and GSTIN are still checked without a head office.
	bad := setupInput()
	bad.State = "Jharkhand"
	if _, err := seed.Setup(ctx, pool, bad); err == nil || !strings.Contains(err.Error(), "starts with 20") {
		t.Fatalf("GSTIN of another state accepted: %v", err)
	}
}

// With an explicit yes the company gets exactly one head office, HO, at a new location.
func TestSetupHeadOfficeOnlyWhenChosen(t *testing.T) {
	pool := emptyDatabase(t)
	ctx := context.Background()
	in := setupInput()
	in.HeadOffice, in.City, in.HeadOfficeCode = true, "Patna", "hopt"
	res, err := seed.Setup(ctx, pool, in)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "result says head office", res.HeadOffice, true)
	var code, kind, name string
	if err := pool.QueryRow(ctx, `SELECT code, kind, name FROM branches WHERE company_id = $1`, res.CompanyID).Scan(&code, &kind, &name); err != nil {
		t.Fatal(err)
	}
	want(t, "head office", fmt.Sprint(code, " ", kind, " ", name), "HOPT head_office Head office, Patna")
	want(t, "one branch", count(t, pool, `SELECT count(*) FROM branches`), 1)

	// Round 2: the explicit choice is in the audit trail, written in the same transaction, with a
	// truthful setup origin, no user, no address or browser, and no secret.
	var branchID uuid.UUID
	var userID, ip, agent *string
	var details map[string]any
	var raw string
	if err := pool.QueryRow(ctx, `SELECT b.id, a.user_id::text, host(a.ip), a.user_agent, a.details, a.details::text
		  FROM audit_log a JOIN branches b ON b.id::text = a.entity_id
		 WHERE a.action = 'settings.branch_classification' AND a.entity = 'branch' AND a.company_id = $1 AND a.branch_id = b.id`, res.CompanyID).
		Scan(&branchID, &userID, &ip, &agent, &details, &raw); err != nil {
		t.Fatal(err)
	}
	want(t, "one designation event", count(t, pool, `SELECT count(*) FROM audit_log WHERE action = 'settings.branch_classification'`), 1)
	want(t, "no user, address or browser", userID == nil && ip == nil && agent == nil, true)
	want(t, "details", fmt.Sprint(details), fmt.Sprint(map[string]any{"branch": "Head office, Patna", "branchCode": "HOPT", "company": "Synthetic Traders",
		"how": seed.SetupHeadOfficeHow, "newKind": "head_office", "previousKind": nil, "source": "setup"}))
	for _, secret := range []string{"owner@example.com", res.TempPassword, "password"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("audit details hold %q", secret)
		}
	}

	// The review list names the setup origin truthfully; a head office with no record stays unknown.
	var setupGroup uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, res.CompanyID).Scan(&setupGroup); err != nil {
		t.Fatal(err)
	}
	oldCo := uuid.New()
	insertCompany(t, pool, oldCo, setupGroup, "OLDC", "Older company", uuid.Nil)
	oldLoc := uuid.New()
	poolExec(t, pool, `INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, 'OHOF', 'Older head office', '{}')`,
		oldLoc, setupGroup, oldCo)
	poolExec(t, pool, `INSERT INTO branches (id, company_id, location_id, code, name, kind, address)
		VALUES ($1, $2, $3, 'OHOF', 'Older head office', 'head_office', '{}')`,
		uuid.New(), oldCo, oldLoc)
	var group uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, res.CompanyID).Scan(&group); err != nil {
		t.Fatal(err)
	}
	rows, err := headOfficeRows(ctx, pool, group)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.Code] = fmt.Sprintf("%s|%s|%s|%v", r.Origin, r.SetHow, r.SetBy, r.SetAt != nil)
	}
	want(t, "review list", got, map[string]string{"HOPT": "setup|" + seed.SetupHeadOfficeHow + "||true", "OHOF": "unknown|||false"})
}

func TestHeadOfficeChoice(t *testing.T) {
	for in, w := range map[string][2]bool{"": {false, false}, "no": {false, true}, "N": {false, true}, " yes ": {true, true}, "Y": {true, true}} {
		c, a, err := seed.ParseHeadOfficeChoice(in)
		if err != nil || c != w[0] || a != w[1] {
			t.Fatalf("%q: got %v %v %v", in, c, a, err)
		}
	}
	if _, _, err := seed.ParseHeadOfficeChoice("Patna"); err == nil {
		t.Fatal("an address was taken as an answer")
	}
}
