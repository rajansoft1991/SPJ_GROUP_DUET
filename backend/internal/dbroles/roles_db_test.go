package dbroles

// Database tests for the separate logins (F10). Each test makes a throwaway *_test database on the
// server named by ROLES_DATABASE_URL (a superuser connection, checked by internal/testdb), creates
// owner, runtime and maintenance logins with deploy/db-roles.sql under names unique to the test,
// and drops the database and the logins at the end. Synthetic passwords live only in the process.
//
//   ROLES_DATABASE_URL      administrator connection to a local *_test database
//   SPJ_ROLES_API           this build's API binary
//   SPJ_ROLES_PREVIOUS_API  an earlier release's API binary (CI: 41ac3c5, schema 36)
//   SPJ_PG_BIN              PostgreSQL client tools (backups and restores)

import (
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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/backup"
	"spjerp/internal/db"
	"spjerp/internal/testdb"
)

const demoPassword = "Spj@Demo2026" // synthetic demo data only

type world struct {
	t                                 *testing.T
	api, previous, pgBin              string
	admin                             string // superuser URL of the test database
	dbName                            string
	owner, runtime, maintenance       string // URLs
	ownerRole, runtimeRole, maintRole string
	backupDir                         string
	companyA, companyB                uuid.UUID
}

func roleWorld(t *testing.T, name string, upgraded bool) *world {
	t.Helper()
	w := &world{t: t, api: os.Getenv("SPJ_ROLES_API"), previous: os.Getenv("SPJ_ROLES_PREVIOUS_API"), pgBin: os.Getenv("SPJ_PG_BIN")}
	if w.api == "" || w.previous == "" || w.pgBin == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			t.Fatal("SPJ_ROLES_API, SPJ_ROLES_PREVIOUS_API and SPJ_PG_BIN must be set: SPJ_REQUIRE_DB_TESTS=1 makes these tests mandatory")
		}
		t.Skip("SPJ_ROLES_API, SPJ_ROLES_PREVIOUS_API or SPJ_PG_BIN is not set")
	}
	server := testdb.URL(t, "ROLES_DATABASE_URL")
	suffix := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	w.dbName = "spj_roles_" + name + "_" + suffix + "_test"
	ctx := context.Background()
	adminConn, err := pgx.Connect(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	defer adminConn.Close(ctx)
	if _, err := adminConn.Exec(ctx, "CREATE DATABASE "+w.dbName); err != nil {
		t.Fatal(err)
	}
	w.ownerRole, w.runtimeRole, w.maintRole = "spj_t_owner_"+suffix, "spj_t_run_"+suffix, "spj_t_maint_"+suffix
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), server)
		if err != nil {
			return
		}
		defer c.Close(context.Background())
		_, _ = c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+w.dbName+" WITH (FORCE)")
		for _, r := range []string{w.maintRole, w.runtimeRole, w.ownerRole} {
			_, _ = c.Exec(context.Background(), "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize())
		}
	})
	w.admin = withUser(server, w.dbName, "", "")
	w.backupDir = t.TempDir()
	if upgraded {
		// The earlier release made and seeded this database with the administrator's login, as
		// every installation did before F10.
		w.mustRun(w.previous, map[string]string{"DATABASE_URL": w.admin, "SEED_DEMO": "true"}, "-migrate-only")
	}
	pass := map[string]string{"owner": uuid.NewString(), "runtime": uuid.NewString(), "maintenance": uuid.NewString()}
	out, err := exec.Command(filepath.Join(w.pgBin, "psql"), "--no-psqlrc", "--quiet", "--dbname="+w.admin,
		"--file="+filepath.Join("..", "..", "..", "deploy", "db-roles.sql"),
		"--set=owner="+w.ownerRole, "--set=runtime="+w.runtimeRole, "--set=maintenance="+w.maintRole,
		"--set=owner_password="+pass["owner"], "--set=runtime_password="+pass["runtime"],
		"--set=maintenance_password="+pass["maintenance"]).CombinedOutput()
	if err != nil {
		t.Fatalf("deploy/db-roles.sql: %v\n%s", err, out)
	}
	w.owner = withUser(server, w.dbName, w.ownerRole, pass["owner"])
	w.runtime = withUser(server, w.dbName, w.runtimeRole, pass["runtime"])
	m, _ := url.Parse(withUser(server, w.dbName, w.maintRole, pass["maintenance"]))
	q := m.Query()
	q.Set("options", "-c role="+w.ownerRole)
	// libpq decodes %20 but not "+" in a connection URL, so spaces are written as %20.
	m.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	w.maintenance = m.String()
	return w
}

func withUser(raw, dbName, user, pass string) string {
	u, _ := url.Parse(raw)
	u.Path = "/" + dbName
	if user != "" {
		u.User = url.UserPassword(user, pass)
	}
	return u.String()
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

func (w *world) env(port int, vars map[string]string) []string {
	base := map[string]string{"APP_ENV": "development", "JWT_SECRET": "roles-test-only-secret-0123456789abcdef",
		"HTTP_ADDR": "127.0.0.1:" + strconv.Itoa(port), "APP_BASE_URL": "http://127.0.0.1:" + strconv.Itoa(port),
		"BACKUP_DIR": w.backupDir, "PG_BIN": w.pgBin, "SEED_DEMO": "false",
		// The super admin here has no authenticator app; privileged two-step sign-in (on by default
		// since B05 F25) is covered in cmd/api f25_signin_db_test.go.
		"MFA_FOR_ADMINS": "false"}
	for k, v := range vars {
		base[k] = v
	}
	out := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.TempDir(), "TZ=UTC"}
	for k, v := range base {
		out = append(out, k+"="+v)
	}
	return out
}

func (w *world) run(bin string, vars map[string]string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"-env", os.DevNull}, args...)...)
	cmd.Env = w.env(freePort(w.t), vars)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (w *world) mustRun(bin string, vars map[string]string, args ...string) string {
	w.t.Helper()
	out, err := w.run(bin, vars, args...)
	if err != nil {
		w.t.Fatalf("%s %v: %v\n%s", filepath.Base(bin), args, err, out)
	}
	return out
}

// release runs this build's release as the owner, granting the runtime login.
func (w *world) release(seed bool) string {
	w.t.Helper()
	return w.mustRun(w.api, map[string]string{"MIGRATION_DATABASE_URL": w.owner, "DATABASE_URL": w.runtime,
		"SEED_DEMO": strconv.FormatBool(seed)}, "-release")
}

type server struct {
	cmd  *exec.Cmd
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{}
	base string
}

func (s *server) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.Write(b)
}
func (s *server) log() string { s.mu.Lock(); defer s.mu.Unlock(); return s.out.String() }

// serve starts this build as the runtime login, with the maintenance connection for backups.
func (w *world) serve(vars map[string]string) *server {
	w.t.Helper()
	port := freePort(w.t)
	s := &server{done: make(chan struct{}), base: fmt.Sprintf("http://127.0.0.1:%d/api/v1", port)}
	all := map[string]string{"DATABASE_URL": w.runtime, "MAINTENANCE_DATABASE_URL": w.maintenance}
	for k, v := range vars {
		all[k] = v
	}
	s.cmd = exec.Command(w.api, "-env", os.DevNull)
	s.cmd.Env = w.env(port, all)
	s.cmd.Stdout, s.cmd.Stderr = s, s
	if err := s.cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	go func() { _ = s.cmd.Wait(); close(s.done) }()
	w.t.Cleanup(s.stop)
	return s
}

func (s *server) healthy(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-s.done:
			t.Fatalf("the API exited:\n%s", s.log())
		default:
		}
		if resp, err := http.Get(s.base + "/health"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the API did not report healthy:\n%s", s.log())
}

func (s *server) refused(t *testing.T) string {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(time.Minute):
		s.stop()
		t.Fatalf("the API kept running:\n%s", s.log())
	}
	return s.log()
}

func (s *server) stop() {
	select {
	case <-s.done:
		return
	default:
	}
	_ = s.cmd.Process.Signal(os.Interrupt)
	select {
	case <-s.done:
	case <-time.After(20 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.done
	}
}

func (w *world) pool(u string, maxConns int32) *pgxpool.Pool {
	w.t.Helper()
	cfg, err := pgxpool.ParseConfig(u)
	if err != nil {
		w.t.Fatal(err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(p.Close)
	return p
}

func scalar[T any](t *testing.T, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := q.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (w *world) companies() {
	w.t.Helper()
	a := w.pool(w.admin, 2)
	w.companyA = scalar[uuid.UUID](w.t, a, `SELECT id FROM companies WHERE code = 'SPJT'`)
	w.companyB = scalar[uuid.UUID](w.t, a, `SELECT id FROM companies WHERE code = 'SPJE'`)
}

// fingerprint: each public table's row count and row hash, plus the schema's columns, read by
// the administrator (who sees every company).
func (w *world) fingerprint(skip ...string) map[string]string {
	w.t.Helper()
	p := w.pool(w.admin, 2)
	ctx := context.Background()
	rows, err := p.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace s ON s.oid = c.relnamespace
		WHERE s.nspname = 'public' AND c.relkind IN ('r', 'p') ORDER BY 1`)
	if err != nil {
		w.t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]string{}
	for _, tb := range tables {
		skipped := false
		for _, s := range skip {
			skipped = skipped || s == tb
		}
		if skipped {
			continue
		}
		var n int64
		var h *string
		if err := p.QueryRow(ctx, fmt.Sprintf(`SELECT count(*), md5(string_agg(t::text, E'\n' ORDER BY t::text)) FROM public.%q t`, tb)).Scan(&n, &h); err != nil {
			w.t.Fatal(err)
		}
		v := strconv.FormatInt(n, 10)
		if h != nil {
			v += ":" + *h
		}
		out[tb] = v
	}
	out["~columns"] = scalar[string](w.t, p, `SELECT coalesce(md5(string_agg(table_name || '.' || column_name || ':' || data_type, ',' ORDER BY table_name, column_name)), '')
		FROM information_schema.columns WHERE table_schema = 'public'`)
	return out
}

func same(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	for k, v := range a {
		if b[k] != v {
			t.Errorf("%s: %s changed", what, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			t.Errorf("%s: %s appeared", what, k)
		}
	}
}

func sqlState(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

// --- what the runtime login can and cannot do ------------------------------------------------

func (w *world) checkRuntime(t *testing.T) {
	ctx := context.Background()
	rt := w.pool(w.runtime, 1) // one connection: every step below reuses it

	st, err := Inspect(ctx, rt)
	if err != nil {
		t.Fatal(err)
	}
	if st.Owner || len(st.Excess) > 0 || st.Role != w.runtimeRole {
		t.Fatalf("runtime login status %+v, want a least-privilege login named %s", st, w.runtimeRole)
	}

	// Permitted: reads and writes inside its companies.
	var pid0 int
	if err := rt.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid0); err != nil {
		t.Fatal(err)
	}
	var own, other, changed int64
	err = db.InCompanyTx(ctx, rt, uuid.Nil, []uuid.UUID{w.companyA}, nil, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM customers WHERE company_id = $1`, w.companyA).Scan(&own); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM customers WHERE company_id = $1`, w.companyB).Scan(&other); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE customers SET name = name WHERE company_id = $1`, w.companyA)
		changed = tag.RowsAffected()
		return err
	})
	if err != nil {
		t.Fatalf("runtime read and write in its own company: %v", err)
	}
	if own == 0 || changed != own {
		t.Errorf("own company: %d customers read, %d updated", own, changed)
	}
	// Denied: another company's rows are invisible, cannot be changed, and no row can be moved there.
	if other != 0 {
		t.Errorf("runtime saw %d customers of another company", other)
	}
	err = db.InCompanyTx(ctx, rt, uuid.Nil, []uuid.UUID{w.companyA}, nil, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE customers SET name = name WHERE company_id = $1`, w.companyB)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("runtime changed %d customers of another company", tag.RowsAffected())
		}
		_, err = tx.Exec(ctx, `UPDATE customers SET company_id = $1 WHERE id = (SELECT id FROM customers WHERE company_id = $2 LIMIT 1)`, w.companyB, w.companyA)
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("moving a customer to another company: %v, want a row-level security refusal (42501)", err)
	}
	// Plain tables (users, companies, sessions) are read and written directly.
	if n := scalar[int64](t, rt, `SELECT count(*) FROM users`); n == 0 {
		t.Error("runtime read no users")
	}
	if _, err := rt.Exec(ctx, `UPDATE companies SET short_name = short_name WHERE id = $1`, w.companyA); err != nil {
		t.Errorf("runtime update of a company: %v", err)
	}
	if _, err := rt.Exec(ctx, `INSERT INTO audit_log (action, entity) VALUES ('roles.test', 'f10')`); err != nil {
		t.Errorf("runtime append to the audit trail: %v", err)
	}
	// Outside a company transaction the business tables show nothing: no bypass.
	if n := scalar[int64](t, rt, `SELECT count(*) FROM customers`); n != 0 {
		t.Errorf("runtime saw %d customers outside a company transaction", n)
	}

	// Connection reuse: the same connection afterwards carries no company and no role switch.
	var pid int
	var user, setting string
	if err := rt.QueryRow(ctx, `SELECT pg_backend_pid(), current_user, coalesce(current_setting('app.company_ids', true), '')`).Scan(&pid, &user, &setting); err != nil {
		t.Fatal(err)
	}
	if pid != pid0 || user != w.runtimeRole || setting != "" {
		t.Errorf("after company transactions: connection %d (first %d), current_user %q, app.company_ids %q", pid, pid0, user, setting)
	}
	err = db.InCompanyTx(ctx, rt, uuid.Nil, []uuid.UUID{w.companyB}, nil, func(tx pgx.Tx) error {
		var a, b int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE company_id = $1), count(*) FILTER (WHERE company_id = $2) FROM customers`, w.companyA, w.companyB).Scan(&a, &b); err != nil {
			return err
		}
		if a != 0 || b == 0 {
			t.Errorf("reused connection scoped to the second company saw %d of the first and %d of its own", a, b)
		}
		return errors.New("stop") // a failed transaction must not leave its scope behind either
	})
	if err == nil || err.Error() != "stop" {
		t.Fatalf("failed company transaction: %v", err)
	}
	if err := rt.QueryRow(ctx, `SELECT pg_backend_pid(), current_user, coalesce(current_setting('app.company_ids', true), '')`).Scan(&pid, &user, &setting); err != nil {
		t.Fatal(err)
	}
	if pid != pid0 || user != w.runtimeRole || setting != "" {
		t.Errorf("after a failed company transaction: connection %d, current_user %q, app.company_ids %q", pid, user, setting)
	}

	// Never: schema changes, role management, RLS bypass, release records, server files.
	denied := []string{
		`CREATE TABLE f10_probe (i int)`,
		`CREATE SCHEMA f10_probe`,
		`ALTER TABLE customers ADD COLUMN f10_probe int`,
		`ALTER TABLE customers DISABLE ROW LEVEL SECURITY`,
		`DROP POLICY company_isolation ON customers`,
		`DROP TABLE customers`,
		`DROP SCHEMA public CASCADE`,
		`CREATE ROLE f10_probe`,
		`ALTER ROLE ` + pgx.Identifier{w.runtimeRole}.Sanitize() + ` BYPASSRLS`,
		`GRANT erp_app TO ` + pgx.Identifier{w.maintRole}.Sanitize(),
		`SET ROLE ` + pgx.Identifier{w.ownerRole}.Sanitize(),
		`TRUNCATE audit_log`,
		`UPDATE audit_log SET action = action`,
		`DELETE FROM audit_log`,
		`DELETE FROM goose_db_version`,
		`INSERT INTO goose_db_version (version_id, is_applied) VALUES (9999, true)`,
		`UPDATE release_state SET version = version`,
		`SET LOCAL row_security = off; SELECT count(*) FROM customers`,
		`COPY customers TO PROGRAM 'true'`,
		`SELECT pg_read_file('postgresql.conf')`,
	}
	for _, q := range denied {
		tx, err := rt.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, q)
		_ = tx.Rollback(ctx)
		if code := sqlState(err); code != "42501" && code != "0LP01" {
			t.Errorf("runtime ran %q: %v (code %q), want permission denied", q, err, code)
		}
	}
}

// --- tests -------------------------------------------------------------------------------------

func TestRolesFreshDatabase(t *testing.T)    { rolesOn(t, "fresh", false) }
func TestRolesUpgradedDatabase(t *testing.T) { rolesOn(t, "upgraded", true) }

func rolesOn(t *testing.T, name string, upgraded bool) {
	w := roleWorld(t, name, upgraded)
	var beforeRelease map[string]string
	if upgraded {
		beforeRelease = w.fingerprint()
	}
	out := w.release(!upgraded)
	if upgraded && !strings.Contains(out, "safety backup written") {
		t.Fatalf("the release on the upgraded database took no safety backup:\n%s", out)
	}
	w.companies()
	admin := w.pool(w.admin, 2)

	// Everything in schema public belongs to the owner; the runtime and maintenance logins own nothing.
	if n := scalar[int64](t, admin, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND pg_get_userbyid(c.relowner) <> $1`, w.ownerRole); n != 0 {
		t.Errorf("%d objects in public are not owned by the owner login", n)
	}

	// The API serves as the runtime login and says so.
	s := w.serve(nil)
	s.healthy(t)
	if !strings.Contains(s.log(), "runtime login that can read and write rows only") {
		t.Errorf("start-up did not report the runtime login:\n%s", s.log())
	}

	w.checkRuntime(t)

	// The controlled path for an existing administration function: a super admin backs up and
	// restores from the Database Backup screen; the API does it with the maintenance login.
	c := newClient(t, s.base)
	c.login("admin@spj.local")
	pre := "/c/" + w.companyA.String() + "/admin/backups"
	var made struct{ Name string }
	c.json("POST", pre+"/", nil, http.StatusCreated, &made)
	if made.Name == "" {
		t.Fatal("the in-app backup returned no file")
	}
	keep := w.fingerprint("audit_log", "sessions", "release_log", "release_state")
	if _, err := admin.Exec(context.Background(), `UPDATE companies SET legal_name = legal_name || ' (changed after the backup)' WHERE id = $1`, w.companyA); err != nil {
		t.Fatal(err)
	}
	c.json("POST", pre+"/"+made.Name+"/restore", map[string]string{"confirm": "RESTORE"}, http.StatusOK, nil)
	same(t, "in-app restore by the maintenance login", keep, w.fingerprint("audit_log", "sessions", "release_log", "release_state"))
	if n := scalar[int64](t, admin, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND pg_get_userbyid(c.relowner) <> $1`, w.ownerRole); n != 0 {
		t.Errorf("after the restore %d objects in public are not owned by the owner login", n)
	}
	if n := scalar[int64](t, admin, `SELECT count(*) FROM pg_default_acl WHERE defaclrole = $1::regrole
		AND defaclnamespace = 'public'::regnamespace AND defaclobjtype IN ('r', 'S')`, w.ownerRole); n != 2 {
		t.Errorf("after the restore and release the owner has %d default privilege entries for erp_app, want 2", n)
	}
	s.stop()
	// The restored database still serves as the runtime login with no more than row rights.
	s = w.serve(nil)
	s.healthy(t)
	s.stop()
	w.checkRuntime(t)

	// The runtime login cannot take a backup or restore one (no unrestricted restore).
	store := func(u string) *backup.Store {
		st, err := backup.NewStore(w.backupDir, w.pgBin, u)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	before := w.fingerprint()
	if _, err := store(w.runtime).Create(context.Background(), "runtime-"); err == nil {
		t.Error("the runtime login made a full backup")
	}
	if err := store(w.runtime).Restore(context.Background(), made.Name); err == nil {
		t.Error("the runtime login restored a backup")
	}
	same(t, "restore attempted by the runtime login", before, w.fingerprint())

	// Maintenance outside the app: the maintenance login backs up and restores directly.
	f, err := store(w.maintenance).Create(context.Background(), "maint-")
	if err != nil {
		t.Fatalf("maintenance backup: %v", err)
	}
	if err := store(w.maintenance).Restore(context.Background(), f.Name); err != nil {
		t.Fatalf("maintenance restore: %v", err)
	}
	same(t, "maintenance backup and restore", before, w.fingerprint())

	if upgraded {
		// Rollback: the release's safety backup, restored by the maintenance login, gives back the
		// earlier release's database, and the earlier release starts on it.
		entries, _ := os.ReadDir(w.backupDir)
		var safety string
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "before-release-") {
				safety = e.Name()
			}
		}
		if safety == "" {
			t.Fatal("no safety backup in the backup folder")
		}
		if err := store(w.maintenance).Restore(context.Background(), safety); err != nil {
			t.Fatalf("restore the safety backup: %v", err)
		}
		same(t, "rolled back to the safety backup", beforeRelease, w.fingerprint())
		old := w.serveBinary(w.previous, w.owner)
		old.healthy(t)
		old.stop()
		// And forward again: the release, then the runtime login serves as before.
		w.release(false)
		s = w.serve(nil)
		s.healthy(t)
		s.stop()
		w.checkRuntime(t)
	}
}

// A runtime login with more than row rights is refused by start-up and by the release; with its
// rights fixed both go ahead.
func TestRolesOverPrivilegedRuntimeRefused(t *testing.T) {
	w := roleWorld(t, "excess", false)
	w.release(false)
	admin := w.pool(w.admin, 1)
	r := pgx.Identifier{w.runtimeRole}.Sanitize()
	for _, grant := range []struct{ on, off, want string }{
		{`ALTER ROLE ` + r + ` CREATEROLE`, `ALTER ROLE ` + r + ` NOCREATEROLE`, "CREATEROLE"},
		{`ALTER ROLE ` + r + ` BYPASSRLS`, `ALTER ROLE ` + r + ` NOBYPASSRLS`, "BYPASSRLS"},
		{`GRANT CREATE ON SCHEMA public TO ` + r, `REVOKE CREATE ON SCHEMA public FROM ` + r, "schema public"},
		{`GRANT ` + pgx.Identifier{w.ownerRole}.Sanitize() + ` TO ` + r, `REVOKE ` + pgx.Identifier{w.ownerRole}.Sanitize() + ` FROM ` + r, "owner's role"},
		// Ownership is no blanket exception once the logins are separate (R1-5).
		{`ALTER ROLE ` + r + ` SUPERUSER`, `ALTER ROLE ` + r + ` NOSUPERUSER`, "is a superuser"},
		{`ALTER DATABASE ` + w.dbName + ` OWNER TO ` + r, `ALTER DATABASE ` + w.dbName + ` OWNER TO ` + pgx.Identifier{w.ownerRole}.Sanitize(), "owns the database"},
		{`CREATE TABLE public.f10_owned (i int); ALTER TABLE public.f10_owned OWNER TO ` + r, `DROP TABLE public.f10_owned`, "owns objects in schema public"},
	} {
		if _, err := admin.Exec(context.Background(), grant.on); err != nil {
			t.Fatal(err)
		}
		logs := scalar[int64](t, admin, `SELECT count(*) FROM release_log`)
		out := w.serve(nil).refused(t)
		if !strings.Contains(out, "has rights it must not have") || !strings.Contains(out, grant.want) {
			t.Errorf("start with %q: not refused with the reason:\n%s", grant.on, out)
		}
		if out, err := w.run(w.api, map[string]string{"MIGRATION_DATABASE_URL": w.owner, "DATABASE_URL": w.runtime}, "-release"); err == nil ||
			!strings.Contains(out, grant.want) {
			t.Errorf("release with %q: %v\n%s", grant.on, err, out)
		}
		if got := scalar[int64](t, admin, `SELECT count(*) FROM release_log`); got != logs {
			t.Errorf("release with %q ran before refusing (%d log rows, %d before)", grant.on, got, logs)
		}
		if _, err := admin.Exec(context.Background(), grant.off); err != nil {
			t.Fatal(err)
		}
	}
	s := w.serve(nil)
	s.healthy(t)
}

// On an older database, a runtime login with the owner's rights stops the release before the
// safety backup, the grants and the migrations: the schema is left as it was (R1-5).
func TestRolesExcessRefusedBeforeMigrations(t *testing.T) {
	w := roleWorld(t, "excess_old", true)
	admin := w.pool(w.admin, 1)
	r := pgx.Identifier{w.runtimeRole}.Sanitize()
	if _, err := admin.Exec(context.Background(), `ALTER ROLE `+r+` SUPERUSER`); err != nil {
		t.Fatal(err)
	}
	before := w.fingerprint()
	out, err := w.run(w.api, map[string]string{"MIGRATION_DATABASE_URL": w.owner, "DATABASE_URL": w.runtime}, "-release")
	if err == nil || !strings.Contains(out, "is a superuser") {
		t.Errorf("release with a superuser runtime login: %v\n%s", err, out)
	}
	same(t, "refused release", before, w.fingerprint())
	if entries, _ := os.ReadDir(w.backupDir); len(entries) != 0 {
		t.Errorf("the refused release took a safety backup")
	}
	if _, err := admin.Exec(context.Background(), `ALTER ROLE `+r+` NOSUPERUSER`); err != nil {
		t.Fatal(err)
	}
	w.release(false)
	s := w.serve(nil)
	s.healthy(t)
}

// A backup made before the logins were separated (schema 36, no rights for the runtime login),
// restored from the Database Backup screen of an API serving with only the runtime and
// maintenance connections (docs/DATABASE_ROLES.md): the release after the restore grants the
// runtime login again, without the owner's connection, and the API serves as before (R1-5).
func TestRolesPreSplitBackupRestoredInApp(t *testing.T) {
	w := roleWorld(t, "presplit", true)
	ctx := context.Background()
	old, err := backup.NewStore(w.backupDir, w.pgBin, w.admin)
	if err != nil {
		t.Fatal(err)
	}
	pre, err := old.Create(ctx, "pre-split-")
	if err != nil {
		t.Fatal(err)
	}
	admin := w.pool(w.admin, 2)
	if n := scalar[int64](t, admin, `SELECT count(*) FROM information_schema.role_table_grants WHERE grantee = $1`, w.runtimeRole); n != 0 {
		t.Fatalf("the earlier release's database already grants the runtime login %d rights", n)
	}
	w.release(false)
	w.companies()
	s := w.serve(nil) // DATABASE_URL and MAINTENANCE_DATABASE_URL only, as the documentation says
	s.healthy(t)
	c := newClient(t, s.base)
	c.login("admin@spj.local")
	c.json("POST", "/c/"+w.companyA.String()+"/admin/backups/"+pre.Name+"/restore", map[string]string{"confirm": "RESTORE"}, http.StatusOK, nil)
	// The release after the restore grants the runtime login its own rights again and checks it
	// holds no more; without that it would work only through its membership of erp_app.
	if n := scalar[int64](t, admin, `SELECT count(*) FROM information_schema.role_table_grants WHERE grantee = $1 AND table_name = 'customers'`, w.runtimeRole); n == 0 {
		t.Error("the release after restoring the pre-split backup did not grant the runtime login")
	}
	if !strings.Contains(s.log(), "after an in-app restore") && scalar[int64](t, admin, `SELECT count(*) FROM release_log WHERE note LIKE 'after an in-app restore%'`) == 0 {
		t.Error("no release ran after the restore")
	}
	if got, want := scalar[int64](t, admin, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`), scalar[int64](t, admin, `SELECT schema_version FROM release_state`); got != want {
		t.Errorf("after the restore: schema %d, release record for %d", got, want)
	}
	deadline := time.Now().Add(30 * time.Second)
	code := 0
	for time.Now().Before(deadline) {
		if resp, err := http.Get(s.base + "/health/ready"); err == nil {
			code = resp.StatusCode
			resp.Body.Close()
			if code == http.StatusOK {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if code != http.StatusOK {
		t.Fatalf("readiness after restoring the pre-split backup: %d\n%s", code, s.log())
	}
	c = newClient(t, s.base)
	c.login("admin@spj.local")
	if n := scalar[int64](t, admin, `SELECT count(*) FROM audit_log WHERE action = 'backup.restored' AND entity_id = $1`, pre.Name); n == 0 {
		t.Error("the restore of the pre-split backup is not in the audit trail")
	}
	w.checkRuntime(t)
	s.stop()
	if strings.Contains(s.log(), w.ownerRole+":") {
		t.Error("the serving API's log shows the owner's credentials")
	}
}

// Without MIGRATION_DATABASE_URL one login does everything, as before F10: it still starts and
// says which login it serves with.
func TestRolesSingleLoginStillWorks(t *testing.T) {
	w := roleWorld(t, "single", false)
	w.mustRun(w.api, map[string]string{"DATABASE_URL": w.owner}, "-release")
	s := w.serve(map[string]string{"DATABASE_URL": w.owner, "MAINTENANCE_DATABASE_URL": ""})
	s.healthy(t)
	if !strings.Contains(s.log(), "schema owner's login") {
		t.Errorf("start-up with the owner's login did not say so:\n%s", s.log())
	}
}

func (w *world) serveBinary(bin, dbURL string) *server {
	w.t.Helper()
	port := freePort(w.t)
	s := &server{done: make(chan struct{}), base: fmt.Sprintf("http://127.0.0.1:%d/api/v1", port)}
	s.cmd = exec.Command(bin, "-env", os.DevNull)
	s.cmd.Env = w.env(port, map[string]string{"DATABASE_URL": dbURL})
	s.cmd.Stdout, s.cmd.Stderr = s, s
	if err := s.cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	go func() { _ = s.cmd.Wait(); close(s.done) }()
	w.t.Cleanup(s.stop)
	return s
}

// --- a small HTTP client -----------------------------------------------------------------------

type client struct {
	t    *testing.T
	base string
	h    *http.Client
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: base, h: &http.Client{Jar: jar, Timeout: 5 * time.Minute}}
}

func (c *client) json(method, path string, body any, want int, into any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		c.t.Fatalf("%s %s: %d %s, want %d", method, path, resp.StatusCode, b, want)
	}
	if into != nil {
		if err := json.Unmarshal(b, into); err != nil {
			c.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

func (c *client) login(email string) {
	c.t.Helper()
	c.json("POST", "/auth/login", map[string]string{"email": email, "password": demoPassword}, http.StatusOK, nil)
}

// One split-mode rule for serving and the release (R2-2, F10). Once MIGRATION_DATABASE_URL or
// MAINTENANCE_DATABASE_URL differs from DATABASE_URL the logins are separate, and the release
// refuses, before its safety backup, grants, migrations or log row, to run as the runtime login,
// as a login that neither owns the database nor is a superuser, or with no runtime login at all.
// Run through the real CLI on a fresh database and on one made by the earlier release.
func TestRolesSplitModeReleaseIdentity(t *testing.T) {
	for _, upgraded := range []bool{false, true} {
		name := "split_fresh"
		if upgraded {
			name = "split_old"
		}
		t.Run(name, func(t *testing.T) {
			w := roleWorld(t, name, upgraded)
			// A login with no rights of its own: the maintenance login without the owner's role.
			mu, _ := url.Parse(w.maintenance)
			q := mu.Query()
			q.Del("options")
			mu.RawQuery = q.Encode()
			plainMaint := mu.String()
			for _, c := range []struct {
				name string
				vars map[string]string
				want string
			}{
				{"owner as DATABASE_URL with a maintenance connection and no MIGRATION_DATABASE_URL",
					map[string]string{"DATABASE_URL": w.owner, "MAINTENANCE_DATABASE_URL": w.maintenance}, "runtime login"},
				{"runtime as DATABASE_URL with a maintenance connection and no MIGRATION_DATABASE_URL",
					map[string]string{"DATABASE_URL": w.runtime, "MAINTENANCE_DATABASE_URL": w.maintenance}, "runtime login"},
				{"a release login that does not own the database",
					map[string]string{"DATABASE_URL": w.runtime, "MIGRATION_DATABASE_URL": plainMaint, "MAINTENANCE_DATABASE_URL": w.maintenance}, "owns the database"},
				{"no valid runtime login",
					map[string]string{"DATABASE_URL": "not a connection string", "MIGRATION_DATABASE_URL": w.owner, "MAINTENANCE_DATABASE_URL": w.maintenance}, "DATABASE_URL"},
			} {
				before := w.fingerprint()
				out, err := w.run(w.api, c.vars, "-release")
				if err == nil || !strings.Contains(out, c.want) {
					t.Errorf("%s: release not refused with %q: %v\n%s", c.name, c.want, err, out)
				}
				same(t, c.name, before, w.fingerprint())
				if entries, _ := os.ReadDir(w.backupDir); len(entries) != 0 {
					t.Errorf("%s: the refused release took a safety backup", c.name)
					for _, e := range entries {
						_ = os.Remove(filepath.Join(w.backupDir, e.Name()))
					}
				}
			}
			// The documented paths still work: the release as the owner, serving with the runtime
			// login and the maintenance connection, and one login for everything.
			w.release(!upgraded)
			w.companies()
			s := w.serve(nil)
			s.healthy(t)
			s.stop()
			w.checkRuntime(t)
		})
	}
}
