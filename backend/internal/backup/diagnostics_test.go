package backup

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"spjerp/internal/httpx"
)

// Exercise actual failure branches without a database, files to restore or external tools.
func TestBackupFailureRequestID(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	dir := t.TempDir()
	h := &Handler{store: &Store{dir: dir, pgBin: filepath.Join(dir, "missing-tools")}}
	for _, tc := range []struct {
		operation, path string
		handle          http.HandlerFunc
	}{
		{"create backup", "/", h.create},
		{"check backup tools", "/upload", h.upload},
	} {
		log.Reset()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/c/fixture/admin/backups"+tc.path, nil)
		req.Header.Set("X-Request-ID", "untrusted")
		w := httptest.NewRecorder()
		httpx.Logger(tc.handle).ServeHTTP(w, req)
		id := w.Header().Get("X-Request-ID")
		if w.Code != 500 || id == "" || id == "untrusted" || strings.Contains(log.String(), "untrusted") ||
			strings.Contains(log.String()+w.Body.String(), "missing-tools") || !strings.Contains(log.String(), "error_type=") ||
			!strings.Contains(log.String(), "level=ERROR msg=\""+tc.operation+"\" request_id="+id+" ") ||
			!strings.Contains(log.String(), "msg=http area=backup status=500") || strings.Count(log.String(), "request_id="+id) != 2 {
			t.Fatalf("missing correlation for %s", tc.operation)
		}
	}
}
