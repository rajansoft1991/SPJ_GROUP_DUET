package purchase

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// A bill made from a goods receipt keeps, on each of its lines that bills received goods, the
// receipt line it bills. Those lines came into stock with the receipt: the bill moves no stock for
// them and clears "Goods received, not billed" instead. The receipt must be approved, for the same
// supplier and branch, and what approved bills take from a receipt line never exceeds what was
// received on it. Other lines of the same bill (freight, an extra item) are ordinary lines.

type receiptLine struct {
	itemID   uuid.UUID
	unit     string
	received int64 // thousandths
	billed   int64 // by other approved bills
}

type receiptState struct {
	number   *string
	status   string
	supplier uuid.UUID
	branch   uuid.UUID
	lines    map[int]receiptLine
}

// lockReceipt reads a goods receipt under a row lock, with what other approved bills (not self)
// already take from each line.
func lockReceipt(q *req, tx pgx.Tx, id, self uuid.UUID) (*receiptState, error) {
	r := &receiptState{lines: map[int]receiptLine{}}
	if err := tx.QueryRow(q.ctx, `SELECT receipt_no, status, supplier_id, branch_id FROM goods_receipts
		WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&r.number, &r.status, &r.supplier, &r.branch); err != nil {
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `
		SELECT g.line_no, g.item_id, g.unit, (g.quantity * 1000)::bigint,
		       (COALESCE((SELECT sum(bl.quantity) FROM purchase_bills b JOIN purchase_bill_lines bl ON bl.bill_id = b.id
		                   WHERE b.receipt_id = g.receipt_id AND bl.receipt_line_no = g.line_no
		                     AND b.status = 'posted' AND b.deleted_at IS NULL AND b.id <> $2), 0) * 1000)::bigint
		  FROM goods_receipt_lines g WHERE g.receipt_id = $1`, id, self)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var no int
		var l receiptLine
		if err := rows.Scan(&no, &l.itemID, &l.unit, &l.received, &l.billed); err != nil {
			return nil, err
		}
		r.lines[no] = l
	}
	return r, rows.Err()
}

// checkReceipt holds the parsed bill's linked lines against its goods receipt.
func checkReceipt(q *req, tx pgx.Tx, p *parsedBill, self uuid.UUID) error {
	if p.receipt == nil {
		bad := map[string]string{}
		for i, l := range p.lines {
			if l.receiptLine != nil {
				bad[fmt.Sprintf("lines.%d.description", i)] = "Only a bill made from a goods receipt can bill received goods. Use Make bill on the receipt."
			}
		}
		if len(bad) > 0 {
			return invalid(bad)
		}
		return nil
	}
	r, err := lockReceipt(q, tx, *p.receipt, self)
	if errors.Is(err, pgx.ErrNoRows) {
		return conflict("receipt_gone", "The goods receipt this bill was made from no longer exists. Delete this draft and book the bill again.")
	}
	if err != nil {
		return err
	}
	name := "the goods receipt"
	if r.number != nil {
		name = "goods receipt " + *r.number
	}
	if r.status != "posted" {
		return conflict("receipt_not_posted", fmt.Sprintf("This bill was made from %s, which is no longer approved. Delete this draft and book the bill again.", name))
	}
	if p.in.SupplierID != r.supplier {
		return invalid(map[string]string{"supplierId": fmt.Sprintf("The supplier must be the one on %s.", name)})
	}
	if p.branch.ID != r.branch {
		return invalid(map[string]string{"branchId": fmt.Sprintf("The branch must be the one that received the goods on %s.", name)})
	}
	bad := map[string]string{}
	seen := map[int]bool{}
	for i, l := range p.lines {
		if l.receiptLine == nil {
			continue
		}
		key := fmt.Sprintf("lines.%d.", i)
		rl, ok := r.lines[*l.receiptLine]
		switch {
		case !ok:
			bad[key+"description"] = "This line is not on " + name + "."
		case seen[*l.receiptLine]:
			bad[key+"description"] = "This received line is billed twice on the bill."
		case l.itemID == nil || *l.itemID != rl.itemID:
			bad[key+"description"] = "A line billed from " + name + " must keep the item that was received."
		case l.qty > rl.received-rl.billed:
			bad[key+"quantity"] = fmt.Sprintf("At most %s %s is left to bill on this received line.",
				tax.FormatFixed(max(rl.received-rl.billed, 0), tax.ScaleQty), rl.unit)
		}
		seen[*l.receiptLine] = true
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	return nil
}

// recheckReceipt checks a draft bill's linked lines again at approval.
func recheckReceipt(q *req, tx pgx.Tx, billID uuid.UUID, receipt *uuid.UUID) error {
	if receipt == nil {
		return nil
	}
	p := &parsedBill{receipt: receipt}
	if err := tx.QueryRow(q.ctx, `SELECT supplier_id, branch_id FROM purchase_bills WHERE id = $1`, billID).
		Scan(&p.in.SupplierID, &p.branch.ID); err != nil {
		return err
	}
	rows, err := tx.Query(q.ctx, `SELECT item_id, (quantity * 1000)::bigint, receipt_line_no FROM purchase_bill_lines
		WHERE bill_id = $1 ORDER BY line_no`, billID)
	if err != nil {
		return err
	}
	p.lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (parsedLine, error) {
		var l parsedLine
		err := r.Scan(&l.itemID, &l.qty, &l.receiptLine)
		return l, err
	})
	if err != nil {
		return err
	}
	err = checkReceipt(q, tx, p, billID)
	var ce *clientError
	if errors.As(err, &ce) && ce.code == "validation" {
		return conflict("over_receipt", "Other bills approved since this draft was saved leave less to bill on its goods receipt. Edit the draft and try again.")
	}
	return err
}
