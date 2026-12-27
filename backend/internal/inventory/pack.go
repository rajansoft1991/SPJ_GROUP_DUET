package inventory

import (
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/category"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

// Pack conversion classifies stock already on hand, or opens packs into loose stock.
// Total quantity and value stay the same. A later bill cancellation does not undo a conversion.

type packInput struct {
	BranchID       string `json:"branchId"`
	ItemID         string `json:"itemId"`
	Kind           string `json:"kind"`
	Packs          string `json:"packs"`
	ManufacturerID string `json:"manufacturerId"`
	PackID         string `json:"packId"`
}

func packQtyText(v int64) string { return tax.FormatFixed(v, tax.ScaleQty) }

func packLoose(packs, size int64) (int64, bool) {
	if packs <= 0 || size <= 0 {
		return 0, false
	}
	// Both values are thousandths. The product stays in thousandths only when it divides exactly.
	prod := packs * size
	if prod%1000 != 0 {
		return 0, false
	}
	return prod / 1000, true
}

func (h *Handler) confirmPackConversion(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in packInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"idempotencyKey": keyMsg})
		return
	}
	key := &k
	branch, err1 := uuid.Parse(in.BranchID)
	item, err2 := uuid.Parse(in.ItemID)
	packs, err3 := tax.ParseFixed(strings.TrimSpace(in.Packs), tax.ScaleQty)
	bad := map[string]string{}
	if err1 != nil {
		bad["branchId"] = "Choose a branch."
	}
	if err2 != nil {
		bad["itemId"] = "Choose an item."
	}
	if in.Kind != "classify" && in.Kind != "break" {
		bad["kind"] = "Choose classify or break."
	}
	if err3 != nil || packs <= 0 {
		bad["packs"] = "Enter a pack quantity greater than zero."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	if !q.perms.CanAt("inventory.stock_adjustment", authz.Create, branch) && !q.perms.Can("inventory.stock_adjustment", authz.Create) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You cannot convert packs at this branch.")
		return
	}
	var out map[string]any
	err := h.tx(q, "inventory.stock_adjustment", authz.Create, func(tx pgx.Tx) error {
		var existing uuid.UUID
		err := tx.QueryRow(q.ctx, `SELECT id FROM pack_conversions WHERE company_id = $1 AND idempotency_key = $2`, q.company, k).Scan(&existing)
		if err == nil {
			if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			out = map[string]any{"id": existing, "replayed": true}
			return nil
		}
		if err != pgx.ErrNoRows {
			return err
		}
		if _, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
			return err
		}
		if hold, err := category.Hold(q.ctx, tx, q.company, &branch, category.Adjustment); err != nil {
			return err
		} else if hold != "" {
			return errPack{hold}
		}
		var maker, pack *uuid.UUID
		if strings.TrimSpace(in.ManufacturerID) != "" {
			id, err := uuid.Parse(in.ManufacturerID)
			if err != nil {
				return errPack{"Choose the manufacturer of these packs."}
			}
			maker = &id
		}
		if strings.TrimSpace(in.PackID) != "" {
			id, err := uuid.Parse(in.PackID)
			if err != nil {
				return errPack{"Choose the pack to open or classify."}
			}
			pack = &id
		}
		var product uuid.UUID
		var version int
		var packSize, packUnit, baseUnit string
		if pack != nil {
			err = tx.QueryRow(q.ctx, `
				SELECT p.id, p.version, trim_scale(s.quantity * su.base_factor / iu.base_factor)::text, s.pack_kind, p.unit_code
				  FROM items i
				  JOIN products p ON p.id = i.product_id
				  JOIN packing_sizes s ON s.id = $3
				  JOIN units_of_measure su ON su.group_id = p.group_id AND su.code = s.unit_code
				  JOIN units_of_measure iu ON iu.group_id = p.group_id AND iu.code = p.unit_code
				 WHERE i.id = $1 AND i.company_id = $2 AND p.approval_status = 'approved'`, item, q.company, *pack).
				Scan(&product, &version, &packSize, &packUnit, &baseUnit)
		} else {
			err = tx.QueryRow(q.ctx, `
				SELECT p.id, p.version, trim_scale(s.quantity)::text, s.pack_kind, p.unit_code
				  FROM items i
				  JOIN products p ON p.id = i.product_id
				  JOIN packing_sizes s ON s.id = p.packing_size_id
				 WHERE i.id = $1 AND i.company_id = $2 AND p.approval_status = 'approved'`, item, q.company).
				Scan(&product, &version, &packSize, &packUnit, &baseUnit)
		}
		if err == pgx.ErrNoRows {
			return errPack{"Link an approved product with a packing size before converting packs."}
		}
		if err != nil {
			return err
		}
		size, err := tax.ParseFixed(packSize, tax.ScaleQty)
		if err != nil {
			return err
		}
		loose, ok := packLoose(packs, size)
		if !ok {
			return errPack{"This pack quantity does not convert to an exact stock quantity."}
		}
		var locked uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT id FROM branches WHERE id = $1 AND company_id = $2 FOR UPDATE`, branch, q.company).Scan(&locked); err != nil {
			return err
		}
		var stockText string
		if err := tx.QueryRow(q.ctx, `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves
			WHERE company_id = $1 AND branch_id = $2 AND item_id = $3
			  AND manufacturer_id IS NOT DISTINCT FROM $4
			  AND packing_size_id IS NOT DISTINCT FROM $5`, q.company, branch, item, maker, pack).Scan(&stockText); err != nil {
			return err
		}
		stock, err := tax.ParseFixed(stockText, tax.ScaleQty)
		if err != nil {
			return err
		}
		var packed, looseQty int64
		err = tx.QueryRow(q.ctx, `SELECT (packed_packs * 1000)::bigint, (loose_qty * 1000)::bigint
			FROM pack_buckets WHERE company_id = $1 AND branch_id = $2 AND item_id = $3
			  AND manufacturer_id IS NOT DISTINCT FROM $4 AND packing_size_id IS NOT DISTINCT FROM $5 FOR UPDATE`,
			q.company, branch, item, maker, pack).Scan(&packed, &looseQty)
		if err == pgx.ErrNoRows {
			packed, looseQty = 0, stock
			if _, err := tx.Exec(q.ctx, `INSERT INTO pack_buckets
				(company_id, branch_id, item_id, packed_packs, loose_qty, pack_size, pack_unit, base_unit, manufacturer_id, packing_size_id)
				VALUES ($1, $2, $3, 0, $4::numeric, $5::numeric, $6, $7, $8, $9)`,
				q.company, branch, item, stockText, packSize, packUnit, baseUnit, maker, pack); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		switch in.Kind {
		case "classify":
			if looseQty < loose {
				return errPack{"There is not enough loose stock to classify that many packs."}
			}
			packed += packs
			looseQty -= loose
		case "break":
			if packed < packs {
				return errPack{"There are not enough packs to open."}
			}
			packed -= packs
			looseQty += loose
		}
		held, ok := packLoose(packed, size)
		if !ok || held+looseQty != stock {
			return errPack{"Packed and loose stock must equal the stock on hand."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pack_buckets SET packed_packs = $4::numeric, loose_qty = $5::numeric
			WHERE company_id = $1 AND branch_id = $2 AND item_id = $3
			  AND manufacturer_id IS NOT DISTINCT FROM $6 AND packing_size_id IS NOT DISTINCT FROM $7`,
			q.company, branch, item, packQtyText(packed), packQtyText(looseQty), maker, pack); err != nil {
			return err
		}
		id := uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pack_conversions
			(id, company_id, branch_id, item_id, product_id, kind, packs, loose_qty, pack_size, pack_unit, base_unit, product_version, idempotency_key, created_by, manufacturer_id, packing_size_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9::numeric,$10,$11,$12,$13,$14,$15,$16)`,
			id, q.company, branch, item, product, in.Kind, packQtyText(packs), packQtyText(loose), packSize, packUnit, baseUnit, version, k, q.p.UserID, maker, pack); err != nil {
			return err
		}
		if err := idem.Save(q.ctx, tx, q.company, k, id.String()); err != nil {
			return err
		}
		out = map[string]any{"id": id, "kind": in.Kind, "packs": packQtyText(packs), "looseQty": packQtyText(loose), "replayed": false}
		return nil
	})
	var pe errPack
	if errors.As(err, &pe) {
		httpx.Fail(w, http.StatusConflict, "pack_refused", pe.msg)
		return
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		httpx.Fail(w, http.StatusConflict, "replay", "This conversion was already saved.")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if out["replayed"] == true {
		status = http.StatusOK
	}
	httpx.JSON(w, status, out)
}

func (h *Handler) listPackConversions(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	rows := []map[string]any{}
	err := h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		found, err := tx.Query(q.ctx, `SELECT id, branch_id, item_id, kind, trim_scale(packs)::text, trim_scale(loose_qty)::text,
			trim_scale(pack_size)::text, pack_unit, base_unit, product_version
			FROM pack_conversions WHERE company_id = $1 ORDER BY created_at, id`, q.company)
		if err != nil {
			return err
		}
		defer found.Close()
		for found.Next() {
			var id, branch, item uuid.UUID
			var kind, packs, loose, size, packUnit, base string
			var version int
			if err := found.Scan(&id, &branch, &item, &kind, &packs, &loose, &size, &packUnit, &base, &version); err != nil {
				return err
			}
			rows = append(rows, map[string]any{"id": id, "branchId": branch, "itemId": item, "kind": kind, "packs": packs,
				"looseQty": loose, "packSize": size, "packUnit": packUnit, "baseUnit": base, "productVersion": version})
		}
		return found.Err()
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversions": rows})
}

type errPack struct{ msg string }

func (e errPack) Error() string { return e.msg }
