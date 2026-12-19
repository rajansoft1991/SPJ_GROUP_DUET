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

// userClient signs a demo user in on a client of its own (synthetic demo data only).
func (e *env) userClient(base, email string) *http.Client {
	e.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: time.Minute}
	if a := e.as(c, func() answer {
		return e.do("POST", base, "/auth/login", `{"email":"`+email+`","password":"Spj@Demo2026"}`)
	}); a.code != 200 {
		e.t.Fatalf("login %s: %d %s", email, a.code, a.body)
	}
	return c
}

// as runs f with c as the client.
func (e *env) as(c *http.Client, f func() answer) answer {
	old := e.client
	e.client = c
	defer func() { e.client = old }()
	return f()
}

// permCount is how many permissions the API gives the client's user in the company.
func (e *env) permCount(c *http.Client, base, company string) int {
	e.t.Helper()
	a := e.as(c, func() answer { return e.do("GET", base, "/c/"+company+"/me/permissions", "") })
	if a.code != 200 {
		e.t.Fatalf("permissions at %s: %d %s", base, a.code, a.body)
	}
	perms, _ := a.m["permissions"].(map[string]any)
	return len(perms)
}

// emptyRoleOf takes every permission away from the role of a demo user, through the API (which
// refreshes its permission caches).
func (e *env) emptyRoleOf(base, company, email string) {
	e.t.Helper()
	c, err := pgx.Connect(context.Background(), e.admin)
	if err != nil {
		e.t.Fatal(err)
	}
	defer c.Close(context.Background())
	var role string
	if err := c.QueryRow(context.Background(), `SELECT ra.role_id::text FROM role_assignments ra JOIN users u ON u.id = ra.user_id
		WHERE u.email = $1 LIMIT 1`, email).Scan(&role); err != nil {
		e.t.Fatal(err)
	}
	if a := e.do("PUT", base, "/c/"+company+"/admin/roles/"+role+"/permissions", `{"permissions":{}}`); a.code != 200 {
		e.t.Fatalf("empty the role of %s: %d %s", email, a.code, a.body)
	}
}

// releaseFails runs "api -release" with extra flags and expects it to fail; it returns the output.
func (e *env) releaseFails(flags ...string) string {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.api, append([]string{"-env", os.DevNull, "-release"}, flags...)...)
	cmd.Env = e.vars(freePort(e.t), e.admin)
	out, err := cmd.CombinedOutput()
	if err == nil {
		e.t.Fatalf("api -release %v succeeded; it should have failed:\n%s", flags, out)
	}
	return string(out)
}

// holdReleaseLock takes the release lock on a connection of its own, as another release would.
func (e *env) holdReleaseLock() *pgx.Conn {
	e.t.Helper()
	ctx := context.Background()
	holder, err := pgx.Connect(ctx, e.admin)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { holder.Close(ctx) })
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtext('spj_group_duet:release'))`); err != nil {
		e.t.Fatal(err)
	}
	return holder
}

func unlockRelease(t *testing.T, holder *pgx.Conn) {
	t.Helper()
	if _, err := holder.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtext('spj_group_duet:release'))`); err != nil {
		t.Fatal(err)
	}
}

func (e *env) checkCommittedRestore(file, action, result, stage string) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, e.admin)
	if err != nil {
		e.t.Fatal(err)
	}
	defer conn.Close(ctx)
	var valid bool
	err = conn.QueryRow(ctx, `SELECT count(*)=1 AND count(*) FILTER (WHERE action=$2 AND result=$3 AND
		request_id<>'' AND details->>'restoreId'<>'' AND details->>'stage'=$4 AND details->>'committed'='true'
		AND details->>'actorId'=(SELECT id::text FROM users WHERE email='admin@spj.local'))=1
		FROM audit_log WHERE entity_id=$1 AND action LIKE 'backup.restor%'`, file, action, result, stage).Scan(&valid)
	if err != nil || !valid {
		e.t.Fatalf("expected one committed restore record %s: %v", action, err)
	}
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
	// Wait until the write is really waiting on the lock. Watched from a connection of its own:
	// inside the lock's transaction pg_stat_activity would keep showing its first snapshot.
	watch, err := pgx.Connect(ctx, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close(ctx)
	deadline := time.Now().Add(30 * time.Second)
	for {
		var n int
		_ = watch.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query ILIKE '%units_of_measure%'`).Scan(&n)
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
	e.checkCommittedRestore(name, "backup.restored", "success", "complete")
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
// running at the same time all agree; a release that fails during recovery changes nothing; and a
// release brings it back, directly and through a proxy, with the permissions of the restored
// database and none cached from before the restore (R1-6, R2-3). The backup is of the same schema,
// so its own release records are valid: only the restore's own completion may reopen.
func TestRestoreWithFailedReleaseStaysBlocked(t *testing.T) {
	e := setup(t, "failedrel")
	needPGBin(t)
	e.release()
	p := e.startArgs(e.admin, "-lock-wait", "3s")
	front := proxied(t, p.base)
	e.waitReady(p.base, 200, "")
	company := e.signIn(p.base)
	kavita := e.userClient(p.base, "kavita@spj.local")
	before := e.permCount(kavita, p.base, company)
	if before == 0 {
		t.Fatal("the purchase manager starts with no permissions; the test needs some")
	}
	name := e.backup(p.base, company) // same schema as this build
	// After the backup the role loses every permission, and the API's cache knows it.
	e.emptyRoleOf(p.base, company, "kavita@spj.local")
	if n := e.permCount(kavita, p.base, company); n != 0 {
		t.Fatalf("after emptying the role: %d permissions", n)
	}

	// Another release holds the release lock, so the release after the restore gives up.
	holder := e.holdReleaseLock()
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
	e.checkCommittedRestore(name, "backup.restore_incomplete", "failed", "release")
	blocked := func(when string) {
		t.Helper()
		// Business requests stay refused, directly and through the proxy, with no health call first.
		for _, base := range []string{p.base, front} {
			if a := e.do("GET", base, "/auth/me", ""); a.code != 503 {
				t.Errorf("business request at %s %s: %d %s", base, when, a.code, a.body)
			}
			if a := e.do("POST", base, "/auth/login", login); a.code != 503 {
				t.Errorf("login at %s %s: %d %s", base, when, a.code, a.body)
			}
			if a := e.as(kavita, func() answer { return e.do("GET", base, "/c/"+company+"/me/permissions", "") }); a.code != 503 {
				t.Errorf("purchase manager at %s %s: %d %s", base, when, a.code, a.body)
			}
			if a := e.do("GET", base, "/health/live", ""); a.code != 200 {
				t.Errorf("live at %s %s: %d %s", base, when, a.code, a.body)
			}
		}
	}
	blocked("after the failed release")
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
	blocked("after the background checks")

	// A release that fails during recovery (the lock is still held) leaves it closed.
	e.releaseFails("-while-serving", "-lock-wait", "1s")
	time.Sleep(time.Second)
	blocked("after a failed recovery release")
	if a := e.do("GET", front, "/health/ready", ""); a.code != 503 || a.reason() != "restore_incomplete" {
		t.Errorf("readiness after a failed recovery release: %d %s", a.code, a.body)
	}

	// Recovery: the lock is free again and the release runs against the serving (blocked) API.
	unlockRelease(t, holder)
	e.release("-while-serving")
	e.waitReady(front, 200, "")
	// The restored database's permissions apply at once, directly and through the proxy: nothing
	// cached before the restore is used.
	for _, base := range []string{p.base, front} {
		if n := e.permCount(kavita, base, company); n != before {
			t.Errorf("purchase manager permissions at %s after the recovery: %d, the backup has %d", base, n, before)
		}
	}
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

// A restore that was committed but whose release never finished stays closed across a restart,
// also when the API was stopped between the restore's commit and its release, and after a release
// that fails during recovery; the backup is of the same schema, so its own release records are
// valid and cannot reopen it. Only a finished release does, and then the restored permissions
// apply, directly and through a proxy (R2-3).
func TestRestoreBlockSurvivesRestart(t *testing.T) {
	e := setup(t, "restart")
	needPGBin(t)
	e.release()
	p := e.startArgs(e.admin, "-lock-wait", "2m")
	e.waitReady(p.base, 200, "")
	company := e.signIn(p.base)
	kavita := e.userClient(p.base, "kavita@spj.local")
	before := e.permCount(kavita, p.base, company)
	name := e.backup(p.base, company) // same schema as this build
	e.emptyRoleOf(p.base, company, "kavita@spj.local")

	holder := e.holdReleaseLock()
	res := make(chan answer, 1)
	go func() {
		res <- e.do("POST", p.base, "/c/"+company+"/admin/backups/"+name+"/restore", `{"confirm":"RESTORE"}`)
	}()
	// Wait until the restore has committed: the role has its permissions back in the database
	// while the release after the restore waits for the lock.
	ctx := context.Background()
	c, err := pgx.Connect(ctx, e.admin)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	deadline := time.Now().Add(time.Minute)
	for {
		var n int
		err := c.QueryRow(ctx, `SELECT count(*) FROM role_permissions rp JOIN role_assignments ra ON ra.role_id = rp.role_id
			JOIN users u ON u.id = ra.user_id WHERE u.email = 'kavita@spj.local'`).Scan(&n)
		if err == nil && n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the restore never committed:\n%s", p.log())
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond) // the release after the restore is now waiting for the lock
	// The API is stopped outright between the restore's commit and its release.
	_ = p.cmd.Process.Kill()
	<-p.done
	if a := <-res; a.code != -1 {
		t.Fatalf("the restore answered although the API was stopped: %d %s", a.code, a.body)
	}

	// A restart before the repair does not serve: it stops and says what to run.
	refused := func(when string) {
		t.Helper()
		q := e.start(e.admin)
		out := q.exited(t)
		if !strings.Contains(out, "restore") || !strings.Contains(out, "-release") {
			t.Errorf("start %s: the refusal does not name the unfinished restore and the release:\n%s", when, out)
		}
	}
	refused("after the interrupted restore")
	// A release that fails during recovery (the lock is still held) leaves it closed.
	e.releaseFails("-lock-wait", "1s")
	refused("after a failed recovery release")

	// The repair: a release that finishes. Then the API serves the restored permissions.
	unlockRelease(t, holder)
	e.release()
	r := e.start(e.admin)
	front := proxied(t, r.base)
	e.waitReady(front, 200, "")
	for _, base := range []string{r.base, front} {
		if n := e.permCount(kavita, base, company); n != before {
			t.Errorf("purchase manager permissions at %s after the repair: %d, the backup has %d", base, n, before)
		}
		if a := e.do("POST", base, "/auth/login", login); a.code != 200 {
			t.Errorf("login at %s after the repair: %d %s", base, a.code, a.body)
		}
	}
}
