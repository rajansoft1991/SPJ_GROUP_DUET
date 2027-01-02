package pump

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/plugin"
)

// The Fuel station as a plug-in business module: its own schema in migrations/, its routes, and
// its guard against being switched off or removed with work in flight.

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Version is the Fuel station package's version.
const Version = "1.8.0"

func init() {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err)
	}
	plugin.RegisterModule(plugin.Module{
		Code: "pump", Name: "Fuel station", Version: Version, Migrations: sub, TablePrefix: "pump_", Sort: 20,
		Mount: func(pool *pgxpool.Pool, r chi.Router) { New(pool).Routes(r) },
		Guard: offGuard, BranchGuard: branchGuard,
	})
}

type activeKey struct{}

// activeBranches puts in the request the company's branches the Fuel station is switched on at.
// Inside a company that has the module on, only those open it: other branches' days, tanks and
// shifts are out of reach, whatever the user's rights.
func (h *Handler) activeBranches(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		active := map[uuid.UUID]bool{}
		if q.p != nil && q.perms != nil {
			err := db.InCompanyTx(r.Context(), h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
				rows, err := tx.Query(r.Context(), `SELECT branch_id FROM plugin_branches WHERE company_id = $1 AND code = 'pump' AND enabled`, q.company)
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
		// A list or report asked for one branch answers only where the module is on.
		if b := r.URL.Query().Get("branch"); b != "" {
			if id, err := uuid.Parse(b); err == nil && !active[id] {
				httpx.Fail(w, http.StatusForbidden, "module_off_at_branch", "The Fuel station is not switched on at this branch.")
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

// branchGuard keeps the Fuel station on at a branch while it has work in flight there: an open day
// or shift (a shift in correction or recovery too), a dip or tanker receipt waiting for its check, or
// an open delivery order.
func branchGuard(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (string, error) {
	var days, shifts, dips, receipts, orders int
	if err := tx.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM pump_days WHERE branch_id = $1 AND status = 'open'),
		(SELECT count(*) FROM pump_shifts WHERE branch_id = $1 AND status IN ('open', 'correction', 'recovery')),
		(SELECT count(*) FROM pump_dips p JOIN pump_tanks t ON t.id = p.tank_id WHERE t.branch_id = $1 AND p.status = 'pending'),
		(SELECT count(*) FROM pump_receipts r JOIN pump_tanks t ON t.id = r.tank_id WHERE t.branch_id = $1 AND r.status = 'pending'),
		(SELECT count(*) FROM pump_orders WHERE branch_id = $1 AND status IN ('booked', 'part_delivered'))`, branch).Scan(&days, &shifts, &dips, &receipts, &orders); err != nil {
		return "", err
	}
	var open []string
	for _, x := range []struct {
		n    int
		what string
	}{{days, "open day"}, {shifts, "shift open, in correction or needing recovery"}, {dips, "dip waiting for its check"}, {receipts, "tanker receipt waiting for its check"}, {orders, "open delivery order"}} {
		if x.n > 0 {
			open = append(open, fmt.Sprintf("%d %s", x.n, x.what))
		}
	}
	if len(open) == 0 {
		return "", nil
	}
	return "The Fuel station has " + strings.Join(open, ", ") + " at this branch; finish them before switching it off here.", nil
}
