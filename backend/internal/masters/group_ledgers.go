package masters

import (
	"errors"
	"fmt"
	"net/http"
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

// Duet D2.6: group common income and expense ledgers (migration 00101). A ledger is defined once
// for the group; a common one is open everywhere by default and an optional one stays closed until
// a company opens it. A company narrows it for itself or for chosen branches with a reason; the
// company's choice wins over any branch, a chosen list never takes in a later branch, and open or
// closed never grants access or changes a past entry. Opening it in a company links the company
// account that postings use, keeping that company's balances apart.

const ResLedger = "master.ledger"

var ledgerGroups = map[string]string{"sales": "income", "other_income": "income", "direct_expenses": "expense", "indirect_expenses": "expense"}

type GroupLedger struct {
	ID        uuid.UUID  `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	GroupCode string     `json:"groupCode"`
	Kind      string     `json:"kind"`
	Active    bool       `json:"active"`
	Version   int        `json:"version"`
	CreatedBy *string    `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedBy *string    `json:"updatedBy"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

const ledgerSelect = `SELECT l.id, l.code, l.name, l.group_code, l.kind, l.is_active, l.version, cu.full_name, l.created_at, uu.full_name, l.updated_at
  FROM group_ledgers l LEFT JOIN users cu ON cu.id = l.created_by LEFT JOIN users uu ON uu.id = l.updated_by`

func scanLedger(r pgx.Row) (GroupLedger, error) {
	var l GroupLedger
	err := r.Scan(&l.ID, &l.Code, &l.Name, &l.GroupCode, &l.Kind, &l.Active, &l.Version, &l.CreatedBy, &l.CreatedAt, &l.UpdatedBy, &l.UpdatedAt)
	return l, err
}

func (h *Handler) ledgerRoutes(r chi.Router) {
	r.Route("/ledgers", func(r chi.Router) {
		r.Use(need(ResLedger))
		r.Get("/", h.listLedgers)
		r.Post("/", h.createLedger)
		r.Put("/{ledgerID}", h.updateLedger)
		r.Get("/scope", h.ledgerScopes)
		r.Put("/{ledgerID}/scope", h.setLedgerScope)
	})
}

func (q *req) auditLedger(tx pgx.Tx, action, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.ledger_" + action,
		Entity: "group_ledger", EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func (h *Handler) listLedgers(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var out []GroupLedger
	var can rights
	err := h.tx(q, func(tx pgx.Tx) error {
		var err error
		if can, err = q.rightsOn(tx, ResLedger); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, ledgerSelect+` WHERE l.group_id = $1 ORDER BY l.is_active DESC, l.group_code, l.code`, q.group)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (GroupLedger, error) { return scanLedger(r) })
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []GroupLedger{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ledgers": out, "can": can})
}

type ledgerInput struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	GroupCode string `json:"groupCode"`
	Kind      string `json:"kind"`
	Active    *bool  `json:"active"`
	Version   int    `json:"version"`
}

func ledgerDuplicate(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		if strings.HasSuffix(pg.ConstraintName, "_name_key") {
			return fieldErrors{"name": "The group already has a ledger with this name."}
		}
		return fieldErrors{"code": "The group already has a ledger with this code."}
	}
	return err
}

func (h *Handler) createLedger(w http.ResponseWriter, r *http.Request) {
	var in ledgerInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !entryCode.MatchString(code) {
		f["code"] = "Use 2 to 20 capital letters, digits, - or _. It cannot change later."
	}
	name := tidy(in.Name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 80 {
		f["name"] = "Use 2 to 80 characters."
	}
	if _, ok := ledgerGroups[in.GroupCode]; !ok {
		f["groupCode"] = "Choose an income or expense group."
	}
	if in.Kind != "common" && in.Kind != "optional" {
		f["kind"] = "Choose common (open everywhere) or optional (opened by a company)."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out GroupLedger
	err := h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rightsOn(tx, ResLedger)
		if err != nil {
			return err
		}
		if !can.Create {
			return forbidden("A group ledger is shared by every company of the group, so adding one needs the right given at the group.")
		}
		id := uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO group_ledgers (id, group_id, code, name, group_code, kind, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, q.group, code, name, in.GroupCode, in.Kind, q.p.UserID); err != nil {
			return ledgerDuplicate(err)
		}
		q.auditLedger(tx, "created", id.String(), map[string]any{"code": code, "name": name, "groupCode": in.GroupCode, "kind": in.Kind})
		out, err = scanLedger(tx.QueryRow(q.ctx, ledgerSelect+` WHERE l.id = $1`, id))
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateLedger(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "ledgerID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This ledger was not found.")
		return
	}
	var in ledgerInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	name := tidy(in.Name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 80 {
		reply(w, r, fieldErrors{"name": "Use 2 to 80 characters."})
		return
	}
	q := begin(r)
	var out GroupLedger
	err = h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rightsOn(tx, ResLedger)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("A group ledger is shared by every company of the group, so changing one needs the right given at the group.")
		}
		old, err := scanLedger(tx.QueryRow(q.ctx, ledgerSelect+` WHERE l.id = $1 AND l.group_id = $2 FOR UPDATE OF l`, id, q.group))
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpx.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "This ledger was not found."}
		}
		if err != nil {
			return err
		}
		active := old.Active
		if in.Active != nil {
			active = *in.Active
		}
		// The income or expense group and the kind stay as made: companies have narrowed it, and
		// past entries were posted to it.
		if (in.GroupCode != "" && in.GroupCode != old.GroupCode) || (in.Kind != "" && in.Kind != old.Kind) {
			return fieldErrors{"groupCode": "The group and kind of a ledger cannot change. Make a new ledger instead."}
		}
		if name == old.Name && active == old.Active {
			out = old
			return nil
		}
		if in.Version != old.Version {
			return &httpx.Problem{Status: http.StatusConflict, Code: "changed_meanwhile", Message: "Someone else changed this ledger. Open it again and repeat your change."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE group_ledgers SET name = $2, is_active = $3, version = version + 1, updated_by = $4, updated_at = now() WHERE id = $1`,
			id, name, active, q.p.UserID); err != nil {
			return ledgerDuplicate(err)
		}
		q.auditLedger(tx, "updated", id.String(), map[string]any{"code": old.Code,
			"name": map[string]any{"from": old.Name, "to": name}, "active": map[string]any{"from": old.Active, "to": active}})
		out, err = scanLedger(tx.QueryRow(q.ctx, ledgerSelect+` WHERE l.id = $1`, id))
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---- Company and branch narrowing ----

type ledgerScope struct {
	Ledger     GroupLedger `json:"ledger"`
	Enabled    bool        `json:"enabled"`
	Default    bool        `json:"default"` // no company choice yet: common open, optional closed
	BranchMode string      `json:"branchMode"`
	BranchIDs  []uuid.UUID `json:"branchIds"`
	Reason     *string     `json:"reason"`
	UpdatedBy  *string     `json:"updatedBy"`
	UpdatedAt  *time.Time  `json:"updatedAt"`
	Account    *string     `json:"account"` // the company account code that carries it, once linked
}

// companyOnly refuses a group-route request: narrowing is always for one company.
func companyOnly(r *http.Request) error {
	if authz.ScopeFrom(r.Context()).Group != uuid.Nil {
		return fieldErrors{"company": "Open the company to narrow its ledgers."}
	}
	return nil
}

func (h *Handler) ledgerScopes(w http.ResponseWriter, r *http.Request) {
	if err := companyOnly(r); err != nil {
		reply(w, r, err)
		return
	}
	q := begin(r)
	var out []ledgerScope
	err := h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT l.id, l.code, l.name, l.group_code, l.kind, l.is_active, l.version, NULL::text, l.created_at, NULL::text, l.updated_at,
			       s.company_id IS NULL, COALESCE(s.enabled, l.kind = 'common'), COALESCE(s.branch_mode, 'all'), COALESCE(s.branch_ids, '{}'),
			       s.reason, u.full_name, s.updated_at, a.code
			  FROM group_ledgers l
			  LEFT JOIN company_ledger_scopes s ON s.group_ledger_id = l.id AND s.company_id = $2
			  LEFT JOIN users u ON u.id = s.updated_by
			  LEFT JOIN accounts a ON a.company_id = $2 AND a.group_ledger_id = l.id
			 WHERE l.group_id = $1
			 ORDER BY l.is_active DESC, l.group_code, l.code`, q.group, q.company)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ledgerScope, error) {
			var x ledgerScope
			l := &x.Ledger
			err := r.Scan(&l.ID, &l.Code, &l.Name, &l.GroupCode, &l.Kind, &l.Active, &l.Version, &l.CreatedBy, &l.CreatedAt, &l.UpdatedBy, &l.UpdatedAt,
				&x.Default, &x.Enabled, &x.BranchMode, &x.BranchIDs, &x.Reason, &x.UpdatedBy, &x.UpdatedAt, &x.Account)
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []ledgerScope{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ledgers": out, "canEdit": q.perms.Can("admin.company", authz.Edit)})
}

type scopeInput struct {
	Enabled    *bool    `json:"enabled"`
	BranchMode string   `json:"branchMode"`
	BranchIDs  []string `json:"branchIds"`
	Reason     string   `json:"reason"`
}

func (h *Handler) setLedgerScope(w http.ResponseWriter, r *http.Request) {
	if err := companyOnly(r); err != nil {
		reply(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "ledgerID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This ledger was not found.")
		return
	}
	var in scopeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	f := fieldErrors{}
	if in.Enabled == nil {
		f["enabled"] = "Choose open or closed."
	}
	if in.BranchMode == "" {
		in.BranchMode = "all"
	}
	if in.BranchMode != "all" && in.BranchMode != "selected" {
		f["branchMode"] = "Choose all branches or chosen branches."
	}
	if n := utf8.RuneCountInString(in.Reason); n < 1 || n > 200 {
		f["reason"] = "Say why, in up to 200 characters."
	}
	var branches []uuid.UUID
	for _, raw := range in.BranchIDs {
		b, err := uuid.Parse(raw)
		if err != nil {
			f["branchIds"] = "Choose branches of this company."
			break
		}
		branches = append(branches, b)
	}
	if in.BranchMode == "selected" && in.Enabled != nil && *in.Enabled && len(branches) == 0 {
		f["branchIds"] = "Choose at least one branch, or open it for all branches."
	}
	if in.BranchMode == "all" || (in.Enabled != nil && !*in.Enabled) {
		in.BranchMode, branches = "all", nil
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	if !q.perms.Can("admin.company", authz.Edit) {
		reply(w, r, forbidden("Opening or closing a ledger for this company needs the right to edit the company's settings."))
		return
	}
	var out ledgerScope
	err = h.tx(q, func(tx pgx.Tx) error {
		l, err := scanLedger(tx.QueryRow(q.ctx, ledgerSelect+` WHERE l.id = $1 AND l.group_id = $2 FOR SHARE OF l`, id, q.group))
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpx.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "This ledger was not found."}
		}
		if err != nil {
			return err
		}
		if !l.Active && *in.Enabled {
			return fieldErrors{"enabled": "This ledger is inactive for the whole group."}
		}
		if len(branches) > 0 {
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM branches WHERE company_id = $1 AND id = ANY($2)`, q.company, branches).Scan(&n); err != nil {
				return err
			}
			if n != len(branches) {
				return fieldErrors{"branchIds": "Choose branches of this company."}
			}
		}
		if branches == nil {
			branches = []uuid.UUID{}
		}
		var before struct {
			enabled bool
			mode    string
			ids     []uuid.UUID
		}
		err = tx.QueryRow(q.ctx, `SELECT COALESCE(s.enabled, $3), COALESCE(s.branch_mode, 'all'), COALESCE(s.branch_ids, '{}')
			FROM (SELECT 1) x LEFT JOIN company_ledger_scopes s ON s.company_id = $1 AND s.group_ledger_id = $2`, q.company, id, l.Kind == "common").
			Scan(&before.enabled, &before.mode, &before.ids)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO company_ledger_scopes (company_id, group_ledger_id, enabled, branch_mode, branch_ids, reason, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (company_id, group_ledger_id) DO UPDATE SET enabled = EXCLUDED.enabled, branch_mode = EXCLUDED.branch_mode,
			  branch_ids = EXCLUDED.branch_ids, reason = EXCLUDED.reason, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			q.company, id, *in.Enabled, in.BranchMode, branches, in.Reason, q.p.UserID); err != nil {
			return err
		}
		// An open ledger needs the company account that postings use; link one, never two.
		if *in.Enabled {
			if err := linkLedgerAccount(q, tx, l); err != nil {
				return err
			}
		}
		q.auditLedger(tx, "scope_changed", id.String(), map[string]any{"code": l.Code, "reason": in.Reason,
			"from": map[string]any{"enabled": before.enabled, "branchMode": before.mode, "branches": before.ids},
			"to":   map[string]any{"enabled": *in.Enabled, "branchMode": in.BranchMode, "branches": branches}})
		out = ledgerScope{Ledger: l, Enabled: *in.Enabled, BranchMode: in.BranchMode, BranchIDs: branches, Reason: &in.Reason}
		return tx.QueryRow(q.ctx, `SELECT (SELECT code FROM accounts WHERE company_id = $1 AND group_ledger_id = $2)`, q.company, id).Scan(&out.Account)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// linkLedgerAccount gives the company an account for the group ledger: an unlinked account with the
// same code and group is taken, otherwise a new one is made. A same code in another group is refused.
func linkLedgerAccount(q *req, tx pgx.Tx, l GroupLedger) error {
	var linked bool
	if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE company_id = $1 AND group_ledger_id = $2)`, q.company, l.ID).Scan(&linked); err != nil || linked {
		return err
	}
	var acc uuid.UUID
	var group string
	var other *uuid.UUID
	var system *string
	err := tx.QueryRow(q.ctx, `SELECT id, group_code, group_ledger_id, system_key FROM accounts WHERE company_id = $1 AND upper(code) = $2 FOR UPDATE`, q.company, l.Code).Scan(&acc, &group, &other, &system)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		_, err = tx.Exec(q.ctx, `INSERT INTO accounts (id, company_id, code, name, group_code, nature, group_ledger_id, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			uuid.New(), q.company, l.Code, l.Name, l.GroupCode, ledgerGroups[l.GroupCode], l.ID, q.p.UserID)
		return err
	case err != nil:
		return err
	case other != nil || group != l.GroupCode || system != nil:
		return fieldErrors{"enabled": fmt.Sprintf("This company already has account %s in another group or as a system account, so the group ledger cannot use that code here.", l.Code)}
	}
	_, err = tx.Exec(q.ctx, `UPDATE accounts SET group_ledger_id = $2 WHERE id = $1`, acc, l.ID)
	return err
}
