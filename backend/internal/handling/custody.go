package handling

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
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
}

const godownCustodySQL = `
WITH inward AS (
  SELECT l.godown_id, c.customer_id, l.goods, sum(COALESCE(l.received_qty, l.quantity)) AS q
    FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id JOIN handling_contracts c ON c.id = j.contract_id
   WHERE l.to_kind = 'godown' AND j.branch_id = $1 AND j.status <> 'cancelled' GROUP BY 1, 2, 3),
outward AS (
  SELECT godown_id, customer_id, goods, sum(quantity) AS q FROM handling_godown_issues WHERE branch_id = $1 GROUP BY 1, 2, 3)
SELECT i.godown_id, s.code || ' ' || s.name, i.customer_id, cu.name, i.goods, trim_scale(i.q)::text, trim_scale(COALESCE(o.q, 0))::text,
       trim_scale(i.q - COALESCE(o.q, 0))::text
  FROM inward i LEFT JOIN outward o ON o.godown_id = i.godown_id AND o.customer_id = i.customer_id AND o.goods = i.goods
  JOIN handling_sites s ON s.id = i.godown_id JOIN customers cu ON cu.id = i.customer_id
 ORDER BY s.code, cu.name, i.goods`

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
			return x, r.Scan(&x.GodownID, &x.Godown, &x.CustomerID, &x.Vendor, &x.Goods, &x.Received, &x.Delivered, &x.Balance)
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
	}
	out := []row{}
	err = h.tx(q, ResJob, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResJob, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT g.id, g.issue_date::text, s.code || ' ' || s.name, cu.name, g.goods, trim_scale(g.quantity)::text, g.bags, g.truck_no, g.party, g.vendor_order
			FROM handling_godown_issues g JOIN handling_sites s ON s.id = g.godown_id JOIN customers cu ON cu.id = g.customer_id
			WHERE g.branch_id = $1 ORDER BY g.issue_date DESC, g.created_at DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Date, &x.Godown, &x.Vendor, &x.Goods, &x.Qty, &x.Bags, &x.TruckNo, &x.Party, &x.VendorOrder)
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
		Bags                                                                                    *int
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
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResJob, authz.Create, func(tx pgx.Tx) error {
		// One delivery at a time per godown, so two cannot both take the last of the goods.
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM handling_sites WHERE id = $1 FOR UPDATE`, godown); err != nil {
			return err
		}
		var balance int64
		if err := tx.QueryRow(q.ctx, `SELECT
			COALESCE((SELECT (sum(COALESCE(l.received_qty, l.quantity)) * 1000)::bigint FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id JOIN handling_contracts c ON c.id = j.contract_id
			           WHERE l.godown_id = $1 AND c.customer_id = $2 AND l.goods = $3 AND j.status <> 'cancelled'), 0)
			- COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM handling_godown_issues WHERE godown_id = $1 AND customer_id = $2 AND goods = $3), 0)`,
			godown, cust, goods).Scan(&balance); err != nil {
			return err
		}
		if qty > balance {
			return fieldErrors{"quantity": "The godown holds only " + q3(max(balance, 0)) + " MT of this vendor's " + goods + "."}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO handling_godown_issues (company_id, branch_id, godown_id, customer_id, goods, issue_date, quantity, bags, truck_no, party, vendor_order, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10, $11, $12) RETURNING id`,
			q.company, branch, godown, cust, goods, day, q3(qty), in.Bags, truck, party, order, q.p.UserID).Scan(&id); err != nil {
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
