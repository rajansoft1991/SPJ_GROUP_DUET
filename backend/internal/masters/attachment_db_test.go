package masters_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

func TestPartyAttachmentLimit(t *testing.T) {
	w := partyWorld(t)
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{
		"legalName": "Synthetic Attachment Party", "pan": panR,
	})
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("party: %d %v", st, out)
	}
	id, _ := out["id"].(string)
	if id == "" {
		if p, ok := out["party"].(map[string]any); ok {
			id, _ = p["id"].(string)
		}
	}
	if id == "" {
		t.Fatalf("party id: %v", out)
	}
	jpeg := []byte{0xff, 0xd8, 0xff, 0x01, 0x02}
	code, body := w.rawBody("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+id+"/attachments?filename=photo.jpg", jpeg)
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %s", code, body)
	}
	code, body = w.rawBody("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+id+"/attachments?filename=big.jpg", append(jpeg, make([]byte, 100*1024)...))
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("oversize: %d %s", code, body)
	}
	code, body = w.rawBody("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+id+"/attachments?filename=aadhaar.pdf", []byte("%PDF-1.4\n"))
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("aadhaar name: %d %s", code, body)
	}
	code, listed := w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties/"+id+"/attachments", nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %v", code, listed)
	}
}

func TestPartyAttachmentDownloadExpiry(t *testing.T) {
	w := partyWorld(t)
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{
		"legalName": "Synthetic Download Party", "pan": panR,
	})
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("party: %d %v", st, out)
	}
	id, _ := out["id"].(string)
	if id == "" {
		if p, ok := out["party"].(map[string]any); ok {
			id, _ = p["id"].(string)
		}
	}
	st, other := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{
		"legalName": "Synthetic Other Party", "pan": panS,
	})
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("other party: %d %v", st, other)
	}
	otherID, _ := other["id"].(string)
	if otherID == "" {
		if p, ok := other["party"].(map[string]any); ok {
			otherID, _ = p["id"].(string)
		}
	}
	jpeg := []byte{0xff, 0xd8, 0xff, 0x01, 0x02}
	code, body := w.rawBody("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+id+"/attachments?filename=photo.jpg", jpeg)
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %s", code, body)
	}
	_, listed := w.call("ptyEditor", http.MethodGet, w.a1, "/masters/parties/"+id+"/attachments", nil)
	files, _ := listed["attachments"].([]any)
	if len(files) != 1 {
		t.Fatalf("list: %v", listed)
	}
	fileID, _ := files[0].(map[string]any)["id"].(string)
	code, body = w.rawBody("ptyEditor", http.MethodGet, w.a1, "/masters/parties/"+id+"/attachments/"+fileID, nil)
	if code != http.StatusOK || body == "" {
		t.Fatalf("download: %d %s", code, body)
	}
	code, body = w.rawBody("ptyEditor", http.MethodGet, w.a1, "/masters/parties/"+otherID+"/attachments/"+fileID, nil)
	if code != http.StatusNotFound {
		t.Fatalf("cross-party download: %d %s", code, body)
	}
	w.sql(`UPDATE identity_attachments SET expires_at = now() - interval '1 day' WHERE id = $1`, fileID)
	code, body = w.rawBody("ptyEditor", http.MethodGet, w.a1, "/masters/parties/"+id+"/attachments/"+fileID, nil)
	if code != http.StatusGone {
		t.Fatalf("expired download: %d %s", code, body)
	}
}

func (w *world) rawBody(user, method string, company uuid.UUID, path string, body []byte) (int, string) {
	w.t.Helper()
	r := httptest.NewRequest(method, "/c/"+company.String()+path, bytes.NewReader(body))
	r = r.WithContext(auth.WithPrincipal(r.Context(), &auth.Principal{UserID: w.users[user]}))
	rec := httptest.NewRecorder()
	w.router.ServeHTTP(rec, r)
	return rec.Code, rec.Body.String()
}
