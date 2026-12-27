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

// TestNegativeStockD2: sales cannot take a branch below zero unless the branch and type are
// exempt, or a user with the override right posts anyway. A purchase-bill cancel that would
// take sold goods below zero is refused.
func TestNegativeStockD2(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "neg_stock_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "negative stock"}); err != nil {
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
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'NEGS', 'Synthetic negative')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'FERT_WHOLESALE', 'Fertilizer Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory', 'sales', 'purchase', 'finance')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "NEGS", "Synthetic negative Co", typ)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory', 'sales', 'purchase', 'finance')`, co)

	hash, err := auth.HashPassword("Synthetic-Neg-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'neg.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	role, clerk := uuid.New(), uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'NEG_CLERK', 'Sales without override')`, role, g)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		WHERE r.code IN ('sales.invoice', 'sales.customer', 'inventory.item', 'inventory.stock')
		  AND a.code IN ('VIEW', 'READ', 'CREATE', 'EDIT', 'APPROVE')`, role)
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'neg.clerk@example.invalid', 'Synthetic clerk', $2)`, clerk, hash)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id, valid_from) VALUES ($1, $2, $3, $4, '2000-01-01')`, uuid.New(), clerk, role, co)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "neg-stock-secret-0123456789abcdef")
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

	login := func(email string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-Neg-Pass-1"}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, b)
		}
		return cl
	}
	admin, clerkCl := login("neg.super@example.invalid"), login("neg.clerk@example.invalid")
	idOf := func(b []byte) string {
		var x struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &x)
		return x.ID
	}
	errCode := func(b []byte) string {
		var x struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &x)
		return x.Error.Code
	}
	base := "/c/" + co.String()
	addr := map[string]string{"line1": "Station Road", "city": "Palamu", "state": "Jharkhand", "postalCode": "822101"}
	st, b := call(t, admin, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "MAIN", "name": "Main", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("branch: %d %s", st, b)
	}
	branch := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/inventory/items", map[string]any{
		"code": "NEGITEM", "name": "Synthetic item", "kind": "goods", "hsn": "7306", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}, nil)
	if st != 201 {
		t.Fatalf("item: %d %s", st, b)
	}
	item := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/sales/customers", map[string]any{
		"code": "NEGCUST", "name": "Synthetic customer", "stateCode": "20",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Palamu", "postalCode": "822101"}, "creditDays": 30,
	}, nil)
	if st != 201 {
		t.Fatalf("customer: %d %s", st, b)
	}
	cust := idOf(b)
	st, b = call(t, admin, ts.URL, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "NEGSUP", "name": "Synthetic supplier", "stateCode": "20",
	}, nil)
	if st != 201 {
		t.Fatalf("supplier: %d %s", st, b)
	}
	sup := idOf(b)
	today := time.Now().Format("2006-01-02")

	invoice := func(cl *http.Client, qty string) (string, int) {
		t.Helper()
		st, b := call(t, cl, ts.URL, "POST", base+"/sales/invoices", map[string]any{
			"branchId": branch, "customerId": cust, "invoiceDate": today, "dueDate": today, "businessTypeId": typ.String(),
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic line", "hsn": "7306", "unit": "NOS", "quantity": qty, "rate": "100", "gstRate": "18"}},
		}, nil)
		if st != 201 {
			t.Fatalf("invoice: %d %s", st, b)
		}
		id := idOf(b)
		st, body := call(t, cl, ts.URL, "GET", base+"/sales/invoices/"+id, nil, nil)
		if st != 200 {
			t.Fatalf("invoice get: %d %s", st, body)
		}
		var v struct {
			Version int `json:"version"`
		}
		_ = json.Unmarshal(body, &v)
		return id, v.Version
	}

	id, ver := invoice(admin, "1")
	st, b = call(t, admin, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver}, nil)
	if st != 409 || errCode(b) != "short_stock" {
		t.Fatalf("default block: %d %s", st, b)
	}

	id, ver = invoice(clerkCl, "1")
	st, b = call(t, clerkCl, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver, "overrideNegativeStock": true, "negativeStockReason": "Count later"}, nil)
	if st != 409 || errCode(b) != "short_stock" {
		t.Fatalf("override while flags are No: %d %s", st, b)
	}

	prod := uuid.New()
	exec(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_negative_stock, allow_loose_sale)
		VALUES ($1, $2, 'NEGPROD', 'Synthetic product', 'goods', '7306', 18, 'NOS', 'approved', true, true)`, prod, g)
	exec(`UPDATE items SET product_id = $2 WHERE id = $1`, item, prod)
	st, b = call(t, admin, ts.URL, "PUT", base+"/admin/company/negative-stock-allowed", map[string]any{"enabled": true}, nil)
	if st != 204 {
		t.Fatalf("company flag: %d %s", st, b)
	}
	st, b = call(t, admin, ts.URL, "PUT", base+"/admin/branches/"+branch+"/negative-stock-allowed", map[string]any{"enabled": true}, nil)
	if st != 204 {
		t.Fatalf("branch flag: %d %s", st, b)
	}
	// The branch flag seeds the mapped Type. Clear it so the override right is what is tested.
	st, b = call(t, admin, ts.URL, "PUT", base+"/admin/company/negative-stock", map[string]any{"exemptions": []any{}}, nil)
	if st != 204 {
		t.Fatalf("clear seeded exemption: %d %s", st, b)
	}

	id, ver = invoice(clerkCl, "1")
	st, b = call(t, clerkCl, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver, "overrideNegativeStock": true, "negativeStockReason": "Count later"}, nil)
	if st != 403 {
		t.Fatalf("clerk override: %d %s", st, b)
	}

	id, ver = invoice(admin, "1")
	st, b = call(t, admin, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver, "overrideNegativeStock": true}, nil)
	if st != 422 {
		t.Fatalf("override without reason: %d %s", st, b)
	}
	id, ver = invoice(admin, "1")
	st, b = call(t, admin, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver, "overrideNegativeStock": true, "negativeStockReason": "Physical count pending"}, nil)
	if st != 200 {
		t.Fatalf("admin override: %d %s", st, b)
	}
	var audited bool
	if err := pool.QueryRow(ctx, `SELECT details->>'negativeStockOverride' = 'true' AND details->>'negativeStockReason' = 'Physical count pending' FROM audit_log WHERE action = 'sales.invoice_approved' AND entity_id = $1`, id).Scan(&audited); err != nil || !audited {
		t.Fatalf("override audit: %v %v", audited, err)
	}

	st, b = call(t, admin, ts.URL, "PUT", base+"/admin/company/negative-stock", map[string]any{
		"exemptions": []map[string]string{{"branchId": branch, "typeId": typ.String()}},
	}, nil)
	if st != 204 {
		t.Fatalf("save exemption: %d %s", st, b)
	}
	id, ver = invoice(admin, "1")
	st, b = call(t, admin, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver}, nil)
	if st != 200 {
		t.Fatalf("exempt sale: %d %s", st, b)
	}

	st, b = call(t, admin, ts.URL, "PUT", base+"/admin/company/negative-stock", map[string]any{"exemptions": []any{}}, nil)
	if st != 204 {
		t.Fatalf("clear exemption: %d %s", st, b)
	}
	st, b = call(t, admin, ts.URL, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch, "supplierId": sup, "supplierInvoiceNo": "NEGSI1", "supplierInvoiceDate": today,
		"billDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "hsn": "7306", "unit": "NOS", "quantity": "2", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
	}, nil)
	if st != 201 {
		t.Fatalf("bill: %d %s", st, b)
	}
	bill := idOf(b)
	st, body := call(t, admin, ts.URL, "GET", base+"/purchase/bills/"+bill, nil, nil)
	if st != 200 {
		t.Fatalf("bill get: %d %s", st, body)
	}
	var bv struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(body, &bv)
	st, b = call(t, admin, ts.URL, "POST", base+"/purchase/bills/"+bill+"/approve", map[string]any{"version": bv.Version}, nil)
	if st != 200 {
		t.Fatalf("bill approve: %d %s", st, b)
	}
	id, ver = invoice(admin, "1")
	st, b = call(t, admin, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver, "overrideNegativeStock": true, "negativeStockReason": "Sold before the cancel"}, nil)
	if st != 200 {
		t.Fatalf("sale after bill: %d %s", st, b)
	}
	st, b = call(t, admin, ts.URL, "POST", base+"/purchase/bills/"+bill+"/cancel", map[string]any{"reason": "Sold goods remain"}, nil)
	if st != 409 || errCode(b) != "short_stock" || !strings.Contains(string(b), "debit note") {
		t.Fatalf("consumed bill cancel: %d %s", st, b)
	}
}
