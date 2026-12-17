package readiness

// Correction round 1: the in-app restore (F08 and F11). Process tests on a throwaway database through
// the built API; synthetic demo data only.

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func needPGBin(t *testing.T) string {
	t.Helper()
	b := os.Getenv("SPJ_PG_BIN")
	if b == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			t.Fatal("SPJ_PG_BIN must be set")
		}
		t.Skip("SPJ_PG_BIN is not set")
	}
	return b
}

// signIn signs the admin in and returns the SPJT company id.
func (e *env) signIn(base string) string {
	e.t.Helper()
	jar, _ := cookiejar.New(nil)
	e.client = &http.Client{Jar: jar, Timeout: 5 * time.Minute}
	if a := e.do("POST", base, "/auth/login", login); a.code != 200 {
		e.t.Fatalf("login: %d %s", a.code, a.body)
	}
	c, err := pgx.Connect(context.Background(), e.admin)
	if err != nil {
		e.t.Fatal(err)
	}
	defer c.Close(context.Background())
	var company string
	if err := c.QueryRow(context.Background(), `SELECT id::text FROM companies WHERE code = 'SPJT'`).Scan(&company); err != nil {
		e.t.Fatal(err)
	}
	return company
}

func (e *env) backup(base, company string) string {
	e.t.Helper()
	made := e.do("POST", base, "/c/"+company+"/admin/backups/", "")
	name, _ := made.m["name"].(string)
	if made.code != 201 || name == "" {
		e.t.Fatalf("backup: %d %s", made.code, made.body)
	}
	return name
}

// unitsIn lists the unit codes in a backup file's data.
func unitsIn(t *testing.T, pgBin, file string) string {
	t.Helper()
	out, err := exec.Command(filepath.Join(pgBin, "pg_restore"), "--data-only", "--table=units_of_measure", "-f", "-", file).CombinedOutput()
	if err != nil {
		t.Fatalf("pg_restore -l %s: %v\n%s", file, err, out)
	}
	return string(out)
}

// A write the API accepted while a restore was asked for is never lost: the restore waits until
// requests already running have finished, turns new ones away, and only then makes the safety copy,
// so the write is in the safety copy (and can be restored from it).
func TestRestoreKeepsAcceptedWrites(t *testing.T) {
	e := setup(t, "drain")
	pgBin := needPGBin(t)
	e.release()
	p := e.start(e.admin)
	e.waitReady(p.base, 200, "")
	company := e.signIn(p.base)
	name := e.backup(p.base, company) // made before the write

	// Hold the units table so the next write waits inside the database, like a slow request.
	ctx := context.Background()
	lock, err := pgx.Connect(ctx, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close(ctx)
	tx, err := lock.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE units_of_measure IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan answer, 1)
	go func() {
		wrote <- e.do("POST", p.base, "/c/"+company+"/masters/units", `{"code":"DRNTEST","name":"Drain test"}`)
	}()
	// Wait until the write is really waiting on the lock.
	deadline := time.Now().Add(30 * time.Second)
	for {
		var n int
		_ = lock.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query ILIKE '%units_of_measure%'`).Scan(&n)
		if n > 0 {
			break
		}
		select {
		case w := <-wrote:
			t.Fatalf("the write finished before it waited on the lock: %d %s", w.code, w.body)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the write never reached the database")
		}
		time.Sleep(20 * time.Millisecond)
	}
	restored := make(chan answer, 1)
	go func() {
		restored <- e.do("POST", p.base, "/c/"+company+"/admin/backups/"+name+"/restore", `{"confirm":"RESTORE"}`)
	}()
	time.Sleep(1500 * time.Millisecond) // the restore has been asked for while the write is pending
	// A new request now is turned away, not let in behind the restore.
	if a := e.do("GET", p.base, "/c/"+company+"/masters/units?status=all", ""); a.code != 503 {
		t.Errorf("a new request while the restore waits: %d %s", a.code, a.body)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	w := <-wrote
	r := <-restored
	if r.code != 200 {
		t.Fatalf("restore: %d %s", r.code, r.body)
	}
	if w.code != 201 && w.code != 200 {
		t.Fatalf("the write was not accepted (%d %s); this test needs an accepted write", w.code, w.body)
	}
	safety, _ := r.m["safetyCopy"].(string)
	if safety == "" {
		t.Fatalf("no safety copy named: %s", r.body)
	}
	if got := unitsIn(t, pgBin, filepath.Join(e.backupDir, safety)); !strings.Contains(got, "DRNTEST") {
		t.Errorf("the accepted write DRNTEST is not in the safety copy %s: it would be lost", safety)
	}
	e.waitReady(p.base, 200, "")
}

// A restore whose release fails afterwards keeps business requests out until a release has
// verified the restored database, with no health call needed first; the API stays live; checks
// running at the same time all agree; and a release brings it back, directly and through a
// proxy (R1-6).
func TestRestoreWithFailedReleaseStaysBlocked(t *testing.T) {
	e := setup(t, "failedrel")
	needPGBin(t)
	e.release()
	p := e.startArgs(e.admin, "-lock-wait", "3s")
	front := proxied(t, p.base)
	e.waitReady(p.base, 200, "")
	company := e.signIn(p.base)
	name := e.backup(p.base, company)

	// Another release holds the release lock, so the release after the restore gives up.
	ctx := context.Background()
	holder, err := pgx.Connect(ctx, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtext('spj_group_duet:release'))`); err != nil {
		t.Fatal(err)
	}
	res := make(chan answer, 1)
	go func() {
		res <- e.do("POST", p.base, "/c/"+company+"/admin/backups/"+name+"/restore", `{"confirm":"RESTORE"}`)
	}()
	// While the restore runs, business requests are refused at once, before any health call.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if a := e.do("GET", p.base, "/auth/me", ""); a.code == 503 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if a := <-res; a.code != 500 || a.errCode() != "restore_incomplete" {
		t.Fatalf("restore with the release lock held: %d %s", a.code, a.body)
	}
	// Business requests stay refused, directly and through the proxy, with no health call first.
	for _, base := range []string{p.base, front} {
		if a := e.do("GET", base, "/auth/me", ""); a.code != 503 {
			t.Errorf("business request at %s after the failed release: %d %s", base, a.code, a.body)
		}
		if a := e.do("POST", base, "/auth/login", login); a.code != 503 {
			t.Errorf("login at %s after the failed release: %d %s", base, a.code, a.body)
		}
		if a := e.do("GET", base, "/health/live", ""); a.code != 200 {
			t.Errorf("live at %s after the failed release: %d %s", base, a.code, a.body)
		}
	}
	// Concurrent checks all say not ready, and so do later ones (no older green comes back).
	results := make(chan answer, 10)
	for i := 0; i < 10; i++ {
		go func() { results <- e.do("GET", front, "/health/ready", "") }()
	}
	for i := 0; i < 10; i++ {
		if a := <-results; a.code != 503 || a.reason() != "restore_incomplete" {
			t.Errorf("concurrent readiness check after the failed release: %d %s", a.code, a.body)
		}
	}
	time.Sleep(time.Second) // several background checks at 300ms
	if a := e.do("GET", p.base, "/health", ""); a.code != 503 {
		t.Errorf("health after the failed release: %d %s", a.code, a.body)
	}
	if a := e.do("POST", front, "/auth/login", login); a.code != 503 {
		t.Errorf("login after the background checks: %d %s", a.code, a.body)
	}

	// Recovery: the lock is free again and the release runs against the serving (blocked) API.
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('spj_group_duet:release'))`); err != nil {
		t.Fatal(err)
	}
	e.release("-while-serving")
	e.waitReady(front, 200, "")
	e.client = nil
	for _, base := range []string{p.base, front} {
		if a := e.do("POST", base, "/auth/login", login); a.code != 200 {
			t.Errorf("login at %s after the recovery: %d %s", base, a.code, a.body)
		}
	}
	if !p.alive() {
		t.Fatalf("the API stopped:\n%s", p.log())
	}
}
