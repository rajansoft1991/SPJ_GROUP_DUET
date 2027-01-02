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

func TestItemKeepsAlternateUnitSupplyAndExpense(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "item_fields_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "") + "_test"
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "item fields"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'IFLD', 'Item field group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'inventory')`, cat)
	insertCompany(t, pool, co, g, "IFLC", "Item field company", typ)
	run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory')`, co)
	expense := uuid.New()
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $2, '5299', 'Synthetic expense', 'indirect_expenses', 'expense')`, expense, co)

	hash, err := auth.HashPassword("Synthetic-Item-Fields-1")
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.itemfields@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "item-fields-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.itemfields@example.invalid", "password": "Synthetic-Item-Fields-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := "/c/" + co.String()
	st, body := call(t, cl, ts.URL, "POST", base+"/inventory/items", map[string]any{
		"code": "IF01", "name": "Synthetic bag", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"altUnit": "BAG", "altFactor": "10", "salePrice": "100", "purchasePrice": "60",
		"gstRate": "18", "gstSupply": "taxable", "expenseAccountId": expense.String(), "reorderLevel": "0",
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("create: %d %s", st, body)
	}
	var created struct{ ID string }
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]any {
		t.Helper()
		st, body := call(t, cl, ts.URL, "GET", base+"/inventory/items?q=IF01&status=all", nil, nil)
		if st != 200 {
			t.Fatalf("list: %d %s", st, body)
		}
		var page struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
		for _, doc := range page.Items {
			if doc["id"] == created.ID {
				return doc
			}
		}
		t.Fatalf("item missing from list: %s", body)
		return nil
	}
	kept := func(doc map[string]any) {
		t.Helper()
		if doc["altUnit"] != "BAG" || doc["altFactor"] != "10" || doc["gstSupply"] != "taxable" || doc["expenseAccountId"] != expense.String() {
			t.Fatalf("fields not kept: %v", doc)
		}
	}
	kept(read())
	st, body = call(t, cl, ts.URL, "PUT", base+"/inventory/items/"+created.ID, map[string]any{
		"name": "Synthetic bag renamed", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}, nil)
	if st != http.StatusNoContent && st != http.StatusOK {
		t.Fatalf("partial edit: %d %s", st, body)
	}
	doc := read()
	if doc["name"] != "Synthetic bag renamed" {
		t.Fatalf("rename lost: %v", doc)
	}
	kept(doc)
}
