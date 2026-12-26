package main

import (
	"context"
	"encoding/json"
	"fmt"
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

// TestF41OtherPostingPathsAtomic injects a failure between the local effects of purchase,
// POS, journal, payment and inventory posting. Each failure leaves the document unchanged.
// One retry posts it once.
func TestF41OtherPostingPathsAtomic(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "b07_f41p_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F41 other paths"}); err != nil {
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
	text := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F41P', 'F41 paths group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance', 'pos')`, cat)
	insertCompany(t, pool, co, g, "F41P", "F41 paths company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, branch := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'F41P', 'F41P')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'F41P', 'F41P', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch, co, typ)

	const password = "Synthetic-F41P-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f41p@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f41-paths-test-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.f41p@example.invalid", "password": password}, nil); st != 200 {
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
		if nested, ok := m["sale"].(map[string]any); ok && key == "number" {
			if v, _ := nested[key].(string); v != "" {
				return v
			}
		}
		v, _ := m[key].(string)
		if f, ok := m[key].(float64); ok {
			v = fmt.Sprint(int(f))
		}
		if v == "" {
			t.Fatalf("missing %s in %s", key, b)
		}
		return v
	}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "F41PITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "0", "reorderLevel": "0",
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "F41PSUP", "name": "Synthetic supplier", "stateCode": "27",
	}), "id")
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "F41PCUS", "name": "Synthetic customer", "stateCode": "27",
	}), "id")

	stockBill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch.String(), "supplierId": sup, "supplierInvoiceNo": "F41PSI0", "supplierInvoiceDate": today,
		"billDate": today, "dueDate": today,
		"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "40", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
	}), "id")
	must(http.StatusOK, "POST", base+"/purchase/bills/"+stockBill+"/approve", map[string]any{"version": atoi(t, field(must(http.StatusOK, "GET", base+"/purchase/bills/"+stockBill, nil), "version"))})

	acct := func(code string) string {
		t.Helper()
		return text(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = $2`, co, code)
	}
	drop := func(fn, table string) {
		t.Helper()
		run(`DROP TRIGGER IF EXISTS ` + fn + ` ON ` + table)
		run(`DROP FUNCTION IF EXISTS ` + fn + `()`)
	}
	approve := func(path string) (int, []byte) {
		ver := field(must(http.StatusOK, "GET", path, nil), "version")
		return call(t, cl, ts.URL, "POST", path+"/approve", map[string]any{"version": atoi(t, ver)}, nil)
	}

	t.Run("purchase", func(t *testing.T) {
		n := 0
		draft := func() string {
			n++
			return field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
				"branchId": branch.String(), "supplierId": sup, "supplierInvoiceNo": fmt.Sprintf("F41PSI%d", n), "supplierInvoiceDate": today,
				"billDate": today, "dueDate": today,
				"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
			}), "id")
		}
		unchanged := func(id, label string) {
			t.Helper()
			if text(`SELECT status FROM purchase_bills WHERE id = $1`, id) != "draft" {
				t.Fatalf("%s left the bill posted", label)
			}
			if count(`SELECT count(*) FROM stock_moves WHERE doc_id = $1`, id) != 0 {
				t.Fatalf("%s wrote stock", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'purchase.bill' AND source_id = $1`, id) != 0 {
				t.Fatalf("%s wrote a journal", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'purchase.bill_approved' AND entity_id = $1`, id) != 0 {
				t.Fatalf("%s wrote the approval audit", label)
			}
		}
		posted := func(id, label string) {
			t.Helper()
			if text(`SELECT status FROM purchase_bills WHERE id = $1`, id) != "posted" {
				t.Fatalf("%s did not post", label)
			}
			if count(`SELECT count(*) FROM stock_moves WHERE doc_id = $1 AND NOT reversal`, id) == 0 {
				t.Fatalf("%s wrote no stock", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'purchase.bill' AND source_id = $1 AND reversal_of IS NULL`, id) != 1 {
				t.Fatalf("%s journals", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'purchase.bill_approved' AND entity_id = $1`, id) != 1 {
				t.Fatalf("%s audit", label)
			}
		}
		fail := func(name, table, sql string) {
			t.Helper()
			run(sql)
			id := draft()
			st, body := approve(base + "/purchase/bills/" + id)
			if st < 400 {
				t.Fatalf("%s approved: %d %s", name, st, body)
			}
			unchanged(id, name)
			drop(name, table)
			st, body = approve(base + "/purchase/bills/" + id)
			if st != http.StatusOK {
				t.Fatalf("%s retry: %d %s", name, st, body)
			}
			posted(id, name)
			st, body = approve(base + "/purchase/bills/" + id)
			if st < 400 {
				t.Fatalf("%s second approve: %d %s", name, st, body)
			}
			posted(id, name+" second")
		}
		fail("f41p_stock", "stock_moves", `
			CREATE FUNCTION f41p_stock() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.doc_type = 'purchase.bill' THEN RAISE EXCEPTION 'f41 purchase stock failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41p_stock BEFORE INSERT ON stock_moves FOR EACH ROW EXECUTE FUNCTION f41p_stock();`)
		fail("f41p_ledger", "journal_entries", `
			CREATE FUNCTION f41p_ledger() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.source = 'purchase.bill' THEN RAISE EXCEPTION 'f41 purchase ledger failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41p_ledger BEFORE INSERT ON journal_entries FOR EACH ROW EXECUTE FUNCTION f41p_ledger();`)
		fail("f41p_audit", "audit_log", `
			CREATE FUNCTION f41p_audit() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.action = 'purchase.bill_approved' THEN RAISE EXCEPTION 'f41 purchase audit failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41p_audit BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION f41p_audit();`)
	})

	t.Run("journal", func(t *testing.T) {
		draft := func() string {
			return field(must(http.StatusCreated, "POST", base+"/finance/journals", map[string]any{
				"branchId": branch.String(), "date": today, "narration": "F41 journal",
				"lines": []map[string]any{
					{"accountId": acct("5200"), "debit": "10.00"},
					{"accountId": acct("1110"), "credit": "10.00"},
				},
			}), "id")
		}
		unchanged := func(id, label string) {
			t.Helper()
			if text(`SELECT status FROM journal_entries WHERE id = $1`, id) != "draft" {
				t.Fatalf("%s left the journal posted", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'finance.journal_approved' AND entity_id = $1`, id) != 0 {
				t.Fatalf("%s wrote the approval audit", label)
			}
		}
		posted := func(id, label string) {
			t.Helper()
			if text(`SELECT status FROM journal_entries WHERE id = $1`, id) != "posted" {
				t.Fatalf("%s did not post", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'finance.journal_approved' AND entity_id = $1`, id) != 1 {
				t.Fatalf("%s audit", label)
			}
		}
		fail := func(name, table, sql string) {
			t.Helper()
			run(sql)
			id := draft()
			st, body := approve(base + "/finance/journals/" + id)
			if st < 400 {
				t.Fatalf("%s approved: %d %s", name, st, body)
			}
			unchanged(id, name)
			drop(name, table)
			st, body = approve(base + "/finance/journals/" + id)
			if st != http.StatusOK {
				t.Fatalf("%s retry: %d %s", name, st, body)
			}
			posted(id, name)
			st, body = approve(base + "/finance/journals/" + id)
			if st < 400 {
				t.Fatalf("%s second approve: %d %s", name, st, body)
			}
			posted(id, name+" second")
		}
		fail("f41j_post", "journal_entries", `
			CREATE FUNCTION f41j_post() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.status = 'posted' AND OLD.status = 'draft' AND NEW.source = 'manual' THEN
			    RAISE EXCEPTION 'f41 journal post failure';
			  END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41j_post BEFORE UPDATE ON journal_entries FOR EACH ROW EXECUTE FUNCTION f41j_post();`)
		fail("f41j_audit", "audit_log", `
			CREATE FUNCTION f41j_audit() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.action = 'finance.journal_approved' THEN RAISE EXCEPTION 'f41 journal audit failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41j_audit BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION f41j_audit();`)
	})

	t.Run("payment", func(t *testing.T) {
		invoice := func() string {
			id := field(must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
				"branchId": branch.String(), "customerId": cust, "invoiceDate": today, "dueDate": today,
				"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "0", "description": "Synthetic item"}},
			}), "id")
			must(http.StatusOK, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": atoi(t, field(must(http.StatusOK, "GET", base+"/sales/invoices/"+id, nil), "version"))})
			return id
		}
		draft := func(inv string) string {
			return field(must(http.StatusCreated, "POST", base+"/finance/payments", map[string]any{
				"kind": "receipt", "branchId": branch.String(), "partyId": cust, "accountId": acct("1110"),
				"date": today, "amount": "100.00", "mode": "transfer", "reference": "F41PAY",
				"allocations": []map[string]any{{"docId": inv, "amount": "100.00"}},
			}), "id")
		}
		unchanged := func(id, inv, label string) {
			t.Helper()
			if text(`SELECT status FROM payments WHERE id = $1`, id) != "draft" {
				t.Fatalf("%s left the receipt posted", label)
			}
			if text(`SELECT amount_paid::text FROM sales_invoices WHERE id = $1`, inv) != "0.00" {
				t.Fatalf("%s settled the invoice", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'finance.payment' AND source_id = $1`, id) != 0 {
				t.Fatalf("%s wrote a journal", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'finance.payment_approved' AND entity_id = $1`, id) != 0 {
				t.Fatalf("%s wrote the approval audit", label)
			}
		}
		posted := func(id, inv, label string) {
			t.Helper()
			if text(`SELECT status FROM payments WHERE id = $1`, id) != "posted" {
				t.Fatalf("%s did not post", label)
			}
			if text(`SELECT amount_paid::text FROM sales_invoices WHERE id = $1`, inv) != "100.00" {
				t.Fatalf("%s did not settle", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'finance.payment' AND source_id = $1 AND reversal_of IS NULL`, id) != 1 {
				t.Fatalf("%s journals", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'finance.payment_approved' AND entity_id = $1`, id) != 1 {
				t.Fatalf("%s audit", label)
			}
		}
		fail := func(name, table, sql string) {
			t.Helper()
			run(sql)
			inv := invoice()
			id := draft(inv)
			st, body := approve(base + "/finance/payments/" + id)
			if st < 400 {
				t.Fatalf("%s approved: %d %s", name, st, body)
			}
			unchanged(id, inv, name)
			drop(name, table)
			st, body = approve(base + "/finance/payments/" + id)
			if st != http.StatusOK {
				t.Fatalf("%s retry: %d %s", name, st, body)
			}
			posted(id, inv, name)
			st, body = approve(base + "/finance/payments/" + id)
			if st < 400 {
				t.Fatalf("%s second approve: %d %s", name, st, body)
			}
			posted(id, inv, name+" second")
		}
		fail("f41y_settle", "sales_invoices", `
			CREATE FUNCTION f41y_settle() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.amount_paid IS DISTINCT FROM OLD.amount_paid THEN RAISE EXCEPTION 'f41 payment settle failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41y_settle BEFORE UPDATE ON sales_invoices FOR EACH ROW EXECUTE FUNCTION f41y_settle();`)
		fail("f41y_ledger", "journal_entries", `
			CREATE FUNCTION f41y_ledger() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.source = 'finance.payment' THEN RAISE EXCEPTION 'f41 payment ledger failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41y_ledger BEFORE INSERT ON journal_entries FOR EACH ROW EXECUTE FUNCTION f41y_ledger();`)
		fail("f41y_audit", "audit_log", `
			CREATE FUNCTION f41y_audit() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.action = 'finance.payment_approved' THEN RAISE EXCEPTION 'f41 payment audit failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41y_audit BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION f41y_audit();`)
	})

	t.Run("inventory", func(t *testing.T) {
		draft := func() string {
			return field(must(http.StatusCreated, "POST", base+"/inventory/adjustments", map[string]any{
				"branchId": branch.String(), "date": today, "reason": "count",
				"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "60"}},
			}), "id")
		}
		unchanged := func(id, label string) {
			t.Helper()
			if text(`SELECT status FROM stock_docs WHERE id = $1`, id) != "draft" {
				t.Fatalf("%s left the adjustment posted", label)
			}
			if count(`SELECT count(*) FROM stock_moves WHERE doc_id = $1`, id) != 0 {
				t.Fatalf("%s wrote stock", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'inventory.stock_adjustment' AND source_id = $1`, id) != 0 {
				t.Fatalf("%s wrote a journal", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'inventory.stock_adjustment_approved' AND entity_id = $1`, id) != 0 {
				t.Fatalf("%s wrote the approval audit", label)
			}
		}
		posted := func(id, label string) {
			t.Helper()
			if text(`SELECT status FROM stock_docs WHERE id = $1`, id) != "posted" {
				t.Fatalf("%s did not post", label)
			}
			if count(`SELECT count(*) FROM stock_moves WHERE doc_id = $1 AND NOT reversal`, id) == 0 {
				t.Fatalf("%s wrote no stock", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'inventory.stock_adjustment' AND source_id = $1 AND reversal_of IS NULL`, id) != 1 {
				t.Fatalf("%s journals", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'inventory.stock_adjustment_approved' AND entity_id = $1`, id) != 1 {
				t.Fatalf("%s audit", label)
			}
		}
		fail := func(name, table, sql string) {
			t.Helper()
			run(sql)
			id := draft()
			st, body := approve(base + "/inventory/adjustments/" + id)
			if st < 400 {
				t.Fatalf("%s approved: %d %s", name, st, body)
			}
			unchanged(id, name)
			drop(name, table)
			st, body = approve(base + "/inventory/adjustments/" + id)
			if st != http.StatusOK {
				t.Fatalf("%s retry: %d %s", name, st, body)
			}
			posted(id, name)
			st, body = approve(base + "/inventory/adjustments/" + id)
			if st < 400 {
				t.Fatalf("%s second approve: %d %s", name, st, body)
			}
			posted(id, name+" second")
		}
		fail("f41i_stock", "stock_moves", `
			CREATE FUNCTION f41i_stock() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.doc_type = 'inventory.stock_adjustment' THEN RAISE EXCEPTION 'f41 inventory stock failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41i_stock BEFORE INSERT ON stock_moves FOR EACH ROW EXECUTE FUNCTION f41i_stock();`)
		fail("f41i_ledger", "journal_entries", `
			CREATE FUNCTION f41i_ledger() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.source = 'inventory.stock_adjustment' THEN RAISE EXCEPTION 'f41 inventory ledger failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41i_ledger BEFORE INSERT ON journal_entries FOR EACH ROW EXECUTE FUNCTION f41i_ledger();`)
		fail("f41i_audit", "audit_log", `
			CREATE FUNCTION f41i_audit() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.action = 'inventory.stock_adjustment_approved' THEN RAISE EXCEPTION 'f41 inventory audit failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41i_audit BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION f41i_audit();`)
	})

	t.Run("pos", func(t *testing.T) {
		ses := field(must(http.StatusCreated, "POST", base+"/pos/sessions", map[string]any{"branchId": branch.String(), "openingCash": "100"}), "id")
		saleBody := func(key string) map[string]any {
			return map[string]any{
				"idempotencyKey": key, "sessionId": ses,
				"lines": []map[string]string{{"itemId": item, "qty": "1", "price": "100"}},
				"cash":  "100.00", "tendered": "100.00",
			}
		}
		before := count(`SELECT count(*) FROM pos_sales`)
		st, body := call(t, cl, ts.URL, "POST", base+"/pos/sales", saleBody("not-a-uuid"), nil)
		if st != http.StatusUnprocessableEntity || !strings.Contains(string(body), "idempotencyKey") {
			t.Fatalf("bad sale identity: %d %s", st, body)
		}
		if count(`SELECT count(*) FROM pos_sales`) != before {
			t.Fatal("a bad sale identity saved a sale")
		}
		st, body = call(t, cl, ts.URL, "POST", base+"/pos/sales", saleBody(""), nil)
		if st != http.StatusUnprocessableEntity || !strings.Contains(string(body), "idempotencyKey") {
			t.Fatalf("missing sale identity: %d %s", st, body)
		}
		if count(`SELECT count(*) FROM pos_sales`) != before {
			t.Fatal("a missing sale identity saved a sale")
		}
		unchanged := func(key, label string) {
			t.Helper()
			if count(`SELECT count(*) FROM pos_sales WHERE idempotency_key = $1`, key) != 0 {
				t.Fatalf("%s saved the sale", label)
			}
			if count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'pos.sale' AND doc_id IN (SELECT id FROM pos_sales WHERE idempotency_key = $1)`, key) != 0 {
				t.Fatalf("%s wrote stock", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'pos.sale' AND source_id IN (SELECT id FROM pos_sales WHERE idempotency_key = $1)`, key) != 0 {
				t.Fatalf("%s wrote a journal", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'pos.sale_created' AND entity_id IN (SELECT id::text FROM pos_sales WHERE idempotency_key = $1)`, key) != 0 {
				t.Fatalf("%s wrote the sale audit", label)
			}
		}
		posted := func(id, label string) {
			t.Helper()
			if count(`SELECT count(*) FROM pos_sales WHERE id = $1 AND status = 'posted'`, id) != 1 {
				t.Fatalf("%s did not post", label)
			}
			if count(`SELECT count(*) FROM stock_moves WHERE doc_id = $1 AND NOT reversal`, id) == 0 {
				t.Fatalf("%s wrote no stock", label)
			}
			if count(`SELECT count(*) FROM journal_entries WHERE source = 'pos.sale' AND source_id = $1 AND reversal_of IS NULL`, id) != 1 {
				t.Fatalf("%s journals", label)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action = 'pos.sale_created' AND entity_id = $1`, id) != 1 {
				t.Fatalf("%s audit", label)
			}
		}
		fail := func(name, table, sql string) {
			t.Helper()
			run(sql)
			key := uuid.NewString()
			st, body := call(t, cl, ts.URL, "POST", base+"/pos/sales", saleBody(key), nil)
			if st < 400 {
				t.Fatalf("%s saved: %d %s", name, st, body)
			}
			unchanged(key, name)
			drop(name, table)
			st, body = call(t, cl, ts.URL, "POST", base+"/pos/sales", saleBody(key), nil)
			if st != http.StatusCreated {
				t.Fatalf("%s retry: %d %s", name, st, body)
			}
			id := field(body, "id")
			posted(id, name)
			st, again := call(t, cl, ts.URL, "POST", base+"/pos/sales", saleBody(key), nil)
			if st != http.StatusCreated && st != http.StatusOK {
				t.Fatalf("%s repeated submit: %d %s", name, st, again)
			}
			if field(again, "id") != id {
				t.Fatalf("%s repeated submit made another sale", name)
			}
			posted(id, name+" repeat")
		}
		fail("f41s_stock", "stock_moves", `
			CREATE FUNCTION f41s_stock() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.doc_type = 'pos.sale' THEN RAISE EXCEPTION 'f41 pos stock failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41s_stock BEFORE INSERT ON stock_moves FOR EACH ROW EXECUTE FUNCTION f41s_stock();`)
		fail("f41s_ledger", "journal_entries", `
			CREATE FUNCTION f41s_ledger() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.source = 'pos.sale' THEN RAISE EXCEPTION 'f41 pos ledger failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41s_ledger BEFORE INSERT ON journal_entries FOR EACH ROW EXECUTE FUNCTION f41s_ledger();`)
		fail("f41s_audit", "audit_log", `
			CREATE FUNCTION f41s_audit() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
			  IF NEW.action = 'pos.sale_created' THEN RAISE EXCEPTION 'f41 pos audit failure'; END IF;
			  RETURN NEW;
			END $$;
			CREATE TRIGGER f41s_audit BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION f41s_audit();`)
	})
}
