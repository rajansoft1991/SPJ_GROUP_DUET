package audit

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// RowsQuerier is satisfied by *pgxpool.Pool and pgx.Tx.
type RowsQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// HistoryRow is one company-scoped audit entry for a single master record.
type HistoryRow struct {
	At       time.Time
	Action   string
	Details  map[string]any
	UserName *string
}

// EntityHistory lists the newest audit entries of one record in one company.
// The caller still checks the master's view permission and existence, and masks
// sensitive fields before the response is sent.
func EntityHistory(ctx context.Context, db RowsQuerier, company uuid.UUID, entity, entityID string) ([]HistoryRow, error) {
	if company == uuid.Nil || entity == "" || entityID == "" {
		return nil, errors.New("audit: company, entity and entity id are required")
	}
	rows, err := db.Query(ctx, `
		SELECT l.at, l.action, l.details, u.full_name
		  FROM audit_log l LEFT JOIN users u ON u.id = l.user_id
		 WHERE l.company_id = $1 AND l.entity = $2 AND l.entity_id = $3
		 ORDER BY l.id DESC LIMIT 100`, company, entity, entityID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (HistoryRow, error) {
		var x HistoryRow
		err := row.Scan(&x.At, &x.Action, &x.Details, &x.UserName)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []HistoryRow{}
	}
	return list, nil
}
