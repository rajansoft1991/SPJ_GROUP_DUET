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

// TestLeaveTypeNeedsRequestIdentity checks that a new leave type without a UUID
// request identity is refused, and that the same key returns the first leave type.
func TestLeaveTypeNeedsRequestIdentity(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "leave_type_identity_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "leave type identity"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'LIDG', 'Leave type identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'hr')`, cat)
	insertCompany(t, pool, co, g, "LIDC", "Leave type identity company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 105))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'hr')`, co)

	hash, err := auth.HashPassword("Synthetic-Leave-Type-Identity-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.leavetypeidentity@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "leave-type-identity-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.leavetypeidentity@example.invalid", "password": "Synthetic-Leave-Type-Identity-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	body := map[string]any{"code": "CL", "name": "Synthetic casual leave", "annualQuota": "12", "paid": true}
	st, b := call(t, cl, ts.URL, "POST", base+"/hr/leave/types", body, map[string]string{"Idempotency-Key": ""})
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "idempotencyKey") {
		t.Fatalf("missing key: %d %s", st, b)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM leave_types WHERE company_id = $1 AND code = 'CL'`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("a leave type was written without a request identity")
	}
	key := uuid.NewString()
	st, b = call(t, cl, ts.URL, "POST", base+"/hr/leave/types", body, map[string]string{"Idempotency-Key": key})
	if st != http.StatusOK {
		t.Fatalf("create leave type: %d %s", st, b)
	}
	var first map[string]any
	if err := json.Unmarshal(b, &first); err != nil {
		t.Fatal(err)
	}
	id, _ := first["id"].(string)
	if id == "" {
		t.Fatalf("missing id in %s", b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/hr/leave/types", body, map[string]string{"Idempotency-Key": key})
	if st != http.StatusOK {
		t.Fatalf("leave type retry: %d %s", st, b)
	}
	var again map[string]any
	if err := json.Unmarshal(b, &again); err != nil {
		t.Fatal(err)
	}
	if again["id"] != id {
		t.Fatalf("leave type retry: %s want %s", b, id)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM leave_types WHERE company_id = $1 AND code = 'CL'`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("leave type retry wrote %d leave types", n)
	}
}
