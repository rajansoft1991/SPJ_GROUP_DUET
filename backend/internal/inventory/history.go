package inventory

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

type historyRow struct {
	At       time.Time      `json:"at"`
	Action   string         `json:"action"`
	Details  map[string]any `json:"details"`
	UserName *string        `json:"userName"`
}

func (h *Handler) itemHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "itemID")
	if !ok {
		return
	}
	q := begin(r)
	var list []historyRow
	err := h.tx(q, resItem, authz.View, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.at, l.action, l.details, u.full_name
			  FROM audit_log l LEFT JOIN users u ON u.id = l.user_id
			 WHERE l.company_id = $1 AND l.entity = 'item' AND l.entity_id = $2
			 ORDER BY l.id DESC LIMIT 100`, q.company, id.String())
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (historyRow, error) {
			var x historyRow
			err := row.Scan(&x.At, &x.Action, &x.Details, &x.UserName)
			return x, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []historyRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
}
