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

// DUET-FIX 14: Company All Billing and Branch All Billing (Enable/Disable). A disabled company holds
// billing in all its branches; a disabled branch holds it only there (billing_hold, migration
// 00085). Turning billing off needs a reason; every change is audited. Approved bills stay as they
// are. The company's other voucher categories and per-branch category switches wait for the
// owner's decision, so they are not offered here.

type billingSwitch struct {
	Enabled *bool  `json:"enabled"`
	Reason  string `json:"reason"`
}

func readSwitch(w http.ResponseWriter, r *http.Request) (billingSwitch, bool) {
	var in billingSwitch
	if !httpx.Decode(w, r, &in) {
		return in, false
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Enabled == nil {
		invalid(w, map[string]string{"enabled": "Choose whether billing is on."})
		return in, false
	}
	if !*in.Enabled && in.Reason == "" {
		invalid(w, map[string]string{"reason": "Say why billing is turned off."})
		return in, false
	}
	return in, true
}

func (h *Handler) saveCompanyBilling(w http.ResponseWriter, r *http.Request) {
	in, ok := readSwitch(w, r)
	if !ok {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, func(tx pgx.Tx) error {
		var was bool
		if err := tx.QueryRow(q.ctx, `SELECT billing_enabled FROM companies WHERE id = $1 FOR UPDATE`, q.company).Scan(&was); err != nil {
			return err
		}
		if was == *in.Enabled {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE companies SET billing_enabled = $2 WHERE id = $1`, q.company, *in.Enabled); err != nil {
			return err
		}
		q.audit(tx, "settings.company_billing", "company", q.company.String(), map[string]any{"enabled": *in.Enabled, "reason": in.Reason})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) saveBranchBilling(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This branch was not found.")
		return
	}
	in, ok := readSwitch(w, r)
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
		if err := tx.QueryRow(q.ctx, `SELECT billing_enabled, name FROM branches WHERE id = $1 AND company_id = $2 FOR UPDATE`, id, q.company).Scan(&was, &name); err != nil {
			return err
		}
		if was == *in.Enabled {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE branches SET billing_enabled = $2 WHERE id = $1`, id, *in.Enabled); err != nil {
			return err
		}
		q.audit(tx, "settings.branch_billing", "branch", id.String(), map[string]any{"branch": name, "enabled": *in.Enabled, "reason": in.Reason})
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
