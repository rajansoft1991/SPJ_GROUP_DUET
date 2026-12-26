package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/db"
	"spjerp/internal/release"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

// TestF81RecoverableWrites proves a repeated journal or import keeps one result,
// a changed retry is refused, and a revoked session cannot finish the retry.
func TestF81RecoverableWrites(t *testing.T) {
	w := startBooks(t, "f81")
	fy := tax.FiscalYear(tax.Today(), 4)
	w.startYear(t, w.a, fy)
	today := tax.Today().Format("2006-01-02")
	key := uuid.NewString()
	body := map[string]any{
		"branchId": w.a1.String(), "date": today, "narration": "Synthetic F81 journal",
		"lines": []map[string]any{{"accountId": w.salary.String(), "debit": "25.00"}, {"accountId": w.common.String(), "credit": "25.00"}},
	}
	st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", body, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": key})
	if st != 201 {
		t.Fatalf("journal: %d %s", st, raw)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" {
		t.Fatalf("journal id: %s", raw)
	}
	st, raw = call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", body, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": key})
	if st != 200 {
		t.Fatalf("journal retry: %d %s", st, raw)
	}
	var again struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &again); err != nil || again.ID != created.ID {
		t.Fatalf("journal retry id: %s want %s", raw, created.ID)
	}
	changed := map[string]any{
		"branchId": w.a1.String(), "date": today, "narration": "Synthetic F81 changed",
		"lines": []map[string]any{{"accountId": w.salary.String(), "debit": "25.00"}, {"accountId": w.common.String(), "credit": "25.00"}},
	}
	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", changed, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": key}); st != 409 {
		t.Fatalf("changed journal retry: %d %s", st, raw)
	}
	var n int
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM journal_entries WHERE company_id = $1 AND narration LIKE 'Synthetic F81%'`, w.a).Scan(&n); err != nil || n != 1 {
		t.Fatalf("journal count %d err %v", n, err)
	}

	item := uuid.New()
	if _, err := w.pool.Exec(context.Background(), `INSERT INTO items (id, company_id, code, name, hsn_code, unit, sale_price, gst_rate) VALUES ($1, $2, 'F81IT', 'Synthetic item', '2523', 'KGS', 10, 18)`, item, w.a); err != nil {
		t.Fatal(err)
	}
	var branch string
	if err := w.pool.QueryRow(context.Background(), `SELECT code FROM branches WHERE id = $1`, w.a1).Scan(&branch); err != nil {
		t.Fatal(err)
	}
	csv := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1," + branch + ",CUS1,," + today + ",,,,f81,F81IT,,,1,,,,\n"
	ikey := uuid.NewString()
	st, raw = call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": ikey})
	if st != 200 {
		t.Fatalf("import: %d %s", st, raw)
	}
	var imported struct {
		OK       bool `json:"ok"`
		Invoices []struct {
			ID string `json:"id"`
		} `json:"invoices"`
	}
	if err := json.Unmarshal(raw, &imported); err != nil || len(imported.Invoices) == 0 || imported.Invoices[0].ID == "" {
		t.Fatalf("import body: %s", raw)
	}
	first := imported.Invoices[0].ID
	st, raw = call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": ikey})
	if st != 200 {
		t.Fatalf("import retry: %d %s", st, raw)
	}
	if err := json.Unmarshal(raw, &imported); err != nil || len(imported.Invoices) == 0 || imported.Invoices[0].ID != first {
		t.Fatalf("import retry id: %s want %s", raw, first)
	}
	edited := strings.Replace(csv, ",,,1,,,,", ",,,2,,,,", 1)
	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/sales/invoices/import", map[string]any{"csv": edited, "commit": true}, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": ikey}); st != 409 {
		t.Fatalf("changed import retry: %d %s", st, raw)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM sales_invoices WHERE company_id = $1`, w.a).Scan(&n); err != nil || n != 1 {
		t.Fatalf("invoice count %d err %v", n, err)
	}

	jcsv := "Voucher,Date,Branch,Voucher type,Narration,Reference,Account,Party,Debit,Credit,Line note\n" +
		"1," + today + ",F811,,Synthetic F81 journal import,,5100,,25.00,,\n" +
		"1,,,,,,1110,,,25.00,\n"
	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/import", map[string]any{"csv": jcsv, "commit": true}, map[string]string{"X-Fiscal-Year": fy}); st != 422 {
		t.Fatalf("journal import without key: %d %s", st, raw)
	}
	jkey := uuid.NewString()
	st, raw = call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/import", map[string]any{"csv": jcsv, "commit": true}, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": jkey})
	if st != 200 {
		t.Fatalf("journal import: %d %s", st, raw)
	}
	var journals struct {
		OK       bool `json:"ok"`
		Vouchers []struct {
			ID string `json:"id"`
		} `json:"vouchers"`
	}
	if err := json.Unmarshal(raw, &journals); err != nil || !journals.OK || len(journals.Vouchers) != 1 || journals.Vouchers[0].ID == "" {
		t.Fatalf("journal import body: %s", raw)
	}
	firstJournal := journals.Vouchers[0].ID
	st, raw = call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/import", map[string]any{"csv": jcsv, "commit": true}, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": jkey})
	if st != 200 {
		t.Fatalf("journal import retry: %d %s", st, raw)
	}
	if err := json.Unmarshal(raw, &journals); err != nil || len(journals.Vouchers) != 1 || journals.Vouchers[0].ID != firstJournal {
		t.Fatalf("journal import retry id: %s want %s", raw, firstJournal)
	}
	changedJournal := strings.Replace(jcsv, "25.00", "26.00", 2)
	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/import", map[string]any{"csv": changedJournal, "commit": true}, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": jkey}); st != 409 {
		t.Fatalf("changed journal import retry: %d %s", st, raw)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM journal_entries WHERE company_id = $1 AND narration = 'Synthetic F81 journal import'`, w.a).Scan(&n); err != nil || n != 1 {
		t.Fatalf("journal import count %d err %v", n, err)
	}

	ccsv := "Code,Name,GSTIN,State,Address line 1,Address line 2,City,PIN,Email,Phone,Credit days\n" +
		",Synthetic F81 blank customer,,Jharkhand,Main Road,,Ranchi,834001,,,15\n"
	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/sales/customers/import", map[string]any{"csv": ccsv, "commit": true}, nil); st != 422 {
		t.Fatalf("customer import without key: %d %s", st, raw)
	}
	ckey := uuid.NewString()
	st, raw = call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/sales/customers/import", map[string]any{"csv": ccsv, "commit": true}, map[string]string{"Idempotency-Key": ckey})
	if st != 200 {
		t.Fatalf("customer import: %d %s", st, raw)
	}
	var customers struct {
		OK        bool `json:"ok"`
		Customers []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"customers"`
	}
	if err := json.Unmarshal(raw, &customers); err != nil || !customers.OK || len(customers.Customers) != 1 || customers.Customers[0].ID == "" {
		t.Fatalf("customer import body: %s", raw)
	}
	firstCustomer := customers.Customers[0].ID
	st, raw = call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/sales/customers/import", map[string]any{"csv": ccsv, "commit": true}, map[string]string{"Idempotency-Key": ckey})
	if st != 200 {
		t.Fatalf("customer import retry: %d %s", st, raw)
	}
	if err := json.Unmarshal(raw, &customers); err != nil || len(customers.Customers) != 1 || customers.Customers[0].ID != firstCustomer {
		t.Fatalf("customer import retry id: %s want %s", raw, firstCustomer)
	}
	changedCustomer := strings.Replace(ccsv, "Synthetic F81 blank customer", "Synthetic F81 changed customer", 1)
	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/sales/customers/import", map[string]any{"csv": changedCustomer, "commit": true}, map[string]string{"Idempotency-Key": ckey}); st != 409 {
		t.Fatalf("changed customer import retry: %d %s", st, raw)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM customers WHERE company_id = $1 AND name LIKE 'Synthetic F81%'`, w.a).Scan(&n); err != nil || n != 1 {
		t.Fatalf("customer import count %d err %v", n, err)
	}

	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/auth/logout", map[string]any{}, nil); st != 200 && st != 204 {
		t.Fatalf("logout: %d %s", st, raw)
	}
	if st, raw := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", body, map[string]string{"X-Fiscal-Year": fy, "Idempotency-Key": uuid.NewString()}); st != 401 {
		t.Fatalf("stale journal: %d %s", st, raw)
	}
}

// TestF82TwoInstances proves two API processes on one database share session
// revocation and role removal. No second production process is added.
func TestF82TwoInstances(t *testing.T) {
	w := startBooks(t, "f82")
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	srv, err := newServer(cfg, w.pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	other := httptest.NewServer(srv.router)
	t.Cleanup(other.Close)

	token := cookieToken(t, w.admin, w.ts.URL)
	bearer := func(base, method, path string, body any) (int, []byte) {
		return call(t, http.DefaultClient, base, method, path, body, map[string]string{"Authorization": "Bearer " + token})
	}
	if st, raw := bearer(w.ts.URL, "GET", "/me", nil); st != 200 {
		t.Fatalf("instance A /me: %d %s", st, raw)
	}
	if st, raw := bearer(other.URL, "GET", "/me", nil); st != 200 {
		t.Fatalf("instance B /me: %d %s", st, raw)
	}
	st, raw := bearer(w.ts.URL, "GET", "/me/sessions", nil)
	if st != 200 {
		t.Fatalf("sessions: %d %s", st, raw)
	}
	var listed struct {
		Sessions []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	var sid string
	for _, s := range listed.Sessions {
		if s.Current {
			sid = s.ID
		}
	}
	if sid == "" {
		t.Fatalf("no current session: %s", raw)
	}
	if st, raw := bearer(w.ts.URL, "DELETE", "/me/sessions/"+sid, nil); st != 204 {
		t.Fatalf("revoke on A: %d %s", st, raw)
	}
	if st, raw := bearer(other.URL, "GET", "/me", nil); st != 401 {
		t.Fatalf("revoked session still open on B: %d %s", st, raw)
	}

	w2 := startBooks(t, "f8c")
	cfg, err = config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	srv, err = newServer(cfg, w2.pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	other = httptest.NewServer(srv.router)
	t.Cleanup(other.Close)
	clerkTok := cookieToken(t, w2.clerk, w2.ts.URL)
	if st, raw := call(t, http.DefaultClient, other.URL, "GET", "/c/"+w2.a.String()+"/finance/payments", nil, map[string]string{"Authorization": "Bearer " + clerkTok}); st != 200 {
		t.Fatalf("clerk payments on B: %d %s", st, raw)
	}
	if _, err := w2.pool.Exec(context.Background(), `DELETE FROM role_assignments WHERE user_id = (SELECT id FROM users WHERE email = $1)`, "f8c.clerk@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if st, raw := call(t, http.DefaultClient, other.URL, "GET", "/c/"+w2.a.String()+"/finance/payments", nil, map[string]string{"Authorization": "Bearer " + clerkTok}); st != 403 {
		t.Fatalf("role removal on B: %d %s", st, raw)
	}
}

func cookieToken(t *testing.T, cl *http.Client, base string) string {
	t.Helper()
	u, err := url.Parse(base + "/api/v1")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cl.Jar.Cookies(u) {
		if c.Name == "access_token" && c.Value != "" {
			return c.Value
		}
	}
	t.Fatal("no access token cookie")
	return ""
}

type f83User struct {
	id, company, branch, other, cash, salary uuid.UUID
	email, access                            string
}

// TestF83MixedLoad runs the approved 100 companies, 500 branches, 500 users and
// 100 concurrent users on a mixed write, list, report, export and denial mix.
func TestF83MixedLoad(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "f83_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F83 mixed load"}); err != nil {
		t.Fatal(err)
	}
	pool, err := db.OpenServing(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("APP_ENV", "development")
	t.Setenv("JWT_SECRET", uuid.NewString()+uuid.NewString())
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
	if !srv.ready.Check(ctx).Ready {
		t.Fatal("initial readiness")
	}
	svc := auth.NewService(pool, cfg, auth.NewMailer(cfg))
	users := f83Seed(t, pool, svc)
	var size int64
	if err := pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&size); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()
	client := ts.Client()
	client.Timeout = 60 * time.Second
	client.Transport.(*http.Transport).MaxIdleConnsPerHost = 100
	fy := tax.FiscalYear(tax.Today(), 4)
	today := tax.Today().Format("2006-01-02")
	call := func(u f83User, method, path string, body any) (int, []byte) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = strings.NewReader(string(b))
		}
		req, err := http.NewRequest(method, ts.URL+"/api/v1"+path, rd)
		if err != nil {
			return 0, nil
		}
		req.Header.Set("Authorization", "Bearer "+u.access)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("X-Fiscal-Year", fy)
		if method == "POST" && (strings.HasSuffix(path, "/finance/journals") || strings.HasSuffix(path, "/finance/payments")) {
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, nil
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			return 0, nil
		}
		return res.StatusCode, raw
	}
	type result struct {
		kind    int
		elapsed time.Duration
		ok      bool
		status  int
	}
	const rounds = 3
	results := make(chan result, len(users)*rounds*5)
	start := make(chan struct{})
	var wg, waiting sync.WaitGroup
	waiting.Add(len(users))
	for i, user := range users {
		wg.Add(1)
		go func(i int, user f83User) {
			defer wg.Done()
			waiting.Done()
			<-start
			for r := 0; r < rounds; r++ {
				begin := time.Now()
				status, body := call(user, "POST", "/c/"+user.company.String()+"/finance/journals", map[string]any{
					"branchId": user.branch.String(), "date": today, "narration": fmt.Sprintf("F83 %d %d", i, r),
					"lines": []map[string]any{{"accountId": user.salary.String(), "debit": "10.00"}, {"accountId": user.cash.String(), "credit": "10.00"}},
				})
				results <- result{0, time.Since(begin), status == 201, status}

				begin = time.Now()
				status, body = call(user, "GET", "/c/"+user.company.String()+"/finance/journals", nil)
				results <- result{1, time.Since(begin), status == 200 && strings.Contains(string(body), "F83"), status}

				begin = time.Now()
				status, _ = call(user, "GET", "/c/"+user.company.String()+"/reports/finance/trial-balance", nil)
				results <- result{2, time.Since(begin), status == 200, status}

				begin = time.Now()
				status, body = call(user, "GET", "/c/"+user.company.String()+"/finance/journals/export?from="+today+"&to="+today, nil)
				results <- result{3, time.Since(begin), status == 200, status}

				begin = time.Now()
				status, body = call(user, "GET", "/c/"+user.other.String()+"/reports/finance/trial-balance", nil)
				results <- result{4, time.Since(begin), status == 403, status}
			}
		}(i, user)
	}
	waiting.Wait()
	before := pool.Stat()
	begin := time.Now()
	close(start)
	wg.Wait()
	duration := time.Since(begin)
	after := pool.Stat()
	close(results)
	var samples [5][]time.Duration
	failed := 0
	for r := range results {
		samples[r.kind] = append(samples[r.kind], r.elapsed)
		if !r.ok {
			if failed < 5 {
				t.Logf("unexpected class=%d status=%d", r.kind, r.status)
			}
			failed++
		}
	}
	var journals int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE narration LIKE 'F83 %'`).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	t.Logf("F83 100 companies 500 branches 500 users %d concurrent mixed. CPU=%d GoSysMiB=%.1f DBMiB=%.1f conns=%d/%d pool empty acquires=%d elapsed=%s errors=%d journals=%d",
		len(users), runtime.GOMAXPROCS(0), float64(mem.Sys)/(1<<20), float64(size)/(1<<20), after.TotalConns(), after.MaxConns(), after.EmptyAcquireCount()-before.EmptyAcquireCount(), duration, failed, journals)
	names := []string{"journal write", "journal list", "trial balance", "journal export", "foreign company"}
	for i, values := range samples {
		slices.Sort(values)
		if len(values) != 300 {
			t.Fatalf("%s sample count %d", names[i], len(values))
		}
		t.Logf("%s n=%d p50=%s p95=%s p99=%s", names[i], len(values), values[149], values[284], values[296])
	}
	if failed != 0 {
		t.Fatal("mixed workload mismatch")
	}
	if journals != 300 {
		t.Fatalf("journals %d want 300", journals)
	}
}

func f83Seed(t *testing.T, pool *pgxpool.Pool, svc *auth.Service) []f83User {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	password := "Synthetic-F83-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	group, role := uuid.New(), uuid.New()
	exec("INSERT INTO company_groups(id,code,name) VALUES ($1,'F83G','Synthetic F83')", group)
	exec("INSERT INTO roles(id,group_id,code,name) VALUES ($1,$2,'F83R','Synthetic books')", role, group)
	exec(`INSERT INTO role_permissions(role_id,resource_id,action_id)
		SELECT $1,r.id,a.id FROM resources r, actions a
		 WHERE (r.code = 'finance.journal' AND a.code = ANY($2))
		    OR (r.code = 'reports.finance' AND a.code = 'VIEW')`, role, []string{"VIEW", "READ", "CREATE", "DOWNLOAD"})
	users := make([]f83User, 0, 100)
	companies := make([]uuid.UUID, 100)
	for i := 0; i < 100; i++ {
		cid := uuid.New()
		companies[i] = cid
		code := fmt.Sprintf("C%03d", i)
		insertCompany(t, tx, cid, group, code, "Synthetic "+code, uuid.Nil)
		exec("INSERT INTO company_modules(company_id,module_id,enabled) SELECT $1,id,true FROM modules WHERE code IN ('finance','reports')", cid)
		cash, salary := uuid.New(), uuid.New()
		exec(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1,$2,'1110','Cash','cash_bank','asset'), ($3,$2,'5100','Salary','indirect_expenses','expense')`, cash, cid, salary)
		var first f83User
		for j := 0; j < 5; j++ {
			loc, bid, uid := uuid.New(), uuid.New(), uuid.New()
			b := fmt.Sprintf("B%03d", i*5+j)
			email := fmt.Sprintf("f83.user%d@example.invalid", i*5+j)
			exec("INSERT INTO locations(id,group_id,company_id,code,name,address) VALUES ($1,$2,$3,$4,$4,'{\"state\":\"Jharkhand\"}')", loc, group, cid, b)
			exec("INSERT INTO branches(id,company_id,location_id,code,name,kind,address) VALUES ($1,$2,$3,$4,$4,'branch','{\"state\":\"Jharkhand\"}')", bid, cid, loc, b)
			exec("INSERT INTO users(id,email,full_name,password_hash,must_change_password,mfa_required) VALUES ($1,$2,'Synthetic user',$3,false,false)", uid, email, hash)
			exec("INSERT INTO role_assignments(id,user_id,role_id,company_id) VALUES ($1,$2,$3,$4)", uuid.New(), uid, role, cid)
			if j == 0 {
				first = f83User{id: uid, company: cid, branch: bid, cash: cash, salary: salary, email: email}
			}
		}
		users = append(users, first)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for i := range users {
		users[i].other = companies[(i+1)%len(companies)]
		res, err := svc.Login(ctx, users[i].email, password, auth.ClientMeta{})
		if err != nil || res.Tokens == nil {
			t.Fatal("synthetic sign-in failed", err)
		}
		users[i].access = res.Tokens.Access
	}
	return users
}
