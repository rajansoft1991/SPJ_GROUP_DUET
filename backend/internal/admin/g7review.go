package admin

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// DUET-FIX 10: the G7 conversion (migration 00071) kept every case it could not decide on safely
// and listed it in g7_review: a shared location split into one copy per company, a location no
// branch uses, a branch whose code, name or address differs from its location, a deleted location
// still in use, and a location another group's company uses. This list shows those entries to the
// group's administrators, read-only, beside the head offices to review. It changes nothing: every
// location and branch keeps its id, the split original stays retired as history, a head office
// stays optional, and nothing is merged or repaired by itself. An administrator fixes a case, if at
// all, one by one on the usual location and branch pages.

type g7Copy struct {
	LocationID uuid.UUID `json:"locationId"`
	Company    string    `json:"company"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
}

type g7ReviewRow struct {
	Kind       string     `json:"kind"`
	Detail     string     `json:"detail"`
	LocationID *uuid.UUID `json:"locationId"`
	Code       string     `json:"code"`
	Name       string     `json:"name"`
	Company    string     `json:"company"` // the owning company, empty for an unassigned or retired row
	Retired    bool       `json:"retired"`
	Deleted    bool       `json:"deleted"`
	Copies     []g7Copy   `json:"copies"` // for a split: the company copies, which stay separate
}

func (h *Handler) groupLocationReview(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.View)
	if !ok {
		return
	}
	var list []g7ReviewRow
	var convertedAt *time.Time
	err := h.inGroup(q, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT max(converted_at) FROM g7_conversions WHERE group_id = $1`, q.nodes.group.ID).Scan(&convertedAt); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT v.kind, v.detail, v.location_id, COALESCE(l.code, ''), COALESCE(l.name, ''), COALESCE(c.short_name, ''),
			       l.retired_at IS NOT NULL, l.deleted_at IS NOT NULL,
			       COALESCE((SELECT json_agg(json_build_object('locationId', s.new_location_id, 'company', sc.short_name,
			                                                   'code', s.code, 'name', s.name) ORDER BY sc.short_name)
			                   FROM g7_splits s JOIN companies sc ON sc.id = s.company_id
			                  WHERE s.original_location_id = v.location_id AND s.group_id = v.group_id), '[]')
			  FROM g7_review v
			  LEFT JOIN locations l ON l.id = v.location_id
			  LEFT JOIN companies c ON c.id = l.company_id
			 WHERE v.group_id = $1
			 ORDER BY v.kind, l.code, v.detail`, q.nodes.group.ID)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (g7ReviewRow, error) {
			var x g7ReviewRow
			err := row.Scan(&x.Kind, &x.Detail, &x.LocationID, &x.Code, &x.Name, &x.Company, &x.Retired, &x.Deleted, &x.Copies)
			return x, err
		})
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []g7ReviewRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"entries": list, "convertedAt": convertedAt})
}
