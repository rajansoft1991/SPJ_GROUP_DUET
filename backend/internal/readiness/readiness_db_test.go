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
	"database/sql"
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
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	spjdb "spjerp/internal/db"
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
		"BACKUP_DIR=" + e.backupDir, "PG_BIN=" + os.Getenv("SPJ_PG_BIN"), "SEED_DEMO=true", "DATABASE_URL=" + dbURL, "READY_CHECK_INTERVAL=300ms",
		// The demo super admin has no authenticator app; privileged two-step sign-in (on by default
		// since B05 F25) is covered in cmd/api f25_signin_db_test.go.
		"MFA_FOR_ADMINS=false"}
}

// release runs "api -release" with the demo data, straight to the database; extra flags follow.
func (e *env) release(flags ...string) {
	e.t.Helper()
	if out, err := e.tryRelease(flags...); err != nil {
		e.t.Fatalf("api -release: %v\n%s", err, out)
	}
}

// tryRelease runs "api -release" and returns its output and error, for a release that must fail.
func (e *env) tryRelease(flags ...string) (string, error) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.api, append([]string{"-env", os.DevNull, "-release"}, flags...)...)
	cmd.Env = e.vars(freePort(e.t), e.admin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// migrateTo brings the disposable database to one version with the real migration files of this
// source tree (goose up or down), the way a database of that release looks.
func (e *env) migrateTo(version int64) {
	e.t.Helper()
	sqlDB, err := sql.Open("pgx", e.admin)
	if err != nil {
		e.t.Fatal(err)
	}
	defer sqlDB.Close()
	goose.SetBaseFS(os.DirFS("../db"))
	defer goose.SetBaseFS(nil)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		e.t.Fatal(err)
	}
	current, err := goose.GetDBVersion(sqlDB)
	if err != nil {
		e.t.Fatal(err)
	}
	if current > version {
		err = goose.DownTo(sqlDB, "migrations", version)
	} else {
		err = goose.UpTo(sqlDB, "migrations", version)
	}
	if err != nil {
		e.t.Fatalf("migrate from %d to %d: %v", current, version, err)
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

// versions returns the newest migration version in this build and the one before it.
func versions(t *testing.T) (previous, latest int64) {
	t.Helper()
	v, err := spjdb.MigrationVersions()
	if err != nil || len(v) < 2 {
		t.Fatalf("migration versions: %v %v", v, err)
	}
	return v[len(v)-2], v[len(v)-1]
}

// newestTables names the table the newest migration adds, by version, so the upgrade and drift
// cases look at the newest migration whatever it is. A new migration must be added here.
//
// A migration that adds no table names another object it adds: "policy:table.name" for a
// row-level security policy (00049 adds the type_limit policies, B05 CR1), or "constraint:table.name" for
// a check constraint (00078 widens the voucher types).
var newestTables = map[int64]string{46: "demo_installations", 47: "role_assignment_types", 48: "security_incidents",
	49: "policy:sales_invoices.type_limit", 50: "column:sessions.rotated_at", 51: "column:audit_log.spool_id", 52: "policy:sales_invoices.own_records_by_type", 53: "audit_invoice_dispatch", 54: "request_keys",
	55: "trigger:journal_entries.journal_balance_on_entries", 56: "trigger:sales_invoices.reference_integrity",
	57: "gst_filings", 58: "column:sales_invoices.gstin", 59: "gst_correction_targets", 60: "product_groups", 61: "column:units_of_measure.dimension",
	62: "migration_checksums", 63: "products", 64: "product_units", 65: "product_codes", 66: "product_attribute_choices", 67: "column:products.approval_status", 68: "party_gstins", 69: "column:customers.party_id", 70: "trigger:customers.party02_0_auto_customer", 71: "column:locations.company_id",
	72: "company_financial_years", 73: "function:journal_closing_needs_active", 74: "bank_account_operators", 75: "expense_allocations",
	76: "policy:locations.company_isolation", 77: "column:journal_entries.voucher_type", 78: "constraint:journal_entries.journal_entries_voucher_kind", 79: "column:payments.bounced",
	80: "negative_stock_exemptions", 81: "voucher_number_rewrites", 82: "vat_regime", 83: "group_request_keys",
	84: "column:gst_credit_opening.gstin", 85: "column:journal_entries.refund_payment_id", 86: "function:party_gstin_in_effect",
	87: "function:billing_hold", 88: "function:payment_refunds", 89: "function:gst_attribution",
	90: "function:party_legacy_request_keys",
	91: "column:products.allow_negative_stock",
	92: "function:category_hold",
	93: "payment_allocation_events",
	94: "identity_attachments",
	95: "pack_conversions",
	96: "intercompany_pairs",
	97: "delivery_challans",
	98: "reference_entries", 99: "party_addresses", 100: "product_manufacturers", 101: "godowns", 102: "group_ledgers",
	103: "column:stock_moves.manufacturer_id",
	104: "column:purchase_bills.supplier_irn",
	105: "party_aliases", 106: "tax_reference_rules", 107: "column:payments.party_snapshot",
	109: "geography_imports", 110: "constraint:reference_entries.reference_entries_confidence_allowed",
	111: "column:reference_entries.source_id",
	112: "plugin_installs",
	113: "company_channel_settings",
	114: "column:items.alt_unit",
	115: "function:search_match",
	116: "plugin_branches",
	117: "journal_sources",
	118: "party_credit_overrides", 119: "voucher_amendments", 120: "employee_recovery_charges",
	121: "company_tax_settings", 122: "trigger:items.items_gst_supply",
	123: "column:items.expense_account_id", 124: "operation_keys", 125: "employee_recovery_settlements",
	126: "function:tds_receivable_ready"}

// newestProbe is the query that answers the newest migration's object, or "absent".
func newestProbe(t *testing.T) string {
	t.Helper()
	obj := newestTable(t)
	if p, ok := strings.CutPrefix(obj, "column:"); ok {
		tbl, col, _ := strings.Cut(p, ".")
		return "SELECT CASE WHEN EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='" + tbl + "' AND column_name='" + col + "') THEN '" + p + "' END"
	}
	if p, ok := strings.CutPrefix(obj, "trigger:"); ok {
		tbl, trg, _ := strings.Cut(p, ".")
		return `SELECT CASE WHEN EXISTS (SELECT 1 FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid
			WHERE c.relname = '` + tbl + `' AND t.tgname = '` + trg + `' AND NOT t.tgisinternal) THEN '` + p + `' END`
	}
	if p, ok := strings.CutPrefix(obj, "policy:"); ok {
		tbl, pol, _ := strings.Cut(p, ".")
		return `SELECT CASE WHEN EXISTS (SELECT 1 FROM pg_policies WHERE schemaname = 'public' AND tablename = '` + tbl +
			`' AND policyname = '` + pol + `') THEN '` + p + `' END`
	}
	if p, ok := strings.CutPrefix(obj, "constraint:"); ok {
		tbl, con, _ := strings.Cut(p, ".")
		return `SELECT CASE WHEN EXISTS (SELECT 1 FROM pg_constraint k JOIN pg_class c ON c.oid = k.conrelid
			WHERE c.relname = '` + tbl + `' AND k.conname = '` + con + `') THEN '` + p + `' END`
	}
	if p, ok := strings.CutPrefix(obj, "function:"); ok {
		return `SELECT CASE WHEN EXISTS (SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = 'public' AND p.proname = '` + p + `') THEN '` + p + `' END`
	}
	return `SELECT to_regclass('public.` + obj + `')::text`
}

func newestTable(t *testing.T) string {
	t.Helper()
	_, latest := versions(t)
	name, ok := newestTables[latest]
	if !ok {
		t.Fatalf("migration %d: add the table it creates to newestTables", latest)
	}
	return name
}

// schemaFacts reads what an upgrade must keep: the newest applied version, the demo installation
// records, the table's privileges and a few row counts. Missing tables read as "absent".
func schemaFacts(t *testing.T, c *pgx.Conn) map[string]string {
	t.Helper()
	one := func(q string) string {
		var v *string
		if err := c.QueryRow(context.Background(), q).Scan(&v); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if v == nil {
			return "absent"
		}
		return *v
	}
	f := map[string]string{
		"version": one(`SELECT max(version_id)::text FROM goose_db_version WHERE is_applied`),
		"table":   one(newestProbe(t)),
	}
	if f["table"] == "absent" || one(`SELECT to_regclass('public.demo_installations')::text`) == "absent" {
		return f
	}
	f["marker"] = one(`SELECT coalesce(string_agg(group_id::text || '@' || seeded_at::text, ',' ORDER BY group_id), 'none') FROM demo_installations`)
	f["acl"] = one(`SELECT coalesce(relacl::text, 'default') FROM pg_class WHERE oid = 'public.demo_installations'::regclass`)
	f["app writes"] = one(`SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN 'no erp_app role'
		ELSE has_table_privilege('erp_app', 'public.demo_installations', 'INSERT')::text || ',' ||
		     has_table_privilege('erp_app', 'public.demo_installations', 'UPDATE')::text || ',' ||
		     has_table_privilege('erp_app', 'public.demo_installations', 'DELETE')::text END`)
	f["rows"] = one(`SELECT (SELECT count(*) FROM company_groups) || ' groups, ' || (SELECT count(*) FROM companies) || ' companies, ' ||
		(SELECT count(*) FROM users) || ' users, ' || (SELECT count(*) FROM goose_db_version) || ' version records'`)
	return f
}

// CR1b-1. The schema of the previous build, made with the real migration files: by the up steps
// on a new database, and by the newest migration's own down step under a running API. Either way
// the API does not serve it (it refuses to start, or answers 503 and refuses sign-in), the
// supported release upgrades it, and a second release changes nothing: the demo record, its
// privileges and the data stay as they are.
func TestReadinessUpgradeFromPrecedingSchema(t *testing.T) {
	previous, latest := versions(t)
	prev, last := strconv.FormatInt(previous, 10), strconv.FormatInt(latest, 10)
	e := setup(t, "preceding")
	e.migrateTo(previous)
	admin, err := pgx.Connect(context.Background(), e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	if f := schemaFacts(t, admin); f["version"] != prev || f["table"] != "absent" {
		t.Fatalf("not the preceding schema: %v", f)
	}
	if out := e.start(e.admin).exited(t); !strings.Contains(out, "schema is at version "+prev) || !strings.Contains(out, "api -release") {
		t.Errorf("start on the preceding schema: no actionable reason:\n%s", out)
	}

	e.release()
	upgraded := schemaFacts(t, admin)
	if upgraded["version"] != last || upgraded["table"] == "absent" || strings.Count(upgraded["marker"], "@") != 1 {
		t.Fatalf("upgrade did not reach the newest schema with one demo record: %v", upgraded)
	}
	if upgraded["app writes"] != "false,false,false" {
		t.Errorf("the runtime login can write demo records: %s", upgraded["app writes"])
	}
	p := e.start(e.admin)
	e.waitReady(p.base, 200, "")
	if a := e.do("POST", p.base, "/auth/login", login); a.code != 200 {
		t.Errorf("login after the upgrade: %d %s", a.code, a.body)
	}
	e.release("-while-serving")
	e.waitReady(p.base, 200, "")
	if again := schemaFacts(t, admin); fmt.Sprint(again) != fmt.Sprint(upgraded) {
		t.Errorf("a second release changed the database:\nbefore %v\nafter  %v", upgraded, again)
	}

	// Under the running API: the newest migration's down step gives the preceding schema back.
	e.migrateTo(previous)
	if f := schemaFacts(t, admin); f["version"] != prev || f["table"] != "absent" {
		t.Fatalf("the down step did not give the preceding schema: %v", f)
	}
	a := e.waitReady(p.base, 503, ReleasePending)
	if msg := fmt.Sprint(a.m["reasons"]); !strings.Contains(msg, "api -release") {
		t.Errorf("no actionable message: %s", a.body)
	}
	if a := e.do("POST", p.base, "/auth/login", login); a.code != 503 || a.errCode() != "not_ready" {
		t.Errorf("login on the preceding schema: %d %s", a.code, a.body)
	}
	if a := e.do("GET", p.base, "/health", ""); a.code != 503 || a.errCode() != ReleasePending {
		t.Errorf("health on the preceding schema: %d %s", a.code, a.body)
	}
	e.release("-while-serving")
	e.waitReady(p.base, 200, "")
	if a := e.do("POST", p.base, "/auth/login", login); a.code != 200 {
		t.Errorf("login after the upgrade under the running API: %d %s", a.code, a.body)
	}
	reup := schemaFacts(t, admin)
	// When the newest migration is the demo record's own (00046), its down step drops the record
	// with its table and the release does not invent one again (no backfill), so the record is
	// "none". A later newest migration leaves the demo record as it was. Either way the privileges
	// are those of the first upgrade.
	wantMarker := upgraded["marker"]
	if newestTable(t) == "demo_installations" {
		wantMarker = "none"
	}
	if reup["version"] != last || reup["marker"] != wantMarker || reup["acl"] != upgraded["acl"] || reup["app writes"] != upgraded["app writes"] {
		t.Errorf("upgrade under the running API: %v (first upgrade %v)", reup, upgraded)
	}
	e.release("-while-serving")
	e.waitReady(p.base, 200, "")
	if again := schemaFacts(t, admin); fmt.Sprint(again) != fmt.Sprint(reup) {
		t.Errorf("a second release changed the database:\nbefore %v\nafter  %v", reup, again)
	}
	t.Logf("preceding schema %s upgraded to %s; second release unchanged: %v", prev, last, upgraded)
	if !p.alive() {
		t.Fatalf("the API stopped:\n%s", p.log())
	}
}

// CR1b-1. Drift is not an older schema: the newest version record is missing while its table is
// there. The API is not ready, the release stops with the database's own error and changes
// nothing, and only restoring the exact record makes it ready again. Nothing is ignored.
func TestReadinessSchemaDriftIsNotMasked(t *testing.T) {
	previous, latest := versions(t)
	e := setup(t, "drift")
	e.release()
	p := e.start(e.admin)
	e.waitReady(p.base, 200, "")
	admin, err := pgx.Connect(context.Background(), e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	if _, err := admin.Exec(context.Background(), `DELETE FROM goose_db_version WHERE version_id = $1`, latest); err != nil {
		t.Fatal(err)
	}
	drifted := schemaFacts(t, admin)
	if drifted["version"] != strconv.FormatInt(previous, 10) || drifted["table"] == "absent" {
		t.Fatalf("not the drift case: %v", drifted)
	}
	e.waitReady(p.base, 503, ReleasePending)
	if a := e.do("POST", p.base, "/auth/login", login); a.code != 503 || a.errCode() != "not_ready" {
		t.Errorf("login while drifted: %d %s", a.code, a.body)
	}

	out, err := e.tryRelease("-while-serving")
	if err == nil {
		t.Fatalf("release accepted a drifted schema:\n%s", out)
	}
	if !strings.Contains(out, "migrations stopped") || !strings.Contains(out, fmt.Sprintf("%05d_", latest)) || !strings.Contains(out, "SQLSTATE") {
		t.Errorf("release did not stop with the database's error for migration %d:\n%s", latest, out)
	}
	if got := schemaFacts(t, admin); fmt.Sprint(got) != fmt.Sprint(drifted) {
		t.Errorf("the refused release changed the database:\nbefore %v\nafter  %v", drifted, got)
	}
	e.waitReady(p.base, 503, ReleasePending)

	if _, err := admin.Exec(context.Background(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, latest); err != nil {
		t.Fatal(err)
	}
	e.waitReady(p.base, 200, "")
	if a := e.do("POST", p.base, "/auth/login", login); a.code != 200 {
		t.Errorf("login after restoring the record: %d %s", a.code, a.body)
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
