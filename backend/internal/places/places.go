// Package places holds two company masters of the common business (Duet D2.5): godowns with
// their bins inside a branch, and cost centres. A godown is a place inside a branch, never a new
// level of the organisation; a cost centre never grants access. Stock and postings that name them
// belong to the stock and ledger contracts; this package keeps the lists.
package places

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

const (
	ResGodown = "inventory.godown"
	ResCentre = "finance.cost_centre"
)

var (
	codePattern    = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{1,19}$`)
	binCodePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,19}$`)
	storageTypes   = map[string]bool{"godown": true, "shed": true, "yard": true, "tank": true, "cold_store": true, "counter": true, "other": true}
)

type Handler struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts the lists under the company. They sit under their own paths so the inventory and
// finance routers stay untouched.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/places", func(r chi.Router) {
		r.With(authz.Require(ResGodown, authz.View)).Get("/godowns", h.listGodowns)
		r.With(authz.Require(ResGodown, authz.Create)).Post("/godowns", h.createGodown)
		r.With(authz.Require(ResGodown, authz.Edit)).Put("/godowns/{godownID}", h.updateGodown)
		r.With(authz.Require(ResGodown, authz.View)).Get("/godowns/{godownID}/bins", h.listBins)
		r.With(authz.Require(ResGodown, authz.Create)).Post("/godowns/{godownID}/bins", h.createBin)
		r.With(authz.Require(ResGodown, authz.Edit)).Put("/godowns/{godownID}/bins/{binID}", h.updateBin)
		r.With(authz.Require(ResCentre, authz.View)).Get("/cost-centres", h.listCentres)
		r.With(authz.Require(ResCentre, authz.Create)).Post("/cost-centres", h.createCentre)
		r.With(authz.Require(ResCentre, authz.Edit)).Put("/cost-centres/{centreID}", h.updateCentre)
	})
}

type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	perms   *authz.PermissionSet
	company uuid.UUID
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	return &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), perms: s.Perms, company: s.Perms.Company.ID}
}

var errNoAccess = errors.New("no access")

type fieldErrors map[string]string

func (fieldErrors) Error() string { return "validation" }

type notFound string

func (n notFound) Error() string { return string(n) }

// tx limits the transaction to the company and to the branches where the action is allowed.
func (h *Handler) tx(q *req, res string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(res, a)
	if !all && len(ids) == 0 {
		return errNoAccess
	}
	if all {
		ids = nil
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, fn)
}

func (q *req) audit(tx pgx.Tx, action, entity, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: entity, EntityID: id,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func reply(w http.ResponseWriter, r *http.Request, err error, dup func(*pgconn.PgError) fieldErrors) {
	var fe fieldErrors
	var nf notFound
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &fe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fe)
	case errors.As(err, &nf):
		httpx.Fail(w, http.StatusNotFound, "not_found", string(nf))
	case errors.Is(err, errNoAccess):
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
	case errors.Is(err, errChanged):
		httpx.Fail(w, http.StatusConflict, "changed_meanwhile", "Someone else changed this entry. Open it again and repeat your change.")
	case errors.As(err, &pg) && pg.Code == "23505" && dup != nil:
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", dup(pg))
	default:
		httpx.Internal(w, r, err)
	}
}

var errChanged = errors.New("changed meanwhile")

func tidy(s string) string { return strings.Join(strings.Fields(s), " ") }

func checkName(f fieldErrors, name string, min int) string {
	n := tidy(name)
	if c := utf8.RuneCountInString(n); c < min || c > 80 {
		f["name"] = fmt.Sprintf("Use %d to 80 characters.", min)
	}
	return n
}

func optional(s *string, max int, f fieldErrors, field string) *string {
	if s == nil {
		return nil
	}
	v := tidy(*s)
	if v == "" {
		return nil
	}
	if utf8.RuneCountInString(v) > max {
		f[field] = fmt.Sprintf("Use at most %d characters.", max)
	}
	return &v
}

// ---------- Godowns ----------

type Godown struct {
	ID          uuid.UUID  `json:"id"`
	BranchID    uuid.UUID  `json:"branchId"`
	Branch      string     `json:"branch"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	StorageType string     `json:"storageType"`
	Capacity    *string    `json:"capacity"`
	Active      bool       `json:"active"`
	Bins        int        `json:"bins"`
	Version     int        `json:"version"`
	CreatedBy   *string    `json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedBy   *string    `json:"updatedBy"`
	UpdatedAt   *time.Time `json:"updatedAt"`
}

const godownSelect = `SELECT g.id, g.branch_id, b.name, g.code, g.name, g.storage_type, g.capacity, g.is_active,
	(SELECT count(*) FROM godown_bins x WHERE x.godown_id = g.id), g.version, cu.full_name, g.created_at, uu.full_name, g.updated_at
  FROM godowns g JOIN branches b ON b.id = g.branch_id
  LEFT JOIN users cu ON cu.id = g.created_by LEFT JOIN users uu ON uu.id = g.updated_by`

func scanGodown(r pgx.Row) (Godown, error) {
	var g Godown
	err := r.Scan(&g.ID, &g.BranchID, &g.Branch, &g.Code, &g.Name, &g.StorageType, &g.Capacity, &g.Active, &g.Bins, &g.Version, &g.CreatedBy, &g.CreatedAt, &g.UpdatedBy, &g.UpdatedAt)
	return g, err
}

func (h *Handler) listGodowns(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch := r.URL.Query().Get("branch")
	status := r.URL.Query().Get("status")
	var out []Godown
	err := h.tx(q, ResGodown, authz.View, func(tx pgx.Tx) error {
		where, args := ` WHERE g.company_id = $1`, []any{q.company}
		if branch != "" {
			id, err := uuid.Parse(branch)
			if err != nil {
				return fieldErrors{"branch": "Choose a branch."}
			}
			args = append(args, id)
			where += fmt.Sprintf(" AND g.branch_id = $%d", len(args))
		}
		switch status {
		case "active":
			where += " AND g.is_active"
		case "inactive":
			where += " AND NOT g.is_active"
		}
		rows, err := tx.Query(q.ctx, godownSelect+where+` ORDER BY b.name, g.code`, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Godown, error) { return scanGodown(r) })
		return err
	})
	if err != nil {
		reply(w, r, err, nil)
		return
	}
	if out == nil {
		out = []Godown{}
	}
	can := map[string]bool{"create": q.perms.Can(ResGodown, authz.Create), "edit": q.perms.Can(ResGodown, authz.Edit)}
	httpx.JSON(w, http.StatusOK, map[string]any{"godowns": out, "can": can})
}

type godownInput struct {
	BranchID    string  `json:"branchId"`
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	StorageType string  `json:"storageType"`
	Capacity    *string `json:"capacity"`
	Active      *bool   `json:"active"`
	Version     int     `json:"version"`
}

func (in *godownInput) check(f fieldErrors) (string, string, *string) {
	name := checkName(f, in.Name, 2)
	st := in.StorageType
	if st == "" {
		st = "godown"
	}
	if !storageTypes[st] {
		f["storageType"] = "Choose a storage type."
	}
	return name, st, optional(in.Capacity, 40, f, "capacity")
}

func godownDup(pg *pgconn.PgError) fieldErrors {
	if strings.HasSuffix(pg.ConstraintName, "_name_key") {
		return fieldErrors{"name": "This branch already has a godown with this name."}
	}
	return fieldErrors{"code": "This branch already has a godown with this code."}
}

func (h *Handler) createGodown(w http.ResponseWriter, r *http.Request) {
	var in godownInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 2 to 20 capital letters, digits, - or _. It cannot change later."
	}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil {
		f["branchId"] = "Choose a branch."
	}
	name, st, capacity := in.check(f)
	if len(f) > 0 {
		reply(w, r, f, nil)
		return
	}
	var out Godown
	err = h.tx(q, ResGodown, authz.Create, func(tx pgx.Tx) error {
		var active bool
		// The branch must be one this person may add godowns at; the row limit hides the others.
		all, ids := q.perms.Branches(ResGodown, authz.Create)
		allowed := all
		for _, id := range ids {
			allowed = allowed || id == branch
		}
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM branches WHERE id = $1 AND company_id = $2`, branch, q.company).Scan(&active); errors.Is(err, pgx.ErrNoRows) || !allowed {
			return fieldErrors{"branchId": "Choose a branch of this company where you may add godowns."}
		} else if err != nil {
			return err
		}
		if !active {
			return fieldErrors{"branchId": "This branch is closed."}
		}
		id := uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO godowns (id, company_id, branch_id, code, name, storage_type, capacity, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, q.company, branch, code, name, st, capacity, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "inventory.godown_created", "godown", id.String(), map[string]any{"code": code, "name": name, "branch": branch, "storageType": st})
		var err error
		out, err = scanGodown(tx.QueryRow(q.ctx, godownSelect+` WHERE g.id = $1`, id))
		return err
	})
	if err != nil {
		reply(w, r, err, godownDup)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateGodown(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "godownID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This godown was not found.")
		return
	}
	var in godownInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	name, st, capacity := in.check(f)
	if len(f) > 0 {
		reply(w, r, f, nil)
		return
	}
	var out Godown
	err = h.tx(q, ResGodown, authz.Edit, func(tx pgx.Tx) error {
		old, err := scanGodown(tx.QueryRow(q.ctx, godownSelect+` WHERE g.id = $1 FOR UPDATE OF g`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("This godown was not found.")
		}
		if err != nil {
			return err
		}
		active := old.Active
		if in.Active != nil {
			active = *in.Active
		}
		changes := map[string]any{}
		diff := func(k string, a, b any) {
			if fmt.Sprint(a) != fmt.Sprint(b) {
				changes[k] = map[string]any{"from": a, "to": b}
			}
		}
		diff("name", old.Name, name)
		diff("storageType", old.StorageType, st)
		diff("capacity", deref(old.Capacity), deref(capacity))
		diff("active", old.Active, active)
		if len(changes) == 0 {
			out = old
			return nil
		}
		if in.Version != old.Version {
			return errChanged
		}
		if _, err := tx.Exec(q.ctx, `UPDATE godowns SET name = $2, storage_type = $3, capacity = $4, is_active = $5, version = version + 1,
			updated_by = $6, updated_at = now() WHERE id = $1`, id, name, st, capacity, active, q.p.UserID); err != nil {
			return err
		}
		changes["code"] = old.Code
		q.audit(tx, "inventory.godown_updated", "godown", id.String(), changes)
		out, err = scanGodown(tx.QueryRow(q.ctx, godownSelect+` WHERE g.id = $1`, id))
		return err
	})
	if err != nil {
		reply(w, r, err, godownDup)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ---------- Bins ----------

type Bin struct {
	ID        uuid.UUID  `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Capacity  *string    `json:"capacity"`
	Active    bool       `json:"active"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

const binSelect = `SELECT id, code, name, capacity, is_active, version, created_at, updated_at FROM godown_bins`

func scanBin(r pgx.Row) (Bin, error) {
	var b Bin
	err := r.Scan(&b.ID, &b.Code, &b.Name, &b.Capacity, &b.Active, &b.Version, &b.CreatedAt, &b.UpdatedAt)
	return b, err
}

// godownVisible checks that the godown is in the company and in a branch the row limit lets through.
func godownVisible(q *req, tx pgx.Tx, id uuid.UUID, lock bool) (Godown, error) {
	s := godownSelect + ` WHERE g.id = $1`
	if lock {
		s += ` FOR SHARE OF g`
	}
	g, err := scanGodown(tx.QueryRow(q.ctx, s, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return g, notFound("This godown was not found.")
	}
	return g, err
}

func (h *Handler) listBins(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "godownID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This godown was not found.")
		return
	}
	q := begin(r)
	var out []Bin
	err = h.tx(q, ResGodown, authz.View, func(tx pgx.Tx) error {
		if _, err := godownVisible(q, tx, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, binSelect+` WHERE godown_id = $1 ORDER BY code`, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Bin, error) { return scanBin(r) })
		return err
	})
	if err != nil {
		reply(w, r, err, nil)
		return
	}
	if out == nil {
		out = []Bin{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bins": out})
}

type binInput struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Capacity *string `json:"capacity"`
	Active   *bool   `json:"active"`
	Version  int     `json:"version"`
}

func binDup(*pgconn.PgError) fieldErrors {
	return fieldErrors{"code": "This godown already has a bin with this code."}
}

func (h *Handler) createBin(w http.ResponseWriter, r *http.Request) {
	gid, err := uuid.Parse(chi.URLParam(r, "godownID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This godown was not found.")
		return
	}
	var in binInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !binCodePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _. It cannot change later."
	}
	name := checkName(f, in.Name, 1)
	capacity := optional(in.Capacity, 40, f, "capacity")
	if len(f) > 0 {
		reply(w, r, f, nil)
		return
	}
	var out Bin
	err = h.tx(q, ResGodown, authz.Create, func(tx pgx.Tx) error {
		g, err := godownVisible(q, tx, gid, true)
		if err != nil {
			return err
		}
		if !g.Active {
			return fieldErrors{"code": "This godown is inactive."}
		}
		id := uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO godown_bins (id, company_id, godown_id, code, name, capacity, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, q.company, gid, code, name, capacity, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "inventory.bin_created", "godown", gid.String(), map[string]any{"godown": g.Code, "bin": code, "name": name})
		out, err = scanBin(tx.QueryRow(q.ctx, binSelect+` WHERE id = $1`, id))
		return err
	})
	if err != nil {
		reply(w, r, err, binDup)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateBin(w http.ResponseWriter, r *http.Request) {
	gid, err1 := uuid.Parse(chi.URLParam(r, "godownID"))
	bid, err2 := uuid.Parse(chi.URLParam(r, "binID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This bin was not found.")
		return
	}
	var in binInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	name := checkName(f, in.Name, 1)
	capacity := optional(in.Capacity, 40, f, "capacity")
	if len(f) > 0 {
		reply(w, r, f, nil)
		return
	}
	var out Bin
	err := h.tx(q, ResGodown, authz.Edit, func(tx pgx.Tx) error {
		g, err := godownVisible(q, tx, gid, true)
		if err != nil {
			return err
		}
		old, err := scanBin(tx.QueryRow(q.ctx, binSelect+` WHERE id = $1 AND godown_id = $2 FOR UPDATE`, bid, gid))
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("This bin was not found.")
		}
		if err != nil {
			return err
		}
		active := old.Active
		if in.Active != nil {
			active = *in.Active
		}
		if old.Name == name && deref(old.Capacity) == deref(capacity) && old.Active == active {
			out = old
			return nil
		}
		if in.Version != old.Version {
			return errChanged
		}
		if _, err := tx.Exec(q.ctx, `UPDATE godown_bins SET name = $2, capacity = $3, is_active = $4, version = version + 1, updated_by = $5, updated_at = now() WHERE id = $1`,
			bid, name, capacity, active, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "inventory.bin_updated", "godown", gid.String(), map[string]any{"godown": g.Code, "bin": old.Code,
			"name": map[string]any{"from": old.Name, "to": name}, "active": map[string]any{"from": old.Active, "to": active}})
		out, err = scanBin(tx.QueryRow(q.ctx, binSelect+` WHERE id = $1`, bid))
		return err
	})
	if err != nil {
		reply(w, r, err, binDup)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---------- Cost centres ----------

type Centre struct {
	ID        uuid.UUID  `json:"id"`
	ParentID  *uuid.UUID `json:"parentId"`
	Parent    *string    `json:"parent"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Active    bool       `json:"active"`
	Version   int        `json:"version"`
	CreatedBy *string    `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedBy *string    `json:"updatedBy"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

const centreSelect = `SELECT c.id, c.parent_id, p.code, c.code, c.name, c.is_active, c.version, cu.full_name, c.created_at, uu.full_name, c.updated_at
  FROM cost_centres c LEFT JOIN cost_centres p ON p.id = c.parent_id
  LEFT JOIN users cu ON cu.id = c.created_by LEFT JOIN users uu ON uu.id = c.updated_by`

func scanCentre(r pgx.Row) (Centre, error) {
	var c Centre
	err := r.Scan(&c.ID, &c.ParentID, &c.Parent, &c.Code, &c.Name, &c.Active, &c.Version, &c.CreatedBy, &c.CreatedAt, &c.UpdatedBy, &c.UpdatedAt)
	return c, err
}

// centreTx runs over the whole company: a cost centre has no branch.
func (h *Handler) centreTx(q *req, a authz.Action, fn func(pgx.Tx) error) error {
	if all, ids := q.perms.Branches(ResCentre, a); !all && len(ids) == 0 {
		return errNoAccess
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, fn)
}

func (h *Handler) listCentres(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var out []Centre
	err := h.centreTx(q, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, centreSelect+` WHERE c.company_id = $1 ORDER BY COALESCE(p.code, c.code), c.parent_id NULLS FIRST, c.code`, q.company)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Centre, error) { return scanCentre(r) })
		return err
	})
	if err != nil {
		reply(w, r, err, nil)
		return
	}
	if out == nil {
		out = []Centre{}
	}
	can := map[string]bool{"create": q.perms.Can(ResCentre, authz.Create), "edit": q.perms.Can(ResCentre, authz.Edit)}
	httpx.JSON(w, http.StatusOK, map[string]any{"centres": out, "can": can})
}

type centreInput struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	ParentID *string `json:"parentId"`
	Active   *bool   `json:"active"`
	Version  int     `json:"version"`
}

func centreDup(pg *pgconn.PgError) fieldErrors {
	if strings.HasSuffix(pg.ConstraintName, "_name_key") {
		return fieldErrors{"name": "This company already has a cost centre with this name."}
	}
	return fieldErrors{"code": "This company already has a cost centre with this code."}
}

// parentOf checks a chosen parent: active, of this company, itself at the top (one category level).
func parentOf(q *req, tx pgx.Tx, raw *string, self *uuid.UUID) (*uuid.UUID, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(*raw)
	if err != nil {
		return nil, fieldErrors{"parentId": "Choose a cost category."}
	}
	if self != nil && id == *self {
		return nil, fieldErrors{"parentId": "A cost centre cannot be its own category."}
	}
	var active bool
	var grand *uuid.UUID
	err = tx.QueryRow(q.ctx, `SELECT is_active, parent_id FROM cost_centres WHERE id = $1 AND company_id = $2 FOR SHARE`, id, q.company).Scan(&active, &grand)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, fieldErrors{"parentId": "Choose a cost category of this company."}
	case err != nil:
		return nil, err
	case !active:
		return nil, fieldErrors{"parentId": "This cost category is inactive."}
	case grand != nil:
		return nil, fieldErrors{"parentId": "Choose a top-level cost centre as the category."}
	}
	return &id, nil
}

func (h *Handler) createCentre(w http.ResponseWriter, r *http.Request) {
	var in centreInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 2 to 20 capital letters, digits, - or _. It cannot change later."
	}
	name := checkName(f, in.Name, 2)
	if len(f) > 0 {
		reply(w, r, f, nil)
		return
	}
	var out Centre
	err := h.centreTx(q, authz.Create, func(tx pgx.Tx) error {
		parent, err := parentOf(q, tx, in.ParentID, nil)
		if err != nil {
			return err
		}
		id := uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO cost_centres (id, company_id, parent_id, code, name, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, q.company, parent, code, name, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.cost_centre_created", "cost_centre", id.String(), map[string]any{"code": code, "name": name, "parent": parent})
		out, err = scanCentre(tx.QueryRow(q.ctx, centreSelect+` WHERE c.id = $1`, id))
		return err
	})
	if err != nil {
		reply(w, r, err, centreDup)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateCentre(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "centreID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This cost centre was not found.")
		return
	}
	var in centreInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	name := checkName(f, in.Name, 2)
	if len(f) > 0 {
		reply(w, r, f, nil)
		return
	}
	var out Centre
	err = h.centreTx(q, authz.Edit, func(tx pgx.Tx) error {
		old, err := scanCentre(tx.QueryRow(q.ctx, centreSelect+` WHERE c.id = $1 FOR UPDATE OF c`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("This cost centre was not found.")
		}
		if err != nil {
			return err
		}
		parent := old.ParentID
		if in.ParentID != nil {
			if parent, err = parentOf(q, tx, in.ParentID, &id); err != nil {
				return err
			}
			var children int
			if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM cost_centres WHERE parent_id = $1`, id).Scan(&children); err != nil {
				return err
			}
			if parent != nil && children > 0 {
				return fieldErrors{"parentId": "This centre is the category of other centres, so it stays at the top."}
			}
		}
		active := old.Active
		if in.Active != nil {
			active = *in.Active
		}
		same := old.Name == name && old.Active == active && ((old.ParentID == nil) == (parent == nil)) && (parent == nil || *old.ParentID == *parent)
		if same {
			out = old
			return nil
		}
		if in.Version != old.Version {
			return errChanged
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cost_centres SET name = $2, parent_id = $3, is_active = $4, version = version + 1, updated_by = $5, updated_at = now() WHERE id = $1`,
			id, name, parent, active, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.cost_centre_updated", "cost_centre", id.String(), map[string]any{"code": old.Code,
			"name": map[string]any{"from": old.Name, "to": name}, "active": map[string]any{"from": old.Active, "to": active}, "parent": map[string]any{"from": old.ParentID, "to": parent}})
		out, err = scanCentre(tx.QueryRow(q.ctx, centreSelect+` WHERE c.id = $1`, id))
		return err
	})
	if err != nil {
		reply(w, r, err, centreDup)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
