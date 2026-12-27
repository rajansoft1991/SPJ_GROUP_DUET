package inventory

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/audit"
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
		rows, err := audit.EntityHistory(q.ctx, tx, q.company, "item", id.String())
		if err != nil {
			return err
		}
		list = make([]historyRow, len(rows))
		for i, e := range rows {
			list[i] = historyRow{At: e.At, Action: e.Action, Details: e.Details, UserName: e.UserName}
		}
		return nil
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
