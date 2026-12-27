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
	"spjerp/internal/tax"
)

// ---------- Fuel On Call Delivery: charges and orders ----------

// setDelivery sets a branch's delivery charge: the service item it is billed as and, optionally, a
// rate a litre (tax included) used when a delivery gives no charge of its own.
func (h *Handler) setDelivery(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		ItemID string  `json:"itemId"`
		Rate   tax.Dec `json:"rate"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	var item *uuid.UUID
	if in.ItemID != "" {
		id, err := uuid.Parse(in.ItemID)
		if err != nil {
			f["itemId"] = "Choose the service item delivery charges are billed as."
		}
		item = &id
	}
	var rate *int64
	if strings.TrimSpace(string(in.Rate)) != "" {
		v := money(in.Rate, f, "rate")
		if v < 0 {
			f["rate"] = "Give the charge a litre, or leave it empty."
		}
		rate = &v
		if item == nil {
			f["itemId"] = "Choose the service item delivery charges are billed as."
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, errNoAccess)
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		if item != nil {
			var kind, hsn string
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT kind, COALESCE(hsn_code, ''), is_active FROM items WHERE id = $1 AND company_id = $2`, *item, q.company).Scan(&kind, &hsn, &active); err != nil || kind != "service" || !active || hsn == "" {
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				return fieldErrors{"itemId": "Choose an active service item of this company with its SAC code."}
			}
		}
		tag, err := tx.Exec(q.ctx, `UPDATE pump_branches SET delivery_item_id = $2, delivery_rate = $3::numeric / 100, updated_by = $4, updated_at = now() WHERE branch_id = $1`,
			branch, item, rate, q.p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return problem(http.StatusConflict, "summary_party_missing", "Choose the party summary sales are billed to for this branch first.")
		}
		q.audit(tx, "delivery_set", "branch", branch.String(), map[string]any{"item": item, "rate": rate})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type orderView struct {
	ID         uuid.UUID `json:"id"`
	No         int       `json:"no"`
	CustomerID uuid.UUID `json:"customerId"`
	Customer   string    `json:"customer"`
	Site       string    `json:"site"`
	Vehicle    string    `json:"vehicle"`
	ItemID     uuid.UUID `json:"itemId"`
	Item       string    `json:"item"`
	Litres     string    `json:"litres"`
	WantedAt   time.Time `json:"wantedAt"`
	Note       *string   `json:"note"`
	Status     string    `json:"status"`
	Reason     *string   `json:"cancelReason"`
	Delivered  *string   `json:"deliveredLitres"`
	InvoiceNo  *string   `json:"invoiceNo"`
}

// listOrders lists a branch's delivery orders, the booked ones first by when they are wanted.
func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	out := []orderView{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT o.id, o.order_no, o.customer_id, c.name, o.site, o.vehicle, o.item_id, i.name, trim_scale(o.litres)::text, o.wanted_at, o.note, o.status,
			       o.cancel_reason, trim_scale(s.litres)::text, si.invoice_no
			  FROM pump_orders o JOIN customers c ON c.id = o.customer_id JOIN items i ON i.id = o.item_id
			  LEFT JOIN pump_credit_slips s ON s.order_id = o.id LEFT JOIN sales_invoices si ON si.id = s.invoice_id
			 WHERE o.branch_id = $1
			 ORDER BY (o.status = 'booked') DESC, CASE WHEN o.status = 'booked' THEN o.wanted_at END, o.order_no DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (orderView, error) {
			var x orderView
			return x, r.Scan(&x.ID, &x.No, &x.CustomerID, &x.Customer, &x.Site, &x.Vehicle, &x.ItemID, &x.Item, &x.Litres, &x.WantedAt, &x.Note, &x.Status,
				&x.Reason, &x.Delivered, &x.InvoiceNo)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// createOrder books a delivery for a branch with a bowser: the customer, the site, the vehicle or
// machine to fill, the product (one its bowser holds), the litres asked and when.
func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID   string    `json:"branchId"`
		CustomerID string    `json:"customerId"`
		Site       string    `json:"site"`
		Vehicle    string    `json:"vehicle"`
		ItemID     string    `json:"itemId"`
		Litres     tax.Dec   `json:"litres"`
		WantedAt   time.Time `json:"wantedAt"`
		Note       string    `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	branch, err1 := uuid.Parse(in.BranchID)
	cust, err2 := uuid.Parse(in.CustomerID)
	item, err3 := uuid.Parse(in.ItemID)
	if err1 != nil {
		f["branchId"] = "Choose a branch."
	}
	if err2 != nil {
		f["customerId"] = "Choose the customer."
	}
	if err3 != nil {
		f["itemId"] = "Choose the product."
	}
	site, vehicle, note := strings.TrimSpace(in.Site), strings.ToUpper(strings.TrimSpace(in.Vehicle)), strings.TrimSpace(in.Note)
	if site == "" || len([]rune(site)) > 120 {
		f["site"] = "Give the site to deliver to, up to 120 characters."
	}
	if vehicle == "" || len(vehicle) > 20 {
		f["vehicle"] = "Give the vehicle or machine to fill."
	}
	if len([]rune(note)) > 200 {
		f["note"] = "Use up to 200 characters."
	}
	litres := qty(in.Litres, f, "litres")
	if litres <= 0 {
		f["litres"] = "Give the litres asked for."
	}
	if in.WantedAt.IsZero() {
		f["wantedAt"] = "Give when the delivery is wanted."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResShift, authz.Create, branch) {
		reply(w, r, errNoAccess)
		return
	}
	var out struct {
		ID uuid.UUID `json:"id"`
		No int       `json:"no"`
	}
	err := h.tx(q, ResShift, authz.Create, func(tx pgx.Tx) error {
		var bowser bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_tanks WHERE branch_id = $1 AND kind = 'bowser' AND is_active AND item_id = $2)`, branch, item).Scan(&bowser); err != nil {
			return err
		}
		if !bowser {
			return fieldErrors{"itemId": "This branch has no active bowser of that product."}
		}
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM customers WHERE id = $1 AND company_id = $2`, cust, q.company).Scan(&active); err != nil || !active {
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			return fieldErrors{"customerId": "Choose an active customer of this company."}
		}
		// One order number at a time per branch.
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtext('pump_orders:' || $1::text))`, branch); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(order_no), 0) + 1 FROM pump_orders WHERE branch_id = $1`, branch).Scan(&out.No); err != nil {
			return err
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_orders (id, company_id, branch_id, order_no, customer_id, site, vehicle, item_id, litres, wanted_at, note, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric / 1000, $10, NULLIF($11, ''), $12)`,
			out.ID, q.company, branch, out.No, cust, site, vehicle, item, litres, in.WantedAt, note, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "order_booked", "pump_order", out.ID.String(), map[string]any{"no": out.No, "customer": cust, "site": site, "litres": tax.FormatFixed(litres, tax.ScaleQty)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// cancelOrder cancels a booked order with a reason. An order on a delivery slip of an open trip is
// taken off that slip first.
func (h *Handler) cancelOrder(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "orderID"))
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
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || len([]rune(in.Reason)) > 200 {
		reply(w, r, fieldErrors{"reason": "Say why the order is cancelled."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var status string
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT status, branch_id FROM pump_orders WHERE id = $1 FOR UPDATE`, id).Scan(&status, &branch); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, branch) {
			return errNoAccess
		}
		if status != "booked" {
			return problem(http.StatusConflict, "not_booked", "Only a booked order can be cancelled; this one is "+status+".")
		}
		var shift *int
		if err := tx.QueryRow(q.ctx, `SELECT sh.shift_no FROM pump_credit_slips s JOIN pump_shifts sh ON sh.id = s.shift_id WHERE s.order_id = $1`, id).Scan(&shift); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if shift != nil {
			return problem(http.StatusConflict, "order_on_slip", "This order is on a delivery of an open trip; take it off that delivery first.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_orders SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now() WHERE id = $1`, id, in.Reason, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "order_cancelled", "pump_order", id.String(), map[string]any{"reason": in.Reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
