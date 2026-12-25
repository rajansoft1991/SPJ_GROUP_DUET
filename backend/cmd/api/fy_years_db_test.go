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

// TestFinancialYears is the company financial-year master: no entry until a year is started,
// any year from 2008 can be started, and a date outside the working year is refused.
func TestFinancialYears(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "fy_years_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "financial years"}); err != nil {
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
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'FYG1', 'Synthetic FY')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'WHOLESALE', 'Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'finance')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "FYCO", "Synthetic FY Co", typ)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'finance')`, co)
	exec(`DELETE FROM company_financial_years WHERE company_id = $1`, co)

	loc, br := uuid.New(), uuid.New()
	exec(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'FYBR', 'FY branch')`, loc, g, co)
	exec(`INSERT INTO branches (id, company_id, code, name, location_id) VALUES ($1, $2, 'FYBR', 'FY branch', $3)`, br, co, loc)
	cash, sales := uuid.New(), uuid.New()
	exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
		($1, $2, '1000', 'Cash', 'cash_bank', 'asset'),
		($3, $2, '4000', 'Sales', 'sales', 'income')`, cash, co, sales)

	hash, err := auth.HashPassword("Synthetic-FY-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'fy.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "fy-years-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "fy.super@example.invalid", "password": "Synthetic-FY-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}

	today := tax.Today()
	fy := tax.FiscalYear(today, 4)
	base := "/c/" + co.String()
	journal := func(hdr map[string]string) (int, []byte) {
		return call(t, cl, ts.URL, "POST", base+"/finance/journals", map[string]any{
			"branchId": br.String(), "date": today.Format("2006-01-02"), "narration": "Synthetic year check",
			"lines": []map[string]any{{"accountId": cash.String(), "debit": "10.00"}, {"accountId": sales.String(), "credit": "10.00"}},
		}, hdr)
	}

	if st, b := journal(nil); st != 409 || !strings.Contains(string(b), "year_not_started") {
		t.Fatalf("entry before start: %d %s", st, b)
	}
	st, b := call(t, cl, ts.URL, "GET", base+"/finance/years", nil, nil)
	if st != 200 {
		t.Fatalf("list: %d %s", st, b)
	}
	var listed struct {
		Years    []any `json:"years"`
		CanStart []struct {
			FiscalYear string `json:"fiscalYear"`
		} `json:"canStart"`
	}
	if err := json.Unmarshal(b, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Years) != 0 {
		t.Fatalf("years before start: %s", b)
	}
	found := false
	for _, c := range listed.CanStart {
		if c.FiscalYear == fy {
			found = true
		}
	}
	if !found {
		t.Fatalf("current year %s not offered: %s", fy, b)
	}

	if st, b := call(t, cl, ts.URL, "POST", base+"/finance/years/start", map[string]string{"fiscalYear": fy}, nil); st != 201 {
		t.Fatalf("start: %d %s", st, b)
	}
	if st, b := journal(map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("entry in started year: %d %s", st, b)
	}
	other := "0000"
	if fy != "0001" {
		other = "0001"
	}
	if st, b := journal(map[string]string{"X-Fiscal-Year": other}); st != 409 || !strings.Contains(string(b), "date_outside_working_year") {
		t.Fatalf("date outside the working year: %d %s", st, b)
	}

	past := "0809"
	offered := false
	st, b = call(t, cl, ts.URL, "GET", base+"/finance/years", nil, nil)
	if st != 200 {
		t.Fatalf("list after start: %d %s", st, b)
	}
	if err := json.Unmarshal(b, &listed); err != nil {
		t.Fatal(err)
	}
	for _, c := range listed.CanStart {
		if c.FiscalYear == past {
			offered = true
		}
	}
	if !offered {
		t.Fatalf("FY 2008-09 not offered: %s", b)
	}
	if st, b := call(t, cl, ts.URL, "POST", base+"/finance/years/start", map[string]string{"fiscalYear": past}, nil); st != 201 {
		t.Fatalf("start 2008-09: %d %s", st, b)
	}
	if st, b := call(t, cl, ts.URL, "POST", base+"/finance/journals", map[string]any{
		"branchId": br.String(), "date": "2008-06-15", "narration": "Synthetic 2008 entry",
		"lines": []map[string]any{{"accountId": cash.String(), "debit": "10.00"}, {"accountId": sales.String(), "credit": "10.00"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 409 || !strings.Contains(string(b), "date_outside_working_year") {
		t.Fatalf("2008 entry while working in %s: %d %s", fy, st, b)
	}
	if st, b := call(t, cl, ts.URL, "POST", base+"/finance/journals", map[string]any{
		"branchId": br.String(), "date": "2008-06-15", "narration": "Synthetic 2008 entry",
		"lines": []map[string]any{{"accountId": cash.String(), "debit": "10.00"}, {"accountId": sales.String(), "credit": "10.00"}},
	}, map[string]string{"X-Fiscal-Year": past}); st != 201 {
		t.Fatalf("2008 entry in its own working year: %d %s", st, b)
	}

	nextStart := today
	if int(today.Month()) < 4 {
		nextStart = time.Date(today.Year(), 4, 1, 0, 0, 0, 0, time.UTC)
	} else {
		nextStart = time.Date(today.Year()+1, 4, 1, 0, 0, 0, 0, time.UTC)
	}
	nextFY := tax.FiscalYear(nextStart, 4)
	if st, b := call(t, cl, ts.URL, "POST", base+"/finance/years/start", map[string]string{"fiscalYear": nextFY}, nil); st != 422 {
		t.Fatalf("year that has not begun: %d %s", st, b)
	}
}
