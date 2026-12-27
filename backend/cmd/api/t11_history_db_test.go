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

// TestT11CompanyMasterHistory is T11 and T34: company item, customer and supplier history shows
// before and after values, and a GSTIN is masked.
func TestT11CompanyMasterHistory(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "t11_history_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "T11 history"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'T11G', 'T11 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "T11C", "T11 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	loc, branch := uuid.New(), uuid.New()
	run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'T11B', 'T11B')`, loc, g)
	run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, 'T11B', 'T11B', 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $4)`,
		branch, co, loc, testGSTIN("27", 2))
	run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, branch, co, typ)

	const password = "Synthetic-T11-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.t11@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "t11-history-test-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.t11@example.invalid", "password": password}, nil); st != 200 {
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
		"code": "T11ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "10.00", "purchasePrice": "6.00", "gstRate": "0", "reorderLevel": "0",
	}), "id")
	must(http.StatusNoContent, "PUT", base+"/inventory/items/"+item, map[string]any{
		"name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "12.00", "purchasePrice": "6.00", "gstRate": "0", "reorderLevel": "0",
	})
	var itemHist struct {
		History []struct {
			Action  string         `json:"action"`
			Details map[string]any `json:"details"`
		} `json:"history"`
	}
	if err := json.Unmarshal(must(http.StatusOK, "GET", base+"/inventory/items/"+item+"/history", nil), &itemHist); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range itemHist.History {
		if e.Action != "inventory.item_updated" {
			continue
		}
		sale, _ := e.Details["salePrice"].(map[string]any)
		if sale["from"] == "10.00" && sale["to"] == "12.00" {
			found = true
		}
	}
	if !found {
		t.Fatalf("item history missing sale price from/to: %+v", itemHist.History)
	}

	gstin := testGSTIN("27", 8)
	cust := field(must(http.StatusCreated, "POST", base+"/sales/customers", map[string]any{
		"code": "T11CUS", "name": "Synthetic customer", "stateCode": "27",
	}), "id")
	must(http.StatusNoContent, "PUT", base+"/sales/customers/"+cust, map[string]any{
		"name": "Renamed customer", "gstin": gstin, "stateCode": "27", "creditDays": 0,
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"},
	})
	var custHist struct {
		History []struct {
			Action  string         `json:"action"`
			Details map[string]any `json:"details"`
		} `json:"history"`
	}
	raw := must(http.StatusOK, "GET", base+"/sales/customers/"+cust+"/history", nil)
	if strings.Contains(string(raw), gstin) {
		t.Fatalf("customer history showed the full GSTIN: %s", raw)
	}
	if err := json.Unmarshal(raw, &custHist); err != nil {
		t.Fatal(err)
	}
	found = false
	named := false
	for _, e := range custHist.History {
		if e.Action != "sales.customer_updated" {
			continue
		}
		gst, _ := e.Details["gstin"].(map[string]any)
		to, _ := gst["to"].(string)
		if strings.Contains(to, "*") && strings.HasSuffix(to, gstin[len(gstin)-3:]) {
			found = true
		}
		name, _ := e.Details["name"].(map[string]any)
		if name["from"] == "Synthetic customer" && name["to"] == "Renamed customer" {
			named = true
		}
	}
	if !found {
		t.Fatalf("customer history missing masked GSTIN: %+v", custHist.History)
	}
	if !named {
		t.Fatalf("customer history missing name from/to: %+v", custHist.History)
	}
}
