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

// GEO-01 migration order: clean install, upgrade from main (104), and a later Common migration
// numbered below 109 is applied rather than skipped. 00108 is not required.
func TestGeo01MigrationOrder(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()

	clean := openBaselineDB(t, ctx, admin, "geo01clean")
	if err := Migrate(clean.url); err != nil {
		t.Fatal(err)
	}
	assertApplied(t, ctx, clean.url, latestMigration(t))

	fromMain := openBaselineDB(t, ctx, admin, "geo01main")
	if err := MigrateTo(fromMain.url, 104); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(fromMain.url); err != nil {
		t.Fatal(err)
	}
	assertApplied(t, ctx, fromMain.url, latestMigration(t))

	// Common lands after GEO-01: the database is already at 109, then 00105 appears.
	later := openBaselineDB(t, ctx, admin, "geo01later")
	if err := Migrate(later.url); err != nil {
		t.Fatal(err)
	}
	dir := overlayMigrations(t, map[string]string{
		"00105_common_standin.sql": "-- +goose Up\nCREATE TABLE geo_order_probe (id int);\n-- +goose Down\nDROP TABLE geo_order_probe;\n",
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
		t.Fatalf("later Common migration was not applied: %v %v", probe, err)
	}
	var has105, has108 bool
	if err := sqlDB.QueryRow(`SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = 105 AND is_applied),
		EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = 108 AND is_applied)`).Scan(&has105, &has108); err != nil {
		t.Fatal(err)
	}
	if !has105 || has108 {
		t.Fatalf("applied 105=%v 108=%v", has105, has108)
	}

	// Common lands first: 104, then 105-107, then 109. 108 stays absent.
	first := openBaselineDB(t, ctx, admin, "geo01first")
	dir = overlayMigrations(t, map[string]string{
		"00105_common_standin.sql": "-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 1;\n",
		"00106_common_standin.sql": "-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 1;\n",
		"00107_common_standin.sql": "-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 1;\n",
	})
	sqlDB2, err := sql.Open("pgx", first.url)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB2.Close()
	if err := goose.Up(sqlDB2, dir); err != nil {
		t.Fatal(err)
	}
	var max int64
	if err := sqlDB2.QueryRow(`SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&max); err != nil || max != 109 {
		t.Fatalf("common first ended at %d %v", max, err)
	}
	var n int
	if err := sqlDB2.QueryRow(`SELECT count(*) FROM goose_db_version WHERE version_id IN (105, 106, 107, 109) AND is_applied`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("common first applied %d of 105-107 and 109: %v", n, err)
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
