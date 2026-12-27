package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SourcePumpShift is a closed Fixed Pump shift's cash movements (Duet D3, demo branch only).
const SourcePumpShift = "pump.shift"

// PumpShift posts the cash a closed Fixed Pump shift paid out of its drawer, besides sales and
// collections: a salesman's shortage and a payment to an employee are owed by the employee (Salary
// advances, recovered through payroll); an expense, a return and a transfer out go to the account
// the line names. Each is credited to the branch's cash account. It posts once per shift: a second
// call finds the entry and adds nothing. A shift with no such line posts nothing.
func PumpShift(ctx context.Context, tx pgx.Tx, shiftID, userID uuid.UUID) error {
	var e entry
	var cash *uuid.UUID
	var shiftNo int
	err := tx.QueryRow(ctx, `
		SELECT s.company_id, s.branch_id, d.day, s.shift_no, b.code, p.cash_account_id
		  FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id JOIN branches b ON b.id = s.branch_id
		  LEFT JOIN pump_branches p ON p.branch_id = s.branch_id
		 WHERE s.id = $1`, shiftID).Scan(&e.company, &e.branch, &e.date, &shiftNo, &e.number, &cash)
	if err != nil {
		return err
	}
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`,
		SourcePumpShift, shiftID).Scan(&posted); err != nil || posted {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.kind, (l.amount * 100)::bigint, l.account_id, COALESCE(em.code || ' ' || em.name, ''), l.note
		  FROM pump_cash_lines l LEFT JOIN employees em ON em.id = l.employee_id
		 WHERE l.shift_id = $1 AND l.kind <> 'collection' ORDER BY l.kind, l.id`, shiftID)
	if err != nil {
		return err
	}
	type out struct {
		kind, employee, note string
		amount               int64
		account              *uuid.UUID
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (out, error) {
		var x out
		return x, r.Scan(&x.kind, &x.amount, &x.account, &x.employee, &x.note)
	})
	if err != nil || len(lines) == 0 {
		return err
	}
	if cash == nil {
		return errors.New("ledger: the branch has no cash account for its Fuel station shifts")
	}
	b := e.branch
	e.number = fmt.Sprintf("%s/PUMP/%s/S%d", e.number, e.date.Format("20060102"), shiftNo)
	e.source, e.sourceID = SourcePumpShift, shiftID
	e.narration = fmt.Sprintf("Fuel station shift %d of %s: cash paid out", shiftNo, e.date.Format("02 Jan 2006"))
	var total int64
	for _, l := range lines {
		d := line{branch: b, debit: l.amount}
		switch l.kind {
		case "shortage":
			d.key, d.narration = KeySalaryAdvances, "Cash shortage: "+l.employee
		case "employee_payment":
			d.key, d.narration = KeySalaryAdvances, "Paid to "+l.employee+": "+l.note
		default:
			if l.account == nil {
				return fmt.Errorf("ledger: a %s line of the shift names no account", l.kind)
			}
			d.account, d.narration = *l.account, l.note
		}
		e.lines = append(e.lines, d)
		total += l.amount
	}
	e.lines = append(e.lines, line{account: *cash, branch: b, credit: total})
	return post(ctx, tx, e, userID)
}
