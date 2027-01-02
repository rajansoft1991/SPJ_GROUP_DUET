package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// RequestHash is the stable fingerprint of one financial request.
func RequestHash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte("{}")
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// LockRequest serialises retries of the same company request key.
func LockRequest(ctx context.Context, tx pgx.Tx, company, key uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, company.String()+":"+key.String())
	return err
}

// Operation is the stored identity of one posted business request.
type Operation struct {
	Name   string
	Target uuid.UUID
	Branch uuid.UUID
	Party  uuid.UUID
	Hash   string
	Result json.RawMessage
}

// PriorOperation returns the stored result when the same request is repeated.
// A different operation, target, branch, party or payload is a conflict and
// returns no snapshot of the earlier document.
func PriorOperation(ctx context.Context, tx pgx.Tx, company, key uuid.UUID, want Operation) (Operation, bool, error) {
	if err := LockRequest(ctx, tx, company, key); err != nil {
		return Operation{}, false, err
	}
	var got Operation
	err := tx.QueryRow(ctx, `
		SELECT operation, COALESCE(target_id, '00000000-0000-0000-0000-000000000000'),
		       COALESCE(branch_id, '00000000-0000-0000-0000-000000000000'),
		       COALESCE(party_id, '00000000-0000-0000-0000-000000000000'),
		       payload_hash, result
		  FROM operation_keys WHERE company_id = $1 AND request_key = $2`, company, key).
		Scan(&got.Name, &got.Target, &got.Branch, &got.Party, &got.Hash, &got.Result)
	if errors.Is(err, pgx.ErrNoRows) {
		return Operation{}, false, nil
	}
	if err != nil {
		return Operation{}, false, err
	}
	if got.Name != want.Name || got.Hash != want.Hash ||
		(want.Target != uuid.Nil && got.Target != want.Target) ||
		(want.Branch != uuid.Nil && got.Branch != want.Branch) ||
		(want.Party != uuid.Nil && got.Party != want.Party) {
		return Operation{}, false, amendRefuse("idempotency_conflict", "This request identity already belongs to a different operation.")
	}
	return got, true, nil
}

// RecordOperation stores the identity and committed result of one request.
func RecordOperation(ctx context.Context, tx pgx.Tx, company, key uuid.UUID, op Operation) error {
	result := op.Result
	if len(result) == 0 {
		result = []byte("{}")
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO operation_keys (company_id, request_key, operation, target_id, branch_id, party_id, payload_hash, result)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		company, key, op.Name, nilUUID(op.Target), nilUUID(op.Branch), nilUUID(op.Party), op.Hash, result)
	return err
}
