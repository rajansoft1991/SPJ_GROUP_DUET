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
	var total int64 // paid out less cash over: what leaves the cash account
	for _, l := range lines {
		d := line{branch: b, debit: l.amount}
		switch l.kind {
		case "excess": // cash over what the shift expects comes in, to the income account it names
			if l.account == nil {
				return errors.New("ledger: a cash over line of the shift names no account")
			}
			e.lines = append(e.lines, line{account: *l.account, branch: b, credit: l.amount, narration: "Cash over: " + l.note})
			total -= l.amount
			continue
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
	switch {
	case total > 0:
		e.lines = append(e.lines, line{account: *cash, branch: b, credit: total})
	case total < 0:
		e.lines = append(e.lines, line{account: *cash, branch: b, debit: -total})
	}
	return post(ctx, tx, e, userID)
}

// SourcePumpSettlement is a card, UPI or fleet card settlement of a Fuel station (Duet D3, demo branch only).
const SourcePumpSettlement = "pump.settlement"

// PumpSettlement posts a settlement: the bank account it arrived in takes the net, the charges
// account the charges, and the clearing account gives up the gross. It posts once: a second call
// finds the entry and adds nothing.
func PumpSettlement(ctx context.Context, tx pgx.Tx, id, userID uuid.UUID) error {
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`,
		SourcePumpSettlement, id).Scan(&posted); err != nil || posted {
		return err
	}
	var e entry
	var from, to uuid.UUID
	var charge *uuid.UUID
	var gross, charges int64
	var ref *string
	if err := tx.QueryRow(ctx, `
		SELECT s.company_id, s.branch_id, s.day, b.code, s.from_account_id, s.to_account_id, (s.gross * 100)::bigint, (s.charges * 100)::bigint, s.charge_account_id, s.reference
		  FROM pump_settlements s JOIN branches b ON b.id = s.branch_id WHERE s.id = $1`, id).
		Scan(&e.company, &e.branch, &e.date, &e.number, &from, &to, &gross, &charges, &charge, &ref); err != nil {
		return err
	}
	e.number = fmt.Sprintf("%s/PSET/%s/%s", e.number, e.date.Format("20060102"), id.String()[:8])
	e.source, e.sourceID = SourcePumpSettlement, id
	e.narration = "Fuel station card and UPI settlement"
	if ref != nil {
		e.narration += ": " + *ref
	}
	b := e.branch
	e.lines = append(e.lines, line{account: to, branch: b, debit: gross - charges, narration: "Settlement received"})
	if charges > 0 {
		if charge == nil {
			return errors.New("ledger: a settlement with charges names no charges account")
		}
		e.lines = append(e.lines, line{account: *charge, branch: b, debit: charges, narration: "Settlement charges"})
	}
	e.lines = append(e.lines, line{account: from, branch: b, credit: gross, narration: "Cleared"})
	return post(ctx, tx, e, userID)
}

// SourcePumpClaim is money recovered on a Fuel station tanker shortage claim (Duet D3, demo branch only).
const SourcePumpClaim = "pump.claim"

// PumpClaim posts a recovered claim: the bank or cash account takes the money, the recovery account
// gives it. It posts once.
func PumpClaim(ctx context.Context, tx pgx.Tx, id, userID uuid.UUID) error {
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`,
		SourcePumpClaim, id).Scan(&posted); err != nil || posted {
		return err
	}
	var e entry
	var acc, rec uuid.UUID
	var amount int64
	var against string
	if err := tx.QueryRow(ctx, `
		SELECT c.company_id, c.branch_id, c.recovered_on, b.code, c.account_id, c.recovery_account_id, (c.recovered * 100)::bigint, c.against
		  FROM pump_claims c JOIN branches b ON b.id = c.branch_id WHERE c.id = $1 AND c.status = 'recovered'`, id).
		Scan(&e.company, &e.branch, &e.date, &e.number, &acc, &rec, &amount, &against); err != nil {
		return err
	}
	e.number = fmt.Sprintf("%s/PCLM/%s/%s", e.number, e.date.Format("20060102"), id.String()[:8])
	e.source, e.sourceID = SourcePumpClaim, id
	e.narration = "Fuel station tanker shortage claim recovered from " + against
	e.lines = []line{{account: acc, branch: e.branch, debit: amount, narration: "Claim recovered"},
		{account: rec, branch: e.branch, credit: amount, narration: "Tanker shortage recovered from " + against}}
	return post(ctx, tx, e, userID)
}
