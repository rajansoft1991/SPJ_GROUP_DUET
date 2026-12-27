package db

import (
	"context"
	"testing"

	"spjerp/internal/testdb"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Merged #118 ends at schema 89. This upgrade adds the party legacy key lookup and keeps 00089.
func TestUpgradeFromMerged118(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	db := openBaselineDB(t, ctx, admin, "party118")
	if err := MigrateTo(db.url, 89); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, db.url)
	if err != nil {
		t.Fatal(err)
	}
	var before int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&before); err != nil || before != 89 {
		pool.Close()
		t.Fatalf("schema before upgrade %d %v", before, err)
	}
	var gstAttr bool
	if err := pool.QueryRow(ctx, `SELECT to_regprocedure('gst_attribution(uuid,date,date)') IS NOT NULL`).Scan(&gstAttr); err != nil || !gstAttr {
		pool.Close()
		t.Fatalf("00089 gst_attribution missing before upgrade: %v %v", gstAttr, err)
	}
	pool.Close()
	if err := Migrate(db.url); err != nil {
		t.Fatal(err)
	}
	pool, err = pgxpool.New(ctx, db.url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var after int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&after); err != nil || after < 97 { // Duet #121 adds 00098-00102 after 00097
		t.Fatalf("schema after upgrade %d %v", after, err)
	}
	var challans bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('delivery_challans') IS NOT NULL`).Scan(&challans); err != nil || !challans {
		t.Fatalf("delivery challans missing after upgrade: %v %v", challans, err)
	}
	var pairs bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('intercompany_pairs') IS NOT NULL`).Scan(&pairs); err != nil || !pairs {
		t.Fatalf("intercompany pairs missing after upgrade: %v %v", pairs, err)
	}
	var packs bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('pack_conversions') IS NOT NULL`).Scan(&packs); err != nil || !packs {
		t.Fatalf("pack conversions missing after upgrade: %v %v", packs, err)
	}
	var files bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('identity_attachments') IS NOT NULL`).Scan(&files); err != nil || !files {
		t.Fatalf("identity attachments missing after upgrade: %v %v", files, err)
	}
	var events bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('payment_allocation_events') IS NOT NULL`).Scan(&events); err != nil || !events {
		t.Fatalf("allocation events missing after upgrade: %v %v", events, err)
	}
	var catsOn bool
	if err := pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM companies WHERE NOT accounting_vouchers_enabled OR NOT inventory_vouchers_enabled OR NOT adjustment_entries_enabled)`).Scan(&catsOn); err != nil || !catsOn {
		t.Fatalf("voucher categories must stay enabled on upgrade: %v %v", catsOn, err)
	}
	var flagsOff bool
	if err := pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM companies WHERE allow_negative_stock) AND NOT EXISTS (SELECT 1 FROM branches WHERE allow_negative_stock)`).Scan(&flagsOff); err != nil || !flagsOff {
		t.Fatalf("negative stock flags must stay No on upgrade: %v %v", flagsOff, err)
	}
	var looseDefault string
	if err := pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns WHERE table_name = 'products' AND column_name = 'allow_loose_sale'`).Scan(&looseDefault); err != nil || looseDefault != "false" {
		t.Fatalf("new products must start with Allow Loose Sale No: %q %v", looseDefault, err)
	}
	var keptLoose bool
	if err := pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM products WHERE NOT allow_loose_sale)`).Scan(&keptLoose); err != nil || !keptLoose {
		t.Fatalf("products that already existed must keep Allow Loose Sale Yes: %v %v", keptLoose, err)
	}
	var lookup, stillGST bool
	if err := pool.QueryRow(ctx, `SELECT to_regprocedure('party_legacy_request_keys(uuid,uuid)') IS NOT NULL`).Scan(&lookup); err != nil || !lookup {
		t.Fatalf("party legacy lookup missing: %v %v", lookup, err)
	}
	if err := pool.QueryRow(ctx, `SELECT to_regprocedure('gst_attribution(uuid,date,date)') IS NOT NULL`).Scan(&stillGST); err != nil || !stillGST {
		t.Fatalf("gst_attribution lost on upgrade: %v %v", stillGST, err)
	}
}
