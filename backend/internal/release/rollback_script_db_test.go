package release

// F08/F09 correction round 2: deploy/rollback.sh, the supported way back to the release before B02
// (the main commit B02 started from, b0bbb38, PR #40). The real build of that commit
// (SPJ_RELEASE_BASE_API) is the "image": the stand-in for docker (restore_script_db_test.go) runs it
// for "docker compose run api" and serves it for "docker compose up api". It is a stand-in, not
// Docker; the script's own sequence, the database steps and the earlier build are real. Synthetic
// data only.

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// baseCommit is the main commit B02 started from (PR #40); its migrations end at 40.
const baseCommit = "b0bbb3862084b7b5503113d5cbd46477f47ca247"

// rollback runs deploy/rollback.sh with the file and commit, answering ROLLBACK.
func (r *restoreRig) rollback(t *testing.T, file, ref string) (string, error) {
	t.Helper()
	r.clearLog()
	cmd := exec.Command("sh", "./rollback.sh", file, ref)
	cmd.Dir = r.deploy
	cmd.Env = append(append([]string{}, r.baseEnv...), r.extra...)
	cmd.Stdin = strings.NewReader("ROLLBACK\n")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *restoreRig) clearLog() { _ = os.Remove(r.log) }

func (r *restoreRig) health(t *testing.T) int {
	t.Helper()
	resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(r.port) + "/api/v1/health")
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestRollbackScript(t *testing.T) {
	e := setupEnv(t)
	if e.base == "" {
		t.Fatal("SPJ_RELEASE_BASE_API (the build of " + baseCommit[:7] + ", PR #40) is needed")
	}
	if e.pgBin == "" {
		t.Fatal("SPJ_PG_BIN is needed")
	}
	r := newRestoreRigWith(t, e, e.base)
	ok := "FAKE_IMAGE_COMMIT=" + baseCommit
	var p *pgxpool.Pool
	rollback := func(t *testing.T, file string) (string, error) {
		t.Helper()
		p.Reset() // the test's own connections would hold the database like a running API
		return r.rollback(t, file, baseCommit)
	}

	// The server before B02: the earlier release's schema (40) and demo data, made by its own build.
	e.mustRun(t, e.base, r.url, t.TempDir(), true, "-migrate-only")
	p = pool(t, r.url)
	if got := schemaMax(t, p); got != 40 {
		t.Fatalf("the earlier release made schema %d, want 40", got)
	}
	keepBase := fingerprint(t, p, "sessions")
	// This version's release: safety backup, then the B02 migrations. Then the new version is used.
	dir := t.TempDir()
	e.mustRun(t, e.api, r.url, dir, false, "-release")
	b := backups(t, dir)
	if len(b) != 1 {
		t.Fatalf("safety backups: %v", b)
	}
	safety := filepath.Join(dir, b[0])
	if _, err := p.Exec(context.Background(), `CREATE TABLE used_after_upgrade (note text); INSERT INTO used_after_upgrade VALUES ('new version')`); err != nil {
		t.Fatal(err)
	}
	keepUp := fingerprint(t, p, "sessions")
	upgraded := r.dump(t, r.url, "upgraded")

	unchanged := func(t *testing.T, what string) {
		t.Helper()
		p.Reset()
		sameFingerprint(t, what, keepUp, fingerprint(t, p, "sessions"))
		if got := schemaMax(t, p); got != buildTarget(t) {
			t.Errorf("%s: schema %d, want %d", what, got, buildTarget(t))
		}
	}
	noWriters := func(t *testing.T, what string) {
		t.Helper()
		l := r.dockerLog(t)
		if strings.Contains(l, "up -d api") || strings.Contains(l, "up -d web") {
			t.Errorf("%s: writers were started:\n%s", what, l)
		}
		if strings.Contains(l, " -release") {
			t.Errorf("%s: a release (forward migration) was run:\n%s", what, l)
		}
		if r.apiRunning() {
			t.Errorf("%s: the API is running", what)
		}
	}

	t.Run("an image not built from the commit changes nothing", func(t *testing.T) {
		r.extra = []string{"FAKE_IMAGE_COMMIT=0000000000000000000000000000000000000000"}
		out, err := rollback(t, safety)
		if err == nil {
			t.Fatalf("rollback with the wrong image reported success:\n%s", out)
		}
		if l := r.dockerLog(t); strings.Contains(l, "stop") || strings.Contains(l, "cp ") {
			t.Errorf("the script went on with the wrong image:\n%s", l)
		}
		unchanged(t, "after a refused image")
		noWriters(t, "after a refused image")
	})

	t.Run("a backup of another schema changes nothing", func(t *testing.T) {
		r.extra = []string{ok}
		out, err := rollback(t, upgraded)
		if err == nil {
			t.Fatalf("rollback with a schema %d backup reported success:\n%s", buildTarget(t), out)
		}
		if !strings.Contains(out, "schema") {
			t.Errorf("the refusal does not name the schema:\n%s", out)
		}
		unchanged(t, "after a backup of another schema")
		noWriters(t, "after a backup of another schema")
		if d := r.derived(t); len(d) != 0 {
			t.Errorf("databases left behind: %v", d)
		}
	})

	t.Run("the earlier build failing on the restored copy changes nothing", func(t *testing.T) {
		r.extra = []string{ok, "FAKE_API_FAIL=run"}
		out, err := rollback(t, safety)
		if err == nil {
			t.Fatalf("rollback with a failing check reported success:\n%s", out)
		}
		unchanged(t, "after a failed check")
		noWriters(t, "after a failed check")
		if d := r.derived(t); len(d) != 0 {
			t.Errorf("databases left behind: %v", d)
		}
	})

	t.Run("the earlier build not serving puts the database back and keeps writers out", func(t *testing.T) {
		r.extra = []string{ok, "FAKE_SERVE=1", "FAKE_API_FAIL=serve", "SPJ_ROLLBACK_WAIT=6"}
		out, err := rollback(t, safety)
		if err == nil {
			t.Fatalf("rollback with an API that does not serve reported success:\n%s", out)
		}
		unchanged(t, "after a failed start")
		if l := r.dockerLog(t); strings.Contains(l, "up -d web") || strings.Contains(l, " -release") {
			t.Errorf("web started or a release ran after a failed start:\n%s", l)
		}
		if r.apiRunning() {
			t.Error("the API is running after a failed start")
		}
		var failed int
		for _, d := range r.derived(t) {
			if strings.Contains(d, "_failed_restore_") {
				failed++
			}
		}
		if failed != 1 {
			t.Errorf("want the rolled-back copy kept once, got %v", r.derived(t))
		}
		r.dropDerived()
	})

	t.Run("the safety backup brings back the earlier release", func(t *testing.T) {
		r.extra = []string{ok, "FAKE_SERVE=1"}
		out, err := rollback(t, safety)
		if err != nil {
			t.Fatalf("rollback: %v\n%s", err, out)
		}
		defer r.stopAPI()
		p.Reset()
		if got := schemaMax(t, p); got != 40 {
			t.Errorf("schema after the rollback: %d, want 40 (no forward migration)", got)
		}
		sameFingerprint(t, "the rolled-back database", keepBase, fingerprint(t, p, "sessions"))
		if code := r.health(t); code != http.StatusOK {
			t.Errorf("the earlier release after the rollback: health %d", code)
		}
		l := r.dockerLog(t)
		if strings.Contains(l, " -release") {
			t.Errorf("a release ran during the rollback:\n%s", l)
		}
		iStop, iAPI, iWeb := strings.Index(l, "stop api web caddy"), strings.Index(l, "up -d api"), strings.Index(l, "up -d web caddy")
		if iStop < 0 || iAPI < iStop || iWeb < iAPI {
			t.Errorf("want stop api web caddy, then up api, then up web caddy:\n%s", l)
		}
		var fallback string
		for _, d := range r.derived(t) {
			if strings.Contains(d, "_before_restore_") {
				fallback = d
			}
		}
		if fallback == "" || !strings.Contains(out, fallback) {
			t.Fatalf("the upgraded database is not kept and named: %v\n%s", r.derived(t), out)
		}
		fp := pool(t, r.urlOf(fallback))
		sameFingerprint(t, "the kept upgraded database", keepUp, fingerprint(t, fp, "sessions"))
		fp.Close()
		r.stopAPI()
		r.dropDerived()
	})

	t.Run("with no earlier database a failure keeps the services stopped", func(t *testing.T) {
		none := newRestoreRigWith(t, e, e.base)
		none.dropTarget(t)
		none.extra = []string{ok, "FAKE_SERVE=1", "FAKE_API_FAIL=serve", "SPJ_ROLLBACK_WAIT=6"}
		out, err := none.rollback(t, safety, baseCommit)
		if err == nil {
			t.Fatalf("rollback with an API that does not serve reported success:\n%s", out)
		}
		if l := none.dockerLog(t); strings.Contains(l, "up -d web") {
			t.Errorf("web started:\n%s", l)
		}
		if none.apiRunning() {
			t.Error("the API is running")
		}
		if !strings.Contains(out, "no earlier database") {
			t.Errorf("the script does not say that there was nothing to put back:\n%s", out)
		}
	})
}
