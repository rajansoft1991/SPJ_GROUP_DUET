package stock

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// MakerShort refuses an outward quantity that this manufacturer and pack do not hold.
// A line with no manufacturer checks only stock that is still unnamed.
func MakerShort(ctx context.Context, tx pgx.Tx, branch, item uuid.UUID, godown, maker, pack *uuid.UUID, qty int64) (string, error) {
	ready, err := makerReady(ctx, tx)
	if err != nil || !ready {
		return "", err
	}
	var have int64
	if err := tx.QueryRow(ctx, `
		SELECT (COALESCE(sum(qty), 0) * 1000)::bigint FROM stock_moves
		 WHERE branch_id = $1 AND item_id = $2
		   AND manufacturer_id IS NOT DISTINCT FROM $3
		   AND packing_size_id IS NOT DISTINCT FROM $4
		   AND ($5::uuid IS NULL OR godown_id = $5)`,
		branch, item, maker, pack, godown).Scan(&have); err != nil {
		return "", err
	}
	if have < qty {
		return "This manufacturer and pack do not hold that quantity.", nil
	}
	return "", nil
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

// PlaceNoteMoves copies the source invoice or bill line's manufacturer and pack onto a return.
func PlaceNoteMoves(ctx context.Context, tx pgx.Tx, noteID uuid.UUID) error {
	return placeMakers(ctx, tx, `
		UPDATE stock_moves m SET manufacturer_id = COALESCE(s.manufacturer_id, p.manufacturer_id),
		                         packing_size_id = COALESCE(s.packing_size_id, p.packing_size_id)
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  LEFT JOIN sales_invoice_lines s ON d.kind = 'credit_note' AND s.invoice_id = d.invoice_id AND s.line_no = l.doc_line_no
		  LEFT JOIN purchase_bill_lines p ON d.kind = 'debit_note' AND p.bill_id = d.bill_id AND p.line_no = l.doc_line_no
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

// NoteMakersShort refuses a return that would take more of a manufacturer and pack than is on hand.
func NoteMakersShort(ctx context.Context, tx pgx.Tx, noteID, branch uuid.UUID) error {
	ready, err := makerReady(ctx, tx)
	if err != nil || !ready {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT l.item_id, (l.quantity * 1000)::bigint,
		       COALESCE(s.manufacturer_id, p.manufacturer_id), COALESCE(s.packing_size_id, p.packing_size_id)
		  FROM notes d
		  JOIN note_lines l ON l.note_id = d.id
		  LEFT JOIN sales_invoice_lines s ON d.kind = 'credit_note' AND s.invoice_id = d.invoice_id AND s.line_no = l.doc_line_no
		  LEFT JOIN purchase_bill_lines p ON d.kind = 'debit_note' AND p.bill_id = d.bill_id AND p.line_no = l.doc_line_no
		 WHERE d.id = $1 AND l.item_id IS NOT NULL`, noteID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type need struct {
		item        uuid.UUID
		qty         int64
		maker, pack *uuid.UUID
	}
	grouped := map[string]need{}
	for rows.Next() {
		var n need
		if err := rows.Scan(&n.item, &n.qty, &n.maker, &n.pack); err != nil {
			return err
		}
		k := n.item.String()
		if n.maker != nil {
			k += n.maker.String()
		}
		if n.pack != nil {
			k += n.pack.String()
		}
		g := grouped[k]
		g.item, g.maker, g.pack = n.item, n.maker, n.pack
		g.qty += n.qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range grouped {
		msg, err := MakerShort(ctx, tx, branch, n.item, nil, n.maker, n.pack, n.qty)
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
