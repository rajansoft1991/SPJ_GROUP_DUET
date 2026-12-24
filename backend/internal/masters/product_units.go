package masters

// PM-03: other units of a group product. "1 <other unit> = quantity <product unit>", exact, at most
// 6 decimals (COMMON-04: conversion ratio exact; the base may be a bag). Two units of one known
// dimension already convert by UM-02 base factors, so such a pair is refused here. A master only:
// no document, stock quantity, price or posting reads it yet. The quantity locks with the product's
// unit, once any item of the group is linked (PM-01); after that a wrong entry is made inactive.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// maxProductUnits caps the other units of one product.
const maxProductUnits = 10

// scaleConversion is the decimals of a product unit's quantity.
const scaleConversion = 6

// ProductUnit is one other unit of a product.
type ProductUnit struct {
	ID        uuid.UUID  `json:"id"`
	Unit      string     `json:"unit"`
	UnitName  string     `json:"unitName"`
	Quantity  string     `json:"quantity"` // 1 Unit = Quantity of the product's unit
	Active    bool       `json:"active"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

func (h *Handler) productUnitRoutes(r chi.Router) {
	r.Get("/{productID}/units", h.listProductUnits)
	r.Post("/{productID}/units", h.addProductUnit)
	r.Put("/{productID}/units/{unitID}", h.updateProductUnit)
}

func readProductUnits(q *req, tx pgx.Tx, product uuid.UUID) ([]ProductUnit, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT pu.id, pu.unit_code, u.name, trim_scale(pu.quantity)::text, pu.is_active, pu.version, pu.created_at, pu.updated_at
		  FROM product_units pu JOIN units_of_measure u ON u.group_id = pu.group_id AND u.code = pu.unit_code
		 WHERE pu.product_id = $1 AND pu.group_id = $2
		 ORDER BY pu.is_active DESC, pu.unit_code`, product, q.group)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProductUnit, error) {
		var x ProductUnit
		err := r.Scan(&x.ID, &x.Unit, &x.UnitName, &x.Quantity, &x.Active, &x.Version, &x.CreatedAt, &x.UpdatedAt)
		return x, err
	})
	if list == nil {
		list = []ProductUnit{}
	}
	return list, err
}

func (h *Handler) listProductUnits(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	q := begin(r)
	var p Product
	var list []ProductUnit
	err = h.tx(q, func(tx pgx.Tx) error {
		var err error
		if p, err = getProduct(q.ctx, tx, q.group, id, false); err != nil {
			return err
		}
		list, err = readProductUnits(q, tx, id)
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"unit": p.Unit, "locked": p.Locked, "units": list})
}

type productUnitInput struct {
	Unit     *string `json:"unit"`
	Quantity *string `json:"quantity"`
	IsActive *bool   `json:"isActive"`
	Version  *int    `json:"version"`
}

// parseConversion reads "1 other unit = quantity product unit".
func parseConversion(s string) (string, bool) {
	n, err := tax.ParseFixed(strings.TrimSpace(s), scaleConversion)
	if err != nil || n <= 0 || n > 999_999_999_999*1_000_000 {
		return "", false
	}
	return tax.FormatFixed(n, scaleConversion), true
}

// sameDimension reports whether two units of the group share a known dimension (UM-02), so they
// already convert by their base factors.
func sameDimension(q *req, tx pgx.Tx, a, b string) (string, bool, error) {
	var dim *string
	err := tx.QueryRow(q.ctx, `
		SELECT x.dimension FROM units_of_measure x JOIN units_of_measure y ON y.group_id = x.group_id
		 WHERE x.group_id = $1 AND x.code = $2 AND y.code = $3 AND x.dimension IS NOT NULL AND x.dimension = y.dimension`,
		q.group, a, b).Scan(&dim)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil || dim == nil {
		return "", false, err
	}
	return *dim, true, nil
}

func (h *Handler) addProductUnit(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in productUnitInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	unit := ""
	if in.Unit != nil {
		unit = strings.ToUpper(strings.TrimSpace(*in.Unit))
	}
	if unit == "" {
		f["unit"] = "Choose a unit."
	}
	qty, ok := "", false
	if in.Quantity != nil {
		qty, ok = parseConversion(*in.Quantity)
	}
	if !ok {
		f["quantity"] = "Enter a quantity above 0, with up to 6 decimals."
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	var out ProductUnit
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, id, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("A product's units are the same in every company of the group, so adding one needs the right to edit products given at the group.")
		}
		if unit == p.Unit {
			return fieldErrors{"unit": fmt.Sprintf("%s is the product's own unit.", unit)}
		}
		var active bool
		err = tx.QueryRow(q.ctx, `SELECT is_active FROM units_of_measure WHERE group_id = $1 AND code = $2`, q.group, unit).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return fieldErrors{"unit": "Choose an active unit of the group."}
		}
		if err != nil {
			return err
		}
		if dim, same, err := sameDimension(q, tx, unit, p.Unit); err != nil {
			return err
		} else if same {
			return fieldErrors{"unit": fmt.Sprintf("%s and %s are both %s units, which already convert by their unit definitions.", unit, p.Unit, strings.ToLower(dim))}
		}
		var n int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM product_units WHERE product_id = $1`, id).Scan(&n); err != nil {
			return err
		}
		if n >= maxProductUnits {
			return fieldErrors{"unit": fmt.Sprintf("A product can have up to %d other units.", maxProductUnits)}
		}
		uid, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO product_units (id, group_id, product_id, unit_code, quantity, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric, $6)`, uid, q.group, id, unit, qty, q.p.UserID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return fieldErrors{"unit": fmt.Sprintf("%s already has %s. Change that one, or make it active again.", p.Code, unit)}
			}
			return err
		}
		q.auditProduct(tx, "unit_added", id.String(), map[string]any{"code": p.Code, "unit": unit, "quantity": trimDec(qty), "productUnit": p.Unit})
		list, err := readProductUnits(q, tx, id)
		for _, x := range list {
			if x.ID == uid {
				out = x
			}
		}
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateProductUnit(w http.ResponseWriter, r *http.Request) {
	pid, err1 := uuid.Parse(chi.URLParam(r, "productID"))
	uid, err2 := uuid.Parse(chi.URLParam(r, "unitID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This unit of the product was not found.")
		return
	}
	var in productUnitInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the product again and repeat the change.")
		return
	}
	qty := ""
	if in.Quantity != nil {
		var ok bool
		if qty, ok = parseConversion(*in.Quantity); !ok {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"quantity": "Enter a quantity above 0, with up to 6 decimals."})
			return
		}
	}
	q := begin(r)
	var out ProductUnit
	var stale bool
	err := h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, pid, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("A product's units are the same in every company of the group, so changing one needs the right to edit products given at the group.")
		}
		var old struct {
			unit, qty string
			active    bool
			version   int
		}
		err = tx.QueryRow(q.ctx, `SELECT unit_code, quantity::text, is_active, version FROM product_units
			 WHERE id = $1 AND product_id = $2 AND group_id = $3 FOR UPDATE`, uid, pid, q.group).Scan(&old.unit, &old.qty, &old.active, &old.version)
		if err != nil {
			return err
		}
		if old.version != *in.Version {
			stale = true
			return nil
		}
		details := map[string]any{"code": p.Code, "unit": old.unit}
		newQty, active := old.qty, old.active
		if in.Unit != nil && strings.ToUpper(strings.TrimSpace(*in.Unit)) != old.unit {
			return fieldErrors{"unit": "The unit cannot change. Make this one inactive and add the other unit."}
		}
		if qty != "" && qty != old.qty {
			if p.Locked {
				return fieldErrors{"quantity": fmt.Sprintf("%d items in the group are linked to %s, so this conversion can no longer change. Make it inactive if it is wrong.", p.LinkedItems, p.Code)}
			}
			details["quantity"] = map[string]string{"from": trimDec(old.qty), "to": trimDec(qty)}
			newQty = qty
		}
		if in.IsActive != nil && *in.IsActive != old.active {
			if *in.IsActive {
				var ok bool
				if err := tx.QueryRow(q.ctx, `SELECT is_active FROM units_of_measure WHERE group_id = $1 AND code = $2`, q.group, old.unit).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return fieldErrors{"isActive": fmt.Sprintf("%s is inactive in Units of measure. Make it active there first.", old.unit)}
				}
			}
			active = *in.IsActive
			details["active"] = active
		}
		if len(details) > 2 {
			if _, err := tx.Exec(q.ctx, `UPDATE product_units SET quantity = $2::numeric, is_active = $3, version = version + 1,
				   updated_by = $4, updated_at = now() WHERE id = $1`, uid, newQty, active, q.p.UserID); err != nil {
				return err
			}
			q.auditProduct(tx, "unit_changed", pid.String(), details)
		}
		list, err := readProductUnits(q, tx, pid)
		for _, x := range list {
			if x.ID == uid {
				out = x
			}
		}
		return err
	})
	if stale {
		httpx.Fail(w, http.StatusConflict, "conflict", "Someone changed this unit of the product after you opened it. Look at it again and repeat the change.")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This unit of the product was not found.")
		return
	}
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// trimDec drops trailing zeros of a decimal text: "50.000000" is "50", "0.045000" is "0.045".
func trimDec(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}
