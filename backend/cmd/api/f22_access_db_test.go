package main

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/f22access"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF22ConversionDryRun is the database evidence for F22 (docs/F22_ACCESS_MODEL.md). On a fresh
// disposable database with synthetic data only, companies COMA and COMB share the type
// GOODS_TRADER; branch X (BRX1) of COMA and branch Y (BRY1) of COMB are mapped to it. It shows
// that today a type grant reaches B/Y through the real API, that the dry run lists every
// existing grant with an explicit proposal (type, category and allow grants go to review, none is
// converted), that the chosen explicit grant for A/X cannot reach B/Y, and that the dry run
// changes no row.
func TestF22ConversionDryRun(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f22_dryrun_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F22 dry run"}); err != nil {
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
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNA', 'Synthetic group')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GOODS_TRADER', 'Goods trader')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory')`, cat)
	coA, coB := uuid.New(), uuid.New()
	insertCompany(t, pool, coA, g, "COMA", "Company A", typ)
	insertCompany(t, pool, coB, g, "COMB", "Company B", typ)
	branch := func(company uuid.UUID, code string, mapped bool) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $4, 'branch', '{}')`, id, company, loc, code)
		if mapped {
			exec(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, company, typ)
		}
		return id
	}
	brX := branch(coA, "BRX1", true)
	branch(coA, "BRX2", false)
	brY := branch(coB, "BRY1", true)

	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'STORE_VIEW', 'Store viewer')`, role, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code IN ('VIEW', 'READ')`, role)
	const password = "Synthetic-F22-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	users := map[string]uuid.UUID{}
	assign := func(key, col string, at uuid.UUID, validTo *string) {
		id, ok := users[key]
		if !ok {
			id = uuid.New()
			exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, id, key+".f22@example.invalid", "Synthetic "+key, hash)
			users[key] = id
		}
		exec(`INSERT INTO role_assignments (id, user_id, role_id, `+col+`, valid_from, valid_to) VALUES ($1, $2, $3, $4, '2026-04-01', $5)`, uuid.New(), id, role, at, validTo)
	}
	ended := "2026-09-30"
	assign("typeuser", "business_type_id", typ, nil)
	assign("catuser", "category_id", cat, nil)
	assign("companyuser", "company_id", coA, nil)
	assign("branchuser", "branch_id", brY, nil)
	assign("groupuser", "group_id", g, nil)
	assign("leaver", "company_id", coA, &ended)
	exec(`INSERT INTO user_permission_overrides (user_id, company_id, resource_id, action_id, effect, reason)
		SELECT $1, $2, r.id, a.id, 'deny', 'Synthetic hold' FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code = 'READ'`, users["companyuser"], coA)
	exec(`INSERT INTO user_permission_overrides (user_id, company_id, resource_id, action_id, effect, reason)
		SELECT $1, $2, r.id, a.id, 'allow', 'Synthetic extra' FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code = 'DOWNLOAD'`, users["branchuser"], coB)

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

	t.Run("1 today a type grant reaches company B and branch Y through the real API", func(t *testing.T) {
		t.Setenv("DATABASE_URL", dbURL)
		t.Setenv("JWT_SECRET", "f22-dryrun-test-secret-0123456789abcdef")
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
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "typeuser.f22@example.invalid", "password": password}, nil); st != 200 {
			t.Fatalf("login: %d %s", st, b)
		}
		for _, c := range []struct {
			co, br uuid.UUID
			label  string
		}{{coA, brX, "A/X"}, {coB, brY, "B/Y"}} {
			st, _ := call(t, cl, ts.URL, "GET", "/c/"+c.co.String()+"/inventory/items", nil, map[string]string{"X-Branch-ID": c.br.String()})
			if st != 200 {
				t.Fatalf("today's type grant at %s: %d (expected the known G1 gap: 200)", c.label, st)
			}
			t.Logf("today: type grant opens %s: %d (G1 gap, enforced in B05)", c.label, st)
		}
	})

	before := fingerprint()
	date := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	rep, err := f22access.DryRun(ctx, pool, "SYNA", date)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + rep.Markdown())
	if after := fingerprint(); after != before {
		t.Fatal("the dry run changed role assignments, overrides or role permissions")
	}

	line := func(user, source string) f22access.Line {
		t.Helper()
		for _, l := range rep.Lines {
			if l.User == user+".f22@example.invalid" && l.Source == source {
				return l
			}
		}
		t.Fatalf("no %s line for %s", source, user)
		return f22access.Line{}
	}

	t.Run("2 every existing grant has one outcome and unclear ones go to review", func(t *testing.T) {
		if rep.Counts[f22access.Direct] != 4 || rep.Counts[f22access.Review] != 3 || rep.Counts[f22access.Expired] != 1 {
			t.Fatalf("counts %v, want direct 4 (company, branch, group, deny), review 3 (type, category, allow), expired 1", rep.Counts)
		}
		if l := line("companyuser", "assignment"); l.Outcome != f22access.Direct || len(l.Proposed) != 1 || l.Proposed[0].Company != "COMA" || !l.Proposed[0].Branches.All {
			t.Fatalf("company grant: %+v", l)
		}
		if l := line("branchuser", "assignment"); l.Outcome != f22access.Direct || l.Proposed[0].Company != "COMB" || strings.Join(l.Proposed[0].Branches.IDs, ",") != "COMB/BRY1" {
			t.Fatalf("branch grant: %+v", l)
		}
		if l := line("groupuser", "assignment"); l.Outcome != f22access.Direct || len(l.Proposed) != 2 {
			t.Fatalf("group grant: %+v", l)
		}
		if l := line("leaver", "assignment"); l.Outcome != f22access.Expired || len(l.Proposed) != 0 {
			t.Fatalf("ended grant: %+v", l)
		}
		for _, who := range []string{"typeuser", "catuser"} {
			l := line(who, "assignment")
			if l.Outcome != f22access.Review || len(l.Proposed) != 2 || !strings.Contains(l.Note, "over 2 company") {
				t.Fatalf("%s: %+v", who, l)
			}
			for _, p := range l.Proposed {
				want := map[string]string{"COMA": "COMA/BRX1", "COMB": "COMB/BRY1"}[p.Company]
				if strings.Join(p.Branches.IDs, ",") != want || strings.Join(p.Types.IDs, ",") != "GENERAL_TRADE/WHOLESALE/GOODS_TRADER" {
					t.Fatalf("%s candidate %+v: want branches %s only (BRX2 is not mapped)", who, p, want)
				}
			}
		}
		if l := line("companyuser", "override"); l.Outcome != f22access.Direct || len(l.Denies) != 1 {
			t.Fatalf("deny override: %+v", l)
		}
		if l := line("branchuser", "override"); l.Outcome != f22access.Review {
			t.Fatalf("allow override: %+v", l)
		}
	})

	t.Run("3 the explicit grant chosen for A/X cannot reach B/Y; the deny and the ended grant hold", func(t *testing.T) {
		chosen := line("typeuser", "assignment").Proposed[0]
		if chosen.Company != "COMA" {
			t.Fatalf("first candidate %s", chosen.Company)
		}
		m := f22access.Model{BranchOf: rep.BranchOf}
		m.Grants = append(m.Grants, chosen)
		for _, l := range rep.Lines {
			if l.Outcome == f22access.Direct {
				m.Grants = append(m.Grants, l.Proposed...)
				m.Denies = append(m.Denies, l.Denies...)
			}
		}
		at := date.Add(12 * time.Hour)
		r := func(user, co, br, action string) f22access.Request {
			return f22access.Request{User: user + ".f22@example.invalid", Company: co, Branch: co + "/" + br, Type: "GENERAL_TRADE/WHOLESALE/GOODS_TRADER", Resource: "inventory.item", Action: action, At: at}
		}
		checks := []struct {
			r    f22access.Request
			want bool
			why  string
		}{
			{r("typeuser", "COMA", "BRX1", "VIEW"), true, "type user at A/X"},
			{r("typeuser", "COMB", "BRY1", "VIEW"), false, "type user at B/Y (same type)"},
			{r("typeuser", "COMA", "BRX2", "VIEW"), false, "type user at A/X2 (not mapped)"},
			{r("branchuser", "COMB", "BRY1", "VIEW"), true, "branch user at B/Y"},
			{r("branchuser", "COMA", "BRX1", "VIEW"), false, "branch user at A/X"},
			{r("companyuser", "COMA", "BRX2", "VIEW"), true, "company user anywhere in A"},
			{r("companyuser", "COMA", "BRX1", "READ"), false, "company user's deny on READ"},
			{r("companyuser", "COMB", "BRY1", "VIEW"), false, "company user in B"},
			{r("leaver", "COMA", "BRX1", "VIEW"), false, "ended grant"},
			{r("groupuser", "COMB", "BRY1", "VIEW"), true, "group user, listed per company"},
		}
		for _, c := range checks {
			if got := m.Allows(c.r); got != c.want {
				t.Errorf("%s: got %v, want %v", c.why, got, c.want)
			}
		}
	})

	t.Run("4 the dry run cannot write", func(t *testing.T) {
		tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, `DELETE FROM role_assignments`); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Fatalf("a write in the dry run's transaction mode was not refused: %v", err)
		}
		if fingerprint() != before {
			t.Fatal("rows changed")
		}
	})
}
