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
	"spjerp/internal/codes"
	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

// TestF42TransferNumberDesign proves the approved 4+2+4+6 shape.
// There is no cut-over date. A four-character branch issues the 16-character format from the start.
func TestF42TransferNumberDesign(t *testing.T) {
	if !codes.VoucherCutoverActive() || codes.CutoverDate != "" {
		t.Fatal("the 16-character format is not the issue format from the start")
	}
	fyNow := tax.FiscalYear(time.Now().In(time.FixedZone("IST", 5*3600+1800)), 4)
	design := "MH04TI" + fyNow + "000001"
	if len(design) != 16 {
		t.Fatalf("design TI width %q", design)
	}
	got, err := codes.FormatVoucher("MH04", "TI", fyNow, 1)
	if err != nil || got != design {
		t.Fatalf("TI design sample: %q %v", got, err)
	}
	wide, err := codes.FormatVoucher("MH04", "ST", fyNow, 999999)
	if err != nil || wide != "MH04ST"+fyNow+"999999" || len(wide) != 16 {
		t.Fatalf("six-digit serial: %q %v", wide, err)
	}
	if _, err := codes.FormatVoucher("MH04", "ST", fyNow, 1000000); err == nil {
		t.Fatal("serial overflow was formatted")
	}
	nextYear, err := codes.FormatVoucher("MH04", "ST", "2728", 1)
	thisYear, err2 := codes.FormatVoucher("MH04", "ST", "2627", 1)
	if err != nil || err2 != nil || nextYear == thisYear || nextYear[6:10] != "2728" {
		t.Fatalf("year change %q %q %v %v", thisYear, nextYear, err, err2)
	}
	seen := map[string]bool{design: true}
	for _, typ := range []string{"ST", "SR"} {
		for _, serial := range []int{1, 9999, 10000, 999999} {
			got, err := codes.FormatVoucher("MH04", typ, fyNow, serial)
			if err != nil || len(got) != 16 || seen[got] {
				t.Fatalf("collision or width %s %d: %q %v", typ, serial, got, err)
			}
			again, err := codes.FormatVoucher("MH04", typ, fyNow, serial)
			if err != nil || again != got {
				t.Fatalf("retry changed %q", got)
			}
			seen[got] = true
		}
	}
	if _, err := codes.FormatVoucher("MH3", "ST", fyNow, 1); err == nil {
		t.Fatal("a legacy three-character branch was accepted by the future format")
	}

	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "b07_f42_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F42 transfer numbers"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F42G', 'F42 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, cat)
	insertCompany(t, pool, co, g, "F42C", "F42 company", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	branch := func(code, state, city, pin, gst string) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		addr := fmt.Sprintf(`{"line1":"1 Synthetic Road","city":%q,"state":%q,"postalCode":%q}`, city, state, pin)
		run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, $4, $4, 'branch', $5::jsonb, $6)`,
			id, co, loc, code, addr, gst)
		run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, co, typ)
		return id
	}
	var legacy uuid.UUID
	withLegacyCodes(t, pool, func() { legacy = branch("MH3", "Maharashtra", "Thane", "400001", testGSTIN("27", 2)) })
	from := branch("MH04", "Maharashtra", "Mumbai", "400001", testGSTIN("27", 3))
	toSame := branch("MH05", "Maharashtra", "Pune", "411001", testGSTIN("27", 4))
	toOther := branch("BR10", "Bihar", "Patna", "800001", testGSTIN("10", 5))

	const password = "Synthetic-F42-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f42@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f42-transfer-test-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.f42@example.invalid", "password": password}, nil); st != 200 {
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
			v = fmt.Sprint(int(f))
		}
		if v == "" {
			t.Fatalf("missing %s in %s", key, b)
		}
		return v
	}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{
		"code": "F42ITEM", "name": "Synthetic item", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "0", "reorderLevel": "0",
	}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{
		"code": "F42SUP", "name": "Synthetic supplier", "stateCode": "27",
	}), "id")
	stock := func(br uuid.UUID, inv string) {
		t.Helper()
		id := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{
			"branchId": br.String(), "supplierId": sup, "supplierInvoiceNo": inv, "supplierInvoiceDate": today,
			"billDate": today, "dueDate": today,
			"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "20", "rate": "60", "gstRate": "0", "description": "Synthetic item"}},
		}), "id")
		must(http.StatusOK, "POST", base+"/purchase/bills/"+id+"/approve", map[string]any{"version": atoi(t, field(must(http.StatusOK, "GET", base+"/purchase/bills/"+id, nil), "version"))})
	}
	stock(from, "F42SI1")
	stock(legacy, "F42SI2")

	transfer := func(src, dst uuid.UUID) (string, string) {
		t.Helper()
		id := field(must(http.StatusCreated, "POST", base+"/inventory/transfers", map[string]any{
			"branchId": src.String(), "toBranchId": dst.String(), "date": today,
			"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "60"}},
		}), "id")
		must(http.StatusOK, "POST", base+"/inventory/transfers/"+id+"/approve", map[string]any{"version": atoi(t, field(must(http.StatusOK, "GET", base+"/inventory/transfers/"+id, nil), "version"))})
		return id, field(must(http.StatusOK, "GET", base+"/inventory/transfers/"+id, nil), "number")
	}

	id1, n1 := transfer(from, toSame)
	id2, n2 := transfer(from, toOther)
	issueDay := time.Now().In(time.FixedZone("IST", 5*3600+1800))
	if codes.UsesVoucherFormat(issueDay, "MH04") {
		if n1 != "MH04ST"+fyNow+"000001" && !strings.HasPrefix(n1, "MH04ST"+fyNow) {
			t.Fatalf("live same-state transfer issued %q, want the 16-character series", n1)
		}
		if !strings.HasPrefix(n2, "MH04TI"+fyNow) || n2 == n1 || len(n2) != 16 {
			t.Fatalf("live inter-state transfer issued %q", n2)
		}
	} else {
		if !strings.HasPrefix(n1, "MH04/ST/") || strings.Contains(n1, "MH04ST") {
			t.Fatalf("live same-state transfer issued %q, want the current series", n1)
		}
		if !strings.HasPrefix(n2, "MH04/TI/") || n2 == n1 {
			t.Fatalf("live inter-state transfer issued %q", n2)
		}
		if n1 == design || n2 == design || len(n1) == 16 && !strings.Contains(n1, "/") {
			t.Fatal("live approval issued the future 16-character format before the cut-over date")
		}
	}
	st, body := call(t, cl, ts.URL, "POST", base+"/inventory/transfers/"+id1+"/approve", map[string]any{"version": 2}, nil)
	if st < 400 {
		t.Fatalf("repeated approval: %d %s", st, body)
	}
	if field(must(http.StatusOK, "GET", base+"/inventory/transfers/"+id1, nil), "number") != n1 {
		t.Fatal("repeated approval changed the number")
	}
	must(http.StatusNoContent, "POST", base+"/inventory/transfers/"+id2+"/cancel", map[string]any{"reason": "Synthetic cancel"})
	if field(must(http.StatusOK, "GET", base+"/inventory/transfers/"+id2, nil), "number") != n2 {
		t.Fatal("cancellation renumbered the transfer")
	}
	_, n3 := transfer(legacy, toOther)
	if !strings.HasPrefix(n3, "MH3/TI/") {
		t.Fatalf("legacy branch left its existing series: %q", n3)
	}
	if strings.Contains(n3, "MH3TI") {
		t.Fatal("legacy branch issued the future format")
	}
}
