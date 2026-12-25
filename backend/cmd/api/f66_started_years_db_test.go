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
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

// TestF66StartedYears proves each company starts, closes and reopens its own years.
// Mixed-period opening policy stays with the accounting owner.
func TestF66StartedYears(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f66_years_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "f66 started years"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F66Y', 'Synthetic F66')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'finance')`, cat)

	type books struct {
		co, br, cash, sales uuid.UUID
	}
	makeCo := func(code, branch string) books {
		t.Helper()
		b := books{co: uuid.New(), br: uuid.New(), cash: uuid.New(), sales: uuid.New()}
		insertCompany(t, pool, b.co, g, code, "Synthetic "+code, typ)
		exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'finance')`, b.co)
		exec(`DELETE FROM company_financial_years WHERE company_id = $1`, b.co)
		loc := uuid.New()
		exec(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, $4, $5)`, loc, g, b.co, branch, branch)
		exec(`INSERT INTO branches (id, company_id, code, name, location_id) VALUES ($1, $2, $3, $4, $5)`, b.br, b.co, branch, branch, loc)
		exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
			($1, $2, '1000', 'Cash', 'cash_bank', 'asset'),
			($3, $2, '4000', 'Sales', 'sales', 'income')`, b.cash, b.co, b.sales)
		return b
	}
	a := makeCo("F66A", "F66A")
	b := makeCo("F66B", "F66B")

	hash, err := auth.HashPassword("Synthetic-F66-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'f66.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f66-years-secret-0123456789abcdef")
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
	if st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "f66.super@example.invalid", "password": "Synthetic-F66-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, body)
	}

	today := tax.Today()
	current := tax.FiscalYear(today, 4)
	prevStart := time.Date(today.Year(), 4, 1, 0, 0, 0, 0, time.UTC)
	if int(today.Month()) < 4 {
		prevStart = time.Date(today.Year()-1, 4, 1, 0, 0, 0, 0, time.UTC)
	}
	prevStart = prevStart.AddDate(-1, 0, 0)
	prev := tax.FiscalYear(prevStart, 4)
	prevEnd := prevStart.AddDate(1, 0, -1).Format("2006-01-02")
	nextDay := prevStart.AddDate(1, 0, 0).Format("2006-01-02")

	start := func(co uuid.UUID, fy string) {
		t.Helper()
		if st, body := call(t, cl, ts.URL, "POST", "/c/"+co.String()+"/finance/years/start", map[string]string{"fiscalYear": fy}, nil); st != 201 {
			t.Fatalf("start %s: %d %s", fy, st, body)
		}
	}
	journal := func(bk books, date, fy string) (int, []byte) {
		t.Helper()
		return call(t, cl, ts.URL, "POST", "/c/"+bk.co.String()+"/finance/journals", map[string]any{
			"branchId": bk.br.String(), "date": date, "narration": "Synthetic F66",
			"lines": []map[string]any{{"accountId": bk.cash.String(), "debit": "10.00"}, {"accountId": bk.sales.String(), "credit": "10.00"}},
		}, map[string]string{"X-Fiscal-Year": fy})
	}
	approve := func(bk books, body []byte, fy string) {
		t.Helper()
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
			t.Fatalf("journal id: %s", body)
		}
		if st, resp := call(t, cl, ts.URL, "POST", "/c/"+bk.co.String()+"/finance/journals/"+created.ID+"/approve", map[string]any{}, map[string]string{"X-Fiscal-Year": fy}); st != 200 {
			t.Fatalf("approve: %d %s", st, resp)
		}
	}

	start(a.co, prev)
	start(a.co, current)
	start(b.co, current)

	if st, body := journal(a, prevEnd, prev); st != 201 {
		t.Fatalf("A March: %d %s", st, body)
	} else {
		approve(a, body, prev)
	}
	if st, body := journal(b, prevEnd, prev); st != 409 || !strings.Contains(string(body), "year_not_started") {
		t.Fatalf("B March before start: %d %s", st, body)
	}
	if st, body := journal(a, nextDay, current); st != 201 {
		t.Fatalf("A April: %d %s", st, body)
	} else {
		approve(a, body, current)
	}

	st, body := call(t, cl, ts.URL, "POST", "/c/"+a.co.String()+"/finance/closing", map[string]any{"fiscalYear": prev}, map[string]string{"X-Fiscal-Year": current})
	if st != 200 {
		t.Fatalf("close A while working in %s: %d %s", current, st, body)
	}
	var closed struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &closed); err != nil || closed.ID == "" {
		t.Fatalf("closing id: %s", body)
	}
	if st, body := journal(a, prevEnd, prev); st != 409 || !strings.Contains(string(body), "period_closed") {
		t.Fatalf("A March after close: %d %s", st, body)
	}
	if st, body := journal(a, nextDay, current); st != 201 {
		t.Fatalf("A April after close: %d %s", st, body)
	}
	if st, body := journal(b, nextDay, current); st != 201 {
		t.Fatalf("B April: %d %s", st, body)
	}

	if st, body := call(t, cl, ts.URL, "POST", "/c/"+a.co.String()+"/finance/closing/"+closed.ID+"/reopen", map[string]string{"reason": "Synthetic reopen"}, map[string]string{"X-Fiscal-Year": current}); st != 200 {
		t.Fatalf("reopen A: %d %s", st, body)
	}
	if st, body := journal(a, prevEnd, prev); st != 201 {
		t.Fatalf("A March after reopen: %d %s", st, body)
	}
}
