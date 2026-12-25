// PARTY-03: the consolidated view of a party's balances, company by company (Rajan, 21 December
// 2026: "consolidated ledger with company-wise breakup", "no auto netting"). Each linked customer or
// supplier account keeps its own balance in its own company; this view only adds them up beside each
// other. A receivable in one company and a payable in another are shown separately and never set off.
// A company's lines are shown only to a user who may read that company's account ledgers for the
// whole company (finance.account READ); the other companies are counted, not shown.

package masters

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

const resLedger = "finance.account"

// partyBalance is one linked account's balance in its company: debit minus credit of its posted
// journal lines. For a customer a positive balance is receivable; for a supplier a negative balance
// is payable.
type partyBalance struct {
	CompanyID   uuid.UUID `json:"companyId"`
	CompanyCode string    `json:"companyCode"`
	CompanyName string    `json:"companyName"`
	Role        string    `json:"role"`
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Balance     string    `json:"balance"`
}

// partyCompanies returns the companies of the group that hold an account of the party (through the
// security definer, which returns codes only), after checking the party is in this group.
func (h *Handler) partyCompanies(q *req, pid uuid.UUID) ([]uuid.UUID, error) {
	var companies []uuid.UUID
	err := h.tx(q, func(tx pgx.Tx) error {
		if _, err := getParty(q, tx, pid, false); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT DISTINCT company_id FROM party02_party_accounts($1, $2)`, q.group, pid)
		if err != nil {
			return err
		}
		companies, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	return companies, err
}

// ledgerCompanies keeps the companies where the user may read account ledgers for the whole company
// (finance.account READ) and counts the others.
// With download, the user must also hold finance.account DOWNLOAD there (exports).
func (h *Handler) ledgerCompanies(q *req, companies []uuid.UUID, download bool) (allowed []uuid.UUID, hidden int) {
	for _, c := range companies {
		ps, err := h.engine.Load(q.ctx, q.p, c)
		if err == nil && ps != nil && ps.Can(resLedger, authz.Read) && (!download || ps.Can(resLedger, authz.Download)) {
			allowed = append(allowed, c)
		} else {
			hidden++
		}
	}
	return allowed, hidden
}

func (h *Handler) partyBalances(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	q := begin(r)
	companies, err := h.partyCompanies(q, pid)
	if err != nil {
		replyParty(w, r, err)
		return
	}
	allowed, hidden := h.ledgerCompanies(q, companies, false)
	list := []partyBalance{}
	if len(allowed) > 0 {
		err = db.InCompanyTx(q.ctx, h.pool, q.p.UserID, allowed, nil, func(tx pgx.Tx) error {
			rows, err := tx.Query(q.ctx, `
				WITH accts AS (
				  SELECT company_id, 'customer'::text AS role, id, code, name FROM customers WHERE party_id = $1
				  UNION ALL
				  SELECT company_id, 'supplier'::text, id, code, name FROM suppliers WHERE party_id = $1)
				SELECT c.id, c.code, c.short_name, a.role, a.id, a.code, a.name,
				       COALESCE(sum(l.debit - l.credit) FILTER (WHERE e.id IS NOT NULL), 0)::numeric(18,2)::text
				  FROM accts a
				  JOIN companies c ON c.id = a.company_id
				  LEFT JOIN journal_lines l ON l.company_id = a.company_id AND l.party_type = a.role AND l.party_id = a.id
				  LEFT JOIN journal_entries e ON e.id = l.entry_id AND e.status <> 'draft' AND e.deleted_at IS NULL
				 GROUP BY c.id, c.code, c.short_name, a.role, a.id, a.code, a.name
				 ORDER BY c.code, a.role, a.code`, pid)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[partyBalance])
			return err
		})
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"balances": list, "hiddenCompanies": hidden})
}
