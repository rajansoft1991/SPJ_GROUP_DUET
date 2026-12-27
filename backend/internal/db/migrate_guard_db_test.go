package db

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"spjerp/internal/testdb"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestF37MigrationGuard(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	latest := latestMigration(t)
	all, err := MigrationVersions() // a gap in the numbers is allowed while another migration is unmerged
	if err != nil {
		t.Fatal(err)
	}
	count := len(all)

	edited := openBaselineDB(t, ctx, admin, "f37edit")
	if err := Migrate(edited.url); err != nil {
		t.Fatal(err)
	}
	pool := openBaselinePool(t, ctx, edited.url)
	if _, err := pool.Exec(ctx, `UPDATE migration_checksums SET sha256 = repeat('a', 64) WHERE version_id = 1`); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	pool.Close()
	if err := Migrate(edited.url); err == nil {
		t.Fatal("edited migration history was accepted")
	}

	pair := openBaselineDB(t, ctx, admin, "f37pair")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- Migrate(pair.url)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	pool = openBaselinePool(t, ctx, pair.url)
	var versions, checksums int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM goose_db_version WHERE is_applied AND version_id > 0`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM migration_checksums`).Scan(&checksums); err != nil {
		t.Fatal(err)
	}
	var schema int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if schema != latest || versions != count || checksums != count {
		t.Fatalf("two runners: schema %d versions %d checksums %d, want %d", schema, versions, checksums, latest)
	}

	resume := openBaselineDB(t, ctx, admin, "f37resume")
	sqlDB, err := sql.Open("pgx", resume.url)
	if err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(sqlDB, "migrations", previousMigration(t)); err != nil {
		sqlDB.Close()
		t.Fatal(err)
	}
	sqlDB.Close()
	pool = openBaselinePool(t, ctx, resume.url)
	if _, err := pool.Exec(ctx, `INSERT INTO audit_log (action, entity, details) VALUES ('f37.resume', 'migration', '{"kept":true}')`); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	var before int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&before); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	pool.Close()
	if err := Migrate(resume.url); err != nil {
		t.Fatal(err)
	}
	pool = openBaselinePool(t, ctx, resume.url)
	defer pool.Close()
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'f37.resume'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if schema != latest || after != 1 || total != before {
		t.Fatalf("resume: schema %d audit kept %d total %d before %d", schema, after, total, before)
	}
}
