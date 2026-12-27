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

// TestT36HorizontalImportRejectsPartial is T36: a malformed horizontal file, a non-empty item
// row without a document key, and a non-empty line past the supported limit each reject the
// whole Sales Invoice and Purchase Bill import. Preview and commit save nothing.
func TestT36HorizontalImportRejectsPartial(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "t36_import_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "T36 horizontal import"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'T36G', 'T36 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "T36C", "T36 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, branch := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'T36B', 'T36B')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'T36B', 'T36B', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch, co, typ)

	const password = "Synthetic-T36-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.t36@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "t36-import-test-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.t36@example.invalid", "password": password}, nil); st != 200 {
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
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "T36ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "10.00", "purchasePrice": "6.00", "gstRate": "0", "reorderLevel": "0",
	})
	must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "T36SUP", "name": "Synthetic supplier", "stateCode": "27",
	})
	must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "T36CUS", "name": "Synthetic customer", "stateCode": "27",
	})

	count := func(table string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE company_id = $1", co).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	reject := func(path, csv string) {
		t.Helper()
		for _, commit := range []bool{false, true} {
			hdr := map[string]string{}
			if commit {
				hdr["Idempotency-Key"] = uuid.NewString()
			}
			st, raw := call(t, cl, ts.URL, "POST", base+path, map[string]any{"csv": csv, "commit": commit}, hdr)
			if st != http.StatusOK {
				t.Fatalf("%s commit=%v: %d %s", path, commit, st, raw)
			}
			var out struct {
				OK        bool `json:"ok"`
				Committed bool `json:"committed"`
				Errors    []struct {
					Message string `json:"message"`
				} `json:"errors"`
			}
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			if out.OK || out.Committed || len(out.Errors) == 0 {
				t.Fatalf("%s commit=%v accepted a bad file: %s", path, commit, raw)
			}
		}
	}

	invHead := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code 1,Description 1,HSN/SAC 1,Quantity 1,Unit 1,Rate 1,Discount % 1,GST % 1"
	invValid := invHead + "\nINV-1,T36B,T36CUS,," + today + ",,,,,T36ITEM,,,2,,10,,\n"
	invBefore := count("sales_invoices")
	st, raw := call(t, cl, ts.URL, "POST", base+"/sales/invoices/import", map[string]any{"csv": invValid, "commit": true}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != http.StatusOK || !strings.Contains(string(raw), `"committed":true`) {
		t.Fatalf("valid invoice import: %d %s", st, raw)
	}
	if count("sales_invoices") != invBefore+1 {
		t.Fatal("valid horizontal invoice was not saved")
	}
	invBefore = count("sales_invoices")
	reject("/sales/invoices/import", invValid+"INV-2,T36B,T36CUS,,"+today+",,,,,\"T36ITEM,,,1,,10,,\n")
	reject("/sales/invoices/import", invValid+",,,,,,,,,T36ITEM,,,1,,10,,\n")
	reject("/sales/invoices/import", invHead+",Item code 21,Description 21,HSN/SAC 21,Quantity 21,Unit 21,Rate 21,Discount % 21,GST % 21\nINV-3,T36B,T36CUS,,"+today+",,,,,T36ITEM,,,2,,10,,,T36ITEM,,,1,,10,,\n")
	if count("sales_invoices") != invBefore {
		t.Fatal("a rejected invoice import saved a draft")
	}

	billHead := "Bill key,Branch code,Supplier code,Supplier GSTIN,Supplier invoice no,Supplier invoice date,Bill date,Due date,Place of supply,Reverse charge,Reference,Notes,Item code 1,Description 1,HSN/SAC 1,Quantity 1,Unit 1,Rate 1,Discount % 1,GST % 1"
	billValid := billHead + "\nB-1,T36B,T36SUP,,SI-1," + today + ",,,,N,,,T36ITEM,,,2,,6,,\n"
	billBefore := count("purchase_bills")
	st, raw = call(t, cl, ts.URL, "POST", base+"/purchase/bills/import", map[string]any{"csv": billValid, "commit": true}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != http.StatusOK || !strings.Contains(string(raw), `"committed":true`) {
		t.Fatalf("valid bill import: %d %s", st, raw)
	}
	if count("purchase_bills") != billBefore+1 {
		t.Fatal("valid horizontal bill was not saved")
	}
	billBefore = count("purchase_bills")
	reject("/purchase/bills/import", billValid+"B-2,T36B,T36SUP,,SI-2,"+today+",,,,N,,,,\"T36ITEM,,,1,,6,,\n")
	reject("/purchase/bills/import", billValid+",,,,,,,,,,,,T36ITEM,,,1,,6,,\n")
	reject("/purchase/bills/import", billHead+",Item code 21,Description 21,HSN/SAC 21,Quantity 21,Unit 21,Rate 21,Discount % 21,GST % 21\nB-3,T36B,T36SUP,,SI-3,"+today+",,,,N,,,T36ITEM,,,2,,6,,,T36ITEM,,,1,,6,,\n")
	if count("purchase_bills") != billBefore {
		t.Fatal("a rejected bill import saved a draft")
	}
}
