package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/config"
	"spjerp/internal/db"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

type capacityUser struct {
	id, company, branch, sibling uuid.UUID
	email, access                string
}

func capacitySeed(t *testing.T, pool *pgxpool.Pool, svc *auth.Service) []capacityUser {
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
	password := uuid.NewString()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	group, role := uuid.New(), uuid.New()
	exec("INSERT INTO company_groups(id,code,name) VALUES ($1,'LOAD','Synthetic load')", group)
	exec("INSERT INTO roles(id,group_id,code,name) VALUES ($1,$2,'LOAD','Synthetic reader')", role, group)
	exec("INSERT INTO role_permissions(role_id,resource_id,action_id) SELECT $1,r.id,a.id FROM resources r,actions a WHERE r.code='inventory.item' AND a.code='VIEW'", role)
	var users []capacityUser
	for i := 0; i < 100; i++ {
		cid := uuid.New()
		code := fmt.Sprintf("C%03d", i)
		insertCompany(t, tx, cid, group, code, "Synthetic "+code, uuid.Nil)
		exec("INSERT INTO company_modules(company_id,module_id,enabled) SELECT $1,id,true FROM modules WHERE code='inventory'", cid)
		for j := 0; j < 5; j++ {
			loc, bid, uid := uuid.New(), uuid.New(), uuid.New()
			b := fmt.Sprintf("B%03d", i*5+j)
			email := fmt.Sprintf("user%d@example.invalid", i*5+j)
			exec("INSERT INTO locations(id,group_id,company_id,code,name) VALUES ($1,$2,$3,$4,$4)", loc, group, cid, b)
			exec("INSERT INTO branches(id,company_id,location_id,code,name,kind,address) VALUES ($1,$2,$3,$4,$4,'branch','{}')", bid, cid, loc, b)
			exec("INSERT INTO users(id,email,full_name,password_hash,must_change_password,mfa_required) VALUES ($1,$2,'Synthetic user',$3,false,false)", uid, email, hash)
			exec("INSERT INTO role_assignments(id,user_id,role_id,branch_id) VALUES ($1,$2,$3,$4)", uuid.New(), uid, role, bid)
			if j == 1 {
				users[len(users)-1].sibling = bid
			}
			if j == 0 {
				users = append(users, capacityUser{id: uid, company: cid, branch: bid, email: email})
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for i := range users {
		res, err := svc.Login(ctx, users[i].email, password, auth.ClientMeta{})
		if err != nil || res.Tokens == nil {
			t.Fatal("synthetic sign-in failed", err)
		}
		users[i].access = res.Tokens.Access
	}
	return users
}

// Run only on an explicitly supplied empty, local test database. Never clean or reuse a target.
func TestCapacityF32(t *testing.T) {
	const key = "SPJ_CAPACITY_DATABASE_URL"
	if os.Getenv(key) == "" {
		t.Skip("opt-in capacity rehearsal")
	}
	url := testdb.URL(t, key)
	ctx := context.Background()
	pc, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var empty bool
	if err := pool.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 FROM pg_class WHERE relnamespace='public'::regnamespace)").Scan(&empty); err != nil || !empty {
		t.Fatal("use a fresh test database")
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: url, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F32 capacity"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", url)
	t.Setenv("APP_ENV", "development")
	t.Setenv("JWT_SECRET", uuid.NewString()+uuid.NewString())
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	if !srv.ready.Check(ctx).Ready {
		t.Fatal("initial readiness")
	}
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc := auth.NewService(pool, cfg, auth.NewMailer(cfg))
	users := capacitySeed(t, pool, svc)
	var size int64
	if err := pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&size); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()
	client := ts.Client()
	client.Timeout = 10 * time.Second
	client.Transport.(*http.Transport).MaxIdleConnsPerHost = 100
	call := func(u capacityUser, method, path string, branch uuid.UUID) (int, []byte) {
		req, err := http.NewRequest(method, ts.URL+"/api/v1"+path, nil)
		if err != nil {
			return 0, nil
		}
		req.Header.Set("Authorization", "Bearer "+u.access)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		if branch != uuid.Nil {
			req.Header.Set("X-Branch-ID", branch.String())
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, nil
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return 0, nil
		}
		return res.StatusCode, body
	}
	type result struct {
		kind    int
		elapsed time.Duration
		ok      bool
		status  int
	}
	const rounds = 5
	results := make(chan result, len(users)*rounds*4)
	start := make(chan struct{})
	var wg, waiting sync.WaitGroup
	waiting.Add(len(users))
	for i, u := range users {
		other := users[(i+1)%len(users)]
		wg.Add(1)
		go func() {
			defer wg.Done()
			own := "/c/" + u.company.String() + "/me/permissions"
			paths := []string{"/me", own, "/c/" + other.company.String() + "/me/permissions", own}
			branches := []uuid.UUID{uuid.Nil, u.branch, uuid.Nil, u.sibling}
			waiting.Done()
			<-start
			for range rounds {
				for kind, path := range paths {
					begin := time.Now()
					status, body := call(u, "GET", path, branches[kind])
					elapsed := time.Since(begin)
					var data struct {
						User      auth.Profile
						Companies []authz.Company
						Company   authz.Company
						Error     struct{ Code string }
					}
					ok := json.Unmarshal(body, &data) == nil
					switch kind {
					case 0:
						ok = ok && status == 200 && data.User.ID == u.id && len(data.Companies) == 1
						if ok {
							data.Company = data.Companies[0]
						}
					case 1:
						ok = ok && status == 200
					case 2:
						ok = ok && status == 403 && data.Error.Code == "no_access"
					case 3:
						ok = ok && status == 403 && data.Error.Code == "no_branch_access"
					}
					if kind >= 2 {
						ok = ok && data.User.ID == uuid.Nil && len(data.Companies) == 0 && data.Company.ID == uuid.Nil
					}
					if kind < 2 {
						ok = ok && data.Company.ID == u.company && len(data.Company.Branches) == 1 && data.Company.Branches[0].ID == u.branch
					}
					results <- result{kind, elapsed, ok, status}
				}
			}
		}()
	}
	waiting.Wait()
	before := pool.Stat()
	begin := time.Now()
	close(start)
	wg.Wait()
	duration := time.Since(begin)
	after := pool.Stat()
	close(results)
	var samples [4][]time.Duration
	failed := 0
	for r := range results {
		samples[r.kind] = append(samples[r.kind], r.elapsed)
		if !r.ok {
			if failed < 3 {
				t.Logf("unexpected response class=%d status=%d", r.kind, r.status)
			}
			failed++
		}
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	t.Logf("100 companies 500 branches 500 users %d concurrent. CPU=%d GoSysMiB=%.1f DBMiB=%.1f conns=%d/%d pool empty acquires=%d elapsed=%s errors=%d/%d", len(users), runtime.GOMAXPROCS(0), float64(mem.Sys)/(1<<20), float64(size)/(1<<20), after.TotalConns(), after.MaxConns(), after.EmptyAcquireCount()-before.EmptyAcquireCount(), duration, failed, cap(results))
	for i, values := range samples {
		slices.Sort(values)
		if len(values) != 500 {
			t.Fatal("sample count")
		}
		t.Logf("%s n=%d p50=%s p95=%s", []string{"me", "permissions", "foreign company", "foreign branch"}[i], len(values), values[249], values[474])
	}
	if failed != 0 {
		t.Fatal("response or context mismatch")
	}

	// Drain the actual pool, exercise the readiness gate, then release it.
	// A session deletion sent during the outage must have no effect.
	u := users[0]
	var sid uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM sessions WHERE user_id=$1", u.id).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	path := "/me/sessions/" + sid.String()
	func() {
		var held []*pgxpool.Conn
		defer func() {
			for _, c := range held {
				c.Release()
			}
		}()
		deadline, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		for range after.MaxConns() {
			c, err := pool.Acquire(deadline)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		if srv.ready.Check(deadline).Ready {
			t.Fatal("pool exhaustion did not block readiness")
		}
		if code, _ := call(u, "DELETE", path, uuid.Nil); code != 503 {
			t.Fatalf("write during outage returned %d", code)
		}
	}()
	recovery := time.Now()
	for attempt := 1; attempt <= 3; attempt++ {
		if srv.ready.Check(ctx).Ready {
			break
		}
		if attempt == 3 {
			t.Fatal("recovery exceeded three checks")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if code, _ := call(u, "GET", "/me", uuid.Nil); code != 200 {
		t.Fatalf("session unavailable after recovery: %d", code)
	}
	t.Logf("pool release to successful authenticated read %s", time.Since(recovery))
	for _, want := range []int{204, 401} {
		if code, _ := call(u, "DELETE", path, uuid.Nil); code != want {
			t.Fatalf("revoke returned %d want %d", code, want)
		}
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE user_id=$1 AND entity_id=$2 AND action='auth.session_revoked'", u.id, sid.String()).Scan(&count); err != nil || count != 1 {
		t.Fatalf("revocation audit count %d err=%v", count, err)
	}
	t.Log("blocked write 503, revoke 204, replay 401, one revocation event")
}
