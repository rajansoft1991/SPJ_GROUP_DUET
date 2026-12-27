package purchase

import (
	"net/http"
	"strings"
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

func maskGSTIN(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	if len(s) <= 5 {
		return strings.Repeat("*", len(s))
	}
	return s[:2] + strings.Repeat("*", len(s)-5) + s[len(s)-3:]
}

func (h *Handler) supplierHistory(w http.ResponseWriter, r *http.Request) {
	sid, ok := urlID(w, r, "supplierID")
	if !ok {
		return
	}
	q := begin(r)
	var list []historyRow
	err := h.tx(q, resSupplier, authz.View, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM suppliers WHERE id = $1)`, sid).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.at, l.action, l.details, u.full_name
			  FROM audit_log l LEFT JOIN users u ON u.id = l.user_id
			 WHERE l.company_id = $1 AND l.entity = 'supplier' AND l.entity_id = $2
			 ORDER BY l.id DESC LIMIT 100`, q.company, sid.String())
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (historyRow, error) {
			var x historyRow
			err := row.Scan(&x.At, &x.Action, &x.Details, &x.UserName)
			maskHistoryGSTIN(x.Details)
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

func maskHistoryGSTIN(details map[string]any) {
	if details == nil {
		return
	}
	for _, key := range []string{"gstin", "GSTIN"} {
		switch v := details[key].(type) {
		case string:
			details[key] = maskGSTIN(v)
		case map[string]any:
			if from, ok := v["from"].(string); ok {
				v["from"] = maskGSTIN(from)
			}
			if to, ok := v["to"].(string); ok {
				v["to"] = maskGSTIN(to)
			}
		}
	}
}
