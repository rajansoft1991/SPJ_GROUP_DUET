package purchase

import (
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
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

type address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	PostalCode string `json:"postalCode"`
}

type supplier struct {
	ID         uuid.UUID  `json:"id"`
	Code       string     `json:"code"`
	Name       string     `json:"name"`
	GSTIN      string     `json:"gstin"`
	PAN        string     `json:"pan"`
	StateCode  string     `json:"stateCode"`
	State      string     `json:"state"`
	Address    address    `json:"address"`
	Email      string     `json:"email"`
	Phone      string     `json:"phone"`
	CreditDays int        `json:"creditDays"`
	IsActive   bool       `json:"isActive"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  *time.Time `json:"updatedAt"`
	CreatedBy  string     `json:"createdBy"`
	UpdatedBy  *string    `json:"updatedBy"`
	Bills      int        `json:"bills"`     // approved bills
	Purchased  string     `json:"purchased"` // their total
}

const supplierFrom = ` FROM suppliers s
	LEFT JOIN users cu ON cu.id = s.created_by
	LEFT JOIN users uu ON uu.id = s.updated_by`

const supplierCols = `s.id, s.code, s.name, COALESCE(s.gstin, ''), s.state_code, s.address, COALESCE(s.email, ''),
	COALESCE(s.phone, ''), s.credit_days, s.is_active, s.created_at, s.updated_at, COALESCE(s.pan, ''),
	COALESCE(cu.full_name, ''), uu.full_name`

func scanSupplier(row pgx.Row, extra ...any) (supplier, error) {
	var s supplier
	var addr []byte
	dest := append([]any{&s.ID, &s.Code, &s.Name, &s.GSTIN, &s.StateCode, &addr, &s.Email, &s.Phone,
		&s.CreditDays, &s.IsActive, &s.CreatedAt, &s.UpdatedAt, &s.PAN, &s.CreatedBy, &s.UpdatedBy}, extra...)
	if err := row.Scan(dest...); err != nil {
		return s, err
	}
	_ = json.Unmarshal(addr, &s.Address)
	s.State = supplierState(s.StateCode)
	return s, nil
}

// supplierState names where a supplier is; code 96 is "export" on the sales side, an import here.
func supplierState(code string) string {
	if code == tax.Abroad {
		return "Outside India"
	}
	return tax.StateName(code)
}

func (h *Handler) listSuppliers(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	status := r.URL.Query().Get("status") // active (default) | inactive | all
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	from, to := httpx.ListDates(r)
	size := httpx.PageSize(r, 50)
	var list []supplier
	var total int
	err := h.tx(q, resSupplier, authz.View, func(tx pgx.Tx) error {
		where := `($1 = '' OR s.name ILIKE '%' || $1 || '%' OR s.code ILIKE $1 || '%' OR s.gstin ILIKE '%' || $1 || '%'
		          OR s.phone ILIKE '%' || $1 || '%' OR party_alias_matches(s.party_id, s.company_id, $1))
		      AND ($2 = 'all' OR s.is_active = ($2 <> 'inactive'))
		      AND ($3 = '' OR (s.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $3::date)
		      AND ($4 = '' OR (s.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $4::date)`
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM suppliers s WHERE `+where, search, status, from, to).Scan(&total); err != nil {
			return err
		}
		// Bill totals count only the bills this user may see: the branch limit applies to them too.
		rows, err := tx.Query(q.ctx, `
			SELECT `+supplierCols+`,
			       (SELECT count(*) FROM purchase_bills b WHERE b.supplier_id = s.id AND b.status = 'posted'),
			       (SELECT COALESCE(sum(b.total), 0)::text FROM purchase_bills b WHERE b.supplier_id = s.id AND b.status = 'posted')
			  `+supplierFrom+` WHERE `+where+`
			 ORDER BY s.name LIMIT $5 OFFSET $6`, search, status, from, to, size, (page-1)*size)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (supplier, error) {
			var n int
			var sum string
			s, err := scanSupplier(row, &n, &sum)
			s.Bills, s.Purchased = n, sum
			return s, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size,
		"canCreate": anywhere(q.scope, resSupplier, authz.Create),
		"canEdit":   anywhere(q.scope, resSupplier, authz.Edit),
		"canImport": anywhere(q.scope, resSupplier, authz.Import) && anywhere(q.scope, resSupplier, authz.Create),
	})
}

type supplierInput struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	GSTIN      string  `json:"gstin"`
	PAN        string  `json:"pan"`
	StateCode  string  `json:"stateCode"`
	Address    address `json:"address"`
	Email      string  `json:"email"`
	Phone      string  `json:"phone"`
	CreditDays int     `json:"creditDays"`
	IsActive   *bool   `json:"isActive"`
}

var (
	supplierCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,19}$`)
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 -]{5,18}$`)
	pinPattern   = regexp.MustCompile(`^[0-9A-Z -]{3,10}$`)
	panPattern   = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
)

func (in *supplierInput) check() map[string]string {
	t := strings.TrimSpace
	in.Code, in.Name = strings.ToUpper(t(in.Code)), t(in.Name)
	in.GSTIN = strings.ToUpper(strings.ReplaceAll(t(in.GSTIN), " ", ""))
	in.Email, in.Phone, in.StateCode = strings.ToLower(t(in.Email)), t(in.Phone), t(in.StateCode)
	a := &in.Address
	a.Line1, a.Line2, a.City, a.PostalCode = t(a.Line1), t(a.Line2), t(a.City), strings.ToUpper(t(a.PostalCode))
	f := map[string]string{}
	if in.Code != "" && !supplierCode.MatchString(in.Code) {
		f["code"] = "Use up to 20 capital letters, digits or -."
	}
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 120 {
		f["name"] = "Use 2 to 120 characters."
	}
	if in.GSTIN != "" {
		switch {
		case !tax.GSTINPattern.MatchString(in.GSTIN):
			f["gstin"] = "A GSTIN has 15 characters, like 27AABCS1234F1ZR."
		case in.StateCode == "":
			in.StateCode = in.GSTIN[:2]
		case in.StateCode != in.GSTIN[:2]:
			f["gstin"] = fmt.Sprintf("This GSTIN is registered in %s, not %s.", tax.StateOrCode(in.GSTIN[:2]), tax.StateOrCode(in.StateCode))
		}
	}
	in.PAN = strings.ToUpper(strings.ReplaceAll(t(in.PAN), " ", ""))
	switch {
	case in.PAN != "" && !panPattern.MatchString(in.PAN):
		f["pan"] = "A PAN has 10 characters, like AABCS1234F."
	case in.PAN != "" && in.GSTIN != "" && f["gstin"] == "" && in.GSTIN[2:12] != in.PAN:
		f["pan"] = "This PAN is not the one in the GSTIN (" + in.GSTIN[2:12] + ")."
	case in.PAN == "" && in.GSTIN != "" && f["gstin"] == "" && panPattern.MatchString(in.GSTIN[2:12]):
		in.PAN = in.GSTIN[2:12]
	}
	if tax.StateName(in.StateCode) == "" {
		f["stateCode"] = "Choose the state the supplier bills from."
	} else if in.StateCode == tax.Abroad && in.GSTIN != "" {
		f["gstin"] = "A supplier outside India has no GSTIN."
	}
	for k, v := range map[string]string{"address.line1": a.Line1, "address.line2": a.Line2, "address.city": a.City} {
		if httpx.CharCount(v) > 120 {
			f[k] = "Keep it under 120 characters."
		}
	}
	if a.PostalCode != "" && !pinPattern.MatchString(a.PostalCode) {
		f["address.postalCode"] = "Enter a valid PIN or postal code."
	}
	if in.Email != "" && (!emailPattern.MatchString(in.Email) || len(in.Email) > 120) {
		f["email"] = "Enter a valid email address."
	}
	if in.Phone != "" && !phonePattern.MatchString(in.Phone) {
		f["phone"] = "Enter a valid phone number."
	}
	if in.CreditDays < 0 || in.CreditDays > 365 {
		f["creditDays"] = "Use 0 to 365 days."
	}
	return f
}

func importGSTINProblem(g string) string { return tax.GSTINProblem(g) }

func (h *Handler) createSupplier(w http.ResponseWriter, r *http.Request) {
	var in supplierInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.check(); len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	if in.GSTIN != "" {
		if p := tax.GSTINProblem(in.GSTIN); p != "" {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"gstin": p})
			return
		}
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This supplier needs a safe request identity. Reload the page and try again.",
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
	addr, _ := json.Marshal(in.Address)
	var code string
	status := http.StatusCreated
	err = h.tx(q, resSupplier, authz.Create, func(tx pgx.Tx) error {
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
				return errors.New("the earlier supplier left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id, status = parsed, http.StatusOK
			return tx.QueryRow(q.ctx, `SELECT code FROM suppliers WHERE id = $1`, id).Scan(&code)
		}
		code = in.Code
		if code == "" { // next free S0001-style code
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM 2)::int), 0) + 1 FROM suppliers WHERE code ~ '^S[0-9]{1,9}$'`).Scan(&n); err != nil {
				return err
			}
			code = fmt.Sprintf("S%04d", n)
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO suppliers (id, company_id, code, name, gstin, state_code, address, email, phone, credit_days, created_by, pan)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, NULLIF($8, ''), NULLIF($9, ''), $10, $11, NULLIF($12, ''))`,
			id, q.company, code, in.Name, in.GSTIN, in.StateCode, addr, in.Email, in.Phone, in.CreditDays, q.p.UserID, in.PAN); err != nil {
			return err
		}
		q.audit(tx, "purchase.supplier_created", "supplier", id.String(), map[string]any{"supplier": in.Name, "code": code})
		return idem.Save(q.ctx, tx, q.company, *key, id.String())
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"code": "Another supplier already uses this code."})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "code": code})
}

func (h *Handler) updateSupplier(w http.ResponseWriter, r *http.Request) {
	sid, ok := urlID(w, r, "supplierID")
	if !ok {
		return
	}
	var in supplierInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Code = "" // fixed once created
	if f := in.check(); len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	addr, _ := json.Marshal(in.Address)
	err := h.tx(q, resSupplier, authz.Edit, func(tx pgx.Tx) error {
		var oldName, oldGSTIN, oldPAN, oldState, oldEmail, oldPhone string
		var oldAddr []byte
		var oldCredit int
		var wasActive, active bool
		if err := tx.QueryRow(q.ctx, `SELECT name, COALESCE(gstin, ''), COALESCE(pan, ''), state_code, address, COALESCE(email, ''), COALESCE(phone, ''), credit_days, is_active FROM suppliers WHERE id = $1 FOR UPDATE`, sid).
			Scan(&oldName, &oldGSTIN, &oldPAN, &oldState, &oldAddr, &oldEmail, &oldPhone, &oldCredit, &wasActive); err != nil {
			return err
		}
		active = wasActive
		if in.GSTIN != "" && in.GSTIN != oldGSTIN {
			if p := tax.GSTINProblem(in.GSTIN); p != "" {
				return invalid(map[string]string{"gstin": p})
			}
		}
		if in.IsActive != nil {
			active = *in.IsActive
		}
		var saved address
		_ = json.Unmarshal(oldAddr, &saved)
		if oldName == in.Name && oldGSTIN == in.GSTIN && oldPAN == in.PAN && oldState == in.StateCode && saved == in.Address && oldEmail == in.Email && oldPhone == in.Phone && oldCredit == in.CreditDays && wasActive == active {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE suppliers SET name = $2, gstin = NULLIF($3, ''), state_code = $4, address = $5, email = NULLIF($6, ''),
			       phone = NULLIF($7, ''), credit_days = $8, is_active = $9, updated_by = $10, updated_at = now(), pan = NULLIF($11, '')
			 WHERE id = $1`, sid, in.Name, in.GSTIN, in.StateCode, addr, in.Email, in.Phone, in.CreditDays, active, q.p.UserID, in.PAN); err != nil {
			return err
		}
		details := map[string]any{"supplier": in.Name}
		if oldName != in.Name {
			details["previousName"] = oldName
			details["name"] = map[string]string{"from": oldName, "to": in.Name}
		}
		if oldGSTIN != in.GSTIN {
			details["gstin"] = map[string]string{"from": maskGSTIN(oldGSTIN), "to": maskGSTIN(in.GSTIN)}
		}
		q.audit(tx, "purchase.supplier_updated", "supplier", sid.String(), details)
		return nil
	})
	if linkedGSTIN(err) {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"gstin": "This supplier is linked to a group party, so its GSTIN must carry the party's PAN. Unlink it in Masters → Parties first."})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// lookupSuppliers feeds the supplier picker of the bill form: active suppliers only.
func (h *Handler) lookupSuppliers(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	var list []supplier
	err := h.tx(q, resBill, anyOf(q, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT `+supplierCols+supplierFrom+`
			 WHERE s.is_active AND ($1 = '' OR s.name ILIKE '%' || $1 || '%' OR s.code ILIKE $1 || '%' OR s.gstin ILIKE '%' || $1 || '%' OR party_alias_matches(s.party_id, s.company_id, $1))
			 ORDER BY s.name LIMIT 20`, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (supplier, error) { return scanSupplier(row) })
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

// linkedGSTIN reports the PARTY-02 refusal: a supplier linked to a group party keeps a GSTIN that
// carries the party's PAN (trigger party02_account_party).
func linkedGSTIN(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.ConstraintName == "account_party_pan"
}
