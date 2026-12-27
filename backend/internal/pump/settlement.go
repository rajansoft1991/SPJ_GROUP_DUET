package pump

import (
	"errors"
	"net/http"
	"strings"
	"time"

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
	FromAccountID   string  `json:"fromAccountId"`   // the clearing account the tenders wait in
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
	from := parse(in.FromAccountID, "fromAccountId", "Choose the clearing account the tenders wait in.")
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
	if len([]rune(ref)) > 60 {
		f["reference"] = "Use up to 60 characters."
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
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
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
		// A settlement takes out of the clearing account no more than the branch's tenders left in it.
		var held int64
		if err := tx.QueryRow(q.ctx, `SELECT (COALESCE(sum(l.debit - l.credit), 0) * 100)::bigint FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id
			WHERE l.account_id = $1 AND l.branch_id = $2 AND j.status = 'posted' AND j.entry_date <= $3`, from, branch, day).Scan(&held); err != nil {
			return err
		}
		if gross > held {
			return fieldErrors{"gross": "The clearing account holds ₹" + tax.Money(held) + " at this branch on that day; a settlement takes no more than that."}
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_settlements (id, company_id, branch_id, day, from_account_id, to_account_id, gross, charges, charge_account_id, reference, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric / 100, $8::numeric / 100, $9, NULLIF($10, ''), $11)`,
			out.ID, q.company, branch, day, from, to, gross, charges, chargeAcc, ref, q.p.UserID); err != nil {
			return err
		}
		if err := ledger.PumpSettlement(q.ctx, tx, out.ID, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "settlement_posted", "pump_settlement", out.ID.String(), map[string]any{"gross": tax.Money(gross), "charges": tax.Money(charges), "reference": ref})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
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
		From      string    `json:"from"`
		To        string    `json:"to"`
		Gross     string    `json:"gross"`
		Charges   string    `json:"charges"`
		Net       string    `json:"net"`
		Reference *string   `json:"reference"`
		EntryNo   *string   `json:"entryNo"`
	}
	type pending struct {
		Account string `json:"account"`
		Balance string `json:"balance"` // what still waits to be settled
	}
	out := struct {
		Rows    []row     `json:"rows"`
		Pending []pending `json:"pending"`
	}{Rows: []row{}, Pending: []pending{}}
	q := begin(r)
	err = h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT s.id, s.day::text, fa.code || ' ' || fa.name, ta.code || ' ' || ta.name, s.gross::text, s.charges::text, (s.gross - s.charges)::text, s.reference, j.entry_no
			  FROM pump_settlements s JOIN accounts fa ON fa.id = s.from_account_id JOIN accounts ta ON ta.id = s.to_account_id
			  LEFT JOIN journal_entries j ON j.source = $4 AND j.source_id = s.id AND j.reversal_of IS NULL
			 WHERE s.branch_id = $1 AND s.day BETWEEN $2 AND $3 ORDER BY s.day, s.created_at`, branch, from, to, ledger.SourcePumpSettlement)
		if err != nil {
			return err
		}
		out.Rows, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Day, &x.From, &x.To, &x.Gross, &x.Charges, &x.Net, &x.Reference, &x.EntryNo)
		})
		if err != nil {
			return err
		}
		// The fleet card clearing account, and the bank account for UPI and card when it is a separate
		// clearing account: what they hold at the branch now.
		rows, err = tx.Query(q.ctx, `
			SELECT a.code || ' ' || a.name, COALESCE(sum(l.debit - l.credit), 0)::text
			  FROM pump_branches p JOIN accounts a ON a.id = p.fleet_account_id
			  LEFT JOIN journal_lines l ON l.account_id = a.id AND l.branch_id = p.branch_id
			 WHERE p.branch_id = $1 GROUP BY a.code, a.name`, branch)
		if err != nil {
			return err
		}
		out.Pending, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (pending, error) {
			var x pending
			return x, r.Scan(&x.Account, &x.Balance)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
