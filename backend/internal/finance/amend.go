package finance

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// AmendAllocation is one bill or invoice the corrected receipt or payment settles.
type AmendAllocation struct {
	DocID  uuid.UUID
	Amount int64 // paise
}

// AmendReceipt corrects a posted receipt or payment in place. The id, number, date and party stay.
func AmendReceipt(ctx context.Context, tx pgx.Tx, id uuid.UUID, amount int64, allocs []AmendAllocation, meta ledger.AmendMeta) (ledger.Amendment, error) {
	if prior, ok, err := ledger.PriorAmendment(ctx, tx, meta.Company, meta.RequestKey); err != nil || ok {
		return prior, err
	}
	if amount <= 0 {
		return ledger.Amendment{}, ledgerError("validation", "The corrected amount must be more than zero.")
	}
	var status, kind, docType string
	var version int
	var party uuid.UUID
	var date string
	err := tx.QueryRow(ctx, `
		SELECT status, version, kind, party_id, payment_date::text
		  FROM payments WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL FOR UPDATE`, id, meta.Company).
		Scan(&status, &version, &kind, &party, &date)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Amendment{}, ledgerError("not_found", "That receipt or payment is not in this company.")
	}
	if err != nil {
		return ledger.Amendment{}, err
	}
	if status != "posted" {
		return ledger.Amendment{}, ledgerError("not_posted", "Only a posted receipt or payment can be corrected.")
	}
	if version != meta.ExpectedVersion {
		return ledger.Amendment{}, ledgerError("stale", "This receipt or payment changed since it was read.")
	}
	if kind == "receipt" {
		docType = "sales.invoice"
	} else {
		docType = "purchase.bill"
	}
	var allocated int64
	seen := map[uuid.UUID]bool{}
	for _, a := range allocs {
		if a.DocID == uuid.Nil || a.Amount <= 0 || seen[a.DocID] {
			return ledger.Amendment{}, ledgerError("validation", "Each allocation needs one document and an amount.")
		}
		seen[a.DocID] = true
		allocated += a.Amount
	}
	if allocated > amount {
		return ledger.Amendment{}, ledgerError("over_allocated", "The allocations are more than the corrected amount.")
	}
	before, err := paymentSnapshot(ctx, tx, id)
	if err != nil {
		return ledger.Amendment{}, err
	}
	old, err := loadAllocs(ctx, tx, id)
	if err != nil {
		return ledger.Amendment{}, err
	}
	table := "sales_invoices"
	if docType == "purchase.bill" {
		table = "purchase_bills"
	}
	for _, a := range old {
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET amount_paid = amount_paid - $2::numeric WHERE id = $1`, a.DocID, tax.Money(a.Amount)); err != nil {
			return ledger.Amendment{}, err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM payment_allocations WHERE payment_id = $1`, id); err != nil {
		return ledger.Amendment{}, err
	}
	for _, a := range allocs {
		var open int64
		var docParty uuid.UUID
		var st string
		q := `SELECT status, customer_id, ((total - amount_paid - amount_credited) * 100)::bigint FROM sales_invoices WHERE id = $1 AND company_id = $2 FOR UPDATE`
		if docType == "purchase.bill" {
			q = `SELECT status, supplier_id, ((total - amount_paid - amount_credited - tds_amount) * 100)::bigint FROM purchase_bills WHERE id = $1 AND company_id = $2 FOR UPDATE`
		}
		if err := tx.QueryRow(ctx, q, a.DocID, meta.Company).Scan(&st, &docParty, &open); err != nil {
			return ledger.Amendment{}, err
		}
		if st != "posted" || docParty != party {
			return ledger.Amendment{}, ledgerError("party_mismatch", "An allocation must settle a posted document of the same party.")
		}
		if a.Amount > open {
			return ledger.Amendment{}, ledgerError("over_allocated", "An allocation is more than the document still owes.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1, $2, $3, $4, $5::numeric)`,
			id, meta.Company, docType, a.DocID, tax.Money(a.Amount)); err != nil {
			return ledger.Amendment{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET amount_paid = amount_paid + $2::numeric WHERE id = $1`, a.DocID, tax.Money(a.Amount)); err != nil {
			return ledger.Amendment{}, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE payments SET amount = $2::numeric, version = version + 1, updated_by = $3, updated_at = now() WHERE id = $1`,
		id, tax.Money(amount), meta.User); err != nil {
		return ledger.Amendment{}, err
	}
	if err := ledger.ReplacePaymentJournal(ctx, tx, id, meta.User); err != nil {
		return ledger.Amendment{}, err
	}
	after, err := paymentSnapshot(ctx, tx, id)
	if err != nil {
		return ledger.Amendment{}, err
	}
	return ledger.RecordAmendment(ctx, tx, meta, "finance.payment", id, before, after)
}

func ledgerError(code, msg string) error { return &ledger.AmendError{Code: code, Msg: msg} }

func loadAllocs(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]AmendAllocation, error) {
	rows, err := tx.Query(ctx, `SELECT doc_id, (amount * 100)::bigint FROM payment_allocations WHERE payment_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AmendAllocation
	for rows.Next() {
		var a AmendAllocation
		if err := rows.Scan(&a.DocID, &a.Amount); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func paymentSnapshot(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var number, date, amount, status string
	var version int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(payment_no, ''), payment_date::text, amount::text, status, version FROM payments WHERE id = $1`, id).
		Scan(&number, &date, &amount, &status, &version); err != nil {
		return nil, err
	}
	allocs, err := loadAllocs(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"number": number, "date": date, "amount": amount, "status": status, "version": version, "allocations": allocs}, nil
}
