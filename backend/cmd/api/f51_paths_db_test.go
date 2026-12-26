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
	"spjerp/internal/authz"
	"spjerp/internal/config"
	"spjerp/internal/opscope"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestF51PostingPaths is the F51 proof: with the operational rule enforced, POS, stock,
// production and payroll refuse an unmapped branch and leave no number, stock or journal.
// Journals stay common entries (G6a) and still save at an unmapped branch. A transfer
// checks both the sending and the receiving branch.
func TestF51PostingPaths(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f51_paths_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F51 paths"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Cleanup(func() {
		opscope.SetEnforce(false)
		authz.OperationalScope = func() string { return "off" }
	})
	exec := func(q string, args ...any) {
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

	g, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F51G', 'Synthetic F51')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'FERT_WHOLESALE', 'Fertilizer Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'pos', 'manufacturing', 'hr', 'payroll', 'finance', 'reports')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "F51C", "Synthetic F51 Co", typ)
	exec(`UPDATE companies SET tax_id = '20AAAAA0000A1Z5' WHERE id = $1`, co)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'pos', 'manufacturing', 'hr', 'payroll', 'finance')`, co)

	hash, err := auth.HashPassword("Synthetic-F51-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'f51.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	opscope.SetEnforce(true)
	authz.OperationalScope = func() string { return "enforce" }
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f51-paths-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("OPERATIONAL_SCOPE", "enforce")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "f51.super@example.invalid", "password": "Synthetic-F51-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	idOf := func(b []byte) string {
		var x struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &x)
		return x.ID
	}
	base := "/c/" + co.String()
	addr := map[string]string{"line1": "Station Road", "city": "Palamu", "state": "Jharkhand", "postalCode": "822101"}
	st, b := call(t, cl, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "MAPD", "name": "Mapped Palamu", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("mapped branch: %d %s", st, b)
	}
	mapped := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "UNMP", "name": "Unmapped Palamu", "kind": "branch", "address": addr, "typeIds": []string{},
	}, nil)
	if st != 201 {
		t.Fatalf("unmapped branch: %d %s", st, b)
	}
	unm := idOf(b)
	today := time.Now().Format("2006-01-02")

	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/items", map[string]any{"code": "F51ITEM", "name": "Synthetic item", "kind": "goods",
		"hsn": "7306", "unit": "NOS", "salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0"}, nil)
	if st != 201 {
		t.Fatalf("item: %d %s", st, b)
	}
	item := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/items", map[string]any{"code": "F51COMP", "name": "Synthetic component", "kind": "goods",
		"hsn": "7306", "unit": "NOS", "salePrice": "20", "purchasePrice": "10", "gstRate": "18", "reorderLevel": "0"}, nil)
	if st != 201 {
		t.Fatalf("component: %d %s", st, b)
	}
	comp := idOf(b)

	refuse := func(label, method, path string, body any) {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, path, body, nil)
		if st != 422 || !strings.Contains(string(b), "branch_not_ready") {
			t.Fatalf("%s: %d %s, want 422 branch_not_ready", label, st, b)
		}
	}

	beforeSess := count(`SELECT count(*) FROM pos_sessions`)
	refuse("POS session unmapped", "POST", base+"/pos/sessions", map[string]any{"branchId": unm, "openingCash": "100"})
	if count(`SELECT count(*) FROM pos_sessions`) != beforeSess {
		t.Fatal("refused POS session left a row")
	}

	beforeAdj := count(`SELECT count(*) FROM stock_docs`)
	refuse("stock unmapped", "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": unm, "date": today, "reason": "count",
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "60"}},
	})
	if count(`SELECT count(*) FROM stock_docs`) != beforeAdj {
		t.Fatal("refused adjustment left a row")
	}

	beforeOrd := count(`SELECT count(*) FROM production_orders`)
	st, b = call(t, cl, ts.URL, "POST", base+"/manufacturing/production", map[string]any{
		"branchId": unm, "itemId": item, "qty": "1", "date": today,
		"lines": []map[string]any{{"itemId": comp, "qty": "1"}},
	}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != 422 || !strings.Contains(string(b), "branch_not_ready") {
		t.Fatalf("production unmapped: %d %s, want 422 branch_not_ready", st, b)
	}
	if count(`SELECT count(*) FROM production_orders`) != beforeOrd {
		t.Fatal("refused production order left a row")
	}

	beforePay := count(`SELECT count(*) FROM payroll_runs`)
	refuse("payroll unmapped", "POST", base+"/payroll/runs", map[string]any{"branchId": unm, "month": time.Now().Format("2006-01")})
	if count(`SELECT count(*) FROM payroll_runs`) != beforePay {
		t.Fatal("refused payroll left a row")
	}

	st, b = call(t, cl, ts.URL, "GET", base+"/finance/accounts", nil, nil)
	if st != 200 {
		t.Fatalf("accounts: %d %s", st, b)
	}
	var accts struct {
		Accounts []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(b, &accts); err != nil || len(accts.Accounts) < 2 {
		t.Fatalf("accounts body: %s (%v)", b, err)
	}
	var debit, credit string
	for _, a := range accts.Accounts {
		if a.Code == "5200" {
			debit = a.ID
		}
		if a.Code == "1110" {
			credit = a.ID
		}
	}
	if debit == "" || credit == "" {
		debit, credit = accts.Accounts[0].ID, accts.Accounts[1].ID
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/finance/journals", map[string]any{
		"branchId": unm, "date": today, "narration": "F51 common journal",
		"lines": []map[string]any{
			{"accountId": debit, "debit": "10.00"},
			{"accountId": credit, "credit": "10.00"},
		},
	}, nil)
	if st != 201 {
		t.Fatalf("common journal at unmapped branch: %d %s", st, b)
	}

	st, b = call(t, cl, ts.URL, "POST", base+"/pos/sessions", map[string]any{"branchId": mapped, "openingCash": "100"}, nil)
	if st != 201 {
		t.Fatalf("POS session mapped: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": mapped, "date": today, "reason": "count",
		"lines": []map[string]any{{"itemId": item, "quantity": "2", "rate": "60"}},
	}, nil)
	if st != 201 {
		t.Fatalf("stock mapped: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/transfers", map[string]any{
		"branchId": mapped, "toBranchId": unm, "date": today, "reason": "move",
		"lines": []map[string]any{{"itemId": item, "quantity": "1"}},
	}, nil)
	if st != 422 || !strings.Contains(string(b), "branch_not_ready") {
		t.Fatalf("transfer to unmapped: %d %s, want 422 branch_not_ready", st, b)
	}
}
