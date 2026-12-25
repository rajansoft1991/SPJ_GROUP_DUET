package hr

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Attendance is one mark per employee and day. A day with no mark counts as present, so a branch
// only has to mark the exceptions. Days marked by an approved leave change only by cancelling the
// leave, and no day changes once the month's payroll for the branch is approved.

var statuses = map[string]string{
	"present": "Present", "absent": "Absent", "half_day": "Half day", "leave": "Paid leave",
	"unpaid_leave": "Unpaid leave", "holiday": "Holiday", "weekly_off": "Weekly off",
}

var statusOrder = []string{"present", "absent", "half_day", "leave", "unpaid_leave", "holiday", "weekly_off"}

func statusList() []map[string]string {
	out := []map[string]string{}
	for _, s := range statusOrder {
		out = append(out, map[string]string{"value": s, "label": statuses[s]})
	}
	return out
}

type dayRow struct {
	EmployeeID  uuid.UUID `json:"employeeId"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Designation string    `json:"designation"`
	BranchID    uuid.UUID `json:"branchId"`
	Branch      string    `json:"branch"`
	Status      *string   `json:"status"`  // nil: not marked, counts as present
	ByLeave     bool      `json:"byLeave"` // marked by an approved leave
	Locked      bool      `json:"locked"`  // the month's payroll is approved
	CanMark     bool      `json:"canMark"`
}

func (h *Handler) dayAttendance(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	date, ok := parseDate(v.Get("date"))
	if !ok {
		date = tax.Today()
	}
	branch := q.pickBranch(v.Get("branch"))
	var list []dayRow
	err := h.tx(q, resAttendance, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT e.id, e.code, e.name, e.designation, e.branch_id, b.name, a.status, a.leave_request_id IS NOT NULL,
			       EXISTS (SELECT 1 FROM payroll_runs pr WHERE pr.branch_id = e.branch_id AND pr.period = date_trunc('month', $1::date)::date
			                AND pr.status = 'approved')
			  FROM employees e JOIN branches b ON b.id = e.branch_id
			  LEFT JOIN attendance a ON a.employee_id = e.id AND a.att_date = $1
			 WHERE e.joining_date <= $1 AND (e.leaving_date IS NULL OR e.leaving_date >= $1)
			   AND ($2::uuid IS NULL OR e.branch_id = $2)
			 ORDER BY b.name, e.name`, date, branch)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (dayRow, error) {
			var d dayRow
			err := row.Scan(&d.EmployeeID, &d.Code, &d.Name, &d.Designation, &d.BranchID, &d.Branch, &d.Status, &d.ByLeave, &d.Locked)
			d.CanMark = !d.ByLeave && !d.Locked && (q.allowedAt(resAttendance, authz.Create, d.BranchID) || q.allowedAt(resAttendance, authz.Edit, d.BranchID))
			return d, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []dayRow{}
	}
	view, err := h.branches(q, resAttendance, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"date": date.Format(tax.DateLayout), "rows": list, "statuses": statusList(), "branches": view,
		"can": map[string]bool{"mark": anywhere(q.scope, resAttendance, authz.Create) || anywhere(q.scope, resAttendance, authz.Edit)},
	})
}

type markInput struct {
	Date  string `json:"date"`
	Marks []struct {
		EmployeeID uuid.UUID `json:"employeeId"`
		Status     string    `json:"status"` // "" removes the mark
	} `json:"marks"`
}

func (h *Handler) markAttendance(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in markInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	date, ok := parseDate(in.Date)
	bad := map[string]string{}
	if !ok {
		bad["date"] = "Enter the date."
	} else if date.After(tax.Today().AddDate(0, 3, 0)) {
		bad["date"] = "Mark attendance at most three months ahead."
	}
	if len(in.Marks) == 0 || len(in.Marks) > 1000 {
		bad["marks"] = "Mark at least one employee."
	}
	for i, m := range in.Marks {
		if _, ok := statuses[m.Status]; !ok && m.Status != "" {
			bad[fmt.Sprintf("marks.%d.status", i)] = "Choose a status."
		}
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	action := authz.Edit
	if !anywhere(q.scope, resAttendance, authz.Edit) {
		action = authz.Create
	}
	changed := 0
	err := h.tx(q, resAttendance, action, func(tx pgx.Tx) error {
		if err := ledger.CheckOpen(q.ctx, tx, q.company, date); err != nil {
			return err
		}
		for i, m := range in.Marks {
			var branch uuid.UUID
			var name string
			var employed, byLeave, locked bool
			var old *string
			err := tx.QueryRow(q.ctx, `
				SELECT e.branch_id, e.name, e.joining_date <= $2 AND (e.leaving_date IS NULL OR e.leaving_date >= $2),
				       a.leave_request_id IS NOT NULL, a.status,
				       EXISTS (SELECT 1 FROM payroll_runs pr WHERE pr.branch_id = e.branch_id
				                AND pr.period = date_trunc('month', $2::date)::date AND pr.status = 'approved')
				  FROM employees e LEFT JOIN attendance a ON a.employee_id = e.id AND a.att_date = $2
				 WHERE e.id = $1`, m.EmployeeID, date).Scan(&branch, &name, &employed, &byLeave, &old, &locked)
			if err != nil {
				return err
			}
			key := fmt.Sprintf("marks.%d.status", i)
			switch {
			case !q.allowedAt(resAttendance, authz.Create, branch) && !q.allowedAt(resAttendance, authz.Edit, branch):
				return forbidden("You may not mark attendance at " + name + "'s branch.")
			case old != nil && !q.allowedAt(resAttendance, authz.Edit, branch):
				return forbidden("Changing a mark already made needs the right to edit attendance.")
			case !employed:
				return invalid(map[string]string{key: name + " was not employed on this date."})
			case locked:
				return invalid(map[string]string{key: "Payroll for this month is approved at " + name + "'s branch. Cancel it to change attendance."})
			case byLeave:
				return invalid(map[string]string{key: name + " is on approved leave this day. Cancel the leave to change it."})
			}
			if old != nil && *old == m.Status || old == nil && m.Status == "" {
				continue
			}
			if m.Status == "" {
				_, err = tx.Exec(q.ctx, `DELETE FROM attendance WHERE employee_id = $1 AND att_date = $2`, m.EmployeeID, date)
			} else {
				_, err = tx.Exec(q.ctx, `
					INSERT INTO attendance (company_id, branch_id, employee_id, att_date, status, marked_by)
					VALUES ($1, $2, $3, $4, $5, $6)
					ON CONFLICT (employee_id, att_date) DO UPDATE SET status = $5, branch_id = $2, marked_by = $6, marked_at = now()`,
					q.company, branch, m.EmployeeID, date, m.Status, q.p.UserID)
			}
			if err != nil {
				return err
			}
			changed++
		}
		if changed > 0 {
			q.audit(tx, "hr.attendance_marked", "attendance", date.Format(tax.DateLayout), map[string]any{"changed": changed})
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"changed": changed})
}

type monthRow struct {
	EmployeeID uuid.UUID      `json:"employeeId"`
	Code       string         `json:"code"`
	Name       string         `json:"name"`
	Branch     string         `json:"branch"`
	Days       []string       `json:"days"` // per day of the month: a status, "" not marked, "-" not employed
	Counts     map[string]int `json:"counts"`
	PaidDays   string         `json:"paidDays"`
}

func (h *Handler) monthAttendance(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	period, err := time.Parse("2006-01", v.Get("month"))
	if err != nil {
		t := tax.Today()
		period = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	end := period.AddDate(0, 1, -1)
	branch := q.pickBranch(v.Get("branch"))
	var list []monthRow
	err = h.tx(q, resAttendance, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT e.id, e.code, e.name, b.name, e.joining_date, e.leaving_date,
			       COALESCE((SELECT jsonb_object_agg(extract(day FROM a.att_date)::int, a.status) FROM attendance a
			                  WHERE a.employee_id = e.id AND a.att_date BETWEEN $1 AND $2), '{}')
			  FROM employees e JOIN branches b ON b.id = e.branch_id
			 WHERE e.joining_date <= $2 AND (e.leaving_date IS NULL OR e.leaving_date >= $1)
			   AND ($3::uuid IS NULL OR e.branch_id = $3)
			 ORDER BY b.name, e.name`, period, end, branch)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (monthRow, error) {
			var m monthRow
			var joining time.Time
			var leaving *time.Time
			marks := map[string]string{}
			if err := row.Scan(&m.EmployeeID, &m.Code, &m.Name, &m.Branch, &joining, &leaving, &marks); err != nil {
				return m, err
			}
			m.Counts = map[string]int{}
			from, to, _ := Employed(Structure{Joining: joining, Leaving: leaving}, period)
			var d Days
			for day := 1; day <= end.Day(); day++ {
				date := period.AddDate(0, 0, day-1)
				s := marks[fmt.Sprint(day)]
				switch {
				case date.Before(from) || date.After(to):
					s = "-"
				case s == "":
					m.Counts["present"]++
				default:
					m.Counts[s]++
				}
				m.Days = append(m.Days, s)
			}
			d.Absent, d.HalfDays, d.Unpaid = m.Counts["absent"], m.Counts["half_day"], m.Counts["unpaid_leave"]
			employed := int64(to.Sub(from).Hours()/24+1) * 10
			m.PaidDays = tenths(max(employed-int64(d.Absent*10+d.HalfDays*5+d.Unpaid*10), 0))
			return m, nil
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []monthRow{}
	}
	view, err := h.branches(q, resAttendance, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"month": period.Format("2006-01"), "daysInMonth": end.Day(), "rows": list, "statuses": statusList(), "branches": view,
	})
}

// monthDays counts each employee's absent days, half days and unpaid leave in the month.
func monthDays(q *req, tx pgx.Tx, branch uuid.UUID, period time.Time) (map[uuid.UUID]Days, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT a.employee_id, count(*) FILTER (WHERE a.status = 'absent'), count(*) FILTER (WHERE a.status = 'half_day'),
		       count(*) FILTER (WHERE a.status = 'unpaid_leave')
		  FROM attendance a JOIN employees e ON e.id = a.employee_id
		 WHERE e.branch_id = $1 AND a.att_date BETWEEN $2 AND $3
		   AND a.att_date >= e.joining_date AND (e.leaving_date IS NULL OR a.att_date <= e.leaving_date)
		 GROUP BY a.employee_id`, branch, period, period.AddDate(0, 1, -1))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]Days{}
	for rows.Next() {
		var id uuid.UUID
		var d Days
		if err := rows.Scan(&id, &d.Absent, &d.HalfDays, &d.Unpaid); err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, rows.Err()
}
