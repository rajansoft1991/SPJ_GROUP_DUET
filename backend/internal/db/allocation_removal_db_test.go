package db

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"spjerp/internal/testdb"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openAllocDB(t *testing.T, prefix string) (*pgxpool.Pool, string) {
	t.Helper()
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(adminPool.Close)
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	dbURL := replaceDB(t, admin, name)
	return nil, dbURL
}

func TestAllocatedDocumentRemoval(t *testing.T) {
	_, dbURL := openAllocDB(t, "g02_alloc_removal")
	if err := Migrate(dbURL); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	fx := seedIntegrityFixture(t, ctx, pool)
	docs := seedAllocationDocs(t, ctx, pool, fx)

	allocatedInvoice := func(no string) uuid.UUID {
		t.Helper()
		inv := uuid.New()
		insertInvoice(t, ctx, pool, inv, fx.companyA, fx.branchA, docs.typA, no, docs.c1, fx.user)
		p1 := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, no+"-A", "10.00")
		p2 := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, no+"-B", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10), ($4,$2,'sales.invoice',$3,10)`, p1, fx.companyA, inv, p2)
		assertProblems(t, ctx, pool, 0)
		return inv
	}
	kept := func(doc uuid.UUID) {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, doc).Scan(&n); err != nil || n != 2 {
			t.Fatalf("allocations kept %d %v", n, err)
		}
	}

	inv := allocatedInvoice("RM-ID")
	moved := uuid.New()
	if _, err := pool.Exec(ctx, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, inv, moved); err == nil || !strings.Contains(err.Error(), "payment_allocations invoice") {
		t.Fatalf("allocated invoice id change: %v", err)
	}
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM sales_invoices WHERE invoice_no = 'RM-ID'`).Scan(&id); err != nil || id != inv {
		t.Fatalf("invoice id changed: %s %v", id, err)
	}
	kept(inv)
	assertProblems(t, ctx, pool, 0)

	inv = allocatedInvoice("RM-DEL")
	if _, err := pool.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, inv); err == nil || !strings.Contains(err.Error(), "payment_allocations invoice") {
		t.Fatalf("allocated invoice delete: %v", err)
	}
	kept(inv)
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE id = $1`, inv).Scan(&n); err != nil || n != 1 {
		t.Fatalf("allocated invoice removed: %d %v", n, err)
	}

	free := uuid.New()
	insertInvoice(t, ctx, pool, free, fx.companyA, fx.branchA, docs.typA, "RM-FREE", docs.c1, fx.user)
	freeMoved := uuid.New()
	mustPool(t, ctx, pool, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, free, freeMoved)
	mustPool(t, ctx, pool, `DELETE FROM sales_invoices WHERE id = $1`, freeMoved)

	bill := uuid.New()
	mustPool(t, ctx, pool, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,$4,'BILL-RM','2026-12-21',$5,'{}','SINV-RM','2026-12-21','2627','2026-12-21','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
		bill, fx.companyA, fx.branchA, docs.typA, docs.s1, fx.user)
	pay1 := docs.supplierPay(t, ctx, pool, fx, docs.s1, fx.branchA, "PV-RM1", "10.00")
	pay2 := docs.supplierPay(t, ctx, pool, fx, docs.s1, fx.branchA, "PV-RM2", "10.00")
	mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
		VALUES ($1,$2,'purchase.bill',$3,10), ($4,$2,'purchase.bill',$3,10)`, pay1, fx.companyA, bill, pay2)
	if _, err := pool.Exec(ctx, `UPDATE purchase_bills SET id = $2 WHERE id = $1`, bill, uuid.New()); err == nil || !strings.Contains(err.Error(), "payment_allocations bill") {
		t.Fatalf("allocated bill id change: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM purchase_bills WHERE id = $1`, bill); err == nil || !strings.Contains(err.Error(), "payment_allocations bill") {
		t.Fatalf("allocated bill delete: %v", err)
	}
	kept(bill)

	freeBill := uuid.New()
	mustPool(t, ctx, pool, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,$4,'BILL-FREE','2026-12-21',$5,'{}','SINV-FREE','2026-12-21','2627','2026-12-21','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
		freeBill, fx.companyA, fx.branchA, docs.typA, docs.s1, fx.user)
	mustPool(t, ctx, pool, `DELETE FROM purchase_bills WHERE id = $1`, freeBill)

	parentFirst := allocatedInvoice("RM-PF")
	next := uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, parentFirst, next); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, parentFirst, next); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("parent-first rekey: %v", err)
	}
	assertProblems(t, ctx, pool, 0)

	childFirst := allocatedInvoice("RM-CF")
	later := uuid.New()
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, childFirst, later); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, childFirst, later); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("child-first rekey: %v", err)
	}
	assertProblems(t, ctx, pool, 0)

	back := allocatedInvoice("RM-BACK")
	mid := uuid.New()
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, back, mid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, mid, back); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("superseded id rewrite: %v", err)
	}
	kept(back)
	assertProblems(t, ctx, pool, 0)

	cancel := allocatedInvoice("RM-CAN")
	mustPool(t, ctx, pool, `UPDATE sales_invoices SET status = 'cancelled' WHERE id = $1`, cancel)
	kept(cancel)

	retry := allocatedInvoice("RM-RETRY")
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, retry); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("allocated delete committed")
	}
	kept(retry)
	mustPool(t, ctx, pool, `DELETE FROM payment_allocations WHERE doc_id = $1`, retry)
	mustPool(t, ctx, pool, `DELETE FROM sales_invoices WHERE id = $1`, retry)

	race := allocatedInvoice("RM-RACE")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := pool.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, race)
		errs <- err
	}()
	go func() {
		defer wg.Done()
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RM-RACE-C", "10.00")
		errs <- alloc(ctx, pool, pay, fx.companyA, "sales.invoice", race, "10")
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !strings.Contains(err.Error(), "payment_allocations") && !strings.Contains(err.Error(), "reference") {
			t.Fatalf("race: %v", err)
		}
	}
	assertProblems(t, ctx, pool, 0)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE id = $1`, race).Scan(&n); err != nil {
		t.Fatal(err)
	}
	var allocs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, race).Scan(&allocs); err != nil {
		t.Fatal(err)
	}
	if n == 0 && allocs != 0 {
		t.Fatal("race deleted the invoice and left allocations")
	}
	if n == 1 && allocs < 2 {
		t.Fatal("race dropped an allocation")
	}
}

func TestAllocatedRemovalUpgrade(t *testing.T) {
	_, dbURL := openAllocDB(t, "g02_alloc_removal_up")
	migrateTo(t, dbURL, 54)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	fx := seedIntegrityFixture(t, ctx, pool)
	docs := seedAllocationDocs(t, ctx, pool, fx)
	inv := uuid.New()
	insertInvoice(t, ctx, pool, inv, fx.companyA, fx.branchA, docs.typA, "RM-OLD", docs.c1, fx.user)
	pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-OLD-RM", "10.00")
	mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
		VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, inv)
	mustPool(t, ctx, pool, `DELETE FROM sales_invoices WHERE id = $1`, inv)
	pool.Close()
	if err := Migrate(dbURL); err == nil || !strings.Contains(err.Error(), "reference integrity preflight failed") {
		t.Fatalf("upgrade should halt on the orphan allocation: %v", err)
	}
	pool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, inv).Scan(&n); err != nil || n != 1 {
		t.Fatalf("preflight rewrote the orphan allocation: %d %v", n, err)
	}
	var version int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil || version == 56 {
		t.Fatalf("schema reached %d %v", version, err)
	}
}
