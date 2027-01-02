package reports

// Receivable and payable ageing (COMMON-05, Rajan's decisions 3 and 4 of 22 December 2026).
//
// - Age is counted from the due date (a bill with no due date from its own date): overdue days =
//   as-on date - due date. Zero or fewer is "Not due", never a bucket.
// - The default buckets are 1-15, 16-30, 31-45, 46-60, 61-90, 91-180 and 181+ days, one set for the
//   whole group. A person may set other buckets while viewing; they are sent with the request and
//   never saved, so the next visit shows the default again. Manual buckets rise from 1 with no gap
//   or overlap and the last is open.
// - Customers and suppliers are separate reports, so nothing is netted between a party's roles.
//   Money received or paid but not set against a bill is shown apart as Advance and never taken off
//   a bill.
//
// The report defaults to today. An earlier as-on date uses dated allocation events, note dates
// and refund dates, so a later payment does not change the earlier figure.

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// defaultBuckets are the upper bounds, in overdue days, of every bucket but the last (open) one.
var defaultBuckets = []int{15, 30, 45, 60, 90, 180}

const (
	maxBuckets    = 10
	maxBucketDays = 3650
	maxDueBills   = 5000
)

type dueKind struct {
	name       string // "receivable" or "payable"
	resource   string
	header     string // documents table
	number     string // document number column
	dateCol    string
	partyCol   string
	partyJSON  string // the document's copy of the party
	partyTable string
	docType    string // payment_allocation_events.doc_type
	noteKind   string
	noteDoc    string // notes column that names the settled document
	partyType  string // payments.party_type
	payKind    string // payments.kind that pays these documents
	partyLabel string
	title      string
}

var receivableAgeing = dueKind{
	name: "receivable", resource: resSales, header: "sales_invoices", number: "invoice_no", dateCol: "invoice_date",
	partyCol: "customer_id", partyJSON: "customer", partyTable: "customers", docType: "sales.invoice",
	noteKind: "credit_note", noteDoc: "invoice_id", partyType: "customer", payKind: "receipt",
	partyLabel: "Customer", title: "Receivable ageing",
}

var payableAgeing = dueKind{
	name: "payable", resource: resPurchase, header: "purchase_bills", number: "bill_no", dateCol: "bill_date",
	partyCol: "supplier_id", partyJSON: "supplier", partyTable: "suppliers", docType: "purchase.bill",
	noteKind: "debit_note", noteDoc: "bill_id", partyType: "supplier", payKind: "payment",
	partyLabel: "Supplier", title: "Payable ageing",
}

type dueBucket struct {
	Label string `json:"label"`
	From  int    `json:"from"`
	To    *int   `json:"to"` // nil for the last, open bucket
}

type dueRow struct {
	PartyID uuid.UUID `json:"partyId"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Bills   int       `json:"bills"`
	NotDue  string    `json:"notDue"`
	Amounts []string  `json:"amounts"` // one per bucket
	Total   string    `json:"total"`   // open on bills: not due plus every bucket
	Advance string    `json:"advance"` // received or paid, not set against a bill
}

type dueBill struct {
	ID      uuid.UUID `json:"id"`
	Number  string    `json:"number"`
	Date    string    `json:"date"`
	DueDate string    `json:"dueDate"`
	Amount  string    `json:"amount"`
	Settled string    `json:"settled"` // paid and credited
	Balance string    `json:"balance"`
	Days    int       `json:"days"`   // overdue days; zero or fewer is not due
	Bucket  int       `json:"bucket"` // index into buckets, or -1 when not due
}

type dueReport struct {
	Side           string      `json:"side"`
	AsOf           string      `json:"asOf"`
	PartyLabel     string      `json:"partyLabel"`
	Buckets        []dueBucket `json:"buckets"`
	DefaultBuckets bool        `json:"defaultBuckets"`
	Rows           []dueRow    `json:"rows"`
	Totals         dueRow      `json:"totals"`
	// Bills is the bill-wise detail of one party, when the request names it.
	Bills      []dueBill `json:"bills,omitempty"`
	BillsLimit int       `json:"billsLimit,omitempty"`
}

type dueQuery struct {
	asOf    time.Time
	bounds  []int
	branch  *uuid.UUID
	party   *uuid.UUID
	manual  bool
	buckets []dueBucket
}

// parseBuckets reads manual bucket bounds such as "10,20,40": each is the last day of a bucket, the
// first bucket starts at day 1, and one more open bucket follows the last bound.
func parseBuckets(s string) ([]int, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return defaultBuckets, ""
	}
	parts := strings.Split(s, ",")
	if len(parts) > maxBuckets-1 {
		return nil, fmt.Sprintf("Use at most %d buckets.", maxBuckets)
	}
	out := make([]int, 0, len(parts))
	prev := 0
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 1 || n > maxBucketDays {
			return nil, fmt.Sprintf("Give each bucket's last day as a whole number from 1 to %d.", maxBucketDays)
		}
		if n <= prev {
			return nil, "Give the buckets' last days in rising order, without repeats."
		}
		out = append(out, n)
		prev = n
	}
	return out, ""
}

func bucketsOf(bounds []int) []dueBucket {
	out := make([]dueBucket, 0, len(bounds)+1)
	from := 1
	for _, b := range bounds {
		to := b
		out = append(out, dueBucket{Label: fmt.Sprintf("%d-%d days", from, to), From: from, To: &to})
		from = b + 1
	}
	return append(out, dueBucket{Label: fmt.Sprintf("%d+ days", from), From: from})
}

// bucketOf is the bucket of a bill overdue by days, or -1 when it is not due.
func bucketOf(bounds []int, days int) int {
	if days <= 0 {
		return -1
	}
	for i, b := range bounds {
		if days <= b {
			return i
		}
	}
	return len(bounds)
}

func (h *Handler) readDue(q *req) (dueQuery, map[string]string, error) {
	bad := map[string]string{}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		return dueQuery{}, bad, err
	}
	a := dueQuery{asOf: tax.Today(), branch: branch}
	raw := q.r.URL.Query().Get("buckets")
	bounds, msg := parseBuckets(raw)
	if msg != "" {
		bad["buckets"] = msg
	}
	a.bounds = bounds
	a.manual = strings.TrimSpace(raw) != "" && !equalInts(bounds, defaultBuckets)
	a.buckets = bucketsOf(bounds)
	if p := q.r.URL.Query().Get("party"); p != "" {
		id, err := uuid.Parse(p)
		if err != nil {
			bad["party"] = "Choose a party from the report."
		} else {
			a.party = &id
		}
	}
	if s := q.r.URL.Query().Get("asOf"); s != "" {
		d, err := time.Parse(tax.DateLayout, s)
		switch {
		case err != nil:
			bad["asOf"] = "Use a date like 2026-03-31."
		case d.After(tax.Today()):
			bad["asOf"] = "The date cannot be in the future."
		case d.Before(time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)):
			bad["asOf"] = "Use a date on or after 1 January 2008."
		default:
			a.asOf = d
		}
	}
	return a, bad, nil
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// loadDue reads the open bills and advances of the company's parties (row-level security limits
// them to the branches the caller may see) and adds them up per party.
func loadDue(q *req, tx pgx.Tx, k dueKind, a dueQuery) (dueReport, error) {
	out := dueReport{Side: k.name, AsOf: a.asOf.Format(tax.DateLayout), PartyLabel: k.partyLabel, Buckets: a.buckets,
		DefaultBuckets: !a.manual, Rows: []dueRow{}}
	type acc struct {
		row    dueRow
		notDue int64
		by     []int64
		total  int64
		adv    int64
	}
	parties := map[uuid.UUID]*acc{}
	order := []uuid.UUID{}
	get := func(id uuid.UUID, code, name string) *acc {
		p := parties[id]
		if p == nil {
			p = &acc{row: dueRow{PartyID: id, Code: code, Name: name}, by: make([]int64, len(a.buckets))}
			parties[id] = p
			order = append(order, id)
		}
		return p
	}
	withheld := "0"
	if k.header == "purchase_bills" {
		withheld = "d.tds_amount"
	}
	billSQL := fmt.Sprintf(`
		SELECT d.id, d.%[2]s, COALESCE(p.code, ''), COALESCE(p.name, d.%[3]s->>'name', ''), COALESCE(d.%[4]s, ''),
		       to_char(d.%[5]s, 'YYYY-MM-DD'), to_char(COALESCE(d.due_date, d.%[5]s), 'YYYY-MM-DD'),
		       ($1::date - COALESCE(d.due_date, d.%[5]s))::int,
		       d.total::text, (d.amount_paid + d.amount_credited + %[10]s)::text, (d.total - d.amount_paid - d.amount_credited - %[10]s)::text
		  FROM %[1]s d LEFT JOIN %[6]s p ON p.id = d.%[2]s
		 WHERE d.company_id = $2 AND d.status = 'posted' AND d.deleted_at IS NULL
		   AND d.total - d.amount_paid - d.amount_credited - %[10]s > 0
		   AND ($3::uuid IS NULL OR d.branch_id = $3)
		 ORDER BY COALESCE(d.due_date, d.%[5]s), d.%[5]s, d.id`,
		k.header, k.partyCol, k.partyJSON, k.number, k.dateCol, k.partyTable, "", "", "", withheld)
	if !a.asOf.Equal(tax.Today()) {
		billSQL = fmt.Sprintf(`
		SELECT d.id, d.%[2]s, COALESCE(p.code, ''), COALESCE(p.name, d.%[3]s->>'name', ''), COALESCE(d.%[4]s, ''),
		       to_char(d.%[5]s, 'YYYY-MM-DD'), to_char(COALESCE(d.due_date, d.%[5]s), 'YYYY-MM-DD'),
		       ($1::date - COALESCE(d.due_date, d.%[5]s))::int,
		       d.total::text, (paid.amount + credited.amount + %[10]s)::text, (d.total - paid.amount - credited.amount - %[10]s)::text
		  FROM %[1]s d LEFT JOIN %[6]s p ON p.id = d.%[2]s
		  CROSS JOIN LATERAL (
		    SELECT COALESCE(sum(e.amount * e.direction), 0) AS amount
		      FROM payment_allocation_events e
		     WHERE e.doc_id = d.id AND e.doc_type = '%[7]s' AND e.effective_on <= $1) paid
		  CROSS JOIN LATERAL (
		    SELECT COALESCE(sum(n.total), 0) AS amount
		      FROM notes n
		     WHERE n.%[8]s = d.id AND n.kind = '%[9]s' AND n.deleted_at IS NULL AND n.note_date <= $1
		       AND (n.status = 'posted' OR (n.status = 'cancelled' AND (n.cancelled_at AT TIME ZONE 'Asia/Kolkata')::date > $1))) credited
		 WHERE d.company_id = $2 AND d.deleted_at IS NULL AND d.%[5]s <= $1
		   AND (d.status = 'posted' OR (d.status = 'cancelled' AND (d.cancelled_at AT TIME ZONE 'Asia/Kolkata')::date > $1))
		   AND d.total - paid.amount - credited.amount - %[10]s > 0
		   AND ($3::uuid IS NULL OR d.branch_id = $3)
		 ORDER BY COALESCE(d.due_date, d.%[5]s), d.%[5]s, d.id`,
			k.header, k.partyCol, k.partyJSON, k.number, k.dateCol, k.partyTable, k.docType, k.noteDoc, k.noteKind, withheld)
	}
	rows, err := tx.Query(q.ctx, billSQL, a.asOf, q.company, a.branch)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var b dueBill
		var party uuid.UUID
		var code, name string
		if err := rows.Scan(&b.ID, &party, &code, &name, &b.Number, &b.Date, &b.DueDate, &b.Days, &b.Amount, &b.Settled, &b.Balance); err != nil {
			rows.Close()
			return out, err
		}
		bal, err := tax.ParseFixed(b.Balance, tax.ScaleMoney)
		if err != nil {
			rows.Close()
			return out, err
		}
		b.Bucket = bucketOf(a.bounds, b.Days)
		p := get(party, code, name)
		p.row.Bills++
		p.total += bal
		if b.Bucket < 0 {
			p.notDue += bal
		} else {
			p.by[b.Bucket] += bal
		}
		if a.party != nil && *a.party == party && len(out.Bills) < maxDueBills {
			out.Bills = append(out.Bills, b)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	// Advances: approved receipts (or payments) less what is set against bills and what approved
	// refund vouchers paid back from them (DUET-FIX 03).
	advSQL := fmt.Sprintf(`
		SELECT y.party_id, COALESCE(p.code, ''), COALESCE(p.name, max(y.party_name), ''),
		       sum(y.amount - COALESCE((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = y.id), 0) - `+ledger.RefundedOf("y.id")+`)::text
		  FROM payments y LEFT JOIN %[1]s p ON p.id = y.party_id
		 WHERE y.company_id = $1 AND y.kind = $2 AND y.party_type = $3 AND y.status = 'posted' AND y.deleted_at IS NULL
		   AND ($4::uuid IS NULL OR y.branch_id = $4)
		 GROUP BY y.party_id, p.code, p.name
		HAVING sum(y.amount - COALESCE((SELECT sum(a.amount) FROM payment_allocations a WHERE a.payment_id = y.id), 0) - `+ledger.RefundedOf("y.id")+`) > 0`,
		k.partyTable)
	advArgs := []any{q.company, k.payKind, k.partyType, a.branch}
	if !a.asOf.Equal(tax.Today()) {
		advSQL = fmt.Sprintf(`
		SELECT y.party_id, COALESCE(p.code, ''), COALESCE(p.name, max(y.party_name), ''),
		       sum(y.amount - COALESCE((SELECT sum(e.amount * e.direction) FROM payment_allocation_events e
		                                 WHERE e.payment_id = y.id AND e.effective_on <= $5), 0)
		                    - (SELECT refunded FROM payment_refunds_on(y.id, $5)))::text
		  FROM payments y LEFT JOIN %[1]s p ON p.id = y.party_id
		 WHERE y.company_id = $1 AND y.kind = $2 AND y.party_type = $3 AND y.deleted_at IS NULL
		   AND y.payment_date <= $5
		   AND (y.status = 'posted' OR (y.status = 'cancelled' AND y.cancel_effective_on > $5))
		   AND ($4::uuid IS NULL OR y.branch_id = $4)
		 GROUP BY y.party_id, p.code, p.name
		HAVING sum(y.amount - COALESCE((SELECT sum(e.amount * e.direction) FROM payment_allocation_events e
		                                 WHERE e.payment_id = y.id AND e.effective_on <= $5), 0)
		                    - (SELECT refunded FROM payment_refunds_on(y.id, $5))) > 0`,
			k.partyTable)
		advArgs = append(advArgs, a.asOf)
	}
	rows, err = tx.Query(q.ctx, advSQL, advArgs...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var party uuid.UUID
		var code, name, adv string
		if err := rows.Scan(&party, &code, &name, &adv); err != nil {
			rows.Close()
			return out, err
		}
		m, err := tax.ParseFixed(adv, tax.ScaleMoney)
		if err != nil {
			rows.Close()
			return out, err
		}
		get(party, code, name).adv += m
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	var tNotDue, tTotal, tAdv int64
	tBy := make([]int64, len(a.buckets))
	for _, id := range order {
		p := parties[id]
		p.row.NotDue, p.row.Total, p.row.Advance = tax.Money(p.notDue), tax.Money(p.total), tax.Money(p.adv)
		p.row.Amounts = make([]string, len(p.by))
		for i, m := range p.by {
			p.row.Amounts[i] = tax.Money(m)
			tBy[i] += m
		}
		tNotDue += p.notDue
		tTotal += p.total
		tAdv += p.adv
		out.Totals.Bills += p.row.Bills
		out.Rows = append(out.Rows, p.row)
	}
	sortDueRows(out.Rows)
	out.Totals.Name = "Total"
	out.Totals.NotDue, out.Totals.Total, out.Totals.Advance = tax.Money(tNotDue), tax.Money(tTotal), tax.Money(tAdv)
	out.Totals.Amounts = make([]string, len(tBy))
	for i, m := range tBy {
		out.Totals.Amounts[i] = tax.Money(m)
	}
	if a.party != nil {
		out.BillsLimit = maxDueBills
		if out.Bills == nil {
			out.Bills = []dueBill{}
		}
	}
	return out, nil
}

// sortDueRows puts the parties in name order, then code, for a steady report.
func sortDueRows(rows []dueRow) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && lessDue(rows[j], rows[j-1]); j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
}

func lessDue(a, b dueRow) bool {
	an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
	if an != bn {
		return an < bn
	}
	return a.Code < b.Code
}

func (h *Handler) ageing(k dueKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		a, bad, err := h.readDue(q)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if len(bad) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
			return
		}
		var out dueReport
		err = h.tx(q, k.resource, authz.View, func(tx pgx.Tx) error {
			var err error
			out, err = loadDue(q, tx, k, a)
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		branches, err := h.visibleBranches(q, k.resource, authz.View)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		docRes := "sales.invoice"
		if k.name == "payable" {
			docRes = "purchase.bill"
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"report": out, "branches": branches, "branch": a.branch, "today": tax.Today().Format(tax.DateLayout),
			"can": map[string]bool{
				"download":  anywhere(q.scope, k.resource, authz.Download),
				"print":     anywhere(q.scope, k.resource, authz.Print),
				"documents": anywhere(q.scope, docRes, authz.View),
			},
		})
	}
}

func (h *Handler) exportAgeing(k dueKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		a, bad, err := h.readDue(q)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if len(bad) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
			return
		}
		buf, cw := newCSV()
		asOf := "As on " + a.asOf.Format(tax.DateLayout)
		err = h.tx(q, k.resource, authz.Download, func(tx pgx.Tx) error {
			out, err := loadDue(q, tx, k, a)
			if err != nil {
				return err
			}
			bn := branchName(q, tx, a.branch)
			note := "Default buckets"
			if a.manual {
				note = "Buckets set for this view, not the default"
			}
			_ = cw.Write([]string{k.title, asOf, bn, note, "Age counted from the due date"})
			head := []string{"Code", k.partyLabel, "Open bills", "Not due"}
			for _, b := range out.Buckets {
				head = append(head, b.Label)
			}
			_ = cw.Write(append(head, "Total due", "Advance"))
			line := func(r dueRow) []string {
				rec := []string{tax.SafeCell(r.Code), tax.SafeCell(r.Name), strconv.Itoa(r.Bills), r.NotDue}
				rec = append(rec, r.Amounts...)
				return append(rec, r.Total, r.Advance)
			}
			for _, row := range out.Rows {
				_ = cw.Write(line(row))
			}
			_ = cw.Write(line(out.Totals))
			q.audit(tx, "reports.exported", map[string]any{"report": k.title, "period": asOf, "branch": bn, "manualBuckets": a.manual})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			httpx.Internal(w, r, err)
			return
		}
		sendCSV(w, k.name+"-ageing-"+a.asOf.Format("20060102")+".csv", buf.Bytes())
	}
}
