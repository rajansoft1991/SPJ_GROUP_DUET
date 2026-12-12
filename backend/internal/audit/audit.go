// Package audit writes the append-only audit log.
package audit

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// Execer is satisfied by *pgxpool.Pool and pgx.Tx, so entries can join a transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type Entry struct {
	UserID    *uuid.UUID
	CompanyID *uuid.UUID
	Action    string // auth.login, auth.password_changed, ...
	Entity    string
	EntityID  string
	IP        string
	UserAgent string
	Details   map[string]any
}

// Write records an entry. A failed audit write is logged but never fails the request.
func Write(ctx context.Context, db Execer, e Entry) {
	details, _ := json.Marshal(e.Details)
	if e.Details == nil {
		details = []byte("{}")
	}
	_, err := db.Exec(ctx,
		`INSERT INTO audit_log (user_id, company_id, action, entity, entity_id, ip, user_agent, details)
		 VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, '')::inet, NULLIF($7, ''), $8)`,
		e.UserID, e.CompanyID, e.Action, e.Entity, e.EntityID, e.IP, truncate(e.UserAgent, 400), details)
	if err != nil {
		slog.Error("audit write failed", "err", err, "action", e.Action)
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
