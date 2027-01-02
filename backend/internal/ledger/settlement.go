package ledger

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/codes"
	"spjerp/internal/tax"
)

// Payment posts an approved receipt or payment against the cash or bank account it went through:
// a receipt is Dr the account, Cr Trade receivables with the customer; a payment is Dr Trade
// payables with the supplier, Cr the account; tax deducted at source is Cr TDS payable, so only
// the rest is Cr the account. The customer's or supplier's balance falls by the
// whole amount, whether or not all of it is allocated to invoices or bills.
func Payment(ctx context.Context, tx pgx.Tx, paymentID, userID uuid.UUID) error {
	var e entry
	var kind, partyName, note string
	var partyID, account uuid.UUID
	var amount, tds int64
	err := tx.QueryRow(ctx, `
		SELECT company_id, branch_id, payment_no, payment_date, kind, party_id, party_name, account_id,
		       (amount * 100)::bigint, narration, (tds_amount * 100)::bigint
		  FROM payments WHERE id = $1`, paymentID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &kind, &partyID, &partyName, &account, &amount, &note, &tds)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourcePayment, paymentID
	bank := line{account: account, branch: b}
	if kind == "receipt" {
		e.narration = fmt.Sprintf("Receipt %s from %s", e.number, partyName)
		bank.debit = amount - tds
		e.lines = []line{bank, cr(KeyReceivables, b, amount).party("customer", partyID, partyName)}
		if tds > 0 {
			e.lines = append(e.lines, dr(KeyTDSReceivable, b, tds).party("customer", partyID, partyName))
			e.narration += fmt.Sprintf(", tax %s withheld by the customer", tax.Rupees(tds))
		}
	} else {
		e.narration = fmt.Sprintf("Payment %s to %s", e.number, partyName)
		bank.credit = amount - tds
		e.lines = []line{dr(KeyPayables, b, amount).party("supplier", partyID, partyName), bank}
		if tds > 0 { // tax kept back from the supplier, owed to the government
			e.lines = append(e.lines, cr(KeyTDSPayable, b, tds).party("supplier", partyID, partyName))
			e.narration += fmt.Sprintf(", TDS %s kept back", tax.Rupees(tds))
		}
	}
	if note != "" {
		e.narration += ": " + note
	}
	return post(ctx, tx, e, userID)
}

// Settled lists the numbers of the approved receipts or payments that settle part of an invoice or
// bill. A document that has been paid cannot be cancelled until they are.
func Settled(ctx context.Context, tx pgx.Tx, docID uuid.UUID) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT p.payment_no FROM payment_allocations a JOIN payments p ON p.id = a.payment_id
		 WHERE a.doc_id = $1 AND p.status = 'posted' ORDER BY p.payment_no`, docID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Settlement is an approved receipt or payment, as shown on the invoice or bill it settles.
type Settlement struct {
	ID     uuid.UUID `json:"id"`
	Number string    `json:"number"`
	Date   string    `json:"date"`
	Mode   string    `json:"mode"`
	Amount string    `json:"amount"` // the part of it that settles this document
}

// Settlements lists the approved receipts or payments that settle part of a document, oldest first.
func Settlements(ctx context.Context, tx pgx.Tx, docID uuid.UUID) ([]Settlement, error) {
	rows, err := tx.Query(ctx, `
		SELECT p.id, p.payment_no, to_char(p.payment_date, 'YYYY-MM-DD'), p.mode, a.amount::text
		  FROM payment_allocations a JOIN payments p ON p.id = a.payment_id
		 WHERE a.doc_id = $1 AND p.status = 'posted' ORDER BY p.payment_date, p.payment_no`, docID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Settlement])
}

// PaymentStatus describes how much of an approved document's total has been settled.
func PaymentStatus(status string, total, paid int64) string {
	switch {
	case status != "posted":
		return ""
	case paid <= 0:
		return "unpaid"
	case paid < total:
		return "partly_paid"
	default:
		return "paid"
	}
}

// ClosingBranch is what a year-end closing moved at one branch.
type ClosingBranch struct {
	Branch uuid.UUID
	Code   string
	Profit int64 // paise; negative: a loss
}

// YearResult reads each branch's profit for a financial year: income less expenses over the
// year's entries, leaving out closings.
func YearResult(ctx context.Context, tx pgx.Tx, company uuid.UUID, start, end time.Time) (map[uuid.UUID]map[uuid.UUID]int64, map[uuid.UUID]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT COALESCE(l.branch_id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(b.code, 'CO'), l.account_id, (sum(l.debit - l.credit) * 100)::bigint
		  FROM journal_lines l
		  JOIN journal_entries e ON e.id = l.entry_id
		  JOIN accounts a ON a.id = l.account_id
		  LEFT JOIN branches b ON b.id = l.branch_id
		 WHERE e.company_id = $1 AND e.status <> 'draft' AND e.deleted_at IS NULL AND e.source <> $4
		   AND e.entry_date BETWEEN $2 AND $3 AND a.nature IN ('income','expense')
		 GROUP BY 1, 2, l.account_id
		HAVING sum(l.debit - l.credit) <> 0`, company, start, end, SourceClosing)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	bal := map[uuid.UUID]map[uuid.UUID]int64{}
	codes := map[uuid.UUID]string{}
	for rows.Next() {
		var branch, account uuid.UUID
		var code string
		var net int64
		if err := rows.Scan(&branch, &code, &account, &net); err != nil {
			return nil, nil, err
		}
		if bal[branch] == nil {
			bal[branch] = map[uuid.UUID]int64{}
		}
		bal[branch][account] = net
		codes[branch] = code
	}
	return bal, codes, rows.Err()
}

// CloseYear posts the closing entries of a financial year, one per branch dated its last day:
// every income and expense account's balance for the year goes to Reserves and surplus, so each
// branch's books still balance on their own. The caller records the closing, which locks the
// year, after this returns.
func CloseYear(ctx context.Context, tx pgx.Tx, company, closingID uuid.UUID, fy string, start, end time.Time, userID uuid.UUID) ([]ClosingBranch, error) {
	bal, branchCodes, err := YearResult(ctx, tx, company, start, end)
	if err != nil {
		return nil, err
	}
	var out []ClosingBranch
	for branch, accounts := range bal {
		legacy := fmt.Sprintf("%s/YE/%s", branchCodes[branch], fy)
		number, nerr := codes.IssueNumber(branchCodes[branch], "YE", fy, 1, end, legacy)
		if nerr != nil {
			return nil, nerr
		}
		e := entry{company: company, branch: branch, source: SourceClosing, sourceID: closingID, date: end,
			number:    number,
			narration: fmt.Sprintf("Year-end closing of FY %s: income and expenses moved to Reserves and surplus", FYLabel(start))}
		ids := make([]uuid.UUID, 0, len(accounts))
		for id := range accounts {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
		var net int64
		for _, id := range ids {
			e.lines = append(e.lines, line{account: id, branch: branch, debit: -accounts[id]})
			net += accounts[id]
		}
		e.lines = append(e.lines, line{key: KeyRetained, branch: branch, debit: net})
		if err := post(ctx, tx, e, userID); err != nil {
			return nil, err
		}
		out = append(out, ClosingBranch{Branch: branch, Code: branchCodes[branch], Profit: -net})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

// ReopenYear reverses a closing's entries. The caller lifts the lock first, by marking the
// closing reopened, since the reversals are dated in the year.
func ReopenYear(ctx context.Context, tx pgx.Tx, closingID, userID uuid.UUID, reason string) error {
	rows, err := tx.Query(ctx, `
		UPDATE journal_entries SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3,
		       version = version + 1
		 WHERE source = $4 AND source_id = $1 AND reversal_of IS NULL AND status = 'posted' RETURNING id`,
		closingID, userID, reason, SourceClosing)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := ReverseEntry(ctx, tx, id, userID); err != nil {
			return err
		}
	}
	return nil
}

// FYLabel names the financial year that starts on start, like 2025-26.
func FYLabel(start time.Time) string {
	if start.Month() == time.January {
		return fmt.Sprintf("%d", start.Year())
	}
	return fmt.Sprintf("%d-%02d", start.Year(), (start.Year()+1)%100)
}

// Notes lists the numbers of the approved credit or debit notes against an invoice or bill. A
// document with such notes cannot be cancelled until they are.
func Notes(ctx context.Context, tx pgx.Tx, docID uuid.UUID) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT note_no FROM notes WHERE (invoice_id = $1 OR bill_id = $1) AND status = 'posted'
		AND deleted_at IS NULL ORDER BY note_no`, docID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
