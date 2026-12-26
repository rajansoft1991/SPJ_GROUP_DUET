package admin

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/codes"
)

// VoucherFinding is one stored number whose rewrite would collide or cannot be issued.
// The check only reads. Issued numbers, branch codes and migration 00081 stay unchanged.
type VoucherFinding struct {
	Company string `json:"company"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Problem string `json:"problem"`
}

// ErrAmbiguousCompany means the company code is used in more than one group.
var ErrAmbiguousCompany = fmt.Errorf("company code is used in more than one group; pass the group code or the company id")

// VoucherPreflight reads every stored voucher number of one company and reports rewrite
// collisions across the voucher types that migration 00081 rewrites. It writes nothing.
// Identify the company by its id, or by group code plus company code. A company code alone
// is refused when more than one group uses it.
func VoucherPreflight(ctx context.Context, pool *pgxpool.Pool, groupCode, company string) ([]VoucherFinding, error) {
	var id uuid.UUID
	var code string
	var stored []string
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		if parsed, err := uuid.Parse(company); err == nil {
			if err := tx.QueryRow(ctx, `SELECT id, code FROM companies WHERE id = $1`, parsed).Scan(&id, &code); err != nil {
				return fmt.Errorf("company %s: %w", company, err)
			}
		} else if groupCode == "" {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM companies WHERE code = $1`, company).Scan(&n); err != nil {
				return err
			}
			if n > 1 {
				return fmt.Errorf("%w: %s", ErrAmbiguousCompany, company)
			}
			return fmt.Errorf("pass the group code with company code %s, or the company id", company)
		} else if err := tx.QueryRow(ctx, `
			SELECT c.id, c.code FROM companies c JOIN company_groups g ON g.id = c.group_id
			 WHERE g.code = $1 AND c.code = $2`, groupCode, company).Scan(&id, &code); err != nil {
			return fmt.Errorf("company %s in group %s: %w", company, groupCode, err)
		}
		rows, err := tx.Query(ctx, `
			SELECT invoice_no FROM sales_invoices WHERE company_id = $1 AND invoice_no IS NOT NULL
			UNION SELECT bill_no FROM purchase_bills WHERE company_id = $1 AND bill_no IS NOT NULL
			UNION SELECT note_no FROM notes WHERE company_id = $1 AND note_no IS NOT NULL
			UNION SELECT payment_no FROM payments WHERE company_id = $1 AND payment_no IS NOT NULL
			UNION SELECT entry_no FROM journal_entries WHERE company_id = $1 AND entry_no IS NOT NULL
			UNION SELECT doc_no FROM stock_docs WHERE company_id = $1 AND doc_no IS NOT NULL
			UNION SELECT sale_no FROM pos_sales WHERE company_id = $1
			UNION SELECT return_no FROM pos_returns WHERE company_id = $1
			UNION SELECT session_no FROM pos_sessions WHERE company_id = $1
			UNION SELECT order_no FROM orders WHERE company_id = $1 AND order_no IS NOT NULL
			UNION SELECT receipt_no FROM goods_receipts WHERE company_id = $1 AND receipt_no IS NOT NULL
			UNION SELECT order_no FROM production_orders WHERE company_id = $1 AND order_no IS NOT NULL
			UNION SELECT run_no FROM payroll_runs WHERE company_id = $1 AND run_no IS NOT NULL`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return err
			}
			stored = append(stored, n)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	var out []VoucherFinding
	for _, issue := range codes.PreflightRewrite(stored) {
		out = append(out, VoucherFinding{Company: code, Old: issue.Old, New: issue.New, Problem: issue.Problem})
	}
	return out, nil
}
