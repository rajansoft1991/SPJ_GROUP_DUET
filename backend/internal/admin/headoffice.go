package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// ---- Head office: an optional, explicit classification of a company's branch (ORG-01) ----
//
// Owner rule of 15 December 2026: a company may have no head office or one open head office.
// No branch becomes a head office because it was created or mapped first, reopened, or because
// the company has none. Only an authorised administrator makes a branch the head office, moves the
// designation, or takes it away; taking it away never promotes another branch. The kind lives on
// the company's own branch row, so a change in one company never touches another company.

const headOffice = "head_office"

// headIndex is the database rule of one open head office per company (migration 00038).
const headIndex = "branches_one_active_head_office"

// branchRef names a branch in answers and in the audit log.
type branchRef struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
}

// headChange is a head office designation that a mapping, closing or reopening took away.
type headChange struct {
	Company uuid.UUID
	Short   string
	Branch  branchRef
	How     string // closed, unmapped or reopened
}

// Changes that take away a head office designation, as named in a confirmation.
const (
	removeByUnmap = "unmap" // the company stops working at the location
	removeByClose = "close" // the branch is closed in its edit form
)

// headRemoval is one head office designation that a change takes away: the company, its branch
// and the change. A confirmation lists exactly these, so it never covers another branch.
type headRemoval struct {
	CompanyID uuid.UUID `json:"companyId"`
	BranchID  uuid.UUID `json:"branchId"`
	Change    string    `json:"change"`
}

// headRemovalInfo is a headRemoval with the names the person needs to see.
type headRemovalInfo struct {
	headRemoval
	Company string `json:"company"`
	Code    string `json:"code"`
	Name    string `json:"name"`
}

// errHeadConfirm asks the person to confirm the exact head office designations a change would take
// away, read under lock. Stale means a confirmation was sent but no longer matches.
type errHeadConfirm struct {
	items []headRemovalInfo
	stale bool
}

func (e errHeadConfirm) names() []string {
	n := make([]string, 0, len(e.items))
	for _, it := range e.items {
		n = append(n, fmt.Sprintf("%s (%s) is the head office of %s", it.Name, it.Code, it.Company))
	}
	return n
}

func (e errHeadConfirm) Error() string {
	if len(e.items) == 0 {
		return "The head offices changed after you confirmed: this change no longer takes away a head office. Nothing was changed. Save again to go ahead."
	}
	msg := strings.Join(e.names(), "; ") + ": closing or taking away a head office removes its head office designation. " +
		"The company continues without a head office and no other branch becomes one. All records are kept. Confirm to go ahead."
	if e.stale {
		msg = "The head offices changed after you confirmed, so nothing was changed. " + msg
	}
	return msg
}

// confirmRemovals goes ahead only when the confirmation names exactly the head office
// designations that the change takes away now: the same companies, branches and change, read
// inside the write transaction under the company locks. Anything else, including a confirmation
// that names a designation which has moved or gone, is refused with the current list and changes
// nothing.
func confirmRemovals(found []headRemovalInfo, confirmed []headRemoval) error {
	want := map[headRemoval]bool{}
	for _, c := range confirmed {
		want[c] = true
	}
	match := len(want) == len(found)
	for _, f := range found {
		match = match && want[f.headRemoval]
	}
	if match {
		return nil
	}
	slices.SortFunc(found, func(a, b headRemovalInfo) int {
		return strings.Compare(a.Company+a.Code, b.Company+b.Code)
	})
	return errHeadConfirm{items: found, stale: len(confirmed) > 0}
}

// errHeadExists says another open head office is in the way of the change.
type errHeadExists struct {
	current, proposed branchRef
}

func (e errHeadExists) Error() string {
	return fmt.Sprintf("%s (%s) is the head office now. Confirm to make %s (%s) the head office instead; %s becomes an ordinary branch.",
		e.current.Name, e.current.Code, e.proposed.Name, e.proposed.Code, e.current.Name)
}

// canDesignate reports whether the actor may give or take away the head office designation of
// q.company: a group administrator, or an administrator of that company itself.
func (q *req) canDesignate() bool {
	if q.actor.can(q.nodes.group, "admin.company", authz.Edit) {
		return true
	}
	return q.scope != nil && q.company == q.scope.Perms.Company.ID && q.scope.Perms.Can("admin.company", authz.Edit)
}

// lockCompany serialises head office changes of one company, so two requests cannot both find
// no head office and both make one. The unique index is the last line of defence.
func lockCompany(ctx context.Context, tx pgx.Tx, company uuid.UUID) error {
	return lockCompanies(ctx, tx, []uuid.UUID{company})
}

// lockCompanies locks the companies in one fixed order (by id), so requests that touch several
// companies never wait on each other in a circle. Every change of a branch's kind or open state
// (create, edit, close, reopen, attach, detach and classification) takes these locks before it
// reads the branches it changes, so it always works on the stored state of the moment.
func lockCompanies(ctx context.Context, tx pgx.Tx, companies []uuid.UUID) error {
	if len(companies) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM companies WHERE id = ANY($1) ORDER BY id FOR UPDATE`, companies)
	return err
}

// currentHead returns the company's open head office, if it has one.
func currentHead(ctx context.Context, tx pgx.Tx, company uuid.UUID) (*branchRef, error) {
	var b branchRef
	err := tx.QueryRow(ctx, `SELECT id, code, name FROM branches WHERE company_id = $1 AND kind = 'head_office' AND is_active`, company).
		Scan(&b.ID, &b.Code, &b.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// isHeadClash reports a write refused by the one-head-office index.
func isHeadClash(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == headIndex
}

// auditHead records a head office designation change against the branch's own company.
func (q *req) auditHead(tx pgx.Tx, company uuid.UUID, branch branchRef, details map[string]any) {
	details["branch"], details["branchCode"] = branch.Name, branch.Code
	audit.Write(q.ctx, tx, audit.Entry{
		UserID: &q.p.UserID, CompanyID: &company, Action: "settings.branch_classification", Entity: "branch",
		EntityID: branch.ID.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
	})
}

// auditTaken records each head office designation that a closing, unmapping or reopening took away.
func (q *req) auditTaken(tx pgx.Tx, changes []headChange) {
	for _, c := range changes {
		q.auditHead(tx, c.Company, c.Branch, map[string]any{
			"company": c.Short, "previousKind": headOffice, "newKind": "branch", "how": c.How,
			"previousHeadOffice": c.Branch, "newHeadOffice": nil,
		})
	}
}

// writeHeadErr answers the head office problems that need the person's decision.
func writeHeadErr(w http.ResponseWriter, err error) bool {
	var hc errHeadConfirm
	var he errHeadExists
	switch {
	case errors.As(err, &hc):
		items := hc.items
		if items == nil {
			items = []headRemovalInfo{}
		}
		httpx.FailDetails(w, http.StatusConflict, "head_office_confirm", hc.Error(), map[string]any{"removals": items, "stale": hc.stale})
	case errors.As(err, &he):
		httpx.FailFields(w, http.StatusConflict, "head_office_exists", he.Error(), map[string]string{
			"currentId": he.current.ID.String(), "currentCode": he.current.Code, "currentName": he.current.Name,
			"proposedId": he.proposed.ID.String(), "proposedCode": he.proposed.Code, "proposedName": he.proposed.Name,
		})
	case isHeadClash(err):
		httpx.Fail(w, http.StatusConflict, "head_office_clash", "Another head office was set for this company at the same moment. Refresh and try again.")
	default:
		return false
	}
	return true
}

type classifyInput struct {
	// Kind is head_office to make the branch the head office, or branch to make a head office an
	// ordinary branch again.
	Kind string `json:"kind"`
	// ReplaceHeadOfficeID confirms moving the designation away from this current head office.
	ReplaceHeadOfficeID *uuid.UUID `json:"replaceHeadOfficeId"`
	Reason              string     `json:"reason"`
}

func (h *Handler) classifyBranch(w http.ResponseWriter, r *http.Request) {
	if q, ok := h.load(w, r); ok {
		h.setClassification(w, r, q)
	}
}

func (h *Handler) groupClassifyBranch(w http.ResponseWriter, r *http.Request) {
	if q, ok := h.forCompany(w, r, authz.Edit); ok {
		h.setClassification(w, r, q)
	}
}

// setClassification makes a branch of q.company its head office, moves the designation to it from
// the current head office (only when that one is named, so nothing is replaced silently), or makes
// a head office an ordinary branch, leaving the company without one. One transaction; the ids,
// code, name, GSTIN, address, business mapping and every record of both branches stay as they are.
func (h *Handler) setClassification(w http.ResponseWriter, r *http.Request, q *req) {
	bid, ok := urlID(w, r, "branchID")
	if !ok {
		return
	}
	var in classifyInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !q.canDesignate() {
		forbidden(w, "Only a company or group administrator can change the head office.")
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Kind != headOffice && in.Kind != "branch" {
		invalid(w, map[string]string{"kind": "Choose head office or branch."})
		return
	}
	if httpx.CharCount(in.Reason) > 300 {
		invalid(w, map[string]string{"reason": "Keep it under 300 characters."})
		return
	}
	var out map[string]any
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := lockCompany(q.ctx, tx, q.company); err != nil {
			return err
		}
		var b branchRef
		var kind, short string
		var active bool
		err := tx.QueryRow(q.ctx, `SELECT b.id, b.code, b.name, b.kind, b.is_active, c.short_name
			  FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1 AND b.company_id = $2`, bid, q.company).
			Scan(&b.ID, &b.Code, &b.Name, &kind, &active, &short)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		details := map[string]any{"company": short, "previousKind": kind, "newKind": in.Kind}
		if in.Reason != "" {
			details["reason"] = in.Reason
		}
		if in.Kind == "branch" {
			if kind != headOffice {
				return errLocation{"kind", b.Name + " is not the head office."}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE branches SET kind = 'branch' WHERE id = $1`, b.ID); err != nil {
				return err
			}
			details["how"], details["previousHeadOffice"], details["newHeadOffice"] = "made a branch", b, nil
			q.auditHead(tx, q.company, b, details)
			out = map[string]any{"kind": "branch", "headOffice": nil}
			return nil
		}
		if kind == headOffice && active {
			return errLocation{"kind", b.Name + " is already the head office."}
		}
		if !active {
			return errLocation{"kind", b.Name + " is closed. Open it first, then make it the head office."}
		}
		cur, err := currentHead(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		details["how"], details["previousHeadOffice"], details["newHeadOffice"] = "made head office", nil, b
		if cur != nil {
			if in.ReplaceHeadOfficeID == nil || *in.ReplaceHeadOfficeID != cur.ID {
				return errHeadExists{current: *cur, proposed: b}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE branches SET kind = 'branch' WHERE id = $1`, cur.ID); err != nil {
				return err
			}
			q.auditHead(tx, q.company, *cur, map[string]any{
				"company": short, "previousKind": headOffice, "newKind": "branch", "how": "head office moved",
				"previousHeadOffice": *cur, "newHeadOffice": b, "reason": in.Reason,
			})
			details["how"], details["previousHeadOffice"] = "head office moved", *cur
		}
		if _, err := tx.Exec(q.ctx, `UPDATE branches SET kind = 'head_office' WHERE id = $1`, b.ID); err != nil {
			return err
		}
		q.auditHead(tx, q.company, b, details)
		out = map[string]any{"kind": headOffice, "headOffice": b, "previousHeadOffice": cur}
		return nil
	})
	switch {
	case errors.Is(err, errNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found", "Branch not found.")
	case err != nil && writeHeadErr(w, err):
	case err != nil:
		writeLocationErr(w, r, err)
	default:
		h.engine.BumpEpoch()
		httpx.JSON(w, http.StatusOK, out)
	}
}

var errNotFound = errors.New("not found")

// headOfficeRow is one row of the head office review list.
type headOfficeRow struct {
	Group         string          `json:"group"`
	CompanyID     uuid.UUID       `json:"companyId"`
	Company       string          `json:"company"`
	CompanyActive bool            `json:"companyActive"`
	BranchID      uuid.UUID       `json:"branchId"`
	Code          string          `json:"code"`
	Name          string          `json:"name"`
	Kind          string          `json:"kind"`
	IsActive      bool            `json:"isActive"`
	Address       json.RawMessage `json:"address"`
	Location      string          `json:"location"`
	// Origin is "recorded" when the audit log shows who made it the head office, "setup" when it
	// was chosen with api -setup (no user existed then, so none is named), otherwise "unknown".
	// Nothing is guessed.
	Origin   string     `json:"origin"`
	SetBy    string     `json:"setBy,omitempty"`
	SetAt    *time.Time `json:"setAt,omitempty"`
	SetHow   string     `json:"setHow,omitempty"`
	SetCause string     `json:"setCause,omitempty"`
	// AddedWithoutHeadOffice is a separate, recorded fact: the company was added with no head
	// office, so this branch became one later. How is not recorded before ORG-01.
	AddedWithoutHeadOffice bool `json:"addedWithoutHeadOffice"`
}

// groupHeadOffices lists every branch of the group's companies classified as head office, open or
// closed, so an administrator can review them and correct the wrong ones one by one.
func (h *Handler) groupHeadOffices(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.View)
	if !ok {
		return
	}
	var list []headOfficeRow
	err := h.inGroup(q, func(tx pgx.Tx) error {
		var err error
		list, err = headOfficeRows(q.ctx, tx, q.nodes.group.ID)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"headOffices": list, "canEdit": q.actor.can(q.nodes.group, "admin.company", authz.Edit)})
}

// headOfficeRows reads the group's head offices with how each one got the designation.
func headOfficeRows(ctx context.Context, db rowQuerier, group uuid.UUID) ([]headOfficeRow, error) {
	rows, err := db.Query(ctx, `
		SELECT g.name, c.id, c.short_name, c.status = 'active', b.id, b.code, b.name, b.kind, b.is_active,
		       COALESCE(b.address, '{}'), l.code || ' ' || l.name,
		       a.at, COALESCE(u.full_name, ''), COALESCE(a.details->>'how', ''), COALESCE(a.details->>'reason', ''),
		       COALESCE(a.details->>'source', '') = 'setup' AND a.user_id IS NULL,
		       EXISTS (SELECT 1 FROM audit_log x WHERE x.action = 'group.company_created' AND x.entity_id = c.id::text
		                  AND x.details->>'headOffice' IN ('not yet', 'none'))
		  FROM branches b
		  JOIN companies c ON c.id = b.company_id
		  JOIN company_groups g ON g.id = c.group_id
		  JOIN locations l ON l.id = b.location_id
		  LEFT JOIN LATERAL (SELECT y.at, y.user_id, y.details FROM audit_log y
		                      WHERE y.action = 'settings.branch_classification' AND y.entity_id = b.id::text
		                        AND y.details->>'newKind' = 'head_office'
		                      ORDER BY y.at DESC LIMIT 1) a ON true
		  LEFT JOIN users u ON u.id = a.user_id
		 WHERE c.group_id = $1 AND b.kind = 'head_office'
		 ORDER BY c.short_name, b.is_active DESC, b.name`, group)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (headOfficeRow, error) {
		var o headOfficeRow
		var addr []byte
		var setup bool
		err := row.Scan(&o.Group, &o.CompanyID, &o.Company, &o.CompanyActive, &o.BranchID, &o.Code, &o.Name, &o.Kind, &o.IsActive,
			&addr, &o.Location, &o.SetAt, &o.SetBy, &o.SetHow, &o.SetCause, &setup, &o.AddedWithoutHeadOffice)
		o.Address = addr
		o.Origin = "unknown"
		switch {
		case o.SetAt != nil && setup:
			o.Origin = "setup"
		case o.SetAt != nil:
			o.Origin = "recorded"
		}
		return o, err
	})
}
