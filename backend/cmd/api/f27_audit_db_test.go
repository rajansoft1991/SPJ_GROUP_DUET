package main

// B05 F27: audit trail and security incidents, through the real router on a disposable database
// with synthetic users and a local mail sink. Owner decisions of 2026-12-17
// (docs/B05_OWNER_DECISIONS.md): audit kept at least 8 years, tamper-protected, Indian time,
// no secrets; incidents detected, notified and temporarily restricted, never a permanent lock; when
// the audit trail cannot be written, sensitive work stops with no partial change, reads go on,
// an alert goes out and the missed entries are reconciled.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"spjerp/internal/auth"
	"strconv"
	"strings"
	"testing"
	"time"

	"spjerp/internal/audit"
)

func TestF27AuditAndIncidents(t *testing.T) {
	t.Run("migration 48 cannot discard incident or audit evidence", func(t *testing.T) {
		newF25Fixture(t, func(url string, _ uuid.UUID) {
			db, err := sql.Open("pgx", url)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			goose.SetBaseFS(os.DirFS("../../internal/db"))
			defer goose.SetBaseFS(nil)
			if err := goose.SetDialect("postgres"); err != nil {
				t.Fatal(err)
			}
			if err := goose.UpTo(db, "migrations", 48); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO audit_log(action,request_id,result) VALUES ('auth.refresh_token_reuse','synthetic48','failed')`); err != nil {
				t.Fatal(err)
			}
			if err := goose.Down(db, "migrations"); err == nil || !strings.Contains(err.Error(), "preserve audit evidence") {
				t.Fatalf("expected explicit rollback refusal, got %v", err)
			}
			if v, err := goose.GetDBVersion(db); err != nil || v != 48 {
				t.Fatalf("migration version after refusal: %d %v", v, err)
			}
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM security_incidents i JOIN audit_log a ON i.audit_id=a.id
				WHERE i.kind='token_reuse' AND a.request_id='synthetic48' AND a.result='failed'`).Scan(&n); err != nil || n != 1 {
				t.Fatalf("missing evidence after rollback refusal: %d %v", n, err)
			}
			if _, err := db.Exec(`UPDATE audit_log SET result='success' WHERE request_id='synthetic48'`); err == nil || !strings.Contains(err.Error(), "cannot be changed") {
				t.Fatal("append-only protection is missing")
			}
		})
	})
	f := newF25Fixture(t, func(url string, cid uuid.UUID) {
		// B04 (5202ca4) shipped migrations through 46. Seed before release
		// rather than synthesizing the new columns after an upgrade.
		db, err := sql.Open("pgx", url)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		goose.SetBaseFS(os.DirFS("../../internal/db"))
		defer goose.SetBaseFS(nil)
		if err = goose.SetDialect("postgres"); err != nil {
			t.Fatal(err)
		}
		if err = goose.UpTo(db, "migrations", 46); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`INSERT INTO audit_log(company_id,action,entity_id) VALUES ($1,'auth.login_failed','b04-failed'),($1,'legacy.other','b04-unknown')`, cid); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(`WITH u AS (INSERT INTO users(id,email,full_name,password_hash) VALUES (gen_random_uuid(),'legacy@example.invalid','Old account','unused') RETURNING id)
 INSERT INTO sessions(id,user_id,refresh_hash,created_at,expires_at,user_agent) SELECT gen_random_uuid(),id,'synthetic',now()-interval '9 hours',now()+interval '4 days','b04-test' FROM u`); err != nil {
			t.Fatal(err)
		}
	})
	f.cfg.BackupDir = t.TempDir()
	f.cfg.MFAForAdmins = false // two-step sign-in is F25's
	f.restart()
	spool := t.TempDir()
	audit.SetSpoolDir(spool)
	t.Cleanup(func() { audit.SetSpoolDir("") })
	srv, err := newServer(f.cfg, f.pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	notifier := srv.incidents
	base := "/c/" + f.company.String()
	export := base + "/reports/sales/export"

	type res struct {
		st   int
		body string
		id   string
	}
	do := func(t *testing.T, cl *http.Client, method, path string, body any, hdr map[string]string) res {
		t.Helper()
		st, b, id := callWithRequestID(t, cl, f.ts.URL, method, path, body, hdr)
		if len(id) != 26 || id == hdr["X-Request-ID"] || id == hdr["X-Request-Id"] {
			t.Fatal("missing or client-supplied request ID")
		}
		return res{st, string(b), id}
	}
	signIn := func(t *testing.T, key string) *http.Client {
		t.Helper()
		cl := f.client()
		if r := do(t, cl, "POST", "/auth/login", map[string]string{"email": key + f25Domain, "password": f.password}, nil); r.st != 200 {
			t.Fatalf("sign-in %s: %d %s", key, r.st, r.body)
		}
		return cl
	}
	count := func(q string, args ...any) int {
		n, _ := strconv.Atoi(f.one(q, args...))
		return n
	}
	admin1, admin2 := signIn(t, "superadmin"), signIn(t, "superadmin2")

	t.Run("B04 upgrade preserves evidence and refuses fabricated success", func(t *testing.T) {
		if count(`SELECT count(*)::text FROM sessions WHERE user_agent='b04-test' AND rotated_at IS NULL AND created_at+interval '8 hours'<now()`) != 1 {
			t.Error("missing B04 session")
		}
		got := do(t, admin1, "GET", base+"/admin/audit", nil, map[string]string{"X-Request-ID": "sensitive-read"})
		var feed struct {
			Entries []struct{ EntityID, Result string }
		}
		if got.st != 200 || json.Unmarshal([]byte(got.body), &feed) != nil {
			t.Fatal(got.st)
		}
		out := map[string]string{}
		for _, row := range feed.Entries {
			out[row.EntityID] = row.Result
		}
		if out["b04-failed"] != "failed" || out["b04-unknown"] != "unknown" {
			t.Errorf("unexpected historical outcomes %v", out)
		}
		cl := signIn(t, "plain")
		refused := do(t, cl, "GET", base+"/finance/journals/export", nil, map[string]string{"X-Request-ID": "refused-export"})
		if refused.st != 403 || refused.id == got.id {
			t.Fatalf("expected a distinct refused request, got status %d", refused.st)
		}
		if count(`SELECT count(*)::text FROM audit_log WHERE company_id=$1 AND ((request_id=$2 AND action='access.request_denied' AND result='refused') OR (request_id=$3 AND action='access.sensitive_read' AND result='success'))`, f.company, refused.id, got.id) != 2 {
			t.Fatal("missing read or refusal evidence")
		}
	})
	t.Run("1 entries carry actor, time, scope, result and request; creator and editor kept apart", func(t *testing.T) {
		r := do(t, admin1, "POST", base+"/admin/roles", map[string]any{"code": "F27_ROLE", "name": "F27 role"}, map[string]string{"X-Request-Id": "f27-create-0001"})
		if r.st != 201 {
			t.Fatalf("create role: %d %s", r.st, r.body)
		}
		var created struct{ ID string }
		_ = json.Unmarshal([]byte(r.body), &created)
		updated := do(t, admin2, "PUT", base+"/admin/roles/"+created.ID, map[string]any{"name": "F27 role renamed"}, map[string]string{"X-Request-Id": "f27-edit-0002"})
		if updated.st != 204 && updated.st != 200 {
			t.Fatalf("edit role: %d %s", updated.st, updated.body)
		}
		check := func(action, key, req string) {
			var user, company, result, reqID string
			var at time.Time
			if err := f.pool.QueryRow(f.ctx, `SELECT user_id::text, company_id::text, result, request_id, at FROM audit_log
				WHERE action = $1 AND entity_id = $2`, action, created.ID).Scan(&user, &company, &result, &reqID, &at); err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			if user != f.ids[key].String() || company != f.company.String() || result != "success" || reqID != req || time.Since(at) > time.Minute {
				t.Fatalf("%s: user %s company %s result %s request %s at %s", action, user, company, result, reqID, at)
			}
		}
		check("role.created", "superadmin", r.id)
		check("role.updated", "superadmin2", updated.id)

		badLogin := do(t, f.client(), "POST", "/auth/login", map[string]string{"email": "plain2" + f25Domain, "password": "Wrong-Password-1"}, map[string]string{"X-Request-Id": "f27-bad-login"})
		if got := f.one(`SELECT result FROM audit_log WHERE request_id = $1 AND action = 'auth.login_failed'`, badLogin.id); got != "failed" {
			t.Fatalf("failed sign-in recorded as %s", got)
		}
	})

	t.Run("2 secrets never stored", func(t *testing.T) {
		audit.Write(f.ctx, f.pool, audit.Entry{Action: "f27.redaction_probe", Details: map[string]any{
			"password": "Synthetic-Secret-1", "resetToken": "tok-123", "otp": "123456", "nested": map[string]any{"clientSecret": "s3cr3t"}, "name": "kept", "rows": []map[string]any{{"resetToken": "secret-in-list"}}}})
		d := f.one(`SELECT details::text FROM audit_log WHERE action = 'f27.redaction_probe'`)
		for _, s := range []string{"Synthetic-Secret-1", "tok-123", "123456", "s3cr3t", "secret-in-list"} {
			if strings.Contains(d, s) {
				t.Fatalf("secret %q stored: %s", s, d)
			}
		}
		if !strings.Contains(d, "kept") || !strings.Contains(d, "[redacted]") {
			t.Fatalf("details: %s", d)
		}
	})

	t.Run("3 the trail cannot be changed or deleted, even by the database owner", func(t *testing.T) {
		before := count(`SELECT count(*)::text FROM audit_log`)
		for _, q := range []string{`UPDATE audit_log SET action = 'changed'`, `DELETE FROM audit_log`, `TRUNCATE audit_log`} {
			if _, err := f.pool.Exec(f.ctx, q); err == nil || !strings.Contains(err.Error(), "cannot be changed or deleted") {
				t.Fatalf("%s: %v", q, err)
			}
		}
		if after := count(`SELECT count(*)::text FROM audit_log`); after != before {
			t.Fatalf("entries %d, then %d", before, after)
		}
	})

	t.Run("4 audit store failure: sensitive work stops whole, reads go on, alert, reconcile", func(t *testing.T) {
		f.run(`ALTER TABLE audit_log ADD CONSTRAINT f27_store_down CHECK (action = '') NOT VALID`)
		down := true
		defer func() {
			if down {
				f.run(`ALTER TABLE audit_log DROP CONSTRAINT f27_store_down`)
			}
		}()
		hrDown := do(t, admin1, "GET", base+"/hr/employees/export", nil, map[string]string{"X-Request-Id": "f27-hr-down"})
		if hrDown.st < 500 || strings.Contains(hrDown.body, "Employee") {
			t.Errorf("HR export audit down got %d", hrDown.st)
		}
		// No reusable link may survive a failed mandatory audit.
		beforeLinks := count(`SELECT count(*)::text FROM password_reset_tokens`)
		if r := do(t, f.client(), "POST", "/auth/forgot-password", map[string]string{"email": "plain2" + f25Domain}, nil); r.st != 202 {
			t.Errorf("public forgot response changed: %d", r.st)
		}
		if r := do(t, admin1, "POST", base+"/admin/users/"+f.ids["plain2"].String()+"/send-link", nil, nil); r.st < 500 {
			t.Errorf("admin access link with no audit: %d", r.st)
		}
		if n := count(`SELECT count(*)::text FROM password_reset_tokens`); n != beforeLinks {
			t.Errorf("audit outage issued %d usable links", n-beforeLinks)
		}
		failuresBefore := audit.Failures()
		roles := count(`SELECT count(*)::text FROM roles`)
		if r := do(t, admin1, "POST", base+"/admin/roles", map[string]any{"code": "F27_DOWN", "name": "F27 down"}, nil); r.st < 500 {
			t.Fatalf("role change with the audit trail down: %d %s", r.st, r.body)
		}
		if n := count(`SELECT count(*)::text FROM roles`); n != roles {
			t.Fatal("a role was saved without its audit entry")
		}
		if r := do(t, admin1, "GET", export, nil, nil); r.st == 200 {
			t.Fatalf("export with the audit trail down: %d", r.st)
		}
		if r := do(t, admin1, "GET", base+"/admin/roles", nil, nil); r.st != 200 {
			t.Fatalf("reading roles with the audit trail down: %d", r.st)
		}
		signIn(t, "plain") // sign-in is not sensitive work: it goes on, its entry is spooled
		if audit.Failures()-failuresBefore < 3 {
			t.Fatalf("failures counted: %d", audit.Failures()-failuresBefore)
		}
		if err := notifier.Once(f.ctx); err != nil {
			t.Fatal(err)
		}
		if f.mail.wait("superadmin"+f25Domain, "audit trail not recording") == "" {
			t.Fatal("no alert mail to the super admin")
		}
		files, err := filepath.Glob(filepath.Join(spool, "*.pending.jsonl"))
		var b []byte
		for _, file := range files {
			part, readErr := os.ReadFile(file)
			if readErr != nil {
				t.Fatal(readErr)
			}
			b = append(b, part...)
		}

		if err != nil || !strings.Contains(string(b), "role.created") || !strings.Contains(string(b), "auth.login") {
			t.Fatalf("spool: %v %s", err, b)
		}
		f.run(`ALTER TABLE audit_log DROP CONSTRAINT f27_store_down`)
		down = false
		n, err := audit.Reconcile(f.ctx, f.pool, spool)
		if err != nil || n < 3 {
			t.Fatalf("reconcile: %d %v", n, err)
		}
		if got := f.one(`SELECT result FROM audit_log WHERE action = 'role.created' AND details ? 'reconciled' LIMIT 1`); got != "failed" {
			t.Fatalf("reconciled rolled-back role entry: %s", got)
		}
		if count(`SELECT count(*)::text FROM audit_log WHERE action = 'auth.login' AND user_id = $1 AND details ? 'reconciled'`, f.ids["plain"]) != 1 {
			t.Fatal("the sign-in made while the trail was down was not reconciled")
		}
		if count(`SELECT count(*)::text FROM audit_log WHERE request_id=$1 AND result='refused' AND action='hr.employees_exported'`, hrDown.id) != 1 {
			t.Error("missing refused export correlation")
		}
		if err := os.WriteFile(filepath.Join(spool, "audit-spool.jsonl"), b, 0600); err != nil {
			t.Fatal(err)
		}
		if n, err := audit.Reconcile(f.ctx, f.pool, spool); n != 0 || err != nil {
			t.Fatalf("retry after archive interruption wrote %d: %v", n, err)
		}
		if _, err := os.Stat(filepath.Join(spool, "audit-spool.jsonl")); !os.IsNotExist(err) {
			t.Fatal("spool not closed after reconcile")
		}
	})

	t.Run("5 incidents: detected, mailed once, restrictions temporary", func(t *testing.T) {
		// Five wrong passwords: a 15-minute lock, never a permanent one.
		for i := 0; i < 5; i++ {
			do(t, f.client(), "POST", "/auth/login", map[string]string{"email": "hradmin" + f25Domain, "password": "Wrong-Password-1"}, nil)
		}
		if count(`SELECT count(*)::text FROM security_incidents WHERE kind = 'account_locked' AND user_id = $1`, f.ids["hradmin"]) != 1 {
			t.Fatal("no account_locked incident")
		}
		if st := f.one(`SELECT status || ' ' || (locked_until < now() + interval '16 minutes')::text FROM users WHERE id = $1`, f.ids["hradmin"]); st != "active true" {
			t.Fatalf("lock is not temporary: %s", st)
		}
		for _, v := range []struct{ action, kind string }{{"access.overrides_saved", "privilege_change"}, {"auth.mfa_failed", "account_locked"}} {
			audit.Write(f.ctx, f.pool, audit.Entry{Action: v.action, Details: map[string]any{"failed_logins": 5}})
			if count(`SELECT count(*)::text FROM security_incidents WHERE kind=$1 AND details->>'action'=$2`, v.kind, v.action) != 1 {
				t.Errorf("missing %s", v.action)
			}
		}
		// A privilege change.
		if r := do(t, admin1, "PUT", base+"/admin/roles/"+f.one(`SELECT id::text FROM roles WHERE code = 'F27_ROLE'`)+"/permissions",
			map[string]any{"permissions": map[string][]string{"sales.invoice": {"VIEW"}}}, nil); r.st != 200 {
			t.Fatalf("save permissions: %d %s", r.st, r.body)
		}
		if count(`SELECT count(*)::text FROM security_incidents WHERE kind = 'privilege_change'`) < 1 {
			t.Fatal("no privilege_change incident")
		}
		// Many exports in ten minutes: that user's exports pause for 15 minutes, then start again.
		for i := 0; i < 20; i++ {
			export := []string{export, base + "/finance/journals/export", base + "/hr/employees/export", base + "/sales/invoices/export", base + "/purchase/bills/export"}[i%5]
			if r := do(t, admin2, "GET", export, nil, nil); r.st != 200 {
				t.Fatalf("export %d: %d %s", i+1, r.st, r.body)
			}
		}
		for _, path := range []string{"/finance/journals/export", "/sales/invoices/export", "/purchase/bills/export", "/hr/employees/export", "/payroll/runs/" + f.company.String() + "/esi", "/inventory/items/export", "/sales/invoices/" + f.company.String() + "/pdf"} {
			if got := do(t, admin2, "GET", base+path, nil, nil); got.st != 429 {
				t.Errorf("paused %s status %d", path, got.st)
			}
		}
		r := do(t, admin2, "GET", export, nil, nil)
		if r.st != 429 || !strings.Contains(r.body, "exports_paused") || !strings.Contains(r.body, "IST") {
			t.Fatalf("21st export: %d %s", r.st, r.body)
		}
		if r := do(t, admin1, "GET", export, nil, nil); r.st != 200 {
			t.Fatalf("another user's export: %d", r.st)
		}
		originalAdmins, originalMail := notifier.Admins, notifier.Mail
		notifier.Admins = func(context.Context) ([]string, error) { return nil, nil }
		if err := notifier.Once(f.ctx); err == nil {
			t.Fatal("empty recipients marked sent")
		}
		notifier.Admins = originalAdmins
		cfg := f.cfg
		cfg.SMTP.Host = ""
		notifier.Mail = auth.NewMailer(cfg)
		if err := notifier.Once(f.ctx); err == nil {
			t.Fatal("log-only sender marked sent")
		}
		if count(`SELECT count(*)::text FROM security_incidents WHERE kind='export_burst' AND notified_at IS NULL`) != 1 {
			t.Fatal("missing pending incident")
		}
		notifier.Mail = originalMail
		if err := notifier.Once(f.ctx); err != nil {
			t.Fatal(err)
		}
		m := f.mail.wait("superadmin2"+f25Domain, "Many exports")
		if m == "" || !strings.Contains(m, "Account locked") || !strings.Contains(m, "IST") {
			t.Fatalf("incident mail: %q", m)
		}
		if n := count(`SELECT count(*)::text FROM security_incidents WHERE notified_at IS NULL`); n != 0 {
			t.Fatalf("%d incidents not marked sent", n)
		}
		f.run(`UPDATE security_incidents SET restricted_until = now() - interval '1 second' WHERE kind = 'export_burst'`)
		if r := do(t, admin2, "GET", export, nil, nil); r.st != 200 {
			t.Fatalf("export after the pause ended: %d", r.st)
		}
	})

	t.Run("incident closure is audited, privileged, and idempotent", func(t *testing.T) {
		raw, err := os.ReadFile("../../../docs/F27_AUDIT.md")
		if err != nil {
			t.Fatal(err)
		}
		_, tail, ok := strings.Cut(strings.ReplaceAll(string(raw), "\r", ""), "-- F27 closure statement\n")
		if !ok {
			t.Fatal("no closure runbook")
		}
		statement, _, ok := strings.Cut(tail, ";\n")
		if !ok {
			t.Fatal("no statement terminator")
		}
		id, _ := strconv.ParseInt(f.one(`SELECT min(id)::text FROM security_incidents WHERE notified_at IS NOT NULL`), 10, 64)
		for i, key := range []string{"plain", "superadmin", "superadmin"} {
			tag, err := f.pool.Exec(f.ctx, statement, id, f.ids[key], "SYNTHETIC-27")
			if err != nil || tag.RowsAffected() != []int64{0, 1, 0}[i] {
				t.Fatalf("closure attempt %d: %v %v", i, tag, err)
			}
		}
	})
	t.Run("6 partial replay with a concurrent publisher", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "audit-spool.jsonl")
		first := `{"Action":"probe.first","At":"2026-01-02T03:04:05Z","Result":"success","requestId":"original-1"}`
		second := `{"Action":"probe.second","At":"2026-01-02T03:04:06Z","Result":"failed","requestId":"original-2"}`
		if err := os.WriteFile(file, []byte(first+"\n"+second+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		wrapper := &interruptReplay{Execer: f.pool, dir: dir}
		if n, err := audit.Reconcile(f.ctx, wrapper, dir); n != 1 || !errors.Is(err, errInterrupted) {
			t.Fatalf("first pass %d %v", n, err)
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.pending.jsonl"))
		if len(files) != 1 {
			t.Fatalf("other process files %d", len(files))
		}
		body, err := os.ReadFile(files[0])
		if err != nil || strings.Contains(string(body), "do-not-retain") || !strings.Contains(string(body), "[redacted]") {
			t.Fatal("spool redaction failed")
		}
		if n, err := audit.Reconcile(f.ctx, f.pool, dir); n != 2 || err != nil {
			t.Fatalf("retry %d %v", n, err)
		}
		if count(`SELECT count(*)::text FROM audit_log WHERE action LIKE 'probe.%'`) != 3 || count(`SELECT count(*)::text FROM audit_log WHERE request_id='original-2' AND result='failed' AND at='2026-01-02T03:04:06Z'`) != 1 {
			t.Fatal("lost or duplicate event")
		}
	})
	t.Run("7 file operation outcome and pending download", func(t *testing.T) {
		path := filepath.Join(f.cfg.BackupDir, "synthetic.dump")
		url := base + "/admin/backups/synthetic.dump"
		if err := os.WriteFile(path, []byte("synthetic-file"), 0600); err != nil {
			t.Fatal(err)
		}
		// Pause precisely at the pre-action audit INSERT on this disposable database.
		blocked := func(cl *http.Client, method, path string, whileWaiting func()) res {
			tx, err := f.pool.Begin(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(f.ctx)
			if _, err = tx.Exec(f.ctx, "LOCK TABLE audit_log IN SHARE MODE"); err != nil {
				t.Fatal(err)
			}
			ch := make(chan res, 1)
			go func() { ch <- do(t, cl, method, path, nil, nil) }()
			end := time.Now().Add(8 * time.Second)
			for count(`SELECT count(*)::text FROM pg_locks WHERE relation='audit_log'::regclass AND NOT granted AND mode='RowExclusiveLock'`) == 0 {
				select {
				case got := <-ch:
					t.Fatalf("request finished early: %d", got.st)
				default:
				}
				if time.Now().After(end) {
					t.Fatal("no pending INSERT")
				}
				time.Sleep(10 * time.Millisecond)
			}
			whileWaiting()
			if err := tx.Commit(f.ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-ch:
				return got
			case <-time.After(10 * time.Second):
				t.Fatal("request stalled")
			}
			return res{}
		}
		got := blocked(admin1, "DELETE", url, func() {
			if err := os.Rename(path, path+".held"); err != nil {
				t.Fatal(err)
			}
		})
		if got.st != 404 || count(`SELECT count(*)::text FROM audit_log WHERE action='backup.deleted'`) != 0 || count(`SELECT count(*)::text FROM audit_log WHERE action='backup.delete_failed' AND result='failed'`) != 1 {
			t.Fatalf("failed deletion evidence: %d", got.st)
		}
		if err := os.Rename(path+".held", path); err != nil {
			t.Fatal(err)
		}
		if ok := do(t, admin1, "GET", url+"/download", nil, nil); ok.st != 200 || ok.body != "synthetic-file" {
			t.Fatalf("control download: %d", ok.st)
		}
		got = blocked(admin1, "GET", url+"/download", func() { f.run(`UPDATE sessions SET revoked_at=now() WHERE user_id=$1`, f.ids["superadmin"]) })
		if got.st != 409 || strings.Contains(got.body, "synthetic-file") {
			t.Errorf("revoked pending download: %d", got.st)
		}
		if count(`SELECT count(*)::text FROM audit_log WHERE action='backup.downloaded'`) != 1 || count(`SELECT count(*)::text FROM audit_log WHERE action='backup.download_failed'`) != 1 {
			t.Error("pending download outcome not separated")
		}
		f.run(`UPDATE security_incidents SET restricted_until=now()-interval '1 second' WHERE kind='export_burst'`)
		if ok := do(t, admin2, "DELETE", url, nil, nil); ok.st != 204 {
			t.Fatal(ok.st)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) || count(`SELECT count(*)::text FROM audit_log WHERE action='backup.deleted'`) != 1 {
			t.Fatal("successful deletion state")
		}
	})
}

var errInterrupted = errors.New("simulated interruption")

type interruptReplay struct {
	audit.Execer
	dir string
	n   int
}

func (w *interruptReplay) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	w.n++
	if w.n == 2 {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestF27Publisher$")
		cmd.Env = append(os.Environ(), "F27_CHILD_DIRECTORY="+w.dir)
		if err := cmd.Run(); err != nil {
			return pgconn.CommandTag{}, err
		}
		return pgconn.CommandTag{}, errInterrupted
	}
	return w.Execer.Exec(ctx, sql, args...)
}

type unavailableAudit struct{}

func (unavailableAudit) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("do-not-retain")
}
func TestF27Publisher(t *testing.T) {
	if dir := os.Getenv("F27_CHILD_DIRECTORY"); dir != "" {
		audit.SetSpoolDir(dir)
		audit.Write(context.Background(), unavailableAudit{}, audit.Entry{Action: "probe.concurrent", Details: map[string]any{"records": []map[string]string{{"access_token": "do-not-retain"}}}})
	}
}
