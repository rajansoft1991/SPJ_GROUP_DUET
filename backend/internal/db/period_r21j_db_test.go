package db

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"spjerp/internal/testdb"
)

func TestR21JChildMoves(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()

	holdMove := func(t *testing.T, start, end string, move func(pgx.Tx) error) error {
		t.Helper()
		filer, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer filer.Rollback(ctx)
		if _, err := filer.Exec(ctx, `SELECT begin_gst_filing($1,$2,$3::date,$4::date)`, e.company, e.gst, start, end); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		pidc := make(chan int, 1)
		go func() {
			tx, err := e.pool.Begin(ctx)
			if err != nil {
				pidc <- 0
				done <- err
				return
			}
			defer tx.Rollback(ctx)
			var pid int
			_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
			pidc <- pid
			if err := move(tx); err != nil {
				done <- err
				return
			}
			done <- tx.Commit(ctx)
		}()
		waitLock(t, e.pool, <-pidc)
		if _, err := filer.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,$4::date,$5::date,'{"held":true}',$6)`, uuid.New(), e.company, e.gst, start, end, e.user); err != nil {
			t.Fatal(err)
		}
		if err := filer.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return <-done
	}

	aug := uuid.New()
	e.post(t, aug, "AUG-M", "2026-08-15", "1111")
	sepDraft := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'SEP-D','2026-09-15','2026-09-15',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		sepDraft, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if err := holdMove(t, "2026-08-01", "2026-08-31", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET invoice_id = $1 WHERE invoice_id = $2`, sepDraft, aug)
		return err
	}); err == nil {
		t.Fatal("posted August line moved onto a September draft while August was filing")
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoice_lines WHERE invoice_id = $1`, aug).Scan(&n); err != nil || n != 1 {
		t.Fatalf("August line left the filed invoice: %d %v", n, err)
	}

	postedSep := uuid.New()
	e.post(t, postedSep, "SEP-P", "2026-09-16", "1111")
	augDraft := uuid.New()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'AUG-D','2026-08-20','2026-08-20',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		augDraft, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Draft','1111',1,'NOS',100,100,18,9,9,0,118)`, augDraft, e.company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := holdMove(t, "2026-09-01", "2026-09-30", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET invoice_id = $1 WHERE invoice_id = $2`, postedSep, augDraft)
		return err
	}); err == nil {
		t.Fatal("draft line moved onto a September invoice while September was filing")
	}

	otherGST := "27ABCDE1234F1Z5"
	loc, branchB := uuid.New(), uuid.New()
	var group uuid.UUID
	if err := e.pool.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, e.company).Scan(&group); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO locations (id, group_id, code, name, address) VALUES ($1,$2,'HOMB','B','{"state":"27"}')`, loc, group); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO branches (id, company_id, code, name, location_id, gstin, address)
	      VALUES ($1,$2,'HOMB','B',$3,$4,'{"state":"27"}')`, branchB, e.company, loc, otherGST); err != nil {
		t.Fatal(err)
	}
	srcB := uuid.New()
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'OCT-B','2026-10-12','2026-10-12',$5,'{"name":"Buyer"}','27','intra',100,9,9,0,0,118,'posted',$6)`,
		srcB, e.company, branchB, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Goods','1111',1,'NOS',100,100,18,9,9,0,118)`, srcB, e.company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	dstDraft := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'NOV-D','2026-11-12','2026-11-12',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		dstDraft, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	filer, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filer.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-10-01','2026-10-31')`, e.company, otherGST); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	pidc := make(chan int, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			pidc <- 0
			done <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		pidc <- pid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET invoice_id = $1 WHERE invoice_id = $2`, dstDraft, srcB); err != nil {
			done <- err
			return
		}
		done <- tx.Commit(ctx)
	}()
	waitLock(t, e.pool, <-pidc)
	if _, err := filer.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-10-01','2026-10-31','{"held":true}',$4)`, uuid.New(), e.company, otherGST, e.user); err != nil {
		t.Fatal(err)
	}
	if err := filer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("line left the filing registration for another registration")
	}

	header := uuid.New()
	e.post(t, header, "DEC-H", "2026-12-08", "1111")
	if err := holdMove(t, "2026-12-01", "2026-12-31", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sales_invoices SET invoice_date = '2027-01-08', due_date = '2027-01-08' WHERE id = $1`, header)
		return err
	}); err == nil {
		t.Fatal("posted header left a period that was filing")
	}

	sup := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1,$2,'S1','Seller','10')`, sup, e.company); err != nil {
		t.Fatal(err)
	}
	bill, billDraft := uuid.New(), uuid.New()
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier,
		supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
		subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'PB-J','2027-02-10',$5,'{"name":"Seller"}','SINVJ','2027-02-10','2627','2027-02-10','10','intra',
		100,9,9,0,0,118,'posted',$6)`, bill, e.company, e.branch, e.typ, sup, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase_bill_lines (bill_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Goods','1111',1,'NOS',100,100,18,9,9,0,118)`, bill, e.company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier,
		supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
		subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'PB-D','2027-03-10',$5,'{"name":"Seller"}','SINVD','2027-03-10','2627','2027-03-10','10','intra',
		100,9,9,0,0,118,'draft',$6)`, billDraft, e.company, e.branch, e.typ, sup, e.user); err != nil {
		t.Fatal(err)
	}
	if err := holdMove(t, "2027-02-01", "2027-02-28", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE purchase_bill_lines SET bill_id = $1 WHERE bill_id = $2`, billDraft, bill)
		return err
	}); err == nil {
		t.Fatal("posted purchase line moved onto a draft while the bill period was filing")
	}
}

func TestR21JIsolation(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()
	inv := uuid.New()
	e.post(t, inv, "RR-J", "2026-11-15", "1111")

	for _, iso := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		tx, err := e.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso})
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-11-01','2026-11-30')`, e.company, e.gst)
		_ = tx.Rollback(ctx)
		if err == nil || !strings.Contains(err.Error(), "read committed") {
			t.Fatalf("%s filing was not rejected: %v", iso, err)
		}
		tx, err = e.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso})
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, inv)
		_ = tx.Rollback(ctx)
		if err == nil || !strings.Contains(err.Error(), "read committed") {
			t.Fatalf("%s line edit was not rejected: %v", iso, err)
		}
	}

	editor, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := editor.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	filed := make(chan string, 1)
	pidc := make(chan int, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			pidc <- 0
			filed <- err.Error()
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		pidc <- pid
		if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-11-01','2026-11-30')`, e.company, e.gst); err != nil {
			filed <- err.Error()
			return
		}
		var hsn string
		if err := tx.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, inv).Scan(&hsn); err != nil {
			filed <- err.Error()
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,'2026-11-01','2026-11-30',jsonb_build_object('hsn',$4::text),$5)`, uuid.New(), e.company, e.gst, hsn, e.user); err != nil {
			filed <- err.Error()
			return
		}
		if err := tx.Commit(ctx); err != nil {
			filed <- err.Error()
			return
		}
		filed <- hsn
	}()
	waitLock(t, e.pool, <-pidc)
	if err := editor.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := <-filed; got != "3333" {
		t.Fatalf("read committed filing saw %s", got)
	}

	later := uuid.New()
	e.post(t, later, "RR-L", "2026-12-15", "1111")
	hold, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-12-01','2026-12-31')`, e.company, e.gst); err != nil {
		t.Fatal(err)
	}
	editDone := make(chan error, 1)
	editPID := make(chan int, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			editPID <- 0
			editDone <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		editPID <- pid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, later); err != nil {
			editDone <- err
			return
		}
		editDone <- tx.Commit(ctx)
	}()
	waitLock(t, e.pool, <-editPID)
	if _, err := hold.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-12-01','2026-12-31','{"hsn":"1111"}',$4)`, uuid.New(), e.company, e.gst, e.user); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-editDone; err == nil {
		t.Fatal("line edit committed after the filing")
	}

	open := uuid.New()
	e.post(t, open, "JAN-O", "2027-01-15", "1111")
	busy, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Rollback(ctx)
	if _, err := busy.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-12-01','2026-12-31')`, e.company, e.gst); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '2222' WHERE invoice_id = $1`, open); err != nil {
		t.Fatalf("non-overlapping period blocked: %v", err)
	}
}

func TestR21JCorrectionFreeze(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()
	applier := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1,$2,'Apply','x')`, applier, applier.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	testDoc, other, third := uuid.New(), uuid.New(), uuid.New()
	e.post(t, testDoc, "TEST-J", "2026-06-15", "1111")
	e.post(t, other, "OTHER-J", "2026-06-16", "1111")
	e.post(t, third, "THIRD-J", "2026-06-17", "1111")
	retryDoc := uuid.New()
	e.post(t, retryDoc, "RETRY-J", "2026-06-18", "1111")
	if _, err := e.pool.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,2,$2,'Second','1111',1,'NOS',1,1,0,0,0,0,1)`, testDoc, e.company); err != nil {
		t.Fatal(err)
	}
	filing := uuid.New()
	fileGST(t, e.pool, filing, e.company, e.gst, "2026-06-01", "2026-06-30", `{"hsn":"1111"}`, e.user)

	approve := func(docs ...uuid.UUID) uuid.UUID {
		t.Helper()
		id := uuid.New()
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
		      VALUES ($1,$2,$3,$4,'HSN correction',$5,'sales_invoice_lines')`, id, filing, e.company, e.gst, e.user); err != nil {
			t.Fatal(err)
		}
		for _, doc := range docs {
			if _, err := tx.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id)
			      VALUES ($1,$2,'sales_invoices',$3)`, id, e.company, doc); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return id
	}
	apply := func(correction, doc, actor uuid.UUID, hsn string) error {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), actor.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = $2 WHERE invoice_id = $1`, doc, hsn); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}

	scoped := approve(testDoc)
	if err := apply(scoped, other, applier, "2222"); err == nil {
		t.Fatal("OTHER changed before it was approved")
	}
	if err := apply(scoped, testDoc, applier, "2222"); err != nil {
		t.Fatalf("approved TEST correction: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id)
	      VALUES ($1,$2,'sales_invoices',$3)`, scoped, e.company, other); err == nil {
		t.Fatal("late target was added to a used approval")
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO gst_correction_operations (correction_id, company_id, operation)
	      VALUES ($1,$2,'sales_invoices')`, scoped, e.company); err == nil {
		t.Fatal("late operation was added to a used approval")
	}
	if err := apply(scoped, other, applier, "2222"); err == nil {
		t.Fatal("OTHER changed after a late target attempt")
	}
	var approved, applied uuid.UUID
	var changes int
	if err := e.pool.QueryRow(ctx, `SELECT approved_by, applied_by, jsonb_array_length(evidence->'changes')
	      FROM gst_correction_applications WHERE correction_id = $1`, scoped).Scan(&approved, &applied, &changes); err != nil {
		t.Fatal(err)
	}
	if approved != e.user || applied != applier || changes != 2 {
		t.Fatalf("evidence approver %s applier %s changes %d", approved, applied, changes)
	}
	var hsn string
	if err := e.pool.QueryRow(ctx, `SELECT evidence->'changes'->0->'after'->>'hsn_code' FROM gst_correction_applications WHERE correction_id = $1`, scoped).Scan(&hsn); err != nil || hsn != "2222" {
		t.Fatalf("line change evidence %s %v", hsn, err)
	}

	multi := approve(other, third)
	if err := apply(multi, other, applier, "2222"); err != nil {
		t.Fatalf("preapproved OTHER: %v", err)
	}
	if err := apply(multi, third, applier, "2222"); err != nil {
		t.Fatalf("preapproved THIRD: %v", err)
	}

	retry := approve(retryDoc)
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, retry.String(), applier.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '2222' WHERE invoice_id = $1`, retryDoc); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := apply(retry, retryDoc, applier, "2222"); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}

	late := approve(retryDoc)
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			done <- err
			return
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, late.String(), applier.String()); err != nil {
			done <- err
			return
		}
		close(started)
		<-release
		done <- tx.Commit(ctx)
	}()
	<-started
	_, addErr := e.pool.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id)
	      VALUES ($1,$2,'sales_invoices',$3)`, late, e.company, other)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if addErr == nil {
		t.Fatal("concurrent target insert extended a frozen approval")
	}
}

func TestR21JDownGuard(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)

	open := func(prefix string) (string, *pgxpool.Pool) {
		t.Helper()
		name := prefix + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
		if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(base)
		if err != nil {
			t.Fatal(err)
		}
		u.Path = "/" + name
		if err := Migrate(u.String()); err != nil {
			t.Fatal(err)
		}
		pool, err := pgxpool.New(ctx, u.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			pool.Close()
			_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		})
		return u.String(), pool
	}
	down := func(dsn string) error {
		sqlDB, err := sql.Open("pgx", dsn)
		if err != nil {
			return err
		}
		defer sqlDB.Close()
		goose.SetBaseFS(migrations)
		goose.SetLogger(goose.NopLogger())
		if err := goose.SetDialect("postgres"); err != nil {
			return err
		}
		return goose.DownTo(sqlDB, "migrations", 58)
	}

	cleanDSN, clean := open("spj_r21j_clean_")
	clean.Close()
	if err := down(cleanDSN); err != nil {
		t.Fatalf("clean down: %v", err)
	}
	var version int64
	sqlDB, err := sql.Open("pgx", cleanDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.QueryRow(`SELECT version_id FROM goose_db_version WHERE is_applied ORDER BY id DESC LIMIT 1`).Scan(&version); err != nil || version != 58 {
		t.Fatalf("clean down version %d %v", version, err)
	}
	var targets int
	if err := sqlDB.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'gst_correction_targets'`).Scan(&targets); err != nil || targets != 0 {
		t.Fatalf("clean down left targets %d %v", targets, err)
	}
	sqlDB.Close()

	dsn, pool := open("spj_r21j_full_")
	user, group, company := uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	gst := "10ABCDE1234F1Z5"
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1,'full@example.com','Full','x')`, user)
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1,'FULL','Full')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,'TRADE','Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,'WHOLE','Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,'WHOLESALE','Wholesale')`, typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1,$2,'FULL','Full','Full',$3,'INR',4)`, company, group, gst); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, company, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	filing, correction := uuid.New(), uuid.New()
	fileGST(t, pool, filing, company, gst, "2026-06-01", "2026-06-30", `{"hsn":"1111"}`, user)
	must(`INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
	      VALUES ($1,$2,$3,$4,'Keep approval',$5,'sales_invoice_lines')`, correction, filing, company, gst, user)
	pool.Close()
	if err := down(dsn); err == nil || !strings.Contains(err.Error(), "preserve GST correction history") {
		t.Fatalf("populated down: %v", err)
	}
	sqlDB, err = sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var kept int
	if err := sqlDB.QueryRow(`SELECT count(*) FROM gst_corrections WHERE id = $1`, correction).Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("populated down dropped the approval: %d %v", kept, err)
	}
	if err := sqlDB.QueryRow(`SELECT version_id FROM goose_db_version WHERE is_applied ORDER BY id DESC LIMIT 1`).Scan(&version); err != nil || version != 59 {
		t.Fatalf("populated down version %d %v", version, err)
	}
	if err := sqlDB.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'gst_correction_targets'`).Scan(&targets); err != nil || targets != 1 {
		t.Fatalf("populated down dropped scope: %d %v", targets, err)
	}
}

func TestR21JUpgradeKeepsLegacyApproval(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_r21j_up_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	sqlDB, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpTo(sqlDB, "migrations", 58); err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	user, group, company := uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	gst := "10ABCDE1234F1Z5"
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1,'leg@example.com','Leg','x')`, user)
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1,'LEGY','Leg')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,'TRADE','Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,'WHOLE','Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,'WHOLESALE','Wholesale')`, typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1,$2,'LEGY','Leg','Leg',$3,'INR',4)`, company, group, gst); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, company, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	filing, correction := uuid.New(), uuid.New()
	must(`INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-06-01','2026-06-30','{"hsn":"1111"}',$4)`, filing, company, gst, user)
	must(`INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by)
	      VALUES ($1,$2,$3,$4,'Old approval',$5)`, correction, filing, company, gst, user)
	if err := Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	sqlDB, err = sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := goose.DownTo(sqlDB, "migrations", 58); err == nil || !strings.Contains(err.Error(), "preserve GST correction history") {
		t.Fatalf("legacy approval down: %v", err)
	}
	var kept int
	if err := sqlDB.QueryRow(`SELECT count(*) FROM gst_corrections WHERE id = $1 AND reason = 'Old approval'`, correction).Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("legacy approval lost: %d %v", kept, err)
	}
}
