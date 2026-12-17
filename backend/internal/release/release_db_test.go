package release

// Process-level tests of the release command and ordinary start-up (F09). They run real API
// binaries against disposable databases made on the server named by RELEASE_DATABASE_URL, which
// internal/testdb checks is a local *_test database; every database a test makes is named
// spj_rel_*_test and dropped at the end.
//
//   SPJ_RELEASE_API           this build's API binary
//   SPJ_RELEASE_PREVIOUS_API  an earlier release's API binary (CI uses 41ac3c5, schema 36)
//   RELEASE_DATABASE_URL      admin connection to a local *_test database on the test server
//   SPJ_PG_BIN                PostgreSQL client tools for safety backups and the rollback restore

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/testdb"
)

type relEnv struct {
	api, previous, pgBin string
	// base is the build of the main commit B02 started from (PR #40, b0bbb38): the release a
	// rollback goes back to (SPJ_RELEASE_BASE_API, used by TestRollbackScript).
	base  string
	admin string // admin URL
}

func setupEnv(t *testing.T) relEnv {
	t.Helper()
	e := relEnv{api: os.Getenv("SPJ_RELEASE_API"), previous: os.Getenv("SPJ_RELEASE_PREVIOUS_API"), pgBin: os.Getenv("SPJ_PG_BIN"),
		base: os.Getenv("SPJ_RELEASE_BASE_API")}
	if e.api == "" || e.previous == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			t.Fatal("SPJ_RELEASE_API and SPJ_RELEASE_PREVIOUS_API must be set: SPJ_REQUIRE_DB_TESTS=1 makes these tests mandatory")
		}
		t.Skip("SPJ_RELEASE_API or SPJ_RELEASE_PREVIOUS_API is not set")
	}
	e.admin = testdb.URL(t, "RELEASE_DATABASE_URL")
	return e
}

func (e relEnv) createDB(t *testing.T, name string) string {
	t.Helper()
	dbName := "spj_rel_" + name + "_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "") + "_test"
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), e.admin)
		if err == nil {
			_, _ = c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
			c.Close(context.Background())
		}
	})
	return strings.Replace(e.admin, "/"+testdb.Name(e.admin), "/"+dbName, 1)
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

func (e relEnv) env(url, backupDir string, port int, seed bool) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.TempDir(), "TZ=UTC", "APP_ENV=development",
		"DATABASE_URL=" + url, "JWT_SECRET=release-test-only-secret-0123456789abcdef",
		"HTTP_ADDR=127.0.0.1:" + strconv.Itoa(port), "APP_BASE_URL=http://127.0.0.1:" + strconv.Itoa(port),
		"BACKUP_DIR=" + backupDir, "PG_BIN=" + e.pgBin, "SEED_DEMO=" + strconv.FormatBool(seed)}
}

// run runs a binary to completion and returns its output and error.
func (e relEnv) run(t *testing.T, bin, url, backupDir string, seed bool, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"-env", os.DevNull}, args...)...)
	cmd.Env = e.env(url, backupDir, freePort(t), seed)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (e relEnv) mustRun(t *testing.T, bin, url, backupDir string, seed bool, args ...string) string {
	t.Helper()
	out, err := e.run(t, bin, url, backupDir, seed, args...)
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", filepath.Base(bin), args, err, out)
	}
	return out
}

type proc struct {
	cmd  *exec.Cmd
	out  *bytes.Buffer
	mu   sync.Mutex
	done chan struct{}
	base string
}

func (p *proc) Write(b []byte) (int, error) { p.mu.Lock(); defer p.mu.Unlock(); return p.out.Write(b) }
func (p *proc) output() string              { p.mu.Lock(); defer p.mu.Unlock(); return p.out.String() }

// start launches a binary as a server; with wantHealthy it waits for /health, otherwise it waits
// for the process to exit (a refused start) and returns its output.
func (e relEnv) start(t *testing.T, bin, url, backupDir string, args ...string) *proc {
	t.Helper()
	port := freePort(t)
	p := &proc{out: &bytes.Buffer{}, done: make(chan struct{}), base: fmt.Sprintf("http://127.0.0.1:%d/api/v1", port)}
	p.cmd = exec.Command(bin, append([]string{"-env", os.DevNull}, args...)...)
	p.cmd.Env = e.env(url, backupDir, port, false)
	p.cmd.Stdout, p.cmd.Stderr = p, p
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = p.cmd.Wait(); close(p.done) }()
	return p
}

func (p *proc) healthy(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-p.done:
			t.Fatalf("the API exited during start-up:\n%s", p.output())
		default:
		}
		if resp, err := http.Get(p.base + "/health"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the API did not report healthy:\n%s", p.output())
}

// refused waits for a start that must fail and returns its output.
func (p *proc) refused(t *testing.T) string {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(time.Minute):
		p.stop()
		t.Fatalf("the API kept running on a database it should refuse:\n%s", p.output())
	}
	if p.cmd.ProcessState.ExitCode() == 0 {
		t.Fatalf("the refused start exited with 0:\n%s", p.output())
	}
	return p.output()
}

func (p *proc) stop() {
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
}

func pool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(context.Background(), url)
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

// fingerprint is every public table's row count and a hash of its rows, plus the applied
// migrations, as one comparable text. Tables named in skip are left out.
func fingerprint(t *testing.T, p *pgxpool.Pool, skip ...string) map[string]string {
	t.Helper()
	ctx := context.Background()
	rows, err := p.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace s ON s.oid = c.relnamespace
		WHERE s.nspname = 'public' AND c.relkind IN ('r', 'p') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, tb := range tables {
		if contains(skip, tb) {
			continue
		}
		var n int64
		var h *string
		if err := p.QueryRow(ctx, fmt.Sprintf(`SELECT count(*), md5(string_agg(t::text, E'\n' ORDER BY t::text)) FROM public.%q t`, tb)).Scan(&n, &h); err != nil {
			t.Fatal(err)
		}
		v := strconv.FormatInt(n, 10)
		if h != nil {
			v += ":" + *h
		}
		out[tb] = v
	}
	var cols string
	_ = p.QueryRow(ctx, `SELECT md5(string_agg(table_name || '.' || column_name || ':' || data_type, ',' ORDER BY table_name, column_name))
		FROM information_schema.columns WHERE table_schema = 'public'`).Scan(&cols)
	out["~columns"] = cols
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sameFingerprint(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	for k, v := range a {
		if b[k] != v {
			t.Errorf("%s: %s changed (%q to %q)", what, k, v, b[k])
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			t.Errorf("%s: %s appeared", what, k)
		}
	}
}

func schemaMax(t *testing.T, p *pgxpool.Pool) int64 {
	t.Helper()
	return scalar[int64](t, p, `SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied`)
}

// prior makes a database with the earlier release: its schema and its demo data.
func (e relEnv) prior(t *testing.T, name string) string {
	t.Helper()
	url := e.createDB(t, name)
	e.mustRun(t, e.previous, url, t.TempDir(), true, "-migrate-only")
	return url
}

func buildTarget(t *testing.T) int64 {
	t.Helper()
	s := Status{}
	var err error
	if s.Expected, err = db.MigrationVersions(); err != nil {
		t.Fatal(err)
	}
	return s.Target()
}

var backupName = regexp.MustCompile(`^before-release-\d{4}-\d{2}-\d{2}_\d{6}\.dump$`)

func backups(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, x := range entries {
		out = append(out, x.Name())
	}
	return out
}

// --- tests -----------------------------------------------------------------------------------

// A clean install: start-up refuses an empty database and changes nothing; the release builds the
// schema; two ordinary starts then change nothing; a second release adds nothing.
func TestReleaseCleanInstall(t *testing.T) {
	e := setupEnv(t)
	url := e.createDB(t, "clean")
	p := pool(t, url)
	dir := t.TempDir()
	out := e.start(t, e.api, url, dir).refused(t)
	if !strings.Contains(out, "no SPJ_GROUP_DUET schema yet") || !strings.Contains(out, Command) {
		t.Errorf("start on an empty database: no actionable message:\n%s", out)
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`); n != 0 {
		t.Fatalf("the refused start created %d tables", n)
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	if got, want := schemaMax(t, p), buildTarget(t); got != want {
		t.Fatalf("schema %d after the release, want %d", got, want)
	}
	if b := backups(t, dir); len(b) != 0 {
		t.Errorf("a clean install made a safety backup: %v", b)
	}
	before := fingerprint(t, p)
	for i := 1; i <= 2; i++ {
		s := e.start(t, e.api, url, dir)
		s.healthy(t)
		s.stop()
		sameFingerprint(t, fmt.Sprintf("ordinary start %d", i), before, fingerprint(t, p))
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	after := fingerprint(t, p, "release_log", "release_state")
	delete(before, "release_log")
	delete(before, "release_state")
	sameFingerprint(t, "second release", before, after)
	if n := scalar[int64](t, p, `SELECT count(*) FROM release_log`); n != 2 {
		t.Errorf("release_log rows: %d, want 2", n)
	}
	if n := scalar[int64](t, p, `SELECT migrations FROM release_log ORDER BY id DESC LIMIT 1`); n != 0 {
		t.Errorf("the second release applied %d migrations", n)
	}
}

// An upgrade from the earlier release: start-up refuses and changes nothing; the release takes a
// safety backup, applies the pending migrations and keeps every earlier record; two ordinary starts
// then change nothing; a repeated release adds no duplicate migration or posting.
func TestReleaseUpgradeFromPreviousRelease(t *testing.T) {
	e := setupEnv(t)
	url := e.prior(t, "upgrade")
	p := pool(t, url)
	dir := t.TempDir()
	from := schemaMax(t, p)
	keep := fingerprint(t, p)
	out := e.start(t, e.api, url, dir).refused(t)
	if !strings.Contains(out, "migration(s) pending") || !strings.Contains(out, Command) {
		t.Errorf("start on the earlier release's database: no actionable message:\n%s", out)
	}
	sameFingerprint(t, "refused start", keep, fingerprint(t, p))
	counts := map[string]int64{}
	for _, tb := range []string{"users", "companies", "branches", "customers", "items", "sales_invoices", "purchase_bills", "stock_moves", "journal_entries", "journal_lines", "audit_log"} {
		counts[tb] = scalar[int64](t, p, "SELECT count(*) FROM "+tb)
	}
	totals := scalar[string](t, p, `SELECT (SELECT coalesce(sum(total), 0) FROM sales_invoices) || '/' || (SELECT coalesce(sum(debit), 0) FROM journal_lines) || '/' || (SELECT coalesce(sum(qty), 0) FROM stock_moves)`)
	e.mustRun(t, e.api, url, dir, false, "-release")
	to := schemaMax(t, p)
	if to != buildTarget(t) || to <= from {
		t.Fatalf("schema %d to %d, want %d", from, to, buildTarget(t))
	}
	b := backups(t, dir)
	if len(b) != 1 || !backupName.MatchString(b[0]) {
		t.Fatalf("safety backups: %v, want one before-release file", b)
	}
	for tb, n := range counts {
		if got := scalar[int64](t, p, "SELECT count(*) FROM "+tb); got != n {
			t.Errorf("%s: %d rows before the release, %d after", tb, n, got)
		}
	}
	if got := scalar[string](t, p, `SELECT (SELECT coalesce(sum(total), 0) FROM sales_invoices) || '/' || (SELECT coalesce(sum(debit), 0) FROM journal_lines) || '/' || (SELECT coalesce(sum(qty), 0) FROM stock_moves)`); got != totals {
		t.Errorf("totals (invoices / journal debits / stock) %s before, %s after", totals, got)
	}
	if n := scalar[int64](t, p, `SELECT count(*) - count(DISTINCT version_id) FROM goose_db_version`); n != 0 {
		t.Errorf("%d duplicate migration rows", n)
	}
	before := fingerprint(t, p)
	for i := 1; i <= 2; i++ {
		s := e.start(t, e.api, url, dir)
		s.healthy(t)
		s.stop()
		sameFingerprint(t, fmt.Sprintf("ordinary start %d", i), before, fingerprint(t, p))
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	after := fingerprint(t, p, "release_log", "release_state")
	delete(before, "release_log")
	delete(before, "release_state")
	sameFingerprint(t, "repeated release", before, after)

	// Historical repair belongs to the release alone: take away a standard account that nothing
	// uses (the ledger backfill restores the standard chart). Start-up leaves it missing; the
	// release puts it back.
	missing := `SELECT count(*) FROM accounts a WHERE a.code = '5910' AND a.company_id = $1`
	company := scalar[string](t, p, `SELECT a.company_id::text FROM accounts a WHERE a.code = '5910'
		AND NOT EXISTS (SELECT 1 FROM journal_lines l WHERE l.account_id = a.id) LIMIT 1`)
	if _, err := p.Exec(context.Background(), `DELETE FROM accounts WHERE code = '5910' AND company_id = $1`, company); err != nil {
		t.Fatal(err)
	}
	s := e.start(t, e.api, url, dir)
	s.healthy(t)
	s.stop()
	if n := scalar[int64](t, p, missing, company); n != 0 {
		t.Errorf("ordinary start-up restored a standard account: start-up must make no historical changes")
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	if n := scalar[int64](t, p, missing, company); n != 1 {
		t.Errorf("the release did not restore the standard account (%d rows)", n)
	}
	if b := backups(t, dir); len(b) != 1 {
		t.Errorf("a release with nothing to apply made another safety backup: %v", b)
	}
}

// Releases started together run one at a time: the schema is upgraded once, with one safety
// backup and no duplicate migration rows or postings. Ordinary starts together change nothing.
func TestReleaseConcurrentStarters(t *testing.T) {
	e := setupEnv(t)
	url := e.prior(t, "concurrent")
	p := pool(t, url)
	dir := t.TempDir()
	var wg sync.WaitGroup
	outs := make([]string, 3)
	errs := make([]error, 3)
	for i := range outs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			outs[i], errs[i] = e.run(t, e.api, url, dir, false, "-release")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("release %d: %v\n%s", i, err, outs[i])
		}
	}
	if got := schemaMax(t, p); got != buildTarget(t) {
		t.Fatalf("schema %d, want %d", got, buildTarget(t))
	}
	if n := scalar[int64](t, p, `SELECT count(*) - count(DISTINCT version_id) FROM goose_db_version`); n != 0 {
		t.Errorf("%d duplicate migration rows", n)
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM (SELECT source, source_id FROM journal_entries WHERE source_id IS NOT NULL AND reversal_of IS NULL GROUP BY 1, 2 HAVING count(*) > 1) d`); n != 0 {
		t.Errorf("%d documents posted twice", n)
	}
	if b := backups(t, dir); len(b) != 1 {
		t.Errorf("safety backups: %v, want exactly one", b)
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM release_log WHERE migrations > 0`); n != 1 {
		t.Errorf("releases that applied migrations: %d, want 1", n)
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM release_log`); n != 3 {
		t.Errorf("release_log rows: %d, want 3", n)
	}
	before := fingerprint(t, p)
	starts := make([]*proc, 3)
	for i := range starts {
		starts[i] = e.start(t, e.api, url, dir)
	}
	for _, s := range starts {
		s.healthy(t)
	}
	for _, s := range starts {
		s.stop()
	}
	sameFingerprint(t, "three ordinary starts together", before, fingerprint(t, p))
}

// waitBlocked waits until a release session is waiting for a lock on the query that contains want.
func waitBlocked(t *testing.T, admin *pgxpool.Pool, dbName, want string, rel *proc) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-rel.done:
			t.Fatalf("the release finished before it reached the held lock:\n%s", rel.output())
		default:
		}
		var n int
		_ = admin.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = $1 AND wait_event_type = 'Lock' AND query ILIKE '%' || $2 || '%'`, dbName, want).Scan(&n)
		if n > 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the release never waited on %q:\n%s", want, rel.output())
}

// kill stops the release process at once, as a crash or power cut would, and ends its server
// session that is still waiting on the held lock, so nothing of it can carry on afterwards.
func kill(t *testing.T, p *proc, admin *pgxpool.Pool, dbName string) {
	t.Helper()
	_ = p.cmd.Process.Signal(syscall.SIGKILL)
	<-p.done
	if _, err := admin.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = $1 AND wait_event_type = 'Lock'`, dbName); err != nil {
		t.Fatal(err)
	}
}

// holdLock opens a transaction on the database that holds a SHARE lock on table, so a release
// blocks at the first statement that writes to or alters it. Release it with the returned func.
func holdLock(t *testing.T, p *pgxpool.Pool, table string) func() {
	t.Helper()
	ctx := context.Background()
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "LOCK TABLE "+table+" IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	return func() { _ = tx.Rollback(ctx) }
}

// A release killed inside a migration keeps the migrations before it, leaves nothing of the one
// it was in, and the next release carries on.
func TestReleaseInterruptedMigrationResumes(t *testing.T) {
	e := setupEnv(t)
	url := e.prior(t, "interrupt_mig")
	p := pool(t, url)
	admin := pool(t, e.admin)
	dir := t.TempDir()
	from := schemaMax(t, p)
	// Migration 39 creates units_of_measure with a reference to company_groups, which needs a lock
	// that a SHARE lock blocks.
	release := holdLock(t, p, "company_groups")
	rel := e.start(t, e.api, url, dir, "-release")
	waitBlocked(t, admin, testdb.Name(url), "units_of_measure", rel)
	kill(t, rel, admin, testdb.Name(url))
	release()
	mid := schemaMax(t, p)
	if mid <= from || mid >= 39 {
		t.Errorf("schema after the killed release: %d (from %d), want the migrations before 39 kept", mid, from)
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM pg_tables WHERE tablename = 'units_of_measure'`); n != 0 {
		t.Errorf("the interrupted migration left units_of_measure behind")
	}
	out := e.start(t, e.api, url, dir).refused(t)
	if !strings.Contains(out, "migration(s) pending") {
		t.Errorf("start after the interrupted release:\n%s", out)
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	if got := schemaMax(t, p); got != buildTarget(t) {
		t.Fatalf("schema after resuming: %d, want %d", got, buildTarget(t))
	}
	if n := scalar[int64](t, p, `SELECT count(*) - count(DISTINCT version_id) FROM goose_db_version`); n != 0 {
		t.Errorf("%d duplicate migration rows", n)
	}
	s := e.start(t, e.api, url, dir)
	s.healthy(t)
	s.stop()
}

// A release killed during the historical backfills leaves the schema upgraded but the database
// marked unfinished, so start-up refuses it; the next release finishes without duplicates.
func TestReleaseInterruptedBackfillResumes(t *testing.T) {
	e := setupEnv(t)
	url := e.prior(t, "interrupt_bf")
	p := pool(t, url)
	admin := pool(t, e.admin)
	dir := t.TempDir()
	postings := scalar[int64](t, p, `SELECT count(*) FROM journal_entries`)
	// Migration 00045 (CODE-LOCK-01) adds triggers to accounts, which the held lock below would
	// block, so the schema is first brought to this build's target without the backfills: the
	// release then has only its backfills left, and the kill lands inside them.
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	// The ledger backfill first makes sure each company has the standard chart of accounts.
	release := holdLock(t, p, "accounts")
	rel := e.start(t, e.api, url, dir, "-release")
	waitBlocked(t, admin, testdb.Name(url), "INSERT INTO accounts", rel)
	kill(t, rel, admin, testdb.Name(url))
	release()
	if got := schemaMax(t, p); got != buildTarget(t) {
		t.Fatalf("schema after the killed release: %d, want %d (migrations finish before the backfills)", got, buildTarget(t))
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM release_state`); n != 0 {
		t.Fatalf("the killed release recorded its backfills as finished")
	}
	out := e.start(t, e.api, url, dir).refused(t)
	if !strings.Contains(out, "historical data updates") {
		t.Errorf("start after the interrupted backfill:\n%s", out)
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	if got := scalar[int64](t, p, `SELECT count(*) FROM journal_entries`); got != postings {
		t.Errorf("journal entries %d before, %d after (the earlier release had posted everything)", postings, got)
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM (SELECT source, source_id FROM journal_entries WHERE source_id IS NOT NULL AND reversal_of IS NULL GROUP BY 1, 2 HAVING count(*) > 1) d`); n != 0 {
		t.Errorf("%d documents posted twice", n)
	}
	s := e.start(t, e.api, url, dir)
	s.healthy(t)
	s.stop()
}

// A database upgraded by a newer build is refused by start-up and by the release, unchanged.
func TestReleaseRefusesNewerDatabase(t *testing.T) {
	e := setupEnv(t)
	url := e.createDB(t, "newer")
	p := pool(t, url)
	dir := t.TempDir()
	e.mustRun(t, e.api, url, dir, false, "-release")
	if _, err := p.Exec(context.Background(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, true)`); err != nil {
		t.Fatal(err)
	}
	before := fingerprint(t, p)
	out := e.start(t, e.api, url, dir).refused(t)
	if !strings.Contains(out, "newer than this build") || !strings.Contains(out, "9999") {
		t.Errorf("start on a newer database:\n%s", out)
	}
	out, err := e.run(t, e.api, url, dir, false, "-release")
	if err == nil || !strings.Contains(out, "newer than this build") {
		t.Errorf("release on a newer database: %v\n%s", err, out)
	}
	sameFingerprint(t, "refused start and release", before, fingerprint(t, p))
	if b := backups(t, dir); len(b) != 0 {
		t.Errorf("a refused release made a backup: %v", b)
	}
}

// A release whose migration fails stops with the failed migration rolled back; the earlier
// release still runs on the database; restoring the safety backup gives back exactly the
// earlier release's database (the rollback path), and after the cause is fixed the release
// carries on.
func TestReleaseFailedUpgradeAndRollback(t *testing.T) {
	e := setupEnv(t)
	if e.pgBin == "" {
		t.Fatal("SPJ_PG_BIN is needed for the safety backup and the rollback restore")
	}
	url := e.prior(t, "failed")
	p := pool(t, url)
	dir := t.TempDir()
	// Something in the way of migration 39, as a hand-made table could be on a real server.
	if _, err := p.Exec(context.Background(), `CREATE TABLE units_of_measure (note text)`); err != nil {
		t.Fatal(err)
	}
	keep := fingerprint(t, p) // the database as it stood when the release began
	from := schemaMax(t, p)
	out, err := e.run(t, e.api, url, dir, false, "-release")
	if err == nil || !strings.Contains(out, "migrations stopped") || !strings.Contains(out, "before-release-") {
		t.Fatalf("release with migration 39 blocked: %v\n%s", err, out)
	}
	if n := scalar[int64](t, p, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'units_of_measure'`); n != 1 {
		t.Errorf("the failed migration changed the table in its way (%d columns)", n)
	}
	// Migrations commit one at a time: 37 and 38 stay applied, so the database is partly upgraded
	// and is neither the earlier release's schema nor this build's.
	mid := schemaMax(t, p)
	if mid >= 39 || mid <= from {
		t.Errorf("schema %d after the failed release (from %d), want the migrations before 39 kept", mid, from)
	}
	if out := e.start(t, e.api, url, dir).refused(t); !strings.Contains(out, "migration(s) pending") {
		t.Errorf("this build started on the partly upgraded database:\n%s", out)
	}
	// Release 41ac3c5 has no compatibility check of its own and starts even on the partly upgraded
	// schema; that is why docs/RELEASE.md says to restore the safety backup before starting it.
	old := e.start(t, e.previous, url, t.TempDir())
	old.healthy(t)
	old.stop()

	// Rollback: restore the safety backup into a fresh database (the supported script path is
	// TestRollbackScript, back to the release B02 started from).
	b := backups(t, dir)
	if len(b) != 1 {
		t.Fatalf("safety backups: %v", b)
	}
	rb := e.createDB(t, "rollback")
	restore := exec.Command(filepath.Join(e.pgBin, "pg_restore"), "--no-owner", "--exit-on-error", "--dbname="+rb, filepath.Join(dir, b[0]))
	if o, err := restore.CombinedOutput(); err != nil {
		t.Fatalf("restore the safety backup: %v\n%s", err, o)
	}
	rp := pool(t, rb)
	sameFingerprint(t, "rolled back from the safety backup", keep, fingerprint(t, rp))
	old = e.start(t, e.previous, rb, t.TempDir())
	old.healthy(t)
	old.stop()

	// Fix the cause and carry on.
	if _, err := p.Exec(context.Background(), `DROP TABLE units_of_measure`); err != nil {
		t.Fatal(err)
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	if got := schemaMax(t, p); got != buildTarget(t) {
		t.Fatalf("schema after the fixed release: %d, want %d", got, buildTarget(t))
	}
	s := e.start(t, e.api, url, dir)
	s.healthy(t)
	s.stop()
}

// The backfill record must match the schema it was written for and come from this build or an
// older one: a record left from an earlier schema, or one written by a newer build, must not let
// start-up serve (R1-4, F09).
func TestReleaseChecksBackfillRecordAgainstSchema(t *testing.T) {
	e := setupEnv(t)
	url := e.createDB(t, "marker")
	p := pool(t, url)
	dir := t.TempDir()
	e.mustRun(t, e.api, url, dir, false, "-release")
	ctx := context.Background()

	// A record left from an earlier schema (as after migrations applied outside the release).
	if _, err := p.Exec(ctx, `UPDATE release_state SET schema_version = schema_version - 1`); err != nil {
		t.Fatal(err)
	}
	out := e.start(t, e.api, url, dir).refused(t)
	if !strings.Contains(out, "historical data updates") || !strings.Contains(out, "api -release") {
		t.Errorf("start with a backfill record from an earlier schema:\n%s", out)
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	if got, want := scalar[int64](t, p, `SELECT schema_version FROM release_state`), buildTarget(t); got != want {
		t.Errorf("backfill record after the release: schema %d, want %d", got, want)
	}
	s := e.start(t, e.api, url, dir)
	s.healthy(t)
	s.stop()

	// A record written by a newer build's backfills.
	if _, err := p.Exec(ctx, fmt.Sprintf(`UPDATE release_state SET version = %d`, BackfillVersion+1)); err != nil {
		t.Fatal(err)
	}
	before := fingerprint(t, p)
	out = e.start(t, e.api, url, dir).refused(t)
	if !strings.Contains(out, "newer than this build") {
		t.Errorf("start with a newer backfill record:\n%s", out)
	}
	out, err := e.run(t, e.api, url, dir, false, "-release")
	if err == nil || !strings.Contains(out, "newer than this build") {
		t.Errorf("release with a newer backfill record: %v\n%s", err, out)
	}
	sameFingerprint(t, "refused start and release", before, fingerprint(t, p))
}

// The release runs in a maintenance window: while this build's API is still serving the database
// it refuses and changes nothing; once the API is stopped it runs (R1-4, F09).
func TestReleaseNeedsServingAPIStopped(t *testing.T) {
	e := setupEnv(t)
	url := e.createDB(t, "window")
	p := pool(t, url)
	dir := t.TempDir()
	e.mustRun(t, e.api, url, dir, false, "-release")
	s := e.start(t, e.api, url, dir)
	s.healthy(t)
	logs := scalar[int64](t, p, `SELECT count(*) FROM release_log`)
	before := fingerprint(t, p, "sessions")
	out, err := e.run(t, e.api, url, dir, false, "-release")
	if err == nil || !strings.Contains(out, "still serving") {
		t.Errorf("release while the API serves: %v\n%s", err, out)
	}
	sameFingerprint(t, "release refused while serving", before, fingerprint(t, p, "sessions"))
	if got := scalar[int64](t, p, `SELECT count(*) FROM release_log`); got != logs {
		t.Errorf("the refused release logged a run")
	}
	s.stop()
	e.mustRun(t, e.api, url, dir, false, "-release")
	if got := scalar[int64](t, p, `SELECT count(*) FROM release_log`); got != logs+1 {
		t.Errorf("release after the API stopped: %d log rows, want %d", got, logs+1)
	}
}
