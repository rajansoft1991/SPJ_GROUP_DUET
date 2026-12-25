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
	"sync"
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

// TestF43POSNumbersLive issues counter sales on 4, 5 and longer retained branch codes,
// refuses the serial after 999999 on a four-character branch, bills from two tills, and retries one sale.
// Invoice, print and list references stay the issued number.
func TestF43POSNumbersLive(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "b07_f43_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F43 POS numbers"}); err != nil {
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
	text := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}

	g, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F43G', 'F43 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance', 'pos')`, cat)
	insertCompany(t, pool, co, g, "F43C", "F43 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	branch := func(code string, n int) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, $4, $4, 'branch', '{"line1":"1 Synthetic Road","city":"Mumbai","state":"Maharashtra","postalCode":"400001"}'::jsonb, $5)`,
			id, co, loc, code, testGSTIN("27", n))
		run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, co, typ)
		return id
	}
	four := branch("MH04", 2)
	var five, longer uuid.UUID
	withLegacyCodes(t, pool, func() {
		five = branch("MH042", 3)
		longer = branch("MH0421", 4)
	})

	const password = "Synthetic-F43-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'till.a.f43@example.invalid', 'Till A', $2, true)`, uuid.New(), hash)
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'till.b.f43@example.invalid', 'Till B', $2, true)`, uuid.New(), hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f43-pos-test-secret-0123456789abcdef")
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
	login := func(email string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": password}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, b)
		}
		return cl
	}
	tillA := login("till.a.f43@example.invalid")
	tillB := login("till.b.f43@example.invalid")
	base := "/c/" + co.String()
	must := func(cl *http.Client, want int, method, path string, body any) []byte {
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
		if nested, ok := m["sale"].(map[string]any); ok {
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
	item := field(must(tillA, http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "F43ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "0", "reorderLevel": "0",
	}), "id")
	sup := field(must(tillA, http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "F43SUP", "name": "Synthetic supplier", "stateCode": "27",
	}), "id")
	stock := func(br uuid.UUID, inv string) {
		t.Helper()
		id := field(must(tillA, http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
			"branchId": br.String(), "supplierId": sup, "supplierInvoiceNo": inv, "supplierInvoiceDate": today,
			"billDate": today, "dueDate": today,
			"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "20", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
		}), "id")
		ver := field(must(tillA, http.StatusOK, "GET", base+"/purchase/bills/"+id, nil), "version")
		must(tillA, http.StatusOK, "POST", base+"/purchase/bills/"+id+"/approve", map[string]any{"version": atoi(t, ver)})
	}
	stock(four, "F43SI1")
	stock(five, "F43SI2")
	stock(longer, "F43SI3")

	open := func(cl *http.Client, br uuid.UUID) string {
		t.Helper()
		return field(must(cl, http.StatusCreated, "POST", base+"/pos/sessions", map[string]any{"branchId": br.String(), "openingCash": "100"}), "id")
	}
	sell := func(cl *http.Client, ses, key string) (string, string) {
		t.Helper()
		b := must(cl, http.StatusCreated, "POST", base+"/pos/sales", map[string]any{
			"idempotencyKey": key, "sessionId": ses,
			"lines": []map[string]string{{"itemId": item, "qty": "1", "price": "100"}},
			"cash":  "100.00", "tendered": "100.00",
		})
		return field(b, "id"), field(b, "number")
	}
	match := func(cl *http.Client, id, number string) {
		t.Helper()
		got := field(must(cl, http.StatusOK, "GET", base+"/pos/sales/"+id, nil), "number")
		if got != number {
			t.Fatalf("invoice %s, issued %s", got, number)
		}
		must(cl, http.StatusOK, "POST", base+"/pos/sales/"+id+"/print", nil)
		if field(must(cl, http.StatusOK, "GET", base+"/pos/sales/"+id, nil), "number") != number {
			t.Fatal("print changed the invoice number")
		}
		if text(`SELECT details->>'number' FROM audit_log WHERE action = 'pos.sale_printed' AND entity_id = $1 ORDER BY id DESC LIMIT 1`, id) != number {
			t.Fatal("print audit number does not match the invoice")
		}
		var list struct {
			Sales []struct {
				ID     string `json:"id"`
				Number string `json:"number"`
			} `json:"sales"`
		}
		if err := json.Unmarshal(must(cl, http.StatusOK, "GET", base+"/pos/sales?q="+url.QueryEscape(number), nil), &list); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, s := range list.Sales {
			if s.ID == id && s.Number == number {
				found = true
			}
		}
		if !found {
			t.Fatalf("list/export reference missing %s", number)
		}
	}

	ses4 := open(tillA, four)
	id4, n4 := sell(tillA, ses4, uuid.NewString())
	if !strings.HasPrefix(n4, "MH04PS") || len(n4) != 16 {
		t.Fatalf("four-character POS number %q (%d)", n4, len(n4))
	}
	match(tillA, id4, n4)

	ses5 := open(tillA, five)
	id5, n5 := sell(tillA, ses5, uuid.NewString())
	if !strings.HasPrefix(n5, "MH042/C") || len(n5) != 17 {
		t.Fatalf("five-character POS number %q (%d)", n5, len(n5))
	}
	match(tillA, id5, n5)

	ses6 := open(tillA, longer)
	id6, n6 := sell(tillA, ses6, uuid.NewString())
	if !strings.HasPrefix(n6, "MH0421/C") || len(n6) != 18 {
		t.Fatalf("longer POS number %q (%d)", n6, len(n6))
	}
	match(tillA, id6, n6)

	sesB := open(tillB, four)
	var wg sync.WaitGroup
	got := make([]string, 2)
	ids := make([]string, 2)
	errs := make([]error, 2)
	saleOnce := func(i int, cl *http.Client, ses string) {
		defer wg.Done()
		st, b := call(t, cl, ts.URL, "POST", base+"/pos/sales", map[string]any{
			"idempotencyKey": uuid.NewString(), "sessionId": ses,
			"lines": []map[string]string{{"itemId": item, "qty": "1", "price": "100"}},
			"cash":  "100.00", "tendered": "100.00",
		}, nil)
		if st != http.StatusCreated {
			errs[i] = fmt.Errorf("till %d: %d %s", i, st, b)
			return
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		ids[i], _ = m["id"].(string)
		got[i], _ = m["number"].(string)
	}
	wg.Add(2)
	go saleOnce(0, tillA, ses4)
	go saleOnce(1, tillB, sesB)
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("two tills: %v %v", errs[0], errs[1])
	}
	if got[0] == "" || got[0] == got[1] {
		t.Fatalf("two tills issued %q and %q", got[0], got[1])
	}
	match(tillA, ids[0], got[0])
	match(tillB, ids[1], got[1])

	key := uuid.NewString()
	idR, nR := sell(tillA, ses4, key)
	st, again := call(t, tillA, ts.URL, "POST", base+"/pos/sales", map[string]any{
		"idempotencyKey": key, "sessionId": ses4,
		"lines": []map[string]string{{"itemId": item, "qty": "1", "price": "100"}},
		"cash":  "100.00", "tendered": "100.00",
	}, nil)
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("retry: %d %s", st, again)
	}
	if field(again, "id") != idR || field(again, "number") != nR {
		t.Fatalf("retry issued another sale: %s", again)
	}
	if text(`SELECT sale_no FROM pos_sales WHERE id = $1`, id5) != n5 || text(`SELECT sale_no FROM pos_sales WHERE id = $1`, id6) != n6 {
		t.Fatal("later sales rewrote historical overlength numbers")
	}

	fy := text(`SELECT fiscal_year FROM number_series WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'pos.sale'`, co, four)
	run(`UPDATE number_series SET next_no = 999999 WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'pos.sale' AND fiscal_year = $3`, co, four, fy)
	_, last := sell(tillA, ses4, uuid.NewString())
	if last != "MH04PS"+fy+"999999" {
		t.Fatalf("last six-digit serial %q", last)
	}
	st, over := call(t, tillA, ts.URL, "POST", base+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses4,
		"lines": []map[string]string{{"itemId": item, "qty": "1", "price": "100"}},
		"cash":  "100.00", "tendered": "100.00",
	}, nil)
	if st < 400 {
		t.Fatalf("serial 1000000 was issued: %d %s", st, over)
	}
	if text(`SELECT sale_no FROM pos_sales WHERE id = $1`, id4) != n4 {
		t.Fatal("a later refusal rewrote an earlier POS number")
	}
}
