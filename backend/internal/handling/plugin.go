// Package handling is Handling & Transporting (H&T), a plug-in business module (Duet, local demo):
// vendors' rakes unloaded by labour gangs Direct (wagon to truck) or Indirect (via the railway
// platform), trucked to the local warehouse or godown or to the vendor's party; at the warehouse its
// work ends (what the warehouse holds and delivers is the Warehouse (CNF) module). A closed rake bills
// the vendor as a posted sales invoice, and makes a posted purchase bill for each gang, each hired
// truck's transporter or owner and each railway charge, all through the shared engines. The module
// writes Common's tables only through those engines.
package handling

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"regexp"
	"strings"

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

// Version is the Handling & Transporting (H&T) package's version.
const Version = "0.7.0"

// Code is the module's code in the modules table.
const Code = "handling"

const (
	ResSetup  = "handling.setup"
	ResJob    = "handling.job"
	ResBill   = "handling.bill"
	ResLabour = "handling.labour"
)

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,19}$`)

func init() {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err)
	}
	plugin.RegisterModule(plugin.Module{
		Code: Code, Name: "Handling & Transporting (H&T)", Version: Version, Migrations: sub, TablePrefix: "handling_", Sort: 30,
		Mount: func(pool *pgxpool.Pool, r chi.Router) { (&Handler{pool: pool}).Routes(r) },
		Guard: offGuard, BranchGuard: branchGuard,
	})
	modguard.Register(Code, offGuard)
	modguard.RegisterCancel(cancelGuard)

}

// Handler serves the module's routes under /c/{companyID}/handling.
type Handler struct{ pool *pgxpool.Pool }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/handling", func(r chi.Router) {
		r.Use(h.activeBranches)
		// Masters
		r.With(authz.Require(ResSetup, authz.View)).Get("/setup", h.setup)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/services", h.createService)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/sites", h.createSite)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/gang-types", h.createGangType)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/rake-lookups", h.createRakeLookup)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/gangs", h.createGang)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/labour-rates", h.createLabourRate)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/vehicles", h.createVehicle)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/vehicles/{vehicleID}/papers", h.setVehiclePapers)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/transporters", h.createTransporter)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/truck-rates", h.createTruckRate)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/distances", h.createDistance)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/masters/{kind}/{id}/active", h.setActive)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/contracts", h.createContract)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/contracts/{contractID}/rates", h.setRates)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/contracts/{contractID}/end", h.endContract)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/branches/{branchID}", h.setBranch)
		// Rakes: wagons, unloading, truck loading
		r.With(authz.Require(ResJob, authz.View)).Get("/jobs", h.listJobs)
		r.With(authz.Require(ResJob, authz.Create)).Post("/jobs", h.openJob)
		r.With(authz.Require(ResJob, authz.View)).Get("/jobs/{jobID}", h.getJob)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/wagons", h.addWagon)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/unloads", h.addUnload)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/unloads/{entryID}", h.deleteEntry("unloads"))
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/loads", h.addLoad)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/loads/{entryID}", h.deleteEntry("loads"))
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/loads/{loadID}/receipt", h.receiveLoad)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/extras", h.addExtra)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/extras/{entryID}", h.deleteExtra)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/release", h.releaseJob)
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/rack", h.setRack)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/products", h.addRakeProduct)
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/products/{lineID}", h.editRakeProduct)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/products/{lineID}", h.deleteRakeProduct)
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/crr", h.uploadCRR)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/admin-charges", h.saveAdminCharge)
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/admin-charges/{lineID}", h.saveAdminCharge)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/admin-charges/{lineID}", h.deleteRow("admin_charge_removed"))
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/wagon-entries", h.saveWagonEntry)
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/wagon-entries/{wagonID}", h.saveWagonEntry)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/wagon-entries/{wagonID}", h.deleteWagonEntry)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/distributions", h.saveDistribution)
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/distributions/{lineID}", h.saveDistribution)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/distributions/{lineID}", h.deleteRow("distribution_removed"))
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/challans", h.saveChallan)
		r.With(authz.Require(ResJob, authz.Edit)).Put("/jobs/{jobID}/challans/{challanID}", h.saveChallan)
		r.With(authz.Require(ResJob, authz.Edit)).Delete("/jobs/{jobID}/challans/{challanID}", h.deleteChallan)
		r.With(authz.Require(ResJob, authz.View)).Get("/jobs/{jobID}/challans/export", h.exportChallans)
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/challans/{challanID}/cancel", h.setChallanStatus("cancelled"))
		r.With(authz.Require(ResJob, authz.Edit)).Post("/jobs/{jobID}/challans/{challanID}/activate", h.setChallanStatus("active"))
		r.With(authz.Require(ResJob, authz.View)).Get("/parties", h.listParties)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/parties", h.createParty)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/parties/{partyID}/master", h.linkParty)
		r.With(authz.Require(ResJob, authz.View), authz.ProtectDownload).Get("/jobs/{jobID}/crr", h.downloadCRR)
		r.With(authz.Require(ResJob, authz.Approve)).Post("/jobs/{jobID}/close", h.closeJob)
		r.With(authz.Require(ResJob, authz.Approve)).Post("/jobs/{jobID}/railway-charges", h.addRailwayCharge)
		r.With(authz.Require(ResJob, authz.Approve)).Post("/railway-charges/{billID}/cancel", h.cancelEntry("railway"))
		r.With(authz.Require(ResJob, authz.Approve)).Post("/jobs/{jobID}/other-expenses", h.addJobExpense)
		r.With(authz.Require(ResJob, authz.Approve)).Post("/other-expenses/{billID}/cancel", h.cancelEntry("other"))
		r.With(authz.Require(ResJob, authz.Approve)).Post("/jobs/{jobID}/reopen", h.reopenJob)
		r.With(authz.Require(ResJob, authz.Approve)).Post("/jobs/{jobID}/cancel", h.cancelJob)
		// Billing
		r.With(authz.Require(ResBill, authz.Approve)).Post("/jobs/{jobID}/bill", h.billJob)
		// Transit shortage claims: the vendor's claim and the transporter's recovery apart
		r.With(authz.Require(ResJob, authz.View)).Get("/claims", h.listClaims)
		r.With(authz.Require(ResJob, authz.Create)).Post("/claims", h.createClaim)
		r.With(authz.Require(ResJob, authz.Approve)).Post("/claims/{claimID}/approve", h.approveClaim)
		r.With(authz.Require(ResJob, authz.Approve)).Post("/claims/{claimID}/cancel", h.cancelClaim)
		r.With(authz.Require(ResJob, authz.Approve)).Put("/claims/{claimID}/recovered", h.recoverClaim)
		// Gang wages and truck hire: purchase bills made when a rake closes
		r.With(authz.Require(ResLabour, authz.View)).Get("/expense-bills", h.expenseBills)
		r.With(authz.Require(ResLabour, authz.Approve)).Post("/jobs/{jobID}/expenses", h.rakeExpenses)
		r.With(authz.Require(ResLabour, authz.Approve)).Post("/labour/bills/{billID}/cancel", h.cancelEntry("labour"))
		r.With(authz.Require(ResLabour, authz.Approve)).Post("/hire/bills/{billID}/cancel", h.cancelEntry("hire"))
		r.With(authz.Require(ResLabour, authz.View)).Get("/gang-settlement", h.gangSettlement)
		// Reports
		r.With(authz.Require(ResJob, authz.View)).Get("/reports/jobs", h.jobRegister)
		r.With(authz.Require(ResBill, authz.View)).Get("/reports/clients", h.clientReport)
		r.With(authz.Require(ResLabour, authz.View)).Get("/reports/gangs", h.gangReport)
		r.With(authz.Require(ResJob, authz.View)).Get("/reports/turnaround", h.turnaround)
		r.With(authz.Require(ResJob, authz.View)).Get("/reports/vehicles", h.vehicleReport)
		r.With(authz.Require(ResJob, authz.View)).Get("/reports/railway", h.railwayReport)
		r.With(authz.Require(ResJob, authz.View)).Get("/reports/vouchers", h.vouchers)
		r.With(authz.Require(ResBill, authz.View)).Get("/reports/profit", h.profitReport)
		r.With(authz.Require(ResLabour, authz.View)).Get("/reports/tds", h.tdsWatch)
	})
}

type activeKey struct{}

// activeBranches puts in the request the company's branches Handling is switched on at; a list or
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
				httpx.Fail(w, http.StatusForbidden, "module_off_at_branch", "H&T is not switched on at this branch.")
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
	Message: "H&T was switched off or removed here just now, so nothing was saved. Reload the page."}

// tx runs fn scoped to the company and to the branches the user may act at that also have the
// module on, under the module's lock, so a switch-off and this request run one after the other.
func (h *Handler) tx(q *req, res string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(res, a)
	var on []uuid.UUID
	for b := range q.active {
		if all || contains(ids, b) {
			on = append(on, b)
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
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "handling." + action, Entity: entity, EntityID: id,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func parseQty(s string, f fieldErrors, field string) int64 {
	v, err := tax.ParseFixed(strings.TrimSpace(s), tax.ScaleQty)
	if err != nil || v <= 0 {
		f[field] = "Give a quantity above 0 with up to 3 decimals."
	}
	return v
}

func parseMoney(s string, f fieldErrors, field string, allowZero bool) int64 {
	v, err := tax.ParseFixed(strings.TrimSpace(s), tax.ScaleMoney)
	if err != nil || v < 0 || (!allowZero && v == 0) {
		f[field] = "Give an amount with up to 2 decimals."
	}
	return v
}

func optText(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// offGuard keeps the module on while a company has an open or unbilled closed job. Switched off,
// nothing is deleted.
func offGuard(ctx context.Context, tx pgx.Tx, company uuid.UUID) (string, error) {
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('handling_jobs') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	var open, unbilled int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'open'), count(*) FILTER (WHERE status = 'closed')
		FROM handling_jobs WHERE company_id = $1`, company).Scan(&open, &unbilled); err != nil {
		return "", err
	}
	return guardText(open, unbilled, "this company"), nil
}

// branchGuard keeps it on at a branch with an open or unbilled job there.
func branchGuard(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (string, error) {
	var open, unbilled int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'open'), count(*) FILTER (WHERE status = 'closed')
		FROM handling_jobs WHERE branch_id = $1`, branch).Scan(&open, &unbilled); err != nil {
		return "", err
	}
	return guardText(open, unbilled, "this branch"), nil
}

func guardText(open, unbilled int, where string) string {
	var parts []string
	if open > 0 {
		parts = append(parts, fmt.Sprintf("%d open rake(s)", open))
	}
	if unbilled > 0 {
		parts = append(parts, fmt.Sprintf("%d closed rake(s) not yet billed", unbilled))
	}
	if len(parts) == 0 {
		return ""
	}
	return "H&T has " + strings.Join(parts, " and ") + " at " + where + "; finish them before switching it off."
}

// cancelGuard refuses to cancel, from the Sales screens, an invoice a handling job was billed on:
// the job would stay billed with no bill behind it. A wrong bill is corrected with a credit note.
func cancelGuard(ctx context.Context, tx pgx.Tx, kind string, id uuid.UUID) (string, error) {
	if kind != modguard.SalesInvoice && kind != modguard.PurchaseBill {
		return "", nil
	}
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('handling_jobs') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	if kind == modguard.PurchaseBill {
		return expenseGuard(ctx, tx, id)
	}
	var no int
	err := tx.QueryRow(ctx, `SELECT job_no FROM handling_jobs WHERE invoice_id = $1 OR transport_invoice_id = $1`, id).Scan(&no)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Handling rake %d was billed on this invoice, so it cannot be cancelled here. Correct it with a credit note.", no), nil
}

// expenseGuard refuses to cancel, from the Purchase screens, an expense bill an H&T entry posted (gang
// wages, truck hire, railway charges, other rake expenses): the entry and the rake's profit would still
// count it. It names the H&T screen where the bill is cancelled with its entry.
func expenseGuard(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	var what, where string
	err := tx.QueryRow(ctx, `
		SELECT 'gang wages ' || entry_no, 'Business operations > Gang and truck bills' FROM handling_labour_bills WHERE purchase_bill_id = $1
		UNION ALL SELECT 'truck hire ' || entry_no, 'Business operations > Gang and truck bills' FROM handling_hire_bills WHERE purchase_bill_id = $1
		UNION ALL SELECT 'railway charges of rake ' || j.job_no, 'Business operations > Rakes > rake ' || j.job_no || ' > Railway charges'
		  FROM handling_railway_charges x JOIN handling_jobs j ON j.id = x.job_id WHERE x.purchase_bill_id = $1
		UNION ALL SELECT 'an expense of rake ' || j.job_no, 'Business operations > Rakes > rake ' || j.job_no || ' > Other expenses'
		  FROM handling_job_expenses x JOIN handling_jobs j ON j.id = x.job_id WHERE x.purchase_bill_id = $1
		LIMIT 1`, id).Scan(&what, &where)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return "This bill was made by H&T for " + what + ", so it is cancelled there, with its entry: " + where + ".", nil
}

// duplicateField says which field repeats an existing record, by the unique index it hit.
func duplicateField(constraint string) fieldErrors {
	switch constraint {
	case "handling_jobs_rr_key":
		return fieldErrors{"rrNo": "A rake with this RR number is already entered in this company: one railway receipt is one rake."}
	case "handling_loads_challan_key":
		return fieldErrors{"challanNo": "This challan number is already used on this rake."}
	case "handling_vehicles_no_key":
		return fieldErrors{"vehicleNo": "This vehicle is already in the Vehicle Master."}
	case "handling_distances_site_key", "handling_distances_place_key":
		return fieldErrors{"toSiteId": "This route is already in the Distance Master."}
	case "handling_labour_rates_key":
		return fieldErrors{"validFrom": "This gang type already has a rate for this work, place and date."}
	case "handling_claims_load_key":
		return fieldErrors{"loadId": "A shortage claim is already made on this truck; cancel it to make another."}
	case "handling_claims_move_key":
		return fieldErrors{"moveId": "A shortage claim is already made on this shortage; cancel it to make another."}
	case "handling_parties_party_key":
		return fieldErrors{"partyId": "This Party is already linked to another H&T party; one firm shows once in the pickers."}
	case "handling_parties_name_key":
		return fieldErrors{"name": "A party of this name is already kept."}
	case "handling_wagons_job_id_wagon_no_key":
		return fieldErrors{"wagonNo": "This wagon is already on the rake."}
	}
	return fieldErrors{"code": "This code already exists here."}
}
