package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"spjerp/internal/modguard"
	"spjerp/internal/plugin"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/db"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// ---- Branches and locations ----

type address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postalCode"`
}

type branchRow struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Address  address   `json:"address"`
	GSTIN    string    `json:"gstin"`
	IsActive bool      `json:"isActive"`
	Users    int       `json:"users"` // people with a grant limited to this branch
	// SharedWith names the other companies of the group that work at the same location.
	SharedWith []string `json:"sharedWith"`
	// Types are the company's types of business run at this branch.
	Types []branchType `json:"types"`
	// EDocumentNote warns, read-only, when the branch's numbers cannot be reported to the GST
	// portal because its code starts with 0 (DUET-FIX 13). Empty otherwise.
	EDocumentNote string `json:"eDocumentNote,omitempty"`
	// BillingEnabled is Branch All Billing (DUET-FIX 14).
	BillingEnabled bool `json:"billingEnabled"`
	// AllowNegativeStock is the branch's Allow Negative Stock switch (Duet D2.4), off by default.
	AllowNegativeStock bool `json:"allowNegativeStock"`
}

type branchType struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

var (
	branchKinds = map[string]bool{"head_office": true, "branch": true, "plant": true, "warehouse": true, "store": true, "office": true}
)

func (h *Handler) listBranches(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	h.writeBranches(w, r, q, q.scope.Perms.Can("admin.branch", authz.Create), q.scope.Perms.Can("admin.branch", authz.Edit))
}

// writeBranches lists the locations of q.company. The group setup calls it for any company of the group.
func (h *Handler) writeBranches(w http.ResponseWriter, r *http.Request, q *req, canCreate, canEdit bool) {
	rows, err := h.pool.Query(q.ctx, `
		SELECT b.id, b.code, b.name, b.kind, COALESCE(b.address, '{}'), COALESCE(b.gstin, ''), b.is_active, b.billing_enabled, b.allow_negative_stock,
		       (SELECT count(DISTINCT ra.user_id) FROM role_assignments ra WHERE ra.branch_id = b.id),
		       COALESCE((SELECT array_agg(c.short_name ORDER BY c.short_name) FROM branches o JOIN companies c ON c.id = o.company_id
		                  WHERE o.location_id = b.location_id AND o.company_id <> b.company_id AND o.is_active), '{}'),
		       COALESCE((SELECT jsonb_agg(jsonb_build_object('id', t.id, 'name', t.name) ORDER BY t.name)
		                   FROM branch_business_types bt JOIN business_types t ON t.id = bt.business_type_id
		                  WHERE bt.branch_id = b.id), '[]')
		  FROM branches b WHERE b.company_id = $1
		 ORDER BY b.is_active DESC, (b.kind = 'head_office') DESC, b.name`, q.company)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (branchRow, error) {
		var b branchRow
		var addr, types []byte
		if err := row.Scan(&b.ID, &b.Code, &b.Name, &b.Kind, &addr, &b.GSTIN, &b.IsActive, &b.BillingEnabled, &b.AllowNegativeStock, &b.Users, &b.SharedWith, &types); err != nil {
			return b, err
		}
		b.EDocumentNote = codes.EDocumentNote(b.Code)
		_ = json.Unmarshal(addr, &b.Address)
		_ = json.Unmarshal(types, &b.Types)
		return b, nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	trows, err := h.pool.Query(q.ctx, `
		SELECT t.id, t.name FROM company_business_types ct JOIN business_types t ON t.id = ct.business_type_id
		 WHERE ct.company_id = $1 ORDER BY ct.is_primary DESC, t.name`, q.company)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	types, err := pgx.CollectRows(trows, pgx.RowToStructByPos[branchType])
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"branches":     list,
		"companyTypes": types,
		"canCreate":    canCreate,
		"canEdit":      canEdit,
		// canDesignate: whether the caller may give or take away the head office designation.
		"canDesignate": canEdit && q.canDesignate(),
		// businessRuleEnforced: whether entries at a branch need a mapped business (OPERATIONAL_SCOPE=enforce).
		"businessRuleEnforced": opscope.Enforced(),
	})
}

type branchInput struct {
	// Code is given when adding. On an edit it may be left out or sent unchanged; a different
	// code is refused, because a code is locked once it is created (CODE-LOCK-01).
	Code     codes.Sent `json:"code"`
	code     string     // the checked code of a new branch
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Address  address    `json:"address"`
	GSTIN    string     `json:"gstin"`
	IsActive *bool      `json:"isActive"`
	// TypeIDs are the company's types of business run at the branch; left out, they stay as they are.
	TypeIDs *[]uuid.UUID `json:"typeIds"`
	// AllTypes, when true, maps every type the company has at this moment. Only a company or
	// group administrator may choose it. A type added later is not included.
	AllTypes bool `json:"allTypes"`
	// ConfirmHeadOfficeRemoval confirms closing the head office, which removes its designation. It
	// names the company, the branch and the change exactly as the last refusal did.
	ConfirmHeadOfficeRemoval []headRemoval `json:"confirmHeadOfficeRemoval"`
}

func (in *branchInput) check(creating bool) map[string]string {
	in.Name = strings.TrimSpace(in.Name)
	f := map[string]string{}
	// A new branch needs a code meeting the rule; an edit compares the code with the stored one.
	if creating {
		raw := in.Code.Value
		var msg string
		if in.code, msg = codes.Check(codes.Branch, raw); msg != "" {
			f["code"] = msg
		}
	}
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 80 {
		f["name"] = "Use 2 to 80 characters."
	}
	if !branchKinds[in.Kind] {
		f["kind"] = "Choose a kind of location."
	}
	checkAddress(&in.Address, f)
	a := &in.Address
	in.GSTIN = strings.ToUpper(strings.TrimSpace(in.GSTIN))
	if in.GSTIN != "" {
		if p := tax.GSTINProblem(in.GSTIN); p != "" {
			f["gstin"] = p
		} else if st := tax.StateCodeOf(a.State); st != "" && st != in.GSTIN[:2] {
			f["gstin"] = "This GSTIN is for " + tax.StateName(in.GSTIN[:2]) + ", but the location is in " + a.State + "."
		}
	}
	return f
}

// resolveBranchTypes turns an explicit All into the company's current types. All is stored as
// that list, so a type added later is not included. Only a company or group administrator may
// choose All.
func (h *Handler) resolveBranchTypes(q *req, in *branchInput) (map[string]string, error) {
	if !in.AllTypes {
		return nil, nil
	}
	if !q.canDesignate() {
		return map[string]string{"allTypes": "Only a company or group administrator can map every type of business."}, nil
	}
	if in.TypeIDs != nil && len(*in.TypeIDs) > 0 {
		return map[string]string{"typeIds": "Choose All types, or tick the types, not both."}, nil
	}
	rows, err := h.pool.Query(q.ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1`, q.company)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	in.TypeIDs = &ids
	return nil, nil
}

// checkBranchTypes reports types of business the company does not have.
func (h *Handler) checkBranchTypes(q *req, ids *[]uuid.UUID) (bool, error) {
	if ids == nil || len(*ids) == 0 {
		return true, nil
	}
	var n int
	err := h.pool.QueryRow(q.ctx, `SELECT count(*) FROM company_business_types WHERE company_id = $1 AND business_type_id = ANY($2)`,
		q.company, *ids).Scan(&n)
	seen := map[uuid.UUID]bool{}
	for _, id := range *ids {
		seen[id] = true
	}
	return n == len(seen), err
}

// writeBranchTypes sets the types of business run at a branch.
func writeBranchTypes(q *req, tx pgx.Tx, branch uuid.UUID, ids *[]uuid.UUID) error {
	if ids == nil {
		return nil
	}
	if _, err := tx.Exec(q.ctx, `DELETE FROM branch_business_types WHERE branch_id = $1 AND NOT (business_type_id = ANY($2))`, branch, *ids); err != nil {
		return err
	}
	_, err := tx.Exec(q.ctx, `
		INSERT INTO branch_business_types (branch_id, company_id, business_type_id)
		SELECT $1, $2, t FROM unnest($3::uuid[]) t ON CONFLICT DO NOTHING`, branch, q.company, *ids)
	return err
}

// checkAddress trims an address and notes any part that is too long.
func checkAddress(a *address, f map[string]string) {
	a.Line1, a.Line2, a.City = strings.TrimSpace(a.Line1), strings.TrimSpace(a.Line2), strings.TrimSpace(a.City)
	a.State, a.PostalCode = strings.TrimSpace(a.State), strings.TrimSpace(a.PostalCode)
	for k, v := range map[string]string{"address.line1": a.Line1, "address.line2": a.Line2, "address.city": a.City, "address.state": a.State} {
		if httpx.CharCount(v) > 120 {
			f[k] = "Keep it under 120 characters."
		}
	}
	if len(a.PostalCode) > 12 {
		f["address.postalCode"] = "Keep it under 12 characters."
	}
}

func (h *Handler) createBranch(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	h.addBranch(w, r, q)
}

// addBranch adds a location to q.company.
func (h *Handler) addBranch(w http.ResponseWriter, r *http.Request, q *req) {
	var in branchInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.check(true); len(f) > 0 {
		invalid(w, f)
		return
	}
	if f, err := h.resolveBranchTypes(q, &in); err != nil {
		httpx.Internal(w, r, err)
		return
	} else if len(f) > 0 {
		invalid(w, f)
		return
	}
	if ok, err := h.checkBranchTypes(q, in.TypeIDs); err != nil || !ok {
		if err != nil {
			httpx.Internal(w, r, err)
		} else {
			invalid(w, map[string]string{"typeIds": "Choose types of business this company has."})
		}
		return
	}
	// A new location is an ordinary branch unless the person chose head office, which only a
	// company or group administrator may do (ORG-01).
	if in.Kind == headOffice && !q.canDesignate() {
		invalid(w, map[string]string{"kind": "Only a company or group administrator can add a head office. Add it as a branch."})
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	addr, _ := json.Marshal(in.Address)
	err = h.inCompany(q, func(tx pgx.Tx) error {
		if err := lockCompany(q.ctx, tx, q.company); err != nil {
			return err
		}
		if in.Kind == headOffice {
			if cur, err := currentHead(q.ctx, tx, q.company); err != nil {
				return err
			} else if cur != nil {
				return errLocation{"kind", fmt.Sprintf("%s (%s) is already the head office. Add this location as a branch; to move the head office, use Make head office on it afterwards.", cur.Name, cur.Code)}
			}
		}
		// A new location is the company's own (G7): its code is unique in the company, and another
		// company at the same address keeps its own, independent location.
		var group uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT group_id FROM companies WHERE id = $1`, q.company).Scan(&group); err != nil {
			return err
		}
		if taken, err := codeTaken(q.ctx, tx, group, q.company, in.code, uuid.Nil); err != nil {
			return err
		} else if taken {
			return errLocation{"code", codes.MsgDuplicate}
		}
		loc := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(q.ctx, `INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, $4, $5, $6)`,
			loc, group, q.company, in.code, in.Name, addr); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx,
			`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''))`,
			id, q.company, loc, in.code, in.Name, in.Kind, addr, in.GSTIN); err != nil {
			return err
		}
		if err := writeBranchTypes(q, tx, id, in.TypeIDs); err != nil {
			return err
		}
		created := map[string]any{"branch": in.Name, "code": in.code, "kind": in.Kind}
		if in.AllTypes {
			created["allTypes"] = true
			if in.TypeIDs != nil {
				created["types"] = len(*in.TypeIDs)
			}
		}
		q.audit(tx, "settings.branch_created", "branch", id.String(), created)
		if in.Kind == headOffice {
			var short string
			if err := tx.QueryRow(q.ctx, `SELECT short_name FROM companies WHERE id = $1`, q.company).Scan(&short); err != nil {
				return err
			}
			b := branchRef{ID: id, Code: in.code, Name: in.Name}
			q.auditHead(tx, q.company, b, map[string]any{"company": short, "previousKind": nil, "newKind": headOffice,
				"how": "added as head office", "previousHeadOffice": nil, "newHeadOffice": b})
		}
		return nil
	})
	if err != nil {
		writeLocationErr(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) updateBranch(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	h.editBranch(w, r, q)
}

// editBranch changes a location of q.company. Inside one transaction it first locks the
// companies at the location in id order, then the branch row, and only then reads the branch,
// so every rule below is checked against the stored state of that moment and an edit racing
// with Make head office, Convert to branch, closing or mapping can neither restore nor remove a
// head office. The kind is written only as the stored kind or an allowed ordinary kind, with a
// conditional update as a second check.
func (h *Handler) editBranch(w http.ResponseWriter, r *http.Request, q *req) {
	bid, ok := urlID(w, r, "branchID")
	if !ok {
		return
	}
	var in branchInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.check(false); len(f) > 0 {
		invalid(w, f)
		return
	}
	if f, err := h.resolveBranchTypes(q, &in); err != nil {
		httpx.Internal(w, r, err)
		return
	} else if len(f) > 0 {
		invalid(w, f)
		return
	}
	if ok, err := h.checkBranchTypes(q, in.TypeIDs); err != nil || !ok {
		if err != nil {
			httpx.Internal(w, r, err)
		} else {
			invalid(w, map[string]string{"typeIds": "Choose types of business this company has."})
		}
		return
	}
	err := h.inCompany(q, func(tx pgx.Tx) error {
		var loc uuid.UUID
		err := tx.QueryRow(q.ctx, `SELECT location_id FROM branches WHERE id = $1 AND company_id = $2`, bid, q.company).Scan(&loc)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		// The location's code, name and address are copied to its branches. Since G7 they are this
		// company's only; a location 00071 left for review may still have others, so every company
		// there is locked, in id order, with this one.
		rows, err := tx.Query(q.ctx, `SELECT DISTINCT company_id FROM branches WHERE location_id = $1`, loc)
		if err != nil {
			return err
		}
		companies, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if !slices.Contains(companies, q.company) {
			companies = append(companies, q.company)
		}
		if err := lockCompanies(q.ctx, tx, companies); err != nil {
			return err
		}
		var oldName, oldKind, oldCode, short string
		var oldActive bool
		var locAddr []byte
		var shared []string
		err = tx.QueryRow(q.ctx, `
			SELECT b.name, b.kind, b.is_active, b.code, l.address, c.short_name,
			       COALESCE((SELECT array_agg(oc.short_name ORDER BY oc.short_name) FROM branches o JOIN companies oc ON oc.id = o.company_id
			                  WHERE o.location_id = b.location_id AND o.id <> b.id), '{}')
			  FROM branches b JOIN locations l ON l.id = b.location_id JOIN companies c ON c.id = b.company_id
			 WHERE b.id = $1 AND b.company_id = $2
			   FOR UPDATE OF b`,
			bid, q.company).Scan(&oldName, &oldKind, &oldActive, &oldCode, &locAddr, &short, &shared)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		// The code is locked once created (CODE-LOCK-01): left out or unchanged is fine, anything
		// else is refused before any write, compared with the stored code read under the lock.
		if !in.Code.Keeps(oldCode) {
			return errLocation{"code", codes.MsgLocked}
		}
		var oldAddr address
		_ = json.Unmarshal(locAddr, &oldAddr)
		// The name and address belong to the location, which other companies may also use.
		locChanged := in.Name != oldName || in.Address != oldAddr
		if locChanged && len(shared) > 0 && !q.actor.can(q.nodes.group, "admin.company", authz.Edit) {
			return errLocation{"name", "This location is also used by " + strings.Join(shared, ", ") +
				". Only a group administrator can change its name or address."}
		}
		active := oldActive
		if in.IsActive != nil {
			active = *in.IsActive
		}
		// The head office designation is given or taken away only by the explicit head office
		// action (ORG-01), so the general edit can neither make a head office nor turn one into
		// another kind. The stored kind decides; if it changed after the form was opened, the
		// edit is refused rather than undoing that change.
		if (oldKind == headOffice) != (in.Kind == headOffice) {
			if oldKind == headOffice {
				return errLocation{"kind", "This location is the head office now. Use Convert to branch to remove the head office designation. " +
					"If you did not expect this, it may have changed after you opened the form: reopen it to see the current details."}
			}
			return errLocation{"kind", "This location is not the head office now. Use Make head office to give it the head office designation. " +
				"If you did not expect this, it may have changed after you opened the form: reopen it to see the current details."}
		}
		// Closing the head office is allowed after a confirmation that names this branch and the
		// change, and removes the designation; reopening a closed former head office makes it an
		// ordinary branch.
		kind, taken := in.Kind, ""
		var found []headRemovalInfo
		if oldKind == headOffice && oldActive != active {
			if !q.canDesignate() {
				return errLocation{"isActive", "Only a company or group administrator can close or reopen a head office."}
			}
			kind = "branch"
			taken = map[bool]string{false: "closed", true: "reopened as a branch"}[active]
			if !active {
				found = []headRemovalInfo{{headRemoval{q.company, bid, removeByClose}, short, oldCode, oldName}}
			}
		}
		if err := confirmRemovals(found, in.ConfirmHeadOfficeRemoval); err != nil {
			return err
		}
		if locChanged {
			if err := changeLocation(q, tx, loc, codes.Sent{}, oldName, in.Name, in.Address); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(q.ctx,
			`UPDATE branches SET kind = $2, is_active = $3, gstin = NULLIF($4, '') WHERE id = $1 AND kind = $5 AND is_active = $6`,
			bid, kind, active, in.GSTIN, oldKind, oldActive)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errStale
		}
		if taken != "" {
			q.auditTaken(tx, []headChange{{Company: q.company, Short: short, Branch: branchRef{ID: bid, Code: oldCode, Name: in.Name}, How: taken}})
		}
		if err := writeBranchTypes(q, tx, bid, in.TypeIDs); err != nil {
			return err
		}
		details := map[string]any{"branch": in.Name}
		if oldName != in.Name {
			details["previousName"] = oldName
		}
		if oldActive != active {
			details["active"] = active
		}
		if oldKind != kind {
			details["kind"], details["previousKind"] = kind, oldKind
		}
		if in.TypeIDs != nil {
			details["types"] = len(*in.TypeIDs)
		}
		q.audit(tx, "settings.branch_updated", "branch", bid.String(), details)
		return nil
	})
	switch {
	case errors.Is(err, errNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found", "Branch not found.")
	case errors.Is(err, errStale):
		httpx.Fail(w, http.StatusConflict, "conflict", "This location changed while you were saving. Nothing was changed. Reopen it to see the current details.")
	case err != nil:
		writeLocationErr(w, r, err)
	default:
		h.engine.BumpEpoch()
		w.WriteHeader(http.StatusNoContent)
	}
}

// errStale is a conditional write that found the row changed; with the locks above it should
// never happen, and if it does nothing is written.
var errStale = errors.New("stale")

// ---- Company details and modules ----

type moduleRow struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Enabled   bool     `json:"enabled"`
	Inherited bool     `json:"inherited"` // on because one of the company's types turns it on
	Override  *bool    `json:"override"`  // the company's own switch, when set
	Sources   []string `json:"sources"`   // types that turn it on
}

func (h *Handler) getCompany(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	var c struct {
		ID              uuid.UUID `json:"id"`
		Code            string    `json:"code"`
		LegalName       string    `json:"legalName"`
		ShortName       string    `json:"shortName"`
		TaxID           *string   `json:"taxId"`
		Currency        string    `json:"currency"`
		FiscalYearStart int       `json:"fiscalYearStart"`
		Status          string    `json:"status"`
		Group           string    `json:"group"`
		CreatedAt       time.Time `json:"createdAt"`
		CostingMethod   string    `json:"costingMethod"`
		BillingEnabled  bool      `json:"billingEnabled"`     // DUET-FIX 14: Company All Billing
		AllowNegative   bool      `json:"allowNegativeStock"` // Duet D2.4, off by default
	}
	err := h.pool.QueryRow(q.ctx, `
		SELECT c.id, c.code, c.legal_name, c.short_name, c.tax_id, c.base_currency, c.fiscal_year_start, c.status, g.name, c.created_at,
		       c.costing_method, c.billing_enabled, c.allow_negative_stock
		  FROM companies c JOIN company_groups g ON g.id = c.group_id WHERE c.id = $1`, q.company).
		Scan(&c.ID, &c.Code, &c.LegalName, &c.ShortName, &c.TaxID, &c.Currency, &c.FiscalYearStart, &c.Status, &c.Group, &c.CreatedAt,
			&c.CostingMethod, &c.BillingEnabled, &c.AllowNegative)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	rows, err := h.pool.Query(q.ctx, `
		SELECT m.code, m.name, cm.enabled,
		       ARRAY(SELECT t.name
		               FROM company_business_types cbt
		               JOIN business_type_enabled_modules tem ON tem.business_type_id = cbt.business_type_id
		               JOIN business_types t ON t.id = cbt.business_type_id
		              WHERE cbt.company_id = $1 AND tem.module_id = m.id
		              ORDER BY cbt.is_primary DESC, t.name)
		  FROM modules m
		  JOIN plugin_installs pi ON pi.code = m.code AND pi.status = 'installed'
		  LEFT JOIN company_modules cm ON cm.company_id = $1 AND cm.module_id = m.id
		 ORDER BY m.sort_order`, q.company)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	modules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (moduleRow, error) {
		var m moduleRow
		err := row.Scan(&m.Code, &m.Name, &m.Override, &m.Sources)
		m.Inherited = len(m.Sources) > 0
		m.Enabled = m.Inherited
		if m.Override != nil {
			m.Enabled = *m.Override
		}
		return m, err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	var einv einvoice.Settings
	var ewb einvoice.EWBSettings
	if err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) (err error) {
		if einv, err = einvoice.LoadSettings(q.ctx, tx, q.company); err != nil {
			return err
		}
		ewb, err = einvoice.LoadEWBSettings(q.ctx, tx, q.company)
		return err
	}); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	secretName, passwordName := einvoice.SecretNames(c.Code)
	hasSecret, hasPassword := einvoice.SecretsSet(c.Code)
	ewbSecretName, ewbPasswordName := einvoice.EWBSecretNames(c.Code)
	ewbHasSecret, ewbHasPassword := einvoice.EWBSecretsSet(c.Code)

	neg, err := h.loadNegativeStock(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"einvoice": map[string]any{
			"settings": einv,
			"secrets": map[string]any{
				"clientSecret": map[string]any{"name": secretName, "set": hasSecret},
				"password":     map[string]any{"name": passwordName, "set": hasPassword},
			},
		},
		"ewaybill": map[string]any{
			"settings": ewb,
			"secrets": map[string]any{
				"clientSecret": map[string]any{"name": ewbSecretName, "set": ewbHasSecret},
				"password":     map[string]any{"name": ewbPasswordName, "set": ewbHasPassword},
			},
		},
		"company":          c,
		"types":            q.scope.Perms.Company.Types,
		"modules":          modules,
		"canEdit":          q.scope.Perms.Can("admin.company", authz.Edit),
		"canManageModules": q.actor.can(q.nodes.group, "admin.company", authz.Edit),
		"negativeStock":    neg,
	})
}

type negativeStockView struct {
	Branches   []negativeStockBranch `json:"branches"`
	Exemptions []negativeStockPair   `json:"exemptions"`
}

type negativeStockBranch struct {
	ID    uuid.UUID           `json:"id"`
	Code  string              `json:"code"`
	Name  string              `json:"name"`
	Types []negativeStockType `json:"types"`
}

type negativeStockType struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type negativeStockPair struct {
	BranchID uuid.UUID `json:"branchId"`
	TypeID   uuid.UUID `json:"typeId"`
}

func (h *Handler) loadNegativeStock(q *req) (negativeStockView, error) {
	var out negativeStockView
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT b.id, b.code, b.name, t.id, t.name
			  FROM branches b
			  JOIN branch_business_types m ON m.branch_id = b.id
			  JOIN business_types t ON t.id = m.business_type_id
			 WHERE b.company_id = $1 AND b.is_active
			 ORDER BY b.name, t.name`, q.company)
		if err != nil {
			return err
		}
		defer rows.Close()
		byID := map[uuid.UUID]int{}
		for rows.Next() {
			var b negativeStockBranch
			var typ negativeStockType
			if err := rows.Scan(&b.ID, &b.Code, &b.Name, &typ.ID, &typ.Name); err != nil {
				return err
			}
			i, ok := byID[b.ID]
			if !ok {
				b.Types = []negativeStockType{typ}
				out.Branches = append(out.Branches, b)
				byID[b.ID] = len(out.Branches) - 1
				continue
			}
			out.Branches[i].Types = append(out.Branches[i].Types, typ)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		ex, err := tx.Query(q.ctx, `SELECT branch_id, business_type_id FROM negative_stock_exemptions WHERE company_id = $1`, q.company)
		if err != nil {
			return err
		}
		defer ex.Close()
		for ex.Next() {
			var p negativeStockPair
			if err := ex.Scan(&p.BranchID, &p.TypeID); err != nil {
				return err
			}
			out.Exemptions = append(out.Exemptions, p)
		}
		if out.Branches == nil {
			out.Branches = []negativeStockBranch{}
		}
		if out.Exemptions == nil {
			out.Exemptions = []negativeStockPair{}
		}
		return ex.Err()
	})
	return out, err
}

// saveNegativeStock replaces the branch and Type of Business pairs that may go below zero.
func (h *Handler) saveNegativeStock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Exemptions []negativeStockPair `json:"exemptions"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	seen := map[string]bool{}
	for _, p := range in.Exemptions {
		if p.BranchID == uuid.Nil || p.TypeID == uuid.Nil {
			invalid(w, map[string]string{"exemptions": "Choose a branch and a Type of Business for each exemption."})
			return
		}
		key := p.BranchID.String() + ":" + p.TypeID.String()
		if seen[key] {
			invalid(w, map[string]string{"exemptions": "Each branch and Type of Business pair can be listed once."})
			return
		}
		seen[key] = true
	}
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		for _, p := range in.Exemptions {
			var ok bool
			if err := tx.QueryRow(q.ctx, `
				SELECT EXISTS (
					SELECT 1 FROM branches b
					  JOIN branch_business_types m ON m.branch_id = b.id AND m.business_type_id = $3
					 WHERE b.id = $2 AND b.company_id = $1)`, q.company, p.BranchID, p.TypeID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return &httpx.Problem{Status: http.StatusUnprocessableEntity, Code: "validation",
					Message: "Each exemption must be a Type of Business mapped at that branch."}
			}
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM negative_stock_exemptions WHERE company_id = $1`, q.company); err != nil {
			return err
		}
		for _, p := range in.Exemptions {
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO negative_stock_exemptions (company_id, branch_id, business_type_id, created_by)
				VALUES ($1, $2, $3, $4)`, q.company, p.BranchID, p.TypeID, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "settings.negative_stock_saved", "company", q.company.String(), map[string]any{"exemptions": len(in.Exemptions)})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var taxID = regexp.MustCompile(`^[0-9A-Z]{5,20}$`)

func (h *Handler) updateCompany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LegalName       string `json:"legalName"`
		ShortName       string `json:"shortName"`
		TaxID           string `json:"taxId"`
		FiscalYearStart int    `json:"fiscalYearStart"`
		// Code may be sent back unchanged or left out; any other value is refused (CODE-LOCK-01).
		Code codes.Sent `json:"code"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.LegalName, in.ShortName = strings.TrimSpace(in.LegalName), strings.TrimSpace(in.ShortName)
	in.TaxID = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.TaxID), " ", ""))
	f := map[string]string{}
	if httpx.CharCount(in.LegalName) < 3 || httpx.CharCount(in.LegalName) > 160 {
		f["legalName"] = "Use 3 to 160 characters."
	}
	if httpx.CharCount(in.ShortName) < 2 || httpx.CharCount(in.ShortName) > 40 {
		f["shortName"] = "Use 2 to 40 characters."
	}
	if in.TaxID != "" && !taxID.MatchString(in.TaxID) {
		f["taxId"] = "Use 5 to 20 letters or digits, such as a GSTIN."
	}
	if in.FiscalYearStart < 1 || in.FiscalYearStart > 12 {
		f["fiscalYearStart"] = "Choose a month."
	}
	if len(f) > 0 {
		invalid(w, f)
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		var stored string
		if err := tx.QueryRow(q.ctx, `SELECT code FROM companies WHERE id = $1 FOR NO KEY UPDATE`, q.company).Scan(&stored); err != nil {
			return err
		}
		if !in.Code.Keeps(stored) {
			return errCodeLocked
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE companies SET legal_name = $2, short_name = $3, tax_id = NULLIF($4, ''), fiscal_year_start = $5
			 WHERE id = $1`, q.company, in.LegalName, in.ShortName, in.TaxID, in.FiscalYearStart); err != nil {
			return err
		}
		q.audit(tx, "settings.company_updated", "company", q.company.String(), map[string]any{"company": in.ShortName})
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
	h.engine.BumpEpoch() // names are part of every cached company view
	w.WriteHeader(http.StatusNoContent)
}

// saveCosting changes how the company values stock leaving it, from now on: weighted average or
// FIFO. Moves already written keep their values, so the accounts do not change.
func (h *Handler) saveCosting(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Method string `json:"method"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Method != stock.MethodAverage && in.Method != stock.MethodFIFO {
		invalid(w, map[string]string{"method": "Choose weighted average or FIFO."})
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	var from string
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		var err error
		if from, err = stock.CostingMethod(q.ctx, tx, q.company); err != nil || from == in.Method {
			return err
		}
		if err := stock.SetCostingMethod(q.ctx, tx, q.company, in.Method); err != nil {
			return err
		}
		q.audit(tx, "settings.costing_method_changed", "company", q.company.String(), map[string]any{"from": from, "to": in.Method})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveEInvoice stores the company's e-invoicing settings. Secrets are never taken here: the server
// reads them from its environment.
func (h *Handler) saveEInvoice(w http.ResponseWriter, r *http.Request) {
	var in einvoice.Settings
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.Check(); len(f) > 0 {
		invalid(w, f)
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		before, err := einvoice.LoadSettings(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		if err := einvoice.SaveSettings(q.ctx, tx, q.company, q.p.UserID, in); err != nil {
			return err
		}
		q.audit(tx, "settings.einvoice_saved", "company", q.company.String(), map[string]any{
			"enabled": in.Enabled, "mode": in.Mode, "appliesFrom": in.AppliesFrom, "provider": in.Provider,
			"wasEnabled": before.Enabled, "wasMode": before.Mode})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveEWayBill stores the company's e-way bill settings. As with e-invoicing, secrets stay in the
// server's environment.
func (h *Handler) saveEWayBill(w http.ResponseWriter, r *http.Request) {
	var in einvoice.EWBSettings
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.Check(); len(f) > 0 {
		invalid(w, f)
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		before, err := einvoice.LoadEWBSettings(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		if err := einvoice.SaveEWBSettings(q.ctx, tx, q.company, q.p.UserID, in); err != nil {
			return err
		}
		q.audit(tx, "settings.ewaybill_saved", "company", q.company.String(), map[string]any{
			"enabled": in.Enabled, "mode": in.Mode, "threshold": in.Threshold, "provider": in.Provider,
			"wasEnabled": before.Enabled, "wasMode": before.Mode, "wasThreshold": before.Threshold})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveModules sets the company's own module switches. null clears a switch, so the module
// follows the company's types again. Only group administrators may do this.
func (h *Handler) saveModules(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Modules map[string]*bool `json:"modules"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	if !q.actor.can(q.nodes.group, "admin.company", authz.Edit) {
		forbidden(w, "Only group administrators can switch modules on or off.")
		return
	}
	if v, ok := in.Modules["admin"]; ok && v != nil && !*v {
		invalid(w, map[string]string{"modules": "Administration cannot be switched off."})
		return
	}
	ids := map[string]int16{}
	rows, err := h.pool.Query(q.ctx, `SELECT code, id FROM modules`)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	for rows.Next() {
		var c string
		var id int16
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			httpx.Internal(w, r, err)
			return
		}
		ids[c] = id
	}
	rows.Close()
	for code := range in.Modules {
		if _, ok := ids[code]; !ok {
			invalid(w, map[string]string{"modules": fmt.Sprintf("Unknown module %q.", code)})
			return
		}
	}
	// Duet D3 (demo): a plug-in business module is switched on only once it is installed in this
	// deployment (a module with its own schema, once the release step has applied it).
	for code, v := range in.Modules {
		if v == nil || !*v {
			continue
		}
		var status string
		err := h.pool.QueryRow(q.ctx, `SELECT status FROM plugin_installs WHERE code = $1`, code).Scan(&status)
		_, compiled := plugin.Get(code)
		switch {
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			httpx.Internal(w, r, err)
			return
		case err == nil && status != "installed", errors.Is(err, pgx.ErrNoRows) && compiled:
			invalid(w, map[string]string{"modules": fmt.Sprintf("Install the %q module before switching it on.", code)})
			return
		}
	}
	changes := map[string]any{}
	var refused string
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		// Common's module lock first, then each switched module must be installed (Common #131).
		if err := plugin.LockRegistry(q.ctx, tx); err != nil {
			return err
		}
		for code := range in.Modules {
			if err := plugin.RequireInstalled(q.ctx, tx, code); err != nil {
				return err
			}
		}
		// Duet D3 (demo): a plug-in module's state lock for the company first, so its running work
		// finishes before the guard below reads it and work that starts later sees the switch; a
		// module switched on is checked again for being installed, under the same lock.
		for code, v := range in.Modules {
			if _, compiled := plugin.Get(code); !compiled {
				continue
			}
			if err := plugin.ChangeLock(q.ctx, tx, code, q.company); err != nil {
				return err
			}
			if v != nil && *v {
				var installed bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM plugin_installs WHERE code = $1 AND status = 'installed')`, code).Scan(&installed); err != nil {
					return err
				}
				if !installed {
					refused = "Install the " + code + " module before switching it on."
					return errModuleBusy
				}
			}
		}
		// What each module is now, so a business module switched off can refuse while its work is open.
		const effective = `SELECT COALESCE(cm.enabled, EXISTS (SELECT 1 FROM company_business_types cbt
			  JOIN business_type_enabled_modules tem ON tem.business_type_id = cbt.business_type_id
			 WHERE cbt.company_id = $1 AND tem.module_id = $2))
			  FROM (SELECT 1) one LEFT JOIN company_modules cm ON cm.company_id = $1 AND cm.module_id = $2`
		was := map[string]bool{}
		for code := range in.Modules {
			var on bool
			if err := tx.QueryRow(q.ctx, effective, q.company, ids[code]).Scan(&on); err != nil {
				return err
			}
			was[code] = on
		}
		for code, v := range in.Modules {
			if v == nil {
				if _, err := tx.Exec(q.ctx, `DELETE FROM company_modules WHERE company_id = $1 AND module_id = $2`, q.company, ids[code]); err != nil {
					return err
				}
				changes[code] = "follows types"
				continue
			}
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO company_modules (company_id, module_id, enabled, changed_by) VALUES ($1, $2, $3, $4)
				ON CONFLICT (company_id, module_id) DO UPDATE SET enabled = EXCLUDED.enabled, changed_by = EXCLUDED.changed_by, changed_at = now()`,
				q.company, ids[code], *v, q.p.UserID); err != nil {
				return err
			}
			changes[code] = map[bool]string{true: "on", false: "off"}[*v]
		}
		for code := range in.Modules {
			var on bool
			if err := tx.QueryRow(q.ctx, effective, q.company, ids[code]).Scan(&on); err != nil {
				return err
			}
			if was[code] && !on {
				msg, err := modguard.Check(q.ctx, tx, q.company, code)
				if err != nil {
					return err
				}
				if msg != "" {
					refused = msg
					return errModuleBusy
				}
			}
		}
		q.audit(tx, "settings.modules_saved", "company", q.company.String(), map[string]any{"changes": changes})
		return nil
	})
	if errors.Is(err, plugin.ErrNotInstalled) {
		invalid(w, map[string]string{"modules": "That module is not installed in this project."})
		return
	}
	if errors.Is(err, errModuleBusy) {
		httpx.Fail(w, http.StatusConflict, "module_busy", refused)
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}

// errModuleBusy stops a module switch that a business module refused (see internal/modguard).
var errModuleBusy = errors.New("module busy")
