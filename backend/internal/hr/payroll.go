package hr

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/tax"
)

// A payroll run is one branch and one month. While a draft it can be worked out again at any time
// (after attendance or salaries change) and other earnings and deductions can be typed per
// employee. Approval checks the payslips still match attendance and salaries, numbers the run and
// posts it to Finance; from then on attendance of that month at the branch is locked. Cancelling
// an approved run reverses its entry and unlocks the month.

type run struct {
	ID           uuid.UUID  `json:"id"`
	Number       *string    `json:"number"`
	BranchID     uuid.UUID  `json:"branchId"`
	Branch       string     `json:"branch"`
	Month        string     `json:"month"` // 2026-11
	PayDate      string     `json:"payDate"`
	Notes        string     `json:"notes"`
	Status       string     `json:"status"`
	Employees    int        `json:"employees"`
	Gross        string     `json:"gross"`
	Deductions   string     `json:"deductions"`
	Net          string     `json:"net"`
	EmployerCost string     `json:"employerCost"`
	Version      int        `json:"version"`
	CreatedBy    string     `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	ApprovedBy   *string    `json:"approvedBy"`
	ApprovedAt   *time.Time `json:"approvedAt"`
	CancelledAt  *time.Time `json:"cancelledAt"`
	CancelReason *string    `json:"cancelReason"`
	EntryID      *uuid.UUID `json:"entryId"`
}

const runCols = `r.id, r.run_no, r.branch_id, b.name, r.period, r.pay_date, r.notes, r.status, r.employees, r.gross::text,
	r.deductions::text, r.net::text, r.employer_cost::text, r.version, cu.full_name, r.created_at, au.full_name, r.approved_at,
	r.cancelled_at, r.cancel_reason,
	(SELECT j.id FROM journal_entries j WHERE j.source = 'payroll.run' AND j.source_id = r.id AND j.reversal_of IS NULL LIMIT 1)`

// A deleted draft is in the Recycle Bin only; the join leaves it out of every read.
const runFrom = ` FROM payroll_runs r JOIN branches b ON b.id = r.branch_id AND r.deleted_at IS NULL JOIN users cu ON cu.id = r.created_by
	LEFT JOIN users au ON au.id = r.approved_by`

func scanRun(row pgx.CollectableRow) (run, error) {
	var x run
	var period, pay time.Time
	err := row.Scan(&x.ID, &x.Number, &x.BranchID, &x.Branch, &period, &pay, &x.Notes, &x.Status, &x.Employees, &x.Gross,
		&x.Deductions, &x.Net, &x.EmployerCost, &x.Version, &x.CreatedBy, &x.CreatedAt, &x.ApprovedBy, &x.ApprovedAt,
		&x.CancelledAt, &x.CancelReason, &x.EntryID)
	x.Month, x.PayDate = period.Format("2006-01"), pay.Format(tax.DateLayout)
	return x, err
}

func (q *req) runCan(x run) map[string]bool {
	at := func(a authz.Action) bool { return q.allowedAt(resRun, a, x.BranchID) }
	return map[string]bool{
		"edit":     x.Status == "draft" && at(authz.Edit),
		"delete":   x.Status == "draft" && at(authz.Delete),
		"approve":  x.Status == "draft" && at(authz.Approve),
		"cancel":   x.Status == "approved" && at(authz.Delete),
		"download": at(authz.Download),
	}
}

func (h *Handler) listRuns(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	if status != "draft" && status != "approved" && status != "cancelled" {
		status = ""
	}
	year := strings.TrimSpace(v.Get("year"))
	if len(year) != 4 {
		year = ""
	}
	var list []run
	err := h.tx(q, resRun, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+runCols+runFrom+`
			WHERE ($1 = '' OR r.status = $1) AND ($2 = '' OR to_char(r.period, 'YYYY') = $2) AND ($3::uuid IS NULL OR r.branch_id = $3)
			ORDER BY r.period DESC, b.name LIMIT 300`, status, year, q.pickBranch(v.Get("branch")))
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanRun)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	type row struct {
		run
		Can map[string]bool `json:"can"`
	}
	out := []row{}
	for _, x := range list {
		out = append(out, row{x, q.runCan(x)})
	}
	view, err := h.branches(q, resRun, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	create, err := h.branches(q, resRun, authz.Create)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"runs": out, "branches": view, "createBranches": create,
		"can": map[string]bool{"create": len(create) > 0, "settings": anywhere(q.scope, resRun, authz.Edit)},
	})
}

type runInput struct {
	BranchID string `json:"branchId"`
	Month    string `json:"month"`
	PayDate  string `json:"payDate"`
	Notes    string `json:"notes"`
}

func (h *Handler) createRun(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in runInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil {
		bad["branchId"] = "Choose a branch."
	}
	period, err := time.Parse("2006-01", strings.TrimSpace(in.Month))
	today := tax.Today()
	if err != nil {
		bad["month"] = "Choose the month."
	} else if period.After(time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)) {
		bad["month"] = "Payroll can be run up to the current month."
	}
	pay := period.AddDate(0, 1, -1)
	if strings.TrimSpace(in.PayDate) != "" {
		var ok bool
		if pay, ok = parseDate(in.PayDate); !ok {
			bad["payDate"] = "Enter the date to post the payroll on."
		}
	}
	if err == nil && pay.Before(period) {
		bad["payDate"] = "The pay date cannot be before the month it pays for."
	}
	in.Notes = strings.TrimSpace(in.Notes)
	if httpx.CharCount(in.Notes) > 500 {
		bad["notes"] = "Use at most 500 characters."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	if !q.allowedAt(resRun, authz.Create, branch) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You may not run payroll at this branch.")
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var count int
	replay := false
	err = h.tx(q, resRun, authz.Create, func(tx pgx.Tx) error {
		if err := checkBranch(q, tx, branch); err != nil {
			return err
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, branch, "This branch"); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, pay); err != nil {
			return err
		}
		takeExisting := func() (bool, error) {
			var existing uuid.UUID
			var existingPay time.Time
			var existingNotes string
			err := tx.QueryRow(q.ctx, `SELECT id, pay_date, notes FROM payroll_runs
				WHERE company_id = $1 AND branch_id = $2 AND period = $3 AND status <> 'cancelled'`,
				q.company, branch, period).Scan(&existing, &existingPay, &existingNotes)
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if !existingPay.Equal(pay) || existingNotes != in.Notes {
				return false, conflict("run_differs", "This branch already has a payroll run for "+period.Format("January 2006")+" with a different pay date or notes. Open that run, or cancel it first.")
			}
			id, replay = existing, true
			return true, tx.QueryRow(q.ctx, `SELECT count(*) FROM payslips WHERE run_id = $1`, id).Scan(&count)
		}
		if found, err := takeExisting(); err != nil {
			return err
		} else if found {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `SAVEPOINT payroll_run_insert`); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `INSERT INTO payroll_runs (id, company_id, branch_id, period, pay_date, notes, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, q.company, branch, period, pay, in.Notes, q.p.UserID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			// PostgreSQL has aborted the insert. The savepoint restores a usable transaction.
			if _, rbErr := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT payroll_run_insert`); rbErr != nil {
				return rbErr
			}
			if found, lookErr := takeExisting(); lookErr != nil {
				return lookErr
			} else if found {
				return nil
			}
			return conflict("run_exists", "This branch already has a payroll run for "+period.Format("January 2006")+". Open it, or cancel it first.")
		}
		if err != nil {
			return err
		}
		if count, err = generate(q, tx, id, branch, period, nil); err != nil {
			return err
		}
		q.audit(tx, "payroll.run_created", "payroll_run", id.String(), map[string]any{"month": period.Format("2006-01"), "employees": count})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	httpx.JSON(w, status, map[string]any{"id": id, "employees": count})
}

type adjustment struct {
	other, deduction, recovery int64
	recoverySet                bool
}

// computeSlips works out the payslip of every employee of the branch employed in the month.
func computeSlips(q *req, tx pgx.Tx, branch uuid.UUID, period time.Time, adj map[uuid.UUID]adjustment) ([]slipRow, error) {
	st, _, err := loadSettings(q, tx)
	if err != nil {
		return nil, err
	}
	days, err := monthDays(q, tx, branch, period)
	if err != nil {
		return nil, err
	}
	var addrState, branchGSTIN, gstin string
	if err := tx.QueryRow(q.ctx, `SELECT COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, '')
		FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).Scan(&addrState, &branchGSTIN, &gstin); err != nil {
		return nil, err
	}
	state := tax.BranchTaxState(addrState, branchGSTIN, gstin)
	ytd, err := yearToDate(q, tx, branch, period)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `
		SELECT id, code, name, designation, department, joining_date, leaving_date, pan, uan, esi_no, bank_name, bank_account, ifsc,
		       (basic * 100)::bigint, (hra * 100)::bigint, (special * 100)::bigint, pf_applicable, esi_applicable, pt_applicable,
		       (monthly_tds * 100)::bigint, tds_regime, (old_regime_deductions * 100)::bigint, (prev_employer_salary * 100)::bigint,
		       (prev_employer_tds * 100)::bigint
		  FROM employees
		 WHERE branch_id = $1 AND joining_date <= $3 AND (leaving_date IS NULL OR leaving_date >= $2)
		 ORDER BY name`, branch, period, period.AddDate(0, 1, -1))
	if err != nil {
		return nil, err
	}
	var out []slipRow
	for rows.Next() {
		var s slipRow
		var st2 Structure
		var e = map[string]string{}
		var code, name, desig, dept, pan, uan, esi, bank, account, ifsc string
		if err := rows.Scan(&s.employee, &code, &name, &desig, &dept, &st2.Joining, &st2.Leaving, &pan, &uan, &esi, &bank, &account, &ifsc,
			&st2.Basic, &st2.HRA, &st2.Special, &st2.PF, &st2.ESI, &st2.PT, &st2.TDS, &st2.Regime, &st2.OldDeductions,
			&st2.PrevSalary, &st2.PrevTDS); err != nil {
			rows.Close()
			return nil, err
		}
		for k, v := range map[string]string{"code": code, "name": name, "designation": desig, "department": dept, "pan": pan,
			"uan": uan, "esiNo": esi, "bankName": bank, "bankAccount": account, "ifsc": ifsc,
			"joiningDate": st2.Joining.Format(tax.DateLayout)} {
			e[k] = v
		}
		s.snapshot = e
		a := adj[s.employee]
		st2.State = state
		s.Slip = Compute(st, st2, period, days[s.employee], a.other, a.deduction, ytd[s.employee])
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range out {
		s := &out[i]
		a := adj[s.employee]
		open, err := openRecovery(q.ctx, tx, q.company, s.employee)
		if err != nil {
			return nil, err
		}
		want := a.recovery
		if !a.recoverySet {
			want = open
		}
		if want > open {
			want = open
		}
		if want > s.Net {
			want = max(s.Net, 0)
		}
		if want < 0 {
			want = 0
		}
		s.Recovery = want
		s.Deductions += want
		s.Net -= want
	}
	return out, nil
}

// taxCalcJSON keeps how TDS was worked out, and whether professional tax had no rule for the
// branch's state, for the payslip.
func taxCalcJSON(s Slip) []byte {
	out := map[string]any{}
	if s.PTMissing {
		out["ptMissing"] = true
	}
	if c := s.Tax; c != nil {
		mo := tax.Money
		out["regime"], out["fy"], out["salary"], out["standardDeduction"] = c.Regime, c.FY, mo(c.Salary), mo(c.StdDed)
		out["deductions"], out["taxable"], out["tax"], out["rebate"] = mo(c.Deductions), mo(c.Taxable), mo(c.Tax), mo(c.Rebate)
		out["surcharge"], out["cess"], out["annual"], out["paid"] = mo(c.Surcharge), mo(c.Cess), mo(c.Annual), mo(c.Paid)
		out["monthsLeft"], out["monthly"] = c.MonthsLeft, mo(c.Monthly)
	}
	if len(out) == 0 {
		return nil
	}
	return mustJSON(out)
}

// yearToDate sums what approved runs paid each employee of the branch earlier in the month's
// financial year, at any branch of the company, for working out TDS.
func yearToDate(q *req, tx pgx.Tx, branch uuid.UUID, period time.Time) (map[uuid.UUID]YearToDate, error) {
	fy := FYStart(int(period.Month()), period.Year())
	rows, err := tx.Query(q.ctx, `
		SELECT s.employee_id, (sum(s.gross) * 100)::bigint, (sum(s.tds) * 100)::bigint, (sum(s.pt) * 100)::bigint
		  FROM payslips s JOIN payroll_runs r ON r.id = s.run_id
		 WHERE r.status = 'approved' AND r.period >= $2 AND r.period < $3
		   AND s.employee_id IN (SELECT id FROM employees WHERE branch_id = $1)
		 GROUP BY s.employee_id`, branch, time.Date(fy, time.April, 1, 0, 0, 0, 0, time.UTC), period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]YearToDate{}
	for rows.Next() {
		var id uuid.UUID
		var y YearToDate
		if err := rows.Scan(&id, &y.Gross, &y.TDS, &y.PT); err != nil {
			return nil, err
		}
		out[id] = y
	}
	return out, rows.Err()
}

type slipRow struct {
	employee uuid.UUID
	snapshot map[string]string
	Slip
}

// generate replaces the run's payslips with freshly worked-out ones and updates its totals.
func generate(q *req, tx pgx.Tx, runID, branch uuid.UUID, period time.Time, adj map[uuid.UUID]adjustment) (int, error) {
	slips, err := computeSlips(q, tx, branch, period, adj)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(q.ctx, `DELETE FROM payslips WHERE run_id = $1`, runID); err != nil {
		return 0, err
	}
	var gross, ded, net, er int64
	for _, s := range slips {
		m := tax.Money
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO payslips (run_id, employee_id, company_id, branch_id, employee, days_in_month, employed_days, lop_days, paid_days,
			  basic, hra, special, other_earnings, gross, pf_employee, esi_employee, pt, tds, other_deductions, recovery_deduction, total_deductions, net,
			  pf_employer, esi_employer, pt_state, tax_calc)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10::numeric, $11::numeric, $12::numeric,
			  $13::numeric, $14::numeric, $15::numeric, $16::numeric, $17::numeric, $18::numeric, $19::numeric, $20::numeric,
			  $21::numeric, $22::numeric, $23::numeric, $24::numeric, $25, $26)`,
			runID, s.employee, q.company, branch, mustJSON(s.snapshot), s.DaysInMonth, tax.FormatFixed(s.EmployedDays, 1),
			tax.FormatFixed(s.LOPDays, 1), tax.FormatFixed(s.PaidDays, 1), m(s.Basic), m(s.HRA), m(s.Special), m(s.Other), m(s.Gross),
			m(s.PFEmployee), m(s.ESIEmployee), m(s.PT), m(s.TDS), m(s.OtherDed), m(s.Recovery), m(s.Deductions), m(s.Net),
			m(s.PFEmployer), m(s.ESIEmployer), s.PTState, taxCalcJSON(s.Slip)); err != nil {
			return 0, err
		}
		gross, ded, net, er = gross+s.Gross, ded+s.Deductions, net+s.Net, er+s.PFEmployer+s.ESIEmployer
	}
	_, err = tx.Exec(q.ctx, `UPDATE payroll_runs SET employees = $2, gross = $3::numeric, deductions = $4::numeric, net = $5::numeric,
		employer_cost = $6::numeric WHERE id = $1`, runID, len(slips), tax.Money(gross), tax.Money(ded), tax.Money(net), tax.Money(er))
	return len(slips), err
}

// storedAdjustments reads what was typed into the run's payslips.
func storedAdjustments(q *req, tx pgx.Tx, runID uuid.UUID) (map[uuid.UUID]adjustment, error) {
	rows, err := tx.Query(q.ctx, `SELECT employee_id, (other_earnings * 100)::bigint, (other_deductions * 100)::bigint, (recovery_deduction * 100)::bigint
		FROM payslips WHERE run_id = $1`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]adjustment{}
	for rows.Next() {
		var id uuid.UUID
		var a adjustment
		if err := rows.Scan(&id, &a.other, &a.deduction, &a.recovery); err != nil {
			return nil, err
		}
		a.recoverySet = true
		out[id] = a
	}
	return out, rows.Err()
}

type payslip struct {
	EmployeeID   uuid.UUID         `json:"employeeId"`
	Employee     map[string]string `json:"employee"`
	DaysInMonth  int               `json:"daysInMonth"`
	EmployedDays string            `json:"employedDays"`
	LOPDays      string            `json:"lopDays"`
	PaidDays     string            `json:"paidDays"`
	Basic        string            `json:"basic"`
	HRA          string            `json:"hra"`
	Special      string            `json:"special"`
	Other        string            `json:"otherEarnings"`
	Gross        string            `json:"gross"`
	PFEmployee   string            `json:"pfEmployee"`
	ESIEmployee  string            `json:"esiEmployee"`
	PT           string            `json:"pt"`
	TDS          string            `json:"tds"`
	OtherDed     string            `json:"otherDeductions"`
	Recovery     string            `json:"recoveryDeduction"`
	Deductions   string            `json:"totalDeductions"`
	Net          string            `json:"net"`
	PFEmployer   string            `json:"pfEmployer"`
	ESIEmployer  string            `json:"esiEmployer"`
	PrintCount   int               `json:"printCount"`
	PTState      string            `json:"ptState"`     // state code whose rule applied
	PTStateName  string            `json:"ptStateName"` // its name
	TaxCalc      map[string]any    `json:"taxCalc"`     // how TDS was worked out; null for a fixed amount
}

const slipCols = `p.employee_id, p.employee, p.days_in_month, p.employed_days::text, p.lop_days::text, p.paid_days::text,
	p.basic::text, p.hra::text, p.special::text, p.other_earnings::text, p.gross::text, p.pf_employee::text, p.esi_employee::text,
	p.pt::text, p.tds::text, p.other_deductions::text, p.recovery_deduction::text, p.total_deductions::text, p.net::text, p.pf_employer::text,
	p.esi_employer::text, p.print_count, p.pt_state, p.tax_calc`

func scanSlip(row pgx.CollectableRow) (payslip, error) {
	var s payslip
	err := row.Scan(&s.EmployeeID, &s.Employee, &s.DaysInMonth, &s.EmployedDays, &s.LOPDays, &s.PaidDays, &s.Basic, &s.HRA,
		&s.Special, &s.Other, &s.Gross, &s.PFEmployee, &s.ESIEmployee, &s.PT, &s.TDS, &s.OtherDed, &s.Recovery, &s.Deductions, &s.Net,
		&s.PFEmployer, &s.ESIEmployer, &s.PrintCount, &s.PTState, &s.TaxCalc)
	s.PTStateName = tax.StateName(s.PTState)
	for _, d := range []*string{&s.EmployedDays, &s.LOPDays, &s.PaidDays} {
		*d = strings.TrimSuffix(*d, ".0")
	}
	return s, err
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	var x run
	var slips []payslip
	var st Settings
	err := h.tx(q, resRun, authz.Read, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+runCols+runFrom+` WHERE r.id = $1`, id)
		if err != nil {
			return err
		}
		if x, err = pgx.CollectExactlyOneRow(rows, scanRun); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT `+slipCols+` FROM payslips p WHERE p.run_id = $1 ORDER BY p.employee->>'name'`, id)
		if err != nil {
			return err
		}
		if slips, err = pgx.CollectRows(rows, scanSlip); err != nil {
			return err
		}
		st, _, err = loadSettings(q, tx)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if slips == nil {
		slips = []payslip{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"run": x, "payslips": slips, "can": q.runCan(x), "settings": st.toJSON()})
}

type runUpdate struct {
	Version     int    `json:"version"`
	PayDate     string `json:"payDate"`
	Notes       string `json:"notes"`
	Adjustments []struct {
		EmployeeID      uuid.UUID `json:"employeeId"`
		OtherEarnings   tax.Dec   `json:"otherEarnings"`
		OtherDeductions tax.Dec   `json:"otherDeductions"`
		Recovery        *tax.Dec  `json:"recoveryDeduction"`
	} `json:"adjustments"`
}

// updateRun saves the pay date, notes and typed adjustments of a draft and works it out again from
// current attendance and salaries.
func (h *Handler) updateRun(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	var in runUpdate
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	adj := map[uuid.UUID]adjustment{}
	for i, a := range in.Adjustments {
		next := adjustment{
			other:     money(a.OtherEarnings, fmt.Sprintf("adjustments.%d.otherEarnings", i), bad),
			deduction: money(a.OtherDeductions, fmt.Sprintf("adjustments.%d.otherDeductions", i), bad),
		}
		if a.Recovery != nil {
			next.recovery = money(*a.Recovery, fmt.Sprintf("adjustments.%d.recoveryDeduction", i), bad)
			next.recoverySet = true
		}
		adj[a.EmployeeID] = next
	}
	in.Notes = strings.TrimSpace(in.Notes)
	if httpx.CharCount(in.Notes) > 500 {
		bad["notes"] = "Use at most 500 characters."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	var count int
	err := h.tx(q, resRun, authz.Edit, func(tx pgx.Tx) error {
		x, err := lockRun(q, tx, id, in.Version)
		if err != nil {
			return err
		}
		if x.status != "draft" {
			return conflict("not_draft", "Only a draft payroll run can be changed.")
		}
		if !q.allowedAt(resRun, authz.Edit, x.branch) {
			return forbidden("You may not change payroll at this branch.")
		}
		pay := x.pay
		if strings.TrimSpace(in.PayDate) != "" {
			d, ok := parseDate(in.PayDate)
			if !ok || d.Before(x.period) {
				return invalid(map[string]string{"payDate": "Enter a pay date on or after the first of the month."})
			}
			pay = d
		}
		stored, err := storedAdjustments(q, tx, id)
		if err != nil {
			return err
		}
		for k, v := range adj {
			stored[k] = v
		}
		if count, err = generate(q, tx, id, x.branch, x.period, stored); err != nil {
			return err
		}
		var negative []string
		if err := negativeNet(q, tx, id, &negative); err != nil {
			return err
		}
		if len(negative) > 0 {
			return invalid(map[string]string{"adjustments": "Net pay would be below zero for " + strings.Join(negative, ", ") + ". Lower their other deductions."})
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, pay); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE payroll_runs SET pay_date = $2, notes = $3, version = version + 1, updated_by = $4, updated_at = now()
			WHERE id = $1`, id, pay, in.Notes, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "payroll.run_updated", "payroll_run", id.String(), map[string]any{"month": x.period.Format("2006-01"), "employees": count})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "employees": count})
}

func negativeNet(q *req, tx pgx.Tx, runID uuid.UUID, names *[]string) error {
	rows, err := tx.Query(q.ctx, `SELECT employee->>'name' FROM payslips WHERE run_id = $1 AND net < 0 ORDER BY 1`, runID)
	if err != nil {
		return err
	}
	*names, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return err
}

type lockedRun struct {
	branch      uuid.UUID
	period, pay time.Time
	status      string
	number      *string
	net         string
}

// lockRun reads and locks a run, checking the version the client saw when one is given.
func lockRun(q *req, tx pgx.Tx, id uuid.UUID, version int) (lockedRun, error) {
	var x lockedRun
	var v int
	err := tx.QueryRow(q.ctx, `SELECT branch_id, period, pay_date, status, run_no, net::text, version FROM payroll_runs WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).
		Scan(&x.branch, &x.period, &x.pay, &x.status, &x.number, &x.net, &v)
	if err != nil {
		return x, err
	}
	if version != 0 && version != v {
		return x, conflict("version_conflict", "Someone else changed this payroll run. Reload it to see their changes.")
	}
	return x, nil
}

type versionInput struct {
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

func (h *Handler) deleteRun(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	err := h.tx(q, resRun, authz.Delete, func(tx pgx.Tx) error {
		x, err := lockRun(q, tx, id, 0)
		if err != nil {
			return err
		}
		if x.status != "draft" {
			return conflict("not_draft", "Only a draft payroll run can be deleted. Cancel an approved one instead.")
		}
		if !q.allowedAt(resRun, authz.Delete, x.branch) {
			return forbidden("You may not delete payroll at this branch.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE payroll_runs SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "payroll.run_deleted", "payroll_run", id.String(), map[string]any{"month": x.period.Format("2006-01")})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) approveRun(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	var in versionInput
	if r.ContentLength > 0 && !httpx.Decode(w, r, &in) {
		return
	}
	var number string
	err := h.tx(q, resRun, authz.Approve, func(tx pgx.Tx) error {
		x, err := lockRun(q, tx, id, in.Version)
		if err != nil {
			return err
		}
		if x.status != "draft" {
			return conflict("not_draft", "This payroll run is already "+x.status+".")
		}
		if !q.allowedAt(resRun, authz.Approve, x.branch) {
			return forbidden("You may not approve payroll at this branch.")
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, x.branch, "This branch"); err != nil {
			return err
		}
		// The payslips must still be what attendance and salaries give today.
		stored, err := storedAdjustments(q, tx, id)
		if err != nil {
			return err
		}
		if len(stored) == 0 {
			return conflict("no_payslips", "This payroll run has no payslips: no employee of the branch was employed that month.")
		}
		fresh, err := computeSlips(q, tx, x.branch, x.period, stored)
		if err != nil {
			return err
		}
		var net int64
		for _, s := range fresh {
			net += s.Net
		}
		if len(fresh) != len(stored) || tax.Money(net) != x.net {
			return conflict("stale", "Attendance or salaries have changed since this payroll run was worked out. Recalculate it, check it, then approve.")
		}
		var negative []string
		if err := negativeNet(q, tx, id, &negative); err != nil {
			return err
		}
		if len(negative) > 0 {
			return conflict("negative_net", "Net pay is below zero for "+strings.Join(negative, ", ")+".")
		}
		var startMonth int
		var branchCode string
		if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
			WHERE c.id = $1 AND b.id = $2`, q.company, x.branch).Scan(&startMonth, &branchCode); err != nil {
			return err
		}
		fy := tax.FiscalYear(x.pay, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, x.branch, resRun, fy); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, x.branch, resRun, fy).Scan(&n); err != nil {
			return err
		}
		issued, nerr := codes.IssueNumber(branchCode, "PL", fy, n, x.pay, fmt.Sprintf("%s/PAY/%s/%04d", branchCode, fy, n))
		if nerr != nil {
			return conflict("number_refused", nerr.Error())
		}
		number = issued
		if _, err := tx.Exec(q.ctx, `UPDATE payroll_runs SET status = 'approved', run_no = $2, approved_by = $3, approved_at = now(),
			version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		if err := ApplyRecoveries(q.ctx, tx, q.company, id); err != nil {
			return err
		}
		if err := ledger.PayrollRun(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "payroll.run_approved", "payroll_run", id.String(), map[string]any{
			"number": number, "month": x.period.Format("2006-01"), "net": x.net})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "number": number})
}

func (h *Handler) cancelRun(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	var in versionInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || httpx.CharCount(in.Reason) > 300 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"reason": "Say why the payroll run is cancelled."})
		return
	}
	err := h.tx(q, resRun, authz.Delete, func(tx pgx.Tx) error {
		x, err := lockRun(q, tx, id, in.Version)
		if err != nil {
			return err
		}
		if x.status != "approved" {
			return conflict("not_approved", "Only an approved payroll run can be cancelled. Delete a draft instead.")
		}
		if !q.allowedAt(resRun, authz.Delete, x.branch) {
			return forbidden("You may not cancel payroll at this branch.")
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, x.branch, "This branch"); err != nil {
			return err
		}
		if err := ReverseRecoveries(q.ctx, tx, id); err != nil {
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, ledger.SourcePayroll, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE payroll_runs SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3,
			version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		number := ""
		if x.number != nil {
			number = *x.number
		}
		q.audit(tx, "payroll.run_cancelled", "payroll_run", id.String(), map[string]any{"number": number, "reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
}

// exportRun writes the run's payslips as a sheet with bank details, for paying salaries.
func (h *Handler) exportRun(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	var x run
	var slips []payslip
	err := h.tx(q, resRun, authz.Download, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+runCols+runFrom+` WHERE r.id = $1`, id)
		if err != nil {
			return err
		}
		if x, err = pgx.CollectExactlyOneRow(rows, scanRun); err != nil {
			return err
		}
		if !q.allowedAt(resRun, authz.Download, x.BranchID) {
			return errNoAccess
		}
		rows, err = tx.Query(q.ctx, `SELECT `+slipCols+` FROM payslips p WHERE p.run_id = $1 ORDER BY p.employee->>'name'`, id)
		if err != nil {
			return err
		}
		slips, err = pgx.CollectRows(rows, scanSlip)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	var buf bytes.Buffer
	c := tax.NewCSVWriter(&buf)
	_ = c.Write([]string{"Code", "Name", "Designation", "Paid days", "Basic", "HRA", "Special allowance", "Other earnings", "Gross",
		"PF", "ESI", "Professional tax", "TDS", "Other deductions", "Shortage recovery", "Total deductions", "Net pay", "Employer PF", "Employer ESI",
		"Bank", "Account number", "IFSC", "PAN", "UAN"})
	for _, s := range slips {
		e := s.Employee
		row := []string{e["code"], e["name"], e["designation"], s.PaidDays, s.Basic, s.HRA, s.Special, s.Other, s.Gross, s.PFEmployee,
			s.ESIEmployee, s.PT, s.TDS, s.OtherDed, s.Recovery, s.Deductions, s.Net, s.PFEmployer, s.ESIEmployer, e["bankName"], e["bankAccount"],
			e["ifsc"], e["pan"], e["uan"]}
		for i := range row {
			row[i] = tax.SafeCell(row[i])
		}
		_ = c.Write(row)
	}
	c.Flush()
	if err := q.audit(h.pool, "payroll.run_exported", "payroll_run", id.String(), map[string]any{"rows": len(slips)}); err != nil {
		httpx.Fail(w, 503, "audit_unavailable", "Export unavailable. No file was sent.")
		return
	}
	name := "payroll-" + x.Month + "-" + strings.ReplaceAll(strings.ToLower(x.Branch), " ", "-") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.Map(safeName, name)+`"`)
	_, _ = w.Write(buf.Bytes())
}

func safeName(r rune) rune {
	if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' {
		return r
	}
	return '-'
}

type slipListRow struct {
	RunID      uuid.UUID `json:"runId"`
	RunNumber  *string   `json:"runNumber"`
	RunStatus  string    `json:"runStatus"`
	Month      string    `json:"month"`
	Branch     string    `json:"branch"`
	EmployeeID uuid.UUID `json:"employeeId"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	PaidDays   string    `json:"paidDays"`
	Gross      string    `json:"gross"`
	Deductions string    `json:"totalDeductions"`
	Net        string    `json:"net"`
}

func (h *Handler) listPayslips(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	month := strings.TrimSpace(v.Get("month"))
	if _, err := time.Parse("2006-01", month); err != nil {
		month = ""
	}
	search := strings.TrimSpace(v.Get("q"))
	if httpx.CharCount(search) > 80 {
		search = httpx.ClipChars(search, 80)
	}
	var list []slipListRow
	err := h.tx(q, resPayslip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT r.id, r.run_no, r.status, to_char(r.period, 'YYYY-MM'), b.name, p.employee_id, p.employee->>'code', p.employee->>'name',
			       p.paid_days::text, p.gross::text, p.total_deductions::text, p.net::text
			  FROM payslips p JOIN payroll_runs r ON r.id = p.run_id JOIN branches b ON b.id = r.branch_id
			 WHERE r.status <> 'cancelled' AND r.deleted_at IS NULL AND ($1 = '' OR to_char(r.period, 'YYYY-MM') = $1) AND ($2::uuid IS NULL OR r.branch_id = $2)
			   AND ($3 = '' OR p.employee->>'name' ILIKE '%' || $3 || '%' OR p.employee->>'code' ILIKE $3 || '%')
			 ORDER BY r.period DESC, b.name, p.employee->>'name' LIMIT 500`, month, q.pickBranch(v.Get("branch")), search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (slipListRow, error) {
			var s slipListRow
			err := row.Scan(&s.RunID, &s.RunNumber, &s.RunStatus, &s.Month, &s.Branch, &s.EmployeeID, &s.Code, &s.Name, &s.PaidDays,
				&s.Gross, &s.Deductions, &s.Net)
			s.PaidDays = strings.TrimSuffix(s.PaidDays, ".0")
			return s, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []slipListRow{}
	}
	view, err := h.branches(q, resPayslip, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"payslips": list, "branches": view})
}

func (h *Handler) loadPayslip(q *req, tx pgx.Tx, runID, employeeID uuid.UUID) (map[string]any, error) {
	rows, err := tx.Query(q.ctx, `SELECT `+runCols+runFrom+` WHERE r.id = $1`, runID)
	if err != nil {
		return nil, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, scanRun)
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(q.ctx, `SELECT `+slipCols+` FROM payslips p WHERE p.run_id = $1 AND p.employee_id = $2`, runID, employeeID)
	if err != nil {
		return nil, err
	}
	s, err := pgx.CollectExactlyOneRow(rows, scanSlip)
	if err != nil {
		return nil, err
	}
	var company, address, branchGSTIN, companyGSTIN, state string
	if err := tx.QueryRow(q.ctx, `SELECT c.legal_name, COALESCE(concat_ws(', ', NULLIF(b.address->>'line1', ''), NULLIF(b.address->>'city', ''),
		NULLIF(b.address->>'state', '')), ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), COALESCE(b.address->>'state', '')
		FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, q.company, x.BranchID).
		Scan(&company, &address, &branchGSTIN, &companyGSTIN, &state); err != nil {
		return nil, err
	}
	code := tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
	gstin := tax.BranchGSTIN(code, branchGSTIN, companyGSTIN)
	if gstin == "" {
		gstin = companyGSTIN
	}
	return map[string]any{
		"run": x, "payslip": s, "company": map[string]string{"name": company, "address": address, "gstin": gstin},
	}, nil
}

func (h *Handler) getPayslip(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	runID, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	employeeID, ok := urlID(w, r, "employeeID")
	if !ok {
		return
	}
	var out map[string]any
	err := h.tx(q, resPayslip, authz.Read, func(tx pgx.Tx) error {
		var err error
		out, err = h.loadPayslip(q, tx, runID, employeeID)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	out["can"] = map[string]bool{"print": anywhere(q.scope, resPayslip, authz.Print)}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) printPayslip(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	runID, ok := urlID(w, r, "runID")
	if !ok {
		return
	}
	employeeID, ok := urlID(w, r, "employeeID")
	if !ok {
		return
	}
	var count int
	err := h.tx(q, resPayslip, authz.Print, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `UPDATE payslips SET print_count = print_count + 1 WHERE run_id = $1 AND employee_id = $2
			RETURNING print_count`, runID, employeeID).Scan(&count); err != nil {
			return err
		}
		q.audit(tx, "payroll.payslip_printed", "payslip", runID.String()+"/"+employeeID.String(), map[string]any{"copy": count})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": count})
}
