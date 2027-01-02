package pump

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/modguard"
)

func init() {
	modguard.Register("pump", offGuard)
	modguard.RegisterCancel(cancelGuard)
}

// cancelGuard refuses to cancel, from the Sales, Finance or Inventory screens, a voucher a pump shift
// posted or counted: its bills, receipts and the stock documents its dips and tanker receipts stand
// on. The shift stays closed on them, so cancelling one would take its sale, cash or stock out of the
// books while the shift still shows them. A wrong bill is corrected with a credit note instead.
func cancelGuard(ctx context.Context, tx pgx.Tx, kind string, id uuid.UUID) (string, error) {
	// Compiled in but never installed: no pump record can stand on anything.
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('pump_shifts') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	var sql string
	switch kind {
	case modguard.SalesInvoice:
		sql = `SELECT s.shift_no, d.day FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id IN (
			SELECT shift_id FROM pump_resolutions WHERE invoice_id = $1 UNION SELECT shift_id FROM pump_credit_slips WHERE invoice_id = $1
			UNION SELECT shift_id FROM pump_counter_sales WHERE invoice_id = $1 UNION SELECT shift_id FROM pump_shift_bills WHERE invoice_id = $1) LIMIT 1`
	case modguard.Payment:
		sql = `SELECT s.shift_no, d.day FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id IN (
			SELECT shift_id FROM pump_tenders WHERE payment_id = $1 UNION SELECT shift_id FROM pump_cash_lines WHERE payment_id = $1) LIMIT 1`
	case modguard.StockDoc:
		var n int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM pump_dips WHERE adjustment_id = $1) + (SELECT count(*) FROM pump_receipts WHERE adjustment_id = $1 OR transfer_id = $1)`, id).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return "A Fuel station tank dip or tanker receipt stands on this document, so it cannot be cancelled here.", nil
		}
		return "", nil
	default:
		return "", nil
	}
	var no int
	var day time.Time
	if err := tx.QueryRow(ctx, sql, id).Scan(&no, &day); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	what := "bill"
	if kind == modguard.Payment {
		what = "receipt"
	}
	msg := fmt.Sprintf("Fuel station shift %d of %s stands on this %s, so it cannot be cancelled here.", no, day.Format("02 Jan 2006"), what)
	if kind == modguard.SalesInvoice {
		msg += " Correct it with a credit note."
	}
	return msg, nil
}

// offGuard keeps the Fuel station module on while a company has pump work in flight: an open day
// or shift, a dip or tanker receipt waiting for its check, or a booked delivery order. Switched off,
// nothing is deleted; posted invoices, receipts and stock stay in the books, and switching it on
// again shows every pump record as before.
func offGuard(ctx context.Context, tx pgx.Tx, company uuid.UUID) (string, error) {
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('pump_shifts') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	var days, shifts, dips, receipts, orders int
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM pump_days WHERE company_id = $1 AND status = 'open'),
		(SELECT count(*) FROM pump_shifts WHERE company_id = $1 AND status IN ('open', 'correction', 'recovery')),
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
