package pump

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ---------- Bowser trips: what went out, what came back, and what reached a tank again (schema 2) ----------

// A returned delivery attempt brings fuel back on the bowser; it stays in the bowser until it is
// drained into a pump tank. That drain is an ordinary Common stock transfer from the delivery branch
// to the pump branch, received into the tank as a tank receipt. linkReturn ties the attempt to that
// receipt once, so the trip shows the fuel brought back apart from the fuel actually returned to a
// tank, and the same receipt never counts for more than it received.

// linkReturn links a returned attempt to the tank receipt of the stock transfer that carried its fuel
// back to the pump.
func (h *Handler) linkReturn(w http.ResponseWriter, r *http.Request) {
	attempt, err := uuid.Parse(chi.URLParam(r, "attemptID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		ReceiptID string  `json:"receiptId"`
		Litres    tax.Dec `json:"litres"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	receipt, err := uuid.Parse(in.ReceiptID)
	if err != nil {
		f["receiptId"] = "Choose the tank receipt of the stock transfer that brought the fuel back."
	}
	litres := qty(in.Litres, f, "litres")
	if _, bad := f["litres"]; !bad && litres <= 0 {
		f["litres"] = "Give the litres returned to the tank."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var a struct {
			outcome string
			litres  int64
			branch  uuid.UUID
			item    *uuid.UUID
		}
		if err := tx.QueryRow(q.ctx, `SELECT x.outcome, (x.litres * 1000)::bigint, s.branch_id, o.item_id FROM pump_delivery_attempts x
			JOIN pump_shifts s ON s.id = x.shift_id JOIN pump_orders o ON o.id = x.order_id WHERE x.id = $1 FOR UPDATE OF x`, attempt).Scan(&a.outcome, &a.litres, &a.branch, &a.item); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, a.branch) {
			return errNoAccess
		}
		if a.outcome != "returned" {
			return problem(http.StatusConflict, "not_returned", "Only a delivery that brought fuel back is returned to a tank.")
		}
		var linked bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_return_links WHERE attempt_id = $1)`, attempt).Scan(&linked); err != nil {
			return err
		}
		if linked {
			return problem(http.StatusConflict, "already_linked", "This delivery's returned fuel is already linked to a tank receipt.")
		}
		if litres > a.litres {
			return fieldErrors{"litres": "The delivery brought back " + tax.FormatFixed(a.litres, tax.ScaleQty) + " L; no more goes back to the tank."}
		}
		var rc struct {
			from     uuid.UUID
			item     uuid.UUID
			received int64
			linked   int64
			kind     *string
		}
		err := tx.QueryRow(q.ctx, `SELECT d.branch_id, t.item_id, ((CASE WHEN r.status = 'rejected' THEN r.billed ELSE r.dip_after - r.dip_before END) * 1000)::bigint,
			COALESCE((SELECT (sum(k.litres) * 1000)::bigint FROM pump_return_links k WHERE k.receipt_id = r.id), 0), t.kind
			FROM pump_receipts r JOIN pump_tanks t ON t.id = r.tank_id JOIN stock_docs d ON d.id = r.transfer_id WHERE r.id = $1 FOR UPDATE OF r`, receipt).
			Scan(&rc.from, &rc.item, &rc.received, &rc.linked, &rc.kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldErrors{"receiptId": "Choose a tank receipt made from a stock transfer."}
		} else if err != nil {
			return err
		}
		switch {
		case rc.from != a.branch:
			return fieldErrors{"receiptId": "That stock transfer was not sent from the delivery branch."}
		case a.item != nil && rc.item != *a.item:
			return fieldErrors{"receiptId": "That receipt is of another product."}
		case rc.kind != nil && *rc.kind == "bowser":
			return fieldErrors{"receiptId": "Choose the pump tank the fuel was returned to, not a bowser."}
		case rc.linked+litres > rc.received:
			return fieldErrors{"litres": "That receipt took in " + tax.FormatFixed(rc.received, tax.ScaleQty) + " L, " + tax.FormatFixed(rc.linked, tax.ScaleQty) + " L of it already linked."}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_return_links (company_id, attempt_id, receipt_id, litres, linked_by) VALUES ($1, $2, $3, $4::numeric / 1000, $5)`,
			q.company, attempt, receipt, litres, q.p.UserID); err != nil {
			if isUnique(err) {
				return problem(http.StatusConflict, "already_linked", "This delivery's returned fuel is already linked to a tank receipt.")
			}
			return err
		}
		q.audit(tx, "return_linked", "pump_delivery_attempt", attempt.String(), map[string]any{"receipt": receipt, "litres": tax.FormatFixed(litres, tax.ScaleQty)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// tripReconcile reconciles one bowser trip (a shift at a delivery branch): what the bowser held at the
// start and was filled with, what was delivered, what came back on it from returned deliveries, what
// of that has reached a pump tank again, and where the bowser's book stands at the end.
func (h *Handler) tripReconcile(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	type attempt struct {
		ID       uuid.UUID `json:"id"`
		OrderNo  int       `json:"orderNo"`
		Outcome  string    `json:"outcome"`
		Litres   string    `json:"litres"`
		Reason   string    `json:"reason"`
		Returned *string   `json:"returned"` // litres linked to a pump tank's receipt
	}
	type tankLine struct {
		Tank       string  `json:"tank"`
		Start      *string `json:"start"`      // the bowser's book when the trip opened
		Filled     string  `json:"filled"`     // stock transfers received into it during the trip
		Delivered  string  `json:"delivered"`  // its litres sold on the trip
		ReturnedOn string  `json:"returnedOn"` // brought back on it by returned deliveries
		Returned   string  `json:"returned"`   // of that, linked to a pump tank's receipt
		StillOn    string  `json:"stillOn"`    // brought back and not yet returned to a tank
		Remaining  *string `json:"remaining"`  // its book when the trip closed (now while open)
	}
	out := struct {
		Shift          int        `json:"shift"`
		Status         string     `json:"status"`
		Slips          int        `json:"slips"`
		Invoices       int        `json:"invoices"`       // invoices its deliveries posted as
		FailedAttempts int        `json:"failedAttempts"` // drops that found nobody: never billed
		Tanks          []tankLine `json:"tanks"`
		Attempts       []attempt  `json:"attempts"`
	}{Tanks: []tankLine{}, Attempts: []attempt{}}
	q := begin(r)
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var opened time.Time
		var closed *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, shift_no, status, opened_at, closed_at FROM pump_shifts WHERE id = $1`, shift).Scan(&branch, &out.Shift, &out.Status, &opened, &closed); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.View, branch) {
			return errNoAccess
		}
		if err := tx.QueryRow(q.ctx, `SELECT (SELECT count(*) FROM pump_credit_slips WHERE shift_id = $1), (SELECT count(DISTINCT invoice_id) FROM pump_credit_slips WHERE shift_id = $1 AND invoice_id IS NOT NULL),
			(SELECT count(*) FROM pump_delivery_attempts WHERE shift_id = $1 AND outcome = 'failed')`, shift).Scan(&out.Slips, &out.Invoices, &out.FailedAttempts); err != nil {
			return err
		}
		arows, err := tx.Query(q.ctx, `SELECT x.id, o.order_no, x.outcome, trim_scale(x.litres)::text, x.reason, trim_scale(k.litres)::text
			FROM pump_delivery_attempts x JOIN pump_orders o ON o.id = x.order_id LEFT JOIN pump_return_links k ON k.attempt_id = x.id
			WHERE x.shift_id = $1 ORDER BY x.created_at`, shift)
		if err != nil {
			return err
		}
		if out.Attempts, err = pgx.CollectRows(arows, func(r pgx.CollectableRow) (attempt, error) {
			var x attempt
			return x, r.Scan(&x.ID, &x.OrderNo, &x.Outcome, &x.Litres, &x.Reason, &x.Returned)
		}); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT id, code FROM pump_tanks WHERE branch_id = $1 AND kind = 'bowser' ORDER BY code`, branch)
		if err != nil {
			return err
		}
		type tk struct {
			id   uuid.UUID
			code string
		}
		tanks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tk, error) { var x tk; return x, r.Scan(&x.id, &x.code) })
		if err != nil {
			return err
		}
		end := time.Now()
		if closed != nil {
			end = *closed
		}
		fx := func(v int64) string { return tax.FormatFixed(v, tax.ScaleQty) }
		for _, t := range tanks {
			line := tankLine{Tank: t.code}
			start, err := tankBookAt(q, tx, t.id, opened)
			if err != nil {
				return err
			}
			trip, err := tankFlow(q, tx, t.id, &opened, end)
			if err != nil {
				return err
			}
			var sold, back, returned int64
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT (sum(a.litres) * 1000)::bigint FROM pump_tank_allocations a WHERE a.shift_id = $1 AND a.tank_id = $2), 0),
				COALESCE((SELECT (sum(x.litres) * 1000)::bigint FROM pump_delivery_attempts x WHERE x.shift_id = $1 AND x.outcome = 'returned'), 0),
				COALESCE((SELECT (sum(k.litres) * 1000)::bigint FROM pump_return_links k JOIN pump_delivery_attempts x ON x.id = k.attempt_id WHERE x.shift_id = $1), 0)`,
				shift, t.id).Scan(&sold, &back, &returned); err != nil {
				return err
			}
			line.Filled, line.Delivered, line.ReturnedOn, line.Returned, line.StillOn = fx(trip.receipts), fx(sold), fx(back), fx(returned), fx(back-returned)
			if start != nil {
				s := fx(*start)
				line.Start = &s
				if b, err := tankBookAt(q, tx, t.id, end.Add(time.Microsecond)); err != nil {
					return err
				} else if b != nil {
					rem := fx(*b)
					line.Remaining = &rem
				}
			}
			out.Tanks = append(out.Tanks, line)
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
