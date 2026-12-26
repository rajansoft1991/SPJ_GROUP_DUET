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

// TestJournalRefusesInactiveParty checks that a journal or refund cannot be saved or
// approved for a customer or supplier that is marked inactive, and that the draft stays a draft.
func TestJournalRefusesInactiveParty(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "journal_party_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "journal inactive party"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'JPTG', 'Journal party group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'finance')`, cat)
	insertCompany(t, pool, co, g, "JPTC", "Journal party company", typ)
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'finance')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'JPBR', 'Party branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'JPBR', 'Party branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	cash, recv, pay, sales := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '1110', 'Cash', 'cash_bank', 'asset')`, cash, co)
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key) VALUES
		($1, $2, '1200', 'Trade receivables', 'receivables', 'asset', 'receivables'),
		($3, $2, '2100', 'Trade payables', 'payables', 'liability', 'payables'),
		($4, $2, '4100', 'Sales', 'sales', 'income', 'sales_goods')`, recv, co, pay, sales)
	cust, sup := uuid.New(), uuid.New()
	run(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'JPCU', 'Synthetic customer', '27')`, cust, co)
	run(`INSERT INTO suppliers (id, company_id, code, name, state_code) VALUES ($1, $2, 'JPSU', 'Synthetic supplier', '27')`, sup, co)

	hash, err := auth.HashPassword("Synthetic-Journal-Party-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.jparty@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "journal-party-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.jparty@example.invalid", "password": "Synthetic-Journal-Party-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	day := "2026-06-15"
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
	journal := func(party uuid.UUID, account uuid.UUID) map[string]any {
		return map[string]any{
			"branchId": br.String(), "date": day, "narration": "Party journal",
			"lines": []map[string]any{
				{"accountId": account.String(), "partyId": party.String(), "debit": "10.00"},
				{"accountId": sales.String(), "credit": "10.00"},
			},
		}
	}
	refund := map[string]any{
		"voucherType": "RF", "branchId": br.String(), "date": day, "narration": "Party refund",
		"lines": []map[string]any{
			{"accountId": recv.String(), "partyId": cust.String(), "debit": "10.00"},
			{"accountId": cash.String(), "credit": "10.00"},
		},
	}

	saved := field(must(http.StatusCreated, "POST", base+"/finance/journals", journal(cust, recv)), "id")
	run(`UPDATE customers SET is_active = false WHERE id = $1`, cust)
	run(`UPDATE suppliers SET is_active = false WHERE id = $1`, sup)

	var doc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/finance/journals/"+saved, nil), &doc); err != nil {
		t.Fatal(err)
	}
	st, b := call(t, cl, ts.URL, "POST", base+"/finance/journals/"+saved+"/approve", map[string]any{"version": doc["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "party_inactive") {
		t.Fatalf("journal approve: %d %s", st, b)
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/finance/journals/"+saved, nil), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["status"] != "draft" {
		t.Fatalf("journal left draft: %v", doc["status"])
	}

	before := count(`SELECT count(*) FROM journal_entries`)
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/journals", journal(cust, recv), nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "inactive") {
		t.Fatalf("journal create: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/journals", refund, nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "inactive") {
		t.Fatalf("refund create: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/journals", map[string]any{
		"branchId": br.String(), "date": day, "narration": "Supplier journal",
		"lines": []map[string]any{
			{"accountId": pay.String(), "partyId": sup.String(), "credit": "10.00"},
			{"accountId": cash.String(), "debit": "10.00"},
		},
	}, nil)
	if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "inactive") {
		t.Fatalf("supplier journal create: %d %s", st, b)
	}
	csv := "Voucher,Date,Branch,Voucher type,Narration,Reference,Account,Party,Debit,Credit,Line note\n" +
		"1,15-06-2026,JPBR,JV,Inactive party,,1200,JPCU,10.00,,\n" +
		"1,,,,,,4100,,,10.00,\n"
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/journals/import", map[string]any{"csv": csv, "commit": true}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != http.StatusOK || !strings.Contains(string(b), "inactive") {
		t.Fatalf("journal import: %d %s", st, b)
	}
	if count(`SELECT count(*) FROM journal_entries`) != before {
		t.Fatal("an inactive party wrote a journal")
	}
}
