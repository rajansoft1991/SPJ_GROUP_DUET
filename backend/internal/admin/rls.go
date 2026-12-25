package admin

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
)

// rowQuerier is a pool or a transaction that can run a query.
type rowQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// inCompany runs fn with WA-07 company scope for q.company.
func (h *Handler) inCompany(q *req, fn func(pgx.Tx) error) error {
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, fn)
}

// inGroup runs fn with every company of the group in scope, so group administrators can
// read and write that group's company-owned and unassigned locations under WA-07.
func (h *Handler) inGroup(q *req, fn func(pgx.Tx) error) error {
	ids, err := h.groupCompanyIDs(q)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		ids = []uuid.UUID{q.company}
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, ids, nil, fn)
}

func (h *Handler) groupCompanyIDs(q *req) ([]uuid.UUID, error) {
	rows, err := h.pool.Query(q.ctx, `SELECT id FROM companies WHERE group_id = $1 ORDER BY id`, q.nodes.group.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
