// Package release applies schema migrations and historical backfills, and tells an ordinary API
// start whether the database is ready for this build.
//
// Ordinary start-up never changes the schema or historical data: it calls Check and refuses to
// serve a database that is behind, ahead of, or not finished for this build. Only Run, called by
// the release command (api -release, its older name -migrate-only, and -setup), and the
// application's own restore change them. Run takes a PostgreSQL advisory lock, so two releases
// started together run one after the other; refuses a database that a newer build has upgraded;
// takes a safety backup before applying migrations to a database that has data; applies each
// migration in its own transaction; runs the backfills, each of which only fills what is still
// missing; and records the result last. A run that is stopped part-way leaves every finished
// migration in place and nothing half-applied, and the next run carries on from there.
package release

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/backup"
	"spjerp/internal/db"
	"spjerp/internal/dbroles"
	"spjerp/internal/ledger"
	"spjerp/internal/plugin"
	"spjerp/internal/stock"
)

// BackfillVersion names the set of historical backfills this build runs. Raise it when a backfill
// is added or changed, so that ordinary start-up asks for a release on databases that have not
// had it.
const BackfillVersion = 1

const backfillStep = "backfills"

// lockKey is the advisory lock every release holds while it runs.
const lockKey = "spj_group_duet:release"

// Command is how operators run a release, used in every message that asks for one.
const Command = "api -release"

// Status is how a database stands against this build.
type Status struct {
	Applied   []int64 // migration versions applied
	Expected  []int64 // migration versions in this build
	Pending   []int64 // in this build, not applied
	Unknown   []int64 // applied, not in this build: a newer build upgraded the database
	Backfills int     // backfill version finished, 0 for none
	// BackfillSchema is the schema version the backfill record was written for; a record from
	// another schema version does not count as finished (R1-4).
	BackfillSchema int64
}

// Current is the highest applied migration version, 0 for none.
func (s Status) Current() int64 {
	if len(s.Applied) == 0 {
		return 0
	}
	return s.Applied[len(s.Applied)-1]
}

// Target is the highest migration version in this build.
func (s Status) Target() int64 {
	if len(s.Expected) == 0 {
		return 0
	}
	return s.Expected[len(s.Expected)-1]
}

// ErrNewerDatabase marks a database upgraded by a newer build than this one.
var ErrNewerDatabase = errors.New("database is newer than this build")

// ErrNotReady marks a database that needs a release before this build can serve it.
var ErrNotReady = errors.New("database is not ready for this build")

// Problem says, in words an operator can act on, why this build cannot serve the database, or
// returns nil when it can. It never includes connection details.
func (s Status) Problem() error {
	switch {
	case len(s.Unknown) > 0:
		return fmt.Errorf("%w: it has migration %s, which this build (schema %d) does not know. Start the release that upgraded it, "+
			"or restore the safety backup taken before that upgrade (docs/RELEASE.md)", ErrNewerDatabase, list(s.Unknown), s.Target())
	case s.Backfills > BackfillVersion:
		return fmt.Errorf("%w: its historical data updates are at version %d and this build knows %d. Start the release that ran them, "+
			"or restore the safety backup taken before that upgrade (docs/RELEASE.md)", ErrNewerDatabase, s.Backfills, BackfillVersion)
	case len(s.Applied) == 0:
		return fmt.Errorf("%w: the database has no SPJ_GROUP_DUET schema yet. Run %q (or \"api -setup\" for the first company) before starting the API",
			ErrNotReady, Command)
	case len(s.Pending) > 0:
		return fmt.Errorf("%w: the schema is at version %d and this build needs %d (%d migration(s) pending). Run %q; it takes a safety backup first",
			ErrNotReady, s.Current(), s.Target(), len(s.Pending), Command)
	case s.Backfills < BackfillVersion:
		return fmt.Errorf("%w: the historical data updates for this build (version %d) have not finished. Run %q to finish them",
			ErrNotReady, BackfillVersion, Command)
	case s.BackfillSchema != s.Current():
		return fmt.Errorf("%w: the historical data updates were recorded for schema %d but the schema is now %d, so they may not cover it. Run %q to finish them",
			ErrNotReady, s.BackfillSchema, s.Current(), Command)
	}
	return nil
}

// without is the status once the earlier plug-in registry record at version v is moved aside:
// v is no longer applied, and is pending again if this build has a migration with that number.
func (s Status) without(v int64) Status {
	out := s
	out.Applied, out.Unknown, out.Pending = nil, nil, nil
	for _, x := range s.Applied {
		if x != v {
			out.Applied = append(out.Applied, x)
		}
	}
	for _, x := range s.Unknown {
		if x != v {
			out.Unknown = append(out.Unknown, x)
		}
	}
	have := map[int64]bool{}
	for _, x := range out.Applied {
		have[x] = true
	}
	for _, x := range s.Expected {
		if !have[x] {
			out.Pending = append(out.Pending, x)
		}
	}
	return out
}

// planAdoption asks the plug-in registry whether this database holds its record at an older number.
func planAdoption(ctx context.Context, url string) (*plugin.Adoption, error) {
	files, err := db.MigrationFiles()
	if err != nil {
		return nil, err
	}
	build := make([]plugin.BuildMigration, len(files))
	for i, f := range files {
		build[i] = plugin.BuildMigration{Version: f.Version, Filename: f.Filename, SHA256: f.SHA256}
	}
	return plugin.PlanLegacyDemo(ctx, url, build)
}

func list(v []int64) string {
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = fmt.Sprint(x)
	}
	return strings.Join(s, ", ")
}

// Inspect reads how the database stands. It only reads.
func Inspect(ctx context.Context, q db.Querier) (Status, error) {
	var s Status
	var err error
	if s.Expected, err = db.MigrationVersions(); err != nil {
		return s, err
	}
	if s.Applied, err = db.AppliedVersions(ctx, q); err != nil {
		return s, err
	}
	have := map[int64]bool{}
	for _, v := range s.Applied {
		have[v] = true
	}
	known := map[int64]bool{}
	for _, v := range s.Expected {
		known[v] = true
		if !have[v] {
			s.Pending = append(s.Pending, v)
		}
	}
	for _, v := range s.Applied {
		if !known[v] {
			s.Unknown = append(s.Unknown, v)
		}
	}
	var exists bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('public.release_state') IS NOT NULL`).Scan(&exists); err != nil {
		return s, err
	}
	if exists {
		err := q.QueryRow(ctx, `SELECT version, schema_version FROM release_state WHERE step = $1`, backfillStep).Scan(&s.Backfills, &s.BackfillSchema)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return s, err
		}
	}
	return s, nil
}

// Check is what ordinary start-up calls: nil when this build can serve the database, otherwise
// the reason. It changes nothing.
func Check(ctx context.Context, q db.Querier) error {
	s, err := Inspect(ctx, q)
	if err != nil {
		return fmt.Errorf("read the database's schema version: %w", err)
	}
	if err := s.Problem(); err != nil {
		return err
	}
	// A restore whose release has not finished (R2-3): its row stays until a release finishes on
	// this database, so a backup's own valid release records cannot reopen it, also after a
	// restart. An error reading it counts as not ready.
	var backup string
	err = q.QueryRow(ctx, `SELECT backup FROM restore_pending ORDER BY restored_at LIMIT 1`).Scan(&backup)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("%w: %w: %w: could not read whether a restore is unfinished (%v). Run %q", ErrNotReady, ErrRestorePending, ErrRestoreUnread, err, Command)
	}
	return fmt.Errorf("%w: %w: the backup %s was restored but the release after it has not finished. Run %q (docs/RECOVERY.md)",
		ErrNotReady, ErrRestorePending, backup, Command)
}

// ErrRestorePending marks a database restored from a backup whose release has not finished.
var ErrRestorePending = errors.New("unfinished restore")

// ErrRestoreUnread comes with ErrRestorePending when the restore record could not be read at all,
// for example because the connection was lost mid-check: still not ready, but no restore is known.
var ErrRestoreUnread = errors.New("restore record unread")

// pendingRestores lists the restore_pending rows present now (none before migration 00043).
func pendingRestores(ctx context.Context, conn *pgx.Conn) ([]string, error) {
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('public.restore_pending') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return nil, err
	}
	rows, err := conn.Query(ctx, `SELECT id::text FROM restore_pending`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Options configure a release run.
type Options struct {
	DatabaseURL string
	BackupDir   string
	PGBin       string
	// NoBackup skips the safety backup before migrations. A database with no schema never gets one.
	NoBackup bool
	// LockWait is how long to wait for another release to finish; 0 means 15 minutes.
	LockWait time.Duration
	// Seed, when set, runs after the stock backfill and before the ledger backfill (the demo data).
	Seed func(ctx context.Context, pool *pgxpool.Pool) error
	// Note goes into the release log row.
	Note string
	// RuntimeRole is the serving API's login (the user in DATABASE_URL). When it differs from the
	// login the release runs as, the release grants it its runtime rights and checks it holds no
	// more (F10). Empty, or the same login, means one login for everything.
	RuntimeRole string
	// SeparateRoles says that the logins are separate (config.SeparateRoles: MIGRATION_DATABASE_URL
	// or MAINTENANCE_DATABASE_URL differs from DATABASE_URL), the same rule the serving API checks.
	// The release then refuses to run as the runtime login or as a login that does not own the
	// database (dbroles.Check, R2-2).
	SeparateRoles bool
	// WhileServing lets the release run while this build's API is connected to the database. Only
	// the in-app restore (which has already turned business requests away) and an operator who
	// knows the API is not serving business requests set it; otherwise the release refuses (R1-4).
	WhileServing bool
}

// ServingAppName is the application_name the serving API's connections carry, so that a release
// can see that the API is still running (db.OpenServing sets it).
const ServingAppName = db.ServingAppName

// ErrServing marks a release refused because the API still serves the database.
var ErrServing = errors.New("the API is still serving this database")

// Result is what a release run did.
type Result struct {
	Before, After Status
	Migrations    int
	SafetyBackup  string
	Waited        time.Duration
}

// Run applies pending migrations and the backfills under the release lock. See the package
// comment for the order and what an interrupted run leaves.
func Run(ctx context.Context, o Options) (Result, error) {
	var res Result
	started := time.Now()
	conn, err := pgx.Connect(ctx, o.DatabaseURL)
	if err != nil {
		return res, fmt.Errorf("connect for the release: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	// A login setup the release must not run with (no runtime login; with separate logins the
	// runtime login itself, a login that does not own the database, or a runtime login with more
	// than row rights) stops the release first: before it reads the schema, takes the safety
	// backup, grants, migrates or writes the release log (F10, R1-5, R2-2).
	if err := dbroles.Check(ctx, conn, o.RuntimeRole, o.SeparateRoles); err != nil {
		return res, err
	}
	wait := o.LockWait
	if wait <= 0 {
		wait = 15 * time.Minute
	}
	if err := lock(ctx, conn, wait); err != nil {
		return res, err
	}
	res.Waited = time.Since(started)
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext($1))`, lockKey)
	}()

	if res.Before, err = Inspect(ctx, conn); err != nil {
		return res, err
	}
	// The restores this release finishes: those recorded before it took the lock. A restore
	// recorded later is left for the next release.
	pending, err := pendingRestores(ctx, conn)
	if err != nil {
		return res, fmt.Errorf("read unfinished restores: %w", err)
	}
	// A demo database made by an earlier Duet build holds the plug-in registry at an older
	// number, which Common has since taken for its own migrations. The record is found here,
	// by file name and checksum, and changes nothing yet; it is moved aside after the safety
	// backup, just before the migrations. An unknown record stops the release with nothing changed.
	adopt, err := planAdoption(ctx, o.DatabaseURL)
	if err != nil {
		return res, err
	}
	if adopt != nil {
		res.Before = res.Before.without(adopt.Version)
	}
	if len(res.Before.Unknown) > 0 || res.Before.Backfills > BackfillVersion {
		return res, res.Before.Problem()
	}
	// Migrations commit one at a time, so writers must be stopped first: a release never runs
	// under a serving API (the maintenance window, docs/RELEASE.md).
	if !o.WhileServing {
		var n int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND application_name = $1 AND pid <> pg_backend_pid()`, ServingAppName).Scan(&n); err != nil {
			return res, fmt.Errorf("check for a running API: %w", err)
		}
		if n > 0 {
			return res, fmt.Errorf("%w (%d connection(s)), so nothing was changed. Stop the API and the web app first "+
				"(docker compose stop api web), run %q, then start them again (docs/RELEASE.md)", ErrServing, n, Command)
		}
	}
	if len(res.Before.Pending) > 0 && len(res.Before.Applied) > 0 && !o.NoBackup {
		store, err := backup.NewStore(o.BackupDir, o.PGBin, o.DatabaseURL)
		if err != nil {
			return res, fmt.Errorf("safety backup before the release: %w", err)
		}
		f, err := store.Create(ctx, "before-release-")
		if err != nil {
			return res, fmt.Errorf("safety backup before the release failed, so nothing was changed (fix PG_BIN or BACKUP_DIR, "+
				"or run with -no-backup if another backup of this database exists): %w", err)
		}
		res.SafetyBackup = f.Name
		slog.Info("release: safety backup written", "file", f.Name, "size", f.Size)
	}
	if len(res.Before.Pending) > 0 {
		slog.Info("release: applying migrations", "from", res.Before.Current(), "to", res.Before.Target(), "count", len(res.Before.Pending))
		if adopt != nil {
			if _, err := plugin.AdoptLegacyDemo(ctx, o.DatabaseURL, *adopt); err != nil {
				return res, fmt.Errorf("moving the earlier plug-in registry record aside failed, so no migration ran: %w", err)
			}
			slog.Info("release: earlier plug-in registry record archived", "version", adopt.Version, "file", adopt.Filename)
		}
		if err := db.Migrate(o.DatabaseURL); err != nil {
			return res, fmt.Errorf("migrations stopped; every finished migration stays applied and the failed one was rolled back. "+
				"Fix the cause and run %q again, or restore the safety backup %s: %w", Command, orNone(res.SafetyBackup), err)
		}
	}
	// Plug-in business modules this build carries that an admin asked to install, or that are
	// installed and carry newer migrations, get their own schema now, on every release.
	if err := plugin.ApplyRequested(ctx, o.DatabaseURL); err != nil {
		return res, fmt.Errorf("business module schema stopped; Common's schema is applied. Fix the cause and run %q again: %w", Command, err)
	}
	if err := plugin.RecordSources(ctx, o.DatabaseURL); err != nil {
		return res, fmt.Errorf("journal source registry stopped; Common's schema is applied. Fix the cause and run %q again: %w", Command, err)
	}
	// The serving API's own login gets exactly what it needs on the schema as it now stands.
	if o.RuntimeRole != "" {
		if err := dbroles.Grant(ctx, conn, o.RuntimeRole); err != nil {
			return res, err
		}
	}
	pool, err := db.Open(ctx, o.DatabaseURL)
	if err != nil {
		return res, err
	}
	defer pool.Close()
	// Stock moves written before costing existed get their value at weighted average cost.
	if err := stock.Backfill(ctx, pool); err != nil {
		return res, fmt.Errorf("stock backfill: %w", err)
	}
	if o.Seed != nil {
		if err := o.Seed(ctx, pool); err != nil {
			return res, err
		}
	}
	// Documents approved before the ledger existed (or by the seed) get their postings now.
	if err := ledger.Backfill(ctx, pool); err != nil {
		return res, fmt.Errorf("ledger backfill: %w", err)
	}
	if res.After, err = Inspect(ctx, conn); err != nil {
		return res, err
	}
	res.Migrations = len(res.After.Applied) - len(res.Before.Applied)
	_, err = conn.Exec(ctx, `
		INSERT INTO release_state (step, version, schema_version) VALUES ($1, $2, $3)
		ON CONFLICT (step) DO UPDATE SET version = GREATEST(release_state.version, EXCLUDED.version),
		  schema_version = EXCLUDED.schema_version, done_at = now()`, backfillStep, BackfillVersion, res.After.Current())
	if err != nil {
		return res, err
	}
	var safety *string
	if res.SafetyBackup != "" {
		safety = &res.SafetyBackup
	}
	note := o.Note
	if res.Migrations == 0 && note == "" {
		note = "nothing to apply; backfills checked"
	}
	if res.After, err = Inspect(ctx, conn); err != nil {
		return res, err
	}
	if err := res.After.Problem(); err != nil {
		return res, err
	}
	if len(pending) > 0 {
		note = strings.TrimPrefix(note+"; finishes a restore", "; ")
	}
	// The release record and the end of the restores it finished go in together: the database is
	// served again only once both are written (R2-3).
	tx, err := conn.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck // no-op after commit
	if _, err := tx.Exec(ctx, `INSERT INTO release_log (started_at, from_version, to_version, migrations, backfill_version, safety_backup, note)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, started, res.Before.Current(), res.After.Current(), res.Migrations, BackfillVersion, safety, note); err != nil {
		return res, err
	}
	if len(pending) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM restore_pending WHERE id::text = ANY($1)`, pending); err != nil {
			return res, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return res, err
	}
	if len(pending) > 0 {
		slog.Info("release: the restored database is finished and may be served", "restores", len(pending))
	}
	return res, nil
}

func orNone(s string) string {
	if s == "" {
		return "(none was needed)"
	}
	return s
}

// lock takes the release advisory lock, waiting up to wait for another release to finish.
func lock(ctx context.Context, conn *pgx.Conn, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	logged := false
	for {
		var ok bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext($1))`, lockKey).Scan(&ok); err != nil {
			return err
		}
		if ok {
			return nil
		}
		if !logged {
			slog.Info("release: another release is running; waiting for it to finish")
			logged = true
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("another release has held the release lock for over %s; nothing was changed. Run %q again when it has finished", wait, Command)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
