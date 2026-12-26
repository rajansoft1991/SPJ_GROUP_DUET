package recovery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Synthetic demo password and a CI-only signing key: nothing here is a real credential.
const (
	demoPassword = "Spj@Demo2026"
	jwtSecret    = "recovery-drill-only-secret-0123456789abcdef"
	adminEmail   = "admin@spj.local"
	dbName       = "spj_recovery_test"
)

var cfg struct {
	api, pgBin, dir, phase, report string
	archiveTimeout                 int
	skip                           string
	work                           string
}

// rep collects the drill's measurements; it is written as report.json and report.md.
var rep = struct {
	sync.Mutex
	m map[string]any
}{m: map[string]any{}}

func record(key string, v any) {
	rep.Lock()
	rep.m[key] = v
	rep.Unlock()
}

var running []*cluster

func TestMain(m *testing.M) {
	code := func() int {
		if err := setup(); err != nil {
			fmt.Fprintln(os.Stderr, "recovery drill:", err)
			return 1
		}
		defer func() {
			for _, c := range running {
				c.stopQuiet()
			}
			writeReport()
			if cfg.work != "" && os.Getenv("SPJ_RECOVERY_KEEP") != "1" {
				_ = os.RemoveAll(cfg.work)
			}
		}()
		return m.Run()
	}()
	os.Exit(code)
}

func setup() error {
	cfg.api = os.Getenv("SPJ_RECOVERY_API")
	cfg.pgBin = os.Getenv("SPJ_PG_BIN")
	if cfg.api == "" || cfg.pgBin == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			return fmt.Errorf("SPJ_RECOVERY_API and SPJ_PG_BIN must be set: SPJ_REQUIRE_DB_TESTS=1 makes this drill mandatory")
		}
		cfg.skip = "SPJ_RECOVERY_API or SPJ_PG_BIN is not set"
		return nil
	}
	if _, err := os.Stat(filepath.Join(cfg.pgBin, "initdb")); err != nil {
		return fmt.Errorf("SPJ_PG_BIN has no initdb: %w", err)
	}
	if os.Geteuid() == 0 {
		return fmt.Errorf("run the drill as an ordinary user: PostgreSQL refuses to run as root")
	}
	cfg.phase = os.Getenv("SPJ_RECOVERY_PHASE")
	if cfg.phase == "" {
		cfg.phase = "all"
	}
	if cfg.phase != "all" && cfg.phase != "source" && cfg.phase != "restore" {
		return fmt.Errorf("SPJ_RECOVERY_PHASE must be all, source or restore")
	}
	cfg.archiveTimeout = 60
	if v := os.Getenv("SPJ_RECOVERY_ARCHIVE_TIMEOUT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 900 {
			return fmt.Errorf("SPJ_RECOVERY_ARCHIVE_TIMEOUT must be 1 to 900 seconds")
		}
		cfg.archiveTimeout = n
	}
	var err error
	if cfg.work, err = os.MkdirTemp("", "spj-recovery-"); err != nil {
		return err
	}
	cfg.dir = os.Getenv("SPJ_RECOVERY_DIR")
	if cfg.dir == "" {
		if cfg.phase != "all" {
			return fmt.Errorf("SPJ_RECOVERY_DIR is needed for the %s phase", cfg.phase)
		}
		cfg.dir = filepath.Join(cfg.work, "material")
	}
	if cfg.phase == "source" {
		if entries, _ := os.ReadDir(cfg.dir); len(entries) > 0 {
			return fmt.Errorf("SPJ_RECOVERY_DIR %s is not empty; the source phase writes a fresh set", cfg.dir)
		}
	}
	if err := os.MkdirAll(cfg.dir, 0o700); err != nil {
		return err
	}
	cfg.report = os.Getenv("SPJ_RECOVERY_REPORT")
	if cfg.report == "" {
		cfg.report = cfg.dir
	}
	record("phase", cfg.phase)
	record("archiveTimeoutSeconds", cfg.archiveTimeout)
	return nil
}

func need(t *testing.T, phase string) {
	t.Helper()
	if cfg.skip != "" {
		t.Skip("SKIPPED: " + cfg.skip)
	}
	if cfg.phase != "all" && cfg.phase != phase {
		t.Skipf("N/A: this run is the %s phase", cfg.phase)
	}
}

// --- throwaway clusters ---------------------------------------------------------------------

type cluster struct {
	name, data, sock, log string
	port                  int
	started               bool
}

func freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func pg(name string) string { return filepath.Join(cfg.pgBin, name) }

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", filepath.Base(name), strings.Join(args, " "), err, out)
	}
	return string(out)
}

// newCluster makes a cluster with initdb (data checksums on) in the work folder.
func newCluster(t *testing.T, name string, extra ...string) *cluster {
	t.Helper()
	c := &cluster{name: name, data: filepath.Join(cfg.work, name, "data")}
	run(t, pg("initdb"), "-D", c.data, "-U", "postgres", "-A", "trust", "--data-checksums", "-E", "UTF8", "--locale=C")
	c.configure(t, extra...)
	return c
}

// fromBase makes a cluster from an extracted base backup; extra lines override its settings.
func fromBase(name, data string) *cluster {
	return &cluster{name: name, data: data}
}

// configure points the cluster at its own port and socket folder, on localhost only. Lines are
// appended, so they win over anything a base backup brought with it.
func (c *cluster) configure(t *testing.T, extra ...string) {
	t.Helper()
	c.port = freePort()
	c.sock = filepath.Join(cfg.work, c.name, "sock")
	c.log = filepath.Join(cfg.work, c.name, "postgres.log")
	if err := os.MkdirAll(c.sock, 0o700); err != nil {
		t.Fatal(err)
	}
	lines := append([]string{
		"",
		"# recovery drill",
		"listen_addresses = '127.0.0.1'",
		fmt.Sprintf("port = %d", c.port),
		fmt.Sprintf("unix_socket_directories = '%s'", c.sock),
		"fsync = on",
		"log_line_prefix = '%m [%p] '",
	}, extra...)
	f, err := os.OpenFile(filepath.Join(c.data, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

func (c *cluster) start(t *testing.T) {
	t.Helper()
	if err := c.tryStart(); err != nil {
		t.Fatalf("start %s: %v\n%s", c.name, err, c.logTail())
	}
}

func (c *cluster) tryStart() error {
	out, err := exec.Command(pg("pg_ctl"), "-D", c.data, "-l", c.log, "-w", "-t", "600", "start").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	c.started = true
	running = append(running, c)
	return nil
}

func (c *cluster) stop(t *testing.T, mode string) {
	t.Helper()
	run(t, pg("pg_ctl"), "-D", c.data, "-m", mode, "-w", "stop")
	c.started = false
}

func (c *cluster) stopQuiet() {
	if c.started {
		_ = exec.Command(pg("pg_ctl"), "-D", c.data, "-m", "immediate", "-w", "stop").Run()
		c.started = false
	}
}

func (c *cluster) logTail() string {
	b, _ := os.ReadFile(c.log)
	if len(b) > 4000 {
		b = b[len(b)-4000:]
	}
	return string(b)
}

func (c *cluster) url(db string) string {
	return fmt.Sprintf("postgres://postgres@127.0.0.1:%d/%s?sslmode=disable", c.port, db)
}

// sql runs one statement with psql and returns its unaligned output.
func (c *cluster) sql(t *testing.T, db, query string) string {
	t.Helper()
	out, err := c.trySQL(db, query)
	if err != nil {
		t.Fatalf("psql on %s: %v\n%s\nquery: %s", c.name, err, out, query)
	}
	return out
}

func (c *cluster) trySQL(db, query string) (string, error) {
	cmd := exec.Command(pg("psql"), "-X", "-At", "-v", "ON_ERROR_STOP=1", "-h", c.sock, "-p", strconv.Itoa(c.port),
		"-U", "postgres", "-d", db, "-c", query)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		return errb.String(), err
	}
	return strings.TrimSpace(out.String()), nil
}

// --- what a database holds ------------------------------------------------------------------

// facts is a fingerprint of the application's data: the migration version, a row count and a
// content hash for every table, key totals, foreign keys, roles and the audit trail's end.
type facts struct {
	Version     string            `json:"version"`
	Tables      map[string]string `json:"tables"` // table -> "count:md5"
	Totals      map[string]string `json:"totals"`
	ForeignKeys string            `json:"foreignKeys"` // total / not validated
	DBRoles     string            `json:"dbRoles"`
	AuditMax    string            `json:"auditMax"` // max id / count
}

// tableHashSQL lists every public table with its row count and a hash of its rows. The two
// placeholders, written as AUDIT_FILTER and TABLE_FILTER, are replaced before it runs; format()
// placeholders are PostgreSQL's own and stay as they are.
const tableHashSQL = `SELECT c.relname || '=' ||
  (xpath('/row/n/text()', x))[1]::text || ':' || coalesce((xpath('/row/h/text()', x))[1]::text, '')
FROM pg_class c JOIN pg_namespace s ON s.oid = c.relnamespace,
LATERAL query_to_xml(format('SELECT count(*) AS n, md5(string_agg(t::text, E''\n'' ORDER BY t::text)) AS h FROM %I.%I t %s',
  s.nspname, c.relname, CASE WHEN c.relname = 'audit_log' THEN AUDIT_FILTER ELSE '' END), false, true, '') AS x
WHERE s.nspname = 'public' AND c.relkind IN ('r', 'p') TABLE_FILTER
ORDER BY c.relname`

// fingerprint reads facts; auditUpTo limits audit_log to ids at or below it ("" for all), and
// skip names tables left out (whose rows change on every request, like sign-in sessions).
func fingerprint(t *testing.T, c *cluster, auditUpTo string, skip ...string) facts {
	t.Helper()
	auditFilter := "''"
	if auditUpTo != "" {
		auditFilter = "'WHERE id <= " + auditUpTo + "'"
	}
	notIn := ""
	if len(skip) > 0 {
		notIn = "AND c.relname NOT IN ('" + strings.Join(skip, "','") + "')"
	}
	f := facts{Tables: map[string]string{}, Totals: map[string]string{}}
	for _, line := range strings.Split(c.sql(t, dbName, strings.NewReplacer("AUDIT_FILTER", auditFilter, "TABLE_FILTER", notIn).Replace(tableHashSQL)), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			f.Tables[k] = v
		}
	}
	f.Version = c.sql(t, dbName, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`)
	f.Totals["journal_entries.total"] = c.sql(t, dbName, `SELECT count(*) || ' / ' || coalesce(sum(total), 0) FROM journal_entries`)
	f.Totals["journal_lines.debit-credit"] = c.sql(t, dbName, `SELECT coalesce(sum(debit), 0) || ' / ' || coalesce(sum(credit), 0) FROM journal_lines`)
	f.Totals["sales_invoices.total"] = c.sql(t, dbName, `SELECT count(*) || ' / ' || coalesce(sum(total), 0) FROM sales_invoices`)
	f.Totals["stock_moves.qty"] = c.sql(t, dbName, `SELECT count(*) || ' / ' || coalesce(sum(qty), 0) FROM stock_moves`)
	f.Totals["users/roles/grants"] = c.sql(t, dbName, `SELECT (SELECT count(*) FROM users) || ' / ' || (SELECT count(*) FROM roles) || ' / ' || (SELECT count(*) FROM role_permissions)`)
	f.ForeignKeys = c.sql(t, dbName, `SELECT count(*) || ' / ' || count(*) FILTER (WHERE NOT convalidated)
		FROM pg_constraint k JOIN pg_namespace s ON s.oid = k.connamespace WHERE s.nspname = 'public' AND k.contype = 'f'`)
	f.DBRoles = c.sql(t, dbName, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles WHERE rolname NOT LIKE 'pg\_%'`)
	limit := ""
	if auditUpTo != "" {
		limit = " WHERE id <= " + auditUpTo
	}
	f.AuditMax = c.sql(t, dbName, `SELECT coalesce(max(id), 0) || ' / ' || count(*) FROM audit_log`+limit)
	return f
}

// same compares two fingerprints and reports every difference.
func same(t *testing.T, what string, want, got facts, roles bool) {
	t.Helper()
	if want.Version != got.Version {
		t.Errorf("%s: schema version %s, want %s", what, got.Version, want.Version)
	}
	for k, v := range want.Tables {
		if got.Tables[k] != v {
			t.Errorf("%s: table %s is %q, want %q", what, k, got.Tables[k], v)
		}
	}
	for k := range got.Tables {
		if _, ok := want.Tables[k]; !ok {
			t.Errorf("%s: unexpected table %s", what, k)
		}
	}
	for k, v := range want.Totals {
		if got.Totals[k] != v {
			t.Errorf("%s: %s is %q, want %q", what, k, got.Totals[k], v)
		}
	}
	if want.ForeignKeys != got.ForeignKeys {
		t.Errorf("%s: foreign keys %s, want %s", what, got.ForeignKeys, want.ForeignKeys)
	}
	if !strings.HasSuffix(got.ForeignKeys, " / 0") {
		t.Errorf("%s: foreign keys not all validated: %s", what, got.ForeignKeys)
	}
	if want.AuditMax != got.AuditMax {
		t.Errorf("%s: audit trail ends at %s, want %s", what, got.AuditMax, want.AuditMax)
	}
	if roles && want.DBRoles != got.DBRoles {
		t.Errorf("%s: database roles %s, want %s", what, got.DBRoles, want.DBRoles)
	}
}

// --- the API ---------------------------------------------------------------------------------

type api struct {
	cmd  *exec.Cmd
	base string
	out  *bytes.Buffer
	done chan struct{}
	hc   *http.Client
}

func apiEnv(dbURL string, port int, seed bool, backupDir string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.TempDir(), "TZ=UTC",
		"APP_ENV=development", "DATABASE_URL=" + dbURL, "JWT_SECRET=" + jwtSecret,
		"HTTP_ADDR=127.0.0.1:" + strconv.Itoa(port), "APP_BASE_URL=http://127.0.0.1:" + strconv.Itoa(port),
		"BACKUP_DIR=" + backupDir, "PG_BIN=" + cfg.pgBin, "SEED_DEMO=" + strconv.FormatBool(seed),
		// The demo admin has no authenticator app; privileged two-step sign-in (on by default since
		// B05 F25) is covered in cmd/api f25_signin_db_test.go.
		"MFA_FOR_ADMINS=false"}
}

// migrateAndSeed runs the API's -migrate-only with the demo seed on an empty database.
func migrateAndSeed(t *testing.T, c *cluster) { migrateAndSeedWith(t, cfg.api, c) }

// migrateAndSeedWith does the same with another build of the API (F34 installs the previous release).
func migrateAndSeedWith(t *testing.T, bin string, c *cluster) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-env", os.DevNull, "-migrate-only")
	cmd.Env = apiEnv(c.url(dbName), freePort(), true, filepath.Join(cfg.work, "unused-backups"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("migrate and seed: %v\n%s", err, out)
	}
}

func startAPI(t *testing.T, c *cluster, backupDir string) *api {
	return startAPIWith(t, cfg.api, c, backupDir)
}

// startAPIWith starts another build of the API (F34 serves the previous release after a rollback).
func startAPIWith(t *testing.T, bin string, c *cluster, backupDir string) *api {
	t.Helper()
	port := freePort()
	a := &api{base: fmt.Sprintf("http://127.0.0.1:%d/api/v1", port), out: &bytes.Buffer{}, done: make(chan struct{})}
	jar, _ := cookiejar.New(nil)
	a.hc = &http.Client{Jar: jar, Timeout: 10 * time.Minute}
	a.cmd = exec.Command(bin, "-env", os.DevNull)
	a.cmd.Env = apiEnv(c.url(dbName), port, false, backupDir)
	a.cmd.Stdout, a.cmd.Stderr = a.out, a.out
	if err := a.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = a.cmd.Wait(); close(a.done) }()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-a.done:
			t.Fatalf("the API exited during start-up:\n%s", a.out.String())
		default:
		}
		if resp, err := http.Get(a.base + "/health"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return a
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	a.stop()
	t.Fatalf("the API did not report healthy:\n%s", a.out.String())
	return nil
}

func (a *api) stop() {
	if a.cmd.Process != nil {
		_ = a.cmd.Process.Signal(os.Interrupt)
		select {
		case <-a.done:
		case <-time.After(20 * time.Second):
			_ = a.cmd.Process.Kill()
			<-a.done
		}
	}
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

func (a *api) do(t *testing.T, method, path string, body any, raw []byte) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if raw != nil {
		rd = bytes.NewReader(raw)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.base+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Requested-With", "recovery-drill")
	if method == "POST" && needsRequestIdentity(path) {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m == nil {
		m = map[string]any{"_raw": string(b)}
	}
	return resp.StatusCode, m
}

func (a *api) must(t *testing.T, method, path string, body any, want int) map[string]any {
	t.Helper()
	st, m := a.do(t, method, path, body, nil)
	if st != want {
		t.Fatalf("%s %s: %d, want %d: %v", method, path, st, want, m)
	}
	return m
}

// signIn signs in the demo super admin and returns the SPJT company and its head office ids.
func (a *api) signIn(t *testing.T) (company, branch string) {
	t.Helper()
	a.must(t, "POST", "/auth/login", map[string]string{"email": adminEmail, "password": demoPassword}, http.StatusOK)
	me := a.must(t, "GET", "/me", nil, http.StatusOK)
	cos, _ := me["companies"].([]any)
	for _, x := range cos {
		co, _ := x.(map[string]any)
		if co["code"] == "SPJT" {
			company, _ = co["id"].(string)
			brs, _ := co["branches"].([]any)
			for _, y := range brs {
				b, _ := y.(map[string]any)
				if b["code"] == "HO" || b["code"] == "HOMB" { // HOMB on a new install since CODE-LOCK-01 (B04)
					branch, _ = b["id"].(string)
				}
			}
		}
	}
	if company == "" || branch == "" {
		t.Fatalf("no SPJT head office in /me")
	}
	return company, branch
}

// journal makes and approves one synthetic manual journal and returns its id.
func (a *api) journal(t *testing.T, company, branch, narration string, amount int) string {
	t.Helper()
	accts := a.must(t, "GET", "/c/"+company+"/finance/accounts", nil, http.StatusOK)
	id := func(code string) string {
		list, _ := accts["accounts"].([]any)
		for _, x := range list {
			m, _ := x.(map[string]any)
			if m["code"] == code {
				s, _ := m["id"].(string)
				return s
			}
		}
		t.Fatalf("no account %s", code)
		return ""
	}
	amt := strconv.Itoa(amount)
	j := a.must(t, "POST", "/c/"+company+"/finance/journals", map[string]any{"branchId": branch,
		"date": time.Now().UTC().Format("2006-01-02"), "narration": narration,
		"lines": []map[string]any{{"accountId": id("5200"), "debit": amt}, {"accountId": id("2300"), "credit": amt}}}, http.StatusCreated)
	jid, _ := j["id"].(string)
	got := a.must(t, "GET", "/c/"+company+"/finance/journals/"+jid, nil, http.StatusOK)
	v := 1
	if f, ok := got["version"].(float64); ok {
		v = int(f)
	}
	a.must(t, "POST", "/c/"+company+"/finance/journals/"+jid+"/approve", map[string]any{"version": v}, http.StatusOK)
	return jid
}

// --- material shared between the phases ------------------------------------------------------

// material is what the source phase leaves for the restore phase (facts.json).
type material struct {
	LogicalFile    string            `json:"logicalFile"`
	LogicalSHA256  string            `json:"logicalSha256"`
	Logical        facts             `json:"logical"`        // the source when the dump was made
	LogicalAuditTo string            `json:"logicalAuditTo"` // audit ids in the dump
	AtTarget       facts             `json:"atTarget"`       // the source just before the target time
	TargetTime     string            `json:"targetTime"`
	BatchA         map[string]string `json:"batchA"` // journal id -> commit time, before the target
	BatchB         map[string]string `json:"batchB"` // after the target, archived
	BatchD         map[string]string `json:"batchD"` // just before the source was lost
	LostAt         string            `json:"lostAt"`
	BaseBackupAt   string            `json:"baseBackupAt"`
	ArchiveLag     string            `json:"archiveLag"`
	WALFiles       map[string]string `json:"walFiles"` // name -> sha256, as archived
	SourceRoles    string            `json:"sourceRoles"`
}

func fileSHA(t *testing.T, p string) string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func walSums(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		out[e.Name()] = fileSHA(t, filepath.Join(dir, e.Name()))
	}
	return out
}

func commitTime(t *testing.T, c *cluster, id string) string {
	t.Helper()
	return c.sql(t, dbName, `SELECT to_char(pg_xact_commit_timestamp(xmin) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"') FROM journal_entries WHERE id = '`+id+`'`)
}

func parseTS(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("time %q: %v", s, err)
	}
	return v
}

// --- source phase ----------------------------------------------------------------------------

// TestF08Source builds the material: a seeded source cluster with WAL archiving, a physical base
// backup, the application's own logical backup, and timestamped synthetic journals around a
// target time. The source is then lost without a clean shutdown.
func TestF08Source(t *testing.T) {
	need(t, "source")
	walDir := filepath.Join(cfg.dir, "wal")
	baseDir := filepath.Join(cfg.dir, "base")
	backupDir := filepath.Join(cfg.work, "app-backups")
	for _, d := range []string{walDir, filepath.Join(cfg.dir, "logical")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The archive command copies each finished WAL file under a temporary name and then renames
	// it, so a half-copied file is never taken for a whole one, and it never overwrites a file.
	archive := fmt.Sprintf(`test ! -f '%[1]s/%%f' && cp '%%p' '%[1]s/%%f.part' && mv '%[1]s/%%f.part' '%[1]s/%%f'`, walDir)
	src := newCluster(t, "source", "wal_level = replica", "archive_mode = on",
		"archive_command = '"+strings.ReplaceAll(archive, "'", "''")+"'",
		fmt.Sprintf("archive_timeout = %d", cfg.archiveTimeout), "track_commit_timestamp = on")
	src.start(t)
	src.sql(t, "postgres", "CREATE DATABASE "+dbName)
	migrateAndSeed(t, src)
	var m material
	m.SourceRoles = src.sql(t, dbName, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles WHERE rolname NOT LIKE 'pg\_%'`)

	// Physical base backup (tar, with a backup manifest); the WAL it needs comes from the archive.
	run(t, pg("pg_basebackup"), "-h", src.sock, "-p", strconv.Itoa(src.port), "-U", "postgres",
		"-D", baseDir, "-Ft", "-X", "none", "-c", "fast", "--manifest-checksums=SHA256")
	m.BaseBackupAt = time.Now().UTC().Format(time.RFC3339Nano)

	// The application's own backup, made from the Database backup screen's endpoint.
	a := startAPI(t, src, backupDir)
	company, branch := a.signIn(t)
	f := a.must(t, "POST", "/c/"+company+"/admin/backups/", nil, http.StatusCreated)
	name, _ := f["name"].(string)
	a.stop()
	m.LogicalFile = "logical/" + name
	if err := copyFile(filepath.Join(backupDir, name), filepath.Join(cfg.dir, m.LogicalFile)); err != nil {
		t.Fatal(err)
	}
	m.LogicalSHA256 = fileSHA(t, filepath.Join(cfg.dir, m.LogicalFile))
	// The dump holds every audit row before the backup.created note written after it.
	m.LogicalAuditTo = src.sql(t, dbName, `SELECT max(id) FROM audit_log WHERE action <> 'backup.created' AND id < (SELECT min(id) FROM audit_log WHERE action = 'backup.created')`)
	m.Logical = fingerprint(t, src, m.LogicalAuditTo, "sessions")

	// Batch A, then the target time, then batch B.
	a = startAPI(t, src, backupDir)
	company, branch = a.signIn(t)
	m.BatchA, m.BatchB, m.BatchD = map[string]string{}, map[string]string{}, map[string]string{}
	for i := 1; i <= 5; i++ {
		id := a.journal(t, company, branch, fmt.Sprintf("F08 drill batch A %d", i), 100*i)
		m.BatchA[id] = commitTime(t, src, id)
	}
	a.stop()
	m.AtTarget = fingerprint(t, src, "")
	time.Sleep(1500 * time.Millisecond)
	m.TargetTime = src.sql(t, "postgres", `SELECT to_char(clock_timestamp() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')`)
	time.Sleep(1500 * time.Millisecond)
	a = startAPI(t, src, backupDir)
	company, branch = a.signIn(t)
	var lastB time.Time
	for i := 1; i <= 5; i++ {
		id := a.journal(t, company, branch, fmt.Sprintf("F08 drill batch B %d", i), 1000*i)
		m.BatchB[id] = commitTime(t, src, id)
		lastB = parseTS(t, m.BatchB[id])
	}
	// Wait, without forcing a WAL switch, until archive_timeout has archived batch B.
	walFile := src.sql(t, dbName, `SELECT pg_walfile_name(pg_current_wal_lsn())`)
	deadline := time.Now().Add(time.Duration(cfg.archiveTimeout)*time.Second + 2*time.Minute)
	var archivedAt time.Time
	for {
		row := src.sql(t, dbName, `SELECT coalesce(last_archived_wal, '') || '|' ||
			coalesce(to_char(last_archived_time AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'), '') FROM pg_stat_archiver`)
		wal, at, _ := strings.Cut(row, "|")
		if wal >= walFile && at != "" {
			archivedAt = parseTS(t, at)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("WAL file %s was not archived within archive_timeout (%ds) plus 2 minutes; archiver: %s", walFile, cfg.archiveTimeout, row)
		}
		time.Sleep(time.Second)
	}
	m.ArchiveLag = archivedAt.Sub(lastB).Round(time.Millisecond).String()
	record("archiveLagAfterLastCommit", m.ArchiveLag)

	// Batch D, then the source is lost at once: no clean shutdown, no further archiving.
	id := a.journal(t, company, branch, "F08 drill batch D 1", 7)
	m.BatchD[id] = commitTime(t, src, id)
	a.stop()
	m.LostAt = time.Now().UTC().Format(time.RFC3339Nano)
	src.stop(t, "immediate")
	m.WALFiles = walSums(t, walDir)
	record("baseBackupAt", m.BaseBackupAt)
	record("targetTime", m.TargetTime)
	record("sourceLostAt", m.LostAt)
	record("walFilesArchived", len(m.WALFiles))
	record("logicalBackup", map[string]any{"file": m.LogicalFile, "sha256": m.LogicalSHA256})
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(cfg.dir, "facts.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

// --- restore phase ---------------------------------------------------------------------------

func loadMaterial(t *testing.T) material {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(cfg.dir, "facts.json"))
	if err != nil {
		t.Fatalf("no material from the source phase: %v", err)
	}
	var m material
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// restoreLogical replaces database dbName on c with a pg_dump file the way the application's
// restore does it: empty the schema and load the dump in one transaction, committed only when
// pg_restore finished cleanly, so a broken file changes nothing.
func restoreLogical(c *cluster, file string) (string, error) {
	dump := exec.Command(pg("pg_restore"), "--no-owner", "--file=-", file)
	apply := exec.Command(pg("psql"), "-X", "--quiet", "-v", "ON_ERROR_STOP=1", "-h", c.sock, "-p", strconv.Itoa(c.port), "-U", "postgres", "-d", dbName)
	var dumpErr, applyErr bytes.Buffer
	dump.Stderr, apply.Stderr, apply.Stdout = &dumpErr, &applyErr, io.Discard
	out, err := dump.StdoutPipe()
	if err != nil {
		return "", err
	}
	pr, pw := io.Pipe()
	apply.Stdin = pr
	if err := apply.Start(); err != nil {
		return "", err
	}
	derr := dump.Start()
	go func() {
		if derr != nil {
			pw.CloseWithError(derr)
			return
		}
		_, werr := io.WriteString(pw, "SET client_min_messages = warning;\nBEGIN;\nDROP SCHEMA IF EXISTS public CASCADE;\nCREATE SCHEMA public;\n")
		if werr == nil {
			_, werr = io.Copy(pw, out)
		}
		if err := dump.Wait(); werr == nil && err != nil {
			werr = err
		}
		if werr == nil {
			_, werr = io.WriteString(pw, "\nCOMMIT;\n")
		}
		if werr != nil {
			pw.CloseWithError(werr) // psql reaches end of input inside the transaction and rolls back
		} else {
			pw.Close()
		}
	}()
	aerr := apply.Wait()
	pr.Close()
	msg := dumpErr.String() + applyErr.String()
	if derr != nil {
		return msg, derr
	}
	if aerr != nil {
		return msg, aerr
	}
	if strings.Contains(msg, "pg_restore: error") {
		return msg, fmt.Errorf("pg_restore reported an error")
	}
	return msg, nil
}

// TestF08LogicalRestore restores the application's own backup into a separate cluster, compares
// it with the source, runs the API on it, then shows that bad backup material is refused and a
// failed restore changes nothing.
func TestF08LogicalRestore(t *testing.T) {
	need(t, "restore")
	m := loadMaterial(t)
	file := filepath.Join(cfg.dir, m.LogicalFile)
	if got := fileSHA(t, file); got != m.LogicalSHA256 {
		t.Fatalf("backup file checksum %s, want %s (damaged in transit)", got, m.LogicalSHA256)
	}
	start := time.Now()
	r := newCluster(t, "restore-logical")
	r.start(t)
	r.sql(t, "postgres", "CREATE DATABASE "+dbName)
	// The role the API switches to for row-level security is a cluster object, so a pg_dump
	// file does not carry it. Without it the restore must fail and leave nothing behind.
	msg, err := restoreLogical(r, file)
	if err == nil || !strings.Contains(msg, `role "erp_app" does not exist`) {
		t.Errorf("restore onto a new server without role erp_app: err %v, want it refused for the missing role:\n%s", err, msg)
	}
	if n := r.sql(t, dbName, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`); n != "0" {
		t.Errorf("the refused restore left %s tables behind", n)
	}
	record("logicalRestoreWithoutRole", "refused, nothing left behind: "+firstLine(msg))
	// deploy/restore.sh creates the role first; the drill does the same.
	r.sql(t, dbName, `DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN CREATE ROLE erp_app NOLOGIN NOBYPASSRLS; END IF; END $$`)
	if msg, err := restoreLogical(r, file); err != nil {
		t.Fatalf("restore: %v\n%s", err, msg)
	}
	got := fingerprint(t, r, "", "sessions")
	same(t, "logical restore", m.Logical, got, true)
	// The API runs on the restored database, signs in, and its next audit row follows the old ones.
	backupDir := filepath.Join(cfg.work, "restore-backups")
	a := startAPI(t, r, backupDir)
	company, _ := a.signIn(t)
	if st, _ := a.do(t, "GET", "/c/"+company+"/finance/journals", nil, nil); st != http.StatusOK {
		t.Errorf("journals on the restored database: %d", st)
	}
	ready := time.Since(start)
	record("logicalRestoreToReadyAPI", ready.Round(time.Millisecond).String())
	next := r.sql(t, dbName, `SELECT min(id) FROM audit_log WHERE id > `+m.LogicalAuditTo)
	if next == "" {
		t.Errorf("no audit row after signing in on the restored database")
	}
	record("logicalRestore", map[string]any{"schemaVersion": got.Version, "tables": len(got.Tables), "totals": got.Totals,
		"foreignKeys": got.ForeignKeys, "auditEnd": got.AuditMax, "nextAuditId": next,
		"dbRoles": got.DBRoles, "dbRolesNote": "erp_app is a cluster object, not in a pg_dump file; created first as deploy/restore.sh does. The physical backup carries roles itself (see pitr)"})

	// Bad material. Each attempt goes at the restored database, which holds good data, and must
	// leave it exactly as it was.
	before := fingerprint(t, r, "", "sessions")
	bad := filepath.Join(cfg.work, "bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(file)
	cases := map[string]func() string{
		"missing": func() string { return filepath.Join(bad, "missing.dump") },
		"truncated": func() string {
			p := filepath.Join(bad, "truncated.dump")
			_ = os.WriteFile(p, good[:len(good)/2], 0o600)
			return p
		},
		"damaged": func() string {
			p := filepath.Join(bad, "damaged.dump")
			d := append([]byte(nil), good...)
			for i := len(d) / 3; i < len(d)/3+512 && i < len(d); i++ {
				d[i] ^= 0xFF
			}
			_ = os.WriteFile(p, d, 0o600)
			return p
		},
		"unreadable": func() string {
			p := filepath.Join(bad, "unreadable.dump")
			_ = os.WriteFile(p, good, 0o600)
			_ = os.Chmod(p, 0)
			return p
		},
		"not a backup": func() string {
			p := filepath.Join(bad, "text.dump")
			_ = os.WriteFile(p, []byte("this is not a database backup\n"), 0o600)
			return p
		},
	}
	names := make([]string, 0, len(cases))
	for k := range cases {
		names = append(names, k)
	}
	sort.Strings(names)
	results := map[string]string{}
	for _, k := range names {
		p := cases[k]()
		msg, err := restoreLogical(r, p)
		if err == nil {
			t.Errorf("%s backup: the restore succeeded", k)
			continue
		}
		after := fingerprint(t, r, "", "sessions")
		same(t, k+" backup left the database", before, after, false)
		results[k] = "refused, database unchanged: " + firstLine(msg)
	}
	// Through the application: an upload that is not a backup is refused (422); a truncated
	// backup whose table of contents reads is stored, but restoring it fails and changes nothing.
	st, _ := a.do(t, "POST", "/c/"+company+"/admin/backups/upload?filename=text.dump", nil, []byte("not a backup"))
	if st != http.StatusUnprocessableEntity {
		t.Errorf("uploading a non-backup: %d, want 422", st)
	}
	results["api upload, not a backup"] = fmt.Sprintf("HTTP %d", st)
	auditBefore := r.sql(t, dbName, `SELECT max(id) FROM audit_log`)
	beforeAPI := fingerprint(t, r, auditBefore, "sessions")
	// Each accepted upload must produce exactly one request and its actual
	// terminal outcome. Check each restore before starting the next one.
	admin := r.sql(t, dbName, `SELECT id FROM users WHERE email='admin@spj.local'`)
	cursor := auditBefore
	seen := map[string]bool{}
	checkRollback := func(file string, status int) {
		t.Helper()
		same(t, "failed API restore left the database", beforeAPI, fingerprint(t, r, auditBefore, "sessions"), false)
		raw := r.sql(t, dbName, `SELECT coalesce(json_agg(json_build_object(
			'file',entity_id,'action',action,'result',result,'actor',user_id,'company',company_id,
			'request',request_id,'operation',details->>'restoreId','stage',details->>'stage',
			'committed',details->>'committed','actorDetail',details->>'actorId') ORDER BY id)::text,'[]')
			FROM audit_log WHERE id > `+cursor)
		var rows []struct {
			File, Action, Result, Actor, Company, Request, Operation, Stage, Committed, ActorDetail string
		}
		if err := json.Unmarshal([]byte(raw), &rows); err != nil || len(rows) != 3 {
			t.Fatalf("expected upload, attempt and outcome for %s, got %d rows (%v)", file, len(rows), err)
		}
		upload, attempt, outcome := rows[0], rows[1], rows[2]
		for _, row := range rows {
			if file == "" || row.File != file || admin == "" || row.Actor != admin || row.Company != company {
				t.Fatalf("wrong archive, actor or company on %s", row.Action)
			}
		}
		action, result, stage := "backup.restore_failed", "failed", "restore"
		if status == http.StatusUnprocessableEntity {
			action, result, stage = "backup.restore_refused", "refused", "validation"
		}
		if upload.Action != "backup.uploaded" || upload.Result != "success" ||
			attempt.Action != "backup.restore_requested" || attempt.Result != "success" ||
			attempt.Request == "" || attempt.Request != outcome.Request || attempt.Operation == "" ||
			seen[attempt.Operation] || attempt.Operation != outcome.Operation || outcome.ActorDetail != admin ||
			outcome.Action != action || outcome.Result != result || outcome.Stage != stage || outcome.Committed != "false" {
			t.Fatalf("unexpected restore audit for HTTP %d: %s, %s, %s (%s, %s)", status, upload.Action, attempt.Action, outcome.Action, outcome.Result, outcome.Stage)
		}
		seen[attempt.Operation] = true
		cursor = r.sql(t, dbName, `SELECT max(id) FROM audit_log`)
	}
	st, up := a.do(t, "POST", "/c/"+company+"/admin/backups/upload?filename=truncated.dump", nil, good[:len(good)/2])
	if st == http.StatusCreated {
		upName, _ := up["name"].(string)
		st2, body := a.do(t, "POST", "/c/"+company+"/admin/backups/"+upName+"/restore", map[string]string{"confirm": "RESTORE"}, nil)
		if st2 != http.StatusUnprocessableEntity && st2 != http.StatusInternalServerError {
			t.Fatalf("restore truncated backup: HTTP %d", st2)
		}
		checkRollback(upName, st2)
		results["api restore, truncated"] = fmt.Sprintf("upload HTTP 201, restore HTTP %d %v", st2, body["error"])
	} else {
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("truncated upload: HTTP %d", st)
		}
		results["api upload, truncated"] = fmt.Sprintf("HTTP %d (refused at upload)", st)
	}
	// A file that reads as a backup but cannot be applied: its grants name a role that no
	// longer exists. The application's restore must fail and roll back.
	r.sql(t, "postgres", "CREATE ROLE spj_drill_gone NOLOGIN")
	r.sql(t, "postgres", "CREATE DATABASE spj_drill_other")
	r.sql(t, "spj_drill_other", "CREATE TABLE drill_note (id int PRIMARY KEY); GRANT SELECT ON drill_note TO spj_drill_gone")
	other := filepath.Join(bad, "unappliable.dump")
	run(t, pg("pg_dump"), "-h", r.sock, "-p", strconv.Itoa(r.port), "-U", "postgres", "-Fc", "-f", other, "spj_drill_other")
	r.sql(t, "postgres", "DROP DATABASE spj_drill_other")
	r.sql(t, "postgres", "DROP ROLE spj_drill_gone")
	raw, _ := os.ReadFile(other)
	st, up = a.do(t, "POST", "/c/"+company+"/admin/backups/upload?filename=unappliable.dump", nil, raw)
	if st != http.StatusCreated {
		t.Fatalf("uploading a readable backup: %d %v", st, up)
	}
	upName, _ := up["name"].(string)
	st2, body := a.do(t, "POST", "/c/"+company+"/admin/backups/"+upName+"/restore", map[string]string{"confirm": "RESTORE"}, nil)
	if st2 != http.StatusInternalServerError {
		t.Fatalf("restore unappliable backup: HTTP %d", st2)
	}
	results["api restore, unappliable backup"] = fmt.Sprintf("upload HTTP 201, restore HTTP %d %v, rolled back", st2, body["error"])
	checkRollback(upName, st2)
	if n := r.sql(t, dbName, `SELECT count(*) FROM pg_tables WHERE tablename = 'drill_note'`); n != "0" {
		t.Errorf("the failed restore left its table behind")
	}
	if st, _ := a.do(t, "GET", "/c/"+company+"/finance/journals", nil, nil); st != http.StatusOK {
		t.Errorf("the API after a failed restore: %d", st)
	}
	// F31. Verify bytes, deletion scope and audit names after rollback checks.
	base := "/c/" + company + "/admin/backups/"
	fromID := r.sql(t, dbName, `SELECT max(id) FROM audit_log`)
	var saved, trail []string
	for range 2 {
		status, result := a.do(t, "POST", base+"upload?filename=repeat.dump", nil, good)
		name, _ := result["name"].(string)
		if status != 201 || name == "" || len(saved) > 0 && name == saved[0] {
			t.Fatal("repeated upload failed or returned the same filename")
		}
		saved = append(saved, name)
		trail = append(trail, "backup.uploaded="+name)
	}
	for _, name := range saved {
		status, result := a.do(t, "GET", base+name+"/download", nil, nil)
		raw, _ := result["_raw"].(string)
		if status != 200 || !bytes.Equal([]byte(raw), good) {
			t.Fatal("download did not match the original dump")
		}
		a.must(t, "DELETE", base+name, nil, http.StatusNoContent)
		a.must(t, "GET", base+name+"/download", nil, http.StatusNotFound)
		trail = append(trail,
			"backup.download_requested="+name+"+backup.downloaded="+name,
			"backup.delete_requested="+name+"+backup.deleted="+name)
	}
	// A client can finish reading before the server records the download outcome.
	// Match each request and outcome by server ID, preserving order within the pair.
	query := `SELECT string_agg(events, ',' ORDER BY first_id) FROM (
			SELECT min(id) AS first_id, string_agg(
				CASE WHEN result='success' AND request_id<>'' AND entity_id IS NOT NULL
					THEN action||'='||entity_id ELSE 'invalid' END, '+' ORDER BY id) AS events
			FROM audit_log WHERE entity='backup' AND id > ` + fromID + ` GROUP BY request_id
		) AS requests`
	deadline := time.Now().Add(5 * time.Second)
	for r.sql(t, dbName, query) != strings.Join(trail, ",") {
		if time.Now().After(deadline) {
			t.Fatal("expected two uploads and four successful request/outcome pairs with matching backup names")
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Log("F31 repeated uploads, exact downloads, scoped deletes and audit names passed")
	a.stop()
	if got := fileSHA(t, file); got != m.LogicalSHA256 {
		t.Errorf("the good backup file changed during the drill")
	}
	record("badMaterial", results)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

// extractBase unpacks the tar base backup into a new data folder and verifies it against its
// manifest and the archived WAL.
func extractBase(t *testing.T, name string) string {
	t.Helper()
	data := filepath.Join(cfg.work, name, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	run(t, "tar", "-xf", filepath.Join(cfg.dir, "base", "base.tar"), "-C", data)
	if err := copyFile(filepath.Join(cfg.dir, "base", "backup_manifest"), filepath.Join(data, "backup_manifest")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(data, 0o700); err != nil {
		t.Fatal(err)
	}
	return data
}

func walIntact(t *testing.T, m material) {
	t.Helper()
	got := walSums(t, filepath.Join(cfg.dir, "wal"))
	for k, v := range m.WALFiles {
		if got[k] != v {
			t.Fatalf("archived WAL file %s does not match its checksum from the source", k)
		}
	}
}

var lastTx = regexp.MustCompile(`last completed transaction was at log time ([0-9-]+ [0-9:.]+\+00)`)
var stopBefore = regexp.MustCompile(`recovery stopping (before|after) commit of transaction (\d+), time ([0-9-]+ [0-9:.]+\+00)`)

func pgTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02 15:04:05.999999-07", s)
	if err != nil {
		t.Fatalf("log time %q: %v", s, err)
	}
	return v.UTC()
}

func recoverCluster(t *testing.T, name string, target string) (*cluster, time.Duration) {
	t.Helper()
	start := time.Now()
	data := extractBase(t, name)
	run(t, pg("pg_verifybackup"), "--wal-directory="+filepath.Join(cfg.dir, "wal"), data)
	c := fromBase(name, data)
	lines := []string{"archive_mode = off", "archive_command = ''",
		fmt.Sprintf("restore_command = 'cp \"%s/%%f\" \"%%p\"'", filepath.Join(cfg.dir, "wal"))}
	if target != "" {
		lines = append(lines, "recovery_target_time = '"+target+"'", "recovery_target_action = 'promote'")
	}
	c.configure(t, lines...)
	if err := os.WriteFile(filepath.Join(data, "recovery.signal"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c.start(t)
	deadline := time.Now().Add(10 * time.Minute)
	for c.sql(t, "postgres", "SELECT pg_is_in_recovery()") != "f" {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not finish recovery:\n%s", name, c.logTail())
		}
		time.Sleep(200 * time.Millisecond)
	}
	return c, time.Since(start)
}

func present(t *testing.T, c *cluster, batch map[string]string) (int, []string) {
	t.Helper()
	n := 0
	var times []string
	for id, at := range batch {
		if c.sql(t, dbName, `SELECT count(*) FROM journal_entries WHERE id = '`+id+`' AND status = 'posted'`) == "1" {
			n++
			times = append(times, at)
		}
	}
	return n, times
}

// TestF08PointInTimeRecovery restores the base backup and replays archived WAL up to the target
// time on a separate cluster, then checks what came back and runs the API on it.
func TestF08PointInTimeRecovery(t *testing.T) {
	need(t, "restore")
	m := loadMaterial(t)
	walIntact(t, m)
	target := parseTS(t, m.TargetTime)
	begin := time.Now()
	c, recovered := recoverCluster(t, "restore-pitr", target.Format("2006-01-02 15:04:05.999999+00"))
	log, _ := os.ReadFile(c.log)
	var cutoff time.Time
	if s := lastTx.FindSubmatch(log); s != nil {
		cutoff = pgTime(t, string(s[1]))
	}
	stop := ""
	if s := stopBefore.FindSubmatch(log); s != nil {
		stop = fmt.Sprintf("stopped %s commit of transaction %s at %s", s[1], s[2], pgTime(t, string(s[3])).Format(time.RFC3339Nano))
	}
	a, _ := present(t, c, m.BatchA)
	b, _ := present(t, c, m.BatchB)
	if a != len(m.BatchA) {
		t.Errorf("batch A (committed before the target): %d of %d recovered", a, len(m.BatchA))
	}
	if b != 0 {
		t.Errorf("batch B (committed after the target): %d recovered, want 0", b)
	}
	got := fingerprint(t, c, "")
	same(t, "point-in-time recovery", m.AtTarget, got, true)
	if roles := got.DBRoles; roles != m.SourceRoles {
		t.Errorf("database roles %s, want %s", roles, m.SourceRoles)
	}
	// Loss: every transaction committed before the target is back; the last one recovered is
	// the cutoff.
	var lastA time.Time
	for _, at := range m.BatchA {
		if v := parseTS(t, at); v.After(lastA) {
			lastA = v
		}
	}
	if cutoff.IsZero() || cutoff.Before(lastA) || cutoff.After(target) {
		t.Errorf("recovered cutoff %s, want between the last batch A commit %s and the target %s", cutoff, lastA, target)
	}
	api := startAPI(t, c, filepath.Join(cfg.work, "pitr-backups"))
	company, _ := api.signIn(t)
	if st, _ := api.do(t, "GET", "/c/"+company+"/finance/journals", nil, nil); st != http.StatusOK {
		t.Errorf("journals through the API after recovery: %d", st)
	}
	ready := time.Since(begin) // extract, verify, replay, API start and checks
	api.stop()
	record("pitr", map[string]any{
		"targetTime": m.TargetTime, "recoveredCutoff": cutoff.Format(time.RFC3339Nano), "recoveryStop": stop,
		"batchABeforeTarget": fmt.Sprintf("%d of %d", a, len(m.BatchA)), "batchBAfterTarget": fmt.Sprintf("%d of %d (expected 0)", b, len(m.BatchB)),
		"committedBeforeTargetLost": len(m.BatchA) - a, "gapCutoffToTarget": target.Sub(cutoff).Round(time.Millisecond).String(),
		"elapsedToRecovered": recovered.Round(time.Millisecond).String(), "elapsedToValidatedReadyAPI": ready.Round(time.Millisecond).String(),
		"schemaVersion": got.Version, "dbRoles": got.DBRoles, "foreignKeys": got.ForeignKeys, "auditEnd": got.AuditMax,
	})
}

// TestF08RecoveryToLatest replays every archived WAL file, as after losing the server, and
// measures the data lost against the moment the source was lost.
func TestF08RecoveryToLatest(t *testing.T) {
	need(t, "restore")
	m := loadMaterial(t)
	walIntact(t, m)
	start := time.Now()
	c, _ := recoverCluster(t, "restore-latest", "")
	a, ta := present(t, c, m.BatchA)
	b, tb := present(t, c, m.BatchB)
	d, td := present(t, c, m.BatchD)
	if a != len(m.BatchA) || b != len(m.BatchB) {
		t.Errorf("archived batches: A %d of %d, B %d of %d, want all", a, len(m.BatchA), b, len(m.BatchB))
	}
	var cutoff time.Time
	for _, s := range append(append(ta, tb...), td...) {
		if v := parseTS(t, s); v.After(cutoff) {
			cutoff = v
		}
	}
	lost := parseTS(t, m.LostAt)
	window := lost.Sub(cutoff)
	if window > 15*time.Minute {
		t.Errorf("data loss window %s is over the 15 minute RPO target", window)
	}
	api := startAPI(t, c, filepath.Join(cfg.work, "latest-backups"))
	api.signIn(t)
	api.stop()
	record("recoveryToLatest", map[string]any{
		"sourceLostAt": m.LostAt, "recoveredCutoff": cutoff.Format(time.RFC3339Nano), "lossWindow": window.Round(time.Millisecond).String(),
		"batchA": fmt.Sprintf("%d of %d", a, len(m.BatchA)), "batchB": fmt.Sprintf("%d of %d", b, len(m.BatchB)),
		"batchDNotYetArchived": fmt.Sprintf("%d of %d recovered", d, len(m.BatchD)), "archiveLagAfterLastCommit": m.ArchiveLag,
		"elapsedToValidatedReadyAPI": time.Since(start).Round(time.Millisecond).String(),
	})
}

// TestF08BadPhysicalMaterial shows that a damaged base backup fails verification and that a
// missing WAL file stops recovery before the target instead of opening a wrong database.
func TestF08BadPhysicalMaterial(t *testing.T) {
	need(t, "restore")
	m := loadMaterial(t)
	results := map[string]string{}
	// A damaged data file in the base backup.
	data := extractBase(t, "bad-base")
	var victim string
	_ = filepath.Walk(filepath.Join(data, "base"), func(p string, info os.FileInfo, err error) error {
		if err == nil && victim == "" && info.Mode().IsRegular() && info.Size() > 16384 {
			victim = p
		}
		return nil
	})
	if victim == "" {
		t.Fatal("no data file to damage")
	}
	b, _ := os.ReadFile(victim)
	b[8200] ^= 0xFF
	_ = os.WriteFile(victim, b, 0o600)
	out, err := exec.Command(pg("pg_verifybackup"), "--wal-directory="+filepath.Join(cfg.dir, "wal"), data).CombinedOutput()
	if err == nil {
		t.Errorf("pg_verifybackup accepted a damaged base backup")
	}
	results["damaged base backup"] = "pg_verifybackup refused: " + firstLine(string(out))

	// A WAL file missing from the archive. The base backup's own start segment holds the
	// checkpoint recovery begins from; a later one holds committed work. Either gap must stop
	// recovery instead of opening a database that silently lacks data.
	var names []string
	start := ""
	for n := range m.WALFiles {
		if len(n) == 24 { // WAL segments, not history or backup label files
			names = append(names, n)
		} else if strings.HasSuffix(n, ".backup") {
			start = n[:24]
		}
	}
	sort.Strings(names)
	after := ""
	for _, n := range names {
		if n > start && after == "" {
			after = n
		}
	}
	if start == "" || after == "" {
		t.Fatalf("archive has no base backup start or no later segment: %v", names)
	}
	for _, gap := range []struct{ file, name, want string }{
		{start, "the base backup's start segment", "could not locate required checkpoint record"},
		{after, "a segment after the base backup", "recovery ended before configured recovery target was reached"},
	} {
		walGap(t, m, gap.file, gap.want)
		results["missing WAL: "+gap.name] = "recovery stopped (" + gap.want + "); database not opened"
	}
	walIntact(t, m)
	record("badPhysicalMaterial", results)
}

// walGap recovers to the moment the source was lost from a copy of the archive without one
// segment, and checks that the server stops with the expected message and never opens.
func walGap(t *testing.T, m material, gap, want string) {
	t.Helper()
	walCopy := filepath.Join(cfg.work, "wal-gap-"+gap)
	if err := os.MkdirAll(walCopy, 0o700); err != nil {
		t.Fatal(err)
	}
	for n := range m.WALFiles {
		if n != gap {
			if err := copyFile(filepath.Join(cfg.dir, "wal", n), filepath.Join(walCopy, n)); err != nil {
				t.Fatal(err)
			}
		}
	}
	name := "wal-gap-restore-" + gap
	data := extractBase(t, name)
	c := fromBase(name, data)
	c.configure(t, "archive_mode = off", "archive_command = ''",
		fmt.Sprintf("restore_command = 'cp \"%s/%%f\" \"%%p\"'", walCopy),
		"recovery_target_time = '"+parseTS(t, m.LostAt).Format("2006-01-02 15:04:05.999999+00")+"'", "recovery_target_action = 'promote'")
	if err := os.WriteFile(filepath.Join(data, "recovery.signal"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.tryStart(); err == nil {
		// It may come up in recovery; it must never finish recovery and open for writes.
		time.Sleep(5 * time.Second)
		if st, _ := c.trySQL("postgres", "SELECT pg_is_in_recovery()"); st == "f" {
			t.Errorf("recovery without WAL file %s finished and opened the database", gap)
		}
		c.stopQuiet()
	}
	log, _ := os.ReadFile(c.log)
	if !bytes.Contains(log, []byte(want)) {
		t.Errorf("without WAL file %s: no %q in the log:\n%s", gap, want, c.logTail())
	}
}

// --- report ----------------------------------------------------------------------------------

func writeReport() {
	rep.Lock()
	defer rep.Unlock()
	if cfg.report == "" || len(rep.m) <= 2 {
		return
	}
	_ = os.MkdirAll(cfg.report, 0o700)
	name := "report-" + cfg.phase
	b, _ := json.MarshalIndent(rep.m, "", "  ")
	_ = os.WriteFile(filepath.Join(cfg.report, name+".json"), b, 0o644)
	keys := make([]string, 0, len(rep.m))
	for k := range rep.m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var md strings.Builder
	md.WriteString("# F08 recovery drill (" + cfg.phase + " phase)\n\n")
	for _, k := range keys {
		v, _ := json.MarshalIndent(rep.m[k], "", "  ")
		md.WriteString("- **" + k + ":** ")
		if s := string(v); strings.HasPrefix(s, "{") {
			md.WriteString("\n\n```json\n" + s + "\n```\n")
		} else {
			md.WriteString(strings.Trim(s, `"`) + "\n")
		}
	}
	_ = os.WriteFile(filepath.Join(cfg.report, name+".md"), []byte(md.String()), 0o644)
}
