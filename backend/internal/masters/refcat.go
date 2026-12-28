package masters

// Duet D2.2 (UAT assignment of 26 December 2026): the group's shared reference catalogues, one
// table (reference_entries, migration 00097) and one set of rules. Each catalogue belongs to the
// Group of Companies and is the same record in every company, branch, line of business and
// financial year, whether opened from a company or from the group itself. Rules:
//
//   - View lets a user look entries up; Create, Edit, Delete and Download are separate rights, and
//     changing an entry needs the right given at the group itself (as for units and UM-01 masters)
//   - a code is upper case, kept as text (leading zeros stay), unique per catalogue and locked once
//     saved; two saves of one code at once cannot both win (unique index)
//   - a name keeps its case and script (Hindi as typed); a renamed entry keeps its old name as an
//     alias; a look-alike name in the same catalogue is reported, never silently merged
//   - a child names exactly one live parent of the catalogue's parent kind in the same group; the
//     parent is fixed once saved
//   - a used entry is disabled and reactivated, never deleted; an unused one (no live child) may go
//     to the recycle bin and come back when its code and name are free
//   - every change is audited with its old and new values; a change from an older version is
//     refused with the entry as it is now

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// Screens of the reference catalogues.
const (
	ResGeography    = "master.geography"
	ResReference    = "master.reference"
	ResBrand        = "master.brand"
	ResTaxReference = "master.tax_reference"
	ResPeople       = "master.people"
)

// RefCatalogue is one reference catalogue and its rules.
type RefCatalogue struct {
	Key            string `json:"key"`       // path below /masters/ref
	Cat            string `json:"catalogue"` // stored catalogue value
	Res            string `json:"resource"`
	Section        string `json:"section"`
	Title          string `json:"title"`
	Noun           string `json:"noun"`
	Description    string `json:"description"`
	Parent         string `json:"parent,omitempty"` // the parent catalogue (Cat), if any
	ParentRequired bool   `json:"parentRequired"`
	CodeHint       string `json:"codeHint"`
	RefLabel       string `json:"refLabel,omitempty"`
	RefHint        string `json:"refHint,omitempty"`
	RefRequired    bool   `json:"refRequired"`
	code           *regexp.Regexp
	ref            *regexp.Regexp
}

var (
	anyCode   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_/.-]{0,29}$`)
	gstRate   = regexp.MustCompile(`^(0|0\.1|0\.25|1|1\.5|3|5|6|7\.5|12|18|28|40)$`)
	pctRate   = regexp.MustCompile(`^[0-9]{1,2}(\.[0-9]{1,3})?$`)
	stateCode = regexp.MustCompile(`^[0-9]{2}$`)
	pinCode   = regexp.MustCompile(`^[1-9][0-9]{5}$`)
)

// RefCatalogues are every reference catalogue, in the order the dashboard shows them.
var RefCatalogues = []RefCatalogue{
	{Key: "countries", Cat: "country", Res: ResGeography, Section: "Geography", Title: "Countries", Noun: "country",
		Description: "Countries, by their two-letter code (IN for India).", CodeHint: "Two letters, such as IN.", code: regexp.MustCompile(`^[A-Z]{2}$`)},
	{Key: "states", Cat: "state", Res: ResGeography, Section: "Geography", Title: "States and union territories", Noun: "state",
		Parent: "country", ParentRequired: true,
		CodeHint: "Short code, such as JH or BR.", RefLabel: "GST state code", RefHint: "Two digits, such as 20 for Jharkhand.", RefRequired: true, ref: stateCode,
		Description: "Each state or union territory under its country, with its two-digit GST state code, its capital and capital role, and an optional additional capital."},
	{Key: "districts", Cat: "district", Res: ResGeography, Section: "Geography", Title: "Districts", Noun: "district",
		Description: "Each district under its state, with its short code (such as JH-PAL), fixed once saved, and its official LGD code.", Parent: "state", ParentRequired: true, CodeHint: "Up to 30 letters or digits."},
	{Key: "sub-districts", Cat: "sub_district", Res: ResGeography, Section: "Geography", Title: "Sub-districts", Noun: "sub-district",
		Description: "Sub-divisions or tehsils, each under its district.", Parent: "district", ParentRequired: true, CodeHint: "Up to 30 letters or digits."},
	{Key: "blocks", Cat: "block", Res: ResGeography, Section: "Geography", Title: "Blocks", Noun: "block",
		Description: "Rural development blocks, each under its district.", Parent: "district", ParentRequired: true, CodeHint: "Up to 30 letters or digits."},
	{Key: "towns", Cat: "town", Res: ResGeography, Section: "Geography", Title: "Towns and cities", Noun: "town",
		Description: "Urban places, each under its district.", Parent: "district", ParentRequired: true, CodeHint: "Up to 30 letters or digits."},
	{Key: "villages", Cat: "village", Res: ResGeography, Section: "Geography", Title: "Villages and panchayats", Noun: "village or panchayat",
		Description: "Rural places, each under its block.", Parent: "block", ParentRequired: true, CodeHint: "Up to 30 letters or digits."},
	{Key: "police-stations", Cat: "police_station", Res: ResGeography, Section: "Geography", Title: "Police stations (थाना)", Noun: "police station",
		Description: "Police stations, each under its district.", Parent: "district", ParentRequired: true, CodeHint: "Up to 30 letters or digits."},
	{Key: "post-offices", Cat: "post_office", Res: ResGeography, Section: "Geography", Title: "Post offices", Noun: "post office",
		Description: "Post offices with their PIN, each under its district.", Parent: "district", ParentRequired: true,
		CodeHint: "Up to 30 letters or digits.", RefLabel: "PIN", RefHint: "Six digits, not starting with 0.", RefRequired: true, ref: pinCode},
	{Key: "payment-modes", Cat: "payment_mode", Res: ResReference, Section: "Reference", Title: "Payment modes", Noun: "payment mode",
		Description: "How money is paid or received: cash, cheque, UPI, card and others.", CodeHint: "Up to 30 letters or digits, such as UPI."},
	{Key: "adjustment-reasons", Cat: "adjustment_reason", Res: ResReference, Section: "Reference", Title: "Adjustment reasons", Noun: "adjustment reason",
		Description: "Reasons for stock adjustments, credit and debit notes and write-offs.", CodeHint: "Up to 30 letters or digits."},
	{Key: "banks", Cat: "bank", Res: ResReference, Section: "Reference", Title: "Banks", Noun: "bank",
		Description: "The bank directory: banks by their short code.", CodeHint: "Short code, such as SBIN."},
	{Key: "bank-branches", Cat: "bank_branch", Res: ResReference, Section: "Reference", Title: "Bank branches (IFSC)", Noun: "bank branch",
		Description: "Bank branches by IFSC, each under its bank.", Parent: "bank", ParentRequired: true,
		CodeHint: "The 11-character IFSC, such as SBIN0001234.", code: regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)},
	{Key: "brands", Cat: "brand", Res: ResBrand, Section: "Product", Title: "Brands", Noun: "brand",
		Description: "Brand names products are sold under. A brand is not a manufacturer or a company.", CodeHint: "Up to 30 letters or digits."},
	{Key: "hsn-sac", Cat: "hsn_sac", Res: ResTaxReference, Section: "Tax", Title: "HSN and SAC codes", Noun: "HSN or SAC code",
		Description: "Goods (HSN) and services (SAC) codes with an optional default GST rate. The rate used on a bill stays the item's own.",
		CodeHint:    "4, 6 or 8 digits.", code: regexp.MustCompile(`^[0-9]{4}([0-9]{2}){0,2}$`), RefLabel: "Default GST rate %", RefHint: "One of the GST slabs, such as 18.", ref: gstRate},
	{Key: "tds-sections", Cat: "tds_section", Res: ResTaxReference, Section: "Tax", Title: "TDS sections", Noun: "TDS section",
		Description: "Income Tax TDS sections with a reference rate. Deduction itself follows the TDS screen.",
		CodeHint:    "Section, such as 194C.", RefLabel: "Reference rate %", RefHint: "Up to two digits and three decimals, such as 1 or 0.1.", ref: pctRate},
	{Key: "tcs-sections", Cat: "tcs_section", Res: ResTaxReference, Section: "Tax", Title: "TCS sections", Noun: "TCS section",
		Description: "Income Tax TCS sections with a reference rate.", CodeHint: "Section, such as 206C1H.", RefLabel: "Reference rate %",
		RefHint: "Up to two digits and three decimals.", ref: pctRate},
	{Key: "departments", Cat: "department", Res: ResPeople, Section: "People", Title: "Departments", Noun: "department",
		Description: "Departments of the group (F18). A department never grants access and is not an organisation level.", CodeHint: "Up to 30 letters or digits."},
	{Key: "designations", Cat: "designation", Res: ResPeople, Section: "People", Title: "Designations", Noun: "designation",
		Description: "Designations, general or limited to one department (F18).", Parent: "department", CodeHint: "Up to 30 letters or digits."},
}

func refCatalogue(key string) (RefCatalogue, bool) {
	for _, c := range RefCatalogues {
		if c.Key == key {
			return c, true
		}
	}
	return RefCatalogue{}, false
}

func refByCat(cat string) (RefCatalogue, bool) {
	for _, c := range RefCatalogues {
		if c.Cat == cat {
			return c, true
		}
	}
	return RefCatalogue{}, false
}

// refResources are the reference catalogue screens; any one opens /masters.
func refResources() []string {
	return []string{ResGeography, ResReference, ResBrand, ResTaxReference, ResPeople}
}

// NameKey folds a name for look-alike checks: lower case, letters and digits of any script only.
func NameKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// RefEntry is one reference entry as screens show it.
type RefEntry struct {
	ID        uuid.UUID  `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Ref       *string    `json:"ref"`
	Aliases   []string   `json:"aliases"`
	Parent    *Ref       `json:"parent"`
	Active    bool       `json:"active"`
	Deleted   bool       `json:"deleted"`
	Children  int        `json:"children"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"createdAt"`
	CreatedBy *string    `json:"createdBy"`
	UpdatedAt *time.Time `json:"updatedAt"`
	UpdatedBy *string    `json:"updatedBy"`
	// GEO-01 geography fields; null on other catalogues and on rows not yet given them.
	StateKind             *string `json:"stateKind"`
	Capital               *string `json:"capital"`
	CapitalRole           *string `json:"capitalRole"`
	AdditionalCapital     *string `json:"additionalCapital"`
	AdditionalCapitalRole *string `json:"additionalCapitalRole"`
	ShortCode             *string `json:"shortCode"`
	LGDCode               *string `json:"lgdCode"`
	Source                *string `json:"source"`
	Confidence            *string `json:"confidence"`
	LinkBasis             *string `json:"linkBasis"`
	// Available: active, not deleted, and its parent (if any) active too.
	Available bool   `json:"available"`
	Blocked   string `json:"blockedReason,omitempty"`
}

// refRights is what the user may do on a reference screen.
type refRights struct {
	View     bool `json:"view"`
	Create   bool `json:"create"`
	Edit     bool `json:"edit"`
	Delete   bool `json:"delete"`
	Download bool `json:"download"`
}

func (q *req) refRights(tx pgx.Tx, res string) (refRights, error) {
	out := refRights{View: q.perms.Can(res, authz.View), Download: q.perms.Can(res, authz.View) && q.perms.Can(res, authz.Download)}
	if q.perms.SuperAdmin {
		out.Create, out.Edit, out.Delete = q.perms.Can(res, authz.Create), q.perms.Can(res, authz.Edit), q.perms.Can(res, authz.Delete)
		return out, nil
	}
	held, err := atGroup(q.ctx, tx, q.p.UserID, q.group, res)
	if err != nil {
		return out, err
	}
	out.Create = held&authz.Create != 0 && q.perms.Can(res, authz.Create)
	out.Edit = held&authz.Edit != 0 && q.perms.Can(res, authz.Edit)
	out.Delete = held&authz.Delete != 0 && q.perms.Can(res, authz.Delete)
	return out, nil
}

func (q *req) auditRef(tx pgx.Tx, c RefCatalogue, action, id string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	details["catalogue"] = c.Cat
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.reference_" + action,
		Entity: "reference_entry", EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func (h *Handler) refRoutes(r chi.Router) {
	r.Get("/ref", h.refCatalogueList)
	h.geographyRoutes(r)
	// One parameter route for every catalogue, so the route list (and the export budget a sweep of
	// plain routes spends) does not grow with the number of catalogues.
	on := func(f func(RefCatalogue) http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			key := chi.URLParam(r, "catalogue")
			for _, c := range RefCatalogues {
				if c.Key == key {
					need(c.Res)(f(c)).ServeHTTP(w, r)
					return
				}
			}
			httpx.Fail(w, http.StatusNotFound, "not_found", "This list was not found.")
		}
	}
	r.Route("/ref/{catalogue}", func(r chi.Router) {
		r.Get("/", on(h.refList))
		r.Get("/export", on(h.refExport))
		r.Get("/lookalikes", on(h.refLookalikes))
		r.Get("/parents", on(h.refParents))
		r.Post("/", on(h.refCreate))
		r.Put("/{entryID}", on(h.refUpdate))
		r.Delete("/{entryID}", on(h.refDelete))
		r.Post("/{entryID}/restore", on(h.refRestore))
		r.Get("/{entryID}/history", on(h.refHistory))
	})
}

// refCatalogueList answers the catalogues this user may view, with their rules and rights.
func (h *Handler) refCatalogueList(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	type row struct {
		RefCatalogue
		Can   refRights `json:"can"`
		Count int       `json:"count"`
	}
	out := []row{}
	err := h.tx(q, func(tx pgx.Tx) error {
		counts := map[string]int{}
		rows, err := tx.Query(q.ctx, `SELECT catalogue, count(*) FROM reference_entries WHERE group_id = $1 AND deleted_at IS NULL GROUP BY 1`, q.group)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				rows.Close()
				return err
			}
			counts[k] = n
		}
		rows.Close()
		for _, c := range RefCatalogues {
			if !q.perms.Can(c.Res, authz.View) {
				continue
			}
			can, err := q.refRights(tx, c.Res)
			if err != nil {
				return err
			}
			out = append(out, row{RefCatalogue: c, Can: can, Count: counts[c.Cat]})
		}
		return rows.Err()
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"catalogues": out})
}

const refSelect = `e.id, e.code, e.name, e.ref, e.aliases, e.is_active, e.deleted_at IS NOT NULL, e.version, e.created_at, cu.full_name, e.updated_at, uu.full_name,
	e.state_kind, e.capital, e.capital_role, e.additional_capital, e.additional_capital_role, e.short_code, e.lgd_code, e.source, e.confidence, e.link_basis,
	p.id, p.code, p.name, p.is_active AND p.deleted_at IS NULL,
	(SELECT count(*) FROM reference_entries k WHERE k.group_id = e.group_id AND k.parent_id = e.id AND k.deleted_at IS NULL)`

const refFrom = ` FROM reference_entries e
	LEFT JOIN reference_entries p ON p.group_id = e.group_id AND p.id = e.parent_id
	LEFT JOIN users cu ON cu.id = e.created_by
	LEFT JOIN users uu ON uu.id = e.updated_by`

func scanRef(r pgx.Row) (RefEntry, error) {
	var e RefEntry
	var pid *uuid.UUID
	var pcode, pname *string
	var pactive *bool
	err := r.Scan(&e.ID, &e.Code, &e.Name, &e.Ref, &e.Aliases, &e.Active, &e.Deleted, &e.Version, &e.CreatedAt, &e.CreatedBy, &e.UpdatedAt, &e.UpdatedBy,
		&e.StateKind, &e.Capital, &e.CapitalRole, &e.AdditionalCapital, &e.AdditionalCapitalRole, &e.ShortCode, &e.LGDCode, &e.Source, &e.Confidence, &e.LinkBasis,
		&pid, &pcode, &pname, &pactive, &e.Children)
	if err != nil {
		return e, err
	}
	if e.Aliases == nil {
		e.Aliases = []string{}
	}
	if pid != nil {
		e.Parent = &Ref{ID: *pid, Code: *pcode, Name: *pname, Active: pactive != nil && *pactive}
	}
	e.Available = e.Active && !e.Deleted && (e.Parent == nil || e.Parent.Active)
	if e.Active && !e.Deleted && e.Parent != nil && !e.Parent.Active {
		e.Blocked = fmt.Sprintf("Its parent %s is inactive.", e.Parent.Code)
	}
	return e, nil
}

// refQuery reads the list filters: status active, inactive, deleted or all; search; parent; dates.
type refQuery struct {
	status, search, from, to string
	parent                   *uuid.UUID
}

func readRefQuery(r *http.Request) (refQuery, error) {
	v := r.URL.Query()
	f := refQuery{status: v.Get("status")}
	switch f.status {
	case "inactive", "deleted", "all":
	default:
		f.status = "active"
	}
	s, ok := searchTerm(v.Get("q"))
	if !ok {
		return f, fmt.Errorf("Search with up to %d characters of text.", MaxSearch)
	}
	f.search = s
	if p := v.Get("parent"); p != "" {
		id, err := uuid.Parse(p)
		if err != nil {
			return f, errors.New("Choose a parent from the list.")
		}
		f.parent = &id
	}
	f.from, f.to = httpx.ListDates(r)
	return f, nil
}

const refWhere = ` WHERE e.group_id = $1 AND e.catalogue = $2
	AND (($3 = 'active' AND e.deleted_at IS NULL AND e.is_active) OR ($3 = 'inactive' AND e.deleted_at IS NULL AND NOT e.is_active)
	     OR ($3 = 'deleted' AND e.deleted_at IS NOT NULL) OR ($3 = 'all' AND e.deleted_at IS NULL))
	AND ($4 = '' OR e.code ILIKE $4 || '%' OR e.name ILIKE '%' || $4 || '%' OR e.short_code ILIKE $4 || '%' OR e.lgd_code = $4
	     OR EXISTS (SELECT 1 FROM unnest(e.aliases) a WHERE a ILIKE '%' || $4 || '%'))
	AND ($5::uuid IS NULL OR e.parent_id = $5)
	AND ($6 = '' OR (e.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $6::date)
	AND ($7 = '' OR (e.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $7::date)`

func (h *Handler) refList(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		f, err := readRefQuery(r)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "bad_filter", err.Error())
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
		if size < 1 || size > MaxPageSize {
			size = 25
		}
		var list []RefEntry
		var total int
		var can refRights
		err = h.tx(q, func(tx pgx.Tx) error {
			args := []any{q.group, c.Cat, f.status, f.search, f.parent, f.from, f.to}
			if err := tx.QueryRow(q.ctx, `SELECT count(*)`+refFrom+refWhere, args...).Scan(&total); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `SELECT `+refSelect+refFrom+refWhere+` ORDER BY e.code LIMIT $8 OFFSET $9`, append(args, size, (page-1)*size)...)
			if err != nil {
				return err
			}
			if list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RefEntry, error) { return scanRef(r) }); err != nil {
				return err
			}
			can, err = q.refRights(tx, c.Res)
			return err
		})
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if list == nil {
			list = []RefEntry{}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"catalogue": c, "entries": list, "total": total, "page": page, "pageSize": size, "can": can})
	}
}

// refExport streams every entry the filters select, in pages, as CSV. Codes stay text and no cell
// can run as a spreadsheet formula.
func (h *Handler) refExport(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		f, err := readRefQuery(r)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "bad_filter", err.Error())
			return
		}
		var all []RefEntry
		err = h.tx(q, func(tx pgx.Tx) error {
			can, err := q.refRights(tx, c.Res)
			if err != nil {
				return err
			}
			if !can.Download {
				return forbidden("You may not download this list.")
			}
			args := []any{q.group, c.Cat, f.status, f.search, f.parent, f.from, f.to}
			for offset := 0; ; offset += 1000 {
				rows, err := tx.Query(q.ctx, `SELECT `+refSelect+refFrom+refWhere+` ORDER BY e.code, e.id LIMIT 1000 OFFSET $8`, append(args, offset)...)
				if err != nil {
					return err
				}
				page, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RefEntry, error) { return scanRef(r) })
				if err != nil {
					return err
				}
				all = append(all, page...)
				if len(page) < 1000 {
					break
				}
			}
			q.auditRef(tx, c, "exported", "", map[string]any{"rows": len(all), "status": f.status})
			return nil
		})
		var p *httpx.Problem
		if errors.As(err, &p) {
			httpx.Fail(w, p.Status, p.Code, p.Message)
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, c.Key))
		w.Header().Set("Cache-Control", "no-store")
		cw := csv.NewWriter(w)
		head := []string{"Code", "Name"}
		if c.RefLabel != "" {
			head = append(head, c.RefLabel)
		}
		head = append(head, geoCSVHead(c)...)
		if c.Parent != "" {
			head = append(head, "Parent code", "Parent name")
		}
		head = append(head, "Other names", "Status", "Created at (IST)", "Updated at (IST)")
		_ = cw.Write(head)
		ist := time.FixedZone("IST", 330*60)
		for _, e := range all {
			rec := []string{InertCell(e.Code), InertCell(e.Name)}
			if c.RefLabel != "" {
				rec = append(rec, InertCell(deref(e.Ref)))
			}
			rec = append(rec, geoCSVRow(c, e)...)
			if c.Parent != "" {
				if e.Parent != nil {
					rec = append(rec, InertCell(e.Parent.Code), InertCell(e.Parent.Name))
				} else {
					rec = append(rec, "", "")
				}
			}
			status := "Active"
			if e.Deleted {
				status = "In recycle bin"
			} else if !e.Active {
				status = "Inactive"
			}
			upd := ""
			if e.UpdatedAt != nil {
				upd = e.UpdatedAt.In(ist).Format("02/01/2006 15:04:05")
			}
			rec = append(rec, InertCell(strings.Join(e.Aliases, "; ")), status, e.CreatedAt.In(ist).Format("02/01/2006 15:04:05"), upd)
			_ = cw.Write(rec)
		}
		cw.Flush()
	}
}

// InertCell keeps a spreadsheet cell as text: one that would start a formula gets a leading quote.
func InertCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// refLookalikes lists live entries of the catalogue whose folded name matches the given name, so a
// user can see a likely duplicate before saving. It never blocks a save by itself.
func (h *Handler) refLookalikes(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		key := NameKey(r.URL.Query().Get("name"))
		list := []RefEntry{}
		if utf8.RuneCountInString(key) >= 2 {
			if err := h.tx(q, func(tx pgx.Tx) (err error) {
				list, err = lookalikes(q, tx, c, key, nil)
				return err
			}); err != nil {
				httpx.Internal(w, r, err)
				return
			}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"entries": list})
	}
}

func lookalikes(q *req, tx pgx.Tx, c RefCatalogue, key string, except *uuid.UUID) ([]RefEntry, error) {
	rows, err := tx.Query(q.ctx, `SELECT `+refSelect+refFrom+`
		WHERE e.group_id = $1 AND e.catalogue = $2 AND e.deleted_at IS NULL AND ($4::uuid IS NULL OR e.id <> $4)
		  AND (e.name_key = $3 OR (char_length($3) >= 4 AND (e.name_key LIKE $3 || '%' OR $3 LIKE e.name_key || '%'))
		       OR EXISTS (SELECT 1 FROM unnest(e.aliases) a WHERE lower(a) = lower($5)))
		ORDER BY e.code LIMIT 10`, q.group, c.Cat, key, except, key)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RefEntry, error) { return scanRef(r) })
	if list == nil {
		list = []RefEntry{}
	}
	return list, err
}

// refParents lists the live, active entries of the catalogue's parent kind, for the form.
func (h *Handler) refParents(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		list := []Ref{}
		if c.Parent != "" {
			search, _ := searchTerm(r.URL.Query().Get("q"))
			err := h.tx(q, func(tx pgx.Tx) error {
				rows, err := tx.Query(q.ctx, `SELECT id, code, name, is_active FROM reference_entries
					WHERE group_id = $1 AND catalogue = $2 AND deleted_at IS NULL AND is_active
					  AND ($3 = '' OR code ILIKE $3 || '%' OR name ILIKE '%' || $3 || '%') ORDER BY code LIMIT 500`, q.group, c.Parent, search)
				if err != nil {
					return err
				}
				list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Ref, error) {
					var x Ref
					err := r.Scan(&x.ID, &x.Code, &x.Name, &x.Active)
					return x, err
				})
				return err
			})
			if err != nil {
				httpx.Internal(w, r, err)
				return
			}
		}
		if list == nil {
			list = []Ref{}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"parents": list})
	}
}

type refInput struct {
	Code     *string    `json:"code"`
	Name     *string    `json:"name"`
	Ref      *string    `json:"ref"`
	ParentID *uuid.UUID `json:"parentId"`
	Aliases  []string   `json:"aliases"`
	Active   *bool      `json:"active"`
	Version  int        `json:"version"`
	// Confirmed: the user saw the look-alike entries and still wants to save.
	Confirmed bool `json:"confirmLookalike"`
	// GEO-01. A field left out is not changed; "" clears a field that may be cleared.
	StateKind             *string `json:"stateKind"`
	Capital               *string `json:"capital"`
	CapitalRole           *string `json:"capitalRole"`
	AdditionalCapital     *string `json:"additionalCapital"`
	AdditionalCapitalRole *string `json:"additionalCapitalRole"`
	ShortCode             *string `json:"shortCode"`
	LGDCode               *string `json:"lgdCode"`
	cleared               map[string]bool
}

// clean checks and normalises the fields: code upper case, name trimmed with case kept, value per the
// catalogue's rule, aliases trimmed and unique.
func (in *refInput) clean(c RefCatalogue, creating bool) map[string]string {
	f := map[string]string{}
	if creating {
		code := ""
		if in.Code != nil {
			code = strings.ToUpper(strings.TrimSpace(*in.Code))
		}
		in.Code = &code
		pat := anyCode
		if c.code != nil {
			pat = c.code
		}
		switch {
		case code == "":
			f["code"] = "Enter the code."
		case !pat.MatchString(code) || !anyCode.MatchString(code):
			f["code"] = c.CodeHint
		}
		if c.ParentRequired && in.ParentID == nil {
			f["parentId"] = "Choose where this " + c.Noun + " belongs."
		}
		if c.Parent == "" && in.ParentID != nil {
			f["parentId"] = "A " + c.Noun + " has no parent."
		}
	}
	if in.Name != nil {
		n := strings.Join(strings.Fields(*in.Name), " ")
		in.Name = &n
		if n == "" {
			f["name"] = "Enter the name."
		} else if utf8.RuneCountInString(n) > 120 {
			f["name"] = "Use up to 120 characters."
		}
	} else if creating {
		f["name"] = "Enter the name."
	}
	if in.Ref != nil {
		v := strings.TrimSpace(*in.Ref)
		if v == "" {
			in.Ref = nil
		} else {
			if c.Key == "states" || c.Key == "post-offices" {
				v = strings.ToUpper(v)
			}
			in.Ref = &v
			switch {
			case c.RefLabel == "":
				f["ref"] = "This list has no extra value."
			case c.ref != nil && !c.ref.MatchString(v):
				f["ref"] = c.RefHint
			}
		}
	}
	if creating && c.RefRequired && in.Ref == nil {
		f["ref"] = "Enter the " + c.RefLabel + ". " + c.RefHint
	}
	in.cleanGeo(c, f)
	if in.Aliases != nil {
		seen := map[string]bool{}
		out := []string{}
		for _, a := range in.Aliases {
			a = strings.Join(strings.Fields(a), " ")
			if a == "" || seen[strings.ToLower(a)] {
				continue
			}
			if utf8.RuneCountInString(a) > 120 {
				f["aliases"] = "Use up to 120 characters for each other name."
			}
			seen[strings.ToLower(a)] = true
			out = append(out, a)
		}
		if len(out) > 20 {
			f["aliases"] = "Keep up to 20 other names."
		}
		in.Aliases = out
	}
	return f
}

// parentOK checks the named parent: live, active, of the catalogue's parent kind, in this group.
func parentOK(q *req, tx pgx.Tx, c RefCatalogue, id uuid.UUID) (Ref, map[string]string, error) {
	var p Ref
	var cat string
	var deleted bool
	err := tx.QueryRow(q.ctx, `SELECT id, code, name, is_active, catalogue, deleted_at IS NOT NULL FROM reference_entries
		WHERE id = $1 AND group_id = $2 FOR SHARE`, id, q.group).Scan(&p.ID, &p.Code, &p.Name, &p.Active, &cat, &deleted)
	parentCat, _ := refByCat(c.Parent)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (cat != c.Parent || deleted)) {
		return p, map[string]string{"parentId": fmt.Sprintf("Choose a %s of this group of companies.", parentCat.Noun)}, nil
	}
	if err != nil {
		return p, nil, err
	}
	if !p.Active {
		return p, map[string]string{"parentId": fmt.Sprintf("%s is inactive. Make it active first, or choose another %s.", p.Code, parentCat.Noun)}, nil
	}
	return p, nil, nil
}

// nameTakenByOther reports a live entry under the same parent that already uses this name.
// Official source rows may share a name with each other; a manual create, edit or restore may not.
func nameTakenByOther(q *req, tx pgx.Tx, c RefCatalogue, parent *uuid.UUID, name string, except *uuid.UUID) (bool, error) {
	var taken bool
	err := tx.QueryRow(q.ctx, `SELECT EXISTS (
		SELECT 1 FROM reference_entries
		WHERE group_id = $1 AND catalogue = $2 AND deleted_at IS NULL AND lower(name) = lower($3)
		  AND COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid) = COALESCE($4, '00000000-0000-0000-0000-000000000000'::uuid)
		  AND ($5::uuid IS NULL OR id <> $5))`, q.group, c.Cat, name, parent, except).Scan(&taken)
	return taken, err
}

// uniqueProblem turns a unique index failure into the field that clashes.
func uniqueProblem(err error, c RefCatalogue) map[string]string {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23505" {
		return nil
	}
	if strings.Contains(pg.ConstraintName, "code") {
		return map[string]string{"code": "This code is already used in this list."}
	}
	return map[string]string{"name": fmt.Sprintf("A %s with this name is already in this list under the same parent.", c.Noun)}
}

type refConflict struct{ now RefEntry }

func (refConflict) Error() string { return "conflict" }

func refReply(w http.ResponseWriter, r *http.Request, err error, c RefCatalogue) {
	var fe fieldErrors
	var cf refConflict
	var p *httpx.Problem
	switch {
	case errors.As(err, &fe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fe)
	case errors.As(err, &cf):
		httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile", "This "+c.Noun+" was changed by someone else. Here it is as it is now.", cf.now)
	case errors.As(err, &p):
		httpx.Fail(w, p.Status, p.Code, p.Message)
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "This "+c.Noun+" was not found.")
	default:
		httpx.Internal(w, r, err)
	}
}

func (h *Handler) refCreate(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in refInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		if f := in.clean(c, true); len(f) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
			return
		}
		q := begin(r)
		id, err := uuid.NewV7()
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		var created RefEntry
		var similar []RefEntry
		err = h.tx(q, func(tx pgx.Tx) error {
			can, err := q.refRights(tx, c.Res)
			if err != nil {
				return err
			}
			if !can.Create {
				return forbidden("Adding to this list needs the right given at the group itself.")
			}
			details := map[string]any{"code": *in.Code, "name": *in.Name}
			if in.ParentID != nil {
				p, f, err := parentOK(q, tx, c, *in.ParentID)
				if err != nil {
					return err
				}
				if f != nil {
					return fieldErrors(f)
				}
				details["parent"] = map[string]any{"id": p.ID, "code": p.Code, "name": p.Name}
				if in.ShortCode != nil && !strings.HasPrefix(*in.ShortCode, p.Code+"-") {
					return fieldErrors{"shortCode": "The short code starts with the state code, such as " + p.Code + "-PAL."}
				}
			}
			// A taken code is reported before any look-alike name; the unique index still settles a race.
			var taken bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM reference_entries WHERE group_id = $1 AND catalogue = $2
				AND upper(code) = $3 AND deleted_at IS NULL)`, q.group, c.Cat, *in.Code).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return fieldErrors{"code": "This code is already used in this list."}
			}
			if taken, err = nameTakenByOther(q, tx, c, in.ParentID, *in.Name, nil); err != nil {
				return err
			} else if taken {
				return fieldErrors{"name": fmt.Sprintf("A %s with this name is already in this list under the same parent.", c.Noun)}
			}
			if !in.Confirmed {
				if similar, err = lookalikes(q, tx, c, NameKey(*in.Name), nil); err != nil {
					return err
				}
				if len(similar) > 0 {
					return errLookalike
				}
			}
			if in.Ref != nil {
				details["ref"] = *in.Ref
			}
			aliases := in.Aliases
			if aliases == nil {
				aliases = []string{}
			}
			if _, err := tx.Exec(q.ctx, `SAVEPOINT ref_insert`); err != nil {
				return err
			}
			_, err = tx.Exec(q.ctx, `INSERT INTO reference_entries (id, group_id, catalogue, parent_id, code, name, name_key, ref, aliases, created_by,
					state_kind, capital, capital_role, additional_capital, additional_capital_role, short_code, lgd_code)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`, id, q.group, c.Cat, in.ParentID, *in.Code, *in.Name, NameKey(*in.Name), in.Ref, aliases, q.p.UserID,
				in.StateKind, in.Capital, in.CapitalRole, in.AdditionalCapital, in.AdditionalCapitalRole, in.ShortCode, in.LGDCode)
			if f := geoUniqueProblem(err); f != nil {
				return fieldErrors(f)
			}
			if f := uniqueProblem(err, c); f != nil {
				return fieldErrors(f)
			}
			if err != nil {
				return err
			}
			q.auditRef(tx, c, "created", id.String(), details)
			created, err = scanRef(tx.QueryRow(q.ctx, `SELECT `+refSelect+refFrom+` WHERE e.id = $1`, id))
			return err
		})
		if errors.Is(err, errLookalike) {
			httpx.FailDetails(w, http.StatusConflict, "lookalike",
				"Entries with a similar name are already in this list. Check them, then save again to add this one as well.", map[string]any{"entries": similar})
			return
		}
		if err != nil {
			refReply(w, r, err, c)
			return
		}
		httpx.JSON(w, http.StatusCreated, created)
	}
}

var errLookalike = errors.New("lookalike")

func entryID(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "entryID"))
	return id, err == nil
}

// lockRef reads one entry of the catalogue for change.
func lockRef(q *req, tx pgx.Tx, c RefCatalogue, id uuid.UUID) (RefEntry, error) {
	if _, err := tx.Exec(q.ctx, `SELECT 1 FROM reference_entries WHERE id = $1 AND group_id = $2 AND catalogue = $3 FOR UPDATE`, id, q.group, c.Cat); err != nil {
		return RefEntry{}, err
	}
	return scanRef(tx.QueryRow(q.ctx, `SELECT `+refSelect+refFrom+` WHERE e.id = $1 AND e.group_id = $2 AND e.catalogue = $3`, id, q.group, c.Cat))
}

func (h *Handler) refUpdate(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := entryID(r)
		if !ok {
			httpx.Fail(w, http.StatusNotFound, "not_found", "This "+c.Noun+" was not found.")
			return
		}
		var in refInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		if in.Code != nil || in.ParentID != nil {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"code": "The code and the parent are fixed once saved."})
			return
		}
		if f := in.clean(c, false); len(f) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
			return
		}
		q := begin(r)
		var now RefEntry
		changed := false
		err := h.tx(q, func(tx pgx.Tx) error {
			can, err := q.refRights(tx, c.Res)
			if err != nil {
				return err
			}
			if !can.Edit {
				return forbidden("Changing this list needs the right given at the group itself.")
			}
			old, err := lockRef(q, tx, c, id)
			if err != nil {
				return err
			}
			if old.Deleted {
				return &httpx.Problem{Status: http.StatusConflict, Code: "deleted", Message: "This " + c.Noun + " is in the recycle bin. Restore it first."}
			}
			if in.Version != old.Version {
				return refConflict{now: old}
			}
			name, ref, aliases, active := old.Name, old.Ref, old.Aliases, old.Active
			details := map[string]any{"code": old.Code}
			if in.Name != nil && *in.Name != old.Name {
				var parentID *uuid.UUID
				if old.Parent != nil {
					parentID = &old.Parent.ID
				}
				taken, err := nameTakenByOther(q, tx, c, parentID, *in.Name, &id)
				if err != nil {
					return err
				}
				if taken {
					return fieldErrors{"name": fmt.Sprintf("A %s with this name is already in this list under the same parent.", c.Noun)}
				}
				details["name"] = map[string]any{"from": old.Name, "to": *in.Name}
				name = *in.Name
				// The old name stays findable as another name.
				if !containsFold(aliases, old.Name) {
					aliases = append(append([]string{}, aliases...), old.Name)
				}
			}
			if in.Ref != nil || (c.RefLabel != "" && in.Ref == nil && r.URL.Query().Get("clearRef") == "1") {
				if c.RefRequired && in.Ref == nil {
					return fieldErrors{"ref": "Enter the " + c.RefLabel + ". " + c.RefHint}
				}
				if deref(in.Ref) != deref(old.Ref) {
					details["ref"] = map[string]any{"from": old.Ref, "to": in.Ref}
					ref = in.Ref
				}
			}
			if in.Aliases != nil && strings.Join(in.Aliases, "\x00") != strings.Join(aliases, "\x00") {
				details["aliases"] = map[string]any{"from": aliases, "to": in.Aliases}
				aliases = in.Aliases
			}
			geo, err := geoUpdate(c, old, &in, details)
			if err != nil {
				return err
			}
			if in.Active != nil && *in.Active != old.Active {
				if *in.Active && old.Parent != nil && !old.Parent.Active {
					return fieldErrors{"active": fmt.Sprintf("Its parent %s is inactive. Make the parent active first.", old.Parent.Code)}
				}
				details["active"] = map[string]any{"from": old.Active, "to": *in.Active}
				active = *in.Active
			}
			if len(details) == 1 {
				now = old // no change: nothing saved, no edit recorded
				return nil
			}
			changed = true
			if _, err := tx.Exec(q.ctx, `SAVEPOINT ref_update`); err != nil {
				return err
			}
			_, err = tx.Exec(q.ctx, `UPDATE reference_entries SET name = $2, name_key = $3, ref = $4, aliases = $5, is_active = $6,
				updated_by = $7, updated_at = now(), version = version + 1,
				state_kind = $8, capital = $9, capital_role = $10, additional_capital = $11, additional_capital_role = $12, short_code = $13, lgd_code = $14
				WHERE id = $1`, id, name, NameKey(name), ref, aliases, active, q.p.UserID,
				geo.StateKind, geo.Capital, geo.CapitalRole, geo.AdditionalCapital, geo.AdditionalCapitalRole, geo.ShortCode, geo.LGDCode)
			if f := geoUniqueProblem(err); f != nil {
				return fieldErrors(f)
			}
			if f := uniqueProblem(err, c); f != nil {
				return fieldErrors(f)
			}
			if err != nil {
				return err
			}
			action := "updated"
			if v, ok := details["active"]; ok && len(details) == 2 {
				if v.(map[string]any)["to"] == true {
					action = "reactivated"
				} else {
					action = "disabled"
				}
			}
			q.auditRef(tx, c, action, id.String(), details)
			now, err = scanRef(tx.QueryRow(q.ctx, `SELECT `+refSelect+refFrom+` WHERE e.id = $1`, id))
			return err
		})
		if err != nil {
			refReply(w, r, err, c)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"entry": now, "changed": changed})
	}
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// refInUse says why an entry cannot go to the recycle bin, or "" when it is unused.
func refInUse(q *req, tx pgx.Tx, c RefCatalogue, e RefEntry) (string, error) {
	if e.Children > 0 {
		return fmt.Sprintf("%d entries are filed under it. Disable it instead.", e.Children), nil
	}
	var n int
	if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM party_addresses WHERE $1 IN (geo_id, state_id, district_id, sub_district_id, block_id,
		police_station_id, post_office_id)`, e.ID).Scan(&n); err != nil {
		return "", err
	}
	if n > 0 {
		return fmt.Sprintf("%d party addresses use it. Disable it instead.", n), nil
	}
	if c.Cat == "hsn_sac" || c.Cat == "tds_section" {
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM tax_reference_rules WHERE group_id = $1 AND entry_id = $2 AND status = 'active'`, q.group, e.ID).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return fmt.Sprintf("%d dated tax references use it. Withdraw them first.", n), nil
		}
	}
	if c.Cat != "hsn_sac" && c.Cat != "department" && c.Cat != "designation" {
		return "", nil
	}
	rows, err := tx.Query(q.ctx, `SELECT id FROM companies WHERE group_id = $1`, q.group)
	if err != nil {
		return "", err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return "", err
	}
	if err := db.SetCompanyIDs(q.ctx, tx, ids); err != nil {
		return "", err
	}
	defer db.SetCompanyIDs(q.ctx, tx, q.companies) //nolint:errcheck
	switch c.Cat {
	case "hsn_sac":
		if err := tx.QueryRow(q.ctx, `SELECT
			(SELECT count(*) FROM items i JOIN companies co ON co.id = i.company_id WHERE co.group_id = $1 AND i.hsn_code = $2) +
			(SELECT count(*) FROM products p WHERE p.group_id = $1 AND p.hsn_code = $2)`, q.group, e.Code).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return fmt.Sprintf("%d items or products use it. Disable it instead.", n), nil
		}
	case "department", "designation":
		names := append([]string{e.Name}, e.Aliases...)
		col := "e.department"
		if c.Cat == "designation" {
			col = "e.designation"
		}
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM employees e JOIN companies co ON co.id = e.company_id
			WHERE co.group_id = $1 AND lower(`+col+`) = ANY(SELECT lower(x) FROM unnest($2::text[]) x)`, q.group, names).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return fmt.Sprintf("%d employees use it. Disable it instead.", n), nil
		}
	}
	return "", nil
}

func (h *Handler) refDelete(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := entryID(r)
		if !ok {
			httpx.Fail(w, http.StatusNotFound, "not_found", "This "+c.Noun+" was not found.")
			return
		}
		version, _ := strconv.Atoi(r.URL.Query().Get("version"))
		q := begin(r)
		err := h.tx(q, func(tx pgx.Tx) error {
			can, err := q.refRights(tx, c.Res)
			if err != nil {
				return err
			}
			if !can.Delete {
				return forbidden("Removing from this list needs the right given at the group itself.")
			}
			old, err := lockRef(q, tx, c, id)
			if err != nil {
				return err
			}
			if old.Deleted {
				return &httpx.Problem{Status: http.StatusConflict, Code: "deleted", Message: "This " + c.Noun + " is already in the recycle bin."}
			}
			if version != old.Version {
				return refConflict{now: old}
			}
			why, err := refInUse(q, tx, c, old)
			if err != nil {
				return err
			}
			if why != "" {
				return &httpx.Problem{Status: http.StatusConflict, Code: "in_use", Message: why}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE reference_entries SET deleted_at = now(), deleted_by = $2, version = version + 1 WHERE id = $1`, id, q.p.UserID); err != nil {
				return err
			}
			q.auditRef(tx, c, "recycled", id.String(), map[string]any{"code": old.Code, "name": old.Name})
			return nil
		})
		if err != nil {
			refReply(w, r, err, c)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) refRestore(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := entryID(r)
		if !ok {
			httpx.Fail(w, http.StatusNotFound, "not_found", "This "+c.Noun+" was not found.")
			return
		}
		q := begin(r)
		var now RefEntry
		err := h.tx(q, func(tx pgx.Tx) error {
			can, err := q.refRights(tx, c.Res)
			if err != nil {
				return err
			}
			if !can.Delete {
				return forbidden("Restoring to this list needs the right given at the group itself.")
			}
			old, err := lockRef(q, tx, c, id)
			if err != nil {
				return err
			}
			if !old.Deleted {
				return &httpx.Problem{Status: http.StatusConflict, Code: "not_deleted", Message: "This " + c.Noun + " is not in the recycle bin."}
			}
			if old.Parent != nil && !old.Parent.Active {
				return &httpx.Problem{Status: http.StatusConflict, Code: "parent_inactive",
					Message: fmt.Sprintf("Its parent %s is inactive or in the recycle bin. Restore or reactivate the parent first.", old.Parent.Code)}
			}
			var parentID *uuid.UUID
			if old.Parent != nil {
				parentID = &old.Parent.ID
			}
			if taken, err := nameTakenByOther(q, tx, c, parentID, old.Name, &id); err != nil {
				return err
			} else if taken {
				return &httpx.Problem{Status: http.StatusConflict, Code: "collision", Message: "Another entry under the same parent now uses its name. It stays in the recycle bin."}
			}
			if _, err := tx.Exec(q.ctx, `SAVEPOINT ref_restore`); err != nil {
				return err
			}
			_, err = tx.Exec(q.ctx, `UPDATE reference_entries SET deleted_at = NULL, deleted_by = NULL, updated_by = $2, updated_at = now(), version = version + 1 WHERE id = $1`, id, q.p.UserID)
			if f := geoUniqueProblem(err); f != nil {
				return &httpx.Problem{Status: http.StatusConflict, Code: "collision", Message: "Another entry now uses its district short code or LGD code. It stays in the recycle bin."}
			}
			if f := uniqueProblem(err, c); f != nil {
				// Another live entry took its code or name meanwhile: it stays in the bin.
				msg := "Another entry now uses its code. It stays in the recycle bin."
				if _, ok := f["name"]; ok {
					msg = "Another entry under the same parent now uses its name. It stays in the recycle bin."
				}
				return &httpx.Problem{Status: http.StatusConflict, Code: "collision", Message: msg}
			}
			if err != nil {
				return err
			}
			q.auditRef(tx, c, "restored", id.String(), map[string]any{"code": old.Code, "name": old.Name})
			now, err = scanRef(tx.QueryRow(q.ctx, `SELECT `+refSelect+refFrom+` WHERE e.id = $1`, id))
			return err
		})
		if err != nil {
			refReply(w, r, err, c)
			return
		}
		httpx.JSON(w, http.StatusOK, now)
	}
}

func (h *Handler) refHistory(c RefCatalogue) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := entryID(r)
		if !ok {
			httpx.Fail(w, http.StatusNotFound, "not_found", "This "+c.Noun+" was not found.")
			return
		}
		q := begin(r)
		var list []historyRow
		err := h.tx(q, func(tx pgx.Tx) error {
			var exists bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM reference_entries WHERE id = $1 AND group_id = $2 AND catalogue = $3)`, id, q.group, c.Cat).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return pgx.ErrNoRows
			}
			rows, err := tx.Query(q.ctx, `
				SELECT l.at, l.action, l.details, u.full_name, co.short_name
				  FROM audit_log l
				  LEFT JOIN users u      ON u.id = l.user_id
				  LEFT JOIN companies co ON co.id = l.company_id
				 WHERE l.entity = 'reference_entry' AND l.entity_id = $1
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
			refReply(w, r, err, c)
			return
		}
		if list == nil {
			list = []historyRow{}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
	}
}
