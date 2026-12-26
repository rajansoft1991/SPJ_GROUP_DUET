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

// TestDocumentsRefuseInactiveItem checks that a new invoice, bill, quotation or order
// cannot be saved or approved for an inactive item, and that a draft made from an
// approved quotation can still be converted after the item is marked inactive.
func TestDocumentsRefuseInactiveItem(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "inactive_item_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "inactive item"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'IITG', 'Inactive item group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "IITC", "Inactive item company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 51))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'IIBR', 'Item branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'IIBR', 'Item branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Inactive-Item-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.inactiveitem@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "inactive-item-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.inactiveitem@example.invalid", "password": "Synthetic-Inactive-Item-1"}, nil); st != 200 {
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
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "IITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "IICU", "name": "Synthetic customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "IISU", "name": "Synthetic supplier", "stateCode": "27",
		"address": map[string]string{"line1": "2 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	day := "2026-06-15"
	line := []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}}
	billLine := []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "60", "gstRate": "0"}}
	invoice := map[string]any{"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day, "lines": line}
	bill := map[string]any{"branchId": br.String(), "supplierId": sup, "supplierInvoiceNo": "IISI1", "supplierInvoiceDate": day, "billDate": day, "dueDate": day, "lines": billLine}
	quote := map[string]any{"branchId": br.String(), "partyId": cust, "orderDate": day, "untilDate": "2026-06-30", "lines": line}
	purchaseOrder := map[string]any{"branchId": br.String(), "partyId": sup, "orderDate": day, "untilDate": "2026-06-30", "lines": billLine}

	inv := field(must(http.StatusCreated, "POST", base+"/sales/invoices", invoice), "id")
	quo := field(must(http.StatusCreated, "POST", base+"/sales/quotations", quote), "id")
	var quoDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/quotations/"+quo, nil), &quoDoc); err != nil {
		t.Fatal(err)
	}
	must(http.StatusOK, "POST", base+"/sales/quotations/"+quo+"/approve", map[string]any{"version": quoDoc["version"]})

	run(`UPDATE items SET is_active = false WHERE id = $1`, item)

	var invDoc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &invDoc); err != nil {
		t.Fatal(err)
	}
	st, b := call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": invDoc["version"]}, nil)
	if st != http.StatusConflict || !strings.Contains(string(b), "item_inactive") {
		t.Fatalf("invoice approve: %d %s", st, b)
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &invDoc); err != nil {
		t.Fatal(err)
	}
	if invDoc["status"] != "draft" {
		t.Fatalf("invoice left draft: %v", invDoc["status"])
	}

	for _, tc := range []struct {
		path string
		body any
	}{
		{base + "/sales/invoices", invoice},
		{base + "/purchase/bills", bill},
		{base + "/sales/quotations", quote},
		{base + "/purchase/orders", purchaseOrder},
	} {
		st, b := call(t, cl, ts.URL, "POST", tc.path, tc.body, nil)
		if st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "inactive") {
			t.Fatalf("%s create: %d %s", tc.path, st, b)
		}
	}

	st, b = call(t, cl, ts.URL, "POST", base+"/sales/quotations/"+quo+"/convert", map[string]any{}, nil)
	if st != http.StatusCreated {
		t.Fatalf("convert after item inactive: %d %s", st, b)
	}
}
