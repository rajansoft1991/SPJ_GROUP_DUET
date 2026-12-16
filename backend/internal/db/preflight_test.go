package db

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPreflightNoDatabaseServer(t *testing.T) {
	// A port that was free a moment ago: nothing listens there.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	err = Preflight(context.Background(), "postgres://someone:dummy-not-a-secret@"+addr+"/spj_group_duet?sslmode=disable")
	if err == nil {
		t.Fatal("Preflight succeeded without a database server")
	}
	msg := err.Error()
	for _, want := range []string{"cannot reach PostgreSQL", "spj_group_duet", "dev-db.ps1 start", "DATABASE_URL"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q does not contain %q", msg, want)
		}
	}
	if strings.Contains(msg, "dummy-not-a-secret") {
		t.Errorf("message shows the password: %q", msg)
	}
}

func TestPreflightEmptyURL(t *testing.T) {
	err := Preflight(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL is empty") {
		t.Fatalf("got %v", err)
	}
}

func TestPreflightRealDatabase(t *testing.T) {
	url := testURL(t)
	if err := Preflight(context.Background(), url); err != nil {
		t.Fatal(err)
	}
	// A database that does not exist on a running server.
	bad := strings.Replace(url, "/"+dbName(t, url)+"?", "/spj_preflight_missing?", 1)
	if bad == url {
		t.Skip("cannot build a missing-database URL from TEST_DATABASE_URL")
	}
	err := Preflight(context.Background(), bad)
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("got %v", err)
	}
}

func testURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	return url
}

func dbName(t *testing.T, url string) string {
	t.Helper()
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Database
}
