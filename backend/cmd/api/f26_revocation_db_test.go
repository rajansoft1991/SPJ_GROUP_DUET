package main

// B05 F26: permission changes and revocation. Two API servers (two caches) share one disposable
// PostgreSQL database, as two instances behind one address would; one browser's cookies reach
// both. Owner rule of 2026-12-17 (docs/B05_OWNER_DECISIONS.md): a revocation applies on the next
// protected request and within 60 seconds at most, across instances and sessions; sensitive work
// rechecks before it commits; open tabs, shared devices, stale sessions and restarts are covered.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

func TestF26Revocation(t *testing.T) {
	f := newF25Fixture(t)
	f.cfg.MFAForAdmins = false // two-step sign-in is F25's; here the admin signs in with a password
	server := func() *httptest.Server {
		srv, err := newServer(f.cfg, f.pool, time.Minute, "")
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(srv.router)
		t.Cleanup(ts.Close)
		return ts
	}
	a, b := server(), server()
	base := "/c/" + f.company.String()
	list := base + "/sales/invoices"
	pdf := base + "/sales/invoices/" + uuid.NewString() + "/pdf" // a download: 404 while allowed, 403 once not

	var group uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `SELECT group_id FROM companies WHERE id = $1`, f.company).Scan(&group); err != nil {
		t.Fatal(err)
	}
	role := uuid.New()
	f.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'F26_SALES_READER', 'F26_SALES_READER')`, role, group)
	f.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'sales.invoice' AND a.code IN ('VIEW', 'READ', 'PRINT')`, role)
	hash, err := auth.HashPassword(f.password)
	if err != nil {
		t.Fatal(err)
	}
	grants := map[string]uuid.UUID{}
	user := func(key string) {
		id, g := uuid.New(), uuid.New()
		f.ids[key], grants[key] = id, g
		f.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, id, key+f25Domain, "Synthetic "+key, hash)
		f.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id, valid_from) VALUES ($1, $2, $3, $4, '2000-01-01')`, g, id, role, f.company)
	}
	for _, k := range []string{"g1", "r1", "d1", "s1", "e1", "w1"} {
		user(k)
	}

	signIn := func(t *testing.T, ts *httptest.Server, key string) *http.Client {
		t.Helper()
		cl := f.client()
		st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": key + f25Domain, "password": f.password}, nil)
		if st != 200 {
			t.Fatalf("sign-in %s: %d %s", key, st, body)
		}
		return cl
	}
	status := func(t *testing.T, ts *httptest.Server, cl *http.Client, method, path string, body any) int {
		t.Helper()
		st, _ := call(t, cl, ts.URL, method, path, body, nil)
		return st
	}
	// warm makes both servers cache the user's rights, so a refusal afterwards is not a cold cache.
	warm := func(t *testing.T, cl *http.Client) {
		t.Helper()
		for _, ts := range []*httptest.Server{a, b} {
			if st := status(t, ts, cl, "GET", list, nil); st != 200 {
				t.Fatalf("before the change the list should open: %d", st)
			}
			if st := status(t, ts, cl, "GET", pdf, nil); st != 404 {
				t.Fatalf("before the change the download should reach the invoice lookup: %d", st)
			}
		}
	}
	admin := signIn(t, a, "superadmin")

	t.Run("1 grant removed on one server is refused on the other at once, list and download", func(t *testing.T) {
		cl := signIn(t, a, "g1")
		warm(t, cl)
		start := time.Now()
		if st := status(t, a, admin, "DELETE", base+"/admin/grants/"+grants["g1"].String(), nil); st != 204 && st != 200 {
			t.Fatalf("remove grant: %d", st)
		}
		for _, ts := range []*httptest.Server{b, a} {
			if st := status(t, ts, cl, "GET", list, nil); st != 403 {
				t.Fatalf("list after removal: %d, want 403", st)
			}
			if st := status(t, ts, cl, "GET", pdf, nil); st != 403 {
				t.Fatalf("download after removal: %d, want 403", st)
			}
		}
		t.Logf("refused on the other server on the next request, %s after the change", time.Since(start).Round(time.Millisecond))

		c := server() // a restart, or a third instance, starts with nothing cached
		if st := status(t, c, cl, "GET", list, nil); st != 403 {
			t.Fatalf("after restart: %d, want 403", st)
		}
	})

	t.Run("2 role permission removed on one server is refused on the other at once", func(t *testing.T) {
		cl := signIn(t, b, "r1")
		warm(t, cl)
		before := f.one(`SELECT perm_version::text FROM users WHERE id = $1`, f.ids["r1"])
		if st := status(t, a, admin, "PUT", base+"/admin/roles/"+role.String()+"/permissions",
			map[string]any{"permissions": map[string][]string{"finance.payment": {"VIEW"}}}); st != 200 {
			t.Fatalf("save role permissions: %d", st)
		}
		if after := f.one(`SELECT perm_version::text FROM users WHERE id = $1`, f.ids["r1"]); after == before {
			t.Fatal("holders of the role were not told to reload their rights")
		}
		for _, ts := range []*httptest.Server{b, a} {
			if st := status(t, ts, cl, "GET", list, nil); st != 403 {
				t.Fatalf("list after role change: %d, want 403", st)
			}
		}
		// Put the role back for the later checks.
		if st := status(t, a, admin, "PUT", base+"/admin/roles/"+role.String()+"/permissions",
			map[string]any{"permissions": map[string][]string{"sales.invoice": {"VIEW", "READ", "PRINT"}}}); st != 200 {
			t.Fatalf("restore role permissions: %d", st)
		}
		if st := status(t, b, cl, "GET", list, nil); st != 200 {
			t.Fatalf("after restoring the role: %d, want 200", st)
		}
	})

	t.Run("3 account turned off on one server ends every session on the other", func(t *testing.T) {
		tab := signIn(t, a, "d1")
		device2 := signIn(t, b, "d1")
		warm(t, tab)
		if st := status(t, a, admin, "PUT", base+"/admin/users/"+f.ids["d1"].String()+"/status", map[string]string{"status": "disabled"}); st != 204 && st != 200 {
			t.Fatalf("turn off: %d", st)
		}
		for _, cl := range []*http.Client{tab, device2} {
			if st := status(t, b, cl, "GET", list, nil); st != 401 {
				t.Fatalf("after turning off: %d, want 401", st)
			}
		}
	})

	t.Run("4 session ended from another device, open tabs and a shared device", func(t *testing.T) {
		laptop := signIn(t, a, "s1") // both tabs of one browser share its cookies
		phone := signIn(t, b, "s1")
		warm(t, laptop)
		var first uuid.UUID
		if err := f.pool.QueryRow(f.ctx, `SELECT id FROM sessions WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at LIMIT 1`, f.ids["s1"]).Scan(&first); err != nil {
			t.Fatal(err)
		}
		if st := status(t, a, phone, "DELETE", "/me/sessions/"+first.String(), nil); st != 204 && st != 200 {
			t.Fatalf("end the laptop's session: %d", st)
		}
		for i, ts := range []*httptest.Server{b, a} { // tab 1 on one server, tab 2 on the other
			if st := status(t, ts, laptop, "GET", list, nil); st != 401 {
				t.Fatalf("tab %d after its session ended: %d, want 401", i+1, st)
			}
		}
		if st := status(t, b, phone, "GET", list, nil); st != 200 {
			t.Fatalf("the phone's own session should go on: %d", st)
		}
		// Shared device: sign out, and the next person on that browser gets nothing.
		if st := status(t, a, phone, "POST", "/auth/logout", nil); st != 204 && st != 200 {
			t.Fatalf("logout: %d", st)
		}
		for _, ts := range []*httptest.Server{a, b} {
			if st := status(t, ts, phone, "GET", list, nil); st != 401 {
				t.Fatalf("after sign-out on a shared device: %d, want 401", st)
			}
		}
	})

	t.Run("4b sign-out without the refresh cookie still ends that session, and only that one", func(t *testing.T) {
		// DUET-FIX 12: a browser whose refresh cookie is gone signs out with its access token.
		cl := signIn(t, a, "w1")
		other := signIn(t, b, "w1") // the same person on another device
		u, _ := url.Parse(a.URL + "/api/v1/auth/logout")
		var access *http.Cookie
		for _, c := range cl.Jar.Cookies(u) {
			if c.Name == "access_token" {
				access = c
			}
		}
		if access == nil {
			t.Fatal("no access cookie after sign-in")
		}
		bare := f.client()
		api, _ := url.Parse(a.URL + "/api/")
		bare.Jar.SetCookies(api, []*http.Cookie{{Name: "access_token", Value: access.Value, Path: "/api"}})
		if st := status(t, a, bare, "GET", list, nil); st != 200 {
			t.Fatalf("access cookie alone before sign-out: %d", st)
		}
		if st := status(t, a, bare, "POST", "/auth/logout", nil); st != 204 && st != 200 {
			t.Fatalf("logout without the refresh cookie: %d", st)
		}
		for _, ts := range []*httptest.Server{a, b} {
			if st := status(t, ts, cl, "GET", list, nil); st != 401 {
				t.Fatalf("the signed-out session still opens: %d, want 401", st)
			}
		}
		if st := status(t, b, other, "GET", list, nil); st != 200 {
			t.Fatalf("the other device's session should go on: %d", st)
		}
		var n int
		if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE action = 'auth.logout' AND user_id = $1 AND details->>'via' = 'access'`, f.ids["w1"]).Scan(&n); err != nil || n != 1 {
			t.Fatalf("logout audit via the access token: %d %v", n, err)
		}
		// An ordinary sign-out still works with the refresh cookie.
		if st := status(t, b, other, "POST", "/auth/logout", nil); st != 204 && st != 200 {
			t.Fatalf("ordinary logout: %d", st)
		}
		if st := status(t, b, other, "GET", list, nil); st != 401 {
			t.Fatalf("after ordinary sign-out: %d", st)
		}
	})

	t.Run("5 grant reaching its end date with no change event stops within 60 seconds", func(t *testing.T) {
		cl := signIn(t, a, "e1")
		warm(t, cl)
		// As if midnight passed: the end date is now in the past, and nothing bumped a version.
		f.run(`UPDATE role_assignments SET valid_to = current_date - 1 WHERE id = $1`, grants["e1"])
		start := time.Now()
		for _, ts := range []*httptest.Server{a, b} {
			if st := status(t, ts, cl, "GET", list, nil); st != 403 {
				t.Errorf("first request on warm server after expiry: %d", st)
			}
		}
		if time.Since(start) > 60*time.Second {
			t.Error("revocation deadline exceeded")
		}
	})

	t.Run("6 a write rechecks rights inside its transaction before it changes anything", func(t *testing.T) {
		var version int64
		var sid uuid.UUID
		signIn(t, a, "w1")
		if err := f.pool.QueryRow(f.ctx, `SELECT u.perm_version, s.id FROM users u JOIN sessions s ON s.user_id = u.id
			WHERE u.id = $1 AND s.revoked_at IS NULL`, f.ids["w1"]).Scan(&version, &sid); err != nil {
			t.Fatal(err)
		}
		p := &auth.Principal{UserID: f.ids["w1"], SessionID: sid, PermVersion: version}
		ctx := auth.WithPrincipal(context.Background(), p)
		f.run(`CREATE TABLE f26_probe (n int)`)
		write := func() error {
			return db.WithTx(ctx, f.pool, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `INSERT INTO f26_probe VALUES (1)`)
				return err
			})
		}
		if err := write(); err != nil {
			t.Fatalf("write with current rights: %v", err)
		}
		p.AccessDeadline = time.Now().Add(-time.Minute)
		if err := write(); err == nil || f.one("SELECT count(*)::text FROM f26_probe") != "1" {
			t.Fatal("expired transaction was saved")
		}
		p.AccessDeadline = time.Time{}
		// Rights changed (on any server) after this request started: the write stops, nothing saved.
		f.run(`UPDATE users SET perm_version = perm_version + 1 WHERE id = $1`, f.ids["w1"])
		var pr *httpx.Problem
		if err := write(); !errors.As(err, &pr) || pr.Code != "access_changed" || pr.Status != 409 {
			t.Fatalf("write after a rights change: %v, want 409 access_changed", err)
		}
		if n := f.one(`SELECT count(*)::text FROM f26_probe`); n != "1" {
			t.Fatalf("rows saved: %s, want 1", n)
		}
		// A change made while a write runs waits for it, so it cannot slip in before the commit.
		p.PermVersion = version + 1
		inside := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			done <- db.WithTx(ctx, f.pool, func(tx pgx.Tx) error {
				close(inside)
				time.Sleep(400 * time.Millisecond)
				_, err := tx.Exec(ctx, `INSERT INTO f26_probe VALUES (2)`)
				return err
			})
		}()
		<-inside
		start := time.Now()
		f.run(`UPDATE users SET perm_version = perm_version + 1 WHERE id = $1`, f.ids["w1"])
		waited := time.Since(start)
		if err := <-done; err != nil {
			t.Fatalf("write in progress: %v", err)
		}
		if waited < 300*time.Millisecond {
			t.Fatalf("the rights change did not wait for the write in progress (%s)", waited)
		}
		// The session change must wait for the write or that write must roll back.
		p.PermVersion = version + 2
		inside = make(chan struct{})
		go func() {
			done <- db.WithTx(ctx, f.pool, func(tx pgx.Tx) error {
				close(inside)
				time.Sleep(350 * time.Millisecond)
				_, err := tx.Exec(ctx, "INSERT INTO f26_probe VALUES (3)")
				return err
			})
		}()
		select {
		case <-inside:
		case err := <-done:
			t.Fatalf("guard before revocation: %v", err)
		}
		start = time.Now()
		f.run(`UPDATE sessions SET revoked_at = now() WHERE id = $1`, sid)
		elapsed := time.Since(start)
		if err := <-done; err == nil && elapsed < 250*time.Millisecond {
			t.Error("session revocation committed before the guarded write")
		}
		if err := write(); !errors.As(err, &pr) || pr.Status != 401 {
			t.Fatalf("write after the session ended: %v, want 401", err)
		}
		t.Logf("rights change waited %s for the write in progress", waited.Round(time.Millisecond))
	})
}
