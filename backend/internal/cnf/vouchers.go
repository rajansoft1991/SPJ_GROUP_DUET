package cnf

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
)

// Vouchers: stock receipt (both stocks up), the principal's sale order, gate pass (no stock),
// lifting certificate (book stock down), packing slip (physical stock down) and stock adjustment.
// Nothing is edited or deleted; a wrong voucher is cancelled with a reason, and a cancel the stock
// cannot bear is refused.

func urlID(r *http.Request) (uuid.UUID, error) { return uuid.Parse(chi.URLParam(r, "id")) }

// ---------- Stock receipt ----------

type receiptIn struct {
	BranchID, PrincipalID, GodownID, ProductID, ReceiptDate, Quantity string
	Bags, DamagedBags                                                 *int
	Source, SourceDoc, TruckNo, ReceivedBy                            string
}

func (h *Handler) createReceipt(w http.ResponseWriter, r *http.Request) {
	var in receiptIn
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch := parseID(in.BranchID, f, "branchId", "Choose the branch.")
	if len(f) == 0 && !q.branchAllowed(ResStock, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may enter warehouse stock."
	}
	principal := parseID(in.PrincipalID, f, "principalId", "Choose the principal whose goods arrived.")
	godown := parseID(in.GodownID, f, "godownId", "Choose the godown.")
	product := parseID(in.ProductID, f, "productId", "Choose the product.")
	day := parseDay(in.ReceiptDate, f, "receiptDate")
	qty := parseQty(in.Quantity, f, "quantity")
	bags := parseBags(in.Bags, f, "bags")
	damaged := 0
	if in.DamagedBags != nil {
		damaged = *in.DamagedBags
		if damaged < 0 || (bags != nil && damaged > *bags) {
			f["damagedBags"] = "Give the damaged bags, from 0 up to the bags received."
		}
	}
	if !textLen(in.Source, 3, 120) {
		f["source"] = "Say where the goods came from (for example H&T rake and challan, or the principal's transfer note)."
	}
	if !textLen(in.ReceivedBy, 2, 80) {
		f["receivedBy"] = "Give the name of the godown in-charge who counted and signed."
	}
	if in.SourceDoc != "" && !textLen(in.SourceDoc, 1, 40) {
		f["sourceDoc"] = "Up to 40 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var out struct {
		ID uuid.UUID `json:"id"`
		No string    `json:"receiptNo"`
	}
	err := h.tx(q, ResStock, authz.Create, func(tx pgx.Tx) error {
		if err := checkGodown(q, tx, godown, branch, "godownId"); err != nil {
			return err
		}
		if err := checkProduct(q, tx, product, principal); err != nil {
			return err
		}
		if err := lockStock(q, tx, godown, product); err != nil {
			return err
		}
		no, err := nextNo(q, tx, branch, "WR", "cnf_receipts", "receipt_no", day)
		if err != nil {
			return err
		}
		out.No = no
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_receipts (company_id, branch_id, receipt_no, principal_id, godown_id, product_id, receipt_date, quantity, bags, damaged_bags,
			source, source_doc, truck_no, received_by, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11, $12, $13, $14, $15) RETURNING id`,
			q.company, branch, no, principal, godown, product, day, q3(qty), bags, damaged, strings.TrimSpace(in.Source), optText(in.SourceDoc),
			optText(strings.ToUpper(in.TruckNo)), strings.TrimSpace(in.ReceivedBy), q.p.UserID).Scan(&out.ID); err != nil {
			return err
		}
		q.audit(tx, "receipt_created", "cnf_receipt", out.ID.String(), map[string]any{"no": no, "quantity": q3(qty), "source": in.Source})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func checkGodown(q *req, tx pgx.Tx, godown, branch uuid.UUID, field string) error {
	var b uuid.UUID
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT branch_id, is_active FROM cnf_godowns WHERE id = $1`, godown).Scan(&b, &active); err != nil || b != branch || !active {
		return fieldErrors{field: "Choose an active godown of this branch."}
	}
	if err := mayWork(q, tx, godown); err != nil {
		return fieldErrors{field: "Choose a godown you are assigned to."}
	}
	return nil
}

func checkProduct(q *req, tx pgx.Tx, product, principal uuid.UUID) error {
	var p uuid.UUID
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT principal_id, is_active FROM cnf_products WHERE id = $1`, product).Scan(&p, &active); err != nil || p != principal || !active {
		return fieldErrors{"productId": "Choose an active product of this principal."}
	}
	var pa bool
	if err := tx.QueryRow(q.ctx, `SELECT is_active FROM cnf_principals WHERE id = $1`, principal).Scan(&pa); err != nil || !pa {
		return fieldErrors{"principalId": "Choose an active principal."}
	}
	return nil
}

type reason struct{ Reason string }

func readReason(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in reason
	if !httpx.Decode(w, r, &in) {
		return "", false
	}
	if !textLen(in.Reason, 3, 200) {
		reply(w, r, fieldErrors{"reason": "Give the reason, 3 to 200 characters."})
		return "", false
	}
	return strings.TrimSpace(in.Reason), true
}

func (h *Handler) cancelReceipt(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	why, ok := readReason(w, r)
	if !ok {
		return
	}
	q := begin(r)
	err = h.tx(q, ResStock, authz.Approve, func(tx pgx.Tx) error {
		var branch, godown, product uuid.UUID
		var no string
		var qtyT string
		var cancelled *time.Time
		var billed *uuid.UUID
		var rday time.Time
		var rbags *int
		// Locked first, so a fee bill being made either takes the receipt before this reads it or waits.
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, godown_id, product_id, receipt_no, quantity::text, cancelled_at, bill_id, receipt_date, bags FROM cnf_receipts WHERE id = $1 FOR UPDATE`, id).
			Scan(&branch, &godown, &product, &no, &qtyT, &cancelled, &billed, &rday, &rbags); err != nil {
			return err
		}
		if !q.branchAllowed(ResStock, authz.Approve, branch) {
			return errNoAccess
		}
		if err := mayWork(q, tx, godown); err != nil {
			return err
		}
		if cancelled != nil {
			return problem(http.StatusConflict, "already_cancelled", "This receipt is already cancelled.")
		}
		if billed != nil {
			return problem(http.StatusConflict, "receipt_billed", "This receipt is on a fee bill to the principal. Correct the bill with a credit note; the receipt stays.")
		}
		if err := lockStock(q, tx, godown, product); err != nil {
			return err
		}
		book, err := minFrom(q, tx, godown, product, "book", rday)
		if err != nil {
			return err
		}
		phys, err := minFrom(q, tx, godown, product, "physical", rday)
		if err != nil {
			return err
		}
		qty := mustQty(qtyT)
		if rbags != nil {
			bb, err := minBagsFrom(q, tx, godown, product, "book", rday)
			if err != nil {
				return err
			}
			pb, err := minBagsFrom(q, tx, godown, product, "physical", rday)
			if err != nil {
				return err
			}
			if int64(*rbags) > bb || int64(*rbags) > pb {
				return problem(http.StatusConflict, "stock_used", fmt.Sprintf("Part of this receipt's bags have already gone out (lowest since it: book %d, physical %d bags; receipt %d bags).", bb, pb, *rbags))
			}
		}
		if book < qty || phys < qty {
			return problem(http.StatusConflict, "stock_used",
				"Part of this receipt has already gone out (lowest book stock since it "+q3(book)+" MT, physical "+q3(phys)+" MT, receipt "+q3(qty)+" MT). Cancel the lifting certificates or packing slips after it first, or record a stock adjustment.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_receipts SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, why); err != nil {
			return err
		}
		q.audit(tx, "receipt_cancelled", "cnf_receipt", id.String(), map[string]any{"no": no, "reason": why})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- The principal's sale order ----------

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, PrincipalID, OrderNo, OrderDate, PartyID, ProductID, Quantity, ValidTill string
		Bags                                                                               *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch := parseID(in.BranchID, f, "branchId", "Choose the branch.")
	if len(f) == 0 && !q.branchAllowed(ResOrder, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may enter orders."
	}
	principal := parseID(in.PrincipalID, f, "principalId", "Choose the principal.")
	party := parseID(in.PartyID, f, "partyId", "Choose the principal's party.")
	product := parseID(in.ProductID, f, "productId", "Choose the product.")
	if !textLen(in.OrderNo, 1, 40) {
		f["orderNo"] = "Give the principal's order number, up to 40 characters."
	}
	day := parseDay(in.OrderDate, f, "orderDate")
	qty := parseQty(in.Quantity, f, "quantity")
	bags := parseBags(in.Bags, f, "bags")
	var till *time.Time
	if strings.TrimSpace(in.ValidTill) != "" {
		t, err := time.Parse("2006-01-02", in.ValidTill)
		if err != nil || t.Before(day) {
			f["validTill"] = "Give a day on or after the order date, or leave it empty."
		} else {
			till = &t
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err := h.tx(q, ResOrder, authz.Create, func(tx pgx.Tx) error {
		if err := checkProduct(q, tx, product, principal); err != nil {
			return err
		}
		var pp uuid.UUID
		var active bool
		var pname string
		var paddr *string
		if err := tx.QueryRow(q.ctx, `SELECT principal_id, is_active, name, address FROM cnf_parties WHERE id = $1`, party).Scan(&pp, &active, &pname, &paddr); err != nil || pp != principal || !active {
			return fieldErrors{"partyId": "Choose an active party of this principal."}
		}
		// The short entry (one product, no warehouse): received on its order date as a delivery order;
		// its one line has no godown, so each gate pass picks it.
		no, err := nextNo(q, tx, branch, "WO", "cnf_orders", "receipt_no", day)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cnf-ref:' || $1::text, 0))`, q.company); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) + 1 FROM cnf_orders WHERE company_id = $1`, q.company).Scan(&n); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_orders (company_id, branch_id, principal_id, order_no, order_date, party_id, product_id, quantity, bags, valid_till, created_by,
			ref_no, receipt_no, received_date, order_type, recon_applicable, party_name, party_address)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10, $11, $12, $13, $5, 'delivery_order', true, $14, $15) RETURNING id`,
			q.company, branch, principal, strings.TrimSpace(in.OrderNo), day, party, product, q3(qty), bags, till, q.p.UserID,
			fmt.Sprintf("SOR%08d", n), no, pname, paddr).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO cnf_order_lines (company_id, branch_id, order_id, product_id, batch_date, quantity, bags, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8)`, q.company, branch, id, product, day, q3(qty), bags, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "order_created", "cnf_order", id.String(), map[string]any{"orderNo": in.OrderNo, "quantity": q3(qty)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// closeOrder ends an order short: what its gate passes hold stays, the rest will not be lifted.
func (h *Handler) closeOrder(w http.ResponseWriter, r *http.Request) {
	h.endOrder(w, r, "closed")
}

// cancelOrder cancels an order no gate pass was issued on.
func (h *Handler) cancelOrder(w http.ResponseWriter, r *http.Request) {
	h.endOrder(w, r, "cancelled")
}

func (h *Handler) endOrder(w http.ResponseWriter, r *http.Request, to string) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	why, ok := readReason(w, r)
	if !ok {
		return
	}
	q := begin(r)
	err = h.tx(q, ResOrder, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status, no string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, order_no FROM cnf_orders WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status, &no); err != nil {
			return err
		}
		if !q.branchAllowed(ResOrder, authz.Approve, branch) {
			return errNoAccess
		}
		if status != "open" {
			return problem(http.StatusConflict, "order_not_open", "This order is already "+status+".")
		}
		var open, live int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE status = 'open'), count(*) FILTER (WHERE status <> 'cancelled') FROM cnf_gate_passes WHERE order_id = $1`, id).Scan(&open, &live); err != nil {
			return err
		}
		if to == "cancelled" && live > 0 {
			return problem(http.StatusConflict, "order_has_gate_pass", "A gate pass was issued on this order; close it short instead of cancelling it.")
		}
		if to == "closed" && open > 0 {
			return problem(http.StatusConflict, "gate_pass_open", "Finish, close or cancel the open gate passes of this order first.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_orders SET status = $2, close_reason = $3, closed_by = $4, closed_at = now() WHERE id = $1`, id, to, why, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "order_"+to, "cnf_order", id.String(), map[string]any{"orderNo": no, "reason": why})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Gate pass ----------

func (h *Handler) createGatePass(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OrderID, GodownID, GPDate, TruckNo, Driver, Quantity string
		Bags                                                 *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	order := parseID(in.OrderID, f, "orderId", "Choose the principal's order.")
	godown := parseID(in.GodownID, f, "godownId", "Choose the godown the truck goes to.")
	day := parseDay(in.GPDate, f, "gpDate")
	if !textLen(in.TruckNo, 1, 20) {
		f["truckNo"] = "Give the truck number."
	}
	if in.Driver != "" && !textLen(in.Driver, 1, 80) {
		f["driver"] = "Up to 80 characters."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	bags := parseBags(in.Bags, f, "bags")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var out struct {
		ID uuid.UUID `json:"id"`
		No string    `json:"gpNo"`
	}
	err := h.tx(q, ResOrder, authz.Create, func(tx pgx.Tx) error {
		var branch, product uuid.UUID
		var status string
		var orderQtyT string
		var orderDate time.Time
		var till *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, product_id, status, quantity::text, order_date, valid_till FROM cnf_orders WHERE id = $1 FOR UPDATE`, order).
			Scan(&branch, &product, &status, &orderQtyT, &orderDate, &till); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"orderId": "Choose the principal's order."}
			}
			return err
		}
		if !q.branchAllowed(ResOrder, authz.Create, branch) {
			return errNoAccess
		}
		if status != "open" {
			return fieldErrors{"orderId": "This order is " + status + "; no gate pass can be issued on it."}
		}
		if day.Before(orderDate) {
			return fieldErrors{"gpDate": "Give a day on or after the order date, " + dmy(orderDate) + "."}
		}
		if till != nil && day.After(*till) {
			return fieldErrors{"gpDate": "The order was valid till " + dmy(*till) + "; ask the principal to extend it."}
		}
		if err := checkGodown(q, tx, godown, branch, "godownId"); err != nil {
			return err
		}
		// The short entry works on an order of one line; an order of several lines picks its line on
		// the Sale Order's Gate Pass screen.
		var line uuid.UUID
		var lgodown *uuid.UUID
		var nlines int
		if err := tx.QueryRow(q.ctx, `SELECT (array_agg(id))[1], (array_agg(godown_id))[1], count(*) FROM cnf_order_lines WHERE order_id = $1`, order).Scan(&line, &lgodown, &nlines); err != nil || nlines != 1 {
			return fieldErrors{"orderId": "This order has several product lines; issue its gate pass on the Sale Order's Gate Pass screen."}
		}
		if lgodown != nil && *lgodown != godown {
			return fieldErrors{"godownId": "This order's line goes from another warehouse."}
		}
		used, err := orderUsed(q, tx, order)
		if err != nil {
			return err
		}
		if left := mustQty(orderQtyT) - used; qty > left {
			return fieldErrors{"quantity": "The order has " + q3(left) + " MT left to issue."}
		}
		no, err := nextNo(q, tx, branch, "GP", "cnf_gate_passes", "gp_no", day)
		if err != nil {
			return err
		}
		out.No = no
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_gate_passes (company_id, branch_id, gp_no, order_id, godown_id, gp_date, truck_no, driver, quantity, bags, created_by, line_id, product_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10, $11, $12, $13) RETURNING id`,
			q.company, branch, no, order, godown, day, strings.ToUpper(strings.TrimSpace(in.TruckNo)), optText(in.Driver), q3(qty), bags, q.p.UserID, line, product).Scan(&out.ID); err != nil {
			return err
		}
		q.audit(tx, "gate_pass_created", "cnf_gate_pass", out.ID.String(), map[string]any{"no": no, "quantity": q3(qty), "truck": in.TruckNo})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

type gpRow struct {
	branch, order, godown, product uuid.UUID
	no, status                     string
	day                            time.Time
	qty                            int64
}

func lockGatePass(q *req, tx pgx.Tx, id uuid.UUID) (gpRow, error) {
	var g gpRow
	var qtyT string
	err := tx.QueryRow(q.ctx, `SELECT gp.branch_id, gp.order_id, gp.godown_id, gp.product_id, gp.gp_no, gp.status, gp.gp_date, gp.quantity::text
		FROM cnf_gate_passes gp WHERE gp.id = $1 FOR UPDATE`, id).
		Scan(&g.branch, &g.order, &g.godown, &g.product, &g.no, &g.status, &g.day, &qtyT)
	g.qty = mustQty(qtyT)
	if err == nil {
		err = mayWork(q, tx, g.godown)
	}
	return g, err
}

// settle marks a gate pass done once its lifting certificates and packing slips both reach its
// quantity (and open again when a cancel takes one back), and an order closed once all of it went.
func settle(q *req, tx pgx.Tx, gpID uuid.UUID, g gpRow) error {
	lifted, packed, err := gpDone(q, tx, gpID)
	if err != nil {
		return err
	}
	switch {
	case g.status == "open" && lifted == g.qty && packed == g.qty:
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_gate_passes SET status = 'done', closed_at = now(), closed_by = $2 WHERE id = $1`, gpID, q.p.UserID); err != nil {
			return err
		}
	case g.status == "done" && (lifted < g.qty || packed < g.qty):
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_gate_passes SET status = 'open', closed_at = NULL, closed_by = NULL WHERE id = $1`, gpID); err != nil {
			return err
		}
	}
	return settleOrder(q, tx, g.order)
}

const fullyLifted = "Fully lifted."

func settleOrder(q *req, tx pgx.Tx, order uuid.UUID) error {
	var status, qtyT string
	var reasonT *string
	if err := tx.QueryRow(q.ctx, `SELECT status, quantity::text, close_reason FROM cnf_orders WHERE id = $1 FOR UPDATE`, order).Scan(&status, &qtyT, &reasonT); err != nil {
		return err
	}
	var liftedDone int64
	var open int
	if err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(CASE WHEN status IN ('done', 'short') THEN
		(SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL) ELSE 0 END) * 1000)::bigint, 0),
		count(*) FILTER (WHERE status = 'open')
		FROM cnf_gate_passes gp WHERE order_id = $1`, order).Scan(&liftedDone, &open); err != nil {
		return err
	}
	full := open == 0 && liftedDone == mustQty(qtyT)
	switch {
	case status == "open" && full:
		_, err := tx.Exec(q.ctx, `UPDATE cnf_orders SET status = 'closed', close_reason = $2, closed_at = now(), closed_by = $3 WHERE id = $1`, order, fullyLifted, q.p.UserID)
		return err
	case status == "closed" && reasonT != nil && *reasonT == fullyLifted && !full:
		_, err := tx.Exec(q.ctx, `UPDATE cnf_orders SET status = 'open', close_reason = NULL, closed_at = NULL, closed_by = NULL WHERE id = $1`, order)
		return err
	}
	return nil
}

// closeGatePass closes a gate pass short: the truck took less. Only when its lifting certificates and
// packing slips are equal (nothing left to trace); the rest goes back to the order.
func (h *Handler) closeGatePass(w http.ResponseWriter, r *http.Request) {
	h.endGatePass(w, r, "short")
}

// cancelGatePass cancels a gate pass nothing was lifted on.
func (h *Handler) cancelGatePass(w http.ResponseWriter, r *http.Request) {
	h.endGatePass(w, r, "cancelled")
}

func (h *Handler) endGatePass(w http.ResponseWriter, r *http.Request, to string) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	why, ok := readReason(w, r)
	if !ok {
		return
	}
	q := begin(r)
	err = h.tx(q, ResOrder, authz.Approve, func(tx pgx.Tx) error {
		g, err := lockGatePass(q, tx, id)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResOrder, authz.Approve, g.branch) {
			return errNoAccess
		}
		if g.status != "open" {
			return problem(http.StatusConflict, "gate_pass_not_open", "This gate pass is already "+gpStatusText(g.status)+".")
		}
		lifted, packed, err := gpDone(q, tx, id)
		if err != nil {
			return err
		}
		if to == "cancelled" && (lifted > 0 || packed > 0) {
			return problem(http.StatusConflict, "gate_pass_used", "Goods were lifted on this gate pass; cancel its lifting certificates and packing slips first, or close it short.")
		}
		if to == "short" {
			if lifted == 0 && packed == 0 {
				return problem(http.StatusConflict, "gate_pass_empty", "Nothing was lifted on this gate pass; cancel it instead.")
			}
			if lifted != packed {
				return problem(http.StatusConflict, "gate_pass_unmatched", "Lifting certificates ("+q3(lifted)+" MT) and packing slips ("+q3(packed)+" MT) differ on this gate pass; complete the missing one before closing it.")
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_gate_passes SET status = $2, close_reason = $3, closed_at = now(), closed_by = $4 WHERE id = $1`, id, to, why, q.p.UserID); err != nil {
			return err
		}
		if err := settleOrder(q, tx, g.order); err != nil {
			return err
		}
		q.audit(tx, "gate_pass_"+to, "cnf_gate_pass", id.String(), map[string]any{"no": g.no, "reason": why})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func gpStatusText(s string) string {
	switch s {
	case "done":
		return "complete"
	case "short":
		return "closed short"
	}
	return s
}

// ---------- Lifting certificate and packing slip ----------

func (h *Handler) createLifting(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LCDate, Quantity, InvoiceNo, EwayBillNo, DocNo, Remarks, UnitQuantity string
		Bags                                                                  *int
		Transport                                                             *transportIn `json:"transport"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	day := parseDay(in.LCDate, f, "lcDate")
	var qty int64
	var bags *int
	if in.UnitQuantity == "" { // the gate pass screen gives tonnes and bags; the Sale Order screen the product's unit
		qty = parseQty(in.Quantity, f, "quantity")
		bags = parseBags(in.Bags, f, "bags")
	}
	if in.DocNo != "" && !textLen(in.DocNo, 1, 40) {
		f["docNo"] = "Enter LC Number, up to 40 characters."
	}
	if in.Remarks != "" && !textLen(in.Remarks, 1, 200) {
		f["remarks"] = "Up to 200 characters."
	}
	eway := strings.TrimSpace(in.EwayBillNo)
	if eway != "" && (len(eway) != 12 || strings.Trim(eway, "0123456789") != "") {
		f["ewayBillNo"] = "An e-way bill number has 12 digits."
	}
	if in.InvoiceNo != "" && !textLen(in.InvoiceNo, 1, 40) {
		f["invoiceNo"] = "Up to 40 characters."
	}
	h.out(w, r, f, "lifting", day, qty, bags, in.UnitQuantity, func(q *req, tx pgx.Tx, gp uuid.UUID, g gpRow, no string, qty int64, bags *int) (uuid.UUID, error) {
		tp, err := transport(q, tx, in.Transport, g.branch, false, "transport.")
		if err != nil {
			return uuid.Nil, err
		}
		var id uuid.UUID
		err = tx.QueryRow(q.ctx, `INSERT INTO cnf_liftings (company_id, branch_id, lc_no, gate_pass_id, lc_date, quantity, bags, invoice_no, eway_bill_no, created_by, doc_no, remarks, transport)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, $10, $11, $12, $13::jsonb) RETURNING id`,
			q.company, g.branch, no, gp, day, q3(qty), bags, optText(in.InvoiceNo), optText(eway), q.p.UserID, optText(in.DocNo), optText(in.Remarks), jsonOrNil(tp)).Scan(&id)
		return id, err
	})
}

func (h *Handler) createPackingSlip(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PSDate, Quantity, LoadedBy string
		Bags                       *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	day := parseDay(in.PSDate, f, "psDate")
	qty := parseQty(in.Quantity, f, "quantity")
	bags := parseBags(in.Bags, f, "bags")
	if !textLen(in.LoadedBy, 2, 80) {
		f["loadedBy"] = "Give the name of who loaded the truck (gang or godown staff)."
	}
	h.out(w, r, f, "packing", day, qty, bags, "", func(q *req, tx pgx.Tx, gp uuid.UUID, g gpRow, no string, qty int64, bags *int) (uuid.UUID, error) {
		var id uuid.UUID
		err := tx.QueryRow(q.ctx, `INSERT INTO cnf_packing_slips (company_id, branch_id, ps_no, gate_pass_id, ps_date, quantity, bags, loaded_by, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9) RETURNING id`,
			q.company, g.branch, no, gp, day, q3(qty), bags, strings.TrimSpace(in.LoadedBy), q.p.UserID).Scan(&id)
		return id, err
	})
}

// out takes goods out against a gate pass: a lifting certificate from the book stock, a packing slip
// from the physical stock. Neither goes past the gate pass's quantity or below zero on its own stock.
func (h *Handler) out(w http.ResponseWriter, r *http.Request, f fieldErrors, kind string, day time.Time, qty int64, bags *int, unit string,
	insert func(*req, pgx.Tx, uuid.UUID, gpRow, string, int64, *int) (uuid.UUID, error)) {
	gp, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	dateField, label, stockName, code, table, col := "lcDate", "lifting certificate", "book", "LC", "cnf_liftings", "lc_no"
	if kind == "packing" {
		dateField, label, stockName, code, table, col = "psDate", "packing slip", "physical", "PK", "cnf_packing_slips", "ps_no"
	}
	q := begin(r)
	var out struct {
		ID     uuid.UUID `json:"id"`
		No     string    `json:"no"`
		Status string    `json:"gatePassStatus"`
	}
	err = h.tx(q, ResStock, authz.Create, func(tx pgx.Tx) error {
		g, err := lockGatePass(q, tx, gp)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResStock, authz.Create, g.branch) {
			return errNoAccess
		}
		if g.status != "open" {
			return problem(http.StatusConflict, "gate_pass_not_open", "This gate pass is "+gpStatusText(g.status)+"; nothing more can be lifted on it.")
		}
		if unit != "" {
			bag, _, err := productBag(q, tx, g.product)
			if err != nil {
				return err
			}
			uf := fieldErrors{}
			qty, bags = unitQty(unit, bag, uf, "quantity")
			if len(uf) > 0 {
				return uf
			}
		}
		if day.Before(g.day) {
			return fieldErrors{dateField: "Give a day on or after the gate pass, " + dmy(g.day) + "."}
		}
		lifted, packed, err := gpDone(q, tx, gp)
		if err != nil {
			return err
		}
		done := lifted
		if kind == "packing" {
			done = packed
		}
		if left := g.qty - done; qty > left {
			return fieldErrors{"quantity": "The gate pass has " + q3(left) + " MT left for a " + label + "."}
		}
		if err := lockStock(q, tx, g.godown, g.product); err != nil {
			return err
		}
		have, err := minFrom(q, tx, g.godown, g.product, stockName, day)
		if err != nil {
			return err
		}
		if qty > have {
			return fieldErrors{"quantity": "The godown's " + stockName + " stock of this product is " + q3(have) + " MT on " + dmy(day) + " or a later day."}
		}
		// Bags too: not past the gate pass's bags, when it gives them.
		if bags != nil {
			var gpBags *int
			var doneBags int
			if err := tx.QueryRow(q.ctx, `SELECT bags, (SELECT COALESCE(sum(bags), 0) FROM `+table+` WHERE gate_pass_id = $1 AND cancelled_at IS NULL)::int
				FROM cnf_gate_passes WHERE id = $1`, gp).Scan(&gpBags, &doneBags); err != nil {
				return err
			}
			if gpBags != nil && doneBags+*bags > *gpBags {
				return fieldErrors{"bags": fmt.Sprintf("The gate pass has %d bags left for a %s.", *gpBags-doneBags, label)}
			}
			haveBags, err := minBagsFrom(q, tx, g.godown, g.product, stockName, day)
			if err != nil {
				return err
			}
			if int64(*bags) > haveBags {
				return fieldErrors{"bags": fmt.Sprintf("The godown's %s stock of this product is %d bags on %s or a later day (receipts without bags count none).", stockName, haveBags, dmy(day))}
			}
		}
		no, err := nextNo(q, tx, g.branch, code, table, col, day)
		if err != nil {
			return err
		}
		id, err := insert(q, tx, gp, g, no, qty, bags)
		if err != nil {
			return err
		}
		if err := settle(q, tx, gp, g); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT status FROM cnf_gate_passes WHERE id = $1`, gp).Scan(&out.Status); err != nil {
			return err
		}
		out.ID, out.No = id, no
		q.audit(tx, kind+"_created", table[:len(table)-1], id.String(), map[string]any{"no": no, "gatePass": g.no, "quantity": q3(qty)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// cancelOut cancels a lifting certificate or packing slip; the gate pass opens again for the rest.
func (h *Handler) cancelOut(kind string) http.HandlerFunc {
	table, col, label := "cnf_liftings", "lc_no", "lifting certificate"
	if kind == "packing" {
		table, col, label = "cnf_packing_slips", "ps_no", "packing slip"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := urlID(r)
		if err != nil {
			reply(w, r, pgx.ErrNoRows)
			return
		}
		why, ok := readReason(w, r)
		if !ok {
			return
		}
		q := begin(r)
		err = h.tx(q, ResStock, authz.Approve, func(tx pgx.Tx) error {
			var gp uuid.UUID
			var no string
			var cancelled *time.Time
			var billed *uuid.UUID
			billCol := "NULL::uuid"
			if kind == "lifting" {
				billCol = "bill_id"
			}
			// The gate pass is locked first (as every voucher on it does), then the voucher itself is read
			// under its row lock, so a fee bill made meanwhile is seen and a stale request cannot cancel it.
			if err := tx.QueryRow(q.ctx, `SELECT gate_pass_id FROM `+table+` WHERE id = $1`, id).Scan(&gp); err != nil {
				return err
			}
			g, err := lockGatePass(q, tx, gp)
			if err != nil {
				return err
			}
			if err := tx.QueryRow(q.ctx, `SELECT `+col+`, cancelled_at, `+billCol+` FROM `+table+` WHERE id = $1 AND gate_pass_id = $2 FOR UPDATE`, id, gp).Scan(&no, &cancelled, &billed); err != nil {
				return err
			}
			if !q.branchAllowed(ResStock, authz.Approve, g.branch) {
				return errNoAccess
			}
			if cancelled != nil {
				return problem(http.StatusConflict, "already_cancelled", "This "+label+" is already cancelled.")
			}
			if billed != nil {
				return problem(http.StatusConflict, "lifting_billed", "This lifting certificate is on a fee bill to the principal. Correct the bill with a credit note; the certificate stays.")
			}
			if g.status == "short" || g.status == "cancelled" {
				return problem(http.StatusConflict, "gate_pass_closed", "Its gate pass "+g.no+" is "+gpStatusText(g.status)+"; nothing on it can change.")
			}
			if _, err := tx.Exec(q.ctx, `UPDATE `+table+` SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, why); err != nil {
				return err
			}
			// Delivery challans stay within what is both lifted and loaded on the gate pass.
			lifted, packed, err := gpDone(q, tx, gp)
			if err != nil {
				return err
			}
			var dc int64
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(quantity) * 1000)::bigint, 0) FROM cnf_challans WHERE gate_pass_id = $1 AND cancelled_at IS NULL`, gp).Scan(&dc); err != nil {
				return err
			}
			if dc > lifted || dc > packed {
				return problem(http.StatusConflict, "challan_depends", "Delivery challans of "+q3(dc)+" MT stand on this gate pass; cancel them first, so they stay within what was lifted and loaded.")
			}
			if err := settle(q, tx, gp, g); err != nil {
				return err
			}
			q.audit(tx, kind+"_cancelled", table[:len(table)-1], id.String(), map[string]any{"no": no, "reason": why})
			return nil
		})
		if err != nil {
			reply(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ---------- Stock adjustment ----------

// createAdjustment records a physical count's shortage or excess (physical stock), or the principal's
// own book correction (book stock). It needs the right to approve, and a reason.
func (h *Handler) createAdjustment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, GodownID, PrincipalID, ProductID, AdjDate, Side, Kind, Quantity, Reason string
		Bags                                                                              *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch := parseID(in.BranchID, f, "branchId", "Choose the branch.")
	if len(f) == 0 && !q.branchAllowed(ResStock, authz.Approve, branch) {
		f["branchId"] = "Choose a branch where you may approve stock adjustments."
	}
	godown := parseID(in.GodownID, f, "godownId", "Choose the godown.")
	principal := parseID(in.PrincipalID, f, "principalId", "Choose the principal.")
	product := parseID(in.ProductID, f, "productId", "Choose the product.")
	day := parseDay(in.AdjDate, f, "adjDate")
	if in.Side != "physical" && in.Side != "book" {
		f["side"] = "Choose physical stock (a godown count) or book stock (the principal's correction)."
	}
	if in.Kind != "shortage" && in.Kind != "excess" {
		f["kind"] = "Choose shortage or excess."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	bags := parseBags(in.Bags, f, "bags")
	if !textLen(in.Reason, 3, 200) {
		f["reason"] = "Give the reason (for example burst bags found in the count of 28/12), 3 to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var out struct {
		ID uuid.UUID `json:"id"`
		No string    `json:"adjNo"`
	}
	err := h.tx(q, ResStock, authz.Approve, func(tx pgx.Tx) error {
		if err := checkGodown(q, tx, godown, branch, "godownId"); err != nil {
			return err
		}
		if err := checkProduct(q, tx, product, principal); err != nil {
			return err
		}
		if err := lockStock(q, tx, godown, product); err != nil {
			return err
		}
		if in.Kind == "shortage" {
			have, err := minFrom(q, tx, godown, product, in.Side, day)
			if err != nil {
				return err
			}
			if qty > have {
				return fieldErrors{"quantity": "The godown's " + in.Side + " stock of this product is " + q3(have) + " MT on " + dmy(day) + " or a later day."}
			}
			if bags != nil {
				hb, err := minBagsFrom(q, tx, godown, product, in.Side, day)
				if err != nil {
					return err
				}
				if int64(*bags) > hb {
					return fieldErrors{"bags": fmt.Sprintf("The godown's %s stock of this product is %d bags on %s or a later day.", in.Side, hb, dmy(day))}
				}
			}
		}
		no, err := nextNo(q, tx, branch, "WA", "cnf_adjustments", "adj_no", day)
		if err != nil {
			return err
		}
		out.No = no
		if err := tx.QueryRow(q.ctx, `INSERT INTO cnf_adjustments (company_id, branch_id, adj_no, godown_id, principal_id, product_id, adj_date, side, kind, quantity, bags, reason, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11, $12, $13) RETURNING id`,
			q.company, branch, no, godown, principal, product, day, in.Side, in.Kind, q3(qty), bags, strings.TrimSpace(in.Reason), q.p.UserID).Scan(&out.ID); err != nil {
			return err
		}
		q.audit(tx, "adjustment_created", "cnf_adjustment", out.ID.String(), map[string]any{"no": no, "side": in.Side, "kind": in.Kind, "quantity": q3(qty), "reason": in.Reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) cancelAdjustment(w http.ResponseWriter, r *http.Request) {
	id, err := urlID(r)
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	why, ok := readReason(w, r)
	if !ok {
		return
	}
	q := begin(r)
	err = h.tx(q, ResStock, authz.Approve, func(tx pgx.Tx) error {
		var branch, godown, product uuid.UUID
		var no, side, kind, qtyT string
		var cancelled *time.Time
		var aday time.Time
		var abags *int
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, godown_id, product_id, adj_no, side, kind, quantity::text, cancelled_at, adj_date, bags FROM cnf_adjustments WHERE id = $1`, id).
			Scan(&branch, &godown, &product, &no, &side, &kind, &qtyT, &cancelled, &aday, &abags); err != nil {
			return err
		}
		if !q.branchAllowed(ResStock, authz.Approve, branch) {
			return errNoAccess
		}
		if err := mayWork(q, tx, godown); err != nil {
			return err
		}
		if cancelled != nil {
			return problem(http.StatusConflict, "already_cancelled", "This adjustment is already cancelled.")
		}
		if err := lockStock(q, tx, godown, product); err != nil {
			return err
		}
		if kind == "excess" { // taking an excess back lowers the stock
			have, err := minFrom(q, tx, godown, product, side, aday)
			if err != nil {
				return err
			}
			if mustQty(qtyT) > have {
				return problem(http.StatusConflict, "stock_used", "The "+side+" stock falls to "+q3(have)+" MT on or after "+dmy(aday)+", less than this excess; it has already gone out.")
			}
			if abags != nil {
				hb, err := minBagsFrom(q, tx, godown, product, side, aday)
				if err != nil {
					return err
				}
				if int64(*abags) > hb {
					return problem(http.StatusConflict, "stock_used", fmt.Sprintf("The %s stock falls to %d bags on or after %s, less than this excess; it has already gone out.", side, hb, dmy(aday)))
				}
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE cnf_adjustments SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, why); err != nil {
			return err
		}
		q.audit(tx, "adjustment_cancelled", "cnf_adjustment", id.String(), map[string]any{"no": no, "reason": why})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
