package db

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/testdb"
)

func periodDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_period_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	return pool
}

func fileGST(t *testing.T, pool *pgxpool.Pool, id, company uuid.UUID, gstin, start, end, snapshot string, user uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1, $2, $3::date, $4::date)`, company, gstin, start, end); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, company, gstin, start, end, snapshot, user); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestPeriodLocks(t *testing.T) {
	pool := periodDB(t)
	ctx := context.Background()
	user := uuid.New()
	group := uuid.New()
	company := uuid.New()
	other := uuid.New()
	loc1, loc2 := uuid.New(), uuid.New()
	branchA, branchB := uuid.New(), uuid.New()
	gstA, gstB := "10ABCDE1234F1Z5", "10ABCDE1234F2Z4"

	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'period@example.com', 'Period', 'x')`, user)
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNG', 'Synthetic')`, group)
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, typ, sub)
	tx0, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx0.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1, $2, 'SYNT', 'Synthetic', 'Synthetic', $3, 'INR', 4),
	             ($4, $2, 'OTHR', 'Other', 'Other', $3, 'INR', 4)`, company, group, gstA, other); err != nil {
		t.Fatal(err)
	}
	if _, err := tx0.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true), ($3, $2, true)`, company, typ, other); err != nil {
		t.Fatal(err)
	}
	if err := tx0.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'HOMA', 'A'), ($3, $2, 'HOMB', 'B')`, loc1, group, loc2)
	must(`INSERT INTO branches (id, company_id, code, name, location_id, gstin) VALUES
	      ($1, $2, 'HOMA', 'A', $3, $4), ($5, $2, 'HOMB', 'B', $6, $7)`,
		branchA, company, loc1, gstA, branchB, loc2, gstB)
	cash, sales := uuid.New(), uuid.New()
	must(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
	      ($1, $2, '1000', 'Cash', 'cash_bank', 'asset'),
	      ($3, $2, '4000', 'Sales', 'sales', 'income')`, cash, company, sales)

	must(`UPDATE companies SET fiscal_year_start = 1 WHERE id = $1`, company)
	must(`UPDATE companies SET fiscal_year_start = 4 WHERE id = $1`, company)

	post := func(id, branch uuid.UUID, day string) error {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO journal_entries
			(id, company_id, branch_id, source, entry_date, narration, total, status, created_by)
			VALUES ($1, $2, $3, 'manual', $4, 'period', 10, 'posted', $5)`, id, company, branch, day, user); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
			VALUES ($1, 1, $2, $3, $4, 10, 0), ($1, 2, $2, $3, $5, 0, 10)`, id, company, branch, cash, sales); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := post(uuid.New(), branchA, "2026-06-15"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE companies SET fiscal_year_start = 1 WHERE id = $1`, company); err == nil {
		t.Fatal("financial-year start changed after a transaction")
	}
	if _, err := pool.Exec(ctx, `UPDATE companies SET fiscal_year_start = 1 WHERE id = $1`, other); err != nil {
		t.Fatal(err)
	}

	filing := uuid.New()
	fileGST(t, pool, filing, company, gstA, "2026-06-01", "2026-06-30", `{"taxable":"0"}`, user)
	if _, err := pool.Exec(ctx, `UPDATE gst_filings SET snapshot = '{"taxable":"1"}' WHERE id = $1`, filing); err == nil {
		t.Fatal("filed snapshot was edited")
	}

	if err := post(uuid.New(), branchA, "2026-06-20"); err == nil {
		t.Fatal("posted into a filed GSTIN period")
	}
	var gotA, gotB string
	if err := pool.QueryRow(ctx, `SELECT document_gstin($1, $2), document_gstin($1, $3)`, company, branchA, branchB).Scan(&gotA, &gotB); err != nil {
		t.Fatal(err)
	}
	if gotA != gstA || gotB != gstB {
		t.Fatalf("gstin %s %s", gotA, gotB)
	}
	if err := post(uuid.New(), branchB, "2026-06-20"); err != nil {
		t.Fatalf("other GSTIN was locked: %v", err)
	}
	if err := post(uuid.New(), branchA, "2026-07-01"); err != nil {
		t.Fatalf("open period was locked: %v", err)
	}
	draft := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO journal_entries
		(id, company_id, branch_id, source, entry_date, narration, total, status, created_by)
		VALUES ($1, $2, $3, 'manual', '2026-06-20', 'draft', 0, 'draft', $4)`, draft, company, branchA, user); err != nil {
		t.Fatal(err)
	}

	correction := uuid.New()
	fixed := uuid.New()
	txApprove, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txApprove.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
	      VALUES ($1, $2, $3, $4, 'Adviser correction', $5, 'journal_entries')`, correction, filing, company, gstA, user); err != nil {
		t.Fatal(err)
	}
	if _, err := txApprove.Exec(ctx, `INSERT INTO gst_correction_operations (correction_id, company_id, operation) VALUES ($1, $2, 'journal_lines')`, correction, company); err != nil {
		t.Fatal(err)
	}
	if _, err := txApprove.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id) VALUES ($1, $2, 'journal_entries', $3)`, correction, company, fixed); err != nil {
		t.Fatal(err)
	}
	if err := txApprove.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO journal_entries
		(id, company_id, branch_id, source, entry_date, narration, total, status, created_by)
		VALUES ($1, $2, $3, 'manual', '2026-06-21', 'correction', 10, 'posted', $4)`, fixed, company, branchA, user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
		VALUES ($1, 1, $2, $3, $4, 10, 0), ($1, 2, $2, $3, $5, 0, 10)`, fixed, company, branchA, cash, sales); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE id = $1`, fixed).Scan(&n); err != nil || n != 1 {
		t.Fatalf("correction did not commit: %v %d", err, n)
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	tx2, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rolled := uuid.New()
	_, err = tx2.Exec(ctx, `INSERT INTO journal_entries
		(id, company_id, branch_id, source, entry_date, narration, total, status, created_by)
		VALUES ($1, $2, $3, 'manual', '2026-06-22', 'rollback', 10, 'posted', $4)`, rolled, company, branchA, user)
	if err == nil {
		_, err = tx2.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
			VALUES ($1, 1, $2, $3, $4, 10, 0), ($1, 2, $2, $3, $5, 0, 10)`, rolled, company, branchA, cash, sales)
	}
	if err == nil {
		err = tx2.Commit(ctx)
	} else {
		_ = tx2.Rollback(ctx)
	}
	if err != nil && !strings.Contains(err.Error(), "gst_period_filed") && !strings.Contains(err.Error(), "GST period is filed") {
		t.Fatalf("refused posting: %v", err)
	}
	if err == nil {
		t.Fatal("filed period accepted a posting without a correction")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE id = $1`, rolled).Scan(&n); err != nil || n != 0 {
		t.Fatalf("refused posting was kept: %v %d", err, n)
	}
}

func TestNumberSeriesConcurrentIssue(t *testing.T) {
	pool := periodDB(t)
	ctx := context.Background()
	group, company, loc, branch := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNH', 'Series')`, group)
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, typ, sub)
	tx0, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx0.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
	      VALUES ($1, $2, 'SYNH', 'Series', 'Series', 'INR', 4)`, company, group); err != nil {
		t.Fatal(err)
	}
	if _, err := tx0.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, company, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx0.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'HOMC', 'C')`, loc, group)
	must(`INSERT INTO branches (id, company_id, code, name, location_id) VALUES ($1, $2, 'HOMC', 'C', $3)`, branch, company, loc)
	must(`INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year, next_no)
	      VALUES ($1, $2, 'sales.invoice', '2627', 9999)`, company, branch)

	issue := func() int {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Error(err)
			return 0
		}
		defer tx.Rollback(ctx)
		var n int
		if err := tx.QueryRow(ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'sales.invoice' AND fiscal_year = '2627'
			RETURNING next_no - 1`, company, branch).Scan(&n); err != nil {
			t.Error(err)
			return 0
		}
		if err := tx.Commit(ctx); err != nil {
			t.Error(err)
			return 0
		}
		return n
	}
	got := make(chan int, 2)
	go func() { got <- issue() }()
	go func() { got <- issue() }()
	a, b := <-got, <-got
	if a == b || (a != 9999 && b != 9999) || (a != 10000 && b != 10000) {
		t.Fatalf("concurrent issue %d %d", a, b)
	}
	var next int
	if err := pool.QueryRow(ctx, `SELECT next_no FROM number_series WHERE company_id = $1`, company).Scan(&next); err != nil || next != 10001 {
		t.Fatalf("next %d %v", next, err)
	}
}
