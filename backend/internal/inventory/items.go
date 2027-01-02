package inventory

import (
	"bytes"
	"context"
	"encoding/json"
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
	"spjerp/internal/exportcap"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/masters"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Items are company masters. Goods carry stock per branch; services (SAC codes, which start with
// 99) do not. Once an item has stock movements its kind and unit are fixed, since every quantity
// already recorded is in that unit.

// itemProduct names the group product an item is linked to.
type itemProduct struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
}

type item struct {
	ID             uuid.UUID         `json:"id"`
	Code           string            `json:"code"`
	Name           string            `json:"name"`
	Kind           string            `json:"kind"`
	HSN            string            `json:"hsn"`
	Unit           string            `json:"unit"`
	AltUnit        string            `json:"altUnit"`
	AltFactor      string            `json:"altFactor"`
	SalePrice      string            `json:"salePrice"`
	PurchasePrice  string            `json:"purchasePrice"`
	GSTRate        string            `json:"gstRate"`
	GSTSupply      string            `json:"gstSupply"`
	ExpenseAccount *uuid.UUID        `json:"expenseAccountId"`
	ReorderLevel   string            `json:"reorderLevel"`
	BranchLevels   map[string]string `json:"branchLevels"` // branch id: level, where a branch overrides the item's level
	IsActive       bool              `json:"isActive"`
	OnHand         *string           `json:"onHand"` // nil for services
	Low            bool              `json:"low"`    // at or below the reorder level at a branch in view
	Moved          bool              `json:"moved"`  // has stock movements: kind and unit are fixed
	// Product is the group product the item is linked to (PM-01). Its name, kind, HSN, GST rate and
	// unit are then set in Product Master. nil when not linked.
	Product   *itemProduct `json:"product"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt *time.Time   `json:"updatedAt"`
	CreatedBy string       `json:"createdBy"`
	UpdatedBy *string      `json:"updatedBy"`
}

// Units come from the group's Unit of Measure master (MASTER-02, package masters). An item keeps the
// unit it was saved with even when that unit is later deactivated; a new or changed unit must be
// an active unit of the group.

// checkUnit refuses a unit that is not an active unit of the company's group. old is the item's
// unit on file ("" for a new item); keeping it is always allowed.
func checkUnit(ctx context.Context, tx pgx.Tx, company uuid.UUID, unit, old string) error {
	if unit == old {
		return nil
	}
	ok, err := masters.UnitActive(ctx, tx, company, unit)
	if err != nil {
		return err
	}
	if !ok {
		return invalid(map[string]string{"unit": unitMissing(unit)})
	}
	return nil
}

func unitMissing(unit string) string {
	return fmt.Sprintf("%s is not an active unit in the Units of measure list. Choose one from the list, or ask someone who keeps that list to add it.", unit)
}

// itemFilter: $1 search, $2 kind, $3 status, $4 working branch, $5 low stock only.
var itemFrom = `
	FROM items i
	LEFT JOIN users cu ON cu.id = i.created_by
	LEFT JOIN users uu ON uu.id = i.updated_by
	LEFT JOIN LATERAL (SELECT sum(m.qty) AS q, count(*) AS n FROM stock_moves m
	                    WHERE m.item_id = i.id AND ($4::uuid IS NULL OR m.branch_id = $4)) s ON true
	WHERE ($1 = '' OR search_match($1, i.code, i.name, i.hsn_code))
	  AND ($2 = '' OR i.kind = $2)
	  AND ($3 = 'all' OR i.is_active = ($3 <> 'inactive'))
	  AND (NOT $5 OR ` + itemLow + `)
	  AND ($6 = '' OR (i.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $6::date)
	  AND ($7 = '' OR (i.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $7::date)`

// itemLow: the item is at or below its reorder level at the working branch, or at any branch in
// view when there is none.
var itemLow = `(i.kind = 'goods' AND cardinality(` + stock.LowBranches("i.id", "i.reorder_level",
	`CASE WHEN $4::uuid IS NULL THEN `+stock.ViewBranches+` ELSE ARRAY[$4::uuid] END`, stock.OnHandAt("i.id")) + `) > 0)`

var itemCols = `i.id, i.code, i.name, i.kind, i.hsn_code, i.unit, COALESCE(i.alt_unit, ''), COALESCE(trim_scale(i.alt_factor)::text, ''),
	i.sale_price::text, i.purchase_price::text, i.gst_rate::text, i.gst_supply,
	COALESCE(i.expense_account_id::text, ''),
	i.reorder_level::text, COALESCE((SELECT jsonb_object_agg(bl.branch_id::text, bl.reorder_level::text) FROM item_branch_levels bl WHERE bl.item_id = i.id), '{}'::jsonb),
	i.is_active, COALESCE(s.q, 0)::text, ` + itemLow + `,
	EXISTS (SELECT 1 FROM stock_moves x WHERE x.item_id = i.id), i.created_at, i.updated_at,
	(SELECT json_build_object('id', p.id, 'code', p.code, 'name', p.name) FROM products p WHERE p.id = i.product_id),
	COALESCE(cu.full_name, ''), uu.full_name`

func scanItem(row pgx.CollectableRow) (item, error) {
	var it item
	var onHand string
	var levels, product []byte
	var expense string
	err := row.Scan(&it.ID, &it.Code, &it.Name, &it.Kind, &it.HSN, &it.Unit, &it.AltUnit, &it.AltFactor, &it.SalePrice, &it.PurchasePrice, &it.GSTRate, &it.GSTSupply, &expense,
		&it.ReorderLevel, &levels, &it.IsActive, &onHand, &it.Low, &it.Moved, &it.CreatedAt, &it.UpdatedAt, &product, &it.CreatedBy, &it.UpdatedBy)
	if expense != "" {
		id, parseErr := uuid.Parse(expense)
		if parseErr != nil {
			return it, parseErr
		}
		it.ExpenseAccount = &id
	}
	it.BranchLevels = map[string]string{}
	_ = json.Unmarshal(levels, &it.BranchLevels)
	if len(product) > 0 {
		it.Product = &itemProduct{}
		if err == nil {
			err = json.Unmarshal(product, it.Product)
		}
	}
	if it.Kind == "goods" {
		it.OnHand = &onHand
	}
	return it, err
}

type itemQuery struct {
	search, kind, status, from, to string
	low                            bool
}

func readItemQuery(r *http.Request) itemQuery {
	v := r.URL.Query()
	from, to := httpx.ListDates(r)
	f := itemQuery{search: strings.TrimSpace(v.Get("q")), kind: v.Get("kind"), status: v.Get("status"), from: from, to: to, low: v.Get("low") == "1"}
	if f.kind != "goods" && f.kind != "service" {
		f.kind = ""
	}
	if f.status != "inactive" && f.status != "all" {
		f.status = "active"
	}
	if httpx.CharCount(f.search) > 80 {
		f.search = httpx.ClipChars(f.search, 80)
	}
	return f
}

func (h *Handler) listItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f := readItemQuery(r)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 50)
	var list []item
	var units []masters.UnitChoice
	var total, lowCount int
	args := []any{f.search, f.kind, f.status, q.scope.Branch, f.low, f.from, f.to}
	err := h.tx(q, resItem, authz.View, func(tx pgx.Tx) error {
		var err error
		if units, err = masters.ActiveUnits(q.ctx, tx, q.company); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT count(*) `+itemFrom, args...).Scan(&total); err != nil {
			return err
		}
		lowArgs := []any{"", "", "active", q.scope.Branch, true, "", ""}
		if err := tx.QueryRow(q.ctx, `SELECT count(*) `+itemFrom, lowArgs...).Scan(&lowCount); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT `+itemCols+itemFrom+` ORDER BY i.name LIMIT $8 OFFSET $9`,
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
	if units == nil {
		units = []masters.UnitChoice{}
	}
	cost := q.seesCost()
	if !cost {
		for i := range list {
			list[i].PurchasePrice = ""
		}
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
			"import":   anywhere(q.scope, resItem, authz.Import) && anywhere(q.scope, resItem, authz.Create),
			"cost":     cost,
		},
	})
}

type itemInput struct {
	Code           string     `json:"code"`
	Name           string     `json:"name"`
	Kind           string     `json:"kind"`
	HSN            string     `json:"hsn"`
	Unit           string     `json:"unit"`
	AltUnit        string     `json:"altUnit"`
	AltFactor      tax.Dec    `json:"altFactor"`
	SalePrice      tax.Dec    `json:"salePrice"`
	PurchasePrice  tax.Dec    `json:"purchasePrice"`
	GSTRate        tax.Dec    `json:"gstRate"`
	GSTSupply      string     `json:"gstSupply"`
	ExpenseAccount *uuid.UUID `json:"expenseAccountId"`
	ReorderLevel   tax.Dec    `json:"reorderLevel"`
	// BranchLevels overrides the reorder level at some branches: branch id to level, where 0 means
	// not watched there. Branches left out use the item's level. nil leaves the overrides as they are.
	BranchLevels map[string]tax.Dec `json:"branchLevels"`
	IsActive     *bool              `json:"isActive"`
	// ProductID, on create only, makes the item from a group product (PM-02): the item takes the
	// product's name, kind, HSN, GST rate and unit, whatever the request says, and is linked to it.
	ProductID *uuid.UUID `json:"productId"`

	altUnitSent, altFactorSent, gstSupplySent, expenseSent bool
}

// UnmarshalJSON records which optional fields the request actually sent, so a partial edit
// can keep the saved alternate unit, GST supply and expense account.
func (in *itemInput) UnmarshalJSON(b []byte) error {
	type raw itemInput
	var decoded raw
	if err := json.Unmarshal(b, &decoded); err != nil {
		return err
	}
	*in = itemInput(decoded)
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return err
	}
	_, in.altUnitSent = keys["altUnit"]
	_, in.altFactorSent = keys["altFactor"]
	_, in.gstSupplySent = keys["gstSupply"]
	_, in.expenseSent = keys["expenseAccountId"]
	return nil
}

type parsedItem struct {
	in                        itemInput
	sale, purchase, gst, rorl int64
	altFactor                 string              // empty when the item has no alternate unit
	levels                    map[uuid.UUID]int64 // nil: leave the branch overrides as they are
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
	in.HSN, in.Unit, in.AltUnit = t(in.HSN), strings.ToUpper(t(in.Unit)), strings.ToUpper(t(in.AltUnit))
	p := &parsedItem{in: *in}
	f := map[string]string{}
	var err error
	if in.Code != "" && !itemCode.MatchString(in.Code) {
		f["code"] = "Use up to 20 capital letters, digits or -."
	}
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 120 {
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
	altFactor := strings.TrimSpace(string(in.AltFactor))
	switch {
	case in.AltUnit == "" && altFactor == "":
	case in.AltUnit == "" || altFactor == "":
		f["altUnit"] = "Enter both the alternate unit and how many of the item unit it equals."
	case !unitPattern.MatchString(in.AltUnit):
		f["altUnit"] = "Choose an alternate unit, like BAG or KGS."
	case in.AltUnit == in.Unit:
		f["altUnit"] = "The alternate unit must be different from the item unit."
	default:
		n, err := tax.ParseFixed(altFactor, 6)
		if err != nil || n <= 0 {
			f["altFactor"] = "Enter how many of the item unit 1 alternate unit equals, above 0."
		} else {
			p.altFactor = tax.FormatFixed(n, 6)
		}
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
	in.GSTSupply = strings.TrimSpace(in.GSTSupply)
	if in.GSTSupply == "" {
		if p.gst == 0 {
			in.GSTSupply = "nil"
		} else {
			in.GSTSupply = "taxable"
		}
	}
	switch in.GSTSupply {
	case "taxable", "nil", "exempt", "non_gst":
	default:
		f["gstSupply"] = "Choose taxable, nil-rated, exempt or non-GST."
	}
	if in.GSTSupply != "taxable" && p.gst != 0 {
		f["gstSupply"] = "A nil-rated, exempt or non-GST item uses GST rate 0."
	}
	if in.GSTSupply == "taxable" && p.gst == 0 {
		f["gstRate"] = "A taxable item needs a GST rate above 0. Use nil-rated, exempt or non-GST for a supply with no GST."
	}
	p.in.GSTSupply = in.GSTSupply
	if p.rorl, err = tax.ParseFixed(orZero(in.ReorderLevel), tax.ScaleQty); err != nil {
		f["reorderLevel"] = "Enter a quantity, up to 3 decimals."
	}
	if in.Kind == "service" {
		p.rorl = 0
	}
	if in.BranchLevels != nil {
		p.levels = map[uuid.UUID]int64{}
		for k, v := range in.BranchLevels {
			b, err := uuid.Parse(k)
			if err != nil {
				f["branchLevels"] = "A branch in the reorder levels is not valid."
				continue
			}
			if strings.TrimSpace(string(v)) == "" { // blank: use the item's level
				continue
			}
			n, err := tax.ParseFixed(string(v), tax.ScaleQty)
			if err != nil || n < 0 {
				f["branchLevels."+k] = "Enter a quantity, up to 3 decimals."
				continue
			}
			if in.Kind == "goods" {
				p.levels[b] = n
			}
		}
	}
	return p, f
}

// saveLevels replaces the item's branch reorder levels with p.levels, which must name branches the
// user can see in the company. Overrides at branches the user cannot see are kept. It returns the levels as text for the audit log, or nil when nothing changed.
func (q *req) saveLevels(tx pgx.Tx, item uuid.UUID, p *parsedItem) (map[string]any, error) {
	if p.levels == nil {
		return nil, nil
	}
	names := map[uuid.UUID]string{}
	var seen []uuid.UUID
	for _, b := range q.perms.Company.Branches {
		names[b.ID] = b.Name
		seen = append(seen, b.ID)
	}
	for b := range p.levels {
		if _, ok := names[b]; !ok {
			return nil, invalid(map[string]string{"branchLevels": "A branch in the reorder levels is not one of this company's branches."})
		}
	}
	before := map[string]string{}
	rows, err := tx.Query(q.ctx, `SELECT branch_id, reorder_level::text FROM item_branch_levels WHERE item_id = $1 AND branch_id = ANY($2)`, item, seen)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b uuid.UUID
		var l string
		if err := rows.Scan(&b, &l); err != nil {
			rows.Close()
			return nil, err
		}
		before[names[b]] = l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	after := map[string]string{}
	if _, err := tx.Exec(q.ctx, `DELETE FROM item_branch_levels WHERE item_id = $1 AND branch_id = ANY($2)`, item, seen); err != nil {
		return nil, err
	}
	for b, n := range p.levels {
		l := tax.FormatFixed(n, tax.ScaleQty)
		if _, err := tx.Exec(q.ctx, `INSERT INTO item_branch_levels (company_id, item_id, branch_id, reorder_level) VALUES ($1, $2, $3, $4::numeric)`,
			q.company, item, b, l); err != nil {
			return nil, err
		}
		var back string // as the database keeps it, so unchanged levels compare equal
		if err := tx.QueryRow(q.ctx, `SELECT $1::numeric(18,3)::text`, l).Scan(&back); err != nil {
			return nil, err
		}
		after[names[b]] = back
	}
	same := len(before) == len(after)
	for k, v := range after {
		if before[k] != v {
			same = false
		}
	}
	if same {
		return nil, nil
	}
	return map[string]any{"from": before, "to": after}, nil
}

func (h *Handler) createItem(w http.ResponseWriter, r *http.Request) {
	var in itemInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.ProductID == nil { // a product's fields are known only inside the transaction
		if _, f := in.check(); len(f) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
			return
		}
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This item needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var code string
	status := http.StatusCreated
	err = h.tx(q, resItem, authz.Create, func(tx pgx.Tx) error {
		held, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
		if err != nil {
			return err
		}
		if held {
			replay, err := idem.Load(q.ctx, tx, q.company, *key)
			if err != nil {
				return err
			}
			if replay == "" {
				return errors.New("the earlier item left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id, status = parsed, http.StatusOK
			return tx.QueryRow(q.ctx, `SELECT code FROM items WHERE id = $1`, id).Scan(&code)
		}
		var product *groupProduct
		if in.ProductID != nil {
			gp, err := loadGroupProduct(q.ctx, tx, q.company, *in.ProductID)
			if err != nil {
				return err
			}
			product = &gp
			in.Name, in.Kind, in.HSN, in.Unit, in.GSTRate = gp.Name, gp.Kind, gp.HSN, gp.Unit, tax.Dec(gp.GSTRate)
		}
		p, f := in.check()
		if len(f) > 0 {
			return invalid(f)
		}
		if !q.seesCost() { // the form had no purchase price to fill in
			p.purchase = 0
		}
		if err := checkUnit(q.ctx, tx, q.company, p.in.Unit, ""); err != nil {
			return err
		}
		if p.in.AltUnit != "" {
			if err := checkUnit(q.ctx, tx, q.company, p.in.AltUnit, ""); err != nil {
				return err
			}
		}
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
			INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, alt_unit, alt_factor, sale_price, purchase_price, gst_rate, gst_supply, reorder_level, created_by, product_id, expense_account_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), NULLIF($9, '')::numeric, $10::numeric, $11::numeric, $12::numeric, $13, $14::numeric, $15, $16, $17)`,
			id, q.company, code, p.in.Name, p.in.Kind, p.in.HSN, p.in.Unit, p.in.AltUnit, p.altFactor, tax.Money(p.sale), tax.Money(p.purchase),
			tax.FormatFixed(p.gst, tax.ScalePct), p.in.GSTSupply, tax.FormatFixed(p.rorl, tax.ScaleQty), q.p.UserID, in.ProductID, p.in.ExpenseAccount); err != nil {
			return err
		}
		details := map[string]any{"item": p.in.Name, "code": code, "kind": p.in.Kind}
		if product != nil {
			details["product"] = product.Code
			// The product's own history shows which company made an item from it.
			q.audit(tx, "master.product_item_created", "product", product.ID.String(),
				map[string]any{"code": product.Code, "item": map[string]any{"id": id, "code": code}})
		}
		levels, err := q.saveLevels(tx, id, p)
		if err != nil {
			return err
		}
		if levels != nil {
			details["branchLevels"] = levels["to"]
		}
		q.audit(tx, "inventory.item_created", "item", id.String(), details)
		return idem.Save(q.ctx, tx, q.company, *key, id.String())
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		fields := map[string]string{"code": "Another item already uses this code."}
		if pgErr.ConstraintName == "items_company_product_key" {
			fields = map[string]string{"productId": "Another item of this company was just made from this group product. A company has one item for each product."}
		}
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "code": code})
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
			name, kind, hsn, unit, altUnit, altFactor, sale, purchase, gst, supply, rorl, expense string
			active, moved                                                                          bool
			product                                                                                *string
		}
		if err := tx.QueryRow(q.ctx, `
			SELECT name, kind, hsn_code, unit, COALESCE(alt_unit, ''), COALESCE(trim_scale(alt_factor)::text, ''),
			       sale_price::text, purchase_price::text, gst_rate::text, gst_supply, reorder_level::text, COALESCE(expense_account_id::text, ''), is_active,
			       EXISTS (SELECT 1 FROM stock_moves m WHERE m.item_id = items.id),
			       (SELECT p.code FROM products p WHERE p.id = items.product_id)
			  FROM items WHERE id = $1 FOR UPDATE`, id).
			Scan(&old.name, &old.kind, &old.hsn, &old.unit, &old.altUnit, &old.altFactor, &old.sale, &old.purchase, &old.gst, &old.supply, &old.rorl, &old.expense, &old.active, &old.moved, &old.product); err != nil {
			return err
		}
		// PM-01: an item linked to a group product keeps the product's name, kind, HSN, GST rate and
		// unit; the company may change its prices and its other own fields.
		if old.product != nil {
			oldGST, err := tax.ParseFixed(old.gst, tax.ScalePct)
			if err != nil {
				return err
			}
			f := map[string]string{}
			msg := fmt.Sprintf("This item is linked to the group product %s, so this is set in Product Master.", *old.product)
			if p.in.Name != old.name {
				f["name"] = msg
			}
			if p.in.Kind != old.kind {
				f["kind"] = msg
			}
			if p.in.HSN != old.hsn {
				f["hsn"] = msg
			}
			if p.gst != oldGST {
				f["gstRate"] = msg
			}
			if p.in.Unit != old.unit {
				f["unit"] = msg
			}
			if len(f) > 0 {
				return invalid(f)
			}
		}
		if old.moved && old.kind != p.in.Kind {
			return invalid(map[string]string{"kind": "This item has stock movements, so it cannot change between goods and service."})
		}
		if old.moved && old.unit != p.in.Unit {
			return invalid(map[string]string{"unit": fmt.Sprintf("This item has stock movements recorded in %s, so its unit cannot change.", old.unit)})
		}
		if !in.altUnitSent && !in.altFactorSent {
			p.in.AltUnit, p.altFactor = old.altUnit, old.altFactor
		}
		if !in.gstSupplySent {
			p.in.GSTSupply = old.supply
			if p.in.GSTSupply != "taxable" && p.gst != 0 {
				return invalid(map[string]string{"gstSupply": "A nil-rated, exempt or non-GST item uses GST rate 0."})
			}
			if p.in.GSTSupply == "taxable" && p.gst == 0 {
				return invalid(map[string]string{"gstRate": "A taxable item needs a GST rate above 0. Use nil-rated, exempt or non-GST for a supply with no GST."})
			}
		}
		if !in.expenseSent {
			p.in.ExpenseAccount = nil
			if old.expense != "" {
				id, err := uuid.Parse(old.expense)
				if err != nil {
					return err
				}
				p.in.ExpenseAccount = &id
			}
		}
		if err := checkUnit(q.ctx, tx, q.company, p.in.Unit, old.unit); err != nil {
			return err
		}
		if p.in.AltUnit != "" {
			if err := checkUnit(q.ctx, tx, q.company, p.in.AltUnit, old.altUnit); err != nil {
				return err
			}
		}
		if !q.seesCost() { // the form had no purchase price to show, so keep the one on file
			v, err := tax.ParseFixed(old.purchase, tax.ScaleMoney)
			if err != nil {
				return err
			}
			p.purchase = v
		}
		active := old.active
		if p.in.IsActive != nil {
			active = *p.in.IsActive
		}
		sameAlt := old.altUnit == p.in.AltUnit && (p.altFactor == "" && old.altFactor == "" || sameFactor(old.altFactor, p.altFactor))
		same := old.name == p.in.Name && old.kind == p.in.Kind && old.hsn == p.in.HSN && old.unit == p.in.Unit && sameAlt &&
			old.sale == tax.Money(p.sale) && old.purchase == tax.Money(p.purchase) &&
			old.gst == tax.FormatFixed(p.gst, tax.ScalePct) && old.supply == p.in.GSTSupply && old.rorl == tax.FormatFixed(p.rorl, tax.ScaleQty) &&
			old.expense == expenseText(p.in.ExpenseAccount) && old.active == active
		if same && p.levels == nil {
			return nil
		}
		if !same {
			if _, err := tx.Exec(q.ctx, `
			UPDATE items SET name = $2, kind = $3, hsn_code = $4, unit = $5, alt_unit = NULLIF($6, ''), alt_factor = NULLIF($7, '')::numeric,
			       sale_price = $8::numeric, purchase_price = $9::numeric,
			       gst_rate = $10::numeric, gst_supply = $11, reorder_level = $12::numeric, is_active = $13, updated_by = $14, updated_at = now(),
			       expense_account_id = $15
			 WHERE id = $1`,
				id, p.in.Name, p.in.Kind, p.in.HSN, p.in.Unit, p.in.AltUnit, p.altFactor, tax.Money(p.sale), tax.Money(p.purchase),
				tax.FormatFixed(p.gst, tax.ScalePct), p.in.GSTSupply, tax.FormatFixed(p.rorl, tax.ScaleQty), active, q.p.UserID, p.in.ExpenseAccount); err != nil {
				return err
			}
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
		if old.rorl != tax.FormatFixed(p.rorl, tax.ScaleQty) {
			details["reorderLevel"] = map[string]string{"from": old.rorl, "to": tax.FormatFixed(p.rorl, tax.ScaleQty)}
		}
		levels, err := q.saveLevels(tx, id, p)
		if err != nil {
			return err
		}
		if levels != nil {
			details["branchLevels"] = levels
		}
		if same && levels == nil {
			return nil
		}
		if same {
			if _, err := tx.Exec(q.ctx, `UPDATE items SET updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
				return err
			}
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

// exportTruncated is the last line of a file that stopped at the row cap, so it cannot be read as complete.
const exportTruncated = "Incomplete. This file stops at 20000 rows. There are more. Narrow the filters and export again."

// exportItems writes the filtered items as CSV, with stock on hand where the user may see it.
func (h *Handler) exportItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f := readItemQuery(r)
	header := []string{"Code", "Name", "Kind", "HSN/SAC", "Unit", "Sale price", "Purchase price", "GST %", "Reorder level", "On hand", "Status"}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // byte order mark, so Excel reads the file as UTF-8
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write(header)
	n := 0
	cost := q.seesCost()
	err := h.tx(q, resItem, authz.Download, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+itemCols+itemFrom+` ORDER BY i.name LIMIT `+strconv.Itoa(exportLimit+1),
			f.search, f.kind, f.status, q.scope.Branch, f.low, f.from, f.to)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanItem)
		if err != nil {
			return err
		}
		if len(list) > exportLimit {
			return exportcap.ErrTooLarge
		}
		truncated := false
		for _, it := range list {
			onHand, status := "", "Active"
			if it.OnHand != nil {
				onHand = *it.OnHand
			}
			if !it.IsActive {
				status = "Inactive"
			}
			if !cost {
				it.PurchasePrice = ""
			}
			_ = cw.Write([]string{tax.SafeCell(it.Code), tax.SafeCell(it.Name), map[string]string{"goods": "Goods", "service": "Service"}[it.Kind],
				it.HSN, it.Unit, it.SalePrice, it.PurchasePrice, it.GSTRate, it.ReorderLevel, onHand, status})
			n++
		}
		q.audit(tx, "inventory.items_exported", "item", "", map[string]any{"rows": n, "truncated": truncated})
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

// groupProduct is a product of the company's group (PM-01), as an item made from it needs it.
type groupProduct struct {
	ID                                   uuid.UUID
	Code, Name, Kind, HSN, GSTRate, Unit string
}

// loadGroupProduct reads an active product of the company's group for a new item, and refuses one
// that this company has already made or linked an item for.
func loadGroupProduct(ctx context.Context, tx pgx.Tx, company, id uuid.UUID) (groupProduct, error) {
	var gp groupProduct
	var active bool
	err := tx.QueryRow(ctx, `
		SELECT p.id, p.code, p.name, p.kind, p.hsn_code, p.gst_rate::text, COALESCE(p.unit_code, ''), p.is_active AND p.approval_status = 'approved'
		  FROM products p JOIN companies c ON c.group_id = p.group_id
		 WHERE c.id = $1 AND p.id = $2 FOR SHARE OF p`, company, id).
		Scan(&gp.ID, &gp.Code, &gp.Name, &gp.Kind, &gp.HSN, &gp.GSTRate, &gp.Unit, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return gp, invalid(map[string]string{"productId": "Choose a product of your group."})
	}
	if err != nil {
		return gp, err
	}
	if !active {
		return gp, invalid(map[string]string{"productId": fmt.Sprintf("%s is inactive or not yet approved in Product Master.", gp.Code)})
	}
	if gp.Unit == "" {
		return gp, invalid(map[string]string{"productId": fmt.Sprintf("%s has no base unit yet. Confirm its base unit in Product Master first.", gp.Code)})
	}
	var have string
	err = tx.QueryRow(ctx, `SELECT code FROM items WHERE company_id = $1 AND product_id = $2 ORDER BY code LIMIT 1`, company, id).Scan(&have)
	if err == nil {
		return gp, invalid(map[string]string{"productId": fmt.Sprintf("This company already has item %s for %s.", have, gp.Code)})
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return gp, err
	}
	return gp, nil
}

// groupProductChoice is a group product a new item can be made from.
type groupProductChoice struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	HSN     string    `json:"hsn"`
	GSTRate string    `json:"gstRate"`
	Unit    string    `json:"unit"`
}

// listGroupProducts lists the group's active products that this company has no item for yet, for
// the new-item form. It needs the right to create items, not the right to view Product Master.
func (h *Handler) listGroupProducts(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if httpx.CharCount(search) > 80 {
		search = httpx.ClipChars(search, 80)
	}
	var list []groupProductChoice
	err := h.tx(q, resItem, authz.Create, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT p.id, p.code, p.name, p.kind, p.hsn_code, p.gst_rate::text, p.unit_code
			  FROM products p JOIN companies c ON c.group_id = p.group_id
			 WHERE c.id = $1 AND p.is_active AND p.approval_status = 'approved' AND p.unit_code IS NOT NULL
			   AND NOT EXISTS (SELECT 1 FROM items i WHERE i.company_id = $1 AND i.product_id = p.id)
			   AND ($2 = '' OR search_match($2, p.code, p.name))
			 ORDER BY p.name LIMIT 50`, q.company, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (groupProductChoice, error) {
			var x groupProductChoice
			err := r.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &x.HSN, &x.GSTRate, &x.Unit)
			return x, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []groupProductChoice{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"products": list})
}

func expenseText(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func sameFactor(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	x, err1 := tax.ParseFixed(a, 6)
	y, err2 := tax.ParseFixed(b, 6)
	return err1 == nil && err2 == nil && x == y
}
