package seed

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Reorder levels of the demo goods, by item code. The LED panel starts below its level.
var demoReorderLevels = map[string]string{
	"ITM001": "50", "ITM002": "30", "ITM003": "200", "ITM004": "250", "ITM005": "80", "ITM006": "40", "ITM007": "60",
}

// Opening stock of SPJ Trading at the start of the financial year, by branch code and item code.
var demoOpening = []struct {
	branch string
	qty    map[string]string
}{
	{"HO", map[string]string{"ITM001": "40", "ITM002": "25", "ITM003": "300", "ITM004": "60", "ITM005": "80"}},
	{"PUN", map[string]string{"ITM001": "20", "ITM003": "150", "ITM004": "30", "ITM005": "40", "ITM006": "30", "ITM007": "50"}},
	{"BHW", map[string]string{"ITM001": "120", "ITM002": "60", "ITM003": "800", "ITM004": "150", "ITM005": "200", "ITM006": "100", "ITM007": "180"}},
}

var demoItemOrder = []string{"ITM001", "ITM002", "ITM003", "ITM004", "ITM005", "ITM006", "ITM007"}

// demoInventory gives SPJ Trading, once, approved opening stock at its three branches and two
// drafts by the Bhiwandi storekeeper waiting for approval: a transfer to Pune and a damage write-off.
func demoInventory(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	var cid, adminID, storeID uuid.UUID
	var startMonth int
	err := pool.QueryRow(ctx, `
		SELECT c.id, c.fiscal_year_start, (SELECT id FROM users WHERE email = 'admin@spj.local'), (SELECT id FROM users WHERE email = 'store@spj.local')
		  FROM companies c JOIN company_groups g ON g.id = c.group_id AND g.id = $1 WHERE c.code = 'SPJT'`, group).
		Scan(&cid, &startMonth, &adminID, &storeID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	return db.InCompanyTx(ctx, pool, adminID, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
		for code, level := range demoReorderLevels {
			if _, err := tx.Exec(ctx, `UPDATE items SET reorder_level = $2::numeric WHERE code = $1 AND reorder_level = 0`, code, level); err != nil {
				return err
			}
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM stock_docs`).Scan(&n); err != nil || n > 0 {
			return err
		}
		branches, items := map[string]uuid.UUID{}, map[string]uuid.UUID{}
		rows, err := tx.Query(ctx, `SELECT 'b:' || code, id FROM branches WHERE company_id = $1 UNION ALL SELECT 'i:' || code, id FROM items`, cid)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var id uuid.UUID
			if err := rows.Scan(&k, &id); err != nil {
				rows.Close()
				return err
			}
			if k[0] == 'b' {
				branches[demoKey(k[2:])] = id
			} else {
				items[k[2:]] = id
			}
		}
		rows.Close()

		// lines writes the lines of a document at the items' purchase prices.
		lines := func(doc uuid.UUID, qty [][2]string, notes map[string]string) error {
			for i, l := range qty {
				if _, err := tx.Exec(ctx, `
					INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value, note)
					SELECT $1, $2, $3, i.id, $5::numeric, i.purchase_price, round($5::numeric * i.purchase_price, 2), NULLIF($6, '')
					  FROM items i WHERE i.id = $4`, doc, i+1, cid, items[l[0]], l[1], notes[l[0]]); err != nil {
					return err
				}
			}
			return nil
		}

		opening := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
		fy := tax.FiscalYear(opening, startMonth)
		for _, o := range demoOpening {
			bid, ok := branches[o.branch]
			if !ok {
				continue
			}
			var qty [][2]string
			for _, code := range demoItemOrder {
				if q, ok := o.qty[code]; ok && items[code] != uuid.Nil {
					qty = append(qty, [2]string{code, q})
				}
			}
			id := newID()
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_docs (id, company_id, kind, branch_id, doc_date, reason, reference, notes, created_by, created_at)
				VALUES ($1, $2, 'adjustment', $3, $4, 'opening', 'Stock count 31-03-2026', 'Opening stock carried over from the old system.', $5, $6)`,
				id, cid, bid, opening, adminID, opening.Add(-6*time.Hour)); err != nil {
				return err
			}
			if err := lines(id, qty, nil); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, cid, bid, stock.DocAdjustment, fy); err != nil {
				return err
			}
			var no int
			if err := tx.QueryRow(ctx, `UPDATE number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
				cid, bid, stock.DocAdjustment, fy).Scan(&no); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status = 'posted', doc_no = $2, posted_by = $3, posted_at = $4, version = 2 WHERE id = $1`,
				id, fmt.Sprintf("%s/SA/%s/%04d", o.branch, fy, no), adminID, opening.Add(-5*time.Hour)); err != nil {
				return err
			}
			if err := stock.Adjustment(ctx, tx, id, adminID, false); err != nil {
				return err
			}
		}

		bhw, pun := branches["BHW"], branches["PUN"]
		if bhw == uuid.Nil || pun == uuid.Nil || storeID == uuid.Nil {
			return nil
		}
		today := tax.Today()
		transfer := newID()
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_docs (id, company_id, kind, branch_id, to_branch_id, doc_date, reference, notes, created_by)
			VALUES ($1, $2, 'transfer', $3, $4, $5, 'PUN indent 118', 'Vehicle MH04 KT 2219.', $6)`, transfer, cid, bhw, pun, today, storeID); err != nil {
			return err
		}
		if err := lines(transfer, [][2]string{{"ITM003", "100"}, {"ITM005", "30"}, {"ITM004", "20"}}, nil); err != nil {
			return err
		}
		damage := newID()
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_docs (id, company_id, kind, branch_id, doc_date, reason, notes, created_by)
			VALUES ($1, $2, 'adjustment', $3, $4, 'damage', 'Found during unloading of the Karnataka Lighting delivery.', $5)`,
			damage, cid, bhw, today, storeID); err != nil {
			return err
		}
		if err := lines(damage, [][2]string{{"ITM004", "-3"}}, map[string]string{"ITM004": "Cracked diffuser"}); err != nil {
			return err
		}
		slog.Info("demo inventory added", "company", "SPJT")
		return nil
	})
}
