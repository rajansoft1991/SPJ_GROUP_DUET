package handling

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// A truck's paperwork on the way from the rake: the e-way bill or the reason none is needed, and the
// consignee. H&T's work ends when the truck reaches the vendor's party or the local warehouse or
// godown and its signed challan comes back; what the warehouse then holds and delivers is the
// Warehouse (CNF) module's, not H&T's.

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
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM handling_loads l JOIN handling_jobs j ON j.id = l.job_id WHERE j.company_id = $1 AND l.eway_bill_no = $2 AND l.id <> $3)`,
			q.company, *e.number, self).Scan(&used); err != nil {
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
