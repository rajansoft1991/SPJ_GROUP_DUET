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

// ---------- Tanker shortage claims ----------

// A claim is raised against the oil company or the transporter for a tanker that unloaded short:
// the litres the bill or challan gave less what the dips show arrived, once that difference is
// approved and written off as a stock loss. It stays a record until money comes back; a recovery
// posts a journal (the bank or cash in, the recovery account out) on the day it arrived, and a claim
// given up keeps why.

type claimRow struct {
	ID          uuid.UUID `json:"id"`
	ReceiptID   uuid.UUID `json:"receiptId"`
	Tank        string    `json:"tank"`
	Vehicle     string    `json:"vehicle"`
	ReceivedAt  time.Time `json:"receivedAt"`
	Against     string    `json:"against"`
	Litres      string    `json:"litres"`
	Amount      string    `json:"amount"`
	Reference   *string   `json:"reference"`
	Status      string    `json:"status"` // raised, recovered or dropped
	Recovered   *string   `json:"recovered"`
	RecoveredOn *string   `json:"recoveredOn"`
	EntryNo     *string   `json:"entryNo"`
	DropReason  *string   `json:"dropReason"`
}

func (h *Handler) listClaims(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	out := []claimRow{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT c.id, c.receipt_id, t.code, r.vehicle, r.received_at, c.against, trim_scale(c.litres)::text, c.amount::text, c.reference, c.status,
			       c.recovered::text, c.recovered_on::text, j.entry_no, c.drop_reason
			  FROM pump_claims c JOIN pump_receipts r ON r.id = c.receipt_id JOIN pump_tanks t ON t.id = r.tank_id
			  LEFT JOIN journal_entries j ON j.source = $2 AND j.source_id = c.id AND j.reversal_of IS NULL
			 WHERE c.branch_id = $1 ORDER BY c.status = 'raised' DESC, r.received_at DESC`, branch, ledger.SourcePumpClaim)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (claimRow, error) {
			var x claimRow
			return x, r.Scan(&x.ID, &x.ReceiptID, &x.Tank, &x.Vehicle, &x.ReceivedAt, &x.Against, &x.Litres, &x.Amount, &x.Reference, &x.Status,
				&x.Recovered, &x.RecoveredOn, &x.EntryNo, &x.DropReason)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// raiseClaim raises a claim for an approved short tanker receipt. The amount defaults to the short
// litres at the bill's rate before tax.
func (h *Handler) raiseClaim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ReceiptID string  `json:"receiptId"`
		Against   string  `json:"against"` // the oil company or the transporter, by name
		Amount    tax.Dec `json:"amount"`
		Reference string  `json:"reference"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	receipt, err := uuid.Parse(in.ReceiptID)
	if err != nil {
		f["receiptId"] = "Choose the tanker receipt."
	}
	against, ref := strings.TrimSpace(in.Against), strings.TrimSpace(in.Reference)
	if against == "" || len([]rune(against)) > 80 {
		f["against"] = "Name who the claim is against: the oil company or the transporter."
	}
	if len([]rune(ref)) > 60 {
		f["reference"] = "Use up to 60 characters."
	}
	var amount int64
	if in.Amount != "" {
		amount = money(in.Amount, f, "amount")
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	err = h.tx(q, ResDip, authz.Approve, func(tx pgx.Tx) error {
		var x struct {
			branch      uuid.UUID
			status      string
			short, rate int64
			hasBill     bool
		}
		err := tx.QueryRow(q.ctx, `
			SELECT r.branch_id, r.status, ((r.billed - (r.dip_after - r.dip_before)) * 1000)::bigint, COALESCE((l.taxable / l.quantity * 100)::bigint, 0), r.bill_id IS NOT NULL
			  FROM pump_receipts r LEFT JOIN purchase_bill_lines l ON l.bill_id = r.bill_id AND l.line_no = r.line_no WHERE r.id = $1`, receipt).
			Scan(&x.branch, &x.status, &x.short, &x.rate, &x.hasBill)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldErrors{"receiptId": "Choose a tanker receipt of this company."}
		} else if err != nil {
			return err
		}
		if !q.branchAllowed(ResDip, authz.Approve, x.branch) {
			return errNoAccess
		}
		if x.status != "approved" || x.short <= 0 {
			return problem(http.StatusConflict, "no_shortage", "Only a tanker that unloaded short, with its difference approved, can be claimed.")
		}
		if amount == 0 {
			amount = tax.MulDiv(x.short, x.rate, 1, 1000)
		}
		if amount <= 0 {
			return fieldErrors{"amount": "Give the amount claimed."}
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_claims (id, company_id, branch_id, receipt_id, against, litres, amount, reference, status, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric / 1000, $7::numeric / 100, NULLIF($8, ''), 'raised', $9)`,
			out.ID, q.company, x.branch, receipt, against, x.short, amount, ref, q.p.UserID); err != nil {
			if strings.Contains(err.Error(), "pump_claims_receipt_id_key") {
				return problem(http.StatusConflict, "claim_exists", "A claim is already raised for this tanker.")
			}
			return err
		}
		q.audit(tx, "claim_raised", "pump_claim", out.ID.String(), map[string]any{"against": against, "amount": tax.Money(amount)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// settleClaim records money recovered on a claim (POST .../recover) or gives the claim up (POST
// .../drop) with a reason.
func (h *Handler) settleClaim(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "claimID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	drop := strings.HasSuffix(r.URL.Path, "/drop")
	var in struct {
		Day             string  `json:"day"`
		Amount          tax.Dec `json:"amount"`
		AccountID       string  `json:"accountId"`       // the bank or cash account the money arrived in
		RecoveryAccount string  `json:"recoveryAccount"` // the income or expense account the recovery is credited to
		Reason          string  `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	var day time.Time
	var amount int64
	var acc, rec uuid.UUID
	reason := strings.TrimSpace(in.Reason)
	if drop {
		if reason == "" || len([]rune(reason)) > 200 {
			f["reason"] = "Say why the claim is given up."
		}
	} else {
		var err error
		if day, err = time.Parse("2006-01-02", in.Day); err != nil || day.After(tax.Today()) {
			f["day"] = "Give the day the money arrived, up to today."
		}
		amount = money(in.Amount, f, "amount")
		if _, bad := f["amount"]; !bad && amount <= 0 {
			f["amount"] = "Give the amount recovered."
		}
		if acc, err = uuid.Parse(in.AccountID); err != nil {
			f["accountId"] = "Choose the bank or cash account the money arrived in."
		}
		if rec, err = uuid.Parse(in.RecoveryAccount); err != nil {
			f["recoveryAccount"] = "Choose the account the recovery is credited to."
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResDip, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM pump_claims WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResDip, authz.Approve, branch) {
			return errNoAccess
		}
		if status != "raised" {
			return problem(http.StatusConflict, "claim_closed", "This claim is already "+status+".")
		}
		if drop {
			if _, err := tx.Exec(q.ctx, `UPDATE pump_claims SET status = 'dropped', drop_reason = $2, closed_by = $3, closed_at = now() WHERE id = $1`, id, reason, q.p.UserID); err != nil {
				return err
			}
			q.audit(tx, "claim_dropped", "pump_claim", id.String(), map[string]any{"reason": reason})
			return nil
		}
		if msg, err := checkCashAccount(q, tx, acc, branch); err != nil {
			return err
		} else if msg != "" {
			return fieldErrors{"accountId": msg}
		}
		var group string
		var active bool
		err = tx.QueryRow(q.ctx, `SELECT group_code, is_active FROM accounts WHERE id = $1 AND company_id = $2`, rec, q.company).Scan(&group, &active)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (!active || group != "other_income" && group != "direct_expenses" && group != "indirect_expenses") {
			return fieldErrors{"recoveryAccount": "Choose an active income or expense account for the recovery."}
		} else if err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
			return err
		}
		var claimed int64
		if err := tx.QueryRow(q.ctx, `SELECT (amount * 100)::bigint FROM pump_claims WHERE id = $1`, id).Scan(&claimed); err != nil {
			return err
		}
		if amount > claimed {
			return fieldErrors{"amount": "₹" + tax.Money(claimed) + " was claimed; record no more than that as recovered."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_claims SET status = 'recovered', recovered = $2::numeric / 100, recovered_on = $3, account_id = $4, recovery_account_id = $5,
			closed_by = $6, closed_at = now() WHERE id = $1`, id, amount, day, acc, rec, q.p.UserID); err != nil {
			return err
		}
		if err := ledger.PumpClaim(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "claim_recovered", "pump_claim", id.String(), map[string]any{"amount": tax.Money(amount)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
