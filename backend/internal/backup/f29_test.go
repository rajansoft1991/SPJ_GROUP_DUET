package backup

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
