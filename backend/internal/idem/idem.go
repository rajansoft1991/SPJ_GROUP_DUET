// Package idem records a request key and the body it was first used with.
package idem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
)

// ErrMismatch is a repeated key whose body is not the body of the first request.
var ErrMismatch = &httpx.Problem{
	Status:  http.StatusConflict,
	Code:    "idempotency_mismatch",
	Message: "This request key was already used for a different document. The earlier document was not changed.",
}

// Hash is the identity of a JSON body. Key order and spacing do not change it.
func Hash(raw []byte) string {
	var v any
	sum := sha256.Sum256(raw)
	if json.Unmarshal(raw, &v) == nil {
		if canon, err := json.Marshal(v); err == nil {
			sum = sha256.Sum256(canon)
		}
	}
	return hex.EncodeToString(sum[:])
}

// Hold records the key when the caller sent one. A nil key is not a repeated request.
func Hold(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, raw []byte) (bool, error) {
	if key == nil {
		return false, nil
	}
	return Claim(ctx, tx, company, *key, Hash(raw))
}

// Claim records this key for the company, or reports that it was already recorded.
// A matching body is a replay. A different body is ErrMismatch. The insert waits for a
// concurrent request that is still saving the first one.
func Claim(ctx context.Context, tx pgx.Tx, company, key uuid.UUID, hash string) (replay bool, err error) {
	tag, err := tx.Exec(ctx, `INSERT INTO request_keys (company_id, key, payload_hash) VALUES ($1, $2, $3)
		ON CONFLICT (company_id, key) DO NOTHING`, company, key, hash)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return false, nil
	}
	var stored string
	if err := tx.QueryRow(ctx, `SELECT payload_hash FROM request_keys WHERE company_id = $1 AND key = $2`, company, key).Scan(&stored); err != nil {
		return false, err
	}
	if stored != hash {
		return false, ErrMismatch
	}
	return true, nil
}

// Save keeps the answer of the first request, so a replay can return it.
func Save(ctx context.Context, tx pgx.Tx, company, key uuid.UUID, result string) error {
	_, err := tx.Exec(ctx, `UPDATE request_keys SET result = $3 WHERE company_id = $1 AND key = $2`, company, key, result)
	return err
}

// Same refuses a key whose saved body is not this one. A key saved before bodies were kept has no row, and is left as it was.
func Same(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, raw []byte) error {
	if key == nil {
		return nil
	}
	var stored string
	err := tx.QueryRow(ctx, `SELECT payload_hash FROM request_keys WHERE company_id = $1 AND key = $2`, company, *key).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if stored != Hash(raw) {
		return ErrMismatch
	}
	return nil
}

// Load reads the answer saved for a key.
func Load(ctx context.Context, tx pgx.Tx, company, key uuid.UUID) (string, error) {
	var result string
	err := tx.QueryRow(ctx, `SELECT COALESCE(result, '') FROM request_keys WHERE company_id = $1 AND key = $2`, company, key).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return result, err
}
