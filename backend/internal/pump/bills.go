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
		WaterMM    *string   `json:"waterMm"` // water found at the bottom
	}
	q := begin(r)
	out := []dip{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT d.id, t.code, i.name, d.measured_at, trim_scale(d.measured)::text, trim_scale(d.book)::text, ((d.measured - d.book) * 1000)::bigint,
			       d.status, d.reason, mu.full_name, cu.full_name, sd.doc_no, trim_scale(d.water_mm)::text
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
			err := r.Scan(&x.ID, &x.Tank, &x.Item, &x.MeasuredAt, &x.Measured, &x.Book, &diff, &x.Status, &x.Reason, &x.MeasuredBy, &x.CheckedBy, &x.Adjustment, &x.WaterMM)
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
		// Shifts needing recovery in the dates, left out of the rows and totals (FPR-12).
		Recovery     []recoveryRow `json:"recovery"`
		RecoveryNote string        `json:"recoveryNote,omitempty"`
	}{Rows: []row{}, Totals: []total{}}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rec, err := recoveryShifts(q, tx, branch, from, to)
		if err != nil {
			return err
		}
		out.Recovery, out.RecoveryNote = rec, recoveryNote(rec)
		rows, err := tx.Query(q.ctx, `
			WITH sold AS (
			  SELECT d.day, s.shift_no, COALESCE(r.operator, '') AS salesman, i.name AS product, n.code AS nozzle,
			         r.closing - r.opening + r.jump - r.testing AS litres,
			         (SELECT pr.rate FROM pump_rates pr WHERE pr.branch_id = s.branch_id AND pr.item_id = r.item_id AND pr.effective_from <= s.opened_at
			           ORDER BY pr.effective_from DESC LIMIT 1) AS rate,
			         -- a rate change inside the shift: the litres after its reading take the new rate
			         (SELECT COALESCE(sum((r.closing - rr.reading) * (pr.rate - (SELECT p0.rate FROM pump_rates p0 WHERE p0.branch_id = pr.branch_id AND p0.item_id = pr.item_id
			                   AND p0.effective_from < pr.effective_from ORDER BY p0.effective_from DESC LIMIT 1))), 0)
			            FROM pump_rate_readings rr JOIN pump_rates pr ON pr.id = rr.rate_id WHERE rr.shift_id = r.shift_id AND rr.nozzle_id = r.nozzle_id) AS extra
			    FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id JOIN pump_days d ON d.id = s.day_id
			    JOIN pump_nozzles n ON n.id = r.nozzle_id JOIN items i ON i.id = r.item_id
			   WHERE s.branch_id = $1 AND s.status IN ('closed', 'correction') AND d.day BETWEEN $2 AND $3 AND s.id <> ALL ($4::uuid[]))
			SELECT day::text, shift_no, salesman, product, string_agg(nozzle, ', ' ORDER BY nozzle), trim_scale(sum(litres))::text,
			       (round(sum(litres * COALESCE(rate, 0) + extra), 2) * 100)::bigint
			  FROM sold GROUP BY day, shift_no, salesman, product ORDER BY day, shift_no, salesman, product`, branch, from, to, recoveryIDs(rec))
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

// cashRef is who or what a cash line is for.
type cashRef struct{ customer, employee, account *uuid.UUID }

// cashLineRef checks who or what a cash line names for its kind and answers a message for the person
// when it does not fit: a collection names an active customer, an employee payment or a shortage an
// employee of the company still working on the day, an expense or a return an active account that is
// not a party or cash account, and a transfer out a cash or bank account other than the branch's
// cash account.
func cashLineRef(q *req, tx pgx.Tx, branch uuid.UUID, day time.Time, kind, customer, employee, account string) (cashRef, string, error) {
	var r cashRef
	parse := func(v string) *uuid.UUID {
		id, err := uuid.Parse(v)
		if err != nil {
			return nil
		}
		return &id
	}
	switch kind {
	case "collection":
		if r.customer = parse(customer); r.customer == nil {
			return r, "Choose the customer who paid.", nil
		}
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT is_active FROM customers WHERE id = $1 AND company_id = $2`, *r.customer, q.company).Scan(&active); err != nil || !active {
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return r, "", err
			}
			return r, "Choose an active customer of this company.", nil
		}
	case "employee_payment", "shortage":
		if r.employee = parse(employee); r.employee == nil {
			return r, "Choose the employee.", nil
		}
		var working bool
		err := tx.QueryRow(q.ctx, `SELECT joining_date <= $3 AND (leaving_date IS NULL OR leaving_date >= $3) FROM employees WHERE id = $1 AND company_id = $2`,
			*r.employee, q.company, day).Scan(&working)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !working {
			return r, "Choose an employee of this company working on the pump day.", nil
		}
		if err != nil {
			return r, "", err
		}
	case "expense", "return", "transfer_out", "excess":
		if r.account = parse(account); r.account == nil {
			return r, "Choose the account it goes to.", nil
		}
		var group, name string
		var key *string
		var active bool
		var owner *uuid.UUID
		err := tx.QueryRow(q.ctx, `SELECT group_code, code || ' ' || name, system_key, is_active, owner_branch_id FROM accounts WHERE id = $1 AND company_id = $2`,
			*r.account, q.company).Scan(&group, &name, &key, &active, &owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return r, "Choose an account from this company's chart.", nil
		}
		if err != nil {
			return r, "", err
		}
		var cash *uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT cash_account_id FROM pump_branches WHERE branch_id = $1`, branch).Scan(&cash); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return r, "", err
		}
		switch {
		case !active:
			return r, name + " is closed.", nil
		case cash != nil && *cash == *r.account:
			return r, name + " is the drawer's own cash account.", nil
		case key != nil && (*key == "receivables" || *key == "payables"):
			return r, name + " needs a party; enter a collection or a payment instead.", nil
		case kind == "transfer_out" && group != "cash_bank":
			return r, "A transfer out goes to a cash or bank account.", nil
		case kind == "excess" && group != "other_income":
			return r, "Cash over goes to an income account, such as cash excess.", nil
		case kind != "transfer_out" && group == "cash_bank":
			return r, name + " is a cash or bank account; enter a transfer out instead.", nil
		case owner != nil && *owner != branch:
			return r, name + " belongs to another branch.", nil
		}
	default:
		return r, "Choose collection, expense, employee payment, return, transfer out, shortage or cash over.", nil
	}
	return r, "", nil
}

// cashOptions lists who and what a shift's cash lines may name: the company's employees working on
// the pump day at its branch first, its active customers, and its accounts that a line may go to.
func (h *Handler) cashOptions(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	type option struct {
		ID    uuid.UUID `json:"id"`
		Name  string    `json:"name"`
		Group string    `json:"group,omitempty"`
	}
	out := map[string][]option{"employees": {}, "customers": {}, "accounts": {}, "suppliers": {}}
	q := begin(r)
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var day time.Time
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, d.day FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id = $1`, id).Scan(&branch, &day); err != nil {
			return err
		}
		lists := map[string]string{
			"employees": `SELECT id, code || ' ' || name, '' FROM employees WHERE company_id = $1 AND joining_date <= $3 AND (leaving_date IS NULL OR leaving_date >= $3)
				ORDER BY branch_id <> $2, name LIMIT 500`,
			"customers": `SELECT id, code || ' ' || name, '' FROM customers WHERE company_id = $1 AND is_active AND ($2::uuid IS NOT NULL OR $3::date IS NOT NULL)
				ORDER BY name LIMIT 500`,
			"suppliers": `SELECT id, code || ' ' || name, '' FROM suppliers WHERE company_id = $1 AND is_active AND ($2::uuid IS NOT NULL OR $3::date IS NOT NULL)
				ORDER BY name LIMIT 500`,
			"accounts": `SELECT id, code || ' ' || name, group_code FROM accounts WHERE company_id = $1 AND is_active
				AND COALESCE(system_key, '') NOT IN ('receivables', 'payables') AND (owner_branch_id IS NULL OR owner_branch_id = $2) AND $3::date IS NOT NULL
				ORDER BY code LIMIT 500`,
		}
		for k, sql := range lists {
			rows, err := tx.Query(q.ctx, sql, q.company, branch, day)
			if err != nil {
				return err
			}
			list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (option, error) {
				var x option
				return x, r.Scan(&x.ID, &x.Name, &x.Group)
			})
			if err != nil {
				return err
			}
			out[k] = append(out[k], list...)
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// shortages lists the cash shortages charged to salesmen in closed shifts of the branch in the dates,
// with each employee's total; they are owed under Salary advances until payroll recovers them.
func (h *Handler) shortages(w http.ResponseWriter, r *http.Request) {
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
		Employee string `json:"employee"`
		Amount   string `json:"amount"`
		Note     string `json:"note"`
	}
	type total struct {
		Employee string `json:"employee"`
		Amount   string `json:"amount"`
	}
	out := struct {
		Rows   []row   `json:"rows"`
		Totals []total `json:"totals"`
		// Shifts needing recovery in the dates, left out of the rows and totals (FPR-12).
		Recovery     []recoveryRow `json:"recovery"`
		RecoveryNote string        `json:"recoveryNote,omitempty"`
	}{Rows: []row{}, Totals: []total{}}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rec, err := recoveryShifts(q, tx, branch, from, to)
		if err != nil {
			return err
		}
		out.Recovery, out.RecoveryNote = rec, recoveryNote(rec)
		rows, err := tx.Query(q.ctx, `
			SELECT * FROM (
			SELECT d.day::text AS day, s.shift_no, e.code || ' ' || e.name AS employee, (l.amount * 100)::bigint, l.note
			  FROM pump_cash_lines l JOIN pump_shifts s ON s.id = l.shift_id JOIN pump_days d ON d.id = s.day_id JOIN employees e ON e.id = l.employee_id
			 WHERE l.kind = 'shortage' AND s.status IN ('closed', 'correction') AND s.branch_id = $1 AND d.day BETWEEN $2 AND $3 AND s.id <> ALL ($4::uuid[])
			UNION ALL
			-- a handover shortage another manager resolved as recovered from the employee (schema 2)
			SELECT d.day::text, s.shift_no, e.code || ' ' || e.name, (-h.difference * 100)::bigint, 'Handover: ' || h.resolution_note
			  FROM pump_cash_handovers h JOIN pump_shifts s ON s.id = h.shift_id JOIN pump_days d ON d.id = s.day_id JOIN employees e ON e.id = h.responsible_employee_id
			 WHERE h.resolution = 'recover' AND s.status IN ('closed', 'correction') AND s.branch_id = $1 AND d.day BETWEEN $2 AND $3 AND s.id <> ALL ($4::uuid[])) x
			 ORDER BY 1, 2, 3`, branch, from, to, recoveryIDs(rec))
		if err != nil {
			return err
		}
		per := map[string]int64{}
		var names []string
		for rows.Next() {
			var x row
			var amount int64
			if err := rows.Scan(&x.Day, &x.Shift, &x.Employee, &amount, &x.Note); err != nil {
				rows.Close()
				return err
			}
			x.Amount = tax.Money(amount)
			out.Rows = append(out.Rows, x)
			if _, seen := per[x.Employee]; !seen {
				names = append(names, x.Employee)
			}
			per[x.Employee] += amount
		}
		rows.Close()
		for _, n := range names {
			out.Totals = append(out.Totals, total{Employee: n, Amount: tax.Money(per[n])})
		}
		return rows.Err()
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
