package manufacturing

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

func hideItem(it *itemRef) { it.Rate = "" }

func hideBOM(x *bomRow) {
	hideItem(&x.Item)
	x.Overhead = ""
}

func hideBOMLine(l *bomLine) { hideItem(&l.Item) }

func hideBOMOption(b *bomOption) {
	hideItem(&b.Item)
	b.Overhead = ""
	for i := range b.Lines {
		hideBOMLine(&b.Lines[i])
	}
}

func hideOrder(x *order) {
	hideItem(&x.Item)
	x.Overhead = ""
	x.MaterialCost = ""
	x.TotalCost = ""
	x.Byproducts = ""
}

func hideOrderLine(l *orderLine) {
	hideItem(&l.Item)
	l.Value = ""
}

func hideOutput(l *outputLine) {
	hideItem(&l.Item)
	l.Rate = ""
	l.Value = ""
}

func hideItems(items []itemRef) {
	for i := range items {
		hideItem(&items[i])
	}
}

// keepBOMOverhead stops a caller without the cost right from clearing or rewriting overhead.
func keepBOMOverhead(q *req, tx pgx.Tx, id uuid.UUID, p *parsedBOM) error {
	if q.seesCost() {
		return nil
	}
	var stored int64
	if err := tx.QueryRow(q.ctx, `SELECT (overhead * 100)::bigint FROM boms WHERE id = $1`, id).Scan(&stored); err != nil {
		return err
	}
	p.overhead = stored
	return nil
}

// keepOrderCosts fills overhead and by-product rates the form could not show.
func keepOrderCosts(q *req, tx pgx.Tx, orderID *uuid.UUID, p *parsedOrder) error {
	if q.seesCost() {
		return nil
	}
	if orderID != nil {
		var stored int64
		if err := tx.QueryRow(q.ctx, `SELECT (overhead * 100)::bigint FROM production_orders WHERE id = $1`, *orderID).Scan(&stored); err != nil {
			return err
		}
		p.overhead, p.overheadGiven = stored, true
	} else if p.bom == nil {
		p.overhead = 0
	}
	stored := map[uuid.UUID]int64{}
	if orderID != nil {
		rows, err := tx.Query(q.ctx, `SELECT item_id, (rate * 100)::bigint FROM production_order_outputs WHERE order_id = $1`, *orderID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var rate int64
			if err := rows.Scan(&id, &rate); err != nil {
				return err
			}
			stored[id] = rate
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	for i := range p.outputs {
		if rate, ok := stored[p.outputs[i].item]; ok {
			p.outputs[i].rate = rate
			continue
		}
		var text string
		if err := tx.QueryRow(q.ctx, `SELECT `+itemRate+` FROM items i WHERE i.id = $1`, p.outputs[i].item).Scan(&text); err != nil {
			return err
		}
		rate, err := tax.ParseFixed(text, tax.ScaleMoney)
		if err != nil {
			return err
		}
		p.outputs[i].rate = rate
	}
	return nil
}
