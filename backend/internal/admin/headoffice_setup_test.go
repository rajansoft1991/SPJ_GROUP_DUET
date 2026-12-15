package admin

import (
	"context"
	"fmt"
	"net/url"
	"os"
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
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_setup_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	return seed.SetupInput{GroupCode: "SYN", GroupName: "Synthetic group", CompanyCode: "SYNT", LegalName: "Synthetic Traders",
		State: "Bihar", GSTIN: "10ABCDE1234F1Z5", Types: []string{"WHOLESALE"}, AdminEmail: "owner@example.com", AdminName: "Synthetic Owner"}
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
	want(t, "branches", count(t, pool, `SELECT count(*) FROM branches`), 0)
	want(t, "locations", count(t, pool, `SELECT count(*) FROM locations`), 0)
	want(t, "company", count(t, pool, `SELECT count(*) FROM companies WHERE id = $1 AND tax_id = '10ABCDE1234F1Z5'`, res.CompanyID), 1)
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
	exec(t, ctx, tx, `INSERT INTO locations (id, group_id, code, name, address) SELECT $1, group_id, 'PAT', 'Patna', '{"state":"Bihar"}' FROM companies WHERE id = $2`,
		loc, res.CompanyID)
	if err := lockCompany(ctx, tx, res.CompanyID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := attach(ctx, tx, res.CompanyID, loc); err != nil {
		t.Fatal(err)
	}
	want(t, "first branch", kinds(t, ctx, tx, res.CompanyID), map[string]string{"PAT": "branch"})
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
	in.HeadOffice, in.City = true, "Patna"
	res, err := seed.Setup(ctx, pool, in)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "result says head office", res.HeadOffice, true)
	var code, kind, name string
	if err := pool.QueryRow(ctx, `SELECT code, kind, name FROM branches WHERE company_id = $1`, res.CompanyID).Scan(&code, &kind, &name); err != nil {
		t.Fatal(err)
	}
	want(t, "head office", fmt.Sprint(code, " ", kind, " ", name), "HO head_office Head office, Patna")
	want(t, "one branch", count(t, pool, `SELECT count(*) FROM branches`), 1)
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
