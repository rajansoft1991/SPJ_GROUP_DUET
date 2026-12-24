package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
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

// TestF41SalesApprovalAtomic fails approval between stock, ledger and audit. Each failure
// leaves the draft unchanged. A later retry posts one invoice, one stock effect, one journal
// and one audit row.
func TestF41SalesApprovalAtomic(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "b07_f41_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F41 atomic"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F41G', 'F41 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, cat)
	insertCompany(t, pool, co, g, "F41C", "F41 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, branch := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'F41B', 'F41B')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'F41B', 'F41B', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch, co, typ)

	const password = "Synthetic-F41-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f41@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f41-atomic-test-secret-0123456789abcdef")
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
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.f41@example.invalid", "password": password}, nil); st != 200 {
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
		if f, ok := m[key].(float64); ok {
			v = fmt.Sprint(f)
		}
		if v == "" {
			t.Fatalf("missing %s in %s", key, b)
		}
		return v
	}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "F41ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "0", "reorderLevel": "0",
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "F41SUP", "name": "Synthetic supplier", "stateCode": "27",
	}), "id")
	bill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch.String(), "supplierId": sup, "supplierInvoiceNo": "F41SI1", "supplierInvoiceDate": today,
		"billDate": today, "dueDate": today,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "5", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
	}), "id")
	billVer := field(must(http.StatusOK, "GET", base+"/purchase/bills/"+bill, nil), "version")
	must(http.StatusOK, "POST", base+"/purchase/bills/"+bill+"/approve", map[string]any{"version": atoi(t, billVer)})
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "F41CUS", "name": "Synthetic customer", "stateCode": "27",
	}), "id")

	draft := func() string {
		return field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
			"branchId": branch.String(), "customerId": cust, "invoiceDate": today, "dueDate": today,
			"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "0", "description": "Synthetic item"}},
		}), "id")
	}
	approve := func(id string) (int, []byte) {
		ver := field(must(http.StatusOK, "GET", base+"/sales/invoices/"+id, nil), "version")
		return call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": atoi(t, ver)}, nil)
	}
	unchanged := func(id, label string) {
		t.Helper()
		var status string
		if err := pool.QueryRow(ctx, `SELECT status FROM sales_invoices WHERE id = $1`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != "draft" {
			t.Fatalf("%s left invoice %s", label, status)
		}
		if count(`SELECT count(*) FROM stock_moves WHERE doc_id = $1`, id) != 0 {
			t.Fatalf("%s wrote stock", label)
		}
		if count(`SELECT count(*) FROM journal_entries WHERE source = 'sales.invoice' AND source_id = $1`, id) != 0 {
			t.Fatalf("%s wrote a journal", label)
		}
		if count(`SELECT count(*) FROM audit_log WHERE action = 'sales.invoice_approved' AND entity_id = $1`, id) != 0 {
			t.Fatalf("%s wrote the approval audit", label)
		}
	}

	fail := func(name, sql string) {
		t.Helper()
		run(sql)
		id := draft()
		st, body := approve(id)
		if st < 400 {
			t.Fatalf("%s approved: %d %s", name, st, body)
		}
		unchanged(id, name)
		run(`DROP TRIGGER IF EXISTS ` + name + ` ON ` + triggerTable(name))
		st, body = approve(id)
		if st != http.StatusOK {
			t.Fatalf("%s retry: %d %s", name, st, body)
		}
		if count(`SELECT count(*) FROM stock_moves WHERE doc_id = $1`, id) == 0 {
			t.Fatalf("%s retry wrote no stock", name)
		}
		if count(`SELECT count(*) FROM journal_entries WHERE source = 'sales.invoice' AND source_id = $1`, id) != 1 {
			t.Fatalf("%s retry journals", name)
		}
		if count(`SELECT count(*) FROM audit_log WHERE action = 'sales.invoice_approved' AND entity_id = $1`, id) != 1 {
			t.Fatalf("%s retry audit", name)
		}
		st, body = approve(id)
		if st < 400 {
			t.Fatalf("%s second approve: %d %s", name, st, body)
		}
		if count(`SELECT count(*) FROM journal_entries WHERE source = 'sales.invoice' AND source_id = $1`, id) != 1 {
			t.Fatalf("%s second approve duplicated the journal", name)
		}
	}

	fail("f41_stock", `
		CREATE FUNCTION f41_stock() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF NEW.doc_type = 'sales.invoice' THEN RAISE EXCEPTION 'f41 stock failure'; END IF;
		  RETURN NEW;
		END $$;
		CREATE TRIGGER f41_stock BEFORE INSERT ON stock_moves FOR EACH ROW EXECUTE FUNCTION f41_stock();`)
	fail("f41_ledger", `
		CREATE FUNCTION f41_ledger() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF NEW.source = 'sales.invoice' THEN RAISE EXCEPTION 'f41 ledger failure'; END IF;
		  RETURN NEW;
		END $$;
		CREATE TRIGGER f41_ledger BEFORE INSERT ON journal_entries FOR EACH ROW EXECUTE FUNCTION f41_ledger();`)
	fail("f41_audit", `
		CREATE FUNCTION f41_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF NEW.action = 'sales.invoice_approved' THEN RAISE EXCEPTION 'f41 audit failure'; END IF;
		  RETURN NEW;
		END $$;
		CREATE TRIGGER f41_audit BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION f41_audit();`)
}

func triggerTable(name string) string {
	switch name {
	case "f41_stock":
		return "stock_moves"
	case "f41_ledger":
		return "journal_entries"
	default:
		return "audit_log"
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
