package main

import (
	"context"
	"encoding/json"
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
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestBusinessMenusPermissionsHandler serves the real permissions handler on a disposable database.
// An unavailable mapping leaves the company's existing pages usable, and one company cannot read another.
func TestBusinessMenusPermissionsHandler(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	name := "menu_perm_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		adm.Close(context.Background())
	})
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "business menu permissions"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "menu-permissions-test-secret-0123456789ab")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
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
	groupA, groupB := uuid.New(), uuid.New()
	companyA, companyB := uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'MPA1', 'Synthetic menu group A')`, groupA)
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'MPB1', 'Synthetic menu group B')`, groupB)
	seed := func(group, company uuid.UUID, code, label string) {
		insertCompany(t, pool, company, group, code, "Synthetic "+code, uuid.Nil)
		exec(`UPDATE business_types SET name = $2 WHERE id = (SELECT business_type_id FROM company_business_types WHERE company_id = $1)`, company, label)
	}
	seed(groupA, companyA, "MPA1", "Water Pump")
	seed(groupB, companyB, "MPB1", "Fuel On Call")
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory')`, companyA)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory')`, companyB)

	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'MENUVIEW', 'Menu view')`, role, groupA)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.godown' AND a.code = 'VIEW'`, role)
	hash, err := auth.HashPassword("Synthetic-Menu-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash, must_change_password) VALUES ($1, 'menu.user@example.invalid', 'Synthetic menu user', $2, false)`, user, hash)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, companyA)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if st, body := call(t, client, ts.URL, "POST", "/auth/login", map[string]string{"email": "menu.user@example.invalid", "password": "Synthetic-Menu-Pass-1"}, nil); st != http.StatusOK {
		t.Fatalf("login: %d %s", st, body)
	}
	st, body := call(t, client, ts.URL, "GET", "/c/"+companyA.String()+"/me/permissions", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("permissions: %d %s", st, body)
	}
	var payload struct {
		BusinessMenus struct {
			Status      string              `json:"status"`
			Reason      string              `json:"reason"`
			Mappings    []map[string]string `json:"mappings"`
			TypeModules map[string][]string `json:"typeModules"`
		} `json:"businessMenus"`
		Permissions map[string][]string `json:"permissions"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.BusinessMenus.Status != "unavailable" || len(payload.BusinessMenus.Mappings) != 0 {
		t.Fatalf("handler mapping = %+v", payload.BusinessMenus)
	}
	if payload.BusinessMenus.Reason == "" || strings.Contains(payload.BusinessMenus.Reason, "Water Pump") {
		t.Fatalf("reason = %q", payload.BusinessMenus.Reason)
	}
	if len(payload.BusinessMenus.TypeModules) != 1 {
		t.Fatalf("type modules = %+v", payload.BusinessMenus.TypeModules)
	}
	if len(payload.Permissions["inventory.godown"]) == 0 {
		t.Fatal("unavailable mapping hid an approved Godowns right")
	}
	if st, _ := call(t, client, ts.URL, "GET", "/c/"+companyB.String()+"/me/permissions", nil, nil); st != http.StatusForbidden && st != http.StatusNotFound {
		t.Fatalf("other company permissions status %d", st)
	}

	exec(`UPDATE business_types SET name = 'CNF' WHERE name = 'Water Pump'`)
	st, body = call(t, client, ts.URL, "GET", "/c/"+companyA.String()+"/me/permissions", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("permissions after rename: %d %s", st, body)
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.BusinessMenus.Status != "unavailable" || len(payload.BusinessMenus.Mappings) != 0 {
		t.Fatalf("renamed label changed the handler mapping: %+v", payload.BusinessMenus)
	}
}
