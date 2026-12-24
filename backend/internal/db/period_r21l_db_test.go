package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"spjerp/internal/testdb"
)

func sessionWaiting(pool *pgxpool.Pool, pid int) bool {
	var waiting bool
	err := pool.QueryRow(context.Background(), `SELECT COALESCE(wait_event_type, '') = 'Lock' FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&waiting)
	return err == nil && waiting
}

func waitWaitingOrDone(t *testing.T, pool *pgxpool.Pool, pid int, done <-chan error) (finished bool, err error) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			return true, err
		default:
		}
		if pid != 0 && sessionWaiting(pool, pid) {
			return false, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("session neither waited nor finished")
	return false, nil
}

func schema57June(t *testing.T) (r21gEnv, uuid.UUID, uuid.UUID, uuid.UUID, string) {
	t.Helper()
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_r21l_57_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if err := goose.UpTo(sqlDB, "migrations", 57); err != nil {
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
	e := r21gEnv{pool: pool, user: uuid.New(), company: uuid.New(), branch: uuid.New(), typ: uuid.New(), cust: uuid.New(), gst: "10ABCDE1234F1Z5"}
	group, cat, sub, loc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'R21L', 'x')`, e.user, e.user.String()+"@example.com")
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'R21L', 'R21L')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, e.typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1, $2, 'R21L', 'R21L', 'R21L', $3, 'INR', 4)`, e.company, group, e.gst); err != nil {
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
	inv, july, sep := uuid.New(), uuid.New(), uuid.New()
	e.post(t, inv, "JUN-57", "2026-06-15", "1111")
	e.post(t, july, "JUL-57", "2026-07-15", "1111")
	e.post(t, sep, "SEP-57", "2026-09-15", "1111")
	pool.Close()
	if err := Migrate(u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err = pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	e.pool = pool
	t.Cleanup(pool.Close)
	for _, id := range []uuid.UUID{inv, july, sep} {
		var stored *string
		if err := pool.QueryRow(ctx, `SELECT gstin FROM sales_invoices WHERE id = $1`, id).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored != nil {
			t.Fatalf("legacy GSTIN was filled: %v", *stored)
		}
	}
	return e, inv, july, sep, u.String()
}

func fileOpen(t *testing.T, pool *pgxpool.Pool, company uuid.UUID, gst, start, end, table string, doc, user uuid.UUID) (<-chan int, <-chan error, <-chan string) {
	t.Helper()
	pidc := make(chan int, 1)
	done := make(chan error, 1)
	seen := make(chan string, 1)
	go func() {
		ctx := context.Background()
		tx, err := pool.Begin(ctx)
		if err != nil {
			pidc <- 0
			seen <- ""
			done <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		pidc <- pid
		if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,$3::date,$4::date)`, company, gst, start, end); err != nil {
			seen <- ""
			done <- err
			return
		}
		var hsn string
		q := `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`
		if table == "purchase_bill_lines" {
			q = `SELECT hsn_code FROM purchase_bill_lines WHERE bill_id = $1`
		}
		if err := tx.QueryRow(ctx, q, doc).Scan(&hsn); err != nil {
			seen <- ""
			done <- err
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,$4::date,$5::date,$6,$7)`, uuid.New(), company, gst, start, end, `{"hsn":"`+hsn+`"}`, user); err != nil {
			seen <- hsn
			done <- err
			return
		}
		seen <- hsn
		done <- tx.Commit(ctx)
	}()
	return pidc, done, seen
}

func liveHSN(t *testing.T, pool *pgxpool.Pool, doc uuid.UUID) string {
	t.Helper()
	var hsn string
	if err := pool.QueryRow(context.Background(), `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, doc).Scan(&hsn); err != nil {
		t.Fatal(err)
	}
	return hsn
}

func filedHSN(t *testing.T, pool *pgxpool.Pool, company uuid.UUID, gst, start string) string {
	t.Helper()
	var snap string
	if err := pool.QueryRow(context.Background(), `SELECT snapshot->>'hsn' FROM gst_filings WHERE company_id = $1 AND gstin = $2 AND period_start = $3::date`, company, gst, start).Scan(&snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestR21LUnknownGSTINLock(t *testing.T) {
	e, inv, july, moveInv, _ := schema57June(t)
	ctx := context.Background()

	editor, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Rollback(ctx)
	if _, err := editor.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	captured := make(chan string, 1)
	release := make(chan struct{})
	fileDone := make(chan error, 1)
	filePID := make(chan int, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			filePID <- 0
			captured <- ""
			fileDone <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		filePID <- pid
		if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-06-01','2026-06-30')`, e.company, e.gst); err != nil {
			captured <- ""
			fileDone <- err
			return
		}
		var hsn string
		if err := tx.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, inv).Scan(&hsn); err != nil {
			captured <- ""
			fileDone <- err
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,'2026-06-01','2026-06-30',$4,$5)`, uuid.New(), e.company, e.gst, `{"hsn":"`+hsn+`"}`, e.user); err != nil {
			captured <- hsn
			fileDone <- err
			return
		}
		captured <- hsn
		<-release
		fileDone <- tx.Commit(ctx)
	}()
	pid := <-filePID
	var seenHSN string
	deadline := time.Now().Add(3 * time.Second)
	waiting := false
	for time.Now().Before(deadline) {
		select {
		case seenHSN = <-captured:
		case err := <-fileDone:
			t.Fatalf("filing ended before capture: %v", err)
		default:
		}
		if seenHSN != "" {
			break
		}
		if pid != 0 && sessionWaiting(e.pool, pid) {
			waiting = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting && seenHSN == "" {
		t.Fatal("filing neither captured nor waited")
	}
	if waiting {
		if err := editor.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		seenHSN = <-captured
		close(release)
		if err := <-fileDone; err != nil {
			t.Fatal(err)
		}
	} else {
		if err := editor.Commit(ctx); err != nil {
			close(release)
			<-fileDone
			t.Fatalf("unknown GSTIN edit commit after filing read: %v captured %s", err, seenHSN)
		}
		close(release)
		if err := <-fileDone; err != nil {
			t.Fatal(err)
		}
	}
	filed, live := filedHSN(t, e.pool, e.company, e.gst, "2026-06-01"), liveHSN(t, e.pool, inv)
	if filed != live {
		t.Fatalf("unknown GSTIN line race filed %s live %s captured %s", filed, live, seenHSN)
	}

	rev, _, revJuly, _, _ := schema57June(t)
	hold, err := rev.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx)
	if _, err := hold.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-07-01','2026-07-31')`, rev.company, rev.gst); err != nil {
		t.Fatal(err)
	}
	editPID := make(chan int, 1)
	editDone := make(chan error, 1)
	go func() {
		tx, err := rev.pool.Begin(ctx)
		if err != nil {
			editPID <- 0
			editDone <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		editPID <- pid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, revJuly); err != nil {
			editDone <- err
			return
		}
		if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET reference = 'HEAD' WHERE id = $1`, revJuly); err != nil {
			editDone <- err
			return
		}
		editDone <- tx.Commit(ctx)
	}()
	waitLock(t, rev.pool, <-editPID)
	if _, err := hold.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-07-01','2026-07-31','{"hsn":"1111"}',$4)`, uuid.New(), rev.company, rev.gst, rev.user); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-editDone; err == nil {
		t.Fatal("unknown GSTIN header or line changed after filing held the period")
	}
	if liveHSN(t, rev.pool, revJuly) != "1111" {
		t.Fatal("unknown GSTIN line changed after the reverse filing order")
	}

	header, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer header.Rollback(ctx)
	if _, err := header.Exec(ctx, `UPDATE sales_invoices SET reference = 'ABCD' WHERE id = $1`, inv); err == nil {
		if err := header.Commit(ctx); err == nil {
			t.Fatal("unknown GSTIN header changed after the period was filed")
		}
	}

	editJuly, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer editJuly.Rollback(ctx)
	if _, err := editJuly.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, july); err != nil {
		t.Fatal(err)
	}
	otherDay, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherDay.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-08-01','2026-08-31')`, e.company, e.gst); err != nil {
		t.Fatal(err)
	}
	if err := otherDay.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := editJuly.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	known := uuid.New()
	e.post(t, known, "AUG-K", "2026-08-15", "1111")
	otherGST := "27ABCDE1234F1Z5"
	editKnown, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer editKnown.Rollback(ctx)
	if _, err := editKnown.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, known); err != nil {
		t.Fatal(err)
	}
	otherReg, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherReg.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-08-01','2026-08-31')`, e.company, otherGST); err != nil {
		t.Fatal(err)
	}
	if err := otherReg.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := editKnown.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	draft := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'SEP-D','2026-09-16','2026-09-16',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		draft, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	mover, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer mover.Rollback(ctx)
	if _, err := mover.Exec(ctx, `UPDATE sales_invoice_lines SET invoice_id = $1, line_no = 1 WHERE invoice_id = $2`, draft, moveInv); err != nil {
		t.Fatal(err)
	}
	moveCap := make(chan int, 1)
	moveRel := make(chan struct{})
	moveDone := make(chan error, 1)
	movePID := make(chan int, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			movePID <- 0
			moveCap <- -1
			moveDone <- err
			return
		}
		defer tx.Rollback(ctx)
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		movePID <- pid
		if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-09-01','2026-09-30')`, e.company, e.gst); err != nil {
			moveCap <- -1
			moveDone <- err
			return
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM sales_invoice_lines WHERE invoice_id = $1`, moveInv).Scan(&n); err != nil {
			moveCap <- -1
			moveDone <- err
			return
		}
		if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,'2026-09-01','2026-09-30',$4,$5)`, uuid.New(), e.company, e.gst, `{"lines":`+itoa(n)+`}`, e.user); err != nil {
			moveCap <- n
			moveDone <- err
			return
		}
		moveCap <- n
		<-moveRel
		moveDone <- tx.Commit(ctx)
	}()
	pid = <-movePID
	seenLines := -1
	waiting = false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case seenLines = <-moveCap:
		default:
		}
		if seenLines >= 0 {
			break
		}
		if pid != 0 && sessionWaiting(e.pool, pid) {
			waiting = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if waiting {
		if err := mover.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		seenLines = <-moveCap
		close(moveRel)
		if err := <-moveDone; err != nil {
			t.Fatal(err)
		}
	} else {
		if err := mover.Commit(ctx); err != nil {
			close(moveRel)
			<-moveDone
			t.Fatal(err)
		}
		close(moveRel)
		if err := <-moveDone; err != nil {
			t.Fatal(err)
		}
	}
	var liveLines int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoice_lines WHERE invoice_id = $1`, moveInv).Scan(&liveLines); err != nil {
		t.Fatal(err)
	}
	if seenLines != liveLines {
		t.Fatalf("unknown GSTIN move filed %d live %d", seenLines, liveLines)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	if n == 1 {
		return "1"
	}
	return "2"
}

func TestR21LDraftSerialize(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()

	draft := uuid.New()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'JUN-D','2026-06-15','2026-06-15',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		draft, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Goods','1111',1,'NOS',100,100,18,9,9,0,118)`, draft, e.company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	editor, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Rollback(ctx)
	if _, err := editor.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, draft); err != nil {
		t.Fatal(err)
	}
	postPID := make(chan int, 1)
	postDone := make(chan error, 1)
	go func() {
		ptx, err := e.pool.Begin(ctx)
		if err != nil {
			postPID <- 0
			postDone <- err
			return
		}
		defer ptx.Rollback(ctx)
		var pid int
		_ = ptx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		postPID <- pid
		if _, err := ptx.Exec(ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = 'JUN-P' WHERE id = $1`, draft); err != nil {
			postDone <- err
			return
		}
		postDone <- ptx.Commit(ctx)
	}()
	finished, postErr := waitWaitingOrDone(t, e.pool, <-postPID, postDone)
	if finished && postErr == nil {
		// Post committed while the draft line edit was still open.
		filer, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer filer.Rollback(ctx)
		if _, err := filer.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-06-01','2026-06-30')`, e.company, e.gst); err != nil {
			t.Fatal(err)
		}
		var captured string
		if err := filer.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, draft).Scan(&captured); err != nil {
			t.Fatal(err)
		}
		if _, err := filer.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,'2026-06-01','2026-06-30',$4,$5)`, uuid.New(), e.company, e.gst, `{"hsn":"`+captured+`"}`, e.user); err != nil {
			t.Fatal(err)
		}
		if err := editor.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := filer.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		live := liveHSN(t, e.pool, draft)
		filed := filedHSN(t, e.pool, e.company, e.gst, "2026-06-01")
		if filed != live {
			t.Fatalf("draft edit then post filed %s live %s captured %s", filed, live, captured)
		}
		t.Fatal("draft line edit stayed open across a committed post")
	}
	if err := editor.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !finished {
		postErr = <-postDone
	}
	if postErr != nil {
		t.Fatal(postErr)
	}
	fileGST(t, e.pool, uuid.New(), e.company, e.gst, "2026-06-01", "2026-06-30", `{"hsn":"`+liveHSN(t, e.pool, draft)+`"}`, e.user)
	if filedHSN(t, e.pool, e.company, e.gst, "2026-06-01") != liveHSN(t, e.pool, draft) {
		t.Fatal("serialized draft post filed a different HSN")
	}

	postedFirst := uuid.New()
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'MAY-D','2026-05-10','2026-05-10',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		postedFirst, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Goods','1111',1,'NOS',100,100,18,9,9,0,118)`, postedFirst, e.company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = 'MAY-PF' WHERE id = $1`, postedFirst); err != nil {
		t.Fatal(err)
	}
	afterPost, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer afterPost.Rollback(ctx)
	if _, err := afterPost.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, postedFirst); err != nil {
		t.Fatal(err)
	}
	pidc, done, seen := fileOpen(t, e.pool, e.company, e.gst, "2026-05-01", "2026-05-31", "sales_invoice_lines", postedFirst, e.user)
	finished, fileErr := waitWaitingOrDone(t, e.pool, <-pidc, done)
	if err := afterPost.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !finished {
		fileErr = <-done
	}
	if fileErr != nil {
		t.Fatal(fileErr)
	}
	if filedHSN(t, e.pool, e.company, e.gst, "2026-05-01") != liveHSN(t, e.pool, postedFirst) {
		t.Fatalf("post then edit filed %s live %s captured %s", filedHSN(t, e.pool, e.company, e.gst, "2026-05-01"), liveHSN(t, e.pool, postedFirst), <-seen)
	}

	posted := uuid.New()
	e.post(t, posted, "JUL-P", "2026-07-15", "1111")
	late, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer late.Rollback(ctx)
	if _, err := late.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, posted); err != nil {
		t.Fatal(err)
	}
	pidc, done, seen = fileOpen(t, e.pool, e.company, e.gst, "2026-07-01", "2026-07-31", "sales_invoice_lines", posted, e.user)
	finished, fileErr = waitWaitingOrDone(t, e.pool, <-pidc, done)
	if err := late.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !finished {
		fileErr = <-done
	}
	if fileErr != nil {
		t.Fatal(fileErr)
	}
	if filedHSN(t, e.pool, e.company, e.gst, "2026-07-01") != liveHSN(t, e.pool, posted) {
		t.Fatalf("posted edit then file filed %s live %s captured %s", filedHSN(t, e.pool, e.company, e.gst, "2026-07-01"), liveHSN(t, e.pool, posted), <-seen)
	}

	conc := uuid.New()
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'AUG-D','2026-08-15','2026-08-15',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		conc, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Goods','1111',1,'NOS',100,100,18,9,9,0,118)`, conc, e.company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	editDone := make(chan error, 1)
	postDone = make(chan error, 1)
	go func() {
		<-start
		etx, err := e.pool.Begin(ctx)
		if err != nil {
			editDone <- err
			return
		}
		defer etx.Rollback(ctx)
		if _, err := etx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, conc); err != nil {
			editDone <- err
			return
		}
		editDone <- etx.Commit(ctx)
	}()
	go func() {
		<-start
		ptx, err := e.pool.Begin(ctx)
		if err != nil {
			postDone <- err
			return
		}
		defer ptx.Rollback(ctx)
		if _, err := ptx.Exec(ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = 'AUG-P' WHERE id = $1`, conc); err != nil {
			postDone <- err
			return
		}
		postDone <- ptx.Commit(ctx)
	}()
	close(start)
	if err := <-editDone; err != nil {
		t.Fatal(err)
	}
	if err := <-postDone; err != nil {
		t.Fatal(err)
	}
	fileGST(t, e.pool, uuid.New(), e.company, e.gst, "2026-08-01", "2026-08-31", `{"hsn":"`+liveHSN(t, e.pool, conc)+`"}`, e.user)
	if liveHSN(t, e.pool, conc) != "3333" && liveHSN(t, e.pool, conc) != "1111" {
		t.Fatalf("concurrent post left hsn %s", liveHSN(t, e.pool, conc))
	}

	from := uuid.New()
	to := uuid.New()
	e.post(t, from, "SEP-A", "2026-09-15", "1111")
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'SEP-B','2026-09-16','2026-09-16',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
		to, e.company, e.branch, e.typ, e.cust, e.user); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	mover, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer mover.Rollback(ctx)
	if _, err := mover.Exec(ctx, `UPDATE sales_invoice_lines SET invoice_id = $1 WHERE invoice_id = $2`, to, from); err != nil {
		t.Fatal(err)
	}
	postMove := make(chan error, 1)
	movePID := make(chan int, 1)
	go func() {
		ptx, err := e.pool.Begin(ctx)
		if err != nil {
			movePID <- 0
			postMove <- err
			return
		}
		defer ptx.Rollback(ctx)
		var pid int
		_ = ptx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		movePID <- pid
		if _, err := ptx.Exec(ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = 'SEP-BP' WHERE id = $1`, to); err != nil {
			postMove <- err
			return
		}
		postMove <- ptx.Commit(ctx)
	}()
	finished, postErr = waitWaitingOrDone(t, e.pool, <-movePID, postMove)
	if err := mover.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !finished {
		postErr = <-postMove
	}
	if postErr != nil {
		t.Fatal(postErr)
	}
	var moved int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoice_lines WHERE invoice_id = $1`, to).Scan(&moved); err != nil || moved != 1 {
		t.Fatalf("draft move count %d %v", moved, err)
	}

	sup := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1,$2,'S1','Seller','10')`, sup, e.company); err != nil {
		t.Fatal(err)
	}
	bill := uuid.New()
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_date, supplier_id, supplier,
		supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
		subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'2026-10-15',$5,'{"name":"Seller"}','SB1','2026-10-15','2627','2026-10-15','10','intra',100,9,9,0,0,118,'draft',$6)`,
		bill, e.company, e.branch, e.typ, sup, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase_bill_lines (bill_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,1,$2,'Buy','1111',1,'NOS',100,100,18,9,9,0,118)`, bill, e.company); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	bedit, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer bedit.Rollback(ctx)
	if _, err := bedit.Exec(ctx, `UPDATE purchase_bill_lines SET hsn_code = '3333' WHERE bill_id = $1`, bill); err != nil {
		t.Fatal(err)
	}
	bpid := make(chan int, 1)
	bdone := make(chan error, 1)
	go func() {
		ptx, err := e.pool.Begin(ctx)
		if err != nil {
			bpid <- 0
			bdone <- err
			return
		}
		defer ptx.Rollback(ctx)
		var pid int
		_ = ptx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		bpid <- pid
		if _, err := ptx.Exec(ctx, `UPDATE purchase_bills SET status = 'posted', bill_no = 'PB1' WHERE id = $1`, bill); err != nil {
			bdone <- err
			return
		}
		bdone <- ptx.Commit(ctx)
	}()
	finished, postErr = waitWaitingOrDone(t, e.pool, <-bpid, bdone)
	if err := bedit.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !finished {
		postErr = <-bdone
	}
	if postErr != nil {
		t.Fatal(postErr)
	}
	pidc, done, seen = fileOpen(t, e.pool, e.company, e.gst, "2026-10-01", "2026-10-31", "purchase_bill_lines", bill, e.user)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-pidc
	var billHSN string
	if err := e.pool.QueryRow(ctx, `SELECT hsn_code FROM purchase_bill_lines WHERE bill_id = $1`, bill).Scan(&billHSN); err != nil {
		t.Fatal(err)
	}
	if filedHSN(t, e.pool, e.company, e.gst, "2026-10-01") != billHSN {
		t.Fatalf("purchase draft race filed %s live %s captured %s", filedHSN(t, e.pool, e.company, e.gst, "2026-10-01"), billHSN, <-seen)
	}
}

func TestR21LCorrectionEvidence(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()
	applier := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1,$2,'Apply','x')`, applier, applier.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	doc := uuid.New()
	e.post(t, doc, "EV1", "2026-06-15", "1111")
	if _, err := e.pool.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,2,$2,'Second','1111',1,'NOS',1,1,0,0,0,0,1)`, doc, e.company); err != nil {
		t.Fatal(err)
	}
	other := uuid.New()
	e.post(t, other, "EV2", "2026-06-16", "1111")
	repeatDoc, rollDoc, src, dst := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	e.post(t, repeatDoc, "EV3", "2026-06-17", "1111")
	e.post(t, rollDoc, "EV4", "2026-06-18", "1111")
	e.post(t, src, "EV5", "2026-06-19", "1111")
	e.post(t, dst, "EV6", "2026-06-20", "1111")
	filing := uuid.New()
	fileGST(t, e.pool, filing, e.company, e.gst, "2026-06-01", "2026-06-30", `{"hsn":"1111"}`, e.user)

	approve := func(op string, docs ...uuid.UUID) uuid.UUID {
		t.Helper()
		id := uuid.New()
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
		      VALUES ($1,$2,$3,$4,'Evidence',$5,$6)`, id, filing, e.company, e.gst, e.user, op); err != nil {
			t.Fatal(err)
		}
		for _, d := range docs {
			if _, err := tx.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id)
			      VALUES ($1,$2,'sales_invoices',$3)`, id, e.company, d); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return id
	}
	apply := func(correction uuid.UUID, sql string, args ...any) error {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), applier.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	changes := func(correction uuid.UUID) []map[string]any {
		t.Helper()
		var raw []byte
		if err := e.pool.QueryRow(ctx, `SELECT evidence->'changes' FROM gst_correction_applications WHERE correction_id = $1`, correction).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var out []map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	header := approve("sales_invoices", doc)
	if err := apply(header, `UPDATE sales_invoices SET reference = 'ABCD' WHERE id = $1`, doc); err != nil {
		t.Fatalf("header correction: %v", err)
	}
	got := changes(header)
	if len(got) != 1 {
		t.Fatalf("header evidence changes %d", len(got))
	}
	if got[0]["old_row"] == nil || got[0]["new_row"] == nil {
		t.Fatalf("header evidence missing row ids: %#v", got[0])
	}
	var approved, applied uuid.UUID
	if err := e.pool.QueryRow(ctx, `SELECT approved_by, applied_by FROM gst_correction_applications WHERE correction_id = $1`, header).Scan(&approved, &applied); err != nil {
		t.Fatal(err)
	}
	if approved != e.user || applied != applier {
		t.Fatalf("actors approver %s applier %s", approved, applied)
	}

	lines := approve("sales_invoice_lines", doc)
	if err := apply(lines, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1 AND line_no = 1`, doc); err != nil {
		t.Fatalf("line 1: %v", err)
	}
	if err := apply(lines, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1 AND line_no = 2`, doc); err == nil {
		t.Fatal("second transaction reused a spent line approval")
	}
	// Same transaction records both line edits as distinct changes.
	both := approve("sales_invoice_lines", other)
	if _, err := e.pool.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,2,$2,'Second','1111',1,'NOS',1,1,0,0,0,0,1)`, other, e.company); err == nil {
		t.Fatal("posted line insert without correction")
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, both.String(), applier.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1 AND line_no = 1`, other); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, description, hsn_code, quantity, unit, rate, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1,2,$2,'Second','1111',1,'NOS',1,1,0,0,0,0,1)`, other, e.company); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1 AND line_no = 2`, other); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got = changes(both)
	if len(got) < 2 {
		t.Fatalf("multi-line evidence %d", len(got))
	}
	keys := map[string]bool{}
	for _, ch := range got {
		b, _ := json.Marshal(ch["old_row"])
		a, _ := json.Marshal(ch["new_row"])
		if string(b) == "null" && string(a) == "null" {
			t.Fatalf("line change has no row key: %#v", ch)
		}
		keys[string(b)+"|"+string(a)+"|"+ch["op"].(string)] = true
	}
	if len(keys) < 2 {
		t.Fatalf("line changes are indistinguishable: %#v", got)
	}

	repeat := approve("sales_invoice_lines", repeatDoc)
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, repeat.String(), applier.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '2222' WHERE invoice_id = $1`, repeatDoc); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, repeatDoc); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got = changes(repeat)
	if len(got) != 2 {
		t.Fatalf("repeated edits collapsed to %d", len(got))
	}

	roll := approve("sales_invoice_lines", rollDoc)
	tx, err = e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, roll.String(), applier.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, rollDoc); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM gst_correction_applications WHERE correction_id = $1`, roll).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rollback kept application %d %v", n, err)
	}
	if err := apply(roll, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, rollDoc); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	if liveHSN(t, e.pool, rollDoc) != "3333" {
		t.Fatal("rollback retry did not apply")
	}

	move := approve("sales_invoice_lines", src, dst)
	if err := apply(move, `UPDATE sales_invoice_lines SET invoice_id = $1, line_no = 2 WHERE invoice_id = $2`, dst, src); err != nil {
		t.Fatalf("reparent: %v", err)
	}
	var apps int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM gst_correction_applications WHERE correction_id = $1`, move).Scan(&apps); err != nil || apps != 2 {
		t.Fatalf("reparent applications %d %v", apps, err)
	}
	rows, err := e.pool.Query(ctx, `SELECT evidence->'changes' FROM gst_correction_applications WHERE correction_id = $1`, move)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var ch []map[string]any
		if err := json.Unmarshal(raw, &ch); err != nil || len(ch) != 1 {
			t.Fatalf("reparent evidence %s %v", raw, err)
		}
		if ch[0]["old_row"] == nil || ch[0]["new_row"] == nil {
			t.Fatalf("reparent missing row ids: %#v", ch[0])
		}
	}
}

var _ = pgx.ErrNoRows
