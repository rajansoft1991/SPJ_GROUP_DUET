package inventory

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Items are company masters. Goods carry stock per branch; services (SAC codes, which start with
// 99) do not. Once an item has stock movements its kind and unit are fixed, since every quantity
// already recorded is in that unit.

type item struct {
	ID            uuid.UUID  `json:"id"`
	Code          string     `json:"code"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	HSN           string     `json:"hsn"`
	Unit          string     `json:"unit"`
	SalePrice     string     `json:"salePrice"`
	PurchasePrice string     `json:"purchasePrice"`
	GSTRate       string     `json:"gstRate"`
	ReorderLevel  string     `json:"reorderLevel"`
	IsActive      bool       `json:"isActive"`
	OnHand        *string    `json:"onHand"` // nil for services
	Low           bool       `json:"low"`    // at or below the reorder level
	Moved         bool       `json:"moved"`  // has stock movements: kind and unit are fixed
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     *time.Time `json:"updatedAt"`
}

// Units offered by the item form: the GST unit quantity codes most used, plus JOB for services.
var units = []struct {
	Code string `json:"code"`
	Name string `json:"name"`
}{
	{"NOS", "Numbers"}, {"PCS", "Pieces"}, {"SET", "Sets"}, {"PRS", "Pairs"}, {"DOZ", "Dozens"},
	{"KGS", "Kilograms"}, {"GMS", "Grams"}, {"TON", "Tonnes"}, {"QTL", "Quintals"},
	{"LTR", "Litres"}, {"MLT", "Millilitres"}, {"MTR", "Metres"}, {"CMS", "Centimetres"},
	{"SQM", "Square metres"}, {"SQF", "Square feet"}, {"BOX", "Boxes"}, {"CTN", "Cartons"},
	{"BAG", "Bags"}, {"PAC", "Packs"}, {"ROL", "Rolls"}, {"BTL", "Bottles"}, {"UNT", "Units"},
	{"JOB", "Jobs (services)"}, {"OTH", "Others"},
}

// itemFilter: $1 search, $2 kind, $3 status, $4 working branch, $5 low stock only.
const itemFrom = `
	FROM items i
	LEFT JOIN LATERAL (SELECT sum(m.qty) AS q, count(*) AS n FROM stock_moves m
	                    WHERE m.item_id = i.id AND ($4::uuid IS NULL OR m.branch_id = $4)) s ON true
	WHERE ($1 = '' OR i.name ILIKE '%' || $1 || '%' OR i.code ILIKE $1 || '%' OR i.hsn_code LIKE $1 || '%')
	  AND ($2 = '' OR i.kind = $2)
	  AND ($3 = 'all' OR i.is_active = ($3 <> 'inactive'))
	  AND (NOT $5 OR (i.kind = 'goods' AND i.reorder_level > 0 AND COALESCE(s.q, 0) <= i.reorder_level))`

const itemCols = `i.id, i.code, i.name, i.kind, i.hsn_code, i.unit, i.sale_price::text, i.purchase_price::text, i.gst_rate::text,
	i.reorder_level::text, i.is_active, COALESCE(s.q, 0)::text, i.kind = 'goods' AND i.reorder_level > 0 AND COALESCE(s.q, 0) <= i.reorder_level,
	EXISTS (SELECT 1 FROM stock_moves x WHERE x.item_id = i.id), i.created_at, i.updated_at`

func scanItem(row pgx.CollectableRow) (item, error) {
	var it item
	var onHand string
	err := row.Scan(&it.ID, &it.Code, &it.Name, &it.Kind, &it.HSN, &it.Unit, &it.SalePrice, &it.PurchasePrice, &it.GSTRate,
		&it.ReorderLevel, &it.IsActive, &onHand, &it.Low, &it.Moved, &it.CreatedAt, &it.UpdatedAt)
	if it.Kind == "goods" {
		it.OnHand = &onHand
	}
	return it, err
}

type itemQuery struct {
	search, kind, status string
	low                  bool
}

func readItemQuery(r *http.Request) itemQuery {
	v := r.URL.Query()
	f := itemQuery{search: strings.TrimSpace(v.Get("q")), kind: v.Get("kind"), status: v.Get("status"), low: v.Get("low") == "1"}
	if f.kind != "goods" && f.kind != "service" {
		f.kind = ""
	}
	if f.status != "inactive" && f.status != "all" {
		f.status = "active"
	}
	if len(f.search) > 80 {
		f.search = f.search[:80]
	}
	return f
}

func (h *Handler) listItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f := readItemQuery(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	const size = 50
	var list []item
	var total, lowCount int
	args := []any{f.search, f.kind, f.status, q.scope.Branch, f.low}
	err := h.tx(q, resItem, authz.View, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT count(*) `+itemFrom, args...).Scan(&total); err != nil {
			return err
		}
		lowArgs := []any{"", "", "active", q.scope.Branch, true}
		if err := tx.QueryRow(q.ctx, `SELECT count(*) `+itemFrom, lowArgs...).Scan(&lowCount); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT `+itemCols+itemFrom+` ORDER BY i.name LIMIT $6 OFFSET $7`,
			append(args, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanItem)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	var where *string
	if q.scope.Branch != nil {
		for _, b := range q.perms.Company.Branches {
			if b.ID == *q.scope.Branch {
				where = &b.Name
			}
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size, "lowCount": lowCount, "stockAt": where,
		"units": units, "gstRates": tax.Rates(),
		"can": map[string]bool{
			"create":   anywhere(q.scope, resItem, authz.Create),
			"edit":     anywhere(q.scope, resItem, authz.Edit),
			"download": anywhere(q.scope, resItem, authz.Download),
		},
	})
}

type itemInput struct {
	Code          string  `json:"code"`
	Name          string  `json:"name"`
	Kind          string  `json:"kind"`
	HSN           string  `json:"hsn"`
	Unit          string  `json:"unit"`
	SalePrice     tax.Dec `json:"salePrice"`
	PurchasePrice tax.Dec `json:"purchasePrice"`
	GSTRate       tax.Dec `json:"gstRate"`
	ReorderLevel  tax.Dec `json:"reorderLevel"`
	IsActive      *bool   `json:"isActive"`
}

type parsedItem struct {
	in                        itemInput
	sale, purchase, gst, rorl int64
}

var (
	itemCode    = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,19}$`)
	unitPattern = regexp.MustCompile(`^[A-Z]{2,8}$`)
)

func orZero(d tax.Dec) string {
	if strings.TrimSpace(string(d)) == "" {
		return "0"
	}
	return string(d)
}

func (in *itemInput) check() (*parsedItem, map[string]string) {
	t := strings.TrimSpace
	in.Code, in.Name, in.Kind = strings.ToUpper(t(in.Code)), t(in.Name), t(in.Kind)
	in.HSN, in.Unit = t(in.HSN), strings.ToUpper(t(in.Unit))
	p := &parsedItem{in: *in}
	f := map[string]string{}
	var err error
	if in.Code != "" && !itemCode.MatchString(in.Code) {
		f["code"] = "Use up to 20 capital letters, digits or -."
	}
	if len(in.Name) < 2 || len(in.Name) > 120 {
		f["name"] = "Use 2 to 120 characters."
	}
	switch in.Kind {
	case "goods", "service":
	default:
		f["kind"] = "Choose goods or service."
	}
	switch {
	case !tax.HSNPattern.MatchString(in.HSN):
		f["hsn"] = "Use 4, 6 or 8 digits."
	case in.Kind == "service" && !strings.HasPrefix(in.HSN, "99"):
		f["hsn"] = "A service uses a SAC code, which starts with 99."
	case in.Kind == "goods" && strings.HasPrefix(in.HSN, "99"):
		f["hsn"] = "Codes starting with 99 are SAC codes for services. Use the HSN code of the goods."
	}
	if !unitPattern.MatchString(in.Unit) {
		f["unit"] = "Choose a unit, like NOS or KGS."
	}
	if p.sale, err = tax.ParseFixed(orZero(in.SalePrice), tax.ScaleMoney); err != nil {
		f["salePrice"] = "Enter a price, up to 2 decimals."
	}
	if p.purchase, err = tax.ParseFixed(orZero(in.PurchasePrice), tax.ScaleMoney); err != nil {
		f["purchasePrice"] = "Enter a price, up to 2 decimals."
	}
	if p.gst, err = tax.ParseFixed(string(in.GSTRate), tax.ScalePct); err != nil || !tax.ValidRate(p.gst) {
		f["gstRate"] = "Choose a GST rate."
	}
	if p.rorl, err = tax.ParseFixed(orZero(in.ReorderLevel), tax.ScaleQty); err != nil {
		f["reorderLevel"] = "Enter a quantity, up to 3 decimals."
	}
	if in.Kind == "service" {
		p.rorl = 0
	}
	return p, f
}

func (h *Handler) createItem(w http.ResponseWriter, r *http.Request) {
	var in itemInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, f := in.check()
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var code string
	err = h.tx(q, resItem, authz.Create, func(tx pgx.Tx) error {
		code = p.in.Code
		if code == "" { // next free ITM001 or SRV001 style code
			prefix := map[string]string{"goods": "ITM", "service": "SRV"}[p.in.Kind]
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM 4)::int), 0) + 1 FROM items WHERE code ~ ('^' || $1 || '[0-9]{1,9}$')`,
				prefix).Scan(&n); err != nil {
				return err
			}
			code = fmt.Sprintf("%s%03d", prefix, n)
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, purchase_price, gst_rate, reorder_level, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, $10::numeric, $11::numeric, $12)`,
			id, q.company, code, p.in.Name, p.in.Kind, p.in.HSN, p.in.Unit, tax.Money(p.sale), tax.Money(p.purchase),
			tax.FormatFixed(p.gst, tax.ScalePct), tax.FormatFixed(p.rorl, tax.ScaleQty), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "inventory.item_created", "item", id.String(), map[string]any{"item": p.in.Name, "code": code, "kind": p.in.Kind})
		return nil
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"code": "Another item already uses this code."})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "code": code})
}

func (h *Handler) updateItem(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "itemID")
	if !ok {
		return
	}
	var in itemInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Code = "" // fixed once created
	p, f := in.check()
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	err := h.companyTx(q, resItem, authz.Edit, func(tx pgx.Tx) error {
		var old struct {
			name, kind, unit, sale, purchase, gst string
			active, moved                         bool
		}
		if err := tx.QueryRow(q.ctx, `
			SELECT name, kind, unit, sale_price::text, purchase_price::text, gst_rate::text, is_active,
			       EXISTS (SELECT 1 FROM stock_moves m WHERE m.item_id = items.id)
			  FROM items WHERE id = $1 FOR UPDATE`, id).
			Scan(&old.name, &old.kind, &old.unit, &old.sale, &old.purchase, &old.gst, &old.active, &old.moved); err != nil {
			return err
		}
		if old.moved && old.kind != p.in.Kind {
			return invalid(map[string]string{"kind": "This item has stock movements, so it cannot change between goods and service."})
		}
		if old.moved && old.unit != p.in.Unit {
			return invalid(map[string]string{"unit": fmt.Sprintf("This item has stock movements recorded in %s, so its unit cannot change.", old.unit)})
		}
		active := old.active
		if p.in.IsActive != nil {
			active = *p.in.IsActive
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE items SET name = $2, kind = $3, hsn_code = $4, unit = $5, sale_price = $6::numeric, purchase_price = $7::numeric,
			       gst_rate = $8::numeric, reorder_level = $9::numeric, is_active = $10, updated_by = $11, updated_at = now()
			 WHERE id = $1`,
			id, p.in.Name, p.in.Kind, p.in.HSN, p.in.Unit, tax.Money(p.sale), tax.Money(p.purchase),
			tax.FormatFixed(p.gst, tax.ScalePct), tax.FormatFixed(p.rorl, tax.ScaleQty), active, q.p.UserID); err != nil {
			return err
		}
		// Price and tax changes are what auditors look for, so they are recorded with both values.
		details := map[string]any{"item": p.in.Name}
		if old.name != p.in.Name {
			details["previousName"] = old.name
		}
		for k, v := range map[string][2]string{
			"salePrice": {old.sale, tax.Money(p.sale)}, "purchasePrice": {old.purchase, tax.Money(p.purchase)},
			"gstRate": {old.gst, tax.FormatFixed(p.gst, tax.ScalePct)},
		} {
			if v[0] != v[1] {
				details[k] = map[string]string{"from": v[0], "to": v[1]}
			}
		}
		if old.active != active {
			details["active"] = active
		}
		q.audit(tx, "inventory.item_updated", "item", id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const exportLimit = 20000

// exportItems writes the filtered items as CSV, with stock on hand where the user may see it.
func (h *Handler) exportItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f := readItemQuery(r)
	header := []string{"Code", "Name", "Kind", "HSN/SAC", "Unit", "Sale price", "Purchase price", "GST %", "Reorder level", "On hand", "Status"}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // byte order mark, so Excel reads the file as UTF-8
	cw := csv.NewWriter(&buf)
	_ = cw.Write(header)
	n := 0
	err := h.tx(q, resItem, authz.Download, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+itemCols+itemFrom+` ORDER BY i.name LIMIT `+strconv.Itoa(exportLimit),
			f.search, f.kind, f.status, q.scope.Branch, f.low)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanItem)
		if err != nil {
			return err
		}
		for _, it := range list {
			onHand, status := "", "Active"
			if it.OnHand != nil {
				onHand = *it.OnHand
			}
			if !it.IsActive {
				status = "Inactive"
			}
			_ = cw.Write([]string{tax.SafeCell(it.Code), tax.SafeCell(it.Name), map[string]string{"goods": "Goods", "service": "Service"}[it.Kind],
				it.HSN, it.Unit, it.SalePrice, it.PurchasePrice, it.GSTRate, it.ReorderLevel, onHand, status})
			n++
		}
		q.audit(tx, "inventory.items_exported", "item", "", map[string]any{"rows": n})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("items-%s.csv", tax.Today().Format("20060102")), buf.Bytes())
}

func sendCSV(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}
