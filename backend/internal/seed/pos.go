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

// The everyday goods SPJ Retail sells at its counters, with opening stock at Andheri and Thane.
var demoPOSItems = []struct {
	code, name, hsn, unit string
	purchase, sale, gst   string
	and, thn              string
}{
	{"RTL001", "Toothpaste 150 g", "3306", "NOS", "42.00", "50.00", "18", "120", "80"},
	{"RTL002", "Bath soap, pack of 4", "3401", "PKT", "120.00", "150.00", "18", "60", "40"},
	{"RTL003", "Sunflower oil, 1 litre", "1512", "LTR", "125.00", "140.00", "5", "100", "60"},
	{"RTL004", "Sugar 1 kg", "1701", "KGS", "40.00", "45.00", "5", "200", "150"},
	{"RTL005", "Biscuits 200 g", "1905", "PKT", "25.00", "30.00", "18", "240", "160"},
	{"RTL006", "Detergent powder 1 kg", "3402", "KGS", "85.00", "100.00", "18", "80", "50"},
}

// demoPOS gives SPJ Retail, once, the goods it sells at the counter and opening stock of them at
// its two stores, so a cashier can start billing straight away.
func demoPOS(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	var cid, adminID uuid.UUID
	var startMonth int
	err := pool.QueryRow(ctx, `
		SELECT c.id, c.fiscal_year_start, (SELECT id FROM users WHERE email = 'admin@spj.local')
		  FROM companies c JOIN company_groups g ON g.id = c.group_id AND g.id = $1 WHERE c.code = 'SPJR'`, group).
		Scan(&cid, &startMonth, &adminID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	return db.InCompanyTx(ctx, pool, adminID, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE company_id = $1 AND code = 'RTL001')`, cid).Scan(&done); err != nil || done {
			return err
		}
		items := map[string]uuid.UUID{}
		for _, it := range demoPOSItems {
			id := newID()
			if _, err := tx.Exec(ctx, `
				INSERT INTO items (id, company_id, code, name, hsn_code, unit, purchase_price, sale_price, gst_rate, kind, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, 'goods', $10)`,
				id, cid, it.code, it.name, it.hsn, it.unit, it.purchase, it.sale, it.gst, adminID); err != nil {
				return err
			}
			items[it.code] = id
		}
		opening := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
		fy := tax.FiscalYear(opening, startMonth)
		for _, store := range []string{"AND", "THN"} {
			var branch uuid.UUID
			var bcode string
			if err := tx.QueryRow(ctx, `SELECT id, code FROM branches WHERE company_id = $1 AND code IN ($2, $3)`, cid, store, demoBranchCode["SPJR/"+store]).Scan(&branch, &bcode); err != nil {
				if err == pgx.ErrNoRows {
					continue
				}
				return err
			}
			doc := newID()
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_docs (id, company_id, kind, branch_id, doc_date, reason, reference, notes, created_by, created_at)
				VALUES ($1, $2, 'adjustment', $3, $4, 'opening', 'Stock count 31-03-2026', 'Opening stock for the counter.', $5, $6)`,
				doc, cid, branch, opening, adminID, opening.Add(-6*time.Hour)); err != nil {
				return err
			}
			for i, it := range demoPOSItems {
				qty := it.and
				if store == "THN" {
					qty = it.thn
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value)
					SELECT $1, $2, $3, i.id, $5::numeric, i.purchase_price, round($5::numeric * i.purchase_price, 2) FROM items i WHERE i.id = $4`,
					doc, i+1, cid, items[it.code], qty); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, cid, branch, stock.DocAdjustment, fy); err != nil {
				return err
			}
			var no int
			if err := tx.QueryRow(ctx, `UPDATE number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
				cid, branch, stock.DocAdjustment, fy).Scan(&no); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status = 'posted', doc_no = $2, posted_by = $3, posted_at = $4, version = 2 WHERE id = $1`,
				doc, fmt.Sprintf("%s/SA/%s/%04d", bcode, fy, no), adminID, opening.Add(-5*time.Hour)); err != nil {
				return err
			}
			if err := stock.Adjustment(ctx, tx, doc, adminID, false); err != nil {
				return err
			}
		}
		slog.Info("demo counter goods added", "company", "SPJR")
		return nil
	})
}
