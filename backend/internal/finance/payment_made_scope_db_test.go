package finance_test

import (
	"context"
	"fmt"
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

func TestPaymentMadeScopeChequeAndRefundCount(t *testing.T) {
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

	group, company, branch, other, loc, otherLoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	customer, user := uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "PS" + strings.ToUpper(uuid.NewString()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Payment scope group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Payment scope', 'x')`, user, "ps-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Payment scope co', 'Payment scope co', 'INR', 4, '')`, []any{company, group, code}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{typ, sub}},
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
	must(`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
		SELECT gen_random_uuid(), $1,
		       lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'),
		       make_date(y, 4, 1), make_date(y + 1, 3, 31)
		  FROM generate_series(2022, CASE WHEN extract(month FROM current_date) < 4
		       THEN extract(year FROM current_date)::int - 1 ELSE extract(year FROM current_date)::int END) AS y`, company)
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Scope yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Scope other', '{"state":"Maharashtra"}')`, otherLoc, group, "Z"+code[1:])
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Scope branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Other branch', 'branch', '{"state":"Maharashtra"}')`, other, company, otherLoc, "Z"+code[1:])
	must(`INSERT INTO customers (id, company_id, code, name, state_code, credit_days) VALUES ($1, $2, 'PSC1', 'Scope customer', '27', 0)`, customer, company)

	var cash uuid.UUID
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, company); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, company).Scan(&cash)
	})
	if err != nil {
		t.Fatal(err)
	}

	base := finance.PaymentMade{Company: company, Branch: branch, Party: customer, Account: cash, User: user, Date: tax.Today(), Mode: "cash"}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		in := base
		in.Kind, in.Amount, in.Mode, in.IdempotencyKey = finance.MadeReceipt, 1000, "cheque", uuid.New()
		_, err := finance.PostPaymentMade(ctx, tx, in)
		return err
	})
	if err == nil {
		t.Fatal("cheque without a number was accepted")
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		in := base
		in.Kind, in.Amount, in.Mode, in.InstrumentNo, in.IdempotencyKey = finance.MadeReceipt, 1000, "cheque", strings.Repeat("C", 41), uuid.New()
		_, err := finance.PostPaymentMade(ctx, tx, in)
		return err
	})
	if err == nil {
		t.Fatal("cheque number longer than 40 characters was accepted")
	}
	var cheque finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		in := base
		in.Kind, in.Amount, in.Mode, in.InstrumentNo, in.InstrumentDate, in.Reference, in.IdempotencyKey = finance.MadeReceipt, 1000, "cheque", "  CHQ-1  ", tax.Today().Format(tax.DateLayout), "REF-1", uuid.New()
		var err error
		cheque, err = finance.PostPaymentMade(ctx, tx, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var inst, ref string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(instrument_no, ''), COALESCE(reference, '') FROM payments WHERE id = $1`, cheque.ID).Scan(&inst, &ref); err != nil {
		t.Fatal(err)
	}
	if inst != "CHQ-1" || ref != "REF-1" {
		t.Fatalf("cheque %s ref %s", inst, ref)
	}
	var cashPay finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		in := base
		in.Kind, in.Amount, in.Mode, in.InstrumentNo, in.IdempotencyKey = finance.MadeReceipt, 1000, "cash", "SHOULD-CLEAR", uuid.New()
		var err error
		cashPay, err = finance.PostPaymentMade(ctx, tx, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COALESCE(instrument_no, '') FROM payments WHERE id = $1`, cashPay.ID).Scan(&inst); err != nil {
		t.Fatal(err)
	}
	if inst != "" {
		t.Fatalf("cash kept instrument %s", inst)
	}

	otherReceipt := uuid.New()
	must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, 'receipt', 'customer', $4, 'Scope customer', $5, $6, CURRENT_DATE, 20, 'cash', 'posted', $7, $7, now())`,
		otherReceipt, company, other, customer, cash, code+"/RC/OB", user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		in := base
		in.Kind, in.Amount, in.IdempotencyKey = finance.MadeRefund, 1000, uuid.New()
		in.Allocations = []finance.MadeAllocation{{DocID: otherReceipt, Amount: 1000}}
		_, err := finance.PostPaymentMade(ctx, tx, in)
		return err
	})
	if err == nil {
		t.Fatal("refund settled a receipt from another branch")
	}

	for _, n := range []int{64, 65, 257} {
		ids := make([]uuid.UUID, n)
		allocs := make([]finance.MadeAllocation, n)
		for i := 0; i < n; i++ {
			ids[i] = uuid.New()
			must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
				VALUES ($1, $2, $3, 'receipt', 'customer', $4, 'Scope customer', $5, $6, CURRENT_DATE, 1, 'cash', 'posted', $7, $7, now())`,
				ids[i], company, branch, customer, cash, fmt.Sprintf("%s/RC/%d/%d", code, n, i), user)
			allocs[i] = finance.MadeAllocation{DocID: ids[i], Amount: 100}
		}
		key := uuid.New()
		var posted finance.PostedPaymentMade
		err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			in := base
			in.Kind, in.Amount, in.IdempotencyKey, in.Allocations = finance.MadeRefund, int64(n*100+50), key, allocs
			var err error
			posted, err = finance.PostPaymentMade(ctx, tx, in)
			return err
		})
		if err != nil {
			t.Fatalf("%d refunds: %v", n, err)
		}
		if len(posted.IDs) != n+1 {
			t.Fatalf("%d refunds wrote %d journals", n, len(posted.IDs))
		}
		var again finance.PostedPaymentMade
		err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			in := base
			in.Kind, in.Amount, in.IdempotencyKey, in.Allocations = finance.MadeRefund, int64(n*100+50), key, allocs
			var err error
			again, err = finance.PostPaymentMade(ctx, tx, in)
			return err
		})
		if err != nil || !again.Replay || len(again.IDs) != n+1 || again.OnAccount != 50 {
			t.Fatalf("%d refund retry %+v %v", n, again, err)
		}
	}
}
