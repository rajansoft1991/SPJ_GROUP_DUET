package db

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setDateStyle(t *testing.T, pool *pgxpool.Pool, style string) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('datestyle', $1, true)`, style); err != nil {
		t.Fatal(err)
	}
	var rendered string
	if err := tx.QueryRow(ctx, `SELECT '2026-06-15'::date::text`).Scan(&rendered); err != nil {
		t.Fatal(err)
	}
	if style == "SQL, DMY" && rendered == "2026-06-15" {
		t.Fatalf("DMY session still rendered ISO %s", rendered)
	}
}

func TestR21MDateStyleLock(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()
	setDateStyle(t, e.pool, "SQL, DMY")

	inv := uuid.New()
	e.post(t, inv, "N50", "2026-06-15", "1111")

	editor, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Rollback(ctx)
	if _, err := editor.Exec(ctx, `SELECT set_config('datestyle', 'SQL, DMY', true)`); err != nil {
		t.Fatal(err)
	}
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
		if _, err := tx.Exec(ctx, `SELECT set_config('datestyle', 'ISO, MDY', true)`); err != nil {
			filePID <- 0
			captured <- ""
			fileDone <- err
			return
		}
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
	var seen string
	waiting := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case seen = <-captured:
		case err := <-fileDone:
			t.Fatalf("filing ended before capture: %v", err)
		default:
		}
		if seen != "" {
			break
		}
		if pid != 0 && sessionWaiting(e.pool, pid) {
			waiting = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting && seen == "" {
		t.Fatal("filing neither captured nor waited")
	}
	if waiting {
		if err := editor.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		seen = <-captured
		close(release)
		if err := <-fileDone; err != nil {
			t.Fatal(err)
		}
	} else {
		if err := editor.Commit(ctx); err != nil {
			close(release)
			<-fileDone
			t.Fatalf("DMY edit commit after ISO filing read: %v captured %s", err, seen)
		}
		close(release)
		if err := <-fileDone; err != nil {
			t.Fatal(err)
		}
	}
	filed, live := filedHSN(t, e.pool, e.company, e.gst, "2026-06-01"), liveHSN(t, e.pool, inv)
	if !waiting || filed != live {
		t.Fatalf("DateStyle lock waited=%v snapshot=%s live=%s captured=%s", waiting, filed, live, seen)
	}

	other := uuid.New()
	e.post(t, other, "N50B", "2026-07-15", "1111")
	hold, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx)
	if _, err := hold.Exec(ctx, `SELECT set_config('datestyle', 'ISO, MDY', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-07-01','2026-07-31')`, e.company, e.gst); err != nil {
		t.Fatal(err)
	}
	editPID := make(chan int, 1)
	editDone := make(chan error, 1)
	go func() {
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			editPID <- 0
			editDone <- err
			return
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('datestyle', 'Postgres, DMY', true)`); err != nil {
			editPID <- 0
			editDone <- err
			return
		}
		var epid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&epid)
		editPID <- epid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, other); err != nil {
			editDone <- err
			return
		}
		editDone <- tx.Commit(ctx)
	}()
	waitLock(t, e.pool, <-editPID)
	if _, err := hold.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-07-01','2026-07-31','{"hsn":"1111"}',$4)`, uuid.New(), e.company, e.gst, e.user); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-editDone; err == nil {
		t.Fatal("Postgres DMY edit committed while ISO filing held the same day")
	}
	if liveHSN(t, e.pool, other) != "1111" {
		t.Fatal("reverse DateStyle order changed the filed line")
	}

	far := uuid.New()
	e.post(t, far, "N50C", "2026-08-15", "1111")
	farEdit, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer farEdit.Rollback(ctx)
	if _, err := farEdit.Exec(ctx, `SELECT set_config('datestyle', 'German, DMY', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := farEdit.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '2222' WHERE invoice_id = $1`, far); err != nil {
		t.Fatal(err)
	}
	otherCo := uuid.New()
	var group uuid.UUID
	if err := e.pool.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, e.company).Scan(&group); err != nil {
		t.Fatal(err)
	}
	otherTx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherTx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1,$2,'N50X','Other','Other',$3,'INR',4)`, otherCo, group, "29ABCDE1234F1Z5"); err != nil {
		t.Fatal(err)
	}
	if _, err := otherTx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, otherCo, e.typ); err != nil {
		t.Fatal(err)
	}
	if err := otherTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	otherFile, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := otherFile.Exec(ctx, `SELECT set_config('datestyle', 'SQL, MDY', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := otherFile.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-08-01','2026-08-31')`, otherCo, "29ABCDE1234F1Z5"); err != nil {
		t.Fatal(err)
	}
	if err := otherFile.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := farEdit.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if liveHSN(t, e.pool, far) != "2222" {
		t.Fatal("unrelated company filing blocked another company's same day")
	}
}

func TestR21MDateStyleControls(t *testing.T) {
	ctx := context.Background()
	e, inv, _, _, _ := schema57June(t)
	editor, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer editor.Rollback(ctx)
	if _, err := editor.Exec(ctx, `SELECT set_config('datestyle', 'SQL, DMY', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := editor.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	pidc, done, seen := fileOpenStyled(t, e.pool, "ISO, MDY", e.company, e.gst, "2026-06-01", "2026-06-30", inv, e.user)
	finished, fileErr := waitWaitingOrDone(t, e.pool, <-pidc, done)
	if finished && fileErr == nil {
		if err := editor.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		t.Fatalf("null GSTIN DMY edit missed ISO filing captured %s", <-seen)
	}
	if err := editor.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !finished {
		fileErr = <-done
	}
	if fileErr != nil {
		t.Fatal(fileErr)
	}
	if filedHSN(t, e.pool, e.company, e.gst, "2026-06-01") != liveHSN(t, e.pool, inv) {
		t.Fatalf("null GSTIN DateStyle filed %s live %s", filedHSN(t, e.pool, e.company, e.gst, "2026-06-01"), liveHSN(t, e.pool, inv))
	}

	fresh, _, july, _, _ := schema57June(t)
	hold, err := fresh.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx)
	if _, err := hold.Exec(ctx, `SELECT set_config('datestyle', 'ISO, MDY', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `SELECT begin_gst_filing($1,$2,'2026-07-01','2026-07-31')`, fresh.company, fresh.gst); err != nil {
		t.Fatal(err)
	}
	editPID := make(chan int, 1)
	editDone := make(chan error, 1)
	go func() {
		tx, err := fresh.pool.Begin(ctx)
		if err != nil {
			editPID <- 0
			editDone <- err
			return
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SELECT set_config('datestyle', 'SQL, DMY', true)`); err != nil {
			editPID <- 0
			editDone <- err
			return
		}
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		editPID <- pid
		if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, july); err != nil {
			editDone <- err
			return
		}
		editDone <- tx.Commit(ctx)
	}()
	waitLock(t, fresh.pool, <-editPID)
	if _, err := hold.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-07-01','2026-07-31','{"hsn":"1111"}',$4)`, uuid.New(), fresh.company, fresh.gst, fresh.user); err != nil {
		t.Fatal(err)
	}
	if err := hold.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-editDone; err == nil || liveHSN(t, fresh.pool, july) != "1111" {
		t.Fatal("null GSTIN reverse DateStyle order changed the filed line")
	}

	draft := uuid.New()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('datestyle', 'SQL, DMY', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date,
		customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by)
		VALUES ($1,$2,$3,$4,'N50-D','2026-09-15','2026-09-15',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'draft',$6)`,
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
	lineEdit, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lineEdit.Rollback(ctx)
	if _, err := lineEdit.Exec(ctx, `SELECT set_config('datestyle', 'SQL, DMY', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := lineEdit.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, draft); err != nil {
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
		if _, err := ptx.Exec(ctx, `SELECT set_config('datestyle', 'ISO, MDY', true)`); err != nil {
			postPID <- 0
			postDone <- err
			return
		}
		var pid int
		_ = ptx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		postPID <- pid
		if _, err := ptx.Exec(ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = 'N50-P' WHERE id = $1`, draft); err != nil {
			postDone <- err
			return
		}
		postDone <- ptx.Commit(ctx)
	}()
	posted, postErr := waitWaitingOrDone(t, e.pool, <-postPID, postDone)
	if posted && postErr == nil {
		t.Fatal("DMY draft line edit stayed open across an ISO post")
	}
	if err := lineEdit.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !posted {
		postErr = <-postDone
	}
	if postErr != nil {
		t.Fatal(postErr)
	}
	if liveHSN(t, e.pool, draft) != "3333" {
		t.Fatal("serialized draft post lost the DMY line edit")
	}

	doc := uuid.New()
	e.post(t, doc, "N50-C", "2026-10-15", "1111")
	filing := uuid.New()
	fileGST(t, e.pool, filing, e.company, e.gst, "2026-10-01", "2026-10-31", `{"hsn":"1111"}`, e.user)
	correction := uuid.New()
	approve, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := approve.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
	      VALUES ($1,$2,$3,$4,'DateStyle',$5,'sales_invoice_lines')`, correction, filing, e.company, e.gst, e.user); err != nil {
		t.Fatal(err)
	}
	if _, err := approve.Exec(ctx, `INSERT INTO gst_correction_targets (correction_id, company_id, doc_table, doc_id)
	      VALUES ($1,$2,'sales_invoices',$3)`, correction, e.company, doc); err != nil {
		t.Fatal(err)
	}
	if err := approve.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	apply, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apply.Exec(ctx, `SELECT set_config('datestyle', 'SQL, DMY', true), set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), e.user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := apply.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '4444' WHERE invoice_id = $1`, doc); err != nil {
		t.Fatal(err)
	}
	if err := apply.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := e.pool.QueryRow(ctx, `SELECT evidence->'changes' FROM gst_correction_applications WHERE correction_id = $1`, correction).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var changes []map[string]any
	if err := json.Unmarshal(raw, &changes); err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0]["old_row"] == nil || changes[0]["new_row"] == nil || liveHSN(t, e.pool, doc) != "4444" {
		t.Fatalf("DMY correction evidence %#v live %s", changes, liveHSN(t, e.pool, doc))
	}
	again, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Rollback(ctx)
	if _, err := again.Exec(ctx, `SELECT set_config('datestyle', 'ISO, MDY', true), set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), e.user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := again.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '5555' WHERE invoice_id = $1`, doc); err != nil {
		t.Fatal(err)
	}
	if err := again.Commit(ctx); err == nil || liveHSN(t, e.pool, doc) != "4444" {
		t.Fatal("spent correction was reused from another DateStyle")
	}
}

func fileOpenStyled(t *testing.T, pool *pgxpool.Pool, style string, company uuid.UUID, gst, start, end string, doc, user uuid.UUID) (<-chan int, <-chan error, <-chan string) {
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
		if _, err := tx.Exec(ctx, `SELECT set_config('datestyle', $1, true)`, style); err != nil {
			pidc <- 0
			seen <- ""
			done <- err
			return
		}
		var pid int
		_ = tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
		pidc <- pid
		if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,$3::date,$4::date)`, company, gst, start, end); err != nil {
			seen <- ""
			done <- err
			return
		}
		var hsn string
		if err := tx.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, doc).Scan(&hsn); err != nil {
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
