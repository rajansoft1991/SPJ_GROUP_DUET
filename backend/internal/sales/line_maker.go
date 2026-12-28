package sales

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Duet D2.4 (Rajan, 27 Dec 2026): a voucher line may name the approved manufacturer and pack it
// was picked with; a product with Manufacturer Required needs one. The rule itself is the
// database's d24_line_maker_problem (migration 00100); this asks it, so a wrong line gets a
// field error and not a database error.

// lineMakerProblem is what is wrong with one line's item, manufacturer and pack, or "".
func lineMakerProblem(ctx context.Context, tx pgx.Tx, item, maker, pack *uuid.UUID) (string, error) {
	var problem *string
	if err := tx.QueryRow(ctx, `SELECT d24_line_maker_problem($1, $2, $3)`, item, maker, pack).Scan(&problem); err != nil {
		return "", err
	}
	if problem == nil {
		return "", nil
	}
	return *problem, nil
}

// firstLineMakerProblem names the first saved line of a voucher that the rule refuses, for the
// approval check (a draft made from an order or an older draft may lack a required manufacturer).
func firstLineMakerProblem(ctx context.Context, tx pgx.Tx, table, key string, id uuid.UUID) (int, string, error) {
	var line int
	var problem string
	err := tx.QueryRow(ctx, fmt.Sprintf(`
		SELECT line_no, d24_line_maker_problem(item_id, manufacturer_id, packing_size_id) FROM %s
		 WHERE %s = $1 AND d24_line_maker_problem(item_id, manufacturer_id, packing_size_id) IS NOT NULL
		 ORDER BY line_no LIMIT 1`, table, key), id).Scan(&line, &problem)
	if err == pgx.ErrNoRows {
		return 0, "", nil
	}
	return line, problem, err
}

// firstSalesLineProblem is firstLineMakerProblem for a sales invoice: a line that bills a challan
// line dispatched with a manufacturer and pack keeps that pair even if it is no longer active
// (d24_sales_line_problem, migration 00100).
func firstSalesLineProblem(ctx context.Context, tx pgx.Tx, invoice uuid.UUID) (int, string, error) {
	var line int
	var problem string
	err := tx.QueryRow(ctx, `
		SELECT line_no, d24_sales_line_problem(invoice_id, challan_line_no, item_id, manufacturer_id, packing_size_id)
		  FROM sales_invoice_lines
		 WHERE invoice_id = $1 AND d24_sales_line_problem(invoice_id, challan_line_no, item_id, manufacturer_id, packing_size_id) IS NOT NULL
		 ORDER BY line_no LIMIT 1`, invoice).Scan(&line, &problem)
	if err == pgx.ErrNoRows {
		return 0, "", nil
	}
	return line, problem, err
}
