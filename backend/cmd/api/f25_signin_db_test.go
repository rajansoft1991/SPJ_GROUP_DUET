package main

// B05 F25: sign-in, recovery and session limits, end to end through the real router on a
// disposable PostgreSQL database with synthetic users, and a local mail sink (no real mail).
// Owner decisions of 2026-12-17 (docs/B05_OWNER_DECISIONS.md): two-step sign-in compulsory for
// privileged users, optional for everyone else, controlled emergency recovery; sign-out after
// 15 minutes without activity and no session longer than 8 hours.

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

type f25Fixture struct {
	t        *testing.T
	ctx      context.Context
	pool     *pgxpool.Pool
	ts       *httptest.Server
	cfg      config.Config
	mail     *f25Mail
	password string
	ids      map[string]uuid.UUID
	company  uuid.UUID
}

const f25Domain = "@f25.example.invalid"

func newF25Fixture(t *testing.T, seedBeforeRelease ...func(string, uuid.UUID)) *f25Fixture {
	t.Helper()
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Close(context.Background()) })
	name := "f25_signin_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	companyID := uuid.New()
	for _, seed := range seedBeforeRelease {
		seed(dbURL, companyID)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F25 sign-in"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &f25Fixture{t: t, ctx: ctx, pool: pool, password: "Synthetic-F25-Pass-1", ids: map[string]uuid.UUID{}}
	f.mail = startF25Mail(t)

	g, cat, sub, ty := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.run(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'SYNG', 'Synthetic F25 group')`, g)
	f.run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'F25_TRADE', 'Synthetic trade')`, cat, g)
	f.run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'F25_GOODS', 'Synthetic goods')`, sub, cat)
	f.run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'F25_RETAIL', 'Synthetic retail')`, ty, sub)
	f.run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules`, cat)
	f.company = companyID
	insertCompany(t, pool, f.company, g, "CF25", "Synthetic Firm F25", ty)

	// Roles: one per privileged kind in the owner's list, and an ordinary one.
	role := func(code string, perms string) uuid.UUID {
		id := uuid.New()
		f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, id, g, code)
		f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
			SELECT $1, r.id, a.id FROM resources r, actions a WHERE `+perms, id)
		return id
	}
	roles := map[string]uuid.UUID{
		"useradmin":    role("F25_USER_ADMIN", `r.code = 'admin.user' AND a.code IN ('VIEW', 'READ', 'EDIT')`),
		"payapprover":  role("F25_PAY_APPROVER", `r.code = 'finance.payment' AND a.code IN ('VIEW', 'READ', 'APPROVE')`),
		"payrolladmin": role("F25_PAYROLL", `r.code = 'payroll.run' AND a.code IN ('VIEW', 'READ', 'EDIT')`),
		"hradmin":      role("F25_HR_ADMIN", `r.code = 'hr.employee' AND a.code IN ('VIEW', 'READ', 'EDIT')`),
		"plain":        role("F25_CLERK", `r.code IN ('sales.invoice', 'finance.payment', 'hr.employee', 'admin.user') AND a.code IN ('VIEW', 'READ')`),
		"plain2":       uuid.Nil,
		"expiredadmin": uuid.Nil,
	}
	roles["plain2"] = roles["plain"]
	roles["expiredadmin"] = roles["useradmin"]
	hash, err := auth.HashPassword(f.password)
	if err != nil {
		t.Fatal(err)
	}
	for key, r := range roles {
		id := uuid.New()
		f.ids[key] = id
		f.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, id, key+f25Domain, "Synthetic "+key, hash)
		to := any(nil)
		if key == "expiredadmin" {
			to = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
		}
		f.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id, valid_from, valid_to) VALUES ($1, $2, $3, $4, '2000-01-01', $5::date)`,
			uuid.New(), id, r, f.company, to)
	}
	for _, key := range []string{"superadmin", "superadmin2"} {
		id := uuid.New()
		f.ids[key] = id
		f.run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, $2, $3, $4, true)`, id, key+f25Domain, "Synthetic "+key, hash)
	}

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "f25-signin-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", strconv.Itoa(f.mail.port))
	t.Setenv("MAIL_FROM", "SPJ F25 <f25@example.invalid>")
	for _, k := range []string{"MFA_FOR_ADMINS", "SESSION_IDLE_TIMEOUT", "REFRESH_TOKEN_TTL", "ACCESS_TOKEN_TTL"} {
		t.Setenv(k, "") // the shipped defaults, whatever the machine running the test has set
	}
	f.cfg, err = config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	f.restart()
	return f
}

// restart starts a fresh API on the same database, as after a deploy or on a second instance: the
// sign-in rate limits (20 a minute from one address) start again, everything else is in the
// database.
func (f *f25Fixture) restart() {
	f.t.Helper()
	if f.ts != nil {
		f.ts.Close()
	}
	srv, err := newServer(f.cfg, f.pool, time.Minute, "")
	if err != nil {
		f.t.Fatal(err)
	}
	f.ts = httptest.NewServer(srv.router)
	f.t.Cleanup(f.ts.Close)
}

func (f *f25Fixture) run(q string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, q, args...); err != nil {
		f.t.Fatalf("%v\n%s", err, q)
	}
}

func (f *f25Fixture) one(q string, args ...any) string {
	f.t.Helper()
	var s string
	if err := f.pool.QueryRow(f.ctx, q, args...).Scan(&s); err != nil {
		f.t.Fatalf("%v\n%s", err, q)
	}
	return s
}

// client is one browser: its own cookie jar.
func (f *f25Fixture) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func (f *f25Fixture) call(cl *http.Client, method, path string, body any) (int, map[string]any) {
	f.t.Helper()
	st, b := call(f.t, cl, f.ts.URL, method, path, body, nil)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m == nil {
		m = map[string]any{}
	}
	m["_raw"] = string(b)
	return st, m
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

// signIn signs in with the password only and fails the test unless that gives a session.
func (f *f25Fixture) signIn(key, password string) *http.Client {
	f.t.Helper()
	cl := f.client()
	st, m := f.call(cl, "POST", "/auth/login", map[string]string{"email": key + f25Domain, "password": password})
	if st != 200 || m["mfaRequired"] == true {
		f.t.Fatalf("sign-in %s: %d %s", key, st, m["_raw"])
	}
	return cl
}

func (f *f25Fixture) session(key string) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT id FROM sessions WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1`,
		f.ids[key]).Scan(&id); err != nil {
		f.t.Fatalf("session of %s: %v", key, err)
	}
	return id
}

func (f *f25Fixture) audits(key, action string) int {
	f.t.Helper()
	n, _ := strconv.Atoi(f.one(`SELECT count(*)::text FROM audit_log WHERE user_id = $1 AND action = $2`, f.ids[key], action))
	return n
}

func f25TOTP(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	s := m.Sum(nil)
	off := s[len(s)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(s[off:off+4])&0x7fffffff)%1_000_000)
}

func TestF25SignInAndRecovery(t *testing.T) {
	f := newF25Fixture(t)
	if !f.cfg.MFAForAdmins || f.cfg.IdleTimeout != 15*time.Minute || f.cfg.RefreshTTL != 8*time.Hour {
		t.Fatalf("shipped defaults: MFA for privileged %v, idle %s, longest session %s", f.cfg.MFAForAdmins, f.cfg.IdleTimeout, f.cfg.RefreshTTL)
	}
	secrets := []string{f.password}

	t.Run("1 privileged users must set up two-step sign-in; ordinary users need not", func(t *testing.T) {
		f.restart()
		want := map[string]bool{"superadmin": true, "useradmin": true, "payapprover": true, "payrolladmin": true, "hradmin": true,
			"plain": false, "plain2": false, "expiredadmin": false}
		for key, required := range want {
			cl := f.signIn(key, f.password)
			_, mfa := f.call(cl, "GET", "/me/mfa", nil)
			if mfa["required"] != required {
				t.Errorf("%s: /me/mfa required = %v, want %v", key, mfa["required"], required)
			}
			st, m := f.call(cl, "GET", "/me/sessions", nil)
			switch {
			case required && (st != 403 || errCode(m) != "mfa_setup_required"):
				t.Errorf("%s: before setup, /me/sessions gave %d %s; want 403 mfa_setup_required", key, st, m["_raw"])
			case !required && st != 200:
				t.Errorf("%s: ordinary user, /me/sessions gave %d %s", key, st, m["_raw"])
			}
			if required {
				if st, m := f.call(cl, "GET", "/c/"+f.company.String()+"/admin/users", nil); st != 403 || errCode(m) != "mfa_setup_required" {
					t.Errorf("%s: business route before setup gave %d %s", key, st, m["_raw"])
				}
			}
		}
	})

	var recovery []string
	var secret []byte
	t.Run("2 setup, code sign-in, no turning it off, recovery code once", func(t *testing.T) {
		f.restart()
		other := f.signIn("superadmin", f.password) // a second device, signed out by setup
		cl := f.signIn("superadmin", f.password)
		st, setup := f.call(cl, "POST", "/me/mfa/setup", map[string]string{"password": f.password})
		if st != 200 {
			t.Fatalf("setup: %d %s", st, setup["_raw"])
		}
		raw := strings.ReplaceAll(setup["secret"].(string), " ", "")
		var err error
		if secret, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(raw); err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, raw)
		step := time.Now().Unix() / 30
		st, en := f.call(cl, "POST", "/me/mfa/enable", map[string]string{"code": f25TOTP(secret, step)})
		if st != 200 {
			t.Fatalf("enable: %d %s", st, en["_raw"])
		}
		for _, c := range en["recoveryCodes"].([]any) {
			recovery = append(recovery, c.(string))
		}
		secrets = append(secrets, recovery...)
		if len(recovery) != 10 {
			t.Fatalf("recovery codes: %d", len(recovery))
		}
		if st, _ := f.call(cl, "GET", "/me/sessions", nil); st != 200 {
			t.Errorf("after setup the same device should work: %d", st)
		}
		if st, m := f.call(other, "GET", "/me", nil); st != 401 {
			t.Errorf("setup should sign other devices out: %d %s", st, m["_raw"])
		}
		if st, m := f.call(cl, "POST", "/me/mfa/disable", map[string]string{"password": f.password, "code": f25TOTP(secret, step+1)}); st != 409 || errCode(m) != "mfa_required" {
			t.Errorf("a privileged user turned two-step sign-in off: %d %s", st, m["_raw"])
		}
		// Password alone now gives only a step, not a session.
		fresh := f.client()
		st, m := f.call(fresh, "POST", "/auth/login", map[string]string{"email": "superadmin" + f25Domain, "password": f.password})
		if st != 200 || m["mfaRequired"] != true {
			t.Fatalf("password after setup: %d %s", st, m["_raw"])
		}
		if st, _ := f.call(fresh, "GET", "/me", nil); st != 401 {
			t.Errorf("the password step gave a session: %d", st)
		}
		if st, m := f.call(fresh, "POST", "/auth/mfa/verify", map[string]string{"challenge": m["challenge"].(string), "code": recovery[0]}); st != 200 {
			t.Fatalf("recovery code sign-in: %d %s", st, m["_raw"])
		}
		if st, _ := f.call(fresh, "GET", "/me/sessions", nil); st != 200 {
			t.Errorf("after the recovery code: %d", st)
		}
		if f.mail.wait("superadmin"+f25Domain, "recovery code was used") == "" {
			t.Error("no mail about the recovery code")
		}
		if n := f.one(`SELECT count(*)::text FROM audit_log WHERE user_id = $1 AND action = 'auth.login' AND details->>'mfa' = 'recovery'`, f.ids["superadmin"]); n != "1" {
			t.Errorf("recovery code sign-ins in the audit log: %s", n)
		}
		again := f.client()
		_, m = f.call(again, "POST", "/auth/login", map[string]string{"email": "superadmin" + f25Domain, "password": f.password})
		if st, _ := f.call(again, "POST", "/auth/mfa/verify", map[string]string{"challenge": m["challenge"].(string), "code": recovery[0]}); st == 200 {
			t.Error("a recovery code worked twice")
		}
	})

	t.Run("3 emergency recovery from the server console", func(t *testing.T) {
		f.restart()
		svc := auth.NewService(f.pool, f.cfg, auth.NewMailer(f.cfg))
		if err := svc.EmergencyResetMFA(f.ctx, "superadmin"+f25Domain, "Synthetic operator", "short"); err == nil {
			t.Error("a reset without a proper reason was accepted")
		}
		if err := svc.EmergencyResetMFA(f.ctx, "nobody"+f25Domain, "Synthetic operator", "lost phone and recovery codes"); err == nil {
			t.Error("a reset for an unknown email was accepted")
		}
		live := f.client()
		_, m := f.call(live, "POST", "/auth/login", map[string]string{"email": "superadmin" + f25Domain, "password": f.password})
		if st, m := f.call(live, "POST", "/auth/mfa/verify", map[string]string{"challenge": m["challenge"].(string), "code": recovery[1]}); st != 200 {
			t.Fatalf("sign-in before reset: %d %s", st, m["_raw"])
		}
		if err := svc.EmergencyResetMFA(f.ctx, "SuperAdmin"+f25Domain, "Synthetic operator", "lost phone and recovery codes, ticket F25-1"); err != nil {
			t.Fatal(err)
		}
		if st, _ := f.call(live, "GET", "/me", nil); st != 401 {
			t.Errorf("emergency reset left a session working: %d", st)
		}
		if f.audits("superadmin", "auth.mfa_emergency_reset") != 1 {
			t.Error("emergency reset not in the audit log once")
		}
		if by := f.one(`SELECT details->>'by' FROM audit_log WHERE user_id = $1 AND action = 'auth.mfa_emergency_reset'`, f.ids["superadmin"]); by != "Synthetic operator" {
			t.Errorf("audit by = %q", by)
		}
		if f.mail.wait("superadmin"+f25Domain, "Emergency reset") == "" {
			t.Error("no mail about the emergency reset")
		}
		cl := f.signIn("superadmin", f.password) // the requirement stays: set up again first
		if st, m := f.call(cl, "GET", "/me/sessions", nil); st != 403 || errCode(m) != "mfa_setup_required" {
			t.Errorf("after emergency reset: %d %s", st, m["_raw"])
		}
		if st, _ := f.call(f.client(), "POST", "/auth/mfa/verify", map[string]string{"challenge": "x", "code": recovery[2]}); st == 200 {
			t.Error("an old recovery code worked after the reset")
		}
	})

	t.Run("CR1 privileged exception and legacy session", func(t *testing.T) {
		f.restart()
		c := f.signIn("plain2", f.password)
		uid := f.ids["plain2"]
		f.run("INSERT INTO user_permission_overrides(user_id,company_id,resource_id,action_id,effect,reason) SELECT $1,$2,r.id,a.id,'allow','B05 test' FROM resources r, actions a WHERE r.code='finance.payment' AND a.code='APPROVE'", uid, f.company)
		if st, _ := f.call(c, "GET", "/me/sessions", nil); st != 403 {
			t.Errorf("granted privileged exception without MFA: %d", st)
		}
		f.run("UPDATE user_permission_overrides SET expires_at=now()-interval '1 hour' WHERE user_id=$1", uid)
		if st, _ := f.call(c, "GET", "/me/sessions", nil); st != 200 {
			t.Errorf("expired exception still active: %d", st)
		}
		f.run("DELETE FROM user_permission_overrides WHERE user_id=$1", uid)
		f.run("UPDATE sessions SET created_at=now()-interval '9 hours',expires_at=now()+interval '5 days' WHERE id=$1", f.session("plain2"))
		for _, v := range [][2]string{{"GET", "/me"}, {"POST", "/auth/refresh"}} {
			if st, _ := f.call(c, v[0], v[1], nil); st != 401 {
				t.Errorf("old absolute expiry ignored: %d", st)
			}
		}
	})
	t.Run("4 idle sign-out after 15 minutes, on any request and on renewal", func(t *testing.T) {
		f.restart()
		cl := f.signIn("plain", f.password)
		sid := f.session("plain")
		f.run(`UPDATE sessions SET last_used_at = now() - interval '14 minutes' WHERE id = $1`, sid)
		if st, _ := f.call(cl, "GET", "/me", nil); st != 200 {
			t.Fatalf("14 minutes idle should still work: %d", st)
		}
		if touched := f.one(`SELECT (last_used_at > now() - interval '1 minute')::text FROM sessions WHERE id = $1`, sid); touched != "true" {
			t.Error("a request did not count as activity")
		}
		f.run(`UPDATE sessions SET last_used_at = now() - interval '16 minutes' WHERE id = $1`, sid)
		st, m := f.call(cl, "GET", "/me", nil)
		if st != 401 || errCode(m) != "session_ended" {
			t.Errorf("16 minutes idle: %d %s", st, m["_raw"])
		}
		if st, _ := f.call(cl, "POST", "/auth/refresh", nil); st != 401 {
			t.Errorf("renewal after the idle sign-out: %d", st)
		}
		if f.one(`SELECT (revoked_at IS NOT NULL)::text FROM sessions WHERE id = $1`, sid) != "true" {
			t.Error("the idle session was not ended")
		}
		// Renewal alone (an open tab coming back) is refused too.
		cl2 := f.signIn("plain", f.password)
		sid2 := f.session("plain")
		f.run(`UPDATE sessions SET last_used_at = now() - interval '16 minutes' WHERE id = $1`, sid2)
		if st, _ := f.call(cl2, "POST", "/auth/refresh", nil); st != 401 {
			t.Errorf("renewal of an idle session: %d", st)
		}
		if n := f.audits("plain", "auth.session_idle_timeout"); n != 2 {
			t.Errorf("idle sign-outs in the audit log: %d, want 2", n)
		}
	})

	t.Run("5 no session longer than 8 hours, renewal never extends it", func(t *testing.T) {
		f.restart()
		cl := f.signIn("plain", f.password)
		sid := f.session("plain")
		life := f.one(`SELECT round(extract(epoch FROM expires_at - created_at))::text FROM sessions WHERE id = $1`, sid)
		if s, _ := strconv.Atoi(life); s < 8*3600-60 || s > 8*3600+60 {
			t.Errorf("session lifetime %s seconds, want 8 hours", life)
		}
		before := f.one(`SELECT expires_at::text FROM sessions WHERE id = $1`, sid)
		if st, _ := f.call(cl, "POST", "/auth/refresh", nil); st != 200 {
			t.Fatalf("renewal: %d", st)
		}
		if after := f.one(`SELECT expires_at::text FROM sessions WHERE id = $1`, sid); after != before {
			t.Errorf("renewal moved the end of the session from %s to %s", before, after)
		}
		f.run(`UPDATE sessions SET expires_at = now() - interval '1 second' WHERE id = $1`, sid)
		if st, _ := f.call(cl, "GET", "/me", nil); st != 401 {
			t.Errorf("past 8 hours, a request still worked: %d", st)
		}
		if st, _ := f.call(cl, "POST", "/auth/refresh", nil); st != 401 {
			t.Errorf("past 8 hours, renewal still worked: %d", st)
		}
	})

	t.Run("6 forgotten password by mail, old links and old sessions", func(t *testing.T) {
		f.restart()
		before := f.signIn("plain2", f.password)
		if st, _ := f.call(f.client(), "POST", "/auth/forgot-password", map[string]string{"email": "nobody" + f25Domain}); st != 202 {
			t.Errorf("unknown email should get the same answer: %d", st)
		}
		for i := 0; i < 2; i++ {
			if st, m := f.call(f.client(), "POST", "/auth/forgot-password", map[string]string{"email": "plain2" + f25Domain}); st != 202 {
				t.Fatalf("forgot: %d %s", st, m["_raw"])
			}
		}
		links := f.mail.tokens("plain2"+f25Domain, 2)
		if len(links) != 2 {
			t.Fatalf("reset links received: %d", len(links))
		}
		secrets = append(secrets, links...)
		newPass := "Synthetic-F25-New-2"
		secrets = append(secrets, newPass)
		if st, m := f.call(f.client(), "POST", "/auth/reset-password", map[string]string{"token": links[1], "password": newPass}); st != 200 {
			t.Fatalf("reset: %d %s", st, m["_raw"])
		}
		for i, l := range links {
			if st, _ := f.call(f.client(), "POST", "/auth/reset-password", map[string]string{"token": l, "password": "Synthetic-F25-Other-3"}); st == 200 {
				t.Errorf("reset link %d worked after the reset", i+1)
			}
		}
		if st, _ := f.call(before, "GET", "/me", nil); st != 401 {
			t.Errorf("a session from before the reset still works: %d", st)
		}
		if st, _ := f.call(f.client(), "POST", "/auth/login", map[string]string{"email": "plain2" + f25Domain, "password": f.password}); st == 200 {
			t.Error("the old password still signs in")
		}
		f.signIn("plain2", newPass)
		if f.mail.wait("plain2"+f25Domain, "password was changed") == "" {
			t.Error("no mail saying the password was changed")
		}
		if len(f.mail.to("nobody"+f25Domain)) != 0 {
			t.Error("mail went to an unknown address")
		}
	})

	t.Run("7 changing the password keeps this device and ends the others", func(t *testing.T) {
		f.restart()
		a := f.signIn("plain", f.password)
		b := f.signIn("plain", f.password)
		newPass := "Synthetic-F25-Change-4"
		secrets = append(secrets, newPass)
		if st, m := f.call(a, "POST", "/auth/change-password", map[string]string{"currentPassword": f.password, "newPassword": newPass}); st != 200 {
			t.Fatalf("change: %d %s", st, m["_raw"])
		}
		if st, _ := f.call(a, "GET", "/me", nil); st != 200 {
			t.Errorf("the device that changed it was signed out: %d", st)
		}
		if st, _ := f.call(b, "GET", "/me", nil); st != 401 {
			t.Errorf("another device still works after a password change: %d", st)
		}
	})

	t.Run("8 two tabs renew at once; a stolen old token later ends the session", func(t *testing.T) {
		f.restart()
		c := f.client()
		st, _ := f.call(c, "POST", "/auth/login", map[string]string{"email": "hradmin" + f25Domain, "password": f.password})
		if st != 200 {
			t.Fatal(st)
		}
		u, _ := url.Parse(f.ts.URL + "/api/v1/auth/refresh")
		old := c.Jar.Cookies(u)
		tab2, _ := cookiejar.New(nil)
		tab2.SetCookies(u, old)
		t2 := &http.Client{Jar: tab2}
		if st, _ := f.call(c, "POST", "/auth/refresh", nil); st != 200 {
			t.Fatalf("tab 1 renewal: %d", st)
		}
		if st, _ := f.call(t2, "POST", "/auth/refresh", nil); st != 200 {
			t.Errorf("tab 2 renewing a moment later with the same token: %d", st)
		}
		sid := f.session("hradmin")
		f.run(`UPDATE sessions SET rotated_at = now() - interval '2 minutes', last_used_at = now() - interval '2 minutes' WHERE id = $1`, sid)
		if st, _ := f.call(c, "GET", "/me", nil); st != 200 {
			t.Fatalf("normal activity after rotation: %d", st)
		}
		thief, _ := cookiejar.New(nil)
		thief.SetCookies(u, old)
		if st, _ := f.call(&http.Client{Jar: thief}, "POST", "/auth/refresh", nil); st != 401 {
			t.Errorf("an old token used later still renewed: %d", st)
		}
		if f.one(`SELECT (revoked_at IS NOT NULL)::text FROM sessions WHERE id = $1`, sid) != "true" {
			t.Error("reuse of an old token did not end the session")
		}
		if f.audits("hradmin", "auth.refresh_token_reuse") != 1 {
			t.Error("token reuse not in the audit log")
		}
	})

	t.Run("9 shared device: sign out, then a second user", func(t *testing.T) {
		f.restart()
		cl := f.client()
		if st, _ := f.call(cl, "POST", "/auth/login", map[string]string{"email": "expiredadmin" + f25Domain, "password": f.password}); st != 200 {
			t.Fatal(st)
		}
		u, _ := url.Parse(f.ts.URL + "/api/v1/auth/refresh")
		first := cl.Jar.Cookies(u)
		au, _ := url.Parse(f.ts.URL + "/api/v1/me")
		firstAccess := cl.Jar.Cookies(au)
		if st, _ := f.call(cl, "POST", "/auth/logout", nil); st >= 300 {
			t.Fatalf("logout: %d", st)
		}
		if st, _ := f.call(cl, "GET", "/me", nil); st != 401 {
			t.Errorf("after sign-out the device still reads: %d", st)
		}
		replay, _ := cookiejar.New(nil)
		replay.SetCookies(u, first)
		replay.SetCookies(au, firstAccess)
		rc := &http.Client{Jar: replay}
		if st, _ := f.call(rc, "GET", "/me", nil); st != 401 {
			t.Errorf("the signed-out user's saved access token still works: %d", st)
		}
		if st, _ := f.call(rc, "POST", "/auth/refresh", nil); st != 401 {
			t.Errorf("the signed-out user's saved renewal token still works: %d", st)
		}
		if st, _ := f.call(cl, "POST", "/auth/login", map[string]string{"email": "payrolladmin" + f25Domain, "password": f.password}); st != 200 {
			t.Fatal(st)
		}
		_, me := f.call(cl, "GET", "/me", nil)
		if !strings.Contains(me["_raw"].(string), "payrolladmin"+f25Domain) || strings.Contains(me["_raw"].(string), "expiredadmin") {
			t.Errorf("second user on the device sees: %s", me["_raw"])
		}
	})

	t.Run("10 evidence holds no password, code, link token or secret", func(t *testing.T) {
		f.restart()
		var dump string
		if err := f.pool.QueryRow(f.ctx, `SELECT coalesce(string_agg(action || ' ' || coalesce(entity_id, '') || ' ' || details::text, E'\n'), '') FROM audit_log`).Scan(&dump); err != nil {
			t.Fatal(err)
		}
		for _, s := range secrets {
			if s != "" && strings.Contains(dump, s) {
				t.Errorf("the audit log holds a secret value (%d characters)", len(s))
			}
		}
		for _, a := range []string{"auth.login", "auth.login_failed", "auth.password_reset_requested", "auth.password_reset", "auth.password_changed",
			"auth.mfa_enabled", "auth.mfa_emergency_reset", "auth.session_idle_timeout", "auth.refresh_token_reuse", "auth.logout"} {
			if f.one(`SELECT count(*)::text FROM audit_log WHERE action = $1`, a) == "0" {
				t.Errorf("no %s in the audit log", a)
			}
		}
	})
}

// --- a local mail sink: no TLS, no authentication, kept in memory ---

type f25Mail struct {
	port int
	mu   sync.Mutex
	msgs []f25Msg
}

type f25Msg struct{ to, data string }

func startF25Mail(t *testing.T) *f25Mail {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	m := &f25Mail{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go m.serve(c)
		}
	}()
	return m
}

func (m *f25Mail) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	r := bufio.NewReader(c)
	w := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	w("220 f25.local ESMTP")
	var to []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"), strings.HasPrefix(cmd, "MAIL FROM:"), cmd == "RSET", cmd == "NOOP":
			w("250 OK")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			to = append(to, strings.Trim(strings.TrimSpace(line[8:]), "<>"))
			w("250 OK")
		case cmd == "DATA":
			// F27 local-only transport scenarios. No message body leaves this fixture.
			if len(to) > 0 && to[0] == "reject@example.invalid" {
				w("550 rejected")
				return
			}
			w("354 end with .")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(l, "\r\n") == "." {
					break
				}
				b.WriteString(l)
			}
			m.mu.Lock()
			for _, a := range to {
				m.msgs = append(m.msgs, f25Msg{to: strings.ToLower(a), data: b.String()})
			}
			m.mu.Unlock()
			if len(to) > 0 && to[0] == "unknown@example.invalid" {
				return
			}
			w("250 queued")
			if len(to) > 0 && to[0] == "noquit@example.invalid" {
				return
			}
			to = nil
		case cmd == "QUIT":
			w("221 bye")
			return
		default:
			w("502 not implemented")
		}
	}
}

func (m *f25Mail) to(addr string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, x := range m.msgs {
		if x.to == strings.ToLower(addr) {
			out = append(out, x.data)
		}
	}
	return out
}

// wait returns the first mail to addr containing want, waiting up to 10 seconds (mail is sent
// in the background).
func (m *f25Mail) wait(addr, want string) string {
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		for _, d := range m.to(addr) {
			if strings.Contains(d, want) {
				return d
			}
		}
	}
	return ""
}

var f25Token = regexp.MustCompile(`token=([A-Za-z0-9_\-]+)`)

// tokens waits for n reset links to addr and returns their tokens in the order sent.
func (m *f25Mail) tokens(addr string, n int) []string {
	var out []string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		out = out[:0]
		for _, d := range m.to(addr) {
			if g := f25Token.FindStringSubmatch(d); g != nil {
				out = append(out, g[1])
			}
		}
		if len(out) >= n {
			return out
		}
	}
	return out
}
