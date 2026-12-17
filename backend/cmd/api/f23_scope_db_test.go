package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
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
	"spjerp/internal/testdb"
)

// TestF23ScopeModes is the database evidence for F23 (docs/F23_SCOPE_MODES.md). On a fresh
// disposable database with synthetic data only, it serves the real API first with the operational
// scope rule off (today's default) and then enforced, inside this test process only: no live
// setting is read or changed. Company COMS has types RETAIL_GOODS (primary) and BULK_GOODS;
// branch UNM1 has no mapping, ONE1 is mapped to BULK_GOODS only, TWO1 to both, and HO01 is an
// admin-only head office with no mapping (G2). It shows, mode by mode, what an entry does at each
// branch, that a refused entry leaves no document and uses no number, that a separate read or
// report grant cannot write, that a type-only grant needs review when enforced, and the read-only
// impact report an administrator runs before enforcing.
func TestF23ScopeModes(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f23_scope_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F23 scope modes"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// The mode is process-wide; put today's default back whatever happens.
	t.Cleanup(func() {
		opscope.SetEnforce(false)
		authz.OperationalScope = func() string { return "off" }
	})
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

	g, cat, sub, retail, bulk := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNS', 'Synthetic group')`, g)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'GENERAL_TRADE', 'General trade')`, cat, g)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GOODS', 'Goods')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $3, 'RETAIL_GOODS', 'Retail goods'), ($2, $3, 'BULK_GOODS', 'Bulk goods')`, retail, bulk, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'sales', 'inventory', 'reports', 'finance')`, cat)
	co := uuid.New()
	insertCompany(t, pool, co, g, "COMS", "Synthetic Stores", retail)
	run(`INSERT INTO company_business_types (company_id, business_type_id) VALUES ($1, $2)`, co, bulk)
	run(`UPDATE companies SET tax_id = '20AAAAA0000A1Z5' WHERE id = $1`, co)
	branch := func(code, kind string, types ...uuid.UUID) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g, code)
		run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $4, $5,
			'{"line1": "1 Synthetic Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}')`, id, co, loc, code, kind)
		for _, ty := range types {
			run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, id, co, ty)
		}
		return id
	}
	unm := branch("UNM1", "branch")
	one := branch("ONE1", "branch", bulk)
	two := branch("TWO1", "branch", retail, bulk)
	ho := branch("HO01", "head_office")

	role := func(code string, perms map[string][]string) uuid.UUID {
		id := uuid.New()
		run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, id, g, code)
		for res, acts := range perms {
			run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
				SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = $2 AND a.code = ANY($3)`, id, res, acts)
		}
		return id
	}
	entry := role("SALES_ENTRY", map[string][]string{"sales.invoice": {"VIEW", "READ", "CREATE", "EDIT"}, "sales.customer": {"VIEW", "READ", "CREATE"}, "inventory.item": {"VIEW", "READ", "CREATE"}})
	fin := role("FIN_ENTRY", map[string][]string{"finance.account": {"VIEW", "READ", "CREATE"}, "finance.journal": {"VIEW", "READ", "CREATE"}})
	reader := role("SALES_READ", map[string][]string{"sales.invoice": {"VIEW", "READ"}, "reports.sales": {"VIEW"}})
	const password = "Synthetic-F23-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	user := func(key, col string, r uuid.UUID, at uuid.UUID) {
		id := uuid.New()
		run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, id, key+".f23@example.invalid", "Synthetic "+key, hash)
		run(`INSERT INTO role_assignments (id, user_id, role_id, `+col+`) VALUES ($1, $2, $3, $4)`, uuid.New(), id, r, at)
	}
	user("clerk", "company_id", entry, co)
	user("reader", "company_id", reader, co)
	user("typeonly", "business_type_id", entry, bulk)
	user("accountant", "company_id", fin, co)
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f23@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)

	serve := func(mode string) (*httptest.Server, func(string) *http.Client) {
		t.Helper()
		t.Setenv("DATABASE_URL", dbURL)
		t.Setenv("JWT_SECRET", "f23-scope-test-secret-0123456789abcdef")
		t.Setenv("APP_ENV", "development")
		t.Setenv("BACKUP_DIR", t.TempDir())
		t.Setenv("OPERATIONAL_SCOPE", mode)
		cfg, err := config.Load("does-not-exist.env")
		if err != nil {
			t.Fatal(err)
		}
		srv, err := newServer(cfg, pool, time.Minute, "")
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(srv.router)
		return ts, func(key string) *http.Client {
			jar, _ := cookiejar.New(nil)
			cl := &http.Client{Jar: jar}
			if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": key + ".f23@example.invalid", "password": password}, nil); st != 200 {
				t.Fatalf("login %s: %d %s", key, st, b)
			}
			return cl
		}
	}
	base := "/c/" + co.String()
	idOf := func(b []byte) string {
		var x struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(b, &x)
		return x.ID
	}
	codeOf := func(b []byte) string {
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
			Code string `json:"code"`
		}
		_ = json.Unmarshal(b, &e)
		return e.Error.Code + e.Code
	}

	// Master data through the API, in the default mode.
	ts, login := serve("off")
	clerk := login("clerk")
	st, b := call(t, clerk, ts.URL, "POST", base+"/inventory/items", map[string]any{"code": "F23ITEM", "name": "Synthetic item", "kind": "goods",
		"hsn": "7306", "unit": "NOS", "salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0"}, nil)
	if st != http.StatusCreated {
		t.Fatalf("item: %d %s", st, b)
	}
	item := idOf(b)
	st, b = call(t, clerk, ts.URL, "POST", base+"/sales/customers", map[string]any{"code": "F23CUST", "name": "Synthetic customer", "stateCode": "20",
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30}, nil)
	if st != http.StatusCreated {
		t.Fatalf("customer: %d %s", st, b)
	}
	cust := idOf(b)
	today := time.Now().Format("2006-01-02")
	invoice := func(cl *http.Client, url string, br uuid.UUID, typ *uuid.UUID) (int, string, string) {
		t.Helper()
		body := map[string]any{"branchId": br.String(), "customerId": cust, "invoiceDate": today, "dueDate": today,
			"lines": []map[string]any{{"itemId": item, "description": "Synthetic line", "hsn": "7306", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18"}}}
		if typ != nil {
			body["businessTypeId"] = typ.String()
		}
		st, b := call(t, cl, url, "POST", base+"/sales/invoices", body, nil)
		var x struct {
			BusinessTypeID string `json:"businessTypeId"`
		}
		_ = json.Unmarshal(b, &x)
		if st == http.StatusCreated && x.BusinessTypeID == "" {
			_ = pool.QueryRow(ctx, `SELECT business_type_id::text FROM sales_invoices WHERE id = $1`, idOf(b)).Scan(&x.BusinessTypeID)
		}
		return st, codeOf(b), x.BusinessTypeID
	}
	typeName := map[string]string{retail.String(): "RETAIL_GOODS", bulk.String(): "BULK_GOODS", "": "none"}
	type cell struct {
		label  string
		br     uuid.UUID
		typ    *uuid.UUID
		off    string // expected "status type-or-code" with the rule off
		enf    string // and enforced
		offTyp string
	}
	cells := []cell{
		{label: "unmapped branch, no type", br: unm, off: "201 RETAIL_GOODS", enf: "422 branch_not_ready"},
		{label: "unmapped branch, type BULK_GOODS", br: unm, typ: &bulk, off: "201 BULK_GOODS", enf: "422 branch_not_ready"},
		{label: "admin-only head office, no type", br: ho, off: "201 RETAIL_GOODS", enf: "422 branch_not_ready"},
		{label: "branch mapped to BULK_GOODS only, no type", br: one, off: "201 RETAIL_GOODS", enf: "201 BULK_GOODS"},
		{label: "branch mapped to BULK_GOODS only, type RETAIL_GOODS", br: one, typ: &retail, off: "201 RETAIL_GOODS", enf: "422 *"},
		{label: "branch mapped to both, no type", br: two, off: "201 RETAIL_GOODS", enf: "422 *"},
		{label: "branch mapped to both, type BULK_GOODS", br: two, typ: &bulk, off: "201 BULK_GOODS", enf: "201 BULK_GOODS"},
	}
	result := func(st int, code, typ string) string {
		if st == http.StatusCreated {
			return "201 " + typeName[typ]
		}
		return strings.TrimSpace(strconv.Itoa(st) + " " + code)
	}
	match := func(got, want string) bool {
		if strings.HasSuffix(want, " *") {
			return strings.HasPrefix(got, strings.TrimSuffix(want, "*"))
		}
		return got == want
	}
	numbers := func() int {
		return count(`SELECT coalesce(sum(next_no), 0)::int FROM number_series WHERE company_id = $1`, co)
	}

	t.Run("1 rule off (today's default): every branch takes the entry; a missing type falls back to the primary", func(t *testing.T) {
		for _, c := range cells {
			st, code, typ := invoice(clerk, ts.URL, c.br, c.typ)
			got := result(st, code, typ)
			if !match(got, c.off) {
				t.Errorf("off, %s: %s, want %s", c.label, got, c.off)
			}
			t.Logf("off      | %-50s | %s", c.label, got)
		}
		reader := login("reader")
		if st, _ := call(t, reader, ts.URL, "GET", base+"/sales/invoices", nil, nil); st != 200 {
			t.Errorf("off, reader lists invoices: %d", st)
		}
		if st, _ := call(t, reader, ts.URL, "GET", base+"/reports/sales", nil, nil); st != 200 {
			t.Errorf("off, reader opens the sales report: %d", st)
		}
		if st, code, _ := invoice(reader, ts.URL, two, &bulk); st != http.StatusForbidden {
			t.Errorf("off, reader writes: %d %s, want 403", st, code)
		}
		if st, code, _ := invoice(login("typeonly"), ts.URL, one, &bulk); st != http.StatusCreated {
			t.Errorf("off, type-only grant: %d %s, want 201 (today's reach; review needed)", st, code)
		}
	})
	ts.Close()

	// The read-only impact report an administrator runs before enforcing.
	t.Run("2 impact report before enforcing: read only, lists what enforcement would refuse", func(t *testing.T) {
		psql := "psql"
		if bin := os.Getenv("SPJ_PG_BIN"); bin != "" {
			psql = filepath.Join(bin, "psql")
		}
		before := count(`SELECT count(*) FROM sales_invoices`) + count(`SELECT count(*) FROM branch_business_types`) + count(`SELECT count(*) FROM role_assignments`)
		out, err := exec.Command(psql, "-X", "-v", "ON_ERROR_STOP=1", "-d", dbURL, "-f", "../../../scripts/operational-scope-review.sql").CombinedOutput()
		if err != nil {
			t.Fatalf("review script: %v\n%s", err, out)
		}
		text := string(out)
		for _, want := range []string{"UNM1", "HO01", "typeonly.f23@example.invalid"} {
			if !strings.Contains(text, want) {
				t.Errorf("the impact report does not list %s:\n%s", want, text)
			}
		}
		after := count(`SELECT count(*) FROM sales_invoices`) + count(`SELECT count(*) FROM branch_business_types`) + count(`SELECT count(*) FROM role_assignments`)
		if after != before {
			t.Fatal("the impact report changed rows")
		}
		t.Logf("impact report:\n%s", text)
	})

	ts, login = serve("enforce")
	defer ts.Close()
	clerk = login("clerk")

	t.Run("3 rule enforced: empty mapping permits setup but no business entry; no silent primary substitution", func(t *testing.T) {
		var perm struct {
			Mode string `json:"operationalScope"`
		}
		_, pb := call(t, clerk, ts.URL, "GET", base+"/me/permissions", nil, nil)
		_ = json.Unmarshal(pb, &perm)
		if perm.Mode != "enforce" {
			t.Fatalf("permission answer reports mode %q", perm.Mode)
		}
		for _, c := range cells {
			docs, nums := count(`SELECT count(*) FROM sales_invoices`), numbers()
			st, code, typ := invoice(clerk, ts.URL, c.br, c.typ)
			got := result(st, code, typ)
			if !match(got, c.enf) {
				t.Errorf("enforce, %s: %s, want %s", c.label, got, c.enf)
			}
			if st != http.StatusCreated && (count(`SELECT count(*) FROM sales_invoices`) != docs || numbers() != nums) {
				t.Errorf("enforce, %s: the refused entry left a document or used a number", c.label)
			}
			if st == http.StatusCreated && typ == retail.String() && c.typ == nil {
				t.Errorf("enforce, %s: the primary type was used without a choice", c.label)
			}
			t.Logf("enforce  | %-50s | %s", c.label, got)
		}
		// Setup still works while the mapping is empty: a company master can be added, and an
		// administrator maps the branch; only then does the entry go through.
		if st, b := call(t, clerk, ts.URL, "POST", base+"/sales/customers", map[string]any{"code": "F23CUS2", "name": "Synthetic customer 2", "stateCode": "20",
			"address": map[string]string{"line1": "2 Synthetic Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30}, nil); st != http.StatusCreated {
			t.Errorf("enforce, company master: %d %s", st, b)
		}
		admin := login("admin")
		if st, b := call(t, admin, ts.URL, "PUT", base+"/admin/branches/"+unm.String(), map[string]any{"code": "UNM1", "name": "UNM1", "kind": "branch",
			"address": map[string]string{"line1": "1 Synthetic Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"},
			"typeIds": []string{bulk.String()}}, nil); st != http.StatusNoContent {
			t.Fatalf("enforce, administrator maps UNM1: %d %s", st, b)
		}
		if st, code, typ := invoice(clerk, ts.URL, unm, nil); st != http.StatusCreated || typ != bulk.String() {
			t.Errorf("enforce, UNM1 after mapping: %d %s %s, want 201 BULK_GOODS", st, code, typeName[typ])
		}
		t.Logf("enforce  | %-50s | 201 BULK_GOODS", "UNM1 after an administrator maps BULK_GOODS")
	})

	t.Run("4 a separate read or report grant cannot write in either mode", func(t *testing.T) {
		reader := login("reader")
		if st, _ := call(t, reader, ts.URL, "GET", base+"/sales/invoices", nil, nil); st != 200 {
			t.Errorf("enforce, reader lists invoices: %d", st)
		}
		if st, _ := call(t, reader, ts.URL, "GET", base+"/reports/sales", nil, nil); st != 200 {
			t.Errorf("enforce, reader opens the sales report (reports are not narrowed by the rule): %d", st)
		}
		docs := count(`SELECT count(*) FROM sales_invoices`)
		if st, code, _ := invoice(reader, ts.URL, two, &bulk); st != http.StatusForbidden {
			t.Errorf("enforce, reader writes: %d %s, want 403", st, code)
		}
		if count(`SELECT count(*) FROM sales_invoices`) != docs {
			t.Error("a refused write left a document")
		}
	})

	t.Run("5 a right from a type grant alone needs review when enforced, and writes nothing", func(t *testing.T) {
		docs, nums := count(`SELECT count(*) FROM sales_invoices`), numbers()
		st, code, _ := invoice(login("typeonly"), ts.URL, one, &bulk)
		if st != http.StatusForbidden || code != "access_review" {
			t.Errorf("enforce, type-only grant: %d %s, want 403 access_review", st, code)
		}
		if count(`SELECT count(*) FROM sales_invoices`) != docs || numbers() != nums {
			t.Error("the refused entry left a document or used a number")
		}
	})

	t.Run("6 G6a and G6b are outside the rule: a common expense at the unmapped head office, company and branch bank accounts side by side", func(t *testing.T) {
		acc := login("accountant")
		account := func(code, name, group string) string {
			st, b := call(t, acc, ts.URL, "POST", base+"/finance/accounts", map[string]any{"code": code, "name": name, "group": group}, nil)
			if st != http.StatusCreated {
				t.Fatalf("account %s: %d %s", code, st, b)
			}
			return idOf(b)
		}
		common := account("BNKCO", "Company common bank", "cash_bank")
		branchBank := account("BNKONE", "ONE1 branch bank", "cash_bank")
		expense := account("EXPCOM", "Common office expense", "indirect_expenses")
		journal := func(br uuid.UUID, bank, narration string) int {
			st, b := call(t, acc, ts.URL, "POST", base+"/finance/journals", map[string]any{"branchId": br.String(), "date": today, "narration": narration,
				"lines": []map[string]any{{"accountId": expense, "debit": "3000"}, {"accountId": bank, "credit": "3000"}}}, nil)
			if st != http.StatusCreated {
				t.Logf("journal %s: %d %s", narration, st, b)
			}
			return st
		}
		if st := journal(ho, common, "Synthetic common rent, once at head office"); st != http.StatusCreated {
			t.Errorf("enforce, common expense at the unmapped head office from the company common bank: %d, want 201 (G6a)", st)
		}
		if st := journal(one, branchBank, "Synthetic branch expense"); st != http.StatusCreated {
			t.Errorf("enforce, branch expense from the branch bank: %d, want 201 (G6b)", st)
		}
		if n := count(`SELECT count(*) FROM accounts WHERE company_id = $1 AND group_code = 'cash_bank' AND code IN ('BNKCO', 'BNKONE')`, co); n != 2 {
			t.Errorf("company and branch bank accounts side by side: %d, want 2", n)
		}
	})
}
