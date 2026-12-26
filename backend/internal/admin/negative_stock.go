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

// Duet D2.4: the company's and the branch's Allow Negative Stock switches, off by default. Negative
// stock can be eligible only where the product, the company and the branch all allow it; the stock
// check at posting reads these switches through Cursor's contract and stays the only authority. Each
// change needs a reason and is audited; nothing already posted changes.

type stockSwitch struct {
	Allow  *bool  `json:"allow"`
	Reason string `json:"reason"`
}

func readStockSwitch(w http.ResponseWriter, r *http.Request) (stockSwitch, bool) {
	var in stockSwitch
	if !httpx.Decode(w, r, &in) {
		return in, false
	}
	in.Reason = strings.TrimSpace(in.Reason)
	f := map[string]string{}
	if in.Allow == nil {
		f["allow"] = "Choose whether negative stock is allowed."
	}
	if in.Reason == "" {
		f["reason"] = "Say why this switch changes."
	}
	if len(f) > 0 {
		invalid(w, f)
		return in, false
	}
	return in, true
}

func (h *Handler) saveCompanyNegative(w http.ResponseWriter, r *http.Request) {
	in, ok := readStockSwitch(w, r)
	if !ok {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		var was bool
		if err := tx.QueryRow(q.ctx, `SELECT allow_negative_stock FROM companies WHERE id = $1 FOR UPDATE`, q.company).Scan(&was); err != nil {
			return err
		}
		if was == *in.Allow {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE companies SET allow_negative_stock = $2 WHERE id = $1`, q.company, *in.Allow); err != nil {
			return err
		}
		q.audit(tx, "settings.company_negative_stock", "company", q.company.String(), map[string]any{"from": was, "to": *in.Allow, "reason": in.Reason})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) saveBranchNegative(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This branch was not found.")
		return
	}
	in, ok := readStockSwitch(w, r)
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
		if err := tx.QueryRow(q.ctx, `SELECT allow_negative_stock, name FROM branches WHERE id = $1 AND company_id = $2 FOR UPDATE`, id, q.company).Scan(&was, &name); err != nil {
			return err
		}
		if was == *in.Allow {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE branches SET allow_negative_stock = $2 WHERE id = $1`, id, *in.Allow); err != nil {
			return err
		}
		q.audit(tx, "settings.branch_negative_stock", "branch", id.String(), map[string]any{"branch": name, "from": was, "to": *in.Allow, "reason": in.Reason})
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
