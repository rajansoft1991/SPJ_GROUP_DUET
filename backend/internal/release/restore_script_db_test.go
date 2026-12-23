package release

// F08 correction round 1: deploy/restore.sh, the supported manual restore, run as written. A stand-in
// for "docker compose" (a small script first on PATH) sends each command the script gives to the
// database container to this test's disposable server instead, and "docker compose run --rm api" to
// the build under test, so the script's own sequence is what is tested. Synthetic data only.

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const fakeDocker = `#!/usr/bin/env bash
# Stand-in for "docker" in TestRestoreScript and TestRollbackScript; see restore_script_db_test.go.
# It is not Docker: commands for the database container run against the test's disposable server,
# "run api" and "up api" run the build chosen by the test, and image labels come from FAKE_IMAGE_COMMIT.
echo "$*" >> "$FAKE_LOG"
if [ "$1" = image ]; then
  [ "$2" = inspect ] || exit 2
  printf '%s\n' "${FAKE_IMAGE_COMMIT:-}"
  exit 0
fi
[ "$1" = compose ] || exit 2
shift
sub=$1; shift
has_api() { case " $* " in *" api "*) return 0 ;; esac; return 1; }
has_web() { case " $* " in *" web "*) return 0 ;; esac; return 1; }
api_pid() { [ -s "$FAKE_SANDBOX/api.pid" ] && cat "$FAKE_SANDBOX/api.pid"; }
web_up() { [ -f "$FAKE_SANDBOX/web.up" ]; }
case "$sub" in
  up)
    # FAKE_UP_FAIL=N: "up api" itself exits N; with FAKE_UP_PARTIAL the API has started first.
    # FAKE_DB_DOWN: the database container stops answering once "up api" has run.
    # FAKE_LOSE_FALLBACK: the database set aside by the swap is renamed away once "up api" has run.
    if has_api "$@" && [ -n "${FAKE_UP_FAIL:-}" ] && [ -z "${FAKE_UP_PARTIAL:-}" ]; then
      echo "stand-in: api could not be created" >&2
      exit "$FAKE_UP_FAIL"
    fi
    if has_web "$@"; then mkdir -p "$FAKE_SANDBOX"; : > "$FAKE_SANDBOX/web.up"; fi
    if has_api "$@" && { [ -n "${FAKE_SERVE:-}" ] || [ -n "${FAKE_UP_PARTIAL:-}" ]; }; then
      pid=$(api_pid || true)
      if [ -z "$pid" ] || ! kill -0 "$pid" 2>/dev/null; then
        mkdir -p "$FAKE_SANDBOX"
        "$FAKE_API_WRAPPER" serve >>"$FAKE_SANDBOX/api.log" 2>&1 &
        echo $! > "$FAKE_SANDBOX/api.pid"
      fi
    fi
    if has_api "$@"; then
      [ -n "${FAKE_DB_DOWN:-}" ] && { mkdir -p "$FAKE_SANDBOX"; : > "$FAKE_SANDBOX/db.down"; }
      if [ -n "${FAKE_LOSE_FALLBACK:-}" ]; then
        export PGHOST="$FAKE_PGHOST" PGPORT="$FAKE_PGPORT" PGUSER="$FAKE_PGUSER" PGPASSWORD="$FAKE_PGPASSWORD"
        for d in $(psql -X -d postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE '${FAKE_DB}\\_before\\_restore\\_%'"); do
          psql -X -q -d postgres -c "ALTER DATABASE \"$d\" RENAME TO \"${FAKE_DB}_elsewhere\""
        done
      fi
      if [ -n "${FAKE_UP_FAIL:-}" ]; then
        echo "stand-in: api started but compose reported an error" >&2
        exit "$FAKE_UP_FAIL"
      fi
    fi
    exit 0 ;;
  ps)
    # Lists the running stand-in API, as "ps --status running -q api" lists its container.
    [ -n "${FAKE_PS_FAIL:-}" ] && exit 1
    pid=$(api_pid || true)
    if has_api "$@" && [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then echo "fake-api-$pid"; fi
    if has_web "$@" && web_up; then echo "fake-web"; fi
    exit 0 ;;
  stop)
    # FAKE_STOP_FAIL: "stop api" (alone) fails and the API keeps running.
    if [ -n "${FAKE_STOP_FAIL:-}" ] && [ "$*" = api ]; then
      echo "stand-in: api could not be stopped" >&2
      exit 1
    fi
    if has_web "$@" || [ $# -eq 0 ]; then rm -f "$FAKE_SANDBOX/web.up"; fi
    if has_api "$@" || [ $# -eq 0 ]; then
      pid=$(api_pid || true)
      if [ -n "$pid" ]; then
        kill "$pid" 2>/dev/null || true
        for _ in $(seq 100); do kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
        rm -f "$FAKE_SANDBOX/api.pid"
      fi
    fi
    exit 0 ;;
  cp)
    src=$1; dst=${2#db:}
    mkdir -p "$FAKE_SANDBOX$(dirname "$dst")" && cp "$src" "$FAKE_SANDBOX$dst" ;;
  exec)
    envs=()
    while [ "$1" = -T ] || [ "$1" = -e ]; do
      if [ "$1" = -e ]; then
        k=${2%%=*}; v=${2#*=}
        [ "$v" = spj ] && v=$FAKE_DB
        [ "$k" = PGUSER ] || envs+=("$k=$v")
        shift 2
      else shift; fi
    done
    if [ "$1" = api ]; then
      pid=$(api_pid || true)
      [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null || exit 1
      exec curl -fsS "http://127.0.0.1:$FAKE_API_PORT/api/v1/health"
    fi
    if [ "$1" = web ]; then
      web_up || exit 1
      exit 0
    fi
    [ "$1" = db ] || exit 2
    shift
    if [ -f "$FAKE_SANDBOX/db.down" ]; then
      echo "stand-in: service db is not running" >&2
      exit 1
    fi
    # FAKE_VERSION_FAIL=N: the schema check of the live database after the swap exits N.
    if [ -n "${FAKE_VERSION_FAIL:-}" ] && [ "$*" = "sh /tmp/spj-restore-db.sh version spj" ]; then
      echo "stand-in: exec failed" >&2
      exit "$FAKE_VERSION_FAIL"
    fi
    args=()
    while [ $# -gt 0 ]; do
      a=$1; shift
      case "$a" in
        -U) shift; continue ;;
        spj) a=$FAKE_DB ;;
        /tmp/spj-*) a=$FAKE_SANDBOX$a ;;
      esac
      args+=("$a")
    done
    exec env "${envs[@]}" PGHOST="$FAKE_PGHOST" PGPORT="$FAKE_PGPORT" PGUSER="$FAKE_PGUSER" PGPASSWORD="$FAKE_PGPASSWORD" "${args[@]}" ;;
  run)
    pre=()
    while :; do
      case "$1" in
        --rm|--no-deps|-T) shift ;;
        --entrypoint) pre=(--entrypoint "$2"); shift 2 ;;
        *) break ;;
      esac
    done
    [ "$1" = api ] || exit 2
    shift
    exec "$FAKE_API_WRAPPER" "${pre[@]}" "$@" ;;
  *) exit 2 ;;
esac
`

type restoreRig struct {
	e        relEnv
	dbName   string
	url      string
	dir      string
	log      string
	deploy   string
	baseEnv  []string
	adminURL *url.URL
	port     int
	extra    []string // more environment for the scripts, set per subtest
}

func newRestoreRig(t *testing.T, e relEnv) *restoreRig { return newRestoreRigWith(t, e, e.api) }

// newRestoreRigWith makes the rig with apiBin as the image's API: the build "docker compose run api"
// and "docker compose up api" run.
func newRestoreRigWith(t *testing.T, e relEnv, apiBin string) *restoreRig {
	t.Helper()
	if e.pgBin == "" {
		t.Fatal("SPJ_PG_BIN is needed for pg_dump, pg_restore and psql")
	}
	r := &restoreRig{e: e, dir: t.TempDir()}
	r.url = e.createDB(t, "rs")
	u, err := url.Parse(r.url)
	if err != nil {
		t.Fatal(err)
	}
	r.adminURL = u
	r.dbName = strings.TrimPrefix(u.Path, "/")
	t.Cleanup(func() { r.dropDerived() })
	r.deploy, err = filepath.Abs("../../../deploy")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(r.dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(r.dir, "backups")
	_ = os.MkdirAll(backupDir, 0o755)
	// The image's entrypoint is "api"; a run with --entrypoint gets a PATH where "api" is the build.
	apiDir := filepath.Join(r.dir, "image")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiDir, "api"), []byte("#!/bin/sh\nexec "+shellQuote(apiBin)+" -env /dev/null \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.port = freePort(t)
	var envs strings.Builder
	for _, kv := range e.env(r.url, backupDir, r.port, false) {
		if strings.HasPrefix(kv, "PATH=") {
			kv = "PATH=" + apiDir + ":" + e.pgBin + ":/usr/bin:/bin"
		}
		envs.WriteString(" " + shellQuote(kv))
	}
	wrapper := "#!/usr/bin/env bash\n" +
		"mode=run; [ \"$1\" = serve ] && { mode=serve; shift; }\n" +
		"[ \"${FAKE_API_FAIL:-}\" = \"$mode\" ] && { echo \"stand-in failure of the API ($mode)\" >&2; exit 1; }\n" +
		"if [ \"$1\" = --entrypoint ]; then ep=$2; shift 2; exec env -i" + envs.String() + " \"$ep\" \"$@\"; fi\n" +
		"exec env -i" + envs.String() + " api \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "api-wrapper"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	host := u.Hostname()
	if h := u.Query().Get("host"); h != "" {
		host = h
	}
	r.log = filepath.Join(r.dir, "docker.log")
	r.baseEnv = []string{
		"PATH=" + bin + ":" + e.pgBin + ":" + os.Getenv("PATH"), "HOME=" + r.dir, "TZ=UTC",
		"FAKE_LOG=" + r.log, "FAKE_SANDBOX=" + filepath.Join(r.dir, "container"), "FAKE_DB=" + r.dbName,
		"FAKE_PGHOST=" + host, "FAKE_PGPORT=" + u.Port(), "FAKE_PGUSER=" + u.User.Username(), "FAKE_PGPASSWORD=" + pw,
		"FAKE_API_WRAPPER=" + filepath.Join(bin, "api-wrapper"), "FAKE_API_PORT=" + strconv.Itoa(r.port),
		"FAKE_SERVE=1", "SPJ_RESTORE_WAIT=8",
	}
	t.Cleanup(func() { r.stopAPI() })
	return r
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// restore runs deploy/restore.sh with the file, answering RESTORE, and returns its output and error.
func (r *restoreRig) restore(t *testing.T, file string) (string, error) {
	t.Helper()
	_ = os.Remove(r.log)
	cmd := exec.Command("sh", "./restore.sh", file)
	cmd.Dir = r.deploy
	cmd.Env = append(append([]string{}, r.baseEnv...), r.extra...)
	cmd.Stdin = strings.NewReader("RESTORE\n")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// stopAPI stops a server the stand-in started for "docker compose up api".
func (r *restoreRig) stopAPI() {
	pidFile := filepath.Join(r.dir, "container", "api.pid")
	b, err := os.ReadFile(pidFile)
	if err != nil {
		return
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
	_ = os.Remove(pidFile)
}

// apiRunning reports whether a server started by the stand-in is still running.
func (r *restoreRig) apiRunning() bool {
	b, err := os.ReadFile(filepath.Join(r.dir, "container", "api.pid"))
	if err != nil {
		return false
	}
	return exec.Command("kill", "-0", strings.TrimSpace(string(b))).Run() == nil
}

// dropTarget removes the target database, for a restore onto a server with none.
func (r *restoreRig) dropTarget(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, r.e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	if _, err := c.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %q WITH (FORCE)", r.dbName)); err != nil {
		t.Fatal(err)
	}
}

func (r *restoreRig) dockerLog(t *testing.T) string {
	b, _ := os.ReadFile(r.log)
	return string(b)
}

// derived lists the databases the script made beside the target (staging, fallback, failed).
func (r *restoreRig) derived(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, r.e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	rows, err := c.Query(ctx, `SELECT datname FROM pg_database WHERE datname LIKE $1 || '\_%' ORDER BY 1`, r.dbName)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func (r *restoreRig) dropDerived() {
	ctx := context.Background()
	c, err := pgx.Connect(ctx, r.e.admin)
	if err != nil {
		return
	}
	defer c.Close(ctx)
	rows, err := c.Query(ctx, `SELECT datname FROM pg_database WHERE datname LIKE $1 || '\_%'`, r.dbName)
	if err != nil {
		return
	}
	names, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, n := range names {
		_, _ = c.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %q WITH (FORCE)", n))
	}
}

func (r *restoreRig) urlOf(name string) string {
	return strings.Replace(r.url, "/"+r.dbName, "/"+name, 1)
}

// dump writes a custom-format backup of a database, as the API and deploy/backup.sh make.
func (r *restoreRig) dump(t *testing.T, dbURL, name string) string {
	t.Helper()
	file := filepath.Join(r.dir, name+".dump")
	out, err := exec.Command(filepath.Join(r.e.pgBin, "pg_dump"), "-Fc", "--no-owner", "-f", file, "--dbname="+dbURL).CombinedOutput()
	if err != nil {
		t.Fatalf("pg_dump: %v\n%s", err, out)
	}
	return file
}

func TestRestoreScript(t *testing.T) {
	e := setupEnv(t)
	r := newRestoreRig(t, e)
	// The database the server runs today: this build, with demo data.
	e.mustRun(t, e.api, r.url, t.TempDir(), true, "-release")
	p := pool(t, r.url)
	keep := fingerprint(t, p)

	// A backup made by the earlier release, carrying a marker the target does not have.
	src := e.prior(t, "rssrc")
	sp := pool(t, src)
	if _, err := sp.Exec(context.Background(), `CREATE TABLE restore_marker (note text); INSERT INTO restore_marker VALUES ('from the backup')`); err != nil {
		t.Fatal(err)
	}
	good := r.dump(t, src, "good")
	sp.Close()

	t.Run("a file that is not a backup changes nothing", func(t *testing.T) {
		bad := filepath.Join(r.dir, "bad.dump")
		if err := os.WriteFile(bad, []byte("this is not a backup\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := r.restore(t, bad)
		if err == nil {
			t.Fatalf("restore of a non-backup succeeded:\n%s", out)
		}
		sameFingerprint(t, "after a refused file", keep, fingerprint(t, p))
		if d := r.derived(t); len(d) != 0 {
			t.Errorf("databases left behind: %v", d)
		}
		if !strings.Contains(r.dockerLog(t), "up -d api web") {
			t.Errorf("the API and web were not started again:\n%s", r.dockerLog(t))
		}
	})

	t.Run("a backup restored while something holds the database changes nothing", func(t *testing.T) {
		conn, err := p.Acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.restore(t, good)
		conn.Release()
		if err == nil {
			t.Fatalf("restore went ahead while the database was in use:\n%s", out)
		}
		sameFingerprint(t, "after a refused restore", keep, fingerprint(t, p))
		if d := r.derived(t); len(d) != 0 {
			t.Errorf("databases left behind: %v", d)
		}
	})

	t.Run("a backup whose release fails puts the database back", func(t *testing.T) {
		blocked := e.prior(t, "rsblocked")
		bp := pool(t, blocked)
		// Something in the way of migration 39, as in TestReleaseFailedUpgradeAndRollback.
		if _, err := bp.Exec(context.Background(), `CREATE TABLE units_of_measure (note text)`); err != nil {
			t.Fatal(err)
		}
		file := r.dump(t, blocked, "blocked")
		bp.Close()
		p.Reset()
		out, err := r.restore(t, file)
		if err == nil {
			t.Fatalf("restore with a failing release reported success:\n%s", out)
		}
		sameFingerprint(t, "after a failed release", keep, fingerprint(t, p))
		var failed int
		for _, d := range r.derived(t) {
			if strings.Contains(d, "_failed_restore_") {
				failed++
			}
		}
		if failed != 1 {
			t.Errorf("want the failed restore kept for inspection once, got %v", r.derived(t))
		}
		r.dropDerived()
	})

	t.Run("an earlier version's image is refused before anything changes", func(t *testing.T) {
		if e.base == "" {
			t.Fatal("SPJ_RELEASE_BASE_API (the build of b0bbb38) is needed")
		}
		old := newRestoreRigWith(t, e, e.base)
		e.mustRun(t, e.api, old.url, t.TempDir(), true, "-release")
		op := pool(t, old.url)
		before := fingerprint(t, op)
		op.Reset()
		out, err := old.restore(t, good)
		if err == nil {
			t.Fatalf("restore with the earlier image reported success:\n%s", out)
		}
		if !strings.Contains(out, "rollback.sh") {
			t.Errorf("the refusal does not point to rollback.sh:\n%s", out)
		}
		if l := old.dockerLog(t); strings.Contains(l, "stop") || strings.Contains(l, "-release") {
			t.Errorf("the script went on with the earlier image:\n%s", l)
		}
		sameFingerprint(t, "after a refused image", before, fingerprint(t, op))
		if d := old.derived(t); len(d) != 0 {
			t.Errorf("databases left behind: %v", d)
		}
	})

	t.Run("a failed release with no earlier database keeps the services stopped", func(t *testing.T) {
		none := newRestoreRig(t, e)
		none.dropTarget(t)
		blocked := e.prior(t, "rsnone")
		bp := pool(t, blocked)
		if _, err := bp.Exec(context.Background(), `CREATE TABLE units_of_measure (note text)`); err != nil {
			t.Fatal(err)
		}
		file := none.dump(t, blocked, "none")
		bp.Close()
		out, err := none.restore(t, file)
		if err == nil {
			t.Fatalf("restore with a failing release reported success:\n%s", out)
		}
		log := none.dockerLog(t)
		if i := strings.Index(log, "run --rm api -release"); i < 0 || strings.Contains(log[i:], "up -d api") {
			t.Errorf("the services were started after the failed release:\n%s", log)
		}
		if !strings.Contains(out, "no earlier database") || strings.Contains(out, "put back as it was") {
			t.Errorf("the script does not say that there was nothing to put back:\n%s", out)
		}
		// The restored database carries the unfinished-restore record, so this version's API will
		// not start on it until a release has finished (R2-3).
		np := pool(t, none.url)
		if n := scalar[int64](t, np, `SELECT count(*) FROM restore_pending`); n != 1 {
			t.Errorf("unfinished-restore records in the restored database: %d, want 1", n)
		}
		np.Close()
	})

	t.Run("a good backup is restored, released and the old database kept", func(t *testing.T) {
		p.Reset()
		out, err := r.restore(t, good)
		if err != nil {
			t.Fatalf("restore: %v\n%s", err, out)
		}
		p.Reset()
		if got := scalar[string](t, p, `SELECT note FROM restore_marker`); got != "from the backup" {
			t.Errorf("marker after the restore: %q", got)
		}
		if got := schemaMax(t, p); got != buildTarget(t) {
			t.Errorf("schema after the restore: %d, want %d", got, buildTarget(t))
		}
		if n := scalar[int64](t, p, `SELECT count(*) FROM restore_pending`); n != 0 {
			t.Errorf("unfinished-restore records left after the release: %d", n)
		}
		var fallback string
		for _, d := range r.derived(t) {
			if strings.Contains(d, "_before_restore_") {
				fallback = d
			}
		}
		if fallback == "" {
			t.Fatalf("the database as it was before is not kept: %v", r.derived(t))
		}
		if !strings.Contains(out, fallback) {
			t.Errorf("the script does not name the kept database %s:\n%s", fallback, out)
		}
		fp := pool(t, r.urlOf(fallback))
		sameFingerprint(t, "the kept database", keep, fingerprint(t, fp))
		fp.Close()
		s := e.start(t, e.api, r.url, t.TempDir())
		s.healthy(t)
		s.stop()
	})
}
