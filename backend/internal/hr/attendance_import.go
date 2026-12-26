package hr

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/csvimport"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Attendance import: a CSV file with one row per employee and day, such as a biometric machine's
// export: the employee's code, the date and the status (P, A, HD, L, UL, H, WO or the status names).
// A blank status clears a day's mark. Every row is checked as marking it on screen is checked: the
// employee must have been employed that day, a day on approved leave or in a month whose payroll is
// approved cannot change, and changing a mark already made needs the right to edit. Nothing is
// saved unless every row is correct.

var attendanceColumns = []string{"Employee code", "Date", "Status"}

const attendanceMaxRows = 20000

var statusCodes = map[string]string{
	"p": "present", "present": "present",
	"a": "absent", "ab": "absent", "absent": "absent",
	"hd": "half_day", "h/d": "half_day", "half day": "half_day", "half_day": "half_day", "halfday": "half_day",
	"l": "leave", "pl": "leave", "cl": "leave", "leave": "leave", "paid leave": "leave",
	"ul": "unpaid_leave", "lwp": "unpaid_leave", "lop": "unpaid_leave", "unpaid leave": "unpaid_leave", "unpaid_leave": "unpaid_leave",
	"h": "holiday", "ho": "holiday", "holiday": "holiday",
	"wo": "weekly_off", "w/o": "weekly_off", "off": "weekly_off", "weekly off": "weekly_off", "weekly_off": "weekly_off",
}

type attendanceSummary struct {
	Rows      int            `json:"rows"`
	Changed   int            `json:"changed"`
	Unchanged int            `json:"unchanged"`
	Employees int            `json:"employees"`
	From      string         `json:"from"`
	To        string         `json:"to"`
	ByStatus  map[string]int `json:"byStatus"` // marks by status after the import, of the rows in the file
}

// attendanceOf is one employee's share of the file, for the preview.
type attendanceOf struct {
	Row      int            `json:"row"` // first row of the file for them
	Code     string         `json:"code"`
	Name     string         `json:"name"`
	Days     int            `json:"days"`
	Changed  int            `json:"changed"`
	From     string         `json:"from"`
	To       string         `json:"to"`
	ByStatus map[string]int `json:"byStatus"`
}

func (h *Handler) attendanceTemplate(w http.ResponseWriter, r *http.Request) {
	data := csvimport.Template(attendanceColumns,
		[]string{"EMP0001", "01-11-2026", "P"},
		[]string{"EMP0001", "02-11-2026", "A"},
		[]string{"EMP0002", "02-11-2026", "HD"},
		[]string{"EMP0002", "03-11-2026", "WO"})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="attendance-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (h *Handler) importAttendance(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	rows, errs := csvimport.ReadRows(in.CSV, attendanceColumns, attendanceMaxRows)
	if rows == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "summary": nil, "employees": []attendanceOf{}})
		return
	}
	add := func(row int, col, msg string) {
		errs = append(errs, csvimport.Error{Row: row, Column: col, Message: msg})
	}
	q := begin(r)
	canCreate, canEdit := anywhere(q.scope, resAttendance, authz.Create), anywhere(q.scope, resAttendance, authz.Edit)
	if !canCreate && !canEdit {
		fail(w, r, forbidden("You cannot mark attendance."))
		return
	}
	type mark struct {
		row      int
		code     string
		employee uuid.UUID
		branch   uuid.UUID
		date     time.Time
		status   string
	}
	sum := attendanceSummary{ByStatus: map[string]int{}}
	var people []*attendanceOf
	err := h.companyTx(q, resAttendance, authz.Import, func(tx pgx.Tx) error {
		type emp struct {
			id, branch uuid.UUID
			name       string
			joining    time.Time
			leaving    *time.Time
		}
		byCode := map[string]emp{}
		es, err := tx.Query(q.ctx, `SELECT id, upper(code), name, branch_id, joining_date, leaving_date FROM employees`)
		if err != nil {
			return err
		}
		for es.Next() {
			var e emp
			var code string
			if err := es.Scan(&e.id, &code, &e.name, &e.branch, &e.joining, &e.leaving); err != nil {
				return err
			}
			byCode[code] = e
		}
		if err := es.Err(); err != nil {
			return err
		}
		seen := map[string]int{}
		var marks []mark
		limit := tax.Today().AddDate(0, 3, 0)
		for _, row := range rows {
			f := row.Fields
			code := strings.ToUpper(strings.TrimSpace(f["Employee code"]))
			e, found := byCode[code]
			bad := false
			if !found {
				add(row.N, "Employee code", fmt.Sprintf("No employee has the code %q.", f["Employee code"]))
				bad = true
			}
			var date time.Time
			if d, ok := csvimport.Date(f["Date"]); !ok {
				add(row.N, "Date", fmt.Sprintf("%q is not a date. Use DD-MM-YYYY.", f["Date"]))
				bad = true
			} else {
				date, _ = time.Parse(tax.DateLayout, d)
				if date.After(limit) {
					add(row.N, "Date", "Mark attendance at most three months ahead.")
					bad = true
				} else if err := ledger.CheckOpen(q.ctx, tx, q.company, date); err != nil {
					return err
				}
			}
			st := strings.ToLower(strings.TrimSpace(f["Status"]))
			status, ok := statusCodes[st]
			if st != "" && !ok {
				add(row.N, "Status", fmt.Sprintf("%q is not a status. Use P, A, HD, L, UL, H or WO.", f["Status"]))
				bad = true
			}
			if bad {
				continue
			}
			key := code + date.Format(tax.DateLayout)
			if first, dup := seen[key]; dup {
				add(row.N, "Date", fmt.Sprintf("Row %d of this file marks %s on the same day.", first, e.name))
				continue
			}
			seen[key] = row.N
			if date.Before(e.joining) || (e.leaving != nil && date.After(*e.leaving)) {
				add(row.N, "Date", e.name+" was not employed on this date.")
				continue
			}
			if !q.allowedAt(resAttendance, authz.Create, e.branch) && !q.allowedAt(resAttendance, authz.Edit, e.branch) {
				add(row.N, "Employee code", "You may not mark attendance at "+e.name+"'s branch.")
				continue
			}
			marks = append(marks, mark{row: row.N, code: code, employee: e.id, branch: e.branch, date: date, status: status})
		}
		employees := map[uuid.UUID]*attendanceOf{}
		for _, m := range marks {
			var name string
			var byLeave, locked bool
			var old *string
			err := tx.QueryRow(q.ctx, `
				SELECT e.name, a.leave_request_id IS NOT NULL, a.status,
				       EXISTS (SELECT 1 FROM payroll_runs pr WHERE pr.branch_id = e.branch_id
				                AND pr.period = date_trunc('month', $2::date)::date AND pr.status = 'approved')
				  FROM employees e LEFT JOIN attendance a ON a.employee_id = e.id AND a.att_date = $2
				 WHERE e.id = $1`, m.employee, m.date).Scan(&name, &byLeave, &old, &locked)
			if err != nil {
				return err
			}
			switch {
			case locked:
				add(m.row, "Date", "Payroll for this month is approved at "+name+"'s branch. Cancel it to change attendance.")
				continue
			case byLeave:
				add(m.row, "Status", name+" is on approved leave this day. Cancel the leave to change it.")
				continue
			case old != nil && *old != m.status && !q.allowedAt(resAttendance, authz.Edit, m.branch):
				add(m.row, "Status", "This day is already marked for "+name+"; changing a mark needs the right to edit attendance.")
				continue
			}
			sum.Rows++
			d := m.date.Format(tax.DateLayout)
			who := employees[m.employee]
			if who == nil {
				who = &attendanceOf{Row: m.row, Code: m.code, Name: name, From: d, To: d, ByStatus: map[string]int{}}
				employees[m.employee] = who
				people = append(people, who)
			}
			who.Days++
			who.From, who.To = min(who.From, d), max(who.To, d)
			if sum.From == "" || d < sum.From {
				sum.From = d
			}
			if d > sum.To {
				sum.To = d
			}
			after := m.status
			if after == "" {
				after = "present"
			}
			sum.ByStatus[after]++
			who.ByStatus[after]++
			if old != nil && *old == m.status || old == nil && m.status == "" {
				sum.Unchanged++
				continue
			}
			sum.Changed++
			who.Changed++
			if !in.Commit {
				continue
			}
			if m.status == "" {
				_, err = tx.Exec(q.ctx, `DELETE FROM attendance WHERE employee_id = $1 AND att_date = $2`, m.employee, m.date)
			} else {
				_, err = tx.Exec(q.ctx, `
					INSERT INTO attendance (company_id, branch_id, employee_id, att_date, status, marked_by)
					VALUES ($1, $2, $3, $4, $5, $6)
					ON CONFLICT (employee_id, att_date) DO UPDATE SET status = $5, branch_id = $2, marked_by = $6, marked_at = now()`,
					q.company, m.branch, m.employee, m.date, m.status, q.p.UserID)
			}
			if err != nil {
				return err
			}
		}
		sum.Employees = len(employees)
		if !in.Commit || len(errs) > 0 {
			return errDryRun
		}
		q.audit(tx, "hr.attendance_imported", "attendance", "", map[string]any{"rows": sum.Rows, "changed": sum.Changed,
			"from": sum.From, "to": sum.To})
		return nil
	})
	if err != nil && !errors.Is(err, errDryRun) {
		fail(w, r, err)
		return
	}
	if len(errs) > 0 {
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": csvimport.Sorted(errs), "summary": sum, "employees": attendanceList(people)})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []csvimport.Error{}, "summary": sum, "employees": attendanceList(people)})
}

func attendanceList(p []*attendanceOf) []attendanceOf {
	out := make([]attendanceOf, 0, len(p))
	for _, x := range p {
		out = append(out, *x)
	}
	return out
}
