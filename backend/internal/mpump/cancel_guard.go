package mpump

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/modguard"
)

// cancelGuard (MP-11) refuses to cancel, from the Sales or Inventory screens, an invoice or stock
// adjustment a Moving Pump shift close posted and has not reversed. The shift stays closed on it:
// cancelling it there would take the sale or the stock difference out of the books while the shift
// and its reconciliation still show them. The shift's own correction (Day and Shift Correction Mode)
// reverses it and posts afresh; a wrong bill of a closed shift is corrected with a credit note.
func cancelGuard(ctx context.Context, tx pgx.Tx, kind string, id uuid.UUID) (string, error) {
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('mpump_postings') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	var posting string
	switch kind {
	case modguard.SalesInvoice:
		posting = "invoice"
	case modguard.StockDoc:
		posting = "adjustment"
	default:
		return "", nil
	}
	var no int
	var day time.Time
	err := tx.QueryRow(ctx, `SELECT s.shift_no, d.day FROM mpump_postings p JOIN mpump_shifts s ON s.id = p.shift_id JOIN mpump_days d ON d.id = s.day_id
		WHERE p.doc_id = $1 AND p.kind = $2 AND p.reversed_at IS NULL LIMIT 1`, id, posting).Scan(&no, &day)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if kind == modguard.SalesInvoice {
		return fmt.Sprintf("Moving Pump shift %d of %s stands on this bill, so it cannot be cancelled here. Open the shift for correction, or correct the bill with a credit note.", no, day.Format("02 Jan 2006")), nil
	}
	return fmt.Sprintf("Moving Pump shift %d of %s stands on this stock document, so it cannot be cancelled here. Open the shift for correction.", no, day.Format("02 Jan 2006")), nil
}
