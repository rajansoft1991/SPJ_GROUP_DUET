package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// F36 is a read-only baseline. It never updates, deletes or repairs a row.

// BaselineVariance is one exception found by the read-only check.
type BaselineVariance struct {
	ID          string
	Kind        string
	CompanyID   string
	BranchID    string
	Currency    string
	FiscalYear  string
	Detail      string
	Disposition string
	Class       string
}

// BaselineStock is on-hand quantity for one company, branch and financial year.
type BaselineStock struct {
	CompanyID  string
	BranchID   string
	FiscalYear string
	Quantity   string
}

// BaselineSeries is one numbering counter.
type BaselineSeries struct {
	CompanyID  string
	BranchID   string
	DocType    string
	FiscalYear string
	NextNo     string
}

// BaselineBalance is posted debit and credit for one company, branch, currency and financial year.
type BaselineBalance struct {
	CompanyID  string
	BranchID   string
	Currency   string
	FiscalYear string
	Debit      string
	Credit     string
}

// BaselineReport is the signed comparison for one database.
type BaselineReport struct {
	SchemaVersion int64
	Balances      []BaselineBalance
	Stock         []BaselineStock
	Series        []BaselineSeries
	Variances     []BaselineVariance
	Signature     string
}

const baselineFY = `CASE WHEN extract(month FROM %s) >= 4
	THEN to_char(%s, 'YY') || to_char(%s + interval '1 year', 'YY')
	ELSE to_char(%s - interval '1 year', 'YY') || to_char(%s, 'YY') END`

// CheckBaseline reads schema, balances, cancelled documents, duplicate numbers and source links.
// It does not change the database.
func CheckBaseline(ctx context.Context, pool *pgxpool.Pool) (*BaselineReport, error) {
	rep := &BaselineReport{}
	if err := pool.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&rep.SchemaVersion); err != nil {
		return nil, err
	}
	fy := fmt.Sprintf(baselineFY, "e.entry_date", "e.entry_date", "e.entry_date", "e.entry_date", "e.entry_date")
	rows, err := pool.Query(ctx, `
		SELECT e.company_id::text, e.branch_id::text, c.base_currency, `+fy+`,
		       coalesce(sum(l.debit), 0)::text, coalesce(sum(l.credit), 0)::text
		  FROM journal_entries e
		  JOIN companies c ON c.id = e.company_id
		  JOIN journal_lines l ON l.entry_id = e.id
		 WHERE e.status IN ('posted', 'cancelled') AND e.deleted_at IS NULL
		 GROUP BY e.company_id, e.branch_id, c.base_currency, `+fy+`
		 ORDER BY 1, 2, 3, 4`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b BaselineBalance
		if err := rows.Scan(&b.CompanyID, &b.BranchID, &b.Currency, &b.FiscalYear, &b.Debit, &b.Credit); err != nil {
			rows.Close()
			return nil, err
		}
		rep.Balances = append(rep.Balances, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	fyMove := fmt.Sprintf(baselineFY, "m.move_date", "m.move_date", "m.move_date", "m.move_date", "m.move_date")
	stockRows, err := pool.Query(ctx, `
		SELECT m.company_id::text, m.branch_id::text, `+fyMove+`, coalesce(sum(m.qty), 0)::text
		  FROM stock_moves m
		 GROUP BY m.company_id, m.branch_id, `+fyMove+`
		 ORDER BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	for stockRows.Next() {
		var s BaselineStock
		if err := stockRows.Scan(&s.CompanyID, &s.BranchID, &s.FiscalYear, &s.Quantity); err != nil {
			stockRows.Close()
			return nil, err
		}
		rep.Stock = append(rep.Stock, s)
	}
	stockRows.Close()
	if err := stockRows.Err(); err != nil {
		return nil, err
	}

	seriesRows, err := pool.Query(ctx, `
		SELECT company_id::text, branch_id::text, doc_type, fiscal_year::text, next_no::text
		  FROM number_series
		 ORDER BY 1, 2, 3, 4`)
	if err != nil {
		return nil, err
	}
	for seriesRows.Next() {
		var s BaselineSeries
		if err := seriesRows.Scan(&s.CompanyID, &s.BranchID, &s.DocType, &s.FiscalYear, &s.NextNo); err != nil {
			seriesRows.Close()
			return nil, err
		}
		rep.Series = append(rep.Series, s)
	}
	seriesRows.Close()
	if err := seriesRows.Err(); err != nil {
		return nil, err
	}

	if err := collectVariances(ctx, pool, rep); err != nil {
		return nil, err
	}
	rep.Signature = signBaseline(rep)
	return rep, nil
}

// MarkHistorical marks variances already present before an upgrade. New ones stay current.
// Neither class is repaired.
func MarkHistorical(before, after *BaselineReport) {
	seen := map[string]bool{}
	for _, v := range before.Variances {
		seen[v.Kind+"|"+v.ID] = true
	}
	for i := range after.Variances {
		if seen[after.Variances[i].Kind+"|"+after.Variances[i].ID] {
			after.Variances[i].Class = "historical"
			after.Variances[i].Disposition = "historical, open, not repaired"
		} else {
			after.Variances[i].Class = "current"
			after.Variances[i].Disposition = "open, not repaired"
		}
	}
	after.Signature = signBaseline(after)
}

func collectVariances(ctx context.Context, pool *pgxpool.Pool, rep *BaselineReport) error {
	queries := []struct {
		kind string
		sql  string
	}{
		{"unbalanced_journal", `
			SELECT e.id::text, e.company_id::text, e.branch_id::text, c.base_currency,
			       CASE WHEN extract(month FROM e.entry_date) >= 4
			            THEN to_char(e.entry_date, 'YY') || to_char(e.entry_date + interval '1 year', 'YY')
			            ELSE to_char(e.entry_date - interval '1 year', 'YY') || to_char(e.entry_date, 'YY') END,
			       'debit ' || coalesce(sum(l.debit), 0)::text || ' credit ' || coalesce(sum(l.credit), 0)::text || ' header ' || e.total::text
			  FROM journal_entries e
			  JOIN companies c ON c.id = e.company_id
			  LEFT JOIN journal_lines l ON l.entry_id = e.id
			 WHERE e.status IN ('posted', 'cancelled') AND e.deleted_at IS NULL
			 GROUP BY e.id, e.company_id, e.branch_id, c.base_currency, e.entry_date, e.total
			HAVING coalesce(sum(l.debit), 0) <> coalesce(sum(l.credit), 0)
			    OR e.total <> coalesce(sum(l.debit), 0)
			    OR e.total <> coalesce(sum(l.credit), 0)
			    OR count(l.entry_id) = 0`},
		{"cancelled_without_reversal", `
			SELECT e.id::text, e.company_id::text, e.branch_id::text, c.base_currency,
			       CASE WHEN extract(month FROM e.entry_date) >= 4
			            THEN to_char(e.entry_date, 'YY') || to_char(e.entry_date + interval '1 year', 'YY')
			            ELSE to_char(e.entry_date - interval '1 year', 'YY') || to_char(e.entry_date, 'YY') END,
			       'cancelled journal has no reversal'
			  FROM journal_entries e
			  JOIN companies c ON c.id = e.company_id
			 WHERE e.status = 'cancelled' AND e.deleted_at IS NULL AND e.reversal_of IS NULL
			   AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reversal_of = e.id)`},
		{"duplicate_journal_number", `
			SELECT min(e.id::text), e.company_id::text, e.branch_id::text, c.base_currency, ''::text,
			       'journal number ' || e.entry_no || ' used ' || count(*)::text || ' times'
			  FROM journal_entries e
			  JOIN companies c ON c.id = e.company_id
			 WHERE e.entry_no IS NOT NULL AND e.reversal_of IS NULL AND e.deleted_at IS NULL
			 GROUP BY e.company_id, e.branch_id, c.base_currency, e.entry_no
			HAVING count(*) > 1`},
		{"duplicate_invoice_number", `
			SELECT min(i.id::text), i.company_id::text, i.branch_id::text, c.base_currency, ''::text,
			       'invoice number ' || i.invoice_no || ' used ' || count(*)::text || ' times'
			  FROM sales_invoices i
			  JOIN companies c ON c.id = i.company_id
			 WHERE i.invoice_no IS NOT NULL
			 GROUP BY i.company_id, i.branch_id, c.base_currency, i.invoice_no
			HAVING count(*) > 1`},
		{"duplicate_bill_number", `
			SELECT min(b.id::text), b.company_id::text, b.branch_id::text, c.base_currency, ''::text,
			       'bill number ' || b.bill_no || ' used ' || count(*)::text || ' times'
			  FROM purchase_bills b
			  JOIN companies c ON c.id = b.company_id
			 WHERE b.bill_no IS NOT NULL
			 GROUP BY b.company_id, b.branch_id, c.base_currency, b.bill_no
			HAVING count(*) > 1`},
		{"journal_source_missing", `
			SELECT e.id::text, e.company_id::text, e.branch_id::text, c.base_currency,
			       CASE WHEN extract(month FROM e.entry_date) >= 4
			            THEN to_char(e.entry_date, 'YY') || to_char(e.entry_date + interval '1 year', 'YY')
			            ELSE to_char(e.entry_date - interval '1 year', 'YY') || to_char(e.entry_date, 'YY') END,
			       'source ' || e.source || ' ' || coalesce(e.source_id::text, '')
			  FROM journal_entries e
			  JOIN companies c ON c.id = e.company_id
			 WHERE e.source <> 'manual' AND e.source_id IS NOT NULL AND e.deleted_at IS NULL
			   AND NOT (
			     (e.source = 'sales.invoice' AND EXISTS (SELECT 1 FROM sales_invoices d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'purchase.bill' AND EXISTS (SELECT 1 FROM purchase_bills d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source IN ('inventory.stock_adjustment', 'inventory.stock_transfer', 'inventory.stock_transfer_receipt')
			         AND EXISTS (SELECT 1 FROM stock_docs d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'finance.payment' AND EXISTS (SELECT 1 FROM payments d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'finance.closing' AND EXISTS (SELECT 1 FROM fiscal_closings d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source IN ('sales.credit_note', 'purchase.debit_note')
			         AND EXISTS (SELECT 1 FROM notes d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'purchase.goods_receipt' AND EXISTS (SELECT 1 FROM goods_receipts d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'pos.sale' AND EXISTS (SELECT 1 FROM pos_sales d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'pos.session' AND EXISTS (SELECT 1 FROM pos_sessions d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'pos.return' AND EXISTS (SELECT 1 FROM pos_returns d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'payroll.run' AND EXISTS (SELECT 1 FROM payroll_runs d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			     OR (e.source = 'manufacturing.production_order' AND EXISTS (SELECT 1 FROM production_orders d WHERE d.id = e.source_id AND d.company_id = e.company_id))
			   )`},
		{"stock_move_source_missing", `
			SELECT m.id::text, m.company_id::text, m.branch_id::text, c.base_currency,
			       CASE WHEN extract(month FROM m.move_date) >= 4
			            THEN to_char(m.move_date, 'YY') || to_char(m.move_date + interval '1 year', 'YY')
			            ELSE to_char(m.move_date - interval '1 year', 'YY') || to_char(m.move_date, 'YY') END,
			       m.doc_type || ' ' || m.doc_id::text
			  FROM stock_moves m
			  JOIN companies c ON c.id = m.company_id
			 WHERE NOT (
			     (m.doc_type = 'sales.invoice' AND EXISTS (SELECT 1 FROM sales_invoices d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			     OR (m.doc_type = 'purchase.bill' AND EXISTS (SELECT 1 FROM purchase_bills d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			     OR (m.doc_type IN ('inventory.stock_adjustment', 'inventory.stock_transfer')
			         AND EXISTS (SELECT 1 FROM stock_docs d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			     OR (m.doc_type IN ('sales.credit_note', 'purchase.debit_note')
			         AND EXISTS (SELECT 1 FROM notes d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			     OR (m.doc_type = 'purchase.goods_receipt' AND EXISTS (SELECT 1 FROM goods_receipts d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			     OR (m.doc_type = 'manufacturing.production_order' AND EXISTS (SELECT 1 FROM production_orders d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			     OR (m.doc_type = 'pos.sale' AND EXISTS (SELECT 1 FROM pos_sales d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			     OR (m.doc_type = 'pos.return' AND EXISTS (SELECT 1 FROM pos_returns d WHERE d.id = m.doc_id AND d.company_id = m.company_id))
			   )`},
	}
	for _, q := range queries {
		rows, err := pool.Query(ctx, q.sql)
		if err != nil {
			return fmt.Errorf("%s: %w", q.kind, err)
		}
		for rows.Next() {
			var v BaselineVariance
			v.Kind = q.kind
			v.Class = "current"
			v.Disposition = "open, not repaired"
			if err := rows.Scan(&v.ID, &v.CompanyID, &v.BranchID, &v.Currency, &v.FiscalYear, &v.Detail); err != nil {
				rows.Close()
				return err
			}
			rep.Variances = append(rep.Variances, v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func signBaseline(rep *BaselineReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "schema %d\n", rep.SchemaVersion)
	for _, row := range rep.Balances {
		fmt.Fprintf(&b, "balance %s %s %s %s %s %s\n", row.CompanyID, row.BranchID, row.Currency, row.FiscalYear, row.Debit, row.Credit)
	}
	for _, row := range rep.Stock {
		fmt.Fprintf(&b, "stock %s %s %s %s\n", row.CompanyID, row.BranchID, row.FiscalYear, row.Quantity)
	}
	for _, row := range rep.Series {
		fmt.Fprintf(&b, "series %s %s %s %s %s\n", row.CompanyID, row.BranchID, row.DocType, row.FiscalYear, row.NextNo)
	}
	for _, v := range rep.Variances {
		fmt.Fprintf(&b, "variance %s %s %s %s %s %s %s %s %s\n", v.Kind, v.ID, v.CompanyID, v.BranchID, v.Currency, v.FiscalYear, v.Detail, v.Disposition, v.Class)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
