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
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF44ReasonBoundaries checks head-office reasons at 299, 300 and 301 characters
// in Hindi and in English. The count is letters, not UTF-8 bytes.
func TestF44ReasonBoundaries(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "b07_f44_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F44 reasons"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F44G', 'F44 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code = 'admin'`, cat)
	insertCompany(t, pool, co, g, "F44C", "F44 company", typ)

	branch := func(code string) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		run(`INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, $4, $4, 'branch')`, id, co, loc, code)
		return id
	}

	const password = "Synthetic-F44-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f44@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f44-reason-test-secret-0123456789abcdef")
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
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.f44@example.invalid", "password": password}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}

	classify := func(branch uuid.UUID, reason string) (int, []byte) {
		return call(t, cl, ts.URL, "PUT", "/c/"+co.String()+"/admin/group/companies/"+co.String()+"/branches/"+branch.String()+"/classification", map[string]any{
			"kind": "head_office", "reason": reason,
		}, nil)
	}

	cases := []struct {
		code   string
		reason string
		want   int
	}{
		{"H299", strings.Repeat("क", 299), http.StatusOK},
		{"H300", strings.Repeat("क", 300), http.StatusOK},
		{"H301", strings.Repeat("क", 301), http.StatusUnprocessableEntity},
		{"E299", strings.Repeat("A", 299), http.StatusOK},
		{"E300", strings.Repeat("A", 300), http.StatusOK},
		{"E301", strings.Repeat("A", 301), http.StatusUnprocessableEntity},
	}
	for _, c := range cases {
		id := branch(c.code)
		st, body := classify(id, c.reason)
		if st != c.want {
			t.Fatalf("%s: %d %s, want %d", c.code, st, body, c.want)
		}
		var kind string
		if err := pool.QueryRow(ctx, `SELECT kind FROM branches WHERE id = $1`, id).Scan(&kind); err != nil {
			t.Fatal(err)
		}
		if c.want == http.StatusOK && kind != "head_office" {
			t.Fatalf("%s stayed %s", c.code, kind)
		}
		if c.want != http.StatusOK && kind != "branch" {
			t.Fatalf("%s changed to %s", c.code, kind)
		}
		if c.want == http.StatusOK {
			if st, body := call(t, cl, ts.URL, "PUT", "/c/"+co.String()+"/admin/group/companies/"+co.String()+"/branches/"+id.String()+"/classification", map[string]any{
				"kind": "branch", "reason": "Undo",
			}, nil); st != http.StatusOK {
				t.Fatalf("undo %s: %d %s", c.code, st, body)
			}
		}
	}
}
