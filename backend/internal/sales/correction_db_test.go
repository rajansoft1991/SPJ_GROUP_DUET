package sales_test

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

func TestCorrectionSafetySales(t *testing.T) {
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

	f := seedSale(t, pool)
	post := func(key uuid.UUID, lines []sales.PluginLine, treatment string) sales.PostedInvoice {
		t.Helper()
		var posted sales.PostedInvoice
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			var err error
			posted, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
				Company: f.company, Branch: f.branch, BusinessType: f.typ, Customer: f.customer, User: f.user,
				Date: tax.Today(), IdempotencyKey: key, TaxTreatment: treatment, Lines: lines,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return posted
	}

	fuel := []sales.PluginLine{{ItemID: f.fuel, Description: "Fuel", Qty: 10000, Rate: 10000}}
	key := uuid.New()
	inv := post(key, fuel, "")
	var again sales.PostedInvoice
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		again, err = sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: f.company, Branch: f.branch, Customer: f.customer, User: f.user,
			IdempotencyKey: key, Lines: fuel,
		})
		return err
	})
	if err != nil || !again.Replay || again.ID != inv.ID || again.Status != "posted" {
		t.Fatalf("same intent replay %+v %v", again, err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: f.company, Branch: f.branch, Customer: f.other, User: f.user,
			Date: tax.Today(), IdempotencyKey: key, Lines: fuel,
		})
		return err
	})
	var invErr *sales.InvoiceError
	if !errors.As(err, &invErr) || invErr.Code != "idempotency_conflict" {
		t.Fatalf("different party: %v", err)
	}

	var version int
	if err := pool.QueryRow(ctx, `SELECT version FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	amendKey := uuid.New()
	var first ledger.Amendment
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		first, err = sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: f.fuel, Qty: 15000, Rate: 10000}}, ledger.AmendMeta{
			Company: f.company, User: f.user, RequestKey: amendKey, Reason: "Meter corrected", ExpectedVersion: version,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var replay ledger.Amendment
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		replay, err = sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: f.fuel, Qty: 15000, Rate: 10000}}, ledger.AmendMeta{
			Company: f.company, User: f.user, RequestKey: amendKey, Reason: "Meter corrected", ExpectedVersion: version,
		})
		return err
	})
	if err != nil || !replay.Replay || replay.ID != first.ID {
		t.Fatalf("amend retry after version change %+v %v", replay, err)
	}

	receipt := uuid.New()
	f.must(t, `INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, 'receipt', 'customer', $4, 'Sale customer', $5, 'CORR/RC/1', CURRENT_DATE, 10, 'cash', 'posted', $6, $6, now())`,
		receipt, f.company, f.branch, f.customer, f.cash, f.user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := finance.AmendReceipt(ctx, tx, receipt, 1000, nil, ledger.AmendMeta{
			Company: f.company, User: f.user, RequestKey: amendKey, Reason: "Wrong document", ExpectedVersion: 1,
		})
		return err
	})
	var amendErr *ledger.AmendError
	if !errors.As(err, &amendErr) || amendErr.Code != "idempotency_conflict" {
		t.Fatalf("cross document key: %v", err)
	}
	if strings.Contains(err.Error(), inv.Number) {
		t.Fatal("conflict returned the other document")
	}

	mixedKey := uuid.New()
	mixed := post(mixedKey, []sales.PluginLine{
		{ItemID: f.fuel, Qty: 1000, Rate: 10000},
		{ItemID: f.service, Qty: 1000, Rate: 5000},
	}, "mixed")
	rows, err := pool.Query(ctx, `SELECT tax_treatment FROM sales_invoice_lines WHERE invoice_id = $1 ORDER BY line_no`, mixed.ID)
	if err != nil {
		t.Fatal(err)
	}
	var treats []string
	for rows.Next() {
		var tr string
		if err := rows.Scan(&tr); err != nil {
			t.Fatal(err)
		}
		treats = append(treats, tr)
	}
	rows.Close()
	if len(treats) != 2 || treats[0] != "non_gst" || treats[1] != "taxable" {
		t.Fatalf("mixed lines %v", treats)
	}
	var header string
	if err := pool.QueryRow(ctx, `SELECT tax_treatment FROM sales_invoices WHERE id = $1`, mixed.ID).Scan(&header); err != nil {
		t.Fatal(err)
	}
	if header != "mixed" {
		t.Fatalf("header %s", header)
	}

	rc := post(uuid.New(), []sales.PluginLine{{ItemID: f.service, Qty: 1000, Rate: 10000}}, "reverse_charge")
	var rcVer int
	if err := pool.QueryRow(ctx, `SELECT version FROM sales_invoices WHERE id = $1`, rc.ID).Scan(&rcVer); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.AmendSalesInvoice(ctx, tx, rc.ID, []sales.AmendLine{{ItemID: f.service, Qty: 2000, Rate: 10000}}, ledger.AmendMeta{
			Company: f.company, User: f.user, RequestKey: uuid.New(), Reason: "Quantity corrected", ExpectedVersion: rcVer,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var gst string
	var lineTreat string
	if err := pool.QueryRow(ctx, `SELECT (cgst + sgst + igst)::text, tax_treatment FROM sales_invoice_lines WHERE invoice_id = $1`, rc.ID).Scan(&gst, &lineTreat); err != nil {
		t.Fatal(err)
	}
	if gst != "0.00" || lineTreat != "reverse_charge" {
		t.Fatalf("reverse charge line gst %s treatment %s", gst, lineTreat)
	}
	var outTax string
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(sum(l.credit), 0)::text FROM journal_lines l
		  JOIN journal_entries e ON e.id = l.entry_id
		  JOIN accounts a ON a.id = l.account_id
		 WHERE e.source_id = $1 AND e.reversal_of IS NULL AND a.system_key IN ('output_cgst', 'output_sgst', 'output_igst')`, rc.ID).Scan(&outTax); err != nil {
		t.Fatal(err)
	}
	if outTax != "0.00" && outTax != "0" {
		t.Fatalf("reverse charge journal tax %s", outTax)
	}

	bos := post(uuid.New(), []sales.PluginLine{{ItemID: f.service, Qty: 1000, Rate: 8000}}, "bill_of_supply")
	if err := pool.QueryRow(ctx, `SELECT tax_treatment FROM sales_invoice_lines WHERE invoice_id = $1`, bos.ID).Scan(&lineTreat); err != nil {
		t.Fatal(err)
	}
	if lineTreat != "bill_of_supply" {
		t.Fatalf("bill of supply line %s", lineTreat)
	}

	f.must(t, `UPDATE items SET gst_rate = 5, name = 'Changed fuel' WHERE id = $1`, f.fuel)
	var keepVer int
	var keepDesc, keepRate string
	if err := pool.QueryRow(ctx, `SELECT version FROM sales_invoices WHERE id = $1`, inv.ID).Scan(&keepVer); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.AmendSalesInvoice(ctx, tx, inv.ID, []sales.AmendLine{{ItemID: f.fuel, Qty: 8000, Rate: 10000}}, ledger.AmendMeta{
			Company: f.company, User: f.user, RequestKey: uuid.New(), Reason: "Keep history", ExpectedVersion: keepVer,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT description, gst_rate::text FROM sales_invoice_lines WHERE invoice_id = $1`, inv.ID).Scan(&keepDesc, &keepRate); err != nil {
		t.Fatal(err)
	}
	if keepDesc != "Fuel" || keepRate != "0.00" {
		t.Fatalf("history desc %s rate %s", keepDesc, keepRate)
	}

	ewbInv := post(uuid.New(), fuel, "")
	f.must(t, `INSERT INTO ewaybills (id, company_id, branch_id, doc_type, doc_id, doc_no, doc_date, status, mode, ewb_no, distance_km, trans_mode, payload, created_by)
		VALUES ($1, $2, $3, 'sales.invoice', $4, $5, CURRENT_DATE, 'generated', 'sandbox', '123456789012', 10, '1', '{}', $6)`,
		uuid.New(), f.company, f.branch, ewbInv.ID, ewbInv.Number, f.user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return sales.CancelPluginInvoice(ctx, tx, f.company, ewbInv.ID, f.user, "Owner cancel", tax.Today(), true)
	})
	if !errors.As(err, &invErr) || invErr.Code != "ewaybill_active" {
		t.Fatalf("eway guard: %v", err)
	}

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return sales.CancelPluginInvoice(ctx, tx, f.company, inv.ID, f.user, "Cancel posted", tax.Today(), true)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
			Company: f.company, Branch: f.branch, Customer: f.customer, User: f.user,
			Date: tax.Today(), IdempotencyKey: key, Lines: fuel,
		})
		return err
	})
	if !errors.As(err, &invErr) || invErr.Code != "cancelled" {
		t.Fatalf("cancelled replay: %v", err)
	}
	var st sales.InvoiceStatus
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		st, err = sales.PluginInvoiceStatus(ctx, tx, f.company, inv.ID)
		return err
	})
	if err != nil || st.Status != "cancelled" {
		t.Fatalf("status %+v %v", st, err)
	}

	lost := uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
		Company: f.company, Branch: f.branch, Customer: f.customer, User: f.user,
		Date: tax.Today(), IdempotencyKey: lost, Lines: []sales.PluginLine{{ItemID: f.service, Qty: 1000, Rate: 1000}},
	}); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE idempotency_key = $1`, lost).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("rollback left an invoice")
	}
	posted := post(lost, []sales.PluginLine{{ItemID: f.service, Qty: 1000, Rate: 1000}}, "")
	if posted.Replay {
		t.Fatal("retry after rollback replayed a missing invoice")
	}

	race := uuid.New()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	ids := make([]uuid.UUID, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
				got, err := sales.PostPluginInvoice(ctx, tx, sales.PluginInvoice{
					Company: f.company, Branch: f.branch, Customer: f.customer, User: f.user,
					Date: tax.Today(), IdempotencyKey: race, Lines: []sales.PluginLine{{ItemID: f.service, Qty: 1000, Rate: 2000}},
				})
				ids[i] = got.ID
				return err
			})
		}(i)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || ids[0] != ids[1] || ids[0] == uuid.Nil {
		t.Fatalf("concurrent retry %v %v %s %s", errs[0], errs[1], ids[0], ids[1])
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE idempotency_key = $1`, race).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("concurrent invoices %d", n)
	}

	f.must(t, `UPDATE customers SET credit_days = 15, credit_limit = 100000 WHERE id = $1`, f.customer)
	held := post(uuid.New(), []sales.PluginLine{{ItemID: f.service, Qty: 1000, Rate: 4000}}, "")
	f.must(t, `UPDATE customers SET credit_limit = 50 WHERE id = $1`, f.customer)
	var heldVer int
	if err := pool.QueryRow(ctx, `SELECT version FROM sales_invoices WHERE id = $1`, held.ID).Scan(&heldVer); err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := sales.AmendSalesInvoice(ctx, tx, held.ID, []sales.AmendLine{{ItemID: f.service, Qty: 1000, Rate: 20000}}, ledger.AmendMeta{
			Company: f.company, User: f.user, RequestKey: uuid.New(), Reason: "Exposure increased", ExpectedVersion: heldVer,
		})
		return err
	})
	if !errors.As(err, &invErr) || invErr.Code != "party_held" {
		t.Fatalf("credit hold: %v", err)
	}
}

type saleFix struct {
	company, branch, customer, other, fuel, service, user, cash, typ uuid.UUID
	pool                                                             *pgxpool.Pool
}

func (f saleFix) must(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

func seedSale(t *testing.T, pool *pgxpool.Pool) saleFix {
	t.Helper()
	ctx := context.Background()
	f := saleFix{company: uuid.New(), branch: uuid.New(), customer: uuid.New(), other: uuid.New(), fuel: uuid.New(), service: uuid.New(), user: uuid.New(), cash: uuid.New(), typ: uuid.New(), pool: pool}
	group, loc, cat, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	code := "CS" + strings.ToUpper(uuid.NewString()[:2])
	f.must(t, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Correction group')`, group, code)
	f.must(t, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Correction', 'x')`, f.user, "corr-"+f.user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Correction co', 'Correction co', 'INR', 4, '')`, []any{f.company, group, code}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{f.typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{f.company, f.typ}},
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
	f.must(t, `INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Correction yard', '{"state":"Maharashtra"}')`, loc, group, code)
	f.must(t, `INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Correction branch', 'branch', '{"state":"Maharashtra"}')`, f.branch, f.company, loc, code)
	f.must(t, `INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'CSC1', 'Sale customer', '27')`, f.customer, f.company)
	f.must(t, `INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'CSC2', 'Other customer', '27')`, f.other, f.company)
	f.must(t, `INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, purchase_price, gst_rate, gst_supply) VALUES ($1, $2, 'CSF', 'Fuel', 'goods', '2710', 'LTR', 100, 80, 0, 'non_gst')`, f.fuel, f.company)
	f.must(t, `INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate, gst_supply) VALUES ($1, $2, 'CSS', 'Delivery', 'service', '9965', 'NOS', 50, 18, 'taxable')`, f.service, f.company)
	f.must(t, `INSERT INTO stock_costs (company_id, branch_id, item_id, qty, value, last_rate) VALUES ($1, $2, $3, 200, 16000, 80)`, f.company, f.branch, f.fuel)
	f.must(t, `INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, value, narration, created_by)
		VALUES ($1, $2, $3, CURRENT_DATE, 'inventory.stock_adjustment', $4, 'OPEN', 1, 200, 80, 16000, 'Opening', $5)`, f.company, f.branch, f.fuel, uuid.New(), f.user)
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return ledger.EnsureChart(ctx, tx, f.company)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM accounts WHERE company_id = $1 AND group_code = 'cash_bank' ORDER BY code LIMIT 1`, f.company).Scan(&f.cash); err != nil {
		t.Fatal(err)
	}
	return f
}
