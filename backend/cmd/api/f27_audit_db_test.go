package main

// B05 F27: audit trail and security incidents, through the real router on a disposable database
// with synthetic users and a local mail sink. Owner decisions of 2026-12-17
// (docs/B05_OWNER_DECISIONS.md): audit kept at least 8 years, tamper-protected, Indian time,
// no secrets; incidents detected, notified and temporarily restricted, never a permanent lock; when
// the audit trail cannot be written, sensitive work stops with no partial change, reads go on,
// an alert goes out and the missed entries are reconciled.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"spjerp/internal/audit"
)

func TestF27AuditAndIncidents(t *testing.T) {
	f := newF25Fixture(t)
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
	}
	do := func(t *testing.T, cl *http.Client, method, path string, body any, hdr map[string]string) res {
		t.Helper()
		st, b := call(t, cl, f.ts.URL, method, path, body, hdr)
		return res{st, string(b)}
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

	t.Run("1 entries carry actor, time, scope, result and request; creator and editor kept apart", func(t *testing.T) {
		r := do(t, admin1, "POST", base+"/admin/roles", map[string]any{"code": "F27_ROLE", "name": "F27 role"}, map[string]string{"X-Request-Id": "f27-create-0001"})
		if r.st != 201 {
			t.Fatalf("create role: %d %s", r.st, r.body)
		}
		var created struct{ ID string }
		_ = json.Unmarshal([]byte(r.body), &created)
		if r := do(t, admin2, "PUT", base+"/admin/roles/"+created.ID, map[string]any{"name": "F27 role renamed"}, map[string]string{"X-Request-Id": "f27-edit-0002"}); r.st != 204 && r.st != 200 {
			t.Fatalf("edit role: %d %s", r.st, r.body)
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
		check("role.created", "superadmin", "f27-create-0001")
		check("role.updated", "superadmin2", "f27-edit-0002")

		do(t, f.client(), "POST", "/auth/login", map[string]string{"email": "plain2" + f25Domain, "password": "Wrong-Password-1"}, map[string]string{"X-Request-Id": "f27-bad-login"})
		if got := f.one(`SELECT result FROM audit_log WHERE request_id = 'f27-bad-login' AND action = 'auth.login_failed'`); got != "failed" {
			t.Fatalf("failed sign-in recorded as %s", got)
		}
	})

	t.Run("2 secrets never stored", func(t *testing.T) {
		audit.Write(f.ctx, f.pool, audit.Entry{Action: "f27.redaction_probe", Details: map[string]any{
			"password": "Synthetic-Secret-1", "resetToken": "tok-123", "otp": "123456", "nested": map[string]any{"clientSecret": "s3cr3t"}, "name": "kept"}})
		d := f.one(`SELECT details::text FROM audit_log WHERE action = 'f27.redaction_probe'`)
		for _, s := range []string{"Synthetic-Secret-1", "tok-123", "123456", "s3cr3t"} {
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
		b, err := os.ReadFile(filepath.Join(spool, "audit-spool.jsonl"))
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
			if r := do(t, admin2, "GET", export, nil, nil); r.st != 200 {
				t.Fatalf("export %d: %d %s", i+1, r.st, r.body)
			}
		}
		r := do(t, admin2, "GET", export, nil, nil)
		if r.st != 429 || !strings.Contains(r.body, "exports_paused") || !strings.Contains(r.body, "IST") {
			t.Fatalf("21st export: %d %s", r.st, r.body)
		}
		if r := do(t, admin1, "GET", export, nil, nil); r.st != 200 {
			t.Fatalf("another user's export: %d", r.st)
		}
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

}
