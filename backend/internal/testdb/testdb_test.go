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
