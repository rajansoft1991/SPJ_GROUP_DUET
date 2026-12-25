package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	spjdb "spjerp/internal/db"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF47CompanyLocations is the F47 and WA-07 proof: G7 company-owned locations, independent
// edits at one address, upgrade and restore on a clone, and restricted-role RLS.
func TestF47CompanyLocations(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f47_locations_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F47 locations"}); err != nil {
		t.Fatal(err)
	}
	if err := spjdb.MigrateTo(dbURL, 67); err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g1, g2 := uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'G7A1', 'Synthetic G7'), ($2, 'G7B1', 'Synthetic other')`, g1, g2)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g1)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GOODS_TRADER', 'Goods trader')`, typ, sub)
	coA, coB, coC := uuid.New(), uuid.New(), uuid.New()
	insertCompany(t, pool, coA, g1, "COMA", "Company A", typ)
	insertCompany(t, pool, coB, g1, "COMB", "Company B", typ)
	cat2, sub2, typ2 := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat2, g2)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, sub2, cat2)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GOODS_TRADER', 'Goods trader')`, typ2, sub2)
	insertCompany(t, pool, coC, g2, "COMC", "Company C", typ2)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT c.id, m.id, true FROM companies c CROSS JOIN modules m WHERE m.code = 'admin' AND c.id IN ($1, $2, $3)`, coA, coB, coC)

	shared, locC := uuid.New(), uuid.New()
	brA, brB, brC := uuid.New(), uuid.New(), uuid.New()
	addr := `{"line1":"1 Main Road","city":"Ranchi","state":"Jharkhand"}`
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'RNC1', 'Ranchi', $3::jsonb)`, shared, g1, addr)
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'RNC1', 'Ranchi', $3::jsonb)`, locC, g2, addr)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES
		($1, $2, $3, 'RNC1', 'Ranchi', 'branch', $4::jsonb),
		($5, $6, $3, 'RNC1', 'Ranchi', 'branch', $4::jsonb),
		($7, $8, $9, 'RNC1', 'Ranchi', 'branch', $4::jsonb)`,
		brA, coA, shared, addr, brB, coB, brC, coC, locC)

	if err := spjdb.Migrate(dbURL); err != nil {
		t.Fatal(err)
	}

	var aLoc, bLoc uuid.UUID
	var aOwner, bOwner uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT b.location_id, l.company_id FROM branches b JOIN locations l ON l.id = b.location_id WHERE b.id = $1`, brA).Scan(&aLoc, &aOwner); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT b.location_id, l.company_id FROM branches b JOIN locations l ON l.id = b.location_id WHERE b.id = $1`, brB).Scan(&bLoc, &bOwner); err != nil {
		t.Fatal(err)
	}
	if aLoc == bLoc || aOwner != coA || bOwner != coB {
		t.Fatalf("upgrade did not split the shared location: A %s/%s B %s/%s", aLoc, aOwner, bLoc, bOwner)
	}
	var retired int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM locations WHERE id = $1 AND retired_at IS NOT NULL AND company_id IS NULL`, shared).Scan(&retired); err != nil || retired != 1 {
		t.Fatalf("shared original not kept as history: %d %v", retired, err)
	}
	var branchIDs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM branches WHERE id IN ($1, $2, $3)`, brA, brB, brC).Scan(&branchIDs); err != nil || branchIDs != 3 {
		t.Fatalf("branch ids changed: %d %v", branchIDs, err)
	}

	pool.Close()
	clone := name + "_clone"
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+clone+" TEMPLATE "+name); err != nil {
		t.Fatal(err)
	}
	defer adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+clone+" WITH (FORCE)")
	cu, _ := url.Parse(dbURL)
	cu.Path = "/" + clone
	if err := spjdb.MigrateTo(cu.String(), 67); err != nil {
		t.Fatal(err)
	}
	if err := spjdb.Migrate(cu.String()); err != nil {
		t.Fatal(err)
	}
	clonePool, err := pgxpool.New(ctx, cu.String())
	if err != nil {
		t.Fatal(err)
	}
	var cloneOwned int
	if err := clonePool.QueryRow(ctx, `SELECT count(*) FROM locations WHERE company_id IS NOT NULL`).Scan(&cloneOwned); err != nil || cloneOwned < 2 {
		clonePool.Close()
		t.Fatalf("repeat upgrade on clone: owned %d %v", cloneOwned, err)
	}
	clonePool.Close()
	pool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	hash, err := auth.HashPassword("Synthetic-F47-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'f47.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f47-locations-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "f47.super@example.invalid", "password": "Synthetic-F47-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, body)
	}
	edit := map[string]any{"name": "Ranchi Depot", "kind": "branch",
		"address": map[string]string{"line1": "9 Depot Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834002"}}
	if st, b := call(t, cl, ts.URL, "PUT", fmt.Sprintf("/c/%s/admin/branches/%s", coA, brA), edit, nil); st != 204 {
		t.Fatalf("edit A: %d %s", st, b)
	}
	var aName, bName, aAddr, bAddr string
	var bActive bool
	if err := pool.QueryRow(ctx, `SELECT name, address::text FROM branches WHERE id = $1`, brA).Scan(&aName, &aAddr); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT name, address::text, is_active FROM branches WHERE id = $1`, brB).Scan(&bName, &bAddr, &bActive); err != nil {
		t.Fatal(err)
	}
	if aName != "Ranchi Depot" || !strings.Contains(aAddr, "9 Depot Road") {
		t.Fatalf("company A edit missing: %s %s", aName, aAddr)
	}
	if bName != "Ranchi" || strings.Contains(bAddr, "9 Depot Road") || !bActive {
		t.Fatalf("company B changed with A: %s %s active=%v", bName, bAddr, bActive)
	}
	closeB := map[string]any{"name": "Ranchi", "kind": "branch", "isActive": false,
		"address": map[string]string{"line1": "1 Main Road", "city": "Ranchi", "state": "Jharkhand"}}
	if st, b := call(t, cl, ts.URL, "PUT", fmt.Sprintf("/c/%s/admin/branches/%s", coB, brB), closeB, nil); st != 204 {
		t.Fatalf("close B: %d %s", st, b)
	}
	var aActive bool
	if err := pool.QueryRow(ctx, `SELECT is_active FROM branches WHERE id = $1`, brA).Scan(&aActive); err != nil || !aActive {
		t.Fatalf("closing B closed A: %v %v", aActive, err)
	}

	// WA-07: restricted role, two companies, second group, missing scope, pooled reuse.
	asApp := func(companyIDs string, fn func(pgx.Tx)) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('app.company_ids', $1, true)`, companyIDs); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SET LOCAL ROLE erp_app`); err != nil {
			t.Fatal(err)
		}
		fn(tx)
	}
	count := func(tx pgx.Tx, q string, args ...any) int {
		t.Helper()
		var n int
		if err := tx.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	asApp("{"+coA.String()+"}", func(tx pgx.Tx) {
		if n := count(tx, `SELECT count(*) FROM locations WHERE company_id = $1`, coA); n == 0 {
			t.Fatal("company A cannot read its locations")
		}
		if n := count(tx, `SELECT count(*) FROM locations WHERE company_id = $1`, coB); n != 0 {
			t.Fatalf("company A saw company B locations: %d", n)
		}
		if n := count(tx, `SELECT count(*) FROM locations WHERE group_id = $1`, g2); n != 0 {
			t.Fatalf("company A saw the second group: %d", n)
		}
		if _, err := tx.Exec(ctx, `UPDATE locations SET name = 'A only' WHERE company_id = $1`, coA); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(ctx, `UPDATE locations SET name = 'stolen' WHERE company_id = $1`, coB)
		if err != nil {
			t.Fatal(err)
		}
		if tag.RowsAffected() != 0 {
			t.Fatal("company A updated company B")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'ZZZZ', 'Nope')`, uuid.New(), g1, coB); err == nil {
			t.Fatal("company A inserted a company B location")
		}
	})
	asApp("", func(tx pgx.Tx) {
		if n := count(tx, `SELECT count(*) FROM locations`); n != 0 {
			t.Fatalf("missing scope saw %d locations", n)
		}
	})
	asApp("{"+coB.String()+"}", func(tx pgx.Tx) {
		if n := count(tx, `SELECT count(*) FROM locations WHERE company_id = $1`, coA); n != 0 {
			t.Fatalf("pooled reuse leaked company A to B: %d", n)
		}
		if n := count(tx, `SELECT count(*) FROM locations WHERE company_id = $1`, coB); n == 0 {
			t.Fatal("company B cannot read its locations after reuse")
		}
	})
	asApp("{"+coC.String()+"}", func(tx pgx.Tx) {
		if n := count(tx, `SELECT count(*) FROM locations WHERE group_id = $1`, g1); n != 0 {
			t.Fatalf("second group saw first group: %d", n)
		}
	})

	// The serving login is erp_app, as in candidate-roles. Location writes must set WA-07 scope.
	appCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	appCfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, `SET ROLE erp_app`)
		return err
	}
	appPool, err := pgxpool.NewWithConfig(ctx, appCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer appPool.Close()
	appSrv, err := newServer(cfg, appPool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	appTS := httptest.NewServer(appSrv.router)
	defer appTS.Close()
	appJar, _ := cookiejar.New(nil)
	appCl := &http.Client{Jar: appJar}
	if st, body := call(t, appCl, appTS.URL, "POST", "/auth/login", map[string]string{"email": "f47.super@example.invalid", "password": "Synthetic-F47-Pass-1"}, nil); st != 200 {
		t.Fatalf("restricted login: %d %s", st, body)
	}
	branchAddr := map[string]string{"line1": "2 Depot Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}
	if st, b := call(t, appCl, appTS.URL, "POST", fmt.Sprintf("/c/%s/admin/branches", coA), map[string]any{
		"code": "F47A", "name": "Restricted branch", "kind": "branch", "address": branchAddr, "typeIds": []string{typ.String()},
	}, nil); st != 201 {
		t.Fatalf("restricted branch create: %d %s", st, b)
	}
	if st, b := call(t, appCl, appTS.URL, "POST", fmt.Sprintf("/c/%s/admin/group/locations", coA), map[string]any{
		"code": "F47L", "name": "Restricted location", "address": branchAddr, "companyIds": []string{coA.String()},
	}, nil); st != 201 {
		t.Fatalf("restricted group location: %d %s", st, b)
	}
	if st, b := call(t, appCl, appTS.URL, "POST", fmt.Sprintf("/c/%s/admin/group/companies/%s/branches", coA, coA), map[string]any{
		"code": "F47B", "name": "Restricted group branch", "kind": "branch", "address": branchAddr, "typeIds": []string{typ.String()},
	}, nil); st != 201 {
		t.Fatalf("restricted group branch: %d %s", st, b)
	}
}
