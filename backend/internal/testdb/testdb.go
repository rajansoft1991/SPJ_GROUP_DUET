// Package testdb guards the tests that need a real PostgreSQL database.
//
// A database test runs only against a target that is named explicitly in an environment variable and
// that is plainly disposable: its database name has "test" as a separate word, it is not the
// application's own database name, and the URL itself names a server on this machine (localhost, a
// loopback address or a Unix socket) that the environment cannot redirect.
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
//
// The database name must carry "test" as a word of its own ("spj_test", "test_7", "spj-demo-test"),
// so "latest" or "contest" do not pass. The URL must name its server itself: an empty host would let
// PGHOST decide where the test connects. Every host, any hostaddr and PGHOSTADDR (which libpq prefers
// to the host) must be local, and a connection service (a service parameter or PGSERVICE) is refused
// because it could point anywhere.
func Check(raw string) error {
	c, err := parse(raw)
	if err != nil {
		return err
	}
	if c.name == "" {
		return fmt.Errorf("the URL names no database; name a throwaway database such as spj_test")
	}
	if strings.EqualFold(c.name, ProductionName) {
		return fmt.Errorf("database %q is the application's own database, never a test target", c.name)
	}
	if !disposableName(c.name) {
		return fmt.Errorf("database %q is not a test database: its name must contain \"test\" as a separate word, such as spj_test", c.name)
	}
	if c.service != "" || os.Getenv("PGSERVICE") != "" {
		return fmt.Errorf("a connection service (service parameter or PGSERVICE) is not allowed for tests; name the local server in the URL")
	}
	if len(c.hosts) == 0 {
		return fmt.Errorf("the URL names no server; give host=localhost (or a loopback address or socket directory) in the URL itself")
	}
	for _, h := range c.hosts {
		if !local(h) {
			return fmt.Errorf("database server %q is not on this machine; tests run only against localhost", h)
		}
	}
	for _, a := range c.hostaddrs {
		if !local(a) {
			return fmt.Errorf("database server address %q is not on this machine; tests run only against localhost", a)
		}
	}
	if len(c.hostaddrs) == 0 {
		if a := os.Getenv("PGHOSTADDR"); a != "" && !local(a) {
			return fmt.Errorf("PGHOSTADDR %q would send the test to another machine; unset it", a)
		}
	}
	return nil
}

// disposableName reports whether "test" is a separate word in the name.
func disposableName(name string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '_' || r == '-' }) {
		if strings.TrimRight(w, "0123456789") == "test" {
			return true
		}
	}
	return false
}

// Name returns the database name in a URL, or "" when it cannot be read.
func Name(raw string) string {
	c, _ := parse(raw)
	return c.name
}

type target struct {
	name, service    string
	hosts, hostaddrs []string
}

func split(list string) []string {
	var out []string
	for _, h := range strings.Split(list, ",") {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

func parse(raw string) (target, error) {
	var c target
	if strings.HasPrefix(raw, "postgres://") || strings.HasPrefix(raw, "postgresql://") {
		u, err := url.Parse(raw)
		if err != nil {
			return c, fmt.Errorf("the database URL cannot be read")
		}
		for _, hp := range split(u.Host) {
			h := hp
			if strings.HasPrefix(h, "[") {
				if i := strings.Index(h, "]"); i > 0 {
					h = h[1:i]
				}
			} else if i := strings.LastIndex(h, ":"); i >= 0 {
				h = h[:i]
			}
			if h != "" {
				c.hosts = append(c.hosts, h)
			}
		}
		q := u.Query()
		if h := q.Get("host"); h != "" {
			c.hosts = split(h)
		}
		c.hostaddrs = split(q.Get("hostaddr"))
		c.service = q.Get("service")
		c.name = strings.TrimPrefix(u.Path, "/")
		if d := q.Get("dbname"); d != "" {
			c.name = d
		}
		return c, nil
	}
	// Keyword form: "host=... dbname=...".
	for _, f := range strings.Fields(raw) {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			continue
		}
		switch k {
		case "dbname":
			c.name = v
		case "host":
			c.hosts = split(v)
		case "hostaddr":
			c.hostaddrs = split(v)
		case "service":
			c.service = v
		}
	}
	return c, nil
}

func local(host string) bool {
	if host == "localhost" || strings.HasPrefix(host, "/") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
