package pump

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/ledger"
)

// The Fuel station's journals, built from its own records and posted through the shared ledger's
// plug-in posting (ledger.PostJournal): the ledger itself knows nothing of the module.

func init() {
	ledger.RegisterSource(SourcePumpShift, "Fuel station shift")
	ledger.RegisterSource(SourcePumpSettlement, "Fuel station settlement")
	ledger.RegisterSource(SourcePumpClaim, "Fuel station shortage claim")
	ledger.RegisterSource(SourcePumpCashDiff, "Fuel station cash difference")
}

// SourcePumpShift is a closed Fixed Pump shift's cash movements (Duet D3, demo branch only).
const SourcePumpShift = "pump.shift"

// PumpShift posts the cash a closed Fixed Pump shift paid out of its drawer, besides sales and
// collections: a salesman's shortage and a payment to an employee are owed by the employee (Salary
// advances, recovered through payroll); an expense, a return and a transfer out go to the account
// the line names. Each is credited to the branch's cash account. It posts once per shift: a second
// call finds the entry and adds nothing. A shift with no such line posts nothing.
func journalShift(ctx context.Context, tx pgx.Tx, shiftID, userID uuid.UUID) error {
	var e ledger.Journal
	var cash *uuid.UUID
	var shiftNo int
	err := tx.QueryRow(ctx, `
		SELECT s.company_id, s.branch_id, d.day, s.shift_no, b.code, p.cash_account_id
		  FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id JOIN branches b ON b.id = s.branch_id
		  LEFT JOIN pump_branches p ON p.branch_id = s.branch_id
		 WHERE s.id = $1`, shiftID).Scan(&e.Company, &e.Branch, &e.Date, &shiftNo, &e.Number, &cash)
	if err != nil {
		return err
	}
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`,
		SourcePumpShift, shiftID).Scan(&posted); err != nil || posted {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.kind, (l.amount * 100)::bigint, l.account_id, COALESCE(em.code || ' ' || em.name, su.name, ''), l.note, l.mode, l.supplier_id
		  FROM pump_cash_lines l LEFT JOIN employees em ON em.id = l.employee_id LEFT JOIN suppliers su ON su.id = l.supplier_id
		 WHERE l.shift_id = $1 AND l.kind <> 'collection' ORDER BY l.kind, l.id`, shiftID)
	if err != nil {
		return err
	}
	type out struct {
		kind, employee, note, mode string
		amount                     int64
		account, supplier          *uuid.UUID
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (out, error) {
		var x out
		return x, r.Scan(&x.kind, &x.amount, &x.account, &x.employee, &x.note, &x.mode, &x.supplier)
	})
	if err != nil {
		return err
	}
	// Rounding off and invoice differences: the summary party's account against profit and loss.
	type adj struct {
		kind    string
		amount  int64
		account uuid.UUID
		note    string
	}
	rows, err = tx.Query(ctx, `SELECT kind, (amount * 100)::bigint, account_id, COALESCE(note, '') FROM pump_adjustments WHERE shift_id = $1 ORDER BY kind, id`, shiftID)
	if err != nil {
		return err
	}
	adjs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (adj, error) {
		var x adj
		return x, r.Scan(&x.kind, &x.amount, &x.account, &x.note)
	})
	if err != nil {
		return err
	}
	// Own Party draws and Cash Loading: both with the oil company's fleet card clearing account.
	type fl struct {
		kind, mode, card string
		amount           int64
	}
	rows, err = tx.Query(ctx, `SELECT l.kind, COALESCE(l.mode, ''), f.card_name || ' ' || f.card_no, (l.amount * 100)::bigint FROM pump_fleet_lines l JOIN pump_fleet_cards f ON f.id = l.card_id
		WHERE l.shift_id = $1 AND l.kind IN ('own', 'loading') ORDER BY l.kind, l.id`, shiftID)
	if err != nil {
		return err
	}
	fleet, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fl, error) {
		var x fl
		return x, r.Scan(&x.kind, &x.mode, &x.card, &x.amount)
	})
	if err != nil || len(lines) == 0 && len(adjs) == 0 && len(fleet) == 0 {
		return err
	}
	if cash == nil && len(lines) > 0 {
		return errors.New("fuel station: the branch has no cash account for its Fuel station shifts")
	}
	b := e.Branch
	e.Number = fmt.Sprintf("%s/PUMP/%s/S%d", e.Number, e.Date.Format("20060102"), shiftNo)
	e.Source, e.SourceID = SourcePumpShift, shiftID
	e.Narration = fmt.Sprintf("Fuel station shift %d of %s: cash paid out", shiftNo, e.Date.Format("02 Jan 2006"))
	if len(lines) == 0 {
		e.Narration = fmt.Sprintf("Fuel station shift %d of %s: fleet cards and differences", shiftNo, e.Date.Format("02 Jan 2006"))
	}
	if len(fleet) > 0 {
		var clearing, bank, own *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT fleet_account_id, bank_account_id, own_card_account_id FROM pump_branches WHERE branch_id = $1`, b).Scan(&clearing, &bank, &own); err != nil {
			return err
		}
		if clearing == nil {
			return problem(http.StatusConflict, "tender_account_missing", "Choose the fleet card clearing account in Fuel station setup first; own card draws and Cash Loading go through it.")
		}
		for _, l := range fleet {
			if l.kind == "own" { // the oil company will pay for the fuel; the money on the own card is spent
				if own == nil {
					return problem(http.StatusConflict, "own_card_account_missing", "Choose the account that keeps the money on your own fleet cards (Fleet cards) first.")
				}
				e.Lines = append(e.Lines, ledger.JournalLine{Account: *clearing, Branch: b, Debit: l.amount, Narration: "Own card " + l.card},
					ledger.JournalLine{Account: *own, Branch: b, Credit: l.amount, Narration: "Own card " + l.card})
				continue
			}
			// Cash Loading: the money comes in; the oil company takes it from the pump next day.
			into := cash
			if l.mode != "cash" {
				into = bank
			}
			if into == nil {
				return problem(http.StatusConflict, "tender_account_missing", "Choose the cash and bank accounts in Fuel station setup first; Cash Loading is received there.")
			}
			e.Lines = append(e.Lines, ledger.JournalLine{Account: *into, Branch: b, Debit: l.amount, Narration: "Cash Loading " + l.card},
				ledger.JournalLine{Account: *clearing, Branch: b, Credit: l.amount, Narration: "Cash Loading " + l.card})
		}
	}
	if len(adjs) > 0 {
		var party uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT customer_id FROM pump_branches WHERE branch_id = $1`, b).Scan(&party); err != nil {
			return err
		}
		for _, a := range adjs {
			what := "Rounding off"
			if a.kind == "difference" {
				what = "Oil company invoice difference"
			}
			if a.note != "" {
				what += ": " + a.note
			}
			p := party
			if a.amount > 0 { // collected less than the nozzle sale: an expense, and the summary party owes it no more
				e.Lines = append(e.Lines, ledger.JournalLine{Account: a.account, Branch: b, Debit: a.amount, Narration: what},
					ledger.JournalLine{Key: ledger.KeyReceivables, Branch: b, Credit: a.amount, Narration: what, PartyType: "customer", PartyID: &p})
			} else { // collected more: an income, and the summary party's account takes it back
				e.Lines = append(e.Lines, ledger.JournalLine{Key: ledger.KeyReceivables, Branch: b, Debit: -a.amount, Narration: what, PartyType: "customer", PartyID: &p},
					ledger.JournalLine{Account: a.account, Branch: b, Credit: -a.amount, Narration: what})
			}
		}
	}
	var total int64 // paid out less cash over: what leaves the cash account
	for _, l := range lines {
		d := ledger.JournalLine{Branch: b, Debit: l.amount}
		switch l.kind {
		case "excess": // cash over what the shift expects comes in, to the income account it names
			if l.account == nil {
				return errors.New("fuel station: a cash over line of the shift names no account")
			}
			e.Lines = append(e.Lines, ledger.JournalLine{Account: *l.account, Branch: b, Credit: l.amount, Narration: "Cash over: " + l.note})
			total -= l.amount
			continue
		case "party_payment": // Payment Made: on the party's account; cash from the drawer, else from the bank
			d.Key, d.Narration, d.PartyType, d.PartyID = ledger.KeyPayables, "Paid to "+l.employee+": "+l.note, "supplier", l.supplier
			if l.mode != "cash" {
				var bank *uuid.UUID
				if err := tx.QueryRow(ctx, `SELECT bank_account_id FROM pump_branches WHERE branch_id = $1`, b).Scan(&bank); err != nil {
					return err
				}
				if bank == nil {
					return problem(http.StatusConflict, "tender_account_missing", "Choose the bank account in Fuel station setup first; payments not in cash go out of it.")
				}
				e.Lines = append(e.Lines, d, ledger.JournalLine{Account: *bank, Branch: b, Credit: l.amount, Narration: d.Narration})
				continue
			}
		case "shortage":
			d.Key, d.Narration = ledger.KeySalaryAdvances, "Cash shortage: "+l.employee
		case "employee_payment":
			d.Key, d.Narration = ledger.KeySalaryAdvances, "Paid to "+l.employee+": "+l.note
		default:
			if l.account == nil {
				return fmt.Errorf("fuel station: a %s line of the shift names no account", l.kind)
			}
			d.Account, d.Narration = *l.account, l.note
		}
		e.Lines = append(e.Lines, d)
		total += l.amount
	}
	switch {
	case total > 0:
		e.Lines = append(e.Lines, ledger.JournalLine{Account: *cash, Branch: b, Credit: total})
	case total < 0:
		e.Lines = append(e.Lines, ledger.JournalLine{Account: *cash, Branch: b, Debit: -total})
	}
	return ledger.PostJournal(ctx, tx, e, userID)
}

// SourcePumpCashDiff is the approved resolution of a difference between cash handed to the day
// manager and their count (schema 2).
const SourcePumpCashDiff = "pump.cashdiff"

// SourcePumpSettlement is a card, UPI or fleet card settlement of a Fuel station (Duet D3, demo branch only).
const SourcePumpSettlement = "pump.settlement"

// PumpSettlement posts a settlement: the bank account it arrived in takes the net, the charges
// account the charges, and the clearing account gives up the gross. It posts once: a second call
// finds the entry and adds nothing.
func journalSettlement(ctx context.Context, tx pgx.Tx, id, userID uuid.UUID) error {
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`,
		SourcePumpSettlement, id).Scan(&posted); err != nil || posted {
		return err
	}
	var e ledger.Journal
	var from, to uuid.UUID
	var charge *uuid.UUID
	var gross, charges int64
	var ref *string
	if err := tx.QueryRow(ctx, `
		SELECT s.company_id, s.branch_id, s.day, b.code, s.from_account_id, s.to_account_id, (s.gross * 100)::bigint, (s.charges * 100)::bigint, s.charge_account_id, s.reference
		  FROM pump_settlements s JOIN branches b ON b.id = s.branch_id WHERE s.id = $1`, id).
		Scan(&e.Company, &e.Branch, &e.Date, &e.Number, &from, &to, &gross, &charges, &charge, &ref); err != nil {
		return err
	}
	e.Number = fmt.Sprintf("%s/PSET/%s/%s", e.Number, e.Date.Format("20060102"), id.String()[:8])
	e.Source, e.SourceID = SourcePumpSettlement, id
	e.Narration = "Fuel station card and UPI settlement"
	if ref != nil {
		e.Narration += ": " + *ref
	}
	b := e.Branch
	e.Lines = append(e.Lines, ledger.JournalLine{Account: to, Branch: b, Debit: gross - charges, Narration: "Settlement received"})
	if charges > 0 {
		if charge == nil {
			return errors.New("fuel station: a settlement with charges names no charges account")
		}
		e.Lines = append(e.Lines, ledger.JournalLine{Account: *charge, Branch: b, Debit: charges, Narration: "Settlement charges"})
	}
	e.Lines = append(e.Lines, ledger.JournalLine{Account: from, Branch: b, Credit: gross, Narration: "Cleared"})
	return ledger.PostJournal(ctx, tx, e, userID)
}

// SourcePumpClaim is money recovered on a Fuel station tanker shortage claim (Duet D3, demo branch only).
const SourcePumpClaim = "pump.claim"

// PumpClaim posts a recovered claim: the bank or cash account takes the money, the recovery account
// gives it. It posts once.
func journalClaim(ctx context.Context, tx pgx.Tx, id, userID uuid.UUID) error {
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL)`,
		SourcePumpClaim, id).Scan(&posted); err != nil || posted {
		return err
	}
	var e ledger.Journal
	var acc, rec uuid.UUID
	var amount int64
	var against string
	if err := tx.QueryRow(ctx, `
		SELECT c.company_id, c.branch_id, c.recovered_on, b.code, c.account_id, c.recovery_account_id, (c.recovered * 100)::bigint, c.against
		  FROM pump_claims c JOIN branches b ON b.id = c.branch_id WHERE c.id = $1 AND c.status = 'recovered'`, id).
		Scan(&e.Company, &e.Branch, &e.Date, &e.Number, &acc, &rec, &amount, &against); err != nil {
		return err
	}
	e.Number = fmt.Sprintf("%s/PCLM/%s/%s", e.Number, e.Date.Format("20060102"), id.String()[:8])
	e.Source, e.SourceID = SourcePumpClaim, id
	e.Narration = "Fuel station tanker shortage claim recovered from " + against
	e.Lines = []ledger.JournalLine{{Account: acc, Branch: e.Branch, Debit: amount, Narration: "Claim recovered"},
		{Account: rec, Branch: e.Branch, Credit: amount, Narration: "Tanker shortage recovered from " + against}}
	return ledger.PostJournal(ctx, tx, e, userID)
}
