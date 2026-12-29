package cnf

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// The two stocks of a principal's product in a godown, from the vouchers themselves (nothing is kept
// as a running total, so the vouchers and the stock can never disagree):
//
//	book     = receipts - lifting certificates + book excess - book shortage
//	physical = receipts - packing slips        + physical excess - physical shortage
//
// physical - book is therefore the sum over gate passes of (lifting certificates - packing slips) plus
// the adjustments of one side not matched on the other: the reconciliation shows each part.

// balanceUpTo is the balance query, every godown, principal and product; with upto (a placeholder like
// "$2") it counts only vouchers dated on or before that day.
func balanceUpTo(upto string) string {
	c := func(col string) string {
		if upto == "" {
			return ""
		}
		return fmt.Sprintf(" AND %s <= %s", col, upto)
	}
	return `SELECT g.company_id, g.branch_id, x.godown_id, x.principal_id, x.product_id,
		sum(x.book)::numeric(16,3) AS book, sum(x.physical)::numeric(16,3) AS physical, sum(x.received)::numeric(16,3) AS received, sum(x.lifted)::numeric(16,3) AS lifted, sum(x.packed)::numeric(16,3) AS packed,
		sum(x.book_adj)::numeric(16,3) AS book_adj, sum(x.phys_adj)::numeric(16,3) AS phys_adj,
		sum(x.rbags) AS received_bags, sum(x.lbags) AS lifted_bags, sum(x.pbags) AS packed_bags
	  FROM (
		SELECT godown_id, principal_id, product_id, quantity AS book, quantity AS physical, quantity AS received, 0::numeric AS lifted, 0::numeric AS packed,
		       0::numeric AS book_adj, 0::numeric AS phys_adj, COALESCE(bags, 0) AS rbags, 0 AS lbags, 0 AS pbags
		  FROM cnf_receipts WHERE cancelled_at IS NULL` + c("receipt_date") + `
		UNION ALL
		SELECT gp.godown_id, o.principal_id, o.product_id, -l.quantity, 0, 0, l.quantity, 0, 0, 0, 0, COALESCE(l.bags, 0), 0
		  FROM cnf_liftings l JOIN cnf_gate_passes gp ON gp.id = l.gate_pass_id JOIN cnf_orders o ON o.id = gp.order_id
		 WHERE l.cancelled_at IS NULL` + c("l.lc_date") + `
		UNION ALL
		SELECT gp.godown_id, o.principal_id, o.product_id, 0, -p.quantity, 0, 0, p.quantity, 0, 0, 0, 0, COALESCE(p.bags, 0)
		  FROM cnf_packing_slips p JOIN cnf_gate_passes gp ON gp.id = p.gate_pass_id JOIN cnf_orders o ON o.id = gp.order_id
		 WHERE p.cancelled_at IS NULL` + c("p.ps_date") + `
		UNION ALL
		SELECT godown_id, principal_id, product_id,
		       CASE WHEN side = 'book' THEN CASE kind WHEN 'excess' THEN quantity ELSE -quantity END ELSE 0 END,
		       CASE WHEN side = 'physical' THEN CASE kind WHEN 'excess' THEN quantity ELSE -quantity END ELSE 0 END,
		       0, 0, 0,
		       CASE WHEN side = 'book' THEN CASE kind WHEN 'excess' THEN quantity ELSE -quantity END ELSE 0 END,
		       CASE WHEN side = 'physical' THEN CASE kind WHEN 'excess' THEN quantity ELSE -quantity END ELSE 0 END,
		       0, 0, 0
		  FROM cnf_adjustments WHERE cancelled_at IS NULL` + c("adj_date") + `
	  ) x JOIN cnf_godowns g ON g.id = x.godown_id
	 GROUP BY g.company_id, g.branch_id, x.godown_id, x.principal_id, x.product_id`
}

var balanceSQL = balanceUpTo("")

// lockStock makes changes to one principal's product in one godown run one after the other, so two
// trucks cannot both take the last of the stock.
func lockStock(q *req, tx pgx.Tx, godown, product uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('cnf-stock:' || $1::text || ':' || $2::text, 0))`, godown, product)
	return err
}

// stockNow is today's book and physical stock (in thousandths of a tonne) of a product in a godown.
func stockNow(q *req, tx pgx.Tx, godown, product uuid.UUID) (book, physical int64, err error) {
	err = tx.QueryRow(q.ctx, `SELECT COALESCE((sum(book) * 1000)::bigint, 0), COALESCE((sum(physical) * 1000)::bigint, 0)
		FROM (`+balanceSQL+`) s WHERE s.godown_id = $1 AND s.product_id = $2`, godown, product).Scan(&book, &physical)
	return
}

// gpDone is what a gate pass has had so far (thousandths of a tonne): lifting certificates and
// packing slips, cancelled ones left out.
func gpDone(q *req, tx pgx.Tx, gp uuid.UUID) (lifted, packed int64, err error) {
	err = tx.QueryRow(q.ctx, `SELECT
		COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM cnf_liftings WHERE gate_pass_id = $1 AND cancelled_at IS NULL), 0),
		COALESCE((SELECT (sum(quantity) * 1000)::bigint FROM cnf_packing_slips WHERE gate_pass_id = $1 AND cancelled_at IS NULL), 0)`, gp).Scan(&lifted, &packed)
	return
}

// orderUsed is the quantity of an order its gate passes hold: an open or done gate pass its full
// quantity, one closed short what was lifted on it. The rest is the order's balance.
func orderUsed(q *req, tx pgx.Tx, order uuid.UUID) (int64, error) {
	var v int64
	err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(CASE WHEN gp.status = 'short'
		THEN (SELECT COALESCE(sum(quantity), 0) FROM cnf_liftings WHERE gate_pass_id = gp.id AND cancelled_at IS NULL)
		ELSE gp.quantity END) * 1000)::bigint, 0)
		FROM cnf_gate_passes gp WHERE gp.order_id = $1 AND gp.status <> 'cancelled'`, order).Scan(&v)
	return v, err
}

// mustQty reads a numeric(…,3) the database gave as text, in thousandths of a tonne.
func mustQty(s string) int64 {
	v, _ := tax.ParseFixed(s, tax.ScaleQty)
	return v
}
