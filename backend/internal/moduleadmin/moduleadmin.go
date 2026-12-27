// Package moduleadmin is the admin dashboard's API for plug-in business modules (Duet D3, demo
// branch): which modules this build carries, their versions and needs, whether each is installed,
// on for the company and at which branches, and what blocks a change. Install and remove are
// deployment-wide steps for a super admin, kept apart from switching a module on or off for a
// company (the existing company module switch) and at a branch (here).
package moduleadmin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/plugin"
)

// Handler serves the business module dashboard.
type Handler struct{ pool *pgxpool.Pool }

// New makes the handler.
func New(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes adds the dashboard under the company router.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/business-modules", func(r chi.Router) {
		r.With(authz.Require("admin.company", authz.View)).Get("/", h.list)
		r.With(authz.Require("admin.company", authz.Edit)).Post("/{code}/install", h.install)
		r.With(authz.Require("admin.company", authz.Edit)).Post("/{code}/remove", h.remove)
		r.With(authz.Require("admin.company", authz.Edit)).Put("/{code}/branches/{branchID}", h.setBranch)
	})
}

type branchView struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Types    []string  `json:"types"`    // its operational business types
	Eligible bool      `json:"eligible"` // a type of it serves the module
	Reason   string    `json:"reason,omitempty"`
	Enabled  bool      `json:"enabled"`
	Blocker  string    `json:"blocker,omitempty"` // why it cannot be switched off here now
}

type moduleView struct {
	Code             string       `json:"code"`
	Name             string       `json:"name"`
	Version          string       `json:"version"` // the package this build carries; "" when it does not
	Compiled         bool         `json:"compiled"`
	Requires         []string     `json:"requires"`
	Status           string       `json:"status"` // not_installed, install_requested, installed, removed
	InstalledVersion *string      `json:"installedVersion"`
	SchemaVersion    int64        `json:"schemaVersion"` // its migrations applied in the database
	PackageSchema    int64        `json:"packageSchema"` // its migrations this build carries
	CompanyOn        bool         `json:"companyOn"`     // on for this company
	Blocker          string       `json:"blocker"`       // why it cannot be switched off for the company now
	InstalledAt      *time.Time   `json:"installedAt"`
	RemovedAt        *time.Time   `json:"removedAt"`
	BackupRef        *string      `json:"backupRef"`
	Branches         []branchView `json:"branches"`
}

func company(r *http.Request) uuid.UUID { return authz.ScopeFrom(r.Context()).Perms.Company.ID }

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	co := company(r)
	p := auth.FromContext(ctx)
	out := []moduleView{}
	err := db.InCompanyTx(ctx, h.pool, p.UserID, []uuid.UUID{co}, nil, func(tx pgx.Tx) error {
		// Every compiled module, and any the database knows that this build does not carry.
		seen := map[string]bool{}
		views := []moduleView{}
		for _, m := range plugin.All() {
			pv, _ := plugin.PackageVersion(m)
			views = append(views, moduleView{Code: m.Code, Name: m.Name, Version: m.Version, Compiled: true, Requires: append([]string{}, m.Requires...), PackageSchema: pv})
			seen[m.Code] = true
		}
		rows, err := tx.Query(ctx, `SELECT code FROM plugin_installs ORDER BY code`)
		if err != nil {
			return err
		}
		known, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, c := range known {
			if !seen[c] {
				views = append(views, moduleView{Code: c, Name: c, Requires: []string{}})
			}
		}
		for i := range views {
			v := &views[i]
			v.Status = "not_installed"
			var status string
			err := tx.QueryRow(ctx, `SELECT status, version, installed_at, removed_at, backup_ref FROM plugin_installs WHERE code = $1`, v.Code).
				Scan(&status, &v.InstalledVersion, &v.InstalledAt, &v.RemovedAt, &v.BackupRef)
			if err == nil {
				v.Status = status
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if v.SchemaVersion, err = plugin.SchemaVersion(ctx, tx, v.Code); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $1 AND m.code = $2)`, co, v.Code).Scan(&v.CompanyOn); err != nil {
				return err
			}
			m, compiled := plugin.Get(v.Code)
			if v.Status == "installed" && compiled && m.Guard != nil {
				if v.Blocker, err = guard(ctx, tx, co, m.Guard); err != nil {
					return err
				}
			}
			if v.Branches, err = branches(ctx, tx, co, v.Code, m, compiled && v.Status == "installed"); err != nil {
				return err
			}
		}
		out = views
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func guard(ctx context.Context, tx pgx.Tx, co uuid.UUID, g func(context.Context, pgx.Tx, uuid.UUID) (string, error)) (string, error) {
	if _, err := tx.Exec(ctx, `SAVEPOINT module_guard`); err != nil {
		return "", err
	}
	msg, err := g(ctx, tx, co)
	if _, e := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT module_guard`); e != nil && err == nil {
		err = e
	}
	return msg, err
}

// branches lists the company's branches with their business types, whether the module serves one
// of them, and whether it is switched on there.
func branches(ctx context.Context, tx pgx.Tx, co uuid.UUID, code string, m plugin.Module, installed bool) ([]branchView, error) {
	rows, err := tx.Query(ctx, `
		SELECT b.id, b.code, b.name,
		       COALESCE(array_agg(t.name ORDER BY t.name) FILTER (WHERE t.id IS NOT NULL), '{}'),
		       EXISTS (SELECT 1 FROM branch_business_types x JOIN business_type_enabled_modules tem ON tem.business_type_id = x.business_type_id
		                JOIN modules mo ON mo.id = tem.module_id WHERE x.branch_id = b.id AND mo.code = $2),
		       COALESCE((SELECT enabled FROM plugin_branches pb WHERE pb.branch_id = b.id AND pb.code = $2), false)
		  FROM branches b LEFT JOIN branch_business_types bt ON bt.branch_id = b.id LEFT JOIN business_types t ON t.id = bt.business_type_id
		 WHERE b.company_id = $1 GROUP BY b.id, b.code, b.name ORDER BY b.code`, co, code)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (branchView, error) {
		var x branchView
		return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Types, &x.Eligible, &x.Enabled)
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		b := &list[i]
		switch {
		case len(b.Types) == 0:
			b.Reason = "Map the branch's business type first."
		case !b.Eligible:
			b.Reason = "None of the branch's business types serves this module."
		}
		if installed && b.Enabled && m.BranchGuard != nil {
			if _, err := tx.Exec(ctx, `SAVEPOINT branch_guard`); err != nil {
				return nil, err
			}
			msg, err := m.BranchGuard(ctx, tx, b.ID)
			if _, e := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT branch_guard`); e != nil && err == nil {
				err = e
			}
			if err != nil {
				return nil, err
			}
			b.Blocker = msg
		}
	}
	return list, nil
}

func superAdmin(w http.ResponseWriter, r *http.Request) (*auth.Principal, bool) {
	p := auth.FromContext(r.Context())
	if p == nil || !p.SuperAdmin {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Installing or removing a business module changes the whole deployment; a super admin does it.")
		return nil, false
	}
	return p, true
}

// install asks for a compiled module to be installed. When the database already holds its schema at
// this package's version (a compatible reinstall after a remove), it is installed at once; otherwise
// it waits for the release step, which applies its migrations with the owner's rights.
func (h *Handler) install(w http.ResponseWriter, r *http.Request) {
	p, ok := superAdmin(w, r)
	if !ok {
		return
	}
	code := chi.URLParam(r, "code")
	m, compiled := plugin.Get(code)
	if !compiled {
		httpx.Fail(w, http.StatusConflict, "not_compiled", "This build does not carry that module; deploy a build that includes it first.")
		return
	}
	ctx := r.Context()
	var status string
	err := db.WithTx(ctx, h.pool, func(tx pgx.Tx) error {
		for _, dep := range m.Requires {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = $1 AND status = 'installed')`, dep).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return &httpx.Problem{Status: http.StatusConflict, Code: "requires", Message: "Install " + dep + " first; this module needs it."}
			}
		}
		var current string
		if err := tx.QueryRow(ctx, `SELECT status FROM plugin_installs WHERE code = $1 FOR UPDATE`, code).Scan(&current); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if current == "installed" {
			return &httpx.Problem{Status: http.StatusConflict, Code: "installed", Message: "This module is already installed."}
		}
		applied, err := plugin.SchemaVersion(ctx, tx, code)
		if err != nil {
			return err
		}
		pkg, err := plugin.PackageVersion(m)
		if err != nil {
			return err
		}
		if applied > pkg {
			return &httpx.Problem{Status: http.StatusConflict, Code: "newer_schema", Message: "The database holds a newer schema of this module than this build carries; deploy that version or later."}
		}
		status = "install_requested"
		if applied == pkg && pkg > 0 {
			status = "installed" // a compatible reinstall: the schema and every record are there
		}
		_, err = tx.Exec(ctx, `INSERT INTO plugin_installs (code, version, status, requested_by, requested_at, installed_at)
			VALUES ($1, $2, $3, $4, now(), CASE WHEN $3 = 'installed' THEN now() END)
			ON CONFLICT (code) DO UPDATE SET version = $2, status = $3, requested_by = $4, requested_at = now(),
			  installed_at = CASE WHEN $3 = 'installed' THEN now() ELSE plugin_installs.installed_at END, removed_at = NULL, removed_by = NULL`,
			code, m.Version, status, p.UserID)
		if err != nil {
			return err
		}
		uid := p.UserID
		return audit.Record(ctx, tx, audit.Entry{UserID: &uid, Action: "module.install", Entity: "business_module", EntityID: code,
			Details: map[string]any{"version": m.Version, "status": status}})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": status})
}

// remove marks an installed module removed from the deployment. It refuses while any company has it
// on (the company switch's guard already refuses that while work is in flight), while another
// installed module needs it, and without the reference of the backup taken first. Nothing is
// deleted: its schema, posted vouchers, audit and history stay for a compatible reinstall.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	p, ok := superAdmin(w, r)
	if !ok {
		return
	}
	code := chi.URLParam(r, "code")
	var in struct {
		BackupRef string `json:"backupRef"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	ref := strings.TrimSpace(in.BackupRef)
	if n := len([]rune(ref)); n < 3 || n > 200 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"backupRef": "Take a backup first and give its name or reference."})
		return
	}
	ctx := r.Context()
	err := db.WithTx(ctx, h.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM plugin_installs WHERE code = $1 FOR UPDATE`, code).Scan(&status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return &httpx.Problem{Status: http.StatusConflict, Code: "not_installed", Message: "This module is not installed."}
			}
			return err
		}
		if status != "installed" {
			return &httpx.Problem{Status: http.StatusConflict, Code: "not_installed", Message: "Only an installed module is removed."}
		}
		for _, m := range plugin.All() {
			for _, dep := range m.Requires {
				if dep != code {
					continue
				}
				var on bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = $1 AND status = 'installed')`, m.Code).Scan(&on); err != nil {
					return err
				}
				if on {
					return &httpx.Problem{Status: http.StatusConflict, Code: "required", Message: m.Name + " needs this module; remove it first."}
				}
			}
		}
		rows, err := tx.Query(ctx, `SELECT c.short_name FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id JOIN companies c ON c.id = em.company_id
			WHERE m.code = $1 ORDER BY c.short_name LIMIT 5`, code)
		if err != nil {
			return err
		}
		on, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(on) > 0 {
			return &httpx.Problem{Status: http.StatusConflict, Code: "still_on", Message: "Switch it off for every company first; it is on for " + strings.Join(on, ", ") + "."}
		}
		if _, err := tx.Exec(ctx, `UPDATE plugin_installs SET status = 'removed', removed_by = $2, removed_at = now(), backup_ref = $3 WHERE code = $1`, code, p.UserID, ref); err != nil {
			return err
		}
		uid := p.UserID
		return audit.Record(ctx, tx, audit.Entry{UserID: &uid, Action: "module.remove", Entity: "business_module", EntityID: code, Details: map[string]any{"backup": ref}})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setBranch switches an installed module on or off at one branch of a company that has it on. On
// needs a business type of the branch that serves the module; off is refused while the module has
// work in flight there.
func (h *Handler) setBranch(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This branch was not found.")
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	co := company(r)
	p := auth.FromContext(ctx)
	m, compiled := plugin.Get(code)
	err = db.InCompanyTx(ctx, h.pool, p.UserID, []uuid.UUID{co}, nil, func(tx pgx.Tx) error {
		var installed, companyOn, eligible, exists bool
		if err := tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM plugin_installs WHERE code = $1 AND status = 'installed'),
			EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $2 AND m.code = $1),
			EXISTS (SELECT 1 FROM branch_business_types x JOIN business_type_enabled_modules tem ON tem.business_type_id = x.business_type_id
			         JOIN modules mo ON mo.id = tem.module_id WHERE x.branch_id = $3 AND mo.code = $1),
			EXISTS (SELECT 1 FROM branches WHERE id = $3 AND company_id = $2)`, code, co, branch).Scan(&installed, &companyOn, &eligible, &exists); err != nil {
			return err
		}
		switch {
		case !exists:
			return pgx.ErrNoRows
		case !compiled || !installed:
			return &httpx.Problem{Status: http.StatusConflict, Code: "not_installed", Message: "This module is not installed."}
		case in.Enabled && !companyOn:
			return &httpx.Problem{Status: http.StatusConflict, Code: "company_off", Message: "Switch the module on for the company first."}
		case in.Enabled && !eligible:
			return &httpx.Problem{Status: http.StatusConflict, Code: "not_eligible", Message: "None of the branch's business types serves this module; map a type that does first."}
		}
		if !in.Enabled && m.BranchGuard != nil {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.company_ids', $1, true)`, "{"+co.String()+"}"); err != nil {
				return err
			}
			msg, err := m.BranchGuard(ctx, tx, branch)
			if err != nil {
				return err
			}
			if msg != "" {
				return &httpx.Problem{Status: http.StatusConflict, Code: "module_busy", Message: msg}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plugin_branches (company_id, branch_id, code, enabled, changed_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (branch_id, code) DO UPDATE SET enabled = $4, changed_by = $5, changed_at = now()`, co, branch, code, in.Enabled, p.UserID); err != nil {
			return err
		}
		uid := p.UserID
		return audit.Record(ctx, tx, audit.Entry{UserID: &uid, CompanyID: &co, Action: "module.branch", Entity: "business_module", EntityID: code,
			Details: map[string]any{"branch": branch, "enabled": in.Enabled}})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var pr *httpx.Problem
	switch {
	case errors.As(err, &pr):
		httpx.Fail(w, pr.Status, pr.Code, pr.Message)
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "This entry was not found.")
	default:
		httpx.Internal(w, r, err)
	}
}
