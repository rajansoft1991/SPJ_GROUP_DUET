package testdb

import (
	"strings"
	"testing"
)

func TestCheckAcceptsOnlyDisposableLocalDatabases(t *testing.T) {
	ok := []string{
		"postgres://postgres:postgres@localhost:5432/spj_test?sslmode=disable",
		"postgres://u:p@127.0.0.1:55432/spj_demo_test",
		"postgresql://u@[::1]:5432/regression_test_42",
		"postgres:///spj_test?host=/tmp/sock",
		"host=/var/run/postgresql dbname=spj_r1_test",
	}
	for _, u := range ok {
		if err := Check(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	bad := map[string]string{
		"postgres://postgres:secret@localhost:5432/spj_group_duet":     "application's own database",
		"postgres://postgres:secret@localhost:5432/SPJ_GROUP_DUET":     "application's own database",
		"postgres://postgres:secret@localhost:5432/payroll":            "not a test database",
		"postgres://postgres:secret@db.example.com:5432/spj_test":      "not on this machine",
		"postgres://postgres:secret@10.0.0.5/spj_test":                 "not on this machine",
		"postgres://postgres:secret@localhost:5432/":                   "names no database",
		"host=db.example.com dbname=spj_test password=secret":          "not on this machine",
		"postgres://postgres:secret@localhost/x?dbname=spj_group_duet": "application's own database",
	}
	for u, want := range bad {
		err := Check(u)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", u, err, want)
			continue
		}
		if strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: the error repeats the password: %v", u, err)
		}
	}
}

func TestURLFailsWhenMandatoryAndUnset(t *testing.T) {
	t.Setenv("SPJ_TESTDB_PROBE", "")
	t.Setenv("SPJ_REQUIRE_DB_TESTS", "1")
	ft := &fakeT{TB: t}
	func() {
		defer func() { _ = recover() }()
		URL(ft, "SPJ_TESTDB_PROBE")
	}()
	if !ft.failed || ft.skipped {
		t.Fatalf("failed=%v skipped=%v, want a failure", ft.failed, ft.skipped)
	}
	t.Setenv("SPJ_REQUIRE_DB_TESTS", "")
	ft = &fakeT{TB: t}
	func() {
		defer func() { _ = recover() }()
		URL(ft, "SPJ_TESTDB_PROBE")
	}()
	if !ft.skipped || ft.failed {
		t.Fatalf("failed=%v skipped=%v, want a skip", ft.failed, ft.skipped)
	}
}

// fakeT records Fatalf and Skipf instead of stopping the real test.
type fakeT struct {
	testing.TB
	failed, skipped bool
}

func (f *fakeT) Helper()               {}
func (f *fakeT) Fatalf(string, ...any) { f.failed = true; panic("stop") }
func (f *fakeT) Skipf(string, ...any)  { f.skipped = true; panic("stop") }

// Correction round 1: a name only counts as disposable when "test" is a separate word in it, and the
// connection that libpq and pgx would really make must be local, whatever the environment says.
func TestCheckNeedsExplicitDisposableNameAndLocalConnection(t *testing.T) {
	for _, env := range []string{"PGHOST", "PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE", "PGDATABASE"} {
		t.Setenv(env, "")
	}
	bad := map[string]string{
		"postgres://postgres:secret@localhost:5432/latest":                     "not a test database",
		"postgres://postgres:secret@localhost:5432/contest":                    "not a test database",
		"postgres://postgres:secret@localhost:5432/attestation":                "not a test database",
		"postgres://postgres:secret@localhost:5432/spj_testing":                "not a test database",
		"postgres:///spj_test":                                                 "names no server",
		"dbname=spj_test password=secret":                                      "names no server",
		"postgres://postgres:secret@localhost:5432/spj_test?hostaddr=10.0.0.5": "not on this machine",
		"postgres://postgres:secret@localhost,db.example.com:5432/spj_test":    "not on this machine",
		"postgres://postgres:secret@localhost:5432/spj_test?service=prod":      "service",
		"host=localhost hostaddr=192.168.1.9 dbname=spj_test password=secret":  "not on this machine",
	}
	for u, want := range bad {
		err := Check(u)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", u, err, want)
			continue
		}
		if strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: the error repeats the password: %v", u, err)
		}
	}
	good := "postgres://postgres:secret@localhost:5432/spj_test"
	t.Run("PGHOSTADDR overrides the host", func(t *testing.T) {
		t.Setenv("PGHOSTADDR", "10.1.2.3")
		if err := Check(good); err == nil || !strings.Contains(err.Error(), "PGHOSTADDR") {
			t.Fatalf("got %v, want a refusal naming PGHOSTADDR", err)
		}
	})
	t.Run("PGSERVICE may redirect the connection", func(t *testing.T) {
		t.Setenv("PGSERVICE", "prod")
		if err := Check(good); err == nil || !strings.Contains(err.Error(), "PGSERVICE") {
			t.Fatalf("got %v, want a refusal naming PGSERVICE", err)
		}
	})
	t.Run("PGHOST does not rescue a URL with no server", func(t *testing.T) {
		t.Setenv("PGHOST", "localhost")
		if err := Check("postgres:///spj_test"); err == nil {
			t.Fatal("a URL that relies on PGHOST was accepted")
		}
	})
	for _, u := range []string{
		"postgres://u:p@localhost:5432/test",
		"postgres://u:p@localhost:5432/spj-demo-test",
		"postgres://u:p@127.0.0.1:5432/test_spj_7",
	} {
		if err := Check(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
}
