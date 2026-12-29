package handling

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

// Custody: the goods stay the vendor's. This register shows what of each vendor's goods the
// business holds now: dumped on a rake point's platform and not yet lifted, and received at a godown
// and not yet delivered to the vendor's party. Nothing here enters the company's own stock.

type platformRow struct {
	JobID  uuid.UUID `json:"jobId"`
	JobNo  int       `json:"jobNo"`
	RRNo   string    `json:"rrNo"`
	Vendor string    `json:"vendor"`
	Goods  string    `json:"goods"`
	Qty    string    `json:"quantity"`
}

type godownRow struct {
	GodownID   uuid.UUID `json:"godownId"`
	Godown     string    `json:"godown"`
	CustomerID uuid.UUID `json:"customerId"`
	Vendor     string    `json:"vendor"`
	Goods      string    `json:"goods"`
	Received   string    `json:"received"`
	Delivered  string    `json:"delivered"`
	Balance    string    `json:"balance"`
	Bags       *int64    `json:"bags"`      // bags held, where bags were counted
	InTransit  string    `json:"inTransit"` // on its way there, not yet received: not in the balance
}

// godownCustodySQL: by warehouse or godown, vendor and goods, what came in, went out and is held.
const godownCustodySQL = `
WITH ` + custodyMovesCTE + `,
t AS (SELECT godown_id, customer_id, goods, sum(q) AS q FROM (` + inTransitSQL + `) x GROUP BY 1, 2, 3),
a AS (SELECT godown_id, customer_id, goods, COALESCE(sum(q) FILTER (WHERE q > 0), 0) AS inq, COALESCE(-sum(q) FILTER (WHERE q < 0), 0) AS outq, sum(q) AS bal, sum(b)::bigint AS bags
        FROM cm GROUP BY 1, 2, 3),
k AS (SELECT godown_id, customer_id, goods FROM a UNION SELECT godown_id, customer_id, goods FROM t)
SELECT k.godown_id, s.code || ' ' || s.name, k.customer_id, cu.name, k.goods,
       trim_scale(COALESCE(a.inq, 0))::text, trim_scale(COALESCE(a.outq, 0))::text, trim_scale(COALESCE(a.bal, 0))::text, a.bags, trim_scale(COALESCE(t.q, 0))::text
  FROM k JOIN handling_sites s ON s.id = k.godown_id JOIN customers cu ON cu.id = k.customer_id
  LEFT JOIN a ON a.godown_id = k.godown_id AND a.customer_id = k.customer_id AND a.goods = k.goods
  LEFT JOIN t ON t.godown_id = k.godown_id AND t.customer_id = k.customer_id AND t.goods = k.goods
 ORDER BY s.code, cu.name, k.goods`

func (h *Handler) custody(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	out := struct {
		Platform []platformRow `json:"platform"`
		Godowns  []godownRow   `json:"godowns"`
	}{Platform: []platformRow{}, Godowns: []godownRow{}}
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResJob, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `
			WITH d AS (SELECT u.job_id, w.goods, sum(u.quantity) AS q FROM handling_unloads u JOIN handling_wagons w ON w.id = u.wagon_id
			            WHERE u.operation = 'indirect' GROUP BY 1, 2),
			     l AS (SELECT job_id, goods, sum(quantity) AS q FROM handling_loads WHERE source = 'platform' GROUP BY 1, 2)
			SELECT j.id, j.job_no, j.rr_no, cu.name, d.goods, trim_scale(d.q - COALESCE(l.q, 0))::text
			  FROM d JOIN handling_jobs j ON j.id = d.job_id JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id
			  LEFT JOIN l ON l.job_id = d.job_id AND l.goods = d.goods
			 WHERE j.branch_id = $1 AND j.status <> 'cancelled' AND d.q - COALESCE(l.q, 0) <> 0 ORDER BY j.job_no, d.goods`, branch)
		if err != nil {
			return err
		}
		out.Platform, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (platformRow, error) {
			var x platformRow
			return x, r.Scan(&x.JobID, &x.JobNo, &x.RRNo, &x.Vendor, &x.Goods, &x.Qty)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, godownCustodySQL, branch)
		if err != nil {
			return err
		}
		out.Godowns, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (godownRow, error) {
			var x godownRow
			return x, r.Scan(&x.GodownID, &x.Godown, &x.CustomerID, &x.Vendor, &x.Goods, &x.Received, &x.Delivered, &x.Balance, &x.Bags, &x.InTransit)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) listIssues(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID          uuid.UUID `json:"id"`
		Date        string    `json:"date"`
		Godown      string    `json:"godown"`
		Vendor      string    `json:"vendor"`
		Goods       string    `json:"goods"`
		Qty         string    `json:"quantity"`
		Bags        *int      `json:"bags"`
		TruckNo     string    `json:"truckNo"`
		Party       string    `json:"party"`
		VendorOrder *string   `json:"vendorOrder"`
		Cancelled   *string   `json:"cancelReason"`
		Value       *string   `json:"goodsValue"`
		Eway        *string   `json:"ewayBillNo"`
		Consignee   *string   `json:"consigneeGstin"`
		VendorGSTIN string    `json:"vendorGstin"`
		Exempt      *string   `json:"ewayExempt"`
		ExemptNote  *string   `json:"ewayExemptNote"`
		PodOn       *string   `json:"podOn"`
		PodBy       *string   `json:"podBy"`
		WhLoading   bool      `json:"whLoading"`
		WhTransport bool      `json:"whTransport"`
		Km          *string   `json:"km"`
		WhBills     *string   `json:"whBills"`
	}
	out := []row{}
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResJob, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT g.id, g.issue_date::text, s.code || ' ' || s.name, cu.name, g.goods, trim_scale(g.quantity)::text, g.bags, g.truck_no, g.party, g.vendor_order, g.cancel_reason,
			g.goods_value::text, g.eway_bill_no, g.consignee_gstin, COALESCE(cu.gstin, ''), g.eway_exempt, g.eway_exempt_note, g.pod_on::text, g.pod_by,
			g.wh_loading, g.wh_transport, trim_scale(g.km)::text,
			(SELECT string_agg(i.invoice_no, ', ' ORDER BY i.invoice_no) FROM handling_wh_bills b JOIN sales_invoices i ON i.id = b.invoice_id WHERE b.id IN (g.loading_bill_id, g.transport_bill_id))
			FROM handling_godown_issues g JOIN handling_sites s ON s.id = g.godown_id JOIN customers cu ON cu.id = g.customer_id
			WHERE g.branch_id = $1 ORDER BY g.issue_date DESC, g.created_at DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Date, &x.Godown, &x.Vendor, &x.Goods, &x.Qty, &x.Bags, &x.TruckNo, &x.Party, &x.VendorOrder, &x.Cancelled, &x.Value, &x.Eway, &x.Consignee, &x.VendorGSTIN, &x.Exempt, &x.ExemptNote, &x.PodOn, &x.PodBy,
				&x.WhLoading, &x.WhTransport, &x.Km, &x.WhBills)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"issues": out})
}

// issueFromGodown delivers a vendor's goods out of a godown to the vendor's party: no more than the
// godown holds of that vendor's goods.
func (h *Handler) issueFromGodown(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, GodownID, CustomerID, Goods, IssueDate, Quantity, TruckNo, Party, VendorOrder string
		GoodsValue, EwayBillNo, ConsigneeGstin, EwayExempt, EwayExemptNote                      string
		Bags                                                                                    *int
		// Warehouse services we did on it, billed where the vendor's contract rates them: we loaded the
		// truck, and our transport carried it to the party (over Km).
		WhLoading, WhTransport bool
		Km                     string
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResJob, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may enter godown deliveries."
	}
	godown, err := uuid.Parse(in.GodownID)
	if err != nil {
		f["godownId"] = "Choose the godown."
	}
	cust, err := uuid.Parse(in.CustomerID)
	if err != nil {
		f["customerId"] = "Choose the vendor whose goods go out."
	}
	goods := strings.TrimSpace(in.Goods)
	if goods == "" {
		f["goods"] = "Choose the goods."
	}
	day, err := time.Parse("2006-01-02", in.IssueDate)
	if err != nil || day.After(istDate(time.Now())) {
		f["issueDate"] = "Give the delivery date; not in the future."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	truck := strings.ToUpper(strings.TrimSpace(in.TruckNo))
	if truck == "" || len([]rune(truck)) > 20 {
		f["truckNo"] = "Give the truck number."
	}
	party := optText(in.Party)
	if party == nil || len([]rune(*party)) > 80 {
		f["party"] = "Give the vendor's party the goods go to."
	}
	if in.Bags != nil && *in.Bags <= 0 {
		f["bags"] = "Give the bags, or leave it empty."
	}
	order := optText(in.VendorOrder)
	if order == nil || len([]rune(*order)) > 40 {
		f["vendorOrder"] = "Give the vendor's delivery order (DO) number: goods in custody go out only on the vendor's order."
	}
	consignee := consigneeGSTIN(in.ConsigneeGstin, f)
	ew := readEway(in.GoodsValue, in.EwayBillNo, in.EwayExempt, in.EwayExemptNote, f)
	var km *string
	if in.WhTransport {
		k, err := tax.ParseFixed(strings.TrimSpace(in.Km), 1)
		if err != nil || k <= 0 || k > 99999 {
			f["km"] = "Give the km from the warehouse to the party: our transport is billed on it."
		} else {
			t := tax.FormatFixed(k, 1)
			km = &t
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResJob, authz.Create, func(tx pgx.Tx) error {
		// The vendor's custody lock first: one change at a time, so two deliveries cannot both take the last of the goods.
		if err := storageLock(q, tx, branch, cust, day); err != nil {
			return err
		}
		var gb uuid.UUID
		var kind string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, is_active FROM handling_sites WHERE id = $1`, godown).Scan(&gb, &kind, &active); err != nil || gb != branch || kind == "rake_point" {
			return fieldErrors{"godownId": "Choose a warehouse or godown of the same branch."}
		}
		if err := checkEway(q, tx, ew, uuid.Nil); err != nil {
			return err
		}
		// No more than is held that day, in MT and bags, and nothing that later days still need.
		if err := checkOut(q, tx, branch, godown, cust, goods, day, qty, in.Bags); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_godown_issues (company_id, branch_id, godown_id, customer_id, goods, issue_date, quantity, bags, truck_no, party, vendor_order, created_by,
			goods_value, eway_bill_no, consignee_gstin, eway_exempt, eway_exempt_note, wh_loading, wh_transport, km)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10, $11, $12, $13::numeric / 100, $14, $15, $16, $17, $18, $19, $20::numeric) RETURNING id`,
			q.company, branch, godown, cust, goods, day, q3(qty), in.Bags, truck, party, order, q.p.UserID, ew.value, ew.number, consignee, ew.exempt, ew.note,
			in.WhLoading, in.WhTransport, km).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "godown_issued", "handling_godown_issue", id.String(), map[string]any{"godown": godown, "vendor": cust, "goods": goods, "quantity": q3(qty), "truck": truck})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// cancelIssue cancels a wrong delivery from custody, with a reason: the goods count as held again.
func (h *Handler) cancelIssue(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "issueID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Reason string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 3 || len([]rune(reason)) > 200 {
		reply(w, r, fieldErrors{"reason": "Give the reason, 3 to 200 characters."})
		return
	}
	q := begin(r)
	var note string
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		var branch, cust uuid.UUID
		var day time.Time
		var done bool
		var pod *time.Time
		var eway *string
		var made time.Time
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, customer_id, issue_date, cancelled_at IS NOT NULL, pod_on, eway_bill_no, created_at FROM handling_godown_issues WHERE id = $1 FOR UPDATE`, id).
			Scan(&branch, &cust, &day, &done, &pod, &eway, &made); err != nil {
			return err
		}
		var whBill *string
		if err := tx.QueryRow(q.ctx, `SELECT i.invoice_no FROM handling_godown_issues g JOIN handling_wh_bills b ON b.id IN (g.loading_bill_id, g.transport_bill_id)
			JOIN sales_invoices i ON i.id = b.invoice_id WHERE g.id = $1 LIMIT 1`, id).
			Scan(&whBill); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if whBill != nil {
			return problem(http.StatusConflict, "wh_billed", "This delivery is billed on warehouse bill "+*whBill+"; correct that bill with a credit note, the delivery stays.")
		}
		if pod != nil {
			return problem(http.StatusConflict, "delivered", "The party signed for these goods on "+pod.Format("02/01/2006")+"; a delivery made cannot be cancelled. Record a return as goods found in excess.")
		}
		note = ewayCancelNote(eway, made)
		if !q.branchAllowed(ResJob, authz.Approve, branch) {
			return errNoAccess
		}
		if done {
			return problem(http.StatusConflict, "already_cancelled", "This delivery is already cancelled.")
		}
		if err := storageLock(q, tx, branch, cust, day); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_godown_issues SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, reason); err != nil {
			return err
		}
		q.audit(tx, "godown_issue_cancelled", "handling_godown_issue", id.String(), map[string]any{"reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	cancelled(w, note)
}

// addCustodyMove shifts a vendor's goods between our warehouses and godowns, or records a shortage
// or an excess found at a physical check, with the reason.
func (h *Handler) addCustodyMove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID, CustomerID, Goods, Kind, MoveDate, FromGodownID, ToGodownID, Quantity, TruckNo, Reason string
		GoodsValue, EwayBillNo, EwayExempt, EwayExemptNote                                               string
		Bags                                                                                             *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResJob, authz.Approve, branch) {
		f["branchId"] = "Choose a branch where you may approve custody changes."
	}
	cust, err := uuid.Parse(in.CustomerID)
	if err != nil {
		f["customerId"] = "Choose the vendor whose goods these are."
	}
	goods := strings.TrimSpace(in.Goods)
	if goods == "" || len([]rune(goods)) > 60 {
		f["goods"] = "Choose the goods."
	}
	day, err := time.Parse("2006-01-02", in.MoveDate)
	if err != nil || day.After(istDate(time.Now())) {
		f["moveDate"] = "Give the date; not in the future."
	}
	var from, to *uuid.UUID
	parse := func(s, field, msg string) *uuid.UUID {
		v, err := uuid.Parse(s)
		if err != nil {
			f[field] = msg
			return nil
		}
		return &v
	}
	switch in.Kind {
	case "transfer":
		from = parse(in.FromGodownID, "fromGodownId", "Choose where the goods leave.")
		to = parse(in.ToGodownID, "toGodownId", "Choose where the goods go.")
		if from != nil && to != nil && *from == *to {
			f["toGodownId"] = "Choose another warehouse or godown."
		}
	case "shortage":
		from = parse(in.FromGodownID, "fromGodownId", "Choose where the goods were found short.")
	case "excess":
		to = parse(in.ToGodownID, "toGodownId", "Choose where the goods were found in excess.")
	default:
		f["kind"] = "Choose a shift between our places, or a shortage or excess found at a physical check."
	}
	qty := parseQty(in.Quantity, f, "quantity")
	if in.Bags != nil && *in.Bags <= 0 {
		f["bags"] = "Give the bags, or leave it empty."
	}
	truck := optText(strings.ToUpper(in.TruckNo))
	var ew ewayIn
	if in.Kind == "transfer" {
		// A shift between our places travels by truck: the truck, and its e-way bill or why none is needed.
		if truck == nil || len([]rune(*truck)) > 20 {
			f["truckNo"] = "Give the truck number."
		}
		ew = readEway(in.GoodsValue, in.EwayBillNo, in.EwayExempt, in.EwayExemptNote, f)
	}
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 3 || len([]rune(reason)) > 200 {
		f["reason"] = "Give the reason, 3 to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		if err := storageLock(q, tx, branch, cust, day); err != nil {
			return err
		}
		for _, g := range []*uuid.UUID{from, to} {
			if g == nil {
				continue
			}
			var gb uuid.UUID
			var kind string
			var active bool
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, kind, is_active FROM handling_sites WHERE id = $1`, *g).Scan(&gb, &kind, &active); err != nil || gb != branch || kind == "rake_point" || !active {
				return fieldErrors{"fromGodownId": "Choose active warehouses or godowns of the same branch."}
			}
		}
		if in.Kind == "transfer" {
			if err := checkEway(q, tx, ew, uuid.Nil); err != nil {
				return err
			}
		}
		if from != nil {
			if err := checkOut(q, tx, branch, *from, cust, goods, day, qty, in.Bags); err != nil {
				return err
			}
		}
		if to != nil && in.Kind == "transfer" {
			if err := checkRoom(q, tx, branch, *to, qty, "quantity"); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_custody_moves (company_id, branch_id, customer_id, goods, kind, move_date, from_godown_id, to_godown_id, quantity, bags, truck_no, reason, created_by,
			goods_value, eway_bill_no, eway_exempt, eway_exempt_note)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10, $11, $12, $13, $14::numeric / 100, $15, $16, $17) RETURNING id`,
			q.company, branch, cust, goods, in.Kind, day, from, to, q3(qty), in.Bags, truck, reason, q.p.UserID, ew.value, ew.number, ew.exempt, ew.note).Scan(&id); err != nil {
			return err
		}
		q.audit(tx, "custody_"+in.Kind, "handling_custody_move", id.String(), map[string]any{"vendor": cust, "goods": goods, "quantity": q3(qty), "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// cancelCustodyMove cancels a wrong shift, shortage or excess, with a reason.
func (h *Handler) cancelCustodyMove(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "moveID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Reason string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if len([]rune(reason)) < 3 || len([]rune(reason)) > 200 {
		reply(w, r, fieldErrors{"reason": "Give the reason, 3 to 200 characters."})
		return
	}
	q := begin(r)
	var note string
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		var branch, cust uuid.UUID
		var to *uuid.UUID
		var goods string
		var day, made time.Time
		var done bool
		var eway *string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, customer_id, to_godown_id, goods, move_date, cancelled_at IS NOT NULL, eway_bill_no, created_at FROM handling_custody_moves WHERE id = $1 FOR UPDATE`, id).
			Scan(&branch, &cust, &to, &goods, &day, &done, &eway, &made); err != nil {
			return err
		}
		var claim *string
		if err := tx.QueryRow(q.ctx, `SELECT claim_no FROM handling_claims WHERE move_id = $1 AND status <> 'cancelled'`, id).Scan(&claim); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if claim != nil {
			return problem(http.StatusConflict, "claim_made", "Shortage claim "+*claim+" stands on this shortage; cancel the claim first.")
		}
		note = ewayCancelNote(eway, made)
		if !q.branchAllowed(ResJob, authz.Approve, branch) {
			return errNoAccess
		}
		if done {
			return problem(http.StatusConflict, "already_cancelled", "This entry is already cancelled.")
		}
		if err := storageLock(q, tx, branch, cust, day); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_custody_moves SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, reason); err != nil {
			return err
		}
		// Goods that came in by it may already have gone out again.
		if to != nil {
			neg, err := custodyNegative(q, tx, branch, *to, cust, goods)
			if err != nil {
				return err
			}
			if neg {
				return problem(http.StatusConflict, "custody_used", "Goods that came in by this entry have been delivered or moved on since; cancel those first.")
			}
		}
		q.audit(tx, "custody_move_cancelled", "handling_custody_move", id.String(), map[string]any{"reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	cancelled(w, note)
}

// custodyMoves lists the shifts, shortages and excesses of a branch, newest first.
func (h *Handler) custodyMoves(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID        uuid.UUID `json:"id"`
		Date      string    `json:"date"`
		Kind      string    `json:"kind"`
		Vendor    string    `json:"vendor"`
		Goods     string    `json:"goods"`
		From      *string   `json:"from"`
		To        *string   `json:"to"`
		Qty       string    `json:"quantity"`
		Bags      *int      `json:"bags"`
		TruckNo   *string   `json:"truckNo"`
		Reason    string    `json:"reason"`
		Cancelled *string   `json:"cancelReason"`
		Value     *string   `json:"goodsValue"`
		Eway      *string   `json:"ewayBillNo"`
		Exempt    *string   `json:"ewayExempt"`
		RecvOn    *string   `json:"receivedOn"`
		RecvQty   *string   `json:"receivedQty"`
		RecvBags  *int      `json:"receivedBags"`
		RecvBy    *string   `json:"receivedBy"`
	}
	out := []row{}
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResJob, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT m.id, m.move_date::text, m.kind, cu.name, m.goods, f.code || ' ' || f.name, t.code || ' ' || t.name, trim_scale(m.quantity)::text, m.bags,
			m.truck_no, m.reason, m.cancel_reason, m.goods_value::text, m.eway_bill_no, m.eway_exempt, m.received_on::text, trim_scale(m.received_qty)::text, m.received_bags, m.received_by
			FROM handling_custody_moves m JOIN customers cu ON cu.id = m.customer_id LEFT JOIN handling_sites f ON f.id = m.from_godown_id LEFT JOIN handling_sites t ON t.id = m.to_godown_id
			WHERE m.branch_id = $1 ORDER BY m.move_date DESC, m.created_at DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Date, &x.Kind, &x.Vendor, &x.Goods, &x.From, &x.To, &x.Qty, &x.Bags, &x.TruckNo, &x.Reason, &x.Cancelled, &x.Value, &x.Eway, &x.Exempt, &x.RecvOn, &x.RecvQty, &x.RecvBags, &x.RecvBy)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"moves": out})
}

// receiveMove records the signed receipt of a shift at the other warehouse or godown: what arrived,
// in MT and bags, the day, and who signed. Only then do the goods count there. A receipt may be
// corrected, never so that goods already gone out again would be more than arrived.
func (h *Handler) receiveMove(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "moveID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		ReceivedOn, ReceivedQty, ReceivedBy string
		ReceivedBags                        *int
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	day, err := time.Parse("2006-01-02", in.ReceivedOn)
	if err != nil || day.After(istDate(time.Now())) {
		f["receivedOn"] = "Give the date the truck reached; not in the future."
	}
	qty := parseQty(in.ReceivedQty, f, "receivedQty")
	by := optText(in.ReceivedBy)
	if by == nil || len([]rune(*by)) < 2 || len([]rune(*by)) > 80 {
		f["receivedBy"] = "Give who signed the receipt at the godown."
	}
	if in.ReceivedBags != nil && *in.ReceivedBags < 0 {
		f["receivedBags"] = "Give the bags received, or leave it empty."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		var branch, cust uuid.UUID
		var to *uuid.UUID
		var kind, goods string
		var moved time.Time
		var prev *time.Time
		var sent int64
		var bags *int
		var done bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, customer_id, kind, to_godown_id, goods, move_date, received_on, (quantity * 1000)::bigint, bags, cancelled_at IS NOT NULL
			FROM handling_custody_moves WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &cust, &kind, &to, &goods, &moved, &prev, &sent, &bags, &done); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.Approve, branch) {
			return errNoAccess
		}
		if kind != "transfer" || to == nil {
			return problem(http.StatusConflict, "not_transfer", "Only a shift between our places is received.")
		}
		if done {
			return problem(http.StatusConflict, "already_cancelled", "This shift is cancelled.")
		}
		if day.Before(moved) {
			return fieldErrors{"receivedOn": "Give a date from the day it left to today."}
		}
		first := day
		if prev != nil && prev.Before(first) {
			first = *prev
		}
		if err := storageLock(q, tx, branch, cust, first); err != nil {
			return err
		}
		if qty > sent {
			return fieldErrors{"receivedQty": "No more than the " + q3(sent) + " MT sent can be received."}
		}
		if bags != nil && in.ReceivedBags == nil {
			return fieldErrors{"receivedBags": fmt.Sprintf("%d bags were sent; give the bags received.", *bags)}
		}
		if bags != nil && *in.ReceivedBags > *bags {
			return fieldErrors{"receivedBags": fmt.Sprintf("No more than the %d bags sent can be received.", *bags)}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_custody_moves SET received_on = $2, received_qty = $3::numeric, received_bags = $4, received_by = $5 WHERE id = $1`,
			id, day, q3(qty), in.ReceivedBags, by); err != nil {
			return err
		}
		neg, err := custodyNegative(q, tx, branch, *to, cust, goods)
		if err != nil {
			return err
		}
		if neg {
			return fieldErrors{"receivedQty": "More " + goods + " has gone out of that godown than this receipt leaves there."}
		}
		q.audit(tx, "custody_transfer_received", "handling_custody_move", id.String(), map[string]any{"receivedOn": in.ReceivedOn, "quantity": q3(qty), "short": q3(sent - qty), "by": *by})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ewayCancelNote reminds that a cancelled dispatch's e-way bill is cancelled on the portal too, within
// 24 hours of making it (Rule 138(9)); after that it cannot be, and stays live.
func ewayCancelNote(eway *string, made time.Time) string {
	if eway == nil {
		return ""
	}
	if time.Since(made) < 24*time.Hour {
		return "Cancel e-way bill " + *eway + " on the e-way bill portal too, by " + made.Add(24*time.Hour).In(ist).Format("02/01/2006 15:04") + " (24 hours from when it was made)."
	}
	return "E-way bill " + *eway + " is more than 24 hours old, so the portal no longer cancels it; keep this entry's reason with the e-way bill record."
}

// cancelled answers a cancel: with the e-way bill note when there is one, else no content.
func cancelled(w http.ResponseWriter, note string) {
	if note == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ewayNote": note})
}

// recordPOD records the party's signed delivery challan coming back: the day and who signed. Our
// custody of the goods ends with it, and the delivery can no longer be cancelled.
func (h *Handler) recordPOD(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "issueID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ PodOn, PodBy, Note string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	day, err := time.Parse("2006-01-02", in.PodOn)
	if err != nil || day.After(istDate(time.Now())) {
		f["podOn"] = "Give the day the party signed; not in the future."
	}
	by := optText(in.PodBy)
	if by == nil || len([]rune(*by)) < 2 || len([]rune(*by)) > 80 {
		f["podBy"] = "Give who signed for the goods at the party."
	}
	note := optText(in.Note)
	if note != nil && len([]rune(*note)) > 200 {
		f["note"] = "Keep the note to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResJob, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var issued time.Time
		var done bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, issue_date, cancelled_at IS NOT NULL FROM handling_godown_issues WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &issued, &done); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.Edit, branch) {
			return errNoAccess
		}
		if done {
			return problem(http.StatusConflict, "already_cancelled", "This delivery is cancelled.")
		}
		if day.Before(issued) {
			return fieldErrors{"podOn": "Give a day from the delivery date to today."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_godown_issues SET pod_on = $2, pod_by = $3, pod_note = $4 WHERE id = $1`, id, day, by, note); err != nil {
			return err
		}
		q.audit(tx, "godown_issue_pod", "handling_godown_issue", id.String(), map[string]any{"podOn": in.PodOn, "by": *by})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
