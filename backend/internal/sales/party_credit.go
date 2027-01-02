package sales

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PartyCreditHold says why this customer may not take another credit bill now, or "" when they may.
// The decision is party_credit_hold: a manual block, a configured limit, or a bill overdue by more
// than 60 days. An unused override lets one bill through.
func PartyCreditHold(ctx context.Context, tx pgx.Tx, company, customer uuid.UUID, on time.Time, addPaise int64, doc uuid.UUID, consume bool) (string, error) {
	var hold *string
	var docArg any
	if doc != uuid.Nil {
		docArg = doc
	}
	err := tx.QueryRow(ctx, `SELECT party_credit_hold($1, $2, $3::date, $4::numeric / 100, $5, $6)`,
		company, customer, on, addPaise, docArg, consume).Scan(&hold)
	if err != nil {
		return "", err
	}
	if hold == nil {
		return "", nil
	}
	return *hold, nil
}

// CreditBill reports whether a document is on credit. A due date on the document date is cash.
func CreditBill(invoiceDate, dueDate time.Time) bool {
	return dueDate.After(invoiceDate)
}
