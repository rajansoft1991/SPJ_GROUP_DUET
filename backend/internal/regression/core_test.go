package regression

// Start-up, sign-in, setup and configuration: PRs #1, #14, #21, #22, #23, #27 and #40.

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// #1: the API starts on a clean database, reports healthy, signs a user in and out, and refreshes.
func TestPR01_HealthSignInSessionsAndCoreAPI(t *testing.T) {
	need(t)
	c := newClient(t, env.base)
	if got := c.get("/health").P("status").S(); got != "ok" {
		t.Fatalf("health: %q", got)
	}
	if st, code := c.status("GET", "/me", nil); st != http.StatusUnauthorized {
		t.Fatalf("/me without sign-in: %d %s", st, code)
	}
	if st, _ := c.status("POST", "/auth/login", map[string]string{"email": "admin@spj.local", "password": "wrong-password"}); st != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d, want 401", st)
	}
	a := login(t, "admin@spj.local")
	me := a.get("/me")
	if me.P("companies").Len() < 5 {
		t.Fatalf("super admin sees %d companies, want the 5 demo companies", me.P("companies").Len())
	}
	if !a.get("/me/sessions").P("sessions").Find("current", "true").Exists() {
		t.Fatal("the current session is not listed")
	}
	a.call("POST", "/auth/refresh", nil, http.StatusOK)
	a.get("/me")
	a.call("POST", "/auth/logout", nil, http.StatusNoContent)
	if st, _ := a.status("GET", "/me", nil); st != http.StatusUnauthorized {
		t.Fatalf("/me after sign-out: %d, want 401", st)
	}
	// A request that changes something without the X-Requested-With header is refused (CSRF guard).
	req, _ := http.NewRequest("POST", env.base+"/auth/login", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without X-Requested-With: %d, want 403", resp.StatusCode)
	}
}

// #22, #23, #29: -setup makes the first company on an empty database with a one-time password that
// must be changed, no demo data and, by default, no head office or branch.
func TestPR22_SetupFirstCompanyOnEmptyDatabase(t *testing.T) {
	need(t)
	name := "spj_regr_setup_" + strings.ToLower(unique("")) + "_test"
	url, err := createDatabase(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dropDatabase(name) })
	out, err := runAPI(t, env.api, url, false, nil, "-setup", "-group-code", "RGTG", "-company-code", "RGT1", "-legal-name", "Regression Test Private Limited",
		"-state", "Jharkhand", "-admin-email", "owner@example.com", "-admin-name", "Test Owner", "-types", "WHOLESALE")
	if err != nil {
		t.Fatalf("setup: %v\n%s", err, out)
	}
	m := regexp.MustCompile(`Password:\s+(\S+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("setup printed no one-time password:\n%s", out)
	}
	p, err := startAPI(env.api, url, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.stop()
	c := newClient(t, p.base)
	res := c.call("POST", "/auth/login", map[string]string{"email": "owner@example.com", "password": m[1]}, http.StatusOK)
	if res.P("mustChangePassword").S() != "true" {
		t.Fatalf("the setup password must be changed at first sign-in: %v", res.S())
	}
	// Until it is changed, company data stays closed.
	me := c.get("/me")
	cid := me.P("companies.0.id").S()
	if st, _ := c.status("GET", "/c/"+cid+"/sales/invoices", nil); st != http.StatusForbidden {
		t.Errorf("company data before the password change: %d, want 403", st)
	}
	c.call("POST", "/auth/change-password", map[string]string{"currentPassword": m[1], "newPassword": "Kx9!mQ-ledger-2026"}, http.StatusOK)
	me = c.get("/me")
	if n := me.P("companies").Len(); n != 1 {
		t.Fatalf("companies after setup: %d, want 1", n)
	}
	if n := me.P("companies.0.branches").Len(); n != 0 {
		t.Errorf("branches after setup without -head-office yes: %d, want 0 (head office is optional)", n)
	}
	if code := me.P("companies.0.code").S(); code != "RGT1" {
		t.Errorf("company code %q", code)
	}
	// No demo users or companies on a clean start (#23).
	if st, _ := newClient(t, p.base).status("POST", "/auth/login", map[string]string{"email": "admin@spj.local", "password": demoPassword}); st == http.StatusOK {
		t.Error("a demo user exists on a database made by -setup")
	}
	// A second setup on the same database is refused.
	if out, err := runAPI(t, env.api, url, false, nil, "-setup", "-company-code", "RGU", "-legal-name", "Second", "-state", "Bihar",
		"-admin-email", "two@example.com", "-admin-name", "Two", "-types", "WHOLESALE"); err == nil {
		t.Errorf("a second -setup succeeded:\n%s", out)
	}
}

// #23: default GST rates follow India's slabs.
func TestPR23_IndiaGSTRates(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	got := a.get(co("SPJT") + "/inventory/items").P("gstRates").S()
	for _, r := range []string{`"0.00"`, `"5.00"`, `"18.00"`, `"40.00"`} {
		if !strings.Contains(got, r) {
			t.Errorf("GST rates %s lack %s", got, r)
		}
	}
	// The date of birth is checked in TestPR08_HRAttendanceLeavePayroll, which makes an employee.
}

// #27: the application's own database is spj_group_duet (checked in the build's files, never by
// connecting to it).
func TestPR27_OwnDatabaseName(t *testing.T) {
	need(t)
	if env.src == "" {
		notApplicable(t, "SPJ_REGRESSION_SRC is not set")
	}
	b, err := os.ReadFile(filepath.Join(env.src, "backend", ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "/spj_group_duet") {
		t.Errorf("backend/.env.example does not name the spj_group_duet database")
	}
}

// #40 (B01, F05/F06): bad settings stop the API before it touches the database, without printing secrets.
func TestPR40_BadSettingsStopBeforeDatabase(t *testing.T) {
	need(t)
	cases := map[string]map[string]string{
		"production with a short key": {"APP_ENV": "production", "JWT_SECRET": "short", "COOKIE_SECURE": "true"},
		"zero token lifetime":         {"ACCESS_TOKEN_TTL": "0s"},
		"server profile without one":  {"APP_ENV": "", "REQUIRE_SERVER_PROFILE": "true"},
	}
	for name, extra := range cases {
		// A database URL that names a closed port: the API must stop on its settings first.
		extra["DATABASE_URL"] = "postgres://postgres:not-a-real-password@127.0.0.1:1/spj_never_test?sslmode=disable"
		start := time.Now()
		out, err := runAPI(t, env.api, extra["DATABASE_URL"], false, extra)
		if err == nil {
			t.Errorf("%s: the API started", name)
			continue
		}
		if strings.Contains(out, "not-a-real-password") {
			t.Errorf("%s: the output repeats the database password", name)
		}
		if strings.Contains(strings.ToLower(out), "connection refused") {
			t.Errorf("%s: the API tried the database before refusing its settings:\n%s", name, out)
		}
		if time.Since(start) > 30*time.Second {
			t.Errorf("%s: took %s", name, time.Since(start))
		}
	}
}
