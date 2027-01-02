// Package receipts serves goods receipts (GRN): the goods that arrived against an approved purchase
// order, recorded when they arrive and before, or without, the supplier's bill.
//
// A receipt always refers to one approved purchase order and copies its supplier and branch. Each
// line points at a goods line of the order and takes its rate after discount. What all approved
// receipts take from an order line never exceeds the quantity ordered. An order that already
// became a bill directly cannot also be received, and an order with receipts is billed from them.
//
// Approval numbers the receipt from the branch's series (HO/GRN/2627/0001), brings the goods into
// stock and posts them to Stock in hand against "Goods received, not billed". Make bill turns the
// part not billed yet into a draft purchase bill whose lines point back at the receipt lines; the
// bill then moves no stock for them. A receipt with live bills cannot be cancelled.
package receipts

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
	"spjerp/internal/stock"
)

const (
	resource = ledger.SourceReceipt // purchase.goods_receipt
	resOrder = "purchase.order"
	resBill  = "purchase.bill"
	base     = "/purchase/receipts"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /purchase/receipts inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.With(authz.Require(resource, authz.View)).Get(base, h.list)
	r.With(authz.Require(resource, authz.Download)).Get(base+"/export", h.exportReceipts)
	r.With(requireAny(authz.Create, authz.Edit)).Get(base+"/orders", h.lookupOrders)
	r.With(requireAny(authz.Create, authz.Edit)).Get(base+"/orders/{orderID}", h.source)
	r.With(authz.Require(resource, authz.Create)).Post(base, h.create)
	r.With(authz.Require(resource, authz.Read)).Get(base+"/{receiptID}", h.get)
	r.With(authz.Require(resource, authz.Edit)).Put(base+"/{receiptID}", h.update)
	r.With(authz.Require(resource, authz.Delete)).Delete(base+"/{receiptID}", h.remove)
	r.With(authz.Require(resource, authz.Approve)).Post(base+"/{receiptID}/approve", h.approve)
	r.With(authz.Require(resource, authz.Delete)).Post(base+"/{receiptID}/cancel", h.cancel)
	r.With(authz.Require(resource, authz.Print)).Get(base+"/{receiptID}/print", h.print)
	r.With(authz.Require(resource, authz.Read)).Post(base+"/{receiptID}/bill", h.makeBill)
}

func requireAny(actions ...authz.Action) func(http.Handler) http.Handler {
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

func anywhere(s *authz.Scope, res string, a authz.Action) bool {
	if s.Perms.Can(res, a) {
		return true
	}
	if s.Branch != nil {
		return s.Perms.CanAt(res, a, *s.Branch)
	}
	_, ids := s.Perms.Branches(res, a)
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

func (h *Handler) tx(q *req, a authz.Action, fn func(pgx.Tx) error) error {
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
		UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: "goods_receipt", EntityID: entityID,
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
	case errors.As(err, new(*stock.ShortError)):
		httpx.Fail(w, http.StatusConflict, "short_stock", err.Error())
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

func urlID(w http.ResponseWriter, r *http.Request, param string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, param))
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
