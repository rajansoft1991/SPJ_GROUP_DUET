package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/f19rehearsal"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF21ModuleDecisionPath is the server-side evidence for F21 (docs/F21_MODULE_DECISION_PATH.md).
// It serves the real API on a fresh disposable database with synthetic data only and walks the five
// separate decisions: module enablement (the company switch), business applicability (the types'
// module lists), the resource's module, the visible menu (the permission answer the screens read)
// and the user's own permission in its scope. A module that is off, or a missing grant, refuses the
// call on the server whatever the screens show, and a department or designation change grants
// nothing. Group SYNM: Alpha Traders (ALP1, branches X and Y) whose type uses Inventory, and Beta
// Services (BET1, branch Z) whose type does not.
func TestF21ModuleDecisionPath(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f21_decision_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F21 decision path"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f21-decision-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false // admin two-step sign-in (on by default since B05 F25) is covered by f25_signin_db_test.go
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	// The synthetic world: one category with two sub-categories; Inventory is on in the
	// category's list and taken off by the Services sub-category.
	g, cat, subTrade, subSvc, typeTrade, typeSvc := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNM', 'Synthetic group')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale'), ($3, $2, 'SERVICES', 'Services')`, subTrade, cat, subSvc)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GOODS_TRADER', 'Goods trader'), ($3, $4, 'CONSULTING', 'Consulting')`, typeTrade, subTrade, typeSvc, subSvc)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory', 'sales')`, cat)
	exec(`INSERT INTO business_sub_category_modules (sub_category_id, module_id, enabled) SELECT $1, id, false FROM modules WHERE code = 'inventory'`, subSvc)
	alpha, beta := uuid.New(), uuid.New()
	insertCompany(t, pool, alpha, g, "ALP1", "Alpha Traders", typeTrade)
	insertCompany(t, pool, beta, g, "BET1", "Beta Services", typeSvc)
	branch := func(company uuid.UUID, code string) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $4, 'branch', '{}')`, id, company, loc, code)
		return id
	}
	brX, brY, brZ := branch(alpha, "BRX1"), branch(alpha, "BRY1"), branch(beta, "BRZ1")

	viewer, sales := uuid.New(), uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $3, 'STORE_VIEW', 'Store viewer'), ($2, $3, 'SALES_VIEW', 'Sales viewer')`, viewer, sales, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code IN ('VIEW', 'READ')`, viewer)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'sales.invoice' AND a.code IN ('VIEW', 'READ')`, sales)

	const password = "Synthetic-F21-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	users := map[string]uuid.UUID{}
	user := func(key string, super bool) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, $2, $3, $4, $5)`,
			id, key+".f21@example.invalid", "Synthetic "+key, hash, super)
		users[key] = id
		return id
	}
	assign := func(uid, role uuid.UUID, col string, at uuid.UUID) {
		exec(`INSERT INTO role_assignments (id, user_id, role_id, `+col+`) VALUES ($1, $2, $3, $4)`, uuid.New(), uid, role, at)
	}
	user("admin", true)
	clerk := user("clerk", false) // store viewer at both companies (views 05 and 04)
	assign(clerk, viewer, "company_id", alpha)
	assign(clerk, viewer, "company_id", beta)
	branchClerk := user("branchclerk", false) // store viewer at branch X only (view 07)
	assign(branchClerk, viewer, "branch_id", brX)
	seller := user("seller", false) // a grant in another module only
	assign(seller, sales, "company_id", alpha)
	assign(seller, sales, "company_id", beta)

	login := func(key string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": key + ".f21@example.invalid", "password": password}, nil); st != http.StatusOK {
			t.Fatalf("login %s: %d %s", key, st, body)
		}
		return cl
	}
	cl := map[string]*http.Client{}
	for k := range users {
		cl[k] = login(k)
	}
	items := func(who string, company uuid.UUID, br *uuid.UUID) (int, string) {
		t.Helper()
		var hdr map[string]string
		if br != nil {
			hdr = map[string]string{"X-Branch-ID": br.String()}
		}
		st, body := call(t, cl[who], ts.URL, "GET", "/c/"+company.String()+"/inventory/items", nil, hdr)
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
			Code string `json:"code"`
		}
		_ = json.Unmarshal(body, &e)
		return st, e.Error.Code + e.Code
	}
	type permAnswer struct {
		Modules     []string                       `json:"modules"`
		Permissions map[string][]string            `json:"permissions"`
		BranchPerms map[string]map[string][]string `json:"branchPermissions"`
	}
	perms := func(who string, company uuid.UUID) (int, permAnswer, string) {
		t.Helper()
		st, body := call(t, cl[who], ts.URL, "GET", "/c/"+company.String()+"/me/permissions", nil, nil)
		var p permAnswer
		_ = json.Unmarshal(body, &p)
		return st, p, string(body)
	}
	modules := func(company uuid.UUID, body map[string]any) {
		t.Helper()
		if st, b := call(t, cl["admin"], ts.URL, "PUT", "/c/"+company.String()+"/admin/company/modules", map[string]any{"modules": body}, nil); st != http.StatusOK && st != http.StatusNoContent {
			t.Fatalf("switch modules %v: %d %s", body, st, b)
		}
	}
	want := func(label string, gotSt int, gotCode string, st int) {
		t.Helper()
		if gotSt != st {
			t.Fatalf("%s: status %d (%s), want %d", label, gotSt, gotCode, st)
		}
		t.Logf("%s: %d %s", label, gotSt, gotCode)
	}

	t.Run("1 all five decisions pass: the call is allowed", func(t *testing.T) {
		st, code := items("clerk", alpha, nil)
		want("clerk, Alpha, Inventory applicable and granted", st, code, 200)
		_, p, _ := perms("clerk", alpha)
		if !slices.Contains(p.Modules, "inventory") || !slices.Contains(p.Permissions["inventory.item"], "VIEW") {
			t.Fatalf("Alpha permission answer lacks Inventory: %+v", p)
		}
	})

	t.Run("2 business applicability: the type's list leaves Inventory out, so the same grant is refused", func(t *testing.T) {
		st, code := items("clerk", beta, nil)
		want("clerk, Beta, Inventory not applicable to Consulting", st, code, 403)
		if st, p, _ := perms("clerk", beta); st == 200 && (slices.Contains(p.Modules, "inventory") || len(p.Permissions["inventory.item"]) > 0) {
			t.Fatalf("Beta permission answer still offers Inventory: %+v", p)
		}
	})

	t.Run("3 module enablement: the company switch overrides applicability both ways", func(t *testing.T) {
		modules(alpha, map[string]any{"inventory": false})
		st, code := items("clerk", alpha, nil)
		want("clerk, Alpha, Inventory switched off", st, code, 403)
		if st, p, _ := perms("clerk", alpha); st == 200 && (slices.Contains(p.Modules, "inventory") || len(p.Permissions["inventory.item"]) > 0) {
			t.Fatalf("switched-off module still in the permission answer: %+v", p)
		}
		modules(beta, map[string]any{"inventory": true})
		st, code = items("clerk", beta, nil)
		want("clerk, Beta, Inventory switched on by the company", st, code, 200)
		// Back to the business lists (no company switch).
		modules(alpha, map[string]any{"inventory": nil})
		modules(beta, map[string]any{"inventory": nil})
		st, code = items("clerk", alpha, nil)
		want("clerk, Alpha, switch cleared", st, code, 200)
		st, code = items("clerk", beta, nil)
		want("clerk, Beta, switch cleared", st, code, 403)
	})

	t.Run("4 user permission: module on but no grant for the resource is refused", func(t *testing.T) {
		st, code := items("seller", alpha, nil)
		want("seller (sales grant only), Alpha", st, code, 403)
		_, p, _ := perms("seller", alpha)
		if len(p.Permissions["inventory.item"]) > 0 {
			t.Fatalf("seller holds inventory.item: %+v", p)
		}
		if !slices.Contains(p.Modules, "inventory") {
			t.Fatalf("Inventory should be on for Alpha: %+v", p)
		}
	})

	t.Run("5 scope: views 05, 04 and 07 give the same rights for the same account and scope", func(t *testing.T) {
		// View 04 (a line of business) sends no branch, as view 05 does; the server answers the same.
		for _, br := range []*uuid.UUID{nil, &brX, &brY} {
			st, code := items("clerk", alpha, br)
			want("clerk (company grant), Alpha, branch "+brName(br, brX, brY), st, code, 200)
		}
		st, code := items("branchclerk", alpha, &brX)
		want("branch clerk, working branch X (view 07)", st, code, 200)
		st, code = items("branchclerk", alpha, &brY)
		want("branch clerk, working branch Y", st, code, 403)
		st, code = items("branchclerk", alpha, nil)
		want("branch clerk, company view (05/04): lists its branch", st, code, 200)
		st, code = items("branchclerk", beta, &brZ)
		want("branch clerk, Beta", st, code, 403)
		_, p, _ := perms("branchclerk", alpha)
		if len(p.Permissions["inventory.item"]) > 0 || !slices.Contains(p.BranchPerms[brX.String()]["inventory.item"], "VIEW") || len(p.BranchPerms[brY.String()]) > 0 {
			t.Fatalf("branch clerk's answer: %+v", p)
		}
	})

	t.Run("6 a department or designation change alone grants nothing", func(t *testing.T) {
		if err := f19rehearsal.Apply(ctx, pool); err != nil {
			t.Fatal(err)
		}
		emp := uuid.New()
		exec(`INSERT INTO employees (id, company_id, branch_id, code, name, department, designation, email, joining_date, created_by)
			VALUES ($1, $2, $3, 'E001', 'Synthetic seller', 'Sales', 'Sales executive', 'seller.f21@example.invalid', '2026-04-01', $4)`, emp, alpha, brX, users["admin"])
		_, before, rawBefore := perms("seller", alpha)
		stBefore, _ := items("seller", alpha, nil)
		// The free-text fields change, and the seller is placed in Stores as Store keeper under the
		// F19 definitions, at Alpha's branch X.
		exec(`UPDATE employees SET department = 'Stores', designation = 'Store keeper' WHERE id = $1`, emp)
		stores, keeper := uuid.New(), uuid.New()
		exec(`INSERT INTO departments (id, group_id, code, name) VALUES ($1, $2, 'STORES', 'Stores')`, stores, g)
		exec(`INSERT INTO designations (id, group_id, department_id, code, name) VALUES ($1, $2, $3, 'STORE_KEEPER', 'Store keeper')`, keeper, g, stores)
		exec(`INSERT INTO employee_assignments (id, employee_id, kind, department_id, designation_id, company_id, branch_id, valid_from)
			VALUES ($1, $2, 'primary', $3, $4, $5, $6, '2026-04-01')`, uuid.New(), emp, stores, keeper, alpha, brX)
		exec(`UPDATE users SET perm_version = perm_version + 1 WHERE id = $1`, users["seller"]) // no cached answer may hide a change
		_, after, rawAfter := perms("seller", alpha)
		stAfter, code := items("seller", alpha, nil)
		want("seller after the move to Stores", stAfter, code, stBefore)
		if stAfter != 403 {
			t.Fatalf("the move to Stores opened Inventory: %d", stAfter)
		}
		if !slices.Equal(before.Modules, after.Modules) || len(after.Permissions["inventory.item"]) > 0 || len(after.Permissions) != len(before.Permissions) {
			t.Fatalf("permissions changed with the department:\nbefore %s\nafter  %s", rawBefore, rawAfter)
		}
	})
}

func brName(br *uuid.UUID, x, y uuid.UUID) string {
	switch {
	case br == nil:
		return "none"
	case *br == x:
		return "X"
	case *br == y:
		return "Y"
	}
	return "?"
}
