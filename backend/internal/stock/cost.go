package stock

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// Weighted-average costing. stock_costs keeps, for each item at each branch, the quantity on hand
// and what it cost. Goods coming in add their value; goods going out leave at value ÷ quantity,
// worked out at the moment they leave. The position row is locked while a document is approved
// or cancelled, so two approvals at once cannot both take the same average.
//
// The value of every move is stored on it, so the stock's value on any date is the sum of the
// moves up to that date, and it always equals Stock in hand in the accounts.

// how says where a move's value comes from.
type how int

const (
	howFixed    how = iota // the document gives the value
	howAtCost              // the average cost: goods leaving, or added with no value of their own
	howPairIn              // the value of the move just before it (the receiving end of a transfer)
	howReturnIn            // goods a customer returned, at the cost their invoice took them out at
	howMadeIn              // goods made: what the moves before it took out, plus the move's own value (overhead)
)

// The same, written into queries.
const (
	fixed    = "0"
	atCost   = "1"
	returnIn = "3"
	madeIn   = "4"
)

// Move is one stock move with its value: quantity in thousandths of the unit, value in paise,
// both positive for goods coming in and negative for goods going out.
type Move struct {
	Company, Branch, Item uuid.UUID
	Date                  time.Time
	DocNo                 string
	LineNo                int
	Qty                   int64
	Narration             string
	Value                 int64
	how                   how
	refQty, refValue      int64 // howReturnIn: the invoice's quantity and cost for the line
}

// collect reads moves from a query returning: company, branch, item, date, document number, line,
// quantity (thousandths), narration, how, value (paise), reference quantity and reference value.
func collect(ctx context.Context, tx pgx.Tx, q string, args ...any) ([]Move, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Move, error) {
		var m Move
		var h int
		err := r.Scan(&m.Company, &m.Branch, &m.Item, &m.Date, &m.DocNo, &m.LineNo, &m.Qty, &m.Narration, &h, &m.Value, &m.refQty, &m.refValue)
		m.how = how(h)
		return m, err
	})
}

// reverse writes the opposite of a document's moves, at exactly the values first written.
func reverse(ctx context.Context, tx pgx.Tx, docType string, docID, userID uuid.UUID) error {
	rows, err := tx.Query(ctx, `
		SELECT company_id, branch_id, item_id, move_date, doc_no, line_no, -(qty * 1000)::bigint, narration,
		       `+fixed+`, -(COALESCE(value, 0) * 100)::bigint, 0::bigint, 0::bigint
		  FROM stock_moves WHERE doc_type = $1 AND doc_id = $2 AND NOT reversal ORDER BY seq`, docType, docID)
	if err != nil {
		return err
	}
	moves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Move, error) {
		var m Move
		var h int
		err := r.Scan(&m.Company, &m.Branch, &m.Item, &m.Date, &m.DocNo, &m.LineNo, &m.Qty, &m.Narration, &h, &m.Value, &m.refQty, &m.refValue)
		return m, err
	})
	if err != nil {
		return err
	}
	_, err = writeMoves(ctx, tx, docType, docID, userID, moves, true)
	return err
}

func write(ctx context.Context, tx pgx.Tx, docType string, docID, userID uuid.UUID, moves []Move) ([]Move, error) {
	return writeMoves(ctx, tx, docType, docID, userID, moves, false)
}

// position is the stock of one item at one branch, and what it cost.
type position struct {
	qty, value int64 // thousandths, paise
	last       int64 // average cost per unit when stock was last above zero, paise
	price      int64 // the item's purchase price, for stock that never had a cost
}

type posKey struct{ branch, item uuid.UUID }

// unitCost is the cost of one unit taken now: the average while there is stock, else the last
// average, else the item's purchase price.
func (p *position) unitCost() int64 {
	if p.qty > 0 {
		return tax.MulDiv(p.value, 1000, 1, p.qty)
	}
	if p.last > 0 {
		return p.last
	}
	return p.price
}

// outCost is the cost of q thousandths leaving. Taking all the stock takes all its value, so
// nothing is left over when the stock reaches zero.
func (p *position) outCost(q int64) int64 {
	if p.qty > 0 {
		if q >= p.qty {
			return p.value + tax.MulDiv(q-p.qty, p.unitCost(), 1, 1000)
		}
		return tax.MulDiv(q, p.value, 1, p.qty)
	}
	return tax.MulDiv(q, p.unitCost(), 1, 1000)
}

func (p *position) apply(qty, value int64) {
	p.qty += qty
	p.value += value
	if p.qty > 0 && p.value > 0 {
		p.last = tax.MulDiv(p.value, 1000, 1, p.qty)
	}
}

// value works out the value of each move in order against the positions, which it updates.
func value(moves []Move, pos map[posKey]*position) []Move {
	out := moves[:0:0]
	var prev, sum int64
	for _, m := range moves {
		p := pos[posKey{m.Branch, m.Item}]
		switch m.how {
		case howAtCost:
			if m.Qty < 0 {
				m.Value = -p.outCost(-m.Qty)
			} else {
				m.Value = tax.MulDiv(m.Qty, p.unitCost(), 1, 1000)
			}
		case howPairIn:
			m.Value = -prev
		case howMadeIn:
			m.Value += -sum
		case howReturnIn:
			if m.refQty > 0 {
				m.Value = tax.MulDiv(m.Qty, m.refValue, 1, m.refQty)
			} else {
				m.Value = tax.MulDiv(m.Qty, p.unitCost(), 1, 1000)
			}
		}
		prev = m.Value
		sum += m.Value
		if m.Qty == 0 && m.Value == 0 {
			continue
		}
		p.apply(m.Qty, m.Value)
		out = append(out, m)
	}
	return out
}

func keysOf(moves []Move) []posKey {
	seen := map[posKey]bool{}
	var keys []posKey
	for _, m := range moves {
		k := posKey{m.Branch, m.Item}
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].branch != keys[j].branch {
			return keys[i].branch.String() < keys[j].branch.String()
		}
		return keys[i].item.String() < keys[j].item.String()
	})
	return keys
}

// lockPositions reads and locks the positions the moves touch, adding missing ones at zero.
func lockPositions(ctx context.Context, tx pgx.Tx, company uuid.UUID, keys []posKey) (map[posKey]*position, error) {
	branches := make([]uuid.UUID, len(keys))
	items := make([]uuid.UUID, len(keys))
	for i, k := range keys {
		branches[i], items[i] = k.branch, k.item
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_costs (company_id, branch_id, item_id)
		SELECT $1, t.b, t.i FROM unnest($2::uuid[], $3::uuid[]) AS t(b, i)
		ON CONFLICT DO NOTHING`, company, branches, items); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT c.branch_id, c.item_id, (c.qty * 1000)::bigint, (c.value * 100)::bigint, (c.last_rate * 100)::bigint,
		       (COALESCE(i.purchase_price, 0) * 100)::bigint
		  FROM stock_costs c
		  JOIN unnest($2::uuid[], $3::uuid[]) AS t(b, i) ON c.branch_id = t.b AND c.item_id = t.i
		  JOIN items i ON i.id = c.item_id
		 WHERE c.company_id = $1
		 ORDER BY c.branch_id, c.item_id
		   FOR UPDATE OF c`, company, branches, items)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pos := map[posKey]*position{}
	for rows.Next() {
		var k posKey
		p := &position{}
		if err := rows.Scan(&k.branch, &k.item, &p.qty, &p.value, &p.last, &p.price); err != nil {
			return nil, err
		}
		pos[k] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(pos) != len(keys) {
		return nil, fmt.Errorf("stock: %d of %d stock positions found", len(pos), len(keys))
	}
	return pos, nil
}

// rateOf is the cost per unit of a move, for showing.
func rateOf(m Move) int64 {
	if m.Qty == 0 {
		return 0
	}
	return tax.MulDiv(abs(m.Value), 1000, 1, abs(m.Qty))
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// writeMoves values the moves, adds them to the stock ledger and saves the positions.
func writeMoves(ctx context.Context, tx pgx.Tx, docType string, docID, userID uuid.UUID, moves []Move, reversal bool) ([]Move, error) {
	if len(moves) == 0 {
		return nil, nil
	}
	company := moves[0].Company
	keys := keysOf(moves)
	pos, err := lockPositions(ctx, tx, company, keys)
	if err != nil {
		return nil, err
	}
	moves = value(moves, pos)
	b := &pgx.Batch{}
	for _, m := range moves {
		b.Queue(`
			INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no,
			                         qty, rate, value, narration, reversal, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::bigint / 1000.0, $10::bigint / 100.0, $11::bigint / 100.0, $12, $13, $14)`,
			m.Company, m.Branch, m.Item, m.Date, docType, docID, m.DocNo, m.LineNo, m.Qty, rateOf(m), m.Value, m.Narration, reversal, userID)
	}
	for _, k := range keys {
		p := pos[k]
		b.Queue(`
			UPDATE stock_costs SET qty = $4::bigint / 1000.0, value = $5::bigint / 100.0, last_rate = $6::bigint / 100.0, updated_at = now()
			 WHERE company_id = $1 AND branch_id = $2 AND item_id = $3`, company, k.branch, k.item, p.qty, p.value, p.last)
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return nil, err
	}
	return moves, nil
}

// priceLines writes the cost the stock left at back to the lines of an adjustment or transfer,
// so the accounts post the same value. Lines whose value the document gave are left alone.
func priceLines(ctx context.Context, tx pgx.Tx, docID uuid.UUID, moves []Move) error {
	b := &pgx.Batch{}
	for _, m := range moves {
		if m.how == howFixed || m.Qty == 0 {
			continue
		}
		b.Queue(`UPDATE stock_doc_lines SET rate = $3::bigint / 100.0, value = $4::bigint / 100.0 WHERE doc_id = $1 AND line_no = $2`,
			docID, m.LineNo, rateOf(m), m.Value)
	}
	if b.Len() == 0 {
		return nil
	}
	return tx.SendBatch(ctx, b).Close()
}
