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
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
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
	// engine answers the user's rights in another company of the group (PARTY-03 balances). Its
	// cache keeps a set at most 30 seconds, within the 60-second revocation rule (B05 F26).
	engine *authz.Engine
}

func NewHandler(pool *pgxpool.Pool) *Handler {
	return &Handler{pool: pool, engine: authz.NewEngine(pool)}
}

// Routes mounts /masters inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) { h.mount(r, false) }

// GroupRoutes mounts /masters inside /g/{groupID}. Item linking stays on the company routes.
func (h *Handler) GroupRoutes(r chi.Router) { h.mount(r, true) }

func (h *Handler) mount(r chi.Router, groupOnly bool) {
	r.Route("/masters", func(r chi.Router) {
		r.Use(needView)
		r.Get("/", h.dashboard)
		r.Get("/session", h.session)
		r.With(need(ResUnit)).Get("/units", h.listUnits)
		r.With(need(ResUnit)).Post("/units", h.createUnit)
		r.With(need(ResUnit)).Put("/units/{unitID}", h.updateUnit)
		r.With(need(ResUnit)).Get("/units/{unitID}/history", h.unitHistory)
		h.catalogueRoutes(r)
		h.refRoutes(r)
		h.taxRuleRoutes(r)
		h.ledgerRoutes(r)
		h.productRoutes(r, groupOnly)
		if !groupOnly {
			h.partyRoutes(r)
		}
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
	ctx       context.Context
	r         *http.Request
	p         *auth.Principal
	perms     *authz.PermissionSet
	company   uuid.UUID
	group     uuid.UUID
	companies []uuid.UUID
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	group := s.Perms.Company.GroupID
	if s.Group != uuid.Nil {
		group = s.Group
	}
	companies := s.Companies
	if len(companies) == 0 {
		companies = []uuid.UUID{s.Perms.Company.ID}
	}
	return &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), perms: s.Perms,
		company: s.Perms.Company.ID, group: group, companies: companies}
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

// tx runs fn under the row policies of the companies in this request, which limit units to the group.
func (h *Handler) tx(q *req, fn func(pgx.Tx) error) error {
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, q.companies, nil, fn)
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

// session is the group master's own permission list, so the screens can open with no company chosen.
func (h *Handler) session(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var name string
	err := h.tx(q, func(tx pgx.Tx) error {
		return tx.QueryRow(q.ctx, `SELECT name FROM company_groups WHERE id = $1`, q.group).Scan(&name)
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	perms := map[string][]string{}
	for _, res := range masterResources() {
		if names := q.perms.Grants[res].Names(); len(names) > 0 {
			perms[res] = names
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"group":       map[string]any{"id": q.group, "name": name},
		"permissions": perms,
	})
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
		if err != nil {
			return err
		}
		cards = append(cards, more...)
		pc, err := q.productCard(tx)
		if err != nil {
			return err
		}
		if pc != nil {
			cards = append(cards, *pc)
		}
		ptc, err := q.partyCard(tx)
		if ptc != nil {
			cards = append(cards, *ptc)
		}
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
	unitDefinition
}

// unitDefinition is what a unit measures (UM-02): its dimension, its exact factor to the
// dimension's base (kg, L, m, m², items) and its decimals. Nil dimension means unknown.
type unitDefinition struct {
	Dimension  *string `json:"dimension"`
	BaseFactor *string `json:"baseFactor"`
	Decimals   *int    `json:"decimals"`
	// Standard: the definition is the project's own seeded one, not set by a person.
	Standard bool `json:"standard"`
	// GroupItems and Packs count what uses the unit in every company of the group. Once either is
	// above zero a known dimension and factor are locked.
	GroupItems int  `json:"groupItems"`
	Packs      int  `json:"packs"`
	Locked     bool `json:"locked"`
}

// unitDefinitionSQL reads unitDefinition for the unit u (with the lateral use counts n).
const unitDefinitionSQL = `u.dimension, trim_scale(u.base_factor)::text, u.decimals,
	(u.dimension IS NOT NULL AND u.dimension_set_by IS NULL), n.items, n.packs`
const unitUsesJoin = ` CROSS JOIN LATERAL um02_unit_uses(u.group_id, u.code) n`

func (d *unitDefinition) scanTargets() []any {
	return []any{&d.Dimension, &d.BaseFactor, &d.Decimals, &d.Standard, &d.GroupItems, &d.Packs}
}

func (d *unitDefinition) settle() { d.Locked = d.Dimension != nil && d.GroupItems+d.Packs > 0 }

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
	from, to := httpx.ListDates(r)
	var list []Unit
	var can rights
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT u.id, u.code, u.name, u.sort_order, u.is_active,
			       (SELECT count(*) FROM items i WHERE i.unit = u.code), u.updated_at, u.version, `+unitDefinitionSQL+`
			  FROM units_of_measure u`+unitUsesJoin+`
			 WHERE u.group_id = $1
			   AND ($2 = 'all' OR u.is_active = ($2 = 'active'))
			   AND ($3 = '' OR u.code ILIKE $3 || '%' OR u.name ILIKE '%' || $3 || '%')
			   AND ($4 = '' OR (u.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $4::date)
			   AND ($5 = '' OR (u.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $5::date)
			 ORDER BY u.sort_order, u.code`, q.group, status, search, from, to)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Unit, error) {
			var u Unit
			err := r.Scan(append([]any{&u.ID, &u.Code, &u.Name, &u.SortOrder, &u.Active, &u.Items, &u.UpdatedAt, &u.Version},
				u.scanTargets()...)...)
			u.settle()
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
//
// UM-02: dimension, baseFactor and decimals follow the same rule. Left out, they stay as they are;
// sent as null, they are cleared (a dimension and its factor together); dimension and baseFactor are
// always sent together.
type unitChange struct {
	Code       *string         `json:"code"`
	Name       *string         `json:"name"`
	IsActive   *bool           `json:"isActive"`
	Version    *int            `json:"version"`
	Dimension  json.RawMessage `json:"dimension"`
	BaseFactor json.RawMessage `json:"baseFactor"`
	Decimals   json.RawMessage `json:"decimals"`
}

// unitState is a unit as it is now, as sent back after a change or with a conflict.
type unitState struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Active  bool      `json:"active"`
	Version int       `json:"version"`
	unitDefinition
}

// Dimensions are what a unit can measure, with the base its factor counts in.
var Dimensions = map[string]string{"mass": "kilograms", "volume": "litres", "length": "metres", "area": "square metres", "count": "single items (NOS)"}

var factorText = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,12})?$`)

// exactFactor checks a base factor: a number above 0 with up to 12 decimals and 18 whole digits,
// read as an exact fraction and never as a float. It returns the shortest form (0.0010 → 0.001).
func exactFactor(raw string) (string, bool) {
	t := strings.TrimSpace(raw)
	if !factorText.MatchString(t) {
		return "", false
	}
	r, ok := new(big.Rat).SetString(t)
	if !ok || r.Sign() <= 0 {
		return "", false
	}
	out := r.FloatString(12)
	return strings.TrimRight(strings.TrimRight(out, "0"), "."), true
}

// definitionChange is the UM-02 part of a unit change, checked before any database work.
type definitionChange struct {
	setDefinition bool    // dimension and factor were sent
	dimension     *string // nil: clear
	factor        *string
	setDecimals   bool
	decimals      *int // nil: clear
}

func (in *unitChange) definition() (definitionChange, map[string]string) {
	var d definitionChange
	f := map[string]string{}
	isNull := func(m json.RawMessage) bool { return strings.TrimSpace(string(m)) == "null" }
	if len(in.Dimension) > 0 || len(in.BaseFactor) > 0 {
		d.setDefinition = true
		switch {
		case len(in.Dimension) > 0 && isNull(in.Dimension) && (len(in.BaseFactor) == 0 || isNull(in.BaseFactor)):
			// clear both
		case len(in.Dimension) == 0 || isNull(in.Dimension):
			f["dimension"] = "Choose what the unit measures: mass, volume, length, area or count."
		default:
			var dim string
			if json.Unmarshal(in.Dimension, &dim) != nil || Dimensions[dim] == "" {
				f["dimension"] = "Choose what the unit measures: mass, volume, length, area or count."
				break
			}
			d.dimension = &dim
			var raw string
			if len(in.BaseFactor) == 0 || isNull(in.BaseFactor) || json.Unmarshal(in.BaseFactor, &raw) != nil {
				f["baseFactor"] = fmt.Sprintf("Enter how many %s one unit is, like 50 or 0.001.", Dimensions[dim])
				break
			}
			if v, ok := exactFactor(raw); ok {
				d.factor = &v
			} else {
				f["baseFactor"] = fmt.Sprintf("Enter how many %s one unit is: a number above 0 with up to 12 decimals, like 50 or 0.001.", Dimensions[dim])
			}
		}
	}
	if len(in.Decimals) > 0 {
		d.setDecimals = true
		if !isNull(in.Decimals) {
			var n int
			if json.Unmarshal(in.Decimals, &n) != nil || n < 0 || n > 3 {
				f["decimals"] = "Choose 0 to 3 decimals."
			} else {
				d.decimals = &n
			}
		}
	}
	return d, f
}

func sameText(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
func sameInt(a, b *int) bool     { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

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
	def, df := in.definition()
	if in.Name == nil && in.IsActive == nil && !def.setDefinition && !def.setDecimals {
		httpx.Fail(w, http.StatusBadRequest, "nothing_to_change", "Send a new name, status, dimension or decimals.")
		return
	}
	if len(df) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", df)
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
		if err := tx.QueryRow(q.ctx, `SELECT u.id, u.code, u.name, u.is_active, u.version, `+unitDefinitionSQL+`
			  FROM units_of_measure u`+unitUsesJoin+`
			 WHERE u.id = $1 AND u.group_id = $2 FOR UPDATE OF u`,
			id, q.group).Scan(append([]any{&old.ID, &old.Code, &old.Name, &old.Active, &old.Version}, old.scanTargets()...)...); err != nil {
			return err
		}
		old.settle()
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
		if def.setDefinition {
			now.Dimension, now.BaseFactor = def.dimension, def.factor
		}
		if def.setDecimals {
			now.Decimals = def.decimals
		}
		nameChanged, activeChanged := now.Name != old.Name, now.Active != old.Active
		definitionChanged := !sameText(now.Dimension, old.Dimension) || !sameText(now.BaseFactor, old.BaseFactor)
		decimalsChanged := !sameInt(now.Decimals, old.Decimals)
		if !nameChanged && !activeChanged && !definitionChanged && !decimalsChanged {
			now = old // nothing to save: no write, so the last editor, time, version and history stay true
			return nil
		}
		if *in.Version != old.Version {
			return conflict{now: old}
		}
		// A known dimension and factor are locked once anything uses the unit: an item's stock or a
		// packing size was entered on that meaning. Setting one for the first time stays allowed.
		if definitionChanged && old.Locked {
			return fieldErrors{"dimension": fmt.Sprintf("%s is used by %d items and %d packing sizes in the group, so what it measures can no longer change.",
				old.Code, old.GroupItems, old.Packs)}
		}
		if decimalsChanged && now.Decimals != nil {
			var code, qty string
			err := tx.QueryRow(q.ctx, `SELECT code, trim_scale(quantity)::text FROM packing_sizes
				 WHERE group_id = $1 AND unit_code = $2 AND scale(trim_scale(quantity)) > $3 ORDER BY code LIMIT 1`,
				q.group, old.Code, *now.Decimals).Scan(&code, &qty)
			if err == nil {
				return fieldErrors{"decimals": fmt.Sprintf("Packing size %s has %s %s, which needs more decimals. Change that packing size first.", code, qty, old.Code)}
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if err := tx.QueryRow(q.ctx, `UPDATE units_of_measure
			   SET name = $2, is_active = $3, updated_by = $4, updated_at = now(), version = version + 1,
			       dimension = $5, base_factor = $6::numeric, decimals = $7,
			       dimension_set_by = CASE WHEN $8 THEN $4 ELSE dimension_set_by END,
			       dimension_set_at = CASE WHEN $8 THEN now() ELSE dimension_set_at END
			 WHERE id = $1 RETURNING version`,
			id, now.Name, now.Active, q.p.UserID, now.Dimension, now.BaseFactor, now.Decimals, definitionChanged).Scan(&now.Version); err != nil {
			return err
		}
		if definitionChanged {
			now.Standard = false
		}
		now.settle()
		// One entry per change, naming every field that changed.
		details := map[string]any{"code": old.Code, "version": now.Version}
		action := "master.uom_updated"
		if nameChanged {
			details["name"] = map[string]string{"from": old.Name, "to": now.Name}
		}
		if definitionChanged {
			details["dimension"] = map[string]*string{"from": old.Dimension, "to": now.Dimension}
			details["baseFactor"] = map[string]*string{"from": old.BaseFactor, "to": now.BaseFactor}
		}
		if decimalsChanged {
			details["decimals"] = map[string]*int{"from": old.Decimals, "to": now.Decimals}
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
