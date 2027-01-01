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

// statement is a credit customer's fuel statement for a period (a fortnight, a month): every credit
// slip billed to it in closed shifts, with its invoice and what is still owed on it, and the totals.
// It is what the pump sends the fleet owner with its periodic bill; each slip is already its own
// approved invoice, so the statement lists them rather than billing them again.
func (h *Handler) statement(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	f := fieldErrors{}
	cust, err := uuid.Parse(v.Get("customer"))
	if err != nil {
		f["customer"] = "Choose a customer."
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
		Day       string  `json:"day"`
		Branch    string  `json:"branch"`
		SlipNo    string  `json:"slipNo"`
		Vehicle   string  `json:"vehicle"`
		Product   string  `json:"product"`
		Litres    string  `json:"litres"`
		Rate      string  `json:"rate"`
		Charge    string  `json:"charge"`
		Amount    string  `json:"amount"`
		InvoiceNo *string `json:"invoiceNo"`
		Due       string  `json:"due"` // still owed on the invoice
	}
	type product struct {
		Product string `json:"product"`
		Litres  string `json:"litres"`
		Amount  string `json:"amount"`
	}
	out := struct {
		Customer string    `json:"customer"`
		GSTIN    *string   `json:"gstin"`
		Rows     []row     `json:"rows"`
		Products []product `json:"products"`
		Total    string    `json:"total"`
		Due      string    `json:"due"`
		// Slips of shifts needing recovery are left out: their invoices are not posted (FPR-12).
		RecoveryNote string `json:"recoveryNote,omitempty"`
	}{Rows: []row{}, Products: []product{}}
	q := begin(r)
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT name, gstin FROM customers WHERE id = $1 AND company_id = $2`, cust, q.company).Scan(&out.Customer, &out.GSTIN); err != nil {
			return err
		}
		rec, err := recoveryShifts(q, tx, uuid.Nil, from, to)
		if err != nil {
			return err
		}
		out.RecoveryNote = recoveryNote(rec)
		rows, err := tx.Query(q.ctx, `
			SELECT d.day::text, b.name, s.slip_no, s.vehicle, it.name, trim_scale(s.litres)::text, s.rate::text, s.charge::text, (s.amount * 100)::bigint,
			       i.invoice_no, (COALESCE(i.total - i.amount_paid - i.amount_credited, s.amount) * 100)::bigint, (s.litres * 1000)::bigint
			  FROM pump_credit_slips s JOIN pump_shifts sh ON sh.id = s.shift_id JOIN pump_days d ON d.id = sh.day_id
			  JOIN branches b ON b.id = s.branch_id JOIN items it ON it.id = s.item_id
			  LEFT JOIN sales_invoices i ON i.id = s.invoice_id AND i.status = 'posted'
			 WHERE s.customer_id = $1 AND sh.status IN ('closed', 'correction') AND d.day BETWEEN $2 AND $3 AND sh.id <> ALL ($4::uuid[])
			 ORDER BY d.day, sh.shift_no, s.slip_no`, cust, from, to, recoveryIDs(rec))
		if err != nil {
			return err
		}
		defer rows.Close()
		type acc struct{ litres, amount int64 }
		per := map[string]*acc{}
		var names []string
		var total, due int64
		for rows.Next() {
			var x row
			var amount, owed, litres int64
			if err := rows.Scan(&x.Day, &x.Branch, &x.SlipNo, &x.Vehicle, &x.Product, &x.Litres, &x.Rate, &x.Charge, &amount, &x.InvoiceNo, &owed, &litres); err != nil {
				return err
			}
			x.Amount, x.Due = tax.Money(amount), tax.Money(owed)
			out.Rows = append(out.Rows, x)
			if per[x.Product] == nil {
				per[x.Product] = &acc{}
				names = append(names, x.Product)
			}
			per[x.Product].litres += litres
			per[x.Product].amount += amount
			total += amount
			due += owed
		}
		for _, n := range names {
			out.Products = append(out.Products, product{Product: n, Litres: tax.FormatFixed(per[n].litres, tax.ScaleQty), Amount: tax.Money(per[n].amount)})
		}
		out.Total, out.Due = tax.Money(total), tax.Money(due)
		return rows.Err()
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if wantsFile(r) {
		rows := [][]string{{"Statement for", out.Customer}, {"From", v.Get("from"), "To", v.Get("to")},
			{"Day", "Branch", "Slip", "Vehicle", "Product", "Litres", "Rate", "Delivery charge", "Amount", "Invoice", "Due"}}
		for _, x := range out.Rows {
			rows = append(rows, []string{x.Day, x.Branch, x.SlipNo, x.Vehicle, x.Product, x.Litres, x.Rate, x.Charge, x.Amount, orDash(x.InvoiceNo), x.Due})
		}
		rows = append(rows, []string{"Total", "", "", "", "", "", "", "", out.Total, "", out.Due})
		sendCSV(w, "statement-"+v.Get("from")+"-to-"+v.Get("to")+".csv", rows)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
