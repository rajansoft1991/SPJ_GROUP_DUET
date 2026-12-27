// Package orders serves quotations, sales orders and purchase orders.
//
// The three kinds share one table and one set of handlers. Like invoices and bills they are drafts
// until approved; approval gives the next number of the branch's series for the financial year.
// An approved quotation can be turned into a sales order, an approved sales order into a draft
// sales invoice, and an approved purchase order into a draft purchase bill. Orders themselves move
// no stock and post nothing to the books.
//
// Every request runs in db.InCompanyTx, so the row-level security policies on orders and their
// lines limit it to the company and, for branch grants, to those branches.
package orders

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

// kind describes one of the three order documents.
type kind struct {
	key      string // value of orders.kind
	resource string // permission resource and number series doc_type
	module   string // URL module: sales or purchase
	path     string // URL path under the module
	prefix   string // number prefix: HO/QT/2627/0001
	label    string // "quotation", for messages
	purchase bool   // supplier instead of customer
}

var (
	quotation     = &kind{"quotation", "sales.quotation", "sales", "quotations", "QT", "quotation", false}
	salesOrder    = &kind{"sales_order", "sales.order", "sales", "orders", "SO", "sales order", false}
	purchaseOrder = &kind{"purchase_order", "purchase.order", "purchase", "orders", "PO", "purchase order", true}
	kinds         = []*kind{quotation, salesOrder, purchaseOrder}
)

const (
	resInvoice = "sales.invoice"
	resBill    = "purchase.bill"
	resReceipt = "purchase.goods_receipt"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /sales/quotations, /sales/orders and /purchase/orders inside /c/{companyID}.
// They sit next to the sales and purchase routers: chi prefers these fixed paths over their
// catch-all mounts.
func (h *Handler) Routes(r chi.Router) {
	for _, k := range kinds {
		base := "/" + k.module + "/" + k.path
		r.With(authz.Require(k.resource, authz.View)).Get(base, h.list(k))
		r.With(authz.Require(k.resource, authz.Download)).Get(base+"/export", h.export(k))
		r.With(requireAny(k.resource, authz.Create, authz.Edit)).Get(base+"/options", h.options(k))
		r.With(requireAny(k.resource, authz.Create, authz.Edit)).Get(base+"/parties", h.lookupParties(k))
		r.With(requireAny(k.resource, authz.Create, authz.Edit)).Get(base+"/items", h.lookupItems(k))
		r.With(authz.Require(k.resource, authz.Create)).Post(base, h.create(k))
		r.With(authz.Require(k.resource, authz.Read)).Get(base+"/{orderID}", h.get(k))
		r.With(authz.Require(k.resource, authz.Edit)).Put(base+"/{orderID}", h.update(k))
		r.With(authz.Require(k.resource, authz.Delete)).Delete(base+"/{orderID}", h.remove(k))
		r.With(authz.Require(k.resource, authz.Approve)).Post(base+"/{orderID}/approve", h.approve(k))
		r.With(authz.Require(k.resource, authz.Delete)).Post(base+"/{orderID}/cancel", h.cancel(k))
		r.With(authz.Require(k.resource, authz.Print)).Get(base+"/{orderID}/print", h.print(k))
		r.With(authz.Require(k.resource, authz.Read)).Post(base+"/{orderID}/convert", h.convert(k))
	}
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

func (q *req) audit(db audit.Execer, action, entityID string, details map[string]any) {
	audit.Write(q.ctx, db, audit.Entry{
		UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: "order", EntityID: entityID,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
	})
}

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

func urlID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "orderID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return uuid.Nil, false
	}
	return id, true
}

func verb(a authz.Action) string {
	switch a {
	case authz.Create:
		return "create"
	case authz.Edit:
		return "edit"
	case authz.Approve:
		return "approve"
	case authz.Delete:
		return "delete or cancel"
	case authz.Print:
		return "print"
	}
	return "open"
}

func supply(intra bool) string {
	if intra {
		return "intra"
	}
	return "inter"
}
