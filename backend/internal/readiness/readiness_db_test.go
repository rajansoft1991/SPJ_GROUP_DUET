package readiness

// Process tests for liveness and readiness (F11). Each test makes a throwaway *_test database on
// the server named by READY_DATABASE_URL (checked by internal/testdb), runs this build's API
// against it through a small TCP relay the test can cut and restore (a lost database without
// stopping any PostgreSQL server), and drops the database at the end. A reverse proxy in front of
// the API stands in for Caddy (/api/* to the API) and the web app's /api rewrite.
//
//   READY_DATABASE_URL  administrator connection to a local *_test database
//   SPJ_READY_API       this build's API binary
//   SPJ_PG_BIN          PostgreSQL client tools, for the restore test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/testdb"
)

// relay forwards TCP connections to PostgreSQL until cut.
type relay struct {
	addr, target string
	mu           sync.Mutex
	ln           net.Listener
	conns        map[net.Conn]bool
}

func newRelay(t *testing.T, target string) *relay {
	t.Helper()
	r := &relay{target: target, conns: map[net.Conn]bool{}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.addr = ln.Addr().String()
	r.serve(ln)
	t.Cleanup(r.cut)
	return r
}

func (r *relay) serve(ln net.Listener) {
	r.mu.Lock()
	r.ln = ln
	r.mu.Unlock()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			d, err := net.Dial("tcp", r.target)
			if err != nil {
				c.Close()
				continue
			}
			r.mu.Lock()
			r.conns[c], r.conns[d] = true, true
			r.mu.Unlock()
			go func() { _, _ = io.Copy(d, c); d.Close(); c.Close() }()
			go func() { _, _ = io.Copy(c, d); d.Close(); c.Close() }()
		}
	}()
}

// cut closes the listener and every open connection: the database is gone for the API.
func (r *relay) cut() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ln != nil {
		r.ln.Close()
		r.ln = nil
	}
	for c := range r.conns {
		c.Close()
	}
	r.conns = map[net.Conn]bool{}
}

// restore listens again on the same address.
func (r *relay) restore(t *testing.T) {
	t.Helper()
	var ln net.Listener
	var err error
	for i := 0; i < 50; i++ {
		if ln, err = net.Listen("tcp", r.addr); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	r.serve(ln)
}

type env struct {
	t                  *testing.T
	api, admin, dbName string
	dbHost, dbUser     string
	backupDir          string
	relay              *relay
	viaRelay           string
	client             *http.Client // with a cookie jar once signed in
}

func setup(t *testing.T, name string) *env {
	t.Helper()
	e := &env{t: t, api: os.Getenv("SPJ_READY_API"), backupDir: t.TempDir()}
	if e.api == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			t.Fatal("SPJ_READY_API must be set: SPJ_REQUIRE_DB_TESTS=1 makes these tests mandatory")
		}
		t.Skip("SPJ_READY_API is not set")
	}
	server := testdb.URL(t, "READY_DATABASE_URL")
	e.dbName = "spj_ready_" + name + "_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "") + "_test"
	c, err := pgx.Connect(context.Background(), server)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	if _, err := c.Exec(context.Background(), "CREATE DATABASE "+e.dbName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), server)
		if err == nil {
			_, _ = c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+e.dbName+" WITH (FORCE)")
			c.Close(context.Background())
		}
	})
	u, _ := url.Parse(server)
	u.Path = "/" + e.dbName
	e.admin = u.String()
	e.dbHost, e.dbUser = u.Host, u.User.Username()
	if u.Port() == "" {
		e.dbHost = u.Hostname() + ":5432"
	}
	e.relay = newRelay(t, e.dbHost)
	u.Host = e.relay.addr
	e.viaRelay = u.String()
	return e
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func (e *env) vars(port int, dbURL string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.TempDir(), "TZ=UTC",
		"APP_ENV=development", "JWT_SECRET=readiness-test-only-secret-0123456789abc",
		"HTTP_ADDR=127.0.0.1:" + strconv.Itoa(port), "APP_BASE_URL=http://127.0.0.1:" + strconv.Itoa(port),
		"BACKUP_DIR=" + e.backupDir, "PG_BIN=" + os.Getenv("SPJ_PG_BIN"), "SEED_DEMO=true", "DATABASE_URL=" + dbURL, "READY_CHECK_INTERVAL=300ms"}
}

// release runs "api -release" with the demo data, straight to the database; extra flags follow.
func (e *env) release(flags ...string) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.api, append([]string{"-env", os.DevNull, "-release"}, flags...)...)
	cmd.Env = e.vars(freePort(e.t), e.admin)
	if out, err := cmd.CombinedOutput(); err != nil {
		e.t.Fatalf("api -release: %v\n%s", err, out)
	}
}

type proc struct {
	cmd  *exec.Cmd
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{}
	base string
}

func (p *proc) Write(b []byte) (int, error) { p.mu.Lock(); defer p.mu.Unlock(); return p.out.Write(b) }
func (p *proc) log() string                 { p.mu.Lock(); defer p.mu.Unlock(); return p.out.String() }

func (e *env) start(dbURL string) *proc {
	e.t.Helper()
	return e.startArgs(dbURL)
}

// startArgs starts the API with extra flags.
func (e *env) startArgs(dbURL string, args ...string) *proc {
	e.t.Helper()
	port := freePort(e.t)
	p := &proc{done: make(chan struct{}), base: fmt.Sprintf("http://127.0.0.1:%d", port)}
	p.cmd = exec.Command(e.api, append([]string{"-env", os.DevNull}, args...)...)
	p.cmd.Env = e.vars(port, dbURL)
	p.cmd.Stdout, p.cmd.Stderr = p, p
	if err := p.cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	go func() { _ = p.cmd.Wait(); close(p.done) }()
	e.t.Cleanup(func() {
		select {
		case <-p.done:
			return
		default:
		}
		_ = p.cmd.Process.Signal(os.Interrupt)
		select {
		case <-p.done:
		case <-time.After(20 * time.Second):
			_ = p.cmd.Process.Kill()
			<-p.done
		}
	})
	return p
}

func (p *proc) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *proc) exited(t *testing.T) string {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(time.Minute):
		t.Fatalf("the API kept running:\n%s", p.log())
	}
	if p.cmd.ProcessState.Success() {
		t.Fatalf("the API exited with success:\n%s", p.log())
	}
	return p.log()
}

type answer struct {
	code int
	body string
	m    map[string]any
}

func (e *env) do(method, base, path, body string) answer {
	e.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, base+"/api/v1"+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	client := e.client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return answer{code: -1, body: err.Error()} // not listening yet, or gone
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	a := answer{code: resp.StatusCode, body: string(b)}
	_ = json.Unmarshal(b, &a.m)
	// No answer may name the database server, its user, its port or its address.
	_, port, _ := net.SplitHostPort(e.dbHost)
	_, relayPort, _ := net.SplitHostPort(e.relay.addr)
	for _, s := range []string{"postgres://", e.dbName, e.dbUser + "@", "user=", "host=", ":" + port, ":" + relayPort, "dial tcp"} {
		if strings.Contains(a.body, s) {
			e.t.Errorf("%s %s answer reveals %q: %s", method, path, s, a.body)
		}
	}
	return a
}

func (a answer) reason() string {
	if rs, ok := a.m["reasons"].([]any); ok && len(rs) > 0 {
		return fmt.Sprint(rs[0].(map[string]any)["code"])
	}
	return ""
}

func (a answer) errCode() string {
	if e, ok := a.m["error"].(map[string]any); ok {
		return fmt.Sprint(e["code"])
	}
	return ""
}

const login = `{"email":"admin@spj.local","password":"Spj@Demo2026"}` // synthetic demo data only

func (e *env) waitReady(base string, want int, reason string) answer {
	e.t.Helper()
	deadline := time.Now().Add(time.Minute)
	var a answer
	for time.Now().Before(deadline) {
		if a = e.do("GET", base, "/health/ready", ""); a.code == want && (reason == "" || a.reason() == reason) {
			return a
		}
		time.Sleep(200 * time.Millisecond)
	}
	e.t.Fatalf("readiness never became %d %s; last %d %s", want, reason, a.code, a.body)
	return a
}

// proxied puts a reverse proxy in front of the API, as Caddy and the web app's rewrite do.
func proxied(t *testing.T, base string) string {
	u, _ := url.Parse(base)
	s := httptest.NewServer(httputil.NewSingleHostReverseProxy(u))
	t.Cleanup(s.Close)
	return s.URL
}

// A start that fails is a stopped process with the reason in its log; it never serves.
func TestReadinessStartupFailureStopsTheProcess(t *testing.T) {
	e := setup(t, "startup")
	e.relay.cut()
	out := e.start(e.viaRelay).exited(t)
	if !strings.Contains(out, "cannot reach PostgreSQL") {
		t.Errorf("start with no database: no actionable reason:\n%s", out)
	}
	e.relay.restore(t)
	out = e.start(e.viaRelay).exited(t)
	if !strings.Contains(out, "no SPJ_GROUP_DUET schema") || !strings.Contains(out, "api -release") {
		t.Errorf("start on an empty database: no actionable reason:\n%s", out)
	}
}

// A database lost after start leaves the API live but not ready, business requests refused, and
// it serves again by itself when the database is back, directly and through a proxy.
func TestReadinessLostDatabaseAfterStart(t *testing.T) {
	e := setup(t, "lost")
	e.release()
	p := e.start(e.viaRelay)
	front := proxied(t, p.base)
	e.waitReady(p.base, 200, "")
	for _, base := range []string{p.base, front} {
		if a := e.do("GET", base, "/health/live", ""); a.code != 200 || a.m["status"] != "alive" {
			t.Fatalf("live at %s: %d %s", base, a.code, a.body)
		}
		if a := e.do("GET", base, "/health", ""); a.code != 200 || a.body != `{"status":"ok"}`+"\n" && a.m["status"] != "ok" {
			t.Fatalf("health at %s: %d %s", base, a.code, a.body)
		}
		if a := e.do("POST", base, "/auth/login", login); a.code != 200 {
			t.Fatalf("login at %s: %d %s", base, a.code, a.body)
		}
	}

	e.relay.cut()
	e.waitReady(p.base, 503, DatabaseUnavailable)
	for _, base := range []string{p.base, front} {
		if !p.alive() {
			t.Fatalf("the API stopped when the database went away:\n%s", p.log())
		}
		if a := e.do("GET", base, "/health/live", ""); a.code != 200 {
			t.Errorf("live at %s while the database is lost: %d %s", base, a.code, a.body)
		}
		if a := e.do("GET", base, "/health/ready", ""); a.code != 503 || a.reason() != DatabaseUnavailable {
			t.Errorf("ready at %s while the database is lost: %d %s", base, a.code, a.body)
		}
		if a := e.do("GET", base, "/health", ""); a.code != 503 || a.errCode() != "db_down" {
			t.Errorf("health at %s while the database is lost: %d %s", base, a.code, a.body)
		}
		if a := e.do("POST", base, "/auth/login", login); a.code != 503 || a.errCode() != "not_ready" {
			t.Errorf("login at %s while the database is lost: %d %s", base, a.code, a.body)
		}
	}
	if !strings.Contains(p.log(), "readiness: not ready") {
		t.Errorf("the log does not say the API became unready:\n%s", p.log())
	}

	pid := p.cmd.Process.Pid
	e.relay.restore(t)
	e.waitReady(front, 200, "")
	if a := e.do("POST", front, "/auth/login", login); a.code != 200 {
		t.Errorf("login after the database came back: %d %s", a.code, a.body)
	}
	if !p.alive() || p.cmd.Process.Pid != pid {
		t.Error("the API restarted to recover")
	}
}

// A schema that no longer matches the build makes the running API unready; a successful
// release makes it ready again without a restart.
func TestReadinessSchemaMismatchAndUpgrade(t *testing.T) {
	e := setup(t, "schema")
	e.release()
	p := e.start(e.admin)
	e.waitReady(p.base, 200, "")
	admin, err := pgx.Connect(context.Background(), e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	exec := func(t *testing.T, sql string) {
		t.Helper()
		if _, err := admin.Exec(context.Background(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	for _, c := range []struct {
		name, change, fix string
		reason            string
		release           bool
	}{
		{"older schema", `DELETE FROM goose_db_version WHERE version_id = (SELECT max(version_id) FROM goose_db_version)`, "", ReleasePending, true},
		{"unfinished historical updates", `DELETE FROM release_state`, "", BackfillPending, true},
		{"newer schema", `INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)`, `DELETE FROM goose_db_version WHERE version_id = 99999`, SchemaNewer, false},
		{"historical updates recorded for an earlier schema", `UPDATE release_state SET schema_version = schema_version - 1`, "", BackfillPending, true},
		{"historical updates from a newer build", `UPDATE release_state SET version = version + 1`, `UPDATE release_state SET version = version - 1`, SchemaNewer, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			exec(t, c.change)
			a := e.waitReady(p.base, 503, c.reason)
			if msg := fmt.Sprint(a.m["reasons"]); !strings.Contains(msg, "api -release") && !strings.Contains(msg, "newer build") {
				t.Errorf("no actionable message: %s", a.body)
			}
			if a := e.do("POST", p.base, "/auth/login", login); a.code != 503 || a.errCode() != "not_ready" {
				t.Errorf("login while the schema does not match: %d %s", a.code, a.body)
			}
			if a := e.do("GET", p.base, "/health", ""); a.code != 503 || a.errCode() != c.reason {
				t.Errorf("health while the schema does not match: %d %s", a.code, a.body)
			}
			if c.release {
				// The successful upgrade, run while this API is connected but serving no business
				// request (it answers 503), which -while-serving allows (docs/RELEASE.md).
				e.release("-while-serving")
			} else {
				exec(t, c.fix)
			}
			e.waitReady(p.base, 200, "")
			if a := e.do("POST", p.base, "/auth/login", login); a.code != 200 {
				t.Errorf("login after the fix: %d %s", a.code, a.body)
			}
		})
	}
	if !p.alive() {
		t.Fatalf("the API stopped:\n%s", p.log())
	}
}

// During an in-app restore the API stays live and reports "restoring"; afterwards it is ready.
func TestReadinessDuringRestore(t *testing.T) {
	e := setup(t, "restore")
	if os.Getenv("SPJ_PG_BIN") == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			t.Fatal("SPJ_PG_BIN must be set")
		}
		t.Skip("SPJ_PG_BIN is not set")
	}
	e.release()
	p := e.start(e.admin)
	e.waitReady(p.base, 200, "")
	jar, _ := cookiejar.New(nil)
	e.client = &http.Client{Jar: jar, Timeout: 5 * time.Minute}
	if a := e.do("POST", p.base, "/auth/login", login); a.code != 200 {
		t.Fatalf("login: %d %s", a.code, a.body)
	}
	c, err := pgx.Connect(context.Background(), e.admin)
	if err != nil {
		t.Fatal(err)
	}
	var company string
	err = c.QueryRow(context.Background(), `SELECT id::text FROM companies WHERE code = 'SPJT'`).Scan(&company)
	c.Close(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	made := e.do("POST", p.base, "/c/"+company+"/admin/backups/", "")
	name, _ := made.m["name"].(string)
	if made.code != 201 || name == "" {
		t.Fatalf("backup: %d %s", made.code, made.body)
	}
	done := make(chan answer, 1)
	go func() {
		done <- e.do("POST", p.base, "/c/"+company+"/admin/backups/"+name+"/restore", `{"confirm":"RESTORE"}`)
	}()
	probe := &http.Client{Timeout: 10 * time.Second}
	sawRestoring := false
	for running := true; running; {
		select {
		case a := <-done:
			if a.code != 200 {
				t.Fatalf("restore: %d %s", a.code, a.body)
			}
			running = false
		default:
			for _, path := range []string{"/health/live", "/health/ready"} {
				resp, err := probe.Get(p.base + "/api/v1" + path)
				if err != nil {
					t.Fatalf("%s during the restore: %v", path, err)
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				switch {
				case path == "/health/live" && resp.StatusCode != 200:
					t.Errorf("live during the restore: %d %s", resp.StatusCode, b)
				case path == "/health/ready" && resp.StatusCode == 503 && strings.Contains(string(b), Restoring):
					sawRestoring = true
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if !sawRestoring {
		t.Error("readiness never reported the restore")
	}
	e.waitReady(p.base, 200, "")
}
