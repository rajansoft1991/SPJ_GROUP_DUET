package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/apicontract"
	"spjerp/internal/auth"
	"spjerp/internal/config"
	"spjerp/internal/readiness"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestFoundationContract (F13) serves the real API on a disposable database and calls every
// endpoint of internal/apicontract/contract.json (identity, context, permissions, health, sign-in,
// passwords, two-step sign-in and sessions) as users who may, may not, are not signed in or ask
// outside their scope, and on the same router with an unreachable database. Every answer must be one the contract declares, with a body that
// matches its schema field for field, every declared status and error code must be reached, and
// no call may change a table other than those its endpoint declares (none, for a refusal).
func TestFoundationContract(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	pc, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: url, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "F13 contract test"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", url)
	t.Setenv("JWT_SECRET", "f13-contract-test-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false // admin two-step sign-in (on by default since B05 F25) is covered by f25_signin_db_test.go
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	if st := srv.ready.Check(ctx); !st.Ready {
		t.Fatalf("the API is not ready on the test database: %+v", st.Reasons)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()

	c, err := apicontract.Load("../../internal/apicontract/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	w := seedContractWorld(t, pool)

	const password = "Synthetic-Contract-Pass-1"
	login := func(email string) *http.Client {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": password}, nil)
		if st != http.StatusOK {
			t.Fatalf("login %s: %d %s", email, st, body)
		}
		return cl
	}
	clients := map[string]*http.Client{"anonymous": {}}
	for _, u := range []string{"member", "branchOnly", "noGrant", "mustChange", "needsMFA", "ended"} {
		clients[u] = login(w.email[u])
	}
	clients["garbage"] = &http.Client{Transport: bearer{"not-a-token"}}
	// Devices of "flow", which signs in during the test.
	for _, d := range []string{"flow", "flow2", "flowMFA", "flowMFA2"} {
		jar, _ := cookiejar.New(nil)
		clients[d] = &http.Client{Jar: jar}
	}
	// The session of "ended" is revoked after it signed in, as a sign-out elsewhere would.
	if _, err := pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1`, w.user["ended"]); err != nil {
		t.Fatal(err)
	}

	prefs := map[string]any{"theme": "dark", "accent": "teal", "layout": "horizontal", "sidebarCollapsed": true, "density": "compact", "radius": "small"}
	badPrefs := map[string]any{"theme": "purple", "accent": "teal", "layout": "horizontal", "sidebarCollapsed": true, "density": "compact", "radius": "small"}
	perm := func(company uuid.UUID) string { return "/c/" + company.String() + "/me/permissions" }

	reached := map[string]bool{}
	// run makes one call, checks the answer against the contract and the tables it changed, and
	// returns the body.
	run := func(k tc) []byte {
		t.Helper()
		e := c.Endpoint(k.endpoint)
		if e == nil {
			t.Fatalf("%s: no endpoint %s in the contract", k.name, k.endpoint)
		}
		if !apicontract.Matches(k.path, e.Path) || k.method != e.Method {
			t.Fatalf("%s: %s %s is not endpoint %s", k.name, k.method, k.path, e.ID)
		}
		base := k.base
		if base == "" {
			base = ts.URL
		}
		cl := clients[k.who]
		if cl == nil {
			t.Fatalf("%s: no client %s", k.name, k.who)
		}
		before := snapshot(t, pool)
		st, raw := call(t, cl, base, k.method, k.path, k.body, k.hdr)
		after := snapshot(t, pool)
		if st != k.status {
			t.Errorf("%s: status %d, want %d: %s", k.name, st, k.status, raw)
			return raw
		}
		resp := e.Response(st)
		if resp == nil {
			t.Errorf("%s: status %d is not in the contract for %s", k.name, st, e.ID)
			return raw
		}
		key := fmt.Sprintf("%s %d", e.ID, st)
		if resp.Schema == "" {
			if len(raw) != 0 {
				t.Errorf("%s: the contract says no body, got %s", k.name, raw)
			}
		} else {
			var v any
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Errorf("%s: body is not JSON: %s", k.name, raw)
				return raw
			}
			for _, p := range c.ValidateSchema(resp.Schema, v, "$") {
				t.Errorf("%s: %s", k.name, p)
			}
			if k.code != "" {
				got, _ := v.(map[string]any)["error"].(map[string]any)["code"].(string)
				if got != k.code {
					t.Errorf("%s: error code %q, want %q", k.name, got, k.code)
				}
				key += " " + got
			}
		}
		reached[key] = true
		allowed := map[string]bool{}
		if st < 300 {
			for _, tb := range e.Writes {
				allowed[tb] = true
			}
		}
		for _, tb := range resp.Writes {
			allowed[tb] = true
		}
		for _, tb := range changed(before, after) {
			if !allowed[tb] {
				t.Errorf("%s: changed table %s, which %s does not declare for status %d", k.name, tb, e.ID, st)
			}
		}
		return raw
	}
	runAll := func(cases []tc) {
		t.Helper()
		for _, k := range cases {
			run(k)
		}
	}
	// signedOut is the same refusal from every session endpoint: no token, not a token, a revoked
	// session.
	signedOut := func(endpoint, method, path string, body any) []tc {
		return []tc{
			{name: endpoint + ": not signed in", endpoint: endpoint, who: "anonymous", method: method, path: path, body: body, status: 401, code: "unauthenticated"},
			{name: endpoint + ": not a token", endpoint: endpoint, who: "garbage", method: method, path: path, body: body, status: 401, code: "token_expired"},
			{name: endpoint + ": session revoked", endpoint: endpoint, who: "ended", method: method, path: path, body: body, status: 401, code: "session_ended"},
		}
	}
	noXHR := map[string]string{"X-Requested-With": ""}
	csrf := func(endpoint, who, method, path string, body any) tc {
		return tc{name: endpoint + ": cross-site post", endpoint: endpoint, who: who, method: method, path: path, body: body, hdr: noXHR, status: 403, code: "csrf"}
	}

	// Identity, preferences and company context (substep 1).
	runAll([]tc{
		{name: "me: allowed", endpoint: "me", who: "member", method: "GET", path: "/me", status: 200},
		{name: "me: no grant still reads itself, with no companies", endpoint: "me", who: "noGrant", method: "GET", path: "/me", status: 200},
		{name: "me: password change pending", endpoint: "me", who: "mustChange", method: "GET", path: "/me", status: 200},

		{name: "preferences: allowed", endpoint: "me.preferences.put", who: "member", method: "PUT", path: "/me/preferences", body: prefs, status: 200},
		{name: "preferences: value outside the list", endpoint: "me.preferences.put", who: "member", method: "PUT", path: "/me/preferences", body: badPrefs, status: 400, code: "bad_request"},
		{name: "preferences: unknown field", endpoint: "me.preferences.put", who: "member", method: "PUT", path: "/me/preferences", body: map[string]any{"theme": "dark", "department": "x"}, status: 400, code: "bad_request"},
		csrf("me.preferences.put", "member", "PUT", "/me/preferences", prefs),

		{name: "permissions: allowed", endpoint: "company.me.permissions", who: "member", method: "GET", path: perm(w.a1), status: 200},
		{name: "permissions: allowed in an own branch", endpoint: "company.me.permissions", who: "branchOnly", method: "GET", path: perm(w.a1), hdr: map[string]string{"X-Branch-ID": w.br1.String()}, status: 200},
		{name: "permissions: another branch of the company", endpoint: "company.me.permissions", who: "branchOnly", method: "GET", path: perm(w.a1), hdr: map[string]string{"X-Branch-ID": w.br2.String()}, status: 403, code: "no_branch_access"},
		{name: "permissions: another group's company", endpoint: "company.me.permissions", who: "member", method: "GET", path: perm(w.b1), status: 403, code: "no_access"},
		{name: "permissions: another group's branch named", endpoint: "company.me.permissions", who: "member", method: "GET", path: perm(w.a1), hdr: map[string]string{"X-Branch-ID": w.brB.String()}, status: 403, code: "no_branch_access"},
		{name: "permissions: no grant", endpoint: "company.me.permissions", who: "noGrant", method: "GET", path: perm(w.a1), status: 403, code: "no_access"},
		{name: "permissions: password change pending", endpoint: "company.me.permissions", who: "mustChange", method: "GET", path: perm(w.a1), status: 403, code: "password_change_required"},
		{name: "permissions: two-step setup pending", endpoint: "company.me.permissions", who: "needsMFA", method: "GET", path: perm(w.a1), status: 403, code: "mfa_setup_required"},
		{name: "permissions: company id not a UUID", endpoint: "company.me.permissions", who: "member", method: "GET", path: "/c/not-a-uuid/me/permissions", status: 404, code: "not_found"},
	})
	runAll(signedOut("me", "GET", "/me", nil))
	runAll(signedOut("me.preferences.put", "PUT", "/me/preferences", prefs))
	runAll(signedOut("company.me.permissions", "GET", perm(w.a1), nil))

	// Health (substep 2): all three answer on a ready API.
	runAll([]tc{
		{name: "live", endpoint: "health.live", who: "anonymous", method: "GET", path: "/health/live", status: 200},
		{name: "ready", endpoint: "health.ready", who: "anonymous", method: "GET", path: "/health/ready", status: 200},
		{name: "health", endpoint: "health", who: "anonymous", method: "GET", path: "/health", status: 200},
	})

	// Sign-in. "flow" and "flow2" are two devices of one user who signs in during the test.
	creds := func(email, pw string) map[string]string { return map[string]string{"email": email, "password": pw} }
	flowEmail := w.email["flow"]
	runAll([]tc{
		{name: "login: empty fields", endpoint: "auth.login", who: "anonymous", method: "POST", path: "/auth/login", body: creds("", ""), status: 400, code: "bad_request"},
		{name: "login: unknown field", endpoint: "auth.login", who: "anonymous", method: "POST", path: "/auth/login", body: map[string]any{"email": flowEmail, "password": password, "remember": true}, status: 400, code: "bad_request"},
		csrf("auth.login", "anonymous", "POST", "/auth/login", creds(flowEmail, password)),
		{name: "login: wrong password", endpoint: "auth.login", who: "anonymous", method: "POST", path: "/auth/login", body: creds(flowEmail, "Not-The-Password-9"), status: 401, code: "invalid_credentials"},
		{name: "login: unknown email", endpoint: "auth.login", who: "anonymous", method: "POST", path: "/auth/login", body: creds("nobody."+w.tag+"@example.invalid", password), status: 401, code: "invalid_credentials"},
		{name: "login: locked account", endpoint: "auth.login", who: "anonymous", method: "POST", path: "/auth/login", body: creds(w.email["locked"], password), status: 423, code: "account_locked"},
		{name: "login: signed in", endpoint: "auth.login", who: "flow", method: "POST", path: "/auth/login", body: creds(flowEmail, password), status: 200},
		{name: "login: signed in on a second device", endpoint: "auth.login", who: "flow2", method: "POST", path: "/auth/login", body: creds(flowEmail, password), status: 200},

		{name: "refresh: new cookies", endpoint: "auth.refresh", who: "flow", method: "POST", path: "/auth/refresh", status: 200},
		{name: "refresh: no refresh cookie", endpoint: "auth.refresh", who: "anonymous", method: "POST", path: "/auth/refresh", status: 401, code: "session_ended"},
		csrf("auth.refresh", "flow", "POST", "/auth/refresh", nil),
	})

	// Sessions: the user sees and ends only their own.
	raw := run(tc{name: "sessions: own list", endpoint: "me.sessions", who: "flow", method: "GET", path: "/me/sessions", status: 200})
	var list struct {
		Sessions []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	var other string
	for _, s := range list.Sessions {
		if !s.Current {
			other = s.ID
		}
	}
	if len(list.Sessions) != 2 || other == "" {
		t.Fatalf("flow should see its two sessions, one of them current: %s", raw)
	}
	var memberSession string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM sessions WHERE user_id = $1 AND revoked_at IS NULL LIMIT 1`, w.user["member"]).Scan(&memberSession); err != nil {
		t.Fatal(err)
	}
	runAll([]tc{
		{name: "sessions: password change pending", endpoint: "me.sessions", who: "mustChange", method: "GET", path: "/me/sessions", status: 403, code: "password_change_required"},
		{name: "sessions: two-step setup pending", endpoint: "me.sessions", who: "needsMFA", method: "GET", path: "/me/sessions", status: 403, code: "mfa_setup_required"},
		{name: "end session: id not a UUID", endpoint: "me.sessions.delete", who: "flow", method: "DELETE", path: "/me/sessions/not-a-uuid", status: 404, code: "not_found"},
		{name: "end session: unknown id", endpoint: "me.sessions.delete", who: "flow", method: "DELETE", path: "/me/sessions/" + uuid.NewString(), status: 404, code: "not_found"},
		{name: "end session: another user's session", endpoint: "me.sessions.delete", who: "flow", method: "DELETE", path: "/me/sessions/" + memberSession, status: 404, code: "not_found"},
		csrf("me.sessions.delete", "flow", "DELETE", "/me/sessions/"+other, nil),
		{name: "end session: password change pending", endpoint: "me.sessions.delete", who: "mustChange", method: "DELETE", path: "/me/sessions/" + other, status: 403, code: "password_change_required"},
		{name: "end session: two-step setup pending", endpoint: "me.sessions.delete", who: "needsMFA", method: "DELETE", path: "/me/sessions/" + other, status: 403, code: "mfa_setup_required"},
		{name: "end session: own other device", endpoint: "me.sessions.delete", who: "flow", method: "DELETE", path: "/me/sessions/" + other, status: 204},

		{name: "logout: session already ended elsewhere", endpoint: "auth.logout", who: "flow2", method: "POST", path: "/auth/logout", status: 204},
		{name: "logout: no session", endpoint: "auth.logout", who: "anonymous", method: "POST", path: "/auth/logout", status: 204},
		csrf("auth.logout", "flow", "POST", "/auth/logout", nil),
	})
	runAll(signedOut("me.sessions", "GET", "/me/sessions", nil))
	runAll(signedOut("me.sessions.delete", "DELETE", "/me/sessions/"+other, nil))
	if st, raw := call(t, clients["flow2"], ts.URL, "GET", "/me", nil, nil); st != http.StatusUnauthorized {
		t.Errorf("the ended device still reads /me: %d %s", st, raw)
	}

	// Two-step sign-in settings, on "flow".
	pwOnly := map[string]string{"password": password}
	runAll([]tc{
		{name: "two-step state: off", endpoint: "me.mfa", who: "flow", method: "GET", path: "/me/mfa", status: 200},
		{name: "two-step state: setup pending is still readable", endpoint: "me.mfa", who: "needsMFA", method: "GET", path: "/me/mfa", status: 200},
		{name: "two-step state: password change pending", endpoint: "me.mfa", who: "mustChange", method: "GET", path: "/me/mfa", status: 403, code: "password_change_required"},

		{name: "setup: unknown field", endpoint: "me.mfa.setup", who: "flow", method: "POST", path: "/me/mfa/setup", body: map[string]any{"password": password, "phone": "x"}, status: 400, code: "bad_request"},
		csrf("me.mfa.setup", "flow", "POST", "/me/mfa/setup", pwOnly),
		{name: "setup: password change pending", endpoint: "me.mfa.setup", who: "mustChange", method: "POST", path: "/me/mfa/setup", body: pwOnly, status: 403, code: "password_change_required"},
		{name: "setup: wrong password", endpoint: "me.mfa.setup", who: "flow", method: "POST", path: "/me/mfa/setup", body: map[string]string{"password": "Not-The-Password-9"}, status: 422, code: "wrong_password"},
	})
	runAll(signedOut("me.mfa", "GET", "/me/mfa", nil))
	runAll(signedOut("me.mfa.setup", "POST", "/me/mfa/setup", pwOnly))
	raw = run(tc{name: "setup: started", endpoint: "me.mfa.setup", who: "flow", method: "POST", path: "/me/mfa/setup", body: pwOnly, status: 200})
	var setup struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(raw, &setup); err != nil || setup.Secret == "" {
		t.Fatalf("setup answer: %s", raw)
	}
	now := time.Now()
	wrong := "000000"
	for _, d := range []int64{-1, 0, 1} {
		if totp(t, setup.Secret, now, d) == wrong {
			wrong = "999999"
		}
	}
	codeOnly := func(code string) map[string]string { return map[string]string{"code": code} }
	runAll([]tc{
		{name: "enable: no setup started", endpoint: "me.mfa.enable", who: "noGrant", method: "POST", path: "/me/mfa/enable", body: codeOnly("123456"), status: 409, code: "mfa_not_started"},
		{name: "enable: wrong code", endpoint: "me.mfa.enable", who: "flow", method: "POST", path: "/me/mfa/enable", body: codeOnly(wrong), status: 422, code: "invalid_code"},
		{name: "enable: unknown field", endpoint: "me.mfa.enable", who: "flow", method: "POST", path: "/me/mfa/enable", body: map[string]any{"code": wrong, "x": 1}, status: 400, code: "bad_request"},
		csrf("me.mfa.enable", "flow", "POST", "/me/mfa/enable", codeOnly(wrong)),
		{name: "enable: password change pending", endpoint: "me.mfa.enable", who: "mustChange", method: "POST", path: "/me/mfa/enable", body: codeOnly(wrong), status: 403, code: "password_change_required"},
	})
	runAll(signedOut("me.mfa.enable", "POST", "/me/mfa/enable", codeOnly(wrong)))
	raw = run(tc{name: "enable: on", endpoint: "me.mfa.enable", who: "flow", method: "POST", path: "/me/mfa/enable", body: codeOnly(totp(t, setup.Secret, time.Now(), 0)), status: 200})
	var rc struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	if err := json.Unmarshal(raw, &rc); err != nil || len(rc.RecoveryCodes) != 10 {
		t.Fatalf("enable answer: %s", raw)
	}
	pwCode := func(pw, code string) map[string]string { return map[string]string{"password": pw, "code": code} }
	runAll([]tc{
		{name: "setup: already on", endpoint: "me.mfa.setup", who: "flow", method: "POST", path: "/me/mfa/setup", body: pwOnly, status: 409, code: "mfa_on"},
		{name: "enable: already on", endpoint: "me.mfa.enable", who: "flow", method: "POST", path: "/me/mfa/enable", body: codeOnly(wrong), status: 409, code: "mfa_on"},
		{name: "two-step state: on", endpoint: "me.mfa", who: "flow", method: "GET", path: "/me/mfa", status: 200},

		{name: "recovery codes: wrong password", endpoint: "me.mfa.recovery-codes", who: "flow", method: "POST", path: "/me/mfa/recovery-codes", body: pwCode("Not-The-Password-9", rc.RecoveryCodes[0]), status: 422, code: "wrong_password"},
		{name: "recovery codes: wrong code", endpoint: "me.mfa.recovery-codes", who: "flow", method: "POST", path: "/me/mfa/recovery-codes", body: pwCode(password, wrong), status: 422, code: "invalid_code"},
		{name: "recovery codes: two-step off", endpoint: "me.mfa.recovery-codes", who: "noGrant", method: "POST", path: "/me/mfa/recovery-codes", body: pwCode(password, wrong), status: 409, code: "mfa_off"},
		{name: "recovery codes: unknown field", endpoint: "me.mfa.recovery-codes", who: "flow", method: "POST", path: "/me/mfa/recovery-codes", body: map[string]any{"password": password, "code": wrong, "x": 1}, status: 400, code: "bad_request"},
		csrf("me.mfa.recovery-codes", "flow", "POST", "/me/mfa/recovery-codes", pwCode(password, wrong)),
		{name: "recovery codes: password change pending", endpoint: "me.mfa.recovery-codes", who: "mustChange", method: "POST", path: "/me/mfa/recovery-codes", body: pwCode(password, wrong), status: 403, code: "password_change_required"},
	})
	runAll(signedOut("me.mfa.recovery-codes", "POST", "/me/mfa/recovery-codes", pwCode(password, wrong)))
	raw = run(tc{name: "recovery codes: replaced", endpoint: "me.mfa.recovery-codes", who: "flow", method: "POST", path: "/me/mfa/recovery-codes", body: pwCode(password, rc.RecoveryCodes[0]), status: 200})
	if err := json.Unmarshal(raw, &rc); err != nil || len(rc.RecoveryCodes) != 10 {
		t.Fatalf("recovery codes answer: %s", raw)
	}

	// Sign-in with two-step on: password, then a code against the challenge.
	challengeFor := func(who string) string {
		t.Helper()
		raw := run(tc{name: "login: two-step challenge", endpoint: "auth.login", who: who, method: "POST", path: "/auth/login", body: creds(flowEmail, password), status: 200})
		var r struct {
			MFARequired bool   `json:"mfaRequired"`
			Challenge   string `json:"challenge"`
		}
		if err := json.Unmarshal(raw, &r); err != nil || !r.MFARequired || r.Challenge == "" {
			t.Fatalf("login with two-step on: %s", raw)
		}
		return r.Challenge
	}
	verify := func(ch, code string) map[string]string { return map[string]string{"challenge": ch, "code": code} }
	ch := challengeFor("flowMFA")
	runAll([]tc{
		{name: "verify: no code", endpoint: "auth.mfa.verify", who: "flowMFA", method: "POST", path: "/auth/mfa/verify", body: verify(ch, ""), status: 400, code: "bad_request"},
		csrf("auth.mfa.verify", "flowMFA", "POST", "/auth/mfa/verify", verify(ch, wrong)),
		{name: "verify: unknown challenge", endpoint: "auth.mfa.verify", who: "flowMFA", method: "POST", path: "/auth/mfa/verify", body: verify("not-a-challenge", wrong), status: 401, code: "challenge_expired"},
		{name: "verify: wrong code", endpoint: "auth.mfa.verify", who: "flowMFA", method: "POST", path: "/auth/mfa/verify", body: verify(ch, wrong), status: 401, code: "invalid_code"},
		{name: "verify: recovery code", endpoint: "auth.mfa.verify", who: "flowMFA", method: "POST", path: "/auth/mfa/verify", body: verify(ch, rc.RecoveryCodes[0]), status: 200},
		{name: "verify: challenge already used", endpoint: "auth.mfa.verify", who: "flowMFA", method: "POST", path: "/auth/mfa/verify", body: verify(ch, rc.RecoveryCodes[0]), status: 401, code: "challenge_expired"},
		{name: "logout: signed out", endpoint: "auth.logout", who: "flowMFA", method: "POST", path: "/auth/logout", status: 204},
	})
	if st, _ := call(t, clients["flowMFA"], ts.URL, "GET", "/me", nil, nil); st != http.StatusUnauthorized {
		t.Errorf("after logout the device still reads /me: %d", st)
	}
	ch = challengeFor("flowMFA2")
	run(tc{name: "verify: recovery code already used", endpoint: "auth.mfa.verify", who: "flowMFA2", method: "POST", path: "/auth/mfa/verify", body: verify(ch, rc.RecoveryCodes[0]), status: 401, code: "invalid_code"})
	if _, err := pool.Exec(ctx, `UPDATE users SET locked_until = now() + interval '1 hour' WHERE id = $1`, w.user["flow"]); err != nil {
		t.Fatal(err)
	}
	run(tc{name: "verify: account locked meanwhile", endpoint: "auth.mfa.verify", who: "flowMFA2", method: "POST", path: "/auth/mfa/verify", body: verify(ch, rc.RecoveryCodes[1]), status: 423, code: "account_locked"})
	if _, err := pool.Exec(ctx, `UPDATE users SET locked_until = NULL WHERE id = $1`, w.user["flow"]); err != nil {
		t.Fatal(err)
	}

	// Turning two-step sign-in off.
	if _, err := pool.Exec(ctx, `UPDATE users SET mfa_required = true WHERE id = $1`, w.user["flow"]); err != nil {
		t.Fatal(err)
	}
	run(tc{name: "disable: required for this user", endpoint: "me.mfa.disable", who: "flow", method: "POST", path: "/me/mfa/disable", body: pwCode(password, rc.RecoveryCodes[2]), status: 409, code: "mfa_required"})
	if _, err := pool.Exec(ctx, `UPDATE users SET mfa_required = false WHERE id = $1`, w.user["flow"]); err != nil {
		t.Fatal(err)
	}
	runAll([]tc{
		{name: "disable: already off", endpoint: "me.mfa.disable", who: "noGrant", method: "POST", path: "/me/mfa/disable", body: pwCode(password, wrong), status: 409, code: "mfa_off"},
		{name: "disable: wrong password", endpoint: "me.mfa.disable", who: "flow", method: "POST", path: "/me/mfa/disable", body: pwCode("Not-The-Password-9", rc.RecoveryCodes[2]), status: 422, code: "wrong_password"},
		{name: "disable: wrong code", endpoint: "me.mfa.disable", who: "flow", method: "POST", path: "/me/mfa/disable", body: pwCode(password, wrong), status: 422, code: "invalid_code"},
		{name: "disable: unknown field", endpoint: "me.mfa.disable", who: "flow", method: "POST", path: "/me/mfa/disable", body: map[string]any{"password": password, "code": wrong, "x": 1}, status: 400, code: "bad_request"},
		csrf("me.mfa.disable", "flow", "POST", "/me/mfa/disable", pwCode(password, wrong)),
		{name: "disable: password change pending", endpoint: "me.mfa.disable", who: "mustChange", method: "POST", path: "/me/mfa/disable", body: pwCode(password, wrong), status: 403, code: "password_change_required"},
	})
	runAll(signedOut("me.mfa.disable", "POST", "/me/mfa/disable", pwCode(password, wrong)))
	run(tc{name: "disable: off", endpoint: "me.mfa.disable", who: "flow", method: "POST", path: "/me/mfa/disable", body: pwCode(password, rc.RecoveryCodes[2]), status: 204})

	// Passwords.
	const newPassword = "Synthetic-Contract-Pass-2"
	change := func(cur, next string) map[string]string {
		return map[string]string{"currentPassword": cur, "newPassword": next}
	}
	runAll([]tc{
		{name: "change password: wrong current", endpoint: "auth.change-password", who: "flow", method: "POST", path: "/auth/change-password", body: change("Not-The-Password-9", newPassword), status: 422, code: "wrong_password"},
		{name: "change password: too weak", endpoint: "auth.change-password", who: "flow", method: "POST", path: "/auth/change-password", body: change(password, "abc"), status: 422, code: "weak_password"},
		{name: "change password: same as now", endpoint: "auth.change-password", who: "flow", method: "POST", path: "/auth/change-password", body: change(password, password), status: 422, code: "password_reused"},
		{name: "change password: unknown field", endpoint: "auth.change-password", who: "flow", method: "POST", path: "/auth/change-password", body: map[string]any{"currentPassword": password, "newPassword": newPassword, "x": 1}, status: 400, code: "bad_request"},
		csrf("auth.change-password", "flow", "POST", "/auth/change-password", change(password, newPassword)),
		{name: "change password: changed", endpoint: "auth.change-password", who: "flow", method: "POST", path: "/auth/change-password", body: change(password, newPassword), status: 200},
	})
	runAll(signedOut("auth.change-password", "POST", "/auth/change-password", change(password, newPassword)))

	emailOnly := func(e string) map[string]string { return map[string]string{"email": e} }
	runAll([]tc{
		{name: "forgot: known account", endpoint: "auth.forgot-password", who: "anonymous", method: "POST", path: "/auth/forgot-password", body: emailOnly(w.email["resetMe"]), status: 202},
		{name: "forgot: unknown account, same answer", endpoint: "auth.forgot-password", who: "anonymous", method: "POST", path: "/auth/forgot-password", body: emailOnly("nobody." + w.tag + "@example.invalid"), status: 202},
		{name: "forgot: not an email", endpoint: "auth.forgot-password", who: "anonymous", method: "POST", path: "/auth/forgot-password", body: emailOnly("not-an-email"), status: 400, code: "bad_request"},
		csrf("auth.forgot-password", "anonymous", "POST", "/auth/forgot-password", emailOnly(w.email["resetMe"])),
	})
	// A reset link with a token the test knows, stored the way the service stores it (a hash).
	resetToken := "synthetic-contract-reset-" + w.tag
	sum := sha256.Sum256([]byte(resetToken))
	if _, err := pool.Exec(ctx, `INSERT INTO password_reset_tokens (id, user_id, token_hash, purpose, expires_at) VALUES ($1, $2, $3, 'reset', now() + interval '30 minutes')`,
		uuid.New(), w.user["resetMe"], sum[:]); err != nil {
		t.Fatal(err)
	}
	tokenOnly := map[string]string{"token": resetToken}
	reset := func(tok, pw string) map[string]string { return map[string]string{"token": tok, "password": pw} }
	runAll([]tc{
		{name: "reset link: valid", endpoint: "auth.reset-password.verify", who: "anonymous", method: "POST", path: "/auth/reset-password/verify", body: tokenOnly, status: 200},
		{name: "reset link: unknown", endpoint: "auth.reset-password.verify", who: "anonymous", method: "POST", path: "/auth/reset-password/verify", body: map[string]string{"token": "not-a-token"}, status: 400, code: "invalid_token"},
		{name: "reset link: unknown field", endpoint: "auth.reset-password.verify", who: "anonymous", method: "POST", path: "/auth/reset-password/verify", body: map[string]any{"token": resetToken, "x": 1}, status: 400, code: "bad_request"},
		csrf("auth.reset-password.verify", "anonymous", "POST", "/auth/reset-password/verify", tokenOnly),

		{name: "reset: too weak", endpoint: "auth.reset-password", who: "anonymous", method: "POST", path: "/auth/reset-password", body: reset(resetToken, "abc"), status: 422, code: "weak_password"},
		{name: "reset: same as now", endpoint: "auth.reset-password", who: "anonymous", method: "POST", path: "/auth/reset-password", body: reset(resetToken, password), status: 422, code: "password_reused"},
		{name: "reset: unknown token", endpoint: "auth.reset-password", who: "anonymous", method: "POST", path: "/auth/reset-password", body: reset("not-a-token", newPassword), status: 400, code: "invalid_token"},
		{name: "reset: unknown field", endpoint: "auth.reset-password", who: "anonymous", method: "POST", path: "/auth/reset-password", body: map[string]any{"token": resetToken, "password": newPassword, "x": 1}, status: 400, code: "bad_request"},
		csrf("auth.reset-password", "anonymous", "POST", "/auth/reset-password", reset(resetToken, newPassword)),
		{name: "reset: password set", endpoint: "auth.reset-password", who: "anonymous", method: "POST", path: "/auth/reset-password", body: reset(resetToken, newPassword), status: 200},
		{name: "reset link: used up", endpoint: "auth.reset-password.verify", who: "anonymous", method: "POST", path: "/auth/reset-password/verify", body: tokenOnly, status: 400, code: "invalid_token"},
	})
	if st, _ := call(t, &http.Client{}, ts.URL, "POST", "/auth/login", creds(w.email["resetMe"], newPassword), nil); st != 200 {
		t.Errorf("sign-in with the reset password: %d", st)
	}

	// Rate limits, last, because they hold for the rest of the minute. Each limiter is used until it
	// refuses, and the next call is checked.
	exhaust := func(name, method, path string, body any) {
		t.Helper()
		for i := 0; i < 40; i++ {
			if st, _ := call(t, &http.Client{}, ts.URL, method, path, body, nil); st == http.StatusTooManyRequests {
				return
			}
		}
		t.Fatalf("%s never answered 429", name)
	}
	nobody := "nobody." + w.tag + "@example.invalid"
	// The sign-in limit by address (20 a minute) is what the member's call below must meet. Each try
	// uses a new unknown email, so the per-email limit (10 in 15 minutes) cannot answer first and the
	// address limit is reached however slowly the password checks run (on a slow or large test
	// database the earlier sign-ins of this test may fall outside the minute).
	for i := 0; ; i++ {
		if i == 40 {
			t.Fatal("login by address never answered 429")
		}
		addr := fmt.Sprintf("nobody%d.%s@example.invalid", i, w.tag)
		if st, _ := call(t, &http.Client{}, ts.URL, "POST", "/auth/login", creds(addr, password), nil); st == http.StatusTooManyRequests {
			break
		}
	}
	exhaust("login", "POST", "/auth/login", creds(nobody, password))
	exhaust("forgot", "POST", "/auth/forgot-password", emailOnly(nobody))
	exhaust("verify", "POST", "/auth/mfa/verify", verify("not-a-challenge", wrong))
	runAll([]tc{
		{name: "login: too many attempts", endpoint: "auth.login", who: "anonymous", method: "POST", path: "/auth/login", body: creds(w.email["member"], password), status: 429, code: "rate_limited"},
		{name: "forgot: too many requests", endpoint: "auth.forgot-password", who: "anonymous", method: "POST", path: "/auth/forgot-password", body: emailOnly(w.email["member"]), status: 429, code: "rate_limited"},
		{name: "verify: too many attempts", endpoint: "auth.mfa.verify", who: "anonymous", method: "POST", path: "/auth/mfa/verify", body: verify("not-a-challenge", wrong), status: 429, code: "rate_limited"},
	})

	// Not ready: the same router on a database it cannot reach. /health/live still answers; every
	// other route is refused with 503 before it reads a token or a body.
	dead, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	dead.Close()
	deadSrv, err := newServer(cfg, dead, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	deadSrv.ready.Check(ctx)
	deadTS := httptest.NewServer(deadSrv.router)
	defer deadTS.Close()
	runAll([]tc{
		{name: "live: database unreachable", endpoint: "health.live", who: "anonymous", method: "GET", path: "/health/live", status: 200, base: deadTS.URL},
		{name: "ready: database unreachable", endpoint: "health.ready", who: "anonymous", method: "GET", path: "/health/ready", status: 503, base: deadTS.URL},
		{name: "health: database unreachable", endpoint: "health", who: "anonymous", method: "GET", path: "/health", status: 503, code: "db_down", base: deadTS.URL},
	})
	for _, e := range c.Endpoints {
		if strings.HasPrefix(e.ID, "health") {
			continue
		}
		path := strings.NewReplacer("{companyID}", w.a1.String(), "{sessionID}", uuid.NewString()).Replace(e.Path)
		run(tc{name: e.ID + ": not ready", endpoint: e.ID, who: "member", method: e.Method, path: path, body: map[string]string{}, status: 503, code: "not_ready", base: deadTS.URL})
	}

	// The other reasons /health reports, from the real readiness handlers with simulated probes
	// (a schema behind or ahead of this build, unfinished data updates, a restore): reaching them
	// on a real database is the job of internal/readiness's database tests.
	for _, r := range []struct {
		code       string
		schema     error
		restoring  bool
		incomplete bool
	}{
		{"schema_missing", fmt.Errorf("%w: the database has no SPJ_GROUP_DUET schema yet", release.ErrNotReady), false, false},
		{"release_pending", fmt.Errorf("%w: the schema is at version 41 and this build needs 42", release.ErrNotReady), false, false},
		{"backfill_pending", fmt.Errorf("%w: the historical data updates for this build (version 3) have not finished", release.ErrNotReady), false, false},
		{"schema_newer", fmt.Errorf("%w: it has migration 99", release.ErrNewerDatabase), false, false},
		{"schema_unreadable", errors.New("synthetic read failure"), false, false},
		{"restoring", nil, true, false},
		{"restore_incomplete", nil, false, true},
	} {
		m := readiness.New(readiness.Probes{
			Ping:       func(context.Context) error { return nil },
			Schema:     func(context.Context) error { return r.schema },
			Restoring:  func() bool { return r.restoring },
			Incomplete: func(context.Context) bool { return r.incomplete },
		}, 0)
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v1/health", m.Health)
		mux.HandleFunc("/api/v1/health/ready", m.Ready)
		sim := httptest.NewServer(mux)
		runAll([]tc{
			{name: "health: " + r.code + " (simulated probe)", endpoint: "health", who: "anonymous", method: "GET", path: "/health", status: 503, code: r.code, base: sim.URL},
			{name: "ready: " + r.code + " (simulated probe)", endpoint: "health.ready", who: "anonymous", method: "GET", path: "/health/ready", status: 503, base: sim.URL},
		})
		sim.Close()
	}

	// Every declared answer is exercised, so the contract holds no promise the test never checks.
	// A code the contract hands to another test (coveredBy) is the only exception.
	for _, e := range c.Endpoints {
		for _, r := range e.Responses {
			keys := []string{fmt.Sprintf("%s %d", e.ID, r.Status)}
			if len(r.Codes) > 0 {
				keys = nil
				for _, code := range r.Codes {
					if r.CoveredBy[code] == "" {
						keys = append(keys, fmt.Sprintf("%s %d %s", e.ID, r.Status, code))
					}
				}
			}
			for _, k := range keys {
				if !reached[k] {
					t.Errorf("declared answer %q was never reached", k)
				}
			}
		}
	}

	// The saved preferences come back on the next read.
	_, raw = call(t, clients["member"], ts.URL, "GET", "/me", nil, nil)
	var me struct {
		User struct {
			Preferences map[string]any `json:"preferences"`
		} `json:"user"`
		Companies []struct {
			ID string `json:"id"`
		} `json:"companies"`
	}
	if err := json.Unmarshal(raw, &me); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(me.User.Preferences) != fmt.Sprint(prefs) {
		t.Errorf("preferences after save = %v, want %v", me.User.Preferences, prefs)
	}
	// The member sees its own company and never the other group's.
	if len(me.Companies) != 1 || me.Companies[0].ID != w.a1.String() {
		t.Errorf("member's companies = %+v, want only %s", me.Companies, w.a1)
	}
}

// tc is one call of the contract test.
type tc struct {
	name, endpoint, who, method, path string
	body                              any
	hdr                               map[string]string
	status                            int
	code                              string
	base                              string // another server; empty is the live one
}

// totp is RFC 6238 (HMAC-SHA1, 6 digits, 30 seconds) for the secret the setup answer shows.
func totp(t *testing.T, secret string, at time.Time, offset int64) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		t.Fatalf("secret %q: %v", secret, err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30+offset))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	h := m.Sum(nil)
	o := h[len(h)-1] & 0x0f
	v := (uint32(h[o])&0x7f)<<24 | uint32(h[o+1])<<16 | uint32(h[o+2])<<8 | uint32(h[o+3])
	return fmt.Sprintf("%06d", v%1000000)
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// needsRequestIdentity is a create that the API refuses without a UUID Idempotency-Key.
func needsRequestIdentity(path string) bool {
	p := strings.Split(path, "?")[0]
	for _, suffix := range []string{
		"/finance/journals", "/finance/payments",
		"/sales/invoices", "/purchase/bills",
		"/sales/quotations", "/sales/orders", "/purchase/orders",
		"/sales/credit-notes", "/purchase/debit-notes",
		"/purchase/receipts",
		"/inventory/adjustments", "/inventory/transfers", "/inventory/pack-conversions",
		"/sales/delivery-challans", "/inventory/godown-transfers",
		"/intercompany/pairs",
		"/manufacturing/boms",
		"/sales/customers", "/purchase/suppliers", "/inventory/items",
		"/hr/employees",
		"/masters/parties",
		"/finance/accounts",
		"/hr/leave/types",
		"/hr/leave",
	} {
		if strings.HasSuffix(p, suffix) {
			return true
		}
	}
	return false
}

// call sends one request with the X-Requested-With header the client always sends (hdr can
// blank it) and returns the status and body.
func call(t *testing.T, cl *http.Client, base, method, path string, body any, hdr map[string]string) (int, []byte) {
	t.Helper()
	status, data, _ := callWithRequestID(t, cl, base, method, path, body, hdr)
	return status, data
}

func callWithRequestID(t *testing.T, cl *http.Client, base, method, path string, body any, hdr map[string]string) (int, []byte, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, base+"/api/v1"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	if method == http.MethodPost && needsRequestIdentity(path) {
		if _, ok := hdr["Idempotency-Key"]; !ok {
			cp := make(map[string]string, len(hdr)+1)
			for k, v := range hdr {
				cp[k] = v
			}
			cp["Idempotency-Key"] = uuid.NewString()
			hdr = cp
		}
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header.Get("X-Request-ID")
}

// snapshot fingerprints every table in the public schema.
func snapshot(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		tables = append(tables, n)
	}
	rows.Close()
	out := map[string]string{}
	for _, n := range tables {
		var h *string
		q := fmt.Sprintf(`SELECT md5(string_agg(x::text, ',' ORDER BY x::text)) FROM %q x`, n)
		if err := pool.QueryRow(ctx, q).Scan(&h); err != nil {
			t.Fatalf("fingerprint %s: %v", n, err)
		}
		if h != nil {
			out[n] = *h
		} else {
			out[n] = ""
		}
	}
	return out
}

func changed(a, b map[string]string) []string {
	var out []string
	for k, v := range b {
		if a[k] != v {
			out = append(out, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

type contractWorld struct {
	a1, b1        uuid.UUID // a company in group A and one in group B
	br1, br2, brB uuid.UUID // two branches of a1, one of b1
	user          map[string]uuid.UUID
	email         map[string]string
	tag           string // makes codes and emails unique on a shared test database
}

func seedContractWorld(t *testing.T, pool *pgxpool.Pool) contractWorld {
	t.Helper()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	tag := uuid.NewString()[:6]
	gA, gB := uuid.New(), uuid.New()
	w := contractWorld{a1: uuid.New(), b1: uuid.New(), br1: uuid.New(), br2: uuid.New(), brB: uuid.New(), user: map[string]uuid.UUID{}, tag: tag}
	// Group codes are unique across the database, so each group takes a free 4-character code;
	// company, location and branch codes are scoped to their group or company (CODE-LOCK-01).
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic contract group A')`, gA, freeGroupCode(t, pool))
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic contract group B')`, gB, freeGroupCode(t, pool))
	for _, co := range []struct {
		id, g uuid.UUID
		code  string
	}{{w.a1, gA, "CTA1"}, {w.b1, gB, "CTB1"}} {
		insertCompany(t, pool, co.id, co.g, co.code, "Synthetic "+co.code, uuid.Nil)
		exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory')`, co.id)
	}
	for _, b := range []struct {
		id, company, group uuid.UUID
		code               string
	}{{w.br1, w.a1, gA, "BR01"}, {w.br2, w.a1, gA, "BR02"}, {w.brB, w.b1, gB, "BRB1"}} {
		loc := uuid.New()
		exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $4)`, loc, b.group, b.code, "Synthetic location "+b.code)
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $5, 'branch', '{}')`,
			b.id, b.company, loc, b.code, "Synthetic branch "+b.code)
	}
	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, gA, "CTVIEW"+tag)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'inventory.item' AND a.code = 'VIEW'`, role)
	hash, err := auth.HashPassword("Synthetic-Contract-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	emails := map[string]string{}
	for _, u := range []struct {
		name, grant string
		mustChange  bool
		mfa         bool
	}{
		{"member", "company", false, false},
		{"branchOnly", "branch", false, false},
		{"noGrant", "", false, false},
		{"mustChange", "company", true, false},
		{"needsMFA", "company", false, true},
		{"ended", "company", false, false},
		{"flow", "company", false, false},
		{"resetMe", "company", false, false},
		{"locked", "company", false, false},
	} {
		id := uuid.New()
		emails[u.name] = strings.ToLower(u.name) + "." + tag + "@example.invalid"
		exec(`INSERT INTO users (id, email, full_name, password_hash, must_change_password, mfa_required) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, emails[u.name], "Synthetic "+u.name, hash, u.mustChange, u.mfa)
		switch u.grant {
		case "company":
			exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, role, w.a1)
		case "branch":
			exec(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), id, role, w.br1)
		}
		w.user[u.name] = id
	}
	exec(`UPDATE users SET locked_until = now() + interval '1 hour' WHERE id = $1`, w.user["locked"])
	w.email = emails
	return w
}
