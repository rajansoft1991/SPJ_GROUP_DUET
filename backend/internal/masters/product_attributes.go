package masters

// PM-05: product attributes (grade, variety, specification) as controlled lists. An attribute is
// defined once for the group with its values, for every product or only the products of one
// category. A product takes at most one value of each attribute that applies to it. Attributes are
// not part of a product's tax identity, so they may change after items are linked. Nothing outside
// the Product Master reads them yet.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/httpx"
)

const (
	maxAttributeValues = 50
	maxAttributes      = 100
)

var attributeCodePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{1,19}$`)

// AttributeValue is one allowed value of an attribute.
type AttributeValue struct {
	ID     uuid.UUID `json:"id"`
	Value  string    `json:"value"`
	Active bool      `json:"active"`
}

// Attribute is one product attribute of the group, with its values in their order.
type Attribute struct {
	ID        uuid.UUID        `json:"id"`
	Code      string           `json:"code"`
	Name      string           `json:"name"`
	Category  *Ref             `json:"category"` // nil: every product
	Active    bool             `json:"active"`
	Version   int              `json:"version"`
	Values    []AttributeValue `json:"values"`
	CreatedAt time.Time        `json:"createdAt"`
	UpdatedAt *time.Time       `json:"updatedAt"`
}

func (h *Handler) productAttributeRoutes(r chi.Router) {
	r.Get("/attributes", h.listAttributes)
	r.Post("/attributes", h.createAttribute)
	r.Put("/attributes/{attributeID}", h.updateAttribute)
	r.Put("/attributes/{attributeID}/values/{valueID}", h.updateAttributeValue)
	r.Get("/{productID}/attributes", h.productAttributes)
	r.Put("/{productID}/attributes", h.setProductAttributes)
}

func readAttributes(q *req, tx pgx.Tx, onlyID *uuid.UUID) ([]Attribute, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT a.id, a.code, a.name, pc.id, pc.code, pc.name, pc.is_active, a.is_active, a.version, a.created_at, a.updated_at,
		       COALESCE((SELECT json_agg(json_build_object('id', v.id, 'value', v.value, 'active', v.is_active) ORDER BY v.sort_order, v.value)
		                   FROM product_attribute_values v WHERE v.attribute_id = a.id), '[]'::json)
		  FROM product_attributes a LEFT JOIN product_categories pc ON pc.id = a.category_id
		 WHERE a.group_id = $1 AND ($2::uuid IS NULL OR a.id = $2)
		 ORDER BY a.is_active DESC, a.name`, q.group, onlyID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Attribute, error) {
		var a Attribute
		var cat nullRef
		var values []byte
		t := []any{&a.ID, &a.Code, &a.Name}
		t = append(t, cat.targets()...)
		t = append(t, &a.Active, &a.Version, &a.CreatedAt, &a.UpdatedAt, &values)
		if err := r.Scan(t...); err != nil {
			return a, err
		}
		a.Category = cat.ref()
		return a, json.Unmarshal(values, &a.Values)
	})
	if list == nil {
		list = []Attribute{}
	}
	return list, err
}

func (h *Handler) listAttributes(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var list []Attribute
	var can rights
	err := h.tx(q, func(tx pgx.Tx) error {
		var err error
		if list, err = readAttributes(q, tx, nil); err != nil {
			return err
		}
		can, err = q.rightsOn(tx, ResProduct)
		return err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"attributes": list, "can": can})
}

// cleanValues trims, drops blanks and checks a list of new values; it refuses repeats.
func cleanValues(in []string) ([]string, string) {
	var out []string
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.Join(strings.Fields(v), " ")
		if v == "" {
			continue
		}
		if utf8.RuneCountInString(v) > 60 {
			return nil, fmt.Sprintf("%q is longer than 60 characters.", v)
		}
		k := strings.ToLower(v)
		if seen[k] {
			return nil, fmt.Sprintf("%s is in the list twice.", v)
		}
		seen[k] = true
		out = append(out, v)
	}
	return out, ""
}

type attributeInput struct {
	Code       *string  `json:"code"`
	Name       *string  `json:"name"`
	CategoryID *string  `json:"categoryId"`
	Values     []string `json:"values"` // create: the list; change: values to add
	IsActive   *bool    `json:"isActive"`
	Version    *int     `json:"version"`
}

// addValues appends values to an attribute after its last, refusing one it already has.
func addValues(q *req, tx pgx.Tx, attr uuid.UUID, values []string) error {
	var n, last int
	if err := tx.QueryRow(q.ctx, `SELECT count(*), COALESCE(max(sort_order), 0) FROM product_attribute_values WHERE attribute_id = $1`, attr).Scan(&n, &last); err != nil {
		return err
	}
	if n+len(values) > maxAttributeValues {
		return fieldErrors{"values": fmt.Sprintf("An attribute can have up to %d values.", maxAttributeValues)}
	}
	for i, v := range values {
		if _, err := tx.Exec(q.ctx, `INSERT INTO product_attribute_values (group_id, attribute_id, value, sort_order, created_by)
			VALUES ($1, $2, $3, $4, $5)`, q.group, attr, v, last+i+1, q.p.UserID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return fieldErrors{"values": fmt.Sprintf("%s is already a value of this attribute.", v)}
			}
			return err
		}
	}
	return nil
}

func (q *req) auditAttribute(tx pgx.Tx, action, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "master.product_attribute_" + action,
		Entity: "product_attribute", EntityID: id, IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

// attributeCategory checks an optional category of the group; "" or nil is every product.
func attributeCategory(q *req, tx pgx.Tx, raw *string) (*uuid.UUID, string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, "", nil
	}
	id, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return nil, "", fieldErrors{"categoryId": "Choose a product category of the group."}
	}
	var code string
	var active bool
	err = tx.QueryRow(q.ctx, `SELECT code, is_active FROM product_categories WHERE id = $1 AND group_id = $2`, id, q.group).Scan(&code, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", fieldErrors{"categoryId": "Choose a product category of the group."}
	}
	if err != nil {
		return nil, "", err
	}
	if !active {
		return nil, "", fieldErrors{"categoryId": fmt.Sprintf("%s is inactive. Make it active first.", code)}
	}
	return &id, code, nil
}

func (h *Handler) createAttribute(w http.ResponseWriter, r *http.Request) {
	var in attributeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	code, name := "", ""
	if in.Code != nil {
		code = strings.ToUpper(strings.TrimSpace(*in.Code))
	}
	if !attributeCodePattern.MatchString(code) {
		f["code"] = "Use 2 to 20 capital letters, digits, _ or -."
	}
	if in.Name != nil {
		name = strings.Join(strings.Fields(*in.Name), " ")
	}
	if n := utf8.RuneCountInString(name); n < 2 || n > 60 {
		f["name"] = "Use 2 to 60 characters."
	}
	values, problem := cleanValues(in.Values)
	if problem != "" {
		f["values"] = problem
	} else if len(values) == 0 {
		f["values"] = "Enter at least one value, like A, B or Premium."
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	var out Attribute
	err := h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Create {
			return forbidden("An attribute is the same for every company of the group, so adding one needs the right to add products given at the group.")
		}
		cat, catCode, err := attributeCategory(q, tx, in.CategoryID)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM product_attributes WHERE group_id = $1`, q.group).Scan(&n); err != nil {
			return err
		}
		if n >= maxAttributes {
			return fieldErrors{"code": fmt.Sprintf("A group can have up to %d attributes.", maxAttributes)}
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO product_attributes (id, group_id, code, name, category_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6)`, id, q.group, code, name, cat, q.p.UserID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				if strings.Contains(pgErr.ConstraintName, "name") {
					return fieldErrors{"name": "Another attribute already has this name."}
				}
				return fieldErrors{"code": "Another attribute already uses this code."}
			}
			return err
		}
		if err := addValues(q, tx, id, values); err != nil {
			return err
		}
		details := map[string]any{"code": code, "name": name, "values": values}
		if cat != nil {
			details["category"] = catCode
		}
		q.auditAttribute(tx, "created", id.String(), details)
		list, err := readAttributes(q, tx, &id)
		if err == nil && len(list) == 1 {
			out = list[0]
		}
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

func (h *Handler) updateAttribute(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "attributeID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This attribute was not found.")
		return
	}
	var in attributeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the attribute again and repeat the change.")
		return
	}
	values, problem := cleanValues(in.Values)
	if problem != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"values": problem})
		return
	}
	q := begin(r)
	var out Attribute
	var stale bool
	err = h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("An attribute is the same for every company of the group, so changing one needs the right to edit products given at the group.")
		}
		var old struct {
			code, name string
			cat        *uuid.UUID
			active     bool
			version    int
		}
		if err := tx.QueryRow(q.ctx, `SELECT code, name, category_id, is_active, version FROM product_attributes
			 WHERE id = $1 AND group_id = $2 FOR UPDATE`, id, q.group).Scan(&old.code, &old.name, &old.cat, &old.active, &old.version); err != nil {
			return err
		}
		if old.version != *in.Version {
			stale = true
			return nil
		}
		if in.Code != nil && strings.ToUpper(strings.TrimSpace(*in.Code)) != old.code {
			return fieldErrors{"code": "The code cannot change after it is added."}
		}
		details := map[string]any{"code": old.code}
		name, cat, active := old.name, old.cat, old.active
		if in.Name != nil {
			n := strings.Join(strings.Fields(*in.Name), " ")
			if c := utf8.RuneCountInString(n); c < 2 || c > 60 {
				return fieldErrors{"name": "Use 2 to 60 characters."}
			}
			if n != old.name {
				details["name"] = map[string]string{"from": old.name, "to": n}
				name = n
			}
		}
		if in.CategoryID != nil {
			c, catCode, err := attributeCategory(q, tx, in.CategoryID)
			if err != nil {
				return err
			}
			if (c == nil) != (old.cat == nil) || (c != nil && *c != *old.cat) {
				// Narrowing to a category must not leave a value on a product outside it.
				if c != nil {
					var outside int
					if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM product_attribute_choices ch JOIN products p ON p.id = ch.product_id
						 WHERE ch.attribute_id = $1 AND p.category_id IS DISTINCT FROM $2`, id, *c).Scan(&outside); err != nil {
						return err
					}
					if outside > 0 {
						return fieldErrors{"categoryId": fmt.Sprintf("%d products outside %s have a value of this attribute. Clear their values first.", outside, catCode)}
					}
				}
				details["category"] = map[string]any{"to": catCode}
				cat = c
			}
		}
		if in.IsActive != nil && *in.IsActive != old.active {
			active = *in.IsActive
			details["active"] = active
		}
		if len(values) > 0 {
			if err := addValues(q, tx, id, values); err != nil {
				return err
			}
			details["valuesAdded"] = values
		}
		if len(details) > 1 {
			if _, err := tx.Exec(q.ctx, `UPDATE product_attributes SET name = $2, category_id = $3, is_active = $4, version = version + 1,
				   updated_by = $5, updated_at = now() WHERE id = $1`, id, name, cat, active, q.p.UserID); err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" {
					return fieldErrors{"name": "Another attribute already has this name."}
				}
				return err
			}
			q.auditAttribute(tx, "changed", id.String(), details)
		}
		list, err := readAttributes(q, tx, &id)
		if err == nil && len(list) == 1 {
			out = list[0]
		}
		return err
	})
	if stale {
		httpx.Fail(w, http.StatusConflict, "conflict", "Someone changed this attribute after you opened it. Look at it again and repeat the change.")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This attribute was not found.")
		return
	}
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// updateAttributeValue makes one value inactive or active again. A product keeps an inactive value
// it already has; it cannot newly take one.
func (h *Handler) updateAttributeValue(w http.ResponseWriter, r *http.Request) {
	aid, err1 := uuid.Parse(chi.URLParam(r, "attributeID"))
	vid, err2 := uuid.Parse(chi.URLParam(r, "valueID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This value was not found.")
		return
	}
	var in struct {
		IsActive *bool `json:"isActive"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.IsActive == nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"isActive": "Say whether the value is active."})
		return
	}
	q := begin(r)
	var out Attribute
	err := h.tx(q, func(tx pgx.Tx) error {
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("An attribute is the same for every company of the group, so changing one needs the right to edit products given at the group.")
		}
		var code, value string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT a.code, v.value, v.is_active FROM product_attribute_values v JOIN product_attributes a ON a.id = v.attribute_id
			 WHERE v.id = $1 AND v.attribute_id = $2 AND a.group_id = $3 FOR UPDATE OF v`, vid, aid, q.group).Scan(&code, &value, &active); err != nil {
			return err
		}
		if active != *in.IsActive {
			if _, err := tx.Exec(q.ctx, `UPDATE product_attribute_values SET is_active = $2, updated_at = now() WHERE id = $1`, vid, *in.IsActive); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE product_attributes SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, aid, q.p.UserID); err != nil {
				return err
			}
			q.auditAttribute(tx, "changed", aid.String(), map[string]any{"code": code, "value": value, "valueActive": *in.IsActive})
		}
		list, err := readAttributes(q, tx, &aid)
		if err == nil && len(list) == 1 {
			out = list[0]
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This value was not found.")
		return
	}
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ProductAttribute is one attribute that applies to a product, with the product's value, if any.
type ProductAttribute struct {
	Attribute Attribute  `json:"attribute"`
	ValueID   *uuid.UUID `json:"valueId"`
	Value     *string    `json:"value"`
}

func readProductAttributes(q *req, tx pgx.Tx, p Product) ([]ProductAttribute, error) {
	all, err := readAttributes(q, tx, nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `SELECT ch.attribute_id, ch.value_id, v.value FROM product_attribute_choices ch
		  JOIN product_attribute_values v ON v.id = ch.value_id WHERE ch.product_id = $1`, p.ID)
	if err != nil {
		return nil, err
	}
	chosen := map[uuid.UUID][2]any{}
	for rows.Next() {
		var a, v uuid.UUID
		var s string
		if err := rows.Scan(&a, &v, &s); err != nil {
			rows.Close()
			return nil, err
		}
		chosen[a] = [2]any{v, s}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []ProductAttribute{}
	for _, a := range all {
		c, has := chosen[a.ID]
		applies := a.Active && (a.Category == nil || (p.Category != nil && a.Category.ID == p.Category.ID))
		if !applies && !has {
			continue
		}
		pa := ProductAttribute{Attribute: a}
		if has {
			v, s := c[0].(uuid.UUID), c[1].(string)
			pa.ValueID, pa.Value = &v, &s
		}
		out = append(out, pa)
	}
	return out, nil
}

func (h *Handler) productAttributes(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	q := begin(r)
	var list []ProductAttribute
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, id, false)
		if err != nil {
			return err
		}
		list, err = readProductAttributes(q, tx, p)
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"attributes": list})
}

// setProductAttributes sets the product's values: attribute id to value id, or "" to clear it.
// Attributes left out keep their values.
func (h *Handler) setProductAttributes(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in struct {
		Values map[string]string `json:"values"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Values) == 0 || len(in.Values) > maxAttributes {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"values": "Choose at least one value."})
		return
	}
	q := begin(r)
	var list []ProductAttribute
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
			return forbidden("A product's attributes are the same for every company of the group, so changing them needs the right to edit products given at the group.")
		}
		current, err := readProductAttributes(q, tx, p)
		if err != nil {
			return err
		}
		byID := map[uuid.UUID]ProductAttribute{}
		for _, pa := range current {
			byID[pa.Attribute.ID] = pa
		}
		changes := map[string]any{}
		f := fieldErrors{}
		for ak, vk := range in.Values {
			aid, err := uuid.Parse(ak)
			pa, ok := byID[aid]
			if err != nil || !ok {
				f["values."+ak] = "This attribute does not apply to this product."
				continue
			}
			oldValue := ""
			if pa.Value != nil {
				oldValue = *pa.Value
			}
			if strings.TrimSpace(vk) == "" {
				if pa.ValueID != nil {
					if _, err := tx.Exec(q.ctx, `DELETE FROM product_attribute_choices WHERE product_id = $1 AND attribute_id = $2`, id, aid); err != nil {
						return err
					}
					changes[pa.Attribute.Code] = map[string]string{"from": oldValue, "to": ""}
				}
				continue
			}
			vid, err := uuid.Parse(vk)
			var value *AttributeValue
			for i := range pa.Attribute.Values {
				if err == nil && pa.Attribute.Values[i].ID == vid {
					value = &pa.Attribute.Values[i]
				}
			}
			if value == nil {
				f["values."+ak] = "Choose a value from this attribute's list."
				continue
			}
			if pa.ValueID != nil && *pa.ValueID == vid {
				continue
			}
			if !value.Active || !pa.Attribute.Active {
				f["values."+ak] = fmt.Sprintf("%s is inactive.", value.Value)
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO product_attribute_choices (group_id, product_id, attribute_id, value_id, updated_by)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (product_id, attribute_id) DO UPDATE SET value_id = EXCLUDED.value_id, updated_by = EXCLUDED.updated_by, updated_at = now()`,
				q.group, id, aid, vid, q.p.UserID); err != nil {
				return err
			}
			changes[pa.Attribute.Code] = map[string]string{"from": oldValue, "to": value.Value}
		}
		if len(f) > 0 {
			return f
		}
		if len(changes) > 0 {
			q.auditProduct(tx, "attributes_changed", id.String(), map[string]any{"code": p.Code, "attributes": changes})
		}
		list, err = readProductAttributes(q, tx, p)
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"attributes": list})
}
