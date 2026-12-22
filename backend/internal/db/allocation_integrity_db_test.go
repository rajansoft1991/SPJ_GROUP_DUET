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

func TestPaymentAllocationIntegrity(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("g02_alloc_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	dbURL := replaceDB(t, admin, name)
	if err := Migrate(dbURL); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	fx := seedIntegrityFixture(t, ctx, pool)
	docs := seedAllocationDocs(t, ctx, pool, fx)

	t.Run("same party partial receipt commits", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-OK", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invC1)
		assertProblems(t, ctx, pool, 0)
	})

	t.Run("unallocated advance commits", func(t *testing.T) {
		docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-ADV", "15.00")
		assertProblems(t, ctx, pool, 0)
	})

	t.Run("wrong party receipt refused", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c2, fx.branchA, "RV-C2", "10.00")
		err := alloc(ctx, pool, pay, fx.companyA, "sales.invoice", docs.invC1, "10")
		if err == nil || !strings.Contains(err.Error(), "payment_allocations party") {
			t.Fatalf("wrong-party allocation: %v", err)
		}
		assertNoAlloc(t, ctx, pool, pay)
	})

	t.Run("party change of allocated receipt refused", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-CH", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invParty)
		_, err := pool.Exec(ctx, `UPDATE payments SET party_id = $2, party_name = 'C2' WHERE id = $1`, pay, docs.c2)
		if err == nil || !strings.Contains(err.Error(), "payment_allocations party") {
			t.Fatalf("party change: %v", err)
		}
		var party uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT party_id FROM payments WHERE id = $1`, pay).Scan(&party); err != nil || party != docs.c1 {
			t.Fatalf("party change left %s %v", party, err)
		}
	})

	t.Run("invoice customer change refused", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-INV", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invCust)
		_, err := pool.Exec(ctx, `UPDATE sales_invoices SET customer_id = $2 WHERE id = $1`, docs.invCust, docs.c2)
		if err == nil || !strings.Contains(err.Error(), "payment_allocations party") {
			t.Fatalf("invoice customer change: %v", err)
		}
	})

	t.Run("other branch refused", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA2, "RV-BR", "10.00")
		err := alloc(ctx, pool, pay, fx.companyA, "sales.invoice", docs.invC1, "10")
		if err == nil || !strings.Contains(err.Error(), "payment_allocations branch") {
			t.Fatalf("other branch: %v", err)
		}
		pay2 := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-BR2", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay2, fx.companyA, docs.invBranch)
		_, err = pool.Exec(ctx, `UPDATE payments SET branch_id = $2 WHERE id = $1`, pay2, fx.branchA2)
		if err == nil || !strings.Contains(err.Error(), "payment_allocations branch") {
			t.Fatalf("payment branch change: %v", err)
		}
	})

	t.Run("receipt against a bill refused", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-KIND", "10.00")
		err := alloc(ctx, pool, pay, fx.companyA, "purchase.bill", docs.billS1, "10")
		if err == nil || !strings.Contains(err.Error(), "payment_allocations kind") {
			t.Fatalf("kind mismatch: %v", err)
		}
	})

	t.Run("other company invoice refused", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-CO", "10.00")
		err := alloc(ctx, pool, pay, fx.companyA, "sales.invoice", docs.invB, "10")
		if err == nil || !strings.Contains(err.Error(), "payment_allocations invoice") {
			t.Fatalf("other company: %v", err)
		}
	})

	t.Run("supplier payment rules", func(t *testing.T) {
		ok := docs.supplierPay(t, ctx, pool, fx, docs.s1, fx.branchA, "PV-OK", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'purchase.bill',$3,10)`, ok, fx.companyA, docs.billS1)
		bad := docs.supplierPay(t, ctx, pool, fx, docs.s2, fx.branchA, "PV-S2", "10.00")
		err := alloc(ctx, pool, bad, fx.companyA, "purchase.bill", docs.billS1, "10")
		if err == nil || !strings.Contains(err.Error(), "payment_allocations party") {
			t.Fatalf("wrong supplier: %v", err)
		}
		_, err = pool.Exec(ctx, `UPDATE purchase_bills SET supplier_id = $2 WHERE id = $1`, docs.billS1, docs.s2)
		if err == nil || !strings.Contains(err.Error(), "payment_allocations party") {
			t.Fatalf("bill supplier change: %v", err)
		}
	})

	t.Run("removal and reassignment commit", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-RE", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invMove)
		mustPool(t, ctx, pool, `UPDATE payment_allocations SET doc_id = $2 WHERE payment_id = $1`, pay, docs.invMove2)
		mustPool(t, ctx, pool, `DELETE FROM payment_allocations WHERE payment_id = $1`, pay)
		assertNoAlloc(t, ctx, pool, pay)
	})

	t.Run("multi-step party rewrite commits", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-MS", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invStep)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM payment_allocations WHERE payment_id = $1`, pay); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE payments SET party_id = $2, party_name = 'C2' WHERE id = $1`, pay, docs.c2); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET customer_id = $2 WHERE id = $1`, docs.invStep, docs.c2); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invStep); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("multi-step rewrite: %v", err)
		}
		assertProblems(t, ctx, pool, 0)
	})

	t.Run("cancelled receipt keeps a matching allocation", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-CAN", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invCancel)
		mustPool(t, ctx, pool, `UPDATE payments SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = 'test' WHERE id = $1`, pay, fx.user)
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE payment_id = $1`, pay).Scan(&n); err != nil || n != 1 {
			t.Fatalf("cancel dropped the allocation: %d %v", n, err)
		}
	})

	t.Run("failed commit rolls back", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c2, fx.branchA, "RV-RB", "10.00")
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invC1); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err == nil {
			t.Fatal("wrong-party allocation committed")
		}
		assertNoAlloc(t, ctx, pool, pay)
	})

	t.Run("interbranch transfer stays valid", func(t *testing.T) {
		mustPool(t, ctx, pool, `UPDATE stock_docs SET status = 'posted' WHERE id = $1`, fx.transferA)
		assertProblems(t, ctx, pool, 0)
	})

	t.Run("concurrent parent edits stay consistent", func(t *testing.T) {
		pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-CC", "10.00")
		mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
			VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invRace)
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := pool.Exec(ctx, `UPDATE payments SET party_id = $2, party_name = 'C2' WHERE id = $1`, pay, docs.c2)
			errs <- err
		}()
		go func() {
			defer wg.Done()
			_, err := pool.Exec(ctx, `UPDATE sales_invoices SET customer_id = $2 WHERE id = $1`, docs.invRace, docs.c3)
			errs <- err
		}()
		wg.Wait()
		close(errs)
		failed := 0
		for err := range errs {
			if err != nil {
				failed++
			}
		}
		if failed == 0 {
			t.Fatal("both conflicting parent edits committed")
		}
		assertProblems(t, ctx, pool, 0)
	})
}

func TestAllocationUpgradePreflight(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("g02_alloc_upgrade_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	dbURL := replaceDB(t, admin, name)
	migrateTo(t, dbURL, 54)
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	fx := seedIntegrityFixture(t, ctx, pool)
	docs := seedAllocationDocs(t, ctx, pool, fx)
	pay := docs.receipt(t, ctx, pool, fx, docs.c2, fx.branchA, "RV-OLD", "10.00")
	mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
		VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invC1)
	pool.Close()

	if err := Migrate(dbURL); err == nil || !strings.Contains(err.Error(), "reference integrity preflight failed") || !strings.Contains(err.Error(), "payment_allocations party") {
		t.Fatalf("upgrade should halt on the wrong-party allocation: %v", err)
	}
	pool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var party uuid.UUID
	var amount string
	if err := pool.QueryRow(ctx, `SELECT p.party_id, a.amount::text FROM payment_allocations a JOIN payments p ON p.id = a.payment_id WHERE a.payment_id = $1`, pay).Scan(&party, &amount); err != nil {
		t.Fatal(err)
	}
	if party != docs.c2 || amount != "10.00" {
		t.Fatalf("preflight rewrote the allocation: %s %s", party, amount)
	}
	var version int64
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version >= 56 {
		t.Fatal("schema reached 56 with a wrong-party allocation")
	}
}

func TestAllocationValidUpgrade(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	name := fmt.Sprintf("g02_alloc_valid_test_%d", time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	dbURL := replaceDB(t, admin, name)
	migrateTo(t, dbURL, 54)
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	fx := seedIntegrityFixture(t, ctx, pool)
	docs := seedAllocationDocs(t, ctx, pool, fx)
	pay := docs.receipt(t, ctx, pool, fx, docs.c1, fx.branchA, "RV-UP", "10.00")
	mustPool(t, ctx, pool, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount)
		VALUES ($1,$2,'sales.invoice',$3,10)`, pay, fx.companyA, docs.invC1)
	pool.Close()
	if err := Migrate(dbURL); err != nil {
		t.Fatal(err)
	}
	pool, err = pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var version int64
	latest, err := MigrationVersions()
	if err != nil || len(latest) == 0 {
		t.Fatalf("migration versions: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&version); err != nil || version != latest[len(latest)-1] {
		t.Fatalf("valid allocation upgrade stopped at %d %v", version, err)
	}
	assertProblems(t, ctx, pool, 0)
	bad := docs.receipt(t, ctx, pool, fx, docs.c2, fx.branchA, "RV-UP2", "10.00")
	if err := alloc(ctx, pool, bad, fx.companyA, "sales.invoice", docs.invC1, "10"); err == nil {
		t.Fatal("upgraded database accepted a wrong-party allocation")
	}
}

type allocationDocs struct {
	c1, c2, c3, s1, s2                                   uuid.UUID
	invC1, invParty, invCust, invMove, invMove2          uuid.UUID
	invStep, invCancel, invRace, invB, invBranch, billS1 uuid.UUID
	typA, typB                                           uuid.UUID
}

func seedAllocationDocs(t *testing.T, ctx context.Context, pool *pgxpool.Pool, fx integrityFixture) allocationDocs {
	t.Helper()
	d := allocationDocs{
		c1: uuid.New(), c2: uuid.New(), c3: uuid.New(), s1: uuid.New(), s2: uuid.New(),
		invC1: uuid.New(), invParty: uuid.New(), invCust: uuid.New(), invMove: uuid.New(), invMove2: uuid.New(),
		invStep: uuid.New(), invCancel: uuid.New(), invRace: uuid.New(), invB: uuid.New(), invBranch: uuid.New(), billS1: uuid.New(),
	}
	if err := pool.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`, fx.companyA).Scan(&d.typA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`, fx.companyB).Scan(&d.typB); err != nil {
		t.Fatal(err)
	}
	mustPool(t, ctx, pool, `INSERT INTO customers (id, company_id, code, name, state_code) VALUES
		($1,$2,'C1','C1','27'), ($3,$2,'C2','C2','27'), ($4,$2,'C3','C3','27')`, d.c1, fx.companyA, d.c2, d.c3)
	custB := uuid.New()
	mustPool(t, ctx, pool, `INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1,$2,'CB','CB','27')`, custB, fx.companyB)
	mustPool(t, ctx, pool, `INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES
		($1,$2,'S1','S1','27'), ($3,$2,'S2','S2','27')`, d.s1, fx.companyA, d.s2)
	insertInvoice(t, ctx, pool, d.invC1, fx.companyA, fx.branchA, d.typA, "INV-C1", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invParty, fx.companyA, fx.branchA, d.typA, "INV-PARTY", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invCust, fx.companyA, fx.branchA, d.typA, "INV-CUST", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invMove, fx.companyA, fx.branchA, d.typA, "INV-MOVE", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invMove2, fx.companyA, fx.branchA, d.typA, "INV-MOVE2", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invStep, fx.companyA, fx.branchA, d.typA, "INV-STEP", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invCancel, fx.companyA, fx.branchA, d.typA, "INV-CAN", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invRace, fx.companyA, fx.branchA, d.typA, "INV-RACE", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invBranch, fx.companyA, fx.branchA, d.typA, "INV-BR", d.c1, fx.user)
	insertInvoice(t, ctx, pool, d.invB, fx.companyB, fx.branchB, d.typB, "INV-B", custB, fx.user)
	mustPool(t, ctx, pool, `INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_no, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,$4,'BILL1','2026-12-21',$5,'{}','SINV1','2026-12-21','2627','2026-12-21','27','intra',100,0,0,0,0,100,'posted',$6,$6,now())`,
		d.billS1, fx.companyA, fx.branchA, d.typA, d.s1, fx.user)
	return d
}

func (d allocationDocs) receipt(t *testing.T, ctx context.Context, pool *pgxpool.Pool, fx integrityFixture, party, branch uuid.UUID, no, amount string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustPool(t, ctx, pool, `INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,'receipt','customer',$4,'party',$5,$6,'2026-12-21',$7,'cash','posted',$8,$8,now())`,
		id, fx.companyA, branch, party, fx.cashA, no, amount, fx.user)
	return id
}

func (d allocationDocs) supplierPay(t *testing.T, ctx context.Context, pool *pgxpool.Pool, fx integrityFixture, party, branch uuid.UUID, no, amount string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustPool(t, ctx, pool, `INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_no, payment_date, amount, mode, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,'payment','supplier',$4,'party',$5,$6,'2026-12-21',$7,'cash','posted',$8,$8,now())`,
		id, fx.companyA, branch, party, fx.cashA, no, amount, fx.user)
	return id
}

func insertInvoice(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id, company, branch, typ uuid.UUID, no string, customer, user uuid.UUID) {
	t.Helper()
	mustPool(t, ctx, pool, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_no, invoice_date, due_date, customer_id, customer, place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, status, created_by, posted_by, posted_at)
		VALUES ($1,$2,$3,$4,$5,'2026-12-21','2026-12-21',$6,'{}','27','intra',100,0,0,0,0,100,'posted',$7,$7,now())`,
		id, company, branch, typ, no, customer, user)
}

func alloc(ctx context.Context, pool *pgxpool.Pool, pay, company uuid.UUID, docType string, doc uuid.UUID, amount string) error {
	_, err := pool.Exec(ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1,$2,$3,$4,$5)`,
		pay, company, docType, doc, amount)
	return err
}

func assertProblems(t *testing.T, ctx context.Context, pool *pgxpool.Pool, want int) {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reference_problems()`).Scan(&n); err != nil || n != want {
		t.Fatalf("reference_problems=%d want %d %v", n, want, err)
	}
}

func assertNoAlloc(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pay uuid.UUID) {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE payment_id = $1`, pay).Scan(&n); err != nil || n != 0 {
		t.Fatalf("allocation remained: %d %v", n, err)
	}
}

func mustPool(t *testing.T, ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
