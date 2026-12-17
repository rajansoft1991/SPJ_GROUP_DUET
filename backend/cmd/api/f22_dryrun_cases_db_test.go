package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/f22access"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF22DryRunCases is CR1-6 (Codex Final Correction Round 1, F22 dry run) on a fresh disposable
// database with synthetic data only. Group SYNB: category CATONE with sub-categories SUBONE (types TRADE
// and FUELS) and SUBTWO (another type also coded TRADE); companies CO01 and CO02 both have a branch
// coded BR01; CO01 also has BR03 and a closed branch BR02. Each case failed on d94c5ff (the first
// one with a nil-pointer panic).
func TestF22DryRunCases(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f22_cases_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F22 dry run cases"}); err != nil {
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

	g, cat, sub1, sub2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	trd, fuel, trd2, orphan := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNB', 'Synthetic group B')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'CATONE', 'Synthetic category')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $3, 'SUBONE', 'Sub one'), ($2, $3, 'SUBTWO', 'Sub two')`, sub1, sub2, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $5, 'TRADE', 'Trader'), ($2, $5, 'FUELS', 'Fuel'), ($3, $6, 'TRADE', 'Trader two'), ($4, $5, 'NONE_HAS', 'Unused')`,
		trd, fuel, trd2, orphan, sub1, sub2)
	co1, co2 := uuid.New(), uuid.New()
	insertCompany(t, pool, co1, g, "CO01", "Company one", trd)
	insertCompany(t, pool, co2, g, "CO02", "Company two", trd2)
	exec(`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, false)`, co1, fuel)
	locN := 0
	branch := func(company uuid.UUID, code string, active bool, types ...uuid.UUID) uuid.UUID {
		locN++
		loc, id := uuid.New(), uuid.New()
		exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, fmt.Sprintf("L%03d", locN))
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, is_active) VALUES ($1, $2, $3, $4, $4, 'branch', '{}', $5)`, id, company, loc, code, active)
		for _, ty := range types {
			exec(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, company, ty)
		}
		return id
	}
	branch(co1, "BR01", true, trd)
	closed := branch(co1, "BR02", false, trd)
	branch(co1, "BR03", true, fuel)
	co2br := branch(co2, "BR01", true, trd2)

	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'STORE_APPROVER', 'Store approver')`, role, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code IN ('VIEW', 'APPROVE')`, role)
	exec(`INSERT INTO role_approval_limits (role_id, resource_id, max_amount) SELECT $1, id, 50000.00 FROM resources WHERE code = 'inventory.item'`, role)
	inputs := 0
	assign := func(key, col string, at uuid.UUID, from string, to *string) {
		id := uuid.New()
		exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, 'x')`, id, key+".f22c@example.invalid", "Synthetic "+key)
		exec(`INSERT INTO role_assignments (id, user_id, role_id, `+col+`, valid_from, valid_to) VALUES ($1, $2, $3, $4, $5, $6)`, uuid.New(), id, role, at, from, to)
		inputs++
	}
	lastDay := "2027-01-10"
	assign("subuser", "sub_category_id", sub1, "2026-04-01", nil)
	assign("closeduser", "branch_id", closed, "2026-04-01", nil)
	assign("co2branch", "branch_id", co2br, "2026-04-01", nil)
	assign("futureuser", "company_id", co1, "2027-02-01", nil)
	assign("lastday", "company_id", co1, "2026-04-01", &lastDay)
	assign("trd2user", "business_type_id", trd2, "2026-04-01", nil)
	assign("orphanuser", "business_type_id", orphan, "2026-04-01", nil)

	date := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	rep, err := f22access.DryRun(ctx, pool, "SYNB", date)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + rep.Markdown())
	line := func(user string) f22access.Line {
		t.Helper()
		for _, l := range rep.Lines {
			if l.User == user+".f22c@example.invalid" {
				return l
			}
		}
		t.Fatalf("no line for %s", user)
		return f22access.Line{}
	}

	t.Run("every input is reconciled to one outcome", func(t *testing.T) {
		if err := rep.Reconcile(); err != nil {
			t.Fatal(err)
		}
		if rep.Inputs != inputs {
			t.Fatalf("inputs %d, want %d", rep.Inputs, inputs)
		}
	})

	t.Run("a closed branch target is reported, not dereferenced", func(t *testing.T) {
		l := line("closeduser")
		if l.Outcome != f22access.Review || len(l.Proposed) != 0 || !strings.Contains(l.Note, "closed") || !strings.Contains(l.Where, "CO01/BR02") {
			t.Fatalf("closed-branch line %+v", l)
		}
		for _, p := range line("subuser").Proposed {
			if p.Branches.Has("CO01/BR02") {
				t.Fatalf("a closed branch is in a candidate: %+v", p)
			}
		}
	})

	t.Run("same branch code at two companies stays apart (scoped IDs)", func(t *testing.T) {
		l := line("co2branch")
		if l.Outcome != f22access.Direct || len(l.Proposed) != 1 || strings.Join(l.Proposed[0].Branches.IDs, ",") != "CO02/BR01" || rep.BranchOf["CO02/BR01"] != "CO02" || rep.BranchOf["CO01/BR01"] != "CO01" {
			t.Fatalf("branch grant at CO02/BR01: %+v, index %v", l, rep.BranchOf)
		}
	})

	t.Run("actual branch and type combinations, no cross product", func(t *testing.T) {
		l := line("subuser")
		got := map[string]string{}
		for _, p := range l.Proposed {
			got[strings.Join(p.Types.IDs, ",")] = p.Company + ":" + strings.Join(p.Branches.IDs, ",")
		}
		want := map[string]string{"CATONE/SUBONE/TRADE": "CO01:CO01/BR01", "CATONE/SUBONE/FUELS": "CO01:CO01/BR03"}
		if l.Outcome != f22access.Review || len(got) != 2 || got["CATONE/SUBONE/TRADE"] != want["CATONE/SUBONE/TRADE"] || got["CATONE/SUBONE/FUELS"] != want["CATONE/SUBONE/FUELS"] {
			t.Fatalf("sub-category candidates %v, want %v", got, want)
		}
		m := f22access.Model{BranchOf: rep.BranchOf, Grants: l.Proposed}
		at := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
		cross := f22access.Request{User: l.User, Company: "CO01", Branch: "CO01/BR01", Type: "CATONE/SUBONE/FUELS", Resource: "inventory.item", Action: "VIEW", At: at}
		if m.Allows(cross) {
			t.Fatal("FUEL work allowed at BR01, which is mapped to TRADE only")
		}
	})

	t.Run("repeated type code under another sub-category is its own type", func(t *testing.T) {
		l := line("trd2user")
		if len(l.Proposed) != 1 || l.Proposed[0].Company != "CO02" || strings.Join(l.Proposed[0].Types.IDs, ",") != "CATONE/SUBTWO/TRADE" {
			t.Fatalf("type TRADE of SUBTWO: %+v", l)
		}
		if l := line("orphanuser"); l.Outcome != f22access.Review || len(l.Proposed) != 0 {
			t.Fatalf("type no company has: %+v", l)
		}
	})

	t.Run("a future assignment is not active", func(t *testing.T) {
		l := line("futureuser")
		if l.Outcome != f22access.Future || !strings.Contains(l.Note, "2027-02-01") {
			t.Fatalf("future line %+v", l)
		}
	})

	t.Run("role, dates and approval limit travel with the grant; the last valid day is kept", func(t *testing.T) {
		l := line("lastday")
		if l.Outcome != f22access.Direct || len(l.Proposed) != 1 {
			t.Fatalf("grant ending on the dry-run date: %+v", l)
		}
		p := l.Proposed[0]
		if p.Role != "STORE_APPROVER" || p.Limits["inventory.item"] != 5_000_000 {
			t.Fatalf("role %q limits %v, want STORE_APPROVER and 5000000 paise", p.Role, p.Limits)
		}
		ist := time.FixedZone("IST", 5*3600+1800)
		m := f22access.Model{BranchOf: rep.BranchOf, Grants: []f22access.Grant{p}}
		r := f22access.Request{User: l.User, Company: "CO01", Branch: "CO01/BR01", Type: "CATONE/SUBONE/TRADE", Resource: "inventory.item", Action: "VIEW",
			At: time.Date(2027, 1, 10, 23, 30, 0, 0, ist)}
		if !m.Allows(r) {
			t.Fatal("the last valid day (2027-01-10, 23:30 business time) was refused")
		}
		r.At = time.Date(2027, 1, 11, 0, 0, 0, 0, ist)
		if m.Allows(r) {
			t.Fatal("the first invalid day (2027-01-11 00:00 business time) was allowed")
		}
		r.At = time.Date(2026, 4, 1, 0, 0, 0, 0, ist)
		if !m.Allows(r) {
			t.Fatal("the first valid day was refused")
		}
		r.At, r.Action = time.Date(2027, 1, 5, 12, 0, 0, 0, ist), "APPROVE"
		amt := int64(4_000_000)
		r.Amount = &amt
		if !m.Allows(r) {
			t.Fatal("approval within the role's limit refused")
		}
		amt = 6_000_000
		if m.Allows(r) {
			t.Fatal("approval above the role's limit allowed")
		}
	})
}
