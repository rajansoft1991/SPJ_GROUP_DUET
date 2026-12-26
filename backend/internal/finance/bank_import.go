package finance

import (
	"errors"
	"net/http"
	"sort"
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
// with the account's uncleared lines only when one line carries the same full cheque number or UTR,
// the same amount and direction, and a booking date on or before the statement date and at most
// matchDays before it. Only the Reference column is evidence. The instrument must equal the
// normalized full reference, or equal that reference after one supported bank wrapper is removed.
// A slash, hyphen or other suffix stays part of the identity. A shorter instrument is not a match.
// The description never supplies a missing reference and never overrides a different one, including
// a letters-only or short numeric instrument already on the books. Amount alone never clears a line,
// even when only one line has that amount. A missing, conflicting, ambiguous or unmatched reference
// stays uncleared with a reason, for an authorised person to check and select on the bank screen.
// A row whose cheque or UTR is already cleared does not clear another line. Two lines that both
// carry the same reference are left unmatched. Each book line matches one statement row at most.
// The screen shows the matches first; confirming clears the matched lines on the statement dates.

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
		if err := h.checkBankUse(q, tx, in.AccountID, uuid.Nil); err != nil {
			return err
		}
		if len(errs) > 0 {
			return errDryRunFinance
		}
		dbRows, err := tx.Query(q.ctx, bankLinesAt("'infinity'::date")+`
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
		inWindow := func(s statementRow, b *bookLine) bool {
			return b.amount == s.amount && !b.date.After(s.date) && s.date.Sub(b.date) <= matchDays*24*time.Hour
		}
		// A row clears only one open line whose full cheque number or UTR it names, and only when
		// the amount, direction and date window also match. Amount alone never selects a line.
		for i := range stmt {
			s := &stmt[i]
			ref, why := statementReference(*s, book)
			if why != "" {
				s.Reason = why
				continue
			}
			var open, done, outside []*bookLine
			for _, b := range book {
				if !hasRef(ref, b) {
					continue
				}
				switch {
				case b.cleared || b.used:
					done = append(done, b)
				case inWindow(*s, b):
					open = append(open, b)
				default:
					outside = append(outside, b)
				}
			}
			switch {
			case len(done) > 0:
				s.Reason = "This cheque number or UTR is already cleared."
			case len(open) > 1:
				s.Reason = "More than one entry carries this cheque number or UTR. Check it and select the entry by hand."
			case len(open) == 1:
				b := open[0]
				b.used = true
				m := b.bankMatch
				m.ByRef = true
				s.Match = &m
				matched++
			case len(outside) > 0:
				s.Reason = "This cheque number or UTR does not match the amount, direction or date window. Check it and select the entry by hand."
			case strings.TrimSpace(s.Reference) == "":
				s.Reason = "This row has no cheque number or UTR. It stays uncleared until an authorised person checks and selects the entry."
			default:
				s.Reason = "This cheque number or UTR does not match an entry. Check it and select the entry by hand."
			}
		}
		already := 0
		for i := range stmt {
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
		written := 0
		for i := range stmt {
			s := &stmt[i]
			if s.Match == nil {
				continue
			}
			tag, err := tx.Exec(q.ctx, `
				INSERT INTO bank_clearances (entry_id, line_no, company_id, account_id, cleared_on, cleared_by)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (entry_id, line_no) DO NOTHING`,
				s.Match.EntryID, s.Match.LineNo, q.company, in.AccountID, s.date, q.p.UserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				s.Match = nil
				s.Reason = "This cheque number or UTR is already cleared."
				continue
			}
			written++
		}
		matched = written
		if written == 0 {
			return nil
		}
		q.audit(tx, "finance.bank_statement_matched", "account", in.AccountID.String(),
			map[string]any{"rows": len(stmt), "cleared": written, "unmatched": len(stmt) - written})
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

// statementReference returns the one full cheque number or UTR the Reference column names.
// A blank, competing, contradictory or unrecognized reference returns a reason and no identity.
func statementReference(s statementRow, book []*bookLine) (string, string) {
	raw := strings.ToUpper(strings.TrimSpace(s.Reference))
	if raw == "" {
		return "", "This row has no cheque number or UTR. It stays uncleared until an authorised person checks and selects the entry."
	}
	named := namedBookInstruments(raw, book)
	if len(named) > 1 {
		return "", "This row names more than one cheque number or UTR. Check it and select the entry by hand."
	}
	identity, ok := fullReferenceIdentity(raw, book)
	if !ok {
		if len(instrumentRuns(raw)) > 1 || len(named) > 1 {
			return "", "This row names more than one cheque number or UTR. Check it and select the entry by hand."
		}
		return "", "This cheque number or UTR does not match an entry. Check it and select the entry by hand."
	}
	if len(named) == 1 && named[0] != identity {
		return "", "This cheque number or UTR does not match an entry. Check it and select the entry by hand."
	}
	if descriptionConflict(s.Description, identity, book) {
		return "", "The reference and the description name different cheque numbers or UTRs. Check it and select the entry by hand."
	}
	return identity, ""
}

// hasRef reports whether the book instrument is the statement reference. A shorter instrument
// is not a match merely because it is a prefix or because a suffix was dropped.
func hasRef(ref string, b *bookLine) bool {
	ins := strings.ToUpper(strings.TrimSpace(b.Instrument))
	return len(ins) >= 4 && ins == ref
}

// fullReferenceIdentity compares the normalized full reference before any token split.
// One supported bank wrapper may be removed only when the remainder is a single identity.
func fullReferenceIdentity(raw string, book []*bookLine) (string, bool) {
	if exactBookInstrument(raw, book) || singleIdentity(raw) && !wrappedReference(raw) {
		return raw, true
	}
	if rest, ok := unwrapReference(raw); ok {
		return rest, true
	}
	return "", false
}

func exactBookInstrument(raw string, book []*bookLine) bool {
	for _, b := range book {
		ins := strings.ToUpper(strings.TrimSpace(b.Instrument))
		if len(ins) >= 4 && ins == raw {
			return true
		}
	}
	return false
}

var bankWrappers = []string{"NEFT/", "IMPS/", "RTGS/", "UPI/", "NEFT ", "IMPS ", "RTGS ", "UPI ", "UTR "}

func wrappedReference(raw string) bool {
	for _, w := range bankWrappers {
		if strings.HasPrefix(raw, w) {
			return true
		}
	}
	return false
}

func unwrapReference(raw string) (string, bool) {
	for _, w := range bankWrappers {
		if strings.HasPrefix(raw, w) {
			rest := strings.TrimSpace(raw[len(w):])
			if singleIdentity(rest) {
				return rest, true
			}
			return "", false
		}
	}
	return "", false
}

func singleIdentity(s string) bool {
	if len(s) < 4 {
		return false
	}
	for _, r := range s {
		if !identityChar(r) {
			return false
		}
	}
	return true
}

func identityChar(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '/'
}

func namedBookInstruments(text string, book []*bookLine) []string {
	seen := map[string]bool{}
	var out []string
	for _, b := range book {
		ins := strings.ToUpper(strings.TrimSpace(b.Instrument))
		if len(ins) < 4 || seen[ins] || !namedIn(text, ins) {
			continue
		}
		seen[ins] = true
		out = append(out, ins)
	}
	return out
}

func namedIn(text, identity string) bool {
	text = strings.ToUpper(text)
	identity = strings.ToUpper(strings.TrimSpace(identity))
	if identity == "" {
		return false
	}
	for start := 0; start+len(identity) <= len(text); {
		i := strings.Index(text[start:], identity)
		if i < 0 {
			return false
		}
		at := start + i
		end := at + len(identity)
		if leftBoundary(text, at) && rightBoundary(text, end) {
			return true
		}
		start = at + 1
	}
	return false
}

func leftBoundary(text string, at int) bool {
	if at == 0 || !identityChar(rune(text[at-1])) {
		return true
	}
	prefix := text[:at]
	for _, w := range bankWrappers {
		if strings.HasSuffix(prefix, w) {
			before := len(prefix) - len(w)
			if before == 0 || !identityChar(rune(prefix[before-1])) {
				return true
			}
		}
	}
	return false
}

func rightBoundary(text string, end int) bool {
	return end == len(text) || !identityChar(rune(text[end]))
}

func descriptionConflict(desc, chosen string, book []*bookLine) bool {
	desc = strings.ToUpper(strings.TrimSpace(desc))
	if desc == "" {
		return false
	}
	for _, ins := range namedBookInstruments(desc, book) {
		if ins != chosen {
			return true
		}
	}
	for _, tok := range instrumentRuns(desc) {
		id := tok
		if rest, ok := unwrapReference(tok); ok {
			id = rest
		}
		if id != chosen {
			return true
		}
	}
	return false
}

func instrumentRuns(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, tok := range strings.FieldsFunc(strings.ToUpper(text), func(r rune) bool {
		return !identityChar(r)
	}) {
		if !instrumentLike(tok) || seen[tok] {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}

func instrumentLike(tok string) bool {
	if len(tok) < 4 {
		return false
	}
	digit, letter, hyphen := false, false, false
	for _, r := range tok {
		if r >= '0' && r <= '9' {
			digit = true
		}
		if r >= 'A' && r <= 'Z' {
			letter = true
		}
		if r == '-' {
			hyphen = true
		}
	}
	return digit && (letter || len(tok) >= 6) || letter && hyphen
}

var errDryRunFinance = errors.New("dry run")
