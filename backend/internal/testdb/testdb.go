// Package testdb guards the tests that need a real PostgreSQL database.
//
// A database test runs only against a target that is named explicitly in an environment variable and
// that is plainly disposable: its database name contains "test", it is not the application's own
// database name, and the server is on this machine (localhost, a loopback address or a Unix socket).
// Anything else stops the test before it connects, so a test can never run its migrations, inserts
// or DROP DATABASE against a real database by mistake.
//
// Without the variable a test is skipped, except when SPJ_REQUIRE_DB_TESTS=1: CI sets that on the
// steps whose database tests are mandatory, so a missing target fails instead of passing silently.
package testdb

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
)

// ProductionName is the database name the application uses by default. Tests never touch it.
const ProductionName = "spj_group_duet"

// URL returns the disposable database URL in the environment variable env. It skips the test when the
// variable is empty (or fails it when SPJ_REQUIRE_DB_TESTS=1) and fails it when the target is not
// plainly disposable.
func URL(t testing.TB, env string) string {
	t.Helper()
	raw := os.Getenv(env)
	if raw == "" {
		if os.Getenv("SPJ_REQUIRE_DB_TESTS") == "1" {
			t.Fatalf("%s is not set, and SPJ_REQUIRE_DB_TESTS=1 makes this database test mandatory", env)
		}
		t.Skipf("%s is not set", env)
	}
	if err := Check(raw); err != nil {
		t.Fatalf("%s: %v", env, err)
	}
	return raw
}

// Check reports why a database URL is not a safe test target, or nil when it is. The error never
// repeats the URL, so a password in it is not printed.
func Check(raw string) error {
	name, host, err := parse(raw)
	if err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("the URL names no database; name a throwaway database whose name contains \"test\"")
	}
	if strings.EqualFold(name, ProductionName) {
		return fmt.Errorf("database %q is the application's own database, never a test target", name)
	}
	if !strings.Contains(strings.ToLower(name), "test") {
		return fmt.Errorf("database %q is not a test database: its name must contain \"test\"", name)
	}
	if !local(host) {
		return fmt.Errorf("database server %q is not on this machine; tests run only against localhost", host)
	}
	return nil
}

// Name returns the database name in a URL, or "" when it cannot be read.
func Name(raw string) string {
	name, _, _ := parse(raw)
	return name
}

func parse(raw string) (name, host string, err error) {
	if strings.HasPrefix(raw, "postgres://") || strings.HasPrefix(raw, "postgresql://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", "", fmt.Errorf("the database URL cannot be read")
		}
		host = u.Hostname()
		if h := u.Query().Get("host"); h != "" {
			host = h
		}
		name = strings.TrimPrefix(u.Path, "/")
		if d := u.Query().Get("dbname"); d != "" {
			name = d
		}
		return name, host, nil
	}
	// Keyword form: "host=... dbname=...".
	for _, f := range strings.Fields(raw) {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			continue
		}
		switch k {
		case "dbname":
			name = v
		case "host":
			host = v
		}
	}
	return name, host, nil
}

func local(host string) bool {
	if host == "" || host == "localhost" || strings.HasPrefix(host, "/") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
