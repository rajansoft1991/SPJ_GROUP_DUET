// Package stock writes the stock ledger (stock_moves). Every document that moves goods calls it in
// the same transaction as its approval, and again when it is cancelled, so stock and documents
// never disagree. Rows are only ever added: a cancellation writes the opposite rows, dated like
// the original, marked as a reversal.
//
// Only lines that name an item of kind "goods" move stock; services and free-typed lines do not.
// Moves are written from the document's own lines, never read back from the ledger, so a user
// who cannot see one end of a transfer still reverses both ends.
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

func sign(cancelled bool) int {
	if cancelled {
		return -1
	}
	return 1
}

// SalesInvoice takes the goods of an approved invoice out of its branch; cancelled puts them back.
func SalesInvoice(ctx context.Context, tx pgx.Tx, invoiceID, userID uuid.UUID, cancelled bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, reversal, created_by)
		SELECT d.company_id, d.branch_id, l.item_id, d.invoice_date, $2, d.id, d.invoice_no, l.line_no,
		       -$3::int * l.quantity, round(l.taxable / l.quantity, 2), COALESCE(d.customer->>'name', ''), $4::boolean, $5
		  FROM sales_invoices d
		  JOIN sales_invoice_lines l ON l.invoice_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1`, invoiceID, DocSales, sign(cancelled), cancelled, userID)
	return err
}

// PurchaseBill brings the goods of an approved bill into the receiving branch; cancelled takes them out.
// Lines billed from a goods receipt came into stock with the receipt and are left out.
func PurchaseBill(ctx context.Context, tx pgx.Tx, billID, userID uuid.UUID, cancelled bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, reversal, created_by)
		SELECT d.company_id, d.branch_id, l.item_id, d.bill_date, $2, d.id, d.bill_no, l.line_no,
		       $3::int * l.quantity, round(l.taxable / l.quantity, 2), COALESCE(d.supplier->>'name', ''), $4::boolean, $5
		  FROM purchase_bills d
		  JOIN purchase_bill_lines l ON l.bill_id = d.id AND l.receipt_line_no IS NULL
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1`, billID, DocPurchase, sign(cancelled), cancelled, userID)
	return err
}

// GoodsReceipt brings the goods of an approved receipt into its branch at the order's rate;
// cancelled takes them out again.
func GoodsReceipt(ctx context.Context, tx pgx.Tx, receiptID, userID uuid.UUID, cancelled bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, reversal, created_by)
		SELECT d.company_id, d.branch_id, l.item_id, d.receipt_date, $2, d.id, d.receipt_no, l.line_no,
		       $3::int * l.quantity, l.rate, COALESCE(d.supplier->>'name', ''), $4::boolean, $5
		  FROM goods_receipts d
		  JOIN goods_receipt_lines l ON l.receipt_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1`, receiptID, DocReceipt, sign(cancelled), cancelled, userID)
	return err
}

// Note moves the goods of an approved credit note (customer return: back into the branch) or debit
// note (return to the supplier: out of the branch). Notes for a price difference move nothing.
// cancelled undoes it.
func Note(ctx context.Context, tx pgx.Tx, noteID, userID uuid.UUID, cancelled bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, reversal, created_by)
		SELECT d.company_id, d.branch_id, l.item_id, d.note_date,
		       CASE d.kind WHEN 'credit_note' THEN $2 ELSE $3 END, d.id, d.note_no, l.line_no,
		       $4::int * CASE d.kind WHEN 'credit_note' THEN 1 ELSE -1 END * l.quantity, round(l.taxable / l.quantity, 2),
		       'Return: ' || COALESCE(d.party->>'name', ''), $5::boolean, $6
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE d.id = $1 AND d.reason = 'return'`, noteID, DocCreditNote, DocDebitNote, sign(cancelled), cancelled, userID)
	return err
}

// Adjustment applies the lines of an approved stock adjustment at its branch; cancelled undoes them.
func Adjustment(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID, cancelled bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, reversal, created_by)
		SELECT d.company_id, d.branch_id, l.item_id, d.doc_date, $2, d.id, d.doc_no, l.line_no,
		       $3::int * l.qty, l.rate,
		       COALESCE(NULLIF(l.note, ''), CASE d.reason WHEN 'opening' THEN 'Opening stock' WHEN 'count' THEN 'Physical count difference'
		         WHEN 'damage' THEN 'Damaged or spoiled' WHEN 'expiry' THEN 'Expired' WHEN 'loss' THEN 'Lost or stolen' ELSE 'Adjustment' END),
		       $4::boolean, $5
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		 WHERE d.id = $1 AND d.kind = 'adjustment'`, docID, DocAdjustment, sign(cancelled), cancelled, userID)
	return err
}

// Transfer moves the lines of an approved transfer out of the sending branch and into the
// receiving one, on the transfer's date; cancelled moves them back.
func Transfer(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID, cancelled bool) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, reversal, created_by)
		SELECT d.company_id, x.branch_id, l.item_id, d.doc_date, $2, d.id, d.doc_no, l.line_no,
		       $3::int * x.dir * l.qty, l.rate, x.narration, $4::boolean, $5
		  FROM stock_docs d
		  JOIN stock_doc_lines l ON l.doc_id = d.id
		  JOIN branches fb ON fb.id = d.branch_id
		  JOIN branches tb ON tb.id = d.to_branch_id
		 CROSS JOIN LATERAL (VALUES (d.branch_id, -1, 'To ' || tb.name), (d.to_branch_id, 1, 'From ' || fb.name)) AS x(branch_id, dir, narration)
		 WHERE d.id = $1 AND d.kind = 'transfer'`, docID, DocTransfer, sign(cancelled), cancelled, userID)
	return err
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
