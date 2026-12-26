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

// TestJournalAndPaymentNeedRequestIdentity checks that a journal, receipt or payment
// without a UUID Idempotency-Key is refused and writes nothing.
func TestJournalAndPaymentNeedRequestIdentity(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "journal_identity_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "journal request identity"}); err != nil {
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
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return n
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'JIDG', 'Journal identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'finance')`, cat)
	insertCompany(t, pool, co, g, "JIDC", "Journal identity company", typ)
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'finance')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'JIBR', 'Identity branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'JIBR', 'Identity branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	cash, expense := uuid.New(), uuid.New()
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1110', 'Cash', 'cash_bank', 'asset')`, cash, co)
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '5200', 'Rent', 'indirect_expenses', 'expense')`, expense, co)
	cust := uuid.New()
	run(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'JICU', 'Synthetic customer', '27')`, cust, co)

	hash, err := auth.HashPassword("Synthetic-Identity-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.identity@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "journal-identity-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.identity@example.invalid", "password": "Synthetic-Identity-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	day := "2026-06-15"
	journal := map[string]any{
		"branchId": br.String(), "date": day, "narration": "Identity journal",
		"lines": []map[string]any{
			{"accountId": expense.String(), "debit": "10.00"},
			{"accountId": cash.String(), "credit": "10.00"},
		},
	}
	receipt := map[string]any{
		"kind": "receipt", "branchId": br.String(), "partyId": cust.String(), "accountId": cash.String(),
		"date": day, "amount": "10", "mode": "cash",
	}
	refuse := func(path string, body any, table string) {
		t.Helper()
		before := count(`SELECT count(*) FROM ` + table)
		for _, key := range []string{"", "not-a-uuid"} {
			st, b := call(t, cl, ts.URL, "POST", path, body, map[string]string{"Idempotency-Key": key})
			if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "idempotencyKey") {
				t.Fatalf("%s key %q: %d %s", path, key, st, b)
			}
		}
		if count(`SELECT count(*) FROM `+table) != before {
			t.Fatalf("%s wrote a row without a request identity", path)
		}
	}
	refuse(base+"/finance/journals", journal, "journal_entries")
	refuse(base+"/finance/payments", receipt, "payments")

	st, b := call(t, cl, ts.URL, "POST", base+"/finance/journals", journal, nil)
	if st != http.StatusCreated {
		t.Fatalf("journal with identity: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/payments", receipt, nil)
	if st != http.StatusCreated {
		t.Fatalf("receipt with identity: %d %s", st, b)
	}
}
