package db

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"spjerp/internal/testdb"
)

// TestMakerPackRollbackKeepsTwoPackBalances refuses a destructive 00103 down migration when two
// pack balances exist, and restores both from the backup taken before that migration.
func TestMakerPackRollbackKeepsTwoPackBalances(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "maker_pack_rb_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := MigrateTo(u.String(), 102); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	group, company, branch, item, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	loc := uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'MPRB', 'Maker pack rollback')`, group)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'maker.pack.rollback@example.invalid', 'Synthetic rollback', 'x')`, user)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start) VALUES ($1, $2, 'MPRC', 'Maker pack rollback', 'Maker pack', 'INR', 4)`, []any{company, group}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, 'RLB1', 'Rollback branch', '{"state":"Maharashtra"}')`, loc, group, company)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'RLB1', 'Rollback branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc)
	must(`INSERT INTO items (id, company_id, code, name, unit, hsn_code, gst_rate) VALUES ($1, $2, 'SEEDR', 'Synthetic seed', 'KGS', '1209', 0)`, item, company)
	must(`INSERT INTO pack_buckets (company_id, branch_id, item_id, packed_packs, loose_qty, pack_size, pack_unit, base_unit)
		VALUES ($1, $2, $3, 3, 0.5, 0.5, 'GMS', 'KGS')`, company, branch, item)
	pool.Close()

	dump := t.TempDir() + "/before-00103.dump"
	cmd := exec.Command("pg_dump", "--format=custom", "--file="+dump, u.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("backup: %v\n%s", err, out)
	}

	if err := Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err = pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	makerA, makerB, packA, packB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must = func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO manufacturers (id, group_id, code, name) VALUES ($1, $3, 'MKA', 'Maker A'), ($2, $3, 'MKB', 'Maker B')`, makerA, makerB, group)
	must(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code) VALUES
		($1, $3, 'PKT500', 'Packet 500 g', 'Packet', 500, 'GMS'), ($2, $3, 'BAG1', 'Bag 1 kg', 'Bag', 1, 'KGS')`, packA, packB, group)
	must(`DELETE FROM pack_buckets WHERE item_id = $1`, item)
	must(`INSERT INTO pack_buckets (company_id, branch_id, item_id, packed_packs, loose_qty, pack_size, pack_unit, base_unit, manufacturer_id, packing_size_id)
		VALUES ($1, $2, $3, 2, 1, 0.5, 'GMS', 'KGS', $4, $5),
		       ($1, $2, $3, 1, 0, 1, 'KGS', 'KGS', $6, $7)`, company, branch, item, makerA, packA, makerB, packB)
	pool.Close()

	sqlDB, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(sqlDB, "migrations", 102); err == nil || !strings.Contains(err.Error(), "preserve manufacturer and pack stock") {
		sqlDB.Close()
		t.Fatalf("destructive rollback: %v", err)
	}
	sqlDB.Close()

	pool, err = pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pack_buckets WHERE item_id = $1`, item).Scan(&n); err != nil || n != 2 {
		t.Fatalf("pack balances after refused rollback: %d %v", n, err)
	}
	var packedA, packedB string
	if err := pool.QueryRow(ctx, `SELECT trim_scale(packed_packs)::text FROM pack_buckets WHERE item_id = $1 AND manufacturer_id = $2`, item, makerA).Scan(&packedA); err != nil || packedA != "2" {
		t.Fatalf("maker A packed %s %v", packedA, err)
	}
	if err := pool.QueryRow(ctx, `SELECT trim_scale(packed_packs)::text FROM pack_buckets WHERE item_id = $1 AND manufacturer_id = $2`, item, makerB).Scan(&packedB); err != nil || packedB != "1" {
		t.Fatalf("maker B packed %s %v", packedB, err)
	}
	var version int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil || version != 103 {
		t.Fatalf("schema after refused rollback: %d %v", version, err)
	}
	pool.Close()

	restored := name + "_restore"
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+restored); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+restored+" WITH (FORCE)") })
	ru, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	ru.Path = "/" + restored
	restore := exec.Command("pg_restore", "--no-owner", "--dbname="+ru.String(), dump)
	restore.Env = os.Environ()
	if out, err := restore.CombinedOutput(); err != nil {
		t.Fatalf("restore: %v\n%s", err, out)
	}
	rp, err := pgxpool.New(ctx, ru.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rp.Close()
	if err := rp.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil || version != 102 {
		t.Fatalf("restored schema %d %v", version, err)
	}
	var packed, loose string
	if err := rp.QueryRow(ctx, `SELECT trim_scale(packed_packs)::text, trim_scale(loose_qty)::text FROM pack_buckets WHERE item_id = $1`, item).Scan(&packed, &loose); err != nil || packed != "3" || loose != "0.5" {
		t.Fatalf("restored pack bucket %s %s %v", packed, loose, err)
	}
	var cols int
	if err := rp.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'pack_buckets' AND column_name = 'manufacturer_id'`).Scan(&cols); err != nil || cols != 0 {
		t.Fatalf("restored schema still has manufacturer pack columns: %d %v", cols, err)
	}
}
