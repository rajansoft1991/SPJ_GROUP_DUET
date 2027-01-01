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
	var shiftNo, round int
	err := tx.QueryRow(ctx, `
		SELECT s.company_id, s.branch_id, d.day, s.shift_no, b.code, p.cash_account_id, s.correction_round
		  FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id JOIN branches b ON b.id = s.branch_id
		  LEFT JOIN pump_branches p ON p.branch_id = s.branch_id
		 WHERE s.id = $1`, shiftID).Scan(&e.Company, &e.Branch, &e.Date, &shiftNo, &e.Number, &cash, &round)
	if err != nil {
		return err
	}
	var posted bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL AND status <> 'cancelled')`,
		SourcePumpShift, shiftJournalID(shiftID, round)).Scan(&posted); err != nil || posted {
		return err
	}
	// Cash lines besides customers' receipts (those post as Common receipts): a staff member's
	// receipt comes off Salary advances.
	rows, err := tx.Query(ctx, `
		SELECT l.kind, (l.amount * 100)::bigint, l.account_id, COALESCE(em.code || ' ' || em.name, su.name, cu.name, ''), l.note, l.mode, l.supplier_id, l.customer_id, l.employee_id IS NOT NULL, m.account_id
		  FROM pump_cash_lines l LEFT JOIN employees em ON em.id = l.employee_id LEFT JOIN suppliers su ON su.id = l.supplier_id LEFT JOIN customers cu ON cu.id = l.customer_id
		  LEFT JOIN pump_mops m ON m.id = l.mop_id
		 WHERE l.shift_id = $1 AND (l.kind <> 'collection' OR l.customer_id IS NULL) ORDER BY l.kind, l.id`, shiftID)
	if err != nil {
		return err
	}
	type out struct {
		kind, employee, note, mode          string
		amount                              int64
		account, supplier, customer, mopAcc *uuid.UUID
		staff                               bool
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (out, error) {
		var x out
		return x, r.Scan(&x.kind, &x.amount, &x.account, &x.employee, &x.note, &x.mode, &x.supplier, &x.customer, &x.staff, &x.mopAcc)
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
		kind, mode, card, who string
		amount                int64
		customer, mopAcc      *uuid.UUID
		mopKind               string
		staff                 bool
	}
	rows, err = tx.Query(ctx, `SELECT l.kind, COALESCE(l.mode, ''), COALESCE(f.card_name || ' ' || f.card_no, ''), COALESCE(l.particular, ''), (l.amount * 100)::bigint,
		l.customer_id, COALESCE(m.account_id, lm.account_id), COALESCE(m.kind, lm.kind, ''), l.employee_id IS NOT NULL
		FROM pump_fleet_lines l LEFT JOIN pump_fleet_cards f ON f.id = l.card_id LEFT JOIN pump_mops m ON m.id = l.mop_id AND l.kind = 'reconcile'
		LEFT JOIN pump_mops lm ON lm.id = l.mop_id AND l.kind = 'loading'
		WHERE l.shift_id = $1 AND l.kind IN ('own', 'loading', 'reconcile') ORDER BY l.kind, l.id`, shiftID)
	if err != nil {
		return err
	}
	fleet, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fl, error) {
		var x fl
		return x, r.Scan(&x.kind, &x.mode, &x.card, &x.who, &x.amount, &x.customer, &x.mopAcc, &x.mopKind, &x.staff)
	})
	if err != nil {
		return err
	}
	// Credit to staff on the Credit Customer screen: billed to the summary party, owed by the staff
	// member through Salary advances.
	type staffSlip struct {
		who, slip string
		amount    int64
	}
	rows, err = tx.Query(ctx, `SELECT e.code || ' ' || e.name, c.slip_no, (c.amount * 100)::bigint FROM pump_credit_slips c JOIN employees e ON e.id = c.employee_id
		WHERE c.shift_id = $1 ORDER BY c.slip_no`, shiftID)
	if err != nil {
		return err
	}
	staffSlips, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (staffSlip, error) {
		var x staffSlip
		return x, r.Scan(&x.who, &x.slip, &x.amount)
	})
	if err != nil || len(lines) == 0 && len(adjs) == 0 && len(fleet) == 0 && len(staffSlips) == 0 {
		return err
	}
	accs, err := branchAccounts(ctx, tx, e.Branch)
	if err != nil {
		return err
	}
	if cash == nil && len(lines) > 0 {
		return errors.New("fuel station: the branch has no cash account for its Fuel station shifts")
	}
	b := e.Branch
	e.Number = fmt.Sprintf("%s/PUMP/%s/S%d", e.Number, e.Date.Format("20060102"), shiftNo)
	e.Source, e.SourceID = SourcePumpShift, shiftJournalID(shiftID, round)
	if round > 0 {
		e.Number += fmt.Sprintf("/C%d", round)
	}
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
			if l.kind == "reconcile" { // how own-card fuel was paid for: it settles the summary party's sale
				what := "Apna Card Reconcile: " + l.who
				var d ledger.JournalLine
				switch {
				case l.customer != nil:
					d = ledger.JournalLine{Key: ledger.KeyReceivables, PartyType: "customer", PartyID: l.customer}
				case l.staff:
					d = ledger.JournalLine{Key: ledger.KeySalaryAdvances}
				default:
					a, err := accs.forMode(l.mopKind, l.mopAcc)
					if err != nil {
						return err
					}
					d = ledger.JournalLine{Account: a}
				}
				d.Branch, d.Debit, d.Narration = b, l.amount, what
				p := accs.party
				e.Lines = append(e.Lines, d, ledger.JournalLine{Key: ledger.KeyReceivables, Branch: b, Credit: l.amount, Narration: what, PartyType: "customer", PartyID: &p})
				continue
			}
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
			if l.mopAcc != nil {
				into = l.mopAcc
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
	for _, x := range staffSlips {
		what := "Credit to staff " + x.who + ", challan " + x.slip
		p := accs.party
		e.Lines = append(e.Lines, ledger.JournalLine{Key: ledger.KeySalaryAdvances, Branch: b, Debit: x.amount, Narration: what},
			ledger.JournalLine{Key: ledger.KeyReceivables, Branch: b, Credit: x.amount, Narration: what, PartyType: "customer", PartyID: &p})
	}
	var total int64 // paid out less cash over: what leaves the cash account
	for _, l := range lines {
		d := ledger.JournalLine{Branch: b, Debit: l.amount}
		// A cash MOP with an account of its own other than the drawer's books its money there, as the
		// receipts and the drawer count do.
		away := l.mopAcc != nil && (cash == nil || *l.mopAcc != *cash)
		if l.kind == "collection" { // a staff member's Credit Receipt: off Salary advances, into the drawer or the mode's account
			what := "Received from " + l.employee + ": " + l.note
			if l.mode != "cash" || away {
				a, err := accs.forMode(l.mode, l.mopAcc)
				if err != nil {
					return err
				}
				e.Lines = append(e.Lines, ledger.JournalLine{Account: a, Branch: b, Debit: l.amount, Narration: what},
					ledger.JournalLine{Key: ledger.KeySalaryAdvances, Branch: b, Credit: l.amount, Narration: what})
				continue
			}
			e.Lines = append(e.Lines, ledger.JournalLine{Key: ledger.KeySalaryAdvances, Branch: b, Credit: l.amount, Narration: what})
			total -= l.amount
			continue
		}
		switch l.kind {
		case "excess": // cash over what the shift expects comes in, to the income account it names
			if l.account == nil {
				return errors.New("fuel station: a cash over line of the shift names no account")
			}
			e.Lines = append(e.Lines, ledger.JournalLine{Account: *l.account, Branch: b, Credit: l.amount, Narration: "Cash over: " + l.note})
			total -= l.amount
			continue
		case "party_payment": // Payment Made: on the party's account (a supplier's payable, a customer's receivable, a staff member's advance); cash from the drawer, else the mode's account
			d.Narration = "Paid to " + l.employee + ": " + l.note
			switch {
			case l.supplier != nil:
				d.Key, d.PartyType, d.PartyID = ledger.KeyPayables, "supplier", l.supplier
			case l.customer != nil:
				d.Key, d.PartyType, d.PartyID = ledger.KeyReceivables, "customer", l.customer
			default:
				d.Key = ledger.KeySalaryAdvances
			}
			if l.mode != "cash" || away {
				a, err := accs.forMode(l.mode, l.mopAcc)
				if err != nil {
					return err
				}
				e.Lines = append(e.Lines, d, ledger.JournalLine{Account: a, Branch: b, Credit: l.amount, Narration: d.Narration})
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

// shiftJournalID is the source id of a shift's journal in a correction round: the shift itself for the
// first close, and a key of the round after a correction, since a reversed journal keeps its source.
func shiftJournalID(shift uuid.UUID, round int) uuid.UUID {
	if round == 0 {
		return shift
	}
	return pumpKey(fmt.Sprintf("shift#%d", round), shift)
}

// shiftAccounts are a branch's Fuel station accounts, for lines that move money by a mode.
type shiftAccounts struct {
	party                        uuid.UUID
	cash, bank, upi, card, fleet *uuid.UUID
}

func branchAccounts(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (shiftAccounts, error) {
	var a shiftAccounts
	err := tx.QueryRow(ctx, `SELECT customer_id, cash_account_id, bank_account_id, upi_account_id, card_account_id, fleet_account_id FROM pump_branches WHERE branch_id = $1`, branch).
		Scan(&a.party, &a.cash, &a.bank, &a.upi, &a.card, &a.fleet)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, problem(http.StatusConflict, "branch_not_set_up", "Set up the branch in Fuel station setup first.")
	}
	return a, err
}

// forMode is the account money by a mode goes into or out of: the transaction mode's own account,
// else the branch's account for its kind (cheque and transfer: the bank).
func (a shiftAccounts) forMode(mode string, own *uuid.UUID) (uuid.UUID, error) {
	if own != nil {
		return *own, nil
	}
	acc := map[string]*uuid.UUID{"cash": a.cash, "upi": a.upi, "card": a.card, "fleet": a.fleet, "cheque": a.bank, "transfer": a.bank, "account": a.bank}[mode]
	if acc == nil {
		acc = a.bank
	}
	if acc == nil {
		return uuid.Nil, problem(http.StatusConflict, "tender_account_missing", "Choose the cash, bank, UPI and card accounts in Fuel station setup first.")
	}
	return *acc, nil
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
