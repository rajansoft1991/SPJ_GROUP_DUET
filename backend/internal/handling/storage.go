package handling

import (
	"errors"
	"fmt"
	"net/http"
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

type storageCalc struct {
	contract   uuid.UUID
	service    uuid.UUID
	name       string
	basis      string
	rate       int64
	mtDays     int64 // x1000
	qty        int64 // what the bill counts (x1000): tonne-days, or tonne-months
	amount     int64 // paise
	vendorName string
}

func calcStorage(q *req, tx pgx.Tx, branch, vendor uuid.UUID, from, to time.Time) (*storageCalc, error) {
	c := &storageCalc{}
	var since time.Time
	err := tx.QueryRow(q.ctx, `SELECT hc.id, s.id, s.name, r.basis, (r.client_rate * 100)::bigint, cu.name, hc.valid_from
		FROM handling_contracts hc JOIN handling_contract_rates r ON r.contract_id = hc.id JOIN handling_services s ON s.id = r.service_id AND s.kind = 'storage'
		JOIN customers cu ON cu.id = hc.customer_id
		WHERE hc.branch_id = $1 AND hc.customer_id = $2 AND hc.is_active AND hc.valid_from <= $3 AND (hc.valid_to IS NULL OR hc.valid_to >= $3)
		ORDER BY hc.valid_from DESC LIMIT 1`, branch, vendor, to).Scan(&c.contract, &c.service, &c.name, &c.basis, &c.rate, &c.vendorName, &since)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fieldErrors{"customerId": "The vendor's contract at this branch has no storage rate for these dates; add one first."}
	}
	if err != nil {
		return nil, err
	}
	// One bill, one rate: a period that crosses the start of the contract now in force is billed in two parts.
	if since.After(from) {
		return nil, fieldErrors{"from": "The storage rate in force starts on " + since.Format("02/01/2006") + ": bill the days up to " +
			since.AddDate(0, 0, -1).Format("02/01/2006") + " separately, under the contract then in force, and from " + since.Format("02/01/2006") + " on its own."}
	}
	if err := tx.QueryRow(q.ctx, storageMTDaysSQL, branch, vendor, from, to).Scan(&c.mtDays); err != nil {
		return nil, err
	}
	c.qty = c.mtDays
	if c.basis == "MTMONTH" {
		c.qty = tax.MulDiv(c.mtDays, 1, 1, 30)
	}
	c.amount = tax.MulDiv(c.qty, c.rate, 1, 1000)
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
		out = storageOut{Vendor: c.vendorName, Service: c.name, Basis: c.basis, MTDays: q3(c.mtDays), Quantity: q3(c.qty), Rate: tax.Money(c.rate), Amount: tax.Money(c.amount),
			PeriodFrom: from.Format("2006-01-02"), PeriodTo: to.Format("2006-01-02")}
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
		var exempt bool
		var wo *string
		if err := tx.QueryRow(q.ctx, `SELECT handling_exempt, work_order_no FROM handling_contracts WHERE id = $1`, c.contract).Scan(&exempt, &wo); err != nil {
			return err
		}
		ref := "Storage " + period
		if wo != nil {
			ref += ", WO " + *wo
		}
		bill := []billLine{{Kind: "storage", Service: c.name, Basis: c.basis, Quantity: q3(c.qty), Rate: tax.Money(c.rate), Amount: tax.Money(c.amount), Exempt: exempt, svc: c.service, rate: c.rate}}
		inv, num, total, err := postJobInvoice(q, tx, jobInvoice{job: id, part: "storage", branch: branch, contract: c.contract, customer: vendor, day: day,
			reference: ref, notes: fmt.Sprintf("Storage of goods held in custody, %s: %s tonne-days", period, q3(c.mtDays)) + exemptNote(bill), bill: bill})
		if err != nil {
			return postErr(err)
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO handling_storage_bills (id, company_id, branch_id, customer_id, contract_id, period_from, period_to, mt_days, amount, invoice_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10, $11)`, id, q.company, branch, vendor, c.contract, from, to, q3(c.mtDays), tax.Money(c.amount), inv, q.p.UserID); err != nil {
			return err
		}
		out = storageOut{ID: &id, Vendor: c.vendorName, Service: c.name, Basis: c.basis, MTDays: q3(c.mtDays), Quantity: q3(c.qty), Rate: tax.Money(c.rate), Amount: tax.Money(c.amount),
			InvoiceID: &inv, InvoiceNo: num, Total: total, PeriodFrom: from.Format("2006-01-02"), PeriodTo: to.Format("2006-01-02")}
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

// storageDue lists, for each vendor with goods in custody at a branch, the storage not yet billed:
// from the day after its last storage bill (or its first goods in) to today, in tonne-days and at its
// contract's rate, so no month's storage is forgotten.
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
		BilledUpto *string   `json:"billedUpto"`
		From       string    `json:"from"`
		To         string    `json:"to"`
		MTDays     string    `json:"mtDays"`
		Amount     *string   `json:"amount"` // nil: see note
		Note       string    `json:"note,omitempty"`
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
			upto  *time.Time
		}
		rows, err := tx.Query(q.ctx, `WITH `+custodyMovesCTE+`
			SELECT cm.customer_id, cu.name, min(cm.d), (SELECT max(period_to) FROM handling_storage_bills b WHERE b.branch_id = $1 AND b.customer_id = cm.customer_id)
			  FROM cm JOIN customers cu ON cu.id = cm.customer_id GROUP BY cm.customer_id, cu.name ORDER BY cu.name`, branch)
		if err != nil {
			return err
		}
		vs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (vendor, error) {
			var v vendor
			return v, r.Scan(&v.id, &v.name, &v.first, &v.upto)
		})
		if err != nil {
			return err
		}
		today := istDate(time.Now())
		for _, v := range vs {
			from := v.first
			if v.upto != nil {
				from = v.upto.AddDate(0, 0, 1)
			}
			if from.After(today) {
				continue
			}
			x := row{CustomerID: v.id, Vendor: v.name, From: from.Format("2006-01-02"), To: today.Format("2006-01-02")}
			if v.upto != nil {
				u := v.upto.Format("2006-01-02")
				x.BilledUpto = &u
			}
			c, err := calcStorage(q, tx, branch, v.id, from, today)
			var fe fieldErrors
			switch {
			case errors.As(err, &fe):
				for _, m := range fe {
					x.Note = m
				}
				var n int64
				if err := tx.QueryRow(q.ctx, storageMTDaysSQL, branch, v.id, from, today).Scan(&n); err != nil {
					return err
				}
				x.MTDays = q3(n)
			case err != nil:
				return err
			default:
				x.MTDays = q3(c.mtDays)
				a := tax.Money(c.amount)
				x.Amount = &a
			}
			if x.MTDays != "0.000" {
				out = append(out, x)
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
