package handling

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// Handling reports: the rake register, vendor billing, gang productivity, rake turnaround, and
// the vouchers the module posted (a row opens its rake, the rake its source voucher).

func branchPeriod(w http.ResponseWriter, r *http.Request) (uuid.UUID, time.Time, time.Time, bool) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	from, to, f := periodArgs(r)
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return uuid.Nil, from, to, false
	}
	return branch, from, to, true
}

func (h *Handler) report(w http.ResponseWriter, r *http.Request, res string, sql string, scan func(pgx.Rows) (any, error)) {
	branch, from, to, ok := branchPeriod(w, r)
	if !ok {
		return
	}
	q := begin(r)
	var out any
	err := h.tx(q, res, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(res, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, sql, branch, from, to)
		if err != nil {
			return err
		}
		out, err = scan(rows)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"rows": out})
}

// jobRegister: each rake placed in the period with its quantities, bill and wages.
func (h *Handler) jobRegister(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID        uuid.UUID  `json:"id"`
		No        int        `json:"no"`
		RRNo      string     `json:"rrNo"`
		Placed    string     `json:"placed"`
		Vendor    string     `json:"vendor"`
		Goods     string     `json:"goods"`
		Wagons    int        `json:"wagons"`
		RRQty     string     `json:"rrQty"`
		Direct    string     `json:"direct"`
		Indirect  string     `json:"indirect"`
		Shortage  string     `json:"shortage"` // RR less unloaded
		Transport string     `json:"transport"`
		ToGodown  string     `json:"toGodown"`
		ToParty   string     `json:"toParty"`
		Damaged   int        `json:"damagedBags"`
		InTransit string     `json:"transitShort"` // loaded less received
		Status    string     `json:"status"`
		InvoiceID *uuid.UUID `json:"invoiceId"`
		InvoiceNo *string    `json:"invoiceNo"`
		Billed    *string    `json:"billed"`
	}
	h.report(w, r, ResJob, `
		SELECT j.id, j.job_no, j.rr_no, (j.placed_at AT TIME ZONE 'Asia/Kolkata')::date::text, cu.name,
		       COALESCE((SELECT string_agg(DISTINCT goods, ', ') FROM handling_wagons WHERE job_id = j.id), ''),
		       (SELECT count(*) FROM handling_wagons WHERE job_id = j.id)::int,
		       COALESCE((SELECT trim_scale(sum(rr_qty)) FROM handling_wagons WHERE job_id = j.id), 0)::text,
		       COALESCE((SELECT trim_scale(sum(quantity)) FROM handling_unloads WHERE job_id = j.id AND operation = 'direct'), 0)::text,
		       COALESCE((SELECT trim_scale(sum(quantity)) FROM handling_unloads WHERE job_id = j.id AND operation = 'indirect'), 0)::text,
		       trim_scale(COALESCE((SELECT sum(rr_qty) FROM handling_wagons WHERE job_id = j.id), 0) - COALESCE((SELECT sum(quantity) FROM handling_unloads WHERE job_id = j.id), 0))::text,
		       COALESCE((SELECT trim_scale(sum(quantity)) FROM handling_loads WHERE job_id = j.id AND transport), 0)::text,
		       COALESCE((SELECT trim_scale(sum(quantity)) FROM handling_loads WHERE job_id = j.id AND to_kind = 'godown'), 0)::text,
		       COALESCE((SELECT trim_scale(sum(quantity)) FROM handling_loads WHERE job_id = j.id AND to_kind = 'party'), 0)::text,
		       COALESCE((SELECT sum(damaged_bags) FROM handling_unloads WHERE job_id = j.id), 0)::int,
		       COALESCE((SELECT trim_scale(sum(quantity - received_qty)) FROM handling_loads WHERE job_id = j.id AND received_qty IS NOT NULL), 0)::text,
		       j.status, j.invoice_id, i.invoice_no, (i.total + COALESCE(ti.total, 0))::text
		  FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id
		  LEFT JOIN sales_invoices i ON i.id = j.invoice_id LEFT JOIN sales_invoices ti ON ti.id = j.transport_invoice_id
		 WHERE j.branch_id = $1 AND (j.placed_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN $2 AND $3 AND j.status <> 'cancelled'
		 ORDER BY j.job_no`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.No, &x.RRNo, &x.Placed, &x.Vendor, &x.Goods, &x.Wagons, &x.RRQty, &x.Direct, &x.Indirect, &x.Shortage, &x.Transport,
				&x.ToGodown, &x.ToParty, &x.Damaged, &x.InTransit, &x.Status, &x.InvoiceID, &x.InvoiceNo, &x.Billed)
		})
	})
}

// clientReport: by vendor, the rakes, tonnes and what was billed.
func (h *Handler) clientReport(w http.ResponseWriter, r *http.Request) {
	type row struct {
		CustomerID uuid.UUID `json:"customerId"`
		Vendor     string    `json:"vendor"`
		Rakes      int       `json:"rakes"`
		Unloaded   string    `json:"unloaded"`
		Billed     string    `json:"billed"`   // invoice totals, GST included
		Unbilled   int       `json:"unbilled"` // rakes closed or open, not yet billed
		Storage    string    `json:"storage"`  // storage invoices for periods ending in the dates, GST included
	}
	h.report(w, r, ResBill, `
		SELECT cu.id, cu.name, count(j.id)::int,
		       COALESCE(trim_scale(sum((SELECT sum(quantity) FROM handling_unloads WHERE job_id = j.id))), 0)::text,
		       (COALESCE(sum(i.total), 0) + COALESCE(sum(ti.total), 0))::text, (count(j.id) FILTER (WHERE j.status IN ('open', 'closed')))::int,
		       COALESCE((SELECT sum(i2.total) FROM handling_storage_bills sb JOIN sales_invoices i2 ON i2.id = sb.invoice_id
		                  WHERE sb.branch_id = $1 AND sb.customer_id = cu.id AND sb.period_to BETWEEN $2 AND $3), 0)::text
		  FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id
		  LEFT JOIN sales_invoices i ON i.id = j.invoice_id LEFT JOIN sales_invoices ti ON ti.id = j.transport_invoice_id
		 WHERE j.branch_id = $1 AND (j.placed_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN $2 AND $3 AND j.status <> 'cancelled'
		 GROUP BY cu.id, cu.name ORDER BY cu.name`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.CustomerID, &x.Vendor, &x.Rakes, &x.Unloaded, &x.Billed, &x.Unbilled, &x.Storage)
		})
	})
}

// gangReport: by gang, tonnes unloaded Direct and Indirect, wages earned, paid and still owed.
func (h *Handler) gangReport(w http.ResponseWriter, r *http.Request) {
	type row struct {
		GangID   uuid.UUID `json:"gangId"`
		Gang     string    `json:"gang"`
		Direct   string    `json:"direct"`
		Indirect string    `json:"indirect"`
		Earned   string    `json:"earned"`
		Posted   string    `json:"posted"`
		Unposted string    `json:"unposted"`
	}
	h.report(w, r, ResLabour, `
		SELECT g.id, g.code || ' ' || g.name,
		       COALESCE(trim_scale(sum(u.quantity) FILTER (WHERE u.operation = 'direct')), 0)::text,
		       COALESCE(trim_scale(sum(u.quantity) FILTER (WHERE u.operation = 'indirect')), 0)::text,
		       COALESCE(sum(`+wageExpr+`), 0)::text,
		       COALESCE(sum(`+wageExpr+`) FILTER (WHERE u.labour_id IS NOT NULL), 0)::text,
		       COALESCE(sum(`+wageExpr+`) FILTER (WHERE u.labour_id IS NULL), 0)::text
		  FROM handling_unloads u JOIN handling_gangs g ON g.id = u.gang_id JOIN handling_jobs j ON j.id = u.job_id
		  `+wageRateJoin+`
		 WHERE j.branch_id = $1 AND u.work_date BETWEEN $2 AND $3 AND j.status <> 'cancelled'
		 GROUP BY g.id, g.code, g.name ORDER BY g.code`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.GangID, &x.Gang, &x.Direct, &x.Indirect, &x.Earned, &x.Posted, &x.Unposted)
		})
	})
}

// turnaround: each rake's time at the siding against the contract's free hours.
func (h *Handler) turnaround(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID        uuid.UUID  `json:"id"`
		No        int        `json:"no"`
		RRNo      string     `json:"rrNo"`
		Vendor    string     `json:"vendor"`
		Placed    time.Time  `json:"placedAt"`
		Released  *time.Time `json:"releasedAt"`
		Hours     *string    `json:"hours"`
		FreeHours int        `json:"freeHours"`
		LateHours *string    `json:"lateHours"`
	}
	h.report(w, r, ResJob, `
		SELECT j.id, j.job_no, j.rr_no, cu.name, j.placed_at, j.released_at,
		       round(extract(epoch FROM j.released_at - j.placed_at) / 3600, 2)::text, c.free_hours,
		       CASE WHEN j.released_at - j.placed_at > make_interval(hours => c.free_hours)
		            THEN round(extract(epoch FROM j.released_at - j.placed_at - make_interval(hours => c.free_hours)) / 3600, 2)::text END
		  FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id
		 WHERE j.branch_id = $1 AND (j.placed_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN $2 AND $3 AND j.status <> 'cancelled'
		 ORDER BY j.job_no`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.No, &x.RRNo, &x.Vendor, &x.Placed, &x.Released, &x.Hours, &x.FreeHours, &x.LateHours)
		})
	})
}

// vouchers: the invoices the module billed and the expense bills it posted in the period, each
// with the rake or gang behind it, for the drill-down to the source voucher.
func (h *Handler) vouchers(w http.ResponseWriter, r *http.Request) {
	type row struct {
		Kind     string     `json:"kind"` // invoice (to the vendor) or bill (an expense bill to a gang, transporter or the railway)
		Resource string     `json:"resource"`
		ID       uuid.UUID  `json:"id"`
		No       *string    `json:"no"`
		Date     string     `json:"date"`
		Amount   string     `json:"amount"`
		JobID    *uuid.UUID `json:"jobId"`
		From     string     `json:"from"`
	}
	h.report(w, r, ResJob, `
		SELECT 'invoice', 'sales.invoice', i.id, i.invoice_no, i.invoice_date::text, i.total::text, j.id, 'Rake ' || j.job_no || ' (RR ' || j.rr_no || ')'
		  FROM handling_jobs j JOIN sales_invoices i ON i.id IN (j.invoice_id, j.transport_invoice_id)
		 WHERE j.branch_id = $1 AND i.invoice_date BETWEEN $2 AND $3
		UNION ALL
		SELECT 'invoice', 'sales.invoice', i.id, i.invoice_no, i.invoice_date::text, i.total::text, NULL::uuid,
		       'Storage ' || to_char(sb.period_from, 'DD/MM/YYYY') || ' to ' || to_char(sb.period_to, 'DD/MM/YYYY')
		  FROM handling_storage_bills sb JOIN sales_invoices i ON i.id = sb.invoice_id
		 WHERE sb.branch_id = $1 AND i.invoice_date BETWEEN $2 AND $3
		UNION ALL
		SELECT 'bill', 'purchase.bill', p.id, p.bill_no, p.bill_date::text, p.total::text, x.job_id, x.what || CASE WHEN p.status = 'cancelled' THEN ' (cancelled)' ELSE '' END
		  FROM (SELECT b.purchase_bill_id AS bill, b.job_id, 'Gang ' || g.code || ' wages' AS what FROM handling_labour_bills b JOIN handling_gangs g ON g.id = b.gang_id WHERE b.branch_id = $1
		        UNION ALL
		        SELECT b.purchase_bill_id, b.job_id, 'Truck hire' FROM handling_hire_bills b WHERE b.branch_id = $1
		        UNION ALL
		        SELECT r.purchase_bill_id, r.job_id, initcap(r.kind) || ' to the railway' FROM handling_railway_charges r WHERE r.branch_id = $1
		        UNION ALL
		        SELECT e.purchase_bill_id, e.job_id, e.description FROM handling_job_expenses e WHERE e.branch_id = $1) x
		  JOIN purchase_bills p ON p.id = x.bill
		 WHERE p.bill_date BETWEEN $2 AND $3
		 ORDER BY 5, 1, 4`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.Kind, &x.Resource, &x.ID, &x.No, &x.Date, &x.Amount, &x.JobID, &x.From)
		})
	})
}

// vehicleReport: what each truck carried for the business in the period: trips, tonnes and
// tonne-km (the transport the vendors are billed for).
func (h *Handler) vehicleReport(w http.ResponseWriter, r *http.Request) {
	type row struct {
		VehicleID uuid.UUID `json:"vehicleId"`
		VehicleNo string    `json:"vehicleNo"`
		Kind      string    `json:"kind"`
		Trips     int       `json:"trips"`
		Quantity  string    `json:"quantity"`
		Bags      int64     `json:"bags"`
		MTKm      string    `json:"mtKm"`
	}
	h.report(w, r, ResJob, `
		SELECT v.id, v.vehicle_no, v.kind, count(l.id)::int, COALESCE(trim_scale(sum(l.quantity)), 0)::text, COALESCE(sum(l.bags), 0)::bigint,
		       COALESCE(trim_scale(round(sum(l.quantity * l.km), 3)), 0)::text
		  FROM handling_loads l JOIN handling_vehicles v ON v.id = l.vehicle_id JOIN handling_jobs j ON j.id = l.job_id
		 WHERE j.branch_id = $1 AND l.load_date BETWEEN $2 AND $3 AND j.status <> 'cancelled' AND l.transport
		 GROUP BY v.id, v.vehicle_no, v.kind ORDER BY v.vehicle_no`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.VehicleID, &x.VehicleNo, &x.Kind, &x.Trips, &x.Quantity, &x.Bags, &x.MTKm)
		})
	})
}

// profitReport: what each rake placed in the period earned: billed before GST (handling, transport,
// other services) less gang wages, truck hire, railway charges and other costs, all before tax.
func (h *Handler) profitReport(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID      uuid.UUID `json:"id"`
		No      int       `json:"no"`
		RRNo    string    `json:"rrNo"`
		Vendor  string    `json:"vendor"`
		Status  string    `json:"status"`
		Billed  string    `json:"billed"`
		Labour  string    `json:"labour"`
		Hire    string    `json:"hire"`
		Railway string    `json:"railway"`
		Other   string    `json:"other"`
		Profit  string    `json:"profit"`
	}
	h.report(w, r, ResBill, `
		WITH x AS (
		  SELECT j.id, j.job_no, j.rr_no, cu.name AS vendor, j.status,
		         COALESCE(i.subtotal, 0) + COALESCE(ti.subtotal, 0) AS billed,
		         COALESCE((SELECT sum(p.subtotal) FROM handling_labour_bills b JOIN purchase_bills p ON p.id = b.purchase_bill_id WHERE b.job_id = j.id AND b.cancelled_at IS NULL), 0) AS labour,
		         COALESCE((SELECT sum(p.subtotal) FROM handling_hire_bills b JOIN purchase_bills p ON p.id = b.purchase_bill_id WHERE b.job_id = j.id AND b.cancelled_at IS NULL), 0) AS hire,
		         COALESCE((SELECT sum(p.subtotal) FROM handling_railway_charges b JOIN purchase_bills p ON p.id = b.purchase_bill_id WHERE b.job_id = j.id AND b.cancelled_at IS NULL), 0) AS railway,
		         COALESCE((SELECT sum(p.subtotal) FROM handling_job_expenses b JOIN purchase_bills p ON p.id = b.purchase_bill_id WHERE b.job_id = j.id AND b.cancelled_at IS NULL), 0) AS other
		    FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id
		    LEFT JOIN sales_invoices i ON i.id = j.invoice_id LEFT JOIN sales_invoices ti ON ti.id = j.transport_invoice_id
		   WHERE j.branch_id = $1 AND (j.placed_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN $2 AND $3 AND j.status <> 'cancelled')
		SELECT id, job_no, rr_no, vendor, status, billed::text, labour::text, hire::text, railway::text, other::text, (billed - labour - hire - railway - other)::text
		  FROM x ORDER BY job_no`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.No, &x.RRNo, &x.Vendor, &x.Status, &x.Billed, &x.Labour, &x.Hire, &x.Railway, &x.Other, &x.Profit)
		})
	})
}

// custodyStatement: each vendor's goods in each warehouse or godown for the period: opening, in
// (received from trucks), out (delivered on the vendor's order) and closing, in MT.
func (h *Handler) custodyStatement(w http.ResponseWriter, r *http.Request) {
	type row struct {
		Vendor  string `json:"vendor"`
		Godown  string `json:"godown"`
		Goods   string `json:"goods"`
		Opening string `json:"opening"`
		In      string `json:"in"`
		Out     string `json:"out"`
		Closing string `json:"closing"`
		Bags    *int64 `json:"closingBags"`
	}
	h.report(w, r, ResJob, `
		WITH `+custodyMovesCTE+`,
		mv AS (SELECT customer_id, godown_id, goods, d, q, b FROM cm),
		s AS (
		  SELECT customer_id, godown_id, goods,
		         COALESCE(sum(q) FILTER (WHERE d < $2), 0) AS opening,
		         COALESCE(sum(q) FILTER (WHERE d BETWEEN $2 AND $3 AND q > 0), 0) AS inq,
		         COALESCE(-sum(q) FILTER (WHERE d BETWEEN $2 AND $3 AND q < 0), 0) AS outq,
		         sum(b) AS bags
		    FROM mv WHERE d <= $3 GROUP BY 1, 2, 3)
		SELECT cu.name, st.code || ' ' || st.name, s.goods, trim_scale(s.opening)::text, trim_scale(s.inq)::text, trim_scale(s.outq)::text,
		       trim_scale(s.opening + s.inq - s.outq)::text, s.bags::bigint
		  FROM s JOIN customers cu ON cu.id = s.customer_id JOIN handling_sites st ON st.id = s.godown_id
		 WHERE s.opening <> 0 OR s.inq <> 0 OR s.outq <> 0
		 ORDER BY cu.name, st.code, s.goods`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.Vendor, &x.Godown, &x.Goods, &x.Opening, &x.In, &x.Out, &x.Closing, &x.Bags)
		})
	})
}
