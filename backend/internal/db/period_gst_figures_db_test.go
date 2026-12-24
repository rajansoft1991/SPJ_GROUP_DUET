package db

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFiledGSTFigures(t *testing.T) {
	pool := periodDB(t)
	ctx := context.Background()
	user := uuid.New()
	group, company := uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	loc, branch := uuid.New(), uuid.New()
	cust := uuid.New()
	gstA, gstB := "10ABCDE1234F1Z5", "10ABCDE1234F2Z4"
	inv := uuid.New()

	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'figures@example.com', 'Figures', 'x')`, user)
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNF', 'Figures')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, typ, sub)
	tx0, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx0.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1, $2, 'SYNF', 'Figures', 'Figures', $3, 'INR', 4)`, company, group, gstA); err != nil {
		t.Fatal(err)
	}
	if _, err := tx0.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, company, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx0.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'HOMA', 'A', '{"state":"10"}')`, loc, group)
	must(`INSERT INTO branches (id, company_id, code, name, location_id, gstin, address)
	      VALUES ($1, $2, 'HOMA', 'A', $3, $4, '{"state":"10"}')`, branch, company, loc, gstA)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'C1', 'Buyer', '10')`, cust, company)

	postInvoice := func(id uuid.UUID, day, hsn string) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
			customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $6, $7, '{"name":"Buyer"}', '10', 'intra', 100, 9, 9, 0, 0, 118, 'posted', $8)`,
			id, company, branch, typ, "HOMA/"+id.String()[:8], day, cust, user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, 1, $2, 'Goods', $3, 1, 'NOS', 100, 100, 18, 9, 9, 0, 118)`, id, company, hsn); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	postInvoice(inv, "2026-06-15", "1001")
	var stored string
	if err := pool.QueryRow(ctx, `SELECT gstin FROM sales_invoices WHERE id = $1`, inv).Scan(&stored); err != nil || stored != gstA {
		t.Fatalf("snapshot %q %v", stored, err)
	}

	filing := uuid.New()
	fileGST(t, pool, filing, company, gstA, "2026-06-01", "2026-06-30", `{"taxable":"100"}`, user)

	refused := func(q string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, q, args...)
		if err == nil {
			t.Fatalf("filed change succeeded: %s", q)
		}
		if !strings.Contains(err.Error(), "GST period is filed") && !strings.Contains(err.Error(), "gst_period_filed") {
			t.Fatalf("unexpected refusal: %v", err)
		}
	}

	refused(`UPDATE sales_invoice_lines SET hsn_code = '9999' WHERE invoice_id = $1`, inv)
	var hsn string
	if err := pool.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, inv).Scan(&hsn); err != nil || hsn != "1001" {
		t.Fatalf("hsn kept %s %v", hsn, err)
	}
	refused(`INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1, 2, $2, 'Extra', '1001', 1, 'NOS', 1, 1, 0, 0, 0, 0, 1)`, inv, company)
	refused(`DELETE FROM sales_invoice_lines WHERE invoice_id = $1`, inv)

	if _, err := pool.Exec(ctx, `UPDATE sales_invoices SET print_count = print_count + 1 WHERE id = $1`, inv); err != nil {
		t.Fatalf("reprint: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sales_invoices SET amount_paid = amount_paid + 10 WHERE id = $1`, inv); err != nil {
		t.Fatalf("settlement: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sales_invoices SET amount_paid = amount_paid - 10 WHERE id = $1`, inv); err != nil {
		t.Fatalf("settlement reversal: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sales_invoices SET amount_credited = amount_credited + 5 WHERE id = $1`, inv); err != nil {
		t.Fatalf("credit: %v", err)
	}
	refused(`UPDATE sales_invoices SET print_count = print_count + 1, invoice_date = '2026-07-01' WHERE id = $1`, inv)
	refused(`UPDATE sales_invoices SET invoice_date = '2026-07-01' WHERE id = $1`, inv)

	must(`UPDATE branches SET gstin = $2 WHERE id = $1`, branch, gstB)
	must(`UPDATE companies SET tax_id = $2 WHERE id = $1`, company, gstB)
	refused(`UPDATE sales_invoices SET invoice_date = '2026-07-01' WHERE id = $1`, inv)
	if err := pool.QueryRow(ctx, `SELECT gstin FROM sales_invoices WHERE id = $1`, inv).Scan(&stored); err != nil || stored != gstA {
		t.Fatalf("historical gstin %q %v", stored, err)
	}

	july := uuid.New()
	postInvoice(july, "2026-07-02", "1001")
	if _, err := pool.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '1002' WHERE invoice_id = $1`, july); err != nil {
		t.Fatalf("open period line: %v", err)
	}

	draft := uuid.New()
	must(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1, $2, $3, $4, '2026-06-18', '2026-06-18', $5, '{"name":"Buyer"}', '10', 'intra', 100, 9, 9, 0, 0, 118, 'draft', $6)`,
		draft, company, branch, typ, cust, user)
	must(`INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, 'Draft', '1001', 1, 'NOS', 100, 100, 18, 9, 9, 0, 118)`, draft, company)
	must(`UPDATE sales_invoice_lines SET hsn_code = '1008' WHERE invoice_id = $1`, draft)

	julyInv := uuid.New()
	postInvoice(julyInv, "2026-07-03", "1001")
	must(`UPDATE sales_invoice_lines SET line_no = 2 WHERE invoice_id = $1`, julyInv)
	refused(`UPDATE sales_invoice_lines SET invoice_id = $1 WHERE invoice_id = $2`, inv, julyInv)

	correction := uuid.New()
	approve := func(id uuid.UUID, gstin, reason string) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
		      VALUES ($1, $2, $3, $4, $5, $6, 'sales_invoice_lines')`, id, filing, company, gstin, reason, user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id) VALUES ($1, $2, 'sales_invoices', $3)`, id, company, inv); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	approve(correction, gstA, "Adviser correction")
	wrong := uuid.New()
	approve(wrong, gstB, "Wrong GSTIN")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, wrong.String(), user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '1003' WHERE invoice_id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("wrong GSTIN correction was accepted")
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '1003' WHERE invoice_id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("approved correction: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE gst_corrections SET reason = 'changed' WHERE id = $1`, correction); err == nil {
		t.Fatal("correction audit was edited")
	}

	legacy := uuid.New()
	must(`ALTER TABLE sales_invoices DISABLE TRIGGER document_gstin_snapshot`)
	must(`ALTER TABLE sales_invoices DISABLE TRIGGER gst_period_filed`)
	must(`INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, gstin)
		VALUES ($1, $2, $3, $4, 'LEGACY', '2026-06-19', '2026-06-19', $5, '{"name":"Buyer"}', '10', 'intra', 100, 9, 9, 0, 0, 118, 'posted', $6, NULL)`,
		legacy, company, branch, typ, cust, user)
	must(`ALTER TABLE sales_invoices ENABLE TRIGGER gst_period_filed`)
	must(`ALTER TABLE sales_invoices ENABLE TRIGGER document_gstin_snapshot`)
	var legacyGSTIN *string
	if err := pool.QueryRow(ctx, `SELECT gstin FROM sales_invoices WHERE id = $1`, legacy).Scan(&legacyGSTIN); err != nil || legacyGSTIN != nil {
		t.Fatalf("legacy gstin guessed: %v %v", legacyGSTIN, err)
	}
	refused(`UPDATE sales_invoices SET invoice_date = '2026-07-04' WHERE id = $1`, legacy)

	var closedThrough *time.Time
	if err := pool.QueryRow(ctx, `SELECT max(end_date) FROM fiscal_closings WHERE company_id = $1 AND reopened_at IS NULL`, company).Scan(&closedThrough); err != nil {
		t.Fatal(err)
	}
	if closedThrough != nil {
		t.Fatal("books were already closed")
	}
	must(`INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
	      VALUES ($1, $2, '2627', '2026-04-01', '2027-03-31', 0, $3)`, uuid.New(), company, user)
	if err := pool.QueryRow(ctx, `SELECT max(end_date) FROM fiscal_closings WHERE company_id = $1 AND reopened_at IS NULL`, company).Scan(&closedThrough); err != nil || closedThrough == nil {
		t.Fatalf("annual lock %v %v", closedThrough, err)
	}
	julyDay := time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC)
	if closedThrough != nil && !julyDay.After(*closedThrough) {
		// Same rule as ledger.CheckOpen: a date on or before the closed year stays locked.
	} else {
		t.Fatal("annual lock left July open")
	}
	if _, err := pool.Exec(ctx, `UPDATE sales_invoices SET print_count = print_count + 1 WHERE id = $1`, july); err != nil {
		t.Fatalf("reprint after annual close row: %v", err)
	}

	testPurchaseNoteAndRetry(t, pool, company, branch, typ, user, gstB)
	testConcurrentFiling(t, pool, company, branch, typ, user, cust)
}

func testPurchaseNoteAndRetry(t *testing.T, pool *pgxpool.Pool, company, branch, typ, user uuid.UUID, gstin string) {
	t.Helper()
	ctx := context.Background()
	sup := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'S1', 'Seller', '10')`, sup, company); err != nil {
		t.Fatal(err)
	}
	bill := uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier,
		supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
		subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1, $2, $3, $4, 'PB1', '2026-08-10', $5, '{"name":"Seller"}', 'SINV1', '2026-08-10', '2627', '2026-08-10', '10', 'intra',
		100, 9, 9, 0, 0, 118, 'posted', $6)`, bill, company, branch, typ, sup, user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase_bill_lines (bill_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, 'Goods', '1001', 1, 'NOS', 100, 100, 18, 9, 9, 0, 118)`, bill, company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	fileGST(t, pool, uuid.New(), company, gstin, "2026-08-01", "2026-08-31", `{"taxable":"100"}`, user)
	if _, err := pool.Exec(ctx, `UPDATE purchase_bill_lines SET hsn_code = '9999' WHERE bill_id = $1`, bill); err == nil {
		t.Fatal("filed purchase HSN changed")
	}
	if _, err := pool.Exec(ctx, `UPDATE purchase_bills SET print_count = print_count + 1 WHERE id = $1`, bill); err != nil {
		t.Fatalf("purchase reprint: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE purchase_bills SET amount_paid = amount_paid + 10 WHERE id = $1`, bill); err != nil {
		t.Fatalf("purchase settlement: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE purchase_bill_lines SET hsn_code = '9999' WHERE bill_id = $1`, bill); err == nil {
		t.Fatal("retry changed a filed purchase HSN")
	}
}

func testConcurrentFiling(t *testing.T, pool *pgxpool.Pool, company, branch, typ, user, cust uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	var gstin string
	if err := pool.QueryRow(ctx, `SELECT gstin FROM branches WHERE id = $1`, branch).Scan(&gstin); err != nil {
		t.Fatal(err)
	}
	inv := uuid.New()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		tx, err := pool.Begin(ctx)
		if err != nil {
			done <- err
			return
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
			customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
			VALUES ($1, $2, $3, $4, 'RACE', '2026-09-10', '2026-09-10', $5, '{"name":"Buyer"}', '10', 'intra', 100, 9, 9, 0, 0, 118, 'posted', $6)`,
			inv, company, branch, typ, cust, user); err != nil {
			done <- err
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, 1, $2, 'Goods', '1001', 1, 'NOS', 100, 100, 18, 9, 9, 0, 118)`, inv, company); err != nil {
			done <- err
			return
		}
		close(started)
		<-release
		done <- tx.Commit(ctx)
	}()
	<-started
	filed := make(chan error, 1)
	pidCh := make(chan int, 1)
	go func() {
		tx, err := pool.Begin(ctx)
		if err != nil {
			pidCh <- 0
			filed <- err
			return
		}
		defer tx.Rollback(ctx)
		var filingPID int
		if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&filingPID); err != nil {
			pidCh <- 0
			filed <- err
			return
		}
		pidCh <- filingPID
		if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1, $2, '2026-09-01', '2026-09-30')`, company, gstin); err != nil {
			filed <- err
			return
		}
		_, err = tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1, $2, $3, '2026-09-01', '2026-09-30', '{"taxable":"100"}', $4)`, uuid.New(), company, gstin, user)
		if err != nil {
			filed <- err
			return
		}
		filed <- tx.Commit(ctx)
	}()
	filingPID := <-pidCh
	deadline := time.Now().Add(3 * time.Second)
	for {
		var waiting bool
		if filingPID != 0 {
			_ = pool.QueryRow(ctx, `SELECT COALESCE(wait_event_type, '') = 'Lock' FROM pg_stat_activity WHERE pid = $1`, filingPID).Scan(&waiting)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("filing did not wait for the open post")
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("open post: %v", err)
	}
	if err := <-filed; err != nil {
		t.Fatalf("filing after the post committed: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, inv); err == nil {
		t.Fatal("line changed after the filing committed")
	}
}
