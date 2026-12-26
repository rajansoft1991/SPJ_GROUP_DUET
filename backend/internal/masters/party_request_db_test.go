package masters_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// A new party without a UUID request identity is refused. The same key returns the
// party the first request made, including a blank code assigned automatically.
func TestPartyNeedsRequestIdentity(t *testing.T) {
	w := partyWorld(t)
	body := map[string]any{"legalName": "Synthetic party"}
	if st, out := w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", "", body); st != http.StatusUnprocessableEntity || fieldOf(out, "idempotencyKey") == "" {
		t.Fatalf("missing key: %d %v", st, out)
	}
	if _, out := w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties?q=Synthetic", nil); len(parties(out)) != 0 {
		t.Fatalf("party written without a request identity: %v", out)
	}
	key := uuid.NewString()
	st, out := w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", key, body)
	if st != http.StatusCreated || out["code"] == "" || out["id"] == "" {
		t.Fatalf("create: %d %v", st, out)
	}
	id, code := out["id"], out["code"]
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", key, body)
	if st != http.StatusOK || out["id"] != id || out["code"] != code {
		t.Fatalf("retry: %d %v want %v %v", st, out, id, code)
	}
	_, listed := w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties?q=Synthetic", nil)
	if n := len(parties(listed)); n != 1 {
		t.Fatalf("retry wrote %d parties: %v", n, listed)
	}
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a2, "/masters/parties", key, body)
	if st != http.StatusOK || out["id"] != id || out["code"] != code {
		t.Fatalf("retry through the other company: %d %v want %v %v", st, out, id, code)
	}
	_, listed = w.call("ptyViewer", http.MethodGet, w.a2, "/masters/parties?q=Synthetic", nil)
	if n := len(parties(listed)); n != 1 {
		t.Fatalf("other-company retry wrote %d parties: %v", n, listed)
	}
	other := map[string]any{"legalName": "Synthetic party B"}
	otherKey := uuid.NewString()
	st, out = w.callKey("ptyOther", http.MethodPost, w.b1, "/masters/parties", otherKey, other)
	if st != http.StatusCreated || out["id"] == id {
		t.Fatalf("other group create: %d %v", st, out)
	}
}
