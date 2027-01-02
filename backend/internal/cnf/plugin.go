// Package cnf is Warehouse (CNF), a plug-in business module (Duet, local draft): a C&F (clearing and
// forwarding) agent keeps principals' goods in its godowns and sends them to the principals' parties
// against the principals' sale orders. A gate pass lets the party's truck in and moves no stock; the
// lifting certificate tells the principal the goods went and takes the book (virtual) stock down; the
// packing slip records the physical loading and takes the physical stock down. The two drift, and the
// reconciliation traces the difference gate pass by gate pass until the missing step is done. The goods
// stay the principal's and never touch the agent's stock or ledger; only the agent's handling fee posts,
// as a sales invoice through the shared engines. It shares no table with H&T.
package cnf

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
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
	"spjerp/internal/modguard"
	"spjerp/internal/plugin"
	"spjerp/internal/tax"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Version is the Warehouse (CNF) package's version.
const Version = "0.4.0"

// Code is the module's code in the modules table.
const Code = "cnf"

const (
	ResSetup = "cnf.setup"
	ResOrder = "cnf.order"
	ResStock = "cnf.stock"
	ResBill  = "cnf.bill"
)

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,19}$`)

var ist = time.FixedZone("IST", 5*3600+1800)

func init() {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err)
	}
	plugin.RegisterModule(plugin.Module{
		Code: Code, Name: "Warehouse (CNF)", Version: Version, Migrations: sub, TablePrefix: "cnf_", Sort: 40,
		Mount: func(pool *pgxpool.Pool, r chi.Router) { (&Handler{pool: pool}).Routes(r) },
		Guard: offGuard, BranchGuard: branchGuard,
	})
	modguard.Register(Code, offGuard)
	modguard.RegisterCancel(cancelGuard)
}

// Handler serves the module's routes under /c/{companyID}/cnf.
type Handler struct{ pool *pgxpool.Pool }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/cnf", func(r chi.Router) {
		r.Use(h.activeBranches)
		// Masters
		r.With(authz.Require(ResSetup, authz.View)).Get("/setup", h.setup)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/principals", h.createPrincipal)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/godowns", h.createGodown)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/products", h.createProduct)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/parties", h.createParty)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/agreements", h.createAgreement)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/masters/{kind}/{id}/active", h.setActive)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/godowns/{id}/staff", h.setStaff)
		r.With(requireAny(ResSetup, ResOrder, ResStock, ResBill)).Get("/choices", h.choices)
		// Stock in
		r.With(authz.Require(ResStock, authz.View)).Get("/receipts", h.listReceipts)
		r.With(authz.Require(ResStock, authz.Create)).Post("/receipts", h.createReceipt)
		r.With(authz.Require(ResStock, authz.Approve)).Post("/receipts/{id}/cancel", h.cancelReceipt)
		// The principal's sale orders and gate passes
		r.With(authz.Require(ResOrder, authz.View)).Get("/orders", h.listOrders)
		r.With(authz.Require(ResOrder, authz.Create)).Post("/orders", h.createOrder)
		r.With(authz.Require(ResOrder, authz.View)).Get("/orders/{id}", h.getOrder)
		r.With(authz.Require(ResOrder, authz.Approve)).Post("/orders/{id}/close", h.closeOrder)
		r.With(authz.Require(ResOrder, authz.Approve)).Post("/orders/{id}/cancel", h.cancelOrder)
		r.With(authz.Require(ResOrder, authz.View)).Get("/gate-passes", h.listGatePasses)
		r.With(authz.Require(ResOrder, authz.Create)).Post("/gate-passes", h.createGatePass)
		r.With(authz.Require(ResOrder, authz.View)).Get("/gate-passes/{id}", h.getGatePass)
		r.With(authz.Require(ResOrder, authz.Approve)).Post("/gate-passes/{id}/close", h.closeGatePass)
		r.With(authz.Require(ResOrder, authz.Approve)).Post("/gate-passes/{id}/cancel", h.cancelGatePass)
		// Lifting certificates (book stock out) and packing slips (physical stock out)
		r.With(authz.Require(ResStock, authz.Create)).Post("/gate-passes/{id}/liftings", h.createLifting)
		r.With(authz.Require(ResStock, authz.Approve)).Post("/liftings/{id}/cancel", h.cancelOut("lifting"))
		r.With(authz.Require(ResStock, authz.Create)).Post("/gate-passes/{id}/packing-slips", h.createPackingSlip)
		r.With(authz.Require(ResStock, authz.Approve)).Post("/packing-slips/{id}/cancel", h.cancelOut("packing"))
		// Stock adjustments
		r.With(authz.Require(ResStock, authz.View)).Get("/adjustments", h.listAdjustments)
		r.With(authz.Require(ResStock, authz.Approve)).Post("/adjustments", h.createAdjustment)
		r.With(authz.Require(ResStock, authz.Approve)).Post("/adjustments/{id}/cancel", h.cancelAdjustment)
		// Fee bills to principals
		r.With(authz.Require(ResBill, authz.View)).Get("/bills", h.listBills)
		r.With(authz.Require(ResBill, authz.View)).Get("/bills/preview", h.previewBill)
		r.With(authz.Require(ResBill, authz.Approve)).Post("/bills", h.createBill)
		r.With(authz.Require(ResBill, authz.View)).Get("/bills/requests/{requestKey}", h.billStatus)
		// Reports
		r.With(authz.Require(ResStock, authz.View)).Get("/reports/stock", h.stockStatement)
		r.With(authz.Require(ResStock, authz.View)).Get("/reports/reconciliation", h.reconciliation)
		r.With(authz.Require(ResStock, authz.View)).Get("/reports/register", h.register)
		// The Warehouse Sale Order screens (saleorder.go)
		h.saleOrderRoutes(r)
	})
}

// requireAny lets a request through when the user may view any of the resources somewhere: the
// voucher screens need the masters as choice lists without the right to keep the masters.
func requireAny(resources ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s := authz.ScopeFrom(r.Context()); s != nil && s.Perms != nil {
				for _, res := range resources {
					if all, ids := s.Perms.Branches(res, authz.View); all || len(ids) > 0 {
						next.ServeHTTP(w, r)
						return
					}
				}
			}
			httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
		})
	}
}

type activeKey struct{}

// activeBranches puts in the request the company's branches the module is switched on at; a list or
// report asked for another branch is refused.
func (h *Handler) activeBranches(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		active := map[uuid.UUID]bool{}
		if q.p != nil && q.perms != nil {
			err := db.InCompanyTx(r.Context(), h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
				rows, err := tx.Query(r.Context(), `SELECT branch_id FROM plugin_branches WHERE company_id = $1 AND code = $2 AND enabled`, q.company, Code)
				if err != nil {
					return err
				}
				ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				for _, id := range ids {
					active[id] = true
				}
				return err
			})
			if err != nil {
				reply(w, r, err)
				return
			}
		}
		if b := r.URL.Query().Get("branch"); b != "" {
			if id, err := uuid.Parse(b); err == nil && !active[id] {
				httpx.Fail(w, http.StatusForbidden, "module_off_at_branch", "Warehouse (CNF) is not switched on at this branch.")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), activeKey{}, active)))
	})
}

type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	perms   *authz.PermissionSet
	company uuid.UUID
	active  map[uuid.UUID]bool
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	a, _ := r.Context().Value(activeKey{}).(map[uuid.UUID]bool)
	q := &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), active: a}
	if s != nil && s.Perms != nil {
		q.perms, q.company = s.Perms, s.Perms.Company.ID
	}
	return q
}

type fieldErrors map[string]string

func (fieldErrors) Error() string { return "validation" }

func problem(status int, code, msg string) error {
	return &httpx.Problem{Status: status, Code: code, Message: msg}
}

var errNoAccess = errors.New("no access")

var errStateChanged = &httpx.Problem{Status: http.StatusConflict, Code: "module_state_changed",
	Message: "Warehouse (CNF) was switched off or removed here just now, so nothing was saved. Reload the page."}

// tx runs fn scoped to the company and to the branches the user may act at that also have the
// module on, under the module's lock, so a switch-off and this request run one after the other.
func (h *Handler) tx(q *req, res string, a authz.Action, fn func(pgx.Tx) error) error {
	return h.txAny(q, []string{res}, a, fn)
}

// txAny is tx over the branches where the user holds the action on any of the resources.
func (h *Handler) txAny(q *req, resources []string, a authz.Action, fn func(pgx.Tx) error) error {
	var on []uuid.UUID
	for b := range q.active {
		for _, res := range resources {
			if all, ids := q.perms.Branches(res, a); all || contains(ids, b) {
				on = append(on, b)
				break
			}
		}
	}
	if len(on) == 0 {
		return errNoAccess
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, on, func(tx pgx.Tx) error {
		if err := plugin.UseLock(q.ctx, tx, Code, q.company); err != nil {
			return err
		}
		now, reason, err := plugin.ActiveState(q.ctx, tx, Code, q.company, on)
		if err != nil {
			return err
		}
		if reason != "" {
			return errStateChanged
		}
		for _, b := range on {
			if !now[b] {
				return errStateChanged
			}
		}
		return fn(tx)
	})
}

// branchAllowed: the module is on at the branch and the user holds the action there.
func (q *req) branchAllowed(res string, a authz.Action, branch uuid.UUID) bool {
	if !q.active[branch] {
		return false
	}
	all, ids := q.perms.Branches(res, a)
	return all || contains(ids, branch)
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func reply(w http.ResponseWriter, r *http.Request, err error) {
	var fe fieldErrors
	var pg *pgconn.PgError
	var pr *httpx.Problem
	switch {
	case errors.As(err, &fe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fe)
	case errors.As(err, &pr):
		httpx.Fail(w, pr.Status, pr.Code, pr.Message)
	case errors.Is(err, errNoAccess):
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "This entry was not found.")
	case errors.As(err, &pg) && pg.Code == "23505":
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", duplicateField(pg.ConstraintName))
	default:
		httpx.Internal(w, r, err)
	}
}

func (q *req) audit(tx pgx.Tx, action, entity, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "cnf." + action, Entity: entity, EntityID: id,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func parseQty(s string, f fieldErrors, field string) int64 {
	v, err := tax.ParseFixed(strings.TrimSpace(s), tax.ScaleQty)
	if err != nil || v <= 0 {
		f[field] = "Give a quantity in MT above 0 with up to 3 decimals."
	}
	return v
}

func parseMoney(s string, f fieldErrors, field string) int64 {
	v, err := tax.ParseFixed(strings.TrimSpace(s), tax.ScaleMoney)
	if err != nil || v < 0 {
		f[field] = "Give an amount with up to 2 decimals."
	}
	return v
}

func parseBags(v *int, f fieldErrors, field string) *int {
	if v == nil || *v == 0 {
		return nil
	}
	if *v < 0 {
		f[field] = "Give the bags as a whole number above 0, or leave it empty."
	}
	return v
}

func parseID(s string, f fieldErrors, field, msg string) uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		f[field] = msg
	}
	return id
}

// parseDay reads a voucher date: not in the future (India time).
func parseDay(s string, f fieldErrors, field string) time.Time {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		f[field] = "Give the date."
		return d
	}
	if d.After(today()) {
		f[field] = "The date cannot be in the future."
	}
	return d
}

func today() time.Time {
	n := time.Now().In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func optText(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func textLen(s string, min, max int) bool {
	n := len([]rune(strings.TrimSpace(s)))
	return n >= min && n <= max
}

func q3(v int64) string { return tax.FormatFixed(v, tax.ScaleQty) }

func dmy(t time.Time) string { return t.Format("02/01/2006") }

// nextNo gives the next voucher number of a kind at a branch in the voucher's financial year,
// <branch code>/<tag>/<FY>/<n>, one at a time. The tags (WR receipt, GP gate pass, LC lifting
// certificate, PK packing slip, WA adjustment) avoid Common's voucher types (PS is a POS sale, SA a
// stock adjustment of the company's own goods); the 16-character form waits for Common's registry
// to list them (Cursor handoff C-NUM-3).
func nextNo(q *req, tx pgx.Tx, branch uuid.UUID, tag, table, column string, day time.Time) (string, error) {
	if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cnf-no:' || $1::text || ':' || $2, 0))`, branch, tag); err != nil {
		return "", err
	}
	var code string
	var start int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).Scan(&code, &start); err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("%s/%s/%s/", code, tag, tax.FiscalYear(day, start))
	n, err := highestIssued(q, tx, branch, table, column, prefix, "")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%d", prefix, n+1), nil
}

// highestIssued is CNF-16: the highest serial already issued at a branch in a series, read from
// the numbers themselves, never a count: a number with a cancelled voucher stays issued, a hole is
// not filled, and anything after the prefix that is not a serial (a malformed or hand-made number) is
// not read as one. compact, when given, is the 16-character form's prefix (branch, type and year):
// a number in that form ends in six digits, and the higher of the two forms counts.
func highestIssued(q *req, tx pgx.Tx, branch uuid.UUID, table, column, prefix, compact string) (int, error) {
	var n int
	err := tx.QueryRow(q.ctx, fmt.Sprintf(`SELECT GREATEST(
		COALESCE((SELECT max(substr(%[2]s, length($2) + 1)::bigint) FROM %[1]s WHERE branch_id = $1 AND starts_with(%[2]s, $2) AND substr(%[2]s, length($2) + 1) ~ '^[0-9]{1,9}$'), 0),
		COALESCE((SELECT max(right(%[2]s, 6)::bigint) FROM %[1]s WHERE $3 <> '' AND branch_id = $1 AND length(%[2]s) = 16 AND starts_with(%[2]s, $3) AND right(%[2]s, 6) ~ '^[0-9]{6}$'), 0))`, table, column),
		branch, prefix, compact).Scan(&n)
	return n, err
}

// offGuard keeps the module on while a company still holds a principal's goods or has an open gate
// pass. Switched off, nothing is deleted.
func offGuard(ctx context.Context, tx pgx.Tx, company uuid.UUID) (string, error) {
	return guard(ctx, tx, "company_id = $1", company, "this company")
}

// branchGuard keeps it on at a branch that holds goods or has an open gate pass there.
func branchGuard(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (string, error) {
	return guard(ctx, tx, "branch_id = $1", branch, "this branch")
}

func guard(ctx context.Context, tx pgx.Tx, where string, id uuid.UUID, place string) (string, error) {
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('cnf_receipts') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	var open, holding int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM cnf_gate_passes WHERE `+where+` AND status = 'open'),
		(SELECT count(*) FROM (`+balanceSQL+`) s WHERE s.`+strings.SplitN(where, " ", 2)[0]+` = $1 AND (s.book <> 0 OR s.physical <> 0))`, id).Scan(&open, &holding); err != nil {
		return "", err
	}
	var parts []string
	if open > 0 {
		parts = append(parts, fmt.Sprintf("%d open gate pass(es)", open))
	}
	if holding > 0 {
		parts = append(parts, fmt.Sprintf("goods in %d godown stock line(s)", holding))
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "Warehouse (CNF) has " + strings.Join(parts, " and ") + " at " + place + "; finish or hand them over before switching it off.", nil
}

// cancelGuard refuses to cancel, from the Sales screens, an invoice a fee bill was made on: the
// receipts and lifting certificates would stay billed with no bill behind them.
func cancelGuard(ctx context.Context, tx pgx.Tx, kind string, id uuid.UUID) (string, error) {
	if kind != modguard.SalesInvoice {
		return "", nil
	}
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('cnf_bills') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	var from, to time.Time
	err := tx.QueryRow(ctx, `SELECT period_from, period_to FROM cnf_bills WHERE invoice_id = $1`, id).Scan(&from, &to)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return "This invoice is the Warehouse (CNF) fee bill for " + dmy(from) + " to " + dmy(to) + ", so it cannot be cancelled here. Correct it with a credit note.", nil
}

// duplicateField says which field repeats an existing record, by the unique index it hit.
func duplicateField(constraint string) fieldErrors {
	switch constraint {
	case "cnf_receipts_doc_key":
		return fieldErrors{"sourceDoc": "A receipt of this principal on this document (challan or transfer note) is already saved; cancel it to enter it again."}
	case "cnf_orders_no_key":
		return fieldErrors{"orderNo": "This principal's order number is already entered."}
	case "cnf_agreements_branch_id_principal_id_valid_from_key":
		return fieldErrors{"validFrom": "This principal already has a fee agreement here from this date."}
	case "cnf_gate_passes_doc_key":
		return fieldErrors{"docNo": "This GP Number is already on another gate pass."}
	case "cnf_liftings_doc_key":
		return fieldErrors{"docNo": "This LC Number is already on another lift certificate."}
	case "cnf_challans_doc_key":
		return fieldErrors{"docNo": "This DC Number is already on another delivery challan."}
	case "cnf_trucks_no_key":
		return fieldErrors{"truckNo": "This truck is already in the master."}
	case "cnf_gp_rates_godown_id_product_id_valid_from_key":
		return fieldErrors{"validFrom": "This product already has a rate at this godown from this date."}
	case "cnf_godowns_code_key", "cnf_principals_code_key", "cnf_products_code_key", "cnf_parties_code_key", "cnf_transporters_code_key":
		return fieldErrors{"code": "This code already exists here."}
	}
	return fieldErrors{"code": "This entry repeats one already saved."}
}

var gstinPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

func money(v int64) string { return tax.FormatFixed(v, tax.ScaleMoney) }
