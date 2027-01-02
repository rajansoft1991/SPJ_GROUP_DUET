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

func TestTDSReceivableWhen1410Occupied(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_tds_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	parsed, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	u := parsed.String()
	if err := MigrateTo(u, 122); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	group, occupiedCo, freeCo, occupied := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "TD" + strings.ToUpper(uuid.NewString()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'TDS group')`, group, code)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'TDS co', 'TDS co', 'INR', 4, '')`, []any{occupiedCo, group, code}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Free TDS co', 'Free TDS co', 'INR', 4, '')`, []any{freeCo, group, "Z" + code[1:]}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{occupiedCo, typ}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{freeCo, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1410', 'Own tax deposit', 'tax_assets', 'asset')`, occupied, occupiedCo)

	if err := Migrate(u); err != nil {
		t.Fatal(err)
	}
	var kept, recvCode, freeCode string
	if err := pool.QueryRow(ctx, `SELECT name FROM accounts WHERE id = $1`, occupied).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != "Own tax deposit" {
		t.Fatalf("occupied 1410 was replaced: %s", kept)
	}
	if err := pool.QueryRow(ctx, `SELECT code FROM accounts WHERE company_id = $1 AND system_key = 'tds_receivable'`, occupiedCo).Scan(&recvCode); err != nil {
		t.Fatal(err)
	}
	if recvCode != "1410-S" {
		t.Fatalf("usable TDS receivable code %s", recvCode)
	}
	if err := pool.QueryRow(ctx, `SELECT code FROM accounts WHERE company_id = $1 AND system_key = 'tds_receivable'`, freeCo).Scan(&freeCode); err != nil {
		t.Fatal(err)
	}
	if freeCode != "1410" {
		t.Fatalf("free company TDS receivable code %s", freeCode)
	}
}
