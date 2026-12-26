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

// TestEntryGateFollowUp checks leftover entry gates: POS session open, attendance and leave
// stay inside the chosen year, and an item line refuses an HSN or SAC that does not match the item.
func TestEntryGateFollowUp(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "entry_gate_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "entry gate follow-up"}); err != nil {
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

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'EGFG', 'Entry gate group')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'finance', 'pos', 'hr')`, cat)
	insertCompany(t, pool, co, g, "EGFC", "Entry gate company", typ)
	exec(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 11))
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'finance', 'pos', 'hr')`, co)

	loc, br, user := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'EGFB', 'Entry gate branch')`, loc, g, co)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'EGFB', 'Entry gate branch', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		br, co, loc, testGSTIN("27", 12))
	exec(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Entry-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.entry@example.invalid', 'Synthetic admin', $2, true)`, user, hash)
	emp := uuid.New()
	exec(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by) VALUES ($1, $2, $3, 'E001', 'Synthetic clerk', '2020-04-01', $4)`, emp, co, br, user)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "entry-gate-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.entry@example.invalid", "password": "Synthetic-Entry-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}

	today := tax.Today()
	fy := tax.FiscalYear(today, 4)
	other := "0809"
	base := "/c/" + co.String()
	if st, b := call(t, cl, ts.URL, "POST", base+"/finance/years/start", map[string]string{"fiscalYear": other}, nil); st != 201 {
		t.Fatalf("start 2008-09: %d %s", st, b)
	}
	wrong := map[string]string{"X-Fiscal-Year": other}
	right := map[string]string{"X-Fiscal-Year": fy}
	day := today.Format("2006-01-02")

	if st, b := call(t, cl, ts.URL, "POST", base+"/pos/sessions", map[string]any{"branchId": br.String(), "openingCash": "0"}, wrong); st != 409 || !strings.Contains(string(b), "date_outside_working_year") {
		t.Fatalf("POS session outside the working year: %d %s", st, b)
	}
	if st, b := call(t, cl, ts.URL, "PUT", base+"/hr/attendance", map[string]any{
		"date": day, "marks": []map[string]any{{"employeeId": emp.String(), "status": "present"}},
	}, wrong); st != 409 || !strings.Contains(string(b), "date_outside_working_year") {
		t.Fatalf("attendance outside the working year: %d %s", st, b)
	}
	if st, b := call(t, cl, ts.URL, "PUT", base+"/hr/attendance", map[string]any{
		"date": day, "marks": []map[string]any{{"employeeId": emp.String(), "status": "present"}},
	}, right); st != 200 {
		t.Fatalf("attendance in the working year: %d %s", st, b)
	}

	st, b := call(t, cl, ts.URL, "GET", base+"/hr/leave/types", nil, nil)
	if st != 200 {
		t.Fatalf("leave types: %d %s", st, b)
	}
	var types struct {
		Types []struct {
			ID string `json:"id"`
		} `json:"types"`
	}
	if err := json.Unmarshal(b, &types); err != nil || len(types.Types) == 0 {
		if st, b = call(t, cl, ts.URL, "POST", base+"/hr/leave/types", map[string]any{"code": "CL", "name": "Casual leave", "annualQuota": "12", "paid": true}, nil); st != 200 && st != 201 {
			t.Fatalf("leave type: %d %s", st, b)
		}
		st, b = call(t, cl, ts.URL, "GET", base+"/hr/leave/types", nil, nil)
		if err := json.Unmarshal(b, &types); err != nil || len(types.Types) == 0 {
			t.Fatalf("leave types after create: %d %s", st, b)
		}
	}
	leave := map[string]any{"employeeId": emp.String(), "typeId": types.Types[0].ID, "fromDate": day, "toDate": day, "reason": "Synthetic"}
	if st, b := call(t, cl, ts.URL, "POST", base+"/hr/leave", leave, wrong); st != 409 || !strings.Contains(string(b), "date_outside_working_year") {
		t.Fatalf("leave outside the working year: %d %s", st, b)
	}

	must := func(want int, method, path string, body any) []byte {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, path, body, right)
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
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "EGFITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "EGFCUST", "name": "Synthetic customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	if st, b := call(t, cl, ts.URL, "POST", base+"/sales/invoices", map[string]any{
		"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "9983", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
	}, right); st != 422 || !strings.Contains(string(b), "SAC") {
		t.Fatalf("goods line with a SAC: %d %s", st, b)
	}
	if st, b := call(t, cl, ts.URL, "POST", base+"/sales/invoices", map[string]any{
		"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
	}, right); st != 201 {
		t.Fatalf("goods line with its HSN: %d %s", st, b)
	}
}
