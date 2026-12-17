package seed

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

type demoJournal struct {
	branch, narration, reference string
	date                         time.Time
	posted                       bool
	by                           string      // email of the author (and approver, when posted)
	lines                        [][3]string // account code, debit, credit
}

// demoFinance gives SPJ Trading, once, its standard chart and three journal vouchers at head office:
// the owners' capital paid into the bank and furniture bought from it, both approved, and the month's
// rent entered by the accountant as a draft waiting for approval.
func demoFinance(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	var cid uuid.UUID
	var startMonth int
	err := pool.QueryRow(ctx, `
		SELECT c.id, c.fiscal_year_start FROM companies c JOIN company_groups g ON g.id = c.group_id AND g.id = $1 WHERE c.code = 'SPJT'`, group).
		Scan(&cid, &startMonth)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	users := map[string]uuid.UUID{}
	rows, err := pool.Query(ctx, `SELECT email, id FROM users WHERE email IN ('admin@spj.local', 'ravi@spj.local')`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var email string
		var id uuid.UUID
		if err := rows.Scan(&email, &id); err != nil {
			rows.Close()
			return err
		}
		users[email] = id
	}
	rows.Close()
	adminID := users["admin@spj.local"]
	if adminID == uuid.Nil {
		return nil
	}
	today := tax.Today()
	start := time.Date(2026, time.Month(startMonth), 1, 0, 0, 0, 0, time.UTC)
	journals := []demoJournal{
		{"HO", "Capital introduced by the partners into the current account.", "Partnership deed", start, true, "admin@spj.local",
			[][3]string{{"1110", "2500000", ""}, {"3000", "", "2500000"}}},
		{"HO", "Showroom furniture and computers bought, paid from the bank.", "Inv FX-2291", start.AddDate(0, 0, 9), true, "admin@spj.local",
			[][3]string{{"1600", "350000", ""}, {"1110", "", "350000"}}},
		{"HO", "Rent of the head office for " + today.Format("January 2006") + ", payable to the landlord.", "Rent agreement", today, false, "ravi@spj.local",
			[][3]string{{"5200", "45000", ""}, {"2300", "", "45000"}}},
	}
	return db.InCompanyTx(ctx, pool, adminID, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source = 'manual'`).Scan(&n); err != nil || n > 0 {
			return err
		}
		if err := ledger.EnsureChart(ctx, tx, cid); err != nil {
			return err
		}
		ids := map[string]uuid.UUID{}
		rows, err := tx.Query(ctx, `SELECT 'a:' || code, id FROM accounts UNION ALL SELECT 'b:' || code, id FROM branches WHERE company_id = $1`, cid)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var id uuid.UUID
			if err := rows.Scan(&k, &id); err != nil {
				rows.Close()
				return err
			}
			if strings.HasPrefix(k, "b:") {
				k = "b:" + demoKey(k[2:])
			}
			ids[k] = id
		}
		rows.Close()
		for _, j := range journals {
			bid, by := ids["b:"+j.branch], users[j.by]
			if bid == uuid.Nil || by == uuid.Nil {
				continue
			}
			id := newID()
			at := j.date.Add(-18 * time.Hour) // the evening before, as a clerk would key it
			if !j.posted {
				at = time.Now()
			}
			var total int64
			for _, l := range j.lines {
				if l[1] != "" {
					v, _ := tax.ParseFixed(l[1], tax.ScaleMoney)
					total += v
				}
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, narration, reference, total, created_by, created_at)
				VALUES ($1, $2, $3, 'manual', $4, $5, $6, $7::numeric, $8, $9)`,
				id, cid, bid, j.date, j.narration, j.reference, tax.Money(total), by, at); err != nil {
				return err
			}
			for i, l := range j.lines {
				dr, cr := l[1], l[2]
				if dr == "" {
					dr = "0"
				}
				if cr == "" {
					cr = "0"
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
					VALUES ($1, $2, $3, $4, $5, $6::numeric, $7::numeric)`, id, i+1, cid, bid, ids["a:"+l[0]], dr, cr); err != nil {
					return err
				}
			}
			if !j.posted {
				continue
			}
			fy := tax.FiscalYear(j.date, startMonth)
			if _, err := tx.Exec(ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, 'finance.journal', $3)
				ON CONFLICT DO NOTHING`, cid, bid, fy); err != nil {
				return err
			}
			var no int
			if err := tx.QueryRow(ctx, `UPDATE number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'finance.journal' AND fiscal_year = $3 RETURNING next_no - 1`,
				cid, bid, fy).Scan(&no); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE journal_entries SET status = 'posted', entry_no = $2, posted_by = $3, posted_at = $4, version = 2
				WHERE id = $1`, id, fmt.Sprintf("%s/JV/%s/%04d", j.branch, fy, no), by, at.Add(time.Hour)); err != nil {
				return err
			}
		}
		return nil
	})
}
