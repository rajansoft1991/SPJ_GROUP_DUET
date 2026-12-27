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

// Backdated outward posting checks stock on the document date. A later receipt cannot cover an
// earlier sale. Cancelling a goods receipt that would take stock below zero is refused, and the
// receipt, stock and ledger stay as they were. D2 exemption and override still apply.
func TestStockIntegrityDates(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "stock_int_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "stock integrity"}); err != nil {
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
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'STKI', 'Synthetic stock')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'FERT_WHOLESALE', 'Fertilizer Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory', 'sales', 'purchase', 'finance')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "STKI", "Synthetic stock Co", typ)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory', 'sales', 'purchase', 'finance')`, co)

	hash, err := auth.HashPassword("Synthetic-Stock-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'stock.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "stock-integrity-secret-0123456789ab")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "stock.super@example.invalid", "password": "Synthetic-Stock-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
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
	st, b := call(t, cl, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "MAIN", "name": "Main", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("branch: %d %s", st, b)
	}
	branch := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/items", map[string]any{
		"code": "STKITEM", "name": "Synthetic item", "kind": "goods", "hsn": "7306", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}, nil)
	if st != 201 {
		t.Fatalf("item: %d %s", st, b)
	}
	item := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/customers", map[string]any{
		"code": "STKCUST", "name": "Synthetic customer", "stateCode": "20",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Palamu", "postalCode": "822101"}, "creditDays": 30,
	}, nil)
	if st != 201 {
		t.Fatalf("customer: %d %s", st, b)
	}
	cust := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "STKSUP", "name": "Synthetic supplier", "stateCode": "20",
	}, nil)
	if st != 201 {
		t.Fatalf("supplier: %d %s", st, b)
	}
	sup := idOf(b)
	today := time.Now().Format("2006-01-02")
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")

	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/bills", map[string]any{
		"branchId": branch, "supplierId": sup, "supplierInvoiceNo": "STKSI1", "supplierInvoiceDate": today,
		"billDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "hsn": "7306", "unit": "NOS", "quantity": "5", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
	}, nil)
	if st != 201 {
		t.Fatalf("bill: %d %s", st, b)
	}
	bill := idOf(b)
	st, body := call(t, cl, ts.URL, "GET", base+"/purchase/bills/"+bill, nil, nil)
	if st != 200 {
		t.Fatalf("bill get: %d %s", st, body)
	}
	var bv struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(body, &bv)
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/bills/"+bill+"/approve", map[string]any{"version": bv.Version}, nil)
	if st != 200 {
		t.Fatalf("bill approve: %d %s", st, b)
	}

	invoice := func(date, qty string) (string, int) {
		t.Helper()
		st, b := call(t, cl, ts.URL, "POST", base+"/sales/invoices", map[string]any{
			"branchId": branch, "customerId": cust, "invoiceDate": date, "dueDate": today, "businessTypeId": typ.String(),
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

	id, ver := invoice(yesterday, "1")
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver}, nil)
	if st != 409 || errCode(b) != "short_stock" {
		t.Fatalf("backdated sale covered by a later receipt: %d %s", st, b)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM sales_invoices WHERE id = $1`, id).Scan(&status); err != nil || status != "draft" {
		t.Fatalf("refused invoice status %s %v", status, err)
	}

	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/orders", map[string]any{
		"branchId": branch, "partyId": sup, "orderDate": today, "untilDate": today,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic item", "hsn": "7306", "unit": "NOS", "quantity": "2", "rate": "60", "gstRate": "0"}},
	}, nil)
	if st != 201 {
		t.Fatalf("order: %d %s", st, b)
	}
	po := idOf(b)
	st, body = call(t, cl, ts.URL, "GET", base+"/purchase/orders/"+po, nil, nil)
	if st != 200 {
		t.Fatalf("order get: %d %s", st, body)
	}
	var ov struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(body, &ov)
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/orders/"+po+"/approve", map[string]any{"version": ov.Version}, nil)
	if st != 200 {
		t.Fatalf("order approve: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/receipts", map[string]any{
		"orderId": po, "receiptDate": today, "challanNo": "CH-1", "lines": []map[string]any{{"orderLineNo": 1, "quantity": "2"}},
	}, nil)
	if st != 201 {
		t.Fatalf("receipt: %d %s", st, b)
	}
	gr := idOf(b)
	st, body = call(t, cl, ts.URL, "GET", base+"/purchase/receipts/"+gr, nil, nil)
	if st != 200 {
		t.Fatalf("receipt get: %d %s", st, body)
	}
	var gv struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(body, &gv)
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/receipts/"+gr+"/approve", map[string]any{"version": gv.Version}, nil)
	if st != 200 {
		t.Fatalf("receipt approve: %d %s", st, b)
	}
	id, ver = invoice(today, "6")
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver}, nil)
	if st != 200 {
		t.Fatalf("sale of received goods: %d %s", st, b)
	}
	var beforeQty, beforeMoves int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(qty),0) FROM stock_moves WHERE branch_id = $1`, branch).Scan(&beforeQty); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id = $1`, gr).Scan(&beforeMoves); err != nil {
		t.Fatal(err)
	}
	var ledgerBefore int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source_id = $1`, gr).Scan(&ledgerBefore); err != nil {
		t.Fatal(err)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/receipts/"+gr+"/cancel", map[string]any{"reason": "Sold goods remain"}, nil)
	if st != 409 || errCode(b) != "short_stock" {
		t.Fatalf("receipt cancel below zero: %d %s", st, b)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM goods_receipts WHERE id = $1`, gr).Scan(&status); err != nil || status != "posted" {
		t.Fatalf("receipt status after refuse: %s %v", status, err)
	}
	var afterQty, afterMoves int64
	var ledgerAfter int
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(qty),0) FROM stock_moves WHERE branch_id = $1`, branch).Scan(&afterQty); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id = $1`, gr).Scan(&afterMoves); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source_id = $1`, gr).Scan(&ledgerAfter); err != nil {
		t.Fatal(err)
	}
	if afterQty != beforeQty || afterMoves != beforeMoves || ledgerAfter != ledgerBefore {
		t.Fatalf("refuse changed stock or ledger: qty %d/%d moves %d/%d ledger %d/%d", beforeQty, afterQty, beforeMoves, afterMoves, ledgerBefore, ledgerAfter)
	}

	prod := uuid.New()
	exec(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_negative_stock, allow_loose_sale)
		VALUES ($1, $2, 'STKPROD', 'Synthetic product', 'goods', '7306', 18, 'NOS', 'approved', true, true)`, prod, g)
	exec(`UPDATE items SET product_id = $2 WHERE id = $1`, item, prod)
	st, b = call(t, cl, ts.URL, "PUT", base+"/admin/company/negative-stock-allowed", map[string]any{"enabled": true}, nil)
	if st != 204 {
		t.Fatalf("company flag: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "PUT", base+"/admin/branches/"+branch+"/negative-stock-allowed", map[string]any{"enabled": true}, nil)
	if st != 204 {
		t.Fatalf("branch flag: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "PUT", base+"/admin/company/negative-stock", map[string]any{
		"exemptions": []map[string]string{{"branchId": branch, "typeId": typ.String()}},
	}, nil)
	if st != 204 {
		t.Fatalf("save exemption: %d %s", st, b)
	}
	id, ver = invoice(yesterday, "1")
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver}, nil)
	if st != 200 {
		t.Fatalf("exempt backdated sale: %d %s", st, b)
	}
	st, b = call(t, cl, ts.URL, "PUT", base+"/admin/company/negative-stock", map[string]any{"exemptions": []any{}}, nil)
	if st != 204 {
		t.Fatalf("clear exemption: %d %s", st, b)
	}
	id, ver = invoice(yesterday, "1")
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": ver, "overrideNegativeStock": true, "negativeStockReason": "Backdated count"}, nil)
	if st != 200 {
		t.Fatalf("override backdated sale: %d %s", st, b)
	}
}
