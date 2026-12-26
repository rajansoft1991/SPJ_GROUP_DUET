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

// TestPOSSessionReplay checks that opening a cash session again while one is
// already open returns that session instead of writing a second one.
func TestPOSSessionReplay(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "pos_session_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "pos session replay"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'PSRG', 'POS session group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'pos')`, cat)
	insertCompany(t, pool, co, g, "PSRC", "POS session company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 81))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'pos')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'PSBR', 'POS branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'PSBR', 'POS branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-POS-Session-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.possession@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "pos-session-secret-0123456789abcdef")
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
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.possession@example.invalid", "password": "Synthetic-POS-Session-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	body := map[string]any{"branchId": br.String(), "openingCash": "100"}
	type outcome struct {
		status int
		body   []byte
	}
	start := make(chan struct{})
	results := make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			jar2, _ := cookiejar.New(nil)
			cl2 := &http.Client{Jar: jar2}
			if st, b := call(t, cl2, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.possession@example.invalid", "password": "Synthetic-POS-Session-1"}, nil); st != 200 {
				results <- outcome{st, b}
				return
			}
			<-start
			st, b := call(t, cl2, ts.URL, "POST", base+"/pos/sessions", body, nil)
			results <- outcome{st, b}
		}()
	}
	close(start)
	var first map[string]any
	created := 0
	for i := 0; i < 2; i++ {
		got := <-results
		if got.status != http.StatusOK && got.status != http.StatusCreated {
			t.Fatalf("concurrent open: %d %s", got.status, got.body)
		}
		if got.status == http.StatusCreated {
			created++
		}
		var row map[string]any
		if err := json.Unmarshal(got.body, &row); err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = row
		} else if row["id"] != first["id"] || row["number"] != first["number"] {
			t.Fatalf("concurrent open: %v want %v", row, first)
		}
	}
	if created != 1 {
		t.Fatalf("concurrent open created %d sessions", created)
	}
	st, b := call(t, cl, ts.URL, "POST", base+"/pos/sessions", body, nil)
	if st != http.StatusOK {
		t.Fatalf("session retry: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/pos/sessions", body, nil)
	if st != http.StatusOK {
		t.Fatalf("session retry: %d %s", st, b)
	}
	var again map[string]any
	if err := json.Unmarshal(b, &again); err != nil {
		t.Fatal(err)
	}
	if again["id"] != first["id"] || again["number"] != first["number"] {
		t.Fatalf("session retry: %v want %v", again, first)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pos_sessions WHERE company_id = $1`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("session retry wrote %d sessions", n)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/pos/sessions", map[string]any{"branchId": br.String(), "openingCash": "250"}, nil)
	if st != http.StatusConflict {
		t.Fatalf("different opening cash: %d %s", st, b)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pos_sessions WHERE company_id = $1`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("different opening cash wrote %d sessions", n)
	}
	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE company_id = $1 AND action = 'pos.session_opened'`, co).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 1 {
		t.Fatalf("concurrent open wrote %d session audits", audits)
	}
}
