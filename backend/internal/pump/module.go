package pump

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/modguard"
)

func init() { modguard.Register("pump", offGuard) }

// offGuard keeps the Fuel station module on while a company has pump work in flight: an open day
// or shift, a dip or tanker receipt waiting for its check, or a booked delivery order. Switched off,
// nothing is deleted; posted invoices, receipts and stock stay in the books, and switching it on
// again shows every pump record as before.
func offGuard(ctx context.Context, tx pgx.Tx, company uuid.UUID) (string, error) {
	var days, shifts, dips, receipts, orders int
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM pump_days WHERE company_id = $1 AND status = 'open'),
		(SELECT count(*) FROM pump_shifts WHERE company_id = $1 AND status = 'open'),
		(SELECT count(*) FROM pump_dips WHERE company_id = $1 AND status = 'pending'),
		(SELECT count(*) FROM pump_receipts WHERE company_id = $1 AND status = 'pending'),
		(SELECT count(*) FROM pump_orders WHERE company_id = $1 AND status = 'booked')`, company).Scan(&days, &shifts, &dips, &receipts, &orders); err != nil {
		return "", err
	}
	var open []string
	for _, x := range []struct {
		n    int
		what string
	}{{days, "open day(s)"}, {shifts, "open shift(s)"}, {dips, "tank dip(s) waiting for their check"},
		{receipts, "tanker receipt(s) waiting for their check"}, {orders, "booked delivery order(s)"}} {
		if x.n > 0 {
			open = append(open, fmt.Sprintf("%d %s", x.n, x.what))
		}
	}
	if len(open) == 0 {
		return "", nil
	}
	return "Fuel station has " + strings.Join(open, ", ") + ". Close, check or cancel them, then switch the module off; its posted records stay.", nil
}
