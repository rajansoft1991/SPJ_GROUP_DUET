package db

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"spjerp/internal/testdb"

	"github.com/pressly/goose/v3"
)

// GEO-01 migration order: clean install, upgrade from schema 104 and from current main (107),
// and a later migration numbered below 109 is applied rather than skipped. 00108 is not required.
func TestGeo01MigrationOrder(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()

	clean := openBaselineDB(t, ctx, admin, "geo01clean")
	if err := Migrate(clean.url); err != nil {
		t.Fatal(err)
	}
	assertApplied(t, ctx, clean.url, latestMigration(t))
	assertVersion(t, ctx, clean.url, 108, false)

	fromOldMain := openBaselineDB(t, ctx, admin, "geo01old")
	if err := MigrateTo(fromOldMain.url, 104); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(fromOldMain.url); err != nil {
		t.Fatal(err)
	}
	assertApplied(t, ctx, fromOldMain.url, latestMigration(t))

	// Current main is #124: schema 107, then 00109. 00108 stays absent.
	fromMain := openBaselineDB(t, ctx, admin, "geo01main")
	if err := MigrateTo(fromMain.url, 107); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(fromMain.url); err != nil {
		t.Fatal(err)
	}
	assertApplied(t, ctx, fromMain.url, latestMigration(t))
	assertVersion(t, ctx, fromMain.url, 108, false)

	// A lower version that appears after this database is already at 109 is applied, not skipped.
	later := openBaselineDB(t, ctx, admin, "geo01later")
	if err := Migrate(later.url); err != nil {
		t.Fatal(err)
	}
	dir := overlayMigrations(t, map[string]string{
		"00108_later_standin.sql": "-- +goose Up\nCREATE TABLE geo_order_probe (id int);\n-- +goose Down\nDROP TABLE geo_order_probe;\n",
	})
	sqlDB, err := sql.Open("pgx", later.url)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	goose.SetBaseFS(nil)
	if err := goose.Up(sqlDB, dir, goose.WithAllowMissing()); err != nil {
		t.Fatal(err)
	}
	var probe bool
	if err := sqlDB.QueryRow(`SELECT to_regclass('public.geo_order_probe') IS NOT NULL`).Scan(&probe); err != nil || !probe {
		t.Fatalf("later migration below 109 was not applied: %v %v", probe, err)
	}
	var has108 bool
	if err := sqlDB.QueryRow(`SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = 108 AND is_applied)`).Scan(&has108); err != nil || !has108 {
		t.Fatalf("applied 108=%v %v", has108, err)
	}
}

func assertApplied(t *testing.T, ctx context.Context, url string, want int64) {
	t.Helper()
	pool := openBaselinePool(t, ctx, url)
	defer pool.Close()
	var got int64
	if err := pool.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&got); err != nil || got != want {
		t.Fatalf("schema %d, want %d: %v", got, want, err)
	}
	versions, err := MigrationVersions()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range versions {
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = $1 AND is_applied)`, v).Scan(&ok); err != nil || !ok {
			t.Fatalf("migration %d was not applied", v)
		}
	}
}

func assertVersion(t *testing.T, ctx context.Context, url string, version int64, want bool) {
	t.Helper()
	pool := openBaselinePool(t, ctx, url)
	defer pool.Close()
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = $1 AND is_applied)`, version).Scan(&ok); err != nil || ok != want {
		t.Fatalf("migration %d applied=%v, want %v: %v", version, ok, want, err)
	}
}

func overlayMigrations(t *testing.T, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	err := fs.WalkDir(migrations, "migrations", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(migrations, path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, d.Name()), body, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range extra {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
