package stock

import "fmt"

// Reorder levels. An item has one reorder level, and a branch may override it in
// item_branch_levels. The level that applies at a branch is its override, else the item's own
// level; 0 means stock is not watched there. An item is low when, at some branch in view, what is
// on hand is at or below the level that applies there.

// ViewBranches is a SQL expression for the active branches of the company in the transaction,
// limited to the branches the transaction may see (app.branch_ids), as a uuid[].
const ViewBranches = `(SELECT COALESCE(array_agg(vb.id), '{}') FROM branches vb
	 WHERE vb.is_active
	   AND vb.company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])
	   AND (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
	        OR vb.id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[])))`

// LowBranches returns a SQL expression for the branches, among branches (a uuid[] expression),
// where the item is at or below the reorder level that applies there. item and level are SQL
// expressions for the item's id and its own reorder level; onHand is a SQL expression for what is
// on hand at the branch named lb.id, NULL where the item has never moved there.
func LowBranches(item, level, branches, onHand string) string {
	return fmt.Sprintf(`ARRAY(SELECT lb.id FROM unnest(%[3]s) AS lb(id)
	   LEFT JOIN item_branch_levels lbl ON lbl.item_id = %[1]s AND lbl.branch_id = lb.id
	  WHERE %[5]s > 0 AND COALESCE(%[4]s, 0) <= %[5]s)`, item, level, branches, onHand, Applies("lbl.reorder_level", level, onHand))
}

// Applies is the SQL expression for the reorder level that applies at a branch, given the
// branch's override, the item's level and what is on hand there (NULL: never moved there).
func Applies(override, level, onHand string) string {
	return fmt.Sprintf(`COALESCE(%s, CASE WHEN %s IS NOT NULL THEN %s ELSE 0 END)`, override, onHand, level)
}

// OnHandAt is the onHand expression for LowBranches that sums the stock ledger, for the item.
func OnHandAt(item string) string {
	return fmt.Sprintf(`(SELECT sum(lm.qty) FROM stock_moves lm WHERE lm.item_id = %s AND lm.branch_id = lb.id)`, item)
}
