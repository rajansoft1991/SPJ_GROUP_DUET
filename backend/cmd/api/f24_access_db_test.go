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
	t        *testing.T
	ctx      context.Context
	pool     *pgxpool.Pool
	ts       *httptest.Server
	routes   []f24Route
	ca, cb   uuid.UUID
	caMain   uuid.UUID
	caSide   uuid.UUID
	caShut   uuid.UUID
	cbMain   uuid.UUID
	t1, t2   uuid.UUID
	readAll  uuid.UUID
	writer   uuid.UUID
	group    uuid.UUID
	foreign  map[string]string // label -> id of a record the CA/MAIN reader must not see
	own      string            // the CA/MAIN invoice the reader may see
	itemA    string
	custA    string
	draft    string // a draft invoice at CA/SIDE
	accExp   string
	accBank  string
	password string
}

type f24Route struct{ method, path string }

// Markers of records outside CA/MAIN. Amounts are rates or totals that appear only in them.
var f24Secret = []string{"F24MARKSIDE", "F24MARKCB", "F24MARKJV", "F24MARKBILL", "F24MARKEMP", "61937", "52846", "73519", "48271", "39157", "193084"}

// Marker of the CA/MAIN record the reader may see (the positive control).
const f24Own = "F24MAINOK"

func newF24Fixture(t *testing.T) *f24Fixture {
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
	f.user("mainreader", "branch_id", f.caMain, "", "")
	f.user("cbreader", "company_id", f.cb, "", "")
	f.user("expired", "company_id", f.ca, "2000-01-01", "yesterday")
	f.user("future", "company_id", f.ca, "tomorrow", "")
	f.user("closed", "branch_id", f.caShut, "", "")
	f.user("typeonly", "business_type_id", f.t2, "", "")
	adminRole := uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'F24_CO_ADMIN', 'Synthetic company administrator')`, adminRole, g)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, ra.resource_id, ra.action_id FROM resource_actions ra`, adminRole)
	aid := f.user("coadmin", "company_id", f.ca, "", "")
	f.run(`UPDATE role_assignments SET role_id = $1 WHERE user_id = $2`, adminRole, aid)
	wid := f.user("mainwriter", "branch_id", f.caMain, "", "")
	f.run(`UPDATE role_assignments SET role_id = $1 WHERE user_id = $2`, f.writer, wid)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f24-access-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("OPERATIONAL_SCOPE", "off")
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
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
		st, b = call(t, admin, f.ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{}, nil)
		must(st, b, "approve "+mark)
		return id
	}
	itemA, custA := masters(f.ca, "A")
	f.itemA, f.custA = itemA, custA
	itemB, custB := masters(f.cb, "B")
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

// leak names the secret markers in a body.
func f24Leak(b []byte) []string {
	var out []string
	for _, s := range f24Secret {
		if strings.Contains(string(b), s) {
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
func TestF24AccessSweep(t *testing.T) {
	f := newF24Fixture(t)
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
			return map[string]any{"userId": user, "roleId": f.readAll.String(), "level": level, "targetId": at.String()}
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

	t.Run("6 G1 type-only grant (gate pending): today's reach, recorded", func(t *testing.T) {
		cl := f.login("typeonly")
		st, b := call(t, cl, f.ts.URL, "GET", ca+"/sales/invoices", nil, nil)
		t.Logf("type-only grant at F24_BULK lists CA invoices: %d, shows %v", st, f24Leak(b))
	})

}
