package finance

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/csvimport"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// A bank statement, saved from the bank's site as CSV and put in the template's columns, is matched
// with the account's uncleared lines: a deposit with a receipt of the same amount, a withdrawal with
// a payment, booked on or before the statement date and at most matchDays before it. A line whose
// cheque number or UTR appears in the statement row is preferred, then the nearest date. A row that
// names a cheque or UTR already cleared does not fall back to another line of the same amount.
// Each book line matches one statement row at most. The screen shows the matches first; confirming
// clears the matched lines on the statement dates. Rows that match nothing are listed to look into.

var bankStatementColumns = []string{"Date", "Description", "Reference", "Withdrawal", "Deposit"}

const (
	bankStatementMaxRows = 3000
	matchDays            = 15
)

func (h *Handler) bankStatementTemplate(w http.ResponseWriter, r *http.Request) {
	data := csvimport.Template(bankStatementColumns,
		[]string{"05-11-2026", "NEFT CR ARJUN TRADERS", "UTR SBIN226309912345", "", "59000.00"},
		[]string{"07-11-2026", "CHQ PAID SHREE GANESH STEEL", "000123", "1,18,000.00", ""},
		[]string{"30-11-2026", "BANK CHARGES", "", "236.00", ""})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bank-statement-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

type statementRow struct {
	Row         int        `json:"row"`
	Date        string     `json:"date"`
	Description string     `json:"description"`
	Reference   string     `json:"reference"`
	Withdrawal  string     `json:"withdrawal"`
	Deposit     string     `json:"deposit"`
	Match       *bankMatch `json:"match"`
	Reason      string     `json:"reason,omitempty"` // why nothing matched
	date        time.Time
	amount      int64 // + deposit, - withdrawal
}

type bankMatch struct {
	EntryID    uuid.UUID `json:"entryId"`
	LineNo     int       `json:"lineNo"`
	Date       string    `json:"date"`
	Number     string    `json:"number"`
	Narration  string    `json:"narration"`
	Party      string    `json:"party"`
	Instrument string    `json:"instrument"`
	ByRef      bool      `json:"byReference"`
}

type bookLine struct {
	bankMatch
	date    time.Time
	amount  int64
	used    bool
	cleared bool
}

// moneyCell reads an amount as banks write it: "1,18,000.00", "59000", "₹ 236.00 Dr"; blank is 0.
func moneyCell(s string) (int64, bool) {
	s = strings.TrimSpace(strings.NewReplacer(",", "", "₹", "", "Rs.", "", "INR", "", " ", "").Replace(s))
	s = strings.TrimSuffix(strings.TrimSuffix(strings.ToUpper(s), "DR"), "CR")
	if s == "" || s == "-" {
		return 0, true
	}
	v, err := tax.ParseFixed(s, tax.ScaleMoney)
	return v, err == nil && v >= 0
}

func (h *Handler) importBankStatement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccountID uuid.UUID `json:"accountId"`
		CSV       string    `json:"csv"`
		Commit    bool      `json:"commit"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	for _, a := range []authz.Action{authz.Import, authz.Edit} {
		if err := companyWide(q, a); err != nil {
			fail(w, r, err)
			return
		}
	}
	rows, errs := csvimport.ReadRows(in.CSV, bankStatementColumns, bankStatementMaxRows)
	if rows == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "rows": []statementRow{}})
		return
	}
	today := tax.Today()
	add := func(row int, col, msg string) {
		errs = append(errs, csvimport.Error{Row: row, Column: col, Message: msg})
	}
	stmt := make([]statementRow, 0, len(rows))
	var first time.Time
	for _, row := range rows {
		f := row.Fields
		s := statementRow{Row: row.N, Description: f["Description"], Reference: f["Reference"], Withdrawal: f["Withdrawal"], Deposit: f["Deposit"]}
		d, ok := csvimport.Date(f["Date"])
		if !ok {
			add(row.N, "Date", "Use a date like 05-11-2026 or 2026-11-05.")
		} else {
			s.date, _ = time.Parse(tax.DateLayout, d)
			s.Date = d
			if s.date.After(today) {
				add(row.N, "Date", "The date is in the future.")
			}
			if first.IsZero() || s.date.Before(first) {
				first = s.date
			}
		}
		out, ok1 := moneyCell(f["Withdrawal"])
		dep, ok2 := moneyCell(f["Deposit"])
		switch {
		case !ok1:
			add(row.N, "Withdrawal", "Enter an amount like 1180.00, or leave it blank.")
		case !ok2:
			add(row.N, "Deposit", "Enter an amount like 1180.00, or leave it blank.")
		case (out == 0) == (dep == 0):
			add(row.N, "Deposit", "Give either a withdrawal or a deposit on each row.")
		default:
			s.amount = dep - out
			s.Withdrawal, s.Deposit = "", ""
			if out > 0 {
				s.Withdrawal = tax.Money(out)
			} else {
				s.Deposit = tax.Money(dep)
			}
		}
		stmt = append(stmt, s)
	}
	matched := 0
	err := h.tx(q, resBank, authz.Import, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND company_id = $2 AND group_code = 'cash_bank' AND system_key IS DISTINCT FROM $3)`,
			in.AccountID, q.company, ledger.KeyCash).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return invalid(map[string]string{"accountId": "Choose a bank account of this company."})
		}
		if len(errs) > 0 {
			return errDryRunFinance
		}
		dbRows, err := tx.Query(q.ctx, bankLinesCTE+`
			SELECT shown.entry_id, shown.line_no, to_char(entry_date, 'YYYY-MM-DD'), COALESCE(entry_no, ''), shown.narration,
			       COALESCE(NULLIF(party, ''), p.party_name, ''), COALESCE(p.instrument_no, ''), entry_date, ((debit - credit) * 100)::bigint,
			       cleared_on IS NOT NULL
			  FROM shown LEFT JOIN payments p ON shown.source = $2 AND p.id = shown.source_id
			 WHERE entry_date >= $3::date - $4::int AND debit <> credit`,
			in.AccountID, ledger.SourcePayment, first, matchDays)
		if err != nil {
			return err
		}
		book, err := pgx.CollectRows(dbRows, func(row pgx.CollectableRow) (*bookLine, error) {
			var b bookLine
			err := row.Scan(&b.EntryID, &b.LineNo, &b.Date, &b.Number, &b.Narration, &b.Party, &b.Instrument, &b.date, &b.amount, &b.cleared)
			return &b, err
		})
		if err != nil {
			return err
		}
		// Rows with a reference that names a line's cheque number or UTR go first, so a plain amount
		// match elsewhere cannot take that line.
		order := make([]int, len(stmt))
		for i := range order {
			order[i] = i
		}
		hasRef := func(s statementRow, b *bookLine) bool {
			ins := strings.ToUpper(strings.TrimSpace(b.Instrument))
			if len(ins) < 4 {
				return false
			}
			return strings.Contains(strings.ToUpper(s.Reference+" "+s.Description), ins)
		}
		named := func(s statementRow) bool {
			for _, b := range book {
				if hasRef(s, b) && b.amount == s.amount && !b.date.After(s.date) && s.date.Sub(b.date) <= matchDays*24*time.Hour {
					return true
				}
			}
			return false
		}
		for pass := 0; pass < 2; pass++ {
			for _, i := range order {
				s := &stmt[i]
				if s.Match != nil || s.Reason != "" {
					continue
				}
				// A row that names a cheque or UTR already cleared stays on that entry.
				// Amount fallback must not clear a different receipt of the same amount.
				if pass == 1 && named(*s) {
					s.Reason = "This cheque number or UTR is already cleared."
					continue
				}
				var best *bookLine
				for _, b := range book {
					if b.used || b.cleared || b.amount != s.amount || b.date.After(s.date) || s.date.Sub(b.date) > matchDays*24*time.Hour {
						continue
					}
					ref := hasRef(*s, b)
					if pass == 0 && !ref {
						continue
					}
					if best == nil || b.date.After(best.date) {
						best = b
					}
				}
				if best != nil {
					best.used = true
					m := best.bankMatch
					m.ByRef = pass == 0
					s.Match = &m
					matched++
				}
			}
		}
		already := 0
		for i := range stmt {
			if stmt[i].Match == nil && stmt[i].Reason == "" {
				stmt[i].Reason = "No uncleared entry of this amount booked in the " + itoa(matchDays) + " days before."
			}
			if stmt[i].Reason == "This cheque number or UTR is already cleared." {
				already++
			}
		}
		if !in.Commit {
			return errDryRunFinance
		}
		if matched == 0 && already == len(stmt) && already > 0 {
			return nil
		}
		if matched == 0 {
			return invalid(map[string]string{"csv": "Nothing in the statement matches an uncleared entry, so there is nothing to clear."})
		}
		for _, s := range stmt {
			if s.Match == nil {
				continue
			}
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO bank_clearances (entry_id, line_no, company_id, account_id, cleared_on, cleared_by)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (entry_id, line_no) DO UPDATE SET cleared_on = EXCLUDED.cleared_on, cleared_by = EXCLUDED.cleared_by, cleared_at = now()`,
				s.Match.EntryID, s.Match.LineNo, q.company, in.AccountID, s.date, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "finance.bank_statement_matched", "account", in.AccountID.String(),
			map[string]any{"rows": len(stmt), "cleared": matched, "unmatched": len(stmt) - matched})
		return nil
	})
	if err != nil && !errors.Is(err, errDryRunFinance) {
		fail(w, r, err)
		return
	}
	sort.SliceStable(errs, func(i, j int) bool { return errs[i].Row < errs[j].Row })
	if len(errs) > 0 {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "rows": stmt})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []csvimport.Error{}, "rows": stmt,
		"matched": matched, "unmatched": len(stmt) - matched})
}

var errDryRunFinance = errors.New("dry run")

func itoa(n int) string { return strconv.Itoa(n) }
