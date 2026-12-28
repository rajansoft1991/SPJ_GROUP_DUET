package stock

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MakerShort refuses an outward quantity that this manufacturer and pack do not hold on the
// document date. A later receipt does not cover an earlier date, and a later outward move of
// the same manufacturer and pack must stay covered. A line with no manufacturer checks only
// stock that is still unnamed. A zero date keeps the undated total.
func MakerShort(ctx context.Context, tx pgx.Tx, branch, item uuid.UUID, godown, maker, pack *uuid.UUID, qty int64, on time.Time) (string, error) {
	ready, err := makerReady(ctx, tx)
	if err != nil || !ready {
		return "", err
	}
	have, err := makerAvailableOn(ctx, tx, branch, item, godown, maker, pack, on)
	if err != nil {
		return "", err
	}
	if have < qty {
		return "This manufacturer and pack do not hold that quantity.", nil
	}
	return "", nil
}

func makerAvailableOn(ctx context.Context, tx pgx.Tx, branch, item uuid.UUID, godown, maker, pack *uuid.UUID, on time.Time) (int64, error) {
	if on.IsZero() {
		var have int64
		err := tx.QueryRow(ctx, `
			SELECT (COALESCE(sum(qty), 0) * 1000)::bigint FROM stock_moves
			 WHERE branch_id = $1 AND item_id = $2
			   AND manufacturer_id IS NOT DISTINCT FROM $3
			   AND packing_size_id IS NOT DISTINCT FROM $4
			   AND ($5::uuid IS NULL OR godown_id = $5)`,
			branch, item, maker, pack, godown).Scan(&have)
		return have, err
	}
	rows, err := tx.Query(ctx, `
		SELECT move_date, (sum(qty) * 1000)::bigint
		  FROM stock_moves
		 WHERE branch_id = $1 AND item_id = $2
		   AND manufacturer_id IS NOT DISTINCT FROM $3
		   AND packing_size_id IS NOT DISTINCT FROM $4
		   AND ($5::uuid IS NULL OR godown_id = $5)
		 GROUP BY move_date
		 ORDER BY move_date`, branch, item, maker, pack, godown)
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
	onDay := on.Format("2006-01-02")
	var asOf, bal int64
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

func makerReady(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'stock_moves' AND column_name = 'manufacturer_id')`).Scan(&ok)
	return ok, err
}

// PlaceDocMoves also copies the line manufacturer and pack. Called from PlaceDocMoves.
func placeDocMakers(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) error {
	return placeMakers(ctx, tx, `
		UPDATE stock_moves m SET manufacturer_id = l.manufacturer_id, packing_size_id = l.packing_size_id
		  FROM stock_doc_lines l
		 WHERE m.doc_type = $1 AND m.doc_id = $2 AND l.doc_id = $2 AND l.line_no = m.line_no
		   AND NOT m.reversal`, docType, docID)
}

func placeInvoiceMakers(ctx context.Context, tx pgx.Tx, invoiceID uuid.UUID) error {
	return placeMakers(ctx, tx, `
		UPDATE stock_moves m SET manufacturer_id = l.manufacturer_id, packing_size_id = l.packing_size_id
		  FROM sales_invoice_lines l
		 WHERE m.doc_type = 'sales.invoice' AND m.doc_id = $1 AND l.invoice_id = $1 AND l.line_no = m.line_no
		   AND NOT m.reversal`, invoiceID)
}

func placeChallanMakers(ctx context.Context, tx pgx.Tx, challanID uuid.UUID) error {
	return placeMakers(ctx, tx, `
		UPDATE stock_moves m SET manufacturer_id = l.manufacturer_id, packing_size_id = l.packing_size_id
		  FROM delivery_challan_lines l
		 WHERE m.doc_type = 'sales.delivery_challan' AND m.doc_id = $1 AND l.challan_id = $1 AND l.line_no = m.line_no
		   AND NOT m.reversal`, challanID)
}

// PlacePurchaseMoves copies a purchase bill line's manufacturer and pack onto its receipt moves.
func PlacePurchaseMoves(ctx context.Context, tx pgx.Tx, billID uuid.UUID) error {
	return placeMakers(ctx, tx, `
		UPDATE stock_moves m SET manufacturer_id = l.manufacturer_id, packing_size_id = l.packing_size_id
		  FROM purchase_bill_lines l
		 WHERE m.doc_type = 'purchase.bill' AND m.doc_id = $1 AND l.bill_id = $1 AND l.line_no = m.line_no
		   AND NOT m.reversal`, billID)
}

func placeGodownTransferMakers(ctx context.Context, tx pgx.Tx, transferID uuid.UUID) error {
	return placeMakers(ctx, tx, `
		UPDATE stock_moves m SET manufacturer_id = l.manufacturer_id, packing_size_id = l.packing_size_id
		  FROM godown_transfer_lines l
		 WHERE m.doc_type = 'inventory.godown_transfer' AND m.doc_id = $1 AND l.transfer_id = $1
		   AND (l.line_no = m.line_no OR m.line_no = 1000 + l.line_no)
		   AND NOT m.reversal`, transferID)
}

// PlaceNoteMoves copies the dispatched stock move's manufacturer and pack onto a return.
// A challan-billed invoice line uses the challan move; a direct line uses the invoice move.
func PlaceNoteMoves(ctx context.Context, tx pgx.Tx, noteID uuid.UUID) error {
	return placeMakers(ctx, tx, `
		UPDATE stock_moves m SET manufacturer_id = src.manufacturer_id, packing_size_id = src.packing_size_id
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  LEFT JOIN sales_invoices inv ON d.kind = 'credit_note' AND inv.id = d.invoice_id
		  LEFT JOIN sales_invoice_lines il ON d.kind = 'credit_note' AND il.invoice_id = d.invoice_id AND il.line_no = l.doc_line_no
		  JOIN stock_moves src ON NOT src.reversal
		   AND ((d.kind = 'credit_note' AND il.challan_line_no IS NOT NULL AND src.doc_type = 'sales.delivery_challan'
		         AND src.doc_id = inv.challan_id AND src.line_no = il.challan_line_no)
		     OR (d.kind = 'credit_note' AND il.challan_line_no IS NULL AND src.doc_type = 'sales.invoice'
		         AND src.doc_id = d.invoice_id AND src.line_no = l.doc_line_no)
		     OR (d.kind = 'debit_note' AND src.doc_type = 'purchase.bill' AND src.doc_id = d.bill_id AND src.line_no = l.doc_line_no))
		 WHERE m.doc_id = $1 AND d.id = $1 AND l.line_no = m.line_no AND NOT m.reversal
		   AND m.doc_type IN ('sales.credit_note', 'purchase.debit_note')`, noteID)
}

func placeMakers(ctx context.Context, tx pgx.Tx, q string, args ...any) error {
	ready, err := makerReady(ctx, tx)
	if err != nil || !ready {
		return err
	}
	_, err = tx.Exec(ctx, q, args...)
	return err
}

// NoteMakersShort refuses a return that would take more of a manufacturer and pack than is on hand
// on the note date, or that a later move of that same stock has already used.
func NoteMakersShort(ctx context.Context, tx pgx.Tx, noteID, branch uuid.UUID, on time.Time) error {
	ready, err := makerReady(ctx, tx)
	if err != nil || !ready {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT m.item_id, (m.qty * 1000)::bigint, m.godown_id, m.manufacturer_id, m.packing_size_id
		  FROM stock_moves m
		 WHERE m.doc_id = $1 AND NOT m.reversal AND m.qty > 0
		   AND m.doc_type IN ('sales.credit_note', 'purchase.debit_note')
		UNION ALL
		SELECT l.item_id, (l.quantity * 1000)::bigint, src.godown_id, src.manufacturer_id, src.packing_size_id
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  JOIN stock_moves src ON src.doc_type = 'purchase.bill' AND src.doc_id = d.bill_id
		   AND src.line_no = l.doc_line_no AND NOT src.reversal
		 WHERE d.id = $1 AND d.kind = 'debit_note' AND d.reason = 'return' AND l.item_id IS NOT NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM stock_moves m
		      WHERE m.doc_type = 'purchase.debit_note' AND m.doc_id = d.id AND NOT m.reversal)`, noteID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type need struct {
		item          uuid.UUID
		qty           int64
		godown, maker *uuid.UUID
		pack          *uuid.UUID
	}
	grouped := map[string]need{}
	for rows.Next() {
		var n need
		var godown *uuid.UUID
		if err := rows.Scan(&n.item, &n.qty, &godown, &n.maker, &n.pack); err != nil {
			return err
		}
		n.godown = godown
		k := n.item.String()
		if godown != nil {
			k += godown.String()
		}
		if n.maker != nil {
			k += n.maker.String()
		}
		if n.pack != nil {
			k += n.pack.String()
		}
		g := grouped[k]
		g.item, g.godown, g.maker, g.pack = n.item, godown, n.maker, n.pack
		g.qty += n.qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range grouped {
		msg, err := MakerShort(ctx, tx, branch, n.item, n.godown, n.maker, n.pack, n.qty, on)
		if err != nil {
			return err
		}
		if msg != "" {
			return MakerError{Msg: msg}
		}
	}
	return nil
}

// MakerError is a refused manufacturer and pack quantity.
type MakerError struct{ Msg string }

func (e MakerError) Error() string { return e.Msg }

// stampMakers writes the manufacturer and pack onto the moves before they are inserted, so the
// pack bucket follows that identity from the first row. A reversal copies the original move.
func stampMakers(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID, moves []Move, reversal bool) error {
	ready, err := makerReady(ctx, tx)
	if err != nil || !ready || len(moves) == 0 {
		return err
	}
	type key struct {
		branch uuid.UUID
		item   uuid.UUID
		line   int
	}
	found := map[key][2]*uuid.UUID{}
	var rows pgx.Rows
	if reversal {
		rows, err = tx.Query(ctx, `
			SELECT branch_id, item_id, line_no, manufacturer_id, packing_size_id
			  FROM stock_moves WHERE doc_type = $1 AND doc_id = $2 AND NOT reversal`, docType, docID)
	} else {
		q, ok := makerLineQuery(docType)
		if !ok {
			return nil
		}
		rows, err = tx.Query(ctx, q, docID)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var branch, item uuid.UUID
		var line int
		var maker, pack *uuid.UUID
		if err := rows.Scan(&branch, &item, &line, &maker, &pack); err != nil {
			return err
		}
		found[key{branch, item, line}] = [2]*uuid.UUID{maker, pack}
		if docType == DocGodown && !reversal {
			found[key{branch, item, 1000 + line}] = [2]*uuid.UUID{maker, pack}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range moves {
		id, ok := found[key{moves[i].Branch, moves[i].Item, moves[i].LineNo}]
		if !ok {
			continue
		}
		moves[i].Maker, moves[i].Pack = id[0], id[1]
	}
	return nil
}

func makerLineQuery(docType string) (string, bool) {
	switch docType {
	case DocSales:
		return `SELECT i.branch_id, l.item_id, l.line_no, l.manufacturer_id, l.packing_size_id
			FROM sales_invoices i JOIN sales_invoice_lines l ON l.invoice_id = i.id
			WHERE i.id = $1 AND l.item_id IS NOT NULL`, true
	case DocPurchase:
		return `SELECT b.branch_id, l.item_id, l.line_no, l.manufacturer_id, l.packing_size_id
			FROM purchase_bills b JOIN purchase_bill_lines l ON l.bill_id = b.id
			WHERE b.id = $1 AND l.item_id IS NOT NULL`, true
	case DocChallan:
		return `SELECT d.branch_id, l.item_id, l.line_no, l.manufacturer_id, l.packing_size_id
			FROM delivery_challans d JOIN delivery_challan_lines l ON l.challan_id = d.id
			WHERE d.id = $1 AND l.item_id IS NOT NULL`, true
	case DocAdjustment, DocTransfer:
		return `SELECT d.branch_id, l.item_id, l.line_no, l.manufacturer_id, l.packing_size_id
			FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.id = $1
			UNION ALL
			SELECT d.to_branch_id, l.item_id, l.line_no, l.manufacturer_id, l.packing_size_id
			FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
			WHERE d.id = $1 AND d.to_branch_id IS NOT NULL`, true
	case DocGodown:
		return `SELECT d.branch_id, l.item_id, l.line_no, l.manufacturer_id, l.packing_size_id
			FROM godown_transfers d JOIN godown_transfer_lines l ON l.transfer_id = d.id
			WHERE d.id = $1`, true
	case DocCreditNote, DocDebitNote:
		return `SELECT d.branch_id, l.item_id, l.line_no, src.manufacturer_id, src.packing_size_id
			FROM notes d
			JOIN note_lines l ON l.note_id = d.id
			LEFT JOIN sales_invoices inv ON d.kind = 'credit_note' AND inv.id = d.invoice_id
			LEFT JOIN sales_invoice_lines il ON d.kind = 'credit_note' AND il.invoice_id = d.invoice_id AND il.line_no = l.doc_line_no
			JOIN stock_moves src ON NOT src.reversal
			 AND ((d.kind = 'credit_note' AND il.challan_line_no IS NOT NULL AND src.doc_type = 'sales.delivery_challan'
			       AND src.doc_id = inv.challan_id AND src.line_no = il.challan_line_no)
			   OR (d.kind = 'credit_note' AND (il.challan_line_no IS NULL OR il.invoice_id IS NULL) AND src.doc_type = 'sales.invoice'
			       AND src.doc_id = d.invoice_id AND src.line_no = l.doc_line_no)
			   OR (d.kind = 'debit_note' AND src.doc_type = 'purchase.bill' AND src.doc_id = d.bill_id AND src.line_no = l.doc_line_no))
			WHERE d.id = $1 AND l.item_id IS NOT NULL`, true
	}
	return "", false
}

// copyReversalMakers puts the original move's manufacturer and pack on the reversal.
// An unnamed original stays unnamed.
func copyReversalMakers(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) error {
	ready, err := makerReady(ctx, tx)
	if err != nil || !ready {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE stock_moves r SET manufacturer_id = o.manufacturer_id, packing_size_id = o.packing_size_id
		  FROM stock_moves o
		 WHERE r.doc_type = $1 AND r.doc_id = $2 AND r.reversal
		   AND o.doc_type = r.doc_type AND o.doc_id = r.doc_id AND NOT o.reversal
		   AND o.line_no = r.line_no AND o.item_id = r.item_id AND o.branch_id = r.branch_id`, docType, docID)
	return err
}
