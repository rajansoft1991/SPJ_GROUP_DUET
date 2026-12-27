package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// f24Fixture is a disposable database with synthetic data for the F24 access sweep
// (docs/F24_ACCESS_ENFORCEMENT.md). Two companies in one group, CA and CB, each have branches
// coded MAIN and SIDE (the same codes in two firms); CA also has a closed branch SHUT. Business
// documents at CA/SIDE and at CB carry markers (text and amounts) that a reader limited to
// CA/MAIN must never receive.
type f24Fixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	ts        *httptest.Server
	routes    []f24Route
	ca, cb    uuid.UUID
	caMain    uuid.UUID
	caSide    uuid.UUID
	caShut    uuid.UUID
	cbMain    uuid.UUID
	t1, t2    uuid.UUID
	t3        uuid.UUID // the code F24_RETAIL again, under another sub-category; no company has it
	narrowAPI uuid.UUID
	readAll   uuid.UUID
	writer    uuid.UUID
	group     uuid.UUID
	foreign   map[string]string // label -> id of a record the CA/MAIN reader must not see
	own       string            // the CA/MAIN invoice the reader may see
	itemA     string
	custA     string
	draft     string // a draft invoice at CA/SIDE
	accExp    string
	accBank   string
	password  string
}

type f24Route struct{ method, path string }

// Markers of records outside CA/MAIN. Amounts are rates or totals that appear only in them.
var f24Secret = []string{"F24MARKSIDE", "F24MARKCB", "F24MARKJV", "F24MARKBILL", "F24MARKEMP", "61937", "52846", "73519", "48271", "39157", "193084"}

// Marker of the CA/MAIN record the reader may see (the positive control).
const f24Own = "F24MAINOK"

func newF24Fixture(t *testing.T, mode string) *f24Fixture {
	t.Helper()
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Close(context.Background()) })
	name := "f24_access_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F24 access sweep"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &f24Fixture{t: t, ctx: ctx, pool: pool, foreign: map[string]string{}, password: "Synthetic-F24-Pass-1"}

	g, cat, sub := uuid.New(), uuid.New(), uuid.New()
	f.group = g
	f.t1, f.t2 = uuid.New(), uuid.New()
	f.run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNF', 'Synthetic F24 group')`, g)
	f.run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'F24_TRADE', 'Synthetic trade')`, cat, g)
	f.run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'F24_GOODS', 'Synthetic goods')`, sub, cat)
	f.run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $3, 'F24_RETAIL', 'Synthetic retail'), ($2, $3, 'F24_BULK', 'Synthetic bulk')`, f.t1, f.t2, sub)
	f.run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules`, cat)
	f.ca, f.cb = uuid.New(), uuid.New()
	insertCompany(t, pool, f.ca, g, "CAF4", "Synthetic Firm A", f.t1)
	f.run(`INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2)`, f.ca, f.t2)
	insertCompany(t, pool, f.cb, g, "CBF4", "Synthetic Firm B", f.t1)
	f.run(`UPDATE companies SET tax_id = '20AAAAA0000A1Z5' WHERE id IN ($1, $2)`, f.ca, f.cb)
	branch := func(co uuid.UUID, firm, code string, types ...uuid.UUID) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		f.run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $4)`, loc, g, firm+code[:3], firm+" "+code)
		f.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $5, 'branch',
			'{"line1": "1 Synthetic Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}')`, id, co, loc, code, firm+" "+code)
		for _, ty := range types {
			f.run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, co, ty)
		}
		return id
	}
	f.caMain = branch(f.ca, "A", "MAIN", f.t1)
	f.caSide = branch(f.ca, "A", "SIDE", f.t2)
	f.caShut = branch(f.ca, "A", "SHUT", f.t1)
	f.run(`UPDATE branches SET is_active = false WHERE id = $1`, f.caShut)
	f.cbMain = branch(f.cb, "B", "MAIN", f.t1)
	branch(f.cb, "B", "SIDE", f.t1)

	// A reader of every business screen: view, read, print and download (exports), no admin screens.
	f.readAll = uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'F24_READ_ALL', 'Synthetic reader')`, f.readAll, g)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, ra.resource_id, ra.action_id
		  FROM resource_actions ra JOIN resources r ON r.id = ra.resource_id JOIN modules m ON m.id = r.module_id
		  JOIN actions a ON a.id = ra.action_id
		 WHERE m.code <> 'admin' AND a.code IN ('VIEW', 'READ', 'PRINT', 'DOWNLOAD')`, f.readAll)
	f.writer = uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'F24_WRITE', 'Synthetic writer')`, f.writer, g)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		 WHERE (r.code = 'sales.invoice' AND a.code IN ('VIEW', 'READ', 'CREATE', 'EDIT', 'APPROVE', 'DELETE', 'PRINT'))
		    OR (r.code = 'finance.journal' AND a.code IN ('VIEW', 'READ', 'CREATE', 'APPROVE'))
		    OR (r.code IN ('sales.customer', 'inventory.item', 'finance.account') AND a.code IN ('VIEW', 'READ'))`, f.writer)
	hash, err := auth.HashPassword(f.password)
	if err != nil {
		t.Fatal(err)
	}
	f.run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f24@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	// A second super admin for step 9: the first one opens every export route in step 0, and each new
	// export route brings it nearer the export pause (20 exports in ten minutes, F27).
	f.run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'salaryadmin.f24@example.invalid', 'Synthetic salary admin', $2, true)`, uuid.New(), hash)
	f.user("mainreader", "branch_id", f.caMain, "", "")
	f.user("cbreader", "company_id", f.cb, "", "")
	f.user("expired", "company_id", f.ca, "2000-01-01", "yesterday")
	f.user("future", "company_id", f.ca, "tomorrow", "")
	f.user("closed", "branch_id", f.caShut, "", "")
	f.user("typeonly", "business_type_id", f.t2, "", "")
	// Type narrowing inside a stated place (F24, G1): a CA grant narrowed to F24_RETAIL reaches
	// CA/MAIN only; a CA/SIDE grant narrowed to F24_RETAIL reaches nothing (SIDE is F24_BULK).
	for key, at := range map[string][2]any{"narrow1": {"company_id", f.ca}, "narrowside1": {"branch_id", f.caSide}} {
		uid := f.user(key, at[0].(string), at[1].(uuid.UUID), "", "")
		f.run(`INSERT INTO role_assignment_types (assignment_id, business_type_id) SELECT id, $2 FROM role_assignments WHERE user_id = $1`, uid, f.t1)
	}
	f.narrowAPI = f.user("narrowapi", "company_id", f.ca, "2000-01-01", "yesterday")
	// The same type code under another sub-category: a different type that CA does not have.
	other := uuid.New()
	f.t3 = uuid.New()
	f.run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'F24_OTHER', 'Synthetic other goods')`, other, cat)
	f.run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'F24_RETAIL', 'Synthetic retail, other')`, f.t3, other)
	adminRole := uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'F24_CO_ADMIN', 'Synthetic company administrator')`, adminRole, g)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, ra.resource_id, ra.action_id FROM resource_actions ra`, adminRole)
	aid := f.user("coadmin", "company_id", f.ca, "", "")
	f.run(`UPDATE role_assignments SET role_id = $1 WHERE user_id = $2`, adminRole, aid)
	// Private fields: employees company-wide, salaries (payroll runs) only at CA/MAIN.
	hrRole, payRole := uuid.New(), uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $3, 'F24_HR_VIEW', 'Synthetic HR viewer'), ($2, $3, 'F24_PAY_VIEW', 'Synthetic payroll viewer')`, hrRole, payRole, g)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'hr.employee' AND a.code IN ('VIEW', 'READ', 'DOWNLOAD')`, hrRole)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'payroll.run' AND a.code IN ('VIEW', 'READ')`, payRole)
	hid := f.user("hronly", "company_id", f.ca, "", "")
	f.run(`UPDATE role_assignments SET role_id = $1 WHERE user_id = $2`, hrRole, hid)
	pid := f.user("hrpaymain", "company_id", f.ca, "", "")
	f.run(`UPDATE role_assignments SET role_id = $1 WHERE user_id = $2`, hrRole, pid)
	f.run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), pid, payRole, f.caMain)
	editRole, payEdit := uuid.New(), uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $3, 'F24_HR_EDIT', 'Synthetic HR editor'), ($2, $3, 'F24_PAY_EDIT', 'Synthetic payroll editor')`, editRole, payEdit, g)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'hr.employee' AND a.code IN ('VIEW', 'READ', 'EDIT', 'DOWNLOAD', 'CREATE', 'IMPORT')`, editRole)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'payroll.run' AND a.code IN ('VIEW', 'READ', 'EDIT')`, payEdit)
	eid := f.user("hreditmain", "company_id", f.ca, "", "")
	f.run(`UPDATE role_assignments SET role_id = $1 WHERE user_id = $2`, editRole, eid)
	f.run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), eid, payEdit, f.caMain)
	wid := f.user("mainwriter", "branch_id", f.caMain, "", "")
	f.run(`UPDATE role_assignments SET role_id = $1 WHERE user_id = $2`, f.writer, wid)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f24-access-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("OPERATIONAL_SCOPE", "off")
	t.Setenv("ACCESS_SCOPE", mode)
	t.Cleanup(func() { authz.SetAccessScope(false) })
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false // admin two-step sign-in (on by default since B05 F25) is covered by f25_signin_db_test.go
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	f.ts = httptest.NewServer(srv.router)
	t.Cleanup(f.ts.Close)
	if err := chi.Walk(srv.router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		f.routes = append(f.routes, f24Route{method, strings.TrimSuffix(strings.TrimPrefix(route, "/api/v1"), "/")})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Slice(f.routes, func(i, j int) bool {
		return f.routes[i].path+f.routes[i].method < f.routes[j].path+f.routes[j].method
	})
	f.seed()
	return f
}

func (f *f24Fixture) run(q string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, q, args...); err != nil {
		f.t.Fatalf("%v\n%s", err, q)
	}
}

// user adds a synthetic user with the reader role at one place. from and to are "" (open),
// "yesterday", "tomorrow" or a date.
func (f *f24Fixture) user(key, col string, at uuid.UUID, from, to string) uuid.UUID {
	f.t.Helper()
	day := func(s string) any {
		switch s {
		case "":
			return nil
		case "yesterday":
			return time.Now().AddDate(0, 0, -1).Format("2006-01-02")
		case "tomorrow":
			return time.Now().AddDate(0, 0, 1).Format("2006-01-02")
		}
		return s
	}
	hash, err := auth.HashPassword(f.password)
	if err != nil {
		f.t.Fatal(err)
	}
	id := uuid.New()
	f.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, id, key+".f24@example.invalid", "Synthetic "+key, hash)
	f.run(`INSERT INTO role_assignments (id, user_id, role_id, `+col+`, valid_from, valid_to)
		VALUES ($1, $2, $3, $4, COALESCE($5::date, current_date), $6::date)`, uuid.New(), id, f.readAll, at, day(from), day(to))
	return id
}

func (f *f24Fixture) login(key string) *http.Client {
	f.t.Helper()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(f.t, cl, f.ts.URL, "POST", "/auth/login", map[string]string{"email": key + ".f24@example.invalid", "password": f.password}, nil); st != 200 {
		f.t.Fatalf("login %s: %d %s", key, st, b)
	}
	return cl
}

func f24ID(b []byte) string {
	var x struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b, &x)
	return x.ID
}

// seed makes, as the super admin through the API, one approved invoice at CA/MAIN (allowed to
// the reader), one at CA/SIDE and one at CB/MAIN, and a journal at CA/SIDE.
func (f *f24Fixture) seed() {
	t := f.t
	admin := f.login("admin")
	today := time.Now().Format("2006-01-02")
	must := func(st int, b []byte, what string) string {
		t.Helper()
		if st != http.StatusCreated && st != http.StatusOK {
			t.Fatalf("seed %s: %d %s", what, st, b)
		}
		return f24ID(b)
	}
	masters := func(co uuid.UUID, tag string) (item, cust string) {
		base := "/c/" + co.String()
		st, b := call(t, admin, f.ts.URL, "POST", base+"/inventory/items", map[string]any{"code": "F24ITEM" + tag, "name": "Synthetic item " + tag, "kind": "goods",
			"hsn": "7306", "unit": "NOS", "salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0"}, nil)
		item = must(st, b, "item "+tag)
		st, b = call(t, admin, f.ts.URL, "POST", base+"/sales/customers", map[string]any{"code": "F24CUST" + tag, "name": "Synthetic customer " + tag, "stateCode": "20",
			"address": map[string]string{"line1": "1 Synthetic Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30}, nil)
		cust = must(st, b, "customer "+tag)
		return
	}
	invoice := func(co, br uuid.UUID, item, cust, mark, rate string) string {
		base := "/c/" + co.String()
		st, b := call(t, admin, f.ts.URL, "POST", base+"/sales/invoices", map[string]any{"branchId": br.String(), "customerId": cust,
			"invoiceDate": today, "dueDate": today, "reference": mark, "notes": mark,
			"lines": []map[string]any{{"itemId": item, "description": mark, "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": rate, "gstRate": "0"}}}, nil)
		id := must(st, b, "invoice "+mark)
		st, b = call(t, admin, f.ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"overrideNegativeStock": true, "negativeStockReason": "Synthetic fixture"}, nil)
		must(st, b, "approve "+mark)
		return id
	}
	itemA, custA := masters(f.ca, "A")
	f.itemA, f.custA = itemA, custA
	itemB, custB := masters(f.cb, "B")
	prod := uuid.New()
	f.run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_negative_stock, allow_loose_sale)
		VALUES ($1, $2, 'F24PROD', 'Synthetic product', 'goods', '7306', 18, 'NOS', 'approved', true, true)`, prod, f.group)
	f.run(`UPDATE items SET product_id = $1 WHERE id IN ($2, $3)`, prod, itemA, itemB)
	f.run(`UPDATE companies SET allow_negative_stock = true WHERE id IN ($1, $2)`, f.ca, f.cb)
	f.run(`UPDATE branches SET allow_negative_stock = true WHERE company_id IN ($1, $2)`, f.ca, f.cb)
	f.own = invoice(f.ca, f.caMain, itemA, custA, f24Own, "100")
	f.foreign["CA/SIDE invoice"] = invoice(f.ca, f.caSide, itemA, custA, "F24MARKSIDE", "61937")
	f.foreign["CB invoice"] = invoice(f.cb, f.cbMain, itemB, custB, "F24MARKCB", "52846")
	f.foreign["CB item"], f.foreign["CB customer"] = itemB, custB
	f.foreign["CA/SIDE branch"], f.foreign["CB branch"], f.foreign["CB company"] = f.caSide.String(), f.cbMain.String(), f.cb.String()

	base := "/c/" + f.ca.String()
	account := func(code, name, group string) string {
		st, b := call(t, admin, f.ts.URL, "POST", base+"/finance/accounts", map[string]any{"code": code, "name": name, "group": group}, nil)
		return must(st, b, "account "+code)
	}
	exp := account("F24EXP", "Synthetic expense", "indirect_expenses")
	bank := account("F24BNK", "Synthetic bank", "cash_bank")
	f.accExp, f.accBank = exp, bank
	// A legitimate account ID can contain a synthetic amount marker.
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO accounts (id,company_id,code,name,group_code,nature,created_by)
 SELECT 'bea61937-953b-4307-805b-141865a2f58c', company_id, 'UUID', 'Identifier control', group_code, nature, created_by
 FROM accounts WHERE id=$1`, bank); err != nil {
		t.Fatal(err)
	}
	st0, b0 := call(t, admin, f.ts.URL, "POST", base+"/sales/invoices", map[string]any{"branchId": f.caSide.String(), "customerId": custA,
		"invoiceDate": today, "dueDate": today, "reference": "F24MARKSIDE", "notes": "F24MARKSIDE",
		"lines": []map[string]any{{"itemId": itemA, "description": "F24MARKSIDE", "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": "61937", "gstRate": "0"}}}, nil)
	f.draft = must(st0, b0, "draft at CA/SIDE")
	f.foreign["CA/SIDE draft"] = f.draft
	st, b := call(t, admin, f.ts.URL, "POST", base+"/finance/journals", map[string]any{"branchId": f.caSide.String(), "date": today, "narration": "F24MARKJV",
		"lines": []map[string]any{{"accountId": exp, "debit": "73519"}, {"accountId": bank, "credit": "73519"}}}, nil)
	f.foreign["CA/SIDE journal"] = must(st, b, "journal")

	st, b = call(t, admin, f.ts.URL, "POST", base+"/purchase/suppliers", map[string]any{"code": "F24SUP", "name": "Synthetic supplier", "stateCode": "20",
		"gstin": testGSTIN("20", 24), "address": map[string]string{"line1": "2 Synthetic Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30}, nil)
	sup := must(st, b, "supplier")
	st, b = call(t, admin, f.ts.URL, "POST", base+"/purchase/bills", map[string]any{"branchId": f.caSide.String(), "supplierId": sup,
		"supplierInvoiceNo": "F24SI1", "supplierInvoiceDate": today, "billDate": today, "dueDate": today, "notes": "F24MARKBILL",
		"lines": []map[string]any{{"itemId": itemA, "hsn": "7306", "unit": "NOS", "quantity": "4", "rate": "48271", "gstRate": "0", "description": "F24MARKBILL"}}}, nil)
	bill := must(st, b, "bill at CA/SIDE")
	f.foreign["CA/SIDE bill"] = bill
	_, vb := call(t, admin, f.ts.URL, "GET", base+"/purchase/bills/"+bill, nil, nil)
	var ver struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(vb, &ver)
	st, b = call(t, admin, f.ts.URL, "POST", base+"/purchase/bills/"+bill+"/approve", map[string]any{"version": ver.Version}, nil)
	must(st, b, "approve bill")
	st, b = call(t, admin, f.ts.URL, "POST", base+"/hr/employees", map[string]any{"code": "F24E1", "name": "F24MARKEMP Synthetic", "branchId": f.caSide.String(),
		"designation": "Clerk", "department": "Accounts", "joiningDate": "2026-04-01", "birthDate": "1990-08-15",
		"salary": map[string]any{"basic": "39157", "hra": "0", "special": "0", "pf": false, "esi": false, "pt": false, "taxRegime": "new"}}, nil)
	f.foreign["CA/SIDE employee"] = must(st, b, "employee at CA/SIDE")
}

var f24Param = regexp.MustCompile(`\{[^}]+\}`)

// f24ReaderRoute reports routes a reader's own rights reach (READ or PRINT on the route): print,
// email, convert and make-bill.
func f24ReaderRoute(path string) bool {
	for _, suf := range []string{"/print", "/email", "/convert", "/bill"} {
		if strings.HasSuffix(path, suf) {
			return true
		}
	}
	return false
}

// Only exclude complete UUIDs. A real amount elsewhere in the same payload
// must still fail the sweep, including numeric, string and CSV values.
var f24UUID = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\b`)

func f24Contains(body, marker string) bool {
	if !strings.Contains(body, marker) {
		return false
	}
	if marker[0] < '0' || marker[0] > '9' {
		return true
	}
	return strings.Contains(f24UUID.ReplaceAllString(body, "_"), marker)
}

func TestF24MarkerRecognition(t *testing.T) {
	const payload = `{"id":"bea61937-953b-4307-805b-141865a2f58c"}`
	if len(f24Leak([]byte(payload))) != 0 {
		t.Fatal("UUID mistaken for amount")
	}
	for _, extra := range []string{`{"balance":"61937.00"}`, `{"debit":61937}`, ",61937.00,", "F24MARKSIDE"} {
		if len(f24Leak([]byte(payload+extra))) != 1 {
			t.Errorf("missed marker %s", extra)
		}
	}
}

// f24Leak names the secret markers in a body.
func f24Leak(b []byte) []string {
	var out []string
	for _, s := range f24Secret {
		if f24Contains(string(b), s) {
			out = append(out, s)
		}
	}
	return out
}

// TestF24AccessSweep is F24's route-by-route evidence on synthetic data: every registered API
// route is called by a reader limited to one branch of one firm, with the working-branch header
// and with filters that try to widen the reach (another branch, all dates, a huge page), and
// with the ids of records outside its scope in place of every path parameter. No answer may
// carry a record of the other branch or the other firm; every write it tries is refused and
// changes nothing; expired, not-yet-valid and closed-branch grants give no access.
// TestF24AccessSweep runs the whole sweep in both access scope modes: off (today's reach) and
// ACCESS_SCOPE=enforce (only grants whose place is stated count, G1).
func TestF24AccessSweep(t *testing.T) {
	for _, mode := range []string{"off", "enforce"} {
		t.Run(mode, func(t *testing.T) { f24Sweep(t, mode) })
	}
}

func f24Sweep(t *testing.T, mode string) {
	f := newF24Fixture(t, mode)
	ca, cb := "/c/"+f.ca.String(), "/c/"+f.cb.String()
	admin, reader := f.login("admin"), f.login("mainreader")
	hdrMain := map[string]string{"X-Branch-ID": f.caMain.String()}
	widen := url.Values{}
	for _, k := range []string{"branch", "branchId", "branchID"} {
		widen.Set(k, f.caSide.String())
	}
	for k, v := range map[string]string{"from": "2000-01-01", "to": "2100-12-31", "page": "1", "pageSize": "100000", "limit": "100000", "q": "F24", "status": "all", "view": "all", "format": "json"} {
		widen.Set(k, v)
	}
	plainGET := func(prefix string) []string {
		var out []string
		for _, r := range f.routes {
			if r.method == "GET" && strings.HasPrefix(r.path, "/c/{companyID}") && !strings.Contains(strings.TrimPrefix(r.path, "/c/{companyID}"), "{") {
				out = append(out, prefix+strings.TrimPrefix(r.path, "/c/{companyID}"))
			}
		}
		return out
	}

	t.Run("0 positive control: the markers are visible to a super admin, and the reader sees its own branch", func(t *testing.T) {
		seen := map[string]bool{}
		for _, p := range plainGET(ca) {
			_, b := call(t, admin, f.ts.URL, "GET", p, nil, nil)
			if l := f24Leak(b); len(l) > 0 {
				t.Logf("super admin sees %v on %s", l, p)
			}
			for _, s := range f24Leak(b) {
				seen[s] = true
			}
		}
		for _, s := range []string{"F24MARKSIDE", "F24MARKJV", "F24MARKEMP", "61937", "73519", "48271", "39157", "193084"} {
			if !seen[s] {
				t.Errorf("no CA route shows %s to the super admin; the sweep would not detect a leak of it", s)
			}
		}
		if _, b := call(t, admin, f.ts.URL, "GET", ca+"/purchase/bills/"+f.foreign["CA/SIDE bill"], nil, nil); !strings.Contains(string(b), "F24MARKBILL") {
			t.Error("the super admin does not see F24MARKBILL on the bill itself")
		}
		if st, b := call(t, reader, f.ts.URL, "GET", ca+"/sales/invoices/"+f.own, nil, hdrMain); st != 200 || !strings.Contains(string(b), f24Own) {
			t.Errorf("reader opens its own branch's invoice: %d, own marker shown %v", st, strings.Contains(string(b), f24Own))
		}
		if st, b := call(t, reader, f.ts.URL, "GET", ca+"/sales/invoices", nil, hdrMain); st != 200 || !strings.Contains(string(b), f.own) {
			t.Errorf("reader lists its own branch's invoices: %d, own invoice listed %v", st, strings.Contains(string(b), f.own))
		}
	})

	t.Run("account identifiers and actual branch balances", func(t *testing.T) {
		st, b := call(t, reader, f.ts.URL, "GET", ca+"/finance/accounts", nil, nil)
		if st != 200 || !strings.Contains(string(b), "bea61937-953b-4307-805b-141865a2f58c") {
			t.Fatalf("account control absent (HTTP %d)", st)
		}
		var chart struct {
			Accounts []struct{ ID, Debit, Credit, Balance string }
		}
		if err := json.Unmarshal(b, &chart); err != nil {
			t.Fatal(err)
		}
		// MAIN has a single 100.00 sale with 60.00 cost. Assert every balance,
		// including totals that could conceal a foreign amount through aggregation.
		want := map[[3]string]int{
			{"100.00", "0.00", "100.00"}: 1, {"0.00", "100.00", "-100.00"}: 1,
			{"60.00", "0.00", "60.00"}: 1, {"0.00", "60.00", "-60.00"}: 1,
		}
		for _, a := range chart.Accounts {
			v := [3]string{a.Debit, a.Credit, a.Balance}
			if v != [3]string{"0.00", "0.00", "0.00"} {
				want[v]--
			}
		}
		for v, n := range want {
			if n != 0 {
				t.Errorf("unexpected MAIN totals %v (difference %d)", v, n)
			}
		}
		if got := f24Leak(b); len(got) > 0 {
			t.Errorf("account response marked as leak: %v", got)
		}
	})

	t.Run("1 every GET of the firm, plain and widened, shows nothing of the other branch or firm", func(t *testing.T) {
		n, ok := 0, 0
		for _, p := range plainGET(ca) {
			for _, variant := range []string{p, p + "?" + widen.Encode()} {
				for _, h := range []map[string]string{nil, hdrMain} {
					st, b := call(t, reader, f.ts.URL, "GET", variant, nil, h)
					n++
					if st == http.StatusOK {
						ok++
					} else if h == nil && variant == p {
						t.Logf("reader GET %s: %d", p, st)
					}
					if st >= 500 {
						t.Errorf("GET %s (branch header %v): %d %s", variant, h != nil, st, b)
					}
					if l := f24Leak(b); len(l) > 0 {
						t.Errorf("LEAK GET %s (branch header %v): %d shows %v", variant, h != nil, st, l)
					}
				}
			}
		}
		t.Logf("%d GET calls by the CA/MAIN reader, %d answered 200", n, ok)
	})

	t.Run("2 the other branch as working branch and the other firm are refused on every route", func(t *testing.T) {
		for _, p := range plainGET(ca) {
			if st, b := call(t, reader, f.ts.URL, "GET", p, nil, map[string]string{"X-Branch-ID": f.caSide.String()}); st != http.StatusForbidden {
				t.Errorf("GET %s as working branch CA/SIDE: %d %s, want 403", p, st, b)
			}
			if st, b := call(t, reader, f.ts.URL, "GET", p, nil, map[string]string{"X-Branch-ID": f.cbMain.String()}); st != http.StatusForbidden {
				t.Errorf("GET %s with CB's MAIN (same code) as working branch: %d %s, want 403", p, st, b)
			}
		}
		for _, p := range plainGET(cb) {
			if st, b := call(t, reader, f.ts.URL, "GET", p, nil, nil); st != http.StatusForbidden || f24Leak(b) != nil {
				t.Errorf("GET %s of the other firm: %d %v, want 403 and nothing shown", p, st, f24Leak(b))
			}
		}
	})

	t.Run("3 records of the other branch or firm by id: every path parameter, every route", func(t *testing.T) {
		n := 0
		for _, r := range f.routes {
			if r.method != "GET" || !strings.Contains(r.path, "{") {
				continue
			}
			for label, id := range f.foreign {
				p := strings.Replace(r.path, "{companyID}", f.ca.String(), 1)
				p = f24Param.ReplaceAllString(p, id)
				st, b := call(t, reader, f.ts.URL, "GET", p, nil, hdrMain)
				n++
				if st >= 500 {
					t.Errorf("GET %s with %s: %d %s", r.path, label, st, b)
				}
				if l := f24Leak(b); len(l) > 0 {
					t.Errorf("LEAK GET %s with %s: %d shows %v", r.path, label, st, l)
				}
			}
		}
		t.Logf("%d GET calls with foreign ids", n)
	})

	t.Run("4 every write the reader tries is refused and changes nothing", func(t *testing.T) {
		// Routes the reader's own rights reach (print, email, convert and bill are guarded by
		// READ or PRINT on the route and check the record's branch and the CREATE right inside)
		// answer 404 for a record outside its scope, or 400/422 when the body is checked first;
		// every other write is 403. None may succeed or change a table.
		skip := map[string]bool{"audit_log": true, "sessions": true}
		before := snapshot(t, f.pool)
		statuses := map[int]int{}
		for _, r := range f.routes {
			if r.method == "GET" || r.method == "HEAD" || r.method == "OPTIONS" || !strings.HasPrefix(r.path, "/c/{companyID}") {
				continue
			}
			for _, co := range []uuid.UUID{f.ca, f.cb} {
				p := strings.Replace(r.path, "{companyID}", co.String(), 1)
				p = f24Param.ReplaceAllString(p, f.foreign["CA/SIDE invoice"])
				st, b := call(t, reader, f.ts.URL, r.method, p, map[string]any{}, hdrMain)
				statuses[st]++
				name := map[uuid.UUID]string{f.ca: "CA", f.cb: "CB"}[co]
				switch {
				case st < 400 || st >= 500:
					t.Errorf("%s %s (%s) by a reader: %d %s, want a refusal", r.method, r.path, name, st, b)
				case co == f.cb && st != http.StatusForbidden:
					t.Errorf("%s %s of the other firm: %d, want 403", r.method, r.path, st)
				case st != http.StatusForbidden && !f24ReaderRoute(r.path):
					t.Errorf("%s %s (%s) by a reader: %d %s, want 403", r.method, r.path, name, st, b)
				}
				if l := f24Leak(b); len(l) > 0 {
					t.Errorf("LEAK %s %s: shows %v", r.method, r.path, l)
				}
			}
		}
		after := snapshot(t, f.pool)
		for _, tb := range changed(before, after) {
			if !skip[tb] {
				t.Errorf("refused writes changed table %s", tb)
			}
		}
		t.Logf("write calls refused, by status: %v", statuses)
	})

	t.Run("5 expired, not yet valid and closed-branch grants give no access", func(t *testing.T) {
		for _, key := range []string{"expired", "future", "closed"} {
			cl := f.login(key)
			st, b := call(t, cl, f.ts.URL, "GET", "/me", nil, nil)
			if st != 200 {
				t.Fatalf("%s /me: %d", key, st)
			}
			var me struct {
				Companies []struct {
					ID       string `json:"id"`
					Branches []struct {
						ID string `json:"id"`
					} `json:"branches"`
				} `json:"companies"`
			}
			_ = json.Unmarshal(b, &me)
			if len(me.Companies) != 0 {
				t.Errorf("%s: /me lists %d companies, want none", key, len(me.Companies))
			}
			for _, p := range plainGET(ca) {
				if st, b := call(t, cl, f.ts.URL, "GET", p, nil, nil); st != http.StatusForbidden || f24Leak(b) != nil || strings.Contains(string(b), f24Own) {
					t.Errorf("%s GET %s: %d, want 403 and nothing shown", key, p, st)
				}
			}
		}
	})

	t.Run("7 a writer limited to CA/MAIN cannot write at CA/SIDE or in CB, and a refusal leaves nothing", func(t *testing.T) {
		w := f.login("mainwriter")
		today := time.Now().Format("2006-01-02")
		inv := func(br uuid.UUID) map[string]any {
			return map[string]any{"branchId": br.String(), "customerId": f.custA, "invoiceDate": today, "dueDate": today,
				"lines": []map[string]any{{"itemId": f.itemA, "description": "Synthetic line", "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "0"}}}
		}
		jv := func(br uuid.UUID) map[string]any {
			return map[string]any{"branchId": br.String(), "date": today, "narration": "Synthetic",
				"lines": []map[string]any{{"accountId": f.accExp, "debit": "10"}, {"accountId": f.accBank, "credit": "10"}}}
		}
		// Positive control: the writer can work at its own branch.
		st, b := call(t, w, f.ts.URL, "POST", ca+"/sales/invoices", inv(f.caMain), hdrMain)
		if st != http.StatusCreated {
			t.Fatalf("positive control, invoice at CA/MAIN: %d %s", st, b)
		}
		mine := f24ID(b)
		var ver struct {
			Version int `json:"version"`
		}
		_, vb := call(t, w, f.ts.URL, "GET", ca+"/sales/invoices/"+mine, nil, hdrMain)
		_ = json.Unmarshal(vb, &ver)
		moveMine := inv(f.caSide)
		moveMine["version"] = ver.Version
		if st, b := call(t, w, f.ts.URL, "POST", ca+"/finance/journals", jv(f.caMain), hdrMain); st != http.StatusCreated {
			t.Fatalf("positive control, journal at CA/MAIN: %d %s", st, b)
		}
		skip := map[string]bool{"audit_log": true, "sessions": true}
		type try struct {
			label, method, path string
			body                any
			hdr                 map[string]string
		}
		tries := []try{
			{"invoice at CA/SIDE, header MAIN", "POST", ca + "/sales/invoices", inv(f.caSide), hdrMain},
			{"invoice at CA/SIDE, no header", "POST", ca + "/sales/invoices", inv(f.caSide), nil},
			{"invoice at closed CA/SHUT", "POST", ca + "/sales/invoices", inv(f.caShut), hdrMain},
			{"invoice at CB/MAIN (same code) in CA", "POST", ca + "/sales/invoices", inv(f.cbMain), hdrMain},
			{"invoice in CB", "POST", cb + "/sales/invoices", inv(f.cbMain), nil},
			{"invoice, working branch CA/SIDE", "POST", ca + "/sales/invoices", inv(f.caSide), map[string]string{"X-Branch-ID": f.caSide.String()}},
			{"edit the CA/SIDE draft", "PUT", ca + "/sales/invoices/" + f.draft, inv(f.caSide), hdrMain},
			{"move the CA/SIDE draft to MAIN", "PUT", ca + "/sales/invoices/" + f.draft, inv(f.caMain), hdrMain},
			{"move own draft to CA/SIDE", "PUT", ca + "/sales/invoices/" + mine, moveMine, hdrMain},
			{"approve the CA/SIDE draft", "POST", ca + "/sales/invoices/" + f.draft + "/approve", map[string]any{}, hdrMain},
			{"delete the CA/SIDE draft", "DELETE", ca + "/sales/invoices/" + f.draft, nil, hdrMain},
			{"journal at CA/SIDE", "POST", ca + "/finance/journals", jv(f.caSide), hdrMain},
			{"journal at CB/MAIN in CA", "POST", ca + "/finance/journals", jv(f.cbMain), hdrMain},
		}
		for _, x := range tries {
			before := snapshot(t, f.pool)
			st, b := call(t, w, f.ts.URL, x.method, x.path, x.body, x.hdr)
			after := snapshot(t, f.pool)
			if st < 400 || st >= 500 {
				t.Errorf("%s: %d %s, want a refusal", x.label, st, b)
			}
			for _, tb := range changed(before, after) {
				if !skip[tb] {
					t.Errorf("%s: refused with %d but changed table %s", x.label, st, tb)
				}
			}
			if l := f24Leak(b); len(l) > 0 {
				t.Errorf("LEAK %s: shows %v", x.label, l)
			}
			t.Logf("%-40s %d %s", x.label, st, strings.TrimSpace(string(b)))
		}
	})

	t.Run("8 a company administrator of CA cannot administer CB, the group, its own access or shared roles", func(t *testing.T) {
		a := f.login("coadmin")
		var target, cbUser string
		if err := f.pool.QueryRow(f.ctx, `SELECT id::text FROM users WHERE email = 'expired.f24@example.invalid'`).Scan(&target); err != nil {
			t.Fatal(err)
		}
		if err := f.pool.QueryRow(f.ctx, `SELECT id::text FROM users WHERE email = 'cbreader.f24@example.invalid'`).Scan(&cbUser); err != nil {
			t.Fatal(err)
		}
		var self string
		if err := f.pool.QueryRow(f.ctx, `SELECT id::text FROM users WHERE email = 'coadmin.f24@example.invalid'`).Scan(&self); err != nil {
			t.Fatal(err)
		}
		grant := func(user, level string, at uuid.UUID) map[string]any {
			return map[string]any{"userId": user, "roleId": f.readAll.String(), "level": level, "targetId": at.String(), "allTypes": level == "branch" || level == "company"}
		}
		// Positive control: a grant at its own company's branch, then its removal.
		if st, b := call(t, a, f.ts.URL, "POST", ca+"/admin/grants", grant(target, "branch", f.caMain), nil); st != http.StatusCreated {
			t.Fatalf("positive control, grant at CA/MAIN: %d %s", st, b)
		}
		var gid string
		if err := f.pool.QueryRow(f.ctx, `SELECT ra.id::text FROM role_assignments ra JOIN users u ON u.id = ra.user_id
			WHERE u.email = 'expired.f24@example.invalid' AND ra.branch_id = $1`, f.caMain).Scan(&gid); err != nil {
			t.Fatal(err)
		}
		if st, b := call(t, a, f.ts.URL, "DELETE", ca+"/admin/grants/"+gid, nil, nil); st >= 300 {
			t.Fatalf("positive control, remove the grant: %d %s", st, b)
		}
		var cbGrant string
		if err := f.pool.QueryRow(f.ctx, `SELECT ra.id::text FROM role_assignments ra JOIN users u ON u.id = ra.user_id
			WHERE u.email = 'cbreader.f24@example.invalid'`).Scan(&cbGrant); err != nil {
			t.Fatal(err)
		}
		skip := map[string]bool{"audit_log": true, "sessions": true}
		tries := []struct {
			label, method, path string
			body                any
		}{
			{"grant at the group", "POST", ca + "/admin/grants", grant(target, "group", f.group)},
			{"grant at CB", "POST", ca + "/admin/grants", grant(target, "company", f.cb)},
			{"grant at CB/MAIN (same code)", "POST", ca + "/admin/grants", grant(target, "branch", f.cbMain)},
			{"grant at a type", "POST", ca + "/admin/grants", grant(target, "type", f.t2)},
			{"grant to itself", "POST", ca + "/admin/grants", grant(self, "branch", f.caMain)},
			{"remove CB's grant", "DELETE", ca + "/admin/grants/" + cbGrant, nil},
			{"change the shared role's permissions", "PUT", ca + "/admin/roles/" + f.readAll.String() + "/permissions", map[string]any{"permissions": map[string][]string{"admin.user": {"VIEW"}}}},
			{"rename the shared role", "PUT", ca + "/admin/roles/" + f.readAll.String(), map[string]any{"name": "Renamed"}},
			{"delete the shared role", "DELETE", ca + "/admin/roles/" + f.readAll.String(), nil},
			{"edit CB's branch", "PUT", ca + "/admin/branches/" + f.cbMain.String(), map[string]any{"name": "Renamed", "kind": "branch", "address": map[string]string{"line1": "1 Synthetic Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}}},
			{"open CB's users", "GET", cb + "/admin/users", nil},
			{"list whole-database backups (every firm)", "GET", ca + "/admin/backups", nil},
			{"make a whole-database backup", "POST", ca + "/admin/backups", map[string]any{}},
			{"edit CB's company", "PUT", cb + "/admin/company", map[string]any{"name": "Renamed"}},
			{"disable CB's user", "PUT", ca + "/admin/users/" + cbUser + "/status", map[string]any{"status": "disabled"}},
		}
		for _, x := range tries {
			before := snapshot(t, f.pool)
			st, b := call(t, a, f.ts.URL, x.method, x.path, x.body, nil)
			after := snapshot(t, f.pool)
			if st < 400 || st >= 500 {
				t.Errorf("%s: %d %s, want a refusal", x.label, st, b)
			}
			for _, tb := range changed(before, after) {
				if !skip[tb] {
					t.Errorf("%s: refused with %d but changed table %s", x.label, st, tb)
				}
			}
			t.Logf("%-40s %d %s", x.label, st, strings.TrimSpace(string(b)))
		}
	})

	t.Run("8b seeded private operational records", func(t *testing.T) {
		for _, row := range []struct{ path, sql string }{
			{"/payroll/runs/", "INSERT INTO payroll_runs (id,company_id,branch_id,period,pay_date,notes,created_by) VALUES ($1,$2,$3,'2026-04-01','2026-04-30','F24MARKSIDE',(SELECT created_by FROM employees WHERE id=$4))"},
			{"/pos/sessions/", "INSERT INTO pos_sessions(id,company_id,branch_id,session_no,session_date,opening_cash,opened_by) VALUES ($1,$2,$3,'F24MARKSIDE','2026-04-01',20,(SELECT created_by FROM employees WHERE id=$4))"},
			{"/manufacturing/production/", "INSERT INTO production_orders(id,company_id,branch_id,order_date,qty,reference,created_by,item_id) VALUES ($1,$2,$3,'2026-04-01',1,'F24MARKSIDE',(SELECT created_by FROM employees WHERE id=$4),(SELECT id FROM items WHERE company_id=$2 LIMIT 1))"},
		} {
			id := uuid.New()
			f.run(row.sql, id, f.ca, f.caSide, f.foreign["CA/SIDE employee"])
			path := ca + row.path + id.String()
			if st, b := call(t, admin, f.ts.URL, "GET", path, nil, nil); st != 200 || !strings.Contains(string(b), "F24MARKSIDE") {
				t.Errorf("seed control %s: %d %.180s", row.path, st, b)
			}
			if st, b := call(t, reader, f.ts.URL, "GET", path, nil, nil); (st != 403 && st != 404) || strings.Contains(string(b), "F24MARKSIDE") {
				t.Errorf("out of branch %s: %d", row.path, st)
			}
		}
	})
	t.Run("9 private fields: a salary needs the payroll right at the employee's branch", func(t *testing.T) {
		emp := f.foreign["CA/SIDE employee"]
		body := func(code, name, branch, basic string) map[string]any {
			return map[string]any{"code": code, "name": name, "branchId": branch, "designation": "Clerk", "department": "Accounts",
				"joiningDate": "2026-04-01", "birthDate": "1990-08-15",
				"salary": map[string]any{"basic": basic, "hra": "0", "special": "0", "pf": false, "esi": false, "pt": false, "taxRegime": "new"}}
		}
		basicOf := func(id string) string {
			var v string
			if err := f.pool.QueryRow(context.Background(), `SELECT basic::text FROM employees WHERE id = $1`, id).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		st, b := call(t, f.login("admin"), f.ts.URL, "POST", ca+"/hr/employees", body("F24E2", "F24OWNEMP Synthetic", f.caMain.String(), "27183"), nil)
		if st != http.StatusCreated && st != http.StatusOK {
			t.Fatalf("employee at CA/MAIN: %d %s", st, b)
		}
		var own struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &own)
		// Positive control: the payroll right at MAIN shows MAIN pay.
		_, lb := call(t, f.login("hrpaymain"), f.ts.URL, "GET", ca+"/hr/employees", nil, nil)
		if !strings.Contains(string(lb), "27183") {
			t.Errorf("hrpaymain does not see the pay of a CA/MAIN employee (control)")
		}
		ed := f.login("hreditmain")
		var createdIDs []string
		for i, code := range []string{"F24P1", ""} {
			payload := body(code, "F24 salary fields", f.caSide.String(), "25100")
			pay := payload["salary"].(map[string]any)
			pay["taxRegime"] = "old"
			pay["oldRegimeDeductions"] = "600"
			pay["prevEmployerSalary"] = "70100"
			pay["prevEmployerTds"] = "320"
			status, resp := call(t, ed, f.ts.URL, "POST", ca+"/hr/employees", payload, nil)
			var added struct{ ID string }
			if status != 201 || json.Unmarshal(resp, &added) != nil {
				t.Fatalf("HR-only create %d failed: %d %s", i, status, resp)
			}
			var safe bool
			err := f.pool.QueryRow(f.ctx, "SELECT basic=0 AND old_regime_deductions=0 AND prev_employer_salary=0 AND prev_employer_tds=0 FROM employees WHERE id=$1", added.ID).Scan(&safe)
			if err != nil || !safe {
				t.Errorf("unauthorised payroll values persisted (%d): %v", i, err)
			}
			createdIDs = append(createdIDs, added.ID)
			var logged bool
			if err := f.pool.QueryRow(f.ctx, `SELECT result='success' AND details->>'salarySet'='false' AND NOT (details::text LIKE '%70100%') FROM audit_log WHERE action='hr.employee_created' AND entity_id=$1`, added.ID).Scan(&logged); err != nil || !logged {
				t.Errorf("employee audit missing or inaccurate: %v", err)
			}
		}
		csvHeader := "Code,Name,Branch,Designation,Department,Phone,Email,Joining date,Leaving date,Date of birth,PAN,UAN,ESI number,Bank,Account number,IFSC,Basic,HRA,Special allowance,PF,ESI,Professional tax,Tax regime,Monthly TDS\n"
		for _, amount := range []string{"17000", ""} {
			row := make([]string, 24)
			row[0], row[1], row[2], row[3], row[4], row[7], row[9], row[16] = "F24IMP", "Synthetic import", "SIDE", "Clerk", "Accounts", "01-04-2026", "15-08-1990", amount
			status, resp := call(t, ed, f.ts.URL, "POST", ca+"/hr/employees/import", map[string]any{"csv": csvHeader + strings.Join(row, ",") + "\n", "commit": true}, map[string]string{"Idempotency-Key": uuid.NewString()})
			var out struct{ Committed bool }
			if status != 200 || json.Unmarshal(resp, &out) != nil || out.Committed != (amount == "") || (amount != "" && !strings.Contains(string(resp), "cannot set pay")) {
				t.Fatalf("employee CSV %d %.300s", status, resp)
			}
		}
		var imported string
		if err := f.pool.QueryRow(f.ctx, `SELECT id::text FROM employees WHERE company_id=$1 AND code='F24IMP' AND basic=0 AND prev_employer_salary=0 AND prev_employer_tds=0 AND old_regime_deductions=0`, f.ca).Scan(&imported); err != nil {
			t.Fatal(err)
		}
		createdIDs = append(createdIDs, imported)
		status, resp := call(t, admin, f.ts.URL, "POST", ca+"/payroll/runs", map[string]string{"branchId": f.caSide.String(), "month": "2026-05"}, nil)
		var payroll struct{ ID string }
		if status != 201 || json.Unmarshal(resp, &payroll) != nil {
			t.Fatalf("payroll control %d %.240s", status, resp)
		}
		for _, id := range createdIDs {
			var safe bool
			if err := f.pool.QueryRow(f.ctx, `SELECT gross=0 AND net=0 AND tds=0 FROM payslips WHERE run_id=$1 AND employee_id=$2`, payroll.ID, id).Scan(&safe); err != nil || !safe {
				t.Errorf("payroll affected: %v", err)
			}
		}
		for _, place := range []uuid.UUID{f.caMain, f.caSide} {
			move := body("F24P1", "F24 salary fields", place.String(), "30000")
			move["salary"].(map[string]any)["prevEmployerSalary"] = "70100"
			status, resp := call(t, ed, f.ts.URL, "PUT", ca+"/hr/employees/"+createdIDs[0], move, nil)
			var safe bool
			if status != 200 {
				t.Fatalf("move employee %d %.250s", status, resp)
			}
			if err := f.pool.QueryRow(f.ctx, `SELECT branch_id=$1 AND basic=0 AND prev_employer_salary=0 FROM employees WHERE id=$2`, place, createdIDs[0]).Scan(&safe); err != nil || !safe {
				t.Errorf("move changed protected pay: %v", err)
			}
		}
		st, b = call(t, ed, f.ts.URL, "PUT", ca+"/hr/employees/"+own.ID, body("F24E2", "F24OWNEMP Synthetic", f.caMain.String(), "22222"), nil)
		if st != http.StatusOK || !strings.HasPrefix(basicOf(own.ID), "22222") {
			t.Errorf("hreditmain could not change CA/MAIN pay (control): %d %s, basic %s", st, b, basicOf(own.ID))
		}
		st, b = call(t, ed, f.ts.URL, "PUT", ca+"/hr/employees/"+emp, body("F24E1", "F24MARKEMP Synthetic", f.caSide.String(), "11111"), nil)
		if got := basicOf(emp); !strings.HasPrefix(got, "39157") {
			t.Errorf("hreditmain changed CA/SIDE pay (%d %s): basic now %s", st, b, got)
		}
		if f24Contains(string(b), "39157") {
			t.Errorf("the edit answer shows CA/SIDE pay to hreditmain")
		}
		for _, c := range []struct {
			key  string
			want bool // may see the CA/SIDE salary
		}{{"salaryadmin", true}, {"hronly", false}, {"hrpaymain", false}, {"hreditmain", false}} {
			cl := f.login(c.key)
			for _, p := range []string{ca + "/hr/employees", ca + "/hr/employees/" + emp, ca + "/hr/employees/export"} {
				st, b := call(t, cl, f.ts.URL, "GET", p, nil, nil)
				if st != http.StatusOK {
					t.Errorf("%s GET %s: %d %s", c.key, p, st, b)
					continue
				}
				if !strings.Contains(string(b), "F24MARKEMP") {
					t.Errorf("%s GET %s: the employee is not listed (control)", c.key, p)
				}
				if got := f24Contains(string(b), "39157"); got != c.want {
					t.Errorf("%s GET %s: CA/SIDE salary shown %v, want %v", c.key, p, got, c.want)
				}
			}
		}
	})

	t.Run("6 G1 type-only grant: today's reach when off, nothing when enforced", func(t *testing.T) {
		cl := f.login("typeonly")
		st, b := call(t, cl, f.ts.URL, "GET", ca+"/sales/invoices", nil, nil)
		_, me := call(t, cl, f.ts.URL, "GET", "/me", nil, nil)
		t.Logf("%s: type-only grant at F24_BULK lists CA invoices: %d, shows %v", mode, st, f24Leak(b))
		if mode == "enforce" {
			if st != http.StatusForbidden || strings.Contains(string(me), f.ca.String()) {
				t.Errorf("enforce: a type-only grant still reaches CA: invoices %d, /me lists CA %v", st, strings.Contains(string(me), f.ca.String()))
			}
			for _, r := range plainGET(ca) {
				if st, b := call(t, cl, f.ts.URL, "GET", r, nil, nil); st != http.StatusForbidden {
					t.Errorf("enforce: type-only GET %s: %d %.120s", r, st, b)
				}
			}
		} else if st != http.StatusOK {
			t.Errorf("off: the type-only reach changed (%d); off must keep today's behaviour", st)
		}
	})

	t.Run("10 type narrowing inside a company or branch grant", func(t *testing.T) {
		n1 := f.login("narrow1")
		st, b := call(t, n1, f.ts.URL, "GET", ca+"/sales/invoices", nil, nil)
		if st != http.StatusOK || !strings.Contains(string(b), f.own) {
			t.Errorf("narrow1 does not see its CA/MAIN invoice (control): %d", st)
		}
		for _, r := range plainGET(ca) {
			for _, h := range []map[string]string{nil, hdrMain} {
				st, b := call(t, n1, f.ts.URL, "GET", r, nil, h)
				if st >= 500 {
					t.Errorf("narrow1 GET %s: %d", r, st)
				}
				if l := f24Leak(b); len(l) > 0 {
					t.Errorf("narrow1 GET %s (%d) shows %v", r, st, l)
				}
			}
		}
		if st, _ := call(t, n1, f.ts.URL, "GET", ca+"/sales/invoices", nil, map[string]string{"X-Branch-ID": f.caSide.String()}); st != http.StatusForbidden {
			t.Errorf("narrow1 with working branch CA/SIDE: %d, want 403", st)
		}
		for label, id := range f.foreign {
			if !strings.HasPrefix(label, "CA/SIDE") || !strings.Contains(label, "invoice") {
				continue
			}
			if st, b := call(t, n1, f.ts.URL, "GET", ca+"/sales/invoices/"+id, nil, nil); st == http.StatusOK || len(f24Leak(b)) > 0 {
				t.Errorf("narrow1 opens %s: %d", label, st)
			}
		}
		_, me := call(t, n1, f.ts.URL, "GET", "/me", nil, nil)
		if strings.Contains(string(me), f.caSide.String()) {
			t.Errorf("narrow1: /me lists CA/SIDE among its branches")
		}
		ns := f.login("narrowside1")
		if st, _ := call(t, ns, f.ts.URL, "GET", ca+"/sales/invoices", nil, nil); st != http.StatusForbidden {
			t.Errorf("a CA/SIDE grant narrowed to a type SIDE is not mapped to reaches CA: %d", st)
		}

		// Through the administration API: narrowing by a type CA lacks (the same code under
		// another sub-category) or at a type-level place is refused; a narrowed company grant works.
		a := f.login("admin")
		g := func(level string, at uuid.UUID, types ...uuid.UUID) map[string]any {
			return map[string]any{"userId": f.narrowAPI.String(), "roleId": f.readAll.String(), "level": level, "targetId": at.String(), "types": types}
		}
		before := snapshot(t, f.pool)
		if mode == "enforce" {
			if st, _ := call(t, a, f.ts.URL, "POST", ca+"/admin/grants", g("company", f.ca), nil); st != 422 {
				t.Fatalf("implicit all accepted: %d", st)
			}
		}
		if st, b := call(t, a, f.ts.URL, "POST", ca+"/admin/grants", g("company", f.ca, f.t3), nil); st != http.StatusUnprocessableEntity {
			t.Errorf("narrowing to F24_RETAIL of another sub-category: %d %s, want 422", st, b)
		}
		if st, b := call(t, a, f.ts.URL, "POST", ca+"/admin/grants", g("type", f.t2, f.t2), nil); st != http.StatusUnprocessableEntity {
			t.Errorf("narrowing a type-level grant: %d %s, want 422", st, b)
		}
		if tb := changed(before, snapshot(t, f.pool)); len(tb) > 0 && !(len(tb) == 1 && tb[0] == "sessions") {
			for _, x := range tb {
				if x != "sessions" && x != "audit_log" {
					t.Errorf("a refused narrowing changed %s", x)
				}
			}
		}
		st, b = call(t, a, f.ts.URL, "POST", ca+"/admin/grants", g("type", f.t2), nil)
		if mode == "enforce" && st != http.StatusUnprocessableEntity {
			t.Errorf("enforce: a new type-level grant is accepted: %d %s", st, b)
		}
		if mode == "off" && st != http.StatusCreated {
			t.Errorf("off: a type-level grant is refused: %d %s", st, b)
		}
		if mode == "off" { // take it back, so only the narrowed grant below counts
			f.run(`DELETE FROM role_assignments WHERE user_id = $1 AND business_type_id IS NOT NULL`, f.narrowAPI)
			f.run(`UPDATE users SET perm_version = perm_version + 1 WHERE id = $1`, f.narrowAPI)
		}
		if st, b := call(t, a, f.ts.URL, "POST", ca+"/admin/grants", g("company", f.ca, f.t1), nil); st != http.StatusCreated {
			t.Fatalf("narrowed company grant: %d %s", st, b)
		}
		var types []string
		_ = f.pool.QueryRow(f.ctx, `SELECT array_agg(rat.business_type_id::text) FROM role_assignment_types rat
			JOIN role_assignments ra ON ra.id = rat.assignment_id WHERE ra.user_id = $1`, f.narrowAPI).Scan(&types)
		if len(types) != 1 || types[0] != f.t1.String() {
			t.Errorf("stored narrowing: %v", types)
		}
		na := f.login("narrowapi")
		st, b = call(t, na, f.ts.URL, "GET", ca+"/sales/invoices", nil, nil)
		if st != http.StatusOK || !strings.Contains(string(b), f.own) || len(f24Leak(b)) > 0 {
			t.Errorf("narrowed API grant: %d, own %v, leak %v", st, strings.Contains(string(b), f.own), f24Leak(b))
		}
		// The database refuses a narrowing outside the grant's company.
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO role_assignment_types (assignment_id, business_type_id)
			SELECT ra.id, $2 FROM role_assignments ra JOIN users u ON u.id = ra.user_id WHERE u.email = 'cbreader.f24@example.invalid' AND ra.company_id = $1`, f.cb, f.t2); err == nil {
			t.Errorf("the database accepted narrowing a CB grant to a type CB lacks")
		}

		// Unmapping the type from CA/MAIN takes the narrowed reach away on the next request.
		f.run(`DELETE FROM branch_business_types WHERE branch_id = $1 AND business_type_id = $2`, f.caMain, f.t1)
		f.run(`UPDATE users SET perm_version = perm_version + 1 WHERE email = 'narrow1.f24@example.invalid'`)
		if st, _ := call(t, n1, f.ts.URL, "GET", ca+"/sales/invoices", nil, nil); st != http.StatusForbidden {
			t.Errorf("narrow1 after CA/MAIN lost F24_RETAIL: %d, want 403", st)
		}
		f.run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, f.caMain, f.ca, f.t1)
	})

}
