package masters

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Duet D2.4 (Rajan, 27 Dec 2026): what the stock picker may offer for one company item on a
// voucher line: the product's approved manufacturers and their packs, whether a manufacturer is
// required, and the units a quantity may be typed in with their exact factor to the item's unit.
// Factors come from UM-02 (two units of one dimension, by base factor) and PM-03 (the product's
// other units). A factor or pack size that is not exact at 3 decimals of the item's unit is left
// out, so the picker never rounds a quantity. Read only; the line itself is checked when saved.

// pickResources are the vouchers whose users may read pick options.
var pickResources = []string{"sales.invoice", "purchase.bill", "inventory.stock_transfer", "inventory.stock_adjustment", "inventory.stock_ledger"}

type pickPack struct {
	ID           uuid.UUID `json:"id"`
	Code         string    `json:"code"`
	Name         string    `json:"name"`
	Quantity     string    `json:"quantity"`
	Unit         string    `json:"unit"`
	ItemQuantity *string   `json:"itemQuantity"` // one pack in the item's unit; nil when not exact
}

type pickMaker struct {
	ID    uuid.UUID  `json:"id"`
	Code  string     `json:"code"`
	Name  string     `json:"name"`
	Packs []pickPack `json:"packs"`
}

type pickUnit struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Factor string `json:"factor"` // 1 of this unit = factor of the item's unit
	Source string `json:"source"` // item, dimension or product
}

type pickOptions struct {
	ItemID               uuid.UUID   `json:"itemId"`
	Unit                 string      `json:"unit"`
	ProductID            *uuid.UUID  `json:"productId"`
	ManufacturerRequired bool        `json:"manufacturerRequired"`
	Manufacturers        []pickMaker `json:"manufacturers"`
	Units                []pickUnit  `json:"units"`
}

// PickRoutes mounts GET /pick-options/{itemID} inside /c/{companyID}, for any voucher user.
func (h *Handler) PickRoutes(r chi.Router) {
	r.With(needAnyView(pickResources)).Get("/pick-options/{itemID}", h.pickOptions)
	r.With(needAnyView(pickResources)).Get("/pick-stock", h.pickStock)
}

func needAnyView(resources []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := authz.ScopeFrom(r.Context())
			ok := false
			if s != nil {
				for _, res := range resources {
					ok = ok || s.Perms.Can(res, authz.View)
				}
			}
			if !ok {
				httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) pickOptions(w http.ResponseWriter, r *http.Request) {
	item, err := uuid.Parse(chi.URLParam(r, "itemID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	q := begin(r)
	out := pickOptions{ItemID: item, Manufacturers: []pickMaker{}, Units: []pickUnit{}}
	err = h.tx(q, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `
			SELECT i.unit, i.product_id, COALESCE(p.manufacturer_required, false)
			  FROM items i LEFT JOIN products p ON p.id = i.product_id
			 WHERE i.id = $1 AND i.company_id = $2`, item, q.company).Scan(&out.Unit, &out.ProductID, &out.ManufacturerRequired); err != nil {
			return err
		}
		// exact(x) keeps x only when it has at most 3 decimals: the item quantity's scale.
		units, err := tx.Query(q.ctx, `
			WITH iu AS (SELECT dimension, base_factor FROM units_of_measure WHERE group_id = $1 AND code = $2),
			     conv AS (
			       SELECT u.code, u.name, u.base_factor / iu.base_factor AS f, 'dimension' AS src, u.sort_order
			         FROM units_of_measure u, iu
			        WHERE u.group_id = $1 AND u.is_active AND iu.dimension IS NOT NULL AND u.dimension = iu.dimension AND u.code <> $2
			       UNION ALL
			       SELECT pu.unit_code, u.name, pu.quantity, 'product', u.sort_order
			         FROM product_units pu JOIN products p ON p.id = pu.product_id
			         JOIN units_of_measure u ON u.group_id = pu.group_id AND u.code = pu.unit_code
			        WHERE pu.product_id = $3 AND pu.is_active AND p.unit_code = $2)
			SELECT code, name, trim_scale(f)::text, src FROM conv
			 WHERE f > 0 AND f = round(f, 6)
			 ORDER BY sort_order, code`, q.group, out.Unit, out.ProductID)
		if err != nil {
			return err
		}
		out.Units = append(out.Units, pickUnit{Code: out.Unit, Name: out.Unit, Factor: "1", Source: "item"})
		for units.Next() {
			var u pickUnit
			if err := units.Scan(&u.Code, &u.Name, &u.Factor, &u.Source); err != nil {
				units.Close()
				return err
			}
			out.Units = append(out.Units, u)
		}
		units.Close()
		if err := units.Err(); err != nil {
			return err
		}
		if out.ProductID == nil {
			return nil
		}
		rows, err := tx.Query(q.ctx, `
			SELECT m.id, m.code, m.name, s.id, s.code, s.name, trim_scale(s.quantity)::text, s.unit_code,
			       CASE WHEN s.unit_code = $2 THEN trim_scale(s.quantity)::text
			            ELSE (SELECT trim_scale(s.quantity * su.base_factor / iu.base_factor)::text
			                    FROM units_of_measure su, units_of_measure iu
			                   WHERE su.group_id = $3 AND su.code = s.unit_code AND iu.group_id = $3 AND iu.code = $2
			                     AND su.dimension IS NOT NULL AND su.dimension = iu.dimension
			                     AND s.quantity * su.base_factor / iu.base_factor = round(s.quantity * su.base_factor / iu.base_factor, 3))
			       END
			  FROM product_manufacturers pm
			  JOIN manufacturers m ON m.id = pm.manufacturer_id AND m.is_active
			  LEFT JOIN product_manufacturer_packs pp ON pp.product_id = pm.product_id AND pp.manufacturer_id = pm.manufacturer_id
			  LEFT JOIN packing_sizes s ON s.id = pp.packing_size_id AND s.is_active
			 WHERE pm.product_id = $1 AND pm.is_active
			 ORDER BY m.name, s.quantity NULLS LAST`, *out.ProductID, out.Unit, q.group)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var mk pickMaker
			var pid *uuid.UUID
			var pcode, pname, pqty, punit *string
			var itemQty *string
			if err := rows.Scan(&mk.ID, &mk.Code, &mk.Name, &pid, &pcode, &pname, &pqty, &punit, &itemQty); err != nil {
				return err
			}
			n := len(out.Manufacturers)
			if n == 0 || out.Manufacturers[n-1].ID != mk.ID {
				mk.Packs = []pickPack{}
				out.Manufacturers = append(out.Manufacturers, mk)
				n++
			}
			if pid != nil && pcode != nil {
				out.Manufacturers[n-1].Packs = append(out.Manufacturers[n-1].Packs,
					pickPack{ID: *pid, Code: *pcode, Name: *pname, Quantity: *pqty, Unit: *punit, ItemQuantity: itemQty})
			}
		}
		return rows.Err()
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
			return
		}
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---- Stock by manufacturer and pack (Rajan, 27 Dec 2026 10:49 IST) ----

type pickApproval struct {
	ItemID         uuid.UUID   `json:"itemId"`
	ManufacturerID uuid.UUID   `json:"manufacturerId"`
	PackIDs        []uuid.UUID `json:"packIds"`
}

type pickBalance struct {
	ItemID         uuid.UUID  `json:"itemId"`
	ManufacturerID *uuid.UUID `json:"manufacturerId"` // nil: stock whose lines named no manufacturer
	PackID         *uuid.UUID `json:"packId"`
	Quantity       string     `json:"quantity"`
}

type pickStock struct {
	BranchID      uuid.UUID      `json:"branchId"`
	AsOf          string         `json:"asOf"`
	Manufacturers []pickMakerRef `json:"manufacturers"`
	Approvals     []pickApproval `json:"approvals"`
	Balances      []pickBalance  `json:"balances"`
}

type pickMakerRef struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
}

// pickStock answers GET /pick-stock?branch=&asOf=: the approvals of the company's product-linked
// items (catalogue) and, apart from them, the branch's stock on the date by item, manufacturer and
// pack (d24_maker_stock over Cursor's stock moves). Approval is not availability: the picker
// offers outward only what the balances hold, or what the item may sell below zero.
func (h *Handler) pickStock(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "invalid", "Check the highlighted fields.", map[string]string{"branch": "Choose a branch."})
		return
	}
	asOf := r.URL.Query().Get("asOf")
	if asOf == "" {
		asOf = tax.Today().Format(tax.DateLayout)
	} else if _, err := time.Parse(tax.DateLayout, asOf); err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "invalid", "Check the highlighted fields.", map[string]string{"asOf": "Use a date like 2026-03-31."})
		return
	}
	q := begin(r)
	seen := false
	for _, res := range pickResources {
		seen = seen || q.perms.CanAt(res, authz.View, branch)
	}
	if !seen {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
		return
	}
	out := pickStock{BranchID: branch, AsOf: asOf, Manufacturers: []pickMakerRef{}, Approvals: []pickApproval{}, Balances: []pickBalance{}}
	err = h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT i.id, m.id, m.code, m.name,
			       COALESCE(array_agg(pp.packing_size_id) FILTER (WHERE pp.packing_size_id IS NOT NULL AND s.is_active), '{}')
			  FROM items i
			  JOIN product_manufacturers pm ON pm.product_id = i.product_id AND pm.is_active
			  JOIN manufacturers m ON m.id = pm.manufacturer_id AND m.is_active
			  LEFT JOIN product_manufacturer_packs pp ON pp.product_id = pm.product_id AND pp.manufacturer_id = pm.manufacturer_id
			  LEFT JOIN packing_sizes s ON s.id = pp.packing_size_id
			 WHERE i.company_id = $1 AND i.is_active
			 GROUP BY i.id, m.id, m.code, m.name
			 ORDER BY m.name`, q.company)
		if err != nil {
			return err
		}
		makers := map[uuid.UUID]bool{}
		for rows.Next() {
			var a pickApproval
			var ref pickMakerRef
			if err := rows.Scan(&a.ItemID, &ref.ID, &ref.Code, &ref.Name, &a.PackIDs); err != nil {
				rows.Close()
				return err
			}
			a.ManufacturerID = ref.ID
			out.Approvals = append(out.Approvals, a)
			if !makers[ref.ID] {
				makers[ref.ID] = true
				out.Manufacturers = append(out.Manufacturers, ref)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		bal, err := tx.Query(q.ctx, `
			SELECT s.item_id, s.manufacturer_id, s.packing_size_id, trim_scale(s.quantity)::text
			  FROM d24_maker_stock($1, $2::date) s JOIN items i ON i.id = s.item_id
			 WHERE i.company_id = $3
			 ORDER BY s.item_id, s.manufacturer_id NULLS LAST, s.packing_size_id NULLS LAST`, branch, asOf, q.company)
		if err != nil {
			return err
		}
		out.Balances, err = pgx.CollectRows(bal, func(row pgx.CollectableRow) (pickBalance, error) {
			var b pickBalance
			err := row.Scan(&b.ItemID, &b.ManufacturerID, &b.PackID, &b.Quantity)
			return b, err
		})
		if out.Balances == nil {
			out.Balances = []pickBalance{}
		}
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
