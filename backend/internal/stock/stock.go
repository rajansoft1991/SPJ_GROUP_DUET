// Package stock writes the stock ledger (stock_moves). Every document that moves goods calls it in
// the same transaction as its approval, and again when it is cancelled, so stock and documents
// never disagree. Rows are only ever added: a cancellation writes the opposite rows, dated like
// the original, marked as a reversal.
//
// Only lines that name an item of kind "goods" move stock; services and free-typed lines do not.
// Every move carries its value at cost (see cost.go): goods coming in at what they cost, goods
// going out at the weighted average cost of what the branch holds. A cancellation reverses the
// exact values first written, so the stock ledger and the accounts always agree.
package stock

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Document types, as stored in stock_moves.doc_type. They match the permission resources.
const (
	DocSales      = "sales.invoice"
	DocPurchase   = "purchase.bill"
	DocAdjustment = "inventory.stock_adjustment"
	DocTransfer   = "inventory.stock_transfer"
	DocCreditNote = "sales.credit_note"
	DocDebitNote  = "purchase.debit_note"
	DocReceipt    = "purchase.goods_receipt"
	DocProduction = "manufacturing.production_order"
	DocPOSSale    = "pos.sale"
	DocPOSReturn  = "pos.return"
	DocChallan    = "sales.delivery_challan"
	DocGodown     = "inventory.godown_transfer"
)

// Reasons of a stock adjustment, with the words shown to people.
var Reasons = map[string]string{
	"opening": "Opening stock",
	"count":   "Physical count difference",
	"damage":  "Damaged or spoiled",
	"expiry":  "Expired",
	"loss":    "Lost or stolen",
	"other":   "Other",
}

// ReasonOrder lists the reasons in the order a form offers them.
var ReasonOrder = []string{"count", "damage", "expiry", "loss", "opening", "other"}

// SalesInvoice takes the goods of an approved invoice out of its branch at their average cost;
// cancelled puts them back at the same value.
func SalesInvoice(ctx context.Context, tx pgx.Tx, invoiceID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocSales, invoiceID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.invoice_date, d.invoice_no, l.line_no,
		       -(l.quantity * 1000)::bigint, COALESCE(d.customer->>'name', ''), `+atCost+`, 0::bigint, 0::bigint, 0::bigint
		  FROM sales_invoices d
		  JOIN sales_invoice_lines l ON l.invoice_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1 AND l.challan_line_no IS NULL ORDER BY l.line_no`, invoiceID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, DocSales, invoiceID, userID, moves)
	return err
}

// DeliveryChallan takes the goods of an approved challan out of its branch. A later invoice
// linked to the challan does not move them again.
func DeliveryChallan(ctx context.Context, tx pgx.Tx, challanID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocChallan, challanID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.challan_date, d.challan_no, l.line_no,
		       -(l.quantity * 1000)::bigint, 'Delivery challan', `+atCost+`, 0::bigint, 0::bigint, 0::bigint
		  FROM delivery_challans d
		  JOIN delivery_challan_lines l ON l.challan_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1 ORDER BY l.line_no`, challanID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, DocChallan, challanID, userID, moves)
	return err
}

// GodownTransfer moves quantity from one godown to another at the same branch. The branch total
// and its cost stay the same.
func GodownTransfer(ctx context.Context, tx pgx.Tx, transferID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocGodown, transferID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.transfer_date, d.transfer_no, l.line_no,
		       -1 * (l.quantity * 1000)::bigint, 'Godown transfer out', `+atCost+`, 0::bigint, 0::bigint, 0::bigint
		  FROM godown_transfers d
		  JOIN godown_transfer_lines l ON l.transfer_id = d.id
		 WHERE d.id = $1
		UNION ALL
		SELECT d.company_id, d.branch_id, l.item_id, d.transfer_date, d.transfer_no, 1000 + l.line_no,
		       (l.quantity * 1000)::bigint, 'Godown transfer in', `+fixed+`,
		       (SELECT (COALESCE(-sum(m.value), 0) * 100)::bigint FROM stock_moves m
		         WHERE m.doc_type = 'inventory.godown_transfer' AND m.doc_id = d.id AND m.line_no = l.line_no AND NOT m.reversal),
		       0::bigint, 0::bigint
		  FROM godown_transfers d
		  JOIN godown_transfer_lines l ON l.transfer_id = d.id
		 WHERE d.id = $1
		 ORDER BY 6`, transferID)
	if err != nil {
		return err
	}
	// The inward value is not known until the outward move is written. Write the outward half,
	// then the inward half at that value.
	var out, in []Move
	for _, m := range moves {
		if m.Qty < 0 {
			out = append(out, m)
		} else {
			in = append(in, m)
		}
	}
	written, err := write(ctx, tx, DocGodown, transferID, userID, out)
	if err != nil {
		return err
	}
	byLine := map[int]int64{}
	for _, m := range written {
		byLine[m.LineNo] = -m.Value
	}
	for i := range in {
		in[i].Value = byLine[in[i].LineNo-1000]
		in[i].how = howFixed
	}
	_, err = write(ctx, tx, DocGodown, transferID, userID, in)
	return err
}

// POSSale takes the goods of a counter sale out of its store at their average cost; cancelled puts
// them back at the same value.
func POSSale(ctx context.Context, tx pgx.Tx, saleID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocPOSSale, saleID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.sale_date, d.sale_no, l.line_no,
		       -(l.quantity * 1000)::bigint, CASE WHEN d.customer_name = '' THEN 'Counter sale' ELSE d.customer_name END,
		       `+atCost+`, 0::bigint, 0::bigint, 0::bigint
		  FROM pos_sales d
		  JOIN pos_sale_lines l ON l.sale_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1 ORDER BY l.line_no`, saleID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, DocPOSSale, saleID, userID, moves)
	return err
}

// POSReturn brings goods taken back at the counter into the store at the cost their sale took them
// out at; cancelled takes them out again at the same value.
func POSReturn(ctx context.Context, tx pgx.Tx, returnID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocPOSReturn, returnID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.return_date, d.return_no, l.line_no,
		       (l.quantity * 1000)::bigint, 'Return: ' || CASE WHEN d.customer_name = '' THEN 'Counter sale' ELSE d.customer_name END,
		       `+returnIn+`, 0::bigint,
		       COALESCE(-(sm.qty * 1000)::bigint, 0), COALESCE(-(sm.value * 100)::bigint, 0)
		  FROM pos_returns d
		  JOIN pos_return_lines l ON l.return_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		  LEFT JOIN LATERAL (
		        SELECT sum(m.qty) AS qty, sum(m.value) AS value FROM stock_moves m
		         WHERE m.doc_type = '`+DocPOSSale+`' AND m.doc_id = d.sale_id
		           AND m.line_no = l.sale_line_no AND NOT m.reversal AND m.value IS NOT NULL) sm ON true
		 WHERE d.id = $1 ORDER BY l.line_no`, returnID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, DocPOSReturn, returnID, userID, moves)
	return err
}

// PurchaseBill brings the goods of an approved bill into the receiving branch at their taxable
// value; cancelled takes them out at the same value. Lines billed from a goods receipt came into
// stock with the receipt: only a difference between the bill's price and the receipt's moves,
// as a change of value with no quantity.
func PurchaseBill(ctx context.Context, tx pgx.Tx, billID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocPurchase, billID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.bill_date, d.bill_no, l.line_no,
		       CASE WHEN g.line_no IS NULL THEN (l.quantity * 1000)::bigint ELSE 0 END,
		       COALESCE(d.supplier->>'name', '') || CASE WHEN g.line_no IS NULL THEN '' ELSE ': price difference' END,
		       `+fixed+`, ((l.taxable - COALESCE(round(l.quantity * g.rate, 2), 0)) * 100)::bigint, 0::bigint, 0::bigint
		  FROM purchase_bills d
		  JOIN purchase_bill_lines l ON l.bill_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		  LEFT JOIN goods_receipt_lines g ON g.receipt_id = d.receipt_id AND g.line_no = l.receipt_line_no
		 WHERE d.id = $1 AND (g.line_no IS NULL OR l.taxable <> round(l.quantity * g.rate, 2))
		 ORDER BY l.line_no`, billID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, DocPurchase, billID, userID, moves)
	return err
}

// GoodsReceipt brings the goods of an approved receipt into its branch at the order's rate;
// cancelled takes them out again at the same value.
func GoodsReceipt(ctx context.Context, tx pgx.Tx, receiptID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocReceipt, receiptID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.receipt_date, d.receipt_no, l.line_no,
		       (l.quantity * 1000)::bigint, COALESCE(d.supplier->>'name', ''), `+fixed+`, (l.value * 100)::bigint, 0::bigint, 0::bigint
		  FROM goods_receipts d
		  JOIN goods_receipt_lines l ON l.receipt_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1 ORDER BY l.line_no`, receiptID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, DocReceipt, receiptID, userID, moves)
	return err
}

// Note moves the goods of an approved credit note or debit note; cancelled undoes it.
//   - A credit note for returned goods brings them back at the cost the invoice took them out at.
//     A credit note for a price difference moves nothing: the cost of the goods sold stands.
//   - A debit note for returned goods takes them out at the value the note gives back; one for a
//     price difference lowers the stock's value by it, with no quantity.
func Note(ctx context.Context, tx pgx.Tx, noteID, userID uuid.UUID, cancelled bool) error {
	var kind string
	if err := tx.QueryRow(ctx, `SELECT kind FROM notes WHERE id = $1`, noteID).Scan(&kind); err != nil {
		return err
	}
	docType := DocDebitNote
	if kind == "credit_note" {
		docType = DocCreditNote
	}
	if cancelled {
		return reverse(ctx, tx, docType, noteID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.note_date, d.note_no, l.line_no,
		       CASE WHEN d.reason <> 'return' THEN 0 WHEN d.kind = 'credit_note' THEN (l.quantity * 1000)::bigint
		            ELSE -(l.quantity * 1000)::bigint END,
		       CASE WHEN d.reason = 'return' THEN 'Return: ' ELSE 'Price difference: ' END || COALESCE(d.party->>'name', ''),
		       CASE d.kind WHEN 'credit_note' THEN `+returnIn+` ELSE `+fixed+` END,
		       CASE d.kind WHEN 'credit_note' THEN 0 ELSE -(l.taxable * 100)::bigint END,
		       COALESCE(-(sm.qty * 1000)::bigint, 0), COALESCE(-(sm.value * 100)::bigint, 0)
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		  LEFT JOIN sales_invoices inv ON d.kind = 'credit_note' AND inv.id = d.invoice_id
		  LEFT JOIN sales_invoice_lines il ON d.kind = 'credit_note' AND il.invoice_id = d.invoice_id AND il.line_no = l.doc_line_no
		  LEFT JOIN LATERAL (
		        SELECT sum(m.qty) AS qty, sum(m.value) AS value FROM stock_moves m
		         WHERE d.kind = 'credit_note' AND NOT m.reversal AND m.value IS NOT NULL
		           AND ((il.challan_line_no IS NOT NULL AND m.doc_type = '`+DocChallan+`' AND m.doc_id = inv.challan_id AND m.line_no = il.challan_line_no)
		             OR (il.challan_line_no IS NULL AND m.doc_type = '`+DocSales+`' AND m.doc_id = d.invoice_id AND m.line_no = l.doc_line_no))) sm ON true
		 WHERE d.id = $1 AND (d.reason = 'return' OR d.kind = 'debit_note')
		 ORDER BY l.line_no`, noteID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, docType, noteID, userID, moves)
	return err
}

// Adjustment applies the lines of an approved stock adjustment at its branch; cancelled undoes them.
// Stock added comes in at the line's value, or at the average cost when the line has none; stock
// removed leaves at the average cost, which is written back to the line so the accounts post it.
func Adjustment(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocAdjustment, docID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, l.item_id, d.doc_date, d.doc_no, l.line_no, (l.qty * 1000)::bigint,
		       COALESCE(NULLIF(l.note, ''), CASE d.reason WHEN 'opening' THEN 'Opening stock' WHEN 'count' THEN 'Physical count difference'
		         WHEN 'damage' THEN 'Damaged or spoiled' WHEN 'expiry' THEN 'Expired' WHEN 'loss' THEN 'Lost or stolen' ELSE 'Adjustment' END),
		       CASE WHEN l.qty < 0 THEN `+atCost+` WHEN l.value = 0 THEN `+atCost+` ELSE `+fixed+` END,
		       (l.value * 100)::bigint, 0::bigint, 0::bigint
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		 WHERE d.id = $1 AND d.kind = 'adjustment' ORDER BY l.line_no`, docID)
	if err != nil {
		return err
	}
	written, err := write(ctx, tx, DocAdjustment, docID, userID, moves)
	if err != nil {
		return err
	}
	return priceLines(ctx, tx, docID, written)
}

// Transfer moves the lines of an approved transfer out of the sending branch at its cost. A
// transfer approved with a receipt step (needs_receipt) brings nothing in yet: the goods are in
// transit until TransferReceived; an older one brings them into the receiving branch at the same
// value on the same date. The cost is written back to the lines, so the accounts post it and a
// cancellation can reverse both ends: a user who cannot see the receiving branch still undoes its
// moves. cancelled moves the goods back, at each end that moved.
func Transfer(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID, cancelled bool) error {
	q := `
		SELECT d.company_id, x.branch_id, l.item_id, x.on_date, d.doc_no, l.line_no,
		       $2::int * x.dir * (l.qty * 1000)::bigint, x.narration, x.how, $2::int * x.dir * (l.value * 100)::bigint, 0::bigint, 0::bigint
		  FROM stock_docs d
		  JOIN stock_doc_lines l ON l.doc_id = d.id
		  JOIN branches fb ON fb.id = d.branch_id
		  JOIN branches tb ON tb.id = d.to_branch_id
		 CROSS JOIN LATERAL (VALUES (d.branch_id, -1, 'To ' || tb.name, $3::int, 1, d.doc_date, true),
		                            (d.to_branch_id, 1, 'From ' || fb.name, $4::int, 2, COALESCE(d.received_date, d.doc_date),
		                             NOT d.needs_receipt OR ($2::int = -1 AND d.received_at IS NOT NULL)))
		                    AS x(branch_id, dir, narration, how, ord, on_date, moves)
		 WHERE d.id = $1 AND d.kind = 'transfer' AND x.moves
		 ORDER BY l.line_no, x.ord`
	if cancelled {
		moves, err := collect(ctx, tx, q, docID, -1, int(howFixed), int(howFixed))
		if err != nil {
			return err
		}
		_, err = writeMoves(ctx, tx, DocTransfer, docID, userID, moves, true)
		return err
	}
	moves, err := collect(ctx, tx, q, docID, 1, int(howAtCost), int(howPairIn))
	if err != nil {
		return err
	}
	written, err := write(ctx, tx, DocTransfer, docID, userID, moves)
	if err != nil {
		return err
	}
	var out []Move
	for _, m := range written {
		if m.Qty < 0 { // the sending end carries the cost; the line stays positive
			out = append(out, Move{LineNo: m.LineNo, Qty: -m.Qty, Value: -m.Value, how: howAtCost})
		}
	}
	return priceLines(ctx, tx, docID, out)
}

// TransferReceived brings the goods of a transfer in transit into the receiving branch, on the
// date of receipt, at the cost they left the sending branch at.
func TransferReceived(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID) error {
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.to_branch_id, l.item_id, d.received_date, d.doc_no, l.line_no, (l.qty * 1000)::bigint,
		       'From ' || fb.name, `+fixed+`, (l.value * 100)::bigint, 0::bigint, 0::bigint
		  FROM stock_docs d
		  JOIN stock_doc_lines l ON l.doc_id = d.id
		  JOIN branches fb ON fb.id = d.branch_id
		 WHERE d.id = $1 AND d.kind = 'transfer' AND d.received_date IS NOT NULL
		 ORDER BY l.line_no`, docID)
	if err != nil {
		return err
	}
	_, err = write(ctx, tx, DocTransfer, docID, userID, moves)
	return err
}

// byproductLine is added to the line number of a by-product in its stock move, to keep it apart
// from the components. Production's query adds the same 1000.
const byproductLine = 1000

// Production applies a completed production order at its branch: the components leave at their
// average cost, any by-products and scrap come in at the order's rate for them, then the finished
// goods come in at what the components cost plus the order's overhead, less the by-products. The
// cost of each component and the value of each by-product is written back to its line and the
// totals to the order, so the accounts post the same values. cancelled reverses every move at the value first written.
func Production(ctx context.Context, tx pgx.Tx, orderID, userID uuid.UUID, cancelled bool) error {
	if cancelled {
		return reverse(ctx, tx, DocProduction, orderID, userID)
	}
	moves, err := collect(ctx, tx, `
		SELECT d.company_id, d.branch_id, x.item_id, d.order_date, d.order_no, x.line_no, x.qty, x.narration, x.how,
		       x.value, 0::bigint, 0::bigint
		  FROM production_orders d
		 CROSS JOIN LATERAL (
		       SELECT 1 AS step, l.item_id, l.line_no, -(l.qty * 1000)::bigint AS qty, 'Used in production'::text AS narration,
		              `+atCost+` AS how, 0::bigint AS value
		         FROM production_order_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		        WHERE l.order_id = d.id
		       UNION ALL
		       SELECT 2, o.item_id, 1000 + o.line_no, (o.qty * 1000)::bigint, 'By-product of production', `+fixed+`,
		              round(o.qty * o.rate * 100)::bigint
		         FROM production_order_outputs o WHERE o.order_id = d.id
		       UNION ALL
		       SELECT 3, d.item_id, 0, (d.qty * 1000)::bigint, 'Produced', `+madeIn+`, (d.overhead * 100)::bigint) x
		 WHERE d.id = $1
		 ORDER BY x.step, x.line_no`, orderID)
	if err != nil {
		return err
	}
	written, err := write(ctx, tx, DocProduction, orderID, userID, moves)
	if err != nil {
		return err
	}
	b := &pgx.Batch{}
	var material, total, byproducts int64
	for _, m := range written {
		if m.LineNo == 0 {
			total = m.Value
			continue
		}
		if m.LineNo > byproductLine {
			byproducts += m.Value
			b.Queue(`UPDATE production_order_outputs SET value = $3::bigint / 100.0 WHERE order_id = $1 AND line_no = $2`,
				orderID, m.LineNo-byproductLine, m.Value)
			continue
		}
		material += -m.Value
		b.Queue(`UPDATE production_order_lines SET value = $3::bigint / 100.0 WHERE order_id = $1 AND line_no = $2`, orderID, m.LineNo, -m.Value)
	}
	b.Queue(`UPDATE production_orders SET material_cost = $2::bigint / 100.0, total_cost = $3::bigint / 100.0,
		byproduct_value = $4::bigint / 100.0 WHERE id = $1`, orderID, material, total, byproducts)
	return tx.SendBatch(ctx, b).Close()
}

// OnHand returns the stock of the items at a branch, in thousandths of their unit, counting every
// move whatever its date. Items without moves are missing from the map (zero).
func OnHand(ctx context.Context, tx pgx.Tx, branchID uuid.UUID, items []uuid.UUID) (map[uuid.UUID]int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT item_id, (sum(qty) * 1000)::bigint FROM stock_moves
		 WHERE branch_id = $1 AND item_id = ANY($2) GROUP BY item_id`, branchID, items)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]int64{}
	for rows.Next() {
		var id uuid.UUID
		var q int64
		if err := rows.Scan(&id, &q); err != nil {
			return nil, err
		}
		out[id] = q
	}
	return out, rows.Err()
}
