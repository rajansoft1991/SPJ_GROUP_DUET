// Package masters serves the Master Dashboard (MASTER-02): definitions that belong to a whole group
// of companies and are shared by every company in it. The first master is Unit of Measure; UM-01 adds
// Product Group, Product Sub-Group, Product Category, Manufacturer and Packing Size (catalogue.go).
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
		r.With(need(ResUnit)).Get("/units", h.listUnits)
		r.With(need(ResUnit)).Post("/units", h.createUnit)
		r.With(need(ResUnit)).Put("/units/{unitID}", h.updateUnit)
		r.With(need(ResUnit)).Get("/units/{unitID}/history", h.unitHistory)
		h.catalogueRoutes(r)
	})
}

// needView lets a request in only with View on at least one master screen in this company. Each
// master's own routes then need View on that master (need), so a user allowed only one master never
// needs another master's right, Unit of Measure included.
func needView(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := authz.ScopeFrom(r.Context())
		ok := false
		if s != nil {
			for _, res := range masterResources() {
				ok = ok || s.Perms.Can(res, authz.View)
			}
		}
		if !ok {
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

func (q *req) rights(tx pgx.Tx) (rights, error) { return q.rightsOn(tx, ResUnit) }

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
	// Blocked: active entries not available for new use because their parent or unit is inactive.
	Blocked int    `json:"blocked"`
	Can     rights `json:"can"`
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var groupName string
	var companies int
	card := masterCard{Key: "uom", Title: "Units of measure", Path: "masters/units"}
	var cards []masterCard
	err := h.tx(q, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT g.name, (SELECT count(*) FROM companies c WHERE c.group_id = g.id)
			  FROM company_groups g WHERE g.id = $1`, q.group).Scan(&groupName, &companies); err != nil {
			return err
		}
		// Only the masters the user may view are listed (UM-01).
		if q.perms.Can(ResUnit, authz.View) {
			if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE is_active), count(*) FILTER (WHERE NOT is_active)
				  FROM units_of_measure WHERE group_id = $1`, q.group).Scan(&card.Active, &card.Inactive); err != nil {
				return err
			}
			var err error
			if card.Can, err = q.rights(tx); err != nil {
				return err
			}
			cards = append(cards, card)
		}
		more, err := q.catalogueCards(tx)
		cards = append(cards, more...)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"group":   map[string]any{"id": q.group, "name": groupName, "companies": companies},
		"masters": append([]masterCard{}, cards...),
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
	// Version goes up by one with each change. A change names the version it was made from.
	Version int `json:"version"`
}

func (h *Handler) listUnits(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	status := r.URL.Query().Get("status")
	if status != "inactive" && status != "all" {
		status = "active"
	}
	search, ok := searchTerm(r.URL.Query().Get("q"))
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "bad_search", fmt.Sprintf("Search with up to %d characters of text.", MaxSearch))
		return
	}
	var list []Unit
	var can rights
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT u.id, u.code, u.name, u.sort_order, u.is_active,
			       (SELECT count(*) FROM items i WHERE i.unit = u.code), u.updated_at, u.version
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
			err := r.Scan(&u.ID, &u.Code, &u.Name, &u.SortOrder, &u.Active, &u.Items, &u.UpdatedAt, &u.Version)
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

// MaxSearch is the longest search accepted, in characters: a whole unit name (60) fits.
const MaxSearch = 60

// searchTerm turns the search box into a LIKE pattern part. Spaces are tidied, the characters
// that LIKE treats specially are matched as themselves, and length is counted in characters, never
// bytes, so a Hindi name is never cut through a letter. A search longer than a name, or one that
// is not valid text, is refused rather than shortened.
func searchTerm(raw string) (string, bool) {
	if !utf8.ValidString(raw) {
		return "", false
	}
	s := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(s) > MaxSearch {
		return "", false
	}
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s), true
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

// unitChange is a change to one unit. Only the fields sent are changed: a status change leaves
// the name as it is now, and a rename leaves the status. Version is the version the change was
// made from; a change from an older version is refused (409) with the unit as it is now.
type unitChange struct {
	Code     *string `json:"code"`
	Name     *string `json:"name"`
	IsActive *bool   `json:"isActive"`
	Version  *int    `json:"version"`
}

// unitState is a unit as it is now, as sent back after a change or with a conflict.
type unitState struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Active  bool      `json:"active"`
	Version int       `json:"version"`
}

type conflict struct{ now unitState }

func (conflict) Error() string { return "conflict" }

func (h *Handler) updateUnit(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "unitID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This unit was not found.")
		return
	}
	var in unitChange
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the unit again and repeat the change.")
		return
	}
	if in.Name == nil && in.IsActive == nil {
		httpx.Fail(w, http.StatusBadRequest, "nothing_to_change", "Send a new name or a new status.")
		return
	}
	if in.Name != nil {
		name := strings.Join(strings.Fields(*in.Name), " ")
		if n := utf8.RuneCountInString(name); n < 2 || n > 60 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"name": "Use 2 to 60 characters."})
			return
		}
		in.Name = &name
	}
	q := begin(r)
	var now unitState
	err = h.tx(q, func(tx pgx.Tx) error {
		var old unitState
		// The group filter and the row policy both keep other groups' units out. The row lock makes
		// the version check and the write one step: a second change waits, then sees the new version.
		if err := tx.QueryRow(q.ctx, `SELECT id, code, name, is_active, version FROM units_of_measure
			 WHERE id = $1 AND group_id = $2 FOR UPDATE`,
			id, q.group).Scan(&old.ID, &old.Code, &old.Name, &old.Active, &old.Version); err != nil {
			return err
		}
		can, err := q.rights(tx)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Changing a unit changes it for every company of the group, so it needs the right to edit units given at the group.")
		}
		if in.Code != nil && strings.ToUpper(strings.TrimSpace(*in.Code)) != old.Code {
			return fieldErrors{"code": "A unit's code cannot change: items and documents store it."}
		}
		now = old
		if in.Name != nil {
			now.Name = *in.Name
		}
		if in.IsActive != nil {
			now.Active = *in.IsActive
		}
		nameChanged, activeChanged := now.Name != old.Name, now.Active != old.Active
		if !nameChanged && !activeChanged {
			now = old // nothing to save: no write, so the last editor, time, version and history stay true
			return nil
		}
		if *in.Version != old.Version {
			return conflict{now: old}
		}
		if err := tx.QueryRow(q.ctx, `UPDATE units_of_measure
			   SET name = $2, is_active = $3, updated_by = $4, updated_at = now(), version = version + 1
			 WHERE id = $1 RETURNING version`,
			id, now.Name, now.Active, q.p.UserID).Scan(&now.Version); err != nil {
			return err
		}
		// One entry per change, naming every field that changed.
		details := map[string]any{"code": old.Code, "version": now.Version}
		action := "master.uom_updated"
		if nameChanged {
			details["name"] = map[string]string{"from": old.Name, "to": now.Name}
		}
		if activeChanged {
			details["active"] = map[string]bool{"from": old.Active, "to": now.Active}
			if now.Active {
				action = "master.uom_reactivated"
			} else {
				action = "master.uom_deactivated"
			}
		}
		q.audit(tx, action, id.String(), details)
		return nil
	})
	var c conflict
	if errors.As(err, &c) {
		httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile",
			"Someone else changed this unit after you opened it. Check how it is now, then save again if you still want your change.", c.now)
		return
	}
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, now)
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

// AddUnitsInUse adds to the group's list every unit code that an item of the group uses and the
// list does not have yet, with the code as its name, after the list (the rule of migration 00039).
// A unit already on the list is left as it is, active or not. It returns how many were added. tx
// must see the items of every company of the group (db.InCompanyTx with all of them).
func AddUnitsInUse(ctx context.Context, tx pgx.Tx, group uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO units_of_measure (group_id, code, name, sort_order)
		SELECT c.group_id, i.unit, i.unit, 100
		  FROM items i JOIN companies c ON c.id = i.company_id
		 WHERE c.group_id = $1 AND i.unit ~ '^[A-Z]{2,8}$'
		 GROUP BY c.group_id, i.unit
		ON CONFLICT (group_id, code) DO NOTHING`, group)
	return tag.RowsAffected(), err
}
