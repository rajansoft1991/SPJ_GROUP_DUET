// Package idem records a request key and the body it was first used with.
package idem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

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

// ErrUnverified is a key saved before request bodies were recorded. The first retry must not
// decide what the original request was.
var ErrUnverified = &httpx.Problem{
	Status:  http.StatusConflict,
	Code:    "idempotency_unverified",
	Message: "This request key was used before the original request was recorded. Check the earlier document before trying again. Nothing was changed.",
}

// ErrOtherTarget is a key already used for a different document than the one in the address.
var ErrOtherTarget = &httpx.Problem{
	Status:  http.StatusConflict,
	Code:    "idempotency_other_target",
	Message: "This request key was already used for a different document. Nothing was changed.",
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
// The saved identity is the body only. New creates use HoldReq so the same key cannot
// succeed on a different operation.
func Hold(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, raw []byte) (bool, error) {
	if key == nil {
		return false, nil
	}
	return Claim(ctx, tx, company, *key, Hash(raw))
}

// CreateKey reads the one non-zero UUID a create must send. A missing, blank, malformed,
// zero or repeated header is refused. The server never invents a key.
func CreateKey(r *http.Request) (uuid.UUID, string) {
	vals := r.Header.Values("Idempotency-Key")
	if len(vals) == 0 {
		return uuid.Nil, "Send one request identity with this create. Nothing was saved."
	}
	if len(vals) > 1 {
		return uuid.Nil, "Send exactly one request identity. Nothing was saved."
	}
	raw := strings.TrimSpace(vals[0])
	if raw == "" {
		return uuid.Nil, "Send one request identity with this create. Nothing was saved."
	}
	k, err := uuid.Parse(raw)
	if err != nil || k == uuid.Nil {
		return uuid.Nil, "The request identity is not valid. Nothing was saved."
	}
	return k, ""
}

// HoldReq records a create key together with the request path.
func HoldReq(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, r *http.Request, raw []byte) (bool, error) {
	if key == nil {
		return false, nil
	}
	return HoldOp(ctx, tx, company, *key, r.URL.Path, raw)
}

// HashOp is the identity of one operation and its body. The same body sent to another
// operation is a different request.
func HashOp(op string, raw []byte) string {
	return Hash(append([]byte(op+"\n"), raw...))
}

// HoldOp records a key together with the operation path.
func HoldOp(ctx context.Context, tx pgx.Tx, company uuid.UUID, key uuid.UUID, op string, raw []byte) (bool, error) {
	return Claim(ctx, tx, company, key, HashOp(op, raw))
}

// CommitKey reads the one non-zero UUID a CSV import commit must send. The server never
// invents a key. A missing, blank, malformed or repeated header is refused.
func CommitKey(r *http.Request) (uuid.UUID, string) {
	vals := r.Header.Values("Idempotency-Key")
	if len(vals) == 0 {
		return uuid.Nil, "Send one import key with this commit. Nothing was saved."
	}
	if len(vals) > 1 {
		return uuid.Nil, "Send exactly one import key. Nothing was saved."
	}
	raw := strings.TrimSpace(vals[0])
	if raw == "" {
		return uuid.Nil, "Send one import key with this commit. Nothing was saved."
	}
	k, err := uuid.Parse(raw)
	if err != nil || k == uuid.Nil {
		return uuid.Nil, "The import key is not valid. Nothing was saved."
	}
	return k, ""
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

// Same refuses a key whose saved body is not this one. A key saved before bodies were kept has
// no row: the retry is refused and the missing fingerprint is not filled in from this request.
func Same(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, raw []byte) error {
	if key == nil {
		return nil
	}
	var stored string
	err := tx.QueryRow(ctx, `SELECT payload_hash FROM request_keys WHERE company_id = $1 AND key = $2`, company, *key).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnverified
	}
	if err != nil {
		return err
	}
	if stored != Hash(raw) {
		return ErrMismatch
	}
	return nil
}

// SameReq accepts a replay of the same operation. A key saved before the path was part of
// the identity is accepted only when the body matches and the caller has already found
// this operation's own saved result.
func SameReq(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, r *http.Request, raw []byte) error {
	if key == nil {
		return nil
	}
	var stored string
	err := tx.QueryRow(ctx, `SELECT payload_hash FROM request_keys WHERE company_id = $1 AND key = $2`, company, *key).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnverified
	}
	if err != nil {
		return err
	}
	if stored == HashOp(r.URL.Path, raw) || stored == Hash(raw) {
		return nil
	}
	return ErrMismatch
}

// HashTarget is the identity of a request aimed at one document. The same body sent to another
// document is a different request.
func HashTarget(target uuid.UUID, raw []byte) string {
	return Hash(append([]byte(target.String()+"\n"), raw...))
}

// HoldTarget records a key together with the document in the address.
func HoldTarget(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, target uuid.UUID, raw []byte) (bool, error) {
	if key == nil {
		return false, nil
	}
	return Claim(ctx, tx, company, *key, HashTarget(target, raw))
}

// SameTarget accepts a replay aimed at the same document. A fingerprint saved before the
// address was part of the identity is accepted only when it matches the body and the caller
// has already checked that the saved document is this target.
func SameTarget(ctx context.Context, tx pgx.Tx, company uuid.UUID, key *uuid.UUID, target uuid.UUID, raw []byte) error {
	if key == nil {
		return nil
	}
	var stored string
	err := tx.QueryRow(ctx, `SELECT payload_hash FROM request_keys WHERE company_id = $1 AND key = $2`, company, *key).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnverified
	}
	if err != nil {
		return err
	}
	if stored == HashTarget(target, raw) || stored == Hash(raw) {
		return nil
	}
	return ErrMismatch
}

// HoldGroup records a group-owned create. The same key is one request for the whole group,
// whichever company of that group the caller used.
func HoldGroup(ctx context.Context, tx pgx.Tx, group, key uuid.UUID, op string, raw []byte) (bool, error) {
	hash := HashOp(op, raw)
	tag, err := tx.Exec(ctx, `INSERT INTO group_request_keys (group_id, key, payload_hash) VALUES ($1, $2, $3)
		ON CONFLICT (group_id, key) DO NOTHING`, group, key, hash)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return false, nil
	}
	var stored string
	if err := tx.QueryRow(ctx, `SELECT payload_hash FROM group_request_keys WHERE group_id = $1 AND key = $2`, group, key).Scan(&stored); err != nil {
		return false, err
	}
	if stored != hash && stored != Hash(raw) {
		return false, ErrMismatch
	}
	return true, nil
}

// SaveGroup keeps the answer of the first group create.
func SaveGroup(ctx context.Context, tx pgx.Tx, group, key uuid.UUID, result string) error {
	_, err := tx.Exec(ctx, `UPDATE group_request_keys SET result = $3 WHERE group_id = $1 AND key = $2`, group, key, result)
	return err
}

// RememberGroup records a confirmed group answer. A key already held with a different body or
// a different answer is a conflict, and the earlier answer stays.
func RememberGroup(ctx context.Context, tx pgx.Tx, group, key uuid.UUID, op string, raw []byte, result string) error {
	if _, err := HoldGroup(ctx, tx, group, key, op, raw); err != nil {
		return err
	}
	saved, err := LoadGroup(ctx, tx, group, key)
	if err != nil {
		return err
	}
	if saved == "" {
		return SaveGroup(ctx, tx, group, key, result)
	}
	if saved != result {
		return ErrMismatch
	}
	return nil
}

// LoadGroup reads the answer saved for a group key.
func LoadGroup(ctx context.Context, tx pgx.Tx, group, key uuid.UUID) (string, error) {
	var result string
	err := tx.QueryRow(ctx, `SELECT COALESCE(result, '') FROM group_request_keys WHERE group_id = $1 AND key = $2`, group, key).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return result, err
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
