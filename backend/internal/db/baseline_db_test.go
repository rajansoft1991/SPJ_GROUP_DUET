package db

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"spjerp/internal/testdb"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestF36Baseline(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()

	fresh := openBaselineDB(t, ctx, admin, "fresh")
	if err := Migrate(fresh.url); err != nil {
		t.Fatal(err)
	}
	freshPool := openBaselinePool(t, ctx, fresh.url)
	defer freshPool.Close()
	installed, err := CheckBaseline(ctx, freshPool)
	if err != nil {
		t.Fatal(err)
	}
	latest := latestMigration(t)
	if installed.SchemaVersion != latest {
		t.Fatalf("fresh schema %d, want %d", installed.SchemaVersion, latest)
	}
	if len(installed.Variances) != 0 {
		t.Fatalf("fresh install variances: %+v", installed.Variances)
	}
	again, err := CheckBaseline(ctx, freshPool)
	if err != nil {
		t.Fatal(err)
	}
	if again.Signature != installed.Signature || installed.Signature == "" {
		t.Fatal("fresh install signature changed without a data change")
	}

	up := openBaselineDB(t, ctx, admin, "upgrade")
	sqlDB, err := sql.Open("pgx", up.url)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	previous := previousMigration(t)
	if err := goose.UpTo(sqlDB, "migrations", previous); err != nil {
		t.Fatal(err)
	}
	pool := openBaselinePool(t, ctx, up.url)
	books := seedBaselineBooks(t, ctx, pool)
	balanced := insertPostedJournal(t, ctx, pool, books, "10", "10")
	historical := insertPostedJournal(t, ctx, pool, books, "10", "9")
	before, err := CheckBaseline(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if before.SchemaVersion != previous {
		t.Fatalf("schema before upgrade %d, want %d", before.SchemaVersion, previous)
	}
	if len(before.Balances) != 1 || before.Balances[0].Debit == before.Balances[0].Credit {
		t.Fatalf("upgrade clone balances: %+v", before.Balances)
	}
	if !hasVariance(before, "unbalanced_journal", historical) {
		t.Fatalf("historical unbalanced journal %s was not reported: %+v", historical, before.Variances)
	}
	pool.Close()

	if err := goose.UpTo(sqlDB, "migrations", latestMigration(t)); err != nil {
		t.Fatal(err)
	}
	pool = openBaselinePool(t, ctx, up.url)
	defer pool.Close()
	after, err := CheckBaseline(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if after.SchemaVersion != latestMigration(t) {
		t.Fatalf("schema after upgrade %d, want %d", after.SchemaVersion, latestMigration(t))
	}
	MarkHistorical(before, after)
	if len(after.Balances) != 1 || after.Balances[0].Debit != before.Balances[0].Debit || after.Balances[0].Credit != before.Balances[0].Credit {
		t.Fatalf("upgrade changed balances: before %+v after %+v", before.Balances, after.Balances)
	}
	hit := variance(after, "unbalanced_journal", historical)
	if hit == nil || hit.Class != "historical" || hit.Disposition != "historical, open, not repaired" {
		t.Fatalf("historical variance: %+v", hit)
	}
	var debit, credit string
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(debit),0)::text, coalesce(sum(credit),0)::text FROM journal_lines WHERE entry_id = $1`, historical).Scan(&debit, &credit); err != nil {
		t.Fatal(err)
	}
	if debit == credit {
		t.Fatal("upgrade repaired the historical unbalanced journal")
	}
	var kept string
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(debit),0)::text FROM journal_lines WHERE entry_id = $1`, balanced).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept == "0" {
		t.Fatal("upgrade removed the balanced journal")
	}

	current := insertPostedJournal(t, ctx, pool, books, "4", "1")
	found, err := CheckBaseline(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	MarkHistorical(before, found)
	now := variance(found, "unbalanced_journal", current)
	if now == nil || now.Class != "current" || now.Disposition != "open, not repaired" {
		t.Fatalf("current variance: %+v", now)
	}
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(debit),0)::text, coalesce(sum(credit),0)::text FROM journal_lines WHERE entry_id = $1`, current).Scan(&debit, &credit); err != nil {
		t.Fatal(err)
	}
	if debit == credit {
		t.Fatal("baseline check repaired the current unbalanced journal")
	}
}

type baselineDB struct {
	url string
}

func latestMigration(t *testing.T) int64 {
	t.Helper()
	versions, err := MigrationVersions()
	if err != nil || len(versions) == 0 {
		t.Fatalf("migration versions: %v", err)
	}
	return versions[len(versions)-1]
}

// previousMigration is the highest version in this binary that is strictly below the latest file.
// Numbers are not contiguous: GEO-01 is 00109, source identity is 00110, manual names are 00111, 00108 is
// not in this build, and Duet's 00113 adds business modules to Common's registry (00112).
func previousMigration(t *testing.T) int64 {
	t.Helper()
	versions, err := MigrationVersions()
	if err != nil || len(versions) < 2 {
		t.Fatalf("migration versions: %v", err)
	}
	return versions[len(versions)-2]
}

func openBaselineDB(t *testing.T, ctx context.Context, admin, label string) baselineDB {
	t.Helper()
	name := fmt.Sprintf("b07_f36_%s_test_%d", label, time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		adminPool.Close()
	})
	return baselineDB{url: replaceDB(t, admin, name)}
}

func openBaselinePool(t *testing.T, ctx context.Context, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func hasVariance(rep *BaselineReport, kind, id string) bool {
	return variance(rep, kind, id) != nil
}

func variance(rep *BaselineReport, kind, id string) *BaselineVariance {
	for i := range rep.Variances {
		if rep.Variances[i].Kind == kind && rep.Variances[i].ID == id {
			return &rep.Variances[i]
		}
	}
	return nil
}

type baselineBooks struct {
	user, company, branch, cash, sales uuid.UUID
}

func seedBaselineBooks(t *testing.T, ctx context.Context, pool *pgxpool.Pool) baselineBooks {
	t.Helper()
	b := baselineBooks{user: uuid.New(), company: uuid.New(), branch: uuid.New(), cash: uuid.New(), sales: uuid.New()}
	group, cat, sub, typ, loc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'F36', 'x')`, b.user, b.user.String()+"@example.com")
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F36G', 'F36 group')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,'TRADE','Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,'WHOLE','Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,'GENER','General')`, typ, sub)
	must(`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
		VALUES ($1,$2,'F36C','F36C','F36C','INR',4)`, b.company, group)
	must(`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, b.company, typ)
	must(`INSERT INTO locations (id, group_id, code, name) VALUES ($1,$2,'F36L','F36')`, loc, group)
	must(`INSERT INTO branches (id, company_id, code, name, location_id) VALUES ($1,$2,'F36L','F36',$3)`, b.branch, b.company, loc)
	must(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
		($1,$2,'1000','Cash','cash_bank','asset'), ($3,$2,'4000','Sales','sales','income')`, b.cash, b.company, b.sales)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return b
}

func insertPostedJournal(t *testing.T, ctx context.Context, pool *pgxpool.Pool, books baselineBooks, debit, credit string) string {
	t.Helper()
	entry := uuid.New()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,'manual','2026-06-01',$4,'posted',$5,$5,now())`, entry, books.company, books.branch, debit, books.user)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit) VALUES
		($1,1,$2,$3,$4,$5,0), ($1,2,$2,$3,$6,0,$7)`, entry, books.company, books.branch, books.cash, debit, books.sales, credit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SET session_replication_role = origin`); err != nil {
		t.Fatal(err)
	}
	return entry.String()
}
