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

func TestEmployeeShortageRecovery(t *testing.T) {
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
	e1, e2, run := uuid.New(), uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	code := "RC" + strings.ToUpper(uuid.NewString()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Recovery group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Recovery', 'x')`, user, "rec-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Recovery co', 'Recovery co', 'INR', 4, '')`, []any{company, group, code}},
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
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Recovery yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Recovery branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'E001', 'Asha', '2024-04-01', $4)`, e1, company, branch, user)
	must(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'E002', 'Ravi', '2024-04-01', $4)`, e2, company, branch, user)

	var first uuid.UUID
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		first, err = hr.RecordRecoveryCharge(ctx, tx, hr.RecoveryCharge{Company: company, Employee: e1, SourceRef: "shift-1", Kind: "shortage", Amount: 15000, Approved: true})
		if err != nil {
			return err
		}
		again, err := hr.RecordRecoveryCharge(ctx, tx, hr.RecoveryCharge{Company: company, Employee: e1, SourceRef: "shift-1", Kind: "shortage", Amount: 15000, Approved: true})
		if err != nil {
			return err
		}
		if again != first {
			t.Fatal("retry wrote a second charge")
		}
		if _, err := hr.RecordRecoveryCharge(ctx, tx, hr.RecoveryCharge{Company: company, Employee: e2, SourceRef: "hand-1", Kind: "handover", Amount: 8000, Approved: false}); err != nil {
			return err
		}
		if _, err := hr.RecordRecoveryCharge(ctx, tx, hr.RecoveryCharge{Company: company, Employee: e2, SourceRef: "shift-2", Kind: "shortage", Amount: 4000, Approved: true}); err != nil {
			return err
		}
		return hr.SettleRecoveryOther(ctx, tx, company, "shift-1", "cash-1", 5000)
	})
	if err != nil {
		t.Fatal(err)
	}
	var open1, open2 int64
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		open1, err = hr.RecoveryBalance(ctx, tx, company, e1)
		if err != nil {
			return err
		}
		open2, err = hr.RecoveryBalance(ctx, tx, company, e2)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if open1 != 10000 || open2 != 4000 {
		t.Fatalf("open balances %d %d", open1, open2)
	}

	must(`INSERT INTO payroll_runs (id, company_id, branch_id, period, pay_date, created_by) VALUES ($1, $2, $3, '2026-06-01', '2026-06-30', $4)`, run, company, branch, user)
	must(`INSERT INTO payslips (run_id, employee_id, company_id, branch_id, employee, days_in_month, employed_days, lop_days, paid_days,
		basic, hra, special, gross, pf_employee, esi_employee, pt, tds, other_deductions, recovery_deduction, total_deductions, net, pf_employer, esi_employer)
		VALUES ($1, $2, $3, $4, '{}', 30, 30, 0, 30, 10000, 0, 0, 10000, 0, 0, 0, 0, 200, 60, 260, 9740, 0, 0)`, run, e1, company, branch)

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return hr.ApplyRecoveries(ctx, tx, company, run)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		open1, err = hr.RecoveryBalance(ctx, tx, company, e1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if open1 != 4000 {
		t.Fatalf("after partial recovery %d", open1)
	}
	var manual string
	if err := pool.QueryRow(ctx, `SELECT other_deductions::text FROM payslips WHERE run_id = $1`, run).Scan(&manual); err != nil {
		t.Fatal(err)
	}
	if manual != "200.00" {
		t.Fatalf("manual deduction changed to %s", manual)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		return hr.ReverseRecoveries(ctx, tx, run)
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		open1, err = hr.RecoveryBalance(ctx, tx, company, e1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if open1 != 10000 {
		t.Fatalf("cancel left balance %d", open1)
	}
}
