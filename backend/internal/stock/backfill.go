package stock

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/tax"
)

// Backfill gives a value at cost to the stock moves written before costing existed, by replaying
// each company's stock ledger in the order it was written, and rebuilds the stock positions. The
// cost of transfers and of stock taken out by adjustments is written back to their lines. Release
// runs it. An ordinary start does not. It does nothing once every move has a value.
//
// Entries already in the accounts keep the values they were posted at.
func Backfill(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `SELECT id FROM companies`)
	if err != nil {
		return err
	}
	companies, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, cid := range companies {
		var n int
		err := db.InCompanyTx(ctx, pool, uuid.Nil, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
			var err error
			n, err = backfillCompany(ctx, tx, cid)
			return err
		})
		if err != nil {
			return err
		}
		if n > 0 {
			slog.Info("stock: valued stock moves at weighted average cost", "company", cid, "moves", n)
		}
	}
	return nil
}

type oldMove struct {
	id, docID, branch, item uuid.UUID
	docType                 string
	reversal                bool
	lineNo                  int
	qty                     int64
	given                   *int64
	value                   int64
}

type origKey struct {
	docType       string
	docID, branch uuid.UUID
	lineNo        int
}

func backfillCompany(ctx context.Context, tx pgx.Tx, cid uuid.UUID) (int, error) {
	var missing bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_moves WHERE company_id = $1 AND value IS NULL)`, cid).Scan(&missing); err != nil || !missing {
		return 0, err
	}
	prices := map[uuid.UUID]int64{}
	rows, err := tx.Query(ctx, `SELECT id, (COALESCE(purchase_price, 0) * 100)::bigint FROM items WHERE company_id = $1`, cid)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var id uuid.UUID
		var p int64
		if err := rows.Scan(&id, &p); err != nil {
			rows.Close()
			return 0, err
		}
		prices[id] = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	// The value a document gives its goods coming in; NULL where they come in or go out at cost.
	rows, err = tx.Query(ctx, `
		SELECT m.id, m.doc_type, m.doc_id, m.reversal, m.branch_id, m.item_id, m.line_no, (m.qty * 1000)::bigint,
		       (CASE m.doc_type
		          WHEN '`+DocPurchase+`' THEN (SELECT l.taxable FROM purchase_bill_lines l WHERE l.bill_id = m.doc_id AND l.line_no = m.line_no)
		          WHEN '`+DocReceipt+`' THEN (SELECT l.value FROM goods_receipt_lines l WHERE l.receipt_id = m.doc_id AND l.line_no = m.line_no)
		          WHEN '`+DocDebitNote+`' THEN (SELECT -l.taxable FROM note_lines l WHERE l.note_id = m.doc_id AND l.line_no = m.line_no)
		          WHEN '`+DocAdjustment+`' THEN (SELECT NULLIF(l.value, 0) FROM stock_doc_lines l
		                                         WHERE l.doc_id = m.doc_id AND l.line_no = m.line_no AND l.qty > 0)
		        END * 100)::bigint, (COALESCE(m.value, 0) * 100)::bigint
		  FROM stock_moves m WHERE m.company_id = $1 ORDER BY m.seq`, cid)
	if err != nil {
		return 0, err
	}
	moves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (oldMove, error) {
		var m oldMove
		err := r.Scan(&m.id, &m.docType, &m.docID, &m.reversal, &m.branch, &m.item, &m.lineNo, &m.qty, &m.given, &m.value)
		return m, err
	})
	if err != nil {
		return 0, err
	}

	pos := map[posKey]*position{}
	get := func(b, i uuid.UUID) *position {
		k := posKey{b, i}
		if pos[k] == nil {
			pos[k] = &position{price: prices[i]}
		}
		return pos[k]
	}
	orig := map[origKey]int64{}
	lineCost := map[origKey]int64{} // transfers and adjustments: the cost of the line, keyed without branch
	for start := 0; start < len(moves); {
		end := start
		for end < len(moves) && moves[end].docType == moves[start].docType && moves[end].docID == moves[start].docID &&
			moves[end].reversal == moves[start].reversal {
			end++
		}
		group := moves[start:end]
		// A move of value only (a price difference) was written with its value.
		for i := range group {
			if m := &group[i]; m.qty == 0 {
				get(m.branch, m.item).apply(0, m.value, time.Time{})
				if !m.reversal {
					orig[origKey{m.docType, m.docID, m.branch, m.lineNo}] = m.value
				}
			}
		}
		// Goods leave before goods arrive, so the receiving end of a transfer has its cost.
		for _, out := range []bool{true, false} {
			for i := range group {
				m := &group[i]
				if (m.qty < 0) != out || m.qty == 0 {
					continue
				}
				p := get(m.branch, m.item)
				k := origKey{m.docType, m.docID, m.branch, m.lineNo}
				lk := origKey{m.docType, m.docID, uuid.Nil, m.lineNo}
				v, found := orig[k]
				switch {
				case m.reversal && found:
					m.value = -v
				case m.docType == DocTransfer && m.qty > 0 && !m.reversal:
					m.value = lineCost[lk] // also a receipt after the goods were in transit
				case m.given != nil && !m.reversal:
					m.value = *m.given
				case m.qty < 0:
					m.value = -p.outCost(-m.qty)
				default:
					m.value = tax.MulDiv(m.qty, p.unitCost(), 1, 1000)
				}
				p.apply(m.qty, m.value, time.Time{})
				if !m.reversal {
					orig[k] = m.value
					if (m.docType == DocTransfer || m.docType == DocAdjustment) && m.qty < 0 {
						lineCost[lk] = -m.value
					}
				}
			}
		}
		start = end
	}

	ids := make([]uuid.UUID, len(moves))
	vals := make([]int64, len(moves))
	for i, m := range moves {
		ids[i], vals[i] = m.id, m.value
	}
	if _, err := tx.Exec(ctx, `
		UPDATE stock_moves m SET value = u.v / 100.0
		  FROM unnest($1::uuid[], $2::bigint[]) AS u(id, v) WHERE m.id = u.id`, ids, vals); err != nil {
		return 0, err
	}
	b := &pgx.Batch{}
	for k, cost := range lineCost {
		var qty int64
		for _, m := range moves {
			if m.docType == k.docType && m.docID == k.docID && m.lineNo == k.lineNo && m.qty < 0 && !m.reversal {
				qty = -m.qty
				break
			}
		}
		value := cost // a transfer line is positive
		if k.docType == DocAdjustment {
			value = -cost // stock removed by an adjustment is negative
		}
		b.Queue(`UPDATE stock_doc_lines SET rate = $3::bigint / 100.0, value = $4::bigint / 100.0 WHERE doc_id = $1 AND line_no = $2`,
			k.docID, k.lineNo, rateOf(Move{Qty: qty, Value: cost}), value)
	}
	b.Queue(`DELETE FROM stock_costs WHERE company_id = $1`, cid)
	for k, p := range pos {
		b.Queue(`INSERT INTO stock_costs (company_id, branch_id, item_id, qty, value, last_rate)
		         VALUES ($1, $2, $3, $4::bigint / 1000.0, $5::bigint / 100.0, $6::bigint / 100.0)`, cid, k.branch, k.item, p.qty, p.value, p.last)
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return 0, err
	}
	return len(moves), nil
}
