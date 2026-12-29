package handling

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// Custody of a vendor's goods is one ledger of movements by day: trucks received into a warehouse or
// godown (counted from the signed receipt, at what arrived), deliveries out on the vendor's order,
// shifts between our warehouses and godowns (out on dispatch, in on the signed receipt), and
// shortages or excesses found at a physical check. Goods on a truck not yet received are in transit
// and count nowhere. Every balance, delivery check, storage bill and statement reads it, so they
// always agree.

// custodyMovesCTE defines cm(customer_id, godown_id, goods, d, q, b) for branch $1: quantity in MT
// and bags (NULL where not counted), positive in and negative out.
const custodyMovesCTE = `cm AS (
	  SELECT c.customer_id, l.godown_id, l.goods, l.received_on AS d, l.received_qty AS q, l.received_bags AS b
	    FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id JOIN handling_contracts c ON c.id = j.contract_id
	   WHERE l.to_kind = 'godown' AND l.received_on IS NOT NULL AND j.branch_id = $1 AND j.status <> 'cancelled'
	  UNION ALL
	  SELECT customer_id, godown_id, goods, issue_date, -quantity, -bags FROM handling_godown_issues WHERE branch_id = $1 AND cancelled_at IS NULL
	  UNION ALL
	  SELECT customer_id, to_godown_id, goods, COALESCE(received_on, move_date), COALESCE(received_qty, quantity), CASE WHEN kind = 'transfer' THEN received_bags ELSE bags END
	    FROM handling_custody_moves WHERE branch_id = $1 AND to_godown_id IS NOT NULL AND cancelled_at IS NULL AND (kind = 'excess' OR received_on IS NOT NULL)
	  UNION ALL
	  SELECT customer_id, from_godown_id, goods, move_date, -quantity, -bags FROM handling_custody_moves WHERE branch_id = $1 AND from_godown_id IS NOT NULL AND cancelled_at IS NULL)`

// inTransitSQL: by godown, vendor and goods ($1 branch), what is on its way there and not yet received.
const inTransitSQL = `SELECT l.godown_id, c.customer_id, l.goods, sum(l.quantity) AS q
	    FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id JOIN handling_contracts c ON c.id = j.contract_id
	   WHERE l.to_kind = 'godown' AND l.received_on IS NULL AND j.branch_id = $1 AND j.status <> 'cancelled' GROUP BY 1, 2, 3
	  UNION ALL
	  SELECT to_godown_id, customer_id, goods, sum(quantity) FROM handling_custody_moves
	   WHERE branch_id = $1 AND kind = 'transfer' AND received_on IS NULL AND cancelled_at IS NULL GROUP BY 1, 2, 3`

// held is what of a vendor's goods can leave a godown on a day: x1000 MT, and bags where counted.
type held struct {
	qty, bags int64
}

// custodyAvailable answers how much of a vendor's goods can leave a godown on a day without the
// balance, in MT or in bags, going below nothing on that day or any later day.
func custodyAvailable(q *req, tx pgx.Tx, branch, godown, customer uuid.UUID, goods string, day time.Time) (held, error) {
	var h held
	err := tx.QueryRow(q.ctx, `WITH `+custodyMovesCTE+`,
		x AS (SELECT d, sum(q) AS q, sum(COALESCE(b, 0)) AS b FROM cm WHERE godown_id = $2 AND customer_id = $3 AND goods = $4 GROUP BY d),
		c AS (SELECT d, sum(q) OVER (ORDER BY d) AS bal, sum(b) OVER (ORDER BY d) AS bb FROM x)
		SELECT (LEAST(COALESCE((SELECT bal FROM c WHERE d <= $5 ORDER BY d DESC LIMIT 1), 0), COALESCE((SELECT min(bal) FROM c WHERE d > $5), 999999999)) * 1000)::bigint,
		       LEAST(COALESCE((SELECT bb FROM c WHERE d <= $5 ORDER BY d DESC LIMIT 1), 0), COALESCE((SELECT min(bb) FROM c WHERE d > $5), 999999999))::bigint`,
		branch, godown, customer, goods, day).Scan(&h.qty, &h.bags)
	return h, err
}

// custodyNegative: the vendor's goods in the godown go below nothing, in MT or in bags, on some day.
func custodyNegative(q *req, tx pgx.Tx, branch, godown, customer uuid.UUID, goods string) (bool, error) {
	h, err := custodyAvailable(q, tx, branch, godown, customer, goods, time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC))
	return h.qty < 0 || h.bags < 0, err
}

// checkOut refuses goods leaving a godown on a day beyond what it holds then and later: in MT, and in
// bags where the goods are held by the bag. Goods still on their way there are named, so the user
// knows to record the signed receipt first.
func checkOut(q *req, tx pgx.Tx, branch, godown, customer uuid.UUID, goods string, day time.Time, qty int64, bags *int) error {
	h, err := custodyAvailable(q, tx, branch, godown, customer, goods, day)
	if err != nil {
		return err
	}
	if qty > h.qty {
		msg := "On " + day.Format("02/01/2006") + " only " + q3(max(h.qty, 0)) + " MT of this vendor's " + goods + " can leave there."
		var transit int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(q) * 1000)::bigint, 0) FROM (`+inTransitSQL+`) t WHERE godown_id = $2 AND customer_id = $3 AND goods = $4`,
			branch, godown, customer, goods).Scan(&transit); err != nil {
			return err
		}
		if transit > 0 {
			msg += " " + q3(transit) + " MT more is still on its way there: record its signed receipt first."
		}
		return fieldErrors{"quantity": msg}
	}
	if bags == nil && h.bags > 0 {
		return fieldErrors{"bags": fmt.Sprintf("This goods is held by the bag there (%d bags); give the bags too.", h.bags)}
	}
	if bags != nil && int64(*bags) > h.bags {
		return fieldErrors{"bags": fmt.Sprintf("On %s only %d bags of this vendor's %s can leave there.", day.Format("02/01/2006"), max(h.bags, 0), goods)}
	}
	return nil
}

// custodyLock serialises every custody change and storage bill of one vendor at one branch, so a
// storage bill and a delivery saved together cannot disagree, and two deliveries cannot both take
// the last of the goods.
func custodyLock(q *req, tx pgx.Tx, branch, customer uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtext('handling.storage:' || $1::text || ':' || $2::text))`, branch, customer)
	return err
}

// storageLock takes the vendor's custody lock, then refuses a custody change on a day a storage bill
// already covers, or before it: the tonne-days on that bill would no longer be true.
func storageLock(q *req, tx pgx.Tx, branch, customer uuid.UUID, day time.Time) error {
	if err := custodyLock(q, tx, branch, customer); err != nil {
		return err
	}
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

// ewayExemptions: why a truck needs no e-way bill when no goods value is given. A demo list (Rule
// 138(14) of the CGST Rules and its Annexure); which apply is the company's to confirm.
var ewayExemptions = map[string]string{
	"annexure":      "Goods listed in the Annexure to Rule 138(14)",
	"non_motorised": "Carried by a non-motorised conveyance",
	"customs":       "Under customs control or seal (port, airport, ICD)",
	"other":         "Other (reason written)",
}

// ewayIn is a dispatch's e-way bill details as given.
type ewayIn struct {
	value  *int64
	number *string
	exempt *string
	note   *string
}

// readEway reads the e-way bill details of a dispatch: the goods value, or the reason none is needed.
// A blank value no longer passes as "below the limit".
func readEway(value, number, exempt, note string, f fieldErrors) ewayIn {
	e := ewayIn{value: goodsValue(value, f), number: optText(number), exempt: optText(exempt), note: optText(note)}
	if e.number != nil && !ewayRe.MatchString(*e.number) {
		f["ewayBillNo"] = "An e-way bill number has 12 digits."
	}
	if e.exempt != nil {
		if _, ok := ewayExemptions[*e.exempt]; !ok {
			f["ewayExempt"] = "Choose why no e-way bill is needed."
		}
		if *e.exempt == "other" && (e.note == nil || len([]rune(*e.note)) < 3 || len([]rune(*e.note)) > 200) {
			f["ewayExemptNote"] = "Write the reason, 3 to 200 characters."
		}
	} else {
		e.note = nil
	}
	if e.value == nil && e.exempt == nil && e.number == nil {
		f["goodsValue"] = "Give the value of the goods (it decides whether an e-way bill is needed), or the reason none is needed."
	}
	return e
}

// checkEway: goods worth more than the company's e-way bill limit (Common's e-way bill settings, else
// Rs 50,000) need an e-way bill number unless a reason says none is needed, and one e-way bill covers
// one truck only, even when two dispatches are saved at the same moment.
func checkEway(q *req, tx pgx.Tx, e ewayIn, self uuid.UUID) error {
	if e.value != nil && e.number == nil && e.exempt == nil {
		var limit int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT (threshold * 100)::bigint FROM ewaybill_settings WHERE company_id = $1), 5000000)`, q.company).Scan(&limit); err != nil {
			return err
		}
		if *e.value > limit {
			return fieldErrors{"ewayBillNo": "Goods worth more than Rs " + tax.Money(limit) + " travel with an e-way bill: give its number, or the reason none is needed."}
		}
	}
	if e.number != nil {
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtext('handling.eway:' || $1::text || ':' || $2::text))`, q.company, *e.number); err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id WHERE j.company_id = $1 AND l.eway_bill_no = $2 AND l.id <> $3)
			OR EXISTS (SELECT 1 FROM handling_godown_issues WHERE company_id = $1 AND eway_bill_no = $2 AND id <> $3 AND cancelled_at IS NULL)
			OR EXISTS (SELECT 1 FROM handling_custody_moves WHERE company_id = $1 AND eway_bill_no = $2 AND id <> $3 AND cancelled_at IS NULL)`, q.company, *e.number, self).Scan(&used); err != nil {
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

// checkRoom refuses sending more goods to a warehouse or godown than its room in MT (where given):
// all vendors' goods held there now, plus what is on its way, plus this lot. The site's row is locked
// so two trucks sent at once cannot both take the last room.
func checkRoom(q *req, tx pgx.Tx, branch, godown uuid.UUID, qty int64, field string) error {
	var capacity *int64
	var name string
	if err := tx.QueryRow(q.ctx, `SELECT (capacity_mt * 1000)::bigint, code || ' ' || name FROM handling_sites WHERE id = $1 FOR UPDATE`, godown).Scan(&capacity, &name); err != nil {
		return err
	}
	if capacity == nil {
		return nil
	}
	var used int64
	if err := tx.QueryRow(q.ctx, `WITH `+custodyMovesCTE+`
		SELECT ((COALESCE((SELECT sum(q) FROM cm WHERE godown_id = $2), 0) + COALESCE((SELECT sum(q) FROM (`+inTransitSQL+`) t WHERE godown_id = $2), 0)) * 1000)::bigint`,
		branch, godown).Scan(&used); err != nil {
		return err
	}
	if used+qty > *capacity {
		return fieldErrors{field: name + " holds " + q3(*capacity) + " MT; " + q3(used) + " MT is there or on its way, so only " + q3(max(*capacity-used, 0)) + " MT more can go."}
	}
	return nil
}
