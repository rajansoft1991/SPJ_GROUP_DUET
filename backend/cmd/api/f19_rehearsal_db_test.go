package main

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/f19rehearsal"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF19Rehearsal is the executable evidence for F19 (docs/F19_DEPARTMENT_DEFINITIONS.md). It runs
// on a fresh disposable database with synthetic data only: group SYNG with Alpha Traders (ALP1,
// admin-only head office HO01 and branch DLT1) and Beta Fuels (BET1, branch RNC1, no head office),
// and a second group SYNH. It shows a rename, an inactive definition, ambiguous old text kept in
// review, a department-specific designation, a transfer that keeps its history, refused
// cross-group links, refused circular reporting and that nothing in the access code reads any of it.
func TestF19Rehearsal(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f19_rehearsal_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F19 rehearsal"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	refused := func(want string, q string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, q, args...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want refusal %q, got %v\n%s", want, err, q)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return n
	}

	// The synthetic world.
	g, h := uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNG', 'Synthetic group'), ($2, 'SYNH', 'Other synthetic group')`, g, h)
	alpha, beta, other := uuid.New(), uuid.New(), uuid.New()
	insertCompany(t, pool, alpha, g, "ALP1", "Alpha Traders", uuid.Nil)
	insertCompany(t, pool, beta, g, "BET1", "Beta Fuels", uuid.Nil)
	insertCompany(t, pool, other, h, "OTH1", "Other Group Co", uuid.Nil)
	branch := func(company, group uuid.UUID, code, kind string) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, group, code)
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $4, $5, '{}')`, id, company, loc, code, kind)
		return id
	}
	alphaHO := branch(alpha, g, "HO01", "head_office")
	alphaDLT := branch(alpha, g, "DLT1", "branch")
	betaRNC := branch(beta, g, "RNC1", "branch")
	otherBR := branch(other, h, "OTB1", "branch")
	admin := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'f19.admin@example.invalid', 'Synthetic admin', 'x')`, admin)
	employee := func(company, br uuid.UUID, code, dept, desig, joined string, left *string) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO employees (id, company_id, branch_id, code, name, department, designation, joining_date, leaving_date, created_by)
			VALUES ($1, $2, $3, $4, 'Synthetic employee ' || $4, $5, $6, $7, $8, $9)`, id, company, br, code, dept, desig, joined, left, admin)
		return id
	}
	e1 := employee(alpha, alphaHO, "E001", "Accounts", "Accountant", "2026-04-01", nil)
	e2 := employee(beta, betaRNC, "E002", "Accounts", "Accountant", "2026-04-01", nil)
	e3a := employee(alpha, alphaDLT, "E003", "sales ", "Sales Executive", "2026-04-01", nil) // employment 1 of person 3
	e4 := employee(beta, betaRNC, "E004", "Store", "Store Keeper", "2026-04-01", nil)
	e5 := employee(other, otherBR, "E005", "Accounts", "", "2026-04-01", nil)
	before := count(`SELECT count(*) FROM employees WHERE department <> '' OR designation <> ''`)
	fingerprint := func() string {
		var s string
		ids := []uuid.UUID{e1, e2, e3a, e4, e5}
		if err := pool.QueryRow(ctx, `SELECT md5(string_agg(e::text, '|' ORDER BY id)) FROM employees e WHERE id = ANY($1)`, ids).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	empFP := fingerprint()

	if err := f19rehearsal.Apply(ctx, pool); err != nil {
		t.Fatal(err)
	}

	// Definitions: one Accounts for the whole group, two store departments whose names both read
	// "Store" in old text (ambiguous), a general designation and a Stores-only designation.
	acc, sales, stores, storeYard, hAcc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO departments (id, group_id, code, name) VALUES
		($1, $6, 'ACCOUNTS', 'Accounts'), ($2, $6, 'SALES', 'Sales'), ($3, $6, 'STORE', 'Stores'), ($4, $6, 'STORE_YARD', 'Store'), ($5, $7, 'ACCOUNTS', 'Accounts')`,
		acc, sales, stores, storeYard, hAcc, g, h)
	accountant, salesExec, keeper, hKeeper := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO designations (id, group_id, department_id, code, name) VALUES
		($1, $5, NULL, 'ACCOUNTANT', 'Accountant'), ($2, $5, NULL, 'SALES_EXEC', 'Sales Executive'), ($3, $5, $6, 'STORE_KEEPER', 'Store Keeper'), ($4, $7, NULL, 'STORE_KEEPER', 'Store Keeper')`,
		accountant, salesExec, keeper, hKeeper, g, stores, h)

	t.Run("same department label in two firms is one definition, two teams", func(t *testing.T) {
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, $5, $6, '2026-04-01')`, uuid.New(), e1, acc, accountant, alpha, alphaHO)
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, $5, $6, '2026-04-01')`, uuid.New(), e2, acc, accountant, beta, betaRNC)
		if n := count(`SELECT count(DISTINCT company_id) FROM employee_assignments WHERE department_id = $1`, acc); n != 2 {
			t.Fatalf("Accounts teams: %d companies, want 2", n)
		}
		// A shared-service placement: E1, employed by Alpha, also works for Beta in Accounts.
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, valid_from) VALUES ($1, $2, 'additional', $3, $4, '2026-04-01')`, uuid.New(), e1, acc, beta)
		refused("one primary department at a time",
			`INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, '2026-06-01')`, uuid.New(), e1, sales, alpha)
	})

	t.Run("rename keeps the id and records history", func(t *testing.T) {
		exec(`UPDATE departments SET name = 'Accounts and Finance' WHERE id = $1`, acc)
		if n := count(`SELECT count(*) FROM employee_assignments WHERE department_id = $1`, acc); n != 3 {
			t.Fatalf("assignments after rename: %d, want 3", n)
		}
		if n := count(`SELECT count(*) FROM definition_history WHERE entity_id = $1 AND field = 'name' AND old_value = 'Accounts' AND new_value = 'Accounts and Finance'`, acc); n != 1 {
			t.Fatal("rename not in history")
		}
		refused("fixed", `UPDATE departments SET code = 'ACCOUNTS2' WHERE id = $1`, acc)
		refused("never deleted", `DELETE FROM departments WHERE id = $1`, sales)
	})

	t.Run("inactive definition keeps old references and takes no new ones", func(t *testing.T) {
		exec(`UPDATE departments SET status = 'inactive' WHERE id = $1`, storeYard)
		refused("inactive", `INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, '2026-04-01')`, uuid.New(), e4, storeYard, beta)
		exec(`UPDATE departments SET status = 'active' WHERE id = $1`, storeYard)
		a := uuid.New()
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, valid_from) VALUES ($1, $2, 'additional', $3, $4, '2026-04-01')`, a, e4, storeYard, beta)
		exec(`UPDATE departments SET status = 'inactive' WHERE id = $1`, storeYard)
		if n := count(`SELECT count(*) FROM employee_assignments WHERE id = $1 AND department_id = $2`, a, storeYard); n != 1 {
			t.Fatal("old reference to an inactive department lost")
		}
		if n := count(`SELECT count(*) FROM definition_history WHERE entity_id = $1 AND field = 'status'`, storeYard); n != 3 {
			t.Fatalf("status history rows: %d, want 3", n)
		}
		exec(`UPDATE departments SET status = 'active' WHERE id = $1`, storeYard)
	})

	t.Run("department-specific designation", func(t *testing.T) {
		refused("belongs to another department",
			`INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, $5, $6, '2026-04-01')`, uuid.New(), e4, sales, keeper, beta, betaRNC)
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, $5, $6, '2026-04-01')`, uuid.New(), e4, stores, keeper, beta, betaRNC)
		refused("fixed", `UPDATE designations SET department_id = $2 WHERE id = $1`, keeper, sales)
	})

	t.Run("cross-group links are refused", func(t *testing.T) {
		refused("another group", `INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, '2026-04-01')`, uuid.New(), e5, acc, other)
		refused("another group", `INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, valid_from) VALUES ($1, $2, 'additional', $3, $4, '2026-04-01')`, uuid.New(), e1, acc, other)
		refused("another group", `INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, valid_from) VALUES ($1, $2, 'additional', $3, $4, $5, '2026-04-01')`, uuid.New(), e1, acc, hKeeper, alpha)
		refused("own group", `INSERT INTO designations (id, group_id, department_id, code, name) VALUES ($1, $2, $3, 'X_KEEPER', 'Cross')`, uuid.New(), h, stores)
		refused("branch must belong", `INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'additional', $3, $4, $5, '2026-04-01')`, uuid.New(), e1, sales, alpha, betaRNC)
		refused("another group", `INSERT INTO reporting_lines (id, employee_id, manager_id, kind, valid_from) VALUES ($1, $2, $3, 'primary', '2026-04-01')`, uuid.New(), e1, e5)
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, $5, '2026-04-01')`, uuid.New(), e5, hAcc, other, otherBR)
	})

	t.Run("transfer keeps historical attribution", func(t *testing.T) {
		old := uuid.New()
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, $5, $6, '2026-04-01')`, old, e3a, sales, salesExec, alpha, alphaDLT)
		refused("inside the employment", `INSERT INTO employee_assignments (id, employee_id, kind, department_id, company_id, valid_from) VALUES ($1, $2, 'additional', $3, $4, '2026-03-01')`, uuid.New(), e3a, acc, alpha)
		// Employment 1 ends: the assignment is closed on its last day, then the employment.
		exec(`UPDATE employee_assignments SET valid_to = '2027-03-31' WHERE id = $1`, old)
		exec(`UPDATE employees SET leaving_date = '2027-03-31' WHERE id = $1`, e3a)
		empFP = fingerprint()
		refused("history", `UPDATE employee_assignments SET valid_to = '2027-04-30' WHERE id = $1`, old)
		refused("history", `UPDATE employee_assignments SET company_id = $2 WHERE id = $1`, old, beta)
		refused("never deleted", `DELETE FROM employee_assignments WHERE id = $1`, old)
		// The new employment with Beta from 2027-04-01 (a new employees row, as payroll needs one employer).
		e3b := employee(beta, betaRNC, "E003", "", "", "2027-04-01", nil)
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, branch_id, valid_from) VALUES ($1, $2, 'primary', $3, $4, $5, $6, '2027-04-01')`, uuid.New(), e3b, sales, salesExec, beta, betaRNC)
		var co uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT company_id FROM employee_assignments WHERE employee_id = $1 AND kind = 'primary' AND daterange(valid_from, valid_to, '[]') @> date '2026-10-01'`, e3a).Scan(&co); err != nil || co != alpha {
			t.Fatalf("October 2026 attribution: %v %v, want Alpha", co, err)
		}
		if err := pool.QueryRow(ctx, `SELECT company_id FROM employee_assignments WHERE employee_id = $1 AND kind = 'primary' AND daterange(valid_from, valid_to, '[]') @> date '2027-05-01'`, e3b).Scan(&co); err != nil || co != beta {
			t.Fatalf("May 2027 attribution: %v %v, want Beta", co, err)
		}
	})

	t.Run("reporting lines: one primary manager, no circles", func(t *testing.T) {
		exec(`INSERT INTO reporting_lines (id, employee_id, manager_id, kind, valid_from) VALUES ($1, $2, $3, 'primary', '2026-04-01')`, uuid.New(), e4, e2)
		exec(`INSERT INTO reporting_lines (id, employee_id, manager_id, kind, valid_from) VALUES ($1, $2, $3, 'functional', '2026-04-01')`, uuid.New(), e4, e1)
		exec(`INSERT INTO reporting_lines (id, employee_id, manager_id, kind, valid_from) VALUES ($1, $2, $3, 'primary', '2026-04-01')`, uuid.New(), e2, e1)
		refused("one primary manager", `INSERT INTO reporting_lines (id, employee_id, manager_id, kind, valid_from) VALUES ($1, $2, $3, 'primary', '2026-05-01')`, uuid.New(), e4, e1)
		refused("circle", `INSERT INTO reporting_lines (id, employee_id, manager_id, kind, valid_from) VALUES ($1, $2, $3, 'functional', '2026-04-01')`, uuid.New(), e1, e4)
		refused("circle", `INSERT INTO reporting_lines (id, employee_id, manager_id, kind, valid_from) VALUES ($1, $2, $2, 'primary', '2026-04-01')`, uuid.New(), e1)
	})

	t.Run("old free text goes to review and is never rewritten", func(t *testing.T) {
		items, err := f19rehearsal.Review(ctx, pool, g)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, it := range items {
			got[it.Text+"/"+it.Field] = it.Finding
		}
		if got["sales/department"] != "one_match" {
			t.Fatalf("'sales ' (trimmed, any case): %q, want one_match", got["sales/department"])
		}
		if got["Store/department"] != "ambiguous" {
			t.Fatalf("'Store' matches department STORE by code and STORE_YARD by name: %q, want ambiguous", got["Store/department"])
		}
		if got["Accounts/department"] != "one_match" {
			t.Fatalf("'Accounts' still matches code ACCOUNTS after the rename: %q", got["Accounts/department"])
		}
		if got["Store Keeper/designation"] != "one_match" || got["Accountant/designation"] != "one_match" {
			t.Fatalf("designations: %v", got)
		}
		if n := count(`SELECT count(*) FROM legacy_text_review WHERE state <> 'review'`); n != 0 {
			t.Fatalf("%d review rows applied by themselves", n)
		}
		if n := count(`SELECT count(*) FROM legacy_text_review r JOIN employees e ON e.id = r.employee_id JOIN companies c ON c.id = e.company_id WHERE c.group_id <> $1`, g); n != 0 {
			t.Fatal("review listed another group's employees")
		}
		if fingerprint() != empFP {
			t.Fatal("the original employee rows changed")
		}
		if n := count(`SELECT count(*) FROM employees WHERE id = ANY($1) AND (department, designation) IN (('Accounts','Accountant'),('sales ','Sales Executive'),('Store','Store Keeper'))`, []uuid.UUID{e1, e2, e3a, e4}); n != 4 {
			t.Fatalf("old text changed: %d of 4 rows as they were", n)
		}
		if n := count(`SELECT count(*) FROM employees WHERE department <> '' OR designation <> ''`); n != before {
			t.Fatalf("employees with old text: %d, want %d", n, before)
		}
		again, err := f19rehearsal.Review(ctx, pool, g)
		if err != nil || len(again) != len(items) {
			t.Fatalf("second review: %d items %v", len(again), err)
		}
		if n := count(`SELECT count(*) FROM legacy_text_review`); n != len(items) {
			t.Fatalf("review rows after a second run: %d, want %d", n, len(items))
		}
	})

	t.Run("nothing in the access code reads departments or assignments", func(t *testing.T) {
		for _, dir := range []string{"../../internal/authz", "../../internal/auth", "../../internal/opscope"} {
			files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
			if len(files) == 0 {
				t.Fatalf("no Go files in %s", dir)
			}
			for _, f := range files {
				b, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				s := string(b)
				for _, word := range []string{"employee_assignments", "departments", "designations", "reporting_lines", "employees"} {
					if strings.Contains(s, word) {
						t.Errorf("%s mentions %s: an assignment must never grant access", f, word)
					}
				}
			}
		}
	})

	t.Run("rehearsal refuses a database that is not a disposable test database", func(t *testing.T) {
		p, err := pgxpool.New(ctx, strings.Replace(dbURL, name, "spj_group_duet", 1))
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := f19rehearsal.Apply(cctx, p); err == nil || !strings.Contains(err.Error(), "disposable") {
			t.Fatalf("Apply on a non-test name: %v", err)
		}
	})
}
