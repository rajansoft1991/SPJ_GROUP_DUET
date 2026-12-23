package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/testdb"
)

func TestF31ExclusivePublication(t *testing.T) {
	dir := t.TempDir()
	part, final := filepath.Join(dir, "fixture.part"), filepath.Join(dir, "existing.dump")
	for _, p := range []string{part, final} {
		if err := os.WriteFile(p, []byte(p), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := publishExclusive(part, final); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing destination: %v", err)
	}
	if err := publishExclusive(part, filepath.Join(dir, "missing", "x.dump")); err == nil {
		t.Fatal("unavailable publication succeeded")
	}
	s, err := NewStore(dir, filepath.Join(dir, "missing"), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Create(t.Context(), "spj_group_duet-"); err == nil {
		t.Fatal("missing tool accepted")
	}
	if _, err = s.Save(t.Context(), "x.dump", strings.NewReader("invalid")); !errors.Is(err, ErrNotBackup) {
		t.Fatal("invalid upload accepted")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("failed write leaked a temporary file")
	}
	for _, p := range []string{part, final} {
		if b, err := os.ReadFile(p); err != nil || string(b) != p {
			t.Fatal("another writer's file changed")
		}
	}
}

// Linux CI runs one scheduled cycle on the same volume while all API files
// are still private. Only clock, ownership and the scheduler sleep are stubbed.
func scheduledCycle(t *testing.T, ctx context.Context, s *Store) {
	t.Helper()
	script, err := os.ReadFile("../../../deploy/backup.sh")
	if err != nil {
		t.Fatal(err)
	}
	const fixture = `chown() { :; }
sleep() { exit 0; }
date() { case "$1" in +%H:%M) echo 02:30 ;; *) echo 2026-12-18_0230 ;; esac; }
pg_dump() { command pg_dump --dbname="$FIXTURE_URL" "$@"; }
`
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", fixture+strings.ReplaceAll(string(script), "/backups", "./backups"))
	cmd.Dir = filepath.Dir(s.dir)
	cmd.Env = append(os.Environ(), "FIXTURE_URL="+s.dbURL, "PGPASSWORD="+s.pass, "BACKUP_TIME=02:30", "BACKUP_KEEP_DAYS=14", "PATH="+s.pgBin+":"+os.Getenv("PATH"))
	if b, err := cmd.Output(); err != nil || !bytes.Contains(b, []byte("backup written:")) {
		t.Fatalf("scheduled cycle failed: %v", err)
	}
}

// Use only a fresh, explicitly designated loopback database. Restore every
// archive with the production restore path, including the older unsuffixed file.
func TestF31BackupPublication(t *testing.T) {
	url := testdb.URL(t, "SPJ_BACKUP_TEST_DATABASE_URL")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	db, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	var empty bool
	if err := db.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 FROM pg_class WHERE relnamespace='public'::regnamespace)").Scan(&empty); err != nil || !empty {
		t.Fatal("require an empty backup test database")
	}
	execSQL := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	execSQL("CREATE TABLE f31_probe (v int); INSERT INTO f31_probe VALUES (1)")
	s, err := NewStore(filepath.Join(t.TempDir(), "backups"), os.Getenv("SPJ_PG_BIN"), url)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 18, 2, 30, 0, 0, india)
	s.now = func() time.Time { return stamp }
	old, err := s.Create(ctx, "spj_group_duet-")
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		path := filepath.Join(s.dir, name)
		b, err := os.ReadFile(path)
		if err != nil || !bytes.HasPrefix(b, []byte("PGDMP")) {
			t.Fatalf("bad file %s", name)
		}
		if fi, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
			t.Fatalf("non-private %s", name)
		}
		return b
	}
	original := read(old.Name)
	first := sha256.Sum256(original)
	execSQL("UPDATE f31_probe SET v=2")

	// Freeze the clock and hold every operation after its real pg_dump or
	// upload verification. The barrier proves overlap without relying on speed.
	const n = 12
	ready, release := make(chan struct{}, n), make(chan struct{})
	var finished sync.WaitGroup
	unlock := sync.OnceFunc(func() {
		close(release)
		finished.Wait()
	})
	defer unlock()
	var files [n]File
	var errs [n]error
	prefixes := []string{"spj_group_duet-", "before-restore-", "before-release-", "uploaded-"}
	for i := range n {
		worker := *s
		worker.now = func() time.Time {
			ready <- struct{}{}
			<-release
			return stamp
		}
		finished.Go(func() {
			prefix := prefixes[i%len(prefixes)]
			if prefix == "uploaded-" {
				files[i], errs[i] = worker.Save(ctx, "same.dump", bytes.NewReader(original))
			} else {
				files[i], errs[i] = worker.Create(ctx, prefix)
			}
			if errs[i] != nil {
				ready <- struct{}{}
			}
		})
	}
	for range n {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("publication barrier timed out")
		}
	}
	parts, err := filepath.Glob(filepath.Join(s.dir, ".backup-*.part"))
	if err != nil || len(parts) != n {
		t.Fatalf("expected %d complete private files, got %d", n, len(parts))
	}
	hashes := map[[32]byte]int{}
	for _, p := range parts {
		hashes[sha256.Sum256(read(filepath.Base(p)))]++
	}
	if visible, err := s.List(); err != nil || len(visible) != 1 || visible[0].Name != old.Name {
		t.Fatal("partial file visible")
	}
	expected := map[string]int{old.Name: 1}
	if runtime.GOOS == "linux" {
		scheduledCycle(t, ctx, s)
		expected["spj-2026-12-18_0230.dump"] = 2
	}
	unlock()
	for i, f := range files {
		prefix := prefixes[i%len(prefixes)]
		if errs[i] != nil || expected[f.Name] != 0 || !strings.HasPrefix(f.Name, prefix+"2026-12-18_023000") || f.Kind != kindOf(f.Name) {
			t.Fatalf("writer %d invalid or duplicate name %q: %v", i, f.Name, errs[i])
		}
		b := read(f.Name)
		sum := sha256.Sum256(b)
		hashes[sum]--
		if hashes[sum] < 0 || int64(len(b)) != f.Size {
			t.Fatalf("staged bytes changed for %s", f.Name)
		}
		expected[f.Name] = 2
		if f.Kind == KindUploaded {
			if sum != first {
				t.Fatal("uploaded file changed")
			}
			expected[f.Name] = 1
		}
	}
	if entries, err := os.ReadDir(s.dir); err != nil || len(entries) != len(expected) {
		t.Fatal("missing file or abandoned staging path")
	}
	for name, v := range expected {
		execSQL("TRUNCATE f31_probe")
		if err := s.Restore(ctx, name); err != nil {
			t.Fatalf("restore %s: %v", name, err)
		}
		var got int
		if err := db.QueryRow(ctx, "SELECT v FROM f31_probe", pgx.QueryExecModeSimpleProtocol).Scan(&got); err != nil || got != v {
			t.Fatalf("wrong restored data for %s: %v", name, err)
		}
	}
	if sha256.Sum256(read(old.Name)) != first {
		t.Fatal("original archive changed")
	}
	t.Logf("F31 matched %d staged and final SHA-256 values, restored %d archives, original SHA-256 %x preserved, no leftover files", n, len(expected), first)
}
