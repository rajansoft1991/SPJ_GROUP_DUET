package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/testdb"
)

// TestF66YearBoundary posts on both sides of 31 March for two companies, keeps a
// closed year unchanged, and reuses the same group unit and company accounts in
// the next year. Mixed-period opening policy stays with the accounting owner.
func TestF66YearBoundary(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("spj_f66_year_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
	_, _ = adminPool.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	dbURL := replaceDB(t, admin, name)
	if err := Migrate(dbURL); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	fx := seedIntegrityFixture(t, ctx, pool)

	postJournal(t, ctx, pool, fx, fx.branchA, "2026-03-31", "10.00", "10.00", "10.00")
	postJournalCompany(t, ctx, pool, fx, fx.companyB, fx.branchB, fx.cashB, fx.salesB, "2026-03-31", "20.00")
	postJournal(t, ctx, pool, fx, fx.branchA, "2026-04-01", "4.00", "4.00", "4.00")
	postJournalCompany(t, ctx, pool, fx, fx.companyB, fx.branchB, fx.cashB, fx.salesB, "2026-04-01", "6.00")

	cash := func(account uuid.UUID, through string) string {
		t.Helper()
		var bal string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(l.debit - l.credit), 0)::text
			FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id
			WHERE l.account_id = $1 AND e.status = 'posted' AND ($2 = '' OR e.entry_date <= $2::date)`, account, through).Scan(&bal); err != nil {
			t.Fatal(err)
		}
		return bal
	}
	if got := cash(fx.cashA, "2026-03-31"); got != "10.00" {
		t.Fatalf("A cash at year end: %s", got)
	}
	if got := cash(fx.cashA, "2026-04-01"); got != "14.00" {
		t.Fatalf("A cash on 1 April: %s", got)
	}
	if got := cash(fx.cashB, "2026-03-31"); got != "20.00" {
		t.Fatalf("B cash at year end: %s", got)
	}

	var closedSum string
	var closedCount int
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(total), 0)::text FROM journal_entries
		WHERE company_id = $1 AND status = 'posted' AND entry_date <= '2026-03-31'`, fx.companyA).Scan(&closedCount, &closedSum); err != nil {
		t.Fatal(err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
		VALUES ($1, $2, '2526', '2025-04-01', '2026-03-31', 0, $3)`, uuid.New(), fx.companyA, fx.user); err != nil {
		t.Fatal(err)
	}
	if err := tryPost(ctx, pool, fx, fx.branchA, "2026-03-31", "1.00", "1.00", "1.00"); err == nil {
		t.Fatal("closed year accepted a posting")
	}
	var afterCount int
	var afterSum string
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(total), 0)::text FROM journal_entries
		WHERE company_id = $1 AND status = 'posted' AND entry_date <= '2026-03-31'`, fx.companyA).Scan(&afterCount, &afterSum); err != nil {
		t.Fatal(err)
	}
	if afterCount != closedCount || afterSum != closedSum {
		t.Fatalf("closed year changed: %d %s", afterCount, afterSum)
	}
	postJournalCompany(t, ctx, pool, fx, fx.companyB, fx.branchB, fx.cashB, fx.salesB, "2026-03-31", "3.00")
	if got := cash(fx.cashA, "2026-03-31"); got != "10.00" {
		t.Fatalf("A opening source changed: %s", got)
	}
	postJournal(t, ctx, pool, fx, fx.branchA, "2026-04-02", "5.00", "5.00", "5.00")
	if got := cash(fx.cashA, "2026-04-01"); got != "14.00" {
		t.Fatalf("A opening into the new year: %s", got)
	}

	var group, unit uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, fx.companyA).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM units_of_measure WHERE group_id = $1 AND code = 'KGS'`, group).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	for _, company := range []uuid.UUID{fx.companyA, fx.companyB} {
		if _, err := pool.Exec(ctx, `INSERT INTO items (id, company_id, code, name, hsn_code, unit, gst_rate)
			VALUES ($1, $2, 'F66KGS', 'Synthetic year item', '2523', 'KGS', 18)`, uuid.New(), company); err != nil {
			t.Fatal(err)
		}
	}
	var same int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM items i
		JOIN companies c ON c.id = i.company_id
		JOIN units_of_measure u ON u.group_id = c.group_id AND u.code = i.unit
		WHERE i.code = 'F66KGS' AND u.id = $1`, unit).Scan(&same); err != nil {
		t.Fatal(err)
	}
	if same != 2 {
		t.Fatalf("new year reused the group unit: %d", same)
	}
}
