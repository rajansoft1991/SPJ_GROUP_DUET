// Package sales serves sales invoices and customers.
//
// Every request runs in db.InCompanyTx, limited to the company in the URL and, for a user whose
// right comes only from branch grants, to those branches: the row-level security policies on the
// sales tables then hide everything else, on top of the checks made here.
package sales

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
	"spjerp/internal/mail"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
)

const (
	resInvoice  = "sales.invoice"
	resPayment  = "finance.payment"
	resCustomer = "sales.customer"
)

type Handler struct {
	pool       *pgxpool.Pool
	mail       mail.Sender
	openSecret func([]byte) ([]byte, error)
}

func NewHandler(pool *pgxpool.Pool, m mail.Sender, openSecret func([]byte) ([]byte, error)) *Handler {
	return &Handler{pool: pool, mail: m, openSecret: openSecret}
}

// Routes mounts /sales inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/sales", func(r chi.Router) {
		r.With(authz.Require(resInvoice, authz.View)).Get("/invoices", h.listInvoices)
		r.With(authz.Require(resInvoice, authz.Download)).Get("/invoices/export", h.exportInvoices)
		r.With(requireAny(resInvoice, authz.Create, authz.Edit)).Get("/invoices/options", h.invoiceOptions)
		r.With(requireAny(resInvoice, authz.Create, authz.Edit)).Get("/invoices/customers", h.lookupCustomers)
		r.With(requireAny(resInvoice, authz.Create, authz.Edit)).Get("/invoices/items", h.lookupItems)
		r.With(requireAny(resInvoice, authz.Create, authz.Edit)).Get("/invoices/vehicles", h.lookupVehicles)
		r.With(authz.Require(resInvoice, authz.Create)).Post("/invoices", h.createInvoice)
		r.With(authz.Require(resInvoice, authz.Import)).Get("/invoices/import/template", h.importTemplate)
		r.With(authz.Require(resInvoice, authz.Import)).Post("/invoices/import", h.importInvoices)
		r.With(authz.Require(resInvoice, authz.Read)).Get("/invoices/{invoiceID}", h.getInvoice)
		r.With(authz.Require(resInvoice, authz.Edit)).Put("/invoices/{invoiceID}", h.updateInvoice)
		r.With(authz.Require(resInvoice, authz.Delete)).Delete("/invoices/{invoiceID}", h.deleteInvoice)
		r.With(authz.Require(resInvoice, authz.Approve)).Post("/invoices/{invoiceID}/approve", h.approveInvoice)
		r.With(authz.Require(resInvoice, authz.Delete)).Post("/invoices/{invoiceID}/cancel", h.cancelInvoice)
		r.With(authz.Require(resInvoice, authz.Print)).Get("/invoices/{invoiceID}/print", h.printInvoice)
		r.With(authz.Require(resInvoice, authz.Print)).Post("/invoices/{invoiceID}/print", h.recordPrint)
		r.With(authz.Require(resInvoice, authz.Print)).Get("/invoices/{invoiceID}/pdf", h.invoicePDF)
		r.With(authz.Require(resInvoice, authz.Print)).Post("/invoices/{invoiceID}/email", h.emailInvoice)
		r.With(authz.Require(resInvoice, authz.View)).Get("/delivery-challans", h.listChallans)
		r.With(authz.Require(resInvoice, authz.Create)).Post("/delivery-challans", h.createChallan)
		r.With(authz.Require(resInvoice, authz.Read)).Get("/delivery-challans/{challanID}", h.getChallan)
		r.With(authz.Require(resInvoice, authz.Read)).Get("/delivery-challans/{challanID}/billable", h.billableChallan) // Duet D2.5
		r.With(authz.Require(resInvoice, authz.Approve)).Post("/delivery-challans/{challanID}/approve", h.approveChallan)
		r.With(authz.Require(resInvoice, authz.Delete)).Post("/delivery-challans/{challanID}/cancel", h.cancelChallan)

		r.With(authz.Require(resCustomer, authz.View)).Get("/customers", h.listCustomers)
		r.With(authz.Require(resCustomer, authz.Create)).Post("/customers", h.createCustomer)
		r.With(authz.Require(resCustomer, authz.Import)).Get("/customers/import/template", h.customerTemplate)
		r.With(authz.Require(resCustomer, authz.Import)).Post("/customers/import", h.importCustomers)
		r.With(authz.Require(resCustomer, authz.View)).Get("/customers/{customerID}/history", h.customerHistory)
		r.With(authz.Require(resCustomer, authz.Edit)).Put("/customers/{customerID}", h.updateCustomer)
		r.With(authz.Require(resInvoice, authz.Approve)).Post("/customers/{customerID}/credit-override", h.creditOverride)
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

func urlID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return uuid.Nil, false
	}
	return id, true
}

const dateLayout = "2006-01-02"
