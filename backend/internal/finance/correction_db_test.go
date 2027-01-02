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
	"spjerp/internal/sales"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

func TestCorrectionSafetyReceipt(t *testing.T) {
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

	group, company, branch, otherBranch, loc, otherLoc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	customer, item, user, receipt := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	code := "CR" + strings.ToUpper(uuid.NewString()[:2])
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Receipt correction group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Receipt correction', 'x')`, user, "cr-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Receipt correction co', 'Receipt correction co', 'INR', 4, '')`, []any{company, group, code}},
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
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Receipt yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Other yard', '{"state":"Maharashtra"}')`, otherLoc, group, code[:3]+"B")
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Receipt branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Other branch', 'branch', '{"state":"Maharashtra"}')`, otherBranch, company, otherLoc, code[:3]+"B")
	must(`INSERT INTO customers (id, company_id, code, name, state_code, credit_days) VALUES ($1, $2, 'CRRC', 'Receipt customer', '27', 0)`, customer, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate) VALUES ($1, $2, 'CRRS', 'Fee', 'service', '9967', 'NOS', 100, 0)`, item, company)

	var inv, otherInv sales.PostedInvoice
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := ledger.EnsureChart(ctx, tx, company); err != nil {
			return err
		}
		var err error
		inv, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: company, Branch: branch, BusinessType: typ, Customer: customer, User: user,
			Date: tax.Today(), IdempotencyKey: uuid.New(),
			Lines: []sales.PluginLine{{ItemID: item, Qty: 1000, Rate: 100000}},
		})
		if err != nil {
			return err
		}
		otherInv, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: company, Branch: otherBranch, BusinessType: typ, Customer: customer, User: user,
			Date: tax.Today(), IdempotencyKey: uuid.New(),
			Lines: []sales.PluginLine{{ItemID: item, Qty: 1000, Rate: 100000}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var cash uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND group_code = 'cash_bank' ORDER BY code LIMIT 1`, company).Scan(&cash); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, 'receipt', 'customer', $4, 'Receipt customer', $5, 'CRRC/RC/1', CURRENT_DATE, 1000, 'cash', 'posted', $6, $6, now())`,
		receipt, company, branch, customer, cash, user)
	must(`INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1, $2, 'sales.invoice', $3, 400)`, receipt, company, inv.ID)
	must(`UPDATE sales_invoices SET amount_paid = 400 WHERE id = $1`, inv.ID)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return ledger.Payment(ctx, tx, receipt, user)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, finance.PaymentMade{
			Company: company, Branch: branch, Kind: finance.MadeRefund, Party: customer, Account: cash, User: user,
			Date: tax.Today(), Amount: 40000, Mode: "cash", IdempotencyKey: uuid.New(),
			Allocations: []finance.MadeAllocation{{DocID: receipt, Amount: 40000}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	var version int
	if err := pool.QueryRow(ctx, `SELECT version FROM payments WHERE id = $1`, receipt).Scan(&version); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.AmendReceipt(ctx, tx, receipt, 50000, []finance.AmendAllocation{{DocID: inv.ID, Amount: 20000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Cut below refund", ExpectedVersion: version,
		})
		return err
	})
	var amendErr *ledger.AmendError
	if !errors.As(err, &amendErr) || amendErr.Code != "over_allocated" {
		t.Fatalf("refunded advance: %v", err)
	}

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.AmendReceipt(ctx, tx, receipt, 100000, []finance.AmendAllocation{{DocID: otherInv.ID, Amount: 10000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: uuid.New(), Reason: "Other branch bill", ExpectedVersion: version,
		})
		return err
	})
	if !errors.As(err, &amendErr) || amendErr.Code != "validation" {
		t.Fatalf("other branch: %v", err)
	}

	key := uuid.New()
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.AmendReceipt(ctx, tx, receipt, 100000, []finance.AmendAllocation{{DocID: inv.ID, Amount: 40000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: key, Reason: "Keep allocation", ExpectedVersion: version,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocation_events WHERE payment_id = $1`, receipt).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events < 2 {
		t.Fatalf("allocation events %d", events)
	}
	var paid, amount string
	if err := pool.QueryRow(ctx, `SELECT amount_paid::text FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&paid); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT amount::text FROM payments WHERE id = $1`, receipt).Scan(&amount); err != nil {
		t.Fatal(err)
	}
	if paid != "400.00" || amount != "1000.00" {
		t.Fatalf("paid %s amount %s", paid, amount)
	}
	var bank string
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(sum(l.debit - l.credit), 0)::text FROM journal_lines l
		  JOIN journal_entries e ON e.id = l.entry_id
		 WHERE e.source = 'finance.payment' AND e.source_id = $1 AND e.reversal_of IS NULL AND l.account_id = $2`, receipt, cash).Scan(&bank); err != nil {
		t.Fatal(err)
	}
	if bank != "1000.00" {
		t.Fatalf("bank %s", bank)
	}

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.AmendReceipt(ctx, tx, receipt, 100000, []finance.AmendAllocation{{DocID: inv.ID, Amount: 40000}}, ledger.AmendMeta{
			Company: company, User: user, RequestKey: key, Reason: "Keep allocation", ExpectedVersion: version,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var eventsAfter int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocation_events WHERE payment_id = $1`, receipt).Scan(&eventsAfter); err != nil {
		t.Fatal(err)
	}
	if eventsAfter != events {
		t.Fatalf("retry wrote events %d -> %d", events, eventsAfter)
	}

	madeKey := uuid.New()
	var receiptMade finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		receiptMade, err = finance.PostPaymentMade(ctx, tx, finance.PaymentMade{
			Company: company, Branch: branch, Kind: finance.MadeReceipt, Party: customer, Account: cash, User: user,
			Date: tax.Today(), Amount: 1000, Mode: "cash", IdempotencyKey: madeKey,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, finance.PaymentMade{
			Company: company, Branch: branch, Kind: finance.MadeRefund, Party: customer, Account: cash, User: user,
			Date: tax.Today(), Amount: 1000, Mode: "cash", IdempotencyKey: madeKey,
		})
		return err
	})
	var madeErr *finance.PaymentMadeError
	if !errors.As(err, &madeErr) || madeErr.Code != "idempotency_conflict" {
		t.Fatalf("receipt key reused for refund: %v", err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, company, inv.ID, user, finance.MadeReceipt, "Wrong target", tax.Today())
	})
	if err == nil {
		t.Fatal("invoice id cancelled as a receipt")
	}
	journal := uuid.New()
	var income uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'sales_services'`, company).Scan(&income); err != nil {
		if err := pool.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND nature = 'income' ORDER BY code LIMIT 1`, company).Scan(&income); err != nil {
			t.Fatal(err)
		}
	}
	jtx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jtx.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_no, entry_date, narration, total, status, created_by, posted_by, posted_at, voucher_type)
		VALUES ($1, $2, $3, 'manual', 'CRRC/JV/9', CURRENT_DATE, 'Manual', 10, 'posted', $4, $4, now(), 'JV')`, journal, company, branch, user); err != nil {
		_ = jtx.Rollback(ctx)
		t.Fatal(err)
	}
	if _, err := jtx.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit) VALUES ($1, 1, $2, $3, $4, 10, 0), ($1, 2, $2, $3, $5, 0, 10)`, journal, company, branch, cash, income); err != nil {
		_ = jtx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := jtx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, company, journal, user, finance.MadeRefund, "Unrelated journal", tax.Today())
	})
	if !errors.As(err, &madeErr) || madeErr.Code != "validation" {
		t.Fatalf("unrelated journal: %v", err)
	}

	refundKey := uuid.New()
	var refunded finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		refunded, err = finance.PostPaymentMade(ctx, tx, finance.PaymentMade{
			Company: company, Branch: branch, Kind: finance.MadeRefund, Party: customer, Account: cash, User: user,
			Date: tax.Today(), Amount: 1500, Mode: "cash", IdempotencyKey: refundKey,
			Allocations: []finance.MadeAllocation{{DocID: receiptMade.ID, Amount: 1000}},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(refunded.IDs) != 2 {
		t.Fatalf("refund journals %d", len(refunded.IDs))
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := finance.CancelPaymentMade(ctx, tx, company, refunded.ID, user, finance.MadeRefund, "Rollback refunds", tax.Today()); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var live int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE id = ANY($1) AND status = 'posted'`, refunded.IDs).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 2 {
		t.Fatalf("rollback left %d refunds posted", live)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, company, refunded.ID, user, finance.MadeRefund, "Cancel refunds", tax.Today())
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE id = ANY($1) AND status = 'posted'`, refunded.IDs).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 0 {
		t.Fatalf("refund cancel left %d posted", live)
	}
}
