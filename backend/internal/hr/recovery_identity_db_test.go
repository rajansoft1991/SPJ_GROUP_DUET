package hr_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/hr"
	"spjerp/internal/testdb"
)

func TestRecoverySettlementIdentity(t *testing.T) {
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

	group, company, branch, loc, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	e1, e2 := uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "RI" + strings.ToUpper(uuid.NewString()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Recovery identity group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Recovery identity', 'x')`, user, "ri-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Recovery identity co', 'Recovery identity co', 'INR', 4, '')`, []any{company, group, code}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Trade')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Identity yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Identity branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'E101', 'Asha', '2024-04-01', $4)`, e1, company, branch, user)
	must(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'E102', 'Ravi', '2024-04-01', $4)`, e2, company, branch, user)

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := hr.RecordRecoveryCharge(ctx, tx, hr.RecoveryCharge{Company: company, Employee: e1, SourceRef: "shift-9", Kind: "shortage", Amount: 15000, Approved: true}); err != nil {
			return err
		}
		if _, err := hr.RecordRecoveryCharge(ctx, tx, hr.RecoveryCharge{Company: company, Employee: e2, SourceRef: "shift-9", Kind: "shortage", Amount: 15000, Approved: true}); err == nil {
			t.Fatal("same source accepted a different employee")
		}
		if _, err := hr.RecordRecoveryCharge(ctx, tx, hr.RecoveryCharge{Company: company, Employee: e1, SourceRef: "hand-9", Kind: "handover", Amount: 8000, Approved: false}); err != nil {
			return err
		}
		if err := hr.SettleRecoveryOther(ctx, tx, company, "hand-9", "cash-u", 1000); err == nil {
			t.Fatal("unapproved charge was settled")
		}
		if err := hr.SettleRecoveryOther(ctx, tx, company, "shift-9", "cash-a", 5000); err != nil {
			return err
		}
		if err := hr.SettleRecoveryOther(ctx, tx, company, "shift-9", "cash-a", 5000); err != nil {
			return err
		}
		return hr.SettleRecoveryOther(ctx, tx, company, "shift-9", "cash-b", 5000)
	})
	if err != nil {
		t.Fatal(err)
	}
	var open int64
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		open, err = hr.RecoveryBalance(ctx, tx, company, e1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if open != 5000 {
		t.Fatalf("open after two settlements %d", open)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return hr.SettleRecoveryOther(ctx, tx, company, "shift-9", "cash-a", 4000)
	})
	if err == nil {
		t.Fatal("same settlement identity accepted a different amount")
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return hr.SettleRecoveryOther(ctx, tx, company, "shift-9", "cash-c", 6000)
	})
	if err == nil {
		t.Fatal("settlement above the open balance was accepted")
	}

	run := uuid.New()
	must(`INSERT INTO payroll_runs (id, company_id, branch_id, period, pay_date, created_by) VALUES ($1, $2, $3, '2026-06-01', '2026-06-30', $4)`, run, company, branch, user)
	must(`INSERT INTO payslips (run_id, employee_id, company_id, branch_id, employee, days_in_month, employed_days, lop_days, paid_days,
		basic, hra, special, gross, pf_employee, esi_employee, pt, tds, other_deductions, recovery_deduction, total_deductions, net, pf_employer, esi_employer)
		VALUES ($1, $2, $3, $4, '{}', 30, 30, 0, 30, 10000, 0, 0, 10000, 0, 0, 0, 0, 200, 40, 240, 9760, 0, 0)`, run, e1, company, branch)

	start := make(chan struct{})
	done := make(chan error, 2)
	go func() {
		<-start
		done <- db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return hr.ApplyRecoveries(ctx, tx, company, run)
		})
	}()
	go func() {
		<-start
		done <- db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return hr.SettleRecoveryOther(ctx, tx, company, "shift-9", "cash-d", 1000)
		})
	}()
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		open, err = hr.RecoveryBalance(ctx, tx, company, e1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if open != 0 {
		t.Fatalf("after payroll and other settlement %d", open)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return hr.ReverseRecoveries(ctx, tx, run)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		open, err = hr.RecoveryBalance(ctx, tx, company, e1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if open != 4000 {
		t.Fatalf("payroll reversal left %d", open)
	}
}
