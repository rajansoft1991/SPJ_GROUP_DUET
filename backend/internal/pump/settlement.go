package pump

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// ---------- Card, UPI and fleet card settlements ----------

// A settlement is the bank or the oil company paying out what card, UPI or fleet card tenders left
// in a clearing account: the gross leaves the clearing account, the net arrives in the bank, and the
// charges kept back (MDR, a fleet card's fee) go to an expense account. It posts a journal through
// the shared ledger on the day the money arrived.

type settlementInput struct {
	BranchID        string  `json:"branchId"`
	Day             string  `json:"day"`
	Mode            string  `json:"mode"`            // upi, card or fleet: whose tenders it clears
	RequestKey      string  `json:"requestKey"`      // the client's key for this submit: a retry gets the same settlement back
	FromAccountID   string  `json:"fromAccountId"`   // the clearing account the tenders wait in; empty: the mode's own
	ToAccountID     string  `json:"toAccountId"`     // the bank account the money arrived in
	Gross           tax.Dec `json:"gross"`           // what leaves the clearing account
	Charges         tax.Dec `json:"charges"`         // kept back by the bank or the oil company
	ChargeAccountID string  `json:"chargeAccountId"` // the expense account the charges go to
	Reference       string  `json:"reference"`       // the bank's or the oil company's settlement number
}

func (h *Handler) createSettlement(w http.ResponseWriter, r *http.Request) {
	var in settlementInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil {
		f["branchId"] = "Choose a branch."
	}
	day, err := time.Parse("2006-01-02", in.Day)
	if err != nil || day.After(tax.Today()) {
		f["day"] = "Give the day the money arrived, up to today."
	}
	parse := func(s, field, msg string) uuid.UUID {
		id, err := uuid.Parse(s)
		if err != nil {
			f[field] = msg
		}
		return id
	}
	if in.Mode != "upi" && in.Mode != "card" && in.Mode != "fleet" {
		f["mode"] = "Choose UPI, card or fleet card."
	}
	var key *uuid.UUID
	if in.RequestKey != "" {
		k := parse(in.RequestKey, "requestKey", "Send the request key as a UUID.")
		key = &k
	}
	var from uuid.UUID
	if in.FromAccountID != "" {
		from = parse(in.FromAccountID, "fromAccountId", "Choose the clearing account the tenders wait in.")
	}
	to := parse(in.ToAccountID, "toAccountId", "Choose the bank account the money arrived in.")
	gross := money(in.Gross, f, "gross")
	var charges int64
	if in.Charges != "" {
		charges = money(in.Charges, f, "charges")
	}
	var chargeAcc *uuid.UUID
	if charges > 0 {
		id := parse(in.ChargeAccountID, "chargeAccountId", "Choose the expense account the charges go to.")
		chargeAcc = &id
	}
	ref := strings.TrimSpace(in.Reference)
	if n := len([]rune(ref)); n == 0 || n > 60 {
		f["reference"] = "Give the bank's or oil company's settlement number, up to 60 characters."
	}
	if _, bad := f["gross"]; !bad && (gross <= 0 || charges < 0 || charges >= gross) {
		f["gross"] = "Give the gross settled; the charges are less than it."
	}
	if from == to && from != uuid.Nil {
		f["toAccountId"] = "The money arrives in another account than the clearing account."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResDay, authz.Approve, branch) {
		reply(w, r, errNoAccess)
		return
	}
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	replayed := false
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		// A retry of the same submit gets the settlement it made, and posts nothing more.
		if key != nil {
			if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('pump.settlement.key:' || $1::text, 0))`, key.String()); err != nil {
				return err
			}
			var same bool
			err := tx.QueryRow(q.ctx, `SELECT id, branch_id = $3 AND mode = $4 AND gross = $5::numeric / 100 AND charges = $6::numeric / 100 AND lower(reference) = lower($7)
				AND day = $8 AND to_account_id = $9 AND ($10::uuid IS NULL OR from_account_id = $10) AND charge_account_id IS NOT DISTINCT FROM $11
				FROM pump_settlements WHERE company_id = $1 AND request_key = $2`, q.company, *key, branch, in.Mode, gross, charges, ref,
				day, to, nullUUID(from), chargeAcc).Scan(&out.ID, &same)
			if err == nil {
				if !same {
					return problem(http.StatusConflict, "request_key_reused", "This request key was already used for a settlement with another day, account, amount or number; nothing was posted. Send a new key for a new settlement.")
				}
				replayed = true
				return nil
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		// The mode's own clearing account: card and UPI wait in theirs (or the bank account), fleet cards in the fleet account.
		var own *uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT CASE $2 WHEN 'upi' THEN COALESCE(upi_account_id, bank_account_id) WHEN 'card' THEN COALESCE(card_account_id, bank_account_id)
			ELSE fleet_account_id END FROM pump_branches WHERE branch_id = $1 AND company_id = $3`, branch, in.Mode, q.company).Scan(&own); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if own == nil {
			return fieldErrors{"mode": "Choose the " + strings.ToUpper(in.Mode) + " account in Fuel station setup first."}
		}
		if from == uuid.Nil {
			from = *own
		} else if from != *own {
			return fieldErrors{"fromAccountId": "The branch's " + strings.ToUpper(in.Mode) + " tenders wait in another account; settle them from there."}
		}
		if from == to {
			return fieldErrors{"toAccountId": "The money arrives in another account than the clearing account."}
		}
		// One settlement of a clearing account at a time, so two submits cannot both take the same money.
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('pump.settlement:' || $1::text || ':' || $2::text, 0))`, from.String(), branch.String()); err != nil {
			return err
		}
		// and never while a shift whose money it would take is being taken back (settlementDependency).
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('pump.settlement.mode:' || $1::text || ':' || $2::text, 0))`, branch.String(), in.Mode); err != nil {
			return err
		}
		// A shift in recovery up to that day had its tenders' postings cancelled by an earlier version's
		// reopen: what it holds of this mode is neither counted nor taken until it is recovered (FPR-03).
		var recovery int
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT s.shift_no FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
			WHERE d.branch_id = $1 AND s.status = 'recovery' AND d.day <= $3 AND (EXISTS (SELECT 1 FROM pump_tenders t WHERE t.shift_id = s.id AND t.mode = $2)
			   OR $2 = 'fleet' AND EXISTS (SELECT 1 FROM pump_fleet_lines l WHERE l.shift_id = s.id AND l.kind IN ('fleet', 'own', 'loading')))
			ORDER BY s.opened_at LIMIT 1), 0)`, branch, in.Mode, day).Scan(&recovery); err != nil {
			return err
		}
		if recovery != 0 {
			return recoveryRequired(recovery)
		}
		// and a shift in correction whose retained postings no longer stand as recorded (FPR-04).
		rows, err := tx.Query(q.ctx, `SELECT s.id, s.shift_no, s.correction_round FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
			WHERE d.branch_id = $1 AND s.status = 'correction' AND d.day <= $3 AND (EXISTS (SELECT 1 FROM pump_tenders t WHERE t.shift_id = s.id AND t.mode = $2)
			   OR $2 = 'fleet' AND EXISTS (SELECT 1 FROM pump_fleet_lines l WHERE l.shift_id = s.id AND l.kind IN ('fleet', 'own', 'loading')))
			ORDER BY s.opened_at`, branch, in.Mode, day)
		if err != nil {
			return err
		}
		type corr struct {
			id        uuid.UUID
			no, round int
		}
		cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (corr, error) {
			var c corr
			err := r.Scan(&c.id, &c.no, &c.round)
			return c, err
		})
		if err != nil {
			return err
		}
		for _, c := range cs {
			if reasons, err := postingEvidence(q, tx, c.id, c.round); err != nil {
				return err
			} else if len(reasons) > 0 {
				return inconsistentRecovery(c.no, reasons)
			}
		}
		var dup bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_settlements WHERE branch_id = $1 AND mode = $2 AND lower(reference) = lower($3) AND reversed_at IS NULL)`,
			branch, in.Mode, ref).Scan(&dup); err != nil {
			return err
		}
		if dup {
			return fieldErrors{"reference": "A settlement with this number is already posted for " + strings.ToUpper(in.Mode) + " at this branch."}
		}
		for field, acc := range map[string]uuid.UUID{"fromAccountId": from, "toAccountId": to} {
			if msg, err := checkCashAccount(q, tx, acc, branch); err != nil {
				return err
			} else if msg != "" {
				return fieldErrors{field: msg}
			}
		}
		if chargeAcc != nil {
			var group string
			var active bool
			err := tx.QueryRow(q.ctx, `SELECT group_code, is_active FROM accounts WHERE id = $1 AND company_id = $2`, *chargeAcc, q.company).Scan(&group, &active)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && (group != "direct_expenses" && group != "indirect_expenses" || !active) {
				return fieldErrors{"chargeAccountId": "Choose an active expense account for the charges."}
			} else if err != nil {
				return err
			}
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
			return err
		}
		// A settlement takes no more than the mode's own unsettled money at the branch: its tenders of
		// closed shifts up to that day, less its live settlements. The account's balance is no measure,
		// because a bank account shared by modes, or by other money, holds more than these tenders.
		var tendered, settled int64
		if err := tx.QueryRow(q.ctx, `SELECT
			(`+modeTenderedSQL("$1", "$2", "d.day <= $3")+` * 100)::bigint,
			(COALESCE((SELECT sum(x.gross) FROM pump_settlements x WHERE x.branch_id = $1 AND x.mode = $2 AND x.reversed_at IS NULL), 0) * 100)::bigint`,
			branch, in.Mode, day).Scan(&tendered, &settled); err != nil {
			return err
		}
		if outstanding := tendered - settled; gross > outstanding {
			return fieldErrors{"gross": "Unsettled " + strings.ToUpper(in.Mode) + " tenders at this branch up to that day come to ₹" + tax.Money(max(outstanding, 0)) +
				"; a settlement takes no more than that, whatever else the account holds."}
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_settlements (id, company_id, branch_id, day, mode, from_account_id, to_account_id, gross, charges, charge_account_id, reference, request_key, created_by)
			VALUES ($1, $2, $3, $4, $12, $5, $6, $7::numeric / 100, $8::numeric / 100, $9, $10, $13, $11)`,
			out.ID, q.company, branch, day, from, to, gross, charges, chargeAcc, ref, q.p.UserID, in.Mode, key); err != nil {
			return err
		}
		if err := journalSettlement(q.ctx, tx, out.ID, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "settlement_posted", "pump_settlement", out.ID.String(), map[string]any{"gross": tax.Money(gross), "charges": tax.Money(charges), "reference": ref})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if replayed {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// reverseSettlement takes back a settlement posted wrongly: a journal linked to the original posts
// on the reversal day, the original row and journal stay, and the money waits in the clearing account
// again.
func (h *Handler) reverseSettlement(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "settlementID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 200 {
		reply(w, r, fieldErrors{"reason": "Say why it is reversed, in 3 to 200 characters."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var reversed bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, reversed_at IS NOT NULL FROM pump_settlements WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &reversed); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, branch) {
			return errNoAccess
		}
		if reversed {
			return problem(http.StatusConflict, "already_reversed", "This settlement is already reversed.")
		}
		today := tax.Today()
		if err := ledger.CheckOpen(q.ctx, tx, q.company, today); err != nil {
			return err
		}
		if err := ledger.ReverseOn(q.ctx, tx, SourcePumpSettlement, id, q.p.UserID, reason, &today); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_settlements SET reversed_at = now(), reversed_by = $2, reverse_reason = $3 WHERE id = $1`, id, q.p.UserID, reason); err != nil {
			return err
		}
		q.audit(tx, "settlement_reversed", "pump_settlement", id.String(), map[string]any{"reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listSettlements lists a branch's settlements in a period, with what each clearing account still
// holds today.
func (h *Handler) listSettlements(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	f := fieldErrors{}
	branch, err := uuid.Parse(v.Get("branch"))
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		f["to"] = "Choose dates at most a year apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		ID        uuid.UUID `json:"id"`
		Day       string    `json:"day"`
		Mode      string    `json:"mode"`
		Reversed  *string   `json:"reversed"` // why, when it was reversed
		From      string    `json:"from"`
		To        string    `json:"to"`
		Gross     string    `json:"gross"`
		Charges   string    `json:"charges"`
		Net       string    `json:"net"`
		Reference *string   `json:"reference"`
		EntryNo   *string   `json:"entryNo"`
	}
	type pending struct {
		Mode        string `json:"mode"`
		Account     string `json:"account"`
		Tendered    string `json:"tendered"`    // the mode's tenders of closed shifts at the branch
		Settled     string `json:"settled"`     // gross of its live settlements
		Outstanding string `json:"outstanding"` // tendered less settled: what a settlement may still take
		Reversed    string `json:"reversed"`    // gross of its settlements reversed (their money waits again)
		Balance     string `json:"balance"`     // what the clearing account holds at the branch (a shared bank account holds other money too)
	}
	out := struct {
		Rows    []row     `json:"rows"`
		Pending []pending `json:"pending"`
		// Shifts needing recovery at the branch: their money is in no tendered or outstanding figure
		// and no settlement takes it until they are recovered (FPR-12).
		Recovery     []recoveryRow `json:"recovery"`
		RecoveryNote string        `json:"recoveryNote,omitempty"`
	}{Rows: []row{}, Pending: []pending{}}
	q := begin(r)
	err = h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT s.id, s.day::text, s.mode, s.reverse_reason, fa.code || ' ' || fa.name, ta.code || ' ' || ta.name, s.gross::text, s.charges::text, (s.gross - s.charges)::text, s.reference, j.entry_no
			  FROM pump_settlements s JOIN accounts fa ON fa.id = s.from_account_id JOIN accounts ta ON ta.id = s.to_account_id
			  LEFT JOIN journal_entries j ON j.source = $4 AND j.source_id = s.id AND j.reversal_of IS NULL
			 WHERE s.branch_id = $1 AND s.day BETWEEN $2 AND $3 ORDER BY s.day, s.created_at`, branch, from, to, SourcePumpSettlement)
		if err != nil {
			return err
		}
		out.Rows, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Day, &x.Mode, &x.Reversed, &x.From, &x.To, &x.Gross, &x.Charges, &x.Net, &x.Reference, &x.EntryNo)
		})
		if err != nil {
			return err
		}
		rec, err := recoveryShifts(q, tx, branch, time.Time{}, time.Time{})
		if err != nil {
			return err
		}
		out.Recovery, out.RecoveryNote = rec, recoveryNote(rec)
		// Each mode's clearing account: what its tenders brought in, what settlements took out, and
		// what the account still holds at the branch. A mode that shares the bank account shows the
		// bank's balance, which other money moves too.
		rows, err = tx.Query(q.ctx, `
			WITH m(mode, account_id) AS (
			  SELECT 'upi', COALESCE(upi_account_id, bank_account_id) FROM pump_branches WHERE branch_id = $1
			  UNION ALL SELECT 'card', COALESCE(card_account_id, bank_account_id) FROM pump_branches WHERE branch_id = $1
			  UNION ALL SELECT 'fleet', fleet_account_id FROM pump_branches WHERE branch_id = $1)
			SELECT m.mode, a.code || ' ' || a.name,
			       `+modeTenderedSQL("$1", "m.mode", "s.id <> ALL ($2::uuid[])")+`::text,
			       COALESCE((SELECT sum(x.gross) FROM pump_settlements x WHERE x.branch_id = $1 AND x.mode = m.mode AND x.reversed_at IS NULL), 0)::text,
			       (`+modeTenderedSQL("$1", "m.mode", "s.id <> ALL ($2::uuid[])")+`
			        - COALESCE((SELECT sum(x.gross) FROM pump_settlements x WHERE x.branch_id = $1 AND x.mode = m.mode AND x.reversed_at IS NULL), 0))::text,
			       COALESCE((SELECT sum(x.gross) FROM pump_settlements x WHERE x.branch_id = $1 AND x.mode = m.mode AND x.reversed_at IS NOT NULL), 0)::text,
			       COALESCE((SELECT sum(l.debit - l.credit) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id
			                  WHERE l.account_id = a.id AND l.branch_id = $1 AND j.status = 'posted'), 0)::text
			  FROM m JOIN accounts a ON a.id = m.account_id ORDER BY m.mode`, branch, recoveryIDs(rec))
		if err != nil {
			return err
		}
		out.Pending, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (pending, error) {
			var x pending
			return x, r.Scan(&x.Mode, &x.Account, &x.Tendered, &x.Settled, &x.Outstanding, &x.Reversed, &x.Balance)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// modeTenderedSQL is the money a mode's closed shifts left in its clearing account at a branch, in
// rupees: the mode's tenders and, for fleet cards, the fleet customers' fuel and the own-card draws
// the oil company credits, less the Cash Loading it debits. dayCond limits the shifts' days (d.day).
func modeTenderedSQL(branch, mode, dayCond string) string {
	return `(COALESCE((SELECT sum(t.amount) FROM pump_tenders t JOIN pump_shifts s ON s.id = t.shift_id JOIN pump_days d ON d.id = s.day_id
		WHERE d.branch_id = ` + branch + ` AND s.status IN ('closed', 'correction') AND t.mode = ` + mode + ` AND ` + dayCond + `), 0)
	+ CASE WHEN ` + mode + ` = 'fleet' THEN COALESCE((SELECT sum(CASE WHEN l.kind = 'loading' THEN -l.amount ELSE l.amount END) FROM pump_fleet_lines l
		JOIN pump_shifts s ON s.id = l.shift_id JOIN pump_days d ON d.id = s.day_id
		WHERE d.branch_id = ` + branch + ` AND s.status IN ('closed', 'correction') AND l.kind IN ('fleet', 'own', 'loading') AND ` + dayCond + `), 0) ELSE 0 END)`
}

func nullUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
