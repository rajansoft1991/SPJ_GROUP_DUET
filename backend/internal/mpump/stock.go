package mpump

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Unit stock. The branch's Common stock of a product is the pool; the units hold parts of it. A fill
// takes litres from the part of the pool no unit holds yet (a purchase or stock transfer into the branch
// is booked in Common and then filled into a unit here); an unfill gives litres back. Units never hold
// more than the branch has, and never more than their capacity.

// unitBalance is a unit's litres (scaled by 1000), locked for the caller's transaction.
func unitBalance(q *req, tx pgx.Tx, unit uuid.UUID) (int64, error) {
	var n int64
	err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(qty) * 1000)::bigint, 0) FROM mpump_unit_moves WHERE unit_id = $1`, unit).Scan(&n)
	return n, err
}

// pool reads, for one product at a branch, the Common stock and the litres the units hold (both x1000).
func pool(q *req, tx pgx.Tx, branch, item uuid.UUID) (int64, int64, error) {
	var common, held int64
	err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT (sum(qty) * 1000)::bigint FROM stock_moves WHERE branch_id = $1 AND item_id = $2), 0),
		COALESCE((SELECT (sum(m.qty) * 1000)::bigint FROM mpump_unit_moves m WHERE m.branch_id = $1 AND m.item_id = $2), 0)`, branch, item).Scan(&common, &held)
	return common, held, err
}

// lockUnits takes the branch's unit stock lock so that two moves cannot both spend the same litres.
func lockUnits(q *req, tx pgx.Tx, branch uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mpump_units:' || $1::text, 0))`, branch)
	return err
}

func litres(n int64) string { return tax.FormatFixed(n, tax.ScaleQty) }

// stock answers GET /mpump/stock?branch=: each unit's litres, and per product the branch's Common
// stock, what the units hold and what is still to be filled into a unit.
func (h *Handler) stock(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResStock, authz.View, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where the Moving Pump is on."})
		return
	}
	type product struct {
		ItemID     string `json:"itemId"`
		Item       string `json:"item"`
		Common     string `json:"common"`
		Held       string `json:"held"`
		Unassigned string `json:"unassigned"`
	}
	type move struct {
		At      time.Time `json:"at"`
		Unit    string    `json:"unit"`
		Kind    string    `json:"kind"`
		Qty     string    `json:"qty"`
		Remarks *string   `json:"remarks"`
		By      *string   `json:"by"`
	}
	out := map[string]any{}
	err = h.tx(q, ResStock, authz.View, func(tx pgx.Tx) error {
		units, err := loadUnits(q, tx, branch)
		if err != nil {
			return err
		}
		out["units"] = units
		rows, err := tx.Query(q.ctx, `SELECT i.id, i.name FROM mpump_products p JOIN items i ON i.id = p.item_id WHERE p.branch_id = $1 ORDER BY i.name`, branch)
		if err != nil {
			return err
		}
		type it struct {
			id   uuid.UUID
			name string
		}
		items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (it, error) {
			var x it
			return x, r.Scan(&x.id, &x.name)
		})
		if err != nil {
			return err
		}
		products := []product{}
		for _, x := range items {
			c, hd, err := pool(q, tx, branch, x.id)
			if err != nil {
				return err
			}
			products = append(products, product{ItemID: x.id.String(), Item: x.name, Common: litres(c), Held: litres(hd), Unassigned: litres(c - hd)})
		}
		out["products"] = products
		rows, err = tx.Query(q.ctx, `SELECT m.move_at, u.code, m.kind, m.qty::text, m.remarks, us.full_name FROM mpump_unit_moves m JOIN mpump_units u ON u.id = m.unit_id
			LEFT JOIN users us ON us.id = m.created_by WHERE m.branch_id = $1 ORDER BY m.move_at DESC, m.created_at DESC LIMIT 100`, branch)
		if err != nil {
			return err
		}
		moves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (move, error) {
			var x move
			return x, r.Scan(&x.At, &x.Unit, &x.Kind, &x.Qty, &x.Remarks, &x.By)
		})
		if moves == nil {
			moves = []move{}
		}
		out["moves"] = moves
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// fill answers POST /mpump/fills: litres into a tanker or storage tank from the branch's stock not yet
// in a unit (positive), or back out of it (negative, an unfill), with remarks.
func (h *Handler) fill(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UnitID  string  `json:"unitId"`
		Qty     tax.Dec `json:"qty"`
		Remarks string  `json:"remarks"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	f := fieldErrors{}
	unit, err := uuid.Parse(in.UnitID)
	if err != nil {
		f["unitId"] = "Choose a tanker or storage tank."
	}
	qty := fixed(in.Qty, tax.ScaleQty, true, f, "qty", "Give litres with up to 3 decimals.")
	if qty == 0 && f["qty"] == "" {
		f["qty"] = "Give the litres filled (or a negative figure to take litres back to the branch stock)."
	}
	if n := len(strings.TrimSpace(in.Remarks)); n > 250 || (qty < 0 && n < 3) {
		f["remarks"] = "Give remarks of up to 250 characters; taking litres back needs a reason."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResStock, authz.Create, func(tx pgx.Tx) error {
		var branch, item uuid.UUID
		var kind, code string
		var capacity *string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, COALESCE(item_id, '00000000-0000-0000-0000-000000000000'), kind, code, capacity::text, is_active FROM mpump_units WHERE id = $1`, unit).
			Scan(&branch, &item, &kind, &code, &capacity, &active); err != nil {
			return err
		}
		if !q.branchAllowed(ResStock, authz.Create, branch) {
			return pgx.ErrNoRows
		}
		if kind != "tanker" && kind != "storage" {
			return fieldErrors{"unitId": "Only a tanker or storage tank holds stock."}
		}
		if !active {
			return fieldErrors{"unitId": "This unit is switched off."}
		}
		if err := lockUnits(q, tx, branch); err != nil {
			return err
		}
		bal, err := unitBalance(q, tx, unit)
		if err != nil {
			return err
		}
		common, held, err := pool(q, tx, branch, item)
		if err != nil {
			return err
		}
		capN, _ := tax.ParseFixed(*capacity, tax.ScaleQty)
		switch {
		case qty > 0 && bal+qty > capN:
			return fieldErrors{"qty": code + " holds " + litres(bal) + " L of its " + *capacity + " L; " + litres(qty) + " L more does not fit."}
		case qty > 0 && qty > common-held:
			return fieldErrors{"qty": "The branch has " + litres(common-held) + " L of this product not yet in a unit. Book the purchase or stock transfer into the branch first."}
		case qty < 0 && bal+qty < 0:
			return fieldErrors{"qty": code + " holds only " + litres(bal) + " L."}
		}
		var day *uuid.UUID
		_ = tx.QueryRow(q.ctx, `SELECT id FROM mpump_days WHERE branch_id = $1 AND status IN ('open', 'correction') ORDER BY day DESC LIMIT 1`, branch).Scan(&day)
		k := "fill"
		if qty < 0 {
			k = "unfill"
		}
		id = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_unit_moves (company_id, branch_id, unit_id, item_id, qty, kind, source, source_id, day_id, remarks, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric / 1000, $6, 'fill', $7, $8, $9, $10)`, q.company, branch, unit, item, qty, k, id, day, nilIfBlank(in.Remarks), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "unit_"+k, "mpump_unit", unit.String(), map[string]any{"qty": litres(qty), "before": litres(bal), "after": litres(bal + qty), "remarks": in.Remarks})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id.String()})
}
