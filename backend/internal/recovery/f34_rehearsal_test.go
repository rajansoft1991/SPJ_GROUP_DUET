package recovery

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// F34 combined release rehearsal (docs/F34_REHEARSAL.md). One flow on synthetic data, on clusters
// of its own, with two builds of the API: the previous release (SPJ_F34_PREVIOUS_API, main before
// B05) and this candidate (SPJ_RECOVERY_API).
//
//  1. Fresh install of the candidate: release, readiness, sign-in.
//  2. The previous release installed on a server with WAL archiving, a business entry, a physical
//     base backup.
//  3. Upgrade with the candidate's release command: safety backup, schema change, readiness, the
//     earlier entry kept.
//  4. Access matrix on the upgraded server: a role and grant (privilege change), own records only
//     (ownership change), revocation and a new grant, each checked through the API and the audit trail.
//  5. Server lost without a clean stop. Recovery from the pre-upgrade base backup and the archived
//     WAL replays the upgrade and every change. Data, references, roles and the audit trail match;
//     the candidate serves it; access is unchanged and a further revocation takes effect.
//  6. Rollback: the release's safety backup restored on another server and served by the previous
//     release.
//
// Time to recover and the loss window are recorded in the report (SPJ_RECOVERY_REPORT).
func TestF34Rehearsal(t *testing.T) {
	need(t, "all")
	prev := os.Getenv("SPJ_F34_PREVIOUS_API")
	if prev == "" {
		if os.Getenv("SPJ_REQUIRE_F34") == "1" {
			t.Fatal("SPJ_F34_PREVIOUS_API must be set: SPJ_REQUIRE_F34=1 makes the rehearsal mandatory")
		}
		t.Skip("SKIPPED: SPJ_F34_PREVIOUS_API (the previous release's API) is not set")
	}
	root := filepath.Join(cfg.work, "f34")
	walDir, baseDir := filepath.Join(root, "wal"), filepath.Join(root, "base")
	safetyDir := filepath.Join(root, "release-backups")
	for _, d := range []string{walDir, safetyDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m := map[string]any{"candidateRevision": os.Getenv("SPJ_CANDIDATE_HEAD"), "previousRevision": os.Getenv("SPJ_F34_PREVIOUS_HEAD"),
		"deployed": "no deployment: rehearsal on throwaway clusters only"}
	defer func() { record("f34", m) }()

	// 1. Fresh install of the candidate.
	fresh := newCluster(t, "f34-fresh")
	fresh.start(t)
	fresh.sql(t, "postgres", "CREATE DATABASE "+dbName)
	start := time.Now()
	migrateAndSeedWith(t, cfg.api, fresh)
	a := startAPIWith(t, cfg.api, fresh, filepath.Join(root, "fresh-backups"))
	ready(t, a, "fresh install")
	a.signIn(t)
	a.stop()
	freshSchema := fresh.sql(t, dbName, schemaSQL)
	wantSchema := buildSchema(t, cfg.api)
	if freshSchema != wantSchema {
		t.Fatalf("fresh install schema %s, candidate build schema %s", freshSchema, wantSchema)
	}
	m["freshInstall"] = map[string]any{"schema": freshSchema, "toReady": since(start)}
	fresh.stop(t, "fast")

	// 2. The previous release on a server with WAL archiving.
	archive := fmt.Sprintf(`test ! -f '%[1]s/%%f' && cp '%%p' '%[1]s/%%f.part' && mv '%[1]s/%%f.part' '%[1]s/%%f'`, walDir)
	prod := newCluster(t, "f34-prod", "wal_level = replica", "archive_mode = on",
		"archive_command = '"+strings.ReplaceAll(archive, "'", "''")+"'",
		fmt.Sprintf("archive_timeout = %d", cfg.archiveTimeout), "track_commit_timestamp = on")
	prod.start(t)
	prod.sql(t, "postgres", "CREATE DATABASE "+dbName)
	migrateAndSeedWith(t, prev, prod)
	prevSchema := prod.sql(t, dbName, schemaSQL)
	if got := buildSchema(t, prev); prevSchema != got {
		t.Fatalf("previous release schema %s, previous build schema %s", prevSchema, got)
	}
	a = startAPIWith(t, prev, prod, safetyDir)
	company, branch := a.signIn(t)
	beforeUpgrade := a.journal(t, company, branch, "F34 entry before the upgrade", 250)
	saleInvoice(t, a, company, branch) // the admin's own record, for the own-records check
	a.stop()
	run(t, pg("pg_basebackup"), "-h", prod.sock, "-p", strconv.Itoa(prod.port), "-U", "postgres",
		"-D", baseDir, "-Ft", "-X", "none", "-c", "fast", "--manifest-checksums=SHA256")

	// 3. Upgrade with the candidate's release command.
	start = time.Now()
	releaseWith(t, cfg.api, prod, safetyDir)
	upgradeTook := since(start)
	candSchema := prod.sql(t, dbName, schemaSQL)
	n1, _ := strconv.Atoi(prevSchema)
	if n2, _ := strconv.Atoi(candSchema); n2 <= n1 {
		t.Fatalf("schema %s after the upgrade, previous release %s: no schema change to rehearse", candSchema, prevSchema)
	}
	if candSchema != wantSchema {
		t.Fatalf("schema %s after the upgrade, candidate build schema %s: the upgrade did not reach the current schema", candSchema, wantSchema)
	}
	safety := dumps(t, safetyDir, "before-release-")
	if len(safety) != 1 {
		t.Fatalf("safety backups after the upgrade: %v, want one", safety)
	}
	m["upgrade"] = map[string]any{"fromSchema": prevSchema, "toSchema": candSchema, "took": upgradeTook,
		"safetyBackup": safety[0], "safetySHA256": fileSHA(t, filepath.Join(safetyDir, safety[0]))}
	if posted(t, prod, beforeUpgrade) != 1 {
		t.Fatal("the entry made before the upgrade is not posted after it")
	}
	a = startAPIWith(t, cfg.api, prod, filepath.Join(root, "app-backups"))
	ready(t, a, "after the upgrade")
	company, branch = a.signIn(t)
	other := otherCompany(t, a, company)

	// 4. Access matrix: privilege and ownership changes through the API.
	const email, password = "f34.reader@example.invalid", "F34-synthetic-Pass1"
	reader := addUser(t, prod, email, password)
	rid := a.must(t, "POST", "/c/"+company+"/admin/roles", map[string]any{"code": "F34_READER", "name": "F34 invoice reader"}, http.StatusCreated)["id"].(string)
	a.must(t, "PUT", "/c/"+company+"/admin/roles/"+rid+"/permissions", map[string]any{"permissions": map[string][]string{"sales.invoice": {"VIEW"}}}, http.StatusOK)
	grant := func() {
		a.must(t, "POST", "/c/"+company+"/admin/grants", map[string]any{"userId": reader, "roleId": rid, "level": "company", "targetId": company, "allTypes": true}, http.StatusCreated)
	}
	revoke := func(on *api, c *cluster) {
		gid := c.sql(t, dbName, `SELECT id FROM role_assignments WHERE user_id = '`+reader+`'`)
		if st, body := on.do(t, "DELETE", "/c/"+company+"/admin/grants/"+gid, nil, nil); st/100 != 2 {
			t.Fatalf("revoke the reader's grant: %d %v", st, body)
		}
	}
	all := prod.sql(t, dbName, `SELECT count(*) FROM sales_invoices WHERE company_id = '`+company+`'`)
	if all == "0" {
		t.Fatal("the demo company has no sales invoices: the access checks would prove nothing")
	}
	grant()
	r := signInAs(t, a, email, password)
	matrix := map[string]string{}
	matrix["granted"] = invoices(t, r, company, all)
	refused(t, r, other, "another company")
	a.must(t, "PUT", "/c/"+company+"/admin/roles/"+rid+"/own", map[string]any{"resources": []string{"sales.invoice"}}, http.StatusOK)
	matrix["ownRecordsOnly"] = invoices(t, r, company, "0")
	revoke(a, prod)
	matrix["revoked"] = refused(t, r, company, "the company after revocation")
	grant()
	matrix["grantedAgain"] = invoices(t, r, company, "0")
	for _, act := range []string{"role.created", "role.permissions_saved", "access.grant_created", "role.own_records_saved", "access.grant_revoked"} {
		if prod.sql(t, dbName, `SELECT count(*) FROM audit_log WHERE action = '`+act+`'`) == "0" {
			t.Errorf("no %s audit row for the access changes", act)
		}
	}
	afterAccess := a.journal(t, company, branch, "F34 entry after the access changes", 375)
	if beforeUpgrade == afterAccess || posted(t, prod, afterAccess) != 1 {
		t.Fatal("expected two distinct posted journal probes before the crash")
	}
	lastCommit := parseTS(t, commitTime(t, prod, afterAccess))
	a.stop()
	m["accessMatrix"] = matrix

	// 5. Wait for the WAL to be archived on its own, then lose the server.
	walFile := prod.sql(t, dbName, `SELECT pg_walfile_name(pg_current_wal_lsn())`)
	deadline := time.Now().Add(time.Duration(cfg.archiveTimeout)*time.Second + 2*time.Minute)
	var archivedAt time.Time
	for {
		row := prod.sql(t, dbName, `SELECT coalesce(last_archived_wal, '') || '|' ||
			coalesce(to_char(last_archived_time AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'), '') FROM pg_stat_archiver`)
		wal, at, _ := strings.Cut(row, "|")
		if wal >= walFile && at != "" {
			archivedAt = parseTS(t, at)
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("WAL %s was not archived within archive_timeout plus 2 minutes; archiver: %s", walFile, row)
		}
		time.Sleep(time.Second)
	}
	before := fingerprint(t, prod, "")
	prod.stop(t, "immediate")

	start = time.Now()
	rec := recoverFrom(t, "f34-recovered", baseDir, walDir)
	same(t, "recovery after the upgrade and access changes", before, fingerprint(t, rec, ""), true)
	a = startAPIWith(t, cfg.api, rec, filepath.Join(root, "recovered-backups"))
	ready(t, a, "after recovery")
	if got := rec.sql(t, dbName, schemaSQL); got != wantSchema {
		t.Fatalf("recovered schema %s, candidate build schema %s", got, wantSchema)
	}
	toReady := time.Since(start)
	lag := archivedAt.Sub(lastCommit)
	if err := checkRecoveryWindow(toReady, lag); err != nil {
		t.Error(err)
	}
	// Fingerprints cover the database. Independently reconcile each posted probe by ID
	// so the report also records the measured loss when a probe fails to recover.
	probes := []string{beforeUpgrade, afterAccess}
	lost := 0
	for _, id := range probes {
		if posted(t, rec, id) != 1 {
			lost++
			t.Errorf("posted journal %s missing after recovery", id)
		}
	}
	a.signIn(t)
	r = signInAs(t, a, email, password)
	afterRec := map[string]string{"ownRecordsOnly": invoices(t, r, company, "0")}
	refused(t, r, other, "another company after recovery")
	revoke(a, rec)
	afterRec["revoked"] = refused(t, r, company, "the company after revocation on the recovered server")
	for _, trig := range []string{"audit_log_no_change", "audit_log_no_truncate"} {
		if rec.sql(t, dbName, `SELECT count(*) FROM pg_trigger WHERE tgname = '`+trig+`'`) != "1" {
			t.Errorf("trigger %s missing after recovery", trig)
		}
	}
	a.stop()
	rec.stop(t, "fast")
	m["recovery"] = map[string]any{"from": "base backup taken before the upgrade plus archived WAL",
		"toReadyAPI": toReady.Round(time.Millisecond).String(), "archiveLagAfterLastCommit": lag.Round(time.Millisecond).String(),
		"committedEntriesChecked": len(probes), "committedEntriesLost": lost, "accessAfterRecovery": afterRec,
		"auditEnd": before.AuditMax, "foreignKeys": before.ForeignKeys,
		"targets": "RTO 2 h and RPO 15 min (docs/TECHNICAL_BASELINE.md); synthetic size only"}

	// 6. Rollback: the safety backup on another server, served by the previous release.
	start = time.Now()
	rb := newCluster(t, "f34-rollback")
	rb.start(t)
	rb.sql(t, "postgres", "CREATE DATABASE "+dbName)
	rb.sql(t, dbName, `DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN CREATE ROLE erp_app NOLOGIN NOBYPASSRLS; END IF; END $$`)
	if msg, err := restoreLogical(rb, filepath.Join(safetyDir, safety[0])); err != nil {
		t.Fatalf("restore the safety backup: %v\n%s", err, msg)
	}
	if got := rb.sql(t, dbName, schemaSQL); got != prevSchema {
		t.Fatalf("schema %s after the rollback restore, want the previous release's %s", got, prevSchema)
	}
	if posted(t, rb, beforeUpgrade) != 1 {
		t.Error("the entry made before the upgrade is missing after the rollback")
	}
	if rb.sql(t, dbName, `SELECT count(*) FROM journal_entries WHERE id = '`+afterAccess+`'`) != "0" {
		t.Error("the rollback restore contains the post-upgrade journal")
	}
	if rb.sql(t, dbName, `SELECT count(*) FROM users WHERE email = '`+email+`'`) != "0" {
		t.Error("the rollback restore holds a user made after the upgrade")
	}
	a = startAPIWith(t, prev, rb, filepath.Join(root, "rollback-backups"))
	ready(t, a, "previous release after the rollback")
	a.signIn(t)
	a.stop()
	m["rollback"] = map[string]any{"restored": safety[0], "schema": prevSchema, "toReadyPreviousAPI": since(start),
		"note": "changes made after the upgrade are not in the safety backup; recover them from WAL first if needed (docs/F34_REHEARSAL.md)"}
	rb.stop(t, "fast")
}

const schemaSQL = `SELECT max(version_id) FROM goose_db_version WHERE is_applied`

// buildSchema is the highest migration this API binary knows.
func buildSchema(t *testing.T, bin string) string {
	t.Helper()
	out, err := exec.Command(bin, "-schema-version").CombinedOutput()
	if err != nil {
		t.Fatalf("schema-version: %v\n%s", err, out)
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		t.Fatal("schema-version printed nothing")
	}
	return s
}

func since(t0 time.Time) string { return time.Since(t0).Round(time.Millisecond).String() }

// releaseWith runs a build's -release on the cluster's database (no demo seed).
func releaseWith(t *testing.T, bin string, c *cluster, backupDir string) {
	t.Helper()
	cmd := exec.Command(bin, "-env", os.DevNull, "-release")
	cmd.Env = apiEnv(c.url(dbName), freePort(), false, backupDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
}

func ready(t *testing.T, a *api, when string) {
	t.Helper()
	resp, err := http.Get(a.base + "/health/ready")
	if err != nil {
		t.Fatalf("readiness %s: %v", when, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("readiness %s: %d", when, resp.StatusCode)
	}
}

func dumps(t *testing.T, dir, prefix string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".dump") {
			out = append(out, e.Name())
		}
	}
	return out
}

// saleInvoice makes one draft sales invoice from the demo customer and item.
func saleInvoice(t *testing.T, a *api, company, branch string) {
	t.Helper()
	find := func(path, code string) string {
		list, _ := a.must(t, "GET", "/c/"+company+path, nil, http.StatusOK)["items"].([]any)
		for _, x := range list {
			m, _ := x.(map[string]any)
			if m["code"] == code {
				s, _ := m["id"].(string)
				return s
			}
		}
		t.Fatalf("no %s in %s", code, path)
		return ""
	}
	today := time.Now().UTC().Format("2006-01-02")
	a.must(t, "POST", "/c/"+company+"/sales/invoices", map[string]any{"branchId": branch,
		"customerId": find("/sales/customers", "C0002"), "invoiceDate": today, "dueDate": today,
		"lines": []map[string]any{{"itemId": find("/inventory/items", "ITM006"), "description": "F34 synthetic line",
			"hsn": "1006", "unit": "BAG", "quantity": "2", "rate": "100", "gstRate": "5"}}}, http.StatusCreated)
}

// These are regression limits on synthetic recovery and local archiving.
// A passing sample does not establish a production or off-site RPO.
func checkRecoveryWindow(ready, lag time.Duration) error {
	if ready < 0 || ready > 2*time.Hour || lag < 0 || lag > 15*time.Minute {
		return fmt.Errorf("outside rehearsal limits: API recovery %s (max 2h), archive lag %s (max 15m)", ready, lag)
	}
	return nil
}

func TestF34RecoveryWindow(t *testing.T) {
	const limit = 2 * time.Hour
	const lag = 15 * time.Minute
	if err := checkRecoveryWindow(limit, lag); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]time.Duration{{limit + 1, 0}, {0, lag + 1}, {-1, 0}, {0, -1}} {
		if checkRecoveryWindow(pair[0], pair[1]) == nil {
			t.Errorf("accepted invalid recovery window %v", pair)
		}
	}
}

func posted(t *testing.T, c *cluster, id string) int {
	t.Helper()
	n, _ := strconv.Atoi(c.sql(t, dbName, `SELECT count(*) FROM journal_entries WHERE id = '`+id+`' AND status = 'posted'`))
	return n
}

func otherCompany(t *testing.T, a *api, company string) string {
	t.Helper()
	me := a.must(t, "GET", "/me", nil, http.StatusOK)
	cos, _ := me["companies"].([]any)
	for _, x := range cos {
		co, _ := x.(map[string]any)
		if id, _ := co["id"].(string); id != "" && id != company {
			return id
		}
	}
	t.Fatal("the demo data has only one company: the cross-company check would prove nothing")
	return ""
}

// addUser adds a synthetic sign-in with no rights (directly, as the invitation flow sends mail).
func addUser(t *testing.T, c *cluster, email, password string) string {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	c.sql(t, dbName, fmt.Sprintf(`INSERT INTO users (id, email, full_name, password_hash) VALUES ('%s', '%s', 'F34 synthetic reader', '%s')`, id, email, hash))
	return id
}

func signInAs(t *testing.T, a *api, email, password string) *api {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	u := &api{base: a.base, hc: &http.Client{Jar: jar, Timeout: time.Minute}}
	u.must(t, "POST", "/auth/login", map[string]string{"email": email, "password": password}, http.StatusOK)
	return u
}

func invoices(t *testing.T, u *api, company, want string) string {
	t.Helper()
	body := u.must(t, "GET", "/c/"+company+"/sales/invoices", nil, http.StatusOK)
	got := fmt.Sprint(body["total"])
	if got != want {
		t.Errorf("sales invoices visible to the reader: %s, want %s", got, want)
	}
	return "200, " + got + " invoices"
}

func refused(t *testing.T, u *api, company, what string) string {
	t.Helper()
	st, _ := u.do(t, "GET", "/c/"+company+"/sales/invoices", nil, nil)
	if st != http.StatusForbidden && st != http.StatusNotFound {
		t.Errorf("reader on %s: %d, want refused", what, st)
	}
	return strconv.Itoa(st) + ", refused"
}

// recoverFrom restores a tar base backup and replays all archived WAL on a new cluster.
func recoverFrom(t *testing.T, name, baseDir, walDir string) *cluster {
	t.Helper()
	data := filepath.Join(cfg.work, name, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	untar(t, filepath.Join(baseDir, "base.tar"), data)
	if err := copyFile(filepath.Join(baseDir, "backup_manifest"), filepath.Join(data, "backup_manifest")); err != nil {
		t.Fatal(err)
	}
	run(t, pg("pg_verifybackup"), "--wal-directory="+walDir, data)
	c := fromBase(name, data)
	c.configure(t, "archive_mode = off", "archive_command = ''", fmt.Sprintf("restore_command = 'cp \"%s/%%f\" \"%%p\"'", walDir))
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
	return c
}

func untar(t *testing.T, file, dir string) {
	t.Helper()
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	run(t, "tar", "-xf", file, "-C", dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}
