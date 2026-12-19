package httpx

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestF29ImportEnvelope(t *testing.T) {
	const body = `{"csv":"A\nB"}`
	for _, tc := range []struct {
		kind, text string
		want       int
	}{
		{"application/json; charset=utf-8", body, 200},
		{"application/json", body + strings.Repeat(" ", (1<<20)-len(body)), 200},
		{"", body, 415},
		{"text/plain", body, 415},
		{"application/json", body + " {}", 400},
		{"application/json", body + strings.Repeat(" ", 1<<20), 413},
		{"application/json", `{"csv":"` + "\xff" + `"}`, 400},
	} {
		r := httptest.NewRequest("POST", "/c/fixture/inventory/items/import", strings.NewReader(tc.text))
		r.ContentLength = -1
		if tc.kind != "" {
			r.Header.Set("Content-Type", tc.kind)
		}
		w := httptest.NewRecorder()
		var v struct{ CSV string }
		ok := Decode(w, r, &v)
		if ok != (tc.want == 200) || w.Code != tc.want {
			t.Errorf("%s size %d got %d, want %d", tc.kind, len(tc.text), w.Code, tc.want)
		}
	}
}
func TestF29RequestLog(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	router := chi.NewRouter()
	router.Use(Logger)
	router.Get("/files/{name}", func(w http.ResponseWriter, r *http.Request) { Internal(w, r, errors.New("PRIVATE-failure")) })
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/files/PRIVATE-name?key=PRIVATE-query", nil))
	if strings.Contains(buf.String()+w.Body.String(), "PRIVATE") || !strings.Contains(buf.String(), "/files/{name}") {
		t.Error("expected only route template and non-sensitive error metadata")
	}
}

// Route metadata must come from chi even when the client controls the method and URL.
func TestAccessLogMetadata(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	router := chi.NewRouter()
	router.Use(Logger)
	router.Route("/c/{company}", func(r chi.Router) {
		r.Get("/files/{name}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	})
	for _, tc := range []struct{ method, path, want string }{
		{"GET", "/c/PRIVATE/files/PRIVATE.dump?secret=PRIVATE", "method=GET path=/c/{company}/files/{name}"},
		{"GET", "/PRIVATE?auth=PRIVATE", "method=GET path=unmatched"},
		{"PRIVATE", "/PRIVATE", "method=OTHER path=unmatched"},
	} {
		buf.Reset()
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tc.method, tc.path, nil))
		if !strings.Contains(buf.String(), tc.want) || strings.Contains(buf.String(), "PRIVATE") {
			t.Errorf("expected only safe request metadata %q", tc.want)
		}
	}
}
