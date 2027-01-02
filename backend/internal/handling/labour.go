package handling

import (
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

// Gang wages and truck hire (Rajan, 28 Dec): each unloading earns its gang the Labour Rate Master
// rate (gang type, Direct or Indirect, rake point, work date; a tonne or a bag), and each truck from
// a local transporter or hired direct earns the Truck Rate Master rate for its route. When a rake
// closes, H&T makes a posted purchase bill for each gang and each transporter or truck owner of that
// rake, to that party's ledger. Paying the bill in Finance settles the ledger. A wrong bill is
// cancelled here (reversed on the cancel date) and made again from the rake.

func periodArgs(r *http.Request) (time.Time, time.Time, fieldErrors) {
	f := fieldErrors{}
	from, err1 := time.Parse("2006-01-02", r.URL.Query().Get("from"))
	to, err2 := time.Parse("2006-01-02", r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) {
		f["from"] = "Give the period: from and to dates, to on or after from."
	}
	return from, to, f
}

// postRakeExpenses bills every gang and every hired truck's party of the rake that is not billed
// yet. It answers the bill numbers made. Called when the rake closes, and again by hand after a
// bill was cancelled.
func postRakeExpenses(q *req, tx pgx.Tx, job uuid.UUID) ([]string, error) {
	var branch uuid.UUID
	var no int
	var rr, branchCode string
	if err := tx.QueryRow(q.ctx, `SELECT j.branch_id, j.job_no, j.rr_no, b.code FROM handling_jobs j JOIN branches b ON b.id = j.branch_id WHERE j.id = $1`, job).
		Scan(&branch, &no, &rr, &branchCode); err != nil {
		return nil, err
	}
	var labourItem, hireItem *uuid.UUID
	_ = tx.QueryRow(q.ctx, `SELECT labour_item_id, hire_item_id FROM handling_branches WHERE branch_id = $1`, branch).Scan(&labourItem, &hireItem)
	n := time.Now().In(ist)
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	var made []string

	// Gang wages: one line for each work, unit and rate.
	rows, err := tx.Query(q.ctx, `
		SELECT g.id, g.code, g.supplier_id, u.operation, lr.basis, (lr.rate * 100)::bigint,
		       (sum(CASE lr.basis WHEN 'BAG' THEN u.bags ELSE u.quantity END) * 1000)::bigint, count(*) FILTER (WHERE lr.rate IS NULL)::int
		  FROM handling_unloads u JOIN handling_gangs g ON g.id = u.gang_id JOIN handling_jobs j ON j.id = u.job_id
		  `+wageRateJoin+`
		 WHERE u.job_id = $1 AND u.labour_id IS NULL
		 GROUP BY g.id, g.code, g.supplier_id, u.operation, lr.basis, lr.rate ORDER BY g.code, u.operation`, job)
	if err != nil {
		return nil, err
	}
	type gangBill struct {
		code     string
		supplier uuid.UUID
		lines    []expenseLine
	}
	gangs := map[uuid.UUID]*gangBill{}
	var order []uuid.UUID
	for rows.Next() {
		var gid, sup uuid.UUID
		var code, op string
		var basis *string
		var rate *int64
		var qty int64
		var unrated int
		if err := rows.Scan(&gid, &code, &sup, &op, &basis, &rate, &qty, &unrated); err != nil {
			rows.Close()
			return nil, err
		}
		if unrated > 0 || basis == nil || rate == nil {
			rows.Close()
			return nil, problem(http.StatusConflict, "labour_rate_missing", "Gang "+code+" has unloading with no Labour Rate Master rate; set it first.")
		}
		if gangs[gid] == nil {
			gangs[gid] = &gangBill{code: code, supplier: sup}
			order = append(order, gid)
		}
		unit := map[string]string{"MT": "MT", "BAG": "BAG"}[*basis]
		gangs[gid].lines = append(gangs[gid].lines, expenseLine{desc: fmt.Sprintf("%s unloading wages, rake %d (RR %s)", OPName[op], no, rr), qty: qty, rate: *rate, unitText: unit})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, gid := range order {
		g := gangs[gid]
		if labourItem == nil {
			return nil, problem(http.StatusConflict, "labour_item_missing", "Choose the labour charges service item in H&T masters first.")
		}
		for i := range g.lines {
			g.lines[i].item = *labourItem
		}
		id := uuid.New()
		entry := fmt.Sprintf("%s/HLW/R%d/%s", branchCode, no, g.code)
		if c := countBills(q, tx, `SELECT count(*) FROM handling_labour_bills WHERE job_id = $1 AND gang_id = $2`, job, gid); c > 0 {
			entry = fmt.Sprintf("%s-%d", entry, c+1)
		}
		bill, number, total, err := postExpenseBill(q, tx, ResLabour, expenseBill{branch: branch, supplier: g.supplier, day: day, key: entryKey("labour", id),
			supplierRef: entry, reference: "RR " + rr, notes: fmt.Sprintf("Gang %s wages for rake %d (RR %s)", g.code, no, rr), lines: g.lines})
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_labour_bills (id, company_id, branch_id, job_id, gang_id, amount, entry_no, purchase_bill_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9)`, id, q.company, branch, job, gid, tax.Money(total), entry, bill, q.p.UserID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_unloads SET labour_id = $1 WHERE job_id = $2 AND gang_id = $3 AND labour_id IS NULL`, id, job, gid); err != nil {
			return nil, err
		}
		made = append(made, number)
	}

	// Carrying goods whose transport is exempt (the contract says) is exempt for the hired GTA too.
	var exemptGoods bool
	if err := tx.QueryRow(q.ctx, `SELECT c.transport_exempt FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id WHERE j.id = $1`, job).Scan(&exemptGoods); err != nil {
		return nil, err
	}
	// Truck hire: one bill for each local transporter, or each truck hired direct; a line a truck.
	rows, err = tx.Query(q.ctx, `
		SELECT COALESCE(v.transporter_id, v.id), v.kind = 'transporter', COALESCE(t.supplier_id, v.supplier_id), COALESCE(t.code, v.vehicle_no), COALESCE(t.gst_mode, 'none'),
		       l.truck_no, COALESCE(l.challan_no, ''), l.hire_basis, (l.hire_rate * 100)::bigint,
		       (CASE l.hire_basis WHEN 'MT' THEN COALESCE(l.received_qty, l.quantity) WHEN 'BAG' THEN COALESCE(l.received_bags, l.bags) ELSE 1 END * 1000)::bigint,
		       CASE WHEN l.received_qty < l.quantity THEN ', short ' || trim_scale(l.quantity - l.received_qty) || ' MT in transit' ELSE '' END
		  FROM handling_loads l JOIN handling_vehicles v ON v.id = l.vehicle_id LEFT JOIN handling_transporters t ON t.id = v.transporter_id
		 WHERE l.job_id = $1 AND l.hire_amount IS NOT NULL AND l.hire_id IS NULL ORDER BY 4, l.load_date, l.created_at`, job)
	if err != nil {
		return nil, err
	}
	type hireBill struct {
		transporter bool
		supplier    uuid.UUID
		name, gst   string
		lines       []expenseLine
	}
	hires := map[uuid.UUID]*hireBill{}
	order = nil
	for rows.Next() {
		var pid, sup uuid.UUID
		var isT bool
		var name, gst, truck, challan, basis, short string
		var rate, qty int64
		if err := rows.Scan(&pid, &isT, &sup, &name, &gst, &truck, &challan, &basis, &rate, &qty, &short); err != nil {
			rows.Close()
			return nil, err
		}
		if hires[pid] == nil {
			if exemptGoods {
				gst = "none"
			}
			hires[pid] = &hireBill{transporter: isT, supplier: sup, name: name, gst: gst}
			order = append(order, pid)
		}
		hires[pid].lines = append(hires[pid].lines, expenseLine{desc: fmt.Sprintf("Truck hire %s, challan %s, rake %d%s", truck, challan, no, short), qty: qty, rate: rate, unitText: basis})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, pid := range order {
		hb := hires[pid]
		if hireItem == nil {
			return nil, problem(http.StatusConflict, "hire_item_missing", "Choose the truck hire service item in H&T masters first.")
		}
		for i := range hb.lines {
			hb.lines[i].item = *hireItem
		}
		id := uuid.New()
		entry := fmt.Sprintf("%s/HTH/R%d/%s", branchCode, no, strings.ReplaceAll(hb.name, " ", ""))
		var transporter, vehicle *uuid.UUID
		p := pid
		if hb.transporter {
			transporter = &p
		} else {
			vehicle = &p
		}
		if c := countBills(q, tx, `SELECT count(*) FROM handling_hire_bills WHERE job_id = $1 AND COALESCE(transporter_id, vehicle_id) = $2`, job, pid); c > 0 {
			entry = fmt.Sprintf("%s-%d", entry, c+1)
		}
		notes := fmt.Sprintf("Truck hire for rake %d (RR %s)", no, rr)
		switch {
		case hb.gst == "rcm":
			notes += ". GTA service received: GST at 5% paid by us under reverse charge."
		case hb.gst == "none" && exemptGoods:
			notes += ". Transport of goods exempt from GST: no tax."
		case hb.gst == "none":
			notes += ". Not a goods transport agency: no GST."
		}
		bill, number, total, err := postExpenseBill(q, tx, ResLabour, expenseBill{branch: branch, supplier: hb.supplier, day: day, key: entryKey("hire", id),
			supplierRef: entry, reference: "RR " + rr, notes: notes, lines: hb.lines, gst: hb.gst})
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_hire_bills (id, company_id, branch_id, job_id, transporter_id, vehicle_id, amount, entry_no, purchase_bill_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10)`, id, q.company, branch, job, transporter, vehicle, tax.Money(total), entry, bill, q.p.UserID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_loads l SET hire_id = $1 FROM handling_vehicles v WHERE v.id = l.vehicle_id AND l.job_id = $2 AND l.hire_amount IS NOT NULL
			AND l.hire_id IS NULL AND COALESCE(v.transporter_id, v.id) = $3`, id, job, pid); err != nil {
			return nil, err
		}
		made = append(made, number)
	}
	return made, nil
}

func countBills(q *req, tx pgx.Tx, sql string, args ...any) int {
	var n int
	_ = tx.QueryRow(q.ctx, sql, args...).Scan(&n)
	return n
}

// OPName names an unloading operation on a bill.
var OPName = map[string]string{"direct": "Direct", "indirect": "Indirect"}

// rakeExpenses makes the bills a closed or billed rake still lacks (after a bill was cancelled).
func (h *Handler) rakeExpenses(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var made []string
	err = h.tx(q, ResLabour, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM handling_jobs WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
			return err
		}
		if !q.branchAllowed(ResLabour, authz.Approve, branch) {
			return errNoAccess
		}
		if status != "closed" && status != "billed" {
			return problem(http.StatusConflict, "job_not_closed", "Gang and truck bills are made when the rake closes.")
		}
		var err error
		made, err = postRakeExpenses(q, tx, id)
		if err != nil {
			return postErr(err)
		}
		if len(made) == 0 {
			return problem(http.StatusConflict, "nothing_to_post", "Every gang and hired truck of this rake is billed already.")
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"bills": made})
}

// expenseBills lists the gang wage and truck hire bills of a branch, newest first.
func (h *Handler) expenseBills(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID        uuid.UUID `json:"id"`
		Kind      string    `json:"kind"` // labour, hire, railway or other
		JobID     uuid.UUID `json:"jobId"`
		JobNo     int       `json:"jobNo"`
		Party     string    `json:"party"`
		EntryNo   string    `json:"entryNo"`
		BillID    uuid.UUID `json:"purchaseBillId"`
		BillNo    *string   `json:"purchaseBillNo"`
		Amount    string    `json:"amount"`
		Paid      string    `json:"paid"`
		Cancelled *string   `json:"cancelReason"`
		Date      string    `json:"date"`
	}
	out := []row{}
	err = h.tx(q, ResLabour, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResLabour, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `
			SELECT x.id, x.kind, j.id, j.job_no, x.party, x.entry_no, p.id, p.bill_no, x.amount::text, p.amount_paid::text, x.cancel_reason, p.bill_date::text
			  FROM (SELECT b.id, 'labour' AS kind, b.job_id, g.code || ' ' || g.name AS party, b.entry_no, b.purchase_bill_id, b.amount, b.cancel_reason, b.created_at
			          FROM handling_labour_bills b JOIN handling_gangs g ON g.id = b.gang_id WHERE b.branch_id = $1
			        UNION ALL
			        SELECT b.id, 'hire', b.job_id, COALESCE(t.code || ' ' || t.name, v.vehicle_no || COALESCE(' (' || v.owner || ')', '')), b.entry_no, b.purchase_bill_id, b.amount, b.cancel_reason, b.created_at
			          FROM handling_hire_bills b LEFT JOIN handling_transporters t ON t.id = b.transporter_id LEFT JOIN handling_vehicles v ON v.id = b.vehicle_id
			         WHERE b.branch_id = $1
			        UNION ALL
			        SELECT r.id, 'railway', r.job_id, sp.code || ' ' || sp.name || ' (' || r.kind || ')', r.entry_no, r.purchase_bill_id, r.amount, r.cancel_reason, r.created_at
			          FROM handling_railway_charges r JOIN purchase_bills pb ON pb.id = r.purchase_bill_id JOIN suppliers sp ON sp.id = pb.supplier_id WHERE r.branch_id = $1
			        UNION ALL
			        SELECT e.id, 'other', e.job_id, sp.code || ' ' || sp.name || ' (' || e.description || ')', e.entry_no, e.purchase_bill_id, e.amount, e.cancel_reason, e.created_at
			          FROM handling_job_expenses e JOIN suppliers sp ON sp.id = e.supplier_id WHERE e.branch_id = $1) x
			  JOIN handling_jobs j ON j.id = x.job_id JOIN purchase_bills p ON p.id = x.purchase_bill_id
			 ORDER BY x.created_at DESC LIMIT 300`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Kind, &x.JobID, &x.JobNo, &x.Party, &x.EntryNo, &x.BillID, &x.BillNo, &x.Amount, &x.Paid, &x.Cancelled, &x.Date)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bills": out})
}

// cancelEntry cancels a wrong wage or hire bill (Rajan's D1 rule: reversed on the cancel date,
// never edited). Its unloading or trucks wait for a new bill from the rake.
func (h *Handler) cancelEntry(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "billID"))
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
		var table, lockSQL, cancelSQL, freeSQL string
		res := ResLabour
		switch kind {
		case "labour":
			table, freeSQL = "handling_labour_bills", `UPDATE handling_unloads SET labour_id = NULL WHERE labour_id = $1`
			lockSQL = `SELECT branch_id, cancelled_at IS NOT NULL, purchase_bill_id FROM handling_labour_bills WHERE id = $1 FOR UPDATE`
			cancelSQL = `UPDATE handling_labour_bills SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`
		case "hire":
			table, freeSQL = "handling_hire_bills", `UPDATE handling_loads SET hire_id = NULL WHERE hire_id = $1`
			lockSQL = `SELECT branch_id, cancelled_at IS NOT NULL, purchase_bill_id FROM handling_hire_bills WHERE id = $1 FOR UPDATE`
			cancelSQL = `UPDATE handling_hire_bills SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`
		case "railway":
			table, res = "handling_railway_charges", ResJob
			lockSQL = `SELECT branch_id, cancelled_at IS NOT NULL, purchase_bill_id FROM handling_railway_charges WHERE id = $1 FOR UPDATE`
			cancelSQL = `UPDATE handling_railway_charges SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`
		default:
			table, res = "handling_job_expenses", ResJob
			lockSQL = `SELECT branch_id, cancelled_at IS NOT NULL, purchase_bill_id FROM handling_job_expenses WHERE id = $1 FOR UPDATE`
			cancelSQL = `UPDATE handling_job_expenses SET cancelled_at = now(), cancelled_by = $2, cancel_reason = $3 WHERE id = $1`
		}
		q := begin(r)
		err = h.tx(q, res, authz.Approve, func(tx pgx.Tx) error {
			var branch, bill uuid.UUID
			var done bool
			if err := tx.QueryRow(q.ctx, lockSQL, id).Scan(&branch, &done, &bill); err != nil {
				return err
			}
			if !q.branchAllowed(res, authz.Approve, branch) {
				return errNoAccess
			}
			if done {
				return problem(http.StatusConflict, "already_cancelled", "This bill is already cancelled.")
			}
			if err := cancelExpenseBill(q, tx, bill, reason); err != nil {
				return postErr(err)
			}
			if _, err := tx.Exec(q.ctx, cancelSQL, id, q.p.UserID, reason); err != nil {
				return err
			}
			if freeSQL != "" {
				if _, err := tx.Exec(q.ctx, freeSQL, id); err != nil {
					return err
				}
			}
			q.audit(tx, kind+"_bill_cancelled", table, id.String(), map[string]any{"reason": reason})
			return nil
		})
		if err != nil {
			reply(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
