package masters

// PM-04: other codes of a group product: barcodes and the codes others use for it (a supplier's,
// an oil company's, the MFMS code). A code is unique in the group for its type and belongs to one
// product; it may name the unit it means (the product's unit or one of its PM-03 other units). The
// code never changes; a wrong one is made inactive. A master only: POS, imports and documents do not
// read it yet.

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/httpx"
)

// maxProductCodes caps the other codes of one product.
const maxProductCodes = 20

// CodeTypes are the kinds of other code, in the order the form offers them.
var CodeTypes = []string{"barcode", "supplier", "oil_company", "mfms", "other"}

var productCodePattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9./_-]{0,39}$`)

// ProductCode is one other code of a product.
type ProductCode struct {
	ID        uuid.UUID  `json:"id"`
	Type      string     `json:"type"`
	Code      string     `json:"code"`
	Unit      *string    `json:"unit"` // nil: the product's own unit
	Source    *string    `json:"source"`
	Active    bool       `json:"active"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

func (h *Handler) productCodeRoutes(r chi.Router) {
	r.Get("/{productID}/codes", h.listProductCodes)
	r.Post("/{productID}/codes", h.addProductCode)
	r.Put("/{productID}/codes/{codeID}", h.updateProductCode)
}

func readProductCodes(q *req, tx pgx.Tx, product uuid.UUID) ([]ProductCode, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT id, code_type, code, unit_code, source, is_active, version, created_at, updated_at
		  FROM product_codes WHERE product_id = $1 AND group_id = $2
		 ORDER BY is_active DESC, array_position($3::text[], code_type), code`, product, q.group, CodeTypes)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProductCode, error) {
		var x ProductCode
		err := r.Scan(&x.ID, &x.Type, &x.Code, &x.Unit, &x.Source, &x.Active, &x.Version, &x.CreatedAt, &x.UpdatedAt)
		return x, err
	})
	if list == nil {
		list = []ProductCode{}
	}
	return list, err
}

func (h *Handler) listProductCodes(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	q := begin(r)
	var p Product
	var list []ProductCode
	var units []string
	err = h.tx(q, func(tx pgx.Tx) error {
		var err error
		if p, err = getProduct(q.ctx, tx, q.group, id, false); err != nil {
			return err
		}
		if units, err = codeUnits(q, tx, p); err != nil {
			return err
		}
		list, err = readProductCodes(q, tx, id)
		return err
	})
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"unit": p.Unit, "units": units, "types": CodeTypes, "codes": list})
}

// codeUnits are the units a code of the product may name: its own unit and its active other units.
func codeUnits(q *req, tx pgx.Tx, p Product) ([]string, error) {
	rows, err := tx.Query(q.ctx, `SELECT unit_code FROM product_units WHERE product_id = $1 AND group_id = $2 AND is_active ORDER BY unit_code`, p.ID, q.group)
	if err != nil {
		return nil, err
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return append([]string{p.Unit}, others...), err
}

type productCodeInput struct {
	Type     *string `json:"type"`
	Code     *string `json:"code"`
	Unit     *string `json:"unit"`
	Source   *string `json:"source"`
	IsActive *bool   `json:"isActive"`
	Version  *int    `json:"version"`
}

// cleanSource trims a source; "" clears it.
func cleanSource(s *string) (*string, bool) {
	if s == nil {
		return nil, true
	}
	v := strings.Join(strings.Fields(*s), " ")
	if v == "" {
		return nil, true
	}
	n := len([]rune(v))
	return &v, n <= 60
}

// checkCodeUnit allows blank (the product's unit) or one of codeUnits.
func checkCodeUnit(q *req, tx pgx.Tx, p Product, unit *string) (*string, error) {
	if unit == nil {
		return nil, nil
	}
	u := strings.ToUpper(strings.TrimSpace(*unit))
	if u == "" || u == p.Unit {
		return nil, nil
	}
	allowed, err := codeUnits(q, tx, p)
	if err != nil {
		return nil, err
	}
	for _, a := range allowed {
		if a == u {
			return &u, nil
		}
	}
	return nil, fieldErrors{"unit": fmt.Sprintf("Choose %s or one of the product's active other units.", p.Unit)}
}

func (h *Handler) addProductCode(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in productCodeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	typ, code := "", ""
	if in.Type != nil {
		typ = strings.TrimSpace(*in.Type)
	}
	ok := false
	for _, t := range CodeTypes {
		ok = ok || t == typ
	}
	if !ok {
		f["type"] = "Choose the kind of code."
	}
	if in.Code != nil {
		code = strings.ToUpper(strings.TrimSpace(*in.Code))
	}
	if !productCodePattern.MatchString(code) {
		f["code"] = "Use up to 40 capital letters, digits or . / _ -, starting with a letter or digit."
	}
	source, sok := cleanSource(in.Source)
	if !sok {
		f["source"] = "Use up to 60 characters."
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	var out ProductCode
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
			return forbidden("A product's codes are the same in every company of the group, so adding one needs the right to edit products given at the group.")
		}
		unit, err := checkCodeUnit(q, tx, p, in.Unit)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM product_codes WHERE product_id = $1`, id).Scan(&n); err != nil {
			return err
		}
		if n >= maxProductCodes {
			return fieldErrors{"code": fmt.Sprintf("A product can have up to %d other codes.", maxProductCodes)}
		}
		var owner string
		var ownerID uuid.UUID
		var active bool
		err = tx.QueryRow(q.ctx, `SELECT p.code, p.id, c.is_active FROM product_codes c JOIN products p ON p.id = c.product_id
			 WHERE c.group_id = $1 AND c.code_type = $2 AND c.code = $3 AND (c.is_active OR c.product_id = $4)
			 ORDER BY c.is_active DESC LIMIT 1`, q.group, typ, code, id).Scan(&owner, &ownerID, &active)
		switch {
		case err == nil && active:
			return fieldErrors{"code": fmt.Sprintf("This code already belongs to %s.", owner)}
		case err == nil && ownerID == id:
			return fieldErrors{"code": fmt.Sprintf("%s already has this code, inactive. Make it active again.", p.Code)}
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		cid, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO product_codes (id, group_id, product_id, code_type, code, unit_code, source, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, cid, q.group, id, typ, code, unit, source, q.p.UserID); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return fieldErrors{"code": "This code was just added to another product. Look again."}
			}
			return err
		}
		details := map[string]any{"code": p.Code, "codeType": typ, "otherCode": code}
		if unit != nil {
			details["unit"] = *unit
		}
		q.auditProduct(tx, "code_added", id.String(), details)
		list, err := readProductCodes(q, tx, id)
		for _, x := range list {
			if x.ID == cid {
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

func (h *Handler) updateProductCode(w http.ResponseWriter, r *http.Request) {
	pid, err1 := uuid.Parse(chi.URLParam(r, "productID"))
	cid, err2 := uuid.Parse(chi.URLParam(r, "codeID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This code of the product was not found.")
		return
	}
	var in productCodeInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the product again and repeat the change.")
		return
	}
	source, sok := cleanSource(in.Source)
	if !sok {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"source": "Use up to 60 characters."})
		return
	}
	q := begin(r)
	var out ProductCode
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
			return forbidden("A product's codes are the same in every company of the group, so changing one needs the right to edit products given at the group.")
		}
		var old ProductCode
		err = tx.QueryRow(q.ctx, `SELECT code_type, code, unit_code, source, is_active, version FROM product_codes
			 WHERE id = $1 AND product_id = $2 AND group_id = $3 FOR UPDATE`, cid, pid, q.group).
			Scan(&old.Type, &old.Code, &old.Unit, &old.Source, &old.Active, &old.Version)
		if err != nil {
			return err
		}
		if old.Version != *in.Version {
			stale = true
			return nil
		}
		if (in.Code != nil && strings.ToUpper(strings.TrimSpace(*in.Code)) != old.Code) || (in.Type != nil && strings.TrimSpace(*in.Type) != old.Type) {
			return fieldErrors{"code": "A code and its kind cannot change. Make this one inactive and add the right code."}
		}
		details := map[string]any{"code": p.Code, "codeType": old.Type, "otherCode": old.Code}
		unit, src, active := old.Unit, old.Source, old.Active
		if in.Unit != nil {
			u, err := checkCodeUnit(q, tx, p, in.Unit)
			if err != nil {
				return err
			}
			if deref(u) != deref(old.Unit) {
				details["unit"] = map[string]string{"from": orUnit(old.Unit, p.Unit), "to": orUnit(u, p.Unit)}
				unit = u
			}
		}
		if in.Source != nil && deref(source) != deref(old.Source) {
			details["source"] = map[string]string{"from": deref(old.Source), "to": deref(source)}
			src = source
		}
		if in.IsActive != nil && *in.IsActive != old.Active {
			if *in.IsActive {
				var owner string
				err := tx.QueryRow(q.ctx, `SELECT p.code FROM product_codes c JOIN products p ON p.id = c.product_id
					 WHERE c.group_id = $1 AND c.code_type = $2 AND c.code = $3 AND c.id <> $4 AND c.is_active`, q.group, old.Type, old.Code, cid).Scan(&owner)
				if err == nil {
					return fieldErrors{"isActive": fmt.Sprintf("This code now belongs to %s.", owner)}
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			active = *in.IsActive
			details["active"] = active
		}
		if len(details) > 3 {
			if _, err := tx.Exec(q.ctx, `UPDATE product_codes SET unit_code = $2, source = $3, is_active = $4, version = version + 1,
				   updated_by = $5, updated_at = now() WHERE id = $1`, cid, unit, src, active, q.p.UserID); err != nil {
				return err
			}
			q.auditProduct(tx, "code_changed", pid.String(), details)
		}
		list, err := readProductCodes(q, tx, pid)
		for _, x := range list {
			if x.ID == cid {
				out = x
			}
		}
		return err
	})
	if stale {
		httpx.Fail(w, http.StatusConflict, "conflict", "Someone changed this code after you opened it. Look at it again and repeat the change.")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This code of the product was not found.")
		return
	}
	if err != nil {
		replyProduct(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func orUnit(u *string, own string) string {
	if u == nil {
		return own
	}
	return *u
}
