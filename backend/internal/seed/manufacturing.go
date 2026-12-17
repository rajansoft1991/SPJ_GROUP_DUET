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

// The demo goods SPJ Engineering makes brackets from, and the bracket itself.
var demoMfgItems = []struct {
	code, name, hsn, unit string
	purchase, sale, gst   string
	opening               string // at the Nashik plant
}{
	{"RM001", "Mild steel sheet, 2 mm", "7208", "KGS", "68.00", "80.00", "18", "500"},
	{"RM002", "Hex bolt and nut M10", "7318", "NOS", "9.00", "12.00", "18", "400"},
	{"RM003", "Red oxide primer, 1 litre", "3208", "LTR", "260.00", "320.00", "18", "20"},
	{"FG001", "Fabricated steel bracket, heavy duty", "7308", "NOS", "0", "950.00", "18", ""},
}

// demoManufacturing gives SPJ Engineering, once, the raw materials and the bracket it makes, opening
// stock of the materials at the Nashik plant, a bill of materials for ten brackets and a draft
// production order for twenty.
func demoManufacturing(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	var cid, adminID, prodID uuid.UUID
	var startMonth int
	err := pool.QueryRow(ctx, `
		SELECT c.id, c.fiscal_year_start, (SELECT id FROM users WHERE email = 'admin@spj.local'),
		       COALESCE((SELECT id FROM users WHERE email = 'production@spj.local'), (SELECT id FROM users WHERE email = 'admin@spj.local'))
		  FROM companies c JOIN company_groups g ON g.id = c.group_id AND g.id = $1 WHERE c.code = 'SPJE'`, group).
		Scan(&cid, &startMonth, &adminID, &prodID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	return db.InCompanyTx(ctx, pool, adminID, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boms`).Scan(&n); err != nil || n > 0 {
			return err
		}
		var nsk uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM branches WHERE company_id = $1 AND code = 'NSK'`, cid).Scan(&nsk); err != nil {
			if err == pgx.ErrNoRows {
				return nil
			}
			return err
		}
		items := map[string]uuid.UUID{}
		for _, it := range demoMfgItems {
			if _, err := tx.Exec(ctx, `
				INSERT INTO items (id, company_id, code, name, hsn_code, unit, purchase_price, sale_price, gst_rate, kind, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, 'goods', $10) ON CONFLICT (company_id, code) DO NOTHING`,
				newID(), cid, it.code, it.name, it.hsn, it.unit, it.purchase, it.sale, it.gst, adminID); err != nil {
				return err
			}
			var id uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT id FROM items WHERE company_id = $1 AND code = $2`, cid, it.code).Scan(&id); err != nil {
				return err
			}
			items[it.code] = id
		}

		// Opening stock of the materials, approved.
		var stocked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_moves WHERE branch_id = $1 AND item_id = $2)`, nsk, items["RM001"]).Scan(&stocked); err != nil {
			return err
		}
		if !stocked {
			opening := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
			fy := tax.FiscalYear(opening, startMonth)
			doc := newID()
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_docs (id, company_id, kind, branch_id, doc_date, reason, reference, notes, created_by, created_at)
				VALUES ($1, $2, 'adjustment', $3, $4, 'opening', 'Stock count 31-03-2026', 'Opening stock of raw materials.', $5, $6)`,
				doc, cid, nsk, opening, adminID, opening.Add(-6*time.Hour)); err != nil {
				return err
			}
			line := 0
			for _, it := range demoMfgItems {
				if it.opening == "" {
					continue
				}
				line++
				if _, err := tx.Exec(ctx, `
					INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value)
					SELECT $1, $2, $3, i.id, $5::numeric, i.purchase_price, round($5::numeric * i.purchase_price, 2) FROM items i WHERE i.id = $4`,
					doc, line, cid, items[it.code], it.opening); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, cid, nsk, stock.DocAdjustment, fy); err != nil {
				return err
			}
			var no int
			if err := tx.QueryRow(ctx, `UPDATE number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
				cid, nsk, stock.DocAdjustment, fy).Scan(&no); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status = 'posted', doc_no = $2, posted_by = $3, posted_at = $4, version = 2 WHERE id = $1`,
				doc, fmt.Sprintf("NSK/SA/%s/%04d", fy, no), adminID, opening.Add(-5*time.Hour)); err != nil {
				return err
			}
			if err := stock.Adjustment(ctx, tx, doc, adminID, false); err != nil {
				return err
			}
		}

		// A BOM for ten brackets: 42 kg of sheet, 40 bolts and 2 litres of primer, ₹1,500 of labour and power.
		bom := newID()
		if _, err := tx.Exec(ctx, `INSERT INTO boms (id, company_id, code, name, item_id, output_qty, overhead, notes, created_by)
			VALUES ($1, $2, 'BOM001', 'Heavy duty bracket, batch of 10', $3, 10, 1500, 'Cut, bend, weld, drill and prime. Overhead covers welding labour and power.', $4)`,
			bom, cid, items["FG001"], adminID); err != nil {
			return err
		}
		for i, l := range [][2]string{{"RM001", "42"}, {"RM002", "40"}, {"RM003", "2"}} {
			if _, err := tx.Exec(ctx, `INSERT INTO bom_lines (bom_id, line_no, company_id, item_id, qty) VALUES ($1, $2, $3, $4, $5::numeric)`,
				bom, i+1, cid, items[l[0]], l[1]); err != nil {
				return err
			}
		}
		order := newID()
		if _, err := tx.Exec(ctx, `INSERT INTO production_orders (id, company_id, branch_id, bom_id, item_id, qty, order_date, reference, overhead, created_by)
			VALUES ($1, $2, $3, $4, $5, 20, $6, 'Job card 41', 3000, $7)`, order, cid, nsk, bom, items["FG001"], tax.Today(), prodID); err != nil {
			return err
		}
		for i, l := range [][2]string{{"RM001", "84"}, {"RM002", "80"}, {"RM003", "4"}} {
			if _, err := tx.Exec(ctx, `INSERT INTO production_order_lines (order_id, line_no, company_id, item_id, qty) VALUES ($1, $2, $3, $4, $5::numeric)`,
				order, i+1, cid, items[l[0]], l[1]); err != nil {
				return err
			}
		}
		slog.Info("demo manufacturing added", "company", "SPJE")
		return nil
	})
}
