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
	Delivered  string    `json:"deliveredLitres"` // on deliveries of closed trips
	Pending    string    `json:"pendingLitres"`   // on deliveries of trips still open
	Cancelled  string    `json:"cancelledLitres"` // given up by a cancel or a short close
	Remaining  string    `json:"remainingLitres"` // still to deliver
	Attempts   int       `json:"attempts"`        // failed or returned deliveries
	InvoiceNos []string  `json:"invoiceNos"`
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
			       o.cancel_reason, trim_scale(d.closed)::text, trim_scale(d.open)::text, trim_scale(o.cancelled_litres)::text,
			       trim_scale(GREATEST(o.litres - o.cancelled_litres - d.closed - d.open, 0))::text,
			       (SELECT count(*) FROM pump_delivery_attempts a WHERE a.order_id = o.id)::int, d.invoices
			  FROM pump_orders o JOIN customers c ON c.id = o.customer_id JOIN items i ON i.id = o.item_id
			  CROSS JOIN LATERAL (
			    SELECT COALESCE(sum(s.litres) FILTER (WHERE sh.status = 'closed'), 0) AS closed, COALESCE(sum(s.litres) FILTER (WHERE sh.status IN ('open', 'correction')), 0) AS open,
			           COALESCE(array_agg(si.invoice_no ORDER BY si.invoice_no) FILTER (WHERE si.invoice_no IS NOT NULL AND sh.status <> 'reversed'), '{}') AS invoices
			      FROM pump_credit_slips s JOIN pump_shifts sh ON sh.id = s.shift_id LEFT JOIN sales_invoices si ON si.id = s.invoice_id
			     WHERE s.order_id = o.id) d
			 WHERE o.branch_id = $1
			 ORDER BY (o.status IN ('booked', 'part_delivered')) DESC, CASE WHEN o.status IN ('booked', 'part_delivered') THEN o.wanted_at END, o.order_no DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (orderView, error) {
			var x orderView
			return x, r.Scan(&x.ID, &x.No, &x.CustomerID, &x.Customer, &x.Site, &x.Vehicle, &x.ItemID, &x.Item, &x.Litres, &x.WantedAt, &x.Note, &x.Status,
				&x.Reason, &x.Delivered, &x.Pending, &x.Cancelled, &x.Remaining, &x.Attempts, &x.InvoiceNos)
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
		if msg, err := vehicleAllowed(q, tx, cust, vehicle); err != nil {
			return err
		} else if msg != "" {
			return fieldErrors{"vehicle": msg}
		}
		// One order number at a time per branch.
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtext('pump_orders:' || $1::text))`, branch); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(order_no), 0) + 1 FROM pump_orders WHERE branch_id = $1`, branch).Scan(&out.No); err != nil {
			return err
		}
		out.ID = uuid.New()
		if err := partyHold(q, tx, cust); err != nil {
			return err
		}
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
		if err := tx.QueryRow(q.ctx, `SELECT sh.shift_no FROM pump_credit_slips s JOIN pump_shifts sh ON sh.id = s.shift_id WHERE s.order_id = $1 LIMIT 1`, id).Scan(&shift); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if shift != nil {
			return problem(http.StatusConflict, "order_on_slip", "This order is on a delivery of an open trip; take it off that delivery first.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_orders SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), cancelled_litres = litres WHERE id = $1`, id, in.Reason, q.p.UserID); err != nil {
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

// setLossLimit sets the variation a branch allows for a product, as a percent of the litres sold;
// an empty percent clears it.
func (h *Handler) setLossLimit(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		ItemID string  `json:"itemId"`
		Pct    tax.Dec `json:"pct"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	item, err := uuid.Parse(in.ItemID)
	if err != nil {
		f["itemId"] = "Choose the product."
	}
	var pct *int64
	if strings.TrimSpace(string(in.Pct)) != "" {
		v, err := tax.ParseFixed(string(in.Pct), 2)
		if err != nil || v < 0 || v > 1000 {
			f["pct"] = "Give a percent from 0 to 10, up to 2 decimals."
		}
		pct = &v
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
		var held bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_tanks WHERE branch_id = $1 AND item_id = $2)`, branch, item).Scan(&held); err != nil {
			return err
		}
		if !held {
			return fieldErrors{"itemId": "No tank of this branch holds that product."}
		}
		if pct == nil {
			_, err := tx.Exec(q.ctx, `DELETE FROM pump_loss_limits WHERE branch_id = $1 AND item_id = $2`, branch, item)
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_loss_limits (company_id, branch_id, item_id, pct, updated_by) VALUES ($1, $2, $3, $4::numeric / 100, $5)
			ON CONFLICT (branch_id, item_id) DO UPDATE SET pct = EXCLUDED.pct, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			q.company, branch, item, *pct, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "loss_limit_set", "branch", branch.String(), map[string]any{"item": item, "pct": tax.FormatFixed(*pct, 2)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// normVehicle keeps a vehicle number upper case without spaces, as the vehicle list keeps it.
func normVehicle(v string) string {
	return strings.ToUpper(strings.Join(strings.Fields(v), ""))
}

// vehicleAllowed answers a message when the customer keeps a vehicle list and the vehicle is not on it.
func vehicleAllowed(q *req, tx pgx.Tx, customer uuid.UUID, vehicle string) (string, error) {
	var listed, found bool
	if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_customer_vehicles WHERE customer_id = $1),
		EXISTS (SELECT 1 FROM pump_customer_vehicles WHERE customer_id = $1 AND vehicle = $2)`, customer, normVehicle(vehicle)).Scan(&listed, &found); err != nil {
		return "", err
	}
	if listed && !found {
		return "Vehicle " + normVehicle(vehicle) + " is not on this customer's vehicle list.", nil
	}
	return "", nil
}

// customerVehicles answers a customer's vehicle list.
func (h *Handler) customerVehicles(w http.ResponseWriter, r *http.Request) {
	cust, err := uuid.Parse(r.URL.Query().Get("customer"))
	if err != nil {
		reply(w, r, fieldErrors{"customer": "Choose a customer."})
		return
	}
	q := begin(r)
	out := []string{}
	err = h.tx(q, ResSetup, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT vehicle FROM pump_customer_vehicles WHERE customer_id = $1 ORDER BY vehicle`, cust)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// setCustomerVehicles replaces a credit customer's vehicle list; an empty list lets any vehicle fill.
func (h *Handler) setCustomerVehicles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CustomerID string   `json:"customerId"`
		Vehicles   []string `json:"vehicles"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	cust, err := uuid.Parse(in.CustomerID)
	if err != nil {
		reply(w, r, fieldErrors{"customerId": "Choose a customer."})
		return
	}
	seen := map[string]bool{}
	var list []string
	for i, v := range in.Vehicles {
		n := normVehicle(v)
		if n == "" {
			continue
		}
		if len(n) > 20 || strings.Trim(n, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-") != "" {
			reply(w, r, fieldErrors{fmt.Sprintf("vehicles.%d", i): "Use letters, digits and - only, up to 20."})
			return
		}
		if !seen[n] {
			seen[n] = true
			list = append(list, n)
		}
	}
	if len(list) > 500 {
		reply(w, r, fieldErrors{"vehicles": "Keep up to 500 vehicles a customer."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2)`, cust, q.company).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fieldErrors{"customerId": "Choose a customer of this company."}
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_customer_vehicles WHERE customer_id = $1`, cust); err != nil {
			return err
		}
		for _, v := range list {
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_customer_vehicles (company_id, customer_id, vehicle, updated_by) VALUES ($1, $2, $3, $4)`, q.company, cust, v, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "customer_vehicles_set", "customer", cust.String(), map[string]any{"vehicles": list})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// orderState is an order read for a change, locked, with what its deliveries already hold.
type orderState struct {
	branch          uuid.UUID
	status          string
	litres, given   int64 // booked and given up, in thousandths
	onSlips, onOpen int64 // on all its deliveries, and on those of open trips
}

func lockOrder(q *req, tx pgx.Tx, id uuid.UUID) (orderState, error) {
	var o orderState
	err := tx.QueryRow(q.ctx, `
		SELECT o.branch_id, o.status, (o.litres * 1000)::bigint, (o.cancelled_litres * 1000)::bigint,
		       COALESCE((SELECT (sum(s.litres) * 1000)::bigint FROM pump_credit_slips s JOIN pump_shifts sh ON sh.id = s.shift_id WHERE s.order_id = o.id AND sh.status <> 'reversed'), 0),
		       COALESCE((SELECT (sum(s.litres) * 1000)::bigint FROM pump_credit_slips s JOIN pump_shifts sh ON sh.id = s.shift_id WHERE s.order_id = o.id AND sh.status IN ('open', 'correction')), 0)
		  FROM pump_orders o WHERE o.id = $1 FOR UPDATE`, id).Scan(&o.branch, &o.status, &o.litres, &o.given, &o.onSlips, &o.onOpen)
	return o, err
}

// amendOrder changes the litres an open order books, with why: never below what its deliveries
// already hold. The change is kept in the order's history.
func (h *Handler) amendOrder(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "orderID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Litres tax.Dec `json:"litres"`
		Reason string  `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	litres := qty(in.Litres, f, "litres")
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 200 {
		f["reason"] = "Say why the order changes, in 3 to 200 characters."
	}
	if _, bad := f["litres"]; !bad && litres <= 0 {
		f["litres"] = "Give the litres the order now books."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		o, err := lockOrder(q, tx, id)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, o.branch) {
			return errNoAccess
		}
		if o.status != "booked" && o.status != "part_delivered" {
			return problem(http.StatusConflict, "order_closed", "Only an open order can be amended; this one is "+strings.ReplaceAll(o.status, "_", " ")+".")
		}
		if litres < o.onSlips {
			return fieldErrors{"litres": "Its deliveries already hold " + litresText(o.onSlips) + " L; the order books at least that."}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_order_amendments (company_id, order_id, old_litres, new_litres, reason, created_by)
			VALUES ($1, $2, $3::numeric / 1000, $4::numeric / 1000, $5, $6)`, q.company, id, o.litres, litres, reason, q.p.UserID); err != nil {
			return err
		}
		// An order whose closed deliveries now reach what it books reads delivered.
		if _, err := tx.Exec(q.ctx, `UPDATE pump_orders SET litres = $2::numeric / 1000,
			status = CASE WHEN status = 'part_delivered' AND $3 >= $2 THEN 'delivered' ELSE status END WHERE id = $1`, id, litres, o.onSlips-o.onOpen); err != nil {
			return err
		}
		q.audit(tx, "order_amended", "pump_order", id.String(), map[string]any{"from": tax.FormatFixed(o.litres, 3), "to": tax.FormatFixed(litres, 3), "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closeOrderShort closes a part delivered order: the litres not delivered are given up, with why.
// What was delivered stays billed.
func (h *Handler) closeOrderShort(w http.ResponseWriter, r *http.Request) {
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
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 200 {
		reply(w, r, fieldErrors{"reason": "Say why the rest is not delivered, in 3 to 200 characters."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		o, err := lockOrder(q, tx, id)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, o.branch) {
			return errNoAccess
		}
		if o.status != "part_delivered" {
			return problem(http.StatusConflict, "not_part_delivered", "Only a part delivered order closes short; cancel a booked one instead.")
		}
		if o.onOpen > 0 {
			return problem(http.StatusConflict, "order_on_slip", "This order is on a delivery of an open trip; close that trip first.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_orders SET status = 'short_closed', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(),
			cancelled_litres = litres - $4::numeric / 1000 WHERE id = $1`, id, reason, q.p.UserID, o.onSlips); err != nil {
			return err
		}
		q.audit(tx, "order_closed_short", "pump_order", id.String(), map[string]any{"delivered": tax.FormatFixed(o.onSlips, 3), "givenUp": tax.FormatFixed(o.litres-o.onSlips, 3), "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recordAttempt records a delivery of an open trip that did not happen as booked: failed, or the fuel
// returned on the bowser. It bills nothing; the fuel stays in the bowser and the order stays open.
func (h *Handler) recordAttempt(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "orderID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		ShiftID string  `json:"shiftId"`
		Outcome string  `json:"outcome"`
		Litres  tax.Dec `json:"litres"`
		Reason  string  `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	shift, err := uuid.Parse(in.ShiftID)
	if err != nil {
		f["shiftId"] = "Choose the trip it happened on."
	}
	if in.Outcome != "failed" && in.Outcome != "returned" {
		f["outcome"] = "Choose failed or returned."
	}
	var litres int64
	if strings.TrimSpace(string(in.Litres)) != "" {
		litres = qty(in.Litres, f, "litres")
	}
	if _, bad := f["litres"]; !bad && (litres < 0 || in.Outcome == "returned" && litres == 0) {
		f["litres"] = "Give the litres that came back on the bowser."
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 200 {
		f["reason"] = "Say what happened, in 3 to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		o, err := lockOrder(q, tx, id)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, o.branch) {
			return errNoAccess
		}
		if o.status != "booked" && o.status != "part_delivered" {
			return problem(http.StatusConflict, "order_closed", "This order is "+strings.ReplaceAll(o.status, "_", " ")+".")
		}
		var status string
		var branch uuid.UUID
		err = tx.QueryRow(q.ctx, `SELECT s.status, d.branch_id FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id = $1`, shift).Scan(&status, &branch)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && branch != o.branch {
			return fieldErrors{"shiftId": "Choose a trip of the order's branch."}
		} else if err != nil {
			return err
		}
		if status != "open" && status != "correction" {
			return fieldErrors{"shiftId": "Record it on the trip while it is open."}
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_delivery_attempts (id, company_id, order_id, shift_id, outcome, litres, reason, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric / 1000, $7, $8)`, out.ID, q.company, id, shift, in.Outcome, litres, reason, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "delivery_"+in.Outcome, "pump_order", id.String(), map[string]any{"shift": shift, "litres": tax.FormatFixed(litres, 3), "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// litresText writes thousandths of a litre without trailing zeros: 500, 12.5.
func litresText(v int64) string {
	s := tax.FormatFixed(v, 3)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
