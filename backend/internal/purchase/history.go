package purchase

import (
	"net/http"
	"strings"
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
		rows, err := audit.EntityHistory(q.ctx, tx, q.company, "supplier", sid.String())
		if err != nil {
			return err
		}
		list = make([]historyRow, len(rows))
		for i, e := range rows {
			maskHistoryGSTIN(e.Details)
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
