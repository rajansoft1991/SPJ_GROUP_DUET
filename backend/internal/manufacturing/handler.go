// Package manufacturing serves bills of materials and production orders.
//
// A bill of materials belongs to the company; a production order belongs to a branch, so a user
// whose right comes only from branch grants sees and changes only those branches: every request
// runs in db.InCompanyTx limited to the company in the URL and those branches, and row-level
// security does the rest. Completing a production order moves stock through package stock and
// posts to Finance through package ledger, in the same transaction.
package manufacturing

import (
	"context"
	"errors"
	"net/http"
	"strings"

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
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

const (
	resBOM   = "manufacturing.bom"
	resOrder = "manufacturing.production_order"
	// resCost is the same field-level right inventory uses: purchase prices, cost rates and stock values.
	resCost = "inventory.cost"
)

// seesCost: the caller may see BOM rates, overhead and production costs.
func (q *req) seesCost() bool { return anywhere(q.scope, resCost, authz.View) }

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /manufacturing inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/manufacturing", func(r chi.Router) {
		r.With(authz.Require(resBOM, authz.View)).Get("/boms", h.listBOMs)
		r.With(requireAny(resBOM, authz.Create, authz.Edit)).Get("/boms/items", h.lookupBOMItems)
		r.With(authz.Require(resBOM, authz.Create)).Post("/boms", h.createBOM)
		r.With(authz.Require(resBOM, authz.Read)).Get("/boms/{bomID}", h.getBOM)
		r.With(authz.Require(resBOM, authz.Edit)).Put("/boms/{bomID}", h.updateBOM)
		r.With(authz.Require(resBOM, authz.Delete)).Delete("/boms/{bomID}", h.deleteBOM)

		r.With(authz.Require(resOrder, authz.View)).Get("/production", h.listOrders)
		r.With(requireAny(resOrder, authz.Create, authz.Edit)).Get("/production/options", h.orderOptions)
		r.With(requireAny(resOrder, authz.Create, authz.Edit)).Get("/production/items", h.lookupOrderItems)
		r.With(authz.Require(resOrder, authz.Create)).Post("/production", h.createOrder)
		r.With(authz.Require(resOrder, authz.Read)).Get("/production/{orderID}", h.getOrder)
		r.With(authz.Require(resOrder, authz.Edit)).Put("/production/{orderID}", h.updateOrder)
		r.With(authz.Require(resOrder, authz.Delete)).Delete("/production/{orderID}", h.deleteOrder)
		r.With(authz.Require(resOrder, authz.Approve)).Post("/production/{orderID}/complete", h.completeOrder)
		r.With(authz.Require(resOrder, authz.Delete)).Post("/production/{orderID}/cancel", h.cancelOrder)
		r.With(authz.Require(resOrder, authz.Print)).Post("/production/{orderID}/print", h.printOrder)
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

// companyTx runs fn over the whole company, for masters without a branch (bills of materials).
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

func conflict(code, msg string) error {
	return &clientError{status: http.StatusConflict, code: code, message: msg}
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
	return err
}

func urlID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return uuid.Nil, false
	}
	return id, true
}

// qty reads a quantity with up to 3 decimals, above zero, into thousandths.
func qty(d tax.Dec, field string, bad map[string]string) int64 {
	v, err := tax.ParseFixed(strings.TrimSpace(string(d)), tax.ScaleQty)
	if err != nil || v <= 0 {
		bad[field] = "Enter a quantity above zero, up to 3 decimals."
		return 0
	}
	return v
}

// money reads an optional amount in rupees into paise: blank is 0.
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
