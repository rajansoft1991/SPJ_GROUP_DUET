// Package finance serves the chart of accounts, account ledgers, journal entries (manual vouchers and
// the postings of documents), receipts and payments against invoices and bills, bank
// reconciliation, year-end closing, the financial statements (trial balance, profit and loss,
// balance sheet) and the GST returns GSTR-1 and GSTR-3B.
//
// Postings are written by package ledger when documents are approved or cancelled. Manual journal
// vouchers follow the lifecycle of every other document: a draft until approved, numbered from the
// branch's series on approval, cancelled only by a reversing entry. Like the other modules, every
// request runs in db.InCompanyTx, limited to the company in the URL and, for a user whose right comes
// only from branch grants, to those branches: row-level security keeps their lines out of sight.
package finance

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/listbranch"
	"spjerp/internal/tax"
)

const (
	resAccount    = "finance.account"
	resJournal    = "finance.journal"
	resStatements = "reports.finance"
)

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /finance and /reports/finance inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/finance", func(r chi.Router) {
		r.With(authz.Require(resAccount, authz.View)).Get("/accounts", h.listAccounts)
		r.With(authz.Require(resAccount, authz.Download)).Get("/accounts/export", h.exportAccounts)
		r.With(authz.Require(resAccount, authz.Create)).Post("/accounts", h.createAccount)
		r.With(authz.Require(resAccount, authz.Edit)).Put("/accounts/{accountID}", h.updateAccount)
		r.With(authz.Require(resAccount, authz.View)).Get("/accounts/{accountID}/bank", h.getBankAccess)
		r.With(authz.Require(resAccount, authz.Edit)).Put("/accounts/{accountID}/bank", h.saveBankAccess)
		r.With(authz.Require(resAccount, authz.Read)).Get("/accounts/{accountID}/ledger", h.accountLedger)
		r.With(authz.Require(resAccount, authz.Download)).Get("/accounts/{accountID}/ledger/export", h.exportLedger)
		r.With(authz.Require(resAccount, authz.Read)).Get("/parties", h.lookupParties)

		r.With(authz.Require(resJournal, authz.View)).Get("/journals", h.listJournals)
		r.With(authz.Require(resJournal, authz.View)).Get("/day-book", h.dayBook)
		r.With(authz.Require(resJournal, authz.Download)).Get("/day-book/export", h.exportDayBook)
		r.With(authz.Require(resJournal, authz.Download)).Get("/journals/export", h.exportJournals)
		r.With(requireAny(resJournal, authz.Create, authz.Edit)).Get("/journals/options", h.journalOptions)
		r.With(requireAny(resJournal, authz.Create, authz.Edit)).Get("/journals/parties", h.lookupParties)
		r.With(authz.Require(resJournal, authz.Create)).Post("/journals", h.createJournal)
		r.With(authz.Require(resJournal, authz.Import)).Get("/journals/import/template", h.journalTemplate)
		r.With(authz.Require(resJournal, authz.Import), authz.Require(resJournal, authz.Create)).Post("/journals/import", h.importJournals)
		r.With(authz.Require(resJournal, authz.Read)).Get("/journals/{entryID}", h.getJournal)
		r.With(authz.Require(resJournal, authz.Edit)).Put("/journals/{entryID}", h.updateJournal)
		r.With(authz.Require(resJournal, authz.Delete)).Delete("/journals/{entryID}", h.deleteJournal)
		r.With(authz.Require(resJournal, authz.Approve)).Post("/journals/{entryID}/approve", h.approveJournal)
		r.With(authz.Require(resJournal, authz.Delete)).Post("/journals/{entryID}/cancel", h.cancelJournal)
		r.With(authz.Require(resJournal, authz.Print)).Get("/journals/{entryID}/print", h.printJournal)
		r.With(authz.Require(resJournal, authz.Print)).Post("/journals/{entryID}/print", h.recordJournalPrint)
		r.With(authz.Require(resJournal, authz.Read)).Get("/journals/{entryID}/allocations", h.listAllocations)
		r.With(authz.Require(resJournal, authz.Approve)).Post("/journals/{entryID}/allocations", h.createAllocation)
		r.With(authz.Require(resJournal, authz.Delete)).Post("/allocations/{allocationID}/reverse", h.reverseAllocation)

		r.With(authz.Require(resPayment, authz.View)).Get("/payments", h.listPayments)
		r.With(authz.Require(resPayment, authz.Download)).Get("/payments/export", h.exportPayments)
		r.With(requireAny(resPayment, authz.Create, authz.Edit)).Get("/payments/options", h.paymentOptions)
		r.With(requireAny(resPayment, authz.Create, authz.Edit)).Get("/payments/parties", h.lookupParties)
		r.With(requireAny(resPayment, authz.Create, authz.Edit)).Get("/payments/open-documents", h.openDocuments)
		r.With(authz.Require(resPayment, authz.Create)).Post("/payments", h.createPayment)
		r.With(authz.Require(resPayment, authz.Read)).Get("/payments/{paymentID}", h.getPayment)
		r.With(authz.Require(resPayment, authz.Edit)).Put("/payments/{paymentID}", h.updatePayment)
		r.With(authz.Require(resPayment, authz.Delete)).Delete("/payments/{paymentID}", h.deletePayment)
		r.With(authz.Require(resPayment, authz.Approve)).Post("/payments/{paymentID}/approve", h.approvePayment)
		r.With(authz.Require(resPayment, authz.Delete)).Post("/payments/{paymentID}/cancel", h.cancelPayment)
		r.With(authz.Require(resPayment, authz.Edit)).Put("/payments/{paymentID}/allocations", h.allocatePayment)
		r.With(authz.Require(resPayment, authz.Print)).Get("/payments/{paymentID}/print", h.printPayment)
		r.With(authz.Require(resPayment, authz.Print)).Post("/payments/{paymentID}/print", h.recordPaymentPrint)

		r.With(authz.Require(resBank, authz.View)).Get("/bank", h.bank)
		r.With(authz.Require(resBank, authz.Download)).Get("/bank/export", h.exportBank)
		r.With(authz.Require(resBank, authz.Edit)).Put("/bank/clearances", h.clearBankLines)
		r.With(authz.Require(resPayment, authz.View)).Get("/tds", h.getTDS)
		r.With(authz.Require(resPayment, authz.Download)).Get("/tds/export", h.exportTDS)
		r.With(authz.Require(resBank, authz.Import)).Get("/bank/statement/template", h.bankStatementTemplate)
		r.With(authz.Require(resBank, authz.Import)).Post("/bank/statement/import", h.importBankStatement)
		r.With(authz.Require(resBank, authz.Create)).Post("/bank/reconciliations", h.saveReconciliation)

		r.Get("/years", h.listYears)
		r.With(authz.Require(resPeriod, authz.Approve)).Post("/years/start", h.startYear)
		r.With(authz.Require(resPeriod, authz.View)).Get("/closing", h.closingStatus)
		r.With(authz.Require(resPeriod, authz.Approve)).Post("/closing", h.closeYear)
		r.With(authz.Require(resPeriod, authz.Delete)).Post("/closing/{closingID}/reopen", h.reopenYear)
	})
	r.Route("/reports/finance", func(r chi.Router) {
		r.With(authz.Require(resStatements, authz.View)).Get("/trial-balance", h.trialBalance)
		r.With(authz.Require(resStatements, authz.View)).Get("/profit-loss", h.profitLoss)
		r.With(authz.Require(resStatements, authz.View)).Get("/balance-sheet", h.balanceSheet)
		r.With(authz.Require(resStatements, authz.Download)).Get("/{statement}/export", h.exportStatement)
	})
	r.Route("/reports/gst", func(r chi.Router) {
		r.With(authz.Require(resGST, authz.View)).Get("/", h.gst)
		r.With(authz.Require(resGST, authz.Download)).Get("/export", h.exportGST)
		r.With(authz.Require(resGST, authz.Edit)).Put("/opening-credit", h.setOpeningCredit)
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
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, func(tx pgx.Tx) error {
		if err := authz.LimitTx(q.ctx, tx, q.perms, resource, a); err != nil {
			return err
		}
		return fn(tx)
	})
}

// companyTx runs fn over the whole company, for masters that have no branch (accounts, parties).
func (h *Handler) companyTx(q *req, fn func(pgx.Tx) error) error {
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, fn)
}

type branchInfo struct {
	ID     uuid.UUID `json:"id"`
	Code   string    `json:"code"`
	Name   string    `json:"name"`
	Active bool      `json:"-"`
}

type branchQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// companyBranches lists every branch of the company, head office first.
func (h *Handler) companyBranches(q *req) ([]branchInfo, error) {
	return h.companyBranchesOn(q, h.pool)
}

// companyBranchesOn reads branches on the given pool or transaction. A write that already
// holds a pool connection must use its transaction, or concurrent writes can exhaust the pool.
func (h *Handler) companyBranchesOn(q *req, db branchQuerier) ([]branchInfo, error) {
	rows, err := db.Query(q.ctx, `
		SELECT id, code, name, is_active FROM branches WHERE company_id = $1
		 ORDER BY (kind = 'head_office') DESC, name`, q.company)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[branchInfo])
}

// visibleBranches lists the branches whose books the caller may see with the action, for the
// branch filter of a list or statement.
func (h *Handler) visibleBranches(q *req, resource string, a authz.Action) ([]branchInfo, error) {
	all, ids := q.perms.Branches(resource, a)
	list, err := h.companyBranches(q)
	if err != nil {
		return nil, err
	}
	allowed := map[uuid.UUID]bool{}
	for _, id := range ids {
		allowed[id] = true
	}
	out := []branchInfo{}
	for _, b := range list {
		if all || allowed[b.ID] {
			out = append(out, b)
		}
	}
	return out, nil
}

// errBadBranch is a branch filter that is not a branch of this company. An omitted filter means
// every branch in scope. A wrong filter is refused, so it cannot be read as "all branches".
var errBadBranch = errors.New("bad branch")

// branchFilter: the working branch narrows everything. Without one, an empty ?branch= is every
// branch in scope, and any other value must be a branch of this company.
func (h *Handler) branchFilter(q *req) (*uuid.UUID, error) {
	id, msg := listbranch.Parse(q.r, q.scope.Branch)
	if msg != "" {
		return nil, errBadBranch
	}
	if id == nil {
		return nil, nil
	}
	var found bool
	if err := h.pool.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id = $1 AND company_id = $2 AND is_active)`, *id, q.company).Scan(&found); err != nil {
		return nil, err
	}
	if !found {
		return nil, errBadBranch
	}
	return id, nil
}

func noteBadBranch(bad map[string]string, err error) error {
	if errors.Is(err, errBadBranch) {
		bad["branch"] = "Choose a branch of this company."
		return nil
	}
	return err
}

// fyStart is the first day of the financial year that d falls in.
func (h *Handler) fyStart(q *req, d time.Time) (time.Time, error) {
	var startMonth int
	if err := h.pool.QueryRow(q.ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, q.company).Scan(&startMonth); err != nil {
		return time.Time{}, err
	}
	y := d.Year()
	if int(d.Month()) < startMonth {
		y--
	}
	return time.Date(y, time.Month(startMonth), 1, 0, 0, 0, 0, time.UTC), nil
}

// dateParam reads a report or statement date from the query, or returns def when it is absent.
// Every finance report runs to today at the latest, in Indian time (DUET-FIX 06), like the
// reports package.
func dateParam(r *http.Request, name string, def time.Time, bad map[string]string) time.Time {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def
	}
	d, msg := tax.ParseReportDate(s, tax.Today())
	if msg != "" {
		bad[name] = msg
		return def
	}
	return d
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
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.ConstraintName == "group_ledger_closed":
		// The posting contract (Duet D2.6): a group ledger closed for this company or branch.
		httpx.Fail(w, http.StatusConflict, "ledger_closed", pgErr.Message)
	case errors.As(err, &ce):
		if len(ce.fields) > 0 {
			httpx.FailFields(w, ce.status, ce.code, ce.message, ce.fields)
		} else {
			httpx.Fail(w, ce.status, ce.code, ce.message)
		}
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

type ref struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}

func sendCSV(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

const exportLimit = 20000
