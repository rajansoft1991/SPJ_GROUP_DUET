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

// Maker stock is the branch quantity split by manufacturer and pack. A move with no
// manufacturer stays unassigned. An optional godown narrows the same split. The branch total
// is the sum of every row.

type makerStockRow struct {
	ItemID         uuid.UUID  `json:"itemId"`
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
	GodownID       *uuid.UUID `json:"godownId"`
	Quantity       string     `json:"quantity"`
	Unassigned     bool       `json:"unassigned"`
}

func (h *Handler) makerStock(w http.ResponseWriter, r *http.Request) {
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
	var godown *uuid.UUID
	if g := v.Get("godown"); g != "" {
		id, err := uuid.Parse(g)
		if err != nil {
			bad["godown"] = "Choose one godown."
		} else {
			godown = &id
		}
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
	rows := []makerStockRow{}
	err = h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		found, err := tx.Query(q.ctx, `
			SELECT m.item_id, m.manufacturer_id, m.packing_size_id,
			       CASE WHEN $4::uuid IS NULL THEN NULL ELSE m.godown_id END,
			       trim_scale(sum(m.qty))::text
			  FROM stock_moves m
			  JOIN items i ON i.id = m.item_id AND i.company_id = $1
			 WHERE m.branch_id = $2 AND m.move_date <= $3::date
			   AND ($4::uuid IS NULL OR m.godown_id = $4)
			 GROUP BY m.item_id, m.manufacturer_id, m.packing_size_id,
			          CASE WHEN $4::uuid IS NULL THEN NULL ELSE m.godown_id END
			HAVING sum(m.qty) <> 0
			 ORDER BY m.item_id, m.manufacturer_id NULLS LAST, m.packing_size_id NULLS LAST`,
			q.company, branch, asOf, godown)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var row makerStockRow
			if err := found.Scan(&row.ItemID, &row.ManufacturerID, &row.PackID, &row.GodownID, &row.Quantity); err != nil {
				return err
			}
			row.Unassigned = row.ManufacturerID == nil
			rows = append(rows, row)
		}
		return found.Err()
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"branchId": branch, "asOf": asOf, "rows": rows})
}
