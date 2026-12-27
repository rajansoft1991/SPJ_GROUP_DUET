package stock

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// NegativeStock is the right to post a document that takes a branch below zero, where the
// company still blocks negative stock.
const NegativeStock = "inventory.negative_stock"

// Issue is one stock-out check: the branch, the document's Type of Business when it has one,
// and whether the caller asked to override a block and may do so.
type Issue struct {
	Company, Branch uuid.UUID
	BranchName      string
	TypeID          *uuid.UUID
	Override        bool
	CanOverride     bool
	Hard            bool // refuse a shortage even when the branch and type are exempt
	On              time.Time
	Reason          string // required when an override is used
}

// ReasonError is an override asked without a reason.
type ReasonError struct{}

func (ReasonError) Error() string { return "Say why this shortage is overridden." }

// ShortError is a refused stock-out. Handlers turn it into 409 short_stock.
type ShortError struct{ Msg string }

func (e *ShortError) Error() string { return e.Msg }

// OverrideError is an override asked by a caller who does not hold the right.
type OverrideError struct{}

func (OverrideError) Error() string { return "You cannot override a shortage of stock." }

// CheckIssue refuses to take the branch below zero unless the branch and type are exempt, or
// the caller overrides with the right. overrode is true only when that override was used.
func CheckIssue(ctx context.Context, tx pgx.Tx, in Issue, need map[uuid.UUID]int64) (overrode bool, err error) {
	if len(need) == 0 {
		return false, nil
	}
	ids := make([]uuid.UUID, 0, len(need))
	for id, qty := range need {
		if qty > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM items WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids); err != nil {
		return false, err
	}
	have, err := availableOn(ctx, tx, in.Branch, ids, in.On)
	if err != nil {
		return false, err
	}
	rows, err := tx.Query(ctx, `SELECT id, name, unit FROM items WHERE id = ANY($1) ORDER BY name`, ids)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	var short []string
	var shortIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		var name, unit string
		if err := rows.Scan(&id, &name, &unit); err != nil {
			return false, err
		}
		if have[id] < need[id] {
			short = append(short, fmt.Sprintf("%s has %s %s, %s needed", name, qtyText(have[id]), unit, qtyText(need[id])))
			shortIDs = append(shortIDs, id)
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if len(short) == 0 {
		return false, nil
	}
	// Sales and counter sales may consider a D2 exemption or an override only when the product,
	// the company and the branch all allow negative stock. Any No, a missing flag or an item
	// with no product keeps the check on availability. Other outward moves stay hard.
	open := false
	if !in.Hard {
		var err error
		open, err = saleNegativeOpen(ctx, tx, in, shortIDs)
		if err != nil {
			return false, err
		}
	}
	if open {
		allowed, err := negativeAllowed(ctx, tx, in)
		if err != nil {
			return false, err
		}
		if allowed {
			return false, nil
		}
		if in.Override {
			if !in.CanOverride {
				return false, OverrideError{}
			}
			if strings.TrimSpace(in.Reason) == "" {
				return false, ReasonError{}
			}
			return true, nil
		}
	}
	return false, &ShortError{Msg: fmt.Sprintf("Not enough stock at %s: %s.", in.BranchName, strings.Join(short, "; "))}
}

// availableOn is the stock that an outward move dated on may use. A later receipt does not
// cover an earlier date, and a later outward move must stay at or above zero after this one.
// A zero date keeps the undated total, for a caller that has no document date.
func availableOn(ctx context.Context, tx pgx.Tx, branch uuid.UUID, items []uuid.UUID, on time.Time) (map[uuid.UUID]int64, error) {
	if on.IsZero() {
		return OnHand(ctx, tx, branch, items)
	}
	rows, err := tx.Query(ctx, `
		SELECT item_id, move_date, (sum(qty) * 1000)::bigint
		  FROM stock_moves
		 WHERE branch_id = $1 AND item_id = ANY($2)
		 GROUP BY item_id, move_date
		 ORDER BY item_id, move_date`, branch, items)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type day struct {
		date time.Time
		qty  int64
	}
	byItem := map[uuid.UUID][]day{}
	for rows.Next() {
		var id uuid.UUID
		var d time.Time
		var q int64
		if err := rows.Scan(&id, &d, &q); err != nil {
			return nil, err
		}
		byItem[id] = append(byItem[id], day{d, q})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[uuid.UUID]int64{}
	onDay := on.Format("2006-01-02")
	for _, id := range items {
		var asOf, bal int64
		for _, d := range byItem[id] {
			bal += d.qty
			if d.date.Format("2006-01-02") <= onDay {
				asOf = bal
			}
		}
		minLater := asOf
		bal = 0
		for _, d := range byItem[id] {
			bal += d.qty
			if d.date.Format("2006-01-02") > onDay && bal < minLater {
				minLater = bal
			}
		}
		out[id] = minLater
	}
	return out, nil
}

// BelowZeroOpen reports whether this outward check may take the branch below zero: the same
// exemption or override CheckIssue already accepted. A hard check never opens.
func BelowZeroOpen(ctx context.Context, tx pgx.Tx, in Issue, items []uuid.UUID) (bool, error) {
	if in.Hard || len(items) == 0 {
		return false, nil
	}
	open, err := saleNegativeOpen(ctx, tx, in, items)
	if err != nil || !open {
		return false, err
	}
	allowed, err := negativeAllowed(ctx, tx, in)
	if err != nil || allowed {
		return allowed, err
	}
	return in.Override && in.CanOverride && strings.TrimSpace(in.Reason) != "", nil
}

// saleNegativeOpen is true only when the company and the branch allow negative stock and every
// short item is linked to a group product that allows it.
func saleNegativeOpen(ctx context.Context, tx pgx.Tx, in Issue, items []uuid.UUID) (bool, error) {
	var company, branch bool
	if err := tx.QueryRow(ctx, `
		SELECT c.allow_negative_stock, b.allow_negative_stock
		  FROM companies c JOIN branches b ON b.company_id = c.id
		 WHERE c.id = $1 AND b.id = $2`, in.Company, in.Branch).Scan(&company, &branch); err != nil {
		return false, err
	}
	if !company || !branch {
		return false, nil
	}
	var blocked bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM items i
			 LEFT JOIN products p ON p.id = i.product_id
			 WHERE i.id = ANY($1)
			   AND (i.product_id IS NULL OR NOT COALESCE(p.allow_negative_stock, false)))`, items).Scan(&blocked); err != nil {
		return false, err
	}
	return !blocked, nil
}

func negativeAllowed(ctx context.Context, tx pgx.Tx, in Issue) (bool, error) {
	if in.TypeID != nil {
		var ok bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM negative_stock_exemptions
				 WHERE company_id = $1 AND branch_id = $2 AND business_type_id = $3)`,
			in.Company, in.Branch, *in.TypeID).Scan(&ok)
		return ok, err
	}
	// POS, production and stock documents have no Type. They may go below zero only when the
	// branch is mapped and every mapped Type is exempt. An empty mapping stays blocked.
	var ok bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM branch_business_types WHERE branch_id = $1)
		   AND NOT EXISTS (
		         SELECT 1 FROM branch_business_types b
		          WHERE b.branch_id = $1
		            AND NOT EXISTS (
		                  SELECT 1 FROM negative_stock_exemptions e
		                   WHERE e.branch_id = b.branch_id AND e.business_type_id = b.business_type_id))`,
		in.Branch).Scan(&ok)
	return ok, err
}

func qtyText(v int64) string {
	s := tax.FormatFixed(v, tax.ScaleQty)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".")
}

// ChallanNeed is the goods quantity a delivery challan will take out, in thousandths.
func ChallanNeed(ctx context.Context, tx pgx.Tx, challanID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM delivery_challan_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.challan_id = $1 GROUP BY l.item_id`, challanID)
}

// InvoiceNeed is the goods quantity a sales invoice will take out, in thousandths.
func InvoiceNeed(ctx context.Context, tx pgx.Tx, invoiceID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM sales_invoice_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.invoice_id = $1 AND l.challan_line_no IS NULL GROUP BY l.item_id`, invoiceID)
}

// POSNeed is the goods quantity a counter sale will take out, in thousandths.
func POSNeed(ctx context.Context, tx pgx.Tx, saleID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM pos_sale_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.sale_id = $1 GROUP BY l.item_id`, saleID)
}

// ReceiptCancelNeed is the goods a goods-receipt cancel will take back out, in thousandths.
func ReceiptCancelNeed(ctx context.Context, tx pgx.Tx, receiptID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM goods_receipt_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.receipt_id = $1 GROUP BY l.item_id`, receiptID)
}

// BillCancelNeed is the goods a purchase-bill cancel will take back out, in thousandths.
// Lines billed from a goods receipt did not bring stock in with the bill.
func BillCancelNeed(ctx context.Context, tx pgx.Tx, billID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM purchase_bill_lines l
		  JOIN purchase_bills b ON b.id = l.bill_id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		  LEFT JOIN goods_receipt_lines g ON g.receipt_id = b.receipt_id AND g.line_no = l.receipt_line_no
		 WHERE l.bill_id = $1 AND g.line_no IS NULL
		 GROUP BY l.item_id`, billID)
}

// DebitReturnNeed is the goods a debit-note return will take out, in thousandths.
func DebitReturnNeed(ctx context.Context, tx pgx.Tx, noteID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM note_lines l
		  JOIN notes n ON n.id = l.note_id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.note_id = $1 AND n.kind = 'debit_note' AND n.reason = 'return'
		 GROUP BY l.item_id`, noteID)
}

// POSReturnNeed is the goods a counter-return cancel will take back out, in thousandths.
func POSReturnNeed(ctx context.Context, tx pgx.Tx, returnID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM pos_return_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.return_id = $1 GROUP BY l.item_id`, returnID)
}

// CreditCancelNeed is the goods a credit-note cancel will take back out, in thousandths.
func CreditCancelNeed(ctx context.Context, tx pgx.Tx, noteID uuid.UUID) (map[uuid.UUID]int64, error) {
	return loadNeed(ctx, tx, `
		SELECT l.item_id, (sum(l.quantity) * 1000)::bigint
		  FROM note_lines l
		  JOIN notes n ON n.id = l.note_id
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.note_id = $1 AND n.kind = 'credit_note' AND n.reason = 'return'
		 GROUP BY l.item_id`, noteID)
}

func loadNeed(ctx context.Context, tx pgx.Tx, q string, id uuid.UUID) (map[uuid.UUID]int64, error) {
	rows, err := tx.Query(ctx, q, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	need := map[uuid.UUID]int64{}
	for rows.Next() {
		var item uuid.UUID
		var qty int64
		if err := rows.Scan(&item, &qty); err != nil {
			return nil, err
		}
		need[item] = qty
	}
	return need, rows.Err()
}
