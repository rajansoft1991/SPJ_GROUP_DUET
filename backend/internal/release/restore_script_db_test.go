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
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const fakeDocker = `#!/usr/bin/env bash
# Stand-in for "docker compose" in TestRestoreScript; see restore_script_db_test.go.
echo "$*" >> "$FAKE_LOG"
[ "$1" = compose ] || exit 2
shift
sub=$1; shift
case "$sub" in
  up|stop) exit 0 ;;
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
    [ "$1" = db ] || exit 2
    shift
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
    while [ "$1" = --rm ]; do shift; done
    [ "$1" = api ] || exit 2
    shift
    exec "$FAKE_API_WRAPPER" "$@" ;;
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
}

func newRestoreRig(t *testing.T, e relEnv) *restoreRig {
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
	var wrapper strings.Builder
	wrapper.WriteString("#!/usr/bin/env bash\nexec env -i")
	for _, kv := range e.env(r.url, backupDir, freePort(t), false) {
		wrapper.WriteString(" " + shellQuote(kv))
	}
	wrapper.WriteString(" " + shellQuote(e.api) + " -env /dev/null \"$@\"\n")
	if err := os.WriteFile(filepath.Join(bin, "api-wrapper"), []byte(wrapper.String()), 0o755); err != nil {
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
		"FAKE_API_WRAPPER=" + filepath.Join(bin, "api-wrapper"),
	}
	return r
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// restore runs deploy/restore.sh with the file, answering RESTORE, and returns its output and error.
func (r *restoreRig) restore(t *testing.T, file string) (string, error) {
	t.Helper()
	_ = os.Remove(r.log)
	cmd := exec.Command("sh", "./restore.sh", file)
	cmd.Dir = r.deploy
	cmd.Env = r.baseEnv
	cmd.Stdin = strings.NewReader("RESTORE\n")
	out, err := cmd.CombinedOutput()
	return string(out), err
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
