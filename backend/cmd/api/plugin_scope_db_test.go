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
	"spjerp/internal/plugin"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestPluginInstallScope: project-wide install and remove stay with a project-wide administrator.
// A group administrator switches modules only for companies of that group.
func TestPluginInstallScope(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "plugin_scope_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "plugin scope"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	t.Cleanup(plugin.SnapshotForTest())
	plugin.ResetForTest()
	plugin.Register(plugin.Spec{Code: "sample_yard", Name: "Sample yard", Version: "1.0.0", Sort: 90})

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "plugin-scope-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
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
	gA, gB := uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'PLGA', 'Plugin group A'), ($2, 'PLGB', 'Plugin group B')`, gA, gB)
	catA, subA, typeA := uuid.New(), uuid.New(), uuid.New()
	catB, subB, typeB := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'KPLUGA', 'Category A'), ($3, $4, 'KPLUGB', 'Category B')`, catA, gA, catB, gB)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'SPLUGA', 'Sub A'), ($3, $4, 'SPLUGB', 'Sub B')`, subA, catA, subB, catB)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TPLUGA', 'Type A'), ($3, $4, 'TPLUGB', 'Type B')`, typeA, subA, typeB, subB)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code = 'admin'`, catA)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code = 'admin'`, catB)
	coA, coB := uuid.New(), uuid.New()
	insertCompany(t, pool, coA, gA, "COA1", "Company A", typeA)
	insertCompany(t, pool, coB, gB, "COB1", "Company B", typeB)

	roleA, roleB := uuid.New(), uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'GADM', 'Group admin A'), ($3, $4, 'GADM', 'Group admin B')`, roleA, gA, roleB, gB)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'admin.company' AND a.code IN ('VIEW', 'EDIT')`, roleA)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'admin.company' AND a.code IN ('VIEW', 'EDIT')`, roleB)

	const password = "Synthetic-Plugin-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	super, adminA, adminB := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES
		($1, 'super.plugin@example.invalid', 'Super', $4, true),
		($2, 'admin-a.plugin@example.invalid', 'Admin A', $4, false),
		($3, 'admin-b.plugin@example.invalid', 'Admin B', $4, false)`, super, adminA, adminB, hash)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, group_id) VALUES ($1, $2, $3, $4), ($5, $6, $7, $8)`,
		uuid.New(), adminA, roleA, gA, uuid.New(), adminB, roleB, gB)

	login := func(email string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": password}, nil); st != http.StatusOK {
			t.Fatalf("login %s: %d %s", email, st, body)
		}
		return cl
	}
	clSuper, clA, clB := login("super.plugin@example.invalid"), login("admin-a.plugin@example.invalid"), login("admin-b.plugin@example.invalid")

	post := func(cl *http.Client, company uuid.UUID, path string) (int, string) {
		t.Helper()
		st, body := call(t, cl, ts.URL, "POST", "/c/"+company.String()+path, map[string]any{}, nil)
		return st, string(body)
	}
	put := func(cl *http.Client, path string, body any) (int, string) {
		t.Helper()
		st, raw := call(t, cl, ts.URL, "PUT", path, body, nil)
		return st, string(raw)
	}

	if st, body := post(clA, coA, "/admin/plugins/sample_yard/install"); st != http.StatusForbidden {
		t.Fatalf("group A admin install: %d %s", st, body)
	}
	if st, body := post(clB, coB, "/admin/plugins/sample_yard/install"); st != http.StatusForbidden {
		t.Fatalf("group B admin install: %d %s", st, body)
	}
	if st, body := post(clSuper, coA, "/admin/plugins/sample_yard/install"); st != http.StatusNoContent {
		t.Fatalf("super admin install: %d %s", st, body)
	}

	on := map[string]any{"modules": map[string]any{"sample_yard": true}}
	if st, body := put(clA, "/c/"+coA.String()+"/admin/company/modules", on); st != http.StatusNoContent {
		t.Fatalf("group A admin switch own company: %d %s", st, body)
	}
	if st, body := put(clA, "/c/"+coB.String()+"/admin/company/modules", on); st != http.StatusForbidden {
		t.Fatalf("group A admin switch group B company: %d %s", st, body)
	}
	if st, body := put(clB, "/c/"+coB.String()+"/admin/company/modules", on); st != http.StatusNoContent {
		t.Fatalf("group B admin switch own company: %d %s", st, body)
	}
	if st, body := put(clB, "/c/"+coA.String()+"/admin/company/modules", on); st != http.StatusForbidden {
		t.Fatalf("group B admin switch group A company: %d %s", st, body)
	}
	if st, body := put(clA, "/c/"+coA.String()+"/admin/group/nodes/type/"+typeA.String()+"/modules", map[string]any{"modules": map[string]any{"sample_yard": true}}); st != http.StatusNoContent {
		t.Fatalf("group A admin type switch: %d %s", st, body)
	}
	if st, body := put(clA, "/c/"+coA.String()+"/admin/group/nodes/type/"+typeB.String()+"/modules", map[string]any{"modules": map[string]any{"sample_yard": true}}); st == http.StatusNoContent {
		t.Fatalf("group A admin changed group B type: %d %s", st, body)
	}

	if st, body := post(clA, coA, "/admin/plugins/sample_yard/remove"); st != http.StatusForbidden {
		t.Fatalf("group A admin remove: %d %s", st, body)
	}
	if st, body := post(clSuper, coA, "/admin/plugins/sample_yard/remove"); st == http.StatusNoContent {
		t.Fatalf("remove succeeded while a company had the module on: %d %s", st, body)
	}

	off := map[string]any{"modules": map[string]any{"sample_yard": false}}
	if st, body := put(clA, "/c/"+coA.String()+"/admin/company/modules", off); st != http.StatusNoContent {
		t.Fatalf("group A admin switch off: %d %s", st, body)
	}
	if st, body := put(clB, "/c/"+coB.String()+"/admin/company/modules", off); st != http.StatusNoContent {
		t.Fatalf("group B admin switch off: %d %s", st, body)
	}
	if st, body := post(clSuper, coA, "/admin/plugins/sample_yard/remove"); st != http.StatusNoContent {
		t.Fatalf("super admin remove: %d %s", st, body)
	}
	if st, body := post(clSuper, coA, "/admin/plugins/sample_yard/install"); st != http.StatusNoContent {
		t.Fatalf("super admin reinstall: %d %s", st, body)
	}
	var enabled bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM company_enabled_modules em
			  JOIN modules m ON m.id = em.module_id
			 WHERE m.code = 'sample_yard')`).Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("reinstall switched the module on")
	}
}
