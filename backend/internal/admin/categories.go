package admin

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

type categorySwitch struct {
	Category string `json:"category"`
	Enabled  *bool  `json:"enabled"`
	Reason   string `json:"reason"`
}

func categoryColumn(cat string) string {
	switch cat {
	case "accounting":
		return "accounting_vouchers_enabled"
	case "inventory":
		return "inventory_vouchers_enabled"
	case "adjustment":
		return "adjustment_entries_enabled"
	}
	return ""
}

func readCategory(w http.ResponseWriter, r *http.Request) (categorySwitch, string, bool) {
	var in categorySwitch
	if !httpx.Decode(w, r, &in) {
		return in, "", false
	}
	in.Reason = strings.TrimSpace(in.Reason)
	col := categoryColumn(in.Category)
	if col == "" {
		invalid(w, map[string]string{"category": "Choose accounting vouchers, inventory vouchers or adjustment entries."})
		return in, "", false
	}
	if in.Enabled == nil {
		invalid(w, map[string]string{"enabled": "Choose whether this category is on."})
		return in, "", false
	}
	if !*in.Enabled && in.Reason == "" {
		invalid(w, map[string]string{"reason": "Say why this category is turned off."})
		return in, "", false
	}
	return in, col, true
}

func (h *Handler) saveCompanyCategory(w http.ResponseWriter, r *http.Request) {
	in, col, ok := readCategory(w, r)
	if !ok {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		var was bool
		if err := tx.QueryRow(q.ctx, `SELECT `+col+` FROM companies WHERE id = $1 FOR UPDATE`, q.company).Scan(&was); err != nil {
			return err
		}
		if was == *in.Enabled {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE companies SET `+col+` = $2 WHERE id = $1`, q.company, *in.Enabled); err != nil {
			return err
		}
		q.audit(tx, "settings.company_category", "company", q.company.String(), map[string]any{"category": in.Category, "enabled": *in.Enabled, "reason": in.Reason})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) saveBranchCategory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This branch was not found.")
		return
	}
	in, col, ok := readCategory(w, r)
	if !ok {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	err = db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		var was bool
		var name string
		if err := tx.QueryRow(q.ctx, `SELECT `+col+`, name FROM branches WHERE id = $1 AND company_id = $2 FOR UPDATE`, id, q.company).Scan(&was, &name); err != nil {
			return err
		}
		if was == *in.Enabled {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE branches SET `+col+` = $2 WHERE id = $1`, id, *in.Enabled); err != nil {
			return err
		}
		q.audit(tx, "settings.branch_category", "branch", id.String(), map[string]any{"branch": name, "category": in.Category, "enabled": *in.Enabled, "reason": in.Reason})
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This branch was not found.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
