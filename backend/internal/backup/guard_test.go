package backup

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestGuardAnswers checks the answers Guard gives in front of every business request (F13): while
// an in-app restore runs, 503 with error code "restoring" and nothing reaches the handler; after a
// restore whose release did not finish, 503 "not_ready"; otherwise the request goes through. The
// API contract (internal/apicontract/contract.json) names this test for the "restoring" code,
// which the contract test cannot reach without running a restore.
func TestGuardAnswers(t *testing.T) {
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusNoContent) })
	for _, c := range []struct {
		name                  string
		restoring, incomplete bool
		status                int
		code                  string
	}{
		{"serving", false, false, http.StatusNoContent, ""},
		{"restore running", true, false, http.StatusServiceUnavailable, "restoring"},
		{"restore not finished", false, true, http.StatusServiceUnavailable, "not_ready"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := &Handler{}
			h.restoring.Store(c.restoring)
			h.incomplete.Store(c.incomplete)
			reached = false
			rec := httptest.NewRecorder()
			h.Guard(next).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil))
			if n := h.inFlight.Load(); n != 0 {
				t.Errorf("%d requests still counted inside Guard after the answer", n)
			}
			if rec.Code != c.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.status, rec.Body)
			}
			if c.code == "" {
				if !reached {
					t.Fatal("the request did not reach the handler")
				}
				return
			}
			if reached {
				t.Fatal("the request reached the handler")
			}
			if rec.Header().Get("Retry-After") == "" {
				t.Error("no Retry-After header")
			}
			// The body is the contract's Error: {"error":{"code","message"}} and nothing else.
			var body map[string]map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body) != 1 {
				t.Fatalf("body is not an Error: %s", rec.Body)
			}
			e := body["error"]
			if e["code"] != c.code || e["message"] == "" || len(e) != 2 {
				t.Fatalf("error = %v, want code %s and a message", e, c.code)
			}
		})
	}
}
