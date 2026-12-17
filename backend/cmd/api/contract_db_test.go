package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestFoundationContract (F13) serves the real API on a disposable database and calls every
// endpoint of internal/apicontract/contract.json as users who may, may not, are not signed in or
// ask outside their scope. Every answer must be one the contract declares, with a body that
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
	// The session of "ended" is revoked after it signed in, as a sign-out elsewhere would.
	if _, err := pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1`, w.user["ended"]); err != nil {
		t.Fatal(err)
	}

	prefs := map[string]any{"theme": "dark", "accent": "teal", "layout": "horizontal", "sidebarCollapsed": true, "density": "compact", "radius": "small"}
	badPrefs := map[string]any{"theme": "purple", "accent": "teal", "layout": "horizontal", "sidebarCollapsed": true, "density": "compact", "radius": "small"}
	perm := func(company uuid.UUID) string { return "/c/" + company.String() + "/me/permissions" }
	type tc struct {
		name, endpoint, who, method, path string
		body                              any
		hdr                               map[string]string
		status                            int
		code                              string
	}
	cases := []tc{
		{"me: allowed", "me", "member", "GET", "/me", nil, nil, 200, ""},
		{"me: no grant still reads itself, with no companies", "me", "noGrant", "GET", "/me", nil, nil, 200, ""},
		{"me: password change pending", "me", "mustChange", "GET", "/me", nil, nil, 200, ""},
		{"me: not signed in", "me", "anonymous", "GET", "/me", nil, nil, 401, "unauthenticated"},
		{"me: not a token", "me", "garbage", "GET", "/me", nil, nil, 401, "token_expired"},
		{"me: session revoked", "me", "ended", "GET", "/me", nil, nil, 401, "session_ended"},

		{"preferences: allowed", "me.preferences.put", "member", "PUT", "/me/preferences", prefs, nil, 200, ""},
		{"preferences: value outside the list", "me.preferences.put", "member", "PUT", "/me/preferences", badPrefs, nil, 400, "bad_request"},
		{"preferences: unknown field", "me.preferences.put", "member", "PUT", "/me/preferences", map[string]any{"theme": "dark", "department": "x"}, nil, 400, "bad_request"},
		{"preferences: cross-site post", "me.preferences.put", "member", "PUT", "/me/preferences", prefs, map[string]string{"X-Requested-With": ""}, 403, "csrf"},
		{"preferences: not signed in", "me.preferences.put", "anonymous", "PUT", "/me/preferences", prefs, nil, 401, "unauthenticated"},
		{"preferences: not a token", "me.preferences.put", "garbage", "PUT", "/me/preferences", prefs, nil, 401, "token_expired"},
		{"preferences: session revoked", "me.preferences.put", "ended", "PUT", "/me/preferences", prefs, nil, 401, "session_ended"},

		{"permissions: allowed", "company.me.permissions", "member", "GET", perm(w.a1), nil, nil, 200, ""},
		{"permissions: allowed in an own branch", "company.me.permissions", "branchOnly", "GET", perm(w.a1), nil, map[string]string{"X-Branch-ID": w.br1.String()}, 200, ""},
		{"permissions: another branch of the company", "company.me.permissions", "branchOnly", "GET", perm(w.a1), nil, map[string]string{"X-Branch-ID": w.br2.String()}, 403, "no_branch_access"},
		{"permissions: another group's company", "company.me.permissions", "member", "GET", perm(w.b1), nil, nil, 403, "no_access"},
		{"permissions: another group's branch named", "company.me.permissions", "member", "GET", perm(w.a1), nil, map[string]string{"X-Branch-ID": w.brB.String()}, 403, "no_branch_access"},
		{"permissions: no grant", "company.me.permissions", "noGrant", "GET", perm(w.a1), nil, nil, 403, "no_access"},
		{"permissions: password change pending", "company.me.permissions", "mustChange", "GET", perm(w.a1), nil, nil, 403, "password_change_required"},
		{"permissions: two-step setup pending", "company.me.permissions", "needsMFA", "GET", perm(w.a1), nil, nil, 403, "mfa_setup_required"},
		{"permissions: company id not a UUID", "company.me.permissions", "member", "GET", "/c/not-a-uuid/me/permissions", nil, nil, 404, "not_found"},
		{"permissions: not signed in", "company.me.permissions", "anonymous", "GET", perm(w.a1), nil, nil, 401, "unauthenticated"},
		{"permissions: not a token", "company.me.permissions", "garbage", "GET", perm(w.a1), nil, nil, 401, "token_expired"},
		{"permissions: session revoked", "company.me.permissions", "ended", "GET", perm(w.a1), nil, nil, 401, "session_ended"},
	}

	reached := map[string]bool{}
	for _, k := range cases {
		e := c.Endpoint(k.endpoint)
		if e == nil {
			t.Fatalf("%s: no endpoint %s in the contract", k.name, k.endpoint)
		}
		if !strings.HasPrefix(strings.TrimSuffix(k.path, "/permissions"), "/c/") && k.path != e.Path || k.method != e.Method {
			t.Fatalf("%s: %s %s is not endpoint %s", k.name, k.method, k.path, e.ID)
		}
		before := snapshot(t, pool)
		st, raw := call(t, clients[k.who], ts.URL, k.method, k.path, k.body, k.hdr)
		after := snapshot(t, pool)
		if st != k.status {
			t.Errorf("%s: status %d, want %d: %s", k.name, st, k.status, raw)
			continue
		}
		resp := e.Response(st)
		if resp == nil {
			t.Errorf("%s: status %d is not in the contract for %s", k.name, st, e.ID)
			continue
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Errorf("%s: body is not JSON: %s", k.name, raw)
			continue
		}
		for _, p := range c.ValidateSchema(resp.Schema, v, "$") {
			t.Errorf("%s: %s", k.name, p)
		}
		key := fmt.Sprintf("%s %d", e.ID, st)
		if k.code != "" {
			got, _ := v.(map[string]any)["error"].(map[string]any)["code"].(string)
			if got != k.code {
				t.Errorf("%s: error code %q, want %q", k.name, got, k.code)
			}
			key += " " + got
		}
		reached[key] = true
		allowed := map[string]bool{}
		if st < 300 {
			for _, tb := range e.Writes {
				allowed[tb] = true
			}
		}
		for _, tb := range changed(before, after) {
			if !allowed[tb] {
				t.Errorf("%s: changed table %s, which %s does not declare for status %d", k.name, tb, e.ID, st)
			}
		}
	}
	// Every declared answer is exercised, so the contract holds no promise the test never checks.
	for _, e := range c.Endpoints {
		for _, r := range e.Responses {
			keys := []string{fmt.Sprintf("%s %d", e.ID, r.Status)}
			if len(r.Codes) > 0 {
				keys = nil
				for _, code := range r.Codes {
					keys = append(keys, fmt.Sprintf("%s %d %s", e.ID, r.Status, code))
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
	_, raw := call(t, clients["member"], ts.URL, "GET", "/me", nil, nil)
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

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// call sends one request with the X-Requested-With header the client always sends (hdr can
// blank it) and returns the status and body.
func call(t *testing.T, cl *http.Client, base, method, path string, body any, hdr map[string]string) (int, []byte) {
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
	return resp.StatusCode, b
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
	w := contractWorld{a1: uuid.New(), b1: uuid.New(), br1: uuid.New(), br2: uuid.New(), brB: uuid.New(), user: map[string]uuid.UUID{}}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic contract group A'), ($3, $4, 'Synthetic contract group B')`, gA, "CA"+tag, gB, "CB"+tag)
	for _, co := range []struct {
		id, g uuid.UUID
		code  string
	}{{w.a1, gA, "CTA" + tag}, {w.b1, gB, "CTB" + tag}} {
		exec(`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
			VALUES ($1, $2, $3, $4, $4, 'INR', 4)`, co.id, co.g, co.code, "Synthetic "+co.code)
		exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code IN ('admin', 'inventory')`, co.id)
	}
	for _, b := range []struct {
		id, company, group uuid.UUID
		code               string
	}{{w.br1, w.a1, gA, "B1"}, {w.br2, w.a1, gA, "B2"}, {w.brB, w.b1, gB, "BB"}} {
		loc := uuid.New()
		exec(`INSERT INTO locations (id, group_id, code, name) VALUES ($1, $2, $3, $4)`, loc, b.group, b.code+tag, "Synthetic location "+b.code)
		exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $5, 'branch', '{}')`,
			b.id, b.company, loc, b.code+tag, "Synthetic branch "+b.code)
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
	w.email = emails
	return w
}
