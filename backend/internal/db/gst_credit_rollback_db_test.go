package db

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"spjerp/internal/testdb"
)

func TestGSTCreditGSTINRollbackKeepsRows(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_gst_credit_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	group, company, user := uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'GCRB', 'Credit rollback group')`, group)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start) VALUES ($1, $2, 'GCRC', 'Credit rollback', 'Credit rollback', 'INR', 4)`, []any{company, group}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'credit.rollback@example.invalid', 'Synthetic credit', 'x')`, user)
	must(`INSERT INTO gst_credit_opening (company_id, state_code, gstin, from_month, igst, cgst, sgst, updated_by)
		VALUES ($1, '27', '', '2026-01-01', 100, 0, 0, $2),
		       ($1, '27', '27AAAAA0000A1Z5', '2026-01-01', 10, 0, 0, $2)`, company, user)

	sqlDB, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(sqlDB, "migrations", 83); err == nil || !strings.Contains(err.Error(), "preserve GSTIN opening credit") {
		t.Fatalf("destructive rollback: %v", err)
	}
	var stateAmt, gstinAmt string
	if err := pool.QueryRow(ctx, `SELECT igst::text FROM gst_credit_opening WHERE company_id = $1 AND gstin = ''`, company).Scan(&stateAmt); err != nil || stateAmt != "100.00" {
		t.Fatalf("state credit lost: %s %v", stateAmt, err)
	}
	if err := pool.QueryRow(ctx, `SELECT igst::text FROM gst_credit_opening WHERE company_id = $1 AND gstin = '27AAAAA0000A1Z5'`, company).Scan(&gstinAmt); err != nil || gstinAmt != "10.00" {
		t.Fatalf("GSTIN credit lost: %s %v", gstinAmt, err)
	}
	var version int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil || version != 84 {
		t.Fatalf("schema after refused rollback: %d %v", version, err)
	}
}
