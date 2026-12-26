package finance

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/exportcap"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Bank reconciliation matches a bank account's lines in the books with the bank's statement. Each
// line is marked cleared on the day the bank shows it. As of a statement date, the books' balance
// less the receipts the bank has not shown yet, plus the payments it has not shown yet, is what
// the statement should say; the difference is what is still to be found.
//
// Reconciliation needs the bank right across the whole company: a statement covers the account,
// not one branch. Account owner and the operator list are checked separately.
// An entry cancelled before the bank saw it, and its reversal, are left out together: they cancel
// out in the books and never reach the statement.

const resBank = "finance.bank"

// companyWide refuses a user whose right covers only some branches: they would see part of the account.
func companyWide(q *req, a authz.Action) error {
	if all, _ := q.perms.Branches(resBank, a); !all {
		return forbidden("Bank reconciliation covers every branch's entries in an account, so it needs the right for the whole company, not only some branches.")
	}
	return nil
}

type bankAccount struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
}

type bankLine struct {
	EntryID    uuid.UUID  `json:"entryId"`
	LineNo     int        `json:"lineNo"`
	Date       string     `json:"date"`
	Number     *string    `json:"number"`
	Source     string     `json:"source"`
	SourceID   *uuid.UUID `json:"sourceId"`
	Narration  string     `json:"narration"`
	Party      string     `json:"party"`
	Instrument string     `json:"instrument"` // cheque number or UTR of a receipt or payment
	Branch     string     `json:"branch"`
	Debit      string     `json:"debit"`  // into the account: a receipt
	Credit     string     `json:"credit"` // out of the account: a payment
	ClearedOn  *string    `json:"clearedOn"`
	Reversal   bool       `json:"reversal"`
	Cancelled  bool       `json:"cancelled"`
}

type bankSummary struct {
	BookBalance        string `json:"bookBalance"`
	UnclearedReceipts  string `json:"unclearedReceipts"`
	UnclearedPayments  string `json:"unclearedPayments"`
	BankBalance        string `json:"bankBalance"` // what the statement should show
	UnclearedReceiptsN int    `json:"unclearedReceiptsCount"`
	UnclearedPaymentsN int    `json:"unclearedPaymentsCount"`
	book, ur, up       int64
}

type reconciliation struct {
	ID                uuid.UUID `json:"id"`
	StatementDate     string    `json:"statementDate"`
	StatementBalance  string    `json:"statementBalance"`
	BookBalance       string    `json:"bookBalance"`
	UnclearedReceipts string    `json:"unclearedReceipts"`
	UnclearedPayments string    `json:"unclearedPayments"`
	Difference        string    `json:"difference"`
	CreatedBy         string    `json:"createdBy"`
	CreatedAt         time.Time `json:"createdAt"`
}

// bankLinesAt lists the account's lines with their clearance as they stood on a date; $1 is the
// account and asOf the SQL for that date. A cancelled entry and its reversal are hidden together
// once the reversal is dated on or before that day and neither was cleared by then: they cancel
// out in the books and never reach the statement. Before the reversal's own date (a bounced
// cheque reverses on the bounce date) the original is an ordinary uncleared line, so a statement
// date before the bounce reads the same as it did before the bounce was recorded. A clearance
// dated after the statement date changes nothing for that date.
func bankLinesAt(asOf string) string {
	return `
	WITH ln AS (
		SELECT l.entry_id, l.line_no, e.entry_date, e.entry_no, CASE e.voucher_type WHEN 'CT' THEN 'contra' WHEN 'RF' THEN 'refund' ELSE e.source END AS source, e.source_id, e.narration, l.branch_id,
		       COALESCE(c.name, s.name, '') AS party, l.debit, l.credit, k.cleared_on,
		       e.reversal_of IS NOT NULL AS reversal, e.status = 'cancelled' AS cancelled,
		       CASE WHEN e.status = 'cancelled' OR e.reversal_of IS NOT NULL THEN COALESCE(e.reversal_of, e.id) END AS pair
		  FROM journal_lines l
		  JOIN journal_entries e ON e.id = l.entry_id
		  LEFT JOIN bank_clearances k ON k.entry_id = l.entry_id AND k.line_no = l.line_no
		  LEFT JOIN customers c ON l.party_type = 'customer' AND c.id = l.party_id
		  LEFT JOIN suppliers s ON l.party_type = 'supplier' AND s.id = l.party_id
		 WHERE l.account_id = $1 AND e.status <> 'draft' AND e.deleted_at IS NULL
	), shown AS (
		SELECT ln.entry_id, ln.line_no, ln.entry_date, ln.entry_no, ln.source, ln.source_id, ln.narration, ln.branch_id, ln.party,
		       ln.debit, ln.credit, ln.cleared_on, ln.reversal,
		       ln.cancelled AND EXISTS (SELECT 1 FROM ln x WHERE x.pair = ln.pair AND x.reversal AND x.entry_date <= ` + asOf + `) AS cancelled,
		       ln.pair
		  FROM ln
		 WHERE ln.pair IS NULL
		    OR NOT EXISTS (SELECT 1 FROM ln x WHERE x.pair = ln.pair AND x.reversal AND x.entry_date <= ` + asOf + `)
		    OR EXISTS (SELECT 1 FROM ln x WHERE x.pair = ln.pair AND x.cleared_on <= ` + asOf + `)
	)`
}

func (h *Handler) bankAccounts(q *req, tx pgx.Tx) ([]bankAccount, error) {
	if err := ensureChart(q, tx); err != nil {
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `SELECT id, code, name FROM accounts
		WHERE group_code = 'cash_bank' AND system_key IS DISTINCT FROM $1 AND (is_active OR EXISTS (SELECT 1 FROM journal_lines l WHERE l.account_id = accounts.id))
		ORDER BY (system_key IS NOT DISTINCT FROM $2) DESC, code`, ledger.KeyCash, ledger.KeyBank)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[bankAccount])
	if err != nil {
		return nil, err
	}
	out := []bankAccount{}
	for _, a := range all {
		ok, err := h.operableAccount(q, tx, a.ID, uuid.Nil)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, a)
		}
	}
	return out, nil
}

// bankSummaryAt works out the reconciliation of an account as of a date.
func bankSummaryAt(q *req, tx pgx.Tx, account uuid.UUID, asOf time.Time) (bankSummary, error) {
	var s bankSummary
	err := tx.QueryRow(q.ctx, bankLinesAt("$2::date")+`
		SELECT COALESCE((SELECT (sum(debit - credit) * 100)::bigint FROM ln WHERE entry_date <= $2), 0),
		       COALESCE((sum(debit) FILTER (WHERE debit > 0) * 100)::bigint, 0), count(*) FILTER (WHERE debit > 0),
		       COALESCE((sum(credit) FILTER (WHERE credit > 0) * 100)::bigint, 0), count(*) FILTER (WHERE credit > 0)
		  FROM shown WHERE entry_date <= $2 AND (cleared_on IS NULL OR cleared_on > $2)`, account, asOf).
		Scan(&s.book, &s.ur, &s.UnclearedReceiptsN, &s.up, &s.UnclearedPaymentsN)
	s.BookBalance, s.UnclearedReceipts, s.UnclearedPayments = tax.Money(s.book), tax.Money(s.ur), tax.Money(s.up)
	s.BankBalance = tax.Money(s.book - s.ur + s.up)
	return s, err
}

const maxBankLines = 2000

// bank reads the reconciliation screen: ?account, asOf (the statement date), show = uncleared |
// cleared, from (for cleared: the first clearing date shown).
func (h *Handler) bank(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	if err := companyWide(q, authz.View); err != nil {
		fail(w, r, err)
		return
	}
	v := r.URL.Query()
	bad := map[string]string{}
	today := tax.Today()
	asOf := dateParam(r, "asOf", today, bad)
	show := v.Get("show")
	if show != "cleared" {
		show = "uncleared"
	}
	from := dateParam(r, "from", time.Date(asOf.Year(), asOf.Month(), 1, 0, 0, 0, 0, time.UTC), bad)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var accounts []bankAccount
	var chosen *bankAccount
	var summary bankSummary
	lines := []bankLine{}
	history := []reconciliation{}
	truncated := false
	err := h.tx(q, resBank, authz.View, func(tx pgx.Tx) (err error) {
		if accounts, err = h.bankAccounts(q, tx); err != nil {
			return err
		}
		want, _ := uuid.Parse(v.Get("account"))
		for i := range accounts {
			if accounts[i].ID == want || (want == uuid.Nil && chosen == nil) {
				chosen = &accounts[i]
			}
		}
		if chosen != nil {
			if err := h.checkBankUse(q, tx, chosen.ID, uuid.Nil); err != nil {
				return err
			}
		}
		if chosen == nil {
			if want != uuid.Nil {
				return invalid(map[string]string{"account": "Choose a bank account of this company."})
			}
			return nil
		}
		if summary, err = bankSummaryAt(q, tx, chosen.ID, asOf); err != nil {
			return err
		}
		where, args := `entry_date <= $2 AND (cleared_on IS NULL OR cleared_on > $2)`, []any{chosen.ID, asOf, ledger.SourcePayment}
		if show == "cleared" {
			where, args = `cleared_on BETWEEN $4 AND $2`, append(args, from)
		}
		rows, err := tx.Query(q.ctx, bankLinesAt("$2::date")+`
			SELECT shown.entry_id, shown.line_no, to_char(entry_date, 'YYYY-MM-DD'), entry_no, shown.source, shown.source_id, shown.narration, COALESCE(NULLIF(party, ''), p.party_name, ''),
			       COALESCE(p.instrument_no, ''), COALESCE(b.name, 'Company common'), debit::text, credit::text, to_char(cleared_on, 'YYYY-MM-DD'), reversal, cancelled
			  FROM shown
			  LEFT JOIN branches b ON b.id = shown.branch_id
			  LEFT JOIN payments p ON shown.source = $3 AND p.id = shown.source_id
			 WHERE `+where+`
			 ORDER BY entry_date, entry_no NULLS LAST, shown.line_no LIMIT `+strconv.Itoa(maxBankLines+1), args...)
		if err != nil {
			return err
		}
		if lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[bankLine]); err != nil {
			return err
		}
		if len(lines) > maxBankLines {
			lines, truncated = lines[:maxBankLines], true
		}
		rows, err = tx.Query(q.ctx, `
			SELECT r.id, to_char(r.statement_date, 'YYYY-MM-DD'), r.statement_balance::text, r.book_balance::text,
			       r.uncleared_receipts::text, r.uncleared_payments::text,
			       (r.statement_balance - (r.book_balance - r.uncleared_receipts + r.uncleared_payments))::text, u.full_name, r.created_at
			  FROM bank_reconciliations r JOIN users u ON u.id = r.created_by
			 WHERE r.account_id = $1 ORDER BY r.statement_date DESC LIMIT 24`, chosen.ID)
		if err != nil {
			return err
		}
		history, err = pgx.CollectRows(rows, pgx.RowToStructByPos[reconciliation])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	edit := companyWide(q, authz.Edit) == nil
	httpx.JSON(w, http.StatusOK, map[string]any{
		"accounts": accounts, "account": chosen, "asOf": asOf.Format(tax.DateLayout), "from": from.Format(tax.DateLayout), "show": show,
		"today": today.Format(tax.DateLayout), "summary": summary, "lines": lines, "truncated": truncated, "history": history,
		"can": map[string]bool{
			"clear": edit, "save": companyWide(q, authz.Create) == nil, "download": companyWide(q, authz.Download) == nil,
			"journal": anywhere(q.scope, resJournal, authz.Read),
			"import":  edit && companyWide(q, authz.Import) == nil,
		},
	})
}

// clearBankLines marks lines cleared on the day the bank shows them, or takes the mark off.
func (h *Handler) clearBankLines(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccountID uuid.UUID `json:"accountId"`
		Lines     []struct {
			EntryID   uuid.UUID `json:"entryId"`
			LineNo    int       `json:"lineNo"`
			ClearedOn *string   `json:"clearedOn"` // null: not cleared
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Lines) == 0 || len(in.Lines) > 500 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"lines": "Mark between 1 and 500 lines at a time."})
		return
	}
	q := begin(r)
	if err := companyWide(q, authz.Edit); err != nil {
		fail(w, r, err)
		return
	}
	today := tax.Today()
	cleared, uncleared := 0, 0
	err := h.tx(q, resBank, authz.Edit, func(tx pgx.Tx) error {
		if err := h.checkBankUse(q, tx, in.AccountID, uuid.Nil); err != nil {
			return err
		}
		bad := map[string]string{}
		for i, l := range in.Lines {
			key := fmt.Sprintf("lines.%d.clearedOn", i)
			var entryDate time.Time
			err := tx.QueryRow(q.ctx, `
				SELECT e.entry_date FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
				 WHERE l.entry_id = $1 AND l.line_no = $2 AND l.account_id = $3 AND e.status <> 'draft' AND e.deleted_at IS NULL`,
				l.EntryID, l.LineNo, in.AccountID).Scan(&entryDate)
			if errors.Is(err, pgx.ErrNoRows) {
				bad[key] = "This line is not in the account's books."
				continue
			} else if err != nil {
				return err
			}
			if l.ClearedOn == nil {
				if _, err := tx.Exec(q.ctx, `DELETE FROM bank_clearances WHERE entry_id = $1 AND line_no = $2`, l.EntryID, l.LineNo); err != nil {
					return err
				}
				uncleared++
				continue
			}
			d, err := time.Parse(tax.DateLayout, *l.ClearedOn)
			switch {
			case err != nil:
				bad[key] = "Use a date like 2026-04-01."
				continue
			case d.Before(entryDate):
				bad[key] = fmt.Sprintf("The bank cannot show it before %s, the day it was booked.", entryDate.Format("2 Jan 2006"))
				continue
			case d.After(today):
				bad[key] = "Use a date that has passed."
				continue
			}
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO bank_clearances (entry_id, line_no, company_id, account_id, cleared_on, cleared_by)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (entry_id, line_no) DO UPDATE SET cleared_on = EXCLUDED.cleared_on, cleared_by = EXCLUDED.cleared_by, cleared_at = now()`,
				l.EntryID, l.LineNo, q.company, in.AccountID, d, q.p.UserID); err != nil {
				return err
			}
			cleared++
		}
		if len(bad) > 0 {
			return invalid(bad)
		}
		q.audit(tx, "finance.bank_cleared", "account", in.AccountID.String(), map[string]any{"cleared": cleared, "uncleared": uncleared})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"cleared": cleared, "uncleared": uncleared})
}

// saveReconciliation records the statement balance on a date with the books' figures then, so
// the reconciliation can be shown later even if lines are cleared afterwards. A second save for
// the same date replaces the first.
func (h *Handler) saveReconciliation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccountID        uuid.UUID `json:"accountId"`
		StatementDate    string    `json:"statementDate"`
		StatementBalance tax.Dec   `json:"statementBalance"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	d, err := time.Parse(tax.DateLayout, in.StatementDate)
	if err != nil {
		bad["statementDate"] = "Enter the date of the statement."
	} else if d.After(tax.Today()) {
		bad["statementDate"] = "Use a date that has passed."
	}
	bal, err := tax.ParseFixed(string(in.StatementBalance), tax.ScaleMoney)
	if err != nil || string(in.StatementBalance) == "" {
		bad["statementBalance"] = "Enter the closing balance on the statement, in rupees. Use a minus sign for an overdraft."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	q := begin(r)
	if err := companyWide(q, authz.Create); err != nil {
		fail(w, r, err)
		return
	}
	var out reconciliation
	err = h.tx(q, resBank, authz.Create, func(tx pgx.Tx) error {
		var name string
		var group string
		err := tx.QueryRow(q.ctx, `SELECT code || ' ' || name, group_code FROM accounts WHERE id = $1`, in.AccountID).Scan(&name, &group)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && group != "cash_bank") {
			return invalid(map[string]string{"accountId": "Choose a bank account of this company."})
		} else if err != nil {
			return err
		}
		if err := h.checkBankUse(q, tx, in.AccountID, uuid.Nil); err != nil {
			return err
		}
		s, err := bankSummaryAt(q, tx, in.AccountID, d)
		if err != nil {
			return err
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `
			INSERT INTO bank_reconciliations (id, company_id, account_id, statement_date, statement_balance, book_balance,
			                                  uncleared_receipts, uncleared_payments, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, $8::numeric, $9)
			ON CONFLICT (account_id, statement_date) DO UPDATE SET statement_balance = EXCLUDED.statement_balance,
			       book_balance = EXCLUDED.book_balance, uncleared_receipts = EXCLUDED.uncleared_receipts,
			       uncleared_payments = EXCLUDED.uncleared_payments, created_by = EXCLUDED.created_by, created_at = now()
			RETURNING id, created_at, (SELECT full_name FROM users WHERE id = $9)`, id, q.company, in.AccountID, d, tax.Money(bal),
			s.BookBalance, s.UnclearedReceipts, s.UnclearedPayments, q.p.UserID).Scan(&out.ID, &out.CreatedAt, &out.CreatedBy); err != nil {
			return err
		}
		diff := bal - (s.book - s.ur + s.up)
		out.StatementDate, out.StatementBalance, out.BookBalance = d.Format(tax.DateLayout), tax.Money(bal), s.BookBalance
		out.UnclearedReceipts, out.UnclearedPayments, out.Difference = s.UnclearedReceipts, s.UnclearedPayments, tax.Money(diff)
		q.audit(tx, "finance.bank_reconciled", "account", in.AccountID.String(), map[string]any{"account": name,
			"statementDate": out.StatementDate, "statementBalance": out.StatementBalance, "difference": out.Difference})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// exportBank writes the reconciliation statement as of a date: the summary, then the lines the
// bank had not shown by then.
func (h *Handler) exportBank(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	if err := companyWide(q, authz.Download); err != nil {
		fail(w, r, err)
		return
	}
	bad := map[string]string{}
	asOf := dateParam(r, "asOf", tax.Today(), bad)
	account, err := uuid.Parse(r.URL.Query().Get("account"))
	if err != nil {
		bad["account"] = "Choose a bank account."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	var code string
	err = h.tx(q, resBank, authz.Download, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(q.ctx, `SELECT code, name FROM accounts WHERE id = $1 AND group_code = 'cash_bank'`, account).Scan(&code, &name); err != nil {
			return err
		}
		s, err := bankSummaryAt(q, tx, account, asOf)
		if err != nil {
			return err
		}
		_ = cw.Write([]string{"Bank reconciliation statement", tax.SafeCell(code + " " + name), "as of " + asOf.Format(tax.DateLayout)})
		_ = cw.Write([]string{"Balance as per books", s.BookBalance})
		_ = cw.Write([]string{"Less: receipts not yet shown by the bank", s.UnclearedReceipts})
		_ = cw.Write([]string{"Add: payments not yet shown by the bank", s.UnclearedPayments})
		_ = cw.Write([]string{"Balance the statement should show", s.BankBalance})
		_ = cw.Write(nil)
		_ = cw.Write([]string{"Date", "Number", "Type", "Party", "Cheque or UTR", "Branch", "Narration", "Receipt", "Payment", "Cleared on"})
		rows, err := tx.Query(q.ctx, bankLinesAt("$2::date")+`
			SELECT to_char(entry_date, 'YYYY-MM-DD'), COALESCE(entry_no, ''), shown.source, COALESCE(NULLIF(party, ''), p.party_name, ''),
			       COALESCE(p.instrument_no, ''), COALESCE(b.name, 'Company common'), shown.narration,
			       debit::text, credit::text, COALESCE(to_char(cleared_on, 'YYYY-MM-DD'), '')
			  FROM shown LEFT JOIN branches b ON b.id = shown.branch_id
			  LEFT JOIN payments p ON shown.source = $3 AND p.id = shown.source_id
			 WHERE entry_date <= $2 AND (cleared_on IS NULL OR cleared_on > $2)
			 ORDER BY entry_date, entry_no LIMIT `+strconv.Itoa(exportLimit+1), account, asOf, ledger.SourcePayment)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var date, num, source, party, inst, branch, narr, dr, cr, cl string
			if err := rows.Scan(&date, &num, &source, &party, &inst, &branch, &narr, &dr, &cr, &cl); err != nil {
				return err
			}
			n++
			if n > exportLimit {
				return exportcap.ErrTooLarge
			}
			_ = cw.Write([]string{date, num, sourceLabels[source], tax.SafeCell(party), tax.SafeCell(inst), branch, tax.SafeCell(narr),
				blankZero(dr), blankZero(cr), cl})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		q.audit(tx, "finance.bank_exported", "account", account.String(), map[string]any{"asOf": asOf.Format(tax.DateLayout)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("bank-reconciliation-%s-%s.csv", code, asOf.Format("20060102")), buf.Bytes())
}
