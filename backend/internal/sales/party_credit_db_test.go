package sales_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/sales"
	"spjerp/internal/testdb"
)

func TestPartyCreditHold(t *testing.T) {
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

	group, company, branch, loc, customer, cash, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "HLD" + strings.ToUpper(uuid.NewString()[:1])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Credit hold group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Credit hold', 'x')`, user, "credit-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, 'CHLD', 'Credit hold co', 'Credit hold co', 'INR', 4, '')`, []any{company, group}},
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
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'CHLD', 'Credit yard', '{"state":"Maharashtra"}')`, loc, group)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'CHLD', 'Credit branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc)
	must(`INSERT INTO customers (id, company_id, code, name, state_code, credit_days, credit_limit) VALUES ($1, $2, 'CHLC', 'Credit customer', '27', 30, 100)`, customer, company)
	must(`INSERT INTO customers (id, company_id, code, name, state_code, credit_days) VALUES ($1, $2, 'CHLH', 'Cash customer', '27', 0)`, cash, company)

	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	hold := func(cust uuid.UUID, on time.Time, add int64, doc uuid.UUID, consume bool) string {
		t.Helper()
		var msg string
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			msg, err = sales.PartyCreditHold(ctx, tx, company, cust, on, add, doc, consume)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	if msg := hold(cash, day, 50000, uuid.Nil, false); msg != "" {
		t.Fatalf("cash customer held: %s", msg)
	}
	if msg := hold(customer, day, 4000, uuid.Nil, false); msg != "" {
		t.Fatalf("bill inside the limit held: %s", msg)
	}
	if msg := hold(customer, day, 10001, uuid.Nil, false); msg == "" {
		t.Fatal("bill over the credit limit was allowed")
	}

	inv := uuid.New()
	must(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
		place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at, invoice_no)
		VALUES ($1, $2, $3, $4, $5, $6, $7, '{}', '27', 'intra', 100, 0, 0, 0, 0, 100, 'posted', $8, $8, now(), 'CHLD-1')`,
		inv, company, branch, typ, day.AddDate(0, 0, -70), day.AddDate(0, 0, -61), customer, user)
	if msg := hold(customer, day, 100, uuid.Nil, false); msg == "" {
		t.Fatal("bill overdue by 61 days was allowed")
	}
	must(`UPDATE sales_invoices SET due_date = $2 WHERE id = $1`, inv, day.AddDate(0, 0, -60))
	must(`UPDATE customers SET credit_limit = NULL WHERE id = $1`, customer)
	if msg := hold(customer, day, 100, uuid.Nil, false); msg != "" {
		t.Fatalf("bill overdue by 60 days was held: %s", msg)
	}
	must(`UPDATE customers SET credit_limit = 200 WHERE id = $1`, customer)
	must(`UPDATE sales_invoices SET amount_paid = 40 WHERE id = $1`, inv)
	if msg := hold(customer, day, 4000, uuid.Nil, false); msg != "" {
		t.Fatalf("partial settlement still held a bill inside the limit: %s", msg)
	}
	must(`UPDATE sales_invoices SET amount_paid = 0, due_date = $2 WHERE id = $1`, inv, day.AddDate(0, 0, -61))

	if msg := hold(customer, day, 100, uuid.Nil, false); msg == "" {
		t.Fatal("overdue bill was allowed without an override")
	}
	must(`INSERT INTO party_credit_overrides (id, company_id, customer_id, reason, created_by) VALUES ($1, $2, $3, 'one bill', $4)`,
		uuid.New(), company, customer, user)
	doc := uuid.New()
	if msg := hold(customer, day, 100, doc, true); msg != "" {
		t.Fatalf("override refused: %s", msg)
	}
	if msg := hold(customer, day, 100, uuid.New(), true); msg == "" {
		t.Fatal("used override allowed a second bill")
	}

	must(`UPDATE customers SET credit_blocked = true, credit_block_reason = 'manual' WHERE id = $1`, customer)
	must(`UPDATE sales_invoices SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = 'test' WHERE id = $1`, inv, user)
	if msg := hold(customer, day, 100, uuid.Nil, false); msg == "" {
		t.Fatal("manual block was allowed")
	}

	must(`UPDATE customers SET credit_blocked = false, credit_limit = 50 WHERE id = $1`, customer)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			defer tx.Rollback(ctx)
			msg, err := sales.PartyCreditHold(ctx, tx, company, customer, day, 4000, uuid.Nil, false)
			if err != nil {
				t.Error(err)
				return
			}
			if msg == "" {
				// Keep the lock until the other check has started, then post a bill that fills the limit.
				time.Sleep(50 * time.Millisecond)
				id := uuid.New()
				if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
					place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at, invoice_no)
					VALUES ($1, $2, $3, $4, $5, $6, $7, '{}', '27', 'intra', 40, 0, 0, 0, 0, 40, 'posted', $8, $8, now(), $9)`,
					id, company, branch, typ, day, day.AddDate(0, 0, 30), customer, user, "CHLD-"+id.String()[:8]); err != nil {
					t.Error(err)
					return
				}
				if err := tx.Commit(ctx); err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != 1 {
		t.Fatalf("concurrent bills inside one limit: %d allowed", allowed)
	}
}
