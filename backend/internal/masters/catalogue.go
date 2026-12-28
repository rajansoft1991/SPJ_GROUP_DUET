package masters

// UM-01 (docs/UM-01.md): the five product reference masters. Each one belongs to the Group of
// Companies of the company the request is made in and is shared by all its companies, branches,
// business types and financial years. They follow the rules of units of measure (masters.go): view in
// this company, change only with the right given at the group itself, codes locked after creation,
// never deleted (deactivated and reactivated with history), every change audited with its old and new
// values, and a change from an older version refused with the entry as it is now.
//
// Product Sub-Group has exactly one parent Product Group of the same group. Packing Size is a named
// pack of an exact quantity of one of the group's units of measure; nothing converts stock with it.
// None of them is a product, party, price or stock record.

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

type catKind int

const (
	kindPlain catKind = iota
	kindSub           // has a parent Product Group
	kindPack          // pack kind, quantity and unit of measure
)

// catalogue describes one UM-01 master.
type catalogue struct {
	Key    string // path below /masters, and the dashboard key
	Res    string // permission screen
	Entity string // audit entity
	Table  string
	Title  string
	Noun   string
	Kind   catKind
}

// Screens of the UM-01 masters.
const (
	ResProductGroup    = "master.product_group"
	ResProductSubGroup = "master.product_sub_group"
	ResProductCategory = "master.product_category"
	ResManufacturer    = "master.manufacturer"
	ResPackingSize     = "master.packing_size"
)

var catalogues = []catalogue{
	{"product-groups", ResProductGroup, "product_group", "product_groups", "Product groups", "product group", kindPlain},
	{"product-sub-groups", ResProductSubGroup, "product_sub_group", "product_sub_groups", "Product sub-groups", "product sub-group", kindSub},
	{"product-categories", ResProductCategory, "product_category", "product_categories", "Product categories", "product category", kindPlain},
	{"manufacturers", ResManufacturer, "manufacturer", "manufacturers", "Manufacturers", "manufacturer", kindPlain},
	{"packing-sizes", ResPackingSize, "packing_size", "packing_sizes", "Packing sizes", "packing size", kindPack},
}

// masterResources are every master screen; any one of them opens /masters.
func masterResources() []string {
	out := []string{ResUnit}
	for _, c := range catalogues {
		out = append(out, c.Res)
	}
	out = append(out, refResources()...)
	return append(out, ResProduct, ResParty, ResLedger)
}

// need lets a request in only with View on the given master screen in this company.
func need(res string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := authz.ScopeFrom(r.Context())
			if s == nil || !s.Perms.Can(res, authz.View) {
				httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) catalogueRoutes(r chi.Router) {
	for _, c := range catalogues {
		c := c
		r.Route("/"+c.Key, func(r chi.Router) {
			r.Use(need(c.Res))
			r.Get("/", h.listEntries(c))
			r.Post("/", h.createEntry(c))
			switch c.Kind {
			case kindSub:
				r.Get("/parents", h.parentChoices)
			case kindPack:
				r.Get("/units", h.unitChoices)
			}
			r.Put("/{entryID}", h.updateEntry(c))
			r.Get("/{entryID}/history", h.entryHistory(c))
		})
	}
}

// rightsOn is what the user may do on one master screen: view in this company, and create or edit
// only with the right granted at the group and not taken away in this company.
func (q *req) rightsOn(tx pgx.Tx, res string) (rights, error) {
	out := rights{View: q.perms.Can(res, authz.View)}
	if q.perms.SuperAdmin {
		out.Create, out.Edit = q.perms.Can(res, authz.Create), q.perms.Can(res, authz.Edit)
		return out, nil
	}
	held, err := atGroup(q.ctx, tx, q.p.UserID, q.group, res)
	if err != nil {
		return out, err
	}
	out.Create = held&authz.Create != 0 && q.perms.Can(res, authz.Create)
	out.Edit = held&authz.Edit != 0 && q.perms.Can(res, authz.Edit)
	return out, nil
}

func (q *req) auditEntry(tx pgx.Tx, c catalogue, action, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master." + c.Entity + "_" + action,
		Entity: c.Entity, EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

// Ref is a short reference to another master entry.
type Ref struct {
	ID     uuid.UUID `json:"id"`
	Code   string    `json:"code"`
	Name   string    `json:"name"`
	Active bool      `json:"active"`
}

// Entry is one entry of a UM-01 master. The parent is set for a product sub-group only; the pack
// fields for a packing size only.
type Entry struct {
	ID           uuid.UUID  `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Active       bool       `json:"active"`
	Version      int        `json:"version"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    *time.Time `json:"updatedAt"`
	ProductGroup *Ref       `json:"productGroup,omitempty"`
	PackKind     *string    `json:"packKind,omitempty"`
	Quantity     *string    `json:"quantity,omitempty"`
	Unit         *string    `json:"unit,omitempty"`
	UnitName     *string    `json:"unitName,omitempty"`
	UnitActive   *bool      `json:"unitActive,omitempty"`
	// UM-02: what the pack's unit measures, the pack's quantity in that dimension's base (kg, L, m,
	// m², items) and how many decimals the unit allows; empty when the unit's dimension is unknown.
	UnitDimension *string `json:"unitDimension,omitempty"`
	BaseQuantity  *string `json:"baseQuantity,omitempty"`
	UnitDecimals  *int    `json:"unitDecimals,omitempty"`
	// SameAs names other packs of the same kind with the same base quantity: equal packs made
	// before UM-02, kept for someone to review. A new one is refused.
	SameAs []string `json:"sameAs,omitempty"`
	// Available: the entry may be chosen for new use now. Active is the entry's own state; an active
	// entry whose parent product group or unit is inactive is not available, and Blocked says why.
	Available bool   `json:"available"`
	Blocked   string `json:"blockedReason,omitempty"`
}

// fromClause is the FROM clause of entries of c (alias e), with the entry each depends on: the parent
// product group (p) of a sub-group, the unit of measure (u) of a packing size.
func fromClause(c catalogue) string {
	switch c.Kind {
	case kindSub:
		return ` FROM product_sub_groups e JOIN product_groups p ON p.id = e.product_group_id`
	case kindPack:
		return ` FROM packing_sizes e JOIN units_of_measure u ON u.group_id = e.group_id AND u.code = e.unit_code`
	}
	return ` FROM ` + c.Table + ` e`
}

// availableSQL is true for an entry that may be chosen for new use: active itself, and its parent
// product group or its unit active too. An entry's own active flag is never changed by its parent's
// or unit's state; only its availability follows them.
func availableSQL(c catalogue) string {
	switch c.Kind {
	case kindSub:
		return `(e.is_active AND p.is_active)`
	case kindPack:
		return `(e.is_active AND u.is_active)`
	}
	return `e.is_active`
}

// noPackFacts fills the UM-02 pack columns for the masters that are not packing sizes.
const noPackFacts = `, NULL::text, NULL::text, NULL::smallint, NULL::text[]`

// selectFrom is the SELECT list and FROM clause that reads entries of c as Entry (alias e).
func selectFrom(c catalogue) string {
	cols := `e.id, e.code, e.name, e.is_active, e.version, e.created_at, e.updated_at, `
	switch c.Kind {
	case kindSub:
		cols += `p.id, p.code, p.name, p.is_active, NULL::text, NULL::text, NULL::text, NULL::text, NULL::boolean` + noPackFacts
	case kindPack:
		cols += `NULL::uuid, NULL::text, NULL::text, NULL::boolean, e.pack_kind, trim_scale(e.quantity)::text, e.unit_code, u.name, u.is_active,
		         u.dimension, trim_scale(e.quantity * u.base_factor)::text, u.decimals,
		         (SELECT array_agg(o.code ORDER BY o.code) FROM packing_sizes o
		            JOIN units_of_measure ou ON ou.group_id = o.group_id AND ou.code = o.unit_code
		           WHERE o.group_id = e.group_id AND o.id <> e.id AND lower(o.pack_kind) = lower(e.pack_kind)
		             AND u.dimension IS NOT NULL AND ou.dimension = u.dimension
		             AND o.quantity * ou.base_factor = e.quantity * u.base_factor)`
	default:
		cols += `NULL::uuid, NULL::text, NULL::text, NULL::boolean, NULL::text, NULL::text, NULL::text, NULL::text, NULL::boolean` + noPackFacts
	}
	return cols + fromClause(c)
}

func scanEntry(row pgx.Row) (Entry, error) {
	var e Entry
	var pid *uuid.UUID
	var pcode, pname *string
	var pactive *bool
	var decimals *int16
	err := row.Scan(&e.ID, &e.Code, &e.Name, &e.Active, &e.Version, &e.CreatedAt, &e.UpdatedAt,
		&pid, &pcode, &pname, &pactive, &e.PackKind, &e.Quantity, &e.Unit, &e.UnitName, &e.UnitActive,
		&e.UnitDimension, &e.BaseQuantity, &decimals, &e.SameAs)
	if err != nil {
		return e, err
	}
	if decimals != nil {
		d := int(*decimals)
		e.UnitDecimals = &d
	}
	if pid != nil {
		e.ProductGroup = &Ref{ID: *pid, Code: *pcode, Name: *pname, Active: *pactive}
	}
	e.Available = e.Active
	switch {
	case e.Active && e.ProductGroup != nil && !e.ProductGroup.Active:
		e.Available, e.Blocked = false, fmt.Sprintf("Its product group %s is inactive.", e.ProductGroup.Code)
	case e.Active && e.UnitActive != nil && !*e.UnitActive:
		e.Available, e.Blocked = false, fmt.Sprintf("Its unit %s is inactive.", *e.Unit)
	}
	return e, nil
}

// getEntry reads one entry of this group; with lock it locks the entry's own row.
func getEntry(ctx context.Context, tx pgx.Tx, c catalogue, group, id uuid.UUID, lock bool) (Entry, error) {
	q := `SELECT ` + selectFrom(c) + ` WHERE e.id = $1 AND e.group_id = $2`
	if lock {
		q += ` FOR UPDATE OF e`
	}
	return scanEntry(tx.QueryRow(ctx, q, id, group))
}

// MaxPageSize is the most entries one page of a list returns.
const MaxPageSize = httpx.MaxPage // Duet D2.6: row sizes up to 500

func (h *Handler) listEntries(c catalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		v := r.URL.Query()
		// active: available for new use; blocked: active itself but its parent or unit is inactive;
		// inactive: made inactive itself; all.
		status := v.Get("status")
		if status != "inactive" && status != "all" && status != "blocked" {
			status = "active"
		}
		search, ok := searchTerm(v.Get("q"))
		if !ok {
			httpx.Fail(w, http.StatusBadRequest, "bad_search", fmt.Sprintf("Search with up to %d characters of text.", MaxSearch))
			return
		}
		page, _ := strconv.Atoi(v.Get("page"))
		if page < 1 {
			page = 1
		}
		size, _ := strconv.Atoi(v.Get("pageSize"))
		if size < 1 || size > MaxPageSize {
			size = 25
		}
		var parent *uuid.UUID
		if c.Kind == kindSub && v.Get("parent") != "" {
			id, err := uuid.Parse(v.Get("parent"))
			if err != nil {
				httpx.Fail(w, http.StatusBadRequest, "bad_parent", "Choose a product group from the list.")
				return
			}
			parent = &id
		}
		avail := availableSQL(c)
		where := ` WHERE e.group_id = $1
		   AND ($2 = 'all' OR ($2 = 'active' AND ` + avail + `) OR ($2 = 'inactive' AND NOT e.is_active)
		        OR ($2 = 'blocked' AND e.is_active AND NOT ` + avail + `))
		   AND ($3 = '' OR e.code ILIKE $3 || '%' OR e.name ILIKE '%' || $3 || '%'`
		if c.Kind == kindPack {
			where += ` OR e.pack_kind ILIKE '%' || $3 || '%'`
		}
		where += `)`
		if c.Kind == kindSub {
			where += ` AND ($4::uuid IS NULL OR e.product_group_id = $4)`
		} else {
			where += ` AND $4::uuid IS NULL`
		}
		from, to := httpx.ListDates(r)
		where += ` AND ($5 = '' OR (e.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $5::date)
		   AND ($6 = '' OR (e.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $6::date)`
		var list []Entry
		var total int
		var can rights
		err := h.tx(q, func(tx pgx.Tx) error {
			if err := tx.QueryRow(q.ctx, `SELECT count(*)`+fromClause(c)+where, q.group, status, search, parent, from, to).Scan(&total); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `SELECT `+selectFrom(c)+where+` ORDER BY e.code LIMIT $7 OFFSET $8`,
				q.group, status, search, parent, from, to, size, (page-1)*size)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entry, error) { return scanEntry(r) })
			if err != nil {
				return err
			}
			can, err = q.rightsOn(tx, c.Res)
			return err
		})
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if list == nil {
			list = []Entry{}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"entries": list, "total": total, "page": page, "pageSize": size, "can": can})
	}
}

// parentChoices lists the active product groups a sub-group may be filed under, for the sub-group
// form. It needs View on sub-groups only, not on product groups.
func (h *Handler) parentChoices(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var list []Ref
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT id, code, name, is_active FROM product_groups
			 WHERE group_id = $1 AND is_active ORDER BY code`, q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Ref])
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []Ref{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"productGroups": list})
}

// packUnit is a unit as the packing size form offers it, with what it measures (UM-02).
type packUnit struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Dimension  *string `json:"dimension"`
	BaseFactor *string `json:"baseFactor"`
	Decimals   *int16  `json:"decimals"`
}

// unitChoices lists the group's active units of measure for the packing size form. It needs View on
// packing sizes only: a user allowed packing sizes does not need the Unit of Measure screen.
func (h *Handler) unitChoices(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var list []packUnit
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT code, name, dimension, trim_scale(base_factor)::text, decimals
			  FROM units_of_measure WHERE group_id = $1 AND is_active ORDER BY sort_order, code`, q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[packUnit])
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []packUnit{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"units": list})
}

// packRules checks a pack against its unit (UM-02) before it is saved: the quantity fits the unit's
// decimals, and no pack of the same kind in the group holds the same amount of the same dimension
// (50 KGS and 50000 GMS are one pack). Packs of one kind in one group are checked one at a time, so
// two people adding equal packs at once cannot both succeed. self is the pack being changed, if any.
func packRules(ctx context.Context, tx pgx.Tx, group uuid.UUID, kind, qty, unit string, self *uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		"um02-pack:"+group.String()+":"+strings.ToLower(kind)); err != nil {
		return err
	}
	var dim, factor *string
	var decimals *int16
	if err := tx.QueryRow(ctx, `SELECT dimension, base_factor::text, decimals FROM units_of_measure
		 WHERE group_id = $1 AND code = $2 FOR SHARE`, group, unit).Scan(&dim, &factor, &decimals); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldErrors{"unit": "Choose a unit of measure of this group of companies."}
		}
		return err
	}
	if decimals != nil && decimalPlaces(qty) > int(*decimals) {
		if *decimals == 0 {
			return fieldErrors{"quantity": fmt.Sprintf("%s takes whole numbers only, like 500.", unit)}
		}
		return fieldErrors{"quantity": fmt.Sprintf("%s takes up to %d decimals.", unit, *decimals)}
	}
	if dim == nil {
		return nil
	}
	var code, oqty, ounit string
	err := tx.QueryRow(ctx, `
		SELECT o.code, trim_scale(o.quantity)::text, o.unit_code FROM packing_sizes o
		  JOIN units_of_measure ou ON ou.group_id = o.group_id AND ou.code = o.unit_code
		 WHERE o.group_id = $1 AND lower(o.pack_kind) = lower($2) AND ou.dimension = $3
		   AND o.quantity * ou.base_factor = $4::numeric * $5::numeric
		   AND ($6::uuid IS NULL OR o.id <> $6)
		 ORDER BY o.code LIMIT 1`, group, kind, *dim, qty, *factor, self).Scan(&code, &oqty, &ounit)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return fieldErrors{"quantity": fmt.Sprintf("This is the same amount as %s (%s of %s %s). Use that packing size instead.", code, kind, oqty, ounit)}
}

// decimalPlaces counts the decimals of a quantity already in its shortest form.
func decimalPlaces(qty string) int {
	if i := strings.IndexByte(qty, '.'); i >= 0 {
		return len(qty) - i - 1
	}
	return 0
}

// plainSQL are the writes of the masters with only a code and a name, spelled out per table so that
// every table a statement can write is fixed in the source.
var plainSQL = map[string]struct{ insert, update string }{
	"product_groups": {
		`INSERT INTO product_groups (id, group_id, code, name, created_by) VALUES ($1, $2, $3, $4, $5)`,
		`UPDATE product_groups SET name = $2, is_active = $3, updated_by = $4, updated_at = now(), version = version + 1 WHERE id = $1`},
	"product_categories": {
		`INSERT INTO product_categories (id, group_id, code, name, created_by) VALUES ($1, $2, $3, $4, $5)`,
		`UPDATE product_categories SET name = $2, is_active = $3, updated_by = $4, updated_at = now(), version = version + 1 WHERE id = $1`},
	"manufacturers": {
		`INSERT INTO manufacturers (id, group_id, code, name, created_by) VALUES ($1, $2, $3, $4, $5)`,
		`UPDATE manufacturers SET name = $2, is_active = $3, updated_by = $4, updated_at = now(), version = version + 1 WHERE id = $1`},
}

var entryCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{1,19}$`)
var packQuantity = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,3})?$`)

func tidy(s string) string { return strings.Join(strings.Fields(s), " ") }

func checkName(name string, f map[string]string) {
	if !utf8.ValidString(name) {
		f["name"] = "Use 2 to 80 characters."
		return
	}
	if n := utf8.RuneCountInString(name); n < 2 || n > 80 {
		f["name"] = "Use 2 to 80 characters."
	}
}

// exactQuantity checks a pack quantity: a positive number with up to 3 decimals, never rounded. It
// returns the number in its shortest form (50.500 → 50.5).
func exactQuantity(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if !packQuantity.MatchString(s) {
		return "", false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() <= 0 {
		return "", false
	}
	out := r.FloatString(3)
	out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	return out, true
}

type entryInput struct {
	Code           string     `json:"code"`
	Name           string     `json:"name"`
	ProductGroupID *uuid.UUID `json:"productGroupId"`
	PackKind       string     `json:"packKind"`
	Quantity       string     `json:"quantity"`
	Unit           string     `json:"unit"`
}

func (in *entryInput) check(c catalogue) map[string]string {
	in.Code, in.Name = strings.ToUpper(strings.TrimSpace(in.Code)), tidy(in.Name)
	f := map[string]string{}
	if !entryCode.MatchString(in.Code) {
		f["code"] = "Use 2 to 20 capital letters, digits, - or _, starting with a letter or digit. It cannot change later."
	}
	checkName(in.Name, f)
	switch c.Kind {
	case kindSub:
		if in.ProductGroupID == nil {
			f["productGroupId"] = "Choose the product group this sub-group belongs to."
		}
	case kindPack:
		in.PackKind, in.Unit = tidy(in.PackKind), strings.ToUpper(strings.TrimSpace(in.Unit))
		if n := utf8.RuneCountInString(in.PackKind); !utf8.ValidString(in.PackKind) || n < 2 || n > 30 {
			f["packKind"] = "Name the kind of pack in 2 to 30 characters, like Bag or Bottle."
		}
		if q, ok := exactQuantity(in.Quantity); ok {
			in.Quantity = q
		} else {
			f["quantity"] = "Enter a quantity above 0 with up to 3 decimals, like 50 or 0.5."
		}
		if in.Unit == "" {
			f["unit"] = "Choose a unit of measure."
		}
	}
	return f
}

// parentState checks that a product group can take a sub-group now: it is in this group and active.
// The row is locked against a change until the end of the transaction.
func parentState(ctx context.Context, tx pgx.Tx, group, id uuid.UUID) (Ref, map[string]string, error) {
	var p Ref
	err := tx.QueryRow(ctx, `SELECT id, code, name, is_active FROM product_groups WHERE id = $1 AND group_id = $2 FOR SHARE`,
		id, group).Scan(&p.ID, &p.Code, &p.Name, &p.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, map[string]string{"productGroupId": "Choose a product group of this group of companies."}, nil
	}
	if err != nil {
		return p, nil, err
	}
	if !p.Active {
		return p, map[string]string{"productGroupId": fmt.Sprintf("%s is inactive. Make it active first, or choose another product group.", p.Code)}, nil
	}
	return p, nil, nil
}

// activeUnit checks that a unit of measure is an active unit of this group, and locks it.
func activeUnit(ctx context.Context, tx pgx.Tx, group uuid.UUID, code string) (string, map[string]string, error) {
	var name string
	var active bool
	err := tx.QueryRow(ctx, `SELECT name, is_active FROM units_of_measure WHERE group_id = $1 AND code = $2 FOR SHARE`,
		group, code).Scan(&name, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", map[string]string{"unit": "Choose a unit of measure of this group of companies."}, nil
	}
	if err != nil {
		return "", nil, err
	}
	if !active {
		return "", map[string]string{"unit": fmt.Sprintf("%s is an inactive unit. Choose an active unit.", code)}, nil
	}
	return name, nil, nil
}

// duplicate turns a unique-index failure into the field it is about.
func duplicate(err error, c catalogue, in entryInput, parent string) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	switch {
	case pgErr.Code == "23505" && strings.HasSuffix(pgErr.ConstraintName, "_code_key"):
		return fieldErrors{"code": fmt.Sprintf("The group already has a %s with the code %s.", c.Noun, in.Code)}
	case pgErr.Code == "23505" && strings.HasSuffix(pgErr.ConstraintName, "_name_key"):
		if c.Kind == kindSub {
			return fieldErrors{"name": fmt.Sprintf("%s already has a sub-group named %s.", parent, in.Name)}
		}
		return fieldErrors{"name": fmt.Sprintf("The group already has a %s named %s.", c.Noun, in.Name)}
	case pgErr.Code == "23505" && pgErr.ConstraintName == "packing_sizes_pack_key":
		return fieldErrors{"quantity": fmt.Sprintf("The group already has a %s of %s %s.", in.PackKind, in.Quantity, in.Unit)}
	case pgErr.Code == "23503" && c.Kind == kindSub:
		return fieldErrors{"productGroupId": "Choose a product group of this group of companies."}
	case pgErr.Code == "23503" && c.Kind == kindPack:
		return fieldErrors{"unit": "Choose a unit of measure of this group of companies."}
	}
	return err
}

func (h *Handler) createEntry(c catalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in entryInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		if f := in.check(c); len(f) > 0 {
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
			can, err := q.rightsOn(tx, c.Res)
			if err != nil {
				return err
			}
			if !can.Create {
				return forbidden(fmt.Sprintf("Adding a %s changes the list of every company of the group, so it needs the right to add them given at the group.", c.Noun))
			}
			details := map[string]any{"code": in.Code, "name": in.Name}
			switch c.Kind {
			case kindSub:
				p, f, err := parentState(q.ctx, tx, q.group, *in.ProductGroupID)
				if err != nil {
					return err
				}
				if f != nil {
					return fieldErrors(f)
				}
				details["productGroup"] = map[string]any{"id": p.ID, "code": p.Code, "name": p.Name}
				_, err = tx.Exec(q.ctx, `INSERT INTO product_sub_groups (id, group_id, product_group_id, code, name, created_by)
					VALUES ($1, $2, $3, $4, $5, $6)`, id, q.group, p.ID, in.Code, in.Name, q.p.UserID)
				if err != nil {
					return duplicate(err, c, in, p.Code)
				}
			case kindPack:
				_, f, err := activeUnit(q.ctx, tx, q.group, in.Unit)
				if err != nil {
					return err
				}
				if f != nil {
					return fieldErrors(f)
				}
				if err := packRules(q.ctx, tx, q.group, in.PackKind, in.Quantity, in.Unit, nil); err != nil {
					return err
				}
				details["packKind"], details["quantity"], details["unit"] = in.PackKind, in.Quantity, in.Unit
				_, err = tx.Exec(q.ctx, `INSERT INTO packing_sizes (id, group_id, code, name, pack_kind, quantity, unit_code, created_by)
					VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8)`, id, q.group, in.Code, in.Name, in.PackKind, in.Quantity, in.Unit, q.p.UserID)
				if err != nil {
					return duplicate(err, c, in, "")
				}
			default:
				_, err = tx.Exec(q.ctx, plainSQL[c.Table].insert, id, q.group, in.Code, in.Name, q.p.UserID)
				if err != nil {
					return duplicate(err, c, in, "")
				}
			}
			q.auditEntry(tx, c, "created", id.String(), details)
			return nil
		})
		if err != nil {
			replyEntry(w, r, c, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "code": in.Code})
	}
}

func replyEntry(w http.ResponseWriter, r *http.Request, c catalogue, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", fmt.Sprintf("This %s was not found.", c.Noun))
		return
	}
	reply(w, r, err)
}

// entryChange is a change to one entry. Only the fields sent are changed. Version is the version the
// change was made from; a change from an older version is refused (409) with the entry as it is now.
type entryChange struct {
	Code           *string    `json:"code"`
	Name           *string    `json:"name"`
	IsActive       *bool      `json:"isActive"`
	ProductGroupID *uuid.UUID `json:"productGroupId"`
	PackKind       *string    `json:"packKind"`
	Quantity       *string    `json:"quantity"`
	Unit           *string    `json:"unit"`
	Version        *int       `json:"version"`
}

type entryConflict struct{ now Entry }

func (entryConflict) Error() string { return "conflict" }

func (h *Handler) updateEntry(c catalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "entryID"))
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", fmt.Sprintf("This %s was not found.", c.Noun))
			return
		}
		var in entryChange
		if !httpx.Decode(w, r, &in) {
			return
		}
		if in.Version == nil || *in.Version < 1 {
			httpx.Fail(w, http.StatusBadRequest, "version_required", fmt.Sprintf("Open the %s again and repeat the change.", c.Noun))
			return
		}
		f := map[string]string{}
		if in.Name != nil {
			n := tidy(*in.Name)
			in.Name = &n
			checkName(n, f)
		}
		var qty string
		if c.Kind == kindPack {
			if in.PackKind != nil {
				k := tidy(*in.PackKind)
				in.PackKind = &k
				if n := utf8.RuneCountInString(k); !utf8.ValidString(k) || n < 2 || n > 30 {
					f["packKind"] = "Name the kind of pack in 2 to 30 characters, like Bag or Bottle."
				}
			}
			if in.Quantity != nil {
				var ok bool
				if qty, ok = exactQuantity(*in.Quantity); !ok {
					f["quantity"] = "Enter a quantity above 0 with up to 3 decimals, like 50 or 0.5."
				}
			}
			if in.Unit != nil {
				u := strings.ToUpper(strings.TrimSpace(*in.Unit))
				in.Unit = &u
			}
		}
		if len(f) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
			return
		}
		q := begin(r)
		var now Entry
		err = h.tx(q, func(tx pgx.Tx) error {
			old, err := getEntry(q.ctx, tx, c, q.group, id, true)
			if err != nil {
				return err
			}
			can, err := q.rightsOn(tx, c.Res)
			if err != nil {
				return err
			}
			if !can.Edit {
				return forbidden(fmt.Sprintf("Changing a %s changes it for every company of the group, so it needs the right to edit them given at the group.", c.Noun))
			}
			if in.Code != nil && strings.ToUpper(strings.TrimSpace(*in.Code)) != old.Code {
				return fieldErrors{"code": "The code cannot change after it is added."}
			}
			now = old
			details := map[string]any{"code": old.Code}
			changed := false
			if in.Name != nil && *in.Name != old.Name {
				now.Name, changed = *in.Name, true
				details["name"] = map[string]string{"from": old.Name, "to": now.Name}
			}
			activeChanged := in.IsActive != nil && *in.IsActive != old.Active
			if activeChanged {
				now.Active, changed = *in.IsActive, true
				details["active"] = map[string]bool{"from": old.Active, "to": now.Active}
			}
			var newParent *Ref
			if c.Kind == kindSub && in.ProductGroupID != nil && *in.ProductGroupID != old.ProductGroup.ID {
				newParent = &Ref{ID: *in.ProductGroupID}
				changed = true
			}
			if c.Kind == kindPack {
				if in.PackKind != nil && *in.PackKind != *old.PackKind {
					now.PackKind, changed = in.PackKind, true
					details["packKind"] = map[string]string{"from": *old.PackKind, "to": *in.PackKind}
				}
				if in.Quantity != nil && qty != *old.Quantity {
					now.Quantity, changed = &qty, true
					details["quantity"] = map[string]string{"from": *old.Quantity, "to": qty}
				}
				if in.Unit != nil && *in.Unit != *old.Unit {
					now.Unit, changed = in.Unit, true
					details["unit"] = map[string]string{"from": *old.Unit, "to": *in.Unit}
				}
			}
			if !changed {
				now = old // nothing to save: no write, so the last editor, time, version and history stay true
				return nil
			}
			if *in.Version != old.Version {
				return entryConflict{now: old}
			}
			// The parent a sub-group is filed under, or is made active again under, must be active.
			if c.Kind == kindSub && (newParent != nil || (activeChanged && now.Active)) {
				pid := old.ProductGroup.ID
				if newParent != nil {
					pid = newParent.ID
				}
				p, f, err := parentState(q.ctx, tx, q.group, pid)
				if err != nil {
					return err
				}
				if f != nil {
					if newParent == nil {
						return fieldErrors{"isActive": fmt.Sprintf("Its product group %s is inactive. Make %s active first.", p.Code, p.Code)}
					}
					return fieldErrors(f)
				}
				if newParent != nil {
					details["productGroup"] = map[string]any{
						"from": map[string]any{"id": old.ProductGroup.ID, "code": old.ProductGroup.Code, "name": old.ProductGroup.Name},
						"to":   map[string]any{"id": p.ID, "code": p.Code, "name": p.Name}}
					now.ProductGroup = &p
				}
			}
			if c.Kind == kindPack && ((in.Unit != nil && *in.Unit != *old.Unit) || (activeChanged && now.Active)) {
				if _, f, err := activeUnit(q.ctx, tx, q.group, *now.Unit); err != nil {
					return err
				} else if f != nil {
					if in.Unit == nil || *in.Unit == *old.Unit {
						return fieldErrors{"isActive": fmt.Sprintf("Its unit %s is inactive. Make the unit active first.", *now.Unit)}
					}
					return fieldErrors(f)
				}
			}
			if c.Kind == kindPack && (*now.PackKind != *old.PackKind || *now.Quantity != *old.Quantity || *now.Unit != *old.Unit) {
				if err := packRules(q.ctx, tx, q.group, *now.PackKind, *now.Quantity, *now.Unit, &id); err != nil {
					return err
				}
			}
			ein := entryInput{Code: old.Code, Name: now.Name}
			var parentCode string
			switch c.Kind {
			case kindSub:
				parentCode = now.ProductGroup.Code
				_, err = tx.Exec(q.ctx, `UPDATE product_sub_groups SET name = $2, is_active = $3, product_group_id = $4,
					updated_by = $5, updated_at = now(), version = version + 1 WHERE id = $1`,
					id, now.Name, now.Active, now.ProductGroup.ID, q.p.UserID)
			case kindPack:
				ein.PackKind, ein.Quantity, ein.Unit = *now.PackKind, *now.Quantity, *now.Unit
				_, err = tx.Exec(q.ctx, `UPDATE packing_sizes SET name = $2, is_active = $3, pack_kind = $4, quantity = $5::numeric,
					unit_code = $6, updated_by = $7, updated_at = now(), version = version + 1 WHERE id = $1`,
					id, now.Name, now.Active, *now.PackKind, *now.Quantity, *now.Unit, q.p.UserID)
			default:
				_, err = tx.Exec(q.ctx, plainSQL[c.Table].update, id, now.Name, now.Active, q.p.UserID)
			}
			if err != nil {
				return duplicate(err, c, ein, parentCode)
			}
			now, err = getEntry(q.ctx, tx, c, q.group, id, false)
			if err != nil {
				return err
			}
			details["version"] = now.Version
			action := "updated"
			if activeChanged {
				action = map[bool]string{true: "reactivated", false: "deactivated"}[now.Active]
			}
			q.auditEntry(tx, c, action, id.String(), details)
			return nil
		})
		var ec entryConflict
		if errors.As(err, &ec) {
			httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile",
				fmt.Sprintf("Someone else changed this %s after you opened it. Check how it is now, then save again if you still want your change.", c.Noun), ec.now)
			return
		}
		if err != nil {
			replyEntry(w, r, c, err)
			return
		}
		httpx.JSON(w, http.StatusOK, now)
	}
}

// entryHistory lists the audit entries of one entry, made in any company of the group.
func (h *Handler) entryHistory(c catalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "entryID"))
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", fmt.Sprintf("This %s was not found.", c.Noun))
			return
		}
		q := begin(r)
		var list []historyRow
		err = h.tx(q, func(tx pgx.Tx) error {
			var exists bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM `+c.Table+` WHERE id = $1 AND group_id = $2)`,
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
				 WHERE l.entity = $3 AND l.entity_id = $1 AND l.action LIKE 'master.' || $3 || '\_%'
				   AND l.company_id IN (SELECT id FROM companies WHERE group_id = $2)
				 ORDER BY l.id DESC LIMIT 100`, id.String(), q.group, c.Entity)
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
			replyEntry(w, r, c, err)
			return
		}
		if list == nil {
			list = []historyRow{}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
	}
}

// catalogueCards are the dashboard cards of the UM-01 masters the user may view.
func (q *req) catalogueCards(tx pgx.Tx) ([]masterCard, error) {
	var out []masterCard
	for _, c := range catalogues {
		if !q.perms.Can(c.Res, authz.View) {
			continue
		}
		card := masterCard{Key: c.Key, Title: c.Title, Path: "masters/" + c.Key}
		avail := availableSQL(c)
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE `+avail+`), count(*) FILTER (WHERE NOT e.is_active),
			       count(*) FILTER (WHERE e.is_active AND NOT `+avail+`)`+fromClause(c)+` WHERE e.group_id = $1`,
			q.group).Scan(&card.Active, &card.Inactive, &card.Blocked); err != nil {
			return nil, err
		}
		var err error
		if card.Can, err = q.rightsOn(tx, c.Res); err != nil {
			return nil, err
		}
		out = append(out, card)
	}
	return out, nil
}
