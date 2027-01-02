package finance_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/finance"
	"spjerp/internal/ledger"
	"spjerp/internal/sales"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

func TestAmendReceiptInPlace(t *testing.T) {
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

	group, company, branch, loc, customer, item, user, cash, receipt := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	code := "AR" + strings.ToUpper(uuid.NewString()[:2])
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Receipt amend group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Receipt amend', 'x')`, user, "amrc-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Receipt amend co', 'Receipt amend co', 'INR', 4, '')`, []any{company, group, code}},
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
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Receipt yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Receipt branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'AMRR', 'Receipt customer', '27')`, customer, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate) VALUES ($1, $2, 'AMRS', 'Fee', 'service', '9967', 'NOS', 100, 0)`, item, company)

	var inv sales.PostedInvoice
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, company); err != nil {
			return err
		}
		var err error
		inv, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: company, Branch: branch, BusinessType: typ, Customer: customer, User: user,
			Date: tax.Today(), IdempotencyKey: uuid.New(),
			Lines: []sales.PluginLine{{ItemID: item, Qty: 1000, Rate: 10000}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key)
		SELECT $1, $2, '1199', 'Amend cash', 'cash_bank', 'asset', NULL
		 WHERE NOT EXISTS (SELECT 1 FROM accounts WHERE id = $1)`, cash, company)
	if err := pool.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, company).Scan(&cash); err != nil {
		// Fall back to the first cash account created with the chart.
		if err := pool.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND group_code = 'cash_bank' ORDER BY code LIMIT 1`, company).Scan(&cash); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, 'receipt', 'customer', $4, 'Receipt customer', $5, 'AMRC/RC/1', CURRENT_DATE, 40, 'cash', 'posted', $6, $6, now())`,
		receipt, company, branch, customer, cash, user)
	must(`INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1, $2, 'sales.invoice', $3, 40)`, receipt, company, inv.ID)
	must(`UPDATE sales_invoices SET amount_paid = 40 WHERE id = $1`, inv.ID)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return ledger.Payment(ctx, tx, receipt, user)
	})
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := pool.QueryRow(ctx, `SELECT version FROM payments WHERE id = $1`, receipt).Scan(&version); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.AmendReceipt(ctx, tx, receipt, 3000, []finance.AmendAllocation{{DocID: inv.ID, Amount: 3000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Receipt amount corrected", ExpectedVersion: version,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var amount, paid, number string
	if err := pool.QueryRow(ctx, `SELECT amount::text, payment_no FROM payments WHERE id = $1`, receipt).Scan(&amount, &number); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT amount_paid::text FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&paid); err != nil {
		t.Fatal(err)
	}
	if amount != "30.00" || paid != "30.00" || number != "AMRC/RC/1" {
		t.Fatalf("receipt %s paid %s number %s", amount, paid, number)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.AmendReceipt(ctx, tx, receipt, 2000, []finance.AmendAllocation{{DocID: inv.ID, Amount: 5000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Too much allocated", ExpectedVersion: version + 1,
		})
		return err
	})
	if err == nil {
		t.Fatal("allocation above the receipt was accepted")
	}
}
