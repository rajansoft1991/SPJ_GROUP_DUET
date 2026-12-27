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
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ---------- Tanker receipts ----------

// densityTolerance is how far, in tenths of kg/m3, a measured density may be from the challan's
// before a receipt waits for a check: 3.0 kg/m3, the usual check at decantation.
const densityTolerance = 30

// receiptLines lists what a tank's product can be unloaded against at its branch, newest first: the
// approved purchase bill lines, and (for a bowser filled from a pump) the stock transfer lines the
// branch has confirmed receiving, that have not been unloaded yet.
func (h *Handler) receiptLines(w http.ResponseWriter, r *http.Request) {
	tank, err := uuid.Parse(r.URL.Query().Get("tank"))
	if err != nil {
		reply(w, r, fieldErrors{"tank": "Choose a tank."})
		return
	}
	type line struct {
		BillID      *uuid.UUID `json:"billId"`
		TransferID  *uuid.UUID `json:"transferId"`
		LineNo      int        `json:"lineNo"`
		BillNo      string     `json:"billNo"`
		BillDate    string     `json:"billDate"`
		Supplier    string     `json:"supplier"`
		SupplierRef string     `json:"supplierInvoiceNo"`
		Litres      string     `json:"litres"`
	}
	q := begin(r)
	out := []line{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT b.id, NULL::uuid, l.line_no, COALESCE(b.bill_no, ''), b.bill_date::text, b.supplier->>'name', b.supplier_invoice_no, trim_scale(l.quantity)::text
			  FROM pump_tanks t
			  JOIN purchase_bills b ON b.branch_id = t.branch_id AND b.status = 'posted'
			  JOIN purchase_bill_lines l ON l.bill_id = b.id AND l.item_id = t.item_id
			 WHERE t.id = $1 AND NOT EXISTS (SELECT 1 FROM pump_receipts r WHERE r.bill_id = l.bill_id AND r.line_no = l.line_no)
			UNION ALL
			SELECT NULL::uuid, d.id, l.line_no, COALESCE(d.doc_no, ''), d.received_date::text, 'Transfer from ' || fb.name, '', trim_scale(l.qty)::text
			  FROM pump_tanks t
			  JOIN stock_docs d ON d.kind = 'transfer' AND d.status = 'posted' AND d.to_branch_id = t.branch_id AND d.received_at IS NOT NULL
			  JOIN branches fb ON fb.id = d.branch_id
			  JOIN stock_doc_lines l ON l.doc_id = d.id AND l.item_id = t.item_id
			 WHERE t.id = $1 AND NOT EXISTS (SELECT 1 FROM pump_receipts r WHERE r.transfer_id = l.doc_id AND r.transfer_line = l.line_no)
			 ORDER BY 5 DESC, 4 DESC, 3 LIMIT 50`, tank)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (line, error) {
			var x line
			return x, r.Scan(&x.BillID, &x.TransferID, &x.LineNo, &x.BillNo, &x.BillDate, &x.Supplier, &x.SupplierRef, &x.Litres)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// recordReceipt records a tanker unloaded into a tank against an approved purchase bill line of the
// tank's product at its branch, or a bowser filled against a stock transfer line the branch confirmed
// receiving. The litres the tank took (the dip after less the dip before) and the
// measured density are compared with the bill and the challan; any difference in litres, or a
// density more than 3 kg/m3 off, waits for a second person.
func (h *Handler) recordReceipt(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TankID          string    `json:"tankId"`
		BillID          string    `json:"billId"`
		TransferID      string    `json:"transferId"`
		LineNo          int       `json:"lineNo"`
		Vehicle         string    `json:"vehicle"`
		ReceivedAt      time.Time `json:"receivedAt"`
		DipBefore       tax.Dec   `json:"dipBefore"`
		DipAfter        tax.Dec   `json:"dipAfter"`
		BeforeMM        tax.Dec   `json:"dipBeforeMm"` // or the rod readings in millimetres, by the tank's chart
		AfterMM         tax.Dec   `json:"dipAfterMm"`
		DensityChallan  tax.Dec   `json:"densityChallan"`
		DensityMeasured tax.Dec   `json:"densityMeasured"`
		Temperature     tax.Dec   `json:"temperature"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	tank, err := uuid.Parse(in.TankID)
	if err != nil {
		f["tankId"] = "Choose a tank."
	}
	bill, errB := uuid.Parse(in.BillID)
	transfer, errT := uuid.Parse(in.TransferID)
	if (errB == nil) == (errT == nil) || in.LineNo < 1 {
		f["billId"] = "Choose the purchase bill line the tanker came on, or the stock transfer that filled the bowser."
	}
	fromTransfer := errT == nil
	vehicle := strings.ToUpper(strings.TrimSpace(in.Vehicle))
	if vehicle == "" || len(vehicle) > 20 {
		f["vehicle"] = "Give the tanker's vehicle number."
	}
	if in.ReceivedAt.IsZero() || in.ReceivedAt.After(time.Now()) {
		f["receivedAt"] = "Give when the tanker was unloaded, not later than now."
	}
	byChart := strings.TrimSpace(string(in.BeforeMM)) != "" || strings.TrimSpace(string(in.AfterMM)) != ""
	var before, after int64
	if !byChart {
		before = qty(in.DipBefore, f, "dipBefore")
		after = qty(in.DipAfter, f, "dipAfter")
		if _, ok := f["dipAfter"]; !ok && after <= before {
			f["dipAfter"] = "The dip after unloading is above the dip before it."
		}
	}
	density := func(d tax.Dec, key string) int64 {
		v, err := tax.ParseFixed(string(d), 1)
		if err != nil || v < 6000 || v > 10000 {
			f[key] = "Give the density in kg/m³ with up to 1 decimal, for example 745.5."
		}
		return v
	}
	challan, measured := density(in.DensityChallan, "densityChallan"), density(in.DensityMeasured, "densityMeasured")
	var temp *int64
	if strings.TrimSpace(string(in.Temperature)) != "" {
		v, err := tax.ParseFixed(string(in.Temperature), 1)
		if err != nil || v < -100 || v > 600 {
			f["temperature"] = "Give the temperature in °C with up to 1 decimal."
		}
		temp = &v
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out struct {
		ID         uuid.UUID `json:"id"`
		Billed     string    `json:"billed"`
		Received   string    `json:"received"`
		Difference string    `json:"difference"`
		Status     string    `json:"status"`
	}
	err = h.tx(q, ResDip, authz.Create, func(tx pgx.Tx) error {
		var t struct {
			branch, item uuid.UUID
			code         string
			capacity     int64
		}
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, item_id, code, (capacity * 1000)::bigint FROM pump_tanks WHERE id = $1 AND is_active`, tank).
			Scan(&t.branch, &t.item, &t.code, &t.capacity); err != nil {
			return fieldErrors{"tankId": "Choose an active tank."}
		}
		var beforeMM, afterMM *int64
		if byChart {
			ff := fieldErrors{}
			var err error
			if before, beforeMM, err = dipInput(q, tx, tank, in.DipBefore, in.BeforeMM, ff, "dipBefore"); err != nil {
				return err
			}
			if after, afterMM, err = dipInput(q, tx, tank, in.DipAfter, in.AfterMM, ff, "dipAfter"); err != nil {
				return err
			}
			if len(ff) == 0 && after <= before {
				ff["dipAfter"] = "The dip after unloading is above the dip before it."
			}
			if len(ff) > 0 {
				return ff
			}
		}
		if after > t.capacity {
			return fieldErrors{"dipAfter": fmt.Sprintf("Tank %s holds %s L; the dip after unloading is above that.", t.code, tax.FormatFixed(t.capacity, tax.ScaleQty))}
		}
		var b struct {
			branch     uuid.UUID
			item       *uuid.UUID
			status, no string
			date       *time.Time
			billed     int64
		}
		var billArg, transferArg any
		if fromTransfer {
			transferArg = transfer
			var kind string
			if err := tx.QueryRow(q.ctx, `SELECT d.kind, d.to_branch_id, l.item_id, d.status, COALESCE(d.doc_no, ''), d.received_date, (l.qty * 1000)::bigint
				FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id WHERE d.id = $1 AND l.line_no = $2`, transfer, in.LineNo).
				Scan(&kind, &b.branch, &b.item, &b.status, &b.no, &b.date, &b.billed); err != nil || kind != "transfer" {
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				return fieldErrors{"billId": "Choose the stock transfer line that filled the bowser."}
			}
			switch {
			case b.status != "posted":
				return fieldErrors{"billId": "Only an approved stock transfer can fill a bowser."}
			case b.branch != t.branch:
				return fieldErrors{"billId": "Stock transfer " + b.no + " is to another branch."}
			case b.date == nil:
				return fieldErrors{"billId": "Confirm receipt of stock transfer " + b.no + " at this branch first."}
			}
		} else {
			billArg = bill
			if err := tx.QueryRow(q.ctx, `SELECT pb.branch_id, l.item_id, pb.status, COALESCE(pb.bill_no, ''), pb.bill_date, (l.quantity * 1000)::bigint
				FROM purchase_bills pb JOIN purchase_bill_lines l ON l.bill_id = pb.id WHERE pb.id = $1 AND l.line_no = $2`, bill, in.LineNo).
				Scan(&b.branch, &b.item, &b.status, &b.no, &b.date, &b.billed); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return fieldErrors{"billId": "Choose the purchase bill line the tanker came on."}
				}
				return err
			}
			switch {
			case b.status != "posted":
				return fieldErrors{"billId": "Only an approved purchase bill can be unloaded."}
			case b.branch != t.branch:
				return fieldErrors{"billId": "Purchase bill " + b.no + " is of another branch."}
			}
		}
		switch {
		case b.item == nil || *b.item != t.item:
			return fieldErrors{"billId": "That line is not the product of tank " + t.code + "."}
		case tax.TodayAt(in.ReceivedAt).Before(*b.date):
			return fieldErrors{"receivedAt": "The tank is filled on or after the date of its bill or transfer receipt."}
		}
		received := after - before
		diff := received - b.billed
		gap := measured - challan
		if gap < 0 {
			gap = -gap
		}
		status, reason := "matched", ""
		if diff != 0 || gap > densityTolerance {
			status = "pending"
			var why []string
			if diff != 0 {
				why = append(why, "litres "+signed(diff)+" against the bill")
			}
			if gap > densityTolerance {
				why = append(why, "density "+tax.FormatFixed(gap, 1)+" kg/m³ off the challan")
			}
			reason = strings.Join(why, "; ")
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `SAVEPOINT pump_receipt`); err != nil {
			return err
		}
		lineArg := func(on bool) any {
			if on {
				return in.LineNo
			}
			return nil
		}
		_, err := tx.Exec(q.ctx, `INSERT INTO pump_receipts (id, company_id, branch_id, tank_id, bill_id, line_no, transfer_id, transfer_line, vehicle, received_at, billed,
			dip_before, dip_after, density_challan, density_measured, temperature, status, reason, recorded_by, before_mm, after_mm)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::numeric / 1000, $12::numeric / 1000, $13::numeric / 1000, $14::numeric / 10, $15::numeric / 10,
			        $16::numeric / 10, $17, NULLIF($18, ''), $19, $20::numeric / 10, $21::numeric / 10)`,
			out.ID, q.company, t.branch, tank, billArg, lineArg(!fromTransfer), transferArg, lineArg(fromTransfer), vehicle, in.ReceivedAt, b.billed,
			before, after, challan, measured, temp, status, reason, q.p.UserID, beforeMM, afterMM)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			if _, err := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT pump_receipt`); err != nil {
				return err
			}
			return fieldErrors{"billId": "That line is already unloaded."}
		}
		if err != nil {
			return err
		}
		out.Billed, out.Received, out.Difference, out.Status = tax.FormatFixed(b.billed, tax.ScaleQty), tax.FormatFixed(received, tax.ScaleQty), signed(diff), status
		q.audit(tx, "tanker_received", "pump_tank", tank.String(), map[string]any{"bill": b.no, "line": in.LineNo, "vehicle": vehicle,
			"billed": out.Billed, "received": out.Received, "status": status, "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// listReceipts lists a branch's tanker receipts, newest first.
func (h *Handler) listReceipts(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID              uuid.UUID `json:"id"`
		Tank            string    `json:"tank"`
		Item            string    `json:"item"`
		BillNo          string    `json:"billNo"`
		Supplier        string    `json:"supplier"`
		Vehicle         string    `json:"vehicle"`
		ReceivedAt      time.Time `json:"receivedAt"`
		Billed          string    `json:"billed"`
		Received        string    `json:"received"`
		Difference      string    `json:"difference"`
		DensityChallan  string    `json:"densityChallan"`
		DensityMeasured string    `json:"densityMeasured"`
		Temperature     *string   `json:"temperature"`
		Status          string    `json:"status"`
		Reason          *string   `json:"reason"`
		AdjustmentNo    *string   `json:"adjustmentNo"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT r.id, t.code, i.name, COALESCE(pb.bill_no, st.doc_no, ''), COALESCE(pb.supplier->>'name', 'Transfer from ' || fb.name), r.vehicle, r.received_at, trim_scale(r.billed)::text,
			       trim_scale(r.dip_after - r.dip_before)::text, ((r.dip_after - r.dip_before - r.billed) * 1000)::bigint,
			       r.density_challan::text, r.density_measured::text, r.temperature::text, r.status, r.reason, sd.doc_no
			  FROM pump_receipts r JOIN pump_tanks t ON t.id = r.tank_id JOIN items i ON i.id = t.item_id
			  LEFT JOIN purchase_bills pb ON pb.id = r.bill_id
			  LEFT JOIN stock_docs st ON st.id = r.transfer_id LEFT JOIN branches fb ON fb.id = st.branch_id
			  LEFT JOIN stock_docs sd ON sd.id = r.adjustment_id
			 WHERE r.branch_id = $1 ORDER BY r.received_at DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			var diff int64
			err := r.Scan(&x.ID, &x.Tank, &x.Item, &x.BillNo, &x.Supplier, &x.Vehicle, &x.ReceivedAt, &x.Billed, &x.Received, &diff,
				&x.DensityChallan, &x.DensityMeasured, &x.Temperature, &x.Status, &x.Reason, &x.AdjustmentNo)
			x.Difference = signed(diff)
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// checkReceipt approves or rejects a tanker receipt that differs from its bill or challan, by someone
// other than who recorded it. An approved litres difference posts as a stock adjustment; a rejected
// receipt keeps the billed litres in the tank's book and posts nothing.
func (h *Handler) checkReceipt(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "receiptID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Approve bool   `json:"approve"`
		Reason  string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || len(in.Reason) > 200 {
		reply(w, r, fieldErrors{"reason": "Say why, for example transit loss accepted with the transporter, or a wrong dip."})
		return
	}
	q := begin(r)
	var out struct {
		Status     string `json:"status"`
		Adjustment string `json:"adjustmentNo"`
	}
	err = h.tx(q, ResDip, authz.Approve, func(tx pgx.Tx) error {
		var status string
		var by *uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT status, recorded_by FROM pump_receipts WHERE id = $1 FOR UPDATE`, id).Scan(&status, &by); err != nil {
			return err
		}
		if status != "pending" {
			return problem(http.StatusConflict, "not_pending", "Only a receipt that differs from its bill or challan waits for a check.")
		}
		if by != nil && *by == q.p.UserID {
			return problem(http.StatusForbidden, "same_person", "Someone other than the person who recorded the receipt checks it.")
		}
		next := "rejected"
		if in.Approve {
			next = "approved"
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_receipts SET status = $2, reason = $3, checked_by = $4, checked_at = now() WHERE id = $1`, id, next, in.Reason, q.p.UserID); err != nil {
			return err
		}
		if in.Approve {
			if out.Adjustment, err = postReceiptAdjustment(q, tx, id); err != nil {
				return postErr(err)
			}
		}
		out.Status = next
		q.audit(tx, "tanker_receipt_checked", "pump_receipt", id.String(), map[string]any{"status": next, "reason": in.Reason, "adjustment": out.Adjustment})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
