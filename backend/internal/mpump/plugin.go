// Package mpump is the Petroleum Moving Pump (Fuel On Call Delivery) plug-in business module (Rajan's
// prompt of 31 Dec 2026): tanker-wise stock, meters, transfers, deliveries with actual and billed
// valuation, and the shift's money and quantity reconciliation. It is a business of its own, with its
// own schema (migrations/, tables mpump_*), routes under /c/{companyID}/mpump, rights (mpump.*) and
// switch; it needs no other plug-in module. The Fixed Pump (package pump) and its bowser delivery are
// untouched.
package mpump

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/modguard"
	"spjerp/internal/plugin"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Version is the Moving Pump package's version.
const Version = "0.5.0"

// Code is the module's code in the modules table.
const Code = "mpump"

const (
	ResSetup = "mpump.setup"
	ResDay   = "mpump.day"
	ResShift = "mpump.shift"
	ResStock = "mpump.stock"
)

var ist = time.FixedZone("IST", 5*3600+1800)

func init() {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err)
	}
	plugin.RegisterModule(plugin.Module{
		Code: Code, Name: "Moving Pump (Fuel On Call Delivery)", Version: Version, Migrations: sub, TablePrefix: "mpump_", Sort: 21,
		Mount: func(pool *pgxpool.Pool, r chi.Router) { (&Handler{pool: pool}).Routes(r) },
		Guard: offGuard, BranchGuard: branchGuard,
	})
	modguard.Register(Code, offGuard)
	modguard.RegisterCancel(cancelGuard)
}

// Handler serves the module's routes under /c/{companyID}/mpump.
type Handler struct{ pool *pgxpool.Pool }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/mpump", func(r chi.Router) {
		r.Use(h.activeBranches)
		// Masters
		r.With(authz.Require(ResSetup, authz.View)).Get("/setup", h.setup)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/branches/{branchID}", h.saveBranch)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/units", h.createUnit)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/units/{unitID}", h.updateUnit)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/units/{unitID}/chart", h.saveChart)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/staff-roles", h.saveStaffRoles)
		r.With(authz.Require(ResSetup, authz.Create)).Post("/rates", h.createRate)
		r.With(requireAny(ResSetup, ResDay, ResShift, ResStock)).Get("/people", h.people)
		// Unit stock
		r.With(authz.Require(ResStock, authz.View)).Get("/stock", h.stock)
		r.With(authz.Require(ResStock, authz.Create)).Post("/fills", h.fill)
		// Daily Update
		r.With(authz.Require(ResDay, authz.View)).Get("/days", h.listDays)
		r.With(authz.Require(ResDay, authz.Create)).Get("/days/new", h.newDay)
		r.With(authz.Require(ResDay, authz.Create)).Post("/days", h.createDay)
		r.With(authz.Require(ResDay, authz.Edit)).Put("/days/{dayID}", h.updateDay)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/units", h.dayUnits)
		r.With(authz.Require(ResDay, authz.Create)).Put("/days/{dayID}/units", h.saveDayUnits)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/meters", h.dayMeters)
		r.With(authz.Require(ResDay, authz.Create)).Put("/days/{dayID}/meters", h.saveDayMeters)
		r.With(authz.Require(ResDay, authz.View)).Get("/days/{dayID}/mis", h.dayMIS)
		r.With(authz.Require(ResDay, authz.Edit)).Put("/days/{dayID}/mis", h.saveDayMIS)
		// Shift Update: the shift, Tanker Detail and the tanker vouchers
		r.With(authz.Require(ResShift, authz.Create)).Post("/days/{dayID}/shifts", h.openShift)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts", h.listShifts)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}", h.getShift)
		r.With(authz.Require(ResShift, authz.Create)).Put("/shifts/{shiftID}/tankers", h.saveTankers)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/units/{unitID}", h.unitLines)
		r.With(authz.Require(ResShift, authz.Create)).Post("/shifts/{shiftID}/lines", h.addLine)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/lines/{lineID}/cancel", h.cancelLine)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/lines/{lineID}/correct", h.correctLine)
		r.With(authz.Require(ResShift, authz.View)).Get("/lines/{lineID}/correction-status", h.correctionStatus)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/breakdown", h.breakdown)
		// Stage 3: the money masters, the shift's money vouchers and the posting preview
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/branches/{branchID}/accounts", h.saveAccounts)
		r.With(requireAny(ResSetup, ResShift)).Get("/money-masters", h.moneyMasters)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/mops", h.saveMops)
		r.With(authz.Require(ResSetup, authz.Edit)).Post("/mops/standard", h.addStandardMops)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/expense-items", h.saveExpenseItems)
		r.With(authz.Require(ResSetup, authz.Edit)).Put("/fleet-cards", h.saveFleetCards)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/entries", h.shiftEntries)
		r.With(authz.Require(ResShift, authz.Create)).Post("/shifts/{shiftID}/entries", h.addEntry)
		r.With(authz.Require(ResShift, authz.Edit)).Post("/entries/{entryID}/cancel", h.cancelEntry)
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/posting-preview", h.postingPreview)
		// Stage 4: Final Reconciliation, close with posting, and Day and Shift Correction Mode
		r.With(authz.Require(ResShift, authz.View)).Get("/shifts/{shiftID}/reconciliation", h.shiftReconciliation)
		r.With(authz.Require(ResShift, authz.Approve)).Post("/shifts/{shiftID}/close", h.closeShift)
		r.With(authz.Require(ResShift, authz.Approve)).Post("/shifts/{shiftID}/reopen", h.reopenShift)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/days/{dayID}/close", h.closeDay)
		r.With(authz.Require(ResDay, authz.Approve)).Post("/days/{dayID}/reopen", h.reopenDay)
	})
}

// requireAny lets a request through when the user may view any of the resources.
func requireAny(res ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s := authz.ScopeFrom(r.Context()); s != nil && s.Perms != nil {
				for _, x := range res {
					if all, ids := s.Perms.Branches(x, authz.View); all || len(ids) > 0 {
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

// activeBranches puts in the request the company's branches the Moving Pump is switched on at.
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
				httpx.Fail(w, http.StatusForbidden, "module_off_at_branch", "The Moving Pump is not switched on at this branch.")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), activeKey{}, active)))
	})
}

func activeFrom(ctx context.Context) map[uuid.UUID]bool {
	a, _ := ctx.Value(activeKey{}).(map[uuid.UUID]bool)
	return a
}

// offGuard keeps the Moving Pump on while a company has an open day; switched off, nothing is deleted.
func offGuard(ctx context.Context, tx pgx.Tx, company uuid.UUID) (string, error) {
	var installed bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('mpump_days') IS NOT NULL`).Scan(&installed); err != nil || !installed {
		return "", err
	}
	var days int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mpump_days WHERE company_id = $1 AND status IN ('open', 'correction')`, company).Scan(&days); err != nil {
		return "", err
	}
	if days == 0 {
		return "", nil
	}
	return fmt.Sprintf("Moving Pump has %d open day(s). Close them, then switch the module off; its posted records stay.", days), nil
}

// branchGuard keeps the Moving Pump on at a branch while that branch has an open day.
func branchGuard(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (string, error) {
	var days int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mpump_days WHERE branch_id = $1 AND status IN ('open', 'correction')`, branch).Scan(&days); err != nil {
		return "", err
	}
	if days == 0 {
		return "", nil
	}
	return "The Moving Pump has " + strings.TrimSpace(fmt.Sprintf("%d open day", days)) + " at this branch; close it before switching the module off here.", nil
}
