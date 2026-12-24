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

// TestF38CompanyBranchLinks refuses a cross-company branch, a cross-company account and a
// wrong-group type, through the API and through direct SQL. Both companies can read the same
// group unit.
func TestF38CompanyBranchLinks(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "b07_f38_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F38 links"}); err != nil {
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

	g1, g2 := uuid.New(), uuid.New()
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	otherCat, otherSub, otherTyp := uuid.New(), uuid.New(), uuid.New()
	coA, coB := uuid.New(), uuid.New()
	run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'F38A', 'F38 group A'), ($2, 'F38B', 'F38 group B')`, g1, g2)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, cat, g1)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, sub, cat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, typ, sub)
	run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('admin', 'finance', 'masters')`, cat)
	run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'TRADE', 'Trade')`, otherCat, g2)
	run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'WHOLE', 'Wholesale')`, otherSub, otherCat)
	run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'GENER', 'General')`, otherTyp, otherSub)
	insertCompany(t, pool, coA, g1, "F38A", "F38 company A", typ)
	insertCompany(t, pool, coB, g1, "F38B", "F38 company B", typ)

	branch := func(company uuid.UUID, code string) uuid.UUID {
		loc, id := uuid.New(), uuid.New()
		run(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, loc, g1, code)
		run(`INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1, $2, $3, $4, $4, 'branch')`, id, company, loc, code)
		return id
	}
	brA, brB := branch(coA, "BRAA"), branch(coB, "BRBB")
	cashA, salesA, cashB := uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
		($1,$2,'1000','Cash','cash_bank','asset'), ($3,$2,'4000','Sales','sales','income')`, cashA, coA, salesA)
	run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES
		($1,$2,'1000','Cash','cash_bank','asset')`, cashB, coB)

	const password = "Synthetic-F38-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.New()
	run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'admin.f38@example.invalid', 'Synthetic admin', $2, true)`, user, hash)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f38-links-test-secret-0123456789abcdef")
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
	if st, b := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": "admin.f38@example.invalid", "password": password}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}

	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	post := func(company, branch, debitAcct, creditAcct uuid.UUID) (int, []byte) {
		return call(t, cl, ts.URL, "POST", "/c/"+company.String()+"/finance/journals", map[string]any{
			"branchId": branch.String(), "date": today, "narration": "F38",
			"lines": []map[string]any{
				{"accountId": debitAcct.String(), "debit": "10.00"},
				{"accountId": creditAcct.String(), "credit": "10.00"},
			},
		}, nil)
	}
	if st, b := post(coA, brA, cashA, salesA); st != http.StatusCreated {
		t.Fatalf("valid journal: %d %s", st, b)
	}
	if st, b := post(coA, brB, cashA, salesA); st < 400 {
		t.Fatalf("company A accepted company B branch: %d %s", st, b)
	}
	if st, b := post(coA, brA, cashB, salesA); st < 400 {
		t.Fatalf("company A accepted company B account: %d %s", st, b)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by)
		VALUES ($1,$2,$3,'manual',$4,10,'draft',$5)`, uuid.New(), coA, brB, today, user); err == nil {
		t.Fatal("direct SQL accepted company B branch on company A")
	}
	entry := uuid.New()
	run(`INSERT INTO journal_entries (id, company_id, branch_id, source, entry_date, total, status, created_by)
		VALUES ($1,$2,$3,'manual',$4,10,'draft',$5)`, entry, coA, brA, today, user)
	if _, err := pool.Exec(ctx, `INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
		VALUES ($1,1,$2,$3,$4,10,0)`, entry, coA, brA, cashB); err == nil {
		t.Fatal("direct SQL accepted company B account on company A")
	}

	if _, err := pool.Exec(ctx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1,$2,false)`, coA, otherTyp); err == nil {
		t.Fatal("company A accepted a type from another group")
	}

	unitID := func(company uuid.UUID) string {
		st, b := call(t, cl, ts.URL, "GET", "/c/"+company.String()+"/masters/units", nil, nil)
		if st != 200 {
			t.Fatalf("units %s: %d %s", company, st, b)
		}
		var body struct {
			Units []struct {
				ID   string `json:"id"`
				Code string `json:"code"`
			} `json:"units"`
		}
		if err := json.Unmarshal(b, &body); err != nil {
			t.Fatal(err)
		}
		for _, u := range body.Units {
			if u.Code == "NOS" {
				return u.ID
			}
		}
		t.Fatalf("NOS missing for %s: %s", company, b)
		return ""
	}
	if a, b := unitID(coA), unitID(coB); a == "" || a != b {
		t.Fatalf("shared unit differed: %s %s", a, b)
	}
}
