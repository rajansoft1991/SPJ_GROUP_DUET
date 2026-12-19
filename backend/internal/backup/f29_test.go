package backup

import (
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
)

func TestF29StoreIsolation(t *testing.T) {
	dir := t.TempDir()
	store := &Store{dir: dir}
	for _, name := range []string{"ok.dump", "hidden.dump.part", "wrong.csv"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "private.dump")
	if err := os.WriteFile(outside, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "alias.dump")); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		t.Log("symlink unavailable on this host, Linux CI must check it")
	}
	files, err := store.List()
	if err != nil || len(files) != 1 || files[0].Name != "ok.dump" {
		t.Errorf("unexpected backup catalogue %v", files)
	}
	for _, name := range []string{"../private.dump", "alias.dump", "wrong.csv", "hidden.dump.part", outside} {
		if _, err := store.Path(name); err == nil {
			t.Errorf("unsafe path admitted: %s", name)
		}
	}
}

// Exercise the streaming error path with a small test cap, without allocating GiBs.
func TestF29BackupUploadLimit(t *testing.T) {
	if maxUpload != 2<<30 {
		t.Fatal("unexpected backup size policy")
	}
	dir := t.TempDir()
	store := &Store{dir: dir}
	req := httptest.NewRequest("POST", "/upload", strings.NewReader("PGDMPabcdefghij"))
	body := http.MaxBytesReader(httptest.NewRecorder(), req.Body, 8)
	_, err := store.Save(t.Context(), "test.dump", body)
	var limit *http.MaxBytesError
	if !errors.As(err, &limit) {
		t.Fatalf("missing streaming limit: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
		t.Fatal("partial data retained")
	}
}

// Exercise both real publication paths under a fixed clock, without a sleep
// or a dependency on how fast pg_dump happens to run on the CI runner.
func TestF29SameSecondNames(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		for _, prefix := range []string{"before-restore-", "spj_group_duet-"} {
			var files [2]File
			for i := range files {
				store := &Store{dir: dir}
				part := filepath.Join(dir, ".snapshot-"+prefix+strconv.Itoa(i)+".part")
				if err := os.WriteFile(part, []byte(strconv.Itoa(i)), 0600); err != nil {
					t.Fatal(err)
				}
				name := store.newName(prefix)
				if i == 1 && name == files[0].Name {
					t.Error("generated the same name twice at a fixed instant")
				}
				file, err := store.publish(part, name)
				if err != nil || !strings.HasPrefix(file.Name, prefix) || file.Kind != kindOf(prefix) {
					t.Fatalf("publish %s: %+v %v", prefix, file, err)
				}
				files[i] = file
				if runtime.GOOS == "windows" {
					if _, err := os.Lstat(part); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("expected publication to consume temporary file, got %v", err)
					}
				} else if err := os.Remove(part); err != nil {
					t.Fatal(err)
				}
			}
			if files[0].Name == files[1].Name {
				t.Fatal("two backups share one final path")
			}
			for i, file := range files {
				body, err := os.ReadFile(filepath.Join(dir, file.Name))
				if err != nil || sha256.Sum256(body) != sha256.Sum256([]byte(strconv.Itoa(i))) {
					t.Fatalf("snapshot %d changed", i)
				}
			}
		}
	})
}

// Force real destination collisions instead of relying on probabilistic names.
func TestF29PublishNoReplace(t *testing.T) {
	dir := t.TempDir()
	const name = "before-restore-2026-12-18_101500.dump"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("original snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	first := sha256.Sum256([]byte("original snapshot"))
	const writers = 12
	for i := range writers {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			body := []byte("synthetic snapshot " + strconv.Itoa(i))
			temp := filepath.Join(dir, ".backup-"+strconv.Itoa(i)+".part")
			if err := os.WriteFile(temp, body, 0600); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(temp)
			store := &Store{dir: dir}
			file, err := store.publish(temp, name)
			if err != nil || file.Name == name || file.Kind != KindBeforeRestore || file.Size != int64(len(body)) {
				t.Fatalf("publish collision: %+v %v", file, err)
			}
			saved, err := os.ReadFile(filepath.Join(dir, file.Name))
			if err != nil || sha256.Sum256(saved) != sha256.Sum256(body) {
				t.Fatal("wrong snapshot contents")
			}
		})
	}
	t.Cleanup(func() {
		after, err := os.ReadFile(path)
		if err != nil || sha256.Sum256(after) != first {
			t.Error("existing backup was modified")
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != writers+1 {
			t.Errorf("expected %d unique backups and no partial files, got %d (%v)", writers+1, len(entries), err)
		}
	})
}
