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

// Product-stock read contract for business screens. One row is one company item at one branch
// on the requested date. A linked product keeps its manufacturer; an unlinked item stays its own
// bucket and is never treated as another manufacturer's stock.

type productStockRow struct {
	ItemID         uuid.UUID  `json:"itemId"`
	ItemCode       string     `json:"itemCode"`
	ItemName       string     `json:"itemName"`
	Unit           string     `json:"unit"`
	ProductID      *uuid.UUID `json:"productId"`
	ProductCode    *string    `json:"productCode"`
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	Linked         bool       `json:"linked"`
	Quantity       string     `json:"quantity"`
	NegativeOpen   bool       `json:"negativeOpen"`
	PackedPacks    string     `json:"packedPacks"`
	LooseQty       string     `json:"looseQty"`
	AllowLooseSale bool       `json:"allowLooseSale"`
}

func (h *Handler) productStock(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	purpose := v.Get("purpose")
	asOf := v.Get("asOf")
	bad := map[string]string{}
	switch purpose {
	case "inward", "sale", "transfer":
	default:
		bad["purpose"] = "Choose inward, sale or transfer."
	}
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
	var rows []productStockRow
	err = h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		found, err := tx.Query(q.ctx, `
			SELECT i.id, i.code, i.name, i.unit, i.product_id, p.code, p.manufacturer_id,
			       trim_scale(COALESCE(sum(m.qty), 0))::text,
			       COALESCE(c.allow_negative_stock AND b.allow_negative_stock AND p.allow_negative_stock, false),
			       trim_scale(COALESCE((SELECT sum(pb.packed_packs) FROM pack_buckets pb
			         WHERE pb.company_id = i.company_id AND pb.branch_id = $2 AND pb.item_id = i.id), 0))::text,
			       trim_scale(COALESCE((SELECT sum(pb.loose_qty) FROM pack_buckets pb
			         WHERE pb.company_id = i.company_id AND pb.branch_id = $2 AND pb.item_id = i.id), COALESCE(sum(m.qty), 0)))::text,
			       COALESCE(p.allow_loose_sale, false)
			  FROM items i
			  JOIN companies c ON c.id = i.company_id
			  JOIN branches b ON b.id = $2 AND b.company_id = i.company_id
			  LEFT JOIN products p ON p.id = i.product_id
			  LEFT JOIN stock_moves m ON m.item_id = i.id AND m.branch_id = $2 AND m.move_date <= $3::date
			 WHERE i.company_id = $1 AND i.kind = 'goods' AND i.is_active
			 GROUP BY i.id, i.company_id, p.code, p.manufacturer_id, c.allow_negative_stock, b.allow_negative_stock, p.allow_negative_stock,
			          p.allow_loose_sale
			 ORDER BY i.name, i.id`, q.company, branch, asOf)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var row productStockRow
			if err := found.Scan(&row.ItemID, &row.ItemCode, &row.ItemName, &row.Unit, &row.ProductID, &row.ProductCode, &row.ManufacturerID, &row.Quantity, &row.NegativeOpen, &row.PackedPacks, &row.LooseQty, &row.AllowLooseSale); err != nil {
				return err
			}
			row.Linked = row.ProductID != nil
			if !row.Linked {
				row.NegativeOpen = false
			}
			qtyZeroOrNeg := row.Quantity == "0" || (len(row.Quantity) > 0 && row.Quantity[0] == '-')
			switch purpose {
			case "sale":
				if qtyZeroOrNeg && !row.NegativeOpen {
					continue
				}
			case "transfer":
				if qtyZeroOrNeg {
					continue
				}
			}
			rows = append(rows, row)
		}
		return found.Err()
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if rows == nil {
		rows = []productStockRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"branchId": branch, "asOf": asOf, "purpose": purpose, "rows": rows,
	})
}
