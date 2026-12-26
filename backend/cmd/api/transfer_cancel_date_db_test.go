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

// A transfer dispatched on one day and received the next can be cancelled while the goods are
// still at the destination. The destination check uses the receipt date, which is the date the
// reversal is written. Goods already used at the destination still stop the cancel.
func TestTransferCancelUsesReceiptDate(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "xfer_cancel_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "transfer cancel date"}); err != nil {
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
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'XCAN', 'Synthetic transfer')`, g)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'FERT_WHOLESALE', 'Fertilizer Wholesale')`, typ, sub)
	exec(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory', 'sales', 'purchase', 'finance')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "XCAN", "Synthetic transfer Co", typ)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory', 'sales', 'purchase', 'finance')`, co)

	hash, err := auth.HashPassword("Synthetic-Xfer-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'xfer.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "transfer-cancel-secret-0123456789ab")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "xfer.super@example.invalid", "password": "Synthetic-Xfer-Pass-1"}, nil); st != 200 {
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
	versionOf := func(path string) int {
		t.Helper()
		st, b := call(t, cl, ts.URL, "GET", path, nil, nil)
		if st != 200 {
			t.Fatalf("get %s: %d %s", path, st, b)
		}
		var v struct {
			Version int `json:"version"`
		}
		_ = json.Unmarshal(b, &v)
		return v.Version
	}
	base := "/c/" + co.String()
	addr := map[string]string{"line1": "Station Road", "city": "Palamu", "state": "Jharkhand", "postalCode": "822101"}
	st, b := call(t, cl, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "FROM", "name": "From", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("from branch: %d %s", st, b)
	}
	from := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/admin/branches", map[string]any{
		"code": "DEST", "name": "Dest", "kind": "branch", "address": addr, "typeIds": []string{typ.String()},
	}, nil)
	if st != 201 {
		t.Fatalf("dest branch: %d %s", st, b)
	}
	dest := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/items", map[string]any{
		"code": "XITEM", "name": "Synthetic item", "kind": "goods", "hsn": "7306", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}, nil)
	if st != 201 {
		t.Fatalf("item: %d %s", st, b)
	}
	item := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "XSUP", "name": "Synthetic supplier", "stateCode": "20",
	}, nil)
	if st != 201 {
		t.Fatalf("supplier: %d %s", st, b)
	}
	sup := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/customers", map[string]any{
		"code": "XCUST", "name": "Synthetic customer", "stateCode": "20",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Palamu", "postalCode": "822101"}, "creditDays": 30,
	}, nil)
	if st != 201 {
		t.Fatalf("customer: %d %s", st, b)
	}
	cust := idOf(b)
	today := time.Now().Format("2006-01-02")
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")

	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/bills", map[string]any{
		"branchId": from, "supplierId": sup, "supplierInvoiceNo": "XSI1", "supplierInvoiceDate": yesterday,
		"billDate": yesterday, "dueDate": yesterday, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "hsn": "7306", "unit": "NOS", "quantity": "4", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
	}, nil)
	if st != 201 {
		t.Fatalf("bill: %d %s", st, b)
	}
	bill := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/purchase/bills/"+bill+"/approve", map[string]any{"version": versionOf(base + "/purchase/bills/" + bill)}, nil)
	if st != 200 {
		t.Fatalf("bill approve: %d %s", st, b)
	}

	move := func() string {
		t.Helper()
		st, b := call(t, cl, ts.URL, "POST", base+"/inventory/transfers", map[string]any{
			"branchId": from, "toBranchId": dest, "date": yesterday,
			"lines": []map[string]any{{"itemId": item, "quantity": "2", "rate": "60"}},
		}, nil)
		if st != 201 {
			t.Fatalf("transfer: %d %s", st, b)
		}
		id := idOf(b)
		st, b = call(t, cl, ts.URL, "POST", base+"/inventory/transfers/"+id+"/approve", map[string]any{"version": versionOf(base + "/inventory/transfers/" + id)}, nil)
		if st != 200 {
			t.Fatalf("transfer approve: %d %s", st, b)
		}
		st, b = call(t, cl, ts.URL, "POST", base+"/inventory/transfers/"+id+"/receive", map[string]any{
			"date": today, "version": versionOf(base + "/inventory/transfers/" + id),
		}, nil)
		if st != 200 {
			t.Fatalf("transfer receive: %d %s", st, b)
		}
		return id
	}

	kept := move()
	var destQty float64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(qty),0) FROM stock_moves WHERE branch_id = $1 AND item_id = $2`, dest, item).Scan(&destQty); err != nil || destQty != 2 {
		t.Fatalf("destination stock %v %v", destQty, err)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/transfers/"+kept+"/cancel", map[string]any{"reason": "Goods still at destination"}, nil)
	if st != 204 {
		t.Fatalf("cancel with goods still at destination: %d %s", st, b)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM stock_docs WHERE id = $1`, kept).Scan(&status); err != nil || status != "cancelled" {
		t.Fatalf("kept transfer status %s %v", status, err)
	}

	used := move()
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/invoices", map[string]any{
		"branchId": dest, "customerId": cust, "invoiceDate": today, "dueDate": today, "businessTypeId": typ.String(),
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic line", "hsn": "7306", "unit": "NOS", "quantity": "2", "rate": "100", "gstRate": "18"}},
	}, nil)
	if st != 201 {
		t.Fatalf("dest sale: %d %s", st, b)
	}
	sale := idOf(b)
	st, b = call(t, cl, ts.URL, "POST", base+"/sales/invoices/"+sale+"/approve", map[string]any{"version": versionOf(base + "/sales/invoices/" + sale)}, nil)
	if st != 200 {
		t.Fatalf("dest sale approve: %d %s", st, b)
	}
	var beforeMoves int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id = $1`, used).Scan(&beforeMoves); err != nil {
		t.Fatal(err)
	}
	st, b = call(t, cl, ts.URL, "POST", base+"/inventory/transfers/"+used+"/cancel", map[string]any{"reason": "Goods already sold"}, nil)
	if st != 409 || errCode(b) != "short_stock" {
		t.Fatalf("cancel after destination sale: %d %s", st, b)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM stock_docs WHERE id = $1`, used).Scan(&status); err != nil || status != "posted" {
		t.Fatalf("used transfer status %s %v", status, err)
	}
	var afterMoves int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id = $1`, used).Scan(&afterMoves); err != nil || afterMoves != beforeMoves {
		t.Fatalf("refused cancel changed stock moves %d/%d %v", beforeMoves, afterMoves, err)
	}
}
