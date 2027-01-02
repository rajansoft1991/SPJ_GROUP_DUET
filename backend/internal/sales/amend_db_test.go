package sales_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/ledger"
	"spjerp/internal/sales"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

func TestAmendPostedSaleInPlace(t *testing.T) {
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
	code := "AM" + strings.ToUpper(uuid.NewString()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Amend group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Amend', 'x')`, user, "amend-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Amend co', 'Amend co', 'INR', 4, '')`, []any{company, group, code}},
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
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Amend yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Amend branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'AMNC', 'Amend customer', '27')`, customer, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, purchase_price, gst_rate) VALUES ($1, $2, 'AMNF', 'Fuel', 'goods', '2710', 'LTR', 100, 80, 18)`, item, company)
	must(`INSERT INTO stock_costs (company_id, branch_id, item_id, qty, value, last_rate) VALUES ($1, $2, $3, 100, 8000, 80)`, company, branch, item)
	must(`INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, value, narration, created_by)
		VALUES ($1, $2, $3, CURRENT_DATE, 'inventory.stock_adjustment', $4, 'OPEN', 1, 100, 80, 8000, 'Opening', $5)`, company, branch, item, uuid.New(), user)

	post := func(qty int64) sales.PostedInvoice {
		t.Helper()
		var posted sales.PostedInvoice
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			posted, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
				Company: company, Branch: branch, BusinessType: typ, Customer: customer, User: user,
				Date: tax.Today(), IdempotencyKey: uuid.New(),
				Lines: []sales.PluginLine{{ItemID: item, Description: "Fuel", Qty: qty, Rate: 10000}},
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return posted
	}
	inv := post(10000) // 10 L
	var version int
	if err := pool.QueryRow(ctx, `SELECT version FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	amend := func(qty int64, ver int, key uuid.UUID) ledger.Amendment {
		t.Helper()
		var got ledger.Amendment
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			got, err = sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: item, Qty: qty, Rate: 10000}}, ledger.AmendMeta{
				Company: company, User: user, RequestKey: key, Reason: "Meter slip corrected", Shift: "S1", Round: "2", ExpectedVersion: ver,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	firstKey := uuid.New()
	first := amend(15000, version, firstKey)
	var number string
	var total string
	var ver2 int
	if err := pool.QueryRow(ctx, `SELECT invoice_no, total::text, version FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&number, &total, &ver2); err != nil {
		t.Fatal(err)
	}
	if number != inv.Number {
		t.Fatalf("number changed %s -> %s", inv.Number, number)
	}
	replay := amend(15000, version, firstKey)
	if !replay.Replay || replay.ID != first.ID {
		t.Fatalf("retry wrote another amendment: %+v", replay)
	}
	second := amend(8000, ver2, uuid.New())
	if second.ID == first.ID {
		t.Fatal("second correction reused the first record")
	}
	var qty string
	var n int
	if err := pool.QueryRow(ctx, `SELECT quantity::text FROM sales_invoice_lines WHERE invoice_id = $1`, inv.ID).Scan(&qty); err != nil {
		t.Fatal(err)
	}
	if qty != "8.000" {
		t.Fatalf("final qty %s", qty)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM voucher_amendments WHERE doc_id = $1`, inv.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("amendments %d", n)
	}
	var stockQty string
	if err := pool.QueryRow(ctx, `SELECT qty::text FROM stock_costs WHERE item_id = $1`, item).Scan(&stockQty); err != nil {
		t.Fatal(err)
	}
	if stockQty != "92.000" {
		t.Fatalf("stock %s", stockQty)
	}
	var journals int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source = 'sales.invoice' AND source_id = $1 AND reversal_of IS NULL AND status = 'posted'`, inv.ID).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	if journals != 1 {
		t.Fatalf("journals %d", journals)
	}
	var balanced bool
	if err := pool.QueryRow(ctx, `
		SELECT sum(debit) = sum(credit) FROM journal_lines l
		  JOIN journal_entries e ON e.id = l.entry_id
		 WHERE e.source_id = $1 AND e.reversal_of IS NULL`, inv.ID).Scan(&balanced); err != nil {
		t.Fatal(err)
	}
	if !balanced {
		t.Fatal("amended journal is not balanced")
	}
	var verRate int
	if err := pool.QueryRow(ctx, `SELECT version FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&verRate); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: item, Qty: 8000, Rate: 12000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Rate corrected", ExpectedVersion: verRate,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT qty::text FROM stock_costs WHERE item_id = $1`, item).Scan(&stockQty); err != nil {
		t.Fatal(err)
	}
	if stockQty != "92.000" {
		t.Fatalf("rate change moved stock to %s", stockQty)
	}

	must(`CREATE OR REPLACE FUNCTION amend_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced amend failure'; END $$`)
	must(`CREATE TRIGGER amend_fail BEFORE INSERT ON voucher_amendments FOR EACH ROW EXECUTE FUNCTION amend_fail()`)
	var verFail int
	if err := pool.QueryRow(ctx, `SELECT version, total::text FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&verFail, &total); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: item, Qty: 7000, Rate: 12000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Forced failure", ExpectedVersion: verFail,
		})
		return err
	})
	must(`DROP TRIGGER amend_fail ON voucher_amendments`)
	if err == nil {
		t.Fatal("forced failure was committed")
	}
	var totalAfter string
	var qtyAfter string
	if err := pool.QueryRow(ctx, `SELECT total::text FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&totalAfter); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT quantity::text FROM sales_invoice_lines WHERE invoice_id = $1`, inv.ID).Scan(&qtyAfter); err != nil {
		t.Fatal(err)
	}
	if totalAfter != total || qtyAfter != "8.000" {
		t.Fatalf("rollback left total %s qty %s", totalAfter, qtyAfter)
	}

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: item, Qty: 9000, Rate: 10000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Stale version", ExpectedVersion: ver2,
		})
		return err
	})
	var refused *ledger.AmendError
	var invErr *sales.InvoiceError
	if !errors.As(err, &refused) && !errors.As(err, &invErr) {
		t.Fatalf("stale version: %v", err)
	}

	must(`UPDATE sales_invoices SET status = 'cancelled' WHERE id = $1`, inv.ID)
	var ver3 int
	if err := pool.QueryRow(ctx, `SELECT version FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&ver3); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: item, Qty: 9000, Rate: 10000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Cancelled bill", ExpectedVersion: ver3,
		})
		return err
	})
	if err == nil {
		t.Fatal("cancelled invoice was amended")
	}
}
