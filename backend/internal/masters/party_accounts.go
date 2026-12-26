// PARTY-02: customer and supplier roles of a group party. Each company keeps its own customer and
// supplier accounts; a person links one account at a time to the group party. Nothing is linked by a
// name match: an account is offered for a party only through its GSTIN. When the GSTIN is one of the
// party's registrations, a person with the right to edit the account links it. When the GSTIN only
// carries the party's PAN ("PAN-only"), linking also needs a master approver of parties (Rajan,
// 21 December 2026: "Pehle pushti"). Balances, documents and postings are not touched.

package masters

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

const (
	resCustomer = "sales.customer"
	resSupplier = "purchase.supplier"
)

// accountRole is one of the two account kinds a party can hold in a company.
type accountRole struct {
	name, table, resource, label string
	link, unlink                 string // the two writes, spelled out per table
	nextCode, insert             string // PARTY-05: a new account made from a party
	prefix                       string
}

var accountRoles = map[string]accountRole{
	"customer": {"customer", "customers", resCustomer, "customer",
		`UPDATE customers SET party_id = $2, updated_by = $3, updated_at = now() WHERE id = $1`,
		`UPDATE customers SET party_id = NULL, updated_by = $2, updated_at = now() WHERE id = $1`,
		`SELECT COALESCE(max(substring(code FROM 2)::int), 0) + 1 FROM customers WHERE company_id = $1 AND code ~ '^C[0-9]{1,9}$'`,
		`INSERT INTO customers (id, company_id, code, name, gstin, state_code, credit_days, created_by, party_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, "C"},
	"supplier": {"supplier", "suppliers", resSupplier, "supplier",
		`UPDATE suppliers SET party_id = $2, updated_by = $3, updated_at = now() WHERE id = $1`,
		`UPDATE suppliers SET party_id = NULL, updated_by = $2, updated_at = now() WHERE id = $1`,
		`SELECT COALESCE(max(substring(code FROM 2)::int), 0) + 1 FROM suppliers WHERE company_id = $1 AND code ~ '^S[0-9]{1,9}$'`,
		`INSERT INTO suppliers (id, company_id, code, name, gstin, state_code, credit_days, created_by, party_id, pan)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, "S"},
}

func roleOf(w http.ResponseWriter, s string) (accountRole, bool) {
	ro, ok := accountRoles[s]
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "bad_role", "Choose customer or supplier.")
	}
	return ro, ok
}

// accountCandidate is a party an account could be linked to. Match is "gstin" when the account's
// GSTIN is an active registration of the party, "pan" when it only carries the party's PAN.
type accountCandidate struct {
	ID    uuid.UUID `json:"id"`
	Code  string    `json:"code"`
	Name  string    `json:"name"`
	Match string    `json:"match"`
}

type reviewAccount struct {
	ID        uuid.UUID         `json:"id"`
	Code      string            `json:"code"`
	Name      string            `json:"name"`
	GSTIN     string            `json:"gstin"`
	Candidate *accountCandidate `json:"candidate"`
}

// accountReview lists this company's active, unlinked accounts of one role that have a GSTIN, each
// with the approved, active party it could be linked to (at most one, since a PAN belongs to one
// party of the group).
func (h *Handler) accountReview(w http.ResponseWriter, r *http.Request) {
	ro, ok := roleOf(w, r.URL.Query().Get("role"))
	if !ok {
		return
	}
	q := begin(r)
	if !q.perms.Can(ro.resource, authz.View) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", fmt.Sprintf("Linking %ss needs the right to view this company's %ss.", ro.label, ro.label))
		return
	}
	search, ok := searchTerm(r.URL.Query().Get("q"))
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "bad_search", fmt.Sprintf("Search with up to %d characters of text.", MaxSearch))
		return
	}
	var list []reviewAccount
	var total int
	var canConfirm bool
	err := h.tx(q, func(tx pgx.Tx) error {
		where := ` FROM ` + ro.table + ` a WHERE a.company_id = $1 AND a.party_id IS NULL AND a.is_active AND a.gstin IS NOT NULL
			AND ($2 = '' OR a.code ILIKE $2 || '%' OR a.name ILIKE '%' || $2 || '%' OR a.gstin ILIKE '%' || $2 || '%')`
		if err := tx.QueryRow(q.ctx, `SELECT count(*)`+where, q.company, search).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT a.id, a.code, a.name, a.gstin,
			(SELECT json_build_object('id', p.id, 'code', p.code, 'name', p.legal_name,
			        'match', CASE WHEN EXISTS (SELECT 1 FROM party_gstins g WHERE g.party_id = p.id AND `+gstinEffectiveSQL+` AND g.gstin = upper(a.gstin))
			                      THEN 'gstin' ELSE 'pan' END)
			   FROM parties p
			  WHERE p.group_id = $3 AND p.is_active AND p.approval_status = 'approved' AND p.pan = upper(substr(a.gstin, 3, 10)))`+
			where+` ORDER BY a.code LIMIT 100`, q.company, search, q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (reviewAccount, error) {
			var x reviewAccount
			err := r.Scan(&x.ID, &x.Code, &x.Name, &x.GSTIN, &x.Candidate)
			return x, err
		})
		if err != nil {
			return err
		}
		canConfirm, err = q.canApproveOn(tx, ResParty)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []reviewAccount{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"accounts": list, "total": total,
		"canLink": q.perms.Can(ro.resource, authz.Edit), "canConfirmPAN": canConfirm})
}

// linkAccount links one of this company's accounts to the party. It changes the company's account,
// so it needs Edit on that account kind in this company. A PAN-only match also needs the right to
// approve parties at the group.
func (h *Handler) linkAccount(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var in struct {
		Role      string    `json:"role"`
		AccountID uuid.UUID `json:"accountId"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	ro, ok := roleOf(w, in.Role)
	if !ok {
		return
	}
	q := begin(r)
	if !q.perms.Can(ro.resource, authz.Edit) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", fmt.Sprintf("Linking a %s changes it, so it needs the right to edit this company's %ss.", ro.label, ro.label))
		return
	}
	var out map[string]any
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getParty(q, tx, pid, true)
		if err != nil {
			return err
		}
		if !p.Active {
			return fieldErrors{"partyId": fmt.Sprintf("%s is inactive.", p.Code)}
		}
		if p.Approval != "approved" {
			return fieldErrors{"partyId": fmt.Sprintf("%s is not approved yet. Only an approved party can take accounts.", p.Code)}
		}
		var code, gstin string
		var linked *uuid.UUID
		err = tx.QueryRow(q.ctx, `SELECT code, COALESCE(upper(gstin), ''), party_id FROM `+ro.table+` WHERE id = $1 AND company_id = $2 FOR UPDATE`,
			in.AccountID, q.company).Scan(&code, &gstin, &linked)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldErrors{"accountId": fmt.Sprintf("Choose a %s of this company.", ro.label)}
		}
		if err != nil {
			return err
		}
		if linked != nil {
			return fieldErrors{"accountId": fmt.Sprintf("%s is already linked to a party.", code)}
		}
		if gstin == "" || p.PAN == nil || gstin[2:12] != *p.PAN {
			return fieldErrors{"accountId": fmt.Sprintf("%s's GSTIN does not carry the PAN of %s, so they are not linked. Nothing is linked by name.", code, p.Code)}
		}
		match := "pan"
		today := todayIST()
		for _, g := range p.GSTINs {
			if g.GSTIN == gstin && g.effectiveOn(today) {
				match = "gstin"
			}
		}
		if match == "pan" {
			ok, err := q.canApproveOn(tx, ResParty)
			if err != nil {
				return err
			}
			if !ok {
				return fieldErrors{"accountId": fmt.Sprintf("%s is not one of the registrations of %s; only its PAN matches. A master approver of parties confirms such a link.", gstin, p.Code)}
			}
		}
		if _, err := tx.Exec(q.ctx, ro.link, in.AccountID, pid, q.p.UserID); err != nil {
			return err
		}
		details := map[string]any{"code": p.Code, ro.name: map[string]any{"id": in.AccountID, "code": code, "gstin": gstin}, "match": match}
		q.auditParty(tx, ro.name+"_linked", pid.String(), details)
		audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: ro.resource + "_linked",
			Entity: ro.name, EntityID: in.AccountID.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
		out = map[string]any{"accountId": in.AccountID, "partyId": pid, "role": ro.name, "match": match}
		return nil
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// unlinkAccount removes a mistaken link. The account keeps every field.
func (h *Handler) unlinkAccount(w http.ResponseWriter, r *http.Request) {
	pid, err1 := uuid.Parse(chi.URLParam(r, "partyID"))
	aid, err2 := uuid.Parse(chi.URLParam(r, "accountID"))
	ro, ok := accountRoles[chi.URLParam(r, "role")]
	if err1 != nil || err2 != nil || !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This link was not found.")
		return
	}
	q := begin(r)
	if !q.perms.Can(ro.resource, authz.Edit) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", fmt.Sprintf("Unlinking a %s changes it, so it needs the right to edit this company's %ss.", ro.label, ro.label))
		return
	}
	err := h.tx(q, func(tx pgx.Tx) error {
		var code, pcode string
		err := tx.QueryRow(q.ctx, `SELECT a.code, p.code FROM `+ro.table+` a JOIN parties p ON p.id = a.party_id
			 WHERE a.id = $1 AND a.company_id = $2 AND a.party_id = $3 FOR UPDATE OF a`, aid, q.company, pid).Scan(&code, &pcode)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, ro.unlink, aid, q.p.UserID); err != nil {
			return err
		}
		details := map[string]any{"code": pcode, ro.name: map[string]any{"id": aid, "code": code}}
		q.auditParty(tx, ro.name+"_unlinked", pid.String(), details)
		audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: ro.resource + "_unlinked",
			Entity: ro.name, EntityID: aid.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", fmt.Sprintf("This %s is not linked to this party.", ro.label))
		return
	}
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// partyAccount is one company account linked to a party, in any company of the group. Only codes,
// names and GSTINs are shown: balances stay with each company.
type partyAccount struct {
	CompanyID   uuid.UUID `json:"companyId"`
	CompanyCode string    `json:"companyCode"`
	CompanyName string    `json:"companyName"`
	Role        string    `json:"role"`
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	GSTIN       *string   `json:"gstin"`
	Active      bool      `json:"active"`
}

// partyAccounts lists the party's roles: its customer and supplier accounts in every company of the
// group. Needs View on parties.
func (h *Handler) partyAccounts(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	q := begin(r)
	if !q.perms.Can(ResParty, authz.View) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Seeing a party's accounts needs the right to view parties.")
		return
	}
	var list []partyAccount
	err = h.tx(q, func(tx pgx.Tx) error {
		if _, err := getParty(q, tx, pid, false); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT company_id, company_code, company_name, role, account_id, code, name, gstin, active
			FROM party02_party_accounts($1, $2)`, q.group, pid)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[partyAccount])
		return err
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	if list == nil {
		list = []partyAccount{}
	}
	roles := map[string]bool{"customer": false, "supplier": false}
	for _, a := range list {
		if a.Active {
			roles[a.Role] = true
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"accounts": list, "customer": roles["customer"], "supplier": roles["supplier"]})
}
