package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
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
	"spjerp/internal/testdb"
)

// TestD3TransferNumbers is the B04 evidence for open decision D3 (docs/handoffs/B04.md): an
// inter-state stock transfer is numbered BRANCH/TI/FY/NNNN, and the e-way bill portal takes a
// document number of at most 16 characters. On a fresh disposable database with synthetic data
// and the local sandbox provider only (no portal is called), it shows:
//   - a legacy three-character branch (a row made before CODE-LOCK-01, as an upgraded database
//     keeps it) gets a 16-character number and its e-way bill, and the number accepted on the
//     e-way bill is exactly the transfer's number;
//   - a four-character branch gets a 17-character number, and the e-way bill is refused with the
//     known cause (422 validation on "number", the 16-character rule) before any portal call;
//     nothing is written for it, and the transfer and its counter stay as they are;
//   - the legacy branch also reaches 17 characters when its counter passes 9999.
//
// Numbering is not changed in B04: no truncation and no renumbering.
func TestD3TransferNumbers(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "d3_transfer_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "D3 transfer numbers"}); err != nil {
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
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYND', 'Synthetic D3 group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GOODS_TRADER', 'Goods trader')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'purchase', 'inventory', 'finance')`, cat)
	insertCompany(t, pool, co, g, "COMD", "Synthetic Movers", typ)
	run(`UPDATE companies SET tax_id = $2 WHERE id = $1`, co, testGSTIN("27", 1))
	branch := func(code, state, city, pin, gst string) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		addr := fmt.Sprintf(`{"line1": "1 Synthetic Road", "city": %q, "state": %q, "postalCode": %q}`, city, state, pin)
		run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address, gstin) VALUES ($1, $2, $3, $4, $4, 'branch', $5::jsonb, $6)`,
			id, co, loc, code, addr, gst)
		run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, co, typ)
		return id
	}
	// MH3 is made the way an older release made it: a three-character code, kept by the upgrade.
	var mh3 uuid.UUID
	withLegacyCodes(t, pool, func() { mh3 = branch("MH3", "Maharashtra", "Thane", "400001", testGSTIN("27", 2)) })
	mh4 := branch("MH04", "Maharashtra", "Mumbai", "400001", testGSTIN("27", 3))
	bih := branch("BR10", "Bihar", "Patna", "800001", testGSTIN("10", 4))
	if got := count(`SELECT length(code) FROM branches WHERE id = $1`, mh3); got != 3 {
		t.Fatalf("legacy branch code length %d", got)
	}

	const password = "Synthetic-D3-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.d3@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "d3-transfer-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false // admin two-step sign-in (on by default since B05 F25) is covered by f25_signin_db_test.go
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.d3@example.invalid", "password": password}, nil); st != 200 {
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
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		v, _ := m[key].(string)
		if f, ok := m[key].(float64); ok {
			v = fmt.Sprint(f)
		}
		return v
	}
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	must(http.StatusNoContent, "PUT", base+"/admin/company/ewaybill", map[string]any{"enabled": true, "threshold": "50000", "mode": "sandbox"})
	item := field(must(http.StatusCreated, "POST", base+"/inventory/items", map[string]any{"code": "D3ITEM", "name": "Synthetic freezer", "kind": "goods",
		"hsn": "8418", "unit": "NOS", "salePrice": "30000", "purchasePrice": "20000", "gstRate": "18", "reorderLevel": "0"}), "id")
	sup := field(must(http.StatusCreated, "POST", base+"/purchase/suppliers", map[string]any{"code": "D3SUP", "name": "Synthetic supplier", "stateCode": "27",
		"gstin": testGSTIN("27", 5), "address": map[string]string{"line1": "2 Synthetic Road", "city": "Thane", "postalCode": "400001"}, "creditDays": 30}), "id")
	approve := func(path string) {
		t.Helper()
		v := field(must(http.StatusOK, "GET", path, nil), "version")
		if v == "" {
			v = "1"
		}
		var n int
		fmt.Sscan(v, &n)
		must(http.StatusOK, "POST", path+"/approve", map[string]any{"version": n})
	}
	for i, br := range []uuid.UUID{mh3, mh4} {
		bill := field(must(http.StatusCreated, "POST", base+"/purchase/bills", map[string]any{"branchId": br.String(), "supplierId": sup,
			"supplierInvoiceNo": fmt.Sprintf("D3SI%d", i), "supplierInvoiceDate": today, "billDate": today, "dueDate": today,
			"lines": []map[string]any{{"itemId": item, "hsn": "8418", "unit": "NOS", "quantity": "20", "rate": "20000", "gstRate": "18", "description": "Synthetic freezer"}}}), "id")
		approve(base + "/purchase/bills/" + bill)
	}
	transfer := func(from uuid.UUID) (string, string) {
		t.Helper()
		id := field(must(http.StatusCreated, "POST", base+"/inventory/transfers", map[string]any{"branchId": from.String(), "toBranchId": bih.String(),
			"date": today, "lines": []map[string]any{{"itemId": item, "quantity": "3", "rate": "20000"}}}), "id")
		approve(base + "/inventory/transfers/" + id)
		return id, field(must(http.StatusOK, "GET", base+"/inventory/transfers/"+id, nil), "number")
	}
	ewb := map[string]any{"transMode": "1", "distanceKm": 1700, "vehicleNo": "MH12AB1234", "vehicleType": "R"}
	shape := regexp.MustCompile(`^[A-Z0-9]+/TI/[0-9]+/[0-9]{4,}$`)
	// known reports whether a refusal is the known D3 cause, and fails the test on anything else.
	known := func(t *testing.T, number string, st int, b []byte) {
		t.Helper()
		var e struct {
			Error struct {
				Code   string            `json:"code"`
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if st != http.StatusUnprocessableEntity || e.Error.Code != "validation" || !strings.Contains(e.Error.Fields["number"], "up to 16") {
			t.Fatalf("UNEXPECTED: transfer %s (%d characters): %d %s, want the known 422 validation on number (16-character rule)", number, len(number), st, b)
		}
	}
	state := func(id string) string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT concat_ws('|', (SELECT count(*) FROM ewaybills WHERE doc_id = $1),
			(SELECT doc_no || ':' || status || ':' || version FROM stock_docs WHERE id = $1),
			(SELECT string_agg(branch_id::text || doc_type || fiscal_year || ':' || next_no, ',' ORDER BY branch_id, doc_type) FROM number_series WHERE company_id = $2))`, id, co).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	t.Run("legacy three-character branch: 16 characters, e-way bill made, same number on both", func(t *testing.T) {
		id, number := transfer(mh3)
		if len(number) != 16 || !shape.MatchString(number) || !strings.HasPrefix(number, "MH3/TI/") {
			t.Fatalf("legacy transfer number %q (%d characters)", number, len(number))
		}
		must(http.StatusOK, "POST", base+"/sales/ewaybills/transfer/"+id+"/generate", ewb)
		var docNo, ewbNo, payloadNo, status string
		if err := pool.QueryRow(ctx, `SELECT doc_no, coalesce(ewb_no, ''), payload->>'docNo', status FROM ewaybills WHERE doc_id = $1`, id).Scan(&docNo, &ewbNo, &payloadNo, &status); err != nil {
			t.Fatal(err)
		}
		if status != "generated" || len(ewbNo) != 12 || docNo != number || payloadNo != number {
			t.Fatalf("e-way bill: status %s, ewb %q, doc %q, payload doc %q, want generated, 12 digits and %q on both", status, ewbNo, docNo, payloadNo, number)
		}
		t.Logf("legacy  | %s (%d) | e-way bill %s, document number on the e-way bill %s", number, len(number), ewbNo, payloadNo)
	})

	t.Run("four-character branch: 17 characters, refused for the known cause, nothing written", func(t *testing.T) {
		id, number := transfer(mh4)
		issueDay, _ := time.Parse("2006-01-02", today)
		if codes.UsesVoucherFormat(issueDay, "MH04") {
			if len(number) != 16 || !strings.HasPrefix(number, "MH04TI") {
				t.Fatalf("four-character transfer number %q (%d characters), want the 16-character format", number, len(number))
			}
			must(http.StatusOK, "POST", base+"/sales/ewaybills/transfer/"+id+"/generate", ewb)
			return
		}
		if len(number) != 17 || !shape.MatchString(number) || !strings.HasPrefix(number, "MH04/TI/") {
			t.Fatalf("four-character transfer number %q (%d characters)", number, len(number))
		}
		before := state(id)
		st, b := call(t, cl, ts.URL, "POST", base+"/sales/ewaybills/transfer/"+id+"/generate", ewb, nil)
		known(t, number, st, b)
		if state(id) != before || count(`SELECT count(*) FROM ewaybills WHERE doc_id = $1`, id) != 0 {
			t.Fatal("the refused e-way bill wrote a row or changed the transfer or a counter")
		}
		t.Logf("4-char  | %s (%d) | %d validation: %s", number, len(number), st, b)
	})

	t.Run("legacy branch after its counter passes 9999: 17 characters, refused for the same cause", func(t *testing.T) {
		// A synthetic counter set just below the rollover, on this disposable database only.
		run(`UPDATE number_series SET next_no = 9999 WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'inventory.stock_transfer_invoice'`, co, mh3)
		if count(`SELECT count(*) FROM number_series WHERE company_id = $1 AND branch_id = $2 AND next_no = 9999`, co, mh3) != 1 {
			t.Fatalf("no transfer-invoice counter at MH3: %v", count(`SELECT count(*) FROM number_series WHERE branch_id = $1`, mh3))
		}
		id, number := transfer(mh3)
		if len(number) != 16 {
			t.Fatalf("transfer 9999: %q", number)
		}
		must(http.StatusOK, "POST", base+"/sales/ewaybills/transfer/"+id+"/generate", ewb)
		id, number = transfer(mh3)
		if len(number) != 17 || !strings.HasSuffix(number, "/10000") {
			t.Fatalf("transfer 10000: %q (%d characters)", number, len(number))
		}
		st, b := call(t, cl, ts.URL, "POST", base+"/sales/ewaybills/transfer/"+id+"/generate", ewb, nil)
		known(t, number, st, b)
		t.Logf("rollover| %s (%d) | %d validation", number, len(number), st)
	})
}

// testGSTIN builds a synthetic GSTIN for a state with a valid check character.
func testGSTIN(state string, n int) string {
	const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	body := fmt.Sprintf("%sAAAPD%04dQ1Z", state, n%10000)
	sum := 0
	for i, c := range body {
		v := strings.IndexRune(chars, c)
		f := 1
		if i%2 == 1 {
			f = 2
		}
		p := v * f
		sum += p/36 + p%36
	}
	return body + string(chars[(36-sum%36)%36])
}
