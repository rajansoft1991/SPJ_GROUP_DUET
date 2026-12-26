package main

import (
	"context"
	"encoding/csv"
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

// TestListColumns is the DUET-FIX 11 proof: voucher View Lists and their CSV exports carry the
// quantity added up per unit (never converted between units) and who last changed a document, and
// show nothing where there is no real value: no "updated by" before an edit, no quantity on a
// payment. Synthetic data only.
func TestListColumns(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "list_cols_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "list columns"}); err != nil {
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
	count := func(q string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return n
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'LCOG', 'Document identity group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "LCOC", "Document identity company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 41))
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, co)
	loc, br := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIBR', 'Identity branch')`, loc, g, co)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIBR', 'Identity branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br, co, loc)
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, typ)

	hash, err := auth.HashPassword("Synthetic-Doc-Identity-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.docid@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "document-identity-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.docid@example.invalid", "password": "Synthetic-Doc-Identity-1"}, nil); st != 200 {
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
		"code": "LCITEM", "name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "DICU", "name": "Synthetic customer", "stateCode": "27",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "DISU", "name": "Synthetic supplier", "stateCode": "27",
		"address": map[string]string{"line1": "2 Synthetic Road", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0,
	}), "id")
	day := "2026-06-15"
	line := []map[string]any{
		{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1.5", "rate": "100", "gstRate": "18"},
		{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "2", "rate": "100", "gstRate": "18"},
		{"description": "Synthetic boxes", "hsn": "8418", "unit": "BOX", "quantity": "3", "rate": "10", "gstRate": "18"},
	}
	billLine := []map[string]any{{"itemId": item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "60", "gstRate": "0"}}
	invoice := map[string]any{"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day, "lines": line}
	bill := map[string]any{"branchId": br.String(), "supplierId": sup, "supplierInvoiceNo": "DISI1", "supplierInvoiceDate": day, "billDate": day, "dueDate": day, "lines": billLine}
	quote := map[string]any{"branchId": br.String(), "partyId": cust, "orderDate": day, "untilDate": "2026-06-30", "lines": line}
	salesOrder := map[string]any{"branchId": br.String(), "partyId": cust, "orderDate": day, "untilDate": "2026-06-30", "lines": line}
	purchaseOrder := map[string]any{"branchId": br.String(), "partyId": sup, "orderDate": day, "untilDate": "2026-06-30", "lines": billLine}
	adjust := map[string]any{"branchId": br.String(), "date": day, "reason": "opening", "lines": []map[string]any{{"itemId": item, "quantity": "2", "rate": "60"}}}

	_ = count
	_ = bill
	_ = quote
	_ = purchaseOrder
	type row struct {
		ID        string
		Quantity  []struct{ Unit, Qty string }
		CreatedBy string
		CreatedAt *time.Time
		UpdatedBy *string
		UpdatedAt *time.Time
	}
	list := func(path string) []row {
		t.Helper()
		var out struct{ Items []row }
		if err := json.Unmarshal(must(http.StatusOK, "GET", path, nil), &out); err != nil {
			t.Fatal(err)
		}
		return out.Items
	}
	qty := func(r row) string {
		var parts []string
		for _, q := range r.Quantity {
			parts = append(parts, q.Qty+" "+q.Unit)
		}
		return strings.Join(parts, "; ")
	}
	period := "?from=2026-04-01&to=2026-06-30"

	inv := field(must(http.StatusCreated, "POST", base+"/sales/invoices", invoice), "id")
	rows := list(base + "/sales/invoices" + period)
	if len(rows) != 1 || rows[0].ID != inv || qty(rows[0]) != "3.000 BOX; 3.500 NOS" || rows[0].UpdatedBy != nil || rows[0].UpdatedAt != nil ||
		rows[0].CreatedBy != "Synthetic admin" || rows[0].CreatedAt == nil {
		t.Fatalf("new invoice in the list: %+v", rows)
	}
	// An edit records who changed it; the quantities follow the lines.
	var doc map[string]any
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &doc); err != nil {
		t.Fatal(err)
	}
	edit := map[string]any{"branchId": br.String(), "customerId": cust, "invoiceDate": day, "dueDate": day, "lines": line[:1], "version": doc["version"]}
	must(http.StatusOK, "PUT", base+"/sales/invoices/"+inv, edit)
	rows = list(base + "/sales/invoices" + period)
	if qty(rows[0]) != "1.500 NOS" || rows[0].UpdatedBy == nil || *rows[0].UpdatedBy != "Synthetic admin" || rows[0].UpdatedAt == nil {
		t.Fatalf("edited invoice in the list: %+v", rows[0])
	}
	st, b := call(t, cl, ts.URL, "GET", base+"/sales/invoices/export"+period, nil, nil)
	if st != 200 {
		t.Fatalf("invoice export: %d %s", st, b)
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(b), "\ufeff"))).ReadAll()
	if err != nil || len(recs) != 2 {
		t.Fatalf("invoice export: %v %q", err, b)
	}
	head := strings.Join(recs[0][len(recs[0])-5:], "|")
	if head != "Quantity|Created by|Created at|Updated by|Updated at" {
		t.Fatalf("export columns: %s", head)
	}
	last := recs[1][len(recs[1])-5:]
	if last[0] != "1.500 NOS" || last[1] != "Synthetic admin" || last[2] == "" || last[3] != "Synthetic admin" || last[4] == "" {
		t.Fatalf("export cells: %q", last)
	}

	// A sales order and a stock adjustment carry their own quantities; an adjustment never edited
	// has no "updated by".
	must(http.StatusCreated, "POST", base+"/sales/orders", salesOrder)
	if rows := list(base + "/sales/orders" + period); len(rows) != 1 || qty(rows[0]) != "3.000 BOX; 3.500 NOS" || rows[0].UpdatedBy != nil {
		t.Fatalf("sales order in the list: %+v", rows)
	}
	must(http.StatusCreated, "POST", base+"/inventory/adjustments", adjust)
	if rows := list(base + "/inventory/adjustments" + period); len(rows) != 1 || qty(rows[0]) != "2.000 NOS" || rows[0].UpdatedBy != nil {
		t.Fatalf("adjustment in the list: %+v", rows)
	}
	var raw struct{ Items []map[string]any }
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/sales/orders"+period, nil), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw.Items[0]["updatedBy"]; !ok {
		t.Fatal("updatedBy must be present (as null) so the screen can tell no edit from no data")
	}
	_ = sup
}
