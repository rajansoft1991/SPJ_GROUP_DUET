// Package pos serves the point of sale: cash sessions and counter sales at stores.
//
// Sessions and sales belong to a branch, so a user whose right comes only from branch grants sees
// and changes only those branches: every request runs in db.InCompanyTx limited to the company in
// the URL and those branches, and row-level security does the rest. A sale moves stock through
// package stock and posts to Finance through package ledger, in the same transaction.
package pos

import (
	"context"
	"errors"
	"fmt"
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
	"spjerp/internal/codes"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

const (
	resSale    = "pos.sale"
	resSession = "pos.session"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /pos inside /c/{companyID}.
//
// Opening a session needs Create on cash sessions; closing one's own needs Edit, and closing
// another cashier's needs Approve. Billing needs Create on POS sales and an open session of one's
// own; cancelling a sale, while its session is open, needs Delete. Taking goods of a sale back
// (a counter return, paid back from an open session of one's own at the same store) needs Edit;
// cancelling a return, while its session is open, needs Delete.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/pos", func(r chi.Router) {
		r.With(authz.Require(resSession, authz.View)).Get("/sessions", h.listSessions)
		r.With(authz.Require(resSession, authz.Create)).Post("/sessions", h.openSession)
		r.With(authz.Require(resSession, authz.Read)).Get("/sessions/{sessionID}", h.getSession)
		r.With(requireAny(resSession, authz.Edit, authz.Approve)).Post("/sessions/{sessionID}/close", h.closeSession)

		r.With(authz.Require(resSale, authz.View)).Get("/sales", h.listSales)
		r.With(authz.Require(resSale, authz.Create)).Get("/sales/counter", h.counter)
		r.With(authz.Require(resSale, authz.Create)).Get("/sales/items", h.lookupItems)
		r.With(authz.Require(resSale, authz.Create)).Post("/sales", h.createSale)
		r.With(authz.Require(resSale, authz.Read)).Get("/sales/{saleID}", h.getSale)
		r.With(authz.Require(resSale, authz.Delete)).Post("/sales/{saleID}/cancel", h.cancelSale)
		r.With(authz.Require(resSale, authz.Print)).Post("/sales/{saleID}/print", h.printSale)
		r.With(authz.Require(resSale, authz.Edit)).Post("/sales/{saleID}/returns", h.createReturn)

		r.With(authz.Require(resSale, authz.View)).Get("/returns", h.listReturns)
		r.With(authz.Require(resSale, authz.Read)).Get("/returns/{returnID}", h.getReturn)
		r.With(authz.Require(resSale, authz.Delete)).Post("/returns/{returnID}/cancel", h.cancelReturn)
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

func (q *req) audit(db audit.Execer, action, entity, entityID string, details map[string]any) {
	audit.Write(q.ctx, db, audit.Entry{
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

func issueErr(err error) error {
	var short *stock.ShortError
	if errors.As(err, &short) {
		return conflict("short_stock", short.Msg)
	}
	var ov stock.OverrideError
	if errors.As(err, &ov) {
		return forbidden(ov.Error())
	}
	var why stock.ReasonError
	if errors.As(err, &why) {
		return invalid(map[string]string{"negativeStockReason": why.Error()})
	}
	return err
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

// money reads an amount in rupees into paise: blank is 0; negative is refused.
func money(d tax.Dec, field string, bad map[string]string) int64 {
	s := strings.TrimSpace(string(d))
	if s == "" {
		return 0
	}
	v, err := tax.ParseFixed(s, tax.ScaleMoney)
	if err != nil || v < 0 {
		bad[field] = "Enter an amount in rupees, up to 2 decimals."
		return 0
	}
	return v
}

// qtyText writes thousandths without trailing zeros: 12500 is "12.5".
func qtyText(v int64) string {
	s := tax.FormatFixed(v, tax.ScaleQty)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// nextNumber gives the next number of a series at a branch for the financial year of the date:
// AND/C2627/00001 for sales, AND/R2627/00001 for returns, AND/S2627/0001 for sessions. GST allows an
// invoice or credit note number of at most 16 characters, so the series is kept short.
func nextNumber(q *req, tx pgx.Tx, branch uuid.UUID, docType, tag string, digits int, d time.Time) (string, error) {
	var code string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`,
		branch).Scan(&code, &startMonth); err != nil {
		return "", err
	}
	fy := tax.FiscalYear(d, startMonth)
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, q.company, branch, docType, fy); err != nil {
		return "", err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
		WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		q.company, branch, docType, fy).Scan(&n); err != nil {
		return "", err
	}
	legacy := fmt.Sprintf("%s/%s%s/%0*d", code, tag, fy, digits, n)
	typ := map[string]string{"C": "PS", "R": "PR", "S": "SE"}[tag]
	issued, err := codes.IssueNumber(code, typ, fy, n, d, legacy)
	if err != nil {
		return "", conflict("number_refused", err.Error())
	}
	return issued, nil
}
