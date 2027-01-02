package sales_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/sales"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

func TestPluginInvoicePostsOnceAndCancels(t *testing.T) {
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

	group, company, branch, loc, customer, item, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "P" + strings.ToUpper(company.String()[:3])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Plugin invoice group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Plugin invoice', 'x')`, user, "plugin-inv-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, 'PINV', 'Plugin invoice co', 'Plugin invoice co', 'INR', 4, '')`, []any{company, group}},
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
	if _, err := tx.Exec(ctx, `INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
		SELECT gen_random_uuid(), $1,
		       lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'),
		       make_date(y, 4, 1), make_date(y + 1, 3, 31)
		  FROM generate_series(2022, CASE WHEN extract(month FROM current_date) < 4
		       THEN extract(year FROM current_date)::int - 1 ELSE extract(year FROM current_date)::int END) AS y`, company); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'PINV', 'Plugin yard', '{"state":"Maharashtra"}')`, loc, group)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'PINV', 'Plugin branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'PINC', 'Plugin customer', '27')`, customer, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate) VALUES ($1, $2, 'PINS', 'Handling fee', 'service', '9967', 'NOS', 10, 18)`, item, company)

	key := uuid.New()
	var posted sales.PostedInvoice
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		posted, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: company, Branch: branch, BusinessType: typ, Customer: customer, User: user,
			Date: tax.Today(), Notes: "fee", IdempotencyKey: key,
			Lines: []sales.PluginLine{{ItemID: item, Description: "Handling", Qty: 1000, Rate: 1000}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if posted.Number == "" || posted.Replay {
		t.Fatalf("posted %+v", posted)
	}
	var again sales.PostedInvoice
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		again, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: company, Branch: branch, Customer: customer, User: user, IdempotencyKey: key,
			Lines: []sales.PluginLine{{ItemID: item, Qty: 1000, Rate: 1000}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !again.Replay || again.ID != posted.ID || again.Number != posted.Number {
		t.Fatalf("replay %+v", again)
	}
	var journals int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source = 'sales.invoice' AND source_id = $1 AND reversal_of IS NULL`, posted.ID).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	if journals != 1 {
		t.Fatalf("journals %d", journals)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return sales.CancelPluginInvoice(ctx, tx, company, posted.ID, user, "plugin cancel test", tax.Today(), true)
	})
	if err != nil {
		t.Fatal(err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM sales_invoices WHERE id = $1`, posted.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" {
		t.Fatalf("status %s", status)
	}
}
