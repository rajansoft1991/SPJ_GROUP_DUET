package masters_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/idem"
)

// An old company-scoped party key returns the same party after the group key upgrade when
// the operation, payload, party and group can be confirmed. An unclear key is a review conflict.
func TestPartyRetryAfterUpgrade(t *testing.T) {
	w := partyWorld(t)
	body := map[string]any{"legalName": "Upgrade party"}
	raw, _ := json.Marshal(body)
	key := uuid.New()
	id := uuid.New()
	w.sql(`INSERT INTO parties (id, group_id, code, legal_name, created_by, submitted_by, submitted_at)
		VALUES ($1, $2, 'PTY90001', 'Upgrade party', $3, $3, now())`, id, w.gA, w.users["ptyEditor"])
	w.sql(`INSERT INTO request_keys (company_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.a1, key, idem.HashOp("masters.party.create", raw), id.String())

	st, out := w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", key.String(), body)
	if st != http.StatusOK || out["id"] != id.String() {
		t.Fatalf("same company retry: %d %v want %s", st, out, id)
	}
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a2, "/masters/parties", key.String(), body)
	if st != http.StatusOK || out["id"] != id.String() {
		t.Fatalf("other company of the same group: %d %v want %s", st, out, id)
	}
	if n := w.count(`SELECT count(*) FROM parties WHERE group_id = $1 AND legal_name = 'Upgrade party'`, w.gA); n != 1 {
		t.Fatalf("upgrade retry wrote %d parties", n)
	}

	other := map[string]any{"legalName": "Other group party"}
	otherRaw, _ := json.Marshal(other)
	otherKey := uuid.New()
	otherID := uuid.New()
	w.sql(`INSERT INTO parties (id, group_id, code, legal_name, created_by, submitted_by, submitted_at)
		VALUES ($1, $2, 'PTY90002', 'Other group party', $3, $3, now())`, otherID, w.gB, w.users["ptyOther"])
	w.sql(`INSERT INTO request_keys (company_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.b1, otherKey, idem.HashOp("masters.party.create", otherRaw), otherID.String())
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", otherKey.String(), other)
	if st != http.StatusCreated || out["id"] == otherID.String() {
		t.Fatalf("other group key leaked: %d %v", st, out)
	}

	unclear := uuid.New()
	w.sql(`INSERT INTO request_keys (company_id, key, payload_hash, result) VALUES ($1, $2, $3, '')`,
		w.a1, unclear, idem.HashOp("masters.party.create", raw))
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", unclear.String(), body)
	if st != http.StatusConflict || errorOf(out)["code"] != "review_required" {
		t.Fatalf("missing result: %d %v", st, out)
	}

	clash := uuid.New()
	second := uuid.New()
	w.sql(`INSERT INTO parties (id, group_id, code, legal_name, created_by, submitted_by, submitted_at)
		VALUES ($1, $2, 'PTY90003', 'Clash party', $3, $3, now())`, second, w.gA, w.users["ptyEditor"])
	w.sql(`INSERT INTO request_keys (company_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.a1, clash, idem.HashOp("masters.party.create", raw), id.String())
	w.sql(`INSERT INTO request_keys (company_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.a2, clash, idem.HashOp("masters.party.create", raw), second.String())
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", clash.String(), body)
	if st != http.StatusConflict || errorOf(out)["code"] != "review_required" {
		t.Fatalf("two companies: %d %v", st, out)
	}

	held := uuid.New()
	heldID := uuid.New()
	w.sql(`INSERT INTO parties (id, group_id, code, legal_name, created_by, submitted_by, submitted_at)
		VALUES ($1, $2, 'PTY90004', 'Held party', $3, $3, now())`, heldID, w.gA, w.users["ptyEditor"])
	w.sql(`INSERT INTO request_keys (company_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.a1, held, idem.HashOp("masters.party.create", raw), heldID.String())
	w.sql(`INSERT INTO group_request_keys (group_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.gA, held, "different-payload", heldID.String())
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", held.String(), body)
	if st != http.StatusConflict || errorOf(out)["code"] != "idempotency_mismatch" {
		t.Fatalf("existing key payload conflict: %d %v", st, out)
	}

	otherResult := uuid.New()
	resultKey := uuid.New()
	w.sql(`INSERT INTO parties (id, group_id, code, legal_name, created_by, submitted_by, submitted_at)
		VALUES ($1, $2, 'PTY90005', 'Result party', $3, $3, now())`, otherResult, w.gA, w.users["ptyEditor"])
	w.sql(`INSERT INTO request_keys (company_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.a1, resultKey, idem.HashOp("masters.party.create", raw), id.String())
	w.sql(`INSERT INTO group_request_keys (group_id, key, payload_hash, result) VALUES ($1, $2, $3, $4)`,
		w.gA, resultKey, idem.HashOp("masters.party.create", raw), otherResult.String())
	st, out = w.callKey("ptyEditor", http.MethodPost, w.a1, "/masters/parties", resultKey.String(), body)
	if st != http.StatusConflict || errorOf(out)["code"] != "idempotency_mismatch" {
		t.Fatalf("existing key result conflict: %d %v", st, out)
	}
}
