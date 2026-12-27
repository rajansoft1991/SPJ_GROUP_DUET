package masters

// PM-01: Product Master core. A product is one group-wide identity: code, name, kind, HSN/SAC, GST
// rate and unit, with its classification from the UM-01 masters. Each company's items stay its own
// and may be linked to a product, one at a time, from a review list; nothing is linked by a name
// match. On linking, the item takes the product's name; its kind, HSN, GST rate and unit must already
// be the product's. Once any item of the group is linked, the product's name, kind, HSN, GST rate and
// unit are locked, so no linked item's tax changes from here. Stock, posting, pricing and billing are
// not touched.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ResProduct is the screen of the Product Master.
const ResProduct = "master.product"

// resItem is the company's item screen; linking an item changes it.
const resItem = "inventory.item"

// Product is one product of the group.
type Product struct {
	ID           uuid.UUID  `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"`
	HSN          string     `json:"hsn"`
	GSTRate      string     `json:"gstRate"`
	Unit         string     `json:"unit"`
	ProductGroup *Ref       `json:"productGroup"`
	SubGroup     *Ref       `json:"productSubGroup"`
	Category     *Ref       `json:"category"`
	Manufacturer *Ref       `json:"manufacturer"`
	PackingSize  *Ref       `json:"packingSize"`
	Active       bool       `json:"active"`
	Version      int        `json:"version"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    *time.Time `json:"updatedAt"`
	// LinkedItems counts the items linked to it in every company of the group; above zero, the
	// name, kind, HSN, GST rate and unit are locked.
	LinkedItems int  `json:"linkedItems"`
	Locked      bool `json:"locked"`
	// PM-06: pending, approved or rejected. Only an approved product can be linked to an item.
	Approval        string     `json:"approval"`
	SubmittedBy     *string    `json:"submittedBy"` // name of the person who sent it for approval
	SubmittedByYou  bool       `json:"submittedByYou"`
	ApprovedBy      *string    `json:"approvedBy"`
	ApprovedAt      *time.Time `json:"approvedAt"`
	RejectionReason *string    `json:"rejectionReason"`
	submitter       *uuid.UUID
	// DUET-FIX 14: Stop Billing holds new bills of this product in every company of the group.
	StopBilling       bool    `json:"stopBilling"`
	StopBillingReason *string `json:"stopBillingReason"`
	// AllowNegativeStock and AllowLooseSale are the group product gates of the stock contract (#122).
	// Duet D2.4 adds Manufacturer Required and how many manufacturers the product names.
	// An empty Unit means the base unit is not confirmed yet.
	AllowNegativeStock   bool `json:"allowNegativeStock"`
	AllowLooseSale       bool `json:"allowLooseSale"`
	ManufacturerRequired bool `json:"manufacturerRequired"`
	Manufacturers        int  `json:"manufacturers"`
}

func (h *Handler) productRoutes(r chi.Router, groupOnly bool) {
	r.Route("/products", func(r chi.Router) {
		r.Use(need(ResProduct))
		r.Get("/", h.listProducts)
		r.Post("/", h.createProduct)
		r.Get("/choices", h.productChoices)
		r.Put("/{productID}", h.updateProduct)
		r.Get("/{productID}/history", h.productHistory)
		r.Put("/{productID}/billing", h.setProductBilling)
		r.Put("/{productID}/negative-stock", h.setProductNegativeStock)
		r.Put("/{productID}/loose-sale", h.setProductLooseSale)
		h.productStockRoutes(r)
		h.productUnitRoutes(r)
		h.productCodeRoutes(r)
		h.productAttributeRoutes(r)
		h.productApprovalRoutes(r)
		if groupOnly {
			return
		}
		r.Get("/link-review", h.linkReview)
		r.Post("/{productID}/links", h.linkItem)
		r.Post("/{productID}/links/{itemID}/unlink", h.unlinkItem)
	})
}

const productSelect = `SELECT p.id, p.code, p.name, p.kind, p.hsn_code, trim_scale(p.gst_rate)::text, COALESCE(p.unit_code, ''),
	pg.id, pg.code, pg.name, pg.is_active, sg.id, sg.code, sg.name, sg.is_active,
	pc.id, pc.code, pc.name, pc.is_active, mf.id, mf.code, mf.name, mf.is_active,
	ps.id, ps.code, ps.name, ps.is_active,
	p.is_active, p.version, p.created_at, p.updated_at, pm01_product_items(p.group_id, p.id),
	p.approval_status, p.submitted_by, su.full_name, ua.full_name, p.approved_at, p.rejection_reason, p.stop_billing, p.stop_billing_reason,
	p.allow_negative_stock, p.allow_loose_sale, p.manufacturer_required,
	(SELECT count(*) FROM product_manufacturers m WHERE m.product_id = p.id AND m.is_active)
  FROM products p
  LEFT JOIN users su              ON su.id = p.submitted_by
  LEFT JOIN users ua              ON ua.id = p.approved_by
  LEFT JOIN product_groups pg     ON pg.id = p.product_group_id
  LEFT JOIN product_sub_groups sg ON sg.id = p.product_sub_group_id
  LEFT JOIN product_categories pc ON pc.id = p.category_id
  LEFT JOIN manufacturers mf      ON mf.id = p.manufacturer_id
  LEFT JOIN packing_sizes ps      ON ps.id = p.packing_size_id`

type nullRef struct {
	id         *uuid.UUID
	code, name *string
	active     *bool
}

func (n *nullRef) targets() []any { return []any{&n.id, &n.code, &n.name, &n.active} }
func (n *nullRef) ref() *Ref {
	if n.id == nil {
		return nil
	}
	return &Ref{ID: *n.id, Code: *n.code, Name: *n.name, Active: *n.active}
}

func scanProduct(row pgx.Row) (Product, error) {
	var p Product
	var refs [5]nullRef
	t := []any{&p.ID, &p.Code, &p.Name, &p.Kind, &p.HSN, &p.GSTRate, &p.Unit}
	for i := range refs {
		t = append(t, refs[i].targets()...)
	}
	t = append(t, &p.Active, &p.Version, &p.CreatedAt, &p.UpdatedAt, &p.LinkedItems,
		&p.Approval, &p.submitter, &p.SubmittedBy, &p.ApprovedBy, &p.ApprovedAt, &p.RejectionReason, &p.StopBilling, &p.StopBillingReason,
		&p.AllowNegativeStock, &p.AllowLooseSale, &p.ManufacturerRequired, &p.Manufacturers)
	if err := row.Scan(t...); err != nil {
		return p, err
	}
	p.ProductGroup, p.SubGroup, p.Category, p.Manufacturer, p.PackingSize = refs[0].ref(), refs[1].ref(), refs[2].ref(), refs[3].ref(), refs[4].ref()
	p.Locked = p.LinkedItems > 0
	return p, nil
}

func getProduct(ctx context.Context, tx pgx.Tx, group, id uuid.UUID, lock bool) (Product, error) {
	q := productSelect + ` WHERE p.id = $1 AND p.group_id = $2`
	if lock {
		q += ` FOR UPDATE OF p`
	}
	return scanProduct(tx.QueryRow(ctx, q, id, group))
}

func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	if status != "inactive" && status != "all" {
		status = "active"
	}
	search, ok := searchTerm(v.Get("q"))
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "bad_search", fmt.Sprintf("Search with up to %d characters of text.", MaxSearch))
		return
	}
	page, _ := strconv.Atoi(v.Get("page"))
	if page < 1 {
		page = 1
	}
	size, _ := strconv.Atoi(v.Get("pageSize"))
	if size < 1 || size > MaxPageSize {
		size = 25
	}
	from, to := httpx.ListDates(r)
	approval := v.Get("approval")
	if approval != "pending" && approval != "approved" && approval != "rejected" {
		approval = ""
	}
	where := ` WHERE p.group_id = $1 AND ($2 = 'all' OR p.is_active = ($2 = 'active')) AND ($4 = '' OR p.approval_status = $4)
	   AND ($3 = '' OR p.code ILIKE $3 || '%' OR p.name ILIKE '%' || $3 || '%' OR p.hsn_code LIKE $3 || '%'
	        OR EXISTS (SELECT 1 FROM product_codes pc WHERE pc.product_id = p.id AND pc.is_active AND pc.code = upper($3)))
	   AND ($5 = '' OR (p.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $5::date)
	   AND ($6 = '' OR (p.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $6::date)`
	var list []Product
	var total int
	var can rights
	var canApprove bool
	err := h.tx(q, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM products p`+where, q.group, status, search, approval, from, to).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, productSelect+where+` ORDER BY p.code LIMIT $7 OFFSET $8`, q.group, status, search, approval, from, to, size, (page-1)*size)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Product, error) { return scanProduct(r) })
		if err != nil {
			return err
		}
		if can, err = q.rightsOn(tx, ResProduct); err != nil {
			return err
		}
		canApprove, err = q.canApprove(tx)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []Product{}
	}
	for i := range list {
		q.mark(&list[i])
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"products": list, "total": total, "page": page, "pageSize": size, "can": can,
		"canLink": q.perms.Can(resItem, authz.Edit), "canApprove": canApprove})
}

// productInput is a new product, or a change to one: in a change only the fields sent are changed,
// and a reference sent as "" is cleared.
type productInput struct {
	Code           *string `json:"code"`
	Name           *string `json:"name"`
	Kind           *string `json:"kind"`
	HSN            *string `json:"hsn"`
	GSTRate        *string `json:"gstRate"`
	Unit           *string `json:"unit"`
	ProductGroupID *string `json:"productGroupId"`
	SubGroupID     *string `json:"productSubGroupId"`
	CategoryID     *string `json:"categoryId"`
	ManufacturerID *string `json:"manufacturerId"`
	PackingSizeID  *string `json:"packingSizeId"`
	IsActive       *bool   `json:"isActive"`
	Version        *int    `json:"version"`
}

// draft is a product's own fields as they will be saved.
type draft struct {
	Code, Name, Kind, HSN, Unit string
	GST                         int64
	Refs                        [5]*uuid.UUID // group, sub-group, category, manufacturer, packing size
	Active                      bool
}

var refFields = [5]string{"productGroupId", "productSubGroupId", "categoryId", "manufacturerId", "packingSizeId"}

// apply puts the sent fields on d and checks them; creating needs every required field.
func (in *productInput) apply(d *draft, creating bool) map[string]string {
	f := map[string]string{}
	if creating {
		c := ""
		if in.Code != nil {
			c = strings.ToUpper(strings.TrimSpace(*in.Code))
		}
		if !entryCode.MatchString(c) {
			f["code"] = "Use 2 to 20 capital letters, digits, - or _, starting with a letter or digit. It cannot change later."
		}
		d.Code = c
	}
	need := func(p *string, field, msg string) (string, bool) {
		if p == nil {
			if creating {
				f[field] = msg
			}
			return "", false
		}
		return strings.TrimSpace(*p), true
	}
	if v, ok := need(in.Name, "name", "Use 2 to 120 characters."); ok {
		v = tidy(v)
		if n := utf8.RuneCountInString(v); !utf8.ValidString(v) || n < 2 || n > 120 {
			f["name"] = "Use 2 to 120 characters."
		}
		d.Name = v
	}
	if v, ok := need(in.Kind, "kind", "Choose goods or service."); ok {
		if v != "goods" && v != "service" {
			f["kind"] = "Choose goods or service."
		}
		d.Kind = v
	}
	if v, ok := need(in.HSN, "hsn", "Use 4, 6 or 8 digits."); ok {
		d.HSN = v
	}
	if v, ok := need(in.GSTRate, "gstRate", "Choose a GST rate."); ok {
		g, err := tax.ParseFixed(v, tax.ScalePct)
		if err != nil || !tax.ValidRate(g) {
			f["gstRate"] = "Choose a GST rate."
		}
		d.GST = g
	}
	// Duet D2.4: the base unit may stay unset until someone confirms it; once set it stays set.
	if in.Unit != nil {
		u := strings.ToUpper(strings.TrimSpace(*in.Unit))
		if u == "" && d.Unit != "" {
			f["unit"] = "The base unit is set, so it cannot be removed. Choose another unit if nothing uses it yet."
		}
		d.Unit = u
	}
	if _, ok := f["hsn"]; !ok && d.HSN != "" || creating {
		switch {
		case !tax.HSNPattern.MatchString(d.HSN):
			f["hsn"] = "Use 4, 6 or 8 digits."
		case d.Kind == "service" && !strings.HasPrefix(d.HSN, "99"):
			f["hsn"] = "A service uses a SAC code, which starts with 99."
		case d.Kind == "goods" && strings.HasPrefix(d.HSN, "99"):
			f["hsn"] = "Codes starting with 99 are SAC codes for services. Use the HSN code of the goods."
		}
	}
	for i, p := range []*string{in.ProductGroupID, in.SubGroupID, in.CategoryID, in.ManufacturerID, in.PackingSizeID} {
		if p == nil {
			continue
		}
		if strings.TrimSpace(*p) == "" {
			d.Refs[i] = nil
			continue
		}
		id, err := uuid.Parse(strings.TrimSpace(*p))
		if err != nil {
			f[refFields[i]] = "Choose from the list."
			continue
		}
		d.Refs[i] = &id
	}
	if in.IsActive != nil {
		d.Active = *in.IsActive
	}
	return f
}

// checkRefs checks the references that are new compared with old (nil for a new product): each is an
// active entry of this group, the sub-group belongs to the product group, and the packing size is in
// the product's unit or in a unit of the same known dimension (UM-02).
func checkRefs(ctx context.Context, tx pgx.Tx, group uuid.UUID, d *draft, old *draft) (map[string]string, error) {
	f := map[string]string{}
	tables := [5]string{"product_groups", "product_sub_groups", "product_categories", "manufacturers", "packing_sizes"}
	for i, id := range d.Refs {
		if id == nil || (old != nil && old.Refs[i] != nil && *old.Refs[i] == *id) {
			continue
		}
		var active bool
		err := tx.QueryRow(ctx, `SELECT is_active FROM `+tables[i]+` WHERE id = $1 AND group_id = $2 FOR SHARE`, *id, group).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			f[refFields[i]] = "Choose an entry of this group of companies."
			continue
		}
		if err != nil {
			return nil, err
		}
		if !active {
			f[refFields[i]] = "This entry is inactive. Choose an active one."
		}
	}
	if d.Refs[1] != nil {
		var parent uuid.UUID
		err := tx.QueryRow(ctx, `SELECT product_group_id FROM product_sub_groups WHERE id = $1 AND group_id = $2`, *d.Refs[1], group).Scan(&parent)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return nil, err
		case d.Refs[0] == nil:
			// Duet D2.4: choosing a sub-group first selects its product group.
			d.Refs[0] = &parent
		case parent != *d.Refs[0]:
			f["productSubGroupId"] = "This sub-group belongs to another product group."
		}
	}
	if d.Refs[4] != nil && d.Unit != "" {
		var packUnit string
		var same bool
		err := tx.QueryRow(ctx, `
			SELECT s.unit_code, s.unit_code = $3 OR (pu.dimension IS NOT NULL AND pu.dimension = u.dimension)
			  FROM packing_sizes s
			  JOIN units_of_measure pu ON pu.group_id = s.group_id AND pu.code = s.unit_code
			  LEFT JOIN units_of_measure u ON u.group_id = s.group_id AND u.code = $3
			 WHERE s.id = $1 AND s.group_id = $2`, *d.Refs[4], group, d.Unit).Scan(&packUnit, &same)
		if err == nil && !same {
			f["packingSizeId"] = fmt.Sprintf("This pack is in %s, which does not measure the same as %s. Choose a pack in %s or a unit of the same dimension.", packUnit, d.Unit, d.Unit)
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	return f, nil
}

// fillParent selects the product group of a chosen sub-group when no group was chosen (Duet D2.4).
func fillParent(ctx context.Context, tx pgx.Tx, group uuid.UUID, d *draft) error {
	if d.Refs[1] == nil || d.Refs[0] != nil {
		return nil
	}
	var parent uuid.UUID
	err := tx.QueryRow(ctx, `SELECT product_group_id FROM product_sub_groups WHERE id = $1 AND group_id = $2`, *d.Refs[1], group).Scan(&parent)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil {
		d.Refs[0] = &parent
	}
	return err
}

func refID(r *Ref) *uuid.UUID {
	if r == nil {
		return nil
	}
	id := r.ID
	return &id
}

func draftOf(p Product) draft {
	g, _ := tax.ParseFixed(p.GSTRate, tax.ScalePct)
	return draft{Code: p.Code, Name: p.Name, Kind: p.Kind, HSN: p.HSN, Unit: p.Unit, GST: g, Active: p.Active,
		Refs: [5]*uuid.UUID{refID(p.ProductGroup), refID(p.SubGroup), refID(p.Category), refID(p.Manufacturer), refID(p.PackingSize)}}
}

func productDuplicate(err error, d draft) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return err
	}
	switch pgErr.ConstraintName {
	case "products_code_key":
		return fieldErrors{"code": fmt.Sprintf("The group already has a product with the code %s.", d.Code)}
	case "products_name_key":
		return fieldErrors{"name": fmt.Sprintf("The group already has a product named %s.", d.Name)}
	}
	return err
}

func (q *req) auditProduct(tx pgx.Tx, action, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.product_" + action,
		Entity: "product", EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

func (h *Handler) createProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	d := draft{Active: true}
	if f := in.apply(&d, true); len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	d.Active = true
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	err = h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Create {
			return forbidden("Adding a product changes the list of every company of the group, so it needs the right to add products given at the group.")
		}
		if d.Unit != "" {
			if _, f, err := activeUnit(q.ctx, tx, q.group, d.Unit); err != nil {
				return err
			} else if f != nil {
				return fieldErrors(f)
			}
		}
		if f, err := checkRefs(q.ctx, tx, q.group, &d, nil); err != nil {
			return err
		} else if len(f) > 0 {
			return fieldErrors(f)
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code,
			product_group_id, product_sub_group_id, category_id, manufacturer_id, packing_size_id, created_by, submitted_by, submitted_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, NULLIF($8, ''), $9, $10, $11, $12, $13, $14, $14, now())`,
			id, q.group, d.Code, d.Name, d.Kind, d.HSN, tax.FormatFixed(d.GST, tax.ScalePct), d.Unit,
			d.Refs[0], d.Refs[1], d.Refs[2], d.Refs[3], d.Refs[4], q.p.UserID); err != nil {
			return productDuplicate(err, d)
		}
		q.auditProduct(tx, "created", id.String(), map[string]any{"code": d.Code, "name": d.Name, "kind": d.Kind,
			"hsn": d.HSN, "gstRate": tax.FormatFixed(d.GST, tax.ScalePct), "unit": d.Unit})
		return nil
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "code": d.Code})
}

func replyProduct(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	reply(w, r, err)
}

type productConflict struct{ now Product }

func (productConflict) Error() string { return "conflict" }

func (h *Handler) updateProduct(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in productInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the product again and repeat the change.")
		return
	}
	q := begin(r)
	var now Product
	err = h.tx(q, func(tx pgx.Tx) error {
		old, err := getProduct(q.ctx, tx, q.group, id, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Changing a product changes it for every company of the group, so it needs the right to edit products given at the group.")
		}
		if in.Code != nil && strings.ToUpper(strings.TrimSpace(*in.Code)) != old.Code {
			return fieldErrors{"code": "The code cannot change after it is added."}
		}
		od := draftOf(old)
		d := od
		if f := in.apply(&d, false); len(f) > 0 {
			return fieldErrors(f)
		}
		if err := fillParent(q.ctx, tx, q.group, &d); err != nil {
			return err
		}
		details := map[string]any{"code": old.Code}
		pair := func(key string, from, to any) { details[key] = map[string]any{"from": from, "to": to} }
		identity := false
		if d.Name != od.Name {
			pair("name", od.Name, d.Name)
			identity = true
		}
		if d.Kind != od.Kind {
			pair("kind", od.Kind, d.Kind)
			identity = true
		}
		if d.HSN != od.HSN {
			pair("hsn", od.HSN, d.HSN)
			identity = true
		}
		if d.GST != od.GST {
			pair("gstRate", tax.FormatFixed(od.GST, tax.ScalePct), tax.FormatFixed(d.GST, tax.ScalePct))
			identity = true
		}
		refsChanged := false
		if d.Unit != od.Unit {
			pair("unit", od.Unit, d.Unit)
			// Confirming a base unit that was never set is not a change of identity.
			identity = identity || od.Unit != ""
			refsChanged = refsChanged || od.Unit == ""
		}
		for i := range d.Refs {
			a, b := od.Refs[i], d.Refs[i]
			if (a == nil) != (b == nil) || (a != nil && *a != *b) {
				pair(strings.TrimSuffix(refFields[i], "Id"), a, b)
				refsChanged = true
			}
		}
		activeChanged := d.Active != od.Active
		if activeChanged {
			pair("active", od.Active, d.Active)
		}
		if !identity && !refsChanged && !activeChanged {
			now = old
			return nil
		}
		if *in.Version != old.Version {
			return productConflict{now: old}
		}
		if identity && old.Locked {
			return fieldErrors{"name": fmt.Sprintf("%d items in the group are linked to %s, so its name, kind, HSN, GST rate and unit can no longer change.", old.LinkedItems, old.Code)}
		}
		if d.Unit != od.Unit {
			if _, f, err := activeUnit(q.ctx, tx, q.group, d.Unit); err != nil {
				return err
			} else if f != nil {
				return fieldErrors(f)
			}
		}
		if d.Kind != od.Kind || d.HSN != od.HSN {
			switch {
			case d.Kind == "service" && !strings.HasPrefix(d.HSN, "99"):
				return fieldErrors{"hsn": "A service uses a SAC code, which starts with 99."}
			case d.Kind == "goods" && strings.HasPrefix(d.HSN, "99"):
				return fieldErrors{"hsn": "Codes starting with 99 are SAC codes for services. Use the HSN code of the goods."}
			}
		}
		check := d
		if d.Unit == od.Unit && !refsChanged {
			check.Refs = [5]*uuid.UUID{}
		}
		if d.Unit != od.Unit {
			old2 := od
			old2.Refs[4] = nil // the pack must fit the new unit
			if f, err := checkRefs(q.ctx, tx, q.group, &check, &old2); err != nil {
				return err
			} else if len(f) > 0 {
				return fieldErrors(f)
			}
		} else if f, err := checkRefs(q.ctx, tx, q.group, &check, &od); err != nil {
			return err
		} else if len(f) > 0 {
			return fieldErrors(f)
		}
		// PM-06: a new name, kind, HSN, GST rate or unit needs approval again; so does any change to a
		// rejected product. The person making the change is the one who submits it.
		resubmit := identity || (old.Approval == "rejected" && refsChanged)
		if resubmit {
			details["approval"] = map[string]any{"from": old.Approval, "to": "pending"}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE products SET name = $2, kind = $3, hsn_code = $4, gst_rate = $5::numeric, unit_code = NULLIF($6, ''),
			product_group_id = $7, product_sub_group_id = $8, category_id = $9, manufacturer_id = $10, packing_size_id = $11,
			is_active = $12, updated_by = $13, updated_at = now(), version = version + 1,
			approval_status = CASE WHEN $14 THEN 'pending' ELSE approval_status END,
			submitted_by = CASE WHEN $14 THEN $13 ELSE submitted_by END,
			submitted_at = CASE WHEN $14 THEN now() ELSE submitted_at END,
			approved_by = CASE WHEN $14 THEN NULL ELSE approved_by END,
			approved_at = CASE WHEN $14 THEN NULL ELSE approved_at END,
			rejection_reason = CASE WHEN $14 THEN NULL ELSE rejection_reason END
			WHERE id = $1`,
			id, d.Name, d.Kind, d.HSN, tax.FormatFixed(d.GST, tax.ScalePct), d.Unit,
			d.Refs[0], d.Refs[1], d.Refs[2], d.Refs[3], d.Refs[4], d.Active, q.p.UserID, resubmit); err != nil {
			return productDuplicate(err, d)
		}
		if now, err = getProduct(q.ctx, tx, q.group, id, false); err != nil {
			return err
		}
		details["version"] = now.Version
		action := "updated"
		if activeChanged {
			action = map[bool]string{true: "reactivated", false: "deactivated"}[d.Active]
		}
		q.auditProduct(tx, action, id.String(), details)
		return nil
	})
	var pc productConflict
	if errors.As(err, &pc) {
		httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile",
			"Someone else changed this product after you opened it. Check how it is now, then save again if you still want your change.", pc.now)
		return
	}
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	q.mark(&now)
	httpx.JSON(w, http.StatusOK, now)
}

func (h *Handler) productHistory(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	q := begin(r)
	var list []historyRow
	err = h.tx(q, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM products WHERE id = $1 AND group_id = $2)`, id, q.group).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.at, l.action, l.details, u.full_name, c.short_name
			  FROM audit_log l
			  LEFT JOIN users u     ON u.id = l.user_id
			  LEFT JOIN companies c ON c.id = l.company_id
			 WHERE l.entity = 'product' AND l.entity_id = $1 AND l.action LIKE 'master.product\_%'
			   AND l.company_id IN (SELECT id FROM companies WHERE group_id = $2)
			 ORDER BY l.id DESC LIMIT 100`, id.String(), q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (historyRow, error) {
			var x historyRow
			err := r.Scan(&x.At, &x.Action, &x.Details, &x.UserName, &x.Company)
			return x, err
		})
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	if list == nil {
		list = []historyRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"history": list})
}

// productChoices lists the active entries a product form offers. It needs View on products only.
func (h *Handler) productChoices(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	out := map[string]any{}
	err := h.tx(q, func(tx pgx.Tx) error {
		for key, sql := range map[string]string{
			"productGroups": `SELECT id, code, name, is_active, NULL::uuid FROM product_groups WHERE group_id = $1 AND is_active ORDER BY code`,
			"subGroups":     `SELECT id, code, name, is_active, product_group_id FROM product_sub_groups WHERE group_id = $1 AND is_active ORDER BY code`,
			"categories":    `SELECT id, code, name, is_active, NULL::uuid FROM product_categories WHERE group_id = $1 AND is_active ORDER BY code`,
			"manufacturers": `SELECT id, code, name, is_active, NULL::uuid FROM manufacturers WHERE group_id = $1 AND is_active ORDER BY code`,
		} {
			rows, err := tx.Query(q.ctx, sql, q.group)
			if err != nil {
				return err
			}
			type choice struct {
				Ref
				Parent *uuid.UUID `json:"parentId,omitempty"`
			}
			list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (choice, error) {
				var c choice
				err := r.Scan(&c.ID, &c.Code, &c.Name, &c.Active, &c.Parent)
				return c, err
			})
			if err != nil {
				return err
			}
			if list == nil {
				list = []choice{}
			}
			out[key] = list
		}
		type pack struct {
			Ref
			Unit string `json:"unit"`
		}
		rows, err := tx.Query(q.ctx, `SELECT id, code, name, is_active, unit_code FROM packing_sizes WHERE group_id = $1 AND is_active ORDER BY code`, q.group)
		if err != nil {
			return err
		}
		packs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pack, error) {
			var p pack
			err := r.Scan(&p.ID, &p.Code, &p.Name, &p.Active, &p.Unit)
			return p, err
		})
		if err != nil {
			return err
		}
		if packs == nil {
			packs = []pack{}
		}
		out["packingSizes"] = packs
		units, err := ActiveUnits(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		if units == nil {
			units = []UnitChoice{}
		}
		out["units"] = units
		out["gstRates"] = gstRates()
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func gstRates() []string {
	out := make([]string, 0, len(tax.RateList))
	for _, r := range tax.RateList {
		s := tax.FormatFixed(r, tax.ScalePct)
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		out = append(out, s)
	}
	return out
}

// reviewItem is one of this company's items not linked to a product, with the products of the group
// it could be linked to: active, with the same kind, HSN, GST rate and unit, and not already linked to
// another item of this company. SameName marks a product whose name equals the item's (ignoring case);
// it is only a hint, never chosen or linked by itself.
type reviewItem struct {
	ID         uuid.UUID   `json:"id"`
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	HSN        string      `json:"hsn"`
	GSTRate    string      `json:"gstRate"`
	Unit       string      `json:"unit"`
	Candidates []candidate `json:"candidates"`
}

type candidate struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	SameName bool      `json:"sameName"`
}

func (h *Handler) linkReview(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	if !q.perms.Can(resItem, authz.View) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Linking items needs the right to view this company's items.")
		return
	}
	search, ok := searchTerm(r.URL.Query().Get("q"))
	if !ok {
		httpx.Fail(w, http.StatusBadRequest, "bad_search", fmt.Sprintf("Search with up to %d characters of text.", MaxSearch))
		return
	}
	var list []reviewItem
	var total int
	err := h.tx(q, func(tx pgx.Tx) error {
		where := ` FROM items i WHERE i.company_id = $1 AND i.product_id IS NULL AND i.is_active
			AND ($2 = '' OR i.code ILIKE $2 || '%' OR i.name ILIKE '%' || $2 || '%')`
		if err := tx.QueryRow(q.ctx, `SELECT count(*)`+where, q.company, search).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT i.id, i.code, i.name, i.kind, i.hsn_code, trim_scale(i.gst_rate)::text, i.unit,
			COALESCE((SELECT json_agg(json_build_object('id', p.id, 'code', p.code, 'name', p.name,
			                 'sameName', lower(p.name) = lower(i.name)) ORDER BY lower(p.name) = lower(i.name) DESC, p.code)
			            FROM products p
			           WHERE p.group_id = $3 AND p.is_active AND p.approval_status = 'approved' AND p.kind = i.kind AND p.hsn_code = i.hsn_code
			             AND p.gst_rate = i.gst_rate AND p.unit_code = i.unit
			             AND NOT EXISTS (SELECT 1 FROM items x WHERE x.company_id = i.company_id AND x.product_id = p.id)), '[]'::json)`+where+` ORDER BY i.code LIMIT 100`,
			q.company, search, q.group)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (reviewItem, error) {
			var x reviewItem
			err := r.Scan(&x.ID, &x.Code, &x.Name, &x.Kind, &x.HSN, &x.GSTRate, &x.Unit, &x.Candidates)
			return x, err
		})
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []reviewItem{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list, "total": total, "canLink": q.perms.Can(resItem, authz.Edit)})
}

// linkItem links one of this company's items to the product. It changes the company's item, so it
// needs Edit on items in this company, and View on products.
func (h *Handler) linkItem(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in struct {
		ItemID uuid.UUID `json:"itemId"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if !q.perms.Can(resItem, authz.Edit) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Linking an item changes it, so it needs the right to edit this company's items.")
		return
	}
	var out map[string]any
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, pid, true)
		if err != nil {
			return err
		}
		if !p.Active {
			return fieldErrors{"productId": fmt.Sprintf("%s is inactive. Make it active first.", p.Code)}
		}
		if p.Approval != "approved" {
			return fieldErrors{"productId": fmt.Sprintf("%s is not approved yet. A master approver approves it first.", p.Code)}
		}
		var it struct {
			code, name, kind, hsn, gst, unit string
			linked                           *uuid.UUID
		}
		err = tx.QueryRow(q.ctx, `SELECT code, name, kind, hsn_code, trim_scale(gst_rate)::text, unit, product_id
			  FROM items WHERE id = $1 AND company_id = $2 FOR UPDATE`, in.ItemID, q.company).
			Scan(&it.code, &it.name, &it.kind, &it.hsn, &it.gst, &it.unit, &it.linked)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldErrors{"itemId": "Choose an item of this company."}
		}
		if err != nil {
			return err
		}
		if it.linked != nil {
			return fieldErrors{"itemId": fmt.Sprintf("%s is already linked to a product.", it.code)}
		}
		// One item per product in a company: a second item linked to the same product would split
		// the company's stock and sales of one group product across two items.
		var other string
		err = tx.QueryRow(q.ctx, `SELECT code FROM items WHERE company_id = $1 AND product_id = $2 ORDER BY code LIMIT 1`, q.company, pid).Scan(&other)
		if err == nil {
			return fieldErrors{"itemId": fmt.Sprintf("This company's item %s is already linked to %s. A company links one item to each product.", other, p.Code)}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var diffs []string
		if it.kind != p.Kind {
			diffs = append(diffs, fmt.Sprintf("kind %s, product %s", it.kind, p.Kind))
		}
		if it.hsn != p.HSN {
			diffs = append(diffs, fmt.Sprintf("HSN %s, product %s", it.hsn, p.HSN))
		}
		if it.gst != p.GSTRate {
			diffs = append(diffs, fmt.Sprintf("GST %s%%, product %s%%", it.gst, p.GSTRate))
		}
		if it.unit != p.Unit {
			diffs = append(diffs, fmt.Sprintf("unit %s, product %s", it.unit, p.Unit))
		}
		if len(diffs) > 0 {
			return fieldErrors{"itemId": fmt.Sprintf("%s differs from %s (%s). Only an item with the same kind, HSN, GST rate and unit can be linked.",
				it.code, p.Code, strings.Join(diffs, "; "))}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE items SET product_id = $2, name = $3 WHERE id = $1`, in.ItemID, pid, p.Name); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				if pgErr.ConstraintName == "items_company_product_key" {
					return fieldErrors{"itemId": fmt.Sprintf("Another item of this company was just linked to %s. A company links one item to each product.", p.Code)}
				}
				return fieldErrors{"itemId": "This item could not take the product's name because of another record. Look at the item again."}
			}
			return err
		}
		details := map[string]any{"code": p.Code, "item": map[string]any{"id": in.ItemID, "code": it.code}}
		if it.name != p.Name {
			details["itemName"] = map[string]string{"from": it.name, "to": p.Name}
		}
		q.auditProduct(tx, "item_linked", pid.String(), details)
		audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "inventory.item_linked",
			Entity: "item", EntityID: in.ItemID.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
		out = map[string]any{"itemId": in.ItemID, "productId": pid, "name": p.Name}
		return nil
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// unlinkItem removes a mistaken link. The item keeps its current name and other fields.
func (h *Handler) unlinkItem(w http.ResponseWriter, r *http.Request) {
	pid, err1 := uuid.Parse(chi.URLParam(r, "productID"))
	iid, err2 := uuid.Parse(chi.URLParam(r, "itemID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This link was not found.")
		return
	}
	q := begin(r)
	if !q.perms.Can(resItem, authz.Edit) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "Unlinking an item changes it, so it needs the right to edit this company's items.")
		return
	}
	err := h.tx(q, func(tx pgx.Tx) error {
		var code, pcode string
		err := tx.QueryRow(q.ctx, `SELECT i.code, p.code FROM items i JOIN products p ON p.id = i.product_id
			 WHERE i.id = $1 AND i.company_id = $2 AND i.product_id = $3 FOR UPDATE OF i`, iid, q.company, pid).Scan(&code, &pcode)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE items SET product_id = NULL WHERE id = $1`, iid); err != nil {
			return err
		}
		details := map[string]any{"code": pcode, "item": map[string]any{"id": iid, "code": code}}
		q.auditProduct(tx, "item_unlinked", pid.String(), details)
		audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "inventory.item_unlinked",
			Entity: "item", EntityID: iid.String(), IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This item is not linked to this product.")
		return
	}
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// productCard is the Master Dashboard card of products.
func (q *req) productCard(tx pgx.Tx) (*masterCard, error) {
	if !q.perms.Can(ResProduct, authz.View) {
		return nil, nil
	}
	card := masterCard{Key: "products", Title: "Products", Path: "masters/products"}
	if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE is_active), count(*) FILTER (WHERE NOT is_active)
		  FROM products WHERE group_id = $1`, q.group).Scan(&card.Active, &card.Inactive); err != nil {
		return nil, err
	}
	var err error
	card.Can, err = q.rightsOn(tx, ResProduct)
	return &card, err
}
