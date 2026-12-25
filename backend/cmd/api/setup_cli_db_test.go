package main

// CR1-1 (CODE-LOCK-01): the setup command run without a terminal, exactly as README.md step 4
// shows it, on fresh disposable databases with synthetic data only. Nothing is asked without a
// terminal; the group code is required, there is no default head office and no default head
// office code, and a refused setup writes no group, company or user.

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/testdb"
)

func TestSetupWithoutATerminal(t *testing.T) {
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	fresh := func(t *testing.T) (string, *pgxpool.Pool) {
		t.Helper()
		adm, err := pgx.Connect(ctx, adminURL)
		if err != nil {
			t.Fatal(err)
		}
		defer adm.Close(ctx)
		name := "setupcli_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
		if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			c, err := pgx.Connect(context.Background(), adminURL)
			if err == nil {
				_, _ = c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
				c.Close(context.Background())
			}
		})
		pu, err := url.Parse(adminURL)
		if err != nil {
			t.Fatal(err)
		}
		pu.Path = "/" + name
		u := pu.String()
		if err := testdb.Check(u); err != nil {
			t.Fatal(err)
		}
		p, err := pgxpool.New(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return u, p
	}
	// run is the API's main in a child process, its standard input not a terminal.
	run := func(t *testing.T, dbURL string, args ...string) (string, int) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestMain$")
		cmd.Env = []string{childFlag + "=1", "SPJ_API_TEST_ENVFILE=" + filepath.Join(t.TempDir(), "none.env"),
			"SPJ_API_TEST_ARGS=" + strings.Join(append([]string{"-setup", "-no-backup"}, args...), "\n"),
			"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "APP_ENV=development", "DATABASE_URL=" + dbURL,
			"JWT_SECRET=" + dummyJWT, "MFA_ENCRYPTION_KEY=" + dummyMFA, "BACKUP_DIR=" + t.TempDir()}
		done := make(chan struct{})
		var b []byte
		var err error
		go func() { b, err = cmd.CombinedOutput(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Minute):
			_ = cmd.Process.Kill()
			t.Fatal("setup did not stop")
		}
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(b), code
	}
	count := func(t *testing.T, p *pgxpool.Pool, q string) int {
		t.Helper()
		var n int
		if err := p.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	nothing := func(t *testing.T, p *pgxpool.Pool) {
		t.Helper()
		for _, tbl := range []string{"company_groups", "companies", "branches", "locations", "users", "demo_installations"} {
			if n := count(t, p, "SELECT count(*) FROM "+tbl); n != 0 {
				t.Fatalf("a refused setup left %d rows in %s", n, tbl)
			}
		}
	}
	// The README's own example, word for word.
	readme := []string{"-company-code", "SPJT", "-legal-name", "SPJ Traders Private Limited", "-short-name", "SPJ Traders",
		"-state", "Jharkhand", "-gstin", "20ABCDE1234F1ZE", "-types", "WHOLESALE", "-head-office", "no",
		"-admin-email", "setup.cli@example.invalid", "-admin-name", "Synthetic Admin"}

	t.Run("without a group code setup stops and writes nothing", func(t *testing.T) {
		u, p := fresh(t)
		out, code := run(t, u, readme...)
		if code != 1 || !strings.Contains(out, "-group-code") {
			t.Fatalf("exit %d, output:\n%s", code, out)
		}
		nothing(t, p)
	})
	t.Run("the README example makes the group and company with no head office and no branch", func(t *testing.T) {
		u, p := fresh(t)
		out, code := run(t, u, append([]string{"-group-code", "SPJG"}, readme...)...)
		if code != 0 || !strings.Contains(out, "no head office and no branch") {
			t.Fatalf("exit %d, output:\n%s", code, out)
		}
		if g := count(t, p, `SELECT count(*) FROM company_groups WHERE code = 'SPJG'`); g != 1 {
			t.Fatalf("groups with code SPJG: %d", g)
		}
		if b, l := count(t, p, "SELECT count(*) FROM branches"), count(t, p, "SELECT count(*) FROM locations"); b != 0 || l != 0 {
			t.Fatalf("branches %d, locations %d; want none without -head-office yes", b, l)
		}
		// A group made by setup is not a demo installation, whatever its code.
		if n := count(t, p, "SELECT count(*) FROM demo_installations"); n != 0 {
			t.Fatalf("setup recorded a demo installation: %d", n)
		}
	})
	t.Run("leaving out -head-office without a terminal also means no head office", func(t *testing.T) {
		u, p := fresh(t)
		args := []string{"-group-code", "GRP1"}
		for i := 0; i < len(readme); i += 2 {
			if readme[i] != "-head-office" {
				args = append(args, readme[i], readme[i+1])
			}
		}
		out, code := run(t, u, args...)
		if code != 0 || count(t, p, "SELECT count(*) FROM branches") != 0 {
			t.Fatalf("exit %d, branches %d, output:\n%s", code, count(t, p, "SELECT count(*) FROM branches"), out)
		}
	})
	t.Run("an explicit four-character head office code is the one saved and printed", func(t *testing.T) {
		u, p := fresh(t)
		args := append([]string{"-group-code", "SPJG"}, readme...)
		for i := range args {
			if args[i] == "no" && args[i-1] == "-head-office" {
				args[i] = "yes"
			}
		}
		out, code := run(t, u, append(args, "-head-office-code", "horn", "-city", "Ranchi")...)
		if code != 0 || !strings.Contains(out, "head office (code HORN)") {
			t.Fatalf("exit %d, output:\n%s", code, out)
		}
		var bcode, kind, lcode string
		if err := p.QueryRow(ctx, `SELECT b.code, b.kind, l.code FROM branches b JOIN locations l ON l.id = b.location_id`).Scan(&bcode, &kind, &lcode); err != nil {
			t.Fatal(err)
		}
		if bcode != "HORN" || kind != "head_office" || lcode != "HORN" {
			t.Fatalf("head office %s %s at location %s; want HORN head_office at HORN", bcode, kind, lcode)
		}
	})
	for _, c := range []struct {
		name, want string
		extra      []string
	}{
		{"a head office without its code is refused", "-head-office-code", []string{"-head-office", "yes", "-city", "Ranchi"}},
		{"a head office code without -head-office yes is refused", "give it only with -head-office yes", []string{"-head-office-code", "HORN"}},
		{"a three-character head office code is refused", "-head-office-code", []string{"-head-office", "yes", "-head-office-code", "HO1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			u, p := fresh(t)
			args := []string{"-group-code", "SPJG"}
			for i := 0; i < len(readme); i += 2 {
				if readme[i] != "-head-office" {
					args = append(args, readme[i], readme[i+1])
				}
			}
			out, code := run(t, u, append(args, c.extra...)...)
			if code != 1 || !strings.Contains(out, c.want) {
				t.Fatalf("exit %d, want %q, output:\n%s", code, c.want, out)
			}
			nothing(t, p)
		})
	}
}
