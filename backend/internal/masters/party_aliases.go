package masters

// T21: reviewed aliases of a group Party. An alias is another name a party can be found by. It
// never merges parties, never moves a PAN or GSTIN, never touches a ledger and never rewrites a
// document.
//
//   - a group alias serves every company of the group: proposing it needs Edit on parties at the
//     group, deciding it needs Approve at the group
//   - a company alias serves only the company it was proposed in: the same rights held in that
//     company are enough, and no other company sees it or its history
//   - the person who proposed an alias does not decide it; a rejection needs a reason
//   - only an approved alias is used in search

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
	"spjerp/internal/tax"
)

// PartyAlias is one alias of a party.
type PartyAlias struct {
	ID              uuid.UUID  `json:"id"`
	PartyID         uuid.UUID  `json:"partyId"`
	PartyCode       string     `json:"partyCode"`
	PartyName       string     `json:"partyName"`
	Alias           string     `json:"alias"`
	Scope           string     `json:"scope"`
	Note            *string    `json:"note"`
	Status          string     `json:"status"`
	ProposedBy      string     `json:"proposedBy"`
	ProposedByYou   bool       `json:"proposedByYou"`
	ProposedAt      time.Time  `json:"proposedAt"`
	DecidedBy       *string    `json:"decidedBy"`
	DecidedAt       *time.Time `json:"decidedAt"`
	RejectionReason *string    `json:"rejectionReason"`
	Version         int        `json:"version"`
	proposer        uuid.UUID
}

type aliasRights struct {
	ProposeGroup   bool `json:"proposeGroup"`
	ProposeCompany bool `json:"proposeCompany"`
	DecideGroup    bool `json:"decideGroup"`
	DecideCompany  bool `json:"decideCompany"`
}

func (q *req) aliasRights(tx pgx.Tx) (aliasRights, error) {
	can, err := q.rightsOn(tx, ResParty)
	if err != nil {
		return aliasRights{}, err
	}
	approve, err := q.canApproveOn(tx, ResParty)
	if err != nil {
		return aliasRights{}, err
	}
	return aliasRights{ProposeGroup: can.Edit, ProposeCompany: q.perms.Can(ResParty, authz.Edit),
		DecideGroup: approve, DecideCompany: q.perms.Can(ResParty, authz.Approve)}, nil
}

func (a aliasRights) propose(scope string) bool {
	if scope == "group" {
		return a.ProposeGroup
	}
	return a.ProposeCompany
}

func (a aliasRights) decide(scope string) bool {
	if scope == "group" {
		return a.DecideGroup
	}
	return a.DecideCompany
}

func (h *Handler) partyAliasRoutes(r chi.Router) {
	r.Get("/aliases", h.listAliases)
	r.Post("/{partyID}/aliases", h.proposeAlias)
	r.Get("/{partyID}/aliases/{aliasID}/history", h.aliasHistory)
	r.Post("/{partyID}/aliases/{aliasID}/approve", func(w http.ResponseWriter, r *http.Request) { h.decideAlias(w, r, "approve") })
	r.Post("/{partyID}/aliases/{aliasID}/reject", func(w http.ResponseWriter, r *http.Request) { h.decideAlias(w, r, "reject") })
	r.Post("/{partyID}/aliases/{aliasID}/retire", func(w http.ResponseWriter, r *http.Request) { h.decideAlias(w, r, "retire") })
}

const aliasSelect = `SELECT a.id, a.party_id, p.code, p.legal_name, a.alias,
	CASE WHEN a.company_id IS NULL THEN 'group' ELSE 'company' END, a.note, a.status,
	a.proposed_by, pu.full_name, a.proposed_at, du.full_name, a.decided_at, a.rejection_reason, a.version
  FROM party_aliases a
  JOIN parties p ON p.id = a.party_id
  JOIN users pu ON pu.id = a.proposed_by
  LEFT JOIN users du ON du.id = a.decided_by`

func scanAlias(q *req, row pgx.Row) (PartyAlias, error) {
	var a PartyAlias
	err := row.Scan(&a.ID, &a.PartyID, &a.PartyCode, &a.PartyName, &a.Alias, &a.Scope, &a.Note, &a.Status,
		&a.proposer, &a.ProposedBy, &a.ProposedAt, &a.DecidedBy, &a.DecidedAt, &a.RejectionReason, &a.Version)
	a.ProposedByYou = a.proposer == q.p.UserID
	return a, err
}

func getAlias(q *req, tx pgx.Tx, party, id uuid.UUID, lock bool) (PartyAlias, error) {
	s := aliasSelect + ` WHERE a.id = $1 AND a.party_id = $2 AND a.group_id = $3 AND (a.company_id IS NULL OR a.company_id = $4)`
	if lock {
		s += ` FOR UPDATE OF a`
	}
	a, err := scanAlias(q, tx.QueryRow(q.ctx, s, id, party, q.group, q.company))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, &httpx.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "This alias was not found."}
	}
	return a, err
}

func (q *req) auditAlias(tx pgx.Tx, a PartyAlias, action string, details map[string]any) {
	details["aliasId"], details["alias"], details["scope"], details["code"] = a.ID.String(), a.Alias, a.Scope, a.PartyCode
	if a.Scope == "group" {
		q.auditParty(tx, "alias_"+action, a.PartyID.String(), details)
		return
	}
	// The party history is read by every company of the group, so a company alias is audited apart.
	details["partyId"] = a.PartyID.String()
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.party_alias_company_" + action,
		Entity: "party_alias", EntityID: a.ID.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func (h *Handler) listAliases(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	switch status {
	case "pending", "approved", "rejected", "retired":
	default:
		status = ""
	}
	var party *uuid.UUID
	if s := v.Get("party"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
			return
		}
		party = &id
	}
	search, ok := searchTerm(v.Get("q"))
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "bad_search", fmt.Sprintf("Search with up to %d characters of text.", MaxSearch))
		return
	}
	var list []PartyAlias
	var can aliasRights
	err := h.tx(q, func(tx pgx.Tx) error {
		if party != nil {
			if _, err := getParty(q, tx, *party, false); err != nil {
				return err
			}
		}
		rows, err := tx.Query(q.ctx, aliasSelect+`
		 WHERE a.group_id = $1 AND (a.company_id IS NULL OR a.company_id = $2)
		   AND ($3 = '' OR a.status = $3) AND ($4::uuid IS NULL OR a.party_id = $4)
		   AND ($5 = '' OR a.alias ILIKE '%' || $5 || '%' OR p.code ILIKE $5 || '%' OR p.legal_name ILIKE '%' || $5 || '%')
		 ORDER BY (a.status = 'pending') DESC, a.proposed_at DESC, a.id LIMIT 200`, q.group, q.company, status, party, search)
		if err != nil {
			return err
		}
		if list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (PartyAlias, error) { return scanAlias(q, r) }); err != nil {
			return err
		}
		can, err = q.aliasRights(tx)
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	if list == nil {
		list = []PartyAlias{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"aliases": list, "can": can})
}

// aliasClash names what an alias would repeat among the names this company may see.
func aliasClash(q *req, tx pgx.Tx, p Party, key, scope string, except uuid.UUID) (string, error) {
	rows, err := tx.Query(q.ctx, `SELECT id, code, legal_name, COALESCE(trade_name, '') FROM parties WHERE group_id = $1`, q.group)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var code, legal, trade string
		if err := rows.Scan(&id, &code, &legal, &trade); err != nil {
			return "", err
		}
		if NameKey(legal) == key || (trade != "" && NameKey(trade) == key) {
			if id == p.ID {
				return "This is already the party's own name.", nil
			}
			return fmt.Sprintf("This is the name of party %s. An alias cannot stand for another party.", code), nil
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	var code, status string
	err = tx.QueryRow(q.ctx, `SELECT p.code, a.status FROM party_aliases a JOIN parties p ON p.id = a.party_id
		 WHERE a.group_id = $1 AND a.alias_key = $2 AND a.status IN ('pending', 'approved') AND a.id <> $3
		   AND (a.company_id IS NULL OR ($4 = 'company' AND a.company_id = $5))
		 ORDER BY a.company_id NULLS FIRST LIMIT 1`, q.group, key, except, scope, q.company).Scan(&code, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("This alias is already %s for party %s.", map[string]string{"pending": "waiting for review", "approved": "approved"}[status], code), nil
}

func lockAliases(q *req, tx pgx.Tx) error {
	_, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('party_aliases:' || $1::text, 0))`, q.group)
	return err
}

func aliasWriteErr(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return fieldErrors{"alias": "This alias is already in use."}
	}
	return err
}

func (h *Handler) proposeAlias(w http.ResponseWriter, r *http.Request) {
	id, ok := partyID(r)
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var in struct {
		Alias string  `json:"alias"`
		Scope string  `json:"scope"`
		Note  *string `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	alias := cleanName(in.Alias)
	key := NameKey(alias)
	upper := strings.ToUpper(key)
	switch n := utf8.RuneCountInString(alias); {
	case n < 2 || n > 120 || utf8.RuneCountInString(key) < 2:
		f["alias"] = "Use 2 to 120 characters, with letters or digits."
	case PANPattern.MatchString(upper) || tax.GSTINPattern.MatchString(upper):
		f["alias"] = "An alias is a name. PAN and GSTIN belong to the party's identity."
	case aadhaarLike.MatchString(alias):
		f["alias"] = "Do not enter an Aadhaar number as an alias."
	}
	if in.Scope != "group" && in.Scope != "company" {
		f["scope"] = "Choose the whole group or this company only."
	}
	note := optText(in.Note, 200, "note", f)
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	var out PartyAlias
	err := h.tx(q, func(tx pgx.Tx) error {
		can, err := q.aliasRights(tx)
		if err != nil {
			return err
		}
		if !can.propose(in.Scope) {
			if in.Scope == "group" {
				return forbidden("Proposing a group alias needs the right to edit parties given at the group.")
			}
			return forbidden("Proposing a company alias needs the right to edit parties in this company.")
		}
		if err := lockAliases(q, tx); err != nil {
			return err
		}
		p, err := getParty(q, tx, id, false)
		if err != nil {
			return err
		}
		if !p.Active || p.Approval != "approved" {
			return fieldErrors{"alias": p.Code + " must be active and approved before an alias is proposed."}
		}
		if clash, err := aliasClash(q, tx, p, key, in.Scope, uuid.Nil); err != nil {
			return err
		} else if clash != "" {
			return fieldErrors{"alias": clash}
		}
		var company *uuid.UUID
		if in.Scope == "company" {
			company = &q.company
		}
		aid := uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO party_aliases (id, group_id, party_id, company_id, alias, alias_key, note, proposed_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, aid, q.group, id, company, alias, key, note, q.p.UserID); err != nil {
			return aliasWriteErr(err)
		}
		if out, err = getAlias(q, tx, id, aid, false); err != nil {
			return err
		}
		q.auditAlias(tx, out, "proposed", map[string]any{"note": note})
		return nil
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

type aliasConflict struct{ now PartyAlias }

func (aliasConflict) Error() string { return "conflict" }

func (h *Handler) decideAlias(w http.ResponseWriter, r *http.Request, what string) {
	id, ok := partyID(r)
	aid, err := uuid.Parse(chi.URLParam(r, "aliasID"))
	if !ok || err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This alias was not found.")
		return
	}
	var in productDecision
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the alias again and repeat the change.")
		return
	}
	reason := cleanName(in.Reason)
	if what != "approve" {
		if n := utf8.RuneCountInString(reason); n < 3 || n > 200 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"reason": "Say why, in 3 to 200 characters."})
			return
		}
	}
	q := begin(r)
	var out PartyAlias
	err = h.tx(q, func(tx pgx.Tx) error {
		if err := lockAliases(q, tx); err != nil {
			return err
		}
		a, err := getAlias(q, tx, id, aid, true)
		if err != nil {
			return err
		}
		can, err := q.aliasRights(tx)
		if err != nil {
			return err
		}
		if !can.decide(a.Scope) {
			if a.Scope == "group" {
				return forbidden("Deciding a group alias needs the master approver's right, given at the group.")
			}
			return forbidden("Deciding a company alias needs the right to approve parties in this company.")
		}
		if a.Version != *in.Version {
			return aliasConflict{now: a}
		}
		want := "pending"
		if what == "retire" {
			want = "approved"
		}
		if a.Status != want {
			return fieldErrors{"status": "This alias is " + a.Status + "."}
		}
		if what != "retire" && a.proposer == q.p.UserID {
			return forbidden("You proposed this alias, so another approver decides on it.")
		}
		details := map[string]any{"from": a.Status}
		switch what {
		case "approve":
			p, err := getParty(q, tx, id, false)
			if err != nil {
				return err
			}
			if !p.Active || p.Approval != "approved" {
				return fieldErrors{"alias": p.Code + " must be active and approved before its alias is approved."}
			}
			if clash, err := aliasClash(q, tx, p, NameKey(a.Alias), a.Scope, a.ID); err != nil {
				return err
			} else if clash != "" {
				return fieldErrors{"alias": clash}
			}
			_, err = tx.Exec(q.ctx, `UPDATE party_aliases SET status = 'approved', decided_by = $2, decided_at = now(), version = version + 1 WHERE id = $1`, aid, q.p.UserID)
			if err != nil {
				return err
			}
			details["to"] = "approved"
		case "reject":
			if _, err := tx.Exec(q.ctx, `UPDATE party_aliases SET status = 'rejected', decided_by = $2, decided_at = now(), rejection_reason = $3, version = version + 1 WHERE id = $1`, aid, q.p.UserID, reason); err != nil {
				return err
			}
			details["to"], details["reason"] = "rejected", reason
		case "retire":
			if _, err := tx.Exec(q.ctx, `UPDATE party_aliases SET status = 'retired', retired_by = $2, retired_at = now(), version = version + 1 WHERE id = $1`, aid, q.p.UserID); err != nil {
				return err
			}
			details["to"], details["reason"] = "retired", reason
		}
		q.auditAlias(tx, a, map[string]string{"approve": "approved", "reject": "rejected", "retire": "retired"}[what], details)
		out, err = getAlias(q, tx, id, aid, false)
		return err
	})
	var ac aliasConflict
	if errors.As(err, &ac) {
		httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile", "Someone else changed this alias after you opened it. Check how it is now.", ac.now)
		return
	}
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// aliasHistory lists the audit entries of one alias the company may see.
func (h *Handler) aliasHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := partyID(r)
	aid, err := uuid.Parse(chi.URLParam(r, "aliasID"))
	if !ok || err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This alias was not found.")
		return
	}
	q := begin(r)
	var list []historyRow
	err = h.tx(q, func(tx pgx.Tx) error {
		a, err := getAlias(q, tx, id, aid, false)
		if err != nil {
			return err
		}
		where, args := `l.entity = 'party_alias' AND l.entity_id = $1 AND l.company_id = $2`, []any{aid.String(), q.company}
		if a.Scope == "group" {
			where = `l.entity = 'party' AND l.entity_id = $1 AND l.action LIKE 'master.party\_alias\_%' AND l.details->>'aliasId' = $2
			   AND l.company_id IN (SELECT id FROM companies WHERE group_id = $3)`
			args = []any{id.String(), aid.String(), q.group}
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.at, l.action, l.details, u.full_name, c.short_name
			  FROM audit_log l
			  LEFT JOIN users u     ON u.id = l.user_id
			  LEFT JOIN companies c ON c.id = l.company_id
			 WHERE `+where+` ORDER BY l.id DESC LIMIT 100`, args...)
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
		replyParty(w, r, err)
		return
	}
	if list == nil {
		list = []historyRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
}
