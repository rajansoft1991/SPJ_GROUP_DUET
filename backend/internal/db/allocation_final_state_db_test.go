package db

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAllocationFinalState(t *testing.T) {
	_, dbURL := openAllocDB(t, "g02_alloc_final")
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

	insertBill := func(id uuid.UUID, no string) {
		t.Helper()
		mustPool(t, ctx, pool, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,$5,'2026-12-21',$6,'{}',$7,'2026-12-21','2627','2026-12-21','27','intra',100,0,0,0,0,100,'posted',$8,$8,now())`,
			id, fx.companyA, fx.branchA, docs.typA, no, docs.s1, "S-"+no, fx.user)
	}
	allocatedInvoice := func(no string) (uuid.UUID, uuid.UUID, uuid.UUID) {
		t.Helper()
		inv := uuid.New()
		insertInvoice(t, ctx, pool, inv, fx.companyA, fx.branchA, docs.typA, no, docs.c1, fx.user)
		p1 := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, no+"-A", "10.00")
		p2 := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, no+"-B", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10), ($4,$2,'sales.invoice',$3,10)`, p1, fx.companyA, inv, p2)
		assertProblems(t, ctx, pool, 0)
		return inv, p1, p2
	}
	allocatedBill := func(no string) (uuid.UUID, uuid.UUID, uuid.UUID) {
		t.Helper()
		bill := uuid.New()
		insertBill(bill, no)
		p1 := docs.supplierPay(t, ctx, pool, fx, docs.s1, fx.branchA, no+"-A", "10.00")
		p2 := docs.supplierPay(t, ctx, pool, fx, docs.s1, fx.branchA, no+"-B", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'purchase.bill',$3,10), ($4,$2,'purchase.bill',$3,10)`, p1, fx.companyA, bill, p2)
		assertProblems(t, ctx, pool, 0)
		return bill, p1, p2
	}
	commitTx := func(t *testing.T, label string, body func(tx pgx.Tx)) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		body(tx)
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM reference_problems()`).Scan(&n); err != nil || n != 0 {
			_ = tx.Rollback(ctx)
			t.Fatalf("%s problems before commit: %d %v", label, n, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		assertProblems(t, ctx, pool, 0)
	}

	inv, p1, _ := allocatedInvoice("FS-MOVE")
	temp := uuid.New()
	commitTx(t, "invoice allocations return and temporary invoice is removed", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,'FS-MOVE-B','2026-12-21','2026-12-21',$5,'{}','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
			temp, fx.companyA, fx.branchA, docs.typA, docs.c1, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, inv, temp); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, temp, inv); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, temp); err != nil {
			t.Fatal(err)
		}
	})
	var kept int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, inv).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("returned allocations: %d %v", kept, err)
	}

	inv, p1, _ = allocatedInvoice("FS-TEMP")
	temp = uuid.New()
	commitTx(t, "temporary allocation is removed with its invoice", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,'FS-TEMP-B','2026-12-21','2026-12-21',$5,'{}','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
			temp, fx.companyA, fx.branchA, docs.typA, docs.c1, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1,$2,'sales.invoice',$3,10)`, p1, fx.companyA, temp); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payment_allocations WHERE payment_id = $1 AND doc_id = $2`, p1, temp); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, temp); err != nil {
			t.Fatal(err)
		}
	})

	inv, _, _ = allocatedInvoice("FS-REKEY")
	mid, final := uuid.New(), uuid.New()
	commitTx(t, "invoice rekey A to B to C", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, inv, mid); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, inv, mid); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET id = $2 WHERE id = $1`, mid, final); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, mid, final); err != nil {
			t.Fatal(err)
		}
	})
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, final).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("rekeyed allocations: %d %v", kept, err)
	}

	bill, bp1, _ := allocatedBill("FS-BILL")
	temp = uuid.New()
	commitTx(t, "bill allocations return and temporary bill is removed", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,'FS-BILL-B','2026-12-21',$5,'{}','S-FS-BILL-B','2026-12-21','2627','2026-12-21','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
			temp, fx.companyA, fx.branchA, docs.typA, docs.s1, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, bill, temp); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, temp, bill); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM purchase_bills WHERE id = $1`, temp); err != nil {
			t.Fatal(err)
		}
	})
	temp = uuid.New()
	commitTx(t, "temporary bill allocation is removed", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,'FS-BILL-T','2026-12-21',$5,'{}','S-FS-BILL-T','2026-12-21','2627','2026-12-21','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
			temp, fx.companyA, fx.branchA, docs.typA, docs.s1, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1,$2,'purchase.bill',$3,10)`, bp1, fx.companyA, temp); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payment_allocations WHERE payment_id = $1 AND doc_id = $2`, bp1, temp); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM purchase_bills WHERE id = $1`, temp); err != nil {
			t.Fatal(err)
		}
	})
	mid, final = uuid.New(), uuid.New()
	commitTx(t, "bill rekey A to B to C", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `UPDATE purchase_bills SET id = $2 WHERE id = $1`, bill, mid); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, bill, mid); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE purchase_bills SET id = $2 WHERE id = $1`, mid, final); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, mid, final); err != nil {
			t.Fatal(err)
		}
	})

	inv, p1, _ = allocatedInvoice("FS-FIX")
	other := uuid.New()
	insertInvoice(t, ctx, pool, other, fx.companyA, fx.branchA, docs.typA, "FS-FIX-C2", docs.c2, fx.user)
	commitTx(t, "allocation corrected before commit", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $3 WHERE payment_id = $1 AND doc_id = $2`, p1, inv, other); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $3 WHERE payment_id = $1 AND doc_id = $2`, p1, other, inv); err != nil {
			t.Fatal(err)
		}
	})

	inv, p1, p2 := allocatedInvoice("FS-BAD")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $3 WHERE payment_id = $1 AND doc_id = $2`, p1, inv, other); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err == nil || !strings.Contains(err.Error(), "payment_allocations") {
		t.Fatalf("surviving wrong-party allocation: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, inv).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("failed rewrite changed allocations: %d %v", kept, err)
	}
	assertProblems(t, ctx, pool, 0)

	temp = uuid.New()
	insertInvoice(t, ctx, pool, temp, fx.companyA, fx.branchA, docs.typA, "FS-LEFT", docs.c1, fx.user)
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, inv, temp); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, temp); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err == nil || !strings.Contains(err.Error(), "payment_allocations") {
		t.Fatalf("surviving allocation on a removed invoice: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, inv).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("rejected removal changed allocations: %d %v", kept, err)
	}
	_ = p2

	retryInv, _, _ := allocatedInvoice("FS-RETRY")
	retryTemp := uuid.New()
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,$4,'FS-RETRY-B','2026-12-21','2026-12-21',$5,'{}','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
		retryTemp, fx.companyA, fx.branchA, docs.typA, docs.c1, fx.user); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, retryInv, retryTemp); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, retryTemp); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("allocation left on a missing invoice committed")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE id = $1`, retryTemp).Scan(&kept); err != nil || kept != 0 {
		t.Fatalf("rolled back invoice remained: %d %v", kept, err)
	}
	commitTx(t, "retry returns the allocations", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
			VALUES ($1,$2,$3,$4,'FS-RETRY-B','2026-12-21','2026-12-21',$5,'{}','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
			retryTemp, fx.companyA, fx.branchA, docs.typA, docs.c1, fx.user); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, retryInv, retryTemp); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_allocations SET doc_id = $2 WHERE doc_id = $1`, retryTemp, retryInv); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, retryTemp); err != nil {
			t.Fatal(err)
		}
	})

	free := uuid.New()
	insertInvoice(t, ctx, pool, free, fx.companyA, fx.branchA, docs.typA, "FS-FREE", docs.c1, fx.user)
	pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "FS-FREE-R", "10.00")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := pool.Exec(ctx, `DELETE FROM sales_invoices WHERE id = $1`, free)
		errs <- err
	}()
	go func() {
		defer wg.Done()
		errs <- alloc(ctx, pool, pay, fx.companyA, "sales.invoice", free, "10")
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !strings.Contains(err.Error(), "payment_allocations") && !strings.Contains(err.Error(), "reference") {
			t.Fatalf("unallocated removal race: %v", err)
		}
	}
	assertProblems(t, ctx, pool, 0)
	var invoices, allocs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE id = $1`, free).Scan(&invoices); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, free).Scan(&allocs); err != nil {
		t.Fatal(err)
	}
	if invoices == 0 && allocs != 0 {
		t.Fatal("unallocated race deleted the invoice and left an allocation")
	}
	if invoices == 1 && allocs > 1 {
		t.Fatal("unallocated race duplicated an allocation")
	}

	freeBill := uuid.New()
	insertBill(freeBill, "FS-FREE-BILL")
	billPay := docs.supplierPay(t, ctx, pool, fx, docs.s1, fx.branchA, "FS-FREE-BP", "10.00")
	errs = make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := pool.Exec(ctx, `DELETE FROM purchase_bills WHERE id = $1`, freeBill)
		errs <- err
	}()
	go func() {
		defer wg.Done()
		errs <- alloc(ctx, pool, billPay, fx.companyA, "purchase.bill", freeBill, "10")
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !strings.Contains(err.Error(), "payment_allocations") && !strings.Contains(err.Error(), "reference") {
			t.Fatalf("unallocated bill race: %v", err)
		}
	}
	assertProblems(t, ctx, pool, 0)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM purchase_bills WHERE id = $1`, freeBill).Scan(&invoices); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE doc_id = $1`, freeBill).Scan(&allocs); err != nil {
		t.Fatal(err)
	}
	if invoices == 0 && allocs != 0 {
		t.Fatal("unallocated bill race deleted the bill and left an allocation")
	}
}
