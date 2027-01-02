// Package reports serves the sales, purchase and inventory reports: approved invoices and bills
// summed by party, item, branch, type of business or month, and stock movement and ageing read
// from the stock ledger.
//
// Like the document modules, every request runs in db.InCompanyTx, limited to the company in the
// URL and, for a user whose right comes only from branch grants, to those branches: row-level
// security keeps other branches' documents and stock moves out of every figure.
package reports

import (
	"bytes"
	"context"
	"errors"
	"net/http"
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
	"spjerp/internal/listbranch"
	"spjerp/internal/tax"
)

const (
	resSales     = "reports.sales"
	resPurchase  = "reports.purchase"
	resInventory = "reports.inventory"
)

type Handler struct {
	pool   *pgxpool.Pool
	engine *authz.Engine // the consolidated report reads each company with its own rights
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /reports/sales, /reports/purchase, the receivable and payable ageing, /reports/inventory and
// /dashboard inside /c/{companyID}.
func (h *Handler) Routes(r chi.Router) {
	r.With(authz.Require(resSales, authz.View)).Get("/reports/sales", h.summary(salesDocs))
	r.With(authz.Require(resSales, authz.Download)).Get("/reports/sales/export", h.exportSummary(salesDocs))
	r.With(authz.Require(resPurchase, authz.View)).Get("/reports/purchase", h.summary(purchaseDocs))
	r.With(authz.Require(resPurchase, authz.Download)).Get("/reports/purchase/export", h.exportSummary(purchaseDocs))
	r.With(authz.Require(resSales, authz.View)).Get("/reports/receivable-ageing", h.ageing(receivableAgeing))
	r.With(authz.Require(resSales, authz.Download)).Get("/reports/receivable-ageing/export", h.exportAgeing(receivableAgeing))
	r.With(authz.Require(resPurchase, authz.View)).Get("/reports/payable-ageing", h.ageing(payableAgeing))
	r.With(authz.Require(resPurchase, authz.Download)).Get("/reports/payable-ageing/export", h.exportAgeing(payableAgeing))
	r.With(authz.Require(resInventory, authz.View)).Get("/reports/inventory", h.inventory)
	r.With(authz.Require(resInventory, authz.Download)).Get("/reports/inventory/export", h.exportInventory)
	// Open to every member of the company: each block checks the right of the screen behind it.
	// Each side of the MIS is checked against its own report right inside the handler.
	r.Get("/reports/mis", h.mis)
	r.Get("/dashboard", h.dashboard)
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

func (q *req) audit(db audit.Execer, action string, details map[string]any) {
	audit.Write(q.ctx, db, audit.Entry{
		UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: "report",
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
	})
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNoAccess) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
		return
	}
	httpx.Internal(w, r, err)
}

type branchInfo struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
}

// visibleBranches lists the branches whose figures the caller may see with the action, head office first.
func (h *Handler) visibleBranches(q *req, resource string, a authz.Action) ([]branchInfo, error) {
	all, ids := q.perms.Branches(resource, a)
	rows, err := h.pool.Query(q.ctx, `
		SELECT id, code, name FROM branches WHERE company_id = $1
		 ORDER BY (kind = 'head_office') DESC, name`, q.company)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[branchInfo])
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

// branchName names the branch filter for a heading or an export.
func branchName(q *req, tx pgx.Tx, b *uuid.UUID) string {
	name := "All branches"
	if b != nil {
		_ = tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1 AND company_id = $2`, *b, q.company).Scan(&name)
	}
	return name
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

// dateParam reads a date from the query, or returns def when it is absent.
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

// period reads from-to, by default the financial year so far.
func (h *Handler) period(q *req, bad map[string]string) (from, to time.Time, err error) {
	to = dateParam(q.r, "to", tax.Today(), bad)
	start, err := h.fyStart(q, to)
	if err != nil {
		return from, to, err
	}
	from = dateParam(q.r, "from", start, bad)
	if from.After(to) {
		bad["from"] = "The start comes after the end."
	}
	return from, to, nil
}

// newCSV starts a CSV file with the byte order mark spreadsheets need to read UTF-8.
func newCSV() (*bytes.Buffer, *tax.CSVWriter) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	return &buf, tax.NewCSVWriter(&buf)
}

func sendCSV(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
