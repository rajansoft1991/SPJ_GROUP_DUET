package pump

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// ---------- Taking back a closed shift, and the shift that corrects it (schema 2) ----------

// A closed shift found wrong is taken back as a whole, never edited: everything its close posted is
// reversed on today's date (the cancel date, so earlier reports stay as they were and a locked
// period is never touched): its receipts, then its summary, counter-sale and delivery invoices (their
// stock comes back), then its cash journal and any cash difference journal. The shift's rows stay,
// marked reversed with who and why; delivery orders count only what other shifts delivered. The next
// shift opened that day is its correction: it opens from the same meter readings and links back.
//
// Only the branch's latest shift is taken back, while its day is open, so meter readings stay in
// order. Receipts and invoices are cancelled through commonCancelReceipt and commonCancelInvoice:
// the adapter over Common's own engines described in docs/handoffs/DUET-D3.md (Cursor contract
// C-REV-1), to be replaced by Common's exported cancel calls once they exist.

func (h *Handler) reverseShift(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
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
		reply(w, r, fieldErrors{"reason": "Say what was wrong, in 3 to 200 characters."})
		return
	}
	q := begin(r)
	var out struct {
		Receipts []string `json:"receipts"` // the receipts cancelled
		Invoices []string `json:"invoices"` // the invoices cancelled
		Journals int      `json:"journals"` // the shift's own journals reversed
	}
	out.Receipts, out.Invoices = []string{}, []string{}
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var s struct {
			branch, day uuid.UUID
			no          int
			status      string
			dayOpen     bool
		}
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, s.day_id, s.shift_no, s.status, d.status IN ('open', 'correction') FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
			WHERE s.id = $1 FOR UPDATE OF s`, id).Scan(&s.branch, &s.day, &s.no, &s.status, &s.dayOpen); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, s.branch) {
			return errNoAccess
		}
		switch {
		case s.status == "reversed":
			return problem(http.StatusConflict, "already_reversed", "This shift is already taken back.")
		case s.status == "recovery":
			return recoveryRequired(s.no)
		case s.status != "closed":
			return problem(http.StatusConflict, "shift_open", "Only a closed shift is taken back; correct an open shift and save it.")
		case !s.dayOpen:
			return problem(http.StatusConflict, "day_closed", "The day of this shift is closed; a closed day's shifts are not taken back.")
		}
		var later *int
		if err := tx.QueryRow(q.ctx, `SELECT l.shift_no FROM pump_shifts l JOIN pump_shifts s ON s.id = $1
			WHERE l.branch_id = s.branch_id AND l.id <> s.id AND l.status <> 'reversed' AND l.opened_at > s.opened_at ORDER BY l.opened_at DESC LIMIT 1`, id).Scan(&later); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if later != nil {
			return problem(http.StatusConflict, "later_shift", fmt.Sprintf("Shift %d opened after this one; take it back first, so the meter readings stay in order.", *later))
		}
		today := tax.Today()
		if err := ledger.CheckOpen(q.ctx, tx, q.company, today); err != nil {
			return err
		}
		tb, err := takeBack(q, tx, id, "Fuel station shift taken back: "+reason, reason, today, false)
		if err != nil {
			return err
		}
		out.Receipts, out.Invoices, out.Journals = tb.Receipts, tb.Invoices, tb.Journals
		if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts SET status = 'reversed', reversed_by = $2, reversed_at = now(), reverse_reason = $3 WHERE id = $1`, id, q.p.UserID, reason); err != nil {
			return err
		}
		// Delivery orders count what the shifts still standing delivered.
		if _, err := tx.Exec(q.ctx, `UPDATE pump_orders o SET status = CASE WHEN d.litres = 0 THEN 'booked' WHEN d.litres + o.cancelled_litres >= o.litres THEN 'delivered' ELSE 'part_delivered' END
			FROM (SELECT x.id, COALESCE((SELECT sum(c.litres) FROM pump_credit_slips c JOIN pump_shifts sh ON sh.id = c.shift_id WHERE c.order_id = x.id AND sh.status IN ('closed', 'correction')), 0) AS litres
			        FROM pump_orders x WHERE x.id IN (SELECT order_id FROM pump_credit_slips WHERE shift_id = $1 AND order_id IS NOT NULL)) d
			WHERE o.id = d.id AND o.status IN ('part_delivered', 'delivered')`, id); err != nil {
			return err
		}
		q.audit(tx, "shift_reversed", "pump_shift", id.String(), map[string]any{"shiftNo": s.no, "reason": reason, "receipts": out.Receipts, "invoices": out.Invoices, "journals": out.Journals})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// takenBack is what taking back a shift's postings cancelled and reversed.
type takenBack struct {
	Receipts []string `json:"receipts"`
	Invoices []string `json:"invoices"`
	Journals int      `json:"journals"`
}

// takeBack cancels everything a closed shift's close posted, on the given date: its receipts, its
// invoices (their stock comes back) and its journals (the shift's journal of the current correction
// round, and approved cash differences). With unlink, the shift's lines forget their vouchers, so the
// shift can be corrected and posted again under the next round's keys; without it (a shift taken back
// whole) the links stay as the record.
func takeBack(q *req, tx pgx.Tx, id uuid.UUID, why, reason string, today time.Time, unlink bool) (takenBack, error) {
	out := takenBack{Receipts: []string{}, Invoices: []string{}}
	err := func() error {
		round, err := shiftRound(q, tx, id)
		if err != nil {
			return err
		}
		if err := settlementDependency(q, tx, id); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT payment_id FROM pump_tenders WHERE shift_id = $1 AND payment_id IS NOT NULL
			UNION SELECT payment_id FROM pump_cash_lines WHERE shift_id = $1 AND payment_id IS NOT NULL
			UNION SELECT payment_id FROM pump_fleet_lines WHERE shift_id = $1 AND payment_id IS NOT NULL`, id)
		if err != nil {
			return err
		}
		pays, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, p := range pays {
			no, err := commonCancelReceipt(q, tx, p, why, today)
			if err != nil {
				return err
			}
			out.Receipts = append(out.Receipts, no)
		}
		rows, err = tx.Query(q.ctx, `SELECT invoice_id FROM pump_resolutions WHERE shift_id = $1 AND invoice_id IS NOT NULL
			UNION SELECT invoice_id FROM pump_counter_sales WHERE shift_id = $1 AND invoice_id IS NOT NULL
			UNION SELECT invoice_id FROM pump_credit_slips WHERE shift_id = $1 AND invoice_id IS NOT NULL`, id)
		if err != nil {
			return err
		}
		invs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, inv := range invs {
			no, err := commonCancelInvoice(q, tx, inv, why, today)
			if err != nil {
				return err
			}
			out.Invoices = append(out.Invoices, no)
		}
		// The shift's journal may stand under any round's key (a reopen keeps the posted vouchers, so
		// the live journal is the one of the round that posted it).
		srcs := []struct {
			source string
			id     uuid.UUID
		}{}
		for r := 0; r <= round; r++ {
			srcs = append(srcs, struct {
				source string
				id     uuid.UUID
			}{SourcePumpShift, shiftJournalID(id, r)})
		}
		for _, src := range srcs {
			var live bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM journal_entries o WHERE o.source = $1 AND o.source_id = $2 AND o.reversal_of IS NULL
				AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reversal_of = o.id))`, src.source, src.id).Scan(&live); err != nil {
				return err
			} else if live {
				if err := ledger.ReverseOn(q.ctx, tx, src.source, src.id, q.p.UserID, reason, &today); err != nil {
					return err
				}
				out.Journals++
			}
		}
		rows, err = tx.Query(q.ctx, `SELECT id FROM pump_cash_handovers WHERE shift_id = $1 AND resolved_at IS NOT NULL`, id)
		if err != nil {
			return err
		}
		diffs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, d := range diffs {
			if posted, err := ledger.Posted(q.ctx, tx, SourcePumpCashDiff, d); err != nil {
				return err
			} else if posted {
				if err := ledger.ReverseOn(q.ctx, tx, SourcePumpCashDiff, d, q.p.UserID, reason, &today); err != nil {
					return err
				}
				out.Journals++
			}
		}
		if unlink {
			for _, sql := range []string{
				`UPDATE pump_tenders SET payment_id = NULL WHERE shift_id = $1`, `UPDATE pump_cash_lines SET payment_id = NULL WHERE shift_id = $1`,
				`UPDATE pump_fleet_lines SET payment_id = NULL WHERE shift_id = $1`, `UPDATE pump_resolutions SET invoice_id = NULL WHERE shift_id = $1`,
				`UPDATE pump_counter_sales SET invoice_id = NULL WHERE shift_id = $1`, `UPDATE pump_credit_slips SET invoice_id = NULL WHERE shift_id = $1`,
			} {
				if _, err := tx.Exec(q.ctx, sql, id); err != nil {
					return err
				}
			}
		}
		return nil
	}()
	return out, err
}

// ---------- Common adapter (Cursor contract C-REV-1) ----------

// commonCancelReceipt cancels a posted receipt a pump shift made, inside the shift's transaction and
// on the given date, the way Common's own receipt cancel does (internal/finance, cancelPayment): its
// allocations come off the invoices with their events, and its journal is reversed on that date.
// Common refuses cancelling a module's receipt from Finance, and exports no call to cancel one inside
// another transaction; until it does, this adapter uses only Common's engines and tables in the same
// order. Refunds against the receipt stop it.
func commonCancelReceipt(q *req, tx pgx.Tx, id uuid.UUID, reason string, on time.Time) (string, error) {
	var status string
	var no *string
	if err := tx.QueryRow(q.ctx, `SELECT status, payment_no FROM payments WHERE id = $1 FOR UPDATE`, id).Scan(&status, &no); err != nil {
		return "", err
	}
	if status != "posted" {
		return deref(no), nil // already cancelled
	}
	var refunds int
	if err := tx.QueryRow(q.ctx, `SELECT `+ledger.RefundsOf("$1::uuid"), id).Scan(&refunds); err != nil {
		return "", err
	}
	if refunds > 0 {
		return "", problem(http.StatusConflict, "has_refunds", "Refund vouchers pay back part of receipt "+deref(no)+"; cancel them first.")
	}
	rows, err := tx.Query(q.ctx, `SELECT doc_type, doc_id, amount::text FROM payment_allocations WHERE payment_id = $1 ORDER BY doc_id FOR UPDATE`, id)
	if err != nil {
		return "", err
	}
	type alloc struct {
		docType string
		doc     uuid.UUID
		amount  string
	}
	allocs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (alloc, error) {
		var x alloc
		return x, r.Scan(&x.docType, &x.doc, &x.amount)
	})
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE payments SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3, cancel_effective_on = $4,
		version = version + 1 WHERE id = $1`, id, q.p.UserID, trimTo(reason, 200), on); err != nil {
		return "", err
	}
	for _, a := range allocs {
		if a.docType != ledger.SourceSales {
			return "", fmt.Errorf("fuel station: receipt %s settles a %s", id, a.docType)
		}
		if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET amount_paid = amount_paid - $2::numeric WHERE id = $1`, a.doc, a.amount); err != nil {
			return "", err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO payment_allocation_events (company_id, payment_id, doc_type, doc_id, amount, direction, effective_on, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric, -1, $6, $7)`, q.company, id, a.docType, a.doc, a.amount, on, q.p.UserID); err != nil {
			return "", err
		}
	}
	if err := ledger.ReverseOn(q.ctx, tx, ledger.SourcePayment, id, q.p.UserID, trimTo(reason, 200), &on); err != nil {
		return "", err
	}
	q.audit(tx, "receipt_cancelled", "payment", id.String(), map[string]any{"number": deref(no), "reason": reason, "effectiveDate": on.Format(tax.DateLayout)})
	return deref(no), nil
}

// commonCancelInvoice cancels a posted invoice a pump shift made, the way Common's own invoice cancel
// does (internal/sales, cancelInvoice): refused while an e-invoice or e-way bill is live, a receipt
// still settles it, or a note reduces it; then cancelled, its stock returned by the stock engine and
// its journal reversed on the given date.
func commonCancelInvoice(q *req, tx pgx.Tx, id uuid.UUID, reason string, on time.Time) (string, error) {
	var status string
	var no *string
	if err := tx.QueryRow(q.ctx, `SELECT status, invoice_no FROM sales_invoices WHERE id = $1 FOR UPDATE`, id).Scan(&status, &no); err != nil {
		return "", err
	}
	if status != "posted" {
		return deref(no), nil
	}
	if irn, err := einvoice.Active(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
		return "", err
	} else if irn != "" {
		return "", problem(http.StatusConflict, "einvoice_active", "Invoice "+deref(no)+" has an e-invoice on the GST portal; cancel it there first.")
	}
	if ewb, err := einvoice.ActiveEWB(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
		return "", err
	} else if ewb != "" {
		return "", problem(http.StatusConflict, "ewaybill_active", "Invoice "+deref(no)+" has e-way bill "+ewb+"; cancel it first.")
	}
	if paid, err := ledger.Settled(q.ctx, tx, id); err != nil {
		return "", err
	} else if len(paid) > 0 {
		return "", problem(http.StatusConflict, "has_payments", "Receipts settle part of invoice "+deref(no)+" ("+strings.Join(paid, ", ")+"); cancel them, or allocate them elsewhere, first.")
	}
	if notes, err := ledger.Notes(q.ctx, tx, id); err != nil {
		return "", err
	} else if len(notes) > 0 {
		return "", problem(http.StatusConflict, "has_notes", "Approved notes reduce invoice "+deref(no)+" ("+strings.Join(notes, ", ")+"); cancel them first.")
	}
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3, version = version + 1 WHERE id = $1`,
		id, q.p.UserID, trimTo(reason, 200)); err != nil {
		return "", err
	}
	if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, true); err != nil {
		return "", err
	}
	if err := ledger.ReverseOn(q.ctx, tx, ledger.SourceSales, id, q.p.UserID, trimTo(reason, 200), &on); err != nil {
		return "", err
	}
	q.audit(tx, "invoice_cancelled", "sales_invoice", id.String(), map[string]any{"number": deref(no), "reason": reason, "effectiveDate": on.Format(tax.DateLayout)})
	return deref(no), nil
}

func trimTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// settlementDependency refuses to take back a shift whose card, UPI or fleet card money a settlement
// has already taken out of the clearing account: without the shift, the branch's settlements of that
// mode would add up to more than its shifts left there. The settlement is reversed first (or the
// shift corrected in a way that keeps the money), so a reopen never leaves a clearing account paid
// out for money that no longer stands.
func settlementDependency(q *req, tx pgx.Tx, id uuid.UUID) error {
	var branch uuid.UUID
	var day time.Time
	if err := tx.QueryRow(q.ctx, `SELECT d.branch_id, d.day FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id = $1`, id).Scan(&branch, &day); err != nil {
		return err
	}
	for _, mode := range []string{"upi", "card", "fleet"} {
		// One settlement or take-back of this clearing account at a time.
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('pump.settlement.mode:' || $1::text || ':' || $2::text, 0))`, branch.String(), mode); err != nil {
			return err
		}
		var mine, all, settled int64
		if err := tx.QueryRow(q.ctx, `SELECT (`+modeTenderedSQL("$1", "$2", "s.id = $3")+` * 100)::bigint, (`+modeTenderedSQL("$1", "$2", "true")+` * 100)::bigint,
			(COALESCE((SELECT sum(x.gross) FROM pump_settlements x WHERE x.branch_id = $1 AND x.mode = $2 AND x.reversed_at IS NULL), 0) * 100)::bigint`,
			branch, mode, id).Scan(&mine, &all, &settled); err != nil {
			return err
		}
		if mine <= 0 || all-mine >= settled {
			continue
		}
		rows, err := tx.Query(q.ctx, `SELECT reference FROM pump_settlements WHERE branch_id = $1 AND mode = $2 AND reversed_at IS NULL AND day >= $3 ORDER BY day DESC, created_at DESC LIMIT 5`, branch, mode, day)
		if err != nil {
			return err
		}
		refs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		return problem(http.StatusConflict, "settled", fmt.Sprintf("Settlements of %s money at this branch (%s) already took out ₹%s, and without this shift's ₹%s its shifts left only ₹%s; reverse the settlement first, then reopen the shift.",
			strings.ToUpper(mode), strings.Join(refs, ", "), tax.Money(settled), tax.Money(mine), tax.Money(all-mine)))
	}
	return nil
}
