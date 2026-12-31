package pump

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Masters of the Correction Mode rework (Rajan's prompt of 31 Dec 2026): pump staff roles for the
// person categories, expense heads and their particulars, the standard transaction modes, and the
// shared rate and quantity engine of the fuel sale forms.

// personCategories are the party and person categories of the shift forms. Each form allows a subset.
var personCategories = map[string]string{
	"customer": "Credit Customer Party Name", "supplier": "Party (supplier)", "manager": "Day Manager Name", "supervisor": "Supervisor Name",
	"dsm": "DSM Name", "driver": "Driver Name", "employee": "Employee Name", "mode": "Transaction Mode",
}

var staffRoles = map[string]bool{"manager": true, "supervisor": true, "dsm": true, "driver": true}

// listStaffRoles answers GET /pump/staff-roles?branch=: the branch's day managers, supervisors, DSMs
// and drivers.
func (h *Handler) listStaffRoles(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type row struct {
		EmployeeID string `json:"employeeId"`
		Employee   string `json:"employee"`
		Role       string `json:"role"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResShift, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `SELECT r.employee_id::text, e.code || ' ' || e.name, r.role FROM pump_staff_roles r JOIN employees e ON e.id = r.employee_id
			WHERE r.branch_id = $1 ORDER BY r.role, e.name`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.EmployeeID, &x.Employee, &x.Role)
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
	httpx.JSON(w, http.StatusOK, map[string]any{"roles": out})
}

// saveStaffRoles answers PUT /pump/staff-roles?branch=: the whole list of the branch's roles.
func (h *Handler) saveStaffRoles(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	var in struct {
		Roles []struct {
			EmployeeID string `json:"employeeId"`
			Role       string `json:"role"`
		} `json:"roles"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_staff_roles WHERE branch_id = $1`, branch); err != nil {
			return err
		}
		f := fieldErrors{}
		seen := map[string]bool{}
		for i, x := range in.Roles {
			key := fmt.Sprintf("roles.%d", i)
			id, err := uuid.Parse(x.EmployeeID)
			if err != nil || !staffRoles[x.Role] {
				f[key] = "Choose an employee and a role: day manager, supervisor, DSM or driver."
				continue
			}
			if seen[x.EmployeeID+x.Role] {
				continue
			}
			seen[x.EmployeeID+x.Role] = true
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2 AND (leaving_date IS NULL OR leaving_date >= CURRENT_DATE))`, id, q.company).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f[key] = "Choose a working employee of this company."
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_staff_roles (company_id, branch_id, employee_id, role, set_by) VALUES ($1, $2, $3, $4, $5)`, q.company, branch, id, x.Role, q.p.UserID); err != nil {
				return err
			}
		}
		if len(f) > 0 {
			return f
		}
		q.audit(tx, "staff_roles_set", "branch", branch.String(), map[string]any{"roles": len(in.Roles)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type personOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"` // a transaction mode's kind
}

// people answers GET /pump/people?branch=&category=&day=&use=: the records a category's Particular
// lists: credit customers, suppliers, the branch's employees in a staff role, every working employee,
// or (for Apna Card Reconcile, Credit Receipt and Payment Made) the transaction modes that may be used.
func (h *Handler) people(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	cat := r.URL.Query().Get("category")
	if _, ok := personCategories[cat]; err != nil || !ok {
		reply(w, r, fieldErrors{"category": "Choose a category."})
		return
	}
	day := tax.Today()
	if d, err := time.Parse(tax.DateLayout, r.URL.Query().Get("day")); err == nil {
		day = d
	}
	q := begin(r)
	out := []personOption{}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResShift, authz.View, branch) {
			return errNoAccess
		}
		out, err = personOptions(q, tx, branch, cat, day, r.URL.Query().Get("use"))
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"options": out})
}

func personOptions(q *req, tx pgx.Tx, branch uuid.UUID, cat string, day time.Time, use string) ([]personOption, error) {
	var sql string
	args := []any{q.company}
	switch cat {
	case "customer":
		sql = `SELECT id::text, code || ' ' || name, '' FROM customers WHERE company_id = $1 AND is_active ORDER BY name LIMIT 1000`
	case "supplier":
		sql = `SELECT id::text, code || ' ' || name, '' FROM suppliers WHERE company_id = $1 AND is_active ORDER BY name LIMIT 1000`
	case "employee":
		sql = `SELECT id::text, code || ' ' || name, '' FROM employees WHERE company_id = $1 AND joining_date <= $2 AND (leaving_date IS NULL OR leaving_date >= $2) ORDER BY name LIMIT 1000`
		args = append(args, day)
	case "mode":
		// The modes money really moves by: no allocation (those are shown from their own screens).
		sql = `SELECT id::text, name, kind FROM pump_mops WHERE company_id = $1 AND branch_id = $2 AND active AND kind IN ('cash', 'upi', 'card', 'fleet', 'account')`
		args = append(args, branch)
		switch use {
		case "receipt":
			sql += ` AND receipt`
		case "payment":
			sql += ` AND payment`
		}
		sql += ` ORDER BY sort, name`
	default: // a staff role at the branch
		sql = `SELECT e.id::text, e.code || ' ' || e.name, '' FROM pump_staff_roles s JOIN employees e ON e.id = s.employee_id
			WHERE s.company_id = $1 AND s.branch_id = $2 AND s.role = $3 AND e.joining_date <= $4 AND (e.leaving_date IS NULL OR e.leaving_date >= $4) ORDER BY e.name`
		args = append(args, branch, cat, day)
	}
	rows, err := tx.Query(q.ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (personOption, error) {
		var x personOption
		return x, r.Scan(&x.ID, &x.Name, &x.Kind)
	})
	if out == nil {
		out = []personOption{}
	}
	return out, err
}

// person is a party or person a shift line names under its category.
type person struct {
	customer, supplier, employee, mop *uuid.UUID
	name, mopKind                     string
	mopAccount                        *uuid.UUID
}

// pickPerson checks the Particular a line names against its category: it must be one the category's
// list offers on the day.
func pickPerson(q *req, tx pgx.Tx, branch uuid.UUID, cat, id string, day time.Time, use string, allowed ...string) (person, string, error) {
	var p person
	ok := false
	for _, a := range allowed {
		if a == cat {
			ok = true
		}
	}
	if !ok {
		names := []string{}
		for _, a := range allowed {
			names = append(names, personCategories[a])
		}
		return p, "Choose a category: " + strings.Join(names, ", ") + ".", nil
	}
	pid, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return p, "Choose the " + strings.ToLower(personCategories[cat]) + ".", nil
	}
	opts, err := personOptions(q, tx, branch, cat, day, use)
	if err != nil {
		return p, "", err
	}
	for _, o := range opts {
		if o.ID == pid.String() {
			p.name = o.Name
			switch cat {
			case "customer":
				p.customer = &pid
			case "supplier":
				p.supplier = &pid
			case "mode":
				p.mop, p.mopKind = &pid, o.Kind
				if err := tx.QueryRow(q.ctx, `SELECT account_id FROM pump_mops WHERE id = $1`, pid).Scan(&p.mopAccount); err != nil {
					return p, "", err
				}
			default:
				p.employee = &pid
			}
			return p, "", nil
		}
	}
	if cat == "customer" || cat == "supplier" || cat == "employee" || cat == "mode" {
		return p, "Choose an active " + strings.ToLower(personCategories[cat]) + " from the list.", nil
	}
	return p, "Choose a " + strings.ToLower(personCategories[cat]) + " of this branch (set staff roles in Petroleum masters).", nil
}

// ---------- Expense heads and particulars ----------

type expenseItem struct {
	ID         string  `json:"id"`
	Head       string  `json:"head"`
	Particular string  `json:"particular"`
	AccountID  string  `json:"accountId"`
	Account    *string `json:"account"`
	Active     bool    `json:"active"`
}

// listExpenseItems answers GET /pump/expense-items: the company's expense heads and their particulars.
func (h *Handler) listExpenseItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	out := map[string]any{}
	err := h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT x.id::text, x.head, x.particular, x.account_id::text, a.code || ' ' || a.name, x.active FROM pump_expense_items x
			LEFT JOIN accounts a ON a.id = x.account_id ORDER BY lower(x.head), lower(x.particular)`)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (expenseItem, error) {
			var x expenseItem
			return x, r.Scan(&x.ID, &x.Head, &x.Particular, &x.AccountID, &x.Account, &x.Active)
		})
		if err != nil {
			return err
		}
		if items == nil {
			items = []expenseItem{}
		}
		rows, err = tx.Query(q.ctx, `SELECT id::text, code || ' ' || name, '' FROM accounts WHERE company_id = $1 AND is_active AND nature = 'expense' ORDER BY code LIMIT 500`, q.company)
		if err != nil {
			return err
		}
		accs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (personOption, error) {
			var x personOption
			return x, r.Scan(&x.ID, &x.Name, &x.Kind)
		})
		if err != nil {
			return err
		}
		out["items"], out["accounts"] = items, accs
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// saveExpenseItems answers PUT /pump/expense-items: the whole list. A particular left out is switched
// off, never deleted, since shift expenses name it.
func (h *Handler) saveExpenseItems(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []struct {
			ID         string `json:"id"`
			Head       string `json:"head"`
			Particular string `json:"particular"`
			AccountID  string `json:"accountId"`
			Active     *bool  `json:"active"`
		} `json:"items"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err := h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		f := fieldErrors{}
		kept := []uuid.UUID{}
		for i, x := range in.Items {
			key := fmt.Sprintf("items.%d", i)
			head, part := strings.TrimSpace(x.Head), strings.TrimSpace(x.Particular)
			if head == "" || part == "" || len([]rune(head)) > 60 || len([]rune(part)) > 60 {
				f[key] = "Give the expense head and the particular, up to 60 letters each."
				continue
			}
			acc, err := uuid.Parse(x.AccountID)
			var nature string
			if err == nil {
				err = tx.QueryRow(q.ctx, `SELECT nature FROM accounts WHERE id = $1 AND company_id = $2 AND is_active`, acc, q.company).Scan(&nature)
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) && !strings.HasPrefix(err.Error(), "invalid UUID") {
				return err
			}
			if err != nil || nature != "expense" {
				f[key] = "Choose an active expense account for this particular."
				continue
			}
			active := x.Active == nil || *x.Active
			var id uuid.UUID
			var clash bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_expense_items WHERE company_id = $1 AND lower(btrim(head)) = lower($2) AND lower(btrim(particular)) = lower($3)
				AND id::text <> $4)`, q.company, head, part, x.ID).Scan(&clash); err != nil {
				return err
			}
			if clash {
				f[key] = "This head already has a particular of this name."
				continue
			}
			if x.ID != "" {
				id, err = uuid.Parse(x.ID)
				if err == nil {
					var tag pgconn.CommandTag
					tag, err = tx.Exec(q.ctx, `UPDATE pump_expense_items SET head = $2, particular = $3, account_id = $4, active = $5, updated_by = $6, updated_at = now() WHERE id = $1`,
						id, head, part, acc, active, q.p.UserID)
					if err == nil && tag.RowsAffected() == 0 {
						f[key] = "This particular is not of this company."
						continue
					}
				}
			} else {
				err = tx.QueryRow(q.ctx, `INSERT INTO pump_expense_items (company_id, head, particular, account_id, active, updated_by) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
					q.company, head, part, acc, active, q.p.UserID).Scan(&id)
			}
			if err != nil {
				var pe *pgconn.PgError
				if errors.As(err, &pe) && pe.Code == "23505" {
					f[key] = "This head already has a particular of this name."
					continue
				}
				if strings.HasPrefix(err.Error(), "invalid UUID") {
					f[key] = "This particular is not of this company."
					continue
				}
				return err
			}
			kept = append(kept, id)
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_expense_items SET active = false, updated_by = $2, updated_at = now() WHERE active AND NOT (id = ANY ($1))`, kept, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "expense_items_set", "company", q.company.String(), map[string]any{"items": len(in.Items)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Standard transaction modes ----------

// standardMops is the list of transaction modes the old ERP's Sales By MOP offered, in generic form
// (branch names such as "Cash Hariharganj Office" are added by each branch for itself). Allocation
// modes are filled from their own screens; adjustment modes post to the income or expense account
// the branch chooses.
var standardMops = []struct {
	name, kind, source string
	payment            bool
}{
	{"Cash", "cash", "", true}, {"Cash In Coin Received", "cash", "", false}, {"Bank A/C Received", "account", "", true},
	{"PhonePe Received", "upi", "", true}, {"Google Pay", "upi", "", true}, {"Paytm Received", "upi", "", true},
	{"HDFC Card Received", "card", "", false}, {"ICICI Card Received", "card", "", false}, {"M Swipe Card Received", "card", "", false}, {"M Swipe QR Card Received", "upi", "", false},
	{"Credit Sales Party", "allocation", "credit", false}, {"Fleet Sale Customer", "allocation", "fleet_customer", false}, {"Fleet Sale Own Party", "allocation", "fleet_own", false},
	{"DSM Shortage", "allocation", "shortage", false}, {"Pump Expenses", "allocation", "expense", false}, {"Expenses/Payment Payable", "allocation", "payable", false},
	{"Cash Loading", "allocation", "cash_loading", false},
	{"Fueling In DG", "adjustment", "", false}, {"Inv. Rate Difference", "adjustment", "", false}, {"Meter Variance", "adjustment", "", false},
	{"Reliance System Invoice Difference", "adjustment", "", false}, {"Rounding Off", "adjustment", "", false},
}

// addStandardMops answers POST /pump/mops/standard?branch=: adds the standard modes the branch lacks.
// A ledger mode (Bank A/C Received) waits for its account before it can be used.
func (h *Handler) addStandardMops(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	added := 0
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		var bank *uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT bank_account_id FROM pump_branches WHERE branch_id = $1`, branch).Scan(&bank); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var sort int
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(sort), -1) + 1 FROM pump_mops WHERE branch_id = $1`, branch).Scan(&sort); err != nil {
			return err
		}
		for _, m := range standardMops {
			var acc *uuid.UUID
			if m.kind == "account" {
				if bank == nil {
					continue // needs the branch's bank account first
				}
				acc = bank
			}
			var src *string
			if m.source != "" {
				s := m.source
				src = &s
			}
			receipt := m.kind != "allocation" && m.kind != "adjustment"
			tag, err := tx.Exec(q.ctx, `INSERT INTO pump_mops (company_id, branch_id, name, kind, account_id, source, receipt, payment, sort, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`, q.company, branch, m.name, m.kind, acc, src, receipt, m.payment, sort, q.p.UserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				added++
				sort++
			}
		}
		q.audit(tx, "mops_standard_added", "branch", branch.String(), map[string]any{"added": added})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"added": added})
}

// ---------- The shared rate and quantity engine ----------

// The four rate types of the fuel sale forms (Credit Customer, Fleet Sale Customer, Fleet Sale Own
// Party, Apna Card Reconcile), as the old ERP offers them.
var rateTypes = map[string]string{"day": "Day Rate", "up": "Upward Rounding", "down": "Downward Rounding", "manual": "Manual Rate"}

// fuelLine is what a fuel sale form gives: the rate type, a rate (manual only, or one of the shift's
// rates where the rate changed during it), and the litres, the amount or both.
type fuelLine struct {
	RateType string
	Rate     tax.Dec
	Litres   tax.Dec
	Amount   tax.Dec
}

// fuelCalc works out a fuel line (Duet's rounding policy, documented in the analysis doc):
//   - the day rate is the shift's pump rate; Upward and Downward Rounding take it to the next or the
//     previous whole rupee (a whole-rupee rate stays as it is); Manual Rate is typed, and needs the
//     right to approve shift entries;
//   - with litres given, the amount is litres × rate rounded half up to the paisa;
//   - with only the amount given, the litres are amount ÷ rate rounded half up to 0.001 L, and the
//     amount stays as typed;
//   - with both given, the amount must be within one paisa of litres × rate, or of what a 0.001 L
//     change in litres can account for, and both stand as typed.
//
// It answers litres (thousandths), rate and amount (paise) and a message for the person.
func fuelCalc(rates []shiftRate, x fuelLine, canManual bool) (litres, rate, amount int64, msg string) {
	rt := strings.TrimSpace(x.RateType)
	if rt == "" {
		rt = "day"
	}
	if _, ok := rateTypes[rt]; !ok {
		return 0, 0, 0, "Choose a rate type: Day Rate, Upward Rounding, Downward Rounding or Manual Rate."
	}
	if rt == "manual" {
		if !canManual {
			return 0, 0, 0, "A manual rate needs the right to approve shift entries; choose another rate type."
		}
		r, err := tax.ParseFixed(strings.TrimSpace(string(x.Rate)), tax.ScaleMoney)
		if err != nil || r <= 0 {
			return 0, 0, 0, "Give the manual rate a litre."
		}
		rate = r
	} else {
		given := x.Rate
		if rt != "day" {
			given = "" // the rounded rate comes from the day rate
		}
		r, m := pickRate(rates, given)
		if m != "" && rt != "day" && len(rates) > 1 {
			r, m = rates[len(rates)-1].Rate, "" // after a rate change, round the rate in force now
		}
		if m != "" {
			return 0, 0, 0, m
		}
		switch rt {
		case "up":
			if r%100 != 0 {
				r = (r/100 + 1) * 100
			}
		case "down":
			r = r / 100 * 100
		}
		rate = r
	}
	if rate <= 0 {
		return 0, 0, 0, "The rate is zero; set the pump rate first."
	}
	ls, as := strings.TrimSpace(string(x.Litres)), strings.TrimSpace(string(x.Amount))
	if ls != "" {
		l, err := tax.ParseFixed(ls, tax.ScaleQty)
		if err != nil || l <= 0 {
			return 0, 0, 0, "Give the litres, above zero, up to 3 decimals."
		}
		litres = l
	}
	if as != "" {
		a, err := tax.ParseFixed(as, tax.ScaleMoney)
		if err != nil || a <= 0 {
			return 0, 0, 0, "Give the amount, above zero, in rupees and paise."
		}
		amount = a
	}
	switch {
	case litres == 0 && amount == 0:
		return 0, 0, 0, "Give the litres or the amount."
	case amount == 0:
		amount = tax.MulDiv(litres, rate, 1, 1000)
	case litres == 0:
		litres = tax.MulDiv(amount, 1000, 1, rate)
		if litres <= 0 {
			return 0, 0, 0, "The amount is too small for a litre count at this rate."
		}
	default:
		calc := tax.MulDiv(litres, rate, 1, 1000)
		slack := tax.MulDiv(1, rate, 1, 1000) + 1 // 0.001 L at the rate, plus a paisa
		if d := amount - calc; d > slack || -d > slack {
			return 0, 0, 0, fmt.Sprintf("%s L at ₹%s is ₹%s, not ₹%s; change the litres or the amount.", tax.FormatFixed(litres, tax.ScaleQty), tax.Money(rate), tax.Money(calc), tax.Money(amount))
		}
	}
	return litres, rate, amount, ""
}
