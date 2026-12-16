// Package masters serves the Master Dashboard (MASTER-02): definitions that belong to a whole group
// of companies and are shared by every company in it. The first master is Unit of Measure.
//
// Rules (docs/MASTER_DASHBOARD_DESIGN.md):
//   - The group is the privacy boundary. Every query is limited to the group of the company the
//     request is made in; the database refuses other groups' rows too (row policy group_isolation).
//   - Master rights are their own screens (master.uom), given to no role by default. Seeing the
//     list needs View in this company; changing a group master needs the right held at the group
//     itself, because the change reaches every company of the group.
//   - A master right never grants a voucher right, and no voucher right grants a master right.
//   - Units are never deleted. Deactivating hides a unit from new choices only; items and documents
//     keep the unit they were saved with.
//   - Every change is in the audit log with its old and new values.
package masters

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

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

// ResUnit is the screen of the Unit of Measure master.
const ResUnit = "master.uom"

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /masters inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/masters", func(r chi.Router) {
		r.Use(needView)
		r.Get("/", h.dashboard)
		r.Get("/units", h.listUnits)
		r.Post("/units", h.createUnit)
		r.Put("/units/{unitID}", h.updateUnit)
		r.Get("/units/{unitID}/history", h.unitHistory)
	})
}

// needView lets a request in only with View on a master screen in this company.
func needView(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := authz.ScopeFrom(r.Context())
		if s == nil || !s.Perms.Can(ResUnit, authz.View) {
			httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	perms   *authz.PermissionSet
	company uuid.UUID
	group   uuid.UUID
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	return &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), perms: s.Perms,
		company: s.Perms.Company.ID, group: s.Perms.Company.GroupID}
}

// atGroup returns the actions on a screen that the user holds through roles granted at the
// group itself (not at a category, type, company or branch), valid today.
func atGroup(ctx context.Context, tx pgx.Tx, user, group uuid.UUID, resource string) (authz.Action, error) {
	var bits int64
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(bit_or(ac.bit), 0)
		  FROM role_assignments ra
		  JOIN role_permissions rp ON rp.role_id = ra.role_id
		  JOIN resources r         ON r.id = rp.resource_id AND r.code = $3
		  JOIN actions ac          ON ac.id = rp.action_id
		 WHERE ra.user_id = $1 AND ra.group_id = $2
		   AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')`,
		user, group, resource).Scan(&bits)
	return authz.Action(bits), err
}

// rights is what the user may do on the units of this group: view in this company, and create or
// edit only with the right granted at the group and not taken away in this company.
type rights struct {
	View   bool `json:"view"`
	Create bool `json:"create"`
	Edit   bool `json:"edit"`
}

func (q *req) rights(tx pgx.Tx) (rights, error) {
	out := rights{View: q.perms.Can(ResUnit, authz.View)}
	if q.perms.SuperAdmin {
		out.Create, out.Edit = q.perms.Can(ResUnit, authz.Create), q.perms.Can(ResUnit, authz.Edit)
		return out, nil
	}
	held, err := atGroup(q.ctx, tx, q.p.UserID, q.group, ResUnit)
	if err != nil {
		return out, err
	}
	out.Create = held&authz.Create != 0 && q.perms.Can(ResUnit, authz.Create)
	out.Edit = held&authz.Edit != 0 && q.perms.Can(ResUnit, authz.Edit)
	return out, nil
}

// tx runs fn under the row policies of this company, which limit units to its group.
func (h *Handler) tx(q *req, fn func(pgx.Tx) error) error {
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, fn)
}

func (q *req) audit(tx pgx.Tx, action, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: "uom",
		EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

// ---- Dashboard ----

type masterCard struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Path     string `json:"path"`
	Active   int    `json:"active"`
	Inactive int    `json:"inactive"`
	Can      rights `json:"can"`
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var groupName string
	var companies int
	card := masterCard{Key: "uom", Title: "Units of measure", Path: "masters/units"}
	err := h.tx(q, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT g.name, (SELECT count(*) FROM companies c WHERE c.group_id = g.id)
			  FROM company_groups g WHERE g.id = $1`, q.group).Scan(&groupName, &companies); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE is_active), count(*) FILTER (WHERE NOT is_active)
			  FROM units_of_measure WHERE group_id = $1`, q.group).Scan(&card.Active, &card.Inactive); err != nil {
			return err
		}
		var err error
		card.Can, err = q.rights(tx)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"group":   map[string]any{"id": q.group, "name": groupName, "companies": companies},
		"masters": []masterCard{card},
	})
}

// ---- Units ----

type Unit struct {
	ID        uuid.UUID  `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	SortOrder int        `json:"sortOrder"`
	Active    bool       `json:"active"`
	Items     int        `json:"items"` // items of this company that use it
	UpdatedAt *time.Time `json:"updatedAt"`
}

func (h *Handler) listUnits(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	status := r.URL.Query().Get("status")
	if status != "inactive" && status != "all" {
		status = "active"
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(search) > 40 {
		search = search[:40]
	}
	var list []Unit
	var can rights
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT u.id, u.code, u.name, u.sort_order, u.is_active,
			       (SELECT count(*) FROM items i WHERE i.unit = u.code), u.updated_at
			  FROM units_of_measure u
			 WHERE u.group_id = $1
			   AND ($2 = 'all' OR u.is_active = ($2 = 'active'))
			   AND ($3 = '' OR u.code ILIKE $3 || '%' OR u.name ILIKE '%' || $3 || '%')
			 ORDER BY u.sort_order, u.code`, q.group, status, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Unit, error) {
			var u Unit
			err := r.Scan(&u.ID, &u.Code, &u.Name, &u.SortOrder, &u.Active, &u.Items, &u.UpdatedAt)
			return u, err
		})
		if err != nil {
			return err
		}
		can, err = q.rights(tx)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []Unit{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"units": list, "can": can})
}

type unitInput struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive *bool  `json:"isActive"`
}

var unitCode = regexp.MustCompile(`^[A-Z]{2,8}$`)

func (in *unitInput) check(creating bool) map[string]string {
	in.Code, in.Name = strings.ToUpper(strings.TrimSpace(in.Code)), strings.Join(strings.Fields(in.Name), " ")
	f := map[string]string{}
	if creating && !unitCode.MatchString(in.Code) {
		f["code"] = "Use 2 to 8 capital letters, like BAG or KGS."
	}
	if n := len([]rune(in.Name)); n < 2 || n > 60 {
		f["name"] = "Use 2 to 60 characters."
	}
	return f
}

func forbidden(msg string) error {
	return &httpx.Problem{Status: http.StatusForbidden, Code: "forbidden", Message: msg}
}

type fieldErrors map[string]string

func (fieldErrors) Error() string { return "validation" }

func reply(w http.ResponseWriter, r *http.Request, err error) {
	var fe fieldErrors
	if errors.As(err, &fe) {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fe)
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This unit was not found.")
		return
	}
	httpx.Internal(w, r, err)
}

func (h *Handler) createUnit(w http.ResponseWriter, r *http.Request) {
	var in unitInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.check(true); len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	err = h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rights(tx)
		if err != nil {
			return err
		}
		if !can.Create {
			return forbidden("Adding a unit changes it for every company of the group, so it needs the right to add units given at the group.")
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO units_of_measure (id, group_id, code, name, sort_order, created_by)
			VALUES ($1, $2, $3, $4, (SELECT COALESCE(max(sort_order), 0) + 1 FROM units_of_measure WHERE group_id = $2), $5)`,
			id, q.group, in.Code, in.Name, q.p.UserID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return fieldErrors{"code": fmt.Sprintf("The group already has the unit %s.", in.Code)}
			}
			return err
		}
		q.audit(tx, "master.uom_created", id.String(), map[string]any{"code": in.Code, "name": in.Name})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "code": in.Code})
}

func (h *Handler) updateUnit(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "unitID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This unit was not found.")
		return
	}
	var in unitInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.check(false); len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	err = h.tx(q, func(tx pgx.Tx) error {
		var old struct {
			code, name string
			active     bool
		}
		// The group filter and the row policy both keep other groups' units out.
		if err := tx.QueryRow(q.ctx, `SELECT code, name, is_active FROM units_of_measure WHERE id = $1 AND group_id = $2 FOR UPDATE`,
			id, q.group).Scan(&old.code, &old.name, &old.active); err != nil {
			return err
		}
		can, err := q.rights(tx)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Changing a unit changes it for every company of the group, so it needs the right to edit units given at the group.")
		}
		if in.Code != "" && in.Code != old.code {
			return fieldErrors{"code": "A unit's code cannot change: items and documents store it."}
		}
		active := old.active
		if in.IsActive != nil {
			active = *in.IsActive
		}
		if _, err := tx.Exec(q.ctx, `UPDATE units_of_measure SET name = $2, is_active = $3, updated_by = $4, updated_at = now() WHERE id = $1`,
			id, in.Name, active, q.p.UserID); err != nil {
			return err
		}
		details := map[string]any{"code": old.code}
		changed := false
		if old.name != in.Name {
			details["name"] = map[string]string{"from": old.name, "to": in.Name}
			changed = true
		}
		action := "master.uom_updated"
		if old.active != active {
			details["active"] = map[string]bool{"from": old.active, "to": active}
			changed = true
			if active {
				action = "master.uom_reactivated"
			} else {
				action = "master.uom_deactivated"
			}
		}
		if changed {
			q.audit(tx, action, id.String(), details)
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id})
}

type historyRow struct {
	At       time.Time      `json:"at"`
	Action   string         `json:"action"`
	Details  map[string]any `json:"details"`
	UserName *string        `json:"userName"`
	Company  *string        `json:"company"`
}

// unitHistory lists the audit entries of one unit, made in any company of the group.
func (h *Handler) unitHistory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "unitID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This unit was not found.")
		return
	}
	q := begin(r)
	var list []historyRow
	err = h.tx(q, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM units_of_measure WHERE id = $1 AND group_id = $2)`,
			id, q.group).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.at, l.action, l.details, u.full_name, c.short_name
			  FROM audit_log l
			  LEFT JOIN users u     ON u.id = l.user_id
			  LEFT JOIN companies c ON c.id = l.company_id
			 WHERE l.entity = 'uom' AND l.entity_id = $1 AND l.action LIKE 'master.uom_%'
			   AND l.company_id IN (SELECT id FROM companies WHERE group_id = $2)
			 ORDER BY l.id DESC LIMIT 100`, id.String(), q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (historyRow, error) {
			var x historyRow
			err := r.Scan(&x.At, &x.Action, &x.Details, &x.UserName, &x.Company)
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if list == nil {
		list = []historyRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
}

// ---- Use by other screens ----

// UnitChoice is one unit as other screens offer it.
type UnitChoice struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// ActiveUnits lists the active units of the company's group, in their order. tx must be a company
// transaction (db.InCompanyTx) of that company.
func ActiveUnits(ctx context.Context, tx pgx.Tx, company uuid.UUID) ([]UnitChoice, error) {
	rows, err := tx.Query(ctx, `
		SELECT u.code, u.name FROM units_of_measure u
		 WHERE u.group_id = (SELECT group_id FROM companies WHERE id = $1) AND u.is_active
		 ORDER BY u.sort_order, u.code`, company)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UnitChoice])
}

// UnitActive reports whether code is an active unit of the company's group.
func UnitActive(ctx context.Context, tx pgx.Tx, company uuid.UUID, code string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM units_of_measure u
		                WHERE u.group_id = (SELECT group_id FROM companies WHERE id = $1) AND u.code = $2 AND u.is_active)`,
		company, code).Scan(&ok)
	return ok, err
}
