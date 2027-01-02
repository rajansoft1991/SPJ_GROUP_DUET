// Package hr serves HR (employees, attendance, leave) and payroll (settings, monthly payroll runs
// and payslips).
//
// Employees, attendance, leave and payroll runs belong to a branch, so a user whose right comes
// only from branch grants sees and changes only those branches: every request runs in
// db.InCompanyTx limited to the company in the URL and those branches, and row-level security
// does the rest. Salary is visible only to users who may view payroll runs, and can be changed only
// by users who may edit them.
package hr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/tax"
)

const (
	resEmployee   = "hr.employee"
	resAttendance = "hr.attendance"
	resLeave      = "hr.leave"
	resRun        = "payroll.run"
	resPayslip    = "payroll.payslip"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /hr and /payroll inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/hr", func(r chi.Router) {
		r.With(authz.Require(resEmployee, authz.View)).Get("/employees", h.listEmployees)
		r.With(authz.Require(resEmployee, authz.Download)).Get("/employees/export", h.exportEmployees)
		r.With(authz.Require(resEmployee, authz.Create)).Post("/employees", h.createEmployee)
		r.With(authz.Require(resEmployee, authz.Import)).Get("/employees/import/template", h.employeeTemplate)
		r.With(authz.Require(resEmployee, authz.Import)).Post("/employees/import", h.importEmployees)
		r.With(authz.Require(resEmployee, authz.Read)).Get("/employees/{employeeID}", h.getEmployee)
		r.With(authz.Require(resEmployee, authz.Edit)).Put("/employees/{employeeID}", h.updateEmployee)
		r.With(authz.Require(resEmployee, authz.Edit)).Post("/employees/{employeeID}/attachments", h.uploadEmployeeAttachment)
		r.With(authz.Require(resEmployee, authz.View), authz.ProtectDownload).Get("/employees/{employeeID}/attachments/{attachmentID}", h.downloadEmployeeAttachment)

		r.With(authz.Require(resAttendance, authz.View)).Get("/attendance", h.dayAttendance)
		r.With(requireAny(resAttendance, authz.Create, authz.Edit)).Put("/attendance", h.markAttendance)
		r.With(authz.Require(resAttendance, authz.View)).Get("/attendance/month", h.monthAttendance)
		r.With(authz.Require(resAttendance, authz.Import)).Get("/attendance/import/template", h.attendanceTemplate)
		r.With(authz.Require(resAttendance, authz.Import)).Post("/attendance/import", h.importAttendance)

		r.With(authz.Require(resLeave, authz.View)).Get("/leave/types", h.listLeaveTypes)
		r.With(authz.Require(resLeave, authz.Edit)).Post("/leave/types", h.createLeaveType)
		r.With(authz.Require(resLeave, authz.Edit)).Put("/leave/types/{typeID}", h.updateLeaveType)
		r.With(authz.Require(resLeave, authz.View)).Get("/leave", h.listLeave)
		r.With(authz.Require(resLeave, authz.View)).Get("/leave/balances", h.leaveBalances)
		r.With(authz.Require(resLeave, authz.Create)).Post("/leave", h.createLeave)
		r.With(authz.Require(resLeave, authz.Approve)).Post("/leave/{leaveID}/approve", h.decideLeave("approved"))
		r.With(authz.Require(resLeave, authz.Approve)).Post("/leave/{leaveID}/reject", h.decideLeave("rejected"))
		r.With(authz.Require(resLeave, authz.Delete)).Post("/leave/{leaveID}/cancel", h.cancelLeave)
	})
	r.Route("/payroll", func(r chi.Router) {
		r.With(authz.Require(resRun, authz.View)).Get("/settings", h.getSettings)
		r.With(authz.Require(resRun, authz.Edit)).Put("/settings", h.saveSettings)

		r.With(authz.Require(resRun, authz.View)).Get("/runs", h.listRuns)
		r.With(authz.Require(resRun, authz.Create)).Post("/runs", h.createRun)
		r.With(authz.Require(resRun, authz.Read)).Get("/runs/{runID}", h.getRun)
		r.With(authz.Require(resRun, authz.Edit)).Put("/runs/{runID}", h.updateRun)
		r.With(authz.Require(resRun, authz.Delete)).Delete("/runs/{runID}", h.deleteRun)
		r.With(authz.Require(resRun, authz.Approve)).Post("/runs/{runID}/approve", h.approveRun)
		r.With(authz.Require(resRun, authz.Delete)).Post("/runs/{runID}/cancel", h.cancelRun)
		r.With(authz.Require(resRun, authz.Download)).Get("/runs/{runID}/export", h.exportRun)
		r.With(authz.Require(resRun, authz.Download)).Get("/runs/{runID}/ecr", h.exportECR)
		r.With(authz.Require(resRun, authz.Download)).Get("/runs/{runID}/esi", h.exportESI)

		r.With(authz.Require(resPayslip, authz.View)).Get("/payslips", h.listPayslips)
		r.With(authz.Require(resPayslip, authz.Read)).Get("/payslips/{runID}/{employeeID}", h.getPayslip)
		r.With(authz.Require(resPayslip, authz.Print)).Post("/payslips/{runID}/{employeeID}/print", h.printPayslip)
		r.With(authz.Require(resRun, authz.View)).Get("/recoveries/{employeeID}", h.recoveryStatement)
	})
}

// requireAny allows the request when any one of the actions would be allowed by authz.Require.
func requireAny(resource string, actions ...authz.Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := authz.ScopeFrom(r.Context())
			for _, a := range actions {
				if s != nil && anywhere(s, resource, a) {
					next.ServeHTTP(w, r)
					return
				}
			}
			httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
		})
	}
}

// anywhere: company-wide, at the working branch, or (with no working branch) at some branch.
func anywhere(s *authz.Scope, resource string, a authz.Action) bool {
	if s.Perms.Can(resource, a) {
		return true
	}
	if s.Branch != nil {
		return s.Perms.CanAt(resource, a, *s.Branch)
	}
	_, ids := s.Perms.Branches(resource, a)
	return len(ids) > 0
}

// req is what every handler needs about the caller.
type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	scope   *authz.Scope
	perms   *authz.PermissionSet
	company uuid.UUID
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	return &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), scope: s, perms: s.Perms, company: s.Perms.Company.ID}
}

// seesSalary: the caller may view payroll runs somewhere, so may see what employees are paid.
func (q *req) seesSalary() bool { return anywhere(q.scope, resRun, authz.View) }

// editsSalary: the caller may edit payroll runs somewhere, so may change what employees are paid.
func (q *req) editsSalary() bool { return anywhere(q.scope, resRun, authz.Edit) }

// salaryAt: the caller holds the payroll right at this employee's branch (or company-wide). A
// payroll right at one branch never shows or changes the pay of staff at another (F24).
func (q *req) salaryAt(a authz.Action, branch uuid.UUID) bool { return q.allowedAt(resRun, a, branch) }

// paySeen returns the test scanEmployee uses: may the caller see this employee's pay?
func (q *req) paySeen() func(uuid.UUID) bool {
	return func(b uuid.UUID) bool { return q.salaryAt(authz.View, b) }
}

var errNoAccess = errors.New("no access")

// tx runs fn limited to the company and the branches where the action is allowed, narrowed to the
// working branch when one is chosen.
func (h *Handler) tx(q *req, resource string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(resource, a)
	if !all && len(ids) == 0 {
		return errNoAccess
	}
	if all {
		ids = nil
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, fn)
}

// companyTx runs fn over the whole company, for masters without a branch (leave types, settings).
func (h *Handler) companyTx(q *req, resource string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(resource, a)
	if !all && len(ids) == 0 {
		return errNoAccess
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, fn)
}

// allowedAt says whether the action is allowed at the branch: company-wide or by a branch grant.
func (q *req) allowedAt(resource string, a authz.Action, branch uuid.UUID) bool {
	return q.perms.Can(resource, a) || q.perms.CanAt(resource, a, branch)
}

type branchRef struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
}

// branches lists the company's active branches where the action is allowed, head office first,
// narrowed to the working branch when one is chosen.
func (h *Handler) branches(q *req, resource string, a authz.Action) ([]branchRef, error) {
	rows, err := h.pool.Query(q.ctx, `SELECT id, code, name FROM branches WHERE company_id = $1 AND is_active
		ORDER BY (kind = 'head_office') DESC, name`, q.company)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[branchRef])
	if err != nil {
		return nil, err
	}
	out := []branchRef{}
	for _, b := range list {
		if q.scope.Branch != nil && *q.scope.Branch != b.ID {
			continue
		}
		if q.allowedAt(resource, a, b.ID) {
			out = append(out, b)
		}
	}
	return out, nil
}

// pickBranch reads an optional branch filter: the working branch wins, then the one asked for.
func (q *req) pickBranch(asked string) *uuid.UUID {
	if q.scope.Branch != nil {
		return q.scope.Branch
	}
	if id, err := uuid.Parse(asked); err == nil {
		return &id
	}
	return nil
}

func (q *req) audit(db audit.Execer, action, entity, entityID string, details map[string]any) error {
	return audit.Record(q.ctx, db, audit.Entry{
		UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: entity, EntityID: entityID,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
	})
}

// fail writes the response for an error from a handler's transaction.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var ce *clientError
	var locked *ledger.LockedError
	var yearErr *ledger.YearError
	var closed *ledger.ClosedError
	switch {
	case opscope.Write(w, err):
		return
	case errors.As(err, &ce):
		if len(ce.fields) > 0 {
			httpx.FailFields(w, ce.status, ce.code, ce.message, ce.fields)
		} else {
			httpx.Fail(w, ce.status, ce.code, ce.message)
		}
	case errors.As(err, &closed):
		httpx.Fail(w, http.StatusConflict, "ledger_closed", closed.Error())
	case errors.As(err, &locked):
		httpx.Fail(w, http.StatusConflict, "period_closed", locked.Error())
	case errors.As(err, &yearErr):
		httpx.Fail(w, http.StatusConflict, yearErr.Code, yearErr.Error())
	case errors.Is(err, errNoAccess):
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
	default:
		httpx.Internal(w, r, err)
	}
}

// clientError ends a transaction with a 4xx answer.
type clientError struct {
	status  int
	code    string
	message string
	fields  map[string]string
}

func (e *clientError) Error() string { return e.message }

func invalid(fields map[string]string) error {
	return &clientError{http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields}
}

func forbidden(msg string) error {
	return &clientError{status: http.StatusForbidden, code: "forbidden", message: msg}
}

func conflict(code, msg string) error {
	return &clientError{status: http.StatusConflict, code: code, message: msg}
}

func urlID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return uuid.Nil, false
	}
	return id, true
}

// money reads an optional amount in rupees into paise: blank is 0.
func money(d tax.Dec, field string, bad map[string]string) int64 {
	s := strings.TrimSpace(string(d))
	if s == "" {
		return 0
	}
	v, err := tax.ParseFixed(s, tax.ScaleMoney)
	if err != nil {
		bad[field] = "Enter an amount in rupees, up to 2 decimals."
		return 0
	}
	return v
}

// pct reads a percentage with up to 2 decimals into hundredths, between 0 and 100.
func pct(d tax.Dec, field string, bad map[string]string) int64 {
	v, err := tax.ParseFixed(string(d), tax.ScalePct)
	if err != nil || v > 10000 {
		bad[field] = "Enter a percentage between 0 and 100, up to 2 decimals."
		return 0
	}
	return v
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse(tax.DateLayout, strings.TrimSpace(s))
	return t, err == nil
}

// tenths writes a day count kept in tenths: 175 is "17.5", 170 is "17".
func tenths(v int64) string {
	if v%10 == 0 {
		return tax.FormatFixed(v/10, 0)
	}
	return tax.FormatFixed(v, 1)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
