package stock

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// GodownsReady reports whether Duet's godown master is installed.
func GodownsReady(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT to_regclass('public.godowns') IS NOT NULL`).Scan(&ok)
	return ok, err
}

// GodownError is a refused godown choice. Handlers turn it into 422 validation.
type GodownError struct{ Msg string }

func (e GodownError) Error() string { return e.Msg }

// CheckGodown refuses a godown that is not an active place of this branch.
func CheckGodown(ctx context.Context, tx pgx.Tx, company, branch, godown uuid.UUID) error {
	ready, err := GodownsReady(ctx, tx)
	if err != nil {
		return err
	}
	if !ready {
		return GodownError{Msg: "godown masters are not installed"}
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM godowns WHERE id = $1 AND company_id = $2 AND branch_id = $3 AND is_active)`,
		godown, company, branch).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return GodownError{Msg: "choose an active godown of this branch"}
	}
	return nil
}

// PlaceDocMoves copies each adjustment or transfer line's godown onto the moves just written.
func PlaceDocMoves(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE stock_moves m SET godown_id = l.godown_id
		  FROM stock_doc_lines l
		 WHERE m.doc_type = $1 AND m.doc_id = $2 AND l.doc_id = $2 AND l.line_no = m.line_no
		   AND NOT m.reversal AND l.godown_id IS NOT NULL`, docType, docID)
	if err != nil {
		return err
	}
	return placeDocMakers(ctx, tx, docType, docID)
}

// PlaceInvoiceMoves copies invoice line godowns onto the invoice moves.
func PlaceInvoiceMoves(ctx context.Context, tx pgx.Tx, invoiceID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE stock_moves m SET godown_id = l.godown_id
		  FROM sales_invoice_lines l
		 WHERE m.doc_type = 'sales.invoice' AND m.doc_id = $1 AND l.invoice_id = $1 AND l.line_no = m.line_no
		   AND NOT m.reversal AND l.godown_id IS NOT NULL`, invoiceID)
	if err != nil {
		return err
	}
	return placeInvoiceMakers(ctx, tx, invoiceID)
}

// PlaceChallanMoves copies challan line godowns onto the challan moves.
func PlaceChallanMoves(ctx context.Context, tx pgx.Tx, challanID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE stock_moves m SET godown_id = l.godown_id
		  FROM delivery_challan_lines l
		 WHERE m.doc_type = 'sales.delivery_challan' AND m.doc_id = $1 AND l.challan_id = $1 AND l.line_no = m.line_no
		   AND NOT m.reversal AND l.godown_id IS NOT NULL`, challanID)
	if err != nil {
		return err
	}
	return placeChallanMakers(ctx, tx, challanID)
}

// PlaceGodownTransfer marks the outward moves with the source godown and the inward moves with the destination.
func PlaceGodownTransfer(ctx context.Context, tx pgx.Tx, transferID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE stock_moves m SET godown_id = CASE WHEN m.qty < 0 THEN d.from_godown_id ELSE d.to_godown_id END
		  FROM godown_transfers d
		 WHERE m.doc_type = 'inventory.godown_transfer' AND m.doc_id = $1 AND d.id = $1 AND NOT m.reversal`, transferID)
	if err != nil {
		return err
	}
	return placeGodownTransferMakers(ctx, tx, transferID)
}

// copyReversalGodowns puts each reversal move back in the godown of the original move.
// An original with no godown stays unassigned. Older rows are not rewritten.
func copyReversalGodowns(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) error {
	var placed bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'stock_moves' AND column_name = 'godown_id')`).Scan(&placed); err != nil {
		return err
	}
	if !placed {
		return nil
	}
	_, err := tx.Exec(ctx, `
		UPDATE stock_moves r SET godown_id = o.godown_id
		  FROM stock_moves o
		 WHERE r.doc_type = $1 AND r.doc_id = $2 AND r.reversal AND r.godown_id IS NULL
		   AND o.doc_type = r.doc_type AND o.doc_id = r.doc_id AND NOT o.reversal
		   AND o.line_no = r.line_no AND o.item_id = r.item_id`, docType, docID)
	return err
}

// ChallanLineCost is the cost, in paise, that a posted challan line took out of stock.
func ChallanLineCost(ctx context.Context, tx pgx.Tx, challanID uuid.UUID, lineNo int) (int64, error) {
	var cost int64
	err := tx.QueryRow(ctx, `
		SELECT (COALESCE(-sum(value), 0) * 100)::bigint FROM stock_moves
		 WHERE doc_type = 'sales.delivery_challan' AND doc_id = $1 AND line_no = $2 AND NOT reversal`,
		challanID, lineNo).Scan(&cost)
	return cost, err
}

// GodownShort returns a message when a named godown does not hold the quantity being taken out.
// A line with no godown is refused only when that item already has stock placed in a godown.
// The quantity is the stock that an outward move dated on may use. allowBelow skips the quantity
// check after the product, company and branch have all allowed negative stock; the godown choice
// is still required.
func GodownShort(ctx context.Context, tx pgx.Tx, branch, item uuid.UUID, godown *uuid.UUID, qty int64, on time.Time, allowBelow bool) (string, error) {
	var placed int64
	if err := tx.QueryRow(ctx, `
		SELECT (COALESCE(sum(qty), 0) * 1000)::bigint FROM stock_moves
		 WHERE branch_id = $1 AND item_id = $2 AND godown_id IS NOT NULL`, branch, item).Scan(&placed); err != nil {
		return "", err
	}
	if godown == nil {
		if placed != 0 {
			return "Choose the godown this stock leaves from.", nil
		}
		return "", nil
	}
	if allowBelow {
		return "", nil
	}
	have, err := godownAvailableOn(ctx, tx, branch, item, *godown, on)
	if err != nil {
		return "", err
	}
	if have < qty {
		return "This godown does not hold that quantity.", nil
	}
	return "", nil
}

// godownAvailableOn is the dated quantity of one item in one godown, using the same later-move
// rule as the branch check.
func godownAvailableOn(ctx context.Context, tx pgx.Tx, branch, item, godown uuid.UUID, on time.Time) (int64, error) {
	if on.IsZero() {
		var have int64
		err := tx.QueryRow(ctx, `
			SELECT (COALESCE(sum(qty), 0) * 1000)::bigint FROM stock_moves
			 WHERE branch_id = $1 AND item_id = $2 AND godown_id = $3`, branch, item, godown).Scan(&have)
		return have, err
	}
	rows, err := tx.Query(ctx, `
		SELECT move_date, (sum(qty) * 1000)::bigint
		  FROM stock_moves
		 WHERE branch_id = $1 AND item_id = $2 AND godown_id = $3
		 GROUP BY move_date
		 ORDER BY move_date`, branch, item, godown)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type day struct {
		date time.Time
		qty  int64
	}
	var days []day
	for rows.Next() {
		var d day
		if err := rows.Scan(&d.date, &d.qty); err != nil {
			return 0, err
		}
		days = append(days, d)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var asOf, bal int64
	onDay := on.Format("2006-01-02")
	for _, d := range days {
		bal += d.qty
		if d.date.Format("2006-01-02") <= onDay {
			asOf = bal
		}
	}
	minLater := asOf
	bal = 0
	for _, d := range days {
		bal += d.qty
		if d.date.Format("2006-01-02") > onDay && bal < minLater {
			minLater = bal
		}
	}
	return minLater, nil
}

// PlaceNoteGodowns copies the source invoice or bill stock move's godown onto a return.
// A source move with no godown stays unassigned.
func PlaceNoteGodowns(ctx context.Context, tx pgx.Tx, noteID uuid.UUID) error {
	var placed bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'stock_moves' AND column_name = 'godown_id')`).Scan(&placed); err != nil {
		return err
	}
	if !placed {
		return nil
	}
	_, err := tx.Exec(ctx, `
		UPDATE stock_moves m SET godown_id = src.godown_id
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  LEFT JOIN sales_invoices inv ON d.kind = 'credit_note' AND inv.id = d.invoice_id
		  LEFT JOIN sales_invoice_lines il ON d.kind = 'credit_note' AND il.invoice_id = d.invoice_id AND il.line_no = l.doc_line_no
		  JOIN stock_moves src ON NOT src.reversal AND src.godown_id IS NOT NULL
		   AND ((d.kind = 'credit_note' AND il.challan_line_no IS NOT NULL AND src.doc_type = 'sales.delivery_challan'
		         AND src.doc_id = inv.challan_id AND src.line_no = il.challan_line_no)
		     OR (d.kind = 'credit_note' AND il.challan_line_no IS NULL AND src.doc_type = 'sales.invoice'
		         AND src.doc_id = d.invoice_id AND src.line_no = l.doc_line_no)
		     OR (d.kind = 'debit_note' AND src.doc_type = 'purchase.bill' AND src.doc_id = d.bill_id AND src.line_no = l.doc_line_no))
		 WHERE m.doc_id = $1 AND d.id = $1 AND l.line_no = m.line_no AND NOT m.reversal
		   AND m.doc_type IN ('sales.credit_note', 'purchase.debit_note')`, noteID)
	return err
}

// CreditCancelGodownShort refuses a credit-note cancel that would take the returned quantity
// out of a godown that does not hold it on the note date. Stock in another godown does not count.
// A return that stayed unassigned keeps that history and is checked only at the branch.
func CreditCancelGodownShort(ctx context.Context, tx pgx.Tx, noteID, branch uuid.UUID, on time.Time) error {
	var placed bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'stock_moves' AND column_name = 'godown_id')`).Scan(&placed); err != nil {
		return err
	}
	if !placed {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT item_id, (qty * 1000)::bigint, godown_id
		  FROM stock_moves
		 WHERE doc_type = 'sales.credit_note' AND doc_id = $1 AND NOT reversal AND qty > 0`, noteID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type need struct {
		item   uuid.UUID
		godown *uuid.UUID
		qty    int64
	}
	grouped := map[string]need{}
	for rows.Next() {
		var n need
		if err := rows.Scan(&n.item, &n.qty, &n.godown); err != nil {
			return err
		}
		if n.godown == nil {
			continue
		}
		k := n.item.String() + n.godown.String()
		g := grouped[k]
		g.item, g.godown = n.item, n.godown
		g.qty += n.qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range grouped {
		msg, err := GodownShort(ctx, tx, branch, n.item, n.godown, n.qty, on, false)
		if err != nil {
			return err
		}
		if msg != "" {
			return GodownError{Msg: msg}
		}
	}
	return nil
}

// NoteGodownShort refuses a debit-note return that would take more from the source godown than
// that godown holds on the note date.
func NoteGodownShort(ctx context.Context, tx pgx.Tx, noteID, branch uuid.UUID, on time.Time) error {
	rows, err := tx.Query(ctx, `
		SELECT l.item_id, (l.quantity * 1000)::bigint, src.godown_id
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  JOIN stock_moves src ON src.doc_type = 'purchase.bill' AND src.doc_id = d.bill_id
		   AND src.line_no = l.doc_line_no AND NOT src.reversal
		 WHERE d.id = $1 AND d.kind = 'debit_note' AND d.reason = 'return' AND l.item_id IS NOT NULL`, noteID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type need struct {
		item   uuid.UUID
		godown *uuid.UUID
		qty    int64
	}
	grouped := map[string]need{}
	for rows.Next() {
		var n need
		if err := rows.Scan(&n.item, &n.qty, &n.godown); err != nil {
			return err
		}
		if n.godown == nil {
			continue
		}
		k := n.item.String() + n.godown.String()
		g := grouped[k]
		g.item, g.godown = n.item, n.godown
		g.qty += n.qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range grouped {
		msg, err := GodownShort(ctx, tx, branch, n.item, n.godown, n.qty, on, false)
		if err != nil {
			return err
		}
		if msg != "" {
			return GodownError{Msg: msg}
		}
	}
	return nil
}
