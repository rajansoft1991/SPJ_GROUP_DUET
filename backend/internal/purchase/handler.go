// Package purchase serves purchase bills (the invoices suppliers send) and suppliers.
//
// It follows the sales package: every request runs in db.InCompanyTx, limited to the company in
// the URL and, for a user whose right comes only from branch grants, to those branches, so the
// row-level security policies on the purchase tables hide everything else. The module keeps its
// own small request helpers so it can be moved out on its own later.
package purchase

import (
	"context"
	"errors"
	"net/http"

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
)

const (
	resBill     = "purchase.bill"
	resPayment  = "finance.payment"
	resSupplier = "purchase.supplier"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /purchase inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/purchase", func(r chi.Router) {
		r.With(authz.Require(resBill, authz.View)).Get("/bills", h.listBills)
		r.With(authz.Require(resBill, authz.Download)).Get("/bills/export", h.exportBills)
		r.With(requireAny(resBill, authz.Create, authz.Edit)).Get("/bills/options", h.billOptions)
		r.With(requireAny(resBill, authz.Create, authz.Edit)).Get("/bills/suppliers", h.lookupSuppliers)
		r.With(requireAny(resBill, authz.Create, authz.Edit)).Get("/bills/items", h.lookupItems)
		r.With(authz.Require(resBill, authz.Create)).Post("/bills", h.createBill)
		r.With(authz.Require(resBill, authz.Import)).Get("/bills/import/template", h.importTemplate)
		r.With(authz.Require(resBill, authz.Import)).Post("/bills/import", h.importBills)
		r.With(authz.Require(resBill, authz.Read)).Get("/bills/{billID}", h.getBill)
		r.With(authz.Require(resBill, authz.Edit)).Put("/bills/{billID}", h.updateBill)
		r.With(authz.Require(resBill, authz.Delete)).Delete("/bills/{billID}", h.deleteBill)
		r.With(authz.Require(resBill, authz.Approve)).Post("/bills/{billID}/approve", h.approveBill)
		r.With(authz.Require(resBill, authz.Delete)).Post("/bills/{billID}/cancel", h.cancelBill)
		r.With(authz.Require(resBill, authz.Print)).Get("/bills/{billID}/print", h.printBill)
		r.With(authz.Require(resBill, authz.Print)).Post("/bills/{billID}/print", h.recordPrint)

		r.With(authz.Require(resSupplier, authz.View)).Get("/suppliers", h.listSuppliers)
		r.With(authz.Require(resSupplier, authz.Create)).Post("/suppliers", h.createSupplier)
		r.With(authz.Require(resSupplier, authz.Import)).Get("/suppliers/import/template", h.supplierTemplate)
		r.With(authz.Require(resSupplier, authz.Import)).Post("/suppliers/import", h.importSuppliers)
		r.With(authz.Require(resSupplier, authz.View)).Get("/suppliers/{supplierID}/history", h.supplierHistory)
		r.With(authz.Require(resSupplier, authz.Edit)).Put("/suppliers/{supplierID}", h.updateSupplier)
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

// anyOf picks the first of the actions the caller holds somewhere, for transactions that serve either.
func anyOf(q *req, actions ...authz.Action) authz.Action {
	for _, a := range actions {
		if anywhere(q.scope, resBill, a) {
			return a
		}
	}
	return actions[0]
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

// tx runs fn limited to the company and the branches where the action is allowed.
func (h *Handler) tx(q *req, resource string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(resource, a)
	if !all && len(ids) == 0 {
		return errNoAccess
	}
	if all {
		ids = nil
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, func(tx pgx.Tx) error {
		if err := authz.LimitTx(q.ctx, tx, q.perms, resource, a); err != nil {
			return err
		}
		return fn(tx)
	})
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
	if opscope.Write(w, err) {
		return
	}
	switch {
	case errors.As(err, &ce):
		if len(ce.fields) > 0 {
			httpx.FailFields(w, ce.status, ce.code, ce.message, ce.fields)
		} else {
			httpx.Fail(w, ce.status, ce.code, ce.message)
		}
	case errors.As(err, &closed):
		httpx.Fail(w, http.StatusConflict, "ledger_closed", closed.Error())
	case errors.As(err, &locked): // the date is in a closed financial year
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
