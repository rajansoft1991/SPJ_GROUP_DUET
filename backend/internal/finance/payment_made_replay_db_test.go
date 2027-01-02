package finance_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/finance"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

func TestPaymentMadeLegacyReplayMatchesRequest(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	f := seedMadeCompany(t, pool)
	key := uuid.New()
	in := finance.PaymentMade{
		Company: f.company, Branch: f.branch, Kind: finance.MadeSupplier, Party: f.supplier, Account: f.cash,
		User: f.user, Date: tax.Today(), Amount: 10000, Mode: "cash", IdempotencyKey: key,
	}
	var posted finance.PostedPaymentMade
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		posted, err = finance.PostPaymentMade(ctx, tx, in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM operation_keys WHERE company_id = $1 AND request_key = $2`, f.company, key); err != nil {
		t.Fatal(err)
	}

	replay := func(change func(*finance.PaymentMade)) (finance.PostedPaymentMade, error) {
		req := in
		change(&req)
		var out finance.PostedPaymentMade
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			out, err = finance.PostPaymentMade(ctx, tx, req)
			return err
		})
		return out, err
	}
	same, err := replay(func(*finance.PaymentMade) {})
	if err != nil || !same.Replay || same.ID != posted.ID {
		t.Fatalf("same request: %+v %v", same, err)
	}
	for _, c := range []struct {
		name   string
		change func(*finance.PaymentMade)
	}{
		{"branch", func(p *finance.PaymentMade) { p.Branch = f.other }},
		{"party", func(p *finance.PaymentMade) { p.Party = f.otherSupplier }},
		{"account", func(p *finance.PaymentMade) { p.Account = f.bank }},
		{"date", func(p *finance.PaymentMade) { p.Date = tax.Today().AddDate(0, 0, -1) }},
		{"amount", func(p *finance.PaymentMade) { p.Amount = 12000 }},
		{"kind", func(p *finance.PaymentMade) { p.Kind = finance.MadeReceipt; p.Party = f.customer }},
	} {
		out, err := replay(c.change)
		var made *finance.PaymentMadeError
		if !errors.As(err, &made) || made.Code != "idempotency_conflict" || out.ID != uuid.Nil {
			t.Fatalf("%s replay: %+v %v", c.name, out, err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payments WHERE company_id = $1`, f.company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("payments %d", n)
	}

	for _, reason := range []string{"", "  ", "ab", "  ab  ", strings.Repeat("क", 2), strings.Repeat("a", 201)} {
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, reason, tax.Today())
		})
		var made *finance.PaymentMadeError
		if !errors.As(err, &made) || made.Code != "validation" {
			t.Fatalf("reason %q: %v", reason, err)
		}
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "Synthetic cancel", tax.Today().AddDate(0, 0, 1))
	})
	var made *finance.PaymentMadeError
	if !errors.As(err, &made) || made.Code != "validation" {
		t.Fatalf("tomorrow: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, posted.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "posted" {
		t.Fatalf("invalid cancel changed status to %s", status)
	}
	for _, reason := range []string{"yes", strings.Repeat("क", 3), strings.Repeat("a", 200)} {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "  "+reason+"  ", tax.Today())
		}); err != nil {
			t.Fatalf("reason length %d: %v", len([]rune(reason)), err)
		}
		break
	}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, f.company, posted.ID, f.user, finance.MadeSupplier, "Repeated cancel", tax.Today())
	}); err != nil {
		t.Fatalf("repeated cancel: %v", err)
	}
}

type madeCompany struct {
	company, branch, other, supplier, otherSupplier, customer, cash, bank, user uuid.UUID
}

func seedMadeCompany(t *testing.T, pool *pgxpool.Pool) madeCompany {
	t.Helper()
	ctx := context.Background()
	f := madeCompany{company: uuid.New(), branch: uuid.New(), other: uuid.New(), supplier: uuid.New(), otherSupplier: uuid.New(), customer: uuid.New(), cash: uuid.New(), bank: uuid.New(), user: uuid.New()}
	group, loc, loc2, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	code := "MR" + strings.ToUpper(f.company.String()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Replay group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Replay', 'x')`, f.user, "replay-"+f.user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Replay co', 'Replay co', 'INR', 4, '')`, []any{f.company, group, code}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{f.company, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
		SELECT gen_random_uuid(), $1,
		       lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'),
		       make_date(y, 4, 1), make_date(y + 1, 3, 31)
		  FROM generate_series(2022, CASE WHEN extract(month FROM current_date) < 4
		       THEN extract(year FROM current_date)::int - 1 ELSE extract(year FROM current_date)::int END) AS y`, f.company); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Replay yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Replay other', '{"state":"Maharashtra"}')`, loc2, group, "MB"+strings.ToUpper(f.company.String()[:2]))
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Replay branch', 'branch', '{"state":"Maharashtra"}')`, f.branch, f.company, loc, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Replay other', 'branch', '{"state":"Maharashtra"}')`, f.other, f.company, loc2, "MB"+strings.ToUpper(f.company.String()[:2]))
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'RS1', 'Replay supplier', '27')`, f.supplier, f.company)
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'RS2', 'Other supplier', '27')`, f.otherSupplier, f.company)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'RC1', 'Replay customer', '27')`, f.customer, f.company)
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, f.company); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, f.company).Scan(&f.cash); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'bank'`, f.company).Scan(&f.bank)
	}); err != nil {
		t.Fatal(err)
	}
	return f
}
