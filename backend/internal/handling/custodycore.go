package handling

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// Custody of a vendor's goods is one ledger of movements by day: trucks received into a warehouse or
// godown, deliveries out on the vendor's order, shifts between our warehouses and godowns, and
// shortages or excesses found at a physical check. Every balance, delivery check, storage bill and
// statement reads it, so they always agree.

// custodyMovesCTE defines cm(customer_id, godown_id, goods, d, q, b) for branch $1: quantity in MT
// and bags, positive in and negative out.
const custodyMovesCTE = `cm AS (
	  SELECT c.customer_id, l.godown_id, l.goods, COALESCE(l.received_on, l.load_date) AS d, COALESCE(l.received_qty, l.quantity) AS q, COALESCE(l.received_bags, l.bags) AS b
	    FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id JOIN handling_contracts c ON c.id = j.contract_id
	   WHERE l.to_kind = 'godown' AND j.branch_id = $1 AND j.status <> 'cancelled'
	  UNION ALL
	  SELECT customer_id, godown_id, goods, issue_date, -quantity, -bags FROM handling_godown_issues WHERE branch_id = $1 AND cancelled_at IS NULL
	  UNION ALL
	  SELECT customer_id, to_godown_id, goods, move_date, quantity, bags FROM handling_custody_moves WHERE branch_id = $1 AND to_godown_id IS NOT NULL AND cancelled_at IS NULL
	  UNION ALL
	  SELECT customer_id, from_godown_id, goods, move_date, -quantity, -bags FROM handling_custody_moves WHERE branch_id = $1 AND from_godown_id IS NOT NULL AND cancelled_at IS NULL)`

// custodyAvailable answers how much of a vendor's goods (x1000 MT) can leave a godown on a day
// without the balance going below nothing on that day or any later day.
func custodyAvailable(q *req, tx pgx.Tx, branch, godown, customer uuid.UUID, goods string, day time.Time) (int64, error) {
	var n int64
	err := tx.QueryRow(q.ctx, `WITH `+custodyMovesCTE+`,
		x AS (SELECT d, sum(q) AS q FROM cm WHERE godown_id = $2 AND customer_id = $3 AND goods = $4 GROUP BY d),
		c AS (SELECT d, sum(q) OVER (ORDER BY d) AS bal FROM x)
		SELECT (LEAST(COALESCE((SELECT bal FROM c WHERE d <= $5 ORDER BY d DESC LIMIT 1), 0), COALESCE((SELECT min(bal) FROM c WHERE d > $5), 999999999)) * 1000)::bigint`,
		branch, godown, customer, goods, day).Scan(&n)
	return n, err
}

// custodyNegative: the vendor's goods in the godown go below nothing on some day.
func custodyNegative(q *req, tx pgx.Tx, branch, godown, customer uuid.UUID, goods string) (bool, error) {
	n, err := custodyAvailable(q, tx, branch, godown, customer, goods, time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC))
	return n < 0, err
}

// storageLock refuses a custody change on a day a storage bill already covers, or before it: the
// tonne-days on that bill would no longer be true.
func storageLock(q *req, tx pgx.Tx, branch, customer uuid.UUID, day time.Time) error {
	var upto *time.Time
	if err := tx.QueryRow(q.ctx, `SELECT max(period_to) FROM handling_storage_bills WHERE branch_id = $1 AND customer_id = $2`, branch, customer).Scan(&upto); err != nil {
		return err
	}
	if upto != nil && !day.After(*upto) {
		return problem(http.StatusConflict, "storage_billed", "Storage of this vendor's goods is billed up to "+upto.Format("02/01/2006")+
			", so custody on "+day.Format("02/01/2006")+" can no longer change. Enter it on a later date.")
	}
	return nil
}

// jobVendor answers the branch and vendor of a rake.
func jobVendor(q *req, tx pgx.Tx, job uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	var branch, customer uuid.UUID
	err := tx.QueryRow(q.ctx, `SELECT j.branch_id, c.customer_id FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id WHERE j.id = $1`, job).Scan(&branch, &customer)
	return branch, customer, err
}

// checkEway: goods worth more than the company's e-way bill limit (Common's e-way bill settings, else
// Rs 50,000) need an e-way bill number, and one e-way bill covers one truck only.
func checkEway(q *req, tx pgx.Tx, value *int64, eway *string, self uuid.UUID) error {
	if value != nil && eway == nil {
		var limit int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT (threshold * 100)::bigint FROM ewaybill_settings WHERE company_id = $1), 5000000)`, q.company).Scan(&limit); err != nil {
			return err
		}
		if *value > limit {
			return fieldErrors{"ewayBillNo": "Goods worth more than Rs " + tax.Money(limit) + " travel with an e-way bill: give its number."}
		}
	}
	if eway != nil {
		var used bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id WHERE j.company_id = $1 AND l.eway_bill_no = $2 AND l.id <> $3)
			OR EXISTS (SELECT 1 FROM handling_godown_issues WHERE company_id = $1 AND eway_bill_no = $2 AND id <> $3 AND cancelled_at IS NULL)`, q.company, *eway, self).Scan(&used); err != nil {
			return err
		}
		if used {
			return fieldErrors{"ewayBillNo": "This e-way bill is already on another truck."}
		}
	}
	return nil
}

// consigneeGSTIN reads an optional consignee GSTIN.
func consigneeGSTIN(s string, f fieldErrors) *string {
	g := strings.ToUpper(strings.TrimSpace(s))
	if g == "" {
		return nil
	}
	if p := tax.GSTINProblem(g); p != "" {
		f["consigneeGstin"] = p
	}
	return &g
}

// goodsValue reads the optional value of the goods for the e-way bill.
func goodsValue(s string, f fieldErrors) *int64 {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := parseMoney(s, f, "goodsValue", false)
	return &v
}
