package inventory

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Godown stock is the branch quantity split by godown when godown masters exist.
// Stock that has not been placed in a godown stays unassigned. The branch total is unchanged.

type godownStockRow struct {
	ItemID     uuid.UUID  `json:"itemId"`
	ItemCode   string     `json:"itemCode"`
	ItemName   string     `json:"itemName"`
	GodownID   *uuid.UUID `json:"godownId"`
	GodownCode *string    `json:"godownCode"`
	Quantity   string     `json:"quantity"`
	Unassigned bool       `json:"unassigned"`
}

func (h *Handler) godownStock(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	asOf := v.Get("asOf")
	bad := map[string]string{}
	if asOf == "" {
		asOf = tax.Today().Format(tax.DateLayout)
	} else if _, err := time.Parse(tax.DateLayout, asOf); err != nil {
		bad["asOf"] = "Use a date like 2026-03-31."
	} else if asOf > tax.Today().Format(tax.DateLayout) {
		bad["asOf"] = "The date cannot be in the future."
	}
	branchText := v.Get("branch")
	branch, err := uuid.Parse(branchText)
	if branchText == "" || err != nil {
		bad["branch"] = "Choose one branch."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	branches, err := h.stockBranches(q, authz.View, "")
	if badBranch(w, r, err) {
		return
	}
	allowed := false
	for _, b := range branches {
		if b.ID == branch {
			allowed = true
		}
	}
	if !allowed {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This branch was not found.")
		return
	}
	var rows []godownStockRow
	err = h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		var placed bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			 WHERE table_schema = 'public' AND table_name = 'stock_moves' AND column_name = 'godown_id')`).Scan(&placed); err != nil {
			return err
		}
		query := `
			SELECT i.id, i.code, i.name, trim_scale(COALESCE(sum(m.qty), 0))::text
			  FROM items i
			  LEFT JOIN stock_moves m ON m.item_id = i.id AND m.branch_id = $2 AND m.move_date <= $3::date
			 WHERE i.company_id = $1 AND i.kind = 'goods' AND i.is_active
			 GROUP BY i.id
			 ORDER BY i.name, i.id`
		if placed {
			var masters bool
			if err := tx.QueryRow(q.ctx, `SELECT to_regclass('public.godowns') IS NOT NULL`).Scan(&masters); err != nil {
				return err
			}
			if masters {
				query = `
			SELECT i.id, i.code, i.name, m.godown_id, g.code, trim_scale(COALESCE(sum(m.qty), 0))::text
			  FROM items i
			  LEFT JOIN stock_moves m ON m.item_id = i.id AND m.branch_id = $2 AND m.move_date <= $3::date
			  LEFT JOIN godowns g ON g.id = m.godown_id
			 WHERE i.company_id = $1 AND i.kind = 'goods' AND i.is_active
			 GROUP BY i.id, m.godown_id, g.code
			 ORDER BY i.name, i.id, g.code`
			} else {
				query = `
			SELECT i.id, i.code, i.name, m.godown_id, NULL::text, trim_scale(COALESCE(sum(m.qty), 0))::text
			  FROM items i
			  LEFT JOIN stock_moves m ON m.item_id = i.id AND m.branch_id = $2 AND m.move_date <= $3::date
			 WHERE i.company_id = $1 AND i.kind = 'goods' AND i.is_active
			 GROUP BY i.id, m.godown_id
			 ORDER BY i.name, i.id`
			}
		}
		found, err := tx.Query(q.ctx, query, q.company, branch, asOf)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var row godownStockRow
			if placed {
				if err := found.Scan(&row.ItemID, &row.ItemCode, &row.ItemName, &row.GodownID, &row.GodownCode, &row.Quantity); err != nil {
					return err
				}
			} else if err := found.Scan(&row.ItemID, &row.ItemCode, &row.ItemName, &row.Quantity); err != nil {
				return err
			}
			row.Unassigned = row.GodownID == nil
			rows = append(rows, row)
		}
		return found.Err()
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if rows == nil {
		rows = []godownStockRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"branchId": branch, "asOf": asOf, "rows": rows})
}
