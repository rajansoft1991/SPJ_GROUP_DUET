// Package inventory serves items, stock on hand and the stock ledger, and the two documents of the
// store: stock adjustments and stock transfers between branches.
//
// Stock is kept per branch. Approved sales invoices, purchase bills, adjustments and transfers
// write the ledger through package stock, in the same transaction as their approval. Like the
// other modules, every request runs in db.InCompanyTx, limited to the company in the URL and, for
// a user whose right comes only from branch grants, to those branches.
package inventory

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
	"spjerp/internal/listbranch"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

const (
	resItem   = "inventory.item"
	resLedger = "inventory.stock_ledger"
	// resCost is a field-level right: purchase prices, cost rates and stock values. Without it the
	// inventory screens and reports show quantities only.
	resCost = "inventory.cost"
)

// seesCost: the caller may see purchase prices, cost rates and stock values.
func (q *req) seesCost() bool { return anywhere(q.scope, resCost, authz.View) }

// noCost is the refusal for a request that only serves costs.
func noCost() error {
	return forbidden("You do not have permission to see cost prices and stock values.")
}

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// kind describes one of the two store documents, which share their tables and code.
type kind struct {
	name     string // adjustment | transfer
	resource string // the permission resource
	prefix   string // in the number: BHW/SA/2627/0001
	noun     string // in messages
	entity   string // in the audit log
	post     func(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID, cancelled bool) error
}

var (
	adjustments = kind{"adjustment", stock.DocAdjustment, "SA", "adjustment", "stock_adjustment", stock.Adjustment}
	transfers   = kind{"transfer", stock.DocTransfer, "ST", "transfer", "stock_transfer", stock.Transfer}
)

// Routes mounts /inventory inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/inventory", func(r chi.Router) {
		r.With(authz.Require(resItem, authz.View)).Get("/items", h.listItems)
		r.With(authz.Require(resItem, authz.Download)).Get("/items/export", h.exportItems)
		r.With(authz.Require(resItem, authz.Create)).Post("/items", h.createItem)
		r.With(authz.Require(resItem, authz.Create)).Get("/items/group-products", h.listGroupProducts)
		r.With(authz.Require(resItem, authz.Import)).Get("/items/import/template", h.itemTemplate)
		r.With(authz.Require(resItem, authz.Import)).Post("/items/import", h.importItems)
		r.With(authz.Require(resItem, authz.View)).Get("/items/{itemID}/history", h.itemHistory)
		r.With(authz.Require(resItem, authz.Edit)).Put("/items/{itemID}", h.updateItem)

		r.With(authz.Require(resLedger, authz.View)).Get("/stock", h.stockSummary)
		r.With(authz.Require(resLedger, authz.Download)).Get("/stock/export", h.exportStock)
		r.With(authz.Require(resLedger, authz.View)).Get("/stock/items", h.lookupLedgerItems)
		r.With(authz.Require(resLedger, authz.View)).Get("/stock/layers", h.stockLayers)
		r.With(authz.Require(resLedger, authz.View)).Get("/product-stock", h.productStock)
		r.With(authz.Require(resLedger, authz.View)).Get("/godown-stock", h.godownStock)
		r.With(authz.Require(resLedger, authz.View)).Get("/maker-stock", h.makerStock)
		r.With(authz.Require("inventory.stock_transfer", authz.View)).Get("/godown-transfers", h.listGodownTransfers)
		r.With(authz.Require("inventory.stock_transfer", authz.Create)).Post("/godown-transfers", h.createGodownTransfer)
		r.With(authz.Require("inventory.stock_transfer", authz.Read)).Get("/godown-transfers/{transferID}", h.getGodownTransfer)
		r.With(authz.Require("inventory.stock_transfer", authz.Approve)).Post("/godown-transfers/{transferID}/approve", h.approveGodownTransfer)
		r.With(authz.Require("inventory.stock_adjustment", authz.Create)).Post("/pack-conversions", h.confirmPackConversion)
		r.With(authz.Require(resLedger, authz.View)).Get("/pack-conversions", h.listPackConversions)
		r.With(authz.Require(resLedger, authz.View)).Get("/ledger", h.ledger)
		r.With(authz.Require(resLedger, authz.Download)).Get("/ledger/export", h.exportLedger)

		for path, k := range map[string]kind{"adjustments": adjustments, "transfers": transfers} {
			d := &docs{h: h, k: k}
			res := k.resource
			r.With(authz.Require(res, authz.View)).Get("/"+path, d.list)
			r.With(requireAny(res, authz.Create, authz.Edit)).Get("/"+path+"/options", d.options)
			r.With(requireAny(res, authz.Create, authz.Edit)).Get("/"+path+"/items", d.lookupItems)
			r.With(authz.Require(res, authz.Create)).Post("/"+path, d.create)
			r.With(authz.Require(res, authz.Read)).Get("/"+path+"/{docID}", d.get)
			r.With(authz.Require(res, authz.Edit)).Put("/"+path+"/{docID}", d.update)
			r.With(authz.Require(res, authz.Delete)).Delete("/"+path+"/{docID}", d.remove)
			r.With(authz.Require(res, authz.Approve)).Post("/"+path+"/{docID}/approve", d.approve)
			r.With(authz.Require(res, authz.Delete)).Post("/"+path+"/{docID}/cancel", d.cancel)
			if k.name == "transfer" {
				r.With(requireAny(res, authz.Create, authz.Approve)).Post("/"+path+"/{docID}/receive", d.receive)
			}
			r.With(authz.Require(res, authz.Print)).Get("/"+path+"/{docID}/print", d.print)
			r.With(authz.Require(res, authz.Print)).Post("/"+path+"/{docID}/print", d.recordPrint)
		}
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
func anyOf(q *req, resource string, actions ...authz.Action) authz.Action {
	for _, a := range actions {
		if anywhere(q.scope, resource, a) {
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
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, fn)
}

// companyTx runs fn over the whole company, for masters that have no branch (items): a user who
// may edit an item anywhere edits it for every branch, and the checks on it count every branch.
func (h *Handler) companyTx(q *req, resource string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(resource, a)
	if !all && len(ids) == 0 {
		return errNoAccess
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, fn)
}

type branchInfo struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	StateCode string    `json:"stateCode"`
	GSTIN     string    `json:"gstin"` // the registration the branch uses in its state; "" when none is on record
	Active    bool      `json:"-"`
}

// companyBranches lists every branch of the company, head office first, with its GST state.
func (h *Handler) companyBranches(q *req) ([]branchInfo, error) {
	rows, err := h.pool.Query(q.ctx, `
		SELECT b.id, b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(c.tax_id, ''), b.is_active, COALESCE(b.gstin, '')
		  FROM branches b JOIN companies c ON c.id = b.company_id
		 WHERE b.company_id = $1 ORDER BY (b.kind = 'head_office') DESC, b.name`, q.company)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []branchInfo
	for rows.Next() {
		var b branchInfo
		var state, gstin, own string
		if err := rows.Scan(&b.ID, &b.Code, &b.Name, &state, &gstin, &b.Active, &own); err != nil {
			return nil, err
		}
		b.StateCode = tax.BranchTaxState(state, own, gstin)
		b.GSTIN = tax.BranchGSTIN(b.StateCode, own, gstin)
		out = append(out, b)
	}
	return out, rows.Err()
}

// stockBranches lists the branches whose stock the caller may see, narrowed to the working branch
// or to one asked for: the columns of the stock summary and the scope of the ledger.
func (h *Handler) stockBranches(q *req, a authz.Action, _ string) ([]branchInfo, error) {
	all, ids := q.perms.Branches(resLedger, a)
	list, err := h.companyBranches(q)
	if err != nil {
		return nil, err
	}
	allowed := map[uuid.UUID]bool{}
	for _, id := range ids {
		allowed[id] = true
	}
	want, msg := listbranch.Parse(q.r, q.scope.Branch)
	if msg != "" {
		return nil, errBadBranch
	}
	if want != nil {
		found := false
		for _, b := range list {
			if b.ID == *want && b.Active && (all || allowed[b.ID]) {
				found = true
			}
		}
		if !found {
			return nil, errBadBranch
		}
	}
	out := []branchInfo{}
	for _, b := range list {
		if (all || allowed[b.ID]) && (want == nil || *want == b.ID) {
			out = append(out, b)
		}
	}
	return out, nil
}

// errBadBranch is a branch filter that is not a branch this caller may see. An omitted filter
// means every such branch. A wrong filter is refused, so it cannot be read as all of them.
var errBadBranch = errors.New("bad branch")

func branchIDs(list []branchInfo) []uuid.UUID {
	ids := make([]uuid.UUID, len(list))
	for i, b := range list {
		ids[i] = b.ID
	}
	return ids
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

type ref struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}
