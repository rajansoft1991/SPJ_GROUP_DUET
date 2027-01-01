package pump

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// margin is the margin a litre by product for a branch and dates: the litres the pump billed (bills
// counted, summary sales, credit slips and deliveries; delivery charges left out) at their value
// before tax, against the cost a litre of what the branch bought in those dates (purchase bills and
// received stock transfers), or its last purchase before them when it bought none.
func (h *Handler) margin(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	f := fieldErrors{}
	branch, err := uuid.Parse(v.Get("branch"))
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		f["to"] = "Choose dates at most a year apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		Product    string  `json:"product"`
		Litres     string  `json:"litres"`
		Sales      string  `json:"sales"`
		SaleRate   *string `json:"saleRate"`
		CostRate   *string `json:"costRate"`
		CostFrom   string  `json:"costFrom"` // dates (bought in these dates) or last (the last purchase before)
		MarginRate *string `json:"marginRate"`
		Margin     *string `json:"margin"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		// Shifts needing recovery are left out: their sale is not posted (FPR-12).
		rec, err := recoveryShifts(q, tx, branch, from, to)
		if err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			WITH sh AS (SELECT s.id FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
			             WHERE s.branch_id = $1 AND s.status IN ('closed', 'correction') AND d.day BETWEEN $2 AND $3 AND s.id <> ALL ($4::uuid[])),
			     lines AS (
			       SELECT l.item_id, l.quantity, l.taxable FROM pump_shift_bills b JOIN sh ON sh.id = b.shift_id
			         JOIN sales_invoice_lines l ON l.invoice_id = b.invoice_id AND l.line_no = b.line_no
			       UNION ALL
			       SELECT l.item_id, l.quantity, l.taxable FROM pump_resolutions x JOIN sh ON sh.id = x.shift_id
			         JOIN sales_invoice_lines l ON l.invoice_id = x.invoice_id AND l.line_no = 1
			       UNION ALL
			       SELECT l.item_id, l.quantity, l.taxable FROM pump_credit_slips c JOIN sh ON sh.id = c.shift_id
			         JOIN sales_invoice_lines l ON l.invoice_id = c.invoice_id AND l.line_no = 1
			       UNION ALL
			       SELECT l.item_id, l.quantity, l.taxable FROM pump_counter_sales c JOIN sh ON sh.id = c.shift_id
			         JOIN sales_invoice_lines l ON l.invoice_id = c.invoice_id AND l.line_no = 1),
			     sold AS (SELECT item_id, sum(quantity) AS q, sum(taxable) AS v FROM lines GROUP BY 1),
			     bought AS (
			       SELECT l.item_id, l.quantity AS q, l.taxable AS v FROM purchase_bills pb JOIN purchase_bill_lines l ON l.bill_id = pb.id
			        WHERE pb.branch_id = $1 AND pb.status = 'posted' AND pb.bill_date BETWEEN $2 AND $3
			       UNION ALL
			       SELECT l.item_id, l.qty, l.qty * l.rate FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
			        WHERE d.kind = 'transfer' AND d.status = 'posted' AND d.to_branch_id = $1 AND d.received_date BETWEEN $2 AND $3),
			     cost AS (SELECT item_id, sum(v) / NULLIF(sum(q), 0) AS rate FROM bought GROUP BY 1)
			SELECT i.name, (sold.q * 1000)::bigint, (sold.v * 100)::bigint,
			       (COALESCE(cost.rate,
			         (SELECT l.taxable / NULLIF(l.quantity, 0) FROM purchase_bills pb JOIN purchase_bill_lines l ON l.bill_id = pb.id
			           WHERE pb.branch_id = $1 AND pb.status = 'posted' AND pb.bill_date < $2 AND l.item_id = sold.item_id ORDER BY pb.bill_date DESC LIMIT 1)) * 100)::bigint,
			       cost.rate IS NOT NULL
			  FROM sold JOIN items i ON i.id = sold.item_id LEFT JOIN cost ON cost.item_id = sold.item_id
			 ORDER BY i.name`, branch, from, to, recoveryIDs(rec))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x row
			var litres, sales int64
			var costRate *int64
			var inDates bool
			if err := rows.Scan(&x.Product, &litres, &sales, &costRate, &inDates); err != nil {
				return err
			}
			x.Litres, x.Sales, x.CostFrom = tax.FormatFixed(litres, tax.ScaleQty), tax.Money(sales), "last"
			if inDates {
				x.CostFrom = "dates"
			}
			if litres > 0 {
				sr := tax.MulDiv(sales, 1000, 1, litres)
				s := tax.Money(sr)
				x.SaleRate = &s
				if costRate != nil {
					c, m := tax.Money(*costRate), tax.Money(sr-*costRate)
					total := tax.Money(sales - tax.MulDiv(*costRate, litres, 1, 1000))
					x.CostRate, x.MarginRate, x.Margin = &c, &m, &total
				}
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if wantsFile(r) {
		rows := [][]string{{"Product", "Litres", "Sales before tax", "Sale rate", "Cost rate", "Cost from", "Margin a litre", "Margin"}}
		for _, x := range out {
			rows = append(rows, []string{x.Product, x.Litres, x.Sales, orDash(x.SaleRate), orDash(x.CostRate), x.CostFrom, orDash(x.MarginRate), orDash(x.Margin)})
		}
		sendCSV(w, "margin-"+v.Get("from")+"-to-"+v.Get("to")+".csv", rows)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
