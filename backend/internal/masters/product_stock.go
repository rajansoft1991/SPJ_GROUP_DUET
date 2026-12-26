package masters

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
)

// Duet D2.4: a group product's stock switches and its manufacturers with their packs.
//
// Allow Negative Stock, Allow Loose Sale and Manufacturer Required are off by default. Changing one
// needs the right to edit products at the group and a reason, and is audited. They are settings:
// whether a stock line may go below zero, open a pack or leave the manufacturer blank is decided at
// posting by Cursor's stock contract, which reads them. Loose stock does not exist yet, so turning
// Allow Loose Sale off has no loose balance to check; that check joins the contract with the first
// loose bucket.
//
// A product names any number of manufacturers, each with the packs it comes in. A manufacturer that
// stops being offered is made inactive, never deleted, so stock and documents keep naming it.

func (h *Handler) productStockRoutes(r chi.Router) {
	r.Put("/{productID}/stock-rules", h.setProductStockRules)
	r.Get("/{productID}/manufacturers", h.productManufacturers)
	r.Put("/{productID}/manufacturers", h.setProductManufacturers)
}

type stockRulesInput struct {
	AllowNegativeStock   *bool  `json:"allowNegativeStock"`
	AllowLooseSale       *bool  `json:"allowLooseSale"`
	ManufacturerRequired *bool  `json:"manufacturerRequired"`
	Reason               string `json:"reason"`
}

func productID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	pid, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return pid, false
	}
	return pid, true
}

func (q *req) canEditProducts(tx pgx.Tx, why string) error {
	can, err := q.rightsOn(tx, ResProduct)
	if err != nil {
		return err
	}
	if !can.Edit {
		return forbidden(why + " applies in every company of the group, so it needs the right to edit products given at the group.")
	}
	return nil
}

func (h *Handler) setProductStockRules(w http.ResponseWriter, r *http.Request) {
	pid, ok := productID(w, r)
	if !ok {
		return
	}
	var in stockRulesInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	q := begin(r)
	var out Product
	err := h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, pid, true)
		if err != nil {
			return err
		}
		if err := q.canEditProducts(tx, "A product's stock setting"); err != nil {
			return err
		}
		changes := map[string]any{}
		set := func(field string, cur bool, next *bool) bool {
			if next == nil || *next == cur {
				return cur
			}
			changes[field] = map[string]any{"from": cur, "to": *next}
			return *next
		}
		neg := set("allowNegativeStock", p.AllowNegativeStock, in.AllowNegativeStock)
		loose := set("allowLooseSale", p.AllowLooseSale, in.AllowLooseSale)
		maker := set("manufacturerRequired", p.ManufacturerRequired, in.ManufacturerRequired)
		if len(changes) == 0 {
			out = p
			return nil
		}
		if in.Reason == "" {
			return fieldErrors{"reason": "Say why this setting changes."}
		}
		if loose && p.Kind == "service" {
			return fieldErrors{"allowLooseSale": "A service has no packs to open."}
		}
		if neg && p.Kind == "service" {
			return fieldErrors{"allowNegativeStock": "A service keeps no stock."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE products SET allow_negative_stock = $2, allow_loose_sale = $3, manufacturer_required = $4,
			updated_by = $5, updated_at = now() WHERE id = $1`, pid, neg, loose, maker, q.p.UserID); err != nil {
			return err
		}
		changes["code"], changes["reason"] = p.Code, in.Reason
		q.auditProduct(tx, "stock_rules_changed", pid.String(), changes)
		out, err = getProduct(q.ctx, tx, q.group, pid, false)
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type packRef struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Quantity string    `json:"quantity"`
	Unit     string    `json:"unit"`
	Active   bool      `json:"active"`
}

type productMaker struct {
	Manufacturer Ref        `json:"manufacturer"`
	Active       bool       `json:"active"`
	Packs        []packRef  `json:"packs"`
	AddedAt      time.Time  `json:"addedAt"`
	UpdatedAt    *time.Time `json:"updatedAt"`
}

func listMakers(q *req, tx pgx.Tx, pid uuid.UUID) ([]productMaker, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT m.id, m.code, m.name, m.is_active, pm.is_active, pm.created_at, pm.updated_at,
		       COALESCE((SELECT json_agg(json_build_object('id', s.id, 'code', s.code, 'name', s.name,
		                     'quantity', trim_scale(s.quantity)::text, 'unit', s.unit_code, 'active', s.is_active) ORDER BY s.quantity, s.code)
		                   FROM product_manufacturer_packs pp JOIN packing_sizes s ON s.id = pp.packing_size_id
		                  WHERE pp.product_id = pm.product_id AND pp.manufacturer_id = pm.manufacturer_id), '[]')
		  FROM product_manufacturers pm JOIN manufacturers m ON m.id = pm.manufacturer_id
		 WHERE pm.product_id = $1 AND pm.group_id = $2
		 ORDER BY pm.is_active DESC, m.name`, pid, q.group)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (productMaker, error) {
		var x productMaker
		err := r.Scan(&x.Manufacturer.ID, &x.Manufacturer.Code, &x.Manufacturer.Name, &x.Manufacturer.Active, &x.Active, &x.AddedAt, &x.UpdatedAt, &x.Packs)
		return x, err
	})
}

func (h *Handler) productManufacturers(w http.ResponseWriter, r *http.Request) {
	pid, ok := productID(w, r)
	if !ok {
		return
	}
	q := begin(r)
	var out struct {
		Manufacturers        []productMaker `json:"manufacturers"`
		ManufacturerRequired bool           `json:"manufacturerRequired"`
		Unit                 string         `json:"unit"`
		CanEdit              bool           `json:"canEdit"`
	}
	err := h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, pid, false)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		out.ManufacturerRequired, out.Unit, out.CanEdit = p.ManufacturerRequired, p.Unit, can.Edit
		out.Manufacturers, err = listMakers(q, tx, pid)
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type makerInput struct {
	ManufacturerID string   `json:"manufacturerId"`
	PackingSizeIDs []string `json:"packingSizeIds"`
}

// setProductManufacturers replaces the product's offered manufacturers and their packs. A listed
// manufacturer is active with exactly the listed packs; one left out becomes inactive.
func (h *Handler) setProductManufacturers(w http.ResponseWriter, r *http.Request) {
	pid, ok := productID(w, r)
	if !ok {
		return
	}
	var in struct {
		Manufacturers []makerInput `json:"manufacturers"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Manufacturers) > 50 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"manufacturers": "Name at most 50 manufacturers."})
		return
	}
	q := begin(r)
	var out []productMaker
	err := h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, pid, true)
		if err != nil {
			return err
		}
		if err := q.canEditProducts(tx, "A product's manufacturer list"); err != nil {
			return err
		}
		if p.Kind == "service" && len(in.Manufacturers) > 0 {
			return fieldErrors{"manufacturers": "A service has no manufacturer."}
		}
		before, err := listMakers(q, tx, pid)
		if err != nil {
			return err
		}
		seen := map[uuid.UUID]bool{}
		f := map[string]string{}
		type entry struct {
			maker uuid.UUID
			packs []uuid.UUID
		}
		var entries []entry
		for i, m := range in.Manufacturers {
			key := fmt.Sprintf("manufacturers.%d", i)
			mid, err := uuid.Parse(m.ManufacturerID)
			if err != nil {
				f[key] = "Choose a manufacturer."
				continue
			}
			if seen[mid] {
				f[key] = "This manufacturer is listed twice."
				continue
			}
			seen[mid] = true
			var active bool
			err = tx.QueryRow(q.ctx, `SELECT is_active FROM manufacturers WHERE id = $1 AND group_id = $2 FOR SHARE`, mid, q.group).Scan(&active)
			if errors.Is(err, pgx.ErrNoRows) {
				f[key] = "Choose a manufacturer of this group of companies."
				continue
			}
			if err != nil {
				return err
			}
			e := entry{maker: mid}
			packSeen := map[uuid.UUID]bool{}
			for _, raw := range m.PackingSizeIDs {
				sid, err := uuid.Parse(raw)
				if err != nil || packSeen[sid] {
					f[key] = "Choose each pack once."
					continue
				}
				packSeen[sid] = true
				var unit string
				var packActive, fits bool
				err = tx.QueryRow(q.ctx, `
					SELECT s.unit_code, s.is_active, $3 = '' OR s.unit_code = $3 OR (pu.dimension IS NOT NULL AND pu.dimension = u.dimension)
					  FROM packing_sizes s
					  JOIN units_of_measure pu ON pu.group_id = s.group_id AND pu.code = s.unit_code
					  LEFT JOIN units_of_measure u ON u.group_id = s.group_id AND u.code = $3
					 WHERE s.id = $1 AND s.group_id = $2 FOR SHARE OF s`, sid, q.group, p.Unit).Scan(&unit, &packActive, &fits)
				switch {
				case errors.Is(err, pgx.ErrNoRows):
					f[key] = "Choose packs of this group of companies."
				case err != nil:
					return err
				case !fits:
					f[key] = fmt.Sprintf("A pack in %s does not measure the same as the product's base unit %s.", unit, p.Unit)
				case !packActive && !hasPack(before, mid, sid):
					f[key] = "An inactive pack cannot be added."
				default:
					e.packs = append(e.packs, sid)
				}
			}
			if !active && !hasMaker(before, mid) {
				f[key] = "An inactive manufacturer cannot be added."
			}
			entries = append(entries, e)
		}
		if len(f) > 0 {
			return fieldErrors(f)
		}
		for _, e := range entries {
			if _, err := tx.Exec(q.ctx, `INSERT INTO product_manufacturers (group_id, product_id, manufacturer_id, created_by) VALUES ($1, $2, $3, $4)
				ON CONFLICT (product_id, manufacturer_id) DO UPDATE SET is_active = true,
				  updated_by = CASE WHEN product_manufacturers.is_active THEN product_manufacturers.updated_by ELSE EXCLUDED.created_by END,
				  updated_at = CASE WHEN product_manufacturers.is_active THEN product_manufacturers.updated_at ELSE now() END`,
				q.group, pid, e.maker, q.p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `DELETE FROM product_manufacturer_packs WHERE product_id = $1 AND manufacturer_id = $2 AND NOT (packing_size_id = ANY($3))`,
				pid, e.maker, e.packs); err != nil {
				return err
			}
			for _, s := range e.packs {
				if _, err := tx.Exec(q.ctx, `INSERT INTO product_manufacturer_packs (group_id, product_id, manufacturer_id, packing_size_id, created_by)
					VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, q.group, pid, e.maker, s, q.p.UserID); err != nil {
					return err
				}
			}
		}
		keep := make([]uuid.UUID, 0, len(entries))
		for _, e := range entries {
			keep = append(keep, e.maker)
		}
		if _, err := tx.Exec(q.ctx, `UPDATE product_manufacturers SET is_active = false, updated_by = $3, updated_at = now()
			WHERE product_id = $1 AND is_active AND NOT (manufacturer_id = ANY($2))`, pid, keep, q.p.UserID); err != nil {
			return err
		}
		after, err := listMakers(q, tx, pid)
		if err != nil {
			return err
		}
		if summary(before) != summary(after) {
			q.auditProduct(tx, "manufacturers_changed", pid.String(), map[string]any{"code": p.Code, "from": summary(before), "to": summary(after)})
		}
		out = after
		return nil
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"manufacturers": out})
}

func hasMaker(list []productMaker, id uuid.UUID) bool {
	for _, m := range list {
		if m.Manufacturer.ID == id {
			return true
		}
	}
	return false
}

func hasPack(list []productMaker, maker, pack uuid.UUID) bool {
	for _, m := range list {
		if m.Manufacturer.ID == maker {
			for _, p := range m.Packs {
				if p.ID == pack {
					return true
				}
			}
		}
	}
	return false
}

// summary is a stable text of the active manufacturers and packs, for the audit's before and after.
func summary(list []productMaker) string {
	var b strings.Builder
	for _, m := range list {
		if !m.Active {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("; ")
		}
		b.WriteString(m.Manufacturer.Code)
		codes := make([]string, 0, len(m.Packs))
		for _, p := range m.Packs {
			codes = append(codes, p.Code)
		}
		if len(codes) > 0 {
			b.WriteString(" (" + strings.Join(codes, ", ") + ")")
		}
	}
	return b.String()
}
