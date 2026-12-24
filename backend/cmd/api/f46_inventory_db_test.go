package main

import (
	"context"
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

// TestF46GrantInventory is the F46 proof: a before and proposed-after permissions
// comparison that writes no grant. It covers legacy type grants, overlapping roles,
// owners, unmapped branches, approval limits, a company-only user and a head-office user.
func TestF46GrantInventory(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f46_inventory_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F46 inventory"}); err != nil {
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

	g, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNF', 'Synthetic F46')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GOODS_TRADER', 'Goods trader')`, typ, sub)
	coA, coB := uuid.New(), uuid.New()
	insertCompany(t, pool, coA, g, "COMA", "Company A", typ)
	insertCompany(t, pool, coB, g, "COMB", "Company B", typ)

	branch := func(company uuid.UUID, code, kind string, mapped bool) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $4, $5, '{}')`, id, company, loc, code, kind)
		if mapped {
			exec(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, company, typ)
		}
		return id
	}
	brX := branch(coA, "BRX1", "branch", true)
	branch(coA, "BRX2", "branch", false)
	ho := branch(coA, "HOAA", "head_office", false)
	brY := branch(coB, "BRY1", "branch", true)

	viewRole, approveRole, adminRole := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'STORE_VIEW', 'Store viewer')`, viewRole, g)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'STORE_APPROVER', 'Store approver')`, approveRole, g)
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'GROUP_ADMIN', 'Group admin')`, adminRole, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code IN ('VIEW', 'READ')`, viewRole)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code IN ('VIEW', 'APPROVE')`, approveRole)
	exec(`INSERT INTO role_approval_limits (role_id, resource_id, max_amount)
		SELECT $1, r.id, 50000 FROM resources r WHERE r.code = 'inventory.item'`, approveRole)

	user := func(email string, super bool) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, $2, $3, 'x', $4)`, id, email, email, super)
		return id
	}
	assign := func(userID, roleID uuid.UUID, col string, at uuid.UUID) {
		exec(`INSERT INTO role_assignments (id, user_id, role_id, `+col+`, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), userID, roleID, at)
	}
	typeUser := user("type.f46@example.invalid", false)
	companyUser := user("company.f46@example.invalid", false)
	hoUser := user("ho.f46@example.invalid", false)
	overlap := user("overlap.f46@example.invalid", false)
	owner := user("owner.f46@example.invalid", true)
	limitUser := user("limit.f46@example.invalid", false)
	assign(typeUser, viewRole, "business_type_id", typ)
	assign(companyUser, viewRole, "company_id", coA)
	assign(hoUser, viewRole, "branch_id", ho)
	assign(overlap, viewRole, "company_id", coA)
	assign(overlap, approveRole, "branch_id", brY)
	assign(owner, adminRole, "group_id", g)
	assign(limitUser, approveRole, "branch_id", brX)

	fingerprint := func() string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT md5(
			coalesce((SELECT string_agg(row(ra.*)::text, '|' ORDER BY ra.id) FROM role_assignments ra), '') ||
			coalesce((SELECT string_agg(row(o.*)::text, '|' ORDER BY o.user_id, o.company_id, o.resource_id, o.action_id) FROM user_permission_overrides o), '') ||
			coalesce((SELECT string_agg(row(rp.*)::text, '|' ORDER BY rp.role_id, rp.resource_id, rp.action_id) FROM role_permissions rp), ''))`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := fingerprint()
	inv, err := f22access.CompareGroup(ctx, pool, "SYNF", time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + inv.Markdown())
	if fingerprint() != before {
		t.Fatal("the inventory changed grants")
	}
	if inv.WidenedCount != 0 {
		t.Fatalf("widened %d", inv.WidenedCount)
	}

	line := func(email string) f22access.Compared {
		t.Helper()
		for _, c := range inv.Compared {
			if c.User == email && c.Source == "assignment" {
				return c
			}
		}
		t.Fatalf("no line for %s", email)
		return f22access.Compared{}
	}
	typeLine := line("type.f46@example.invalid")
	if typeLine.Outcome != f22access.Review || len(typeLine.Lost) == 0 {
		t.Fatalf("type grant: %+v", typeLine)
	}
	if !strings.Contains(strings.Join(typeLine.Lost, " "), "COMA") || !strings.Contains(strings.Join(typeLine.Lost, " "), "COMB") {
		t.Fatalf("type grant lost reach not flagged: %v", typeLine.Lost)
	}
	companyLine := line("company.f46@example.invalid")
	if companyLine.Outcome != f22access.Direct || len(companyLine.Lost) != 0 || len(companyLine.Widened) != 0 {
		t.Fatalf("company-only grant: %+v", companyLine)
	}
	hoLine := line("ho.f46@example.invalid")
	if hoLine.Outcome != f22access.Direct || strings.Join(hoLine.Proposed, ",") == "" {
		t.Fatalf("head-office grant: %+v", hoLine)
	}
	limitLine := line("limit.f46@example.invalid")
	if len(limitLine.Line.Proposed) != 1 || limitLine.Line.Proposed[0].Limits["inventory.item"] != 5000000 {
		t.Fatalf("approval limit not kept: %+v", limitLine.Line.Proposed)
	}

	want := map[string][]string{
		"unmapped":     inv.UnmappedBranches,
		"head office":  inv.HeadOffices,
		"company-only": inv.CompanyOnlyUsers,
		"ho user":      inv.HeadOfficeUsers,
		"overlap":      inv.OverlappingUsers,
		"owner":        inv.Owners,
		"limit":        inv.ApprovalLimits,
	}
	need := map[string]string{
		"unmapped":     "COMA/BRX2",
		"head office":  "COMA/HOAA",
		"company-only": "company.f46@example.invalid",
		"ho user":      "ho.f46@example.invalid",
		"overlap":      "overlap.f46@example.invalid",
		"owner":        "owner.f46@example.invalid (super admin)",
		"limit":        "STORE_APPROVER inventory.item 50000.00",
	}
	for k, needle := range need {
		if !containsText(want[k], needle) {
			t.Errorf("%s missing %s in %v", k, needle, want[k])
		}
	}
	if containsText(inv.UnmappedBranches, "COMA/HOAA") {
		t.Fatal("head office listed as an unmapped operating branch")
	}
	if !containsText(inv.Owners, "owner.f46@example.invalid (GROUP_ADMIN)") {
		t.Fatalf("group admin owner missing: %v", inv.Owners)
	}
}

func containsText(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
