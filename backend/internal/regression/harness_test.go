package regression

// The harness: one throwaway database and one API process per test binary run.
//
//   SPJ_REGRESSION_API           path of the API binary under test (required; tests skip without it)
//   REGRESSION_DATABASE_URL      a disposable database on a local PostgreSQL 17 server; the harness
//                                makes its own database next to it and drops it at the end
//   SPJ_REGRESSION_MODE          clean (default): migrate and seed the demo on an empty database
//                                upgrade: seed with SPJ_REGRESSION_PREVIOUS_API first, add synthetic
//                                documents there, then start the API under test on that database
//   SPJ_REGRESSION_PREVIOUS_API  the previous release's API binary (upgrade mode)
//   SPJ_REGRESSION_SRC           the checkout the API was built from, for the document checks
//   SPJ_REGRESSION_ROLES         1: separate database logins (F10). After the database is made (and
//                                seeded by the previous release in upgrade mode), deploy/db-roles.sql
//                                from SPJ_REGRESSION_SRC creates an owner, a runtime and a maintenance
//                                login; the release runs as the owner, the API serves as the runtime
//                                login and backs up and restores as the maintenance login
//   SPJ_PG_BIN                   folder with pg_dump, pg_restore and psql, for the backup checks
//
// Everything is synthetic: demo users, demo companies and documents the tests make themselves.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/testdb"
)

const demoPassword = "Spj@Demo2026" // seed.DemoPassword; synthetic development data only
const jwtSecret = "regression-only-secret-0123456789abcdefghij"

var env struct {
	ready     bool
	skip      string
	mode      string
	api       string
	previous  string
	src       string
	pgBin     string
	adminURL  string
	dbName    string
	dbURL     string
	base      string // http://127.0.0.1:port/api/v1
	proc      *apiProc
	smtp      *smtpSink
	backupDir string
	upgrade   upgradeFacts
	ids       ids
	roles     *roleURLs // set in roles mode, once the logins exist
}

// roleURLs are the connections of the separate logins in roles mode.
type roleURLs struct {
	owner, runtime, maintenance string
}

type ids struct {
	company map[string]string            // company code -> id
	branch  map[string]map[string]string // company code -> branch code -> id
}

func TestMain(m *testing.M) {
	code := func() int {
		if err := setup(); err != nil {
			fmt.Fprintln(os.Stderr, "regression setup failed:", err)
			if env.proc != nil {
				fmt.Fprintln(os.Stderr, env.proc.logTail())
			}
			teardown()
			return 1
		}
		defer teardown()
		return m.Run()
	}()
	os.Exit(code)
}

func setup() error {
	env.api = os.Getenv("SPJ_REGRESSION_API")
	if env.api == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			return fmt.Errorf("SPJ_REGRESSION_API is not set, and SPJ_REQUIRE_DB_TESTS=1 makes this suite mandatory")
		}
		env.skip = "SPJ_REGRESSION_API is not set"
		return nil
	}
	env.adminURL = os.Getenv("REGRESSION_DATABASE_URL")
	if err := testdb.Check(env.adminURL); err != nil {
		return fmt.Errorf("REGRESSION_DATABASE_URL: %w", err)
	}
	env.mode = os.Getenv("SPJ_REGRESSION_MODE")
	if env.mode == "" {
		env.mode = "clean"
	}
	env.previous = os.Getenv("SPJ_REGRESSION_PREVIOUS_API")
	if env.mode == "upgrade" && env.previous == "" {
		return fmt.Errorf("upgrade mode needs SPJ_REGRESSION_PREVIOUS_API")
	}
	env.src = os.Getenv("SPJ_REGRESSION_SRC")
	env.pgBin = os.Getenv("SPJ_PG_BIN")
	if env.pgBin == "" {
		if p, err := exec.LookPath("pg_dump"); err == nil {
			env.pgBin = filepath.Dir(p)
		}
	}
	var err error
	env.backupDir, err = os.MkdirTemp("", "spj-regression-backups-")
	if err != nil {
		return err
	}
	env.smtp, err = startSMTP()
	if err != nil {
		return err
	}
	env.dbName = "spj_regr_" + env.mode + "_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "") + "_test"
	if env.dbURL, err = createDatabase(env.dbName); err != nil {
		return err
	}
	if env.mode == "upgrade" {
		if err := preparePrevious(); err != nil {
			return fmt.Errorf("previous release: %w", err)
		}
	}
	if os.Getenv("SPJ_REGRESSION_ROLES") == "1" {
		if err := provisionRoles(); err != nil {
			return fmt.Errorf("database logins: %w", err)
		}
	}
	// The release command applies migrations, backfills and the demo seed. Since F09 ordinary
	// start-up does none of these; the baseline build still does them at start as well, harmlessly.
	if out, err := releaseAPI(env.api, env.dbURL); err != nil {
		return fmt.Errorf("release: %w\n%s", err, out)
	}
	if env.proc, err = startAPI(env.api, env.dbURL, true, nil); err != nil {
		return err
	}
	env.base = env.proc.base
	if err := loadIDs(); err != nil {
		return err
	}
	env.ready = true
	return nil
}

func teardown() {
	if env.proc != nil {
		env.proc.stop()
	}
	if env.dbName != "" && os.Getenv("SPJ_REGRESSION_KEEP") != "1" {
		_ = dropDatabase(env.dbName)
		dropRoles()
	}
	if env.smtp != nil {
		env.smtp.close()
	}
	if env.backupDir != "" {
		_ = os.RemoveAll(env.backupDir)
	}
}

// need skips a test when the suite is not configured.
func need(t *testing.T) {
	t.Helper()
	if !env.ready {
		t.Skip(env.skip)
	}
}

// notApplicable marks a check that has nothing to test in this build or mode.
func notApplicable(t *testing.T, why string) {
	t.Helper()
	t.Skip("N/A: " + why)
}

// --- databases ------------------------------------------------------------------------------

func adminPool(ctx context.Context) (*pgxpool.Pool, error) { return pgxpool.New(ctx, env.adminURL) }

func createDatabase(name string) (string, error) {
	if err := testdb.Check(withDB(env.adminURL, name)); err != nil {
		return "", err
	}
	ctx := context.Background()
	p, err := adminPool(ctx)
	if err != nil {
		return "", err
	}
	defer p.Close()
	if _, err := p.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		return "", err
	}
	return withDB(env.adminURL, name), nil
}

func dropDatabase(name string) error {
	ctx := context.Background()
	p, err := adminPool(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	_, err = p.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	return err
}

func withDB(raw, name string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.Path = "/" + name
	return u.String()
}

// dbPool opens the suite's database directly, for read-only checks of what the API wrote.
func dbPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(context.Background(), env.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func scalar[T any](t *testing.T, p *pgxpool.Pool, q string, args ...any) T {
	t.Helper()
	var v T
	if err := p.QueryRow(context.Background(), q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

// --- the API process ------------------------------------------------------------------------

type apiProc struct {
	cmd  *exec.Cmd
	base string
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{}
}

func (p *apiProc) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.Write(b)
}

func (p *apiProc) logTail() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.out.String()
	if len(s) > 4000 {
		s = s[len(s)-4000:]
	}
	return s
}

func (p *apiProc) stop() {
	if p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(15 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func apiEnv(dbURL string, port int, seedDemo bool, extra map[string]string) []string {
	vars := map[string]string{
		"APP_ENV":      "development",
		"DATABASE_URL": dbURL,
		"JWT_SECRET":   jwtSecret,
		"HTTP_ADDR":    "127.0.0.1:" + strconv.Itoa(port),
		"APP_BASE_URL": "http://127.0.0.1:" + strconv.Itoa(port),
		"BACKUP_DIR":   env.backupDir,
		"SMTP_HOST":    "127.0.0.1",
		"SMTP_PORT":    strconv.Itoa(env.smtp.port),
		"MAIL_FROM":    "SPJ Regression <regression@example.com>",
		"SEED_DEMO":    strconv.FormatBool(seedDemo),
		// The demo admins have no authenticator app; the B05 F25 default (privileged users must use
		// two-step sign-in) is checked in cmd/api f25_signin_db_test.go and by the config default test.
		"MFA_FOR_ADMINS": "false",
	}
	if env.pgBin != "" {
		vars["PG_BIN"] = env.pgBin
	}
	// In roles mode the API serves the main test database as the runtime login and backs it up as
	// the maintenance login; databases a test makes for itself keep the administrator's login.
	if env.roles != nil && dbURL == env.dbURL {
		vars["DATABASE_URL"] = env.roles.runtime
		vars["MAINTENANCE_DATABASE_URL"] = env.roles.maintenance
	}
	for k, v := range extra {
		vars[k] = v
	}
	out := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.TempDir(), "TZ=UTC"}
	for k, v := range vars {
		out = append(out, k+"="+v)
	}
	return out
}

func startAPI(bin, dbURL string, seedDemo bool, extra map[string]string) (*apiProc, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	p := &apiProc{base: fmt.Sprintf("http://127.0.0.1:%d/api/v1", port), done: make(chan struct{})}
	p.cmd = exec.Command(bin, "-env", os.DevNull)
	p.cmd.Env = apiEnv(dbURL, port, seedDemo, extra)
	p.cmd.Stdout, p.cmd.Stderr = p, p
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	go func() { _ = p.cmd.Wait(); close(p.done) }()
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-p.done:
			return p, fmt.Errorf("the API exited during start-up")
		default:
		}
		resp, err := http.Get(p.base + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return p, nil
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	p.stop()
	return p, fmt.Errorf("the API did not report healthy within 120 seconds")
}

// releaseAPI runs the build's release command (-migrate-only, which every tested build knows)
// with the demo seed.
func releaseAPI(bin, dbURL string) (string, error) {
	port, err := freePort()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-env", os.DevNull, "-migrate-only")
	var extra map[string]string
	if env.roles != nil && dbURL == env.dbURL {
		extra = map[string]string{"MIGRATION_DATABASE_URL": env.roles.owner}
	}
	cmd.Env = apiEnv(dbURL, port, true, extra)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// runAPI runs the binary to completion with extra arguments (for -setup and -migrate-only).
func runAPI(t *testing.T, bin, dbURL string, seedDemo bool, extra map[string]string, args ...string) (string, error) {
	t.Helper()
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, append([]string{"-env", os.DevNull}, args...)...)
	cmd.Env = apiEnv(dbURL, port, seedDemo, extra)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd = exec.CommandContext(ctx, cmd.Path, cmd.Args[1:]...)
	cmd.Env = apiEnv(dbURL, port, seedDemo, extra)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// --- HTTP clients ---------------------------------------------------------------------------

type client struct {
	t      *testing.T
	base   string
	hc     *http.Client
	branch string
	who    string
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: base, hc: &http.Client{Jar: jar, Timeout: 60 * time.Second}}
}

// sessions keeps one signed-in cookie jar per demo user for the whole run: the API allows 20
// sign-ins a minute from one address and 10 per account in 15 minutes, and the suite must not
// trip its own brute-force limits.
var sessions = map[string]http.CookieJar{}

// login returns a client signed in as a demo user on the API under test, reusing the user's
// session when it still works, and fails the test if signing in does not work.
func login(t *testing.T, email string) *client {
	t.Helper()
	if jar, ok := sessions[email]; ok {
		c := &client{t: t, base: env.base, hc: &http.Client{Jar: jar, Timeout: 60 * time.Second}, who: email}
		if st, _ := c.do("GET", "/me", nil); st == http.StatusOK {
			return c
		}
		if st, _ := c.do("POST", "/auth/refresh", nil); st == http.StatusOK {
			if st, _ := c.do("GET", "/me", nil); st == http.StatusOK {
				return c
			}
		}
	}
	c := newClient(t, env.base)
	c.who = email
	st, body := c.do("POST", "/auth/login", map[string]string{"email": email, "password": demoPassword})
	if st != http.StatusOK {
		t.Fatalf("sign-in as %s: %d %s", email, st, body)
	}
	sessions[email] = c.hc.Jar
	return c
}

func (c *client) at(branch string) *client {
	cp := *c
	cp.branch = branch
	return &cp
}

func (c *client) do(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	ctype := ""
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
		ctype = "application/octet-stream"
	case string:
		rd = strings.NewReader(b)
		ctype = "text/plain"
	default:
		buf, err := json.Marshal(b)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(buf)
		ctype = "application/json"
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", "regression")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if method == "POST" && needsRequestIdentity(path) {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	if c.branch != "" {
		req.Header.Set("X-Branch-ID", c.branch)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// raw returns the status, the body and the content type.
func (c *client) raw(method, path string, body any) (int, []byte, string) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+path, nil)
	if body != nil {
		buf, _ := json.Marshal(body)
		req, _ = http.NewRequest(method, c.base+path, bytes.NewReader(buf))
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Requested-With", "regression")
	if c.branch != "" {
		req.Header.Set("X-Branch-ID", c.branch)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out, resp.Header.Get("Content-Type")
}

func needsRequestIdentity(path string) bool {
	p := strings.Split(path, "?")[0]
	for _, suffix := range []string{
		"/finance/journals", "/finance/payments",
		"/sales/invoices", "/purchase/bills",
		"/sales/quotations", "/sales/orders", "/purchase/orders",
		"/sales/credit-notes", "/purchase/debit-notes",
		"/purchase/receipts",
		"/inventory/adjustments", "/inventory/transfers",
		"/manufacturing/boms",
		"/sales/customers", "/purchase/suppliers", "/inventory/items",
		"/hr/employees",
		"/masters/parties",
		"/finance/accounts",
		"/hr/leave/types",
		"/hr/leave",
	} {
		if strings.HasSuffix(p, suffix) {
			return true
		}
	}
	return false
}

// callKey sends a request with an Idempotency-Key and returns the status and body.
func (c *client) callKey(method, path, key string, body any) (int, []byte) {
	c.t.Helper()
	buf, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	req, err := http.NewRequest(method, c.base+path, bytes.NewReader(buf))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "regression")
	req.Header.Set("Idempotency-Key", key)
	if c.branch != "" {
		req.Header.Set("X-Branch-ID", c.branch)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// call sends a request, requires the status and returns the decoded JSON body.
func (c *client) call(method, path string, body any, want int) J {
	c.t.Helper()
	st, out := c.do(method, path, body)
	if st != want {
		c.t.Fatalf("%s %s as %s: got %d, want %d: %s", method, path, c.who, st, want, clip(out))
	}
	return decode(c.t, out)
}

func (c *client) get(path string) J { c.t.Helper(); return c.call("GET", path, nil, http.StatusOK) }

// status sends a request and returns only the status code and error code, for deny checks.
func (c *client) status(method, path string, body any) (int, string) {
	c.t.Helper()
	st, out := c.do(method, path, body)
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(out, &e)
	return st, e.Error.Code
}

func clip(b []byte) string {
	if len(b) > 800 {
		return string(b[:800]) + "…"
	}
	return string(b)
}

// J is a decoded JSON value with a small path helper.
type J struct{ v any }

func decode(t *testing.T, b []byte) J {
	t.Helper()
	if len(bytes.TrimSpace(b)) == 0 {
		return J{}
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatalf("not JSON: %v: %s", err, clip(b))
	}
	return J{v}
}

// P walks a dotted path: "report.rows.0.total".
func (j J) P(path string) J {
	cur := j.v
	if path == "" {
		return j
	}
	for _, k := range strings.Split(path, ".") {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[k]
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(x) {
				return J{}
			}
			cur = x[i]
		default:
			return J{}
		}
	}
	return J{cur}
}

func (j J) S() string {
	switch x := j.v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func (j J) Exists() bool { return j.v != nil }

func (j J) Len() int {
	switch x := j.v.(type) {
	case []any:
		return len(x)
	case map[string]any:
		return len(x)
	}
	return 0
}

func (j J) Arr() []J {
	x, _ := j.v.([]any)
	out := make([]J, len(x))
	for i, v := range x {
		out[i] = J{v}
	}
	return out
}

// Find returns the first element of an array whose field equals the value.
func (j J) Find(field, value string) J {
	for _, e := range j.Arr() {
		if e.P(field).S() == value {
			return e
		}
	}
	return J{}
}

// F parses a decimal string or number as float64 (money and quantities in the API are strings).
func (j J) F() float64 {
	f, _ := strconv.ParseFloat(j.S(), 64)
	return f
}

func eqMoney(t *testing.T, what string, got float64, want float64) {
	t.Helper()
	if d := got - want; d > 0.005 || d < -0.005 {
		t.Errorf("%s: got %.2f, want %.2f", what, got, want)
	}
}

// --- demo identifiers -----------------------------------------------------------------------

func loadIDs() error {
	t := &testing.T{}
	_ = t
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	post := func(path string, body any) (*http.Response, error) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", env.base+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "regression")
		return hc.Do(req)
	}
	resp, err := post("/auth/login", map[string]string{"email": "admin@spj.local", "password": demoPassword})
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("demo admin sign-in: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("GET", env.base+"/me", nil)
	req.Header.Set("X-Requested-With", "regression")
	resp, err = hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var me struct {
		Companies []struct {
			ID       string `json:"id"`
			Code     string `json:"code"`
			Branches []struct {
				ID   string `json:"id"`
				Code string `json:"code"`
			} `json:"branches"`
		} `json:"companies"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		return err
	}
	env.ids.company = map[string]string{}
	env.ids.branch = map[string]map[string]string{}
	for _, c := range me.Companies {
		env.ids.company[c.Code] = c.ID
		env.ids.branch[c.Code] = map[string]string{}
		for _, b := range c.Branches {
			env.ids.branch[c.Code][b.Code] = b.ID
			// A new install seeds the demo branches with 4-character codes (CODE-LOCK-01, B04);
			// an upgraded one keeps the older codes. Tests name a demo branch by its older key.
			if key, ok := demoBranchKey[c.Code+"/"+b.Code]; ok {
				env.ids.branch[c.Code][key] = b.ID
				demoBranchCode[c.Code+"/"+key] = b.Code
			}
		}
	}
	for _, code := range []string{"SPJT", "SPJE", "SPJF", "SPJR"} {
		if env.ids.company[code] == "" {
			return fmt.Errorf("demo company %s is missing", code)
		}
	}
	return nil
}

// co returns the API prefix of a demo company: /c/{id}.
func co(code string) string { return "/c/" + env.ids.company[code] }

func br(company, branch string) string { return env.ids.branch[company][branch] }

// demoBranchKey maps the demo seed's 4-character branch codes (new installs since CODE-LOCK-01) to
// the older keys the tests use; demoBranchCode is filled at start with the code a run actually has.
var (
	demoBranchKey = map[string]string{
		"SPJT/HOMB": "HO", "SPJT/PUNE": "PUN", "SPJT/BHWD": "BHW",
		"SPJE/HONK": "HO", "SPJE/NSKP": "NSK",
		"SPJF/HOPN": "HO", "SPJF/CHKN": "CHK", "SPJF/DEPO": "DEP",
		"SPJR/HOTN": "HO", "SPJR/ANDH": "AND", "SPJR/THNE": "THN",
		"SPJL/HONM": "HO",
	}
	demoBranchCode = map[string]string{}
)

// demoCode is the code a demo branch has in this run: the older key on an upgraded database,
// its 4-character code on a new install.
func demoCode(company, key string) string {
	if c, ok := demoBranchCode[company+"/"+key]; ok {
		return c
	}
	return key
}

// unique returns a short code that no other run uses.
func unique(prefix string) string {
	return prefix + strings.ToUpper(strings.ReplaceAll(uuid.NewString()[:6], "-", ""))
}

var code4Seq atomic.Int64

// code4 returns a 4-character code: the letter and a 3-digit number that no other call in this
// run returns. It meets the company, branch and location rule of CODE-LOCK-01 (exactly 4 letters
// or digits) and the older 2-to-10 rule, so the same test runs against every binary. Each run
// has its own database, and the digits keep it apart from the demo codes, which are all letters.
func code4(letter string) string {
	return fmt.Sprintf("%s%03d", letter[:1], code4Seq.Add(1)%1000)
}

func today() string { return time.Now().In(ist).Format("2006-01-02") }

var ist = time.FixedZone("IST", 5*3600+1800)

// --- a fake SMTP server ---------------------------------------------------------------------

// smtpSink accepts mail on localhost without TLS or authentication and keeps it in memory, so
// email tests never reach a real mail service.
type smtpSink struct {
	l    net.Listener
	port int
	mu   sync.Mutex
	msgs []mailMsg
}

type mailMsg struct {
	From string
	To   []string
	Data string
}

func startSMTP() (*smtpSink, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &smtpSink{l: l, port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s, nil
}

func (s *smtpSink) close() { _ = s.l.Close() }

func (s *smtpSink) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	r := bufio.NewReader(conn)
	w := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	w("220 regression.local ESMTP")
	var cur mailMsg
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			w("250 regression.local")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			cur = mailMsg{From: strings.TrimSpace(line[10:])}
			w("250 OK")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			cur.To = append(cur.To, strings.Trim(strings.TrimSpace(line[8:]), "<>"))
			w("250 OK")
		case cmd == "DATA":
			w("354 end with .")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(l, "\r\n") == "." {
					break
				}
				b.WriteString(l)
			}
			cur.Data = b.String()
			s.mu.Lock()
			s.msgs = append(s.msgs, cur)
			s.mu.Unlock()
			w("250 queued")
		case cmd == "QUIT":
			w("221 bye")
			return
		case cmd == "RSET", cmd == "NOOP":
			w("250 OK")
		default:
			w("502 not implemented")
		}
	}
}

func (s *smtpSink) to(addr string) []mailMsg {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []mailMsg
	for _, m := range s.msgs {
		for _, to := range m.To {
			if strings.EqualFold(to, addr) {
				out = append(out, m)
			}
		}
	}
	return out
}

// provisionRoles creates the owner, runtime and maintenance logins for the test database with the
// candidate's own deploy/db-roles.sql. Role names are unique per run (roles belong to the whole
// server) and are dropped with the database; passwords are random and live only in this process.
func provisionRoles() error {
	sqlFile := filepath.Join(env.src, "deploy", "db-roles.sql")
	if env.src == "" {
		return errors.New("roles mode needs SPJ_REGRESSION_SRC (the checkout holding deploy/db-roles.sql)")
	}
	psql := "psql"
	if env.pgBin != "" {
		psql = filepath.Join(env.pgBin, "psql")
	}
	suffix := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	names := map[string]string{"owner": "spj_regr_owner_" + suffix, "runtime": "spj_regr_run_" + suffix, "maintenance": "spj_regr_maint_" + suffix}
	pass := map[string]string{}
	args := []string{"--no-psqlrc", "--quiet", "--dbname=" + env.dbURL, "--file=" + sqlFile}
	for k, n := range names {
		pass[k] = strings.ReplaceAll(uuid.NewString(), "-", "")
		args = append(args, "--set="+k+"="+n, "--set="+k+"_password="+pass[k])
	}
	if out, err := exec.Command(psql, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\n%s", sqlFile, err, out)
	}
	rolesToDrop = []string{names["maintenance"], names["runtime"], names["owner"]}
	as := func(k string) string {
		u, _ := url.Parse(env.dbURL)
		u.User = url.UserPassword(names[k], pass[k])
		return u.String()
	}
	m, _ := url.Parse(as("maintenance"))
	q := m.Query()
	q.Set("options", "-c role="+names["owner"])
	// libpq decodes %20 but not "+" in a connection URL, so spaces are written as %20.
	m.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	env.roles = &roleURLs{owner: as("owner"), runtime: as("runtime"), maintenance: m.String()}
	return nil
}

// rolesToDrop are the logins provisionRoles made, dropped after the database in teardown.
var rolesToDrop []string

func dropRoles() {
	if len(rolesToDrop) == 0 {
		return
	}
	ctx := context.Background()
	p, err := adminPool(ctx)
	if err != nil {
		return
	}
	defer p.Close()
	for _, r := range rolesToDrop {
		_, _ = p.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize())
	}
}
