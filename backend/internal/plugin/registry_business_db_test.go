package plugin_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/plugin"
	"spjerp/internal/testdb"
)

const duetBusinessRegistry = "00113_plugin_registry_business.sql"
const duetBusinessSum = "d35f4200c0c118cc011136a11c65629349ac939a2c0d93628a1fc1368ad7b624"

func TestBusinessRegistryMigration(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var requested, branches, checks bool
	if err := pool.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'plugin_installs' AND column_name = 'requested_by'),
		to_regclass('plugin_branches') IS NOT NULL,
		to_regclass('plugin_backup_checks') IS NOT NULL`).Scan(&requested, &branches, &checks); err != nil {
		t.Fatal(err)
	}
	if !requested || !branches || !checks {
		t.Fatalf("business registry missing: requested_by %v branches %v checks %v", requested, branches, checks)
	}
	files, err := db.MigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	adopt, err := plugin.PlanLegacyDemo(ctx, url, toBuild(files))
	if err != nil {
		t.Fatal(err)
	}
	if adopt != nil {
		t.Fatalf("this build's own registry was planned for adoption: %+v", adopt)
	}
}

func TestDuetBusinessRegistryAdoptsTo00116(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	if err := db.MigrateTo(url, 112); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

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

	files, err := db.MigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	adopt, err := plugin.PlanLegacyDemo(ctx, url, toBuild(files))
	if err != nil {
		t.Fatal(err)
	}
	if adopt == nil || adopt.Version != 113 || adopt.Filename != duetBusinessRegistry {
		t.Fatalf("adoption = %+v", adopt)
	}
	moved, err := plugin.AdoptLegacyDemo(ctx, url, *adopt)
	if err != nil || !moved {
		t.Fatalf("adopt moved %v err %v", moved, err)
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	var archived int
	var still113 bool
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM migration_history_archive WHERE version_id = 113 AND filename = $1`, duetBusinessRegistry).Scan(&archived); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM migration_checksums WHERE version_id = 113)`).Scan(&still113); err != nil {
		t.Fatal(err)
	}
	if archived != 1 || still113 {
		t.Fatalf("archive %d checksum still at 113 %v", archived, still113)
	}
	var branches bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('plugin_branches') IS NOT NULL`).Scan(&branches); err != nil {
		t.Fatal(err)
	}
	if !branches {
		t.Fatal("branch switches were lost")
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM migration_checksums WHERE version_id = 113`)
		_, _ = pool.Exec(context.Background(), `DELETE FROM goose_db_version WHERE version_id = 113`)
	})
}

func TestUnknownBusinessRegistryStops(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	if err := db.MigrateTo(url, 112); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (113, true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO migration_checksums (version_id, filename, sha256) VALUES (113, $1, repeat('a', 64))`, duetBusinessRegistry); err != nil {
		t.Fatal(err)
	}
	files, err := db.MigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	_, err = plugin.PlanLegacyDemo(ctx, url, toBuild(files))
	if err == nil || !strings.Contains(err.Error(), "unknown plug-in registry") {
		t.Fatalf("unknown registry was not refused: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM migration_checksums WHERE version_id = 113`)
		_, _ = pool.Exec(context.Background(), `DELETE FROM goose_db_version WHERE version_id = 113`)
		_ = db.Migrate(url)
	})
}

func toBuild(files []db.MigrationFile) []plugin.BuildMigration {
	out := make([]plugin.BuildMigration, len(files))
	for i, f := range files {
		out[i] = plugin.BuildMigration{Version: f.Version, Filename: f.Filename, SHA256: f.SHA256}
	}
	return out
}

func gooseUp(sql string) string {
	var b strings.Builder
	up := true
	for _, line := range strings.Split(sql, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "-- +goose Down" {
			up = false
			continue
		}
		if strings.HasPrefix(trim, "-- +goose") {
			continue
		}
		if up {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
