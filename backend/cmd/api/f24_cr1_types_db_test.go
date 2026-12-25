package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/config"
	"spjerp/internal/opscope"
	"spjerp/internal/release"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

// TestF24CR1Types is the B05 Correction Round 1 regression for F24 item 1: a grant narrowed to
// one type of business keeps that type after the branch is chosen. One active branch, MIXD, is
// mapped to both Synthetic retail (RET) and Synthetic bulk (WHO); a second branch, BTWO, to RET.
// Every case runs under the four combinations of ACCESS_SCOPE and OPERATIONAL_SCOPE. Synthetic
// data only, in a disposable database.
func TestF24CR1Types(t *testing.T) {
	for _, access := range []string{"off", "enforce"} {
		for _, op := range []string{"off", "enforce"} {
			t.Run("ACCESS_SCOPE="+access+"/OPERATIONAL_SCOPE="+op, func(t *testing.T) { f24cr1(t, access, op) })
		}
	}
}

// Markers that only WHO records at MIXD carry. A user limited to RET must never receive them.
var cr1Secret = []string{"CR1WHOSECRET", "77777", "77,777"}

type cr1Fixture struct {
	t          *testing.T
	ctx        context.Context
	pool       *pgxpool.Pool
	ts         *httptest.Server
	co         uuid.UUID
	mix, two   uuid.UUID
	ret, who   uuid.UUID
	item, cust string
	password   string
	admin      *http.Client
}

func (f *cr1Fixture) run(q string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, q, args...); err != nil {
		f.t.Fatalf("%v\n%s", err, q)
	}
}

func (f *cr1Fixture) login(key string) *http.Client {
	f.t.Helper()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(f.t, cl, f.ts.URL, "POST", "/auth/login", map[string]string{"email": key + ".cr1@example.invalid", "password": f.password}, nil); st != 200 {
		f.t.Fatalf("login %s: %d %s", key, st, b)
	}
	return cl
}

// role makes a role with the given resource -> actions; own lists resources granted for own
// records only.
func (f *cr1Fixture) role(code string, perms map[string]string, own ...string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, (SELECT group_id FROM companies WHERE id = $2), $3, $4)`, id, f.co, code, "Synthetic "+code)
	for res, acts := range perms {
		scope := "all"
		for _, o := range own {
			if o == res {
				scope = "own"
			}
		}
		f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
			SELECT $1, r.id, a.id, $4 FROM resources r, actions a WHERE r.code = $2 AND a.code = ANY(string_to_array($3, ','))`, id, res, acts, scope)
	}
	return id
}

func (f *cr1Fixture) user(key string) uuid.UUID {
	f.t.Helper()
	hash, err := auth.HashPassword(f.password)
	if err != nil {
		f.t.Fatal(err)
	}
	id := uuid.New()
	f.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, id, key+".cr1@example.invalid", "Synthetic "+key, hash)
	return id
}

// grant gives role at a company or branch, narrowed to types when any are given.
func (f *cr1Fixture) grant(user, role uuid.UUID, col string, at uuid.UUID, types ...uuid.UUID) {
	f.t.Helper()
	aid := uuid.New()
	f.run(`INSERT INTO role_assignments (id, user_id, role_id, `+col+`) VALUES ($1, $2, $3, $4)`, aid, user, role, at)
	for _, ty := range types {
		f.run(`INSERT INTO role_assignment_types (assignment_id, business_type_id) VALUES ($1, $2)`, aid, ty)
	}
}

func (f *cr1Fixture) invoiceBody(branch, typ uuid.UUID, mark, rate string) map[string]any {
	today := time.Now().Format("2006-01-02")
	body := map[string]any{"branchId": branch.String(), "customerId": f.cust, "invoiceDate": today, "dueDate": today,
		"reference": mark, "notes": mark,
		"lines": []map[string]any{{"itemId": f.item, "description": mark, "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": rate, "gstRate": "0"}}}
	if typ != uuid.Nil {
		body["businessTypeId"] = typ.String()
	}
	return body
}

// draft makes a draft invoice as the super admin; approve approves it too.
func (f *cr1Fixture) draft(branch, typ uuid.UUID, mark, rate string, approve bool) string {
	f.t.Helper()
	base := "/c/" + f.co.String()
	st, b := call(f.t, f.admin, f.ts.URL, "POST", base+"/sales/invoices", f.invoiceBody(branch, typ, mark, rate), nil)
	if st != http.StatusCreated {
		f.t.Fatalf("seed %s: %d %s", mark, st, b)
	}
	id := f24ID(b)
	if approve {
		if st, b := call(f.t, f.admin, f.ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{}, nil); st != http.StatusOK {
			f.t.Fatalf("approve %s: %d %s", mark, st, b)
		}
	}
	return id
}

// typeRows reads the sales report grouped by type of business: type id -> total.
func typeRows(t *testing.T, cl *http.Client, ts, base string) map[string]string {
	t.Helper()
	st, b := call(t, cl, ts, "GET", base+"/reports/sales?from=2000-01-01&to="+tax.Today().Format(tax.DateLayout)+"&groupBy=type", nil, nil)
	var x struct {
		Report struct {
			Rows []struct {
				Key   string `json:"key"`
				Total string `json:"total"`
			} `json:"rows"`
		} `json:"report"`
	}
	if st != http.StatusOK || json.Unmarshal(b, &x) != nil {
		t.Errorf("sales report by type: %d %.200s", st, b)
	}
	out := map[string]string{}
	for _, r := range x.Report.Rows {
		out[r.Key] = r.Total
	}
	return out
}

func cr1Leak(b []byte, extra ...string) []string {
	var out []string
	for _, m := range append(append([]string{}, cr1Secret...), extra...) {
		if strings.Contains(string(b), m) {
			out = append(out, m)
		}
	}
	return out
}

func f24cr1(t *testing.T, access, op string) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Close(context.Background()) })
	name := "f24_cr1_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F24 CR1 types"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &cr1Fixture{t: t, ctx: ctx, pool: pool, password: "Synthetic-CR1-Pass-1"}

	g, cat, sub := uuid.New(), uuid.New(), uuid.New()
	f.ret, f.who = uuid.New(), uuid.New()
	f.run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNC', 'Synthetic CR1 group')`, g)
	f.run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'CR1_TRADE', 'Synthetic trade')`, cat, g)
	f.run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'CR1_GOODS', 'Synthetic goods')`, sub, cat)
	f.run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $3, 'CR1_RETAIL', 'Synthetic retail'), ($2, $3, 'CR1_BULK', 'Synthetic bulk')`, f.ret, f.who, sub)
	f.run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules`, cat)
	f.co = uuid.New()
	// The primary type is WHO, so the old fallback to the primary type is visible.
	insertCompany(t, pool, f.co, g, "CRT1", "Synthetic CR1 firm", f.who)
	f.run(`INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2)`, f.co, f.ret)
	f.run(`UPDATE companies SET tax_id = '20AAAAA0000A1Z5' WHERE id = $1`, f.co)
	branch := func(code string, types ...uuid.UUID) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		f.run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $4)`, loc, g, "L"+code[:3], "Synthetic "+code)
		f.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $5, 'branch',
			'{"line1": "1 Synthetic Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}')`, id, f.co, loc, code, "Synthetic "+code)
		for _, ty := range types {
			f.run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, f.co, ty)
		}
		return id
	}
	f.mix = branch("MIXD", f.ret, f.who)
	f.two = branch("BTWO", f.ret)

	hash, err := auth.HashPassword(f.password)
	if err != nil {
		t.Fatal(err)
	}
	f.run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.cr1@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	inv := "VIEW,READ,CREATE,EDIT,APPROVE,DELETE,PRINT,DOWNLOAD"
	w := f.role("CR1_W", map[string]string{"sales.invoice": inv, "reports.sales": "VIEW,DOWNLOAD", "sales.customer": "VIEW,READ"})
	lret := f.role("CR1_LRET", map[string]string{"sales.invoice": "VIEW,READ,APPROVE"})
	lwho := f.role("CR1_LWHO", map[string]string{"sales.invoice": "VIEW,READ,APPROVE"})
	f.run(`INSERT INTO role_approval_limits (role_id, resource_id, max_amount) SELECT $1, id, 1000 FROM resources WHERE code = 'sales.invoice'`, lret)
	f.run(`INSERT INTO role_approval_limits (role_id, resource_id, max_amount) SELECT $1, id, 100000 FROM resources WHERE code = 'sales.invoice'`, lwho)
	ownRole := f.role("CR1_OWN", map[string]string{"sales.invoice": "VIEW,READ"}, "sales.invoice")
	fullv := f.role("CR1_FULLV", map[string]string{"sales.invoice": "VIEW,READ"})
	rv := f.role("CR1_RV", map[string]string{"reports.sales": "VIEW,DOWNLOAD"})

	ret := f.user("ret")
	f.grant(ret, w, "company_id", f.co, f.ret)
	lim := f.user("lim")
	f.grant(lim, lret, "company_id", f.co, f.ret)
	f.grant(lim, lwho, "company_id", f.co, f.who)
	own := f.user("own")
	f.grant(own, ownRole, "branch_id", f.mix)
	f.grant(own, fullv, "branch_id", f.two)
	wide := f.user("wide")
	f.grant(wide, w, "company_id", f.co, f.ret)
	f.grant(wide, fullv, "branch_id", f.mix)
	rep := f.user("rep")
	f.grant(rep, rv, "company_id", f.co)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f24-cr1-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	sink := startF25Mail(t)
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", strconv.Itoa(sink.port))
	t.Setenv("SMTP_USER", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("MAIL_FROM", "Test <fake@example.invalid>")

	t.Setenv("OPERATIONAL_SCOPE", op)
	t.Setenv("ACCESS_SCOPE", access)
	t.Cleanup(func() { authz.SetAccessScope(false); opscope.SetEnforce(false) })
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	f.ts = httptest.NewServer(srv.router)
	t.Cleanup(f.ts.Close)
	f.admin = f.login("admin")
	base := "/c/" + f.co.String()
	st, b := call(t, f.admin, f.ts.URL, "POST", base+"/inventory/items", map[string]any{"code": "CR1ITEM", "name": "Synthetic item", "kind": "goods",
		"hsn": "7306", "unit": "NOS", "salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0"}, nil)
	if st != http.StatusCreated {
		t.Fatalf("item: %d %s", st, b)
	}
	f.item = f24ID(b)
	st, b = call(t, f.admin, f.ts.URL, "POST", base+"/sales/customers", map[string]any{"code": "CR1CUST", "name": "Synthetic customer", "stateCode": "20",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30}, nil)
	if st != http.StatusCreated {
		t.Fatalf("customer: %d %s", st, b)
	}
	f.cust = f24ID(b)
	openStock(t, f.admin, f.ts.URL, base, f.mix.String(), f.item, "50")
	openStock(t, f.admin, f.ts.URL, base, f.two.String(), f.item, "50")

	retOK := f.draft(f.mix, f.ret, "CR1RETOK", "4444", true)
	whoSecret := f.draft(f.mix, f.who, "CR1WHOSECRET", "77777", true)
	twoSeen := f.draft(f.two, f.ret, "CR1TWOSEEN", "3333", true)
	mixSeen := f.draft(f.mix, f.ret, "CR1MIXRETSEEN", "2222", true)

	count := func(q string, args ...any) int {
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	status := func(id string) string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT status || ':' || version FROM sales_invoices WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	t.Run("1 RET grant: reads, search, detail, print, report, export and dashboard never show WHO", func(t *testing.T) {
		cl := f.login("ret")
		st, b := call(t, cl, f.ts.URL, "GET", base+"/sales/invoices", nil, nil)
		if st != http.StatusOK || !strings.Contains(string(b), retOK) {
			t.Fatalf("control: RET list %d, shows the RET invoice %v", st, strings.Contains(string(b), retOK))
		}
		paths := []string{
			"/sales/invoices", "/sales/invoices?q=CR1WHOSECRET", "/sales/invoices?q=77777&status=all&pageSize=1000",
			"/sales/invoices/export", "/sales/invoices/export?format=csv",
			"/sales/invoices/" + whoSecret, "/sales/invoices/" + whoSecret + "/print", "/sales/invoices/" + whoSecret + "/pdf",
			"/reports/sales", "/reports/sales?from=2000-01-01&to=" + tax.Today().Format(tax.DateLayout), "/reports/sales/export", "/dashboard",
		}
		for _, p := range paths {
			for _, h := range []map[string]string{nil, {"X-Branch-ID": f.mix.String()}} {
				st, b := call(t, cl, f.ts.URL, "GET", base+p, nil, h)
				if st >= 500 {
					t.Errorf("GET %s: %d %.200s", p, st, b)
				}
				if l := cr1Leak(b, whoSecret); len(l) > 0 {
					t.Errorf("RET grant GET %s (%d) shows %v", p, st, l)
				}
			}
		}
		keys := typeRows(t, cl, f.ts.URL, base)
		if keys[f.who.String()] != "" || keys[f.ret.String()] == "" {
			t.Errorf("RET grant, sales report by type: %v (want RET only)", keys)
		}
	})

	t.Run("2 RET grant: WHO writes and approvals at the same branch are refused and change nothing", func(t *testing.T) {
		cl := f.login("ret")
		whoDraft := f.draft(f.mix, f.who, "CR1WHODRAFT", "5000", false)
		before, whoBefore := status(whoDraft), status(whoSecret)
		nBefore := count(`SELECT count(*) FROM sales_invoices`)
		tries := []struct {
			name, method, path string
			body               any
		}{
			{"approve WHO draft", "POST", "/sales/invoices/" + whoDraft + "/approve", map[string]any{}},
			{"edit WHO draft", "PUT", "/sales/invoices/" + whoDraft, func() map[string]any {
				m := f.invoiceBody(f.mix, f.who, "CR1WHODRAFT", "1")
				m["version"] = 1
				return m
			}()},
			{"edit WHO draft to RET", "PUT", "/sales/invoices/" + whoDraft, func() map[string]any {
				m := f.invoiceBody(f.mix, f.ret, "CR1WHODRAFT", "1")
				m["version"] = 1
				return m
			}()},
			{"delete WHO draft", "DELETE", "/sales/invoices/" + whoDraft, nil},
			{"cancel approved WHO", "POST", "/sales/invoices/" + whoSecret + "/cancel", map[string]any{"reason": "synthetic"}},
			{"create WHO at MIXD", "POST", "/sales/invoices", f.invoiceBody(f.mix, f.who, "CR1NEWWHO", "10")},
			{"create with no type at MIXD (missing context)", "POST", "/sales/invoices", f.invoiceBody(f.mix, uuid.Nil, "CR1NOTYPE", "10")},
		}
		for _, x := range tries {
			st, b := call(t, cl, f.ts.URL, x.method, base+x.path, x.body, nil)
			t.Logf("%s: %d %.160s", x.name, st, b)
			if st < 400 || st >= 500 {
				t.Errorf("%s: %d %.200s, want a refusal", x.name, st, b)
			}
		}
		if got := status(whoDraft); got != before {
			t.Errorf("WHO draft changed: %s -> %s", before, got)
		}
		if got := status(whoSecret); got != whoBefore {
			t.Errorf("approved WHO invoice changed: %s -> %s", whoBefore, got)
		}
		if n := count(`SELECT count(*) FROM sales_invoices`); n != nBefore {
			t.Errorf("refused creates added %d invoices", n-nBefore)
		}
		// Positive control: RET at MIXD works, with the type stated.
		st, b := call(t, cl, f.ts.URL, "POST", base+"/sales/invoices", f.invoiceBody(f.mix, f.ret, "CR1NEWRET", "10"), nil)
		if st != http.StatusCreated {
			t.Errorf("control: create RET at MIXD: %d %s", st, b)
		} else if id := f24ID(b); id != "" {
			var typ uuid.UUID
			_ = pool.QueryRow(ctx, `SELECT business_type_id FROM sales_invoices WHERE id = $1`, id).Scan(&typ)
			if typ != f.ret {
				t.Errorf("new invoice saved with type %s, want RET", typ)
			}
			if st, b := call(t, cl, f.ts.URL, "POST", base+"/sales/invoices/"+id+"/approve", map[string]any{}, nil); st != http.StatusOK {
				t.Errorf("control: approve own RET draft: %d %s", st, b)
			}
		}
	})

	t.Run("3 approval limits per type at one branch", func(t *testing.T) {
		cl := f.login("lim")
		r5, w5 := f.draft(f.mix, f.ret, "CR1LIMRET", "5000", false), f.draft(f.mix, f.who, "CR1LIMWHO", "5000", false)
		st, b := call(t, cl, f.ts.URL, "POST", base+"/sales/invoices/"+r5+"/approve", map[string]any{}, nil)
		if st != http.StatusForbidden || !strings.Contains(string(b), "approval_limit") {
			t.Errorf("RET 5,000 above the RET limit 1,000: %d %s", st, b)
		}
		if got := status(r5); !strings.HasPrefix(got, "draft") {
			t.Errorf("RET draft changed: %s", got)
		}
		st, b = call(t, cl, f.ts.URL, "POST", base+"/sales/invoices/"+w5+"/approve", map[string]any{}, nil)
		if st != http.StatusOK {
			t.Errorf("WHO 5,000 within the WHO limit 100,000: %d %s", st, b)
		}
		r9 := f.draft(f.mix, f.ret, "CR1LIMRETSMALL", "900", false)
		if st, b := call(t, cl, f.ts.URL, "POST", base+"/sales/invoices/"+r9+"/approve", map[string]any{}, nil); st != http.StatusOK {
			t.Errorf("RET 900 within the RET limit: %d %s", st, b)
		}
	})

	t.Run("4 own records at MIXD, every record at BTWO", func(t *testing.T) {
		cl := f.login("own")
		st, b := call(t, cl, f.ts.URL, "GET", base+"/sales/invoices?pageSize=1000", nil, nil)
		if st != http.StatusOK {
			t.Fatalf("list: %d %s", st, b)
		}
		if !strings.Contains(string(b), twoSeen) {
			t.Errorf("own user does not see the BTWO invoice (broader right there)")
		}
		for _, m := range []string{retOK, mixSeen, whoSecret} {
			if strings.Contains(string(b), m) {
				t.Errorf("own user sees another user's MIXD invoice %s", m)
			}
		}
		if st, _ := call(t, cl, f.ts.URL, "GET", base+"/sales/invoices/"+retOK, nil, nil); st == http.StatusOK {
			t.Errorf("own user opens another user's MIXD invoice: %d", st)
		}
		if st, _ := call(t, cl, f.ts.URL, "GET", base+"/sales/invoices/"+twoSeen, nil, nil); st != http.StatusOK {
			t.Errorf("own user cannot open the BTWO invoice: %d", st)
		}
	})

	t.Run("5 explicit wider rights stay: an untyped view at MIXD sees WHO but cannot approve it", func(t *testing.T) {
		cl := f.login("wide")
		st, b := call(t, cl, f.ts.URL, "GET", base+"/sales/invoices?pageSize=1000", nil, nil)
		if st != http.StatusOK || !strings.Contains(string(b), whoSecret) {
			t.Errorf("wide user with an untyped view at MIXD does not see WHO: %d", st)
		}
		d := f.draft(f.mix, f.who, "CR1WIDEWHO", "10", false)
		if st, b := call(t, cl, f.ts.URL, "POST", base+"/sales/invoices/"+d+"/approve", map[string]any{}, nil); st < 400 || st >= 500 {
			t.Errorf("wide user approves WHO with a RET-only approve right: %d %s", st, b)
		}
		if got := status(d); !strings.HasPrefix(got, "draft") {
			t.Errorf("WHO draft changed: %s", got)
		}
	})

	t.Run("6 a separate report right is not narrowed by anyone's types", func(t *testing.T) {
		cl := f.login("rep")
		keys := typeRows(t, cl, f.ts.URL, base)
		whoTotal, _ := strconv.ParseFloat(keys[f.who.String()], 64)
		if whoTotal < 77777 || keys[f.ret.String()] == "" {
			t.Errorf("report right for every type, sales report by type: %v (want WHO 77777 and RET)", keys)
		}
	})

	t.Run("7 untyped setup needs a grant for every type (fail closed)", func(t *testing.T) {
		cl := f.login("ret")
		st, _ := call(t, cl, f.ts.URL, "GET", base+"/sales/customers", nil, nil)
		t.Logf("RET-only grant, customer master list: %d", st)
		if st == http.StatusOK {
			t.Errorf("a grant narrowed by type opens untyped setup (customer master): %d", st)
		}
	})

	invoices := base + "/sales/invoices"
	t.Run("CR2 owner scope by business type", func(t *testing.T) {
		uid := f.user("mixedowner")
		ownView := f.role("CR2_OWN", map[string]string{"sales.invoice": "VIEW,READ,DOWNLOAD,PRINT,CREATE"}, "sales.invoice")
		f.grant(uid, ownView, "branch_id", f.mix, f.ret)
		f.grant(uid, w, "branch_id", f.mix, f.who)
		// An old company-wide VIEW exception must not lift Retail ownership.
		f.run(`INSERT INTO user_permission_overrides(user_id,company_id,resource_id,action_id,effect,reason,granted_by)
			SELECT $1,$2,r.id,a.id,'allow','old',u.id FROM resources r,actions a,users u
			WHERE r.code='sales.invoice' AND a.code='VIEW' AND u.email='admin.cr1@example.invalid'`, uid, f.co)
		cl := f.login("mixedowner")
		for _, path := range []string{"", "?q=CR1RETOK", "/export", "/" + retOK, "/" + retOK + "/pdf"} {
			st, body := call(t, cl, f.ts.URL, "GET", invoices+path, nil, nil)
			if strings.HasPrefix(path, "/"+retOK) {
				if st != 403 && st != 404 {
					t.Errorf("foreign Retail %s returned %d", path, st)
				}
			} else if st != 200 || strings.Contains(string(body), retOK) || strings.Contains(string(body), "CR1RETOK") {
				t.Errorf("Retail scope %q leaked or invalid, HTTP %d", path, st)
			}
		}
		if st, _ := call(t, cl, f.ts.URL, "GET", invoices+"/"+whoSecret, nil, nil); st != 200 {
			t.Errorf("Wholesale control: %d", st)
		}
		st, body := call(t, cl, f.ts.URL, "POST", invoices, f.invoiceBody(f.mix, f.ret, "CR2SELF", "101"), nil)
		if st != 201 {
			t.Fatalf("own create %d %.180s", st, body)
		}
		if st, _ := call(t, cl, f.ts.URL, "GET", invoices+"/"+f24ID(body), nil, nil); st != 200 {
			t.Errorf("own read: %d", st)
		}
	})
	t.Run("CR2 preserve legacy allow while adding deny", func(t *testing.T) {
		uid := f.user("denycase")
		f.grant(uid, fullv, "company_id", f.co)
		f.run(`INSERT INTO user_permission_overrides(user_id,company_id,resource_id,action_id,effect,reason,granted_by)
 SELECT $1,$2,r.id,a.id,'allow','old',u.id FROM resources r,actions a, users u WHERE r.code='sales.invoice' AND a.code='PRINT' AND u.email='admin.cr1@example.invalid'`, uid, f.co)
		path := base + "/admin/users/" + uid.String() + "/overrides"
		old := map[string]string{"resource": "sales.invoice", "action": "PRINT", "effect": "allow", "reason": "old"}
		deny := map[string]string{"resource": "sales.invoice", "action": "READ", "effect": "deny", "reason": "restricted"}
		save := func(items ...map[string]string) int {
			st, _ := call(t, f.admin, f.ts.URL, "PUT", path, map[string]any{"overrides": items}, nil)
			return st
		}
		fingerprint := func() string {
			var v string
			if err := pool.QueryRow(ctx, `SELECT coalesce(max(md5(row_to_json(o)::text)),'') FROM user_permission_overrides o WHERE user_id=$1 AND effect='allow'`, uid).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		before := fingerprint()
		if st := save(old, deny); st != 204 {
			t.Errorf("unchanged allow plus deny: %d", st)
		}
		if st := save(deny); st != 204 {
			t.Errorf("deny only %d", st)
		}
		if before == "" || fingerprint() != before {
			t.Error("legacy allow lost or modified")
		}
		old["reason"] = "modified"
		if st := save(old, deny); st != 422 {
			t.Errorf("modified allow %d", st)
		}
		old["action"] = "DOWNLOAD"
		if st := save(old, deny); st != 422 {
			t.Errorf("new allow %d", st)
		}
		cl := f.login("denycase")
		if st, _ := call(t, cl, f.ts.URL, "GET", invoices+"/"+retOK, nil, nil); st != 403 {
			t.Errorf("deny ineffective: %d", st)
		}
	})
	t.Run("F29 email input limits", func(t *testing.T) {
		path := invoices + "/" + retOK + "/email"
		addr := "limit@example.invalid"
		for key, value := range map[string]string{
			"subject": strings.Repeat("s", 201), "message": strings.Repeat("m", 5001), "cc": strings.Repeat(addr+",", 10), "to": "invalid-address",
		} {
			body := map[string]string{"to": addr}
			body[key] = value
			st, _ := call(t, f.admin, f.ts.URL, "POST", path, body, nil)
			if st != 422 || len(sink.to(addr)) != 0 {
				t.Errorf("invalid %s, status %d or unexpected SMTP traffic", key, st)
			}
		}
	})
	t.Run("CR2 invoice email gate", func(t *testing.T) {
		path := invoices + "/" + retOK + "/email"
		addr := "buyer@example.invalid"
		send := func(subject string) int {
			st, _ := call(t, f.admin, f.ts.URL, "POST", path, map[string]string{"to": addr, "subject": subject}, nil)
			return st
		}
		f.run(`ALTER TABLE audit_log ADD CONSTRAINT cr2_outage CHECK(false) NOT VALID`)
		st := send("outage")
		f.run(`ALTER TABLE audit_log DROP CONSTRAINT cr2_outage`)
		if st < 500 || len(sink.to(addr)) != 0 {
			t.Errorf("outage HTTP %d deliveries %d", st, len(sink.to(addr)))
		}
		// A reservation succeeds but the mandatory outcome write is unavailable.
		f.run(`ALTER TABLE audit_log ADD CONSTRAINT cr2_outcome CHECK(action <> 'sales.invoice_emailed') NOT VALID`)
		st = send("outcome outage")
		f.run(`ALTER TABLE audit_log DROP CONSTRAINT cr2_outcome`)
		if st < 500 || len(sink.to(addr)) != 0 {
			t.Errorf("outcome outage HTTP %d deliveries %d", st, len(sink.to(addr)))
		}
		before := len(sink.to(addr))
		if st := send("test"); st != 200 {
			t.Fatalf("send %d", st)
		}
		if st := send("test"); st != 409 {
			t.Errorf("retry %d", st)
		}
		if n := len(sink.to(addr)) - before; n != 1 {
			t.Errorf("SMTP deliveries on retry: %d", n)
		}
		if n := count(`SELECT count(*) FROM document_emails WHERE doc_id=$1 AND cardinality(cc)=0`, retOK); n != 1 {
			t.Errorf("empty CC rows: %d", n)
		}
	})

	t.Run("CR2 SMTP acceptance refusal and ambiguous reply", func(t *testing.T) {
		for _, tc := range []struct {
			addr, action       string
			status, deliveries int
		}{
			{"reject@example.invalid", "sales.invoice_email_failed", 502, 0},
			{"unknown@example.invalid", "sales.invoice_email_unconfirmed", 409, 1},
			{"noquit@example.invalid", "sales.invoice_emailed", 200, 1},
		} {
			payload := map[string]string{"to": tc.addr, "dispatchId": uuid.NewString()}
			path := invoices + "/" + retOK + "/email"
			for i, want := range []int{tc.status, 409} {
				st, _ := call(t, f.admin, f.ts.URL, "POST", path, payload, nil)
				if st != want {
					t.Errorf("SMTP %s attempt %d got %d", tc.addr, i, st)
				}
			}
			if len(sink.to(tc.addr)) != tc.deliveries {
				t.Errorf("duplicate or missing message for %s", tc.addr)
			}
			if count(`SELECT count(*) FROM audit_log WHERE action=$1 AND details->>'dispatch'=$2`, tc.action, payload["dispatchId"]) != 1 {
				t.Errorf("missing %s", tc.action)
			}
			if count(`SELECT count(*) FROM document_emails WHERE $1=ANY(recipients)`, tc.addr) != map[bool]int{true: 1, false: 0}[tc.status == 200] {
				t.Errorf("incorrect email history %s", tc.addr)
			}
		}
	})
	t.Run("CR2 SMTP accepted but history commit failed", func(t *testing.T) {
		f.run(`CREATE FUNCTION cr2_abort_commit() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'synthetic commit failure'; END $$;
 CREATE CONSTRAINT TRIGGER cr2_commit AFTER INSERT ON document_emails DEFERRABLE INITIALLY DEFERRED
 FOR EACH ROW EXECUTE FUNCTION cr2_abort_commit()`)
		defer f.run(`DROP TRIGGER cr2_commit ON document_emails; DROP FUNCTION cr2_abort_commit()`)
		addr := "commit@example.invalid"
		key := uuid.NewString()
		for i := 0; i < 2; i++ {
			st, _ := call(t, f.admin, f.ts.URL, "POST", invoices+"/"+retOK+"/email", map[string]string{"to": addr, "dispatchId": key}, nil)
			if st != 409 || len(sink.to(addr)) != 1 {
				t.Errorf("acceptance followed by commit failure %d, messages %d", st, len(sink.to(addr)))
			}
		}
		if count(`SELECT count(*) FROM audit_log WHERE action='sales.invoice_email_history_failed' AND details->>'dispatch'=$1 AND details->>'smtpAccepted'='true'`, key) != 1 ||
			count(`SELECT count(*) FROM audit_log WHERE audit_export_action(action) AND result='success' AND details->>'dispatch'=$1`, key) != 1 ||
			count(`SELECT count(*) FROM document_emails WHERE $1=ANY(recipients)`, addr) != 0 {
			t.Error("incorrect acceptance evidence or burst accounting on commit failure")
		}
	})
	t.Run("CR2 current rights after email reservation", func(t *testing.T) {
		// Simulate a committed permission change between reservation and dispatch.
		f.run(`CREATE FUNCTION cr2_change_rights() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=public AS $$
 BEGIN UPDATE users SET perm_version=perm_version+1 WHERE id=NEW.user_id;RETURN NEW;END $$;
 CREATE TRIGGER cr2_rights AFTER INSERT ON audit_log FOR EACH ROW WHEN (NEW.action='sales.invoice_email_requested') EXECUTE FUNCTION cr2_change_rights()`)
		defer f.run(`DROP TRIGGER cr2_rights ON audit_log;DROP FUNCTION cr2_change_rights()`)
		addr := "revoked@example.invalid"
		st, _ := call(t, f.admin, f.ts.URL, "POST", invoices+"/"+retOK+"/email", map[string]string{"to": addr}, nil)
		if st != 409 || len(sink.to(addr)) != 0 {
			t.Errorf("revoked before SMTP %d, messages %d", st, len(sink.to(addr)))
		}
	})
	t.Run("CR2 mixed burst and concurrent email retries", func(t *testing.T) {
		uid := f.user("emailcase")
		f.grant(uid, w, "branch_id", f.mix, f.ret)
		cl := f.login("emailcase")
		addr := "burst@example.invalid"
		payload := map[string]string{"to": addr, "cc": "copy@example.invalid", "dispatchId": uuid.NewString()}
		post := func(id string) int {
			st, _ := call(t, cl, f.ts.URL, "POST", invoices+"/"+id+"/email", payload, nil)
			return st
		}
		if st := post(whoSecret); st != 403 && st != 404 {
			t.Fatalf("wrong type %d", st)
		}
		ch := make(chan int, 2)
		for i := 0; i < 2; i++ {
			go func() { ch <- post(retOK) }()
		}
		one, two := <-ch, <-ch
		if !((one == 200 && two == 409) || (one == 409 && two == 200)) || len(sink.to(addr)) != 1 || len(sink.to("copy@example.invalid")) != 1 {
			t.Fatalf("parallel retry: %d %d", one, two)
		}
		f.run(`INSERT INTO audit_log(user_id,company_id,action,result) SELECT $1,$2,'reports.exported','success' FROM generate_series(1,18)`, uid, f.co)
		payload["dispatchId"] = uuid.NewString()
		if st := post(retOK); st != 200 {
			t.Fatalf("20th export %d", st)
		}
		payload["dispatchId"] = uuid.NewString()
		if st := post(retOK); st != 429 || len(sink.to(addr)) != 2 {
			t.Fatalf("21st export %d deliveries %d", st, len(sink.to(addr)))
		}
	})
	t.Run("no unscoped approval exception", func(t *testing.T) {
		giver, recipient := f.user("limitedadmin"), f.user("limitedrecipient")
		manager := f.role("CR_LIMITED_ADMIN", map[string]string{"admin.user": "VIEW,READ,EDIT"})
		f.grant(giver, manager, "company_id", f.co)
		f.grant(giver, lret, "company_id", f.co)
		f.grant(recipient, fullv, "company_id", f.co)
		f.grant(recipient, lret, "branch_id", f.mix)
		path := base + "/admin/users/" + recipient.String() + "/overrides"
		body := map[string]any{"overrides": []map[string]string{{"resource": "sales.invoice", "action": "APPROVE", "effect": "allow", "reason": "synthetic"}}}
		st, _ := call(t, f.login("limitedadmin"), f.ts.URL, "PUT", path, body, nil)
		if st != 422 || count(`SELECT count(*) FROM user_permission_overrides WHERE user_id=$1`, recipient) != 0 {
			t.Errorf("limited admin must not grant unlimited company approval: HTTP %d", st)
		}
		// Existing rows cannot lift a role ceiling or extend it to another branch.
		f.run(`INSERT INTO user_permission_overrides(user_id,company_id,resource_id,action_id,effect,reason,granted_by)
			SELECT $1,$2,r.id,a.id,'allow','synthetic',$3 FROM resources r,actions a WHERE r.code='sales.invoice' AND a.code='APPROVE'
			ON CONFLICT DO NOTHING`, recipient, f.co, giver)
		client := f.login("limitedrecipient")
		for _, tc := range []struct {
			branch       uuid.UUID
			mark, amount string
			permitted    bool
		}{
			{f.mix, "CRCAP", "5000", false}, {f.two, "CROTHER", "900", false}, {f.mix, "CRCONTROL", "900", true},
		} {
			id := f.draft(tc.branch, f.ret, tc.mark, tc.amount, false)
			before := status(id)
			st, _ := call(t, client, f.ts.URL, "POST", invoices+"/"+id+"/approve", map[string]any{}, nil)
			if tc.permitted {
				if st != 200 {
					t.Errorf("in-scope approval %s: HTTP %d", tc.mark, st)
				}
			} else if (st != 403 && st != 404) || status(id) != before {
				t.Errorf("legacy Allow widened rights for %s: HTTP %d", tc.mark, st)
			}
		}
	})
	t.Run("approval delegation respects role ceilings", func(t *testing.T) {
		editor, other := f.user("delegate"), f.user("delegateother")
		manager := f.role("DELEGATE_ADMIN", map[string]string{"admin.user": "VIEW,READ,CREATE,EDIT", "admin.role": "VIEW,READ,EDIT,CREATE"})
		f.grant(editor, manager, "company_id", f.co)
		f.grant(editor, lret, "company_id", f.co)
		f.grant(editor, lwho, "branch_id", f.two)
		f.grant(other, fullv, "company_id", f.co)
		client := f.login("delegate")
		admin := base + "/admin"
		roles := admin + "/roles"
		limited := f.role("DELEGATE_CAP", map[string]string{"sales.invoice": "VIEW,READ,APPROVE"})
		uncapped := f.role("DELEGATE_NONE", map[string]string{"sales.invoice": "VIEW,READ,APPROVE"})
		empty := f.role("DELEGATE_EMPTY", map[string]string{"sales.invoice": "VIEW,READ"})
		for _, id := range []uuid.UUID{limited, uncapped, empty} {
			f.run(`UPDATE roles SET company_id=$1 WHERE id=$2`, f.co, id)
		}
		f.run(`INSERT INTO role_approval_limits(role_id,resource_id,max_amount) SELECT $1,id,900 FROM resources WHERE code='sales.invoice'`, limited)
		request := func(label, method, path string, body any, want int) []byte {
			t.Helper()
			st, b := call(t, client, f.ts.URL, method, path, body, nil)
			if st != want {
				t.Errorf("%s: HTTP %d, want %d", label, st, want)
			}
			return b
		}
		grant := func(id uuid.UUID, level string, target uuid.UUID) map[string]any {
			return map[string]any{"userId": other, "roleId": id, "level": level, "targetId": target, "allTypes": true}
		}
		var options struct {
			Roles []struct {
				ID        uuid.UUID
				AllowedAt []string
			}
		}
		if err := json.Unmarshal(request("options", "GET", admin+"/grant-options", nil, 200), &options); err != nil {
			t.Fatal(err)
		}
		allowed := map[uuid.UUID]map[string]bool{}
		for _, item := range options.Roles {
			allowed[item.ID] = map[string]bool{}
			for _, k := range item.AllowedAt {
				allowed[item.ID][k] = true
			}
		}
		if len(allowed[uncapped]) > 0 || allowed[lwho]["company:"+f.co.String()] || !allowed[lwho]["branch:"+f.two.String()] || !allowed[limited]["company:"+f.co.String()] {
			t.Error("grant choices do not match approval authority")
		}
		var detail struct {
			Limits []struct {
				Resource  string
				CanSet    bool
				EditorMax string
			}
		}
		if err := json.Unmarshal(request("limits", "GET", roles+"/"+empty.String(), nil, 200), &detail); err != nil {
			t.Fatal(err)
		}
		shown := false
		for _, v := range detail.Limits {
			if v.Resource == "sales.invoice" && v.CanSet && v.EditorMax == "1000.00" {
				shown = true
			}
		}
		if !shown {
			t.Error("cannot set a bounded limit before enabling Approve")
		}
		request("higher role", "POST", admin+"/grants", grant(lwho, "company", f.co), 403)
		request("unlimited role", "POST", admin+"/grants", grant(uncapped, "company", f.co), 403)
		request("branch mismatch", "POST", admin+"/grants", grant(lwho, "branch", f.mix), 403)
		if count(`SELECT count(*) FROM role_assignments WHERE user_id=$1 AND role_id IN ($2,$3)`, other, lwho, uncapped) != 0 {
			t.Error("rejected grant was written")
		}
		request("invite unlimited", "POST", admin+"/users", map[string]any{"fullName": "Synthetic invite", "email": "overcap@example.invalid", "roleId": uncapped, "level": "company", "targetId": f.co, "allTypes": true}, 403)
		if count(`SELECT count(*) FROM users WHERE email='overcap@example.invalid'`) != 0 {
			t.Error("blocked invite created a user")
		}
		request("copy over cap", "POST", roles, map[string]any{"code": "TOOHIGH", "name": "Excess", "copyFrom": lwho}, 403)
		request("copy limited", "POST", roles, map[string]any{"code": "COPYCAP", "name": "Bounded", "copyFrom": limited}, 201)
		if count(`SELECT count(*) FROM roles r JOIN role_approval_limits l ON l.role_id=r.id JOIN resources s ON s.id=l.resource_id WHERE r.code='COPYCAP' AND s.code='sales.invoice' AND l.max_amount=900`) != 1 {
			t.Error("copy lost its ceiling")
		}
		change := func(id uuid.UUID, amount string, want int) {
			values := map[string]string{}
			if amount != "omit" {
				values["sales.invoice"] = amount
			}
			request("limit "+amount, "PUT", roles+"/"+id.String()+"/limits", map[string]any{"limits": values}, want)
		}
		change(limited, "1000.01", 403)
		change(limited, "", 403)
		change(limited, "omit", 403)
		if count(`SELECT count(*) FROM role_approval_limits WHERE role_id=$1 AND max_amount=900`, limited) != 1 {
			t.Error("blocked edit changed ceiling")
		}
		change(limited, "1000", 200)
		request("valid equal role", "POST", admin+"/grants", grant(limited, "company", f.co), 201)
		request("valid branch higher ceiling", "POST", admin+"/grants", grant(lwho, "branch", f.two), 201)
		perm := map[string]any{"permissions": map[string][]string{"sales.invoice": {"VIEW", "READ", "APPROVE"}}}
		request("add unlimited approval", "PUT", roles+"/"+empty.String()+"/permissions", perm, 403)
		change(empty, "850", 200)
		request("add limited approval", "PUT", roles+"/"+empty.String()+"/permissions", perm, 200)
		// The explicit Deny must also prevent onward delegation via an otherwise valid role.
		f.run(`INSERT INTO user_permission_overrides(user_id,company_id,resource_id,action_id,effect,reason,granted_by)
			SELECT $1,$2,r.id,a.id,'deny','synthetic denial',$3 FROM resources r,actions a WHERE r.code='sales.invoice' AND a.code='APPROVE'`, editor, f.co, other)
		request("deny blocks delegation", "POST", admin+"/grants", grant(empty, "company", f.co), 403)
		if st, _ := call(t, f.admin, f.ts.URL, "POST", admin+"/grants", grant(uncapped, "company", f.co), nil); st != 201 {
			t.Errorf("superadmin unlimited control: %d", st)
		}
	})
	t.Run("own delegation preserves record scope and ceiling", func(t *testing.T) {
		const res = "sales.invoice"
		admin := base + "/admin"
		roles := admin + "/roles"
		makeRole := func(code, bits string, limited bool, cap int) uuid.UUID {
			var records []string
			if limited {
				records = []string{res}
			}
			id := f.role(code, map[string]string{res: bits}, records...)
			f.run(`UPDATE roles SET company_id=$1 WHERE id=$2`, f.co, id)
			if cap > 0 {
				f.run(`INSERT INTO role_approval_limits(role_id,resource_id,max_amount) SELECT $1,id,$2 FROM resources WHERE code='sales.invoice'`, id, cap)
			}
			return id
		}
		const actions = "VIEW,READ,APPROVE"
		manager := f.role("OWN_MGR", map[string]string{"admin.user": "VIEW,READ,CREATE,EDIT", "admin.role": "VIEW,READ,EDIT,CREATE"})
		editor := func(name string, ids ...uuid.UUID) *http.Client {
			uid := f.user(name)
			f.grant(uid, manager, "company_id", f.co)
			for _, id := range ids {
				f.grant(uid, id, "company_id", f.co)
			}
			return f.login(name)
		}
		bounded := makeRole("OWN_BOUND", actions, true, 1000)
		unlimited := makeRole("OWN_INF", actions, true, 0)
		limited := editor("ownbounded", bounded)
		unbound := editor("ownunbounded", unlimited)
		mixed := editor("ownmixed", unlimited, lret)
		target := makeRole("OWN_ALL", actions, false, 1000)
		peer := makeRole("OWN_PEER", "VIEW,READ", true, 900)
		empty := makeRole("OWN_EMPTY", "", false, 1000)
		recipient, holder := f.user("ownrecipient"), f.user("ownholder")
		f.grant(recipient, ownRole, "company_id", f.co)
		f.grant(holder, target, "company_id", f.co)
		request := func(cl *http.Client, method, path string, body any, want int) []byte {
			t.Helper()
			st, b := call(t, cl, f.ts.URL, method, path, body, nil)
			if st != want {
				t.Errorf("%s %s: HTTP %d, want %d", method, path, st, want)
			}
			return b
		}
		rolePath := func(id uuid.UUID) string { return roles + "/" + id.String() }
		grant := func(uid, id uuid.UUID) map[string]any {
			return map[string]any{"userId": uid, "roleId": id, "level": "company", "targetId": f.co, "allTypes": true}
		}
		invite := func(id uuid.UUID, email string) map[string]any {
			return map[string]any{"fullName": "Synthetic invite", "email": email, "roleId": id, "level": "company", "targetId": f.co, "allTypes": true}
		}
		perm := map[string]any{"permissions": map[string][]string{res: {"VIEW", "READ", "APPROVE"}}}
		limits := func(value string) map[string]any {
			v := map[string]string{}
			if value != "omit" {
				v[res] = value
			}
			return map[string]any{"limits": v}
		}
		var options struct {
			Roles []struct {
				ID        uuid.UUID
				AllowedAt []string
			}
		}
		if err := json.Unmarshal(request(limited, "GET", admin+"/grant-options", nil, 200), &options); err != nil {
			t.Fatal(err)
		}
		allowed := map[uuid.UUID]bool{}
		for _, r := range options.Roles {
			for _, node := range r.AllowedAt {
				if node == "company:"+f.co.String() {
					allowed[r.ID] = true
				}
			}
		}
		if allowed[target] || !allowed[peer] || allowed[unlimited] {
			t.Error("grant options lost record scope or ceiling")
		}
		checkBound := func(cl *http.Client, id uuid.UUID, can bool, max string) {
			t.Helper()
			var detail struct {
				Modules []struct {
					Resources []struct {
						Code      string
						Grantable []string
					}
				}
				Limits []struct {
					Resource, EditorMax string
					CanSet              bool
				}
			}
			if err := json.Unmarshal(request(cl, "GET", rolePath(id), nil, 200), &detail); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, m := range detail.Modules {
				for _, r := range m.Resources {
					if r.Code == res {
						found = true
						if strings.Contains(strings.Join(r.Grantable, ","), "APPROVE") != can {
							t.Error("approval picker lost scope")
						}
					}
				}
			}
			if !found {
				t.Error("missing invoice screen")
			}
			for _, l := range detail.Limits {
				if l.Resource == res {
					if l.CanSet != can || l.EditorMax != max {
						t.Errorf("editor bound = %v/%s, want %v/%s", l.CanSet, l.EditorMax, can, max)
					}
					return
				}
			}
			t.Error("missing approval setting")
		}
		checkBound(limited, target, false, "")
		checkBound(limited, peer, true, "1000.00")
		checkBound(mixed, target, true, "1000.00")
		small := f.draft(f.mix, f.ret, "OWNSMALL", "100", false)
		big := f.draft(f.mix, f.ret, "OWNBIG", "1500", false)
		startSmall, startBig := status(small), status(big)
		recipientClient, holderClient := f.login("ownrecipient"), f.login("ownholder")
		for _, cl := range []*http.Client{limited, unbound, recipientClient} {
			request(cl, "GET", invoices+"/"+small, nil, 404)
		}
		approve := func(cl *http.Client, id string, want int) {
			t.Helper()
			b := request(cl, "POST", invoices+"/"+id+"/approve", map[string]any{}, want)
			if want == 403 && !strings.Contains(string(b), "approval_limit") {
				t.Error("expected approval_limit")
			}
		}
		approve(holderClient, big, 403)
		request(limited, "POST", admin+"/grants", grant(recipient, target), 403)
		request(limited, "POST", admin+"/users", invite(target, "ownall@example.invalid"), 403)
		request(limited, "POST", roles, map[string]any{"code": "OWNBAD", "name": "Broad copy", "copyFrom": target}, 403)
		request(limited, "PUT", rolePath(empty)+"/permissions", perm, 403)
		if count(`SELECT count(*) FROM role_assignments WHERE user_id=$1`, recipient) != 1 ||
			count(`SELECT count(*) FROM users WHERE email='ownall@example.invalid'`) != 0 ||
			count(`SELECT count(*) FROM roles WHERE code='OWNBAD'`) != 0 ||
			count(`SELECT count(*) FROM role_permissions WHERE role_id=$1`, empty) != 0 {
			t.Error("denied operation persisted")
		}
		request(recipientClient, "GET", invoices+"/"+small, nil, 404)
		request(recipientClient, "POST", invoices+"/"+small+"/approve", map[string]any{}, 403)
		for _, cl := range []*http.Client{unbound, mixed} {
			for _, amount := range []string{"1000.01", "", "omit"} {
				request(cl, "PUT", rolePath(target)+"/limits", limits(amount), 403)
			}
		}
		if count(`SELECT count(*) FROM role_approval_limits WHERE role_id=$1 AND max_amount=1000`, target) != 1 {
			t.Error("lost approval ceiling")
		}
		approve(holderClient, big, 403)
		if status(small) != startSmall || status(big) != startBig {
			t.Error("third-party invoice changed")
		}
		// Matching own authority can be delegated, including through a copy and an invite.
		request(limited, "PUT", rolePath(peer)+"/limits", limits("1000"), 200)
		request(limited, "PUT", rolePath(peer)+"/permissions", perm, 200)
		request(limited, "POST", roles, map[string]any{"code": "OWNGOOD", "name": "Scoped copy", "copyFrom": peer}, 201)
		request(limited, "POST", admin+"/users", invite(peer, "ownok@example.invalid"), 201)
		request(limited, "POST", admin+"/grants", grant(recipient, peer), 201)
		request(limited, "PUT", rolePath(peer)+"/own", map[string]any{"resources": []string{}}, 403)
		request(limited, "PUT", rolePath(peer)+"/permissions", map[string]any{"permissions": map[string][]string{res: {"READ", "APPROVE"}}}, 403)
		request(mixed, "PUT", rolePath(unlimited)+"/own", map[string]any{"resources": []string{}}, 403)
		if count(`SELECT count(*) FROM role_permissions p JOIN roles r ON p.role_id=r.id JOIN role_approval_limits l ON l.role_id=r.id AND l.resource_id=p.resource_id WHERE r.code IN ('OWNGOOD','OWN_PEER') AND p.scope='own' AND l.max_amount=1000`) != 6 {
			t.Error("copy or edit changed ownership or limit")
		}
		request(recipientClient, "GET", invoices+"/"+small, nil, 404)
		approve(recipientClient, small, 404)

		// A separate unrestricted VIEW lifts runtime ownership for that
		// resource. Never compose it with a stronger own-only approval.
		viewer := f.user("ownviewer")
		f.grant(viewer, fullv, "company_id", f.co)
		request(unbound, "POST", admin+"/grants", grant(viewer, unlimited), 403)
		request(unbound, "POST", admin+"/users", invite(unlimited, "ownviewer.cr1@example.invalid"), 403)
		if count(`SELECT count(*) FROM role_assignments WHERE user_id=$1`, viewer) != 1 {
			t.Error("own approval escaped via another role")
		}
		viewerClient := f.login("ownviewer")
		request(viewerClient, "POST", invoices+"/"+big+"/approve", map[string]any{}, 403)
		// The reverse order must be safe too.
		request(unbound, "POST", admin+"/grants", grant(recipient, unlimited), 201)
		request(mixed, "POST", admin+"/grants", grant(recipient, fullv), 403)
		request(recipientClient, "GET", invoices+"/"+big, nil, 404)
		cross := makeRole("OWN_CROSS", "VIEW,READ", true, 1000)
		f.grant(viewer, cross, "company_id", f.co)
		request(unbound, "PUT", rolePath(cross)+"/permissions", perm, 403)
		request(mixed, "PUT", rolePath(cross)+"/permissions", perm, 200)
		request(unbound, "PUT", rolePath(cross)+"/limits", limits("omit"), 403)
		approve(viewerClient, big, 403)
		if status(big) != startBig {
			t.Error("mixed roles widened approval")
		}
		approve(holderClient, small, 200)
		request(mixed, "PUT", rolePath(cross)+"/own", map[string]any{"resources": []string{}}, 200)
		// Independent branches and disjoint business types do not combine.
		branchGrant := func(uid, id, branch uuid.UUID, typ ...uuid.UUID) map[string]any {
			g := grant(uid, id)
			g["level"], g["targetId"] = "branch", branch
			if len(typ) > 0 {
				g["types"], g["allTypes"] = typ, false
			}
			return g
		}
		split := f.user("ownsplit")
		f.grant(split, fullv, "branch_id", f.two)
		request(unbound, "POST", admin+"/grants", branchGrant(split, unlimited, f.mix), 201)
		request(unbound, "POST", admin+"/grants", branchGrant(split, unlimited, f.two), 403)
		typed := f.user("owntyped")
		f.grant(typed, fullv, "branch_id", f.mix, f.who)
		request(unbound, "POST", admin+"/grants", branchGrant(typed, unlimited, f.mix, f.ret), 201)
		request(unbound, "POST", admin+"/grants", branchGrant(typed, bounded, f.mix, f.who), 403)
	})
}
