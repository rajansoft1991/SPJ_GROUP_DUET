package main

// The API stops on bad settings before it touches the database, and its message names the setting
// without showing secret values. The test runs this package's main in a child process with synthetic
// settings only; DATABASE_URL points at a local listener that counts connections instead of PostgreSQL.

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	childFlag = "SPJ_API_TEST_CHILD"
	dummyDBPW = "dummy-db-password-5c1e"
	dummyJWT  = "dummy-jwt-7f3a9c1e5b8d2f4a6c0e9b7d5f3a1c8e"
	dummyMFA  = "0f1e2d3c4b5a69788796a5b4c3d2e1f000112233445566778899aabbccddeeff"
	dummySMTP = "dummy-smtp-password-4e9b2c7a"
)

func TestMain(m *testing.M) {
	if os.Getenv(childFlag) == "1" {
		os.Args = []string{"api", "-env", os.Getenv("SPJ_API_TEST_ENVFILE")}
		if extra := os.Getenv("SPJ_API_TEST_ARGS"); extra != "" {
			os.Args = append(os.Args, strings.Split(extra, "\n")...)
		}
		main() // exits 1 on error
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// countingListener stands in for PostgreSQL and counts every connection made to it.
func countingListener(t *testing.T) (addr string, count *atomic.Int64) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	count = new(atomic.Int64)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			count.Add(1)
			c.Close()
		}
	}()
	return ln.Addr().String(), count
}

// runAPI starts the API with exactly these settings and nothing else from the environment.
func runAPI(t *testing.T, settings map[string]string) (out string, exitCode int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestMain$")
	cmd.Env = []string{childFlag + "=1", "SPJ_API_TEST_ENVFILE=" + filepath.Join(t.TempDir(), "none.env"),
		"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	for _, k := range []string{"SYSTEMROOT", "TEMP", "TMP"} { // Windows needs these to run at all
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	for k, v := range settings {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	done := make(chan struct{})
	var b []byte
	var err error
	go func() { b, err = cmd.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the API did not stop")
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(b), code
}

func baseSettings(dbAddr string) map[string]string {
	return map[string]string{
		"APP_ENV":            "development",
		"HTTP_ADDR":          "127.0.0.1:0",
		"DATABASE_URL":       "postgres://spj:" + dummyDBPW + "@" + dbAddr + "/spj_synthetic?sslmode=disable&connect_timeout=2",
		"JWT_SECRET":         dummyJWT,
		"MFA_ENCRYPTION_KEY": dummyMFA,
		"SMTP_PASSWORD":      dummySMTP,
	}
}

func TestBadSettingsStopBeforeTheDatabase(t *testing.T) {
	cases := []struct {
		name   string
		change map[string]string
		want   []string
	}{
		{"server without APP_ENV", map[string]string{"REQUIRE_SERVER_PROFILE": "true", "APP_ENV": ""},
			[]string{"APP_ENV must be staging or production on a server"}},
		{"production with development settings", map[string]string{"APP_ENV": "production",
			"SMTP_HOST": "smtp.example.com", "SMTP_PORT": "587x"},
			[]string{"COOKIE_SECURE must be true", "APP_BASE_URL must be the public https address", "SMTP_PORT must be a whole number"}},
		{"staging with a zero token lifetime", map[string]string{"APP_ENV": "staging", "COOKIE_SECURE": "true",
			"APP_BASE_URL": "https://staging.erp.example.com", "ACCESS_TOKEN_TTL": "0s", "REFRESH_TOKEN_TTL": "-1h"},
			[]string{"ACCESS_TOKEN_TTL must be a positive duration", "REFRESH_TOKEN_TTL must be a positive duration"}},
		{"bad sender in development", map[string]string{"SMTP_HOST": "smtp.example.com", "MAIL_FROM": "not an address"},
			[]string{"MAIL_FROM must be a sender address"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			addr, count := countingListener(t)
			s := baseSettings(addr)
			for k, v := range c.change {
				s[k] = v
			}
			out, code := runAPI(t, s)
			if code != 1 {
				t.Fatalf("exit code %d, want 1; output:\n%s", code, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			for _, secret := range []string{dummyDBPW, dummyJWT, dummyMFA, dummySMTP} {
				if strings.Contains(out, secret) {
					t.Errorf("output shows a secret value:\n%s", out)
				}
			}
			time.Sleep(100 * time.Millisecond) // let any late connection arrive before counting
			if n := count.Load(); n != 0 {
				t.Errorf("the API connected to the database %d times before refusing its settings", n)
			}
		})
	}
}

// Control: with valid settings the same listener is contacted, so a count of 0 above means something.
func TestValidSettingsReachTheDatabaseCheck(t *testing.T) {
	addr, count := countingListener(t)
	out, code := runAPI(t, baseSettings(addr))
	if code != 1 || !strings.Contains(out, "cannot reach PostgreSQL") {
		t.Fatalf("exit %d, output:\n%s", code, out)
	}
	if count.Load() == 0 {
		t.Fatal("valid settings never reached the database check")
	}
	if strings.Contains(out, dummyDBPW) {
		t.Errorf("output shows the database password:\n%s", out)
	}
}
