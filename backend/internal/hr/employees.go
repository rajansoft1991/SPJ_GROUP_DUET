package hr

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

// Employees belong to a branch. An employee who has left keeps their record, with a leaving date;
// payroll runs after that month leave them out.

type salary struct {
	Basic   string `json:"basic"`
	HRA     string `json:"hra"`
	Special string `json:"special"`
	Gross   string `json:"gross"`
	PF      bool   `json:"pf"`
	ESI     bool   `json:"esi"`
	PT      bool   `json:"pt"`
	TDS     string `json:"tds"` // the fixed monthly amount, used when taxRegime is fixed
	Regime  string `json:"taxRegime"`
	OldDed  string `json:"oldRegimeDeductions"` // yearly
	PrevSal string `json:"prevEmployerSalary"`  // in the financial year of joining
	PrevTDS string `json:"prevEmployerTds"`
}

type employee struct {
	ID          uuid.UUID  `json:"id"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	BranchID    uuid.UUID  `json:"branchId"`
	Branch      string     `json:"branch"`
	Designation string     `json:"designation"`
	Department  string     `json:"department"`
	Phone       string     `json:"phone"`
	Email       string     `json:"email"`
	Joining     string     `json:"joiningDate"`
	Leaving     *string    `json:"leavingDate"`
	BirthDate   *string    `json:"birthDate"`
	Age         *int       `json:"age"`    // whole years today, when the date of birth is known
	Active      bool       `json:"active"` // no leaving date, or one still ahead
	PAN         string     `json:"pan"`
	UAN         string     `json:"uan"`
	ESINo       string     `json:"esiNo"`
	BankName    string     `json:"bankName"`
	BankAccount string     `json:"bankAccount"`
	IFSC        string     `json:"ifsc"`
	Salary      *salary    `json:"salary"` // nil for users who may not see pay
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   *time.Time `json:"updatedAt"`
}

const employeeCols = `e.id, e.code, e.name, e.branch_id, b.name, e.designation, e.department, e.phone, e.email,
	e.joining_date, e.leaving_date, e.pan, e.uan, e.esi_no, e.bank_name, e.bank_account, e.ifsc,
	e.basic::text, e.hra::text, e.special::text, (e.basic + e.hra + e.special)::text, e.pf_applicable, e.esi_applicable,
	e.pt_applicable, e.monthly_tds::text, e.tds_regime, e.old_regime_deductions::text, e.prev_employer_salary::text,
	e.prev_employer_tds::text, e.created_at, e.updated_at, e.birth_date`

func scanEmployee(sees func(branch uuid.UUID) bool) func(pgx.CollectableRow) (employee, error) {
	return func(row pgx.CollectableRow) (employee, error) {
		var e employee
		var s salary
		var joining time.Time
		var leaving, birth *time.Time
		err := row.Scan(&e.ID, &e.Code, &e.Name, &e.BranchID, &e.Branch, &e.Designation, &e.Department, &e.Phone, &e.Email,
			&joining, &leaving, &e.PAN, &e.UAN, &e.ESINo, &e.BankName, &e.BankAccount, &e.IFSC,
			&s.Basic, &s.HRA, &s.Special, &s.Gross, &s.PF, &s.ESI, &s.PT, &s.TDS, &s.Regime, &s.OldDed, &s.PrevSal, &s.PrevTDS,
			&e.CreatedAt, &e.UpdatedAt, &birth)
		if birth != nil {
			b := birth.Format(tax.DateLayout)
			a := AgeOn(*birth, tax.Today())
			e.BirthDate, e.Age = &b, &a
		}
		e.Joining = joining.Format(tax.DateLayout)
		if leaving != nil {
			l := leaving.Format(tax.DateLayout)
			e.Leaving = &l
		}
		e.Active = leaving == nil || !leaving.Before(tax.Today())
		if sees(e.BranchID) {
			e.Salary = &s
		}
		return e, err
	}
}

// employeeFilter: $1 search, $2 status (active | left | all), $3 branch or null.
const employeeFrom = `
	FROM employees e JOIN branches b ON b.id = e.branch_id
	WHERE ($1 = '' OR e.name ILIKE '%' || $1 || '%' OR e.code ILIKE $1 || '%' OR e.designation ILIKE '%' || $1 || '%'
	       OR e.department ILIKE '%' || $1 || '%' OR e.phone LIKE '%' || $1 || '%')
	  AND ($2 = 'all' OR (e.leaving_date IS NULL OR e.leaving_date >= current_date) = ($2 = 'active'))
	  AND ($3::uuid IS NULL OR e.branch_id = $3)
	  AND ($4 = '' OR (e.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $4::date)
	  AND ($5 = '' OR (e.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $5::date)`

func (h *Handler) listEmployees(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	search := strings.TrimSpace(v.Get("q"))
	if httpx.CharCount(search) > 80 {
		search = httpx.ClipChars(search, 80)
	}
	status := v.Get("status")
	if status != "left" && status != "all" {
		status = "active"
	}
	page, _ := strconv.Atoi(v.Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 50)
	from, to := httpx.ListDates(r)
	args := []any{search, status, q.pickBranch(v.Get("branch")), from, to}
	var list []employee
	var total int
	var departments, designations []string
	err := h.tx(q, resEmployee, authz.View, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT count(*) `+employeeFrom, args...).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT `+employeeCols+employeeFrom+` ORDER BY e.name LIMIT $6 OFFSET $7`,
			append(args, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		if list, err = pgx.CollectRows(rows, scanEmployee(q.paySeen())); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `
			SELECT name FROM (
			  SELECT department AS name FROM employees WHERE department <> ''
			  UNION
			  SELECT name FROM reference_entries
			   WHERE group_id = (SELECT group_id FROM companies WHERE id = $1)
			     AND catalogue = 'department' AND deleted_at IS NULL AND is_active
			) s ORDER BY 1`, q.company)
		if err != nil {
			return err
		}
		if departments, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `
			SELECT name FROM (
			  SELECT designation AS name FROM employees WHERE designation <> ''
			  UNION
			  SELECT name FROM reference_entries
			   WHERE group_id = (SELECT group_id FROM companies WHERE id = $1)
			     AND catalogue = 'designation' AND deleted_at IS NULL AND is_active
			) s ORDER BY 1`, q.company)
		if err != nil {
			return err
		}
		designations, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	view, err := h.branches(q, resEmployee, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	create, err := h.branches(q, resEmployee, authz.Create)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	edit, err := h.branches(q, resEmployee, authz.Edit)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"employees": list, "total": total, "page": page, "pageSize": size, "departments": departments, "designations": designations,
		"branches": view, "createBranches": create, "editBranches": edit,
		"can": map[string]bool{
			"create":     len(create) > 0,
			"edit":       len(edit) > 0,
			"download":   anywhere(q.scope, resEmployee, authz.Download),
			"seeSalary":  q.seesSalary(),
			"editSalary": q.editsSalary(),
		},
	})
}

func (h *Handler) getEmployee(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "employeeID")
	if !ok {
		return
	}
	var e employee
	err := h.tx(q, resEmployee, authz.Read, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+employeeCols+` FROM employees e JOIN branches b ON b.id = e.branch_id WHERE e.id = $1`, id)
		if err != nil {
			return err
		}
		e, err = pgx.CollectExactlyOneRow(rows, scanEmployee(q.paySeen()))
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, e)
}

type salaryInput struct {
	Basic   tax.Dec `json:"basic"`
	HRA     tax.Dec `json:"hra"`
	Special tax.Dec `json:"special"`
	PF      bool    `json:"pf"`
	ESI     bool    `json:"esi"`
	PT      bool    `json:"pt"`
	TDS     tax.Dec `json:"tds"`
	Regime  string  `json:"taxRegime"` // new, old or fixed; blank: fixed when a TDS amount is given, else new
	OldDed  tax.Dec `json:"oldRegimeDeductions"`
	PrevSal tax.Dec `json:"prevEmployerSalary"`
	PrevTDS tax.Dec `json:"prevEmployerTds"`
}

type employeeInput struct {
	Code        string       `json:"code"`
	Name        string       `json:"name"`
	BranchID    string       `json:"branchId"`
	Designation string       `json:"designation"`
	Department  string       `json:"department"`
	Phone       string       `json:"phone"`
	Email       string       `json:"email"`
	Joining     string       `json:"joiningDate"`
	Leaving     string       `json:"leavingDate"`
	BirthDate   string       `json:"birthDate"`
	PAN         string       `json:"pan"`
	UAN         string       `json:"uan"`
	ESINo       string       `json:"esiNo"`
	BankName    string       `json:"bankName"`
	BankAccount string       `json:"bankAccount"`
	IFSC        string       `json:"ifsc"`
	Salary      *salaryInput `json:"salary"` // nil leaves pay as it is
}

type parsedEmployee struct {
	in                       employeeInput
	branch                   uuid.UUID
	joining                  time.Time
	leaving                  *time.Time
	birth                    *time.Time
	basic, hra, special, tds int64
	regime                   string
	oldDed, prevSal, prevTDS int64
	pf, esi, pt              bool
	setSalary                bool
}

var (
	empCode   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,19}$`)
	panRe     = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	ifscRe    = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	digitsRe  = regexp.MustCompile(`^[0-9]+$`)
	phoneRe   = regexp.MustCompile(`^\+?[0-9 -]{7,15}$`)
	emailRe   = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	accountRe = regexp.MustCompile(`^[0-9]{6,18}$`)
)

func (in *employeeInput) check() (*parsedEmployee, map[string]string) {
	t := strings.TrimSpace
	up := func(s string) string { return strings.ToUpper(t(s)) }
	in.Code, in.Name, in.Designation, in.Department = up(in.Code), t(in.Name), t(in.Designation), t(in.Department)
	in.Phone, in.Email, in.PAN, in.UAN, in.ESINo = t(in.Phone), strings.ToLower(t(in.Email)), up(in.PAN), t(in.UAN), t(in.ESINo)
	in.BankName, in.BankAccount, in.IFSC = t(in.BankName), t(in.BankAccount), up(in.IFSC)
	p := &parsedEmployee{in: *in}
	bad := map[string]string{}
	if in.Code != "" && !empCode.MatchString(in.Code) {
		bad["code"] = "Use up to 20 capital letters, digits or dashes, or leave it blank for the next number."
	}
	if in.Name == "" || httpx.CharCount(in.Name) > 120 {
		bad["name"] = "Enter the employee's name."
	}
	if id, err := uuid.Parse(in.BranchID); err != nil {
		bad["branchId"] = "Choose a branch."
	} else {
		p.branch = id
	}
	for field, v := range map[string]string{"designation": in.Designation, "department": in.Department, "bankName": in.BankName} {
		if httpx.CharCount(v) > 80 {
			bad[field] = "Use at most 80 characters."
		}
	}
	if in.Phone != "" && !phoneRe.MatchString(in.Phone) {
		bad["phone"] = "Enter a phone number."
	}
	if in.Email != "" && (!emailRe.MatchString(in.Email) || len(in.Email) > 120) {
		bad["email"] = "Enter an email address."
	}
	if d, ok := parseDate(in.Joining); !ok {
		bad["joiningDate"] = "Enter the joining date."
	} else {
		p.joining = d
	}
	if in.Leaving != "" {
		if d, ok := parseDate(in.Leaving); !ok {
			bad["leavingDate"] = "Enter a date, or leave it blank."
		} else if d.Before(p.joining) {
			bad["leavingDate"] = "The leaving date cannot be before the joining date."
		} else {
			p.leaving = &d
		}
	}
	in.BirthDate = t(in.BirthDate)
	if in.BirthDate != "" {
		d, ok := parseDate(in.BirthDate)
		switch {
		case !ok:
			bad["birthDate"] = "Enter a date, or leave it blank."
		case AgeOn(d, tax.Today()) < 14:
			bad["birthDate"] = "The employee must be at least 14 years old."
		case AgeOn(d, tax.Today()) > 100:
			bad["birthDate"] = "Check the year: that is more than 100 years ago."
		case !p.joining.IsZero() && AgeOn(d, p.joining) < 14:
			bad["birthDate"] = "The employee would have been under 14 on the joining date."
		default:
			p.birth = &d
		}
	}
	if in.PAN != "" && !panRe.MatchString(in.PAN) {
		bad["pan"] = "A PAN has 10 characters, like ABCDE1234F."
	}
	if in.UAN != "" && (len(in.UAN) != 12 || !digitsRe.MatchString(in.UAN)) {
		bad["uan"] = "A UAN has 12 digits."
	}
	if in.ESINo != "" && (len(in.ESINo) != 10 && len(in.ESINo) != 17 || !digitsRe.MatchString(in.ESINo)) {
		bad["esiNo"] = "An ESI number has 10 or 17 digits."
	}
	if in.BankAccount != "" && !accountRe.MatchString(in.BankAccount) {
		bad["bankAccount"] = "Enter the account number, 6 to 18 digits."
	}
	if in.IFSC != "" && !ifscRe.MatchString(in.IFSC) {
		bad["ifsc"] = "An IFSC has 11 characters, like SBIN0001234."
	}
	if s := in.Salary; s != nil {
		p.setSalary = true
		p.basic = money(s.Basic, "salary.basic", bad)
		p.hra = money(s.HRA, "salary.hra", bad)
		p.special = money(s.Special, "salary.special", bad)
		p.tds = money(s.TDS, "salary.tds", bad)
		p.oldDed = money(s.OldDed, "salary.oldRegimeDeductions", bad)
		p.prevSal = money(s.PrevSal, "salary.prevEmployerSalary", bad)
		p.prevTDS = money(s.PrevTDS, "salary.prevEmployerTds", bad)
		p.pf, p.esi, p.pt = s.PF, s.ESI, s.PT
		p.regime = strings.TrimSpace(s.Regime)
		switch p.regime {
		case "":
			p.regime = RegimeNew
			if p.tds > 0 {
				p.regime = RegimeFixed
			}
		case RegimeNew, RegimeOld, RegimeFixed:
		default:
			bad["salary.taxRegime"] = "Choose the new regime, the old regime or a fixed monthly amount."
		}
		if p.regime != RegimeFixed {
			p.tds = 0
		}
		if p.regime != RegimeOld {
			p.oldDed = 0
		}
		if p.tds > p.basic+p.hra+p.special && p.tds > 0 {
			bad["salary.tds"] = "Monthly TDS cannot be more than the monthly gross."
		}
		if p.prevTDS > p.prevSal && p.prevTDS > 0 {
			bad["salary.prevEmployerTds"] = "TDS from the previous employer cannot be more than the salary they paid."
		}
	}
	return p, bad
}

func (h *Handler) createEmployee(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in employeeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, bad := in.check()
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	if !q.allowedAt(resEmployee, authz.Create, p.branch) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You may not add employees at this branch.")
		return
	}
	if p.setSalary && !q.salaryAt(authz.Edit, p.branch) {
		p.setSalary = false
	}
	if !p.setSalary { // a new employee is under PF, ESI and PT, and the new regime, unless set otherwise
		p.basic, p.hra, p.special, p.tds, p.oldDed, p.prevSal, p.prevTDS = 0, 0, 0, 0, 0, 0, 0
		p.pf, p.esi, p.pt, p.regime = true, true, true, RegimeNew
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This employee needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	status := http.StatusCreated
	err = h.tx(q, resEmployee, authz.Create, func(tx pgx.Tx) error {
		held, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
		if err != nil {
			return err
		}
		if held {
			replay, err := idem.Load(q.ctx, tx, q.company, *key)
			if err != nil {
				return err
			}
			if replay == "" {
				return errors.New("the earlier employee left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id, status = parsed, http.StatusOK
			return tx.QueryRow(q.ctx, `SELECT code FROM employees WHERE id = $1`, id).Scan(&p.in.Code)
		}
		if err := checkBranch(q, tx, p.branch); err != nil {
			return err
		}
		if p.in.Code != "" {
			if err := insertEmployee(q, tx, id, p); err != nil {
				return duplicateCode(err)
			}
		} else if err := insertWithNextCode(q, tx, id, p); err != nil {
			return err
		}
		q.audit(tx, "hr.employee_created", "employee", id.String(), map[string]any{
			"code": p.in.Code, "name": p.in.Name, "salarySet": p.setSalary})
		return idem.Save(q.ctx, tx, q.company, *key, id.String())
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "code": p.in.Code})
}

func (h *Handler) updateEmployee(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "employeeID")
	if !ok {
		return
	}
	// The code field is read as sent: left out, null or a string (CR1-2). It is compared with the
	// stored code only after the branch rights are checked, so a refusal says nothing about a code
	// at a branch the caller may not edit.
	var sent struct {
		employeeInput
		Code codes.Sent `json:"code"`
	}
	if !httpx.Decode(w, r, &sent) {
		return
	}
	in := sent.employeeInput
	p, bad := in.check()
	delete(bad, "code") // a code is never re-checked on edit; it is locked
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	if p.setSalary && !q.editsSalary() {
		p.setSalary = false
	}
	err := h.tx(q, resEmployee, authz.Edit, func(tx pgx.Tx) error {
		var oldBranch uuid.UUID
		var oldCode, oldName, oldBasic, oldHRA, oldSpecial, oldTDS, oldTax string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, code, name, basic::text, hra::text, special::text, monthly_tds::text,
			  tds_regime || '/' || old_regime_deductions::text || '/' || prev_employer_salary::text || '/' || prev_employer_tds::text
			FROM employees WHERE id = $1 FOR UPDATE`, id).Scan(&oldBranch, &oldCode, &oldName, &oldBasic, &oldHRA, &oldSpecial, &oldTDS, &oldTax); err != nil {
			return err
		}
		if !q.allowedAt(resEmployee, authz.Edit, oldBranch) || !q.allowedAt(resEmployee, authz.Edit, p.branch) {
			return forbidden("You may not move employees to or from this branch.")
		}
		if p.setSalary && (!q.salaryAt(authz.Edit, oldBranch) || !q.salaryAt(authz.Edit, p.branch)) {
			p.setSalary = false // pay is changed only where the caller edits payroll (F24)
		}
		// A code is locked once created (CODE-LOCK-01): left out or repeated keeps it; null,
		// blank or another code is refused before anything is written.
		if !sent.Code.Keeps(oldCode) {
			return invalid(map[string]string{"code": codes.MsgLocked})
		}
		p.in.Code = oldCode
		if err := checkBranch(q, tx, p.branch); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `
			UPDATE employees SET branch_id = $2, code = $3, name = $4, designation = $5, department = $6, phone = $7, email = $8,
			  joining_date = $9, leaving_date = $10, pan = $11, uan = $12, esi_no = $13, bank_name = $14, bank_account = $15, ifsc = $16,
			  basic = CASE WHEN $17 THEN $18::numeric ELSE basic END, hra = CASE WHEN $17 THEN $19::numeric ELSE hra END,
			  special = CASE WHEN $17 THEN $20::numeric ELSE special END,
			  pf_applicable = CASE WHEN $17 THEN $21 ELSE pf_applicable END, esi_applicable = CASE WHEN $17 THEN $22 ELSE esi_applicable END,
			  pt_applicable = CASE WHEN $17 THEN $23 ELSE pt_applicable END, monthly_tds = CASE WHEN $17 THEN $24::numeric ELSE monthly_tds END,
			  tds_regime = CASE WHEN $17 THEN $26 ELSE tds_regime END,
			  old_regime_deductions = CASE WHEN $17 THEN $27::numeric ELSE old_regime_deductions END,
			  prev_employer_salary = CASE WHEN $17 THEN $28::numeric ELSE prev_employer_salary END,
			  prev_employer_tds = CASE WHEN $17 THEN $29::numeric ELSE prev_employer_tds END,
			  updated_by = $25, updated_at = now(), birth_date = $30
			WHERE id = $1`,
			id, p.branch, p.in.Code, p.in.Name, p.in.Designation, p.in.Department, p.in.Phone, p.in.Email, p.joining, p.leaving,
			p.in.PAN, p.in.UAN, p.in.ESINo, p.in.BankName, p.in.BankAccount, p.in.IFSC, p.setSalary,
			tax.Money(p.basic), tax.Money(p.hra), tax.Money(p.special), p.pf, p.esi, p.pt, tax.Money(p.tds), q.p.UserID,
			p.regime, tax.Money(p.oldDed), tax.Money(p.prevSal), tax.Money(p.prevTDS), p.birth)
		if err != nil {
			return duplicateCode(err)
		}
		details := map[string]any{"code": p.in.Code, "name": p.in.Name}
		if oldBranch != p.branch {
			details["branchMoved"] = true
		}
		if p.setSalary && (oldBasic != tax.Money(p.basic) || oldHRA != tax.Money(p.hra) || oldSpecial != tax.Money(p.special) || oldTDS != tax.Money(p.tds) ||
			oldTax != p.regime+"/"+tax.Money(p.oldDed)+"/"+tax.Money(p.prevSal)+"/"+tax.Money(p.prevTDS)) {
			details["salaryChanged"] = true // amounts stay out of the audit log, which more people can read
		}
		q.audit(tx, "hr.employee_updated", "employee", id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id})
}

// insertEmployee adds a checked employee whose code is set.
func insertEmployee(q *req, tx pgx.Tx, id uuid.UUID, p *parsedEmployee) error {
	_, err := tx.Exec(q.ctx, `
		INSERT INTO employees (id, company_id, branch_id, code, name, designation, department, phone, email, joining_date,
		  leaving_date, pan, uan, esi_no, bank_name, bank_account, ifsc, basic, hra, special, pf_applicable, esi_applicable,
		  pt_applicable, monthly_tds, created_by, tds_regime, old_regime_deductions, prev_employer_salary, prev_employer_tds, birth_date)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18::numeric, $19::numeric,
		  $20::numeric, $21, $22, $23, $24::numeric, $25, $26, $27::numeric, $28::numeric, $29::numeric, $30)`,
		id, q.company, p.branch, p.in.Code, p.in.Name, p.in.Designation, p.in.Department, p.in.Phone, p.in.Email, p.joining,
		p.leaving, p.in.PAN, p.in.UAN, p.in.ESINo, p.in.BankName, p.in.BankAccount, p.in.IFSC,
		tax.Money(p.basic), tax.Money(p.hra), tax.Money(p.special), p.pf, p.esi, p.pt, tax.Money(p.tds), q.p.UserID,
		p.regime, tax.Money(p.oldDed), tax.Money(p.prevSal), tax.Money(p.prevTDS), p.birth)
	return err
}

func checkBranch(q *req, tx pgx.Tx, branch uuid.UUID) error {
	var active bool
	err := tx.QueryRow(q.ctx, `SELECT is_active FROM branches WHERE id = $1 AND company_id = $2`, branch, q.company).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return invalid(map[string]string{"branchId": "Choose an open branch of this company."})
	}
	return err
}

// insertWithNextCode adds the employee under the next free EMP code. Someone limited to some
// branches cannot see the codes used at the others, so a code taken there is skipped and the next
// tried, each attempt inside a savepoint.
func insertWithNextCode(q *req, tx pgx.Tx, id uuid.UUID, p *parsedEmployee) error {
	code, err := nextCode(q, tx)
	if err != nil {
		return err
	}
	n, _ := strconv.ParseInt(strings.TrimPrefix(code, "EMP"), 10, 64)
	for range 200 {
		p.in.Code = fmt.Sprintf("EMP%04d", n)
		sp, err := tx.Begin(q.ctx)
		if err != nil {
			return err
		}
		err = insertEmployee(q, sp, id, p)
		if err == nil {
			return sp.Commit(q.ctx)
		}
		_ = sp.Rollback(q.ctx)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23505" {
			return err
		}
		n++
	}
	return invalid(map[string]string{"code": "Enter a code: no free EMP code was found."})
}

// nextCode is EMP followed by one more than the highest number used so far, at least 4 digits.
func nextCode(q *req, tx pgx.Tx) (string, error) {
	var n int64
	err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM '^EMP([0-9]{1,9})$')::bigint), 0) FROM employees`).Scan(&n)
	return fmt.Sprintf("EMP%04d", n+1), err
}

func duplicateCode(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return invalid(map[string]string{"code": "Another employee has this code."})
	}
	return err
}

func (h *Handler) exportEmployees(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var list []employee
	err := h.tx(q, resEmployee, authz.Download, func(tx pgx.Tx) error {
		from, to := httpx.ListDates(r)
		rows, err := tx.Query(q.ctx, `SELECT `+employeeCols+employeeFrom+` ORDER BY e.name`, "", "all", q.pickBranch(r.URL.Query().Get("branch")), from, to)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanEmployee(q.paySeen()))
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	var buf bytes.Buffer
	c := tax.NewCSVWriter(&buf)
	head := []string{"Code", "Name", "Branch", "Designation", "Department", "Phone", "Email", "Joining date", "Leaving date", "Date of birth", "PAN", "UAN", "ESI number"}
	if q.seesSalary() {
		head = append(head, "Basic", "HRA", "Special allowance", "Monthly gross", "PF", "ESI", "Professional tax", "Monthly TDS")
	}
	_ = c.Write(head)
	yn := func(b bool) string {
		if b {
			return "Yes"
		}
		return "No"
	}
	for _, e := range list {
		leaving := ""
		if e.Leaving != nil {
			leaving = *e.Leaving
		}
		birth := ""
		if e.BirthDate != nil {
			birth = *e.BirthDate
		}
		row := []string{e.Code, e.Name, e.Branch, e.Designation, e.Department, e.Phone, e.Email, e.Joining, leaving, birth, e.PAN, e.UAN, e.ESINo}
		if s := e.Salary; s != nil {
			row = append(row, s.Basic, s.HRA, s.Special, s.Gross, yn(s.PF), yn(s.ESI), yn(s.PT), s.TDS)
		} else if q.seesSalary() {
			row = append(row, "", "", "", "", "", "", "", "") // pay at a branch the caller has no payroll right for
		}
		for i := range row {
			row[i] = tax.SafeCell(row[i])
		}
		_ = c.Write(row)
	}
	c.Flush()
	if err := q.audit(h.pool, "hr.employees_exported", "employee", "", map[string]any{"rows": len(list)}); err != nil {
		httpx.Fail(w, 503, "audit_unavailable", "Export unavailable. No file was sent.")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="employees.csv"`)
	_, _ = w.Write(buf.Bytes())
}

// AgeOn gives the whole years someone born on birth has completed on day.
func AgeOn(birth, day time.Time) int {
	age := day.Year() - birth.Year()
	if day.Month() < birth.Month() || (day.Month() == birth.Month() && day.Day() < birth.Day()) {
		age--
	}
	return age
}
