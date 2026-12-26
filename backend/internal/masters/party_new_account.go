// PARTY-05: making a company's own customer or supplier account from a group party. The account
// takes the party's legal name and one of its active GST registrations (GSTIN and state), and is
// linked to the party at once. Its code, credit days and every later change stay with the company,
// under the sales and purchase rules. A company already holding an account with that GSTIN links it
// instead (PARTY-02); nothing is made twice.

package masters

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

func (h *Handler) newPartyAccount(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	var in struct {
		Role       string    `json:"role"`
		GSTINID    uuid.UUID `json:"gstinId"`
		CreditDays *int      `json:"creditDays"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	ro, ok := roleOf(w, in.Role)
	if !ok {
		return
	}
	days := 30
	if in.CreditDays != nil {
		days = *in.CreditDays
	}
	if days < 0 || days > 365 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"creditDays": "Use 0 to 365 days."})
		return
	}
	q := begin(r)
	if !q.perms.Can(ro.resource, authz.Create) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", fmt.Sprintf("Making a %s needs the right to add this company's %ss.", ro.label, ro.label))
		return
	}
	var out map[string]any
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getParty(q, tx, pid, true)
		if err != nil {
			return err
		}
		if !p.Active || p.Approval != "approved" {
			return fieldErrors{"partyId": fmt.Sprintf("%s is not an approved, active party.", p.Code)}
		}
		var gstin, state string
		today := todayIST()
		for _, g := range p.GSTINs {
			if g.ID == in.GSTINID && g.effectiveOn(today) {
				gstin, state = g.GSTIN, g.StateCode
			}
		}
		if gstin == "" {
			return fieldErrors{"gstinId": fmt.Sprintf("Choose a registration of %s that is in effect today: active, already valid and not cancelled.", p.Code)}
		}
		var other string
		err = tx.QueryRow(q.ctx, `SELECT code FROM `+ro.table+` WHERE company_id = $1 AND upper(gstin) = $2 ORDER BY code LIMIT 1`, q.company, gstin).Scan(&other)
		if err == nil {
			return fieldErrors{"gstinId": fmt.Sprintf("This company already has %s %s with GSTIN %s. Link that %s instead.", ro.label, other, gstin, ro.label)}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, ro.nextCode, q.company).Scan(&n); err != nil {
			return err
		}
		code := fmt.Sprintf("%s%04d", ro.prefix, n)
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		args := []any{id, q.company, code, p.LegalName, gstin, state, days, q.p.UserID, pid}
		if ro.name == "supplier" {
			args = append(args, p.PAN)
		}
		if _, err := tx.Exec(q.ctx, ro.insert, args...); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return fieldErrors{"gstinId": fmt.Sprintf("Another %s took code %s just now. Try again.", ro.label, code)}
			}
			return err
		}
		details := map[string]any{"code": p.Code, ro.name: map[string]any{"id": id, "code": code, "gstin": gstin}, "match": "made"}
		q.auditParty(tx, ro.name+"_made", pid.String(), details)
		audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: ro.resource + "_created",
			Entity: ro.name, EntityID: id.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(),
			Details: map[string]any{ro.name: p.LegalName, "code": code, "party": p.Code}})
		out = map[string]any{"id": id, "code": code, "role": ro.name, "partyId": pid}
		return nil
	})
	if err != nil {
		replyParty(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}
