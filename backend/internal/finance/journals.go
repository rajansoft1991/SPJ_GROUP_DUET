package finance

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/category"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// A journal voucher is a manual entry: a draft until approved; approval numbers it from the branch's
// series for the financial year (HO/JV/2627/0001) and puts it in the books; an approved voucher can
// only be cancelled, which adds the reversing entry. Every line is booked at the voucher's branch.
//
// Stock in hand is moved only by stock documents, invoices and bills, so the books and the stock
// ledger agree; a voucher cannot use it. Lines on the receivables and payables accounts name the
// customer or supplier, so party balances add up to the account.

type journalLineInput struct {
	AccountID uuid.UUID  `json:"accountId"`
	PartyID   *uuid.UUID `json:"partyId"`
	Debit     tax.Dec    `json:"debit"`
	Credit    tax.Dec    `json:"credit"`
	Narration string     `json:"narration"`
}

type journalInput struct {
	BranchID      uuid.UUID          `json:"branchId"`
	CompanyCommon bool               `json:"companyCommon"`
	Date          string             `json:"date"`
	Narration     string             `json:"narration"`
	Reference     string             `json:"reference"`
	Lines         []journalLineInput `json:"lines"`
	Version       int                `json:"version"`
	// VoucherType is JV (the default); CT, a contra: money moved between the company's cash and
	// bank accounts; or RF, a refund: money paid back to a customer or received back from a
	// supplier. CT and RF have their own series (CONTRA-01, REFUND-01, Rajan 22 Dec 2026).
	VoucherType string `json:"voucherType"`
	// RefundOf names the advance a refund voucher pays back: an approved receipt from the customer
	// or payment to the supplier (DUET-FIX 03). Optional.
	RefundOf *uuid.UUID `json:"refundOf"`
}

const (
	voucherJV = "JV"
	voucherCT = "CT"
	voucherRF = "RF"
	// seriesContra and seriesRefund are the number series of contra and refund vouchers, beside
	// resJournal for journal vouchers.
	seriesContra = "finance.contra"
	seriesRefund = "finance.refund"
)

type journalLine struct {
	accountID     uuid.UUID
	partyID       *uuid.UUID
	partyType     string
	debit, credit int64 // paise
	note          string
	accountName   string
}

type parsedJournal struct {
	in             journalInput
	date           time.Time
	narration, ref string
	lines          []journalLine
	total          int64
	branch         branchInfo
	vtype          string
}

const maxJournalLines = 100

func parseAmount(s tax.Dec) (int64, error) {
	t := strings.TrimSpace(string(s))
	if t == "" {
		return 0, nil
	}
	return tax.ParseFixed(t, tax.ScaleMoney)
}

// parseJournal checks what can be checked without the database.
func parseJournal(in *journalInput) (*parsedJournal, map[string]string) {
	p := &parsedJournal{in: *in}
	f := map[string]string{}
	switch strings.ToUpper(strings.TrimSpace(in.VoucherType)) {
	case "", voucherJV:
		p.vtype = voucherJV
	case voucherCT, voucherRF:
		p.vtype = strings.ToUpper(strings.TrimSpace(in.VoucherType))
	default:
		f["voucherType"] = "Choose a journal voucher, a contra or a refund."
		p.vtype = voucherJV
	}
	today := tax.Today()
	if in.BranchID == uuid.Nil && !in.CompanyCommon {
		f["branchId"] = "Choose the branch whose books this entry is for."
	}
	var err error
	if p.date, err = time.Parse(tax.DateLayout, in.Date); err != nil {
		f["date"] = "Enter the date."
	} else if p.date.Sub(today) > 366*24*time.Hour {
		f["date"] = "Use a date within the next year."
	} else if tax.BeforeBooksStart(p.date) {
		f["date"] = "Use a date on or after 1 January 2008."
	}
	p.narration, p.ref = strings.TrimSpace(in.Narration), strings.TrimSpace(in.Reference)
	switch {
	case httpx.CharCount(p.narration) < 3:
		f["narration"] = "Say what this entry is for."
	case httpx.CharCount(p.narration) > 500:
		f["narration"] = "Keep it under 500 characters."
	}
	if httpx.CharCount(p.ref) > 40 {
		f["reference"] = "Keep it under 40 characters."
	}
	switch {
	case len(in.Lines) < 2:
		f["lines"] = "A journal needs at least two lines: something debited and something credited."
	case len(in.Lines) > maxJournalLines:
		f["lines"] = fmt.Sprintf("A journal can have up to %d lines.", maxJournalLines)
	}
	var debits, credits int64
	lineErrors := false
	for i, l := range in.Lines {
		key := fmt.Sprintf("lines.%d.", i)
		jl := journalLine{accountID: l.AccountID, partyID: l.PartyID, note: strings.TrimSpace(l.Narration)}
		if l.AccountID == uuid.Nil {
			f[key+"accountId"] = "Choose an account."
			lineErrors = true
		}
		var e1, e2 error
		jl.debit, e1 = parseAmount(l.Debit)
		jl.credit, e2 = parseAmount(l.Credit)
		switch {
		case e1 != nil:
			f[key+"debit"] = "Enter an amount, up to 2 decimals."
			lineErrors = true
		case e2 != nil:
			f[key+"credit"] = "Enter an amount, up to 2 decimals."
			lineErrors = true
		case jl.debit > 0 && jl.credit > 0:
			f[key+"credit"] = "A line is either a debit or a credit, not both."
			lineErrors = true
		case jl.debit == 0 && jl.credit == 0:
			f[key+"debit"] = "Enter a debit or a credit."
			lineErrors = true
		}
		if httpx.CharCount(jl.note) > 120 {
			f[key+"narration"] = "Keep it under 120 characters."
		}
		debits += jl.debit
		credits += jl.credit
		p.lines = append(p.lines, jl)
	}
	if !lineErrors && len(in.Lines) >= 2 && debits != credits {
		f["lines"] = fmt.Sprintf("Debits (%s) and credits (%s) must be equal. They differ by %s.",
			tax.Money(debits), tax.Money(credits), tax.Money(abs(debits-credits)))
	}
	p.total = debits
	return p, f
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// resolve checks the parsed voucher against the database.
func (h *Handler) resolveJournal(q *req, tx pgx.Tx, p *parsedJournal, action authz.Action) error {
	if p.in.CompanyCommon {
		if err := h.resolveCommonJournal(q, tx, p, action); err != nil {
			return err
		}
	} else {
		branches, err := h.companyBranchesOn(q, tx)
		if err != nil {
			return err
		}
		found := false
		for _, b := range branches {
			if b.ID == p.in.BranchID {
				p.branch, found = b, true
			}
		}
		if !found {
			return invalid(map[string]string{"branchId": "Choose a branch of this company."})
		}
		if !p.branch.Active {
			return invalid(map[string]string{"branchId": p.branch.Name + " is closed."})
		}
		if !q.perms.CanAt(resJournal, action, p.branch.ID) {
			return forbidden(fmt.Sprintf("You cannot %s journal entries at %s.", verb(action), p.branch.Name))
		}
	}
	ids := make([]uuid.UUID, len(p.lines))
	for i, l := range p.lines {
		ids[i] = l.accountID
	}
	type acc struct {
		name   string
		key    *string
		active bool
		group  string
	}
	accounts := map[uuid.UUID]acc{}
	rows, err := tx.Query(q.ctx, `SELECT id, code || ' ' || name, system_key, is_active, group_code FROM accounts WHERE id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		var a acc
		if err := rows.Scan(&id, &a.name, &a.key, &a.active, &a.group); err != nil {
			rows.Close()
			return err
		}
		accounts[id] = a
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	bad := map[string]string{}
	parties := map[string][]uuid.UUID{}
	for i := range p.lines {
		l := &p.lines[i]
		key := fmt.Sprintf("lines.%d.", i)
		a, ok := accounts[l.accountID]
		switch {
		case !ok:
			bad[key+"accountId"] = "Choose an account from this company's chart."
			continue
		case !a.active:
			bad[key+"accountId"] = a.name + " is closed."
		case a.key != nil && *a.key == ledger.KeyInventory:
			bad[key+"accountId"] = "Stock in hand changes only through stock adjustments, transfers, invoices and bills, so the books match the stock ledger."
		case p.vtype == voucherCT && a.group != "cash_bank":
			bad[key+"accountId"] = a.name + " is not a cash or bank account. A contra moves money only between cash and bank accounts; use a journal voucher for other accounts."
		case p.vtype == voucherRF && a.group != "cash_bank" && (a.key == nil || ledger.PartyType(*a.key) == ""):
			bad[key+"accountId"] = a.name + " is not a cash, bank, customer or supplier account. A refund pays a customer back or takes money back from a supplier; use a journal voucher for other accounts."
		}
		l.accountName = a.name
		sk := ""
		if a.key != nil {
			sk = *a.key
		}
		l.partyType = ledger.PartyType(sk)
		switch {
		case l.partyType == "":
			l.partyID = nil
		case l.partyID == nil || *l.partyID == uuid.Nil:
			bad[key+"partyId"] = map[string]string{"customer": "Choose the customer.", "supplier": "Choose the supplier."}[l.partyType]
		default:
			parties[l.partyType] = append(parties[l.partyType], *l.partyID)
		}
	}
	for kind, list := range parties {
		table := map[string]string{"customer": "customers", "supplier": "suppliers"}[kind]
		type party struct {
			name   string
			active bool
		}
		known := map[uuid.UUID]party{}
		rows, err := tx.Query(q.ctx, `SELECT id, name, is_active FROM `+table+` WHERE id = ANY($1)`, list)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			var p party
			if err := rows.Scan(&id, &p.name, &p.active); err != nil {
				rows.Close()
				return err
			}
			known[id] = p
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i, l := range p.lines {
			if l.partyType != kind || l.partyID == nil {
				continue
			}
			got, ok := known[*l.partyID]
			switch {
			case !ok:
				bad[fmt.Sprintf("lines.%d.partyId", i)] = "Choose a " + kind + " of this company."
			case !got.active:
				bad[fmt.Sprintf("lines.%d.partyId", i)] = got.name + " is marked inactive."
			}
		}
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	if p.vtype == voucherRF {
		var cash, party bool
		for _, l := range p.lines {
			if l.partyType != "" {
				party = true
			} else {
				cash = true
			}
		}
		switch {
		case !cash:
			return invalid(map[string]string{"lines": "A refund needs a cash or bank line: the account the money is paid from or received into."})
		case !party:
			return invalid(map[string]string{"lines": "A refund needs a customer or supplier line: who is paid back, or who pays back."})
		}
	}
	if p.vtype == voucherCT || p.vtype == voucherRF {
		// Each cash or bank account must be one this branch may use and the user may operate (G6b).
		for i, l := range p.lines {
			if l.partyType != "" {
				continue
			}
			err := h.checkBankUse(q, tx, l.accountID, p.branch.ID)
			var ce *clientError
			if errors.As(err, &ce) && ce.fields != nil {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.accountId", i): ce.fields["accountId"]})
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func verb(a authz.Action) string {
	switch a {
	case authz.Create:
		return "create"
	case authz.Edit:
		return "edit"
	case authz.Approve:
		return "approve"
	case authz.Delete:
		return "delete or cancel"
	case authz.Print:
		return "print"
	}
	return "open"
}

func (h *Handler) writeJournalLines(q *req, tx pgx.Tx, id uuid.UUID, p *parsedJournal) error {
	for i, l := range p.lines {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, debit, credit, narration)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8::numeric, $9::numeric, NULLIF($10, ''))`,
			id, i+1, q.company, nilBranch(p.branch.ID), l.accountID, l.partyType, l.partyID, tax.Money(l.debit), tax.Money(l.credit), l.note); err != nil {
			return err
		}
	}
	return nil
}

func (p *parsedJournal) details() map[string]any {
	return map[string]any{"branch": p.branch.Name, "lines": len(p.lines), "total": tax.Money(p.total), "narration": p.narration, "voucherType": p.vtype}
}

func (h *Handler) createJournal(w http.ResponseWriter, r *http.Request) {
	var in journalInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, fields := parseJournal(&in)
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This journal needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	status := http.StatusCreated
	find := func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT id FROM journal_entries WHERE idempotency_key = $1`, *key).Scan(&id); err != nil {
			return err
		}
		var branch *uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM journal_entries WHERE id = $1`, id).Scan(&branch); err != nil {
			return err
		}
		at := uuid.Nil
		if branch != nil {
			at = *branch
		}
		if !q.perms.CanSeeSaved(resJournal, at, nil) {
			return forbidden("You cannot read this journal entry.")
		}
		return nil
	}
	err = h.tx(q, resJournal, authz.Create, func(tx pgx.Tx) error {
		if key != nil { // a repeated submit returns the voucher the first one made
			replay := func() (bool, error) {
				err := find(tx)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				status = http.StatusOK
				return true, idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
			}
			if found, err := replay(); err != nil || found {
				return err
			}
			if _, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			if found, err := replay(); err != nil || found {
				return err
			}
		}
		if err := h.resolveJournal(q, tx, p, authz.Create); err != nil {
			return err
		}
		if err := holdAccounting(q, tx, p.branch.ID); err != nil {
			return err
		}
		if err := holdGroupLedgers(q, tx, p.branch.ID, journalAccounts(p)); err != nil {
			return err
		}
		if err := checkRefund(q, tx, p.vtype, p.date, parsedRefundLines(p), p.in.RefundOf); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, narration, reference, total, idempotency_key, created_by, company_common, voucher_type, refund_payment_id)
			VALUES ($1, $2, $3, 'manual', $4, $5, NULLIF($6, ''), $7::numeric, $8, $9, $10, $11, $12)`,
			id, q.company, nilBranch(p.branch.ID), p.date, p.narration, p.ref, tax.Money(p.total), key, q.p.UserID, p.in.CompanyCommon, p.vtype, p.in.RefundOf); err != nil {
			return err
		}
		if err := h.writeJournalLines(q, tx, id, p); err != nil {
			return err
		}
		q.audit(tx, "finance.journal_created", "journal_entry", id.String(), p.details())
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		status = http.StatusOK // a simultaneous submit with the same key got there first
		err = h.tx(q, resJournal, authz.Create, func(tx pgx.Tx) error {
			if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			return find(tx)
		})
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id})
}

// entryState is what a change needs to know about an entry, read under a row lock.
type entryState struct {
	status     string
	version    int
	branch     uuid.UUID
	branchNm   string
	branchCode string
	to         *uuid.UUID
	number     *string
	date       time.Time
	source     string
	reversalOf *uuid.UUID
	total      string
	vtype      string
}

func (h *Handler) lockEntry(q *req, tx pgx.Tx, id uuid.UUID) (entryState, error) {
	var s entryState
	err := tx.QueryRow(q.ctx, `
		SELECT x.status, x.version, COALESCE(x.branch_id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(b.name, 'Company common'), COALESCE(b.code, 'CO'), x.to_branch_id, x.entry_no, x.entry_date, x.source, x.reversal_of, x.total::text, x.voucher_type
		  FROM journal_entries x LEFT JOIN branches b ON b.id = x.branch_id
		 WHERE x.id = $1 AND x.deleted_at IS NULL FOR UPDATE OF x`, id).
		Scan(&s.status, &s.version, &s.branch, &s.branchNm, &s.branchCode, &s.to, &s.number, &s.date, &s.source, &s.reversalOf, &s.total, &s.vtype)
	return s, err
}

// manualOnly refuses changes to postings and reversals: they follow their document.
func (s entryState) manualOnly() error {
	if s.source == ledger.SourceClosing {
		return conflict("posted_by_closing", "This entry was posted by a year-end closing. To undo it, reopen that year from Year-end closing.")
	}
	if s.source != ledger.SourceManual {
		num := ""
		if s.number != nil {
			num = " " + *s.number
		}
		return conflict("posted_by_document", fmt.Sprintf("This entry was posted by %s%s. Change or cancel that document instead.",
			strings.ToLower(sourceLabels[s.source]), num))
	}
	if s.reversalOf != nil {
		return conflict("reversal", "This entry reverses a cancelled one and cannot be changed.")
	}
	return nil
}

func (h *Handler) updateJournal(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	var in journalInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, fields := parseJournal(&in)
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	q := begin(r)
	var version int
	err := h.tx(q, resJournal, authz.Edit, func(tx pgx.Tx) error {
		s, err := h.lockEntry(q, tx, id)
		if err != nil {
			return err
		}
		if err := s.manualOnly(); err != nil {
			return err
		}
		if err := canJournalAt(q, authz.Edit, s.branch, s.branchNm); err != nil {
			return err
		}
		if s.status != "draft" {
			return conflict("not_draft", "Only drafts can be edited. An approved journal can be cancelled and made again.")
		}
		if in.Version != s.version {
			return conflict("stale", "Someone else saved this journal after you opened it. Reload it to see their changes.")
		}
		if err := h.resolveJournal(q, tx, p, authz.Edit); err != nil {
			return err
		}
		if err := holdAccounting(q, tx, p.branch.ID); err != nil {
			return err
		}
		if err := holdGroupLedgers(q, tx, p.branch.ID, journalAccounts(p)); err != nil {
			return err
		}
		if err := checkRefund(q, tx, p.vtype, p.date, parsedRefundLines(p), p.in.RefundOf); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE journal_entries SET branch_id = $2, entry_date = $3, narration = $4, reference = NULLIF($5, ''), total = $6::numeric,
			       version = version + 1, updated_by = $7, updated_at = now(), company_common = $8, voucher_type = $9, refund_payment_id = $10
			 WHERE id = $1`, id, nilBranch(p.branch.ID), p.date, p.narration, p.ref, tax.Money(p.total), q.p.UserID, p.in.CompanyCommon, p.vtype, p.in.RefundOf); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM journal_lines WHERE entry_id = $1`, id); err != nil {
			return err
		}
		if err := h.writeJournalLines(q, tx, id, p); err != nil {
			return err
		}
		version = s.version + 1
		q.audit(tx, "finance.journal_updated", "journal_entry", id.String(), p.details())
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
}

func (h *Handler) approveJournal(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	q := begin(r)
	var number string
	err := h.tx(q, resJournal, authz.Approve, func(tx pgx.Tx) error {
		s, err := h.lockEntry(q, tx, id)
		if err != nil {
			return err
		}
		if err := s.manualOnly(); err != nil {
			return err
		}
		if err := canJournalAt(q, authz.Approve, s.branch, s.branchNm); err != nil {
			return err
		}
		if s.status != "draft" {
			return conflict("not_draft", "This journal is already approved.")
		}
		if err := holdAccounting(q, tx, s.branch); err != nil {
			return err
		}
		var lineAccounts []uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(array_agg(account_id), '{}') FROM journal_lines WHERE entry_id = $1`, id).Scan(&lineAccounts); err != nil {
			return err
		}
		if err := holdGroupLedgers(q, tx, s.branch, lineAccounts); err != nil {
			return err
		}
		var debits int64
		if err := tx.QueryRow(q.ctx, `SELECT (COALESCE(sum(debit), 0) * 100)::bigint FROM journal_lines WHERE entry_id = $1`, id).Scan(&debits); err != nil {
			return err
		}
		if err := q.perms.CheckLimit(resJournal, s.branch, debits); err != nil {
			return err
		}
		if s.date.After(tax.Today()) {
			return conflict("future_date", "A journal dated in the future cannot be approved yet. Change its date or approve it on that day.")
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, s.date); err != nil {
			return err
		}
		// Accounts may have been closed, or the branch, since the draft was saved.
		var closed []string
		rows, err := tx.Query(q.ctx, `
			SELECT DISTINCT a.code || ' ' || a.name FROM journal_lines l JOIN accounts a ON a.id = l.account_id
			 WHERE l.entry_id = $1 AND (NOT a.is_active OR a.system_key IS NOT DISTINCT FROM $2)`, id, ledger.KeyInventory)
		if err != nil {
			return err
		}
		if closed, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(closed) > 0 {
			return conflict("account_closed", "This journal uses accounts it can no longer post to: "+strings.Join(closed, ", ")+". Edit the draft first.")
		}
		var inactive []string
		rows, err = tx.Query(q.ctx, `
			SELECT DISTINCT COALESCE(c.name, s.name)
			  FROM journal_lines l
			  LEFT JOIN customers c ON l.party_type = 'customer' AND c.id = l.party_id
			  LEFT JOIN suppliers s ON l.party_type = 'supplier' AND s.id = l.party_id
			 WHERE l.entry_id = $1 AND l.party_id IS NOT NULL
			   AND ((l.party_type = 'customer' AND NOT c.is_active) OR (l.party_type = 'supplier' AND NOT s.is_active))
			 ORDER BY 1`, id)
		if err != nil {
			return err
		}
		if inactive, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(inactive) > 0 {
			return conflict("party_inactive", strings.Join(inactive, ", ")+" is marked inactive. Make the party active again before approving.")
		}
		// A refund's direction and the advance it pays back are checked again: an older draft may
		// predate the rule, and the advance may have been allocated or refunded since (DUET-FIX 03).
		if s.vtype == voucherRF {
			var refundOf *uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT refund_payment_id FROM journal_entries WHERE id = $1`, id).Scan(&refundOf); err != nil {
				return err
			}
			lines, err := refundLinesOf(q, tx, id)
			if err != nil {
				return err
			}
			if err := checkRefund(q, tx, s.vtype, s.date, lines, refundOf); err != nil {
				var ce *clientError
				if errors.As(err, &ce) && ce.code == "validation" {
					msg := "This refund no longer passes the refund rules. Edit the draft and try again."
					for _, m := range ce.fields {
						msg = m + " Edit the draft and try again."
						break
					}
					return conflict("refund_rule", msg)
				}
				return err
			}
		}
		var startMonth int
		if err := tx.QueryRow(q.ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, q.company).Scan(&startMonth); err != nil {
			return err
		}
		if s.branch != uuid.Nil {
			var branchActive bool
			if err := tx.QueryRow(q.ctx, `SELECT is_active FROM branches WHERE id = $1`, s.branch).Scan(&branchActive); err != nil {
				return err
			}
			if !branchActive {
				return conflict("branch_closed", s.branchNm+" is closed.")
			}
		}
		fy := tax.FiscalYear(s.date, startMonth)
		series, prefix := resJournal, voucherJV
		switch s.vtype {
		case voucherCT:
			series, prefix = seriesContra, voucherCT
		case voucherRF:
			series, prefix = seriesRefund, voucherRF
		}
		var n int
		if s.branch == uuid.Nil {
			if _, err := tx.Exec(q.ctx, `INSERT INTO company_number_series (company_id, doc_type, fiscal_year) VALUES ($1, $2, $3)
				ON CONFLICT DO NOTHING`, q.company, series, fy); err != nil {
				return err
			}
			if err := tx.QueryRow(q.ctx, `UPDATE company_number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND doc_type = $2 AND fiscal_year = $3 RETURNING next_no - 1`,
				q.company, series, fy).Scan(&n); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, q.company, s.branch, series, fy); err != nil {
				return err
			}
			// The row lock makes concurrent approvals wait, so numbers have no gaps or repeats.
			if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
				q.company, s.branch, series, fy).Scan(&n); err != nil {
				return err
			}
		}
		issued, nerr := codes.IssueNumber(s.branchCode, prefix, fy, n, s.date, fmt.Sprintf("%s/%s/%s/%04d", s.branchCode, prefix, fy, n))
		if nerr != nil {
			return conflict("number_refused", nerr.Error())
		}
		number = issued
		if _, err := tx.Exec(q.ctx, `UPDATE journal_entries SET status = 'posted', entry_no = $2, posted_by = $3, posted_at = now(),
			version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.journal_approved", "journal_entry", id.String(), map[string]any{"number": number, "branch": s.branchNm, "total": s.total, "voucherType": s.vtype})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
}

func (h *Handler) cancelJournal(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if httpx.CharCount(in.Reason) < 3 || httpx.CharCount(in.Reason) > 200 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"reason": "Give a reason of 3 to 200 characters."})
		return
	}
	q := begin(r)
	err := h.tx(q, resJournal, authz.Delete, func(tx pgx.Tx) error {
		s, err := h.lockEntry(q, tx, id)
		if err != nil {
			return err
		}
		if err := s.manualOnly(); err != nil {
			return err
		}
		if err := canJournalAt(q, authz.Delete, s.branch, s.branchNm); err != nil {
			return err
		}
		if s.status != "posted" {
			return conflict("not_posted", "Only approved journals can be cancelled. A draft can be deleted.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE journal_entries SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
			cancel_reason = $3, version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := ledger.ReverseEntry(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.journal_cancelled", "journal_entry", id.String(), map[string]any{
			"number": *s.number, "branch": s.branchNm, "total": s.total, "reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deleteJournal(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	q := begin(r)
	err := h.tx(q, resJournal, authz.Delete, func(tx pgx.Tx) error {
		s, err := h.lockEntry(q, tx, id)
		if err != nil {
			return err
		}
		if err := s.manualOnly(); err != nil {
			return err
		}
		if err := canJournalAt(q, authz.Delete, s.branch, s.branchNm); err != nil {
			return err
		}
		if s.status != "draft" {
			return conflict("not_draft", "A numbered journal cannot be deleted. Cancel it instead.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE journal_entries SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
			id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.journal_deleted", "journal_entry", id.String(), map[string]any{"branch": s.branchNm, "total": s.total})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func nilBranch(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func canJournalAt(q *req, action authz.Action, branch uuid.UUID, name string) error {
	if branch == uuid.Nil {
		if all, _ := q.perms.Branches(resJournal, action); !all {
			return forbidden("A company common journal needs the journal right for the whole company.")
		}
		return nil
	}
	if !q.perms.CanAt(resJournal, action, branch) {
		return forbidden(fmt.Sprintf("You cannot %s journal entries at %s.", verb(action), name))
	}
	return nil
}

func (h *Handler) resolveCommonJournal(q *req, tx pgx.Tx, p *parsedJournal, action authz.Action) error {
	if all, _ := q.perms.Branches(resJournal, action); !all {
		return forbidden("A company common journal needs the journal right for the whole company.")
	}
	var ho uuid.UUID
	var hoName, hoCode string
	var hoActive bool
	err := tx.QueryRow(q.ctx, `SELECT id, name, code, is_active FROM branches WHERE company_id = $1 AND kind = 'head_office' AND is_active`, q.company).
		Scan(&ho, &hoName, &hoCode, &hoActive)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil {
		if p.in.BranchID != uuid.Nil && p.in.BranchID != ho {
			return invalid(map[string]string{"branchId": "A company common expense is booked at Head Office."})
		}
		if !hoActive {
			return invalid(map[string]string{"branchId": hoName + " is closed."})
		}
		p.branch = branchInfo{ID: ho, Code: hoCode, Name: hoName, Active: true}
		p.in.BranchID = ho
		return nil
	}
	if p.in.BranchID != uuid.Nil {
		return invalid(map[string]string{"branchId": "This company has no Head Office. Enter the common expense at company level, without choosing a branch."})
	}
	p.branch = branchInfo{Code: "CO", Name: "Company common", Active: true}
	return nil
}

func holdAccounting(q *req, tx pgx.Tx, branch uuid.UUID) error {
	var at *uuid.UUID
	if branch != uuid.Nil {
		at = &branch
	}
	msg, err := category.Hold(q.ctx, tx, q.company, at, category.Accounting)
	if err != nil {
		return err
	}
	if msg != "" {
		return conflict("category_held", msg)
	}
	return nil
}

func holdGroupLedgers(q *req, tx pgx.Tx, branch uuid.UUID, accounts []uuid.UUID) error {
	var at *uuid.UUID
	if branch != uuid.Nil {
		at = &branch
	}
	msg, err := ledger.HoldClosedLedgers(q.ctx, tx, q.company, at, accounts)
	if err != nil {
		return err
	}
	if msg != "" {
		return conflict("ledger_closed", msg)
	}
	return nil
}

func journalAccounts(p *parsedJournal) []uuid.UUID {
	ids := make([]uuid.UUID, len(p.lines))
	for i, l := range p.lines {
		ids[i] = l.accountID
	}
	return ids
}
