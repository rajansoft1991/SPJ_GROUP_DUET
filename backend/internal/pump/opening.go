package pump

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ---------- Opening stock of a product held in several tanks (schema 2) ----------

// When a product is held in more than one tank at a branch, no single tank's first dip can be set
// against the product's stock. So each tank's first dip waits ("pending"), and is no opening balance
// for the tank book, the Daily Stock Register or the stock check, until one person proposes the
// allocation (every active tank of the product, each with its first dip as the evidence of what it
// held) and another approves it. The proposal records the product's stock at that moment, so the
// difference between the tanks and the stock stays in view; the stock check then follows it.

// openingDip says whether a dip is the first dip of a tank whose product is held in several tanks:
// one that only an opening allocation accepts.
func openingDip(q *req, tx pgx.Tx, dip uuid.UUID) (bool, error) {
	var first bool
	err := tx.QueryRow(q.ctx, `SELECT NOT EXISTS (SELECT 1 FROM pump_dips e WHERE e.tank_id = d.tank_id AND e.measured_at < d.measured_at AND e.status IN ('matched', 'approved'))
		AND EXISTS (SELECT 1 FROM pump_tanks o WHERE o.branch_id = t.branch_id AND o.item_id = t.item_id AND o.id <> t.id AND o.is_active)
		FROM pump_dips d JOIN pump_tanks t ON t.id = d.tank_id WHERE d.id = $1`, dip).Scan(&first)
	return first, err
}

type allocationRow struct {
	ID         uuid.UUID  `json:"id"`
	Item       string     `json:"item"`
	ItemID     uuid.UUID  `json:"itemId"`
	Tank       string     `json:"tank"`
	Litres     string     `json:"litres"`
	DipAt      time.Time  `json:"dipAt"`
	BookLitres string     `json:"bookLitres"` // the product's stock at the branch when proposed
	Status     string     `json:"status"`
	ProposedBy string     `json:"proposedBy"`
	CheckedBy  *string    `json:"checkedBy"`
	CheckedAt  *time.Time `json:"checkedAt"`
}

// proposeOpening records the allocation of a product's opening stock across its tanks.
func (h *Handler) proposeOpening(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string `json:"branchId"`
		ItemID   string `json:"itemId"`
		Lines    []struct {
			TankID string `json:"tankId"`
			DipID  string `json:"dipId"`
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	branch, err1 := uuid.Parse(in.BranchID)
	item, err2 := uuid.Parse(in.ItemID)
	if err1 != nil || err2 != nil || len(in.Lines) < 2 {
		reply(w, r, fieldErrors{"lines": "Choose the branch, the product, and the first dip of each of its tanks."})
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResDip, authz.Create, branch) {
		reply(w, r, errNoAccess)
		return
	}
	err := h.tx(q, ResDip, authz.Create, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT id, code FROM pump_tanks WHERE branch_id = $1 AND item_id = $2 AND is_active ORDER BY code`, branch, item)
		if err != nil {
			return err
		}
		type tk struct {
			id   uuid.UUID
			code string
		}
		tanks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tk, error) { var x tk; return x, r.Scan(&x.id, &x.code) })
		if err != nil {
			return err
		}
		if len(tanks) < 2 {
			return fieldErrors{"itemId": "The product is held in one tank here; its first dip is set against the stock without an allocation."}
		}
		given := map[uuid.UUID]uuid.UUID{}
		for _, l := range in.Lines {
			t, e1 := uuid.Parse(l.TankID)
			d, e2 := uuid.Parse(l.DipID)
			if e1 != nil || e2 != nil {
				return fieldErrors{"lines": "Choose a tank and its first dip on each line."}
			}
			given[t] = d
		}
		var latest time.Time
		type line struct {
			tank, dip uuid.UUID
			litres    int64
		}
		var lines []line
		var missing []string
		for _, t := range tanks {
			d, ok := given[t.id]
			if !ok {
				missing = append(missing, t.code)
				continue
			}
			var at time.Time
			var litres int64
			var status string
			err := tx.QueryRow(q.ctx, `SELECT measured_at, (measured * 1000)::bigint, status FROM pump_dips WHERE id = $1 AND tank_id = $2`, d, t.id).Scan(&at, &litres, &status)
			if errors.Is(err, pgx.ErrNoRows) {
				return fieldErrors{"lines": "The dip given for tank " + t.code + " is not one of its dips."}
			} else if err != nil {
				return err
			}
			first, err := openingDip(q, tx, d)
			if err != nil {
				return err
			}
			if !first || status != "pending" {
				return fieldErrors{"lines": "Give tank " + t.code + "'s first dip, still waiting; it has an accepted dip already."}
			}
			lines = append(lines, line{t.id, d, litres})
			if at.After(latest) {
				latest = at
			}
		}
		if len(missing) > 0 {
			return fieldErrors{"lines": "Every tank of the product is in the allocation; add the first dip of tank " + strings.Join(missing, ", ") + "."}
		}
		if len(given) != len(tanks) {
			return fieldErrors{"lines": "Give only this product's tanks at the branch, each once."}
		}
		var stock int64
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT (sum(m.qty) * 1000)::bigint FROM stock_moves m WHERE m.item_id = $1 AND m.branch_id = $2
			AND (m.move_date < ($3 AT TIME ZONE 'Asia/Kolkata')::date OR m.move_date = ($3 AT TIME ZONE 'Asia/Kolkata')::date AND m.created_at <= $3)), 0)`, item, branch, latest).Scan(&stock); err != nil {
			return err
		}
		var total int64
		for _, l := range lines {
			total += l.litres
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_opening_allocations (company_id, branch_id, item_id, tank_id, litres, dip_id, book_litres, status, proposed_by)
				VALUES ($1, $2, $3, $4, $5::numeric / 1000, $6, $7::numeric / 1000, 'proposed', $8)`, q.company, branch, item, l.tank, l.litres, l.dip, stock, q.p.UserID); err != nil {
				if isUnique(err) {
					return problem(http.StatusConflict, "allocation_exists", "An allocation of this product's opening stock is already proposed or approved.")
				}
				return err
			}
		}
		q.audit(tx, "opening_proposed", "pump_item", item.String(), map[string]any{"tanks": len(lines), "tanksTotal": tax.FormatFixed(total, tax.ScaleQty),
			"stock": tax.FormatFixed(stock, tax.ScaleQty)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// checkOpening approves or rejects a proposed allocation; someone other than the proposer checks it.
// Approved, each tank's first dip is accepted with the cause "opening" and opens its tank book.
func (h *Handler) checkOpening(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID string `json:"branchId"`
		ItemID   string `json:"itemId"`
		Approve  bool   `json:"approve"`
		Reason   string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	branch, err1 := uuid.Parse(in.BranchID)
	item, err2 := uuid.Parse(in.ItemID)
	reason := strings.TrimSpace(in.Reason)
	if err1 != nil || err2 != nil {
		reply(w, r, fieldErrors{"itemId": "Choose the branch and the product."})
		return
	}
	if n := len([]rune(reason)); n < 3 || n > 200 {
		reply(w, r, fieldErrors{"reason": "Say what you checked, in 3 to 200 characters."})
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResDip, authz.Approve, branch) {
		reply(w, r, errNoAccess)
		return
	}
	err := h.tx(q, ResDip, authz.Approve, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT id, dip_id, proposed_by FROM pump_opening_allocations WHERE branch_id = $1 AND item_id = $2 AND status = 'proposed' FOR UPDATE`, branch, item)
		if err != nil {
			return err
		}
		type a struct{ id, dip, by uuid.UUID }
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (a, error) { var x a; return x, r.Scan(&x.id, &x.dip, &x.by) })
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return problem(http.StatusConflict, "no_proposal", "No allocation of this product's opening stock waits for a check.")
		}
		if list[0].by == q.p.UserID {
			return problem(http.StatusForbidden, "own_proposal", "Someone other than the person who proposed it checks the allocation.")
		}
		status := map[bool]string{true: "approved", false: "rejected"}[in.Approve]
		for _, x := range list {
			if _, err := tx.Exec(q.ctx, `UPDATE pump_opening_allocations SET status = $2, checked_by = $3, checked_at = now() WHERE id = $1`, x.id, status, q.p.UserID); err != nil {
				return err
			}
			if in.Approve {
				if _, err := tx.Exec(q.ctx, `UPDATE pump_dips SET status = 'approved', book = measured, cause = 'opening', reason = $2, checked_by = $3, checked_at = now() WHERE id = $1`,
					x.dip, "Opening allocation: "+reason, q.p.UserID); err != nil {
					return err
				}
			}
		}
		q.audit(tx, "opening_"+status, "pump_item", item.String(), map[string]any{"tanks": len(list), "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listOpening lists a branch's opening allocations, newest first.
func (h *Handler) listOpening(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	out := []allocationRow{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT a.id, i.name, a.item_id, t.code, a.litres::text, d.measured_at, a.book_litres::text, a.status, pu.full_name, cu.full_name, a.checked_at
			FROM pump_opening_allocations a JOIN items i ON i.id = a.item_id JOIN pump_tanks t ON t.id = a.tank_id JOIN pump_dips d ON d.id = a.dip_id
			JOIN users pu ON pu.id = a.proposed_by LEFT JOIN users cu ON cu.id = a.checked_by
			WHERE a.branch_id = $1 ORDER BY a.proposed_at DESC, i.name, t.code`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (allocationRow, error) {
			var x allocationRow
			return x, r.Scan(&x.ID, &x.Item, &x.ItemID, &x.Tank, &x.Litres, &x.DipAt, &x.BookLitres, &x.Status, &x.ProposedBy, &x.CheckedBy, &x.CheckedAt)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
