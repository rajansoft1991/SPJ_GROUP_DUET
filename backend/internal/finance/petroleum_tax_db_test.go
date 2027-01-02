package finance

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/ledger"
	"spjerp/internal/purchase"
	"spjerp/internal/testdb"
)

func TestPetroleumTaxHandoffs(t *testing.T) {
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

	group, company, branch, loc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	supplier, user := uuid.New(), uuid.New()
	fuel, lube, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	bill := uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	code := "TX" + strings.ToUpper(uuid.NewString()[:2])
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Tax group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Tax', 'x')`, user, "tx-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Tax co', 'Tax co', 'INR', 4, '')`, []any{company, group, code}},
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
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Tax yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Tax branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'TXS1', 'Oil company', '27')`, supplier, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate, gst_supply) VALUES ($1, $2, 'TXF1', 'Fuel', 'goods', '2710', 'LTR', 100, 0, 'non_gst')`, fuel, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate, gst_supply) VALUES ($1, $2, 'TXL1', 'Lubricant', 'goods', '2710', 'LTR', 100, 18, 'taxable')`, lube, company)

	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return ledger.EnsureChart(ctx, tx, company)
	}); err != nil {
		t.Fatal(err)
	}

	must(`INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,CURRENT_DATE,$5,'{"name":"Oil company"}',$6,CURRENT_DATE,'2627',CURRENT_DATE,'27','intra',100000,0,0,0,0,100000,'draft',$7)`,
		bill, company, branch, typ, supplier, "OMC-"+code, user)
	must(`INSERT INTO purchase_bill_lines (bill_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, $3, 'Fuel', '2710', 1000, 'LTR', 100, 100000, 0, 0, 0, 0, 100000)`, bill, company, fuel)

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return purchase.RecordBillWithholding(ctx, tx, company, bill, "194Q", "0.10", "100000", "", false)
	})
	if err == nil || !strings.Contains(err.Error(), "not marked") {
		t.Fatalf("withholding without the buyer setting: %v", err)
	}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := purchase.SetGoodsPurchaseBuyer(ctx, tx, company, true); err != nil {
			return err
		}
		if err := purchase.RecordBillWithholding(ctx, tx, company, bill, "194Q", "0.10", "100000", "", true); err == nil {
			t.Fatal("seller-collected tax was withheld again")
		}
		return purchase.RecordBillWithholding(ctx, tx, company, bill, "194Q", "0.10", "100000", "", false)
	}); err != nil {
		t.Fatal(err)
	}
	var tds string
	if err := pool.QueryRow(ctx, `SELECT tds_amount::text FROM purchase_bills WHERE id = $1`, bill).Scan(&tds); err != nil {
		t.Fatal(err)
	}
	if tds != "100.00" {
		t.Fatalf("withheld %s", tds)
	}
	must(`UPDATE purchase_bills SET status = 'posted', bill_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, bill, code+"-PB", user)
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return ledger.PurchaseBill(ctx, tx, bill, user)
	}); err != nil {
		t.Fatal(err)
	}
	var payable, withheld string
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(sum(l.credit - l.debit) FILTER (WHERE a.system_key = 'payables'), 0)::numeric(18,2)::text,
		       COALESCE(sum(l.credit - l.debit) FILTER (WHERE a.system_key = 'tds_payable'), 0)::numeric(18,2)::text
		  FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		 WHERE e.source = 'purchase.bill' AND e.source_id = $1`, bill).Scan(&payable, &withheld); err != nil {
		t.Fatal(err)
	}
	if payable != "99900.00" || withheld != "100.00" {
		t.Fatalf("payables %s tds %s", payable, withheld)
	}

	pay := uuid.New()
	must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_date, amount, mode, status, created_by, tds_section, tds_rate, tds_base, tds_amount)
		SELECT $1, $2, $3, 'payment', 'supplier', $4, 'Oil company', a.id, CURRENT_DATE, 99900, 'cash', 'draft', $5, '194Q', 0.10, 100000, 100
		  FROM accounts a WHERE a.company_id = $2 AND a.system_key = 'cash'`, pay, company, branch, supplier, user)
	must(`INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1, $2, 'purchase.bill', $3, 99900)`, pay, company, bill)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return refuseBillWithholdingAgain(&req{ctx: ctx, company: company}, tx, pay)
	})
	if err == nil || !strings.Contains(err.Error(), "already withheld") {
		t.Fatalf("second withholding: %v", err)
	}
}
