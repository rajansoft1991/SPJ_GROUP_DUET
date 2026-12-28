// Package plugin is the registry of plug-in business modules (Duet D3 adapter, demo branch). A
// business module (Fuel station, and any later one) is a versioned optional package: it is compiled
// into a build or left out (a Common-only build carries none), it brings its own schema as its own
// migrations, tracked apart from Common's, and it is switched on per company and per branch.
//
// The lifecycle has separate steps:
//
//   - Compiled: the package is in this build (it registers itself here at start).
//   - Installed: its schema is applied and it is marked installed for this deployment. Schema is
//     applied only by the release step, which runs with the owner's rights; the admin screen asks
//     for an install and release applies it. An install never touches Common's schema.
//   - Company on or off: the existing company module switch; off, the company's people lose every
//     right on the module's screens and routes, and its guard refuses while work is in flight.
//   - Branch on or off: inside a company that has it on, only the branches switched on (and whose
//     business type the module serves) open it.
//   - Removed: marked removed for this deployment once no company has it on and nothing is in
//     flight. Its routes then answer "not installed". Nothing is deleted: its tables, posted
//     vouchers and audit stay, and a compatible reinstall shows every record as before.
package plugin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"sort"
	"sync"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // the "pgx" database/sql driver the migrations run on
	"github.com/pressly/goose/v3"
)

// Module is one plug-in business module.
type Module struct {
	Code     string   // the modules table code, e.g. "pump"
	Name     string   // e.g. "Fuel station"
	Version  string   // the package version, e.g. "1.0.0"
	Requires []string // other plug-in modules it needs installed first
	// Migrations are the module's own goose migrations, at the root of the FS. They are tracked in
	// their own version table, so they never mix with Common's.
	Migrations fs.FS
	// TablePrefix names the module's tables ("pump_"); a backup taken before a remove must hold the
	// data of every table with it.
	TablePrefix string
	// Mount adds the module's routes under the company router (/c/{companyID}).
	Mount func(pool *pgxpool.Pool, r chi.Router)
	// Guard says why the module cannot be switched off or removed for a company now ("" when it can).
	Guard func(ctx context.Context, tx pgx.Tx, company uuid.UUID) (string, error)
	// BranchGuard says why it cannot be switched off at one branch now ("" when it can).
	BranchGuard func(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (string, error)
}

var (
	mu      sync.RWMutex
	modules = map[string]Module{}
)

// Register adds a compiled module. A module registers itself once, at start.
func Register(m Module) {
	mu.Lock()
	defer mu.Unlock()
	modules[m.Code] = m
}

// All lists the compiled modules by code.
func All() []Module {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Module, 0, len(modules))
	for _, m := range modules {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Get answers a compiled module.
func Get(code string) (Module, bool) {
	mu.RLock()
	defer mu.RUnlock()
	m, ok := modules[code]
	return m, ok
}

// versionTable is where a module's migrations are tracked.
func versionTable(code string) string { return "plugin_" + code + "_db_version" }

// SchemaVersion is the highest migration of a module applied in the database, 0 for none.
func SchemaVersion(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, code string) (int64, error) {
	var exists bool
	if err := q.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, versionTable(code)).Scan(&exists); err != nil || !exists {
		return 0, err
	}
	var v int64
	err := q.QueryRow(ctx, fmt.Sprintf(`SELECT COALESCE(max(version_id), 0) FROM %s WHERE is_applied`, versionTable(code))).Scan(&v)
	return v, err
}

// PackageVersion is the highest migration a compiled module carries.
func PackageVersion(m Module) (int64, error) {
	if m.Migrations == nil {
		return 0, nil
	}
	db, err := sql.Open("pgx", "postgres://unused")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, m.Migrations, goose.WithTableName(versionTable(m.Code)), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return 0, err
	}
	srcs := p.ListSources()
	if len(srcs) == 0 {
		return 0, nil
	}
	return srcs[len(srcs)-1].Version, nil
}

// ErrNotCompiled is a module this build does not carry.
var ErrNotCompiled = errors.New("plugin: this build does not carry the module")

// Apply applies a compiled module's pending migrations and marks it installed at its package
// version. It runs with the owner's rights: the release step calls it for every module asked to
// install (ApplyRequested), and tests call it directly.
func Apply(ctx context.Context, ownerURL, code string) error {
	m, ok := Get(code)
	if !ok {
		return ErrNotCompiled
	}
	for _, dep := range m.Requires {
		if _, ok := Get(dep); !ok {
			return fmt.Errorf("plugin: %s needs %s, which this build does not carry", code, dep)
		}
	}
	db, err := sql.Open("pgx", ownerURL)
	if err != nil {
		return err
	}
	defer db.Close()
	// A module whose dependency is not installed here, or whose schema in this database is newer
	// than this build carries, stops with a plain reason and nothing applied.
	for _, dep := range m.Requires {
		var st string
		err := db.QueryRowContext(ctx, `SELECT status FROM plugin_installs WHERE code = $1`, dep).Scan(&st)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if st != "installed" {
			return fmt.Errorf("plugin %s needs %s installed first (it is %s here); nothing was applied", code, dep, orText(st, "not installed"))
		}
	}
	if m.Migrations != nil {
		pkg, err := PackageVersion(m)
		if err != nil {
			return err
		}
		var have int64
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, versionTable(code)).Scan(&exists); err != nil {
			return err
		}
		if exists {
			if err := db.QueryRowContext(ctx, `SELECT COALESCE(max(version_id), 0) FROM `+versionTable(code)+` WHERE is_applied`).Scan(&have); err != nil {
				return err
			}
		}
		if have > pkg {
			return fmt.Errorf("%w: plugin %s schema %d in this database, this build carries %d; deploy that version or later", ErrNewerSchema, code, have, pkg)
		}
		p, err := goose.NewProvider(goose.DialectPostgres, db, m.Migrations, goose.WithTableName(versionTable(code)), goose.WithDisableGlobalRegistry(true))
		if err != nil {
			return err
		}
		if _, err := p.Up(ctx); err != nil {
			return fmt.Errorf("plugin %s: %w", code, err)
		}
	}
	_, err = db.ExecContext(ctx, `INSERT INTO plugin_installs (code, version, status, installed_at)
		VALUES ($1, $2, 'installed', now())
		ON CONFLICT (code) DO UPDATE SET version = $2, status = 'installed', installed_at = now(), removed_at = NULL, removed_by = NULL`, code, m.Version)
	return err
}

// ApplyRequested applies every compiled module an admin asked to install, and every installed one
// whose package carries newer migrations. The release step runs it after Common's migrations.
func ApplyRequested(ctx context.Context, ownerURL string) error {
	db, err := sql.Open("pgx", ownerURL)
	if err != nil {
		return err
	}
	defer db.Close()
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('plugin_installs') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT code FROM plugin_installs WHERE status IN ('install_requested', 'installed') ORDER BY code`)
	if err != nil {
		return err
	}
	var codes []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return err
		}
		codes = append(codes, c)
	}
	rows.Close()
	for _, c := range codes {
		if _, ok := Get(c); !ok {
			continue // not in this build: left as it is
		}
		if err := Apply(ctx, ownerURL, c); err != nil {
			return err
		}
	}
	return nil
}

// Installed says whether a module is installed in this deployment.
func Installed(ctx context.Context, pool *pgxpool.Pool, code string) (bool, error) {
	var ok bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = $1 AND status = 'installed')`, code).Scan(&ok)
	return ok, err
}

// MountAll adds every compiled module's routes under the company router, each behind a gate that
// answers "not installed" while the module is not installed in this deployment.
func MountAll(pool *pgxpool.Pool, r chi.Router) {
	for _, m := range All() {
		if m.Mount == nil {
			continue
		}
		m := m
		r.Group(func(r chi.Router) {
			r.Use(Gate(pool, m.Code))
			m.Mount(pool, r)
		})
	}
}

// Gate refuses a module's routes, as "not installed", while the module is not installed in this
// deployment. It grants nothing: the routes' own permission checks follow it.
func Gate(pool *pgxpool.Pool, code string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ok, err := Installed(req.Context(), pool, code)
			if err != nil {
				http.Error(w, `{"error":{"code":"internal","message":"The module state could not be read."}}`, http.StatusInternalServerError)
				return
			}
			if !ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"code":"module_not_installed","message":"This business module is not installed."}}`))
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}

// ErrLegacyDemo is a demo database from a Duet build too old to adopt.
var ErrLegacyDemo = errors.New("plugin: this demo database comes from a Duet build before the plug-in registry (version 104 is 00104_fixed_pump.sql); restore it from its backup or rebuild the synthetic demo; nothing was changed")

// AdoptLegacyDemo prepares a demo database made by an earlier Duet build for this one. Those builds
// numbered the plug-in registry 00104, which Common has since used for its own migration. When the
// database's version 104 record names 00104_plugin_registry.sql, its goose and checksum records move
// to migration_history_archive with the reason, in one transaction; the registry's tables, the
// modules' own schema and every record stay. Common's 00104 then applies, and 00105 finds the
// registry already there. It answers whether it adopted anything. A database from before the
// registry (00104_fixed_pump.sql) is refused with ErrLegacyDemo and left as it is.
func AdoptLegacyDemo(ctx context.Context, ownerURL string) (bool, error) {
	db, err := sql.Open("pgx", ownerURL)
	if err != nil {
		return false, err
	}
	defer db.Close()
	var ready bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('migration_checksums') IS NOT NULL`).Scan(&ready); err != nil || !ready {
		return false, err
	}
	var filename, sum string
	err = db.QueryRowContext(ctx, `SELECT filename, sha256 FROM migration_checksums WHERE version_id = 104`).Scan(&filename, &sum)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch filename {
	case "00104_plugin_registry.sql":
	case "00104_fixed_pump.sql":
		return false, ErrLegacyDemo
	default:
		return false, nil // Common's own 00104, or any other: not ours to touch
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // committed below
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS migration_history_archive (
		id bigserial PRIMARY KEY, version_id bigint NOT NULL, filename text, sha256 text, applied_at timestamptz,
		archived_at timestamptz NOT NULL DEFAULT now(), reason text NOT NULL)`); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO migration_history_archive (version_id, filename, sha256, applied_at, reason)
		SELECT 104, $1, $2, (SELECT max(tstamp) FROM goose_db_version WHERE version_id = 104),
		       'Duet demo upgrade: the plug-in registry was version 104 in this database; Common now owns 00104, so the registry is 00105. Its tables and data are kept.'`,
		filename, sum); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM goose_db_version WHERE version_id = 104`); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM migration_checksums WHERE version_id = 104`); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log (action, entity, entity_id, details)
		VALUES ('module.legacy_adopted', 'migration', '104', jsonb_build_object('filename', $1::text, 'sha256', $2::text))`, filename, sum); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// ErrNewerSchema is a module whose schema in the database is newer than this build carries.
var ErrNewerSchema = errors.New("plugin: the database holds a newer schema of this module than this build")

func orText(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

// The order between a module's work and a change of its state. A request that reads or posts module
// work holds UseLock for its transaction; switching the module off for a company or a branch holds
// ChangeLock for that company, and a remove holds ChangeLock for the whole deployment. So a change
// waits for work already running, work that starts after a change sees it, and each side checks the
// state again under its lock: the result is the same as if they had run one after the other.

// UseLock takes the shared lock of a module's work at a company, for the transaction.
func UseLock(ctx context.Context, tx pgx.Tx, code string, company uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtext('plugin:' || $1::text), 0),
		pg_advisory_xact_lock_shared(hashtext('plugin:' || $1::text), hashtext($2::text))`, code, company.String())
	return err
}

// ChangeLock takes the exclusive lock of a module's state at a company (uuid.Nil: the whole
// deployment, for install and remove), for the transaction.
func ChangeLock(ctx context.Context, tx pgx.Tx, code string, company uuid.UUID) error {
	if company == uuid.Nil {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('plugin:' || $1::text), 0)`, code)
		return err
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtext('plugin:' || $1::text), 0),
		pg_advisory_xact_lock(hashtext('plugin:' || $1::text), hashtext($2::text))`, code, company.String())
	return err
}

// ActiveState says, under UseLock, whether a module is installed and on for a company, and at which
// of the given branches it is switched on. reason is "" when the module is installed and on.
func ActiveState(ctx context.Context, tx pgx.Tx, code string, company uuid.UUID, branches []uuid.UUID) (on map[uuid.UUID]bool, reason string, err error) {
	var installed, companyOn bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = $1 AND status = 'installed'),
		EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $2 AND m.code = $1)`,
		code, company).Scan(&installed, &companyOn); err != nil {
		return nil, "", err
	}
	switch {
	case !installed:
		return nil, "module_not_installed", nil
	case !companyOn:
		return nil, "module_off", nil
	}
	rows, err := tx.Query(ctx, `SELECT branch_id FROM plugin_branches WHERE company_id = $1 AND code = $2 AND enabled AND branch_id = ANY($3)`, company, code, branches)
	if err != nil {
		return nil, "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, "", err
	}
	on = map[uuid.UUID]bool{}
	for _, id := range ids {
		on[id] = true
	}
	return on, "", nil
}
