package db

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"spjerp/internal/testdb"
)

func filingOverlap(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.ConstraintName == "gst_filing_overlap"
}

func fileResult(pool *pgxpool.Pool, id, company uuid.UUID, gst, start, end string, user uuid.UUID) error {
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,$3::date,$4::date)`, company, gst, start, end); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,$4::date,$5::date,'{}',$6)`, id, company, gst, start, end, user); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func TestR21NFilingCoverage(t *testing.T) {
	e := seedR21G(t)
	ctx := context.Background()
	june := uuid.New()
	if err := fileResult(e.pool, june, e.company, e.gst, "2026-06-01", "2026-06-30", e.user); err != nil {
		t.Fatal(err)
	}
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-07-01", "2026-07-31", e.user); err != nil {
		t.Fatal(err)
	}
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-06-15", "2026-07-15", e.user); !filingOverlap(err) {
		t.Fatalf("partial overlap: %v", err)
	}
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-06-01", "2026-06-30", e.user); !filingOverlap(err) {
		t.Fatalf("exact period: %v", err)
	}
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-06-10", "2026-06-20", e.user); !filingOverlap(err) {
		t.Fatalf("contained period: %v", err)
	}
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-05-01", "2026-05-15", e.user); err != nil {
		t.Fatal(err)
	}
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-05-15", "2026-05-31", e.user); !filingOverlap(err) {
		t.Fatalf("shared endpoint: %v", err)
	}
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-05-16", "2026-05-31", e.user); err != nil {
		t.Fatalf("adjacent day: %v", err)
	}
	otherGST := "27ABCDE1234F1Z5"
	if err := fileResult(e.pool, uuid.New(), e.company, otherGST, "2026-06-01", "2026-06-30", e.user); err != nil {
		t.Fatalf("other GSTIN: %v", err)
	}
	otherCo := uuid.New()
	var group uuid.UUID
	if err := e.pool.QueryRow(ctx, `SELECT group_id FROM companies WHERE id = $1`, e.company).Scan(&group); err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1,$2,'N50C','Other','Other','29ABCDE1234F1Z5','INR',4)`, otherCo, group); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, otherCo, e.typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := fileResult(e.pool, uuid.New(), otherCo, "29ABCDE1234F1Z5", "2026-06-01", "2026-06-30", e.user); err != nil {
		t.Fatalf("other company: %v", err)
	}
	var juneDays int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM gst_filings
	      WHERE company_id = $1 AND gstin = $2 AND period_start <= '2026-06-20' AND period_end >= '2026-06-20'`, e.company, e.gst).Scan(&juneDays); err != nil || juneDays != 1 {
		t.Fatalf("June 20 filings %d %v", juneDays, err)
	}

	conflict := func(heldStart, heldEnd, otherStart, otherEnd string) {
		t.Helper()
		hold, err := e.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer hold.Rollback(ctx)
		if _, err := hold.Exec(ctx, `SELECT begin_gst_filing($1,$2,$3::date,$4::date)`, e.company, e.gst, heldStart, heldEnd); err != nil {
			t.Fatal(err)
		}
		if _, err := hold.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
		      VALUES ($1,$2,$3,$4::date,$5::date,'{}',$6)`, uuid.New(), e.company, e.gst, heldStart, heldEnd, e.user); err != nil {
			t.Fatal(err)
		}
		pidc := make(chan int, 1)
		done := make(chan error, 1)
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
			if _, err := tx.Exec(ctx, `SELECT begin_gst_filing($1,$2,$3::date,$4::date)`, e.company, e.gst, otherStart, otherEnd); err != nil {
				done <- err
				return
			}
			if _, err := tx.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
			      VALUES ($1,$2,$3,$4::date,$5::date,'{}',$6)`, uuid.New(), e.company, e.gst, otherStart, otherEnd, e.user); err != nil {
				done <- err
				return
			}
			done <- tx.Commit(ctx)
		}()
		waitLock(t, e.pool, <-pidc)
		if err := hold.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !filingOverlap(err) {
			t.Fatalf("concurrent %s..%s against open %s..%s: %v", otherStart, otherEnd, heldStart, heldEnd, err)
		}
	}
	conflict("2026-09-01", "2026-09-30", "2026-09-15", "2026-10-15")
	conflict("2026-11-15", "2026-12-15", "2026-11-01", "2026-11-30")

	doc := uuid.New()
	e.post(t, doc, "N50-O", "2026-10-15", "1111")
	october := uuid.New()
	if err := fileResult(e.pool, october, e.company, e.gst, "2026-10-01", "2026-10-31", e.user); err != nil {
		t.Fatal(err)
	}
	correction := uuid.New()
	approve, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := approve.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
	      VALUES ($1,$2,$3,$4,'Coverage',$5,'sales_invoice_lines')`, correction, october, e.company, e.gst, e.user); err != nil {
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
	if _, err := apply.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), e.user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := apply.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, doc); err != nil {
		t.Fatal(err)
	}
	if err := apply.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var approver, applier uuid.UUID
	if err := e.pool.QueryRow(ctx, `SELECT approved_by, applied_by FROM gst_correction_applications WHERE correction_id = $1`, correction).Scan(&approver, &applier); err != nil {
		t.Fatal(err)
	}
	if approver != e.user || applier != e.user {
		t.Fatalf("observed actors approver %s applier %s", approver, applier)
	}
	t.Logf("observed: approved_by and applied_by are both %s; gst_corrections has no requester", e.user)
	if err := fileResult(e.pool, uuid.New(), e.company, e.gst, "2026-10-10", "2026-10-20", e.user); !filingOverlap(err) {
		t.Fatalf("overlap after correction history: %v", err)
	}
	if liveHSN(t, e.pool, doc) != "3333" {
		t.Fatal("correction history changed when the later filing was refused")
	}
}

func TestR21NAmbiguousUpgrade(t *testing.T) {
	base := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := "spj_r21n_up_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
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
	defer pool.Close()
	user, group, company := uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ, loc, branch, cust := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	gst := "10ABCDE1234F1Z5"
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1,$2,'Up','x')`, user, user.String()+"@example.com")
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1,'NUPG','Up')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,'TRADE','Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,'WHOLE','Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,'WHOLESALE','Wholesale')`, typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1,$2,'NUPG','Up','Up',$3,'INR',4)`, company, group, gst); err != nil {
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
		VALUES ($1,$2,$3,$4,'NUP1','2026-06-20','2026-06-20',$5,'{"name":"Buyer"}','10','intra',100,9,9,0,0,118,'posted',$6)`,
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
	june, span := uuid.New(), uuid.New()
	must(`INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-06-01','2026-06-30','{"hsn":"1111"}',$4)`, june, company, gst, user)
	must(`INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-06-15','2026-07-15','{"hsn":"span"}',$4)`, span, company, gst, user)
	correction := uuid.New()
	must(`INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by)
	      VALUES ($1,$2,$3,$4,'Old overlap',$5)`, correction, june, company, gst, user)
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.gst_correction', $1, true), set_config('app.user_id', $2, true)`, correction.String(), user.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoice_lines SET hsn_code = '3333' WHERE invoice_id = $1`, inv); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("schema 58 correction on one of two covering filings: %v", err)
	}
	var beforeJune, beforeSpan string
	if err := pool.QueryRow(ctx, `SELECT snapshot::text FROM gst_filings WHERE id = $1`, june).Scan(&beforeJune); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT snapshot::text FROM gst_filings WHERE id = $1`, span).Scan(&beforeSpan); err != nil {
		t.Fatal(err)
	}
	err = Migrate(u.String())
	if !strings.Contains(err.Error(), "No filing was changed") || !strings.Contains(err.Error(), june.String()) || !strings.Contains(err.Error(), span.String()) {
		t.Fatalf("upgrade did not explain the overlap: %v", err)
	}
	var n int
	var gotJune, gotSpan, hsn string
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM gst_filings`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("filings after refused upgrade %d %v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT snapshot::text FROM gst_filings WHERE id = $1`, june).Scan(&gotJune); err != nil || gotJune != beforeJune {
		t.Fatalf("june filing changed: %s %v", gotJune, err)
	}
	if err := pool.QueryRow(ctx, `SELECT snapshot::text FROM gst_filings WHERE id = $1`, span).Scan(&gotSpan); err != nil || gotSpan != beforeSpan {
		t.Fatalf("span filing changed: %s %v", gotSpan, err)
	}
	if err := pool.QueryRow(ctx, `SELECT hsn_code FROM sales_invoice_lines WHERE invoice_id = $1`, inv).Scan(&hsn); err != nil || hsn != "3333" {
		t.Fatalf("refused upgrade rewrote the document: %s %v", hsn, err)
	}
	var version int64
	if err := pool.QueryRow(ctx, `SELECT version_id FROM goose_db_version WHERE is_applied ORDER BY id DESC LIMIT 1`).Scan(&version); err != nil || version != 58 {
		t.Fatalf("version after refused upgrade %d %v", version, err)
	}
}

func TestR21NOverlapRollback(t *testing.T) {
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

	dsn, pool := open("spj_r21n_down_")
	e := seedOnPool(t, pool)
	if err := fileResult(pool, uuid.New(), e.company, e.gst, "2026-06-01", "2026-06-30", e.user); err != nil {
		t.Fatal(err)
	}
	if err := fileResult(pool, uuid.New(), e.company, e.gst, "2026-07-01", "2026-07-31", e.user); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if err := down(dsn); err != nil {
		t.Fatalf("clean down: %v", err)
	}
	pool, err = pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `INSERT INTO gst_filings (id, company_id, gstin, period_start, period_end, snapshot, filed_by)
	      VALUES ($1,$2,$3,'2026-06-15','2026-07-15','{"m":"span"}',$4)`, uuid.New(), e.company, e.gst, e.user); err != nil {
		t.Fatalf("down did not restore the schema 58 filing insert: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM gst_filings WHERE company_id = $1 AND gstin = $2 AND period_start <= '2026-06-20' AND period_end >= '2026-06-20'`, e.company, e.gst).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rolled-back coverage %d %v", n, err)
	}

	kept, keptPool := open("spj_r21n_keep_")
	k := seedOnPool(t, keptPool)
	doc := uuid.New()
	k.post(t, doc, "KEEP1", "2026-06-15", "1111")
	filing := uuid.New()
	if err := fileResult(keptPool, filing, k.company, k.gst, "2026-06-01", "2026-06-30", k.user); err != nil {
		t.Fatal(err)
	}
	if _, err := keptPool.Exec(ctx, `INSERT INTO gst_corrections (id, filing_id, company_id, gstin, reason, approved_by, operation)
	      VALUES ($1,$2,$3,$4,'Keep',$5,'sales_invoice_lines')`, uuid.New(), filing, k.company, k.gst, k.user); err != nil {
		t.Fatal(err)
	}
	if err := down(kept); err == nil {
		t.Fatal("down removed correction history")
	}
	if err := fileResult(keptPool, uuid.New(), k.company, k.gst, "2026-06-15", "2026-06-20", k.user); !filingOverlap(err) {
		t.Fatalf("overlap after refused down: %v", err)
	}
}

func seedOnPool(t *testing.T, pool *pgxpool.Pool) r21gEnv {
	t.Helper()
	ctx := context.Background()
	e := r21gEnv{pool: pool, user: uuid.New(), company: uuid.New(), branch: uuid.New(), typ: uuid.New(), cust: uuid.New(), gst: "10ABCDE1234F1Z5"}
	group, cat, sub, loc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1,$2,'R21N','x')`, e.user, e.user.String()+"@example.com")
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1,'R21N','R21N')`, group)
	must(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1,$2,'TRADE','Trade')`, cat, group)
	must(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1,$2,'WHOLE','Wholesale')`, sub, cat)
	must(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1,$2,'WHOLESALE','Wholesale')`, e.typ, sub)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO companies (id, group_id, code, legal_name, short_name, tax_id, base_currency, fiscal_year_start)
	      VALUES ($1,$2,'R21N','R21N','R21N',$3,'INR',4)`, e.company, group, e.gst); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,true)`, e.company, e.typ); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1,$2,'HOMA','A','{"state":"10"}')`, loc, group)
	must(`INSERT INTO branches (id, company_id, code, name, location_id, gstin, address) VALUES ($1,$2,'HOMA','A',$3,$4,'{"state":"10"}')`, e.branch, e.company, loc, e.gst)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1,$2,'C1','Buyer','10')`, e.cust, e.company)
	return e
}
