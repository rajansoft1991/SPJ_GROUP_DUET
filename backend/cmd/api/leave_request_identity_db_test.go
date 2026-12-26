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

// TestLeaveRequestNeedsRequestIdentity checks that a new leave request without a UUID
// request identity is refused, and that the same key returns the first leave request.
func TestLeaveRequestNeedsRequestIdentity(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "leave_request_identity_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "leave request identity"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'LRIG', 'Leave request identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'hr')`, cat)
	insertCompany(t, pool, co, g, "LRIC", "Leave request identity company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 106))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'hr')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'LRIB', 'Identity branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'LRIB', 'Identity branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Leave-Request-Identity-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.leaverequestidentity@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "leave-request-identity-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.leaverequestidentity@example.invalid", "password": "Synthetic-Leave-Request-Identity-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	field := func(b []byte, key string) string {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		v, _ := m[key].(string)
		if v == "" {
			t.Fatalf("missing %s in %s", key, b)
		}
		return v
	}
	st, b := call(t, cl, ts.URL, "POST", base+"/hr/employees", map[string]any{
		"name": "Synthetic employee", "branchId": br.String(), "designation": "Clerk",
		"department": "Accounts", "joiningDate": "2026-04-01", "birthDate": "1990-08-15",
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create employee: %d %s", st, b)
	}
	emp := field(b, "id")
	st, b = call(t, cl, ts.URL, "POST", base+"/hr/leave/types", map[string]any{"code": "CL", "name": "Synthetic casual leave", "annualQuota": "12", "paid": true}, nil)
	if st != http.StatusOK {
		t.Fatalf("create leave type: %d %s", st, b)
	}
	typID := field(b, "id")
	day := time.Now().In(time.FixedZone("IST", 5*3600+30*60)).Format("2006-01-02")
	body := map[string]any{"employeeId": emp, "typeId": typID, "fromDate": day, "toDate": day, "reason": "Synthetic"}
	st, b = call(t, cl, ts.URL, "POST", base+"/hr/leave", body, map[string]string{"Idempotency-Key": ""})
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "idempotencyKey") {
		t.Fatalf("missing key: %d %s", st, b)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM leave_requests WHERE company_id = $1`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("a leave request was written without a request identity")
	}
	key := uuid.NewString()
	st, b = call(t, cl, ts.URL, "POST", base+"/hr/leave", body, map[string]string{"Idempotency-Key": key})
	if st != http.StatusCreated {
		t.Fatalf("create leave request: %d %s", st, b)
	}
	first := field(b, "id")
	days := field(b, "days")
	st, b = call(t, cl, ts.URL, "POST", base+"/hr/leave", body, map[string]string{"Idempotency-Key": key})
	if st != http.StatusOK {
		t.Fatalf("leave request retry: %d %s", st, b)
	}
	if field(b, "id") != first || field(b, "days") != days {
		t.Fatalf("leave request retry: %s want %s %s", b, first, days)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM leave_requests WHERE company_id = $1`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("leave request retry wrote %d leave requests", n)
	}
}
