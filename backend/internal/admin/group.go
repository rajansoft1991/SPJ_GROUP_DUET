package admin

// Group setup: the group's business categories, sub-categories and types of business, their
// module lists, and the companies of the group with their types. These used to come only from
// the seed. Every route here needs the admin.company permission held at the group itself
// (Group Admin, or a Super Admin): a company administrator cannot see the other companies.

import (
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/plugin"
)

func (h *Handler) groupRoutes(r chi.Router) {
	r.Route("/group", func(r chi.Router) {
		r.Get("/", h.getGroup)
		r.Put("/", h.renameGroup)
		r.Post("/nodes", h.createNode)
		r.Get("/code-available", h.groupCodeAvailable)
		r.Put("/nodes/{level}/{nodeID}", h.updateNode)
		r.Delete("/nodes/{level}/{nodeID}", h.deleteNode)
		r.Put("/nodes/{level}/{nodeID}/modules", h.saveNodeModules)
		r.Post("/companies", h.createCompany)
		r.Put("/companies/{targetID}/types", h.saveCompanyTypes)
		r.Put("/companies/{targetID}/status", h.setCompanyStatus)
		r.Get("/companies/{targetID}/branches", h.groupBranches)
		r.Post("/companies/{targetID}/branches", h.groupAddBranch)
		r.Get("/companies/{targetID}/branches/code-available", h.groupBranchCodeAvailable)
		r.Put("/companies/{targetID}/branches/{branchID}", h.groupEditBranch)
		r.Put("/companies/{targetID}/branches/{branchID}/classification", h.groupClassifyBranch)
		r.Get("/head-offices", h.groupHeadOffices)
		r.Get("/location-review", h.groupLocationReview)
		r.Put("/companies/{targetID}/locations", h.setCompanyLocations)
		r.Post("/locations", h.createLocation)
		r.Put("/locations/{locationID}", h.updateLocation)
		r.Delete("/locations/{locationID}", h.deleteLocation)
		r.Put("/locations/{locationID}/companies", h.setLocationCompanies)
		r.Get("/recycle-bin", h.groupBin)
		r.Post("/recycle-bin/{level}/{id}/restore", h.groupBinRestore)
	})
}

// nodeTable describes the three editable levels of the tree.
var nodeTable = map[string]struct{ table, parent, modules, label string }{
	"category":    {"business_categories", "group_id", "business_category_modules", "category"},
	"subCategory": {"business_sub_categories", "category_id", "business_sub_category_modules", "sub-category"},
	"type":        {"business_types", "sub_category_id", "business_type_modules", "type of business"},
}

// groupLoad loads the request and checks the group-level right: view to read, edit to change.
func (h *Handler) groupLoad(w http.ResponseWriter, r *http.Request, act authz.Action) (*req, bool) {
	q, ok := h.load(w, r)
	if !ok {
		return nil, false
	}
	if !q.actor.can(q.nodes.group, "admin.company", act) {
		if act == authz.View {
			forbidden(w, "Only group administrators can see the group setup.")
		} else {
			forbidden(w, "Only group administrators can change the group setup.")
		}
		return nil, false
	}
	return q, true
}

type moduleOpt struct {
	ID   int16  `json:"-"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type typeOut struct {
	ID        uuid.UUID       `json:"id"`
	Code      string          `json:"code"`
	Name      string          `json:"name"`
	SortOrder int             `json:"sortOrder"`
	Modules   map[string]bool `json:"modules"` // changes to the sub-category's list
	Enabled   []string        `json:"enabled"` // the resulting list
	Companies int             `json:"companies"`
}

type subOut struct {
	ID        uuid.UUID       `json:"id"`
	Code      string          `json:"code"`
	Name      string          `json:"name"`
	SortOrder int             `json:"sortOrder"`
	Modules   map[string]bool `json:"modules"` // changes to the category's list
	Types     []*typeOut      `json:"types"`
}

type catOut struct {
	ID            uuid.UUID `json:"id"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	SortOrder     int       `json:"sortOrder"`
	Modules       []string  `json:"modules"` // the default list
	SubCategories []*subOut `json:"subCategories"`
}

type companyType struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Primary bool      `json:"primary"`
}

type companyOut struct {
	ID        uuid.UUID     `json:"id"`
	Code      string        `json:"code"`
	ShortName string        `json:"shortName"`
	LegalName string        `json:"legalName"`
	TaxID     *string       `json:"taxId"`
	Status    string        `json:"status"`
	Branches  int           `json:"branches"`
	Types     []companyType `json:"types"`
	Modules   []string      `json:"modules"`
	Locations []location    `json:"locations"`
}

// location is a branch of a company, as the group tree shows it.
type location struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	IsActive bool      `json:"isActive"`
	Types    []string  `json:"types"` // types of business run there
}

func (h *Handler) modules(q *req) ([]moduleOpt, error) {
	rows, err := h.pool.Query(q.ctx, `SELECT id, code, name FROM modules ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (moduleOpt, error) {
		var m moduleOpt
		return m, row.Scan(&m.ID, &m.Code, &m.Name)
	})
}

func (h *Handler) getGroup(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.View)
	if !ok {
		return
	}
	gid := q.nodes.group.ID
	mods, err := h.modules(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var group struct {
		ID   uuid.UUID `json:"id"`
		Code string    `json:"code"`
		Name string    `json:"name"`
	}
	if err := h.pool.QueryRow(q.ctx, `SELECT id, code, name FROM company_groups WHERE id = $1`, gid).Scan(&group.ID, &group.Code, &group.Name); err != nil {
		httpx.Internal(w, r, err)
		return
	}

	cats := []*catOut{}
	catByID := map[uuid.UUID]*catOut{}
	subByID := map[uuid.UUID]*subOut{}
	typeByID := map[uuid.UUID]*typeOut{}
	err = func() error {
		rows, err := h.pool.Query(q.ctx, `
			SELECT k.id, k.code, k.name, k.sort_order,
			       COALESCE((SELECT array_agg(m.code ORDER BY m.sort_order) FROM business_category_modules km JOIN modules m ON m.id = km.module_id WHERE km.category_id = k.id), '{}')
			  FROM business_categories k WHERE k.group_id = $1 AND k.deleted_at IS NULL ORDER BY k.sort_order, k.name`, gid)
		if err != nil {
			return err
		}
		for rows.Next() {
			c := &catOut{SubCategories: []*subOut{}}
			if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.SortOrder, &c.Modules); err != nil {
				rows.Close()
				return err
			}
			cats = append(cats, c)
			catByID[c.ID] = c
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = h.pool.Query(q.ctx, `
			SELECT s.id, s.category_id, s.code, s.name, s.sort_order
			  FROM business_sub_categories s JOIN business_categories k ON k.id = s.category_id
			 WHERE k.group_id = $1 AND s.deleted_at IS NULL AND k.deleted_at IS NULL ORDER BY s.sort_order, s.name`, gid)
		if err != nil {
			return err
		}
		for rows.Next() {
			s := &subOut{Modules: map[string]bool{}, Types: []*typeOut{}}
			var parent uuid.UUID
			if err := rows.Scan(&s.ID, &parent, &s.Code, &s.Name, &s.SortOrder); err != nil {
				rows.Close()
				return err
			}
			catByID[parent].SubCategories = append(catByID[parent].SubCategories, s)
			subByID[s.ID] = s
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = h.pool.Query(q.ctx, `
			SELECT t.id, t.sub_category_id, t.code, t.name, t.sort_order,
			       (SELECT count(*) FROM company_business_types cbt WHERE cbt.business_type_id = t.id),
			       COALESCE((SELECT array_agg(m.code ORDER BY m.sort_order) FROM business_type_enabled_modules e JOIN modules m ON m.id = e.module_id WHERE e.business_type_id = t.id), '{}')
			  FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id JOIN business_categories k ON k.id = s.category_id
			 WHERE k.group_id = $1 AND t.deleted_at IS NULL AND s.deleted_at IS NULL AND k.deleted_at IS NULL ORDER BY t.sort_order, t.name`, gid)
		if err != nil {
			return err
		}
		for rows.Next() {
			t := &typeOut{Modules: map[string]bool{}}
			var parent uuid.UUID
			if err := rows.Scan(&t.ID, &parent, &t.Code, &t.Name, &t.SortOrder, &t.Companies, &t.Enabled); err != nil {
				rows.Close()
				return err
			}
			subByID[parent].Types = append(subByID[parent].Types, t)
			typeByID[t.ID] = t
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = h.pool.Query(q.ctx, `
			SELECT 's', sm.sub_category_id, m.code, sm.enabled FROM business_sub_category_modules sm JOIN modules m ON m.id = sm.module_id
			UNION ALL
			SELECT 't', tm.business_type_id, m.code, tm.enabled FROM business_type_modules tm JOIN modules m ON m.id = tm.module_id`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var kind, code string
			var id uuid.UUID
			var on bool
			if err := rows.Scan(&kind, &id, &code, &on); err != nil {
				rows.Close()
				return err
			}
			if kind == "s" && subByID[id] != nil {
				subByID[id].Modules[code] = on
			} else if kind == "t" && typeByID[id] != nil {
				typeByID[id].Modules[code] = on
			}
		}
		rows.Close()
		return rows.Err()
	}()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	rows, err := h.pool.Query(q.ctx, `
		SELECT c.id, c.code, c.short_name, c.legal_name, c.tax_id, c.status,
		       (SELECT count(*) FROM branches b WHERE b.company_id = c.id AND b.is_active),
		       COALESCE((SELECT array_agg(m.code ORDER BY m.sort_order) FROM company_enabled_modules e JOIN modules m ON m.id = e.module_id WHERE e.company_id = c.id), '{}')
		  FROM companies c WHERE c.group_id = $1 ORDER BY c.status, c.short_name`, gid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	companies, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*companyOut, error) {
		c := &companyOut{Types: []companyType{}, Locations: []location{}}
		return c, row.Scan(&c.ID, &c.Code, &c.ShortName, &c.LegalName, &c.TaxID, &c.Status, &c.Branches, &c.Modules)
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	byCompany := map[uuid.UUID]*companyOut{}
	for _, c := range companies {
		byCompany[c.ID] = c
	}
	rows, err = h.pool.Query(q.ctx, `
		SELECT cbt.company_id, t.id, t.name, cbt.is_primary
		  FROM company_business_types cbt JOIN business_types t ON t.id = cbt.business_type_id
		  JOIN companies c ON c.id = cbt.company_id WHERE c.group_id = $1
		 ORDER BY cbt.is_primary DESC, t.name`, gid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var cid uuid.UUID
		var t companyType
		if err := rows.Scan(&cid, &t.ID, &t.Name, &t.Primary); err != nil {
			rows.Close()
			httpx.Internal(w, r, err)
			return
		}
		if c := byCompany[cid]; c != nil {
			c.Types = append(c.Types, t)
		}
	}
	rows.Close()
	rows, err = h.pool.Query(q.ctx, `
		SELECT b.company_id, b.id, b.name, b.kind, b.is_active,
		       COALESCE((SELECT array_agg(t.name ORDER BY t.name) FROM branch_business_types bt JOIN business_types t ON t.id = bt.business_type_id
		                  WHERE bt.branch_id = b.id), '{}')
		  FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.group_id = $1
		 ORDER BY b.is_active DESC, (b.kind = 'head_office') DESC, b.name`, gid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var cid uuid.UUID
		var l location
		if err := rows.Scan(&cid, &l.ID, &l.Name, &l.Kind, &l.IsActive, &l.Types); err != nil {
			rows.Close()
			httpx.Internal(w, r, err)
			return
		}
		if c := byCompany[cid]; c != nil {
			c.Locations = append(c.Locations, l)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		httpx.Internal(w, r, err)
		return
	}

	locs, err := h.groupLocations(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"group":      group,
		"categories": cats,
		"companies":  companies,
		"locations":  locs,
		"modules":    mods,
		"canEdit":    q.actor.can(q.nodes.group, "admin.company", authz.Edit),
		"current":    q.company,
	})
}

func (h *Handler) renameGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		// Code may be sent back unchanged or left out; any other value is refused (CODE-LOCK-01).
		Code codes.Sent `json:"code"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 80 {
		invalid(w, map[string]string{"name": "Use 2 to 80 characters."})
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		var stored string
		if err := tx.QueryRow(q.ctx, `SELECT code FROM company_groups WHERE id = $1 FOR NO KEY UPDATE`, q.nodes.group.ID).Scan(&stored); err != nil {
			return err
		}
		if !in.Code.Keeps(stored) {
			return errCodeLocked
		}
		if _, err := tx.Exec(q.ctx, `UPDATE company_groups SET name = $2 WHERE id = $1`, q.nodes.group.ID, in.Name); err != nil {
			return err
		}
		q.audit(tx, "group.renamed", "group", q.nodes.group.ID.String(), map[string]any{"name": in.Name})
		return nil
	})
	if errors.Is(err, errCodeLocked) {
		invalid(w, map[string]string{"code": codes.MsgLocked})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// nodeInGroup checks that a category, sub-category or type belongs to the request's group.
func (h *Handler) nodeInGroup(q *req, level string, id uuid.UUID) (bool, error) {
	var sql string
	switch level {
	case "category":
		sql = `SELECT EXISTS (SELECT 1 FROM business_categories WHERE id = $1 AND group_id = $2 AND deleted_at IS NULL)`
	case "subCategory":
		sql = `SELECT EXISTS (SELECT 1 FROM business_sub_categories s JOIN business_categories k ON k.id = s.category_id WHERE s.id = $1 AND k.group_id = $2 AND s.deleted_at IS NULL AND k.deleted_at IS NULL)`
	case "type":
		sql = `SELECT EXISTS (SELECT 1 FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id
		                      JOIN business_categories k ON k.id = s.category_id WHERE t.id = $1 AND k.group_id = $2
		                      AND t.deleted_at IS NULL AND s.deleted_at IS NULL AND k.deleted_at IS NULL)`
	default:
		return false, nil
	}
	var ok bool
	err := h.pool.QueryRow(q.ctx, sql, id, q.nodes.group.ID).Scan(&ok)
	return ok, err
}

type nodeInput struct {
	Level    string     `json:"level"`
	ParentID *uuid.UUID `json:"parentId"`
	// Code is given when adding. On an edit it may be left out or sent unchanged; a different
	// code is refused, because a code is locked once it is created (CODE-LOCK-01).
	Code      codes.Sent `json:"code"`
	Name      string     `json:"name"`
	SortOrder int        `json:"sortOrder"`
	code      string     // the checked code of a new node
}

// check checks the input. Adding, level is the new node's level; editing, it is empty and the
// code is compared with the stored one inside the transaction.
func (in *nodeInput) check(level string) map[string]string {
	in.Name = strings.TrimSpace(in.Name)
	f := map[string]string{}
	if level != "" {
		raw := in.Code.Value
		var msg string
		if in.code, msg = codes.Check(codes.Level(level), raw); msg != "" {
			f["code"] = msg
		}
	}
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 80 {
		f["name"] = "Use 2 to 80 characters."
	}
	if in.SortOrder < 0 || in.SortOrder > 9999 {
		f["sortOrder"] = "Use a number from 0 to 9999."
	}
	return f
}

// primaryProblem recognises the database's F16 check (migration 00044): a transaction that would
// leave a company without exactly one valid primary type of business fails as a whole at
// commit. It returns the field and the message to show, or empty strings for any other error.
// Nothing is chosen in the user's place: the change is refused and the fields say why.
func primaryProblem(err error) (field, msg string) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "company_primary_business_type" {
		return "", ""
	}
	switch pgErr.Detail {
	case "no_primary":
		return "primaryTypeId", "Choose which type is the main one."
	case "invalid_primary":
		return "primaryTypeId", "The main type of business was deleted or is not in this group. Choose another main type."
	default:
		return "typeIds", "A type of business was deleted or is not in this group. Remove it or choose another."
	}
}

// typeInUseProblem recognises the database refusal when a save would drop a company type that
// a document still uses. The foreign key rolls the save back. The message names that refusal
// instead of the general error. Any other error returns empty.
func typeInUseProblem(err error) string {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		return ""
	}
	if !strings.Contains(pgErr.ConstraintName, "business_type") && !strings.Contains(pgErr.TableName, "company_business_types") {
		return ""
	}
	return "A type of business used by documents cannot be removed. The company's types were not changed."
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// uniqueTable names the table whose unique index or scoped code check refused a write, from the
// constraint name (for example branches_company_id_code_key or locations_code_in_scope).
func uniqueTable(err error) string {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return ""
	}
	for _, t := range []string{"company_groups", "companies", "branches", "locations", "business_categories", "business_sub_categories", "business_types"} {
		if strings.HasPrefix(pgErr.ConstraintName, t+"_") {
			return t
		}
	}
	return ""
}

// legacyLocationMsg refuses a new branch at a location whose code was made under an older rule:
// the branch would take that code, and new codes are exactly 4 letters or digits (CODE-LOCK-01).
const legacyLocationMsg = "This location's code was made under an older rule, so a new branch cannot use it. Ask the group owner to review it."

// errCodeLocked: an edit sent a code other than the stored one (CODE-LOCK-01). Nothing is written.
var errCodeLocked = errors.New("code is locked after creation")

// codeProblem names the database's CODE-LOCK-01 check (migration 00045) that refused a write:
// code_format for a new code that does not meet its level's rule, code_locked for a changed code,
// or empty for any other error. Both are backstops: the application checks first.
func codeProblem(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" && (pgErr.ConstraintName == "code_format" || pgErr.ConstraintName == "code_locked") {
		return pgErr.ConstraintName
	}
	return ""
}

// Outcomes of a create or delete decided inside its transaction (F16).
var (
	errParentGone    = errors.New("parent deleted")
	errNodeGone      = errors.New("node deleted")
	errNodeChildren  = errors.New("node has children")
	errNodeCompanies = errors.New("type used by companies")
	errNodeUses      = errors.New("node tied to roles or grants")
)

// lockParentChain locks, FOR SHARE, the parent of a new sub-category (its category) or of a new
// type (its sub-category and that sub-category's category) and reports whether the chain is still
// open and in the group. A soft delete takes a stronger row lock, so the two cannot interleave.
func lockParentChain(q *req, tx pgx.Tx, level string, parent uuid.UUID) (bool, error) {
	var sql string
	switch level {
	case "subCategory":
		sql = `SELECT 1 FROM business_categories k WHERE k.id = $1 AND k.group_id = $2 AND k.deleted_at IS NULL FOR SHARE`
	case "type":
		sql = `SELECT 1 FROM business_sub_categories s JOIN business_categories k ON k.id = s.category_id
		        WHERE s.id = $1 AND k.group_id = $2 AND s.deleted_at IS NULL AND k.deleted_at IS NULL FOR SHARE OF s, k`
	default:
		return false, nil
	}
	var one int
	err := tx.QueryRow(q.ctx, sql, parent, q.nodes.group.ID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (h *Handler) createNode(w http.ResponseWriter, r *http.Request) {
	var in nodeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	t, known := nodeTable[in.Level]
	if !known {
		invalid(w, map[string]string{"level": "Choose category, sub-category or type of business."})
		return
	}
	f := in.check(in.Level)
	parent := q.nodes.group.ID
	if in.Level != "category" {
		parentLevel := map[string]string{"subCategory": "category", "type": "subCategory"}[in.Level]
		if in.ParentID == nil {
			f["parentId"] = "Choose where it belongs."
		} else if ok, err := h.nodeInGroup(q, parentLevel, *in.ParentID); err != nil {
			httpx.Internal(w, r, err)
			return
		} else if !ok {
			f["parentId"] = "Choose where it belongs."
		} else {
			parent = *in.ParentID
		}
	}
	if len(f) > 0 {
		invalid(w, f)
		return
	}
	id := uuid.Must(uuid.NewV7())
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		// The check above ran outside the transaction. Lock the parent chain against a delete
		// running at the same time and check it again: a delete that committed first is seen here,
		// and a delete that comes later waits for this insert and then finds the child (F16).
		if in.Level != "category" {
			if ok, err := lockParentChain(q, tx, in.Level, parent); err != nil {
				return err
			} else if !ok {
				return errParentGone
			}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO `+t.table+` (id, `+t.parent+`, code, name, sort_order) VALUES ($1, $2, $3, $4, $5)`,
			id, parent, in.code, in.Name, in.SortOrder); err != nil {
			return err
		}
		q.audit(tx, "group.node_created", in.Level, id.String(), map[string]any{"code": in.code, "name": in.Name})
		return nil
	})
	if errors.Is(err, errParentGone) {
		invalid(w, map[string]string{"parentId": "Where it belongs was deleted meanwhile. Choose another place."})
		return
	}
	if isUnique(err) || codeProblem(err) == "code_format" {
		invalid(w, map[string]string{"code": map[bool]string{true: codes.MsgDuplicate, false: codes.Hint(codes.Level(in.Level))}[isUnique(err)]})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) nodeFromURL(w http.ResponseWriter, r *http.Request, q *req) (string, uuid.UUID, bool) {
	level := chi.URLParam(r, "level")
	id, ok := urlID(w, r, "nodeID")
	if !ok {
		return "", uuid.Nil, false
	}
	found, err := h.nodeInGroup(q, level, id)
	if err != nil {
		httpx.Internal(w, r, err)
		return "", uuid.Nil, false
	}
	if !found {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return "", uuid.Nil, false
	}
	return level, id, true
}

func (h *Handler) updateNode(w http.ResponseWriter, r *http.Request) {
	var in nodeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	level, id, ok := h.nodeFromURL(w, r, q)
	if !ok {
		return
	}
	if f := in.check(""); len(f) > 0 {
		invalid(w, f)
		return
	}
	t := nodeTable[level]
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		var stored string
		if err := tx.QueryRow(q.ctx, `SELECT code FROM `+t.table+` WHERE id = $1 FOR NO KEY UPDATE`, id).Scan(&stored); err != nil {
			return err
		}
		if !in.Code.Keeps(stored) {
			return errCodeLocked
		}
		if _, err := tx.Exec(q.ctx, `UPDATE `+t.table+` SET name = $2, sort_order = $3 WHERE id = $1`, id, in.Name, in.SortOrder); err != nil {
			return err
		}
		q.audit(tx, "group.node_updated", level, id.String(), map[string]any{"name": in.Name, "sortOrder": in.SortOrder})
		return nil
	})
	if errors.Is(err, errCodeLocked) || codeProblem(err) == "code_locked" {
		invalid(w, map[string]string{"code": codes.MsgLocked})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// deleteNode removes an empty category, sub-category or type: one with nothing under it, no
// company using it, and no role or grant tied to it.
func (h *Handler) deleteNode(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	level, id, ok := h.nodeFromURL(w, r, q)
	if !ok {
		return
	}
	t := nodeTable[level]
	col := levelColumn[level]
	var childSQL string
	switch level {
	case "category":
		childSQL = `SELECT count(*) FROM business_sub_categories WHERE category_id = $1 AND deleted_at IS NULL`
	case "subCategory":
		childSQL = `SELECT count(*) FROM business_types WHERE sub_category_id = $1 AND deleted_at IS NULL`
	default:
		childSQL = `SELECT count(*) FROM company_business_types WHERE business_type_id = $1`
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		// Lock the companies that use a type under this node before the node itself, in the same
		// order the commit check uses (company, then chain), so a company edit running at the same
		// time finishes first or waits; the commit check then refuses whichever would leave a
		// company with a deleted type (F16).
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM companies WHERE id IN (
			SELECT cbt.company_id FROM company_business_types cbt
			  JOIN business_types t ON t.id = cbt.business_type_id
			  JOIN business_sub_categories s ON s.id = t.sub_category_id
			 WHERE t.id = $1 OR s.id = $1 OR s.category_id = $1) ORDER BY id FOR SHARE`, id); err != nil {
			return err
		}
		// Lock the node itself, then count what is under it inside the transaction. A create of a
		// child holds the node FOR SHARE until it commits, so the count here sees that child; a
		// create that starts later waits for this delete and then finds the node deleted (F16).
		var one int
		if err := tx.QueryRow(q.ctx, `SELECT 1 FROM `+t.table+` WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`, id).Scan(&one); errors.Is(err, pgx.ErrNoRows) {
			return errNodeGone
		} else if err != nil {
			return err
		}
		var children, companies, uses int
		if err := tx.QueryRow(q.ctx, childSQL, id).Scan(&children); err != nil {
			return err
		}
		if level == "type" {
			companies, children = children, 0
		}
		if err := tx.QueryRow(q.ctx,
			`SELECT (SELECT count(*) FROM role_assignments WHERE `+col+` = $1) + (SELECT count(*) FROM roles WHERE `+col+` = $1 AND deleted_at IS NULL)`, id).Scan(&uses); err != nil {
			return err
		}
		switch {
		case children > 0:
			return errNodeChildren
		case companies > 0:
			return errNodeCompanies
		case uses > 0:
			return errNodeUses
		}
		if _, err := tx.Exec(q.ctx, `UPDATE `+t.table+` SET deleted_at = now(), deleted_by = $2 WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "group.node_deleted", level, id.String(), nil)
		return nil
	})
	switch {
	case errors.Is(err, errNodeGone):
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return
	case errors.Is(err, errNodeChildren):
		httpx.Fail(w, http.StatusConflict, "in_use", "Move or delete what is under it first.")
		return
	case errors.Is(err, errNodeCompanies):
		httpx.Fail(w, http.StatusConflict, "in_use", "Companies use this type of business. Change their types first.")
		return
	case errors.Is(err, errNodeUses):
		httpx.Fail(w, http.StatusConflict, "in_use", "Roles or grants are tied to it. Remove them first.")
		return
	}
	if f, _ := primaryProblem(err); f != "" {
		httpx.Fail(w, http.StatusConflict, "in_use", "Companies use a type of business here. Change their types first.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// saveNodeModules sets a category's default list (true = in the list), or a sub-category's or
// type's changes to the list above it (true = add, false = remove, null = follow the level above).
func (h *Handler) saveNodeModules(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Modules map[string]*bool `json:"modules"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	level, id, ok := h.nodeFromURL(w, r, q)
	if !ok {
		return
	}
	mods, err := h.modules(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	ids := map[string]int16{}
	for _, m := range mods {
		ids[m.Code] = m.ID
	}
	for code, v := range in.Modules {
		if _, ok := ids[code]; !ok {
			invalid(w, map[string]string{"modules": "Unknown module " + code + "."})
			return
		}
		if code == "admin" && v != nil && !*v {
			invalid(w, map[string]string{"modules": "Administration cannot be switched off."})
			return
		}
	}
	t := nodeTable[level]
	keyCol := map[string]string{"category": "category_id", "subCategory": "sub_category_id", "type": "business_type_id"}[level]
	changes := map[string]any{}
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := plugin.LockRegistry(q.ctx, tx); err != nil {
			return err
		}
		codes := make([]string, 0, len(in.Modules))
		for c := range in.Modules {
			codes = append(codes, c)
		}
		sort.Strings(codes)
		for _, code := range codes {
			v := in.Modules[code]
			if v != nil && *v {
				if err := plugin.RequireInstalled(q.ctx, tx, code); err != nil {
					return err
				}
			}
			if level == "category" {
				if v != nil && *v {
					_, err = tx.Exec(q.ctx, `INSERT INTO business_category_modules (category_id, module_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, ids[code])
					changes[code] = "in list"
				} else {
					_, err = tx.Exec(q.ctx, `DELETE FROM business_category_modules WHERE category_id = $1 AND module_id = $2`, id, ids[code])
					changes[code] = "not in list"
				}
			} else if v == nil {
				_, err = tx.Exec(q.ctx, `DELETE FROM `+t.modules+` WHERE `+keyCol+` = $1 AND module_id = $2`, id, ids[code])
				changes[code] = "follows level above"
			} else {
				_, err = tx.Exec(q.ctx, `INSERT INTO `+t.modules+` (`+keyCol+`, module_id, enabled) VALUES ($1, $2, $3)
					ON CONFLICT (`+keyCol+`, module_id) DO UPDATE SET enabled = EXCLUDED.enabled`, id, ids[code], *v)
				changes[code] = map[bool]string{true: "added", false: "removed"}[*v]
			}
			if err != nil {
				return err
			}
		}
		q.audit(tx, "group.modules_saved", level, id.String(), map[string]any{"changes": changes})
		return nil
	})
	if errors.Is(err, plugin.ErrNotInstalled) {
		invalid(w, map[string]string{"modules": "That module is not installed in this project."})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// ---- Companies of the group ----

type companyTypesInput struct {
	TypeIDs []uuid.UUID `json:"typeIds"`
	Primary uuid.UUID   `json:"primaryTypeId"`
}

func (h *Handler) checkTypes(q *req, in companyTypesInput, f map[string]string) error {
	if len(in.TypeIDs) == 0 {
		f["typeIds"] = "Choose at least one type of business."
		return nil
	}
	seen := map[uuid.UUID]bool{}
	hasPrimary := false
	for _, t := range in.TypeIDs {
		if seen[t] {
			f["typeIds"] = "A type of business is listed twice."
			return nil
		}
		seen[t] = true
		ok, err := h.nodeInGroup(q, "type", t)
		if err != nil {
			return err
		}
		if !ok {
			f["typeIds"] = "Choose types of business from this group."
			return nil
		}
		hasPrimary = hasPrimary || t == in.Primary
	}
	if !hasPrimary {
		f["primaryTypeId"] = "Choose which type is the main one."
	}
	return nil
}

func writeTypes(q *req, tx pgx.Tx, company uuid.UUID, in companyTypesInput) error {
	// One edit of a company's types at a time: a second edit waits and then replaces the first
	// whole, instead of failing on the one-primary index halfway through.
	if _, err := tx.Exec(q.ctx, `SELECT 1 FROM companies WHERE id = $1 FOR UPDATE`, company); err != nil {
		return err
	}
	if _, err := tx.Exec(q.ctx, `DELETE FROM company_business_types WHERE company_id = $1 AND NOT (business_type_id = ANY($2))`, company, in.TypeIDs); err != nil {
		return err
	}
	// Clear the primary flag first, so the one-primary index never sees two.
	if _, err := tx.Exec(q.ctx, `UPDATE company_business_types SET is_primary = false WHERE company_id = $1`, company); err != nil {
		return err
	}
	for _, t := range in.TypeIDs {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, $3)
			ON CONFLICT (company_id, business_type_id) DO UPDATE SET is_primary = EXCLUDED.is_primary`, company, t, t == in.Primary); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) createCompany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		companyTypesInput
		Code            string `json:"code"`
		LegalName       string `json:"legalName"`
		ShortName       string `json:"shortName"`
		TaxID           string `json:"taxId"`
		FiscalYearStart int    `json:"fiscalYearStart"`
		// HeadOffice is optional (ORG-01): without it the company starts with no head office and no
		// location, and keeps none until an administrator explicitly makes one of its branches the
		// head office. Mapping branches to it later never makes one.
		HeadOffice *struct {
			// LocationID picks a location the group already has; otherwise a new one is made.
			LocationID *uuid.UUID `json:"locationId"`
			Code       string     `json:"code"`
			Name       string     `json:"name"`
			State      string     `json:"state"`
			City       string     `json:"city"`
		} `json:"headOffice"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	f := map[string]string{}
	// CODE-LOCK-01: exactly 4 letters or digits, checked before uppercasing; never padded,
	// cut or replaced. The head office code is checked on its own and is never filled in.
	var msg string
	if in.Code, msg = codes.Check(codes.Company, in.Code); msg != "" {
		f["code"] = msg
	}
	in.LegalName, in.ShortName = strings.TrimSpace(in.LegalName), strings.TrimSpace(in.ShortName)
	in.TaxID = strings.ToUpper(strings.TrimSpace(in.TaxID))
	ho := in.HeadOffice
	if ho != nil {
		ho.Name = strings.TrimSpace(ho.Name)
		ho.State, ho.City = strings.TrimSpace(ho.State), strings.TrimSpace(ho.City)
	}
	if httpx.CharCount(in.LegalName) < 2 || httpx.CharCount(in.LegalName) > 160 {
		f["legalName"] = "Use 2 to 160 characters."
	}
	if httpx.CharCount(in.ShortName) < 2 || httpx.CharCount(in.ShortName) > 40 {
		f["shortName"] = "Use 2 to 40 characters."
	}
	if in.TaxID != "" && !taxID.MatchString(in.TaxID) {
		f["taxId"] = "Use 5 to 20 capital letters or digits, or leave it empty."
	}
	if in.FiscalYearStart < 1 || in.FiscalYearStart > 12 {
		f["fiscalYearStart"] = "Choose a month."
	}
	if ho != nil && ho.LocationID == nil {
		if ho.Code, msg = codes.Check(codes.Branch, ho.Code); msg != "" {
			f["headOffice.code"] = msg
		}
		if httpx.CharCount(ho.Name) < 2 || httpx.CharCount(ho.Name) > 80 {
			f["headOffice.name"] = "Use 2 to 80 characters."
		}
		if httpx.CharCount(ho.State) > 120 || httpx.CharCount(ho.City) > 120 {
			f["headOffice.state"] = "Keep it under 120 characters."
		}
	}
	if err := h.checkTypes(q, in.companyTypesInput, f); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(f) > 0 {
		invalid(w, f)
		return
	}
	var taxID *string
	if in.TaxID != "" {
		taxID = &in.TaxID
	}
	id, branchID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	scope, err := h.groupCompanyIDs(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	err = db.InCompanyTx(q.ctx, h.pool, q.p.UserID, scope, nil, func(tx pgx.Tx) error {
		if err := plugin.LockRegistry(q.ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
			VALUES ($1, $2, $3, $4, $5, $6, 'INR', $7)`,
			id, q.nodes.group.ID, in.Code, in.LegalName, in.ShortName, taxID, in.FiscalYearStart); err != nil {
			return err
		}
		if err := db.SetCompanyIDs(q.ctx, tx, append(scope, id)); err != nil {
			return err
		}
		if err := writeTypes(q, tx, id, in.companyTypesInput); err != nil {
			return err
		}
		if err := plugin.HoldNewCompanyOff(q.ctx, tx, id, &q.p.UserID); err != nil {
			return err
		}
		if ho == nil {
			q.audit(tx, "group.company_created", "company", id.String(), map[string]any{"code": in.Code, "company": in.ShortName, "headOffice": "none"})
			return nil
		}
		loc := uuid.Nil
		if ho.LocationID != nil {
			var locCode string
			// A new company owns no location yet, so it may take only an unassigned one that no branch
			// uses (G7); another company's location stays that company's.
			if err := tx.QueryRow(q.ctx, `SELECT id, code FROM locations l WHERE id = $1 AND group_id = $2 AND deleted_at IS NULL
				AND retired_at IS NULL AND company_id IS NULL AND NOT EXISTS (SELECT 1 FROM branches b WHERE b.location_id = l.id)
				FOR NO KEY UPDATE`, *ho.LocationID, q.nodes.group.ID).Scan(&loc, &locCode); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return errLocation{"headOffice.locationId", "Choose an unassigned location of this group, or add a new one. Each company keeps its own location record."}
				}
				return err
			}
			// A new branch takes the location's code, so an older location whose code does not
			// meet today's rule cannot become a new branch; it is left for the owner to review.
			if !codes.Conforms(codes.Branch, locCode) {
				return errLocation{"headOffice.locationId", legacyLocationMsg}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE locations SET company_id = $2 WHERE id = $1`, loc, id); err != nil {
				return err
			}
		} else {
			if taken, err := codeTaken(q.ctx, tx, q.nodes.group.ID, id, ho.Code, uuid.Nil); err != nil {
				return err
			} else if taken {
				return errLocation{"headOffice.code", codes.MsgDuplicate}
			}
			loc = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(q.ctx, `INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, $4, $5, $6)`,
				loc, q.nodes.group.ID, id, ho.Code, ho.Name, address{City: ho.City, State: ho.State}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO branches (id, company_id, location_id, code, name, kind, address)
			SELECT $1, $2, l.id, l.code, l.name, 'head_office', l.address FROM locations l WHERE l.id = $3`,
			branchID, id, loc); err != nil {
			return err
		}
		q.audit(tx, "group.company_created", "company", id.String(), map[string]any{"code": in.Code, "company": in.ShortName, "headOffice": "chosen"})
		var b branchRef
		if err := tx.QueryRow(q.ctx, `SELECT id, code, name FROM branches WHERE id = $1`, branchID).Scan(&b.ID, &b.Code, &b.Name); err != nil {
			return err
		}
		q.auditHead(tx, id, b, map[string]any{"company": in.ShortName, "previousKind": nil, "newKind": headOffice,
			"how": "chosen when the company was added", "previousHeadOffice": nil, "newHeadOffice": b})
		return nil
	})
	var le errLocation
	if errors.As(err, &le) {
		invalid(w, map[string]string{le.field: le.msg})
		return
	}
	if f, msg := primaryProblem(err); f != "" {
		invalid(w, map[string]string{f: msg})
		return
	}
	// A duplicate is shown at the field whose code it is: the company's own, or the head office's
	// (its location or branch). Nothing is written either way.
	if isUnique(err) {
		field := "code"
		if t := uniqueTable(err); t == "locations" || t == "branches" {
			field = "headOffice.code"
		}
		invalid(w, map[string]string{field: codes.MsgDuplicate})
		return
	}
	if p := codeProblem(err); p != "" {
		invalid(w, map[string]string{"code": codes.MsgFour})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) companyInGroup(w http.ResponseWriter, r *http.Request, q *req) (uuid.UUID, string, bool) {
	id, ok := urlID(w, r, "targetID")
	if !ok {
		return uuid.Nil, "", false
	}
	var name string
	err := h.pool.QueryRow(q.ctx, `SELECT short_name FROM companies WHERE id = $1 AND group_id = $2`, id, q.nodes.group.ID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return uuid.Nil, "", false
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return uuid.Nil, "", false
	}
	return id, name, true
}

func (h *Handler) saveCompanyTypes(w http.ResponseWriter, r *http.Request) {
	var in companyTypesInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	id, name, ok := h.companyInGroup(w, r, q)
	if !ok {
		return
	}
	f := map[string]string{}
	if err := h.checkTypes(q, in, f); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(f) > 0 {
		invalid(w, f)
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := plugin.LockRegistry(q.ctx, tx); err != nil {
			return err
		}
		if err := writeTypes(q, tx, id, in); err != nil {
			return err
		}
		q.audit(tx, "group.company_types_saved", "company", id.String(), map[string]any{"company": name, "types": len(in.TypeIDs)})
		return nil
	})
	if f, msg := primaryProblem(err); f != "" {
		invalid(w, map[string]string{f: msg})
		return
	}
	if msg := typeInUseProblem(err); msg != "" {
		invalid(w, map[string]string{"typeIds": msg})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// setCompanyStatus closes or reopens a company. A closed company keeps its records but drops
// out of the company switcher. The company being worked in cannot be closed from inside it.
func (h *Handler) setCompanyStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	id, name, ok := h.companyInGroup(w, r, q)
	if !ok {
		return
	}
	if in.Status != "active" && in.Status != "inactive" {
		invalid(w, map[string]string{"status": "Choose active or inactive."})
		return
	}
	if id == q.company && in.Status == "inactive" {
		invalid(w, map[string]string{"status": "Switch to another company before closing this one."})
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `UPDATE companies SET status = $2 WHERE id = $1`, id, in.Status); err != nil {
			return err
		}
		q.audit(tx, "group.company_status", "company", id.String(), map[string]any{"company": name, "status": in.Status})
		return nil
	})
	if f, _ := primaryProblem(err); f != "" {
		invalid(w, map[string]string{"status": "This company has no valid main type of business. Save its types of business first."})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// ---- Locations of any company of the group ----

// forCompany loads the request for a group administrator and points it at the company in the URL,
// so the branch handlers work on that company and record their changes against it.
func (h *Handler) forCompany(w http.ResponseWriter, r *http.Request, act authz.Action) (*req, bool) {
	q, ok := h.groupLoad(w, r, act)
	if !ok {
		return nil, false
	}
	id, _, ok := h.companyInGroup(w, r, q)
	if !ok {
		return nil, false
	}
	t := *q
	t.company = id
	return &t, true
}

func (h *Handler) groupBranches(w http.ResponseWriter, r *http.Request) {
	q, ok := h.forCompany(w, r, authz.View)
	if !ok {
		return
	}
	can := q.actor.can(q.nodes.group, "admin.company", authz.Edit)
	h.writeBranches(w, r, q, can, can)
}

func (h *Handler) groupAddBranch(w http.ResponseWriter, r *http.Request) {
	if q, ok := h.forCompany(w, r, authz.Edit); ok {
		h.addBranch(w, r, q)
	}
}

func (h *Handler) groupEditBranch(w http.ResponseWriter, r *http.Request) {
	if q, ok := h.forCompany(w, r, authz.Edit); ok {
		h.editBranch(w, r, q)
	}
}
