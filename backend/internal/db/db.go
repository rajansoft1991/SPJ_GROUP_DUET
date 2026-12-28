// Package db opens the PostgreSQL pool, runs migrations and provides transaction helpers.
package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver for goose
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

type workingYearKey struct{}

// WithWorkingYear records the financial year the user is working in.
func WithWorkingYear(ctx context.Context, fy string) context.Context {
	if fy == "" {
		return ctx
	}
	return context.WithValue(ctx, workingYearKey{}, fy)
}

// ClearWorkingYear drops the working year for a books action that names its own year,
// such as closing or reopening that year.
func ClearWorkingYear(ctx context.Context) context.Context {
	return context.WithValue(ctx, workingYearKey{}, "")
}

// WorkingYear is the financial year set by WithWorkingYear, or empty.
func WorkingYear(ctx context.Context) string {
	s, _ := ctx.Value(workingYearKey{}).(string)
	return s
}

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	return openConfig(ctx, cfg)
}

func openConfig(ctx context.Context, cfg *pgxpool.Config) (*pgxpool.Pool, error) {
	cfg.MaxConns = 20
	cfg.MaxConnIdleTime = 5 * time.Minute
	// Business dates, including role Valid To and current_date, follow the Indian calendar
	// even when the database server itself is set to UTC.
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	if cfg.ConnConfig.RuntimeParams["timezone"] == "" {
		cfg.ConnConfig.RuntimeParams["timezone"] = "Asia/Kolkata"
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return pool, nil
}

// ServingAppName is the application_name of the serving API's connections; the release command
// refuses to run while any are open (F09, R1-4).
const ServingAppName = "spj_group_duet_api"

// OpenServing opens the serving API's pool: as Open, with its connections named ServingAppName
// and one kept open, so a release can always see that the API is running.
func OpenServing(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = ServingAppName
	cfg.MinConns = 1
	return openConfig(ctx, cfg)
}

// migrateLockKey serializes upgrade jobs on one database. The lock is held on one
// connection for the whole migrate, including the checksum check.
const migrateLockKey int64 = 87201437

// Migrate applies every pending migration embedded in the binary.
// It refuses to continue when an applied migration's recorded checksum no longer
// matches the file in this build. Two callers on the same database run one after
// the other, and each version is applied once.
func Migrate(url string) error {
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	ctx := context.Background()
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrateLockKey); err != nil {
		return err
	}
	defer conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, migrateLockKey)
	if err := refuseEditedMigrations(ctx, conn); err != nil {
		return err
	}
	// AllowMissing applies a lower version that appears in a later build (Common 00105–00107 after
	// GEO-01 00109). It does not skip those files: goose applies every unrecorded version present
	// in this binary. A version that is not in the binary is still refused by the checksum guard
	// when the database already recorded it.
	if err := goose.Up(sqlDB, "migrations", goose.WithAllowMissing()); err != nil {
		return err
	}
	return recordMigrationChecksums(ctx, conn)
}

// MigrateTo moves the schema to version, up or down. Tests use it to rehearse a change against
// the schema that existed before a later migration. The same checksum guard as Migrate applies.
func MigrateTo(url string, version int64) error {
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	ctx := context.Background()
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrateLockKey); err != nil {
		return err
	}
	defer conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, migrateLockKey)
	if err := refuseEditedMigrations(ctx, conn); err != nil {
		return err
	}
	current, err := goose.GetDBVersion(sqlDB)
	if err != nil {
		return err
	}
	switch {
	case version > current:
		err = goose.UpTo(sqlDB, "migrations", version, goose.WithAllowMissing())
	case version < current:
		err = goose.DownTo(sqlDB, "migrations", version)
	}
	if err != nil {
		return err
	}
	return recordMigrationChecksums(ctx, conn)
}

// txGuards holds, per connection pool, a check that runs first in every transaction WithTx opens
// on that pool (B05 F26). main registers auth.RecheckInTx for the serving pool, so a signed-in
// user's rights and session are read again inside the transaction and a change made meanwhile on
// any server stops the write. Other pools (release, maintenance) are not guarded.
type txCheck func(context.Context, pgx.Tx) error
type txGuard struct {
	begin  txCheck
	finish []txCheck
}

var txGuards sync.Map // *pgxpool.Pool -> txGuard

// SetTxGuard registers guard for pool (nil removes it).
func SetTxGuard(pool *pgxpool.Pool, guard txCheck, finish ...txCheck) {
	if guard == nil {
		txGuards.Delete(pool)
		return
	}
	txGuards.Store(pool, txGuard{guard, finish})
}

// WithTx runs fn in a transaction, committing on success and rolling back on error.
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	var finish []txCheck
	if g, ok := txGuards.Load(pool); ok {
		finish = g.(txGuard).finish
		if err := g.(txGuard).begin(ctx, tx); err != nil {
			return err
		}
	}
	if err := fn(tx); err != nil {
		return err
	}
	for _, check := range finish {
		if err := check(ctx, tx); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// InCompanyTx runs fn in a transaction scoped for row-level security: business tables
// only show rows of the given companies (and branches, when branchIDs is not empty).
func InCompanyTx(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, companyIDs, branchIDs []uuid.UUID, fn func(pgx.Tx) error) error {
	return WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`SELECT set_config('app.company_ids', $1, true),
			        set_config('app.branch_ids',  $2, true),
			        set_config('app.user_id',     $3, true)`,
			uuidArray(companyIDs), uuidArray(branchIDs), userID.String())
		if err != nil {
			return err
		}
		// A role without BYPASSRLS, so the policies hold even for a superuser connection.
		if _, err := tx.Exec(ctx, `SET LOCAL ROLE erp_app`); err != nil {
			return err
		}
		return fn(tx)
	})
}

// SetCompanyIDs replaces the transaction company scope. A group transaction that creates a
// company uses this before writing that company's location rows.
func SetCompanyIDs(ctx context.Context, tx pgx.Tx, companyIDs []uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT set_config('app.company_ids', $1, true)`, uuidArray(companyIDs))
	return err
}

func uuidArray(ids []uuid.UUID) string {
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = id.String()
	}
	return "{" + strings.Join(parts, ",") + "}"
}
