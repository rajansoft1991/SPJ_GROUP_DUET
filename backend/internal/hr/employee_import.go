package hr

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/csvimport"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

var errEmployeeImportReplay = errors.New("employee import replay")

// Employee import: a CSV file with one row per employee, checked exactly as the employee form checks
// it. The branch is named by its code or name. A code another employee already has is refused; a
// blank code gets the next EMP code. A commit needs one Idempotency-Key, so a retry of the same
// request does not add the rows twice. Pay columns need the right to edit salaries; left blank, the
// employee is added with no pay set, under PF, ESI and professional tax and the new tax regime, as
// the form does. Nothing is saved unless every row is correct.

var employeeColumns = []string{"Code", "Name", "Branch", "Designation", "Department", "Phone", "Email", "Joining date",
	"Leaving date", "Date of birth", "PAN", "UAN", "ESI number", "Bank", "Account number", "IFSC", "Basic", "HRA", "Special allowance", "PF", "ESI",
	"Professional tax", "Tax regime", "Monthly TDS"}

var payColumns = []string{"Basic", "HRA", "Special allowance", "PF", "ESI", "Professional tax", "Tax regime", "Monthly TDS"}

var employeeField = map[string]string{
	"code": "Code", "name": "Name", "branchId": "Branch", "designation": "Designation", "department": "Department",
	"phone": "Phone", "email": "Email", "joiningDate": "Joining date", "leavingDate": "Leaving date", "birthDate": "Date of birth", "pan": "PAN", "uan": "UAN",
	"esiNo": "ESI number", "bankName": "Bank", "bankAccount": "Account number", "ifsc": "IFSC", "salary.basic": "Basic",
	"salary.hra": "HRA", "salary.special": "Special allowance", "salary.tds": "Monthly TDS", "salary.taxRegime": "Tax regime",
}

const employeeMaxRows = 2000

var errDryRun = errors.New("dry run")

type importInput struct {
	CSV    string `json:"csv"`
	Commit bool   `json:"commit"`
}

type importedEmployee struct {
	Row         int        `json:"row"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	Branch      string     `json:"branch"`
	Designation string     `json:"designation"`
	Joining     string     `json:"joiningDate"`
	Gross       string     `json:"gross"` // monthly, when pay was given
	ID          *uuid.UUID `json:"id,omitempty"`
}

func (h *Handler) employeeTemplate(w http.ResponseWriter, r *http.Request) {
	data := csvimport.Template(employeeColumns,
		[]string{"", "Ravi Kumar", "HO", "Accountant", "Accounts", "9876543210", "ravi@example.com", "01-04-2025", "", "15-08-1990", "ABCDE1234F",
			"100200300401", "1234567890", "State Bank of India", "12345678901", "SBIN0001234", "15000", "6000", "4000", "Yes", "No", "Yes", "New", ""},
		[]string{"", "Sunita Devi", "HO", "Store keeper", "Stores", "", "", "15-06-2025", "", "", "", "", "", "", "", "", "9000", "3000", "1000",
			"Yes", "Yes", "Yes", "Fixed", "0"})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="employee-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// regimeOf reads the Tax regime column: blank picks fixed when a TDS amount is given, else new.
func regimeOf(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return "", true
	case "new", "new regime":
		return RegimeNew, true
	case "old", "old regime":
		return RegimeOld, true
	case "fixed", "fixed amount", "fixed monthly":
		return RegimeFixed, true
	}
	return "", false
}

func (h *Handler) importEmployees(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	var key uuid.UUID
	if in.Commit {
		k, msg := idem.CommitKey(r)
		if msg != "" {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"idempotencyKey": msg})
			return
		}
		key = k
	}
	rows, errs := csvimport.ReadRows(in.CSV, employeeColumns, employeeMaxRows)
	if rows == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "employees": []importedEmployee{}})
		return
	}
	add := func(row int, col, msg string) {
		errs = append(errs, csvimport.Error{Row: row, Column: col, Message: msg})
	}
	q := begin(r)
	if !anywhere(q.scope, resEmployee, authz.Create) {
		fail(w, r, forbidden("You cannot add employees."))
		return
	}
	type ready struct {
		p   *parsedEmployee
		out importedEmployee
		bad bool
	}
	var out []importedEmployee
	var replay string
	err := h.companyTx(q, resEmployee, authz.Import, func(tx pgx.Tx) error {
		if in.Commit {
			held, err := idem.HoldOp(q.ctx, tx, q.company, key, r.URL.Path, httpx.Raw(r))
			if err != nil {
				return err
			}
			if held {
				replay, err = idem.Load(q.ctx, tx, q.company, key)
				if err != nil {
					return err
				}
				if replay == "" {
					return errors.New("the earlier import left no answer")
				}
				return errEmployeeImportReplay
			}
		}
		// Branches by code and name, so the file can use either.
		type branch struct {
			id     uuid.UUID
			name   string
			active bool
		}
		byKey := map[string]branch{}
		brs, err := tx.Query(q.ctx, `SELECT id, code, name, is_active FROM branches WHERE company_id = $1`, q.company)
		if err != nil {
			return err
		}
		for brs.Next() {
			var b branch
			var code string
			if err := brs.Scan(&b.id, &code, &b.name, &b.active); err != nil {
				return err
			}
			byKey[strings.ToUpper(code)] = b
			byKey[strings.ToUpper(b.name)] = b
		}
		if err := brs.Err(); err != nil {
			return err
		}
		var list []ready
		codes := map[string]int{}
		for _, row := range rows {
			f := row.Fields
			bad := false
			said := map[string]bool{}
			addr := func(col, msg string) {
				add(row.N, col, msg)
				said[col], bad = true, true
			}
			e := employeeInput{Code: f["Code"], Name: f["Name"], Designation: f["Designation"], Department: f["Department"],
				Phone: f["Phone"], Email: f["Email"], PAN: f["PAN"], UAN: f["UAN"], ESINo: f["ESI number"], BankName: f["Bank"],
				BankAccount: strings.ReplaceAll(f["Account number"], " ", ""), IFSC: f["IFSC"]}
			for col, dst := range map[string]*string{"Joining date": &e.Joining, "Leaving date": &e.Leaving, "Date of birth": &e.BirthDate} {
				v := strings.TrimSpace(f[col])
				if v == "" {
					continue
				}
				if d, ok := csvimport.Date(v); ok {
					*dst = d
				} else {
					addr(col, fmt.Sprintf("%q is not a date. Use DD-MM-YYYY.", v))
					bad = true
				}
			}
			b, found := byKey[strings.ToUpper(strings.TrimSpace(f["Branch"]))]
			branchName := strings.TrimSpace(f["Branch"])
			switch {
			case branchName == "":
				addr("Branch", "Name the branch by its code or name.")
				bad = true
			case !found:
				addr("Branch", fmt.Sprintf("No branch has the code or name %q.", branchName))
				bad = true
			case !b.active:
				addr("Branch", fmt.Sprintf("%s is closed.", b.name))
				bad = true
			case !q.allowedAt(resEmployee, authz.Create, b.id):
				addr("Branch", fmt.Sprintf("You may not add employees at %s.", b.name))
				bad = true
			default:
				e.BranchID, branchName = b.id.String(), b.name
			}
			payGiven := false
			for _, c := range payColumns {
				if strings.TrimSpace(f[c]) != "" {
					payGiven = true
				}
			}
			if payGiven && found && !q.salaryAt(authz.Edit, b.id) {
				addr("Basic", "You cannot set pay. Leave the pay columns blank, or ask someone who edits salaries.")
				bad = true
				payGiven = false
			}
			if payGiven {
				s := &salaryInput{Basic: zero(f["Basic"]), HRA: zero(f["HRA"]), Special: zero(f["Special allowance"]), TDS: zero(f["Monthly TDS"]),
					OldDed: "0", PrevSal: "0", PrevTDS: "0"}
				for col, dst := range map[string]*bool{"PF": &s.PF, "ESI": &s.ESI, "Professional tax": &s.PT} {
					v, ok := csvimport.Yes(f[col])
					if !ok {
						addr(col, fmt.Sprintf("%q is not Yes or No.", f[col]))
						bad = true
					}
					*dst = v
				}
				if reg, ok := regimeOf(f["Tax regime"]); ok {
					s.Regime = reg
				} else {
					addr("Tax regime", fmt.Sprintf("%q is not New, Old or Fixed.", f["Tax regime"]))
					bad = true
				}
				e.Salary = s
			}
			p, fields := e.check()
			for k, msg := range fields {
				col := employeeField[k]
				if col == "" {
					col = "Basic"
				}
				if !said[col] { // a column already explained once
					addr(col, msg)
				}
			}
			if !payGiven {
				p.pf, p.esi, p.pt, p.regime = true, true, true, RegimeNew
			}
			if p.in.Code != "" {
				if first, dup := codes[p.in.Code]; dup {
					addr("Code", fmt.Sprintf("Row %d of this file has the same code.", first))
					bad = true
				} else {
					codes[p.in.Code] = row.N
				}
			}
			o := importedEmployee{Row: row.N, Code: p.in.Code, Name: p.in.Name, Branch: branchName, Designation: p.in.Designation, Joining: e.Joining}
			if payGiven {
				o.Gross = tax.Money(p.basic + p.hra + p.special)
			}
			list = append(list, ready{p: p, out: o, bad: bad})
		}
		var next int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM '^EMP([0-9]{1,9})$')::bigint), 0) FROM employees`).Scan(&next); err != nil {
			return err
		}
		for i := range list {
			s := &list[i]
			if s.p.in.Code != "" {
				var existing string
				err := tx.QueryRow(q.ctx, `SELECT name FROM employees WHERE upper(code) = $1`, s.p.in.Code).Scan(&existing)
				if err == nil {
					add(s.out.Row, "Code", fmt.Sprintf("%s already has the code %s.", existing, s.p.in.Code))
					s.bad = true
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if !s.bad && s.p.in.Code == "" {
				for {
					next++
					s.p.in.Code = fmt.Sprintf("EMP%04d", next)
					if _, used := codes[s.p.in.Code]; !used {
						break
					}
				}
				s.out.Code = s.p.in.Code
			}
			if in.Commit && len(errs) == 0 {
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				if err := insertEmployee(q, tx, id, s.p); err != nil {
					return duplicateCode(err)
				}
				s.out.ID = &id
			}
			out = append(out, s.out)
		}
		if !in.Commit || len(errs) > 0 {
			return errDryRun
		}
		q.audit(tx, "hr.employees_imported", "employee", "", map[string]any{"employees": len(out)})
		saved, err := json.Marshal(map[string]any{"ok": true, "committed": true, "errors": []csvimport.Error{}, "employees": out})
		if err != nil {
			return err
		}
		return idem.Save(q.ctx, tx, q.company, key, string(saved))
	})
	if errors.Is(err, errEmployeeImportReplay) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(replay))
		return
	}
	if err != nil && !errors.Is(err, errDryRun) {
		fail(w, r, err)
		return
	}
	if out == nil {
		out = []importedEmployee{}
	}
	if len(errs) > 0 {
		for i := range out {
			out[i].ID = nil
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": csvimport.Sorted(errs), "employees": out})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []csvimport.Error{}, "employees": out})
}

// zero reads a blank pay cell as nought.
func zero(v string) tax.Dec {
	v = strings.TrimSpace(v)
	if v == "" {
		return "0"
	}
	return tax.Dec(strings.ReplaceAll(v, ",", ""))
}
