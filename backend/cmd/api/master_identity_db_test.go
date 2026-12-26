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

// TestMasterNeedsRequestIdentity checks that a new customer, supplier or item
// without a UUID request identity is refused, and that the same key returns the
// first master. A blank code must not write a second row on retry.
func TestMasterNeedsRequestIdentity(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "master_identity_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "master identity"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'MIDG', 'Master identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "MIDC", "Master identity company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 102))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, co)

	hash, err := auth.HashPassword("Synthetic-Master-Identity-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.masteridentity@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "master-identity-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.masteridentity@example.invalid", "password": "Synthetic-Master-Identity-1"}, nil); st != 200 {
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
	count := func(q string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, co).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	party := map[string]any{
		"name": "Synthetic party", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}
	item := map[string]any{
		"name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}

	check := func(path, table string, body map[string]any, wantCode bool) {
		t.Helper()
		st, b := call(t, cl, ts.URL, "POST", base+path, body, map[string]string{"Idempotency-Key": ""})
		if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "idempotencyKey") {
			t.Fatalf("%s missing key: %d %s", path, st, b)
		}
		if n := count(`SELECT count(*) FROM ` + table + ` WHERE company_id = $1`); n != 0 {
			t.Fatalf("%s wrote %d rows without a request identity", path, n)
		}
		key := uuid.NewString()
		st, b = call(t, cl, ts.URL, "POST", base+path, body, map[string]string{"Idempotency-Key": key})
		if st != http.StatusCreated {
			t.Fatalf("%s create: %d %s", path, st, b)
		}
		first := field(b, "id")
		code := ""
		if wantCode {
			code = field(b, "code")
		}
		st, b = call(t, cl, ts.URL, "POST", base+path, body, map[string]string{"Idempotency-Key": key})
		if st != http.StatusOK {
			t.Fatalf("%s retry: %d %s", path, st, b)
		}
		if field(b, "id") != first {
			t.Fatalf("%s retry: %s want %s", path, b, first)
		}
		if wantCode && field(b, "code") != code {
			t.Fatalf("%s retry code: %s want %s", path, b, code)
		}
		if n := count(`SELECT count(*) FROM ` + table + ` WHERE company_id = $1`); n != 1 {
			t.Fatalf("%s retry wrote %d rows", path, n)
		}
	}

	check("/sales/customers", "customers", party, false)
	check("/purchase/suppliers", "suppliers", party, true)
	check("/inventory/items", "items", item, true)

	key := uuid.NewString()
	st, b := call(t, cl, ts.URL, "POST", base+"/sales/customers", party, map[string]string{"Idempotency-Key": key})
	if st != http.StatusCreated {
		t.Fatalf("customer for cross-operation key: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/suppliers", party, map[string]string{"Idempotency-Key": key})
	if st != http.StatusConflict {
		t.Fatalf("same key on another create: %d %s", st, b)
	}
	if n := count(`SELECT count(*) FROM suppliers WHERE company_id = $1`); n != 1 {
		t.Fatalf("cross-operation key wrote %d suppliers", n)
	}
	changed := map[string]any{
		"name": "Changed party", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/customers", changed, map[string]string{"Idempotency-Key": key})
	if st != http.StatusConflict {
		t.Fatalf("same key with changed input: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/customers", party, map[string]string{"Idempotency-Key": uuid.Nil.String()})
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("zero key: %d %s", st, b)
	}
}
