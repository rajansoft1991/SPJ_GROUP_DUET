// Package notes serves credit notes against sales invoices and debit notes against purchase bills.
//
// A note always refers to one approved invoice (bill) and copies its customer (supplier), branch,
// place of supply and tax treatment, so the GST on the note mirrors the document's. Each line
// points at a line of the document and takes its discount and GST rate. A note is for a return of
// goods (the quantity comes back, or goes back, into stock) or for a price difference or other
// correction (no stock moves). What all live notes credit on a line can never be more than the
// line's taxable value, and what they return never more than its quantity.
//
// Approval numbers the note from the branch's series (HO/CN/2627/0001, HO/DN/2627/0001), moves any
// returned goods, posts the reversing entry and adds the note's total to the document's
// amount_credited, which lowers what is still owed on it. Cancelling undoes all three. A document
// with live notes cannot be cancelled.
package notes

import (
	"context"
	"errors"
	"net/http"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"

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
)

// kind describes one of the two notes and the document it reduces.
type kind struct {
	key         string // notes.kind
	resource    string // permission resource, number series doc_type, ledger and stock source
	module      string // URL module
	path        string // URL path under the module
	prefix      string // number prefix
	label       string // "credit note"
	purchase    bool
	docResource string // sales.invoice | purchase.bill
	docLabel    string // "invoice" | "bill"
	docTable    string
	lineTable   string
	lineFK      string // invoice_id | bill_id on the line table
	noteFK      string // invoice_id | bill_id on notes
	docNo       string // invoice_no | bill_no
	docDate     string // invoice_date | bill_date
	partyCol    string // customer_id | supplier_id
	partyJSON   string // customer | supplier
}

var (
	creditNote = &kind{key: "credit_note", resource: ledger.SourceCreditNote, module: "sales", path: "credit-notes", prefix: "CN",
		label: "credit note", docResource: ledger.SourceSales, docLabel: "invoice", docTable: "sales_invoices",
		lineTable: "sales_invoice_lines", lineFK: "invoice_id", noteFK: "invoice_id", docNo: "invoice_no", docDate: "invoice_date",
		partyCol: "customer_id", partyJSON: "customer"}
	debitNote = &kind{key: "debit_note", resource: ledger.SourceDebitNote, module: "purchase", path: "debit-notes", prefix: "DN",
		label: "debit note", purchase: true, docResource: ledger.SourcePurchase, docLabel: "bill", docTable: "purchase_bills",
		lineTable: "purchase_bill_lines", lineFK: "bill_id", noteFK: "bill_id", docNo: "bill_no", docDate: "bill_date",
		partyCol: "supplier_id", partyJSON: "supplier"}
	kinds = []*kind{creditNote, debitNote}
)

// Reasons of a note, with the words shown to people.
var reasons = map[string]string{
	"return": "Goods returned",
	"price":  "Price or rate difference",
	"other":  "Other correction",
}

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /sales/credit-notes and /purchase/debit-notes inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	for _, k := range kinds {
		base := "/" + k.module + "/" + k.path
		r.With(authz.Require(k.resource, authz.View)).Get(base, h.list(k))
		r.With(authz.Require(k.resource, authz.Download)).Get(base+"/export", h.export(k))
		r.With(requireAny(k.resource, authz.Create, authz.Edit)).Get(base+"/documents", h.lookupDocs(k))
		r.With(requireAny(k.resource, authz.Create, authz.Edit)).Get(base+"/documents/{docID}", h.source(k))
		r.With(authz.Require(k.resource, authz.Create)).Post(base, h.create(k))
		r.With(authz.Require(k.resource, authz.Read)).Get(base+"/{noteID}", h.get(k))
		r.With(authz.Require(k.resource, authz.Edit)).Put(base+"/{noteID}", h.update(k))
		r.With(authz.Require(k.resource, authz.Delete)).Delete(base+"/{noteID}", h.remove(k))
		r.With(authz.Require(k.resource, authz.Approve)).Post(base+"/{noteID}/approve", h.approve(k))
		r.With(authz.Require(k.resource, authz.Delete)).Post(base+"/{noteID}/cancel", h.cancel(k))
		r.With(authz.Require(k.resource, authz.Print)).Get(base+"/{noteID}/print", h.print(k))
	}
}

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
		UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: "note", EntityID: entityID,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
	})
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	if opscope.Write(w, err) {
		return
	}
	var ce *clientError
	var locked *ledger.LockedError
	var yearErr *ledger.YearError
	var closed *ledger.ClosedError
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

func issueErr(err error) error {
	var maker stock.MakerError
	if errors.As(err, &maker) {
		return conflict("maker_short", maker.Msg)
	}
	var godown stock.GodownError
	if errors.As(err, &godown) {
		return conflict("godown_short", godown.Msg)
	}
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
