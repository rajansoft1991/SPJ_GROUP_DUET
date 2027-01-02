package finance_test

import (
	"context"
	"errors"
	"strings"
	"sync"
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

func TestPaymentMadeBillWise(t *testing.T) {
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
	supplier, otherSupplier, customer, employee, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	item, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	bill1, bill2, otherBill := uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	code := "PM" + strings.ToUpper(uuid.NewString()[:2])
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Payment made group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Payment made', 'x')`, user, "pm-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Payment made co', 'Payment made co', 'INR', 4, '')`, []any{company, group, code}},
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
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Payment yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Payment branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'PMS1', 'Pump supplier', '27')`, supplier, company)
	must(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'PMS2', 'Other supplier', '27')`, otherSupplier, company)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'PMC1', 'Pump customer', '27')`, customer, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate) VALUES ($1, $2, 'PMI1', 'Fee', 'service', '9967', 'NOS', 100, 0)`, item, company)
	must(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'PME1', 'Pump staff', CURRENT_DATE, $4)`, employee, company, branch, user)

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
	insertBill := func(id, party uuid.UUID, no string) {
		must(`INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,$5,CURRENT_DATE,$6,'{}',$7,CURRENT_DATE,'2627',CURRENT_DATE,'27','intra',100,0,0,0,0,100,'posted',$8,$8,now())`,
			id, company, branch, typ, no, party, "S-"+no, user)
	}
	insertBill(bill1, supplier, code+"-B1")
	insertBill(bill2, supplier, code+"-B2")
	insertBill(otherBill, otherSupplier, code+"-B3")

	var open []finance.EligibleMadeDoc
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		open, err = finance.EligiblePaymentMade(ctx, tx, company, branch, finance.MadeSupplier, supplier)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 2 {
		t.Fatalf("eligible bills %d", len(open))
	}

	paid := func(id uuid.UUID) string {
		t.Helper()
		var got string
		if err := pool.QueryRow(ctx, `SELECT amount_paid::text FROM purchase_bills WHERE id = $1`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	refuse := func(in finance.PaymentMade, code string) {
		t.Helper()
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			_, err := finance.PostPaymentMade(ctx, tx, in)
			return err
		})
		var made *finance.PaymentMadeError
		if !errors.As(err, &made) || made.Code != code {
			t.Fatalf("want %s, got %v", code, err)
		}
	}

	base := finance.PaymentMade{
		Company: company, Branch: branch, Account: cash, User: user, Date: tax.Today(), Mode: "cash",
	}
	mismatch := base
	mismatch.Kind, mismatch.Party, mismatch.Amount, mismatch.IdempotencyKey = finance.MadeSupplier, supplier, 10000, uuid.New()
	mismatch.Allocations = []finance.MadeAllocation{{DocID: otherBill, Amount: 10000}}
	refuse(mismatch, "party_mismatch")
	if paid(otherBill) != "0.00" {
		t.Fatal("mismatched bill was settled")
	}

	over := base
	over.Kind, over.Party, over.Amount, over.IdempotencyKey = finance.MadeSupplier, supplier, 10000, uuid.New()
	over.Allocations = []finance.MadeAllocation{{DocID: bill1, Amount: 10001}}
	refuse(over, "overpayment")
	if paid(bill1) != "0.00" {
		t.Fatal("overpayment settled the bill")
	}

	key := uuid.New()
	pay := base
	pay.Kind, pay.Party, pay.Amount, pay.IdempotencyKey = finance.MadeSupplier, supplier, 15000, key
	pay.Allocations = []finance.MadeAllocation{{DocID: bill1, Amount: 10000}, {DocID: bill2, Amount: 4000}}
	var posted finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		posted, err = finance.PostPaymentMade(ctx, tx, pay)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if posted.Allocated != 14000 || posted.OnAccount != 1000 || posted.Number == "" {
		t.Fatalf("posted %+v", posted)
	}
	if paid(bill1) != "100.00" || paid(bill2) != "40.00" {
		t.Fatalf("paid %s %s", paid(bill1), paid(bill2))
	}

	var again finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		again, err = finance.PostPaymentMade(ctx, tx, pay)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !again.Replay || again.ID != posted.ID || paid(bill2) != "40.00" {
		t.Fatalf("retry %+v paid %s", again, paid(bill2))
	}

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, company, posted.ID, user, finance.MadeSupplier, "Payment reversed", tax.Today())
	})
	if err != nil {
		t.Fatal(err)
	}
	if paid(bill1) != "0.00" || paid(bill2) != "0.00" {
		t.Fatalf("cancel left %s %s", paid(bill1), paid(bill2))
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, company, posted.ID, user, finance.MadeSupplier, "Payment reversed", tax.Today())
	})
	if err != nil {
		t.Fatal(err)
	}

	raceBill := uuid.New()
	insertBill(raceBill, supplier, code+"-B4")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			in := base
			in.Kind, in.Party, in.Amount, in.IdempotencyKey = finance.MadeSupplier, supplier, 10000, uuid.New()
			in.Allocations = []finance.MadeAllocation{{DocID: raceBill, Amount: 10000}}
			errs <- db.WithTx(ctx, pool, func(tx pgx.Tx) error {
				_, err := finance.PostPaymentMade(ctx, tx, in)
				return err
			})
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	var ok, failed int
	for err := range errs {
		if err == nil {
			ok++
			continue
		}
		var made *finance.PaymentMadeError
		if !errors.As(err, &made) || made.Code != "overpayment" {
			t.Fatalf("race: %v", err)
		}
		failed++
	}
	if ok != 1 || failed != 1 || paid(raceBill) != "100.00" {
		t.Fatalf("race ok %d failed %d paid %s", ok, failed, paid(raceBill))
	}

	var inv sales.PostedInvoice
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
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
	receipt := base
	receipt.Kind, receipt.Party, receipt.Amount, receipt.IdempotencyKey = finance.MadeReceipt, customer, 4000, uuid.New()
	receipt.Allocations = []finance.MadeAllocation{{DocID: inv.ID, Amount: 4000}}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.PostPaymentMade(ctx, tx, receipt)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var invPaid string
	if err := pool.QueryRow(ctx, `SELECT amount_paid::text FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&invPaid); err != nil {
		t.Fatal(err)
	}
	if invPaid != "40.00" {
		t.Fatalf("credit receipt paid %s", invPaid)
	}

	advance := uuid.New()
	must(`INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, 'receipt', 'customer', $4, 'Pump customer', $5, $6, CURRENT_DATE, 40, 'cash', 'posted', $7, $7, now())`,
		advance, company, branch, customer, cash, code+"/RC/ADV", user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return ledger.Payment(ctx, tx, advance, user)
	})
	if err != nil {
		t.Fatal(err)
	}
	refund := base
	refund.Kind, refund.Party, refund.Amount, refund.IdempotencyKey = finance.MadeRefund, customer, 2500, uuid.New()
	refund.Allocations = []finance.MadeAllocation{{DocID: advance, Amount: 2500}}
	var refunded finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		refunded, err = finance.PostPaymentMade(ctx, tx, refund)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var vtype string
	var refundOf uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT voucher_type, refund_payment_id FROM journal_entries WHERE id = $1`, refunded.ID).Scan(&vtype, &refundOf); err != nil {
		t.Fatal(err)
	}
	if vtype != "RF" || refundOf != advance || refunded.Allocated != 2500 {
		t.Fatalf("refund %s %s %+v", vtype, refundOf, refunded)
	}
	var left []finance.EligibleMadeDoc
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		left, err = finance.EligiblePaymentMade(ctx, tx, company, branch, finance.MadeRefund, customer)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range left {
		if d.ID == advance {
			found = true
			if d.Outstanding != 1500 {
				t.Fatalf("advance left %d", d.Outstanding)
			}
		}
	}
	if !found {
		t.Fatal("receipt advance missing after partial refund")
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return finance.CancelPaymentMade(ctx, tx, company, refunded.ID, user, finance.MadeRefund, "Refund reversed", tax.Today())
	})
	if err != nil {
		t.Fatal(err)
	}

	staff := base
	staff.Kind, staff.Party, staff.Amount, staff.IdempotencyKey = finance.MadeAdvance, employee, 5000, uuid.New()
	staff.Allocations = []finance.MadeAllocation{{DocID: bill1, Amount: 1000}}
	refuse(staff, "unsupported")
	staff.Allocations = nil
	var advanced finance.PostedPaymentMade
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		advanced, err = finance.PostPaymentMade(ctx, tx, staff)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var advances int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_lines l JOIN accounts a ON a.id = l.account_id
		WHERE l.entry_id = $1 AND a.system_key = 'salary_advances' AND l.debit = 50.00`, advanced.ID).Scan(&advances); err != nil {
		t.Fatal(err)
	}
	if advances != 1 {
		t.Fatal("employee advance was not posted to salary advances")
	}
	var none []finance.EligibleMadeDoc
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		none, err = finance.EligiblePaymentMade(ctx, tx, company, branch, finance.MadeAdvance, employee)
		return err
	})
	if err != nil || len(none) != 0 {
		t.Fatalf("employee documents %v %v", none, err)
	}
}
