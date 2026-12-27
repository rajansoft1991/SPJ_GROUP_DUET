package pump

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// countBill counts one approved sales invoice line toward a shift. The line must be a product of
// the shift, on an approved invoice of the branch dated the pump day, and not counted by any other
// shift; nor may it be a summary sale the pump posted itself. It answers a message for the person
// when the line cannot be counted.
func countBill(q *req, tx pgx.Tx, shift, branch uuid.UUID, day time.Time, items map[uuid.UUID]bool, invoice uuid.UUID, lineNo int) (string, error) {
	var b struct {
		branch, item *uuid.UUID
		status       string
		no           *string
		date         time.Time
		litres       int64
	}
	err := tx.QueryRow(q.ctx, `SELECT i.branch_id, i.status, i.invoice_no, i.invoice_date, l.item_id, (l.quantity * 1000)::bigint
		FROM sales_invoices i JOIN sales_invoice_lines l ON l.invoice_id = i.id WHERE i.id = $1 AND l.line_no = $2`, invoice, lineNo).
		Scan(&b.branch, &b.status, &b.no, &b.date, &b.item, &b.litres)
	if errors.Is(err, pgx.ErrNoRows) {
		return "Choose an approved sales invoice line.", nil
	}
	if err != nil {
		return "", err
	}
	switch {
	case b.status != "posted" || b.no == nil:
		return "Only an approved invoice counts toward a shift.", nil
	case *b.branch != branch:
		return fmt.Sprintf("Invoice %s is from another branch.", *b.no), nil
	case !b.date.Equal(day):
		return fmt.Sprintf("Invoice %s is dated %s, not the pump day.", *b.no, b.date.Format("02 Jan 2006")), nil
	case b.item == nil || !items[*b.item]:
		return fmt.Sprintf("Line %d of invoice %s is not a product of this shift.", lineNo, *b.no), nil
	case b.litres <= 0:
		return fmt.Sprintf("Line %d of invoice %s has no litres.", lineNo, *b.no), nil
	}
	var own bool
	if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_resolutions WHERE invoice_id = $1)`, invoice).Scan(&own); err != nil {
		return "", err
	}
	if own {
		return fmt.Sprintf("Invoice %s is a summary sale of a shift; it is already counted there.", *b.no), nil
	}
	var other *int
	if err := tx.QueryRow(q.ctx, `SELECT s.shift_no FROM pump_shift_bills x JOIN pump_shifts s ON s.id = x.shift_id
		WHERE x.invoice_id = $1 AND x.line_no = $2 AND x.shift_id <> $3`, invoice, lineNo, shift).Scan(&other); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if other != nil {
		return fmt.Sprintf("Line %d of invoice %s is already counted in shift %d.", lineNo, *b.no, *other), nil
	}
	if _, err := tx.Exec(q.ctx, `SAVEPOINT pump_bill`); err != nil {
		return "", err
	}
	_, err = tx.Exec(q.ctx, `INSERT INTO pump_shift_bills (company_id, shift_id, invoice_id, line_no, item_id, doc_ref, litres)
		VALUES ($1, $2, $3, $4, $5, $6, $7::numeric / 1000)`, q.company, shift, invoice, lineNo, *b.item, *b.no, b.litres)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		if _, err := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT pump_bill`); err != nil {
			return "", err
		}
		return fmt.Sprintf("Line %d of invoice %s is given twice or already counted.", lineNo, *b.no), nil
	}
	return "", err
}

// billLines lists the approved invoice lines of the shift's products at its branch on the pump
// day, each with the shift that counted it, if any; the shift screen picks its bills from these.
func (h *Handler) billLines(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	type line struct {
		InvoiceID uuid.UUID `json:"invoiceId"`
		LineNo    int       `json:"lineNo"`
		InvoiceNo string    `json:"invoiceNo"`
		Customer  string    `json:"customer"`
		ItemID    uuid.UUID `json:"itemId"`
		Item      string    `json:"item"`
		Litres    string    `json:"litres"`
		CountedBy *int      `json:"countedInShift"`
		ThisShift bool      `json:"thisShift"`
	}
	q := begin(r)
	out := []line{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var day time.Time
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, d.day FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id = $1`, id).Scan(&branch, &day); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT i.id, l.line_no, i.invoice_no, COALESCE(i.customer->>'name', ''), l.item_id, it.name, trim_scale(l.quantity)::text,
			       s.shift_no, x.shift_id = $3
			  FROM sales_invoices i
			  JOIN sales_invoice_lines l ON l.invoice_id = i.id
			  JOIN items it ON it.id = l.item_id
			  LEFT JOIN pump_shift_bills x ON x.invoice_id = i.id AND x.line_no = l.line_no
			  LEFT JOIN pump_shifts s ON s.id = x.shift_id
			 WHERE i.branch_id = $1 AND i.invoice_date = $2 AND i.status = 'posted'
			   AND l.item_id IN (SELECT r.item_id FROM pump_readings r WHERE r.shift_id = $3)
			   AND NOT EXISTS (SELECT 1 FROM pump_resolutions pr WHERE pr.invoice_id = i.id)
			 ORDER BY i.invoice_no, l.line_no`, branch, day, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (line, error) {
			var x line
			var mine *bool
			err := r.Scan(&x.InvoiceID, &x.LineNo, &x.InvoiceNo, &x.Customer, &x.ItemID, &x.Item, &x.Litres, &x.CountedBy, &mine)
			x.ThisShift = mine != nil && *mine
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// listDips lists a branch's tank dips, newest first, with the stock adjustment an approved one posted.
func (h *Handler) listDips(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type dip struct {
		ID         uuid.UUID `json:"id"`
		Tank       string    `json:"tank"`
		Item       string    `json:"item"`
		MeasuredAt time.Time `json:"measuredAt"`
		Measured   string    `json:"measured"`
		Book       string    `json:"book"`
		Difference string    `json:"difference"`
		Status     string    `json:"status"`
		Reason     *string   `json:"reason"`
		MeasuredBy *string   `json:"measuredBy"`
		CheckedBy  *string   `json:"checkedBy"`
		Adjustment *string   `json:"adjustmentNo"`
	}
	q := begin(r)
	out := []dip{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT d.id, t.code, i.name, d.measured_at, trim_scale(d.measured)::text, trim_scale(d.book)::text, ((d.measured - d.book) * 1000)::bigint,
			       d.status, d.reason, mu.full_name, cu.full_name, sd.doc_no
			  FROM pump_dips d JOIN pump_tanks t ON t.id = d.tank_id JOIN items i ON i.id = t.item_id
			  LEFT JOIN users mu ON mu.id = d.measured_by LEFT JOIN users cu ON cu.id = d.checked_by
			  LEFT JOIN stock_docs sd ON sd.id = d.adjustment_id
			 WHERE t.branch_id = $1 ORDER BY d.measured_at DESC LIMIT 200`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (dip, error) {
			var x dip
			var diff int64
			err := r.Scan(&x.ID, &x.Tank, &x.Item, &x.MeasuredAt, &x.Measured, &x.Book, &diff, &x.Status, &x.Reason, &x.MeasuredBy, &x.CheckedBy, &x.Adjustment)
			x.Difference = signed(diff)
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// salesmen is the Salesman Wise drill-down of the register: for each closed shift of the branch in
// the dates, the litres each salesman sold through his nozzles by product, and their value at the
// pump rate the shift opened at.
func (h *Handler) salesmen(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	branch, err := uuid.Parse(v.Get("branch"))
	f := fieldErrors{}
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.After(tax.Today()) || to.Sub(from) > 366*24*time.Hour {
		f["to"] = "Choose dates up to today, at most a year apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		Day      string `json:"day"`
		Shift    int    `json:"shift"`
		Salesman string `json:"salesman"`
		Product  string `json:"product"`
		Nozzles  string `json:"nozzles"`
		Litres   string `json:"litres"`
		Value    string `json:"value"`
	}
	type total struct {
		Salesman string `json:"salesman"`
		Litres   string `json:"litres"`
		Value    string `json:"value"`
	}
	out := struct {
		Rows   []row   `json:"rows"`
		Totals []total `json:"totals"`
	}{Rows: []row{}, Totals: []total{}}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			WITH sold AS (
			  SELECT d.day, s.shift_no, COALESCE(r.operator, '') AS salesman, i.name AS product, n.code AS nozzle,
			         r.closing - r.opening - r.testing AS litres,
			         (SELECT pr.rate FROM pump_rates pr WHERE pr.branch_id = s.branch_id AND pr.item_id = r.item_id AND pr.effective_from <= s.opened_at
			           ORDER BY pr.effective_from DESC LIMIT 1) AS rate
			    FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id JOIN pump_days d ON d.id = s.day_id
			    JOIN pump_nozzles n ON n.id = r.nozzle_id JOIN items i ON i.id = r.item_id
			   WHERE s.branch_id = $1 AND s.status = 'closed' AND d.day BETWEEN $2 AND $3)
			SELECT day::text, shift_no, salesman, product, string_agg(nozzle, ', ' ORDER BY nozzle), trim_scale(sum(litres))::text,
			       (round(sum(litres * COALESCE(rate, 0)), 2) * 100)::bigint
			  FROM sold GROUP BY day, shift_no, salesman, product ORDER BY day, shift_no, salesman, product`, branch, from, to)
		if err != nil {
			return err
		}
		per := map[string][2]int64{}
		var names []string
		for rows.Next() {
			var x row
			var value int64
			if err := rows.Scan(&x.Day, &x.Shift, &x.Salesman, &x.Product, &x.Nozzles, &x.Litres, &value); err != nil {
				rows.Close()
				return err
			}
			x.Value = tax.Money(value)
			out.Rows = append(out.Rows, x)
			l, _ := tax.ParseFixed(x.Litres, tax.ScaleQty)
			t, seen := per[x.Salesman]
			if !seen {
				names = append(names, x.Salesman)
			}
			per[x.Salesman] = [2]int64{t[0] + l, t[1] + value}
		}
		rows.Close()
		for _, n := range names {
			out.Totals = append(out.Totals, total{Salesman: n, Litres: tax.FormatFixed(per[n][0], tax.ScaleQty), Value: tax.Money(per[n][1])})
		}
		return rows.Err()
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
