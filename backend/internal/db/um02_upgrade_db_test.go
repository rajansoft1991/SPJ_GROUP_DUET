package db

// UM-02: upgrade from migration 60 to 61 on a database that already holds units, items, a stock
// movement and packing sizes, then back to 60 and up again. Synthetic data in a scratch database.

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

func TestUM02UpgradeKeepsData(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_um02_up_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if err := goose.UpTo(sqlDB, "migrations", 60); err != nil {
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
			t.Fatal(err)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	group, company, typ, cat, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1,'UMUP','Upgrade group')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,'TRADE','Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,'WHOLE','Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,'WHOLESALE','Wholesale')`, typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
		VALUES ($1,$2,'UMUP','Upgrade','Upgrade','INR',4)`, company, group); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, company, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// The group renamed GMS and added PKT before UM-02; items and packs already use units.
	must(`UPDATE units_of_measure SET name = 'Gram packets' WHERE group_id = $1 AND code = 'GMS'`, group)
	must(`INSERT INTO units_of_measure (group_id, code, name, sort_order) VALUES ($1, 'PKT', 'Packets', 100)`, group)
	item := uuid.New()
	must(`INSERT INTO items (id, company_id, code, name, unit, hsn_code, gst_rate) VALUES ($1,$2,'CEM','Cement','KGS','2523',28)`, item, company)
	must(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code) VALUES ($1,$2,'BAG50','Bag 50 kg','Bag',50,'KGS')`, uuid.New(), group)
	must(`INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code) VALUES ($1,$2,'BAGT','Bag in tonnes','bag',0.05,'TON')`, uuid.New(), group)
	itemsBefore := count(`SELECT count(*) FROM items WHERE company_id = $1 AND unit = 'KGS'`, company)

	if err := goose.UpTo(sqlDB, "migrations", 61); err != nil {
		t.Fatal(err)
	}
	type row struct {
		dim    *string
		factor *string
	}
	unit := func(code string) row {
		t.Helper()
		var r row
		if err := pool.QueryRow(ctx, `SELECT dimension, trim_scale(base_factor)::text FROM units_of_measure WHERE group_id = $1 AND code = $2`,
			group, code).Scan(&r.dim, &r.factor); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := unit("KGS"); r.dim == nil || *r.dim != "mass" || *r.factor != "1" {
		t.Fatalf("KGS: %+v", r)
	}
	if r := unit("TON"); r.dim == nil || *r.factor != "1000" {
		t.Fatalf("TON: %+v", r)
	}
	for _, code := range []string{"GMS", "PKT", "PCS", "BAG", "BOX", "BTL", "PAC"} {
		if r := unit(code); r.dim != nil || r.factor != nil {
			t.Fatalf("%s should stay unknown: %+v", code, r)
		}
	}
	if n := count(`SELECT count(*) FROM units_of_measure WHERE group_id = $1 AND (decimals IS NOT NULL OR dimension_set_by IS NOT NULL)`, group); n != 0 {
		t.Fatalf("decimals or a person set by the upgrade: %d", n)
	}
	// Items and packs as they were, both equal packs kept.
	if n := count(`SELECT count(*) FROM items WHERE id = $1 AND unit = 'KGS'`, item); n != 1 || count(`SELECT count(*) FROM items WHERE company_id = $1 AND unit = 'KGS'`, company) != itemsBefore {
		t.Fatal("items changed")
	}
	if n := count(`SELECT count(*) FROM packing_sizes WHERE group_id = $1 AND ((code = 'BAG50' AND quantity = 50) OR (code = 'BAGT' AND quantity = 0.05))`, group); n != 2 {
		t.Fatalf("packs: %d", n)
	}
	// A group made after the upgrade gets the standard definitions.
	g2 := uuid.New()
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1,'UMU2','Second group')`, g2)
	if n := count(`SELECT count(*) FROM units_of_measure WHERE group_id = $1 AND dimension IS NOT NULL`, g2); n != 12 {
		t.Fatalf("new group definitions: %d", n)
	}
	// Back to 60 and up again: the data stays, the definitions come back.
	if err := goose.DownTo(sqlDB, "migrations", 60); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'units_of_measure' AND column_name = 'dimension'`); n != 0 {
		t.Fatal("dimension column left after rollback")
	}
	if n := count(`SELECT count(*) FROM packing_sizes WHERE group_id = $1`, group); n != 2 {
		t.Fatalf("packs after rollback: %d", n)
	}
	if err := goose.UpTo(sqlDB, "migrations", 61); err != nil {
		t.Fatal(err)
	}
	if r := unit("KGS"); r.dim == nil || *r.dim != "mass" {
		t.Fatalf("KGS after up again: %+v", r)
	}
}
