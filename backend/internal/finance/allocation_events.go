package finance

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// recordAllocationEvents keeps the dated history an earlier as-on report reads. direction 1
// settles the document; -1 takes that settlement back. The rows are never updated or deleted.
func recordAllocationEvents(ctx context.Context, tx pgx.Tx, company, payment, user uuid.UUID, docType string, on time.Time, direction int, allocs []allocation) error {
	for _, a := range allocs {
		if a.amount <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocation_events
			(company_id, payment_id, doc_type, doc_id, amount, direction, effective_on, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8)`,
			company, payment, docType, a.docID, tax.Money(a.amount), direction, on, user); err != nil {
			return err
		}
	}
	return nil
}
