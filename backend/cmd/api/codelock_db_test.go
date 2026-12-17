package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"spjerp/internal/admin"
	"spjerp/internal/auth"
	"spjerp/internal/codes"
	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/seed"
	"spjerp/internal/testdb"
)

// TestCodeLock is the executable evidence of CODE-LOCK-01 (B04) on a fresh, disposable database
// with synthetic data only: the format of new codes at every level, scoped duplicate refusal (case
// and spaces ignored, closed rows reserved, other scopes free), the lock on Edit through the API
// (omitted, same, different, blank) and in the database, older codes kept and usable, concurrent
// duplicates, a nonconforming location refused for a new branch, counters untouched, the read-only
// preflight, and the migration's down and up steps.
func TestCodeLock(t *testing.T) {
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "codelock_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if err := testdb.Check(dbURL); err != nil {
		t.Fatal(err)
	}
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "CODE-LOCK-01 evidence"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "codelock-evidence-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	one := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}

	// The world: group CLG1 with category TRADE > sub-category GENERAL > type FIXED_PUMP, company
	// CO01 with head office HO01 (all new-rule codes), and rows made under the older rules: companies
	// SPJ (3), SPJTR (5) and SPJTRD (6), location PLM (3) and category TRD (3).
	grp, cat, sub, typ, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'CLG1', 'Synthetic code-lock group')`, grp)
	exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trading')`, cat, grp)
	exec(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'General')`, sub, cat)
	exec(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'FIXED_PUMP', 'Fixed pump')`, typ, sub)
	insertCompany(t, pool, co, grp, "CO01", "Synthetic One", typ)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'finance', 'hr', 'inventory', 'manufacturing')`, co)
	ho := uuid.New()
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'HO01', 'Head office', '{"city": "Ranchi", "state": "Jharkhand"}')`, uuid.New(), grp)
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address)
		SELECT $1, $2, l.id, l.code, l.name, 'head_office', l.address FROM locations l WHERE l.group_id = $3 AND l.code = 'HO01'`, ho, co, grp)
	legacy := map[string]uuid.UUID{"SPJ": uuid.New(), "SPJTR": uuid.New(), "SPJTRD": uuid.New()}
	plm, trd := uuid.New(), uuid.New()
	withLegacyCodes(t, pool, func() {
		for c, id := range legacy {
			insertCompany(t, pool, id, grp, c, "Synthetic legacy "+c, typ)
		}
		exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'PLM', 'Palamu', '{"city": "Palamu"}')`, plm, grp)
		exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRD', 'Older trading')`, trd, grp)
	})
	exec(`INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year, next_no) VALUES ($1, $2, 'sales_invoice', 2026, 17)`, co, ho)

	hash, err := auth.HashPassword("Synthetic-CodeLock-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'codelock.super@example.invalid', 'Synthetic admin', $2, true)`, uuid.New(), hash)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "codelock.super@example.invalid", "password": "Synthetic-CodeLock-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	base := fmt.Sprintf("/c/%s/admin", co)
	do := func(method, path string, body any) (int, map[string]string, []byte) {
		t.Helper()
		st, b := call(t, cl, ts.URL, method, base+path, body, nil)
		var e struct {
			Error struct {
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		return st, e.Error.Fields, b
	}
	refused := func(what string, st int, f map[string]string, b []byte, field, msg string) {
		t.Helper()
		if st != http.StatusUnprocessableEntity || f[field] != msg {
			t.Fatalf("%s: want 422 %s=%q, got %d %s", what, field, msg, st, b)
		}
	}
	counters := func() string {
		return one(`SELECT string_agg(concat_ws('|', company_id, branch_id, doc_type, fiscal_year, next_no), ',' ORDER BY company_id, branch_id, doc_type, fiscal_year) FROM number_series`)
	}
	countersBefore := counters()

	t.Run("format of new codes", func(t *testing.T) {
		avail := func(path string) (bool, string, string) {
			t.Helper()
			st, _, b := do("GET", path, nil)
			if st != 200 {
				t.Fatalf("%s: %d %s", path, st, b)
			}
			var a struct {
				Available bool   `json:"available"`
				Code      string `json:"code"`
				Message   string `json:"message"`
			}
			if err := json.Unmarshal(b, &a); err != nil {
				t.Fatal(err)
			}
			return a.Available, a.Code, a.Message
		}
		four := map[string]string{"ABCD": "ABCD", "ab12": "AB12", "0001": "0001", "1234": "1234", " zy98 ": "ZY98"}
		bad4 := []string{"ABC", "ABCDE", "", "   ", "AB-1", "AB 1", "AB_1", "ÄBCD", "AB.1"}
		for _, p := range []string{"/group/code-available?level=company&code=", "/group/code-available?level=location&code=",
			"/group/code-available?level=headOffice&code=", "/branches/code-available?code="} {
			for in, want := range four {
				if ok, c, m := avail(p + url.QueryEscape(in)); !ok || c != want {
					t.Fatalf("%s%q: want available %s, got %v %q %q", p, in, want, ok, c, m)
				}
			}
			for _, in := range bad4 {
				if ok, _, m := avail(p + url.QueryEscape(in)); ok || m != codes.MsgFour {
					t.Fatalf("%s%q: want %q, got %v %q", p, in, codes.MsgFour, ok, m)
				}
			}
		}
		node := map[string]bool{"TRAD": false, "TRADE1": true, "trade_2": true, strings.Repeat("A", 30): true, strings.Repeat("A", 31): false, "1TRADE": false, "_TRADE": false, "TR ADE": false}
		for in, okWant := range node {
			ok, _, m := avail("/group/code-available?level=category&code=" + url.QueryEscape(in))
			if ok != okWant || (!okWant && m != codes.MsgNode) {
				t.Fatalf("category %q: want %v, got %v %q", in, okWant, ok, m)
			}
		}
		// Through the real Add paths: accepted codes are saved trimmed and uppercased, never cut or padded.
		if st, f, b := do("POST", "/branches", map[string]any{"code": " br01 ", "name": "Synthetic BR01", "kind": "branch", "address": map[string]string{"city": "Gaya", "state": "Bihar"}}); st != 201 {
			t.Fatalf("add branch br01: %d %v %s", st, f, b)
		}
		if got := one(`SELECT code FROM branches WHERE company_id = $1 AND name = 'Synthetic BR01'`, co); got != "BR01" {
			t.Fatalf("branch stored as %q", got)
		}
		for _, in := range []string{"BR1", "BR012", ""} {
			st, f, b := do("POST", "/branches", map[string]any{"code": in, "name": "Synthetic bad", "kind": "branch", "address": map[string]string{"city": "Gaya"}})
			refused("branch "+in, st, f, b, "code", codes.MsgFour)
		}
		if st, f, b := do("POST", "/group/locations", map[string]any{"code": "lc01", "name": "Synthetic LC01", "address": map[string]string{"city": "Patna"}, "companyIds": []string{}}); st != 201 {
			t.Fatalf("add location lc01: %d %v %s", st, f, b)
		}
		st, f, b := do("POST", "/group/locations", map[string]any{"code": "LC1", "name": "Synthetic bad", "address": map[string]string{"city": "Patna"}, "companyIds": []string{}})
		refused("location LC1", st, f, b, "code", codes.MsgFour)
		company := func(code string, hoCode *string) (int, map[string]string, []byte) {
			body := map[string]any{"code": code, "shortName": "Synthetic " + code, "legalName": "Synthetic " + code + " Pvt Ltd", "fiscalYearStart": 4,
				"typeIds": []string{typ.String()}, "primaryTypeId": typ.String(), "headOffice": nil}
			if hoCode != nil {
				body["headOffice"] = map[string]any{"code": *hoCode, "name": "Head office", "state": "Bihar", "city": "Patna"}
			}
			return do("POST", "/group/companies", body)
		}
		for _, c := range []string{"ABC", "ABCDE", "AB-1"} {
			st, f, b := company(c, nil)
			refused("company "+c, st, f, b, "code", codes.MsgFour)
		}
		if st, _, b := company("co02", nil); st != 201 || one(`SELECT code FROM companies WHERE short_name = 'Synthetic co02'`) != "CO02" {
			t.Fatalf("company without a head office: %d %s", st, b)
		}
		for _, h := range []string{"", "HO", "HO123"} {
			st, f, b := company("CO03", &h)
			refused("head office "+h, st, f, b, "headOffice.code", codes.MsgFour)
		}
		if one(`SELECT count(*)::text FROM companies WHERE code = 'CO03'`) != "0" {
			t.Fatal("a refused head office left a company behind")
		}
		ho3 := "ho03"
		if st, _, b := company("CO03", &ho3); st != 201 || one(`SELECT b.code FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.code = 'CO03'`) != "HO03" {
			t.Fatalf("company with head office ho03: %d %s", st, b)
		}
		if st, f, b := do("POST", "/group/nodes", map[string]any{"level": "category", "code": "TRAD", "name": "Synthetic short"}); st != 422 || f["code"] != codes.MsgNode {
			t.Fatalf("category TRAD: %d %s", st, b)
		}
		if st, _, b := do("POST", "/group/nodes", map[string]any{"level": "category", "code": "petroleum", "name": "Synthetic petroleum"}); st != 201 {
			t.Fatalf("category petroleum: %d %s", st, b)
		}
		// Group: only setup or SQL makes one.
		if _, err := seed.Setup(ctx, pool, seed.SetupInput{GroupCode: "GRP", GroupName: "x", CompanyCode: "SETP", LegalName: "x", ShortName: "x", State: "Bihar",
			Types: []string{seed.TypeCodes()[0]}, AdminEmail: "codelock.setup@example.invalid", AdminName: "x"}); err == nil {
			t.Fatal("setup accepted a 3-character group code")
		}
		for code, ok := range map[string]bool{"GRP": false, "GRP12": false, "1GRP": false, "GRP2": true, "G_02": true} {
			_, err := pool.Exec(ctx, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic SQL group')`, uuid.New(), code)
			if (err == nil) != ok {
				t.Fatalf("SQL group %q: %v", code, err)
			}
			if !ok && sqlState(err) != "23514" {
				t.Fatalf("SQL group %q: want check_violation, got %v", code, err)
			}
		}
		t.Log("Company, Branch, Head Office and Location: ABCD, ab12 (saved AB12), 0001, 1234 accepted; ABC, ABCDE, empty, spaces, punctuation, underscore and non-ASCII refused at the code field. Group: 3 and 5 refused, 4 accepted. Category: 4 and 31 refused, 5 to 30 accepted")
	})

	t.Run("scoped duplicates", func(t *testing.T) {
		// Same code in another case or with spaces is the same code.
		st, f, b := do("POST", "/branches", map[string]any{"code": "br01", "name": "Synthetic again", "kind": "branch", "address": map[string]string{"city": "Gaya"}})
		refused("branch br01 again", st, f, b, "code", codes.MsgDuplicate)
		st, f, b = do("POST", "/group/locations", map[string]any{"code": " LC01", "name": "Synthetic again", "address": map[string]string{"city": "Patna"}, "companyIds": []string{}})
		refused("location LC01 again", st, f, b, "code", codes.MsgDuplicate)
		st, f, b = do("POST", "/group/nodes", map[string]any{"level": "category", "code": "Trade", "name": "Synthetic again"})
		refused("category Trade again", st, f, b, "code", codes.MsgDuplicate)
		// The code-available answer says only "in use", never where.
		if _, _, b := do("GET", "/group/code-available?level=company&code=co01", nil); !strings.Contains(string(b), codes.MsgDuplicate) || strings.Contains(string(b), "Synthetic") {
			t.Fatalf("code-available for a taken code: %s", b)
		}
		// Another scope is free: CO01 in a second group, TRADE under another category's parent.
		g2 := uuid.New()
		exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'CLG2', 'Synthetic second group')`, g2)
		exec(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trading')`, uuid.New(), g2)
		insertCompany(t, pool, uuid.New(), g2, "CO01", "Synthetic other CO01", uuid.Nil)
		// A closed (soft-deleted) location keeps its code reserved.
		lc := one(`SELECT id::text FROM locations WHERE group_id = $1 AND code = 'LC01'`, grp)
		if st, _, b := do("DELETE", "/group/locations/"+lc, nil); st != 204 {
			t.Fatalf("delete LC01: %d %s", st, b)
		}
		st, f, b = do("POST", "/group/locations", map[string]any{"code": "lc01", "name": "Synthetic reuse", "address": map[string]string{"city": "Patna"}, "companyIds": []string{}})
		refused("closed LC01 reused", st, f, b, "code", codes.MsgDuplicate)
		// Directly in SQL the same rule holds.
		_, err := pool.Exec(ctx, `INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'LC01', 'Synthetic SQL reuse')`, uuid.New(), grp)
		if sqlState(err) != "23505" {
			t.Fatalf("SQL reuse of a closed location code: want unique_violation, got %v", err)
		}
		t.Log("duplicates refused at the code field in the same scope (case and spaces ignored, closed codes reserved); the same code in another group is accepted; the answer does not say where a code is used")
	})

	t.Run("concurrent duplicates", func(t *testing.T) {
		const n = 8
		var wg sync.WaitGroup
		sts := make([]int, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				sts[i], _ = call(t, cl, ts.URL, "POST", base+"/group/locations", map[string]any{"code": "RACE", "name": fmt.Sprintf("Synthetic race %d", i), "address": map[string]string{"city": "Patna"}, "companyIds": []string{}}, nil)
			}(i)
		}
		wg.Wait()
		ok := 0
		for _, s := range sts {
			if s == 201 {
				ok++
			} else if s != 422 {
				t.Fatalf("concurrent add: status %v", sts)
			}
		}
		if ok != 1 || one(`SELECT count(*)::text FROM locations WHERE group_id = $1 AND code = 'RACE'`, grp) != "1" {
			t.Fatalf("concurrent add: %d accepted, statuses %v", ok, sts)
		}
		// The same race straight in SQL: two transactions, the second waits and is refused.
		t1, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := t1.Exec(ctx, `INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'RCE1', 'Synthetic race 1')`, uuid.New(), grp); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := pool.Exec(ctx, `INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'RCE1', 'Synthetic race 2')`, uuid.New(), grp)
			done <- err
		}()
		time.Sleep(300 * time.Millisecond)
		if err := t1.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err == nil {
			t.Fatal("the second of two concurrent SQL inserts of one code was accepted")
		}
		t.Logf("%d concurrent Adds of one location code: 1 accepted, %d refused, one row; two concurrent SQL inserts: the second refused", n, n-1)
	})

	t.Run("codes are locked on Edit", func(t *testing.T) {
		snap := func() string {
			return one(`SELECT concat_ws(';',
				(SELECT code || name FROM company_groups WHERE id = $1),
				(SELECT code || legal_name FROM companies WHERE id = $2),
				(SELECT code || name FROM branches WHERE id = $3),
				(SELECT code || name FROM locations WHERE group_id = $1 AND code = 'HO01'),
				(SELECT code || name FROM business_categories WHERE id = $4))`, grp, co, ho, cat)
		}
		hoLoc := one(`SELECT id::text FROM locations WHERE group_id = $1 AND code = 'HO01'`, grp)
		branchBody := func(code *string) map[string]any {
			b := map[string]any{"name": "Head office", "kind": "head_office", "address": map[string]string{"city": "Ranchi", "state": "Jharkhand"}, "gstin": "", "isActive": true, "typeIds": []string{}}
			if code != nil {
				b["code"] = *code
			}
			return b
		}
		cases := []struct {
			what, method, path string
			body               func(code *string) map[string]any
		}{
			{"group", "PUT", "/group", func(c *string) map[string]any {
				return withCode(map[string]any{"name": "Synthetic code-lock group"}, c)
			}},
			{"company", "PUT", "/company", func(c *string) map[string]any {
				return withCode(map[string]any{"legalName": "Synthetic One", "shortName": "Synthetic One", "taxId": "", "fiscalYearStart": 4}, c)
			}},
			{"branch", "PUT", "/branches/" + ho.String(), branchBody},
			{"location", "PUT", "/group/locations/" + hoLoc, func(c *string) map[string]any {
				return withCode(map[string]any{"name": "Head office", "address": map[string]string{"city": "Ranchi", "state": "Jharkhand"}}, c)
			}},
			{"category", "PUT", "/group/nodes/category/" + cat.String(), func(c *string) map[string]any { return withCode(map[string]any{"name": "Trading", "sortOrder": 0}, c) }},
		}
		stored := map[string]string{"group": "CLG1", "company": "CO01", "branch": "HO01", "location": "HO01", "category": "TRADE"}
		for _, c := range cases {
			before := snap()
			same, lower, other, blank := stored[c.what], strings.ToLower(stored[c.what]), "ZZ99", ""
			if c.what == "category" {
				other = "OTHER_CODE"
			}
			for _, k := range []struct {
				label string
				code  *string
			}{{"omitted", nil}, {"same", &same}, {"same in lower case", &lower}} {
				if st, _, b := do(c.method, c.path, c.body(k.code)); st != 204 && st != 200 {
					t.Fatalf("%s edit with code %s: %d %s", c.what, k.label, st, b)
				}
			}
			for _, k := range []struct {
				label string
				code  *string
			}{{"different", &other}, {"blank", &blank}} {
				st, f, b := do(c.method, c.path, c.body(k.code))
				refused(c.what+" edit with code "+k.label, st, f, b, "code", codes.MsgLocked)
			}
			if after := snap(); after != before {
				t.Fatalf("%s: a refused edit changed data:\n%s\n%s", c.what, before, after)
			}
		}
		// A master keeps its own length rule but is locked on Edit too.
		if st, b := call(t, cl, ts.URL, "POST", fmt.Sprintf("/c/%s/finance/accounts", co), map[string]any{"code": "9901", "name": "Synthetic expense", "group": "indirect_expenses"}, nil); st != 201 {
			t.Fatalf("add account: %d %s", st, b)
		}
		acc := one(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = '9901'`, co)
		st, b := call(t, cl, ts.URL, "PUT", fmt.Sprintf("/c/%s/finance/accounts/%s", co, acc), map[string]any{"code": "9902", "name": "Synthetic expense", "group": "indirect_expenses"}, nil)
		if st != 422 || !strings.Contains(string(b), codes.MsgLocked) {
			t.Fatalf("account code edit: %d %s", st, b)
		}
		if st, b := call(t, cl, ts.URL, "PUT", fmt.Sprintf("/c/%s/finance/accounts/%s", co, acc), map[string]any{"code": "9901", "name": "Synthetic expense renamed", "group": "indirect_expenses"}, nil); st != 200 && st != 204 {
			t.Fatalf("account rename: %d %s", st, b)
		}
		t.Log("group, company, branch, location and category: Edit with the code omitted, the same or the same in lower case is saved; a different or blank code is refused at the code field with nothing written; an account's code is locked too")
	})

	t.Run("database lock and older codes", func(t *testing.T) {
		for _, tb := range []string{"company_groups", "business_categories", "business_sub_categories", "business_types", "companies", "branches", "locations", "accounts"} {
			_, err := pool.Exec(ctx, fmt.Sprintf(`UPDATE %s SET code = code || 'X' WHERE id = (SELECT id FROM %s LIMIT 1)`, tb, tb))
			if err == nil || !strings.Contains(err.Error(), "locked after creation") {
				t.Fatalf("SQL code update on %s: %v", tb, err)
			}
		}
		// Older codes stay as they are and other changes to their rows work.
		for c, id := range legacy {
			exec(`UPDATE companies SET legal_name = legal_name || ' (renamed)' WHERE id = $1`, id)
			if got := one(`SELECT code FROM companies WHERE id = $1`, id); got != c {
				t.Fatalf("legacy company %s became %s", c, got)
			}
		}
		exec(`UPDATE locations SET name = 'Palamu renamed' WHERE id = $1`, plm)
		exec(`UPDATE business_categories SET name = 'Older trading renamed' WHERE id = $1`, trd)
		if st, _, b := do("PUT", "/group/nodes/category/"+trd.String(), map[string]any{"name": "Older trading", "sortOrder": 0, "code": "TRD"}); st != 204 && st != 200 {
			t.Fatalf("API edit of an older category with its code sent back: %d %s", st, b)
		}
		// A location made under an older rule cannot give its code to a new branch.
		st, f, b := do("PUT", fmt.Sprintf("/group/locations/%s/companies", plm), map[string]any{"companyIds": []string{co.String()}})
		if st != 422 || !strings.Contains(f["companyIds"], "older rule") {
			t.Fatalf("legacy location mapped to a new branch: %d %s", st, b)
		}
		if one(`SELECT count(*)::text FROM branches WHERE location_id = $1`, plm) != "0" {
			t.Fatal("a branch was made at the older location")
		}
		t.Log("SQL updates of a code are refused on every level; older 3, 5 and 6 character codes stay unchanged and their rows can still be edited; a location with an older code is refused for a new branch")
	})

	t.Run("counters unchanged", func(t *testing.T) {
		if got := counters(); got != countersBefore {
			t.Fatalf("number series changed:\n%s\n%s", countersBefore, got)
		}
	})

	t.Run("read-only preflight", func(t *testing.T) {
		fp := func() string {
			return one(`SELECT md5(string_agg(t, ',' ORDER BY t)) FROM (
				SELECT 'g' || id || code AS t FROM company_groups UNION ALL SELECT 'c' || id || code FROM companies
				UNION ALL SELECT 'l' || id || code || coalesce(deleted_at::text, '') FROM locations UNION ALL SELECT 'k' || id || code FROM business_categories) x`)
		}
		before := fp()
		found, err := admin.CodeProblems(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		older := map[string]bool{}
		for _, f := range found {
			if f.Problem == "duplicate" {
				t.Fatalf("unexpected duplicate: %+v", f)
			}
			older[f.Code] = true
		}
		for _, c := range []string{"SPJ", "SPJTR", "SPJTRD", "PLM", "TRD"} {
			if !older[c] {
				t.Fatalf("preflight did not list older code %s: %+v", c, found)
			}
		}
		if err := runCodeCheck(ctx, dbURL); err != nil {
			t.Fatalf("code-check with no duplicate: %v", err)
		}
		// An older duplicate (same code in another case) is reported and makes the check fail.
		withLegacyCodes(t, pool, func() {
			exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, 'plm', 'Synthetic older duplicate')`, uuid.New(), grp)
		})
		before = fp()
		if err := runCodeCheck(ctx, dbURL); !errors.Is(err, errCodeDuplicates) {
			t.Fatalf("code-check with a duplicate: %v", err)
		}
		if fp() != before {
			t.Fatal("the preflight changed data")
		}
		t.Logf("api -code-check listed %d older codes (SPJ, SPJTR, SPJTRD, PLM, TRD among them), exits 1 only for a duplicate, and changed nothing", len(found))
	})

	t.Run("migration down and up", func(t *testing.T) {
		triggers := func() string {
			return one(`SELECT count(*)::text FROM pg_trigger WHERE tgname IN ('check_new_code', 'code_locked') AND NOT tgisinternal`)
		}
		if triggers() == "0" {
			t.Fatal("no code-lock triggers before the down step")
		}
		data := func() string {
			return one(`SELECT md5(string_agg(t, ',' ORDER BY t)) FROM (
				SELECT 'g' || row(g.*)::text AS t FROM company_groups g UNION ALL SELECT 'c' || row(c.*)::text FROM companies c
				UNION ALL SELECT 'b' || row(b.*)::text FROM branches b UNION ALL SELECT 'l' || row(l.*)::text FROM locations l
				UNION ALL SELECT 'n' || row(n.*)::text FROM number_series n) x`)
		}
		dataBefore := data()
		sqlDB, err := sql.Open("pgx", dbURL)
		if err != nil {
			t.Fatal(err)
		}
		defer sqlDB.Close()
		goose.SetBaseFS(os.DirFS("../../internal/db"))
		defer goose.SetBaseFS(nil)
		if err := goose.SetDialect("postgres"); err != nil {
			t.Fatal(err)
		}
		if err := goose.DownTo(sqlDB, "migrations", 44); err != nil {
			t.Fatal(err)
		}
		if got := triggers(); got != "0" {
			t.Fatalf("%s triggers left after the down step", got)
		}
		if data() != dataBefore {
			t.Fatal("the down step changed data")
		}
		if err := goose.Up(sqlDB, "migrations"); err != nil {
			t.Fatal(err)
		}
		if data() != dataBefore {
			t.Fatal("the up step changed data")
		}
		if triggers() == "0" {
			t.Fatal("the up step did not put the triggers back")
		}
		if _, err := pool.Exec(ctx, `UPDATE companies SET code = 'ZZ99' WHERE id = $1`, co); err == nil {
			t.Fatal("lock missing after the up step")
		}
		t.Log("migration 00045 down removed its triggers and functions with data untouched; up put them back and the lock holds again")
	})
}

func withCode(m map[string]any, code *string) map[string]any {
	if code != nil {
		m["code"] = *code
	}
	return m
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}
