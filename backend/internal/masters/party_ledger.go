// PARTY-04: one party ledger across the group (Rajan, 21 December 2026: "consolidated ledger with
// company-wise breakup", "Company Short Code before each transaction", "no auto netting"). Every
// posted journal line of every linked customer or supplier account, in date order, each line led by
// its company's short code. Each company and role keeps its own opening, running and closing balance;
// nothing is set off across companies. Only companies whose ledgers the user may read for the whole
// company are included; the others are counted.

package masters

import (
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// partyLedgerLimit bounds the lines of one answer; a longer period is shown in parts.
const partyLedgerLimit = 1000

// ledgerAccount is one linked account's own ledger in its company for the period.
type ledgerAccount struct {
	CompanyCode string `json:"companyCode"`
	CompanyName string `json:"companyName"`
	Role        string `json:"role"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	Opening     string `json:"opening"`
	Debit       string `json:"debit"`
	Credit      string `json:"credit"`
	Closing     string `json:"closing"`
}

// ledgerLine is one posted line, led by its company's short code. Balance is the running balance of
// that company's account alone.
type ledgerLine struct {
	Date        string `json:"date"`
	CompanyCode string `json:"companyCode"`
	Role        string `json:"role"`
	Account     string `json:"account"`
	Number      string `json:"number"`
	Source      string `json:"source"`
	Narration   string `json:"narration"`
	Debit       string `json:"debit"`
	Credit      string `json:"credit"`
	Balance     string `json:"balance"`
}

// ledgerPeriod reads from and to; the default is the financial year so far (April to today, IST).
func ledgerPeriod(r *http.Request) (from, to time.Time, bad map[string]string) {
	today := todayIST()
	fy := today.Year()
	if today.Month() < time.April {
		fy--
	}
	from, to = time.Date(fy, time.April, 1, 0, 0, 0, 0, time.UTC), today
	bad = map[string]string{}
	for key, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if v := r.URL.Query().Get(key); v != "" {
			t, err := time.Parse(tax.DateLayout, v)
			if err != nil {
				bad[key] = "Use a date like 2026-04-01."
				continue
			}
			*dst = t
		}
	}
	if len(bad) == 0 && from.After(to) {
		bad["to"] = "The end date is before the start date."
	}
	if len(bad) == 0 && to.Sub(from) > 3*366*24*time.Hour {
		bad["from"] = "Choose up to three years at a time."
	}
	return from, to, bad
}

func (h *Handler) partyLedger(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	from, to, bad := ledgerPeriod(r)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	q := begin(r)
	companies, err := h.partyCompanies(q, pid)
	if err != nil {
		replyParty(w, r, err)
		return
	}
	allowed, hidden := h.ledgerCompanies(q, companies, false)
	accounts, lines, truncated, err := h.readPartyLedger(q, allowed, pid, from, to, partyLedgerLimit)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"from": from.Format(tax.DateLayout), "to": to.Format(tax.DateLayout),
		"accounts": accounts, "lines": lines, "truncated": truncated, "hiddenCompanies": hidden})
}

// readPartyLedger reads the party's accounts and posted lines in the companies given, up to limit lines.
func (h *Handler) readPartyLedger(q *req, allowed []uuid.UUID, pid uuid.UUID, from, to time.Time, limit int) (accounts []ledgerAccount, lines []ledgerLine, truncated bool, err error) {
	accounts, lines = []ledgerAccount{}, []ledgerLine{}
	if len(allowed) == 0 {
		return accounts, lines, false, nil
	}
	err = db.InCompanyTx(q.ctx, h.pool, q.p.UserID, allowed, nil, func(tx pgx.Tx) error {
		const accts = `WITH accts AS (
			  SELECT company_id, 'customer'::text AS role, id, code, name FROM customers WHERE party_id = $1
			  UNION ALL
			  SELECT company_id, 'supplier'::text, id, code, name FROM suppliers WHERE party_id = $1),
			posted AS (
			  SELECT l.company_id, l.party_type, l.party_id, e.entry_date, e.posted_at, e.created_at, e.id AS entry_id, l.line_no,
			         COALESCE(e.entry_no, '') AS entry_no, e.source, e.narration, (l.debit * 100)::bigint AS dr, (l.credit * 100)::bigint AS cr
			    FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
			   WHERE e.status <> 'draft' AND e.deleted_at IS NULL AND l.party_id IS NOT NULL)`
		rows, err := tx.Query(q.ctx, accts+`
			SELECT c.code, c.short_name, a.role, a.code, a.name,
			       COALESCE(sum(p.dr - p.cr) FILTER (WHERE p.entry_date < $2), 0)::bigint,
			       COALESCE(sum(p.dr) FILTER (WHERE p.entry_date BETWEEN $2 AND $3), 0)::bigint,
			       COALESCE(sum(p.cr) FILTER (WHERE p.entry_date BETWEEN $2 AND $3), 0)::bigint
			  FROM accts a JOIN companies c ON c.id = a.company_id
			  LEFT JOIN posted p ON p.company_id = a.company_id AND p.party_type = a.role AND p.party_id = a.id AND p.entry_date <= $3
			 GROUP BY c.code, c.short_name, a.role, a.code, a.name
			 ORDER BY c.code, a.role, a.code`, pid, from, to)
		if err != nil {
			return err
		}
		opening := map[string]int64{}
		for rows.Next() {
			var x ledgerAccount
			var op, dr, cr int64
			if err := rows.Scan(&x.CompanyCode, &x.CompanyName, &x.Role, &x.Code, &x.Name, &op, &dr, &cr); err != nil {
				rows.Close()
				return err
			}
			opening[x.CompanyCode+"/"+x.Role+"/"+x.Code] = op
			x.Opening, x.Debit, x.Credit, x.Closing = tax.Money(op), tax.Money(dr), tax.Money(cr), tax.Money(op+dr-cr)
			accounts = append(accounts, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, accts+`
			SELECT to_char(p.entry_date, 'YYYY-MM-DD'), c.code, a.role, a.code, p.entry_no, p.source, p.narration, p.dr, p.cr
			  FROM accts a JOIN companies c ON c.id = a.company_id
			  JOIN posted p ON p.company_id = a.company_id AND p.party_type = a.role AND p.party_id = a.id
			 WHERE p.entry_date BETWEEN $2 AND $3
			 ORDER BY p.entry_date, c.code, p.posted_at, p.created_at, p.entry_id, p.line_no
			 LIMIT `+fmt.Sprint(limit+1), pid, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		running := opening
		for rows.Next() {
			var x ledgerLine
			var dr, cr int64
			if err := rows.Scan(&x.Date, &x.CompanyCode, &x.Role, &x.Account, &x.Number, &x.Source, &x.Narration, &dr, &cr); err != nil {
				return err
			}
			if len(lines) == limit {
				truncated = true
				break
			}
			key := x.CompanyCode + "/" + x.Role + "/" + x.Account
			running[key] += dr - cr
			x.Debit, x.Credit, x.Balance = tax.Money(dr), tax.Money(cr), tax.Money(running[key])
			lines = append(lines, x)
		}
		return rows.Err()
	})
	return accounts, lines, truncated, err
}
