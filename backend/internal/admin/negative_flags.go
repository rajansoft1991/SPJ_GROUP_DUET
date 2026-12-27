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

// Company and branch Allow Negative Stock. New rows are No. Turning a flag off needs a reason.
// When the company and a branch are both Yes, each Type mapped at that branch gets the D2
// exemption, so the branch and type policy is an explicit row rather than a hidden setting.
// The product flag is still required before a sale may go below zero.

type negativeAllowed struct {
	Enabled *bool  `json:"enabled"`
	Reason  string `json:"reason"`
}

func readNegativeAllowed(w http.ResponseWriter, r *http.Request) (negativeAllowed, bool) {
	var in negativeAllowed
	if !httpx.Decode(w, r, &in) {
		return in, false
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Enabled == nil {
		invalid(w, map[string]string{"enabled": "Choose whether negative stock is allowed."})
		return in, false
	}
	if !*in.Enabled && in.Reason == "" {
		invalid(w, map[string]string{"reason": "Say why negative stock is turned off."})
		return in, false
	}
	return in, true
}

func (h *Handler) saveCompanyNegativeAllowed(w http.ResponseWriter, r *http.Request) {
	in, ok := readNegativeAllowed(w, r)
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
		if was == *in.Enabled {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE companies SET allow_negative_stock = $2 WHERE id = $1`, q.company, *in.Enabled); err != nil {
			return err
		}
		if *in.Enabled {
			if err := seedNegativeExemptions(q, tx, uuid.Nil); err != nil {
				return err
			}
		}
		q.audit(tx, "settings.company_negative_stock", "company", q.company.String(), map[string]any{"enabled": *in.Enabled, "reason": in.Reason})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) saveBranchNegativeAllowed(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This branch was not found.")
		return
	}
	in, ok := readNegativeAllowed(w, r)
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
		if was == *in.Enabled {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE branches SET allow_negative_stock = $2 WHERE id = $1`, id, *in.Enabled); err != nil {
			return err
		}
		if *in.Enabled {
			if err := seedNegativeExemptions(q, tx, id); err != nil {
				return err
			}
		}
		q.audit(tx, "settings.branch_negative_stock", "branch", id.String(), map[string]any{"branch": name, "enabled": *in.Enabled, "reason": in.Reason})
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

// seedNegativeExemptions writes the D2 pair for each mapped Type at branches that, with the
// company, now allow negative stock. branch uuid.Nil means every such branch of the company.
func seedNegativeExemptions(q *req, tx pgx.Tx, branch uuid.UUID) error {
	_, err := tx.Exec(q.ctx, `
		INSERT INTO negative_stock_exemptions (company_id, branch_id, business_type_id, created_by)
		SELECT b.company_id, b.id, m.business_type_id, $3
		  FROM branches b
		  JOIN companies c ON c.id = b.company_id
		  JOIN branch_business_types m ON m.branch_id = b.id
		 WHERE b.company_id = $1
		   AND ($2::uuid IS NULL OR b.id = $2)
		   AND c.allow_negative_stock AND b.allow_negative_stock
		ON CONFLICT DO NOTHING`, q.company, nilIfNil(branch), q.p.UserID)
	return err
}

func nilIfNil(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
