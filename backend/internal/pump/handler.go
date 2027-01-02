package pump

import (
	"context"
	"errors"
	"fmt"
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
	"spjerp/internal/plugin"
	"spjerp/internal/tax"
)

const (
	ResSetup = "pump.setup"
	ResShift = "pump.shift"
	ResDay   = "pump.day"
	ResDip   = "pump.dip"
)

var codePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,19}$`)

type Handler struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/pump", func(r chi.Router) {
		r.Use(h.activeBranches)
		r.With(authz.Require(ResSetup, authz.View)).Get("/setup", h.setup)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/tanks", h.createTank)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/nozzles", h.createNozzle)
		r.With(authz.Require(ResSetup, authz.Edit)).Post("/nozzles/{nozzleID}/tank", h.mapNozzle)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/dispensers", h.createDispenser)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/nozzles/{nozzleID}/dispenser", h.setNozzleDispenser)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/rates", h.createRate)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/branches/{branchID}", h.setBranch)
		r.With(authz.Require(ResDay, authz.View)).Get("/days", h.listDays)
		r.With(authz.Require(ResDay, authz.Create)).Get("/days/new", h.newDay)
		r.With(authz.Require(ResDay, authz.View)).Get("/staff", h.staff)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/tanks", h.dayTanks)
		r.With(authz.Require(ResDip, authz.Create)).Put("/days/{dayID}/tanks", h.saveDayTanks)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/meters", h.dayMeters)
		r.With(authz.Require(ResShift, authz.Create)).Put("/days/{dayID}/meters", h.saveDayMeters)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/mis", h.dayMIS)
		r.With(authz.Require(ResDay, authz.Edit)).Put("/days/{dayID}/mis", h.saveDayMIS)
		r.With(authz.Require(ResShift, authz.Edit)).Put("/shifts/{shiftID}/header", h.saveShiftHeader)
		r.With(authz.Require(ResShift, authz.View)).Get("/shift-records", h.shiftRecords)
		r.With(authz.Require(ResShift, authz.View)).Get("/mops", h.listMops)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/mops", h.saveMops)
		r.With(authz.Require(ResShift, authz.View)).Get("/fleet-cards", h.listFleetCards)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/fleet-cards", h.saveFleetCards)
		r.With(authz.Require(ResSetup, authz.Edit)).Post("/mops/standard", h.addStandardMops)
		r.With(authz.Require(ResShift, authz.View)).Get("/staff-roles", h.listStaffRoles)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/staff-roles", h.saveStaffRoles)
		r.With(authz.Require(ResShift, authz.View)).Get("/people", h.people)
		r.With(authz.Require(ResShift, authz.View)).Get("/expense-items", h.listExpenseItems)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/expense-items", h.saveExpenseItems)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/mop", h.shiftMop)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/reconciliation", h.shiftReconciliation)
		r.With(authz.Require(ResDay, authz.Create)).Post("/days", h.openDay)
		r.With(authz.Require(ResDay, authz.Edit)).Put("/days/{dayID}", h.updateDay)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/days/{dayID}/close", h.closeDay)
		r.With(authz.Require(ResShift, authz.Create)).Post("/days/{dayID}/shifts", h.openShift)
		r.With(authz.Require(ResShift, authz.Approve)).Post("/shifts/{shiftID}/approve", h.approveVariances)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}", h.getShift)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/bill-lines", h.billLines)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/cash-options", h.cashOptions)
		r.With(authz.Require(ResShift, authz.Edit)).Put("/shifts/{shiftID}", h.saveShift)
		r.With(authz.Require(ResShift, authz.Edit)).Get("/shifts/{shiftID}/correction-status", h.correctionStatus)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/shifts/{shiftID}/correction-release", h.correctionRelease)
		r.With(authz.Require(ResShift, authz.Approve)).Post("/shifts/{shiftID}/close", h.closeShift)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/shifts/{shiftID}/reverse", h.reverseShift)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/shifts/{shiftID}/reopen", h.reopenShift)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/days/{dayID}/reopen", h.reopenDay)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/corrections", h.dayCorrections)
		r.With(authz.Require(ResShift, authz.Approve)).Put("/shifts/{shiftID}/declared", h.saveDeclared)
		r.With(authz.Require(ResShift, authz.View)).Get("/report", h.report)
		r.With(authz.Require(ResShift, authz.View)).Get("/report/salesmen", h.salesmen)
		r.With(authz.Require(ResShift, authz.View)).Get("/report/shortages", h.shortages)
		r.With(authz.Require(ResShift, authz.View)).Get("/report/dsr", h.dsr)
		r.With(authz.Require(ResDip, authz.View)).Get("/report/stock-check", h.stockCheck)
		r.With(authz.Require(ResShift, authz.View)).Get("/report/margin", h.margin)
		r.With(authz.Require(ResShift, authz.View)).Get("/report/statement", h.statement)
		r.With(authz.Require(ResShift, authz.View)).Get("/report/trips", h.trips)
		r.With(authz.Require(ResShift, authz.View)).Get("/report/route", h.route)
		r.With(authz.Require(ResDip, authz.View)).Get("/dips", h.listDips)
		r.With(authz.Require(ResDip, authz.Create)).Post("/dips", h.recordDip)
		r.With(authz.Require(ResDip, authz.Approve)).Post("/dips/{dipID}/check", h.checkDip)
		r.With(authz.Require(ResDip, authz.View)).Get("/opening-allocations", h.listOpening)
		r.With(authz.Require(ResDip, authz.Create)).Post("/opening-allocations", h.proposeOpening)
		r.With(authz.Require(ResDip, authz.Approve)).Post("/opening-allocations/check", h.checkOpening)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/branches/{branchID}/delivery", h.setDelivery)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/branches/{branchID}/loss-limits", h.setLossLimit)
		r.With(authz.Require(ResDay, authz.View)).Get("/complaints", h.listComplaints)
		r.With(authz.Require(ResDay, authz.Create)).Post("/complaints", h.recordComplaint)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/complaints/{complaintID}/close", h.closeComplaint)
		r.With(authz.Require(ResDip, authz.View)).Get("/claims", h.listClaims)
		r.With(authz.Require(ResDip, authz.Approve)).Post("/claims", h.raiseClaim)
		r.With(authz.Require(ResDip, authz.Approve)).Post("/claims/{claimID}/recover", h.settleClaim)
		r.With(authz.Require(ResDip, authz.Approve)).Post("/claims/{claimID}/drop", h.settleClaim)
		r.With(authz.Require(ResDay, authz.View)).Get("/settlements", h.listSettlements)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/settlements", h.createSettlement)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/settlements/{settlementID}/reverse", h.reverseSettlement)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/shifts/{shiftID}/cash-handovers", h.salesmanHandover)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/shifts/{shiftID}/cash-handovers/day", h.dayHandover)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/cash-handovers/{handoverID}/accept", h.acceptHandover)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/cash-handovers/{handoverID}/resolve", h.resolveDifference)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/cash-handovers/{handoverID}/responsible", h.nameResponsible)
		r.With(authz.Require(ResShift, authz.View)).Get("/days/{dayID}/summary", h.daySummary)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/vouchers", h.dayVouchers)
		r.With(authz.Require(ResSetup, authz.View)).Get("/compliance", h.listCompliance)
		r.With(authz.Require(ResSetup, authz.Edit)).Post("/compliance", h.saveCompliance)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/compliance/{complianceID}", h.saveCompliance)
		r.With(authz.Require(ResSetup, authz.View)).Get("/customer-discounts", h.customerDiscounts)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/customer-discounts", h.setCustomerDiscount)
		r.With(authz.Require(ResSetup, authz.View)).Get("/customer-vehicles", h.customerVehicles)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/customer-vehicles", h.setCustomerVehicles)
		r.With(authz.Require(ResSetup, authz.View)).Get("/tanks/{tankID}/chart", h.getChart)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/tanks/{tankID}/chart", h.setChart)
		r.With(authz.Require(ResShift, authz.View)).Get("/orders", h.listOrders)
		r.With(authz.Require(ResShift, authz.Create)).Post("/orders", h.createOrder)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/orders/{orderID}/cancel", h.cancelOrder)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/orders/{orderID}/amend", h.amendOrder)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/orders/{orderID}/close-short", h.closeOrderShort)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/orders/{orderID}/attempts", h.recordAttempt)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/attempts/{attemptID}/return", h.linkReturn)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/trip", h.tripReconcile)
		r.With(authz.Require(ResDip, authz.View)).Get("/measure-checks", h.listMeasures)
		r.With(authz.Require(ResDip, authz.Create)).Post("/measure-checks", h.recordMeasure)
		r.With(authz.Require(ResDip, authz.View)).Get("/densities", h.listDensities)
		r.With(authz.Require(ResDip, authz.Create)).Post("/densities", h.recordDensity)
		r.With(authz.Require(ResDip, authz.View)).Get("/receipt-lines", h.receiptLines)
		r.With(authz.Require(ResDip, authz.View)).Get("/receipts", h.listReceipts)
		r.With(authz.Require(ResDip, authz.Create)).Post("/receipts", h.recordReceipt)
		r.With(authz.Require(ResDip, authz.Approve)).Post("/receipts/{receiptID}/check", h.checkReceipt)
	})
}

type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	perms   *authz.PermissionSet
	company uuid.UUID
	active  map[uuid.UUID]bool // the branches the module is switched on at
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	q := &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), company: uuid.Nil, active: activeFrom(r.Context())}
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

// tx runs fn scoped to the company and to the branches the user may act at for the right that are
// also switched on for the module: branch-limited pump records of other branches are out of reach.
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
		// The module's state, checked again under its lock: a switch-off or remove that committed
		// after this request was let in stops it here; one that starts now waits for it to finish.
		if err := plugin.UseLock(q.ctx, tx, "pump", q.company); err != nil {
			return err
		}
		now, reason, err := plugin.ActiveState(q.ctx, tx, "pump", q.company, on)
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

// errStateChanged: the module was switched off or removed while the request was on its way.
var errStateChanged = &httpx.Problem{Status: http.StatusConflict, Code: "module_state_changed",
	Message: "The Fuel station was switched off or removed here just now, so nothing was saved. Reload the page."}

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
	switch {
	case errors.As(err, &fe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fe)
	case errors.Is(err, errNoAccess):
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "This entry was not found.")
	case errors.As(err, &pg) && pg.Code == "23505":
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fieldErrors{"code": "This code or entry already exists here."})
	default:
		httpx.Internal(w, r, err)
	}
}

func (q *req) audit(tx pgx.Tx, action, entity, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "pump." + action, Entity: entity, EntityID: id,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func qty(d tax.Dec, f fieldErrors, field string) int64 {
	v, err := tax.ParseFixed(string(d), tax.ScaleQty)
	if err != nil {
		f[field] = "Give litres with up to 3 decimals."
	}
	return v
}

func money(d tax.Dec, f fieldErrors, field string) int64 {
	v, err := tax.ParseFixed(string(d), tax.ScaleMoney)
	if err != nil {
		f[field] = "Give an amount with up to 2 decimals."
	}
	return v
}

// branchAllowed is true when the person holds the action at that branch of the company.
func (q *req) branchAllowed(res string, a authz.Action, branch uuid.UUID) bool {
	if !q.active[branch] {
		return false // the module is not switched on at this branch
	}
	all, ids := q.perms.Branches(res, a)
	if all {
		return true
	}
	for _, id := range ids {
		if id == branch {
			return true
		}
	}
	return false
}

// ---------- Setup ----------

func (h *Handler) setup(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	out := map[string]any{}
	err = h.tx(q, ResSetup, authz.View, func(tx pgx.Tx) error {
		type tank struct {
			ID       uuid.UUID `json:"id"`
			Code     string    `json:"code"`
			Name     string    `json:"name"`
			ItemID   uuid.UUID `json:"itemId"`
			Item     string    `json:"item"`
			Capacity string    `json:"capacity"`
			Kind     string    `json:"kind"`
			Vehicle  *string   `json:"vehicle"`
			Active   bool      `json:"active"`
		}
		rows, err := tx.Query(q.ctx, `SELECT t.id, t.code, t.name, t.item_id, i.name, trim_scale(t.capacity)::text, t.kind, t.vehicle, t.is_active
			FROM pump_tanks t JOIN items i ON i.id = t.item_id WHERE t.branch_id = $1 ORDER BY t.code`, branch)
		if err != nil {
			return err
		}
		tanks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tank, error) {
			var x tank
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.ItemID, &x.Item, &x.Capacity, &x.Kind, &x.Vehicle, &x.Active)
		})
		if err != nil {
			return err
		}
		type nozzle struct {
			ID          uuid.UUID  `json:"id"`
			Code        string     `json:"code"`
			Name        string     `json:"name"`
			TankID      *uuid.UUID `json:"tankId"`
			Tank        *string    `json:"tank"`
			Since       *time.Time `json:"since"`
			Active      bool       `json:"active"`
			DispenserID *uuid.UUID `json:"dispenserId"`
			Dispenser   *string    `json:"dispenser"`
		}
		rows, err = tx.Query(q.ctx, `SELECT n.id, n.code, n.name, m.tank_id, t.code, m.valid_from, n.is_active, n.dispenser_id, ds.code
			FROM pump_nozzles n LEFT JOIN pump_nozzle_tanks m ON m.nozzle_id = n.id AND m.valid_to IS NULL LEFT JOIN pump_tanks t ON t.id = m.tank_id
			LEFT JOIN pump_dispensers ds ON ds.id = n.dispenser_id
			WHERE n.branch_id = $1 ORDER BY n.code`, branch)
		if err != nil {
			return err
		}
		nozzles, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (nozzle, error) {
			var x nozzle
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.TankID, &x.Tank, &x.Since, &x.Active, &x.DispenserID, &x.Dispenser)
		})
		if err != nil {
			return err
		}
		type dispenser struct {
			ID      uuid.UUID `json:"id"`
			Code    string    `json:"code"`
			Name    string    `json:"name"`
			Make    *string   `json:"make"`
			Serial  *string   `json:"serialNo"`
			Active  bool      `json:"active"`
			Nozzles int       `json:"nozzles"`
		}
		rows, err = tx.Query(q.ctx, `SELECT ds.id, ds.code, ds.name, ds.make, ds.serial_no, ds.is_active,
			(SELECT count(*) FROM pump_nozzles n WHERE n.dispenser_id = ds.id)::int
			FROM pump_dispensers ds WHERE ds.branch_id = $1 ORDER BY ds.code`, branch)
		if err != nil {
			return err
		}
		dispensers, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dispenser, error) {
			var x dispenser
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Make, &x.Serial, &x.Active, &x.Nozzles)
		})
		if err != nil {
			return err
		}
		out["dispensers"] = dispensers
		type rate struct {
			ItemID uuid.UUID `json:"itemId"`
			Item   string    `json:"item"`
			Rate   string    `json:"rate"`
			From   time.Time `json:"from"`
		}
		rows, err = tx.Query(q.ctx, `SELECT r.item_id, i.name, r.rate::text, r.effective_from FROM pump_rates r JOIN items i ON i.id = r.item_id
			WHERE r.branch_id = $1 ORDER BY i.name, r.effective_from DESC`, branch)
		if err != nil {
			return err
		}
		rates, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rate, error) {
			var x rate
			return x, r.Scan(&x.ItemID, &x.Item, &x.Rate, &x.From)
		})
		if err != nil {
			return err
		}
		out["tanks"], out["nozzles"], out["rates"] = tanks, nozzles, rates
		// The cash and bank accounts this branch may receive tenders in.
		type account struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		}
		rows, err = tx.Query(q.ctx, `SELECT id, code || ' ' || name FROM accounts WHERE company_id = $1 AND group_code = 'cash_bank' AND is_active
			AND (owner_branch_id IS NULL OR owner_branch_id = $2) ORDER BY code`, q.company, branch)
		if err != nil {
			return err
		}
		accounts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (account, error) {
			var x account
			return x, r.Scan(&x.ID, &x.Name)
		})
		if err != nil {
			return err
		}
		out["tenderAccounts"] = accounts
		// Where settlement charges go (expenses), and where a recovered claim is credited (income or expenses).
		for key, groups := range map[string][]string{"expenseAccounts": {"direct_expenses", "indirect_expenses"}, "recoveryAccounts": {"other_income", "direct_expenses", "indirect_expenses"}, "incomeAccounts": {"other_income"}} {
			rows, err := tx.Query(q.ctx, `SELECT id, code || ' ' || name FROM accounts WHERE company_id = $1 AND group_code = ANY ($2) AND is_active ORDER BY code`, q.company, groups)
			if err != nil {
				return err
			}
			list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (account, error) {
				var x account
				return x, r.Scan(&x.ID, &x.Name)
			})
			if err != nil {
				return err
			}
			out[key] = list
		}
		type limit struct {
			ItemID uuid.UUID `json:"itemId"`
			Item   string    `json:"item"`
			Pct    string    `json:"pct"`
		}
		lrows, err := tx.Query(q.ctx, `SELECT l.item_id, i.name, l.pct::text FROM pump_loss_limits l JOIN items i ON i.id = l.item_id WHERE l.branch_id = $1 ORDER BY i.name`, branch)
		if err != nil {
			return err
		}
		limits, err := pgx.CollectRows(lrows, func(r pgx.CollectableRow) (limit, error) {
			var x limit
			return x, r.Scan(&x.ItemID, &x.Item, &x.Pct)
		})
		if err != nil {
			return err
		}
		out["lossLimits"] = limits
		// Who may take a closed shift's cash as the day manager: active users given a role at this
		// branch or company, and super admins.
		rows, err = tx.Query(q.ctx, `SELECT u.id, u.full_name FROM users u WHERE u.status = 'active' AND (u.is_super_admin OR EXISTS (
			SELECT 1 FROM role_assignments a WHERE a.user_id = u.id AND (a.branch_id = $1 OR a.company_id = $2) AND (a.valid_to IS NULL OR a.valid_to >= current_date)))
			ORDER BY u.full_name LIMIT 200`, branch, q.company)
		if err != nil {
			return err
		}
		type person struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		}
		people, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (person, error) {
			var x person
			return x, r.Scan(&x.ID, &x.Name)
		})
		if err != nil {
			return err
		}
		out["dayManagers"] = people
		// The party and line of business summary sales are billed to.
		type summary struct {
			CustomerID     uuid.UUID  `json:"customerId"`
			Customer       string     `json:"customer"`
			BusinessTypeID uuid.UUID  `json:"businessTypeId"`
			BusinessType   string     `json:"businessType"`
			CashAccountID  *uuid.UUID `json:"cashAccountId"`
			CashAccount    *string    `json:"cashAccount"`
			BankAccountID  *uuid.UUID `json:"bankAccountId"`
			BankAccount    *string    `json:"bankAccount"`
			FleetAccountID *uuid.UUID `json:"fleetAccountId"`
			FleetAccount   *string    `json:"fleetAccount"`
			UPIAccountID   *uuid.UUID `json:"upiAccountId"` // none: UPI goes to the bank account
			UPIAccount     *string    `json:"upiAccount"`
			CardAccountID  *uuid.UUID `json:"cardAccountId"` // none: card goes to the bank account
			CardAccount    *string    `json:"cardAccount"`
			DeliveryItemID *uuid.UUID `json:"deliveryItemId"` // Fuel On Call: what a delivery charge is billed as
			DeliveryItem   *string    `json:"deliveryItem"`
			DeliveryRate   *string    `json:"deliveryRate"`  // a litre, tax included
			TestingLimit   string     `json:"testingLimit"`  // testing litres a nozzle may return a shift without approval
			RoundingLimit  string     `json:"roundingLimit"` // the largest rounding off a shift may book, in rupees
			NetLoadingTDS  string     `json:"netLoadingTds"` // percent of a fleet sale kept back as TDS
		}
		var sp summary
		err = tx.QueryRow(q.ctx, `SELECT p.customer_id, c.name, p.business_type_id, t.name, p.cash_account_id, ca.code || ' ' || ca.name,
			       p.bank_account_id, ba.code || ' ' || ba.name, p.fleet_account_id, fa.code || ' ' || fa.name,
			       p.upi_account_id, ua.code || ' ' || ua.name, p.card_account_id, ka.code || ' ' || ka.name, p.delivery_item_id, di.name, p.delivery_rate::text, trim_scale(p.testing_limit)::text, p.rounding_limit::text, trim_scale(p.net_loading_tds)::text
			  FROM pump_branches p JOIN customers c ON c.id = p.customer_id JOIN business_types t ON t.id = p.business_type_id
			  LEFT JOIN accounts ca ON ca.id = p.cash_account_id LEFT JOIN accounts ba ON ba.id = p.bank_account_id
			  LEFT JOIN accounts fa ON fa.id = p.fleet_account_id LEFT JOIN accounts ua ON ua.id = p.upi_account_id LEFT JOIN accounts ka ON ka.id = p.card_account_id
			  LEFT JOIN items di ON di.id = p.delivery_item_id WHERE p.branch_id = $1`, branch).
			Scan(&sp.CustomerID, &sp.Customer, &sp.BusinessTypeID, &sp.BusinessType, &sp.CashAccountID, &sp.CashAccount, &sp.BankAccountID, &sp.BankAccount,
				&sp.FleetAccountID, &sp.FleetAccount, &sp.UPIAccountID, &sp.UPIAccount, &sp.CardAccountID, &sp.CardAccount,
				&sp.DeliveryItemID, &sp.DeliveryItem, &sp.DeliveryRate, &sp.TestingLimit, &sp.RoundingLimit, &sp.NetLoadingTDS)
		if errors.Is(err, pgx.ErrNoRows) {
			out["summaryParty"] = nil
			return nil
		}
		out["summaryParty"] = sp
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type tankInput struct {
	BranchID string  `json:"branchId"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	ItemID   string  `json:"itemId"`
	Capacity tax.Dec `json:"capacity"`
	// A bowser (the mobile tank of a Fuel On Call Delivery branch) names its vehicle.
	Kind    string `json:"kind"`
	Vehicle string `json:"vehicle"`
}

func (h *Handler) createTank(w http.ResponseWriter, r *http.Request) {
	var in tankInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err1 := uuid.Parse(in.BranchID)
	item, err2 := uuid.Parse(in.ItemID)
	if err1 != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up the pump."
	}
	if err2 != nil {
		f["itemId"] = "Choose the product this tank holds."
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		f["name"] = "Use 1 to 80 characters."
	}
	capacity := qty(in.Capacity, f, "capacity")
	if capacity <= 0 {
		f["capacity"] = "Give the tank's capacity in litres."
	}
	kind, vehicle := in.Kind, strings.ToUpper(strings.TrimSpace(in.Vehicle))
	switch kind {
	case "", "fixed":
		kind, vehicle = "fixed", ""
	case "bowser":
		if vehicle == "" || len(vehicle) > 20 {
			f["vehicle"] = "Give the registration of the vehicle the bowser is on."
		}
	default:
		f["kind"] = "Choose a fixed tank or a bowser."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err := h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var itemKind string
		if err := tx.QueryRow(q.ctx, `SELECT kind FROM items WHERE id = $1 AND company_id = $2 AND is_active`, item, q.company).Scan(&itemKind); err != nil || itemKind != "goods" {
			return fieldErrors{"itemId": "Choose an active goods item of this company."}
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_tanks (id, company_id, branch_id, code, name, item_id, capacity, kind, vehicle, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric / 1000, $8, NULLIF($9, ''), $10)`,
			id, q.company, branch, code, name, item, capacity, kind, vehicle, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "tank_created", "pump_tank", id.String(), map[string]any{"code": code, "item": item, "capacity": tax.FormatFixed(capacity, tax.ScaleQty)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) createNozzle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string `json:"branchId"`
		Code     string `json:"code"`
		Name     string `json:"name"`
		TankID   string `json:"tankId"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up the pump."
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if !codePattern.MatchString(code) {
		f["code"] = "Use 1 to 20 capital letters, digits, - or _."
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = code
	}
	tank, err := uuid.Parse(in.TankID)
	if err != nil {
		f["tankId"] = "Choose the tank this nozzle draws from."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		var tb uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM pump_tanks WHERE id = $1 AND is_active`, tank).Scan(&tb); err != nil || tb != branch {
			return fieldErrors{"tankId": "Choose an active tank of the same branch."}
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_nozzles (id, company_id, branch_id, code, name, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, q.company, branch, code, name, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_nozzle_tanks (company_id, nozzle_id, tank_id, valid_from, created_by) VALUES ($1, $2, $3, now(), $4)`,
			q.company, id, tank, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "nozzle_created", "pump_nozzle", id.String(), map[string]any{"code": code, "tank": tank})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// mapNozzle moves a nozzle to another tank from a moment on; the earlier mapping keeps its history.
func (h *Handler) mapNozzle(w http.ResponseWriter, r *http.Request) {
	nozzle, err := uuid.Parse(chi.URLParam(r, "nozzleID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		TankID string    `json:"tankId"`
		From   time.Time `json:"from"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	tank, err := uuid.Parse(in.TankID)
	if err != nil || in.From.IsZero() {
		reply(w, r, fieldErrors{"tankId": "Choose a tank and the moment it takes over."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var nb, tb uuid.UUID
		var item uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM pump_nozzles WHERE id = $1`, nozzle).Scan(&nb); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, item_id FROM pump_tanks WHERE id = $1 AND is_active`, tank).Scan(&tb, &item); err != nil || tb != nb {
			return fieldErrors{"tankId": "Choose an active tank of the same branch."}
		}
		var since time.Time
		err := tx.QueryRow(q.ctx, `SELECT valid_from FROM pump_nozzle_tanks WHERE nozzle_id = $1 AND valid_to IS NULL FOR UPDATE`, nozzle).Scan(&since)
		if err == nil && !in.From.After(since) {
			return fieldErrors{"from": "The new tank must take over after the current one started."}
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_nozzle_tanks SET valid_to = $2 WHERE nozzle_id = $1 AND valid_to IS NULL`, nozzle, in.From); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_nozzle_tanks (company_id, nozzle_id, tank_id, valid_from, created_by) VALUES ($1, $2, $3, $4, $5)`,
			q.company, nozzle, tank, in.From, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "nozzle_mapped", "pump_nozzle", nozzle.String(), map[string]any{"tank": tank, "from": in.From})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) createRate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string    `json:"branchId"`
		ItemID   string    `json:"itemId"`
		Rate     tax.Dec   `json:"rate"`
		From     time.Time `json:"from"`
		Confirm  bool      `json:"confirm"` // a rate more than 10% off the current one, confirmed
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	branch, err1 := uuid.Parse(in.BranchID)
	item, err2 := uuid.Parse(in.ItemID)
	if err1 != nil || !q.branchAllowed(ResSetup, authz.Create, branch) {
		f["branchId"] = "Choose a branch where you may set up the pump."
	}
	if err2 != nil {
		f["itemId"] = "Choose a product."
	}
	rate := money(in.Rate, f, "rate")
	if rate <= 0 {
		f["rate"] = "Give the rate per litre."
	}
	if in.From.IsZero() {
		f["from"] = "Give the moment the rate takes effect."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	err := h.tx(q, ResSetup, authz.Create, func(tx pgx.Tx) error {
		// A rate never reaches back into a closed shift, nor into one reopened for correction (it closed
		// before and recloses at the rates it sold at): what it sold at stays as it was.
		var last *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT max(closed_at) FROM pump_shifts WHERE branch_id = $1 AND status IN ('closed', 'correction')`, branch).Scan(&last); err != nil {
			return err
		}
		if last != nil && !in.From.After(*last) {
			return fieldErrors{"from": "A rate takes effect after the last closed shift of this branch, closed " + last.In(istZone).Format("02/01/2006 15:04") + "."}
		}
		// A rate far from the one in effect is most often a typing mistake (9.08 for 90.80): it goes in
		// only once confirmed.
		var current *int64
		if err := tx.QueryRow(q.ctx, `SELECT (rate * 100)::bigint FROM pump_rates WHERE branch_id = $1 AND item_id = $2 AND effective_from <= $3
			ORDER BY effective_from DESC LIMIT 1`, branch, item, in.From).Scan(&current); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if current != nil && !in.Confirm && (rate*10 > *current*11 || rate*10 < *current*9) {
			return problem(http.StatusConflict, "rate_far", fmt.Sprintf("₹%s is more than 10%% off the rate in effect, ₹%s. Check it, then confirm it.", tax.Money(rate), tax.Money(*current)))
		}
		if _, err := tx.Exec(q.ctx, `SAVEPOINT pump_rate`); err != nil {
			return err
		}
		_, err := tx.Exec(q.ctx, `INSERT INTO pump_rates (company_id, branch_id, item_id, rate, effective_from, created_by) VALUES ($1, $2, $3, $4::numeric / 100, $5, $6)`,
			q.company, branch, item, rate, in.From, q.p.UserID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			if _, err := tx.Exec(q.ctx, `ROLLBACK TO SAVEPOINT pump_rate`); err != nil {
				return err
			}
			return fieldErrors{"from": "This product already has a rate from that moment."}
		}
		if err != nil {
			return err
		}
		q.audit(tx, "rate_set", "pump_rate", item.String(), map[string]any{"branch": branch, "rate": tax.Money(rate), "from": in.From})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// ---------- Days ----------

func (h *Handler) listDays(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	type shiftRow struct {
		ID     uuid.UUID `json:"id"`
		No     int       `json:"no"`
		Status string    `json:"status"`
		// Recovery: why the shift needs recovery (FPR-12), so no list offers to close or reclose it.
		Recovery *recoveryView `json:"recovery,omitempty"`
	}
	type dayRow struct {
		ID        uuid.UUID  `json:"id"`
		Day       string     `json:"day"`
		Status    string     `json:"status"`
		OpenedBy  *string    `json:"openedBy"`
		OpenedAt  time.Time  `json:"openedAt"`
		ClosedBy  *string    `json:"closedBy"`
		ClosedAt  *time.Time `json:"closedAt"`
		Shifts    []shiftRow `json:"shifts"`
		Ref       *string    `json:"ref"`
		EODNo     *int       `json:"eodNo"`
		ManagerID *string    `json:"managerId"`
		Manager   *string    `json:"manager"`
		StartAt   *time.Time `json:"startAt"`
		EndAt     *time.Time `json:"endAt"`
		Planned   *int       `json:"shiftsPlanned"`
		Rates     []dayRate  `json:"rates"`
		UpdatedBy *string    `json:"updatedBy"`
		UpdatedAt *time.Time `json:"updatedAt"`
		Round     int        `json:"correctionRound"` // Correction Mode: 0 until first reopened
		State     string     `json:"state"`           // Open, Closed, Correction or Reclosed
	}
	var out []dayRow
	err = h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT d.id, d.day::text, d.status, ou.full_name, d.opened_at, cu.full_name, d.closed_at,
			COALESCE((SELECT json_agg(json_build_object('id', s.id, 'no', s.shift_no, 'status', s.status) ORDER BY s.shift_no) FROM pump_shifts s WHERE s.day_id = d.id), '[]'),
			d.ref_no, d.eod_no, d.manager_id::text, e.name, d.start_at, d.end_at, d.shifts_planned,
			COALESCE((SELECT json_agg(json_build_object('itemId', r.item_id, 'item', i.name, 'rate', r.rate::text) ORDER BY i.name) FROM pump_day_rates r JOIN items i ON i.id = r.item_id WHERE r.day_id = d.id), '[]'),
			uu.full_name, d.updated_at, d.correction_round
			FROM pump_days d LEFT JOIN users ou ON ou.id = d.opened_by LEFT JOIN users cu ON cu.id = d.closed_by
			LEFT JOIN users uu ON uu.id = d.updated_by LEFT JOIN employees e ON e.id = d.manager_id
			WHERE d.branch_id = $1 ORDER BY d.day DESC LIMIT 400`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayRow, error) {
			var x dayRow
			err := r.Scan(&x.ID, &x.Day, &x.Status, &x.OpenedBy, &x.OpenedAt, &x.ClosedBy, &x.ClosedAt, &x.Shifts,
				&x.Ref, &x.EODNo, &x.ManagerID, &x.Manager, &x.StartAt, &x.EndAt, &x.Planned, &x.Rates, &x.UpdatedBy, &x.UpdatedAt, &x.Round)
			x.State = dayState(x.Status, x.Round)
			return x, err
		})
		if err != nil {
			return err
		}
		rec, err := recoveryShifts(q, tx, branch, time.Time{}, time.Time{})
		if err != nil {
			return err
		}
		why := map[uuid.UUID]recoveryView{}
		for _, r := range rec {
			why[r.ShiftID] = r.View
		}
		for i := range out {
			for j := range out[i].Shifts {
				if v, ok := why[out[i].Shifts[j].ID]; ok {
					out[i].Shifts[j].Recovery = &v
				}
			}
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []dayRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"days": out})
}

func (h *Handler) openDay(w http.ResponseWriter, r *http.Request) {
	var in dayHeader
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResDay, authz.Create, branch) {
		reply(w, r, fieldErrors{"branchId": "Choose a branch where you manage the pump day."})
		return
	}
	day, err := time.Parse("2006-01-02", in.Day)
	if err != nil || day.After(tax.Today()) {
		reply(w, r, fieldErrors{"day": "Choose a day up to today."})
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResDay, authz.Create, func(tx pgx.Tx) error {
		var open int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM pump_days WHERE branch_id = $1 AND status IN ('open', 'correction') AND day < $2`, branch, day).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			return fieldErrors{"day": "Close the earlier open day first."}
		}
		// Days run in order: a day before the branch's latest one would sit behind shifts, dips and
		// receipts already counted after it.
		var latest *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT max(day) FROM pump_days WHERE branch_id = $1`, branch).Scan(&latest); err != nil {
			return err
		}
		if latest != nil && day.Before(*latest) {
			return fieldErrors{"day": "Days run in order; this branch already has " + latest.Format("02/01/2006") + "."}
		}
		// The station sells fuel only under a valid explosives (PESO) licence, once one is recorded.
		var until *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT max(valid_until) FROM pump_compliance WHERE branch_id = $1 AND kind = 'explosives_licence'`, branch).Scan(&until); err != nil {
			return err
		}
		if until != nil && until.Before(day) {
			return problem(http.StatusConflict, "licence_expired", "The explosives (PESO) licence ran out on "+until.Format("02/01/2006")+"; renew it in the compliance register, then open the day.")
		}
		from, to, manager, rates, err := checkHeader(q, tx, in, branch, day, nil)
		if err != nil {
			return err
		}
		ref, err := dayRef(q, tx, branch, day)
		if err != nil {
			return err
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_days (id, company_id, branch_id, day, opened_by, ref_no, eod_no, manager_id, start_at, end_at, shifts_planned)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, q.company, branch, day, q.p.UserID, ref, in.EODNo, manager, from, to, in.Shifts); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				if strings.Contains(pg.ConstraintName, "eod_no") {
					return fieldErrors{"eodNo": fmt.Sprintf("EOD number %d is already used at this pump.", in.EODNo)}
				}
				return fieldErrors{"day": "This day is already open or closed here."}
			}
			return err
		}
		if err := saveDayRates(q, tx, id, rates); err != nil {
			return err
		}
		q.audit(tx, "day_opened", "pump_day", id.String(), map[string]any{"branch": branch, "day": in.Day, "ref": ref, "eodNo": in.EODNo,
			"start": from, "end": to, "shifts": in.Shifts})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) closeDay(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var status string
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT status, correction_round FROM pump_days WHERE id = $1 FOR UPDATE`, id).Scan(&status, &round); err != nil {
			return err
		}
		if status != "open" && status != "correction" {
			return problem(http.StatusConflict, "already_closed", "This day is already closed.")
		}
		var shifts, open int
		if err := tx.QueryRow(q.ctx, `SELECT count(*), count(*) FILTER (WHERE status = 'open') FROM pump_shifts WHERE day_id = $1`, id).Scan(&shifts, &open); err != nil {
			return err
		}
		if shifts == 0 {
			return problem(http.StatusConflict, "no_shift", "A day closes after at least one shift.")
		}
		// A shift needing recovery does not keep the day open (Rajan, 1 Jan 2027, FPR-12): it stays out
		// of every posted total and shows on the Day Summary until it is recovered.
		if n, err := closableCorrections(q, tx, id); err != nil {
			return err
		} else {
			open += n
		}
		if open > 0 {
			return problem(http.StatusConflict, "shift_open", fmt.Sprintf("%d shift(s) of this day are still open.", open))
		}
		// Day Start named the shifts the day runs: each of them is opened and closed first.
		var planned *int
		if err := tx.QueryRow(q.ctx, `SELECT shifts_planned FROM pump_days WHERE id = $1`, id).Scan(&planned); err != nil {
			return err
		}
		if planned != nil && shifts < *planned {
			return problem(http.StatusConflict, "shift_missing", fmt.Sprintf("This day runs %d shift(s) and %d are closed. Run the rest, or reduce the shifts on Day Start, then close the day.", *planned, shifts))
		}
		if msg, err := dayCoverage(q, tx, id); err != nil {
			return err
		} else if msg != "" {
			return problem(http.StatusConflict, "day_interval_gap", msg)
		}
		var dips, receipts int
		if err := tx.QueryRow(q.ctx, `SELECT
			(SELECT count(*) FROM pump_dips p JOIN pump_tanks t ON t.id = p.tank_id JOIN pump_days d ON d.branch_id = t.branch_id WHERE d.id = $1 AND p.status = 'pending'),
			(SELECT count(*) FROM pump_receipts r JOIN pump_days d ON d.branch_id = r.branch_id WHERE d.id = $1 AND r.status = 'pending')`, id).Scan(&dips, &receipts); err != nil {
			return err
		}
		if dips > 0 {
			return problem(http.StatusConflict, "dip_pending", fmt.Sprintf("%d tank dip(s) differ from the book and wait for their check.", dips))
		}
		if receipts > 0 {
			return problem(http.StatusConflict, "receipt_pending", fmt.Sprintf("%d tanker receipt(s) differ from their bill or challan and wait for their check.", receipts))
		}
		// The day's stock closes on a dip of every active tank taken after its last shift closed (or
		// reclosed: a reclose keeps the first close's time on the shift and its own on the round).
		var missing []string
		rows, err := tx.Query(q.ctx, `
			SELECT t.code FROM pump_days d JOIN pump_tanks t ON t.branch_id = d.branch_id AND t.is_active
			 WHERE d.id = $1 AND NOT EXISTS (
			   SELECT 1 FROM pump_dips p WHERE p.tank_id = t.id AND p.status <> 'rejected'
			      AND (p.measured_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN d.day AND COALESCE((d.end_at AT TIME ZONE 'Asia/Kolkata')::date, d.day)
			      AND p.measured_at >= COALESCE((SELECT max(GREATEST(s.closed_at, (SELECT max(c.closed_at) FROM pump_shift_corrections c WHERE c.shift_id = s.id)))
			                                    FROM pump_shifts s WHERE s.day_id = d.id), '-infinity'))
			 ORDER BY t.code`, id)
		if err != nil {
			return err
		}
		if missing, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(missing) > 0 {
			return problem(http.StatusConflict, "closing_dip_missing", "Take the closing dip of tank "+strings.Join(missing, ", ")+" after the day's last shift, then close the day.")
		}
		// The oil companies' rules keep two daily records: the density of each tank that sold, in the
		// density register, and a passed 5-litre measure check of each nozzle that sold.
		rows, err = tx.Query(q.ctx, `
			SELECT DISTINCT t.code FROM pump_tank_allocations a JOIN pump_shifts s ON s.id = a.shift_id JOIN pump_tanks t ON t.id = a.tank_id
			 JOIN pump_days d ON d.id = s.day_id
			 WHERE s.day_id = $1 AND a.litres > 0 AND NOT EXISTS (SELECT 1 FROM pump_densities x WHERE x.tank_id = t.id AND x.day = d.day)
			 ORDER BY t.code`, id)
		if err != nil {
			return err
		}
		if missing, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(missing) > 0 {
			return problem(http.StatusConflict, "density_missing", "Record the day's density of tank "+strings.Join(missing, ", ")+" in the density register, then close the day.")
		}
		rows, err = tx.Query(q.ctx, `
			SELECT DISTINCT n.code FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id JOIN pump_nozzles n ON n.id = r.nozzle_id
			 JOIN pump_days d ON d.id = s.day_id
			 WHERE s.day_id = $1 AND r.closing > r.opening AND NOT EXISTS (SELECT 1 FROM pump_measure_checks m WHERE m.nozzle_id = r.nozzle_id AND m.passed
			   AND (m.checked_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN d.day AND COALESCE((d.end_at AT TIME ZONE 'Asia/Kolkata')::date, d.day))
			 ORDER BY n.code`, id)
		if err != nil {
			return err
		}
		if missing, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(missing) > 0 {
			return problem(http.StatusConflict, "measure_check_missing", "Record the day's passed 5-litre measure check of nozzle "+strings.Join(missing, ", ")+", then close the day.")
		}
		// Every closed shift's cash is with the day manager: handed over and accepted with their count.
		var unaccepted []string
		rows, err = tx.Query(q.ctx, `SELECT s.shift_no::text FROM pump_shifts s WHERE s.day_id = $1 AND s.status = 'closed' AND COALESCE(s.counted_cash, 0) > 0
			AND NOT EXISTS (SELECT 1 FROM pump_cash_handovers h WHERE h.shift_id = s.id AND h.stage = 'day' AND h.accepted_at IS NOT NULL) ORDER BY s.shift_no`, id)
		if err != nil {
			return err
		}
		if unaccepted, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(unaccepted) > 0 {
			return problem(http.StatusConflict, "cash_not_accepted", "The day manager has not accepted the cash of shift "+strings.Join(unaccepted, ", ")+"; hand it over and have it accepted, then close the day.")
		}
		// Every difference between cash handed to the day manager and their count is resolved.
		rows, err = tx.Query(q.ctx, `SELECT s.shift_no::text || ' (' || h.difference::text || ')' FROM pump_cash_handovers h JOIN pump_shifts s ON s.id = h.shift_id
			WHERE s.day_id = $1 AND s.status = 'closed' AND h.stage = 'day' AND h.difference <> 0 AND h.resolved_at IS NULL ORDER BY s.shift_no`, id)
		if err != nil {
			return err
		}
		unresolved, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(unresolved) > 0 {
			return problem(http.StatusConflict, "cash_difference_unresolved", "The cash difference at handover of shift "+strings.Join(unresolved, ", ")+
				" is not resolved; another manager approves how it is settled, then close the day.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_days SET status = 'closed', closed_by = $2, closed_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		if status == "correction" {
			if err := closeDayCorrection(q, tx, id, round); err != nil {
				return err
			}
		}
		q.audit(tx, "day_closed", "pump_day", id.String(), map[string]any{"shifts": shifts, "round": round})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
