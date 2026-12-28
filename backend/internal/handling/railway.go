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

// Railway charges (Rajan, 28 Dec): demurrage on wagons held past the railway's free time, by the
// railway's circular for the wagon type, and wharfage on goods left on the platform past it. The
// business pays both to the railway and bills neither to the vendor. Each is entered with the
// circular's working (wagons x hours x rate, or MT x days x rate) and posts a purchase bill to the
// railway's party ledger; paying the railway in Finance settles it.

func (h *Handler) addRailwayCharge(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ Kind, ChargeDate, Units, Period, Rate, Circular, ReceiptNo string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	if in.Kind != "demurrage" && in.Kind != "wharfage" {
		f["kind"] = "Choose demurrage (wagons held) or wharfage (goods left on the platform)."
	}
	day, err := time.Parse("2006-01-02", in.ChargeDate)
	if err != nil {
		f["chargeDate"] = "Give the date the railway charged it."
	}
	units := parseQty(in.Units, f, "units")
	period, perr := tax.ParseFixed(strings.TrimSpace(in.Period), 2)
	if perr != nil || period <= 0 {
		f["period"] = "Give the chargeable hours (demurrage) or days (wharfage), above 0."
	}
	rate := parseMoney(in.Rate, f, "rate", false)
	circular, receipt := optText(in.Circular), optText(in.ReceiptNo)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	// The bill's quantity is wagon-hours or MT-days (x1000); quantity x rate is the amount.
	qty := tax.MulDiv(units, period, 1, 100)
	if tax.MulDiv(qty, rate, 1, 1000) <= 0 {
		reply(w, r, fieldErrors{"rate": "The charge works out to nothing."})
		return
	}
	q := begin(r)
	var out struct {
		ID      uuid.UUID `json:"id"`
		EntryNo string    `json:"entryNo"`
		Amount  string    `json:"amount"`
		BillNo  string    `json:"purchaseBillNo"`
	}
	err = h.tx(q, ResJob, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status, branchCode string
		var no int
		var rr string
		if err := tx.QueryRow(q.ctx, `SELECT j.branch_id, j.status, j.job_no, b.code, j.rr_no FROM handling_jobs j JOIN branches b ON b.id = j.branch_id WHERE j.id = $1 FOR UPDATE OF j`, id).
			Scan(&branch, &status, &no, &branchCode, &rr); err != nil {
			return err
		}
		if !q.branchAllowed(ResJob, authz.Approve, branch) {
			return errNoAccess
		}
		if status == "cancelled" {
			return problem(http.StatusConflict, "job_cancelled", "This rake was cancelled.")
		}
		var item, railway *uuid.UUID
		col := map[string]string{"demurrage": "demurrage_item_id", "wharfage": "wharfage_item_id"}[in.Kind]
		if err := tx.QueryRow(q.ctx, `SELECT `+col+`, railway_supplier_id FROM handling_branches WHERE branch_id = $1`, branch).Scan(&item, &railway); err != nil || item == nil || railway == nil {
			return problem(http.StatusConflict, "railway_setup_missing", "Choose the railway's party and the "+in.Kind+" service item in H&T masters first.")
		}
		var seq int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) + 1 FROM handling_railway_charges WHERE job_id = $1`, id).Scan(&seq); err != nil {
			return err
		}
		out.ID = uuid.New()
		out.EntryNo = fmt.Sprintf("%s/HRC/R%d-%d", branchCode, no, seq)
		what := map[string]string{"demurrage": "Demurrage", "wharfage": "Wharfage"}[in.Kind]
		unit := map[string]string{"demurrage": "WGN-HR", "wharfage": "MT-DAY"}[in.Kind]
		bill, number, total, err := postExpenseBill(q, tx, ResJob, expenseBill{branch: branch, supplier: *railway, day: day, key: entryKey("railway", out.ID),
			supplierRef: refOr(receipt, out.EntryNo), reference: "RR " + rr, notes: fmt.Sprintf("%s paid to the railway for rake %d (RR %s)%s", what, no, rr, circularNote(circular)),
			lines: []expenseLine{{item: *item, desc: fmt.Sprintf("%s, rake %d: %s x %s at Rs %s", what, no, q3(units), tax.FormatFixed(period, 2), tax.Money(rate)), qty: qty, rate: rate, unitText: unit}}})
		if err != nil {
			return postErr(err)
		}
		out.Amount, out.BillNo = tax.Money(total), number
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_railway_charges (id, company_id, branch_id, job_id, kind, charge_date, units, period, rate, amount, circular, receipt_no,
			entry_no, purchase_bill_id, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10::numeric, $11, $12, $13, $14, $15)`,
			out.ID, q.company, branch, id, in.Kind, day, q3(units), tax.FormatFixed(period, 2), tax.Money(rate), out.Amount, circular, receipt, out.EntryNo, bill, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "railway_charge_posted", "handling_job", id.String(), map[string]any{"kind": in.Kind, "amount": out.Amount, "entry": out.EntryNo})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// railwayReport: demurrage and wharfage paid by rake in the period.
func (h *Handler) railwayReport(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID        uuid.UUID `json:"id"`
		No        int       `json:"no"`
		RRNo      string    `json:"rrNo"`
		Vendor    string    `json:"vendor"`
		Demurrage string    `json:"demurrage"`
		Wharfage  string    `json:"wharfage"`
		Total     string    `json:"total"`
	}
	h.report(w, r, ResJob, `
		SELECT j.id, j.job_no, j.rr_no, cu.name,
		       COALESCE(sum(rc.amount) FILTER (WHERE rc.kind = 'demurrage'), 0)::text,
		       COALESCE(sum(rc.amount) FILTER (WHERE rc.kind = 'wharfage'), 0)::text, sum(rc.amount)::text
		  FROM handling_railway_charges rc JOIN handling_jobs j ON j.id = rc.job_id JOIN handling_contracts c ON c.id = j.contract_id JOIN customers cu ON cu.id = c.customer_id
		 WHERE rc.branch_id = $1 AND rc.charge_date BETWEEN $2 AND $3 AND rc.cancelled_at IS NULL
		 GROUP BY j.id, j.job_no, j.rr_no, cu.name ORDER BY j.job_no`, func(rows pgx.Rows) (any, error) {
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.No, &x.RRNo, &x.Vendor, &x.Demurrage, &x.Wharfage, &x.Total)
		})
	})
}

func refOr(v *string, fallback string) string {
	if v != nil {
		return *v
	}
	return fallback
}

func circularNote(v *string) string {
	if v == nil {
		return ""
	}
	return ", circular " + *v
}
