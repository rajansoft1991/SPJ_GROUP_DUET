package hr

import (
	"errors"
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
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Leave types are company masters with a yearly quota (calendar year). A leave request is pending
// until approved or rejected. Approval marks its days in attendance: paid leave as "leave", unpaid
// leave as "unpaid_leave" (or "half_day" for half a day), skipping days already marked as holidays
// or weekly offs. Cancelling an approved leave removes those marks.

var defaultLeaveTypes = []struct {
	code, name string
	quota      string
	paid       bool
}{
	{"CL", "Casual leave", "12", true},
	{"SL", "Sick leave", "12", true},
	{"EL", "Earned leave", "15", true},
	{"LOP", "Leave without pay", "0", false},
}

type leaveType struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Quota    string    `json:"annualQuota"`
	Paid     bool      `json:"paid"`
	IsActive bool      `json:"isActive"`
}

// ensureLeaveTypes gives a company the default leave types the first time they are needed.
func ensureLeaveTypes(q *req, tx pgx.Tx) error {
	var n int
	if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM leave_types`).Scan(&n); err != nil || n > 0 {
		return err
	}
	for _, t := range defaultLeaveTypes {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO leave_types (id, company_id, code, name, annual_quota, paid)
			VALUES ($1, $2, $3, $4, $5::numeric, $6) ON CONFLICT DO NOTHING`, id, q.company, t.code, t.name, t.quota, t.paid); err != nil {
			return err
		}
	}
	return nil
}

func loadLeaveTypes(q *req, tx pgx.Tx) ([]leaveType, error) {
	if err := ensureLeaveTypes(q, tx); err != nil {
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `SELECT id, code, name, annual_quota::text, paid, is_active FROM leave_types ORDER BY is_active DESC, code`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[leaveType])
}

func (h *Handler) listLeaveTypes(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var list []leaveType
	err := h.companyTx(q, resLeave, authz.View, func(tx pgx.Tx) error {
		var err error
		list, err = loadLeaveTypes(q, tx)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"types": list, "can": map[string]bool{"edit": anywhere(q.scope, resLeave, authz.Edit)}})
}

type leaveTypeInput struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Quota    tax.Dec `json:"annualQuota"`
	Paid     bool    `json:"paid"`
	IsActive *bool   `json:"isActive"`
}

var leaveCode = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,9}$`)

func (in *leaveTypeInput) check() (int64, map[string]string) {
	in.Code, in.Name = strings.ToUpper(strings.TrimSpace(in.Code)), strings.TrimSpace(in.Name)
	bad := map[string]string{}
	if !leaveCode.MatchString(in.Code) {
		bad["code"] = "Use up to 10 capital letters or digits, starting with a letter."
	}
	if in.Name == "" || httpx.CharCount(in.Name) > 60 {
		bad["name"] = "Enter a name."
	}
	quota, err := tax.ParseFixed(strings.TrimSpace(string(in.Quota)), 1)
	if strings.TrimSpace(string(in.Quota)) == "" {
		quota, err = 0, nil
	}
	if err != nil || quota > 3660 || quota%5 != 0 {
		bad["annualQuota"] = "Enter the days a year in whole or half days, or 0 for no limit."
	}
	return quota, bad
}

func (h *Handler) createLeaveType(w http.ResponseWriter, r *http.Request) {
	h.saveLeaveType(w, r, uuid.Nil)
}

func (h *Handler) updateLeaveType(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "typeID")
	if ok {
		h.saveLeaveType(w, r, id)
	}
}

func (h *Handler) saveLeaveType(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	q := begin(r)
	// The code field is read as sent: left out, null or a string (CR1-2).
	var sent struct {
		leaveTypeInput
		Code codes.Sent `json:"code"`
	}
	if !httpx.Decode(w, r, &sent) {
		return
	}
	in := sent.leaveTypeInput
	in.Code = sent.Code.Value
	quota, bad := in.check()
	if id != uuid.Nil {
		delete(bad, "code") // a code is never re-checked on edit; it is locked
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	active := in.IsActive == nil || *in.IsActive
	var key *uuid.UUID
	if id == uuid.Nil {
		k, err := uuid.Parse(strings.TrimSpace(r.Header.Get("Idempotency-Key")))
		if err != nil {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
				"idempotencyKey": "This leave type needs a safe request identity. Reload the page and try again.",
			})
			return
		}
		key = &k
	}
	err := h.companyTx(q, resLeave, authz.Edit, func(tx pgx.Tx) error {
		var err error
		if id == uuid.Nil {
			held, err := idem.Hold(q.ctx, tx, q.company, key, httpx.Raw(r))
			if err != nil {
				return err
			}
			if held {
				replay, err := idem.Load(q.ctx, tx, q.company, *key)
				if err != nil {
					return err
				}
				if replay == "" {
					return errors.New("the earlier leave type left no answer")
				}
				parsed, err := uuid.Parse(replay)
				if err != nil {
					return err
				}
				id = parsed
				return nil
			}
			if id, err = uuid.NewV7(); err != nil {
				return err
			}
			_, err = tx.Exec(q.ctx, `INSERT INTO leave_types (id, company_id, code, name, annual_quota, paid, is_active)
				VALUES ($1, $2, $3, $4, $5::numeric, $6, $7)`, id, q.company, in.Code, in.Name, tax.FormatFixed(quota, 1), in.Paid, active)
			if err != nil {
				var pg *pgconn.PgError
				if errors.As(err, &pg) && pg.Code == "23505" {
					return invalid(map[string]string{"code": "Another leave type has this code."})
				}
				return err
			}
			q.audit(tx, "hr.leave_type_saved", "leave_type", id.String(), map[string]any{
				"code": in.Code, "name": in.Name, "annualQuota": tax.FormatFixed(quota, 1), "paid": in.Paid, "active": active})
			return idem.Save(q.ctx, tx, q.company, *key, id.String())
		} else {
			// A code is locked once created (CODE-LOCK-01): the edit may only repeat it.
			var stored string
			if err := tx.QueryRow(q.ctx, `SELECT code FROM leave_types WHERE id = $1 FOR UPDATE`, id).Scan(&stored); err != nil {
				return err
			}
			if !sent.Code.Keeps(stored) {
				return invalid(map[string]string{"code": codes.MsgLocked})
			}
			in.Code = stored
			var tag pgconn.CommandTag
			tag, err = tx.Exec(q.ctx, `UPDATE leave_types SET code = $2, name = $3, annual_quota = $4::numeric, paid = $5, is_active = $6
				WHERE id = $1`, id, in.Code, in.Name, tax.FormatFixed(quota, 1), in.Paid, active)
			if err == nil && tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return invalid(map[string]string{"code": "Another leave type has this code."})
		}
		if err != nil {
			return err
		}
		q.audit(tx, "hr.leave_type_saved", "leave_type", id.String(), map[string]any{
			"code": in.Code, "name": in.Name, "annualQuota": tax.FormatFixed(quota, 1), "paid": in.Paid, "active": active})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id})
}

type leaveRequest struct {
	ID         uuid.UUID  `json:"id"`
	EmployeeID uuid.UUID  `json:"employeeId"`
	Employee   string     `json:"employee"`
	Code       string     `json:"employeeCode"`
	BranchID   uuid.UUID  `json:"branchId"`
	Branch     string     `json:"branch"`
	TypeCode   string     `json:"typeCode"`
	Type       string     `json:"type"`
	Paid       bool       `json:"paid"`
	From       string     `json:"fromDate"`
	To         string     `json:"toDate"`
	HalfDay    bool       `json:"halfDay"`
	Days       string     `json:"days"`
	Reason     string     `json:"reason"`
	Status     string     `json:"status"`
	Note       string     `json:"decisionNote"`
	CreatedBy  string     `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
	DecidedBy  *string    `json:"decidedBy"`
	DecidedAt  *time.Time `json:"decidedAt"`
	CanDecide  bool       `json:"canDecide"`
	CanCancel  bool       `json:"canCancel"`
}

func (h *Handler) listLeave(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	if status != "pending" && status != "approved" && status != "rejected" && status != "cancelled" {
		status = ""
	}
	year, err := strconv.Atoi(v.Get("year"))
	if err != nil || year < 2000 || year > 2100 {
		year = tax.Today().Year()
	}
	search := strings.TrimSpace(v.Get("q"))
	if httpx.CharCount(search) > 80 {
		search = httpx.ClipChars(search, 80)
	}
	var list []leaveRequest
	var types []leaveType
	err = h.tx(q, resLeave, authz.View, func(tx pgx.Tx) error {
		var err error
		if types, err = loadLeaveTypes(q, tx); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.id, e.id, e.name, e.code, l.branch_id, b.name, t.code, t.name, t.paid, l.from_date, l.to_date, l.half_day,
			       l.days::text, l.reason, l.status, l.decision_note, cu.full_name, l.created_at, du.full_name, l.decided_at
			  FROM leave_requests l
			  JOIN employees e ON e.id = l.employee_id
			  JOIN branches b ON b.id = l.branch_id
			  JOIN leave_types t ON t.id = l.leave_type_id
			  JOIN users cu ON cu.id = l.created_by
			  LEFT JOIN users du ON du.id = l.decided_by
			 WHERE ($1 = '' OR l.status = $1) AND extract(year FROM l.from_date) = $2
			   AND ($3::uuid IS NULL OR l.branch_id = $3)
			   AND ($4 = '' OR e.name ILIKE '%' || $4 || '%' OR e.code ILIKE $4 || '%')
			 ORDER BY (l.status = 'pending') DESC, l.from_date DESC, l.created_at DESC
			 LIMIT 500`, status, year, q.pickBranch(v.Get("branch")), search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (leaveRequest, error) {
			var l leaveRequest
			var from, to time.Time
			err := row.Scan(&l.ID, &l.EmployeeID, &l.Employee, &l.Code, &l.BranchID, &l.Branch, &l.TypeCode, &l.Type, &l.Paid,
				&from, &to, &l.HalfDay, &l.Days, &l.Reason, &l.Status, &l.Note, &l.CreatedBy, &l.CreatedAt, &l.DecidedBy, &l.DecidedAt)
			l.From, l.To = from.Format(tax.DateLayout), to.Format(tax.DateLayout)
			l.Days = strings.TrimSuffix(l.Days, ".0")
			l.CanDecide = l.Status == "pending" && q.allowedAt(resLeave, authz.Approve, l.BranchID)
			l.CanCancel = (l.Status == "pending" || l.Status == "approved") && q.allowedAt(resLeave, authz.Delete, l.BranchID)
			return l, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []leaveRequest{}
	}
	view, err := h.branches(q, resLeave, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"requests": list, "types": types, "year": year, "branches": view,
		"can": map[string]bool{
			"create":  anywhere(q.scope, resLeave, authz.Create),
			"approve": anywhere(q.scope, resLeave, authz.Approve),
			"edit":    anywhere(q.scope, resLeave, authz.Edit),
		},
	})
}

type leaveInput struct {
	EmployeeID string `json:"employeeId"`
	TypeID     string `json:"typeId"`
	From       string `json:"fromDate"`
	To         string `json:"toDate"`
	HalfDay    bool   `json:"halfDay"`
	Reason     string `json:"reason"`
}

func (h *Handler) createLeave(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in leaveInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	employeeID, err := uuid.Parse(in.EmployeeID)
	if err != nil {
		bad["employeeId"] = "Choose the employee."
	}
	typeID, err := uuid.Parse(in.TypeID)
	if err != nil {
		bad["typeId"] = "Choose the type of leave."
	}
	from, ok := parseDate(in.From)
	if !ok {
		bad["fromDate"] = "Enter the first day of leave."
	}
	to, ok := parseDate(in.To)
	if in.HalfDay || strings.TrimSpace(in.To) == "" {
		to, ok = from, true
	}
	switch {
	case !ok:
		bad["toDate"] = "Enter the last day of leave."
	case to.Before(from):
		bad["toDate"] = "The last day cannot be before the first."
	case to.Year() != from.Year():
		bad["toDate"] = "Split leave that crosses the new year into two requests."
	case to.Sub(from) > 90*24*time.Hour:
		bad["toDate"] = "Ask for at most 90 days at a time."
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if httpx.CharCount(in.Reason) > 500 {
		bad["reason"] = "Use at most 500 characters."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	k, err := uuid.Parse(strings.TrimSpace(r.Header.Get("Idempotency-Key")))
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This leave request needs a safe request identity. Reload the page and try again.",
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
	var days int64 // tenths
	err = h.tx(q, resLeave, authz.Create, func(tx pgx.Tx) error {
		held, err := idem.Hold(q.ctx, tx, q.company, key, httpx.Raw(r))
		if err != nil {
			return err
		}
		if held {
			replay, err := idem.Load(q.ctx, tx, q.company, *key)
			if err != nil {
				return err
			}
			if replay == "" {
				return errors.New("the earlier leave request left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id, status = parsed, http.StatusOK
			return tx.QueryRow(q.ctx, `SELECT (days * 10)::bigint FROM leave_requests WHERE id = $1`, id).Scan(&days)
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, from); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, to); err != nil {
			return err
		}
		if err := ensureLeaveTypes(q, tx); err != nil {
			return err
		}
		var branch uuid.UUID
		var name string
		var employed bool
		err = tx.QueryRow(q.ctx, `SELECT branch_id, name, joining_date <= $2 AND (leaving_date IS NULL OR leaving_date >= $3)
			FROM employees WHERE id = $1`, employeeID, from, to).Scan(&branch, &name, &employed)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid(map[string]string{"employeeId": "Choose the employee."})
		}
		if err != nil {
			return err
		}
		if !q.allowedAt(resLeave, authz.Create, branch) {
			return forbidden("You may not add leave for employees at this branch.")
		}
		if !employed {
			return invalid(map[string]string{"fromDate": name + " is not employed on all of these days."})
		}
		var typeName string
		var quota int64
		var active bool
		err = tx.QueryRow(q.ctx, `SELECT name, (annual_quota * 10)::bigint, is_active FROM leave_types WHERE id = $1`, typeID).Scan(&typeName, &quota, &active)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !active {
			return invalid(map[string]string{"typeId": "Choose an active type of leave."})
		}
		if err != nil {
			return err
		}
		// Days already marked as holidays or weekly offs are not leave.
		var off int64
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM attendance WHERE employee_id = $1 AND att_date BETWEEN $2 AND $3
			AND status IN ('holiday','weekly_off')`, employeeID, from, to).Scan(&off); err != nil {
			return err
		}
		days = (int64(to.Sub(from).Hours()/24) + 1 - off) * 10
		if in.HalfDay {
			days = min(days, 5)
		}
		if days <= 0 {
			return invalid(map[string]string{"fromDate": "Every day asked for is already a holiday or weekly off."})
		}
		var overlap int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM leave_requests WHERE employee_id = $1 AND status IN ('pending','approved')
			AND from_date <= $3 AND to_date >= $2`, employeeID, from, to).Scan(&overlap); err != nil {
			return err
		}
		if overlap > 0 {
			return invalid(map[string]string{"fromDate": name + " already has leave asked for or approved on some of these days."})
		}
		if quota > 0 {
			var taken int64
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(days * 10), 0)::bigint FROM leave_requests WHERE employee_id = $1 AND leave_type_id = $2
				AND status IN ('pending','approved') AND extract(year FROM from_date) = $3`, employeeID, typeID, from.Year()).Scan(&taken); err != nil {
				return err
			}
			if taken+days > quota {
				return invalid(map[string]string{"typeId": name + " has " + tenths(max(quota-taken, 0)) + " days of " + typeName +
					" left this year, counting requests still pending."})
			}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO leave_requests (id, company_id, branch_id, employee_id, leave_type_id, from_date, to_date,
			half_day, days, reason, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10, $11)`,
			id, q.company, branch, employeeID, typeID, from, to, in.HalfDay, tax.FormatFixed(days, 1), in.Reason, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "hr.leave_requested", "leave_request", id.String(), map[string]any{
			"employee": name, "type": typeName, "from": from.Format(tax.DateLayout), "to": to.Format(tax.DateLayout), "days": tenths(days)})
		return idem.Save(q.ctx, tx, q.company, *key, id.String())
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "days": tenths(days)})
}

type leaveRow struct {
	branch, employee uuid.UUID
	name, typeName   string
	paid, half       bool
	from, to         time.Time
	status           string
}

func loadLeave(q *req, tx pgx.Tx, id uuid.UUID) (leaveRow, error) {
	var l leaveRow
	err := tx.QueryRow(q.ctx, `SELECT l.branch_id, l.employee_id, e.name, t.name, t.paid, l.half_day, l.from_date, l.to_date, l.status
		FROM leave_requests l JOIN employees e ON e.id = l.employee_id JOIN leave_types t ON t.id = l.leave_type_id
		WHERE l.id = $1 FOR UPDATE OF l`, id).Scan(&l.branch, &l.employee, &l.name, &l.typeName, &l.paid, &l.half, &l.from, &l.to, &l.status)
	return l, err
}

// payrollApproved says whether an approved payroll run at the branch covers any month of the range.
func payrollApproved(q *req, tx pgx.Tx, branch uuid.UUID, from, to time.Time) (bool, error) {
	var n int
	err := tx.QueryRow(q.ctx, `SELECT count(*) FROM payroll_runs WHERE branch_id = $1 AND status = 'approved'
		AND period BETWEEN date_trunc('month', $2::date)::date AND $3`, branch, from, to).Scan(&n)
	return n > 0, err
}

type decisionInput struct {
	Note string `json:"note"`
}

func (h *Handler) decideLeave(decision string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		id, ok := urlID(w, r, "leaveID")
		if !ok {
			return
		}
		var in decisionInput
		if r.ContentLength > 0 && !httpx.Decode(w, r, &in) {
			return
		}
		in.Note = strings.TrimSpace(in.Note)
		if httpx.CharCount(in.Note) > 500 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"note": "Use at most 500 characters."})
			return
		}
		err := h.tx(q, resLeave, authz.Approve, func(tx pgx.Tx) error {
			l, err := loadLeave(q, tx, id)
			if err != nil {
				return err
			}
			if !q.allowedAt(resLeave, authz.Approve, l.branch) {
				return forbidden("You may not decide leave at this branch.")
			}
			if l.status != "pending" {
				return conflict("not_pending", "This request is already "+l.status+".")
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, l.from); err != nil {
				return err
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, l.to); err != nil {
				return err
			}
			if decision == "approved" {
				if locked, err := payrollApproved(q, tx, l.branch, l.from, l.to); err != nil || locked {
					if err != nil {
						return err
					}
					return conflict("payroll_approved", "Payroll is approved for a month of this leave. Cancel that payroll run first.")
				}
				status := "leave"
				switch {
				case !l.paid && l.half:
					status = "half_day"
				case !l.paid:
					status = "unpaid_leave"
				}
				if _, err := tx.Exec(q.ctx, `
					INSERT INTO attendance (company_id, branch_id, employee_id, att_date, status, leave_request_id, marked_by)
					SELECT $1, $2, $3, d::date, $6, $7, $8 FROM generate_series($4::date, $5::date, interval '1 day') d
					ON CONFLICT (employee_id, att_date) DO UPDATE SET status = EXCLUDED.status, leave_request_id = EXCLUDED.leave_request_id,
					  marked_by = EXCLUDED.marked_by, marked_at = now()
					  WHERE attendance.status NOT IN ('holiday','weekly_off')`,
					q.company, l.branch, l.employee, l.from, l.to, status, id, q.p.UserID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE leave_requests SET status = $2, decision_note = $3, decided_by = $4, decided_at = now()
				WHERE id = $1`, id, decision, in.Note, q.p.UserID); err != nil {
				return err
			}
			q.audit(tx, "hr.leave_"+decision, "leave_request", id.String(), map[string]any{"employee": l.name, "type": l.typeName})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "status": decision})
	}
}

func (h *Handler) cancelLeave(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "leaveID")
	if !ok {
		return
	}
	var in decisionInput
	if r.ContentLength > 0 && !httpx.Decode(w, r, &in) {
		return
	}
	err := h.tx(q, resLeave, authz.Delete, func(tx pgx.Tx) error {
		l, err := loadLeave(q, tx, id)
		if err != nil {
			return err
		}
		if !q.allowedAt(resLeave, authz.Delete, l.branch) {
			return forbidden("You may not cancel leave at this branch.")
		}
		if l.status != "pending" && l.status != "approved" {
			return conflict("not_open", "This request is already "+l.status+".")
		}
		if l.status == "approved" {
			if locked, err := payrollApproved(q, tx, l.branch, l.from, l.to); err != nil || locked {
				if err != nil {
					return err
				}
				return conflict("payroll_approved", "Payroll is approved for a month of this leave. Cancel that payroll run first.")
			}
			if _, err := tx.Exec(q.ctx, `DELETE FROM attendance WHERE leave_request_id = $1`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE leave_requests SET status = 'cancelled', decision_note = $2, decided_by = $3, decided_at = now()
			WHERE id = $1`, id, strings.TrimSpace(in.Note), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "hr.leave_cancelled", "leave_request", id.String(), map[string]any{"employee": l.name, "type": l.typeName, "was": l.status})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
}

type balance struct {
	EmployeeID uuid.UUID          `json:"employeeId"`
	Code       string             `json:"code"`
	Name       string             `json:"name"`
	Branch     string             `json:"branch"`
	Types      map[string]typeBal `json:"types"` // by leave type id
}

type typeBal struct {
	Quota   string  `json:"quota"`
	Taken   string  `json:"taken"`
	Pending string  `json:"pending"`
	Left    *string `json:"left"` // nil when the type has no limit
}

func (h *Handler) leaveBalances(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	year, err := strconv.Atoi(v.Get("year"))
	if err != nil || year < 2000 || year > 2100 {
		year = tax.Today().Year()
	}
	var list []balance
	var types []leaveType
	err = h.tx(q, resLeave, authz.View, func(tx pgx.Tx) error {
		var err error
		if types, err = loadLeaveTypes(q, tx); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT e.id, e.code, e.name, b.name, t.id, (t.annual_quota * 10)::bigint,
			       (COALESCE(sum(l.days) FILTER (WHERE l.status = 'approved'), 0) * 10)::bigint,
			       (COALESCE(sum(l.days) FILTER (WHERE l.status = 'pending'), 0) * 10)::bigint
			  FROM employees e JOIN branches b ON b.id = e.branch_id
			  CROSS JOIN leave_types t
			  LEFT JOIN leave_requests l ON l.employee_id = e.id AND l.leave_type_id = t.id AND extract(year FROM l.from_date) = $1::int
			 WHERE t.is_active AND e.joining_date <= make_date($1::int, 12, 31) AND (e.leaving_date IS NULL OR e.leaving_date >= make_date($1::int, 1, 1))
			   AND ($2::uuid IS NULL OR e.branch_id = $2)
			 GROUP BY e.id, b.name, t.id
			 ORDER BY b.name, e.name`, year, q.pickBranch(v.Get("branch")))
		if err != nil {
			return err
		}
		defer rows.Close()
		index := map[uuid.UUID]int{}
		for rows.Next() {
			var e balance
			var typeID uuid.UUID
			var quota, taken, pending int64
			if err := rows.Scan(&e.EmployeeID, &e.Code, &e.Name, &e.Branch, &typeID, &quota, &taken, &pending); err != nil {
				return err
			}
			i, ok := index[e.EmployeeID]
			if !ok {
				e.Types = map[string]typeBal{}
				list = append(list, e)
				i = len(list) - 1
				index[e.EmployeeID] = i
			}
			b := typeBal{Quota: tenths(quota), Taken: tenths(taken), Pending: tenths(pending)}
			if quota > 0 {
				left := tenths(quota - taken - pending)
				b.Left = &left
			}
			list[i].Types[typeID.String()] = b
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []balance{}
	}
	active := []leaveType{}
	for _, t := range types {
		if t.IsActive {
			active = append(active, t)
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"year": year, "types": active, "employees": list})
}
