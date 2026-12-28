package stock

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// LooseSaleHold refuses a sale of a product whose Allow Loose Sale is off, unless the lines are
// whole packs and the branch has those packs. A missing bucket means the stock is still loose. A
// product without a pack size is not held.
func LooseSaleHold(ctx context.Context, tx pgx.Tx, company, branch, invoice uuid.UUID) (string, error) {
	return looseHold(ctx, tx, `
		SELECT i.id, i.name, trim_scale(l.quantity)::text, p.allow_loose_sale,
		       trim_scale(COALESCE(s.quantity, 0))::text,
		       trim_scale(COALESCE((SELECT sum(b.packed_packs) FROM pack_buckets b
		         WHERE b.company_id = l.company_id AND b.branch_id = $2 AND b.item_id = i.id), 0))::text
		  FROM sales_invoice_lines l
		  JOIN items i ON i.id = l.item_id
		  LEFT JOIN products p ON p.id = i.product_id
		  LEFT JOIN packing_sizes s ON s.id = p.packing_size_id
		 WHERE l.invoice_id = $1 AND i.company_id = $3`, invoice, branch, company)
}

// LooseSaleHoldPOS is the same rule for a counter sale.
func LooseSaleHoldPOS(ctx context.Context, tx pgx.Tx, company, branch, sale uuid.UUID) (string, error) {
	return looseHold(ctx, tx, `
		SELECT i.id, i.name, trim_scale(l.quantity)::text, p.allow_loose_sale,
		       trim_scale(COALESCE(s.quantity, 0))::text,
		       trim_scale(COALESCE((SELECT sum(b.packed_packs) FROM pack_buckets b
		         WHERE b.company_id = l.company_id AND b.branch_id = $2 AND b.item_id = i.id), 0))::text
		  FROM pos_sale_lines l
		  JOIN items i ON i.id = l.item_id
		  LEFT JOIN products p ON p.id = i.product_id
		  LEFT JOIN packing_sizes s ON s.id = p.packing_size_id
		 WHERE l.sale_id = $1 AND i.company_id = $3`, sale, branch, company)
}

func looseHold(ctx context.Context, tx pgx.Tx, query string, doc, branch, company uuid.UUID) (string, error) {
	rows, err := tx.Query(ctx, query, doc, branch, company)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	need := map[uuid.UUID]int64{}
	have := map[uuid.UUID]int64{}
	names := map[uuid.UUID]string{}
	for rows.Next() {
		var item uuid.UUID
		var name, qty, size, packed string
		var allow *bool
		if err := rows.Scan(&item, &name, &qty, &allow, &size, &packed); err != nil {
			return "", err
		}
		// A product with no pack size has no packs to keep whole, so Allow Loose Sale does not
		// apply to it; a new product starts at No (Duet D2, approved default) and still sells.
		if allow == nil || *allow || size == "0" {
			continue
		}
		qn, err1 := tax.ParseFixed(qty, tax.ScaleQty)
		sn, err2 := tax.ParseFixed(size, tax.ScaleQty)
		pn, err3 := tax.ParseFixed(packed, tax.ScaleQty)
		if err1 != nil || err2 != nil || err3 != nil || sn <= 0 || qn%sn != 0 {
			return name + " can be sold only as whole packs while Allow Loose Sale is off.", nil
		}
		need[item] += qn / sn
		have[item] = pn
		names[item] = name
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	for item, packs := range need {
		if packs > have[item] {
			return names[item] + " can be sold only as whole packs while Allow Loose Sale is off.", nil
		}
	}
	return "", nil
}
