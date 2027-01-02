package sales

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

type customer struct {
	ID            uuid.UUID  `json:"id"`
	Code          string     `json:"code"`
	Name          string     `json:"name"`
	GSTIN         string     `json:"gstin"`
	StateCode     string     `json:"stateCode"`
	State         string     `json:"state"`
	Address       address    `json:"address"`
	Email         string     `json:"email"`
	Phone         string     `json:"phone"`
	CreditDays    int        `json:"creditDays"`
	CreditLimit   string     `json:"creditLimit"`
	CreditBlocked bool       `json:"creditBlocked"`
	IsActive      bool       `json:"isActive"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     *time.Time `json:"updatedAt"`
	CreatedBy     string     `json:"createdBy"`
	UpdatedBy     *string    `json:"updatedBy"`
	Invoices      int        `json:"invoices"` // approved invoices
	Billed        string     `json:"billed"`   // their total
}

const customerFrom = ` FROM customers c
	LEFT JOIN users cu ON cu.id = c.created_by
	LEFT JOIN users uu ON uu.id = c.updated_by`

const customerCols = `c.id, c.code, c.name, COALESCE(c.gstin, ''), c.state_code, c.address, COALESCE(c.email, ''),
	COALESCE(c.phone, ''), c.credit_days, COALESCE(c.credit_limit::text, ''), c.credit_blocked, c.is_active, c.created_at, c.updated_at,
	COALESCE(cu.full_name, ''), uu.full_name`

func scanCustomer(row pgx.Row, extra ...any) (customer, error) {
	var c customer
	var addr []byte
	dest := append([]any{&c.ID, &c.Code, &c.Name, &c.GSTIN, &c.StateCode, &addr, &c.Email, &c.Phone,
		&c.CreditDays, &c.CreditLimit, &c.CreditBlocked, &c.IsActive, &c.CreatedAt, &c.UpdatedAt, &c.CreatedBy, &c.UpdatedBy}, extra...)
	if err := row.Scan(dest...); err != nil {
		return c, err
	}
	_ = json.Unmarshal(addr, &c.Address)
	c.State = tax.StateName(c.StateCode)
	return c, nil
}

func (h *Handler) listCustomers(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	status := r.URL.Query().Get("status") // active (default) | inactive | all
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	from, to := httpx.ListDates(r)
	size := httpx.PageSize(r, 50)
	var list []customer
	var total int
	err := h.tx(q, resCustomer, authz.View, func(tx pgx.Tx) error {
		where := `($1 = '' OR search_match($1, c.code, c.name, coalesce(c.phone, '') || ' ' || coalesce(c.gstin, ''), c.gstin)
		          OR (NOT search_digits_only($1) AND party_alias_matches(c.party_id, c.company_id, $1)))
		      AND ($2 = 'all' OR c.is_active = ($2 <> 'inactive'))
		      AND ($3 = '' OR (c.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $3::date)
		      AND ($4 = '' OR (c.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $4::date)`
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM customers c WHERE `+where, search, status, from, to).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT `+customerCols+`,
			       (SELECT count(*) FROM sales_invoices i WHERE i.customer_id = c.id AND i.status = 'posted'),
			       (SELECT COALESCE(sum(i.total), 0)::text FROM sales_invoices i WHERE i.customer_id = c.id AND i.status = 'posted')
			  `+customerFrom+` WHERE `+where+`
			 ORDER BY c.name LIMIT $5 OFFSET $6`, search, status, from, to, size, (page-1)*size)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (customer, error) {
			var n int
			var billed string
			c, err := scanCustomer(row, &n, &billed)
			c.Invoices, c.Billed = n, billed
			return c, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size,
		"canCreate": anywhere(q.scope, resCustomer, authz.Create),
		"canEdit":   anywhere(q.scope, resCustomer, authz.Edit),
		"canImport": anywhere(q.scope, resCustomer, authz.Import) && anywhere(q.scope, resCustomer, authz.Create),
	})
}

type customerInput struct {
	Code              string  `json:"code"`
	Name              string  `json:"name"`
	GSTIN             string  `json:"gstin"`
	StateCode         string  `json:"stateCode"`
	Address           address `json:"address"`
	Email             string  `json:"email"`
	Phone             string  `json:"phone"`
	CreditDays        int     `json:"creditDays"`
	CreditLimit       string  `json:"creditLimit"`
	CreditBlocked     bool    `json:"creditBlocked"`
	CreditBlockReason string  `json:"creditBlockReason"`
	IsActive          *bool   `json:"isActive"`
}

var (
	customerCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,19}$`)
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 -]{5,18}$`)
	pinPattern   = regexp.MustCompile(`^[0-9A-Z -]{3,10}$`)
)

func (in *customerInput) check() map[string]string {
	t := strings.TrimSpace
	in.Code, in.Name = strings.ToUpper(t(in.Code)), t(in.Name)
	in.GSTIN = strings.ToUpper(strings.ReplaceAll(t(in.GSTIN), " ", ""))
	in.Email, in.Phone, in.StateCode = strings.ToLower(t(in.Email)), t(in.Phone), t(in.StateCode)
	a := &in.Address
	a.Line1, a.Line2, a.City, a.PostalCode = t(a.Line1), t(a.Line2), t(a.City), strings.ToUpper(t(a.PostalCode))
	f := map[string]string{}
	if in.Code != "" && !customerCode.MatchString(in.Code) {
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
			f["gstin"] = fmt.Sprintf("This GSTIN is registered in %s, not %s.", orCode(in.GSTIN[:2]), orCode(in.StateCode))
		}
	}
	if tax.StateName(in.StateCode) == "" {
		f["stateCode"] = "Choose the state of the billing address."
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
	if in.CreditLimit != "" {
		if n, err := tax.ParseFixed(in.CreditLimit, 2); err != nil || n < 0 {
			f["creditLimit"] = "Enter the credit limit as an amount, or leave it blank for no limit."
		}
	}
	if in.CreditBlocked && strings.TrimSpace(in.CreditBlockReason) == "" {
		f["creditBlockReason"] = "Give the reason for the credit block."
	}
	return f
}

func importGSTINProblem(g string) string { return tax.GSTINProblem(g) }

func orCode(code string) string {
	if n := tax.StateName(code); n != "" {
		return n
	}
	return "state " + code
}

func (h *Handler) createCustomer(w http.ResponseWriter, r *http.Request) {
	var in customerInput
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
			"idempotencyKey": "This customer needs a safe request identity. Reload the page and try again.",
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
	status := http.StatusCreated
	err = h.tx(q, resCustomer, authz.Create, func(tx pgx.Tx) error {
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
				return errors.New("the earlier customer left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id, status = parsed, http.StatusOK
			return nil
		}
		code := in.Code
		if code == "" { // next free C0001-style code
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM 2)::int), 0) + 1 FROM customers WHERE code ~ '^C[0-9]{1,9}$'`).Scan(&n); err != nil {
				return err
			}
			code = fmt.Sprintf("C%04d", n)
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO customers (id, company_id, code, name, gstin, state_code, address, email, phone, credit_days, credit_limit, credit_blocked, credit_block_reason, created_by)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, NULLIF($8, ''), NULLIF($9, ''), $10, NULLIF($11, '')::numeric, $12, NULLIF($13, ''), $14)`,
			id, q.company, code, in.Name, in.GSTIN, in.StateCode, addr, in.Email, in.Phone, in.CreditDays, in.CreditLimit, in.CreditBlocked, strings.TrimSpace(in.CreditBlockReason), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "sales.customer_created", "customer", id.String(), map[string]any{"customer": in.Name, "code": code})
		return idem.Save(q.ctx, tx, q.company, *key, id.String())
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"code": "Another customer already uses this code."})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id})
}

func (h *Handler) updateCustomer(w http.ResponseWriter, r *http.Request) {
	cid, ok := urlID(w, r, "customerID")
	if !ok {
		return
	}
	var in customerInput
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
	err := h.tx(q, resCustomer, authz.Edit, func(tx pgx.Tx) error {
		var oldName, oldGSTIN, oldState, oldEmail, oldPhone, oldLimit, oldReason string
		var oldAddr []byte
		var oldCredit int
		var oldBlocked, wasActive, active bool
		if err := tx.QueryRow(q.ctx, `SELECT name, COALESCE(gstin, ''), state_code, address, COALESCE(email, ''), COALESCE(phone, ''), credit_days, COALESCE(credit_limit::text, ''), credit_blocked, COALESCE(credit_block_reason, ''), is_active FROM customers WHERE id = $1 FOR UPDATE`, cid).
			Scan(&oldName, &oldGSTIN, &oldState, &oldAddr, &oldEmail, &oldPhone, &oldCredit, &oldLimit, &oldBlocked, &oldReason, &wasActive); err != nil {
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
		if oldName == in.Name && oldGSTIN == in.GSTIN && oldState == in.StateCode && saved == in.Address && oldEmail == in.Email && oldPhone == in.Phone && oldCredit == in.CreditDays && wasActive == active && sameCreditLimit(oldLimit, in.CreditLimit) && oldBlocked == in.CreditBlocked && oldReason == strings.TrimSpace(in.CreditBlockReason) {
			return nil
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE customers SET name = $2, gstin = NULLIF($3, ''), state_code = $4, address = $5, email = NULLIF($6, ''),
			       phone = NULLIF($7, ''), credit_days = $8, is_active = $9, credit_limit = NULLIF($11, '')::numeric,
			       credit_blocked = $12, credit_block_reason = NULLIF($13, ''), updated_by = $10, updated_at = now()
			 WHERE id = $1`, cid, in.Name, in.GSTIN, in.StateCode, addr, in.Email, in.Phone, in.CreditDays, active, q.p.UserID, in.CreditLimit, in.CreditBlocked, strings.TrimSpace(in.CreditBlockReason)); err != nil {
			return err
		}
		details := map[string]any{"customer": in.Name}
		if oldName != in.Name {
			details["previousName"] = oldName
			details["name"] = map[string]string{"from": oldName, "to": in.Name}
		}
		if oldGSTIN != in.GSTIN {
			details["gstin"] = map[string]string{"from": maskGSTIN(oldGSTIN), "to": maskGSTIN(in.GSTIN)}
		}
		q.audit(tx, "sales.customer_updated", "customer", cid.String(), details)
		return nil
	})
	if linkedGSTIN(err) {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"gstin": "This customer is linked to a group party, so its GSTIN must carry the party's PAN. Unlink it in Masters → Parties first."})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// lookupCustomers feeds the customer picker of the invoice form: active customers only.
func (h *Handler) lookupCustomers(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	var list []customer
	err := h.tx(q, resInvoice, anyOf(q, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT `+customerCols+customerFrom+`
			 WHERE c.is_active AND ($1 = '' OR search_match($1, c.code, c.name, c.gstin, c.gstin) OR (NOT search_digits_only($1) AND party_alias_matches(c.party_id, c.company_id, $1)))
			 ORDER BY c.name LIMIT 20`, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (customer, error) { return scanCustomer(row) })
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

// creditOverride records one unused override for a held customer. The next credit bill uses it.
func (h *Handler) creditOverride(w http.ResponseWriter, r *http.Request) {
	cid, ok := urlID(w, r, "customerID")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if n := httpx.CharCount(in.Reason); n < 3 || n > 200 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"reason": "Give the reason, 3 to 200 characters."})
		return
	}
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	err = h.tx(q, resInvoice, authz.Approve, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1)`, cid).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO party_credit_overrides (id, company_id, customer_id, reason, created_by)
			VALUES ($1, $2, $3, $4, $5)`, id, q.company, cid, in.Reason, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "sales.credit_override", "customer", cid.String(), map[string]any{"reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

// anyOf picks the first of the actions the caller holds somewhere, for transactions that serve either.
func anyOf(q *req, actions ...authz.Action) authz.Action {
	for _, a := range actions {
		if anywhere(q.scope, resInvoice, a) {
			return a
		}
	}
	return actions[0]
}

// linkedGSTIN reports the PARTY-02 refusal: a customer linked to a group party keeps a GSTIN that
// carries the party's PAN (trigger party02_account_party).
func linkedGSTIN(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.ConstraintName == "account_party_pan"
}

func sameCreditLimit(saved, entered string) bool {
	saved, entered = strings.TrimSpace(saved), strings.TrimSpace(entered)
	if saved == "" || entered == "" {
		return saved == entered
	}
	a, errA := tax.ParseFixed(saved, 2)
	b, errB := tax.ParseFixed(entered, 2)
	return errA == nil && errB == nil && a == b
}
