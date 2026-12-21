package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"spjerp/internal/testdb"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestJournalAndReferenceIntegrity(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("g02_integrity_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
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
	if err := Migrate(dbURL); err != nil {
		t.Fatalf("repeat migrate: %v", err)
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	fx := seedIntegrityFixture(t, ctx, pool)

	t.Run("balanced post commits", func(t *testing.T) {
		id := postJournal(t, ctx, pool, fx, fx.branchA, "2026-06-01", "10.00", "10.00", "10.00")
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE id = $1 AND status = 'posted'`, id).Scan(&n); err != nil || n != 1 {
			t.Fatalf("posted journal missing: %v", err)
		}
	})

	t.Run("unbalanced commit rolls back", func(t *testing.T) {
		before := countJournals(t, ctx, pool)
		err := tryPost(ctx, pool, fx, fx.branchA, "2026-06-02", "10.00", "9.00", "10.00")
		if err == nil || !strings.Contains(err.Error(), "journal_balanced") && !strings.Contains(err.Error(), "not balanced") {
			t.Fatalf("unbalanced commit: %v", err)
		}
		if countJournals(t, ctx, pool) != before {
			t.Fatal("unbalanced commit left a journal")
		}
	})

	t.Run("header must equal each side", func(t *testing.T) {
		err := tryPost(ctx, pool, fx, fx.branchA, "2026-06-03", "10.00", "10.00", "9.00")
		if err == nil {
			t.Fatal("header mismatch committed")
		}
	})

	t.Run("empty posting refused", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		_, err = tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,'manual','2026-06-04',0,'posted',$4,$4,now())`, id, fx.companyA, fx.branchA, fx.user)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err == nil {
			t.Fatal("empty posting committed")
		}
	})

	t.Run("draft may stay incomplete", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by)
			VALUES ($1,$2,$3,'manual','2026-06-05',10,'draft',$4)`, id, fx.companyA, fx.branchA, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
			VALUES ($1,1,$2,$3,$4,10,0)`, id, fx.companyA, fx.branchA, fx.cashA); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("incomplete draft: %v", err)
		}
	})

	t.Run("multi-step post commits", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by)
			VALUES ($1,$2,$3,'manual','2026-06-06',10,'draft',$4)`, id, fx.companyA, fx.branchA, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit) VALUES
			($1,1,$2,$3,$4,10,0), ($1,2,$2,$3,$5,0,10)`, id, fx.companyA, fx.branchA, fx.cashA, fx.salesA); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE journal_entries SET status = 'posted', posted_by = $2, posted_at = now() WHERE id = $1`, id, fx.user); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("multi-step post: %v", err)
		}
	})

	t.Run("finalized line update refused", func(t *testing.T) {
		id := postJournal(t, ctx, pool, fx, fx.branchA, "2026-06-07", "10.00", "10.00", "10.00")
		_, err := pool.Exec(ctx, `UPDATE journal_lines SET debit = 11 WHERE entry_id = $1 AND line_no = 1`, id)
		if err == nil {
			t.Fatal("unbalanced line update committed")
		}
		var debit string
		if err := pool.QueryRow(ctx, `SELECT debit::text FROM journal_lines WHERE entry_id = $1 AND line_no = 1`, id).Scan(&debit); err != nil {
			t.Fatal(err)
		}
		if debit != "10.00" {
			t.Fatalf("line changed to %s", debit)
		}
	})

	t.Run("move line between parents refused", func(t *testing.T) {
		a := postJournal(t, ctx, pool, fx, fx.branchA, "2026-06-08", "10.00", "10.00", "10.00")
		b := postJournal(t, ctx, pool, fx, fx.branchA, "2026-06-08", "4.00", "4.00", "4.00")
		_, err := pool.Exec(ctx, `UPDATE journal_lines SET entry_id = $2, line_no = 3 WHERE entry_id = $1 AND line_no = 1`, a, b)
		if err == nil {
			t.Fatal("moving a posted line committed")
		}
	})

	t.Run("delete finalized line refused", func(t *testing.T) {
		id := postJournal(t, ctx, pool, fx, fx.branchA, "2026-06-09", "10.00", "10.00", "10.00")
		if _, err := pool.Exec(ctx, `DELETE FROM journal_lines WHERE entry_id = $1 AND line_no = 2`, id); err == nil {
			t.Fatal("deleted a posted line")
		}
	})

	t.Run("matching reversal commits", func(t *testing.T) {
		id := postJournal(t, ctx, pool, fx, fx.branchA, "2026-06-10", "10.00", "10.00", "10.00")
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE journal_entries SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = 'test' WHERE id = $1`, id, fx.user); err != nil {
			t.Fatal(err)
		}
		rev := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, reversal_of, created_by, posted_by, posted_at)
			SELECT $1, company_id, branch_id, source, entry_date, total, 'posted', id, $3, $3, now() FROM journal_entries WHERE id = $2`, rev, id, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
			SELECT $1, line_no, company_id, branch_id, account_id, credit, debit FROM journal_lines WHERE entry_id = $2`, rev, id); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("reversal: %v", err)
		}
	})

	t.Run("closed year refuses a new posting and keeps the next day", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
			VALUES ($1,$2,'2526','2025-04-01','2026-03-31',0,$3)`, uuid.New(), fx.companyA, fx.user); err != nil {
			t.Fatal(err)
		}
		if err := tryPost(ctx, pool, fx, fx.branchA, "2026-03-31", "5.00", "5.00", "5.00"); err == nil {
			t.Fatal("closed-year posting committed")
		}
		postJournal(t, ctx, pool, fx, fx.branchA, "2026-04-01", "5.00", "5.00", "5.00")
		postJournalCompany(t, ctx, pool, fx, fx.companyB, fx.branchB, fx.cashB, fx.salesB, "2026-03-31", "5.00")
	})

	t.Run("redate into a closed year refused", func(t *testing.T) {
		id := postJournal(t, ctx, pool, fx, fx.branchA, "2026-04-02", "6.00", "6.00", "6.00")
		if _, err := pool.Exec(ctx, `UPDATE journal_entries SET entry_date = '2026-03-15' WHERE id = $1`, id); err == nil {
			t.Fatal("redate into a closed year committed")
		}
	})

	t.Run("closing entry may use the closed date", func(t *testing.T) {
		closing := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
			VALUES ($1,$2,'2425','2024-04-01','2025-03-31',0,$3)`, closing, fx.companyB, fx.user); err != nil {
			t.Fatal(err)
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, source_id, entry_date, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,'finance.closing',$4,'2025-03-31',8,'posted',$5,$5,now())`, id, fx.companyB, fx.branchB, closing, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit) VALUES
			($1,1,$2,$3,$4,8,0), ($1,2,$2,$3,$5,0,8)`, id, fx.companyB, fx.branchB, fx.cashB, fx.salesB); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("closing entry: %v", err)
		}
	})

	t.Run("cross company branch refused", func(t *testing.T) {
		err := tryPost(ctx, pool, fx, fx.branchB, "2026-06-11", "3.00", "3.00", "3.00")
		if err == nil {
			t.Fatal("company A posted on company B branch")
		}
	})

	t.Run("transfer receiving branch stays valid", func(t *testing.T) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, to_branch_id, source, source_id, entry_date, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,'inventory.stock_transfer',$5,'2026-06-12',7,'posted',$6,$6,now())`,
			id, fx.companyA, fx.branchA, fx.branchA2, fx.transferA, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit) VALUES
			($1,1,$2,$3,$4,7,0), ($1,2,$2,$5,$4,0,7)`, id, fx.companyA, fx.branchA2, fx.cashA, fx.branchA); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("receiving branch line: %v", err)
		}
	})

	t.Run("concurrent posts stay balanced", func(t *testing.T) {
		errc := make(chan error, 2)
		for i := 0; i < 2; i++ {
			go func() {
				errc <- tryPost(ctx, pool, fx, fx.branchA, "2026-06-13", "2.00", "2.00", "2.00")
			}()
		}
		for i := 0; i < 2; i++ {
			if err := <-errc; err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestJournalIntegrityUpgradePreflight(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("g02_upgrade_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	dbURL := replaceDB(t, admin, name)
	migrateTo(t, dbURL, 53)

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	fx := seedIntegrityFixture(t, ctx, pool)
	id := uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,'manual','2026-05-01',10,'posted',$4,$4,now())`, id, fx.companyA, fx.branchA, fx.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
		VALUES ($1,1,$2,$3,$4,10,0)`, id, fx.companyA, fx.branchA, fx.cashA); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("schema 53 accepted an unbalanced post: %v", err)
	}
	pool.Close()

	if err := Migrate(dbURL); err == nil || !strings.Contains(err.Error(), "journal integrity preflight failed") {
		t.Fatalf("upgrade should halt on the unbalanced row: %v", err)
	}
	pool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var version int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 53 {
		t.Fatalf("schema moved to %d", version)
	}
	var debit string
	if err := pool.QueryRow(ctx, `SELECT debit::text FROM journal_lines WHERE entry_id = $1`, id).Scan(&debit); err != nil || debit != "10.00" {
		t.Fatalf("preflight rewrote the row: %s %v", debit, err)
	}
}

func TestJournalIntegrityValidUpgrade(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("g02_valid_upgrade_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	dbURL := replaceDB(t, admin, name)
	migrateTo(t, dbURL, 53)
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	fx := seedIntegrityFixture(t, ctx, pool)
	id, err := insertPosted(ctx, pool, fx.companyA, fx.branchA, fx.cashA, fx.salesA, fx.user, "2026-05-02", "10.00", "10.00", "10.00")
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if err := Migrate(dbURL); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(dbURL); err != nil {
		t.Fatalf("repeat upgrade: %v", err)
	}
	pool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var total string
	if err := pool.QueryRow(ctx, `SELECT total::text FROM journal_entries WHERE id = $1`, id).Scan(&total); err != nil || total != "10.00" {
		t.Fatalf("valid journal changed: %s %v", total, err)
	}
	if err := tryPost(ctx, pool, fx, fx.branchA, "2026-05-03", "10.00", "9.00", "10.00"); err == nil {
		t.Fatal("upgraded database accepted an unbalanced commit")
	}
}

type integrityFixture struct {
	user, companyA, companyB, branchA, branchA2, branchB uuid.UUID
	cashA, salesA, cashB, salesB, transferA              uuid.UUID
}

func seedIntegrityFixture(t *testing.T, ctx context.Context, pool *pgxpool.Pool) integrityFixture {
	t.Helper()
	fx := integrityFixture{
		user: uuid.New(), companyA: uuid.New(), companyB: uuid.New(),
		branchA: uuid.New(), branchA2: uuid.New(), branchB: uuid.New(),
		cashA: uuid.New(), salesA: uuid.New(), cashB: uuid.New(), salesB: uuid.New(), transferA: uuid.New(),
	}
	group, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	mustExec(t, ctx, tx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Integrity', 'x')`, fx.user, fx.user.String()+"@example.com")
	mustExec(t, ctx, tx, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Integrity group')`, group, "G2"+strings.ToUpper(fx.user.String()[:2]))
	mustExec(t, ctx, tx, `INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,'TRADE','Trade')`, cat, group)
	mustExec(t, ctx, tx, `INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,'WHOLE','Wholesale')`, sub, cat)
	mustExec(t, ctx, tx, `INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,'GENER','General')`, typ, sub)
	for _, c := range []struct {
		id   uuid.UUID
		code string
	}{{fx.companyA, "AAAA"}, {fx.companyB, "BBBB"}} {
		mustExec(t, ctx, tx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
			VALUES ($1,$2,$3,$3,$3,'INR',4)`, c.id, group, c.code)
		mustExec(t, ctx, tx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, c.id, typ)
	}
	locA, locA2, locB := uuid.New(), uuid.New(), uuid.New()
	mustExec(t, ctx, tx, `INSERT INTO locations (id, group_id, code, name) VALUES ($1,$2,'HOAA','A1'), ($3,$2,'HOAB','A2'), ($4,$2,'HOBB','B1')`,
		locA, group, locA2, locB)
	mustExec(t, ctx, tx, `INSERT INTO branches (id, company_id, code, name, location_id) VALUES ($1,$2,'HOAA','A1',$3), ($4,$2,'HOAB','A2',$5), ($6,$7,'HOBB','B1',$8)`,
		fx.branchA, fx.companyA, locA, fx.branchA2, locA2, fx.branchB, fx.companyB, locB)
	mustExec(t, ctx, tx, `INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
		($1,$2,'1000','Cash','cash_bank','asset'), ($3,$2,'4000','Sales','sales','income'),
		($4,$5,'1000','Cash','cash_bank','asset'), ($6,$5,'4000','Sales','sales','income')`,
		fx.cashA, fx.companyA, fx.salesA, fx.cashB, fx.companyB, fx.salesB)
	mustExec(t, ctx, tx, `INSERT INTO stock_docs (id, company_id, kind, branch_id, to_branch_id, doc_date, status, created_by)
		VALUES ($1,$2,'transfer',$3,$4,'2026-06-12','draft',$5)`, fx.transferA, fx.companyA, fx.branchA, fx.branchA2, fx.user)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return fx
}

func postJournal(t *testing.T, ctx context.Context, pool *pgxpool.Pool, fx integrityFixture, branch uuid.UUID, date, debit, credit, total string) uuid.UUID {
	t.Helper()
	id, err := insertPosted(ctx, pool, fx.companyA, branch, fx.cashA, fx.salesA, fx.user, date, debit, credit, total)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func postJournalCompany(t *testing.T, ctx context.Context, pool *pgxpool.Pool, fx integrityFixture, company, branch, cash, sales uuid.UUID, date, amount string) {
	t.Helper()
	if _, err := insertPosted(ctx, pool, company, branch, cash, sales, fx.user, date, amount, amount, amount); err != nil {
		t.Fatal(err)
	}
}

func tryPost(ctx context.Context, pool *pgxpool.Pool, fx integrityFixture, branch uuid.UUID, date, debit, credit, total string) error {
	_, err := insertPosted(ctx, pool, fx.companyA, branch, fx.cashA, fx.salesA, fx.user, date, debit, credit, total)
	return err
}

func insertPosted(ctx context.Context, pool *pgxpool.Pool, company, branch, cash, sales, user uuid.UUID, date, debit, credit, total string) (uuid.UUID, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	id := uuid.New()
	if _, err := tx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,'manual',$4,$5::numeric,'posted',$6,$6,now())`, id, company, branch, date, total, user); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit) VALUES
		($1,1,$2,$3,$4,$5::numeric,0), ($1,2,$2,$3,$6,0,$7::numeric)`, id, company, branch, cash, debit, sales, credit); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func countJournals(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func mustExec(t *testing.T, ctx context.Context, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func replaceDB(t *testing.T, raw, name string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

func migrateTo(t *testing.T, dbURL string, version int64) {
	t.Helper()
	sqlDB, err := sql.Open("pgx", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	goose.SetBaseFS(nil)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	dir := "migrations"
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(sqlDB, dir, version); err != nil {
		t.Fatal(err)
	}
}
