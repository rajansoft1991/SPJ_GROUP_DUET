package handling

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Storage of a vendor's goods held in custody: for a period, the tonnes held at the end of each day in
// the branch's warehouses and godowns are added up (tonne-days, on received quantities less
// deliveries) and billed at the vendor's contract rate for its storage service, a tonne a day or a
// tonne a month (30 days, a Duet default). One vendor's periods at a branch do not overlap.

// storageMTDaysSQL: $1 branch, $2 vendor, $3 from, $4 to; tonne-days x1000.
const storageMTDaysSQL = `
	WITH ` + custodyMovesCTE + `,
	mv AS (SELECT d, q FROM cm WHERE customer_id = $2),
	days AS (SELECT generate_series($3::date, $4::date, interval '1 day')::date AS d)
	SELECT (COALESCE(sum(GREATEST((SELECT COALESCE(sum(q), 0) FROM mv WHERE mv.d <= days.d), 0)), 0) * 1000)::bigint FROM days`

// storagePart is the stretch of a storage period under one contract: its own rate and basis.
type storagePart struct {
	from, to time.Time
	contract uuid.UUID
	code     string
	service  uuid.UUID
	name     string
	basis    string
	rate     int64
	mtDays   int64 // x1000
	qty      int64 // what the bill counts (x1000): tonne-days, or tonne-months
	amount   int64 // paise
	exempt   bool
	wo       *string
}

type storageCalc struct {
	parts      []storagePart // in date order; a period across a rate change has one part a contract
	mtDays     int64         // x1000, all parts
	amount     int64         // paise, all parts
	vendorName string
}

// last is the part the bill's contract, reference and headline follow.
func (c *storageCalc) last() storagePart { return c.parts[len(c.parts)-1] }

// calcStorage works out a vendor's storage for a period, each day at the storage rate of the contract
// in force that day (a contract that has since ended, or been switched off, still prices the days it
// covered; on a day two would cover, the one in force wins). Days held with no contract rate refuse.
func calcStorage(q *req, tx pgx.Tx, branch, vendor uuid.UUID, from, to time.Time) (*storageCalc, error) {
	c := &storageCalc{}
	if err := tx.QueryRow(q.ctx, `SELECT name FROM customers WHERE id = $1`, vendor).Scan(&c.vendorName); err != nil {
		return nil, err
	}
	type contract struct {
		storagePart
		validFrom time.Time
		validTo   *time.Time
		active    bool
	}
	rows, err := tx.Query(q.ctx, `SELECT hc.id, hc.code, s.id, s.name, r.basis, (r.client_rate * 100)::bigint, hc.handling_exempt, hc.work_order_no, hc.valid_from, hc.valid_to, hc.is_active
		FROM handling_contracts hc JOIN handling_contract_rates r ON r.contract_id = hc.id JOIN handling_services s ON s.id = r.service_id AND s.kind = 'storage'
		WHERE hc.branch_id = $1 AND hc.customer_id = $2 AND hc.valid_from <= $4 AND (hc.valid_to IS NULL OR hc.valid_to >= $3)
		ORDER BY hc.is_active DESC, hc.valid_from DESC`, branch, vendor, from, to)
	if err != nil {
		return nil, err
	}
	cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (contract, error) {
		var x contract
		return x, r.Scan(&x.contract, &x.code, &x.service, &x.name, &x.basis, &x.rate, &x.exempt, &x.wo, &x.validFrom, &x.validTo, &x.active)
	})
	if err != nil {
		return nil, err
	}
	// Each day to the contract in force: an active one first, then the latest start.
	var parts []storagePart
	var gaps [][2]time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		var pick *contract
		for i := range cs {
			if !cs[i].validFrom.After(d) && (cs[i].validTo == nil || !cs[i].validTo.Before(d)) {
				pick = &cs[i]
				break
			}
		}
		if pick == nil {
			if n := len(gaps); n > 0 && gaps[n-1][1].AddDate(0, 0, 1).Equal(d) {
				gaps[n-1][1] = d
			} else {
				gaps = append(gaps, [2]time.Time{d, d})
			}
			continue
		}
		if n := len(parts); n > 0 && parts[n-1].contract == pick.contract && parts[n-1].to.AddDate(0, 0, 1).Equal(d) {
			parts[n-1].to = d
			continue
		}
		p := pick.storagePart
		p.from, p.to = d, d
		parts = append(parts, p)
	}
	for _, g := range gaps {
		var n int64
		if err := tx.QueryRow(q.ctx, storageMTDaysSQL, branch, vendor, g[0], g[1]).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, fieldErrors{"from": "No contract with a storage rate covers " + g[0].Format("02/01/2006") + " to " + g[1].Format("02/01/2006") +
				" for this vendor, while goods were held; add the rate to the contract of those days first."}
		}
	}
	for _, p := range parts {
		if err := tx.QueryRow(q.ctx, storageMTDaysSQL, branch, vendor, p.from, p.to).Scan(&p.mtDays); err != nil {
			return nil, err
		}
		if p.mtDays == 0 {
			continue
		}
		p.qty = p.mtDays
		if p.basis == "MTMONTH" {
			p.qty = tax.MulDiv(p.mtDays, 1, 1, 30)
		}
		p.amount = tax.MulDiv(p.qty, p.rate, 1, 1000)
		c.parts = append(c.parts, p)
		c.mtDays += p.mtDays
		c.amount += p.amount
	}
	if len(c.parts) == 0 {
		if len(parts) == 0 {
			return nil, fieldErrors{"customerId": "The vendor's contract at this branch has no storage rate for these dates; add one first."}
		}
		c.parts = []storagePart{parts[len(parts)-1]}
	}
	return c, nil
}

func storageArgs(branchS, vendorS, fromS, toS string) (uuid.UUID, uuid.UUID, time.Time, time.Time, fieldErrors) {
	f := fieldErrors{}
	branch, err := uuid.Parse(branchS)
	if err != nil {
		f["branchId"] = "Choose a branch."
	}
	vendor, err := uuid.Parse(vendorS)
	if err != nil {
		f["customerId"] = "Choose the vendor."
	}
	from, err1 := time.Parse("2006-01-02", fromS)
	to, err2 := time.Parse("2006-01-02", toS)
	switch {
	case err1 != nil || err2 != nil:
		f["from"] = "Give the period's first and last day."
	case to.Before(from):
		f["to"] = "The last day comes on or after the first."
	case to.After(istDate(time.Now())):
		f["to"] = "Storage is billed for days already passed: end the period today or before."
	case to.Sub(from) > 366*24*time.Hour:
		f["to"] = "Bill storage a year at a time at most."
	}
	return branch, vendor, from, to, f
}

type storageOut struct {
	ID         *uuid.UUID `json:"id,omitempty"`
	Vendor     string     `json:"vendor"`
	Service    string     `json:"service"`
	Basis      string     `json:"basis"`
	MTDays     string     `json:"mtDays"`
	Quantity   string     `json:"quantity"`
	Rate       string     `json:"rate"`
	Amount     string     `json:"amount"` // before GST
	InvoiceID  *uuid.UUID `json:"invoiceId,omitempty"`
	InvoiceNo  string     `json:"invoiceNo,omitempty"`
	Total      string     `json:"total,omitempty"`
	PeriodFrom string     `json:"from"`
	PeriodTo   string     `json:"to"`
	Parts      []partOut  `json:"parts"` // one a contract, when the rate changed inside the period
}

type partOut struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Contract string `json:"contract"`
	Basis    string `json:"basis"`
	MTDays   string `json:"mtDays"`
	Quantity string `json:"quantity"`
	Rate     string `json:"rate"`
	Amount   string `json:"amount"`
}

// out answers the calculation for the screen.
func (c *storageCalc) out(from, to time.Time) storageOut {
	l := c.last()
	o := storageOut{Vendor: c.vendorName, Service: l.name, Basis: l.basis, MTDays: q3(c.mtDays), Quantity: q3(l.qty), Rate: tax.Money(l.rate), Amount: tax.Money(c.amount),
		PeriodFrom: from.Format("2006-01-02"), PeriodTo: to.Format("2006-01-02"), Parts: []partOut{}}
	for _, p := range c.parts {
		o.Parts = append(o.Parts, partOut{From: p.from.Format("2006-01-02"), To: p.to.Format("2006-01-02"), Contract: p.code, Basis: p.basis, MTDays: q3(p.mtDays),
			Quantity: q3(p.qty), Rate: tax.Money(p.rate), Amount: tax.Money(p.amount)})
	}
	return o
}

// storagePreview works out a vendor's storage for a period without billing it.
func (h *Handler) storagePreview(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	branch, vendor, from, to, f := storageArgs(qs.Get("branch"), qs.Get("customer"), qs.Get("from"), qs.Get("to"))
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out storageOut
	err := h.tx(q, ResBill, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResBill, authz.View, branch) {
			return errNoAccess
		}
		c, err := calcStorage(q, tx, branch, vendor, from, to)
		if err != nil {
			return err
		}
		out = c.out(from, to)
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// billStorage posts a vendor's storage for a period as a GST sales invoice.
func (h *Handler) billStorage(w http.ResponseWriter, r *http.Request) {
	var in struct{ BranchID, CustomerID, From, To string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	branch, vendor, from, to, f := storageArgs(in.BranchID, in.CustomerID, in.From, in.To)
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out storageOut
	err := h.tx(q, ResBill, authz.Approve, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResBill, authz.Approve, branch) {
			return errNoAccess
		}
		// One storage bill at a time per vendor and branch, so two cannot cover the same days.
		// The same lock every custody change of the vendor takes, so the bill and the stock statement agree.
		if err := custodyLock(q, tx, branch, vendor); err != nil {
			return err
		}
		var overlap *string
		if err := tx.QueryRow(q.ctx, `SELECT to_char(period_from, 'DD/MM/YYYY') || ' to ' || to_char(period_to, 'DD/MM/YYYY') FROM handling_storage_bills
			WHERE branch_id = $1 AND customer_id = $2 AND period_from <= $4 AND $3 <= period_to LIMIT 1`, branch, vendor, from, to).Scan(&overlap); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if overlap != nil {
			return fieldErrors{"from": "Storage from " + *overlap + " is billed already; start after it."}
		}
		c, err := calcStorage(q, tx, branch, vendor, from, to)
		if err != nil {
			return err
		}
		if c.amount <= 0 {
			return fieldErrors{"from": "The vendor held nothing in custody in these days."}
		}
		id := uuid.New()
		period := from.Format("02/01/2006") + " to " + to.Format("02/01/2006")
		day := istDate(time.Now())
		l := c.last()
		ref := "Storage " + period
		if l.wo != nil {
			ref += ", WO " + *l.wo
		}
		// A line a contract: each stretch at the rate in force then.
		var bill []billLine
		var parts []string
		for _, p := range c.parts {
			name := p.name
			if len(c.parts) > 1 {
				name += " (" + p.from.Format("02/01/2006") + " to " + p.to.Format("02/01/2006") + ")"
			}
			bill = append(bill, billLine{Kind: "storage", Service: name, Basis: p.basis, Quantity: q3(p.qty), Rate: tax.Money(p.rate), Amount: tax.Money(p.amount), Exempt: p.exempt, svc: p.service, rate: p.rate})
			parts = append(parts, fmt.Sprintf("%s to %s: %s tonne-days at Rs %s (%s)", p.from.Format("02/01/2006"), p.to.Format("02/01/2006"), q3(p.mtDays), tax.Money(p.rate), p.code))
		}
		notes := fmt.Sprintf("Storage of goods held in custody, %s: %s tonne-days", period, q3(c.mtDays))
		if len(c.parts) > 1 {
			notes += " (" + strings.Join(parts, "; ") + ")"
		}
		inv, num, total, err := postJobInvoice(q, tx, jobInvoice{job: id, part: "storage", branch: branch, contract: l.contract, customer: vendor, day: day,
			reference: ref, notes: notes + exemptNote(bill), bill: bill})
		if err != nil {
			return postErr(err)
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_storage_bills (id, company_id, branch_id, customer_id, contract_id, period_from, period_to, mt_days, amount, invoice_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10, $11)`, id, q.company, branch, vendor, l.contract, from, to, q3(c.mtDays), tax.Money(c.amount), inv, q.p.UserID); err != nil {
			return err
		}
		out = c.out(from, to)
		out.ID, out.InvoiceID, out.InvoiceNo, out.Total = &id, &inv, num, total
		q.audit(tx, "storage_billed", "handling_storage_bill", id.String(), map[string]any{"vendor": vendor, "from": out.PeriodFrom, "to": out.PeriodTo, "invoice": num, "amount": out.Amount})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// storageBills lists the storage bills of a branch, newest first.
func (h *Handler) storageBills(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		ID        uuid.UUID `json:"id"`
		Vendor    string    `json:"vendor"`
		From      string    `json:"from"`
		To        string    `json:"to"`
		MTDays    string    `json:"mtDays"`
		Amount    string    `json:"amount"`
		InvoiceID uuid.UUID `json:"invoiceId"`
		InvoiceNo *string   `json:"invoiceNo"`
		Total     string    `json:"total"`
	}
	q := begin(r)
	var out []row
	err = h.tx(q, ResBill, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResBill, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT b.id, cu.name, b.period_from::text, b.period_to::text, trim_scale(b.mt_days)::text, b.amount::text, b.invoice_id, i.invoice_no, i.total::text
			FROM handling_storage_bills b JOIN customers cu ON cu.id = b.customer_id JOIN sales_invoices i ON i.id = b.invoice_id
			WHERE b.branch_id = $1 ORDER BY b.period_to DESC, cu.name`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Vendor, &x.From, &x.To, &x.MTDays, &x.Amount, &x.InvoiceID, &x.InvoiceNo, &x.Total)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []row{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bills": out})
}

// storageDue lists every stretch of storage not yet billed, for each vendor with goods in custody at
// a branch: from its first goods in to today, less the periods its storage bills cover, so an earlier
// gap shows even when a later period was billed first. Each stretch is priced day by day at the
// contract rate then in force; bills already made are not touched.
func (h *Handler) storageDue(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		CustomerID uuid.UUID `json:"customerId"`
		Vendor     string    `json:"vendor"`
		BilledUpto *string   `json:"billedUpto"` // the latest storage bill's last day
		From       string    `json:"from"`
		To         string    `json:"to"`
		MTDays     string    `json:"mtDays"`
		Amount     *string   `json:"amount"` // nil: see note
		Note       string    `json:"note,omitempty"`
		Parts      []partOut `json:"parts"`
	}
	out := []row{}
	err = h.tx(q, ResBill, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResBill, authz.View, branch) {
			return errNoAccess
		}
		type vendor struct {
			id    uuid.UUID
			name  string
			first time.Time
		}
		rows, err := tx.Query(q.ctx, `WITH `+custodyMovesCTE+`
			SELECT cm.customer_id, cu.name, min(cm.d) FROM cm JOIN customers cu ON cu.id = cm.customer_id GROUP BY cm.customer_id, cu.name ORDER BY cu.name`, branch)
		if err != nil {
			return err
		}
		vs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (vendor, error) {
			var v vendor
			return v, r.Scan(&v.id, &v.name, &v.first)
		})
		if err != nil {
			return err
		}
		today := istDate(time.Now())
		for _, v := range vs {
			type period struct{ from, to time.Time }
			brows, err := tx.Query(q.ctx, `SELECT period_from, period_to FROM handling_storage_bills WHERE branch_id = $1 AND customer_id = $2 ORDER BY period_from`, branch, v.id)
			if err != nil {
				return err
			}
			billed, err := pgx.CollectRows(brows, func(r pgx.CollectableRow) (period, error) {
				var p period
				return p, r.Scan(&p.from, &p.to)
			})
			if err != nil {
				return err
			}
			var upto *string
			if n := len(billed); n > 0 {
				last := billed[0].to
				for _, b := range billed {
					if b.to.After(last) {
						last = b.to
					}
				}
				u := last.Format("2006-01-02")
				upto = &u
			}
			// The unbilled stretches between the first goods in and today.
			var gaps []period
			cur := v.first
			for _, b := range billed {
				if b.from.After(cur) {
					gaps = append(gaps, period{cur, minDate(b.from.AddDate(0, 0, -1), today)})
				}
				if next := b.to.AddDate(0, 0, 1); next.After(cur) {
					cur = next
				}
			}
			if !cur.After(today) {
				gaps = append(gaps, period{cur, today})
			}
			for _, g := range gaps {
				if g.to.Before(g.from) {
					continue
				}
				x := row{CustomerID: v.id, Vendor: v.name, BilledUpto: upto, From: g.from.Format("2006-01-02"), To: g.to.Format("2006-01-02"), Parts: []partOut{}}
				c, err := calcStorage(q, tx, branch, v.id, g.from, g.to)
				var fe fieldErrors
				switch {
				case errors.As(err, &fe):
					for _, m := range fe {
						x.Note = m
					}
					var n int64
					if err := tx.QueryRow(q.ctx, storageMTDaysSQL, branch, v.id, g.from, g.to).Scan(&n); err != nil {
						return err
					}
					x.MTDays = q3(n)
				case err != nil:
					return err
				default:
					x.MTDays = q3(c.mtDays)
					a := tax.Money(c.amount)
					x.Amount = &a
					x.Parts = c.out(g.from, g.to).Parts
				}
				if x.MTDays != "0.000" {
					out = append(out, x)
				}
			}
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"due": out})
}

func minDate(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
