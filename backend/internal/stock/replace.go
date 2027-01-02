package stock

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// CostChange is a later document whose stored stock value changed when an earlier sale was corrected.
type CostChange struct {
	DocType string
	DocID   uuid.UUID
}

// ReplaceSalesInvoiceMoves rebuilds the stock moves of a posted invoice from its current lines,
// then replays later at-cost issues of the same items so quantity and cost stay consistent.
func ReplaceSalesInvoiceMoves(ctx context.Context, tx pgx.Tx, invoiceID, userID uuid.UUID) ([]CostChange, error) {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT company_id, branch_id, item_id FROM stock_moves
		 WHERE doc_type = $1 AND doc_id = $2`, DocSales, invoiceID)
	if err != nil {
		return nil, err
	}
	type key struct{ company, branch, item uuid.UUID }
	var keys []key
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.company, &k.branch, &k.item); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_moves WHERE doc_type = $1 AND doc_id = $2`, DocSales, invoiceID); err != nil {
		return nil, err
	}
	for _, k := range keys {
		if err := replayPosition(ctx, tx, k.company, k.branch, k.item); err != nil {
			return nil, err
		}
	}
	need, err := InvoiceNeed(ctx, tx, invoiceID)
	if err != nil {
		return nil, err
	}
	var company, branch uuid.UUID
	var branchName string
	var onDate string
	if err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, b.name, d.invoice_date::text
		  FROM sales_invoices d JOIN branches b ON b.id = d.branch_id WHERE d.id = $1`, invoiceID).
		Scan(&company, &branch, &branchName, &onDate); err != nil {
		return nil, err
	}
	on, err := parseDay(onDate)
	if err != nil {
		return nil, err
	}
	if _, err := CheckIssue(ctx, tx, Issue{Company: company, Branch: branch, BranchName: branchName, On: on}, need); err != nil {
		return nil, err
	}
	if err := SalesInvoice(ctx, tx, invoiceID, userID, false); err != nil {
		return nil, err
	}
	if err := PlaceInvoiceMoves(ctx, tx, invoiceID); err != nil {
		return nil, err
	}
	newRows, err := tx.Query(ctx, `
		SELECT DISTINCT company_id, branch_id, item_id FROM stock_moves
		 WHERE doc_type = $1 AND doc_id = $2`, DocSales, invoiceID)
	if err != nil {
		return nil, err
	}
	seen := map[key]bool{}
	for _, k := range keys {
		seen[k] = true
	}
	for newRows.Next() {
		var k key
		if err := newRows.Scan(&k.company, &k.branch, &k.item); err != nil {
			newRows.Close()
			return nil, err
		}
		if !seen[k] {
			keys = append(keys, k)
			seen[k] = true
		}
	}
	newRows.Close()
	if err := newRows.Err(); err != nil {
		return nil, err
	}
	changed := map[CostChange]bool{}
	for _, k := range keys {
		docs, err := revalueLater(ctx, tx, k.company, k.branch, k.item, invoiceID)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			changed[d] = true
		}
	}
	out := make([]CostChange, 0, len(changed))
	for d := range changed {
		out = append(out, d)
	}
	return out, nil
}

func replayPosition(ctx context.Context, tx pgx.Tx, company, branch, item uuid.UUID) error {
	_, err := revalueFrom(ctx, tx, company, branch, item, false, uuid.Nil)
	return err
}

func revalueLater(ctx context.Context, tx pgx.Tx, company, branch, item, invoice uuid.UUID) ([]CostChange, error) {
	return revalueFrom(ctx, tx, company, branch, item, true, invoice)
}

func revalueFrom(ctx context.Context, tx pgx.Tx, company, branch, item uuid.UUID, rewrite bool, invoice uuid.UUID) ([]CostChange, error) {
	var fifo bool
	var price int64
	if err := tx.QueryRow(ctx, `
		SELECT c.costing_method = 'fifo', (COALESCE(i.purchase_price, 0) * 100)::bigint
		  FROM companies c JOIN items i ON i.id = $2 WHERE c.id = $1`, company, item).Scan(&fifo, &price); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id, doc_type, doc_id, (qty * 1000)::bigint, (COALESCE(value, 0) * 100)::bigint, reversal, move_date
		  FROM stock_moves
		 WHERE company_id = $1 AND branch_id = $2 AND item_id = $3
		 ORDER BY move_date, seq`, company, branch, item)
	if err != nil {
		return nil, err
	}
	type mv struct {
		id       uuid.UUID
		docType  string
		docID    uuid.UUID
		qty      int64
		value    int64
		reversal bool
		on       time.Time
	}
	var moves []mv
	for rows.Next() {
		var m mv
		if err := rows.Scan(&m.id, &m.docType, &m.docID, &m.qty, &m.value, &m.reversal, &m.on); err != nil {
			rows.Close()
			return nil, err
		}
		moves = append(moves, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	p := &position{price: price, fifo: fifo}
	var changed []CostChange
	seenDoc := map[uuid.UUID]bool{}
	for _, m := range moves {
		value := m.value
		if rewrite && !m.reversal && m.qty < 0 && atCostDoc(m.docType) && m.docID != invoice {
			value = -p.outCost(-m.qty)
			if value != m.value {
				if _, err := tx.Exec(ctx, `UPDATE stock_moves SET value = $2::bigint / 100.0 WHERE id = $1`, m.id, value); err != nil {
					return nil, err
				}
				if !seenDoc[m.docID] {
					changed = append(changed, CostChange{DocType: m.docType, DocID: m.docID})
					seenDoc[m.docID] = true
				}
			}
		}
		p.apply(m.qty, value, m.on)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_costs (company_id, branch_id, item_id, qty, value, last_rate)
		VALUES ($1, $2, $3, $4::bigint / 1000.0, $5::bigint / 100.0, $6::bigint / 100.0)
		ON CONFLICT (company_id, branch_id, item_id) DO UPDATE
		   SET qty = EXCLUDED.qty, value = EXCLUDED.value, last_rate = EXCLUDED.last_rate, updated_at = now()`,
		company, branch, item, p.qty, p.value, p.last); err != nil {
		return nil, err
	}
	if fifo {
		if _, err := tx.Exec(ctx, `DELETE FROM stock_layers WHERE company_id = $1 AND branch_id = $2 AND item_id = $3`, company, branch, item); err != nil {
			return nil, err
		}
		for i, l := range p.layers {
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_layers (company_id, branch_id, item_id, seq, received_on, qty, value)
				VALUES ($1, $2, $3, $4, $5, $6::bigint / 1000.0, $7::bigint / 100.0)`,
				company, branch, item, i+1, l.on, l.qty, l.value); err != nil {
				return nil, err
			}
		}
	}
	return changed, nil
}

func atCostDoc(docType string) bool {
	switch docType {
	case DocSales, DocPOSSale, DocChallan, DocTransfer, DocGodown:
		return true
	}
	return false
}

func parseDay(s string) (time.Time, error) {
	return time.Parse("2006-01-02", s)
}
