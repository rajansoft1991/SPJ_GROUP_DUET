// Package plugin is the Common registry of modules that can be installed, switched and removed.
// Common modules are always installed. A specific business registers itself here when it is added
// to the build; until then the business list is empty. Install puts the module in the project.
// The company switch turns work on or off. Remove takes it out of every company and keeps its data.
// None of these steps grants a permission.
package plugin

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotInstalled is returned when a company or type switch names a module that is not installed.
var ErrNotInstalled = errors.New("not_installed")

const registryLock = "spj.plugin.registry"

var codeOK = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}$`)

// Resource is one screen a business module adds when it is installed.
type Resource struct {
	Code    string
	Name    string
	Sort    int
	Actions []string
}

// Spec is one business module this build can install. Common modules are not registered here.
type Spec struct {
	Code      string
	Name      string
	Version   string
	Sort      int
	Resources []Resource
}

// Row is one module on the admin plug-in list.
type Row struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Version   string `json:"version"`
	Status    string `json:"status"`
	Removable bool   `json:"removable"`
	InBuild   bool   `json:"inBuild"`
	Compiled  bool   `json:"compiled"`
}

var (
	mu    sync.RWMutex
	specs = map[string]Spec{}
)

// Register adds a business module compiled into this build. Call it once at start.
func Register(s Spec) {
	if !codeOK.MatchString(s.Code) || s.Name == "" || s.Version == "" {
		panic("plugin: invalid spec " + s.Code)
	}
	mu.Lock()
	defer mu.Unlock()
	specs[s.Code] = s
}

// ResetForTest clears registered business modules. Tests only.
func ResetForTest() {
	mu.Lock()
	defer mu.Unlock()
	specs = map[string]Spec{}
}

// SnapshotForTest returns a function that puts back the registered business modules as they are
// now, so a test that resets the registry does not leave the compiled modules unregistered for
// the tests after it. Tests only.
func SnapshotForTest() (restore func()) {
	mu.RLock()
	saved := make(map[string]Spec, len(specs))
	for k, v := range specs {
		saved[k] = v
	}
	mu.RUnlock()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		specs = saved
	}
}

func lookup(code string) (Spec, bool) {
	mu.RLock()
	defer mu.RUnlock()
	s, ok := specs[code]
	return s, ok
}

func registered() []Spec {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Spec, 0, len(specs))
	for _, s := range specs {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// List returns installed common modules, installed business modules, and business modules this
// build can install. A removed business module stays on the list so it can be installed again.
func List(ctx context.Context, pool *pgxpool.Pool) ([]Row, error) {
	rows, err := pool.Query(ctx, `
		SELECT m.code, m.name, pi.kind, pi.version, pi.status
		  FROM plugin_installs pi
		  JOIN modules m ON m.code = pi.code
		 ORDER BY m.sort_order, m.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []Row
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Code, &r.Name, &r.Kind, &r.Version, &r.Status); err != nil {
			return nil, err
		}
		r.Removable = r.Kind == "business" && r.Status == "installed"
		_, r.InBuild = lookup(r.Code)
		_, r.Compiled = Get(r.Code)
		if r.Kind == "common" {
			r.InBuild = true
		}
		seen[r.Code] = true
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, s := range registered() {
		if seen[s.Code] {
			continue
		}
		_, compiled := Get(s.Code)
		out = append(out, Row{Code: s.Code, Name: s.Name, Kind: "business", Version: s.Version, Status: "available", InBuild: true, Compiled: compiled})
	}
	return out, nil
}

// Installed reports whether the module is installed in this project.
func Installed(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, code string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = $1 AND status = 'installed')`, code).Scan(&ok)
	return ok, err
}

// LockRegistry serialises install, remove, and company or type module configuration.
// Call it inside the same transaction that checks and writes.
func LockRegistry(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, registryLock)
	return err
}

// RequireInstalled refuses a switch for a module that is not installed. Call after LockRegistry.
func RequireInstalled(ctx context.Context, tx pgx.Tx, code string) error {
	on, err := Installed(ctx, tx, code)
	if err != nil {
		return err
	}
	if !on {
		return fmt.Errorf("%w: %s", ErrNotInstalled, code)
	}
	return nil
}

// Install puts a registered business module into the project. It does not switch it on for any company.
func Install(ctx context.Context, pool *pgxpool.Pool, code string, by uuid.UUID) error {
	spec, ok := lookup(code)
	if !ok {
		return fmt.Errorf("unknown")
	}
	return withTx(ctx, pool, func(tx pgx.Tx) error {
		if err := LockRegistry(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO modules (code, name, sort_order) VALUES ($1, $2, $3)
			ON CONFLICT (code) DO UPDATE SET name = EXCLUDED.name`, spec.Code, spec.Name, spec.Sort); err != nil {
			return err
		}
		for _, res := range spec.Resources {
			if _, err := tx.Exec(ctx, `
				INSERT INTO resources (module_id, code, name, sort_order)
				SELECT id, $2, $3, $4 FROM modules WHERE code = $1
				ON CONFLICT (code) DO UPDATE SET name = EXCLUDED.name`, spec.Code, res.Code, res.Name, res.Sort); err != nil {
				return err
			}
			for _, action := range res.Actions {
				if _, err := tx.Exec(ctx, `
					INSERT INTO resource_actions (resource_id, action_id)
					SELECT r.id, a.id FROM resources r JOIN actions a ON a.code = $2
					 WHERE r.code = $1
					ON CONFLICT DO NOTHING`, res.Code, action); err != nil {
					return err
				}
			}
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM plugin_installs WHERE code = $1`, spec.Code).Scan(&status)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		already := err == nil && status == "installed"
		// A business module with its own schema (plugin_modules.go) is installed once the release
		// step has applied that schema: until then Install only asks for it. A compatible reinstall,
		// whose schema is already there at this build's level, is installed at once.
		next := "installed"
		if m, ok := Get(spec.Code); ok && m.Migrations != nil && !already {
			applied, err := SchemaVersion(ctx, tx, spec.Code)
			if err != nil {
				return err
			}
			pkg, err := PackageVersion(m)
			if err != nil {
				return err
			}
			if applied > pkg {
				return fmt.Errorf("newer")
			}
			if applied < pkg || pkg == 0 {
				next = "install_requested"
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO plugin_installs (code, kind, version, status, installed_at, removed_at, changed_by, requested_by, requested_at, removed_by)
			VALUES ($1, 'business', $2, $4, CASE WHEN $4 = 'installed' THEN now() END, NULL, $3, $3, now(), NULL)
			ON CONFLICT (code) DO UPDATE
			   SET version = EXCLUDED.version, status = $4, installed_at = CASE WHEN $4 = 'installed' THEN now() ELSE plugin_installs.installed_at END,
			       removed_at = NULL, removed_by = NULL, changed_by = EXCLUDED.changed_by, requested_by = EXCLUDED.requested_by, requested_at = now()`,
			spec.Code, spec.Version, by, next); err != nil {
			return err
		}
		if already {
			// A repeated Install must not change any company's ON/OFF setting.
			return nil
		}
		// First install, or a reinstall after Remove: keep the saved company rows and type lists,
		// and leave every company off until an authorised admin turns the module on again.
		_, err = tx.Exec(ctx, `
			INSERT INTO company_modules (company_id, module_id, enabled, changed_by)
			SELECT c.id, m.id, false, $2
			  FROM companies c
			  CROSS JOIN modules m
			 WHERE m.code = $1
			ON CONFLICT (company_id, module_id) DO UPDATE
			   SET enabled = false, changed_by = EXCLUDED.changed_by, changed_at = now()`, spec.Code, by)
		return err
	})
}

// HoldNewCompanyOff writes an explicit OFF switch for every installed business module on a new
// company. Common modules keep the existing type-list behaviour. Call after LockRegistry.
func HoldNewCompanyOff(ctx context.Context, tx pgx.Tx, company uuid.UUID, by *uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO company_modules (company_id, module_id, enabled, changed_by)
		SELECT $1, m.id, false, $2
		  FROM plugin_installs pi
		  JOIN modules m ON m.code = pi.code
		 WHERE pi.kind = 'business' AND pi.status = 'installed'
		ON CONFLICT (company_id, module_id) DO NOTHING`, company, by)
	return err
}

// Remove takes a business module out of the project. Every company must already have it off.
// Records stay, so a later install shows them again. The on-check and the status change share
// the module lock with company and type configuration.
func Remove(ctx context.Context, pool *pgxpool.Pool, code string, by uuid.UUID) error {
	return withTx(ctx, pool, func(tx pgx.Tx) error {
		if err := LockRegistry(ctx, tx); err != nil {
			return err
		}
		var kind, status string
		err := tx.QueryRow(ctx, `SELECT kind, status FROM plugin_installs WHERE code = $1`, code).Scan(&kind, &status)
		if err != nil {
			return fmt.Errorf("unknown")
		}
		if kind != "business" {
			return fmt.Errorf("common")
		}
		if _, ok := Get(code); ok {
			// A module with its own schema is removed on its Business Modules page, which checks the
			// backup taken first and the module's own guards.
			return fmt.Errorf("backup")
		}
		if status != "installed" {
			return fmt.Errorf("removed")
		}
		var on bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM company_enabled_modules em
				  JOIN modules m ON m.id = em.module_id
				 WHERE m.code = $1)`, code).Scan(&on); err != nil {
			return err
		}
		if on {
			return fmt.Errorf("on")
		}
		_, err = tx.Exec(ctx, `
			UPDATE plugin_installs
			   SET status = 'removed', removed_at = now(), changed_by = $2
			 WHERE code = $1 AND kind = 'business'`, code, by)
		return err
	})
}

func withTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
