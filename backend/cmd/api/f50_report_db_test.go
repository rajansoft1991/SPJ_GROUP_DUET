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

// TestF50EntryVsReport is the F50 proof: a report-only user can read permitted
// history and cannot post. A branch-limited reader cannot retrieve another branch
// through a report total, an invoice link or an export.
func TestF50EntryVsReport(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f50_report_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F50 report"}); err != nil {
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

	g, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F50G', 'Synthetic F50')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'RETAIL_GOODS', 'Retail goods')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'reports')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "F50C", "Synthetic F50 Co", typ)
	exec(`UPDATE companies SET tax_id = '20AAAAA0000A1Z5' WHERE id = $1`, co)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'reports')`, co)

	hash, err := auth.HashPassword("Synthetic-F50-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'f50.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	readerRole := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'SALES_READ', 'Sales reader')`, readerRole, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		 WHERE (r.code = 'sales.invoice' AND a.code = ANY($2)) OR (r.code = 'reports.sales' AND a.code = ANY($3))`,
		readerRole, []string{"VIEW", "READ"}, []string{"VIEW", "DOWNLOAD"})
	reader := uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'f50.reader@example.invalid', 'Synthetic reader', $2)`, reader, hash)

	opscope.SetEnforce(true)
	authz.OperationalScope = func() string { return "enforce" }
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f50-report-secret-0123456789abcdef")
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
	login := func(email string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-F50-Pass-1"}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, b)
		}
		return cl
	}
	idOf := func(b []byte) string {
		var x struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &x)
		return x.ID
	}
	admin := login("f50.super@example.invalid")
	base := "/c/" + co.String()
	addr := map[string]string{"line1": "Station Road", "city": "Palamu", "state": "Jharkhand", "postalCode": "822101"}
	st, b := call(t, admin, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "ONE1", "name": "One Palamu", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("ONE1: %d %s", st, b)
	}
	one := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "TWO1", "name": "Two Palamu", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("TWO1: %d %s", st, b)
	}
	two := idOf(b)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), reader, readerRole, one)

	st, b = call(t, admin, ts.URL, "POST", base+"/inventory/items", map[string]any{"code": "F50ITEM", "name": "Synthetic item", "kind": "goods",
		"hsn": "7306", "unit": "NOS", "salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0"}, nil)
	if st != 201 {
		t.Fatalf("item: %d %s", st, b)
	}
	item := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/sales/customers", map[string]any{"code": "F50CUST", "name": "Synthetic customer", "stateCode": "20",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Palamu", "postalCode": "822101"}, "creditDays": 30}, nil)
	if st != 201 {
		t.Fatalf("customer: %d %s", st, b)
	}
	cust := idOf(b)
	today := time.Now().Format("2006-01-02")
	openStock(t, admin, ts.URL, base, one, item, "10")
	openStock(t, admin, ts.URL, base, two, item, "10")
	invoice := func(br string) string {
		t.Helper()
		st, b := call(t, admin, ts.URL, "POST", base+"/sales/invoices", map[string]any{
			"branchId": br, "customerId": cust, "invoiceDate": today, "dueDate": today, "businessTypeId": typ.String(),
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic line", "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
		}, nil)
		if st != 201 {
			t.Fatalf("invoice %s: %d %s", br, st, b)
		}
		id := idOf(b)
		st, body := call(t, admin, ts.URL, "GET", base+"/sales/invoices/"+id, nil, nil)
		if st != 200 {
			t.Fatalf("invoice get: %d %s", st, body)
		}
		var v struct {
			Version int `json:"version"`
		}
		_ = json.Unmarshal(body, &v)
		st, body = call(t, admin, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": v.Version}, nil)
		if st != 200 {
			t.Fatalf("approve: %d %s", st, body)
		}
		return id
	}
	oneInv := invoice(one)
	twoInv := invoice(two)

	cl := login("f50.reader@example.invalid")
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/invoices", map[string]any{
		"branchId": one, "customerId": cust, "invoiceDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic line", "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}},
	}, nil)
	if st != 403 {
		t.Fatalf("report-only post: %d %s, want 403", st, b)
	}
	st, b = call(t, cl, ts.URL, "GET", base+"/sales/invoices/"+oneInv, nil, nil)
	if st != 200 {
		t.Fatalf("reader own invoice: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "GET", base+"/sales/invoices/"+twoInv, nil, nil)
	if st != 404 && st != 403 {
		t.Fatalf("reader other branch invoice: %d %s, want 403 or 404", st, b)
	}
	st, b = call(t, cl, ts.URL, "GET", base+"/reports/sales?from="+today+"&to="+today+"&group=branch", nil, nil)
	if st != 200 {
		t.Fatalf("reader report: %d %s", st, b)
	}
	if strings.Contains(string(b), "TWO1") || strings.Contains(string(b), twoInv) {
		t.Fatalf("reader report leaked TWO1: %s", b)
	}
	st, b = call(t, cl, ts.URL, "GET", base+"/reports/sales/export?from="+today+"&to="+today, nil, nil)
	if st != 200 {
		t.Fatalf("reader export: %d %s", st, b)
	}
	if strings.Contains(string(b), "TWO1") {
		t.Fatalf("reader export leaked TWO1: %s", b)
	}
}
