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

// TestBOMNeedsRequestIdentity checks that a new bill of materials without a UUID
// request identity is refused, and that the same key returns the first BOM.
func TestBOMNeedsRequestIdentity(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "bom_identity_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "bom identity"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'BOMG', 'BOM identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory', 'manufacturing')`, cat)
	insertCompany(t, pool, co, g, "BOMC", "BOM identity company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 101))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory', 'manufacturing')`, co)

	hash, err := auth.HashPassword("Synthetic-BOM-Identity-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.bomidentity@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "bom-identity-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.bomidentity@example.invalid", "password": "Synthetic-BOM-Identity-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	must := func(want int, method, path string, body any) []byte {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, path, body, nil)
		if st != want {
			t.Fatalf("%s %s: %d %s", method, path, st, b)
		}
		return b
	}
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
	mkItem := func(code string) string {
		t.Helper()
		return field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
			"code": code, "name": code, "kind": "goods", "hsn": "8418", "unit": "NOS",
			"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
		}), "id")
	}
	fg, rm := mkItem("BOMFG"), mkItem("BOMRM")
	body := map[string]any{
		"name": "Identity BOM", "itemId": fg, "outputQty": "1", "overhead": "0",
		"lines": []map[string]string{{"itemId": rm, "qty": "2"}},
	}
	st, b := call(t, cl, ts.URL, "POST", base+"/manufacturing/boms", body, map[string]string{"Idempotency-Key": ""})
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "idempotencyKey") {
		t.Fatalf("missing key: %d %s", st, b)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM boms WHERE company_id = $1`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("a bill of materials was written without a request identity")
	}
	key := uuid.NewString()
	st, b = call(t, cl, ts.URL, "POST", base+"/manufacturing/boms", body, map[string]string{"Idempotency-Key": key})
	if st != http.StatusCreated {
		t.Fatalf("create BOM: %d %s", st, b)
	}
	first := field(b, "id")
	code := field(b, "code")
	st, b = call(t, cl, ts.URL, "POST", base+"/manufacturing/boms", body, map[string]string{"Idempotency-Key": key})
	if st != http.StatusOK {
		t.Fatalf("BOM retry: %d %s", st, b)
	}
	if field(b, "id") != first || field(b, "code") != code {
		t.Fatalf("BOM retry: %s want %s %s", b, first, code)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM boms WHERE company_id = $1`, co).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("BOM retry wrote %d bills of materials", n)
	}
}
