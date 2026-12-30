// Package sampleyard is Sample yard, a small synthetic plug-in business module (Duet D3, demo
// branch). It proves that two independently managed modules run in one deployment beside the Fuel
// station: it has its own schema, permission and route, and is switched on per company and branch.
// It holds only short notes against a branch.
package sampleyard

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/plugin"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const resNotes = "yard.notes"

func init() {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err)
	}
	plugin.RegisterModule(plugin.Module{Code: "yard", Name: "Sample yard", Version: "0.1.0", Migrations: sub, TablePrefix: "yard_", Sort: 90,
		Mount: func(pool *pgxpool.Pool, r chi.Router) {
			h := &handler{pool: pool}
			r.Route("/yard", func(r chi.Router) {
				r.With(authz.Require(resNotes, authz.View)).Get("/notes", h.list)
				r.With(authz.Require(resNotes, authz.Create)).Post("/notes", h.create)
			})
		}})
}

type handler struct{ pool *pgxpool.Pool }

type note struct {
	ID        uuid.UUID `json:"id"`
	BranchID  uuid.UUID `json:"branchId"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"createdAt"`
}

// on says whether the module is switched on at the branch, and the user may act there.
func on(r *http.Request, tx pgx.Tx, company, branch uuid.UUID, a authz.Action) (bool, error) {
	all, ids := authz.ScopeFrom(r.Context()).Perms.Branches(resNotes, a)
	allowed := all
	for _, id := range ids {
		allowed = allowed || id == branch
	}
	if !allowed {
		return false, nil
	}
	// Under the module's lock, so a switch-off or remove and this request run one after the other.
	if err := plugin.UseLock(r.Context(), tx, "yard", company); err != nil {
		return false, err
	}
	on, reason, err := plugin.ActiveState(r.Context(), tx, "yard", company, []uuid.UUID{branch})
	return reason == "" && on[branch], err
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"branch": "Choose a branch."})
		return
	}
	s := authz.ScopeFrom(r.Context())
	out := []note{}
	err = db.InCompanyTx(r.Context(), h.pool, auth.FromContext(r.Context()).UserID, []uuid.UUID{s.Perms.Company.ID}, nil, func(tx pgx.Tx) error {
		if ok, err := on(r, tx, s.Perms.Company.ID, branch, authz.View); err != nil || !ok {
			if err == nil {
				err = errOff
			}
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT id, branch_id, note, created_at FROM yard_notes WHERE branch_id = $1 ORDER BY created_at DESC LIMIT 100`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (note, error) {
			var x note
			return x, r.Scan(&x.ID, &x.BranchID, &x.Note, &x.CreatedAt)
		})
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string `json:"branchId"`
		Note     string `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	branch, err := uuid.Parse(in.BranchID)
	text := strings.TrimSpace(in.Note)
	if err != nil || text == "" || len([]rune(text)) > 200 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"note": "Choose a branch and write up to 200 characters."})
		return
	}
	s := authz.ScopeFrom(r.Context())
	p := auth.FromContext(r.Context())
	var out note
	err = db.InCompanyTx(r.Context(), h.pool, p.UserID, []uuid.UUID{s.Perms.Company.ID}, nil, func(tx pgx.Tx) error {
		if ok, err := on(r, tx, s.Perms.Company.ID, branch, authz.Create); err != nil || !ok {
			if err == nil {
				err = errOff
			}
			return err
		}
		return tx.QueryRow(r.Context(), `INSERT INTO yard_notes (company_id, branch_id, note, created_by) VALUES ($1, $2, $3, $4) RETURNING id, branch_id, note, created_at`,
			s.Perms.Company.ID, branch, text, p.UserID).Scan(&out.ID, &out.BranchID, &out.Note, &out.CreatedAt)
	})
	if err != nil {
		fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

type offErr struct{}

func (offErr) Error() string { return "off" }

var errOff = offErr{}

func fail(w http.ResponseWriter, err error) {
	if _, ok := err.(offErr); ok {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Sample yard is not switched on at this branch for you.")
		return
	}
	httpx.Fail(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}
