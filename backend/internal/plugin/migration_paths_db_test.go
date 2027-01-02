package plugin_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/plugin"
	"spjerp/internal/testdb"
)

func TestMigrationPathsOnSeparateDatabases(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()

	fresh := disposableURL(t, base, "spj_mig_fresh_test")
	if err := db.Migrate(fresh); err != nil {
		t.Fatal(err)
	}
	assertHead(t, fresh)
	if err := db.Migrate(fresh); err != nil {
		t.Fatalf("re-run: %v", err)
	}

	upgrade := disposableURL(t, base, "spj_mig_115_test")
	if err := db.MigrateTo(upgrade, 115); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(upgrade); err != nil {
		t.Fatal(err)
	}
	assertHead(t, upgrade)

	unknown := disposableURL(t, base, "spj_mig_unknown_test")
	if err := db.MigrateTo(unknown, 112); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, unknown)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (113, true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO migration_checksums (version_id, filename, sha256) VALUES (113, '00113_plugin_registry_business.sql', repeat('b', 64))`); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	files, err := db.MigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	_, err = plugin.PlanLegacyDemo(ctx, unknown, toBuild(files))
	if err == nil || !strings.Contains(err.Error(), "unknown plug-in registry") {
		t.Fatalf("unknown checksum: %v", err)
	}
	pool, err = pgxpool.New(ctx, unknown)
	if err != nil {
		t.Fatal(err)
	}
	var channel bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('company_channel_settings') IS NOT NULL`).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if channel {
		t.Fatal("unknown checksum changed the schema")
	}

	adopt := disposableURL(t, base, "spj_mig_duet_test")
	if err := db.MigrateTo(adopt, 112); err != nil {
		t.Fatal(err)
	}
	pool, err = pgxpool.New(ctx, adopt)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile("testdata/duet_00113_plugin_registry_business.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, gooseUp(string(body))); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (113, true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO migration_checksums (version_id, filename, sha256) VALUES (113, $1, $2)`, duetBusinessRegistry, duetBusinessSum); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	plan, err := plugin.PlanLegacyDemo(ctx, adopt, toBuild(files))
	if err != nil || plan == nil || plan.Filename != duetBusinessRegistry {
		t.Fatalf("duet adoption plan: %+v %v", plan, err)
	}
	if _, err := plugin.AdoptLegacyDemo(ctx, adopt, *plan); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(adopt); err != nil {
		t.Fatal(err)
	}
	assertHead(t, adopt)
}

func assertHead(t *testing.T, raw string) {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var channel, alt, search, sources, checkGone bool
	if err := pool.QueryRow(ctx, `SELECT
		to_regclass('company_channel_settings') IS NOT NULL,
		EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'items' AND column_name = 'alt_unit'),
		EXISTS (SELECT 1 FROM pg_proc WHERE proname = 'search_match'),
		to_regclass('journal_sources') IS NOT NULL,
		NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'journal_entries_source_check')`).Scan(&channel, &alt, &search, &sources, &checkGone); err != nil {
		t.Fatal(err)
	}
	if !channel || !alt || !search || !sources || !checkGone {
		t.Fatalf("head schema channel %v alt %v search %v sources %v check gone %v", channel, alt, search, sources, checkGone)
	}
	var name string
	if err := pool.QueryRow(ctx, `SELECT filename FROM migration_checksums WHERE version_id = 113`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "00113_channel_settings.sql" {
		t.Fatalf("version 113 is %s", name)
	}
}

func disposableURL(t *testing.T, base, name string) string {
	t.Helper()
	admin, err := pgx.Connect(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	if _, err := admin.Exec(context.Background(), `DROP DATABASE IF EXISTS `+name); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(context.Background(), `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), base)
		if err != nil {
			return
		}
		defer c.Close(context.Background())
		_, _ = c.Exec(context.Background(), `DROP DATABASE IF EXISTS `+name)
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	raw := u.String()
	if err := testdb.Check(raw); err != nil {
		t.Fatal(err)
	}
	_ = fmt.Sprintf("%s", raw)
	return raw
}
