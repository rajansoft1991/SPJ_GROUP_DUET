package seed

// CODE-LOCK-01 correction round 1: the demo seed tops up only an organisation it can prove is the
// demo. Every case runs on a fresh disposable database made for this test, with synthetic data
// only. A group whose code merely matches the demo code (SPJG, or SPJ from an older setup), and a
// second group next to a genuine demo, must get no user, grant, role, unit, master or document
// from the demo seed, and the genuine demo (new or made before B04) is still topped up and stays
// the same on a rerun.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

func freshDemoDB(t *testing.T, tag string) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "demo_prov_" + tag + "_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), adminURL)
		if err == nil {
			c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
			c.Close(context.Background())
		}
	})
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pc, err := pgx.ParseConfig(u.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: u.String(), NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "demo provenance"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// orgFingerprint lists, for one group (or for the users table and the whole install when group is
// uuid.Nil), the rows the demo seed could add or change. The test connects as a superuser, so row
// policies do not hide rows.
func orgFingerprint(t *testing.T, pool *pgxpool.Pool, group uuid.UUID) map[string]string {
	t.Helper()
	ctx := context.Background()
	in := `(SELECT id FROM companies WHERE group_id = $1 OR $1 = '00000000-0000-0000-0000-000000000000')`
	grp := `(group_id = $1 OR $1 = '00000000-0000-0000-0000-000000000000')`
	queries := map[string]string{
		"users":            `SELECT count(*)::text || md5(coalesce(string_agg(email || is_super_admin::text, ',' ORDER BY email), '')) FROM users WHERE $1::uuid IS NOT NULL`,
		"roles":            `SELECT count(*)::text || md5(coalesce(string_agg(code, ',' ORDER BY code), '')) FROM roles WHERE ` + grp,
		"role_permissions": `SELECT count(*)::text FROM role_permissions WHERE role_id IN (SELECT id FROM roles WHERE ` + grp + `)`,
		"grants": `SELECT count(*)::text FROM role_assignments WHERE role_id IN (SELECT id FROM roles WHERE ` + grp + `)
			OR company_id IN ` + in + ` OR ` + grp + ` OR branch_id IN (SELECT id FROM branches WHERE company_id IN ` + in + `)`,
		"units":           `SELECT count(*)::text || md5(coalesce(string_agg(code, ',' ORDER BY code), '')) FROM units_of_measure WHERE ` + grp,
		"locations":       `SELECT count(*)::text || md5(coalesce(string_agg(code || name || coalesce(address::text, ''), ',' ORDER BY code, name), '')) FROM locations WHERE ` + grp,
		"branches":        `SELECT count(*)::text || md5(coalesce(string_agg(code || coalesce(address::text, ''), ',' ORDER BY code, coalesce(address::text, '')), '')) FROM branches WHERE company_id IN ` + in,
		"customers":       `SELECT count(*)::text FROM customers WHERE company_id IN ` + in,
		"suppliers":       `SELECT count(*)::text FROM suppliers WHERE company_id IN ` + in,
		"items":           `SELECT count(*)::text || md5(coalesce(string_agg(code || purchase_price::text, ',' ORDER BY code), '')) FROM items WHERE company_id IN ` + in,
		"stock_docs":      `SELECT count(*)::text FROM stock_docs WHERE company_id IN ` + in,
		"boms":            `SELECT count(*)::text FROM boms WHERE company_id IN ` + in,
		"pos_sessions":    `SELECT count(*)::text FROM pos_sessions WHERE company_id IN ` + in,
		"journal_entries": `SELECT count(*)::text FROM journal_entries WHERE company_id IN ` + in,
		"accounts":        `SELECT count(*)::text FROM accounts WHERE company_id IN ` + in,
		"sales_invoices":  `SELECT count(*)::text FROM sales_invoices WHERE company_id IN ` + in,
	}
	out := map[string]string{}
	for k, q := range queries {
		var s string
		if err := pool.QueryRow(ctx, q, group).Scan(&s); err != nil {
			t.Fatalf("fingerprint %s: %v", k, err)
		}
		out[k] = s
	}
	return out
}

func sameFingerprint(t *testing.T, label string, before, after map[string]string) {
	t.Helper()
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s: %s changed: %s -> %s", label, k, v, after[k])
		}
	}
}

func setupOrg(t *testing.T, pool *pgxpool.Pool, group string) {
	t.Helper()
	in := SetupInput{GroupCode: group, GroupName: "Synthetic " + group, CompanyCode: "SPJT", LegalName: "Synthetic Traders",
		State: "Jharkhand", Types: []string{"WHOLESALE"}, AdminEmail: "owner." + strings.ToLower(group) + "@example.invalid", AdminName: "Synthetic owner",
		HeadOffice: true, City: "Ranchi", HeadOfficeCode: "HOMB"}
	if _, err := Setup(context.Background(), pool, in); err != nil {
		t.Fatal(err)
	}
}

func groupID(t *testing.T, pool *pgxpool.Pool, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT id FROM company_groups WHERE code = $1`, code).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// legacyLook turns this database's demo into the shape a demo seeded before B04 has: group code
// SPJ, branch and location codes such as HO, and no demo installation record. The code rules are
// switched off only on this disposable database while it does so.
func legacyLook(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	tables := []string{"company_groups", "branches", "locations"}
	for _, tb := range tables {
		if _, err := pool.Exec(ctx, "ALTER TABLE "+tb+" DISABLE TRIGGER code_locked"); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`UPDATE company_groups SET code = 'SPJ' WHERE code = $1`, demoGroupCode)
	for k, v := range demoBranchCode {
		co, short, _ := strings.Cut(k, "/")
		exec(`UPDATE branches b SET code = $3 FROM companies c WHERE c.id = b.company_id AND c.code = $1 AND b.code = $2`, co, v, short)
		exec(`UPDATE locations SET code = $2 WHERE code = $1`, v, short)
	}
	exec(`DELETE FROM demo_installations`)
	for _, tb := range tables {
		if _, err := pool.Exec(ctx, "ALTER TABLE "+tb+" ENABLE TRIGGER code_locked"); err != nil {
			t.Fatal(err)
		}
	}
}

// dropSome removes what a later demo version added, so a top-up has something to add back.
func dropSome(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`DELETE FROM role_assignments WHERE user_id IN (SELECT id FROM users WHERE email IN ('cashier@spj.local', 'storemanager@spj.local'))`,
		`DELETE FROM users WHERE email IN ('cashier@spj.local', 'storemanager@spj.local')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
}

func TestDemoTopUpNeedsProvenance(t *testing.T) {
	ctx := context.Background()

	t.Run("a normal group with the demo code SPJG gets nothing", func(t *testing.T) {
		pool := freshDemoDB(t, "spjg")
		setupOrg(t, pool, demoGroupCode)
		before := orgFingerprint(t, pool, uuid.Nil)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		sameFingerprint(t, "normal SPJG group", before, orgFingerprint(t, pool, uuid.Nil))
	})

	t.Run("a normal group made by an older setup with code SPJ gets nothing", func(t *testing.T) {
		pool := freshDemoDB(t, "spj")
		setupOrg(t, pool, "OLDS")
		if _, err := pool.Exec(ctx, `ALTER TABLE company_groups DISABLE TRIGGER code_locked`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE company_groups SET code = 'SPJ', name = 'SPJ Group'`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `ALTER TABLE company_groups ENABLE TRIGGER code_locked`); err != nil {
			t.Fatal(err)
		}
		before := orgFingerprint(t, pool, uuid.Nil)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		sameFingerprint(t, "normal SPJ group", before, orgFingerprint(t, pool, uuid.Nil))
	})

	t.Run("a new genuine demo is seeded, topped up after a loss, and the same on a rerun", func(t *testing.T) {
		pool := freshDemoDB(t, "new")
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		g := groupID(t, pool, demoGroupCode)
		var marked bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM demo_installations WHERE group_id = $1)`, g).Scan(&marked); err != nil || !marked {
			t.Fatalf("the new demo has no installation record: %v", err)
		}
		full := orgFingerprint(t, pool, g)
		fullUsers := orgFingerprint(t, pool, uuid.Nil)["users"]
		dropSome(t, pool)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if got := orgFingerprint(t, pool, uuid.Nil)["users"]; got != fullUsers {
			t.Errorf("the top-up did not add back the missing demo users: %s, want %s", got, fullUsers)
		}
		if got := orgFingerprint(t, pool, g)["grants"]; got != full["grants"] {
			t.Errorf("the top-up did not add back the missing grants: %s, want %s", got, full["grants"])
		}
		again := orgFingerprint(t, pool, g)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		sameFingerprint(t, "new demo rerun", again, orgFingerprint(t, pool, g))
	})

	t.Run("a demo seeded before B04 is still topped up and the same on a rerun", func(t *testing.T) {
		pool := freshDemoDB(t, "old")
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		legacyLook(t, pool)
		g := groupID(t, pool, "SPJ")
		fullUsers := orgFingerprint(t, pool, uuid.Nil)["users"]
		full := orgFingerprint(t, pool, g)
		dropSome(t, pool)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		if got := orgFingerprint(t, pool, uuid.Nil)["users"]; got != fullUsers {
			t.Errorf("the older demo was not topped up: users %s, want %s", got, fullUsers)
		}
		if got := orgFingerprint(t, pool, g)["grants"]; got != full["grants"] {
			t.Errorf("the older demo grants were not added back: %s, want %s", got, full["grants"])
		}
		var marked bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM demo_installations)`).Scan(&marked); err != nil || marked {
			t.Fatalf("the older demo got an installation record written (no backfill allowed): %v", err)
		}
		again := orgFingerprint(t, pool, g)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		sameFingerprint(t, "older demo rerun", again, orgFingerprint(t, pool, g))
	})

	t.Run("a second group next to a genuine demo gets nothing, even with demo-like codes", func(t *testing.T) {
		pool := freshDemoDB(t, "mixed")
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		demo := groupID(t, pool, demoGroupCode)
		// A second organisation with the demo's company and branch codes, made directly in SQL as an
		// administrator would through the screens (Setup refuses a second group).
		other := uuid.New()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		texec := func(q string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, q, args...); err != nil {
				t.Fatalf("%v\n%s", err, q)
			}
		}
		cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
		texec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'MIXG', 'Synthetic mixed group')`, other)
		// The demo's own classification codes, repeated under another group.
		texec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADING', 'Mixed trading')`, cat, other)
		texec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'RETAIL', 'Mixed retail')`, sub, cat)
		texec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'RETAIL', 'Mixed retail')`, typ, sub)
		for i, co := range []string{"SPJT", "SPJE", "SPJR"} {
			cid := uuid.New()
			texec(`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start) VALUES ($1, $2, $3, $4, $4, 'INR', 4)`,
				cid, other, co, fmt.Sprintf("Mixed company %d", i))
			texec(`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, cid, typ)
			loc := uuid.New()
			code := []string{"HOMB", "NSKP", "ANDH"}[i]
			texec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, other, code)
			texec(`INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, $4, $4, 'branch')`, uuid.New(), cid, loc, code)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		beforeOther := orgFingerprint(t, pool, other)
		beforeDemo := orgFingerprint(t, pool, demo)
		dropSome(t, pool)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		sameFingerprint(t, "second group", beforeOther, orgFingerprint(t, pool, other))
		if got := orgFingerprint(t, pool, demo)["grants"]; got != beforeDemo["grants"] {
			t.Errorf("the demo next to another group was not topped up: grants %s, want %s", got, beforeDemo["grants"])
		}
	})

	t.Run("two installation records are ambiguous: nothing is written", func(t *testing.T) {
		pool := freshDemoDB(t, "twomarks")
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		other := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO company_groups (id, code, name) VALUES ($1, 'TWOG', 'Synthetic second')`, other); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO demo_installations (group_id) VALUES ($1)`, other); err != nil {
			t.Fatal(err)
		}
		dropSome(t, pool)
		before := orgFingerprint(t, pool, uuid.Nil)
		if err := Demo(ctx, pool); err != nil {
			t.Fatal(err)
		}
		sameFingerprint(t, "two records", before, orgFingerprint(t, pool, uuid.Nil))
	})
}
