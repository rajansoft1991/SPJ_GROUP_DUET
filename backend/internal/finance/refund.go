package finance

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// DUET-FIX 03: the direction of a refund voucher, and the advance it pays back.
//
// A refund pays one customer back (their account is debited, cash or bank credited) or takes
// money back from one supplier (their account is credited, cash or bank debited). It may name the
// advance it pays back: an approved receipt from that customer, or an approved payment to that
// supplier, not set against bills. The refund can use up no more than what is still unallocated
// on it; the payment's row is locked while that is worked out, so two refunds or a refund and an
// allocation cannot use the same rupees. A refund that names no advance is still allowed, as
// before; it then leaves the ageing report's advances as they were.
//
// DUET-FIX-02: a refund that names its receipt or payment cannot be dated before it, on create,
// edit or approve. Approved refunds keep their dates; changing posted history needs a separate
// owner decision.

// refundLine is what the rule needs of a line.
type refundLine struct {
	partyID       *uuid.UUID
	partyType     string
	debit, credit int64
}

// checkRefund applies the rule to a refund's lines. vtype is the voucher type; date the refund's
// date; refundOf the advance named, if any. Other voucher types may not name one.
func checkRefund(q *req, tx pgx.Tx, vtype string, date time.Time, lines []refundLine, refundOf *uuid.UUID) error {
	if vtype != voucherRF {
		if refundOf != nil {
			return invalid(map[string]string{"refundOf": "Only a refund voucher pays back an advance."})
		}
		return nil
	}
	var party *uuid.UUID
	partyType := ""
	var total int64
	for i, l := range lines {
		if l.partyType == "" || l.partyID == nil {
			continue
		}
		key := fmt.Sprintf("lines.%d.", i)
		if party != nil && (*party != *l.partyID || partyType != l.partyType) {
			return invalid(map[string]string{key + "partyId": "A refund is for one customer or one supplier. Make a separate refund for each."})
		}
		party, partyType = l.partyID, l.partyType
		switch partyType {
		case "customer":
			if l.credit > 0 || l.debit <= 0 {
				return invalid(map[string]string{key + "debit": "A refund to a customer debits their account: the money goes back to them out of cash or bank."})
			}
			total += l.debit
		case "supplier":
			if l.debit > 0 || l.credit <= 0 {
				return invalid(map[string]string{key + "credit": "Money back from a supplier credits their account: it comes into cash or bank."})
			}
			total += l.credit
		}
	}
	if refundOf == nil || party == nil {
		return nil
	}
	var kind, status, payParty, payType, number string
	var amount int64
	var payDate time.Time
	// Lock the advance first, then read what uses it in a statement of its own: a statement that
	// waited for the lock reads what the other transaction committed, so two refunds, or a refund and
	// an allocation, approved at the same moment see each other.
	err := tx.QueryRow(q.ctx, `
		SELECT p.kind, p.status, p.party_id::text, p.party_type, COALESCE(p.payment_no, ''), (p.amount * 100)::bigint, p.payment_date
		  FROM payments p WHERE p.id = $1 AND p.company_id = $2 AND p.deleted_at IS NULL FOR UPDATE OF p`, *refundOf, q.company).
		Scan(&kind, &status, &payParty, &payType, &number, &amount, &payDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"refundOf": "Choose an approved receipt or payment of this company."})
	} else if err != nil {
		return err
	}
	allocated, refunded, err := advanceUse(q, tx, *refundOf)
	if err != nil {
		return err
	}
	wantKind := map[string]string{"customer": "receipt", "supplier": "payment"}[partyType]
	switch {
	case status != "posted":
		return invalid(map[string]string{"refundOf": number + " is not an approved " + wantKind + "."})
	case kind != wantKind || payType != partyType || payParty != party.String():
		return invalid(map[string]string{"refundOf": fmt.Sprintf("Choose a %s of the same %s as this refund.", wantKind, partyType)})
	case date.Before(payDate):
		return invalid(map[string]string{"date": fmt.Sprintf("This refund is dated %s, before the receipt or payment it pays back (%s, dated %s). Date it on or after %s.",
			date.Format("2 Jan 2006"), number, payDate.Format("2 Jan 2006"), payDate.Format("2 Jan 2006"))})
	}
	left := advanceLeft(amount, allocated, refunded)
	if total > left {
		return invalid(map[string]string{"refundOf": fmt.Sprintf("%s has %s not set against bills or refunded; this refund is %s.",
			number, tax.Rupees(max(left, 0)), tax.Rupees(total))})
	}
	return nil
}

// refundLinesOf reads a saved entry's lines for checkRefund.
func refundLinesOf(q *req, tx pgx.Tx, entry uuid.UUID) ([]refundLine, error) {
	rows, err := tx.Query(q.ctx, `SELECT party_id, COALESCE(party_type, ''), (debit * 100)::bigint, (credit * 100)::bigint
		FROM journal_lines WHERE entry_id = $1 ORDER BY line_no`, entry)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (refundLine, error) {
		var l refundLine
		err := r.Scan(&l.partyID, &l.partyType, &l.debit, &l.credit)
		return l, err
	})
}

func parsedRefundLines(p *parsedJournal) []refundLine {
	out := make([]refundLine, len(p.lines))
	for i, l := range p.lines {
		out[i] = refundLine{partyID: l.partyID, partyType: l.partyType, debit: l.debit, credit: l.credit}
	}
	return out
}

// advanceUse is how much of a receipt or payment its allocations and approved refunds use, in
// paise. The caller holds the payment's row lock, so the figures stay true until it commits.
func advanceUse(q *req, tx pgx.Tx, pay uuid.UUID) (allocated, refunded int64, err error) {
	err = tx.QueryRow(q.ctx, `SELECT (COALESCE((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = $1), 0) * 100)::bigint,
		(`+ledger.RefundedOf("$1::uuid")+` * 100)::bigint`, pay).Scan(&allocated, &refunded)
	return allocated, refunded, err
}

// advanceLeft is the one balance rule for refunds and allocations alike: what is set against bills
// and what approved refunds paid back together never pass the receipt or payment's amount.
func advanceLeft(amount, allocated, refunded int64) int64 { return amount - allocated - refunded }
