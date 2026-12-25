package db

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"spjerp/internal/testdb"
)

type r21gEnv struct {
	pool                             *pgxpool.Pool
	user, company, branch, typ, cust uuid.UUID
	gst                              string
}

func seedR21G(t *testing.T) r21gEnv {
	t.Helper()
	pool := periodDB(t)
	ctx := context.Background()
	e := r21gEnv{pool: pool, user: uuid.New(), company: uuid.New(), branch: uuid.New(), typ: uuid.New(), cust: uuid.New(), gst: "10ABCDE1234F1Z5"}
	group, cat, sub, loc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'R21G', 'x')`, e.user, e.user.String()+"@example.com")
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'R21G', 'R21G')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, e.typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1, $2, 'R21G', 'R21G', 'R21G', $3, 'INR', 4)`, e.company, group, e.gst); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, e.company, e.typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'HOMA', 'A', '{"state":"10"}')`, loc, group)
	must(`INSERT INTO branches (id, company_id, code, name, location_id, gstin, address)
	      VALUES ($1, $2, 'HOMA', 'A', $3, $4, '{"state":"10"}')`, e.branch, e.company, loc, e.gst)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'C1', 'Buyer', '10')`, e.cust, e.company)
	return e
}

func (e r21gEnv) post(t *testing.T, id uuid.UUID, no, day, hsn string) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$6,$7,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'posted',$8)`,
		id, e.company, e.branch, e.typ, no, day, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Goods',$3,1,'NOS',100,100,18,9,9,0,118)`, id, e.company, hsn); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func waitLock(t *testing.T, pool *pgxpool.Pool, pid int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var waiting bool
		if err := pool.QueryRow(context.Background(), `SELECT COALESCE(wait_event_type, '') = 'Lock' FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&waiting); err == nil && waiting {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("session did not wait on the period lock")
}

func TestR21GFilingSerialization(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()
	aug := uuid.New()
	e.post(t, aug, "AUG1", "2026-08-15", "1111")

	if _, err := e.pool.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-08-01','2026-08-31','{"hsn":"1111"}',$4)`, uuid.New(), e.company, e.gst, e.user); err == nil {
		t.Fatal("filing inserted without locking the period first")
	}

	filer, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer filer.Rollback(ctx)
	if _, err := filer.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-08-01','2026-08-31')`, e.company, e.gst); err != nil {
		t.Fatal(err)
	}
	var seen string
	if err := filer.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, aug).Scan(&seen); err != nil || seen != "1111" {
		t.Fatalf("read after lock %s %v", seen, err)
	}
	filing := uuid.New()
	if _, err := filer.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-08-01','2026-08-31',$4,$5)`, filing, e.company, e.gst, `{"hsn":"`+seen+`"}`, e.user); err != nil {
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
		if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			editPID <- 0
			editDone <- err
			return
		}
		editPID <- pid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, aug); err != nil {
			editDone <- err
			return
		}
		editDone <- tx.Commit(ctx)
	}()
	waitLock(t, e.pool, <-editPID)
	select {
	case err := <-editDone:
		t.Fatalf("edit finished while filing was open: %v", err)
	default:
	}
	if _, err := e.pool.Exec(ctx, `UPDATE sales_invoices SET print_count = print_count + 1 WHERE id = $1`, aug); err != nil {
		t.Fatalf("reprint during open filing: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE sales_invoices SET amount_paid = amount_paid + 1 WHERE id = $1`, aug); err != nil {
		t.Fatalf("settlement during open filing: %v", err)
	}
	july := uuid.New()
	e.post(t, july, "JUL1", "2026-07-02", "1111")
	if _, err := e.pool.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '1002' WHERE invoice_id = $1`, july); err != nil {
		t.Fatalf("independent period blocked: %v", err)
	}
	if err := filer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-editDone; err == nil {
		t.Fatal("line edit committed after the filing")
	}
	var snap, live string
	if err := e.pool.QueryRow(ctx, `SELECT snapshot->>'hsn' FROM gst_filings WHERE id = $1`, filing).Scan(&snap); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, aug).Scan(&live); err != nil || snap != "1111" || live != "1111" {
		t.Fatalf("figures diverged snapshot %s live %s %v", snap, live, err)
	}

	pending := uuid.New()
	e.post(t, pending, "SEP1", "2026-09-15", "1111")
	editor, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Rollback(ctx)
	if _, err := editor.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, pending); err != nil {
		t.Fatal(err)
	}
	fileDone := make(chan error, 1)
	filePID := make(chan int, 1)
	sepFiling := uuid.New()
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			filePID <- 0
			fileDone <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			filePID <- 0
			fileDone <- err
			return
		}
		filePID <- pid
		if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-09-01','2026-09-30')`, e.company, e.gst); err != nil {
			fileDone <- err
			return
		}
		var hsn string
		if err := tx.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, pending).Scan(&hsn); err != nil {
			fileDone <- err
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,'2026-09-01','2026-09-30',$4,$5)`, sepFiling, e.company, e.gst, `{"hsn":"`+hsn+`"}`, e.user); err != nil {
			fileDone <- err
			return
		}
		fileDone <- tx.Commit(ctx)
	}()
	waitLock(t, e.pool, <-filePID)
	if err := editor.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-fileDone; err != nil {
		t.Fatalf("filing after pending edit: %v", err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT snapshot->>'hsn' FROM gst_filings WHERE id = $1`, sepFiling).Scan(&snap); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, pending).Scan(&live); err != nil || snap != "3333" || live != "3333" {
		t.Fatalf("pending edit snapshot %s live %s %v", snap, live, err)
	}

	header := uuid.New()
	e.post(t, header, "OCT1", "2026-10-15", "1111")
	hold, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx)
	if _, err := hold.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-10-01','2026-10-31')`, e.company, e.gst); err != nil {
		t.Fatal(err)
	}
	headerDone := make(chan error, 1)
	headerPID := make(chan int, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			headerPID <- 0
			headerDone <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		headerPID <- pid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET invoice_date = '2026-11-01', due_date = '2026-11-01' WHERE id = $1`, header); err != nil {
			headerDone <- err
			return
		}
		headerDone <- tx.Commit(ctx)
	}()
	waitLock(t, e.pool, <-headerPID)
	if _, err := hold.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-10-01','2026-10-31','{"hsn":"1111"}',$4)`, uuid.New(), e.company, e.gst, e.user); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-headerDone; err == nil {
		t.Fatal("header date moved out of a period that was filing")
	}

	src, dst := uuid.New(), uuid.New()
	e.post(t, src, "NOV1", "2026-11-04", "1111")
	e.post(t, dst, "DEC1", "2026-12-04", "1111")
	dec, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Rollback(ctx)
	if _, err := dec.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-12-01','2026-12-31')`, e.company, e.gst); err != nil {
		t.Fatal(err)
	}
	moveDone := make(chan error, 1)
	movePID := make(chan int, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			movePID <- 0
			moveDone <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		movePID <- pid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET invoice_id = $1 WHERE invoice_id = $2`, dst, src); err != nil {
			moveDone <- err
			return
		}
		moveDone <- tx.Commit(ctx)
	}()
	waitLock(t, e.pool, <-movePID)
	if _, err := dec.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-12-01','2026-12-31','{"hsn":"1111"}',$4)`, uuid.New(), e.company, e.gst, e.user); err != nil {
		t.Fatal(err)
	}
	if err := dec.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-moveDone; err == nil {
		t.Fatal("line moved onto a parent whose period was filing")
	}
}

func TestR21GCorrectionScope(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()
	testDoc, other := uuid.New(), uuid.New()
	e.post(t, testDoc, "TEST", "2026-06-15", "1111")
	e.post(t, other, "OTHER", "2026-06-16", "1111")
	if _, err := e.pool.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1, 2, $2, 'Second', '1111', 1, 'NOS', 1, 1, 0, 0, 0, 0, 1)`, testDoc, e.company); err != nil {
		t.Fatal(err)
	}
	filing := uuid.New()
	fileGST(t, e.pool, filing, e.company, e.gst, "2026-06-01", "2026-06-30", `{"hsn":"1111"}`, e.user)

	approve := func(doc uuid.UUID, operation string) uuid.UUID {
		t.Helper()
		id := uuid.New()
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
		      VALUES ($1,$2,$3,$4,'HSN correction',$5,$6)`, id, filing, e.company, e.gst, e.user, operation); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id)
		      VALUES ($1,$2,'sales_invoices',$3)`, id, e.company, doc); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return id
	}
	apply := func(correction, doc uuid.UUID, hsn string) error {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), e.user.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = $2 WHERE invoice_id = $1`, doc, hsn); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}

	unbound := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
	      VALUES ($1,$2,$3,$4,'Unbound',$5,'')`, unbound, filing, e.company, e.gst, e.user); err != nil {
		t.Fatal(err)
	}
	if err := apply(unbound, testDoc, "2222"); err == nil {
		t.Fatal("unbound correction changed a filed line")
	}

	scoped := approve(testDoc, "sales_invoice_lines")
	if err := apply(scoped, other, "2222"); err == nil {
		t.Fatal("correction for TEST changed OTHER")
	}
	mismatch := approve(testDoc, "sales_invoices")
	if err := apply(mismatch, testDoc, "2222"); err == nil {
		t.Fatal("header approval changed a line")
	}

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, scoped.String(), e.user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '2222' WHERE invoice_id = $1`, testDoc); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var apps int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM gst_correction_applications WHERE correction_id = $1`, scoped).Scan(&apps); err != nil || apps != 0 {
		t.Fatalf("rollback kept application %d %v", apps, err)
	}
	if err := apply(scoped, testDoc, "2222"); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	var lines int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoice_lines WHERE invoice_id = $1 AND hsn_code = '2222'`, testDoc).Scan(&lines); err != nil || lines != 2 {
		t.Fatalf("multi-line correction %d %v", lines, err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM gst_correction_applications WHERE correction_id = $1 AND approved_by = $2 AND applied_by = $2 AND reason = 'HSN correction' AND jsonb_array_length(evidence->'changes') = 2`, scoped, e.user).Scan(&apps); err != nil || apps != 1 {
		t.Fatalf("application evidence %d %v", apps, err)
	}
	if err := apply(scoped, testDoc, "4444"); err == nil {
		t.Fatal("duplicate application succeeded")
	}
	if _, err := e.pool.Exec(ctx, `UPDATE gst_correction_applications SET reason = 'changed' WHERE correction_id = $1`, scoped); err == nil {
		t.Fatal("application evidence was edited")
	}
	var otherHSN string
	if err := e.pool.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, other).Scan(&otherHSN); err != nil || otherHSN != "1111" {
		t.Fatalf("OTHER hsn %s %v", otherHSN, err)
	}
}

func TestR21GUpgradeFrom58(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_r21g_up_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	cat, sub, typ, loc, branch, cust := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	gst := "10ABCDE1234F1Z5"
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'up@example.com', 'Up', 'x')`, user)
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'UPGR', 'Up')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1,$2,'UPGR','Up','Up',$3,'INR',4)`, company, group, gst); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, company, typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1,$2,'HOMA','A','{"state":"10"}')`, loc, group)
	must(`INSERT INTO branches (id, company_id, code, name, location_id, gstin, address) VALUES ($1,$2,'HOMA','A',$3,$4,'{"state":"10"}')`, branch, company, loc, gst)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1,$2,'C1','Buyer','10')`, cust, company)
	inv := uuid.New()
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'UP1','2026-06-15','2026-06-15',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'posted',$6)`,
		inv, company, branch, typ, cust, user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Goods','1111',1,'NOS',100,100,18,9,9,0,118)`, inv, company); err != nil {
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
	var operation string
	if err := pool.QueryRow(ctx, `SELECT operation FROM gst_corrections WHERE id = $1`, correction).Scan(&operation); err != nil || operation != "" {
		t.Fatalf("upgraded operation %q %v", operation, err)
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '2222' WHERE invoice_id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("schema 58 correction authorised a change after upgrade")
	}
}
