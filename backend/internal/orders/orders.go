package orders

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// ---- Input ----

type lineInput struct {
	ItemID      *uuid.UUID `json:"itemId"`
	Description string     `json:"description"`
	HSN         string     `json:"hsn"`
	Quantity    tax.Dec    `json:"quantity"`
	Unit        string     `json:"unit"`
	Rate        tax.Dec    `json:"rate"`
	DiscountPct tax.Dec    `json:"discountPct"`
	GSTRate     tax.Dec    `json:"gstRate"`
}

type orderInput struct {
	BranchID       uuid.UUID   `json:"branchId"`
	BusinessTypeID *uuid.UUID  `json:"businessTypeId"`
	PartyID        uuid.UUID   `json:"partyId"`
	OrderDate      string      `json:"orderDate"`
	UntilDate      string      `json:"untilDate"`
	PlaceOfSupply  string      `json:"placeOfSupply"`
	ReverseCharge  bool        `json:"reverseCharge"`
	Reference      string      `json:"reference"`
	Notes          string      `json:"notes"`
	Lines          []lineInput `json:"lines"`
	Version        int         `json:"version"`
}

type parsedLine struct {
	itemID                  *uuid.UUID
	desc, hsn, unit         string
	qty, rate, disc, gstBps int64
}

type parsedOrder struct {
	in        orderInput
	date      time.Time
	until     time.Time
	lines     []parsedLine
	pos       string
	ref       string
	notes     string
	typeID    uuid.UUID
	keepType  *uuid.UUID // a draft's stored type: an edit that names none keeps it
	linked    bool       // made from a quotation: keeps its type
	intra     bool
	branch    branchRow
	party     json.RawMessage
	partyName string
	amounts   []tax.Line
	totals    tax.Totals
}

type branchRow struct {
	ID        uuid.UUID
	Code      string
	Name      string
	StateCode string
}

func untilLabel(k *kind) string {
	switch k {
	case quotation:
		return "valid-until date"
	case salesOrder:
		return "delivery date"
	}
	return "expected delivery date"
}

// parse checks what can be checked without the database.
func (in *orderInput) parse(k *kind) (*parsedOrder, map[string]string) {
	p := &parsedOrder{in: *in}
	f := map[string]string{}
	var err error
	if in.BranchID == uuid.Nil {
		f["branchId"] = "Choose the branch."
	}
	if in.PartyID == uuid.Nil {
		if k.purchase {
			f["partyId"] = "Choose a supplier."
		} else {
			f["partyId"] = "Choose a customer."
		}
	}
	if !k.purchase {
		p.in.ReverseCharge = false
	}
	if p.date, err = time.Parse(tax.DateLayout, in.OrderDate); err != nil {
		f["orderDate"] = "Enter the date."
	} else if p.date.Sub(tax.Today()) > 366*24*time.Hour {
		f["orderDate"] = "Use a date within the next year."
	} else if tax.BeforeBooksStart(p.date) {
		f["orderDate"] = "Use a date on or after 1 January 2008."
	}
	if p.until, err = time.Parse(tax.DateLayout, in.UntilDate); err != nil {
		f["untilDate"] = "Enter the " + untilLabel(k) + "."
	} else if f["orderDate"] == "" && p.until.Before(p.date) {
		f["untilDate"] = "It cannot be before the " + k.label + " date."
	}
	p.pos = strings.TrimSpace(in.PlaceOfSupply)
	if p.pos != "" && (tax.StateName(p.pos) == "" || (k.purchase && p.pos == tax.Abroad)) {
		f["placeOfSupply"] = "Choose a state."
		if k.purchase {
			f["placeOfSupply"] = "Choose the state where the goods or service are received."
		}
	}
	p.ref, p.notes = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Notes)
	if httpx.CharCount(p.ref) > 40 {
		f["reference"] = "Keep it under 40 characters."
	}
	if httpx.CharCount(p.notes) > 1000 {
		f["notes"] = "Keep it under 1,000 characters."
	}
	if len(in.Lines) == 0 {
		f["lines"] = "Add at least one line."
	}
	if len(in.Lines) > 200 {
		f["lines"] = "Up to 200 lines."
	}
	for i, l := range in.Lines {
		key := fmt.Sprintf("lines.%d.", i)
		pl := parsedLine{itemID: l.ItemID, desc: strings.TrimSpace(l.Description), hsn: strings.TrimSpace(l.HSN),
			unit: strings.ToUpper(strings.TrimSpace(l.Unit))}
		if pl.desc == "" || httpx.CharCount(pl.desc) > 300 {
			f[key+"description"] = "Describe the goods or service."
		}
		if !tax.HSNPattern.MatchString(pl.hsn) {
			f[key+"hsn"] = "Use 4, 6 or 8 digits."
		}
		if pl.unit == "" || len(pl.unit) > 8 {
			f[key+"unit"] = "Enter a unit, like NOS."
		}
		if pl.qty, err = tax.ParseFixed(string(l.Quantity), tax.ScaleQty); err != nil || pl.qty == 0 {
			f[key+"quantity"] = "Enter a quantity above 0, up to 3 decimals."
		}
		if pl.rate, err = tax.ParseFixed(string(l.Rate), tax.ScaleMoney); err != nil {
			f[key+"rate"] = "Enter a rate, up to 2 decimals."
		}
		disc := string(l.DiscountPct)
		if disc == "" {
			disc = "0"
		}
		if pl.disc, err = tax.ParseFixed(disc, tax.ScalePct); err != nil || pl.disc > 10000 {
			f[key+"discountPct"] = "Use 0 to 100."
		}
		if pl.gstBps, err = tax.ParseFixed(string(l.GSTRate), tax.ScalePct); err != nil || !tax.ValidRate(pl.gstBps) {
			f[key+"gstRate"] = "Choose a GST rate."
		}
		p.lines = append(p.lines, pl)
	}
	return p, f
}

// party is a customer or a supplier, as the lookups and snapshots show it.
type party struct {
	ID         uuid.UUID       `json:"id"`
	Code       string          `json:"code"`
	Name       string          `json:"name"`
	GSTIN      string          `json:"gstin"`
	StateCode  string          `json:"stateCode"`
	State      string          `json:"state"`
	Address    json.RawMessage `json:"address"`
	Email      string          `json:"email"`
	Phone      string          `json:"phone"`
	CreditDays int             `json:"creditDays"`
	isActive   bool
}

func partyTable(k *kind) string {
	if k.purchase {
		return "suppliers"
	}
	return "customers"
}

const partyCols = `p.id, p.code, p.name, COALESCE(p.gstin, ''), p.state_code, p.address, COALESCE(p.email, ''),
	COALESCE(p.phone, ''), p.credit_days, p.is_active`

func scanParty(row pgx.Row) (party, error) {
	var c party
	err := row.Scan(&c.ID, &c.Code, &c.Name, &c.GSTIN, &c.StateCode, &c.Address, &c.Email, &c.Phone, &c.CreditDays, &c.isActive)
	c.State = tax.StateName(c.StateCode)
	return c, err
}

func (h *Handler) loadParty(q *req, tx pgx.Tx, k *kind, id uuid.UUID) (party, error) {
	return scanParty(tx.QueryRow(q.ctx, `SELECT `+partyCols+` FROM `+partyTable(k)+` p WHERE p.id = $1`, id))
}

func partyWord(k *kind) string {
	if k.purchase {
		return "supplier"
	}
	return "customer"
}

// resolve checks the parsed order against the database and works out the tax.
func (h *Handler) resolve(q *req, tx pgx.Tx, k *kind, p *parsedOrder, action authz.Action) error {
	var state, branchGSTIN, companyGSTIN string
	var active bool
	err := tx.QueryRow(q.ctx, `
		SELECT b.id, b.code, b.name, COALESCE(b.address->>'state', ''), b.is_active, COALESCE(b.gstin, ''), COALESCE(c.tax_id, '')
		  FROM branches b JOIN companies c ON c.id = b.company_id
		 WHERE b.id = $1 AND b.company_id = $2`, p.in.BranchID, q.company).
		Scan(&p.branch.ID, &p.branch.Code, &p.branch.Name, &state, &active, &branchGSTIN, &companyGSTIN)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"branchId": "Choose a branch of this company."})
	}
	if err != nil {
		return err
	}
	if !active {
		return invalid(map[string]string{"branchId": p.branch.Name + " is closed."})
	}
	if !q.perms.CanAt(k.resource, action, p.branch.ID) {
		return forbidden(fmt.Sprintf("You cannot %s %ss at %s.", verb(action), k.label, p.branch.Name))
	}
	p.branch.StateCode = tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
	if p.branch.StateCode == "" {
		return invalid(map[string]string{"branchId": "Set the state of " + p.branch.Name + " in Administration › Branches first; GST depends on it."})
	}

	c, err := h.loadParty(q, tx, k, p.in.PartyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"partyId": "Choose a " + partyWord(k) + " of this company."})
	}
	if err != nil {
		return err
	}
	if !c.isActive {
		return invalid(map[string]string{"partyId": c.Name + " is marked inactive."})
	}
	p.partyName = c.Name
	p.party, _ = json.Marshal(map[string]any{"id": c.ID, "code": c.Code, "name": c.Name, "gstin": c.GSTIN,
		"stateCode": c.StateCode, "state": c.State, "address": c.Address, "email": c.Email, "phone": c.Phone})

	if k.purchase {
		// As on bills: tax depends on where the supplier is and where the goods are received.
		if p.pos == "" {
			p.pos = p.branch.StateCode
		}
		p.intra = c.StateCode == p.pos
		if c.GSTIN == "" && !p.in.ReverseCharge {
			msg := "An unregistered supplier cannot charge GST. Use 0%, or tick reverse charge."
			if c.StateCode == tax.Abroad {
				msg = "A supplier outside India does not charge GST. Use 0%, or tick reverse charge for imported services."
			}
			bad := map[string]string{}
			for i, l := range p.lines {
				if l.gstBps != 0 {
					bad[fmt.Sprintf("lines.%d.gstRate", i)] = msg
				}
			}
			if len(bad) > 0 {
				return invalid(bad)
			}
		}
	} else {
		// As on invoices: tax depends on the branch and the place of supply.
		if p.pos == "" {
			p.pos = c.StateCode
		}
		if c.GSTIN != "" && p.pos != c.StateCode && p.pos != tax.Abroad {
			return invalid(map[string]string{"placeOfSupply": fmt.Sprintf("%s is registered in %s; use that as the place of supply.", c.Name, c.State)})
		}
		p.intra = p.pos == p.branch.StateCode
	}

	// The line of business: the one chosen, a draft's own (fixed when it came from a quotation),
	// or by the common rule the branch's only one; checked when enforced.
	if p.typeID, err = opscope.ResolveType(q.ctx, tx, q.perms, k.resource, action, p.branch.ID, p.branch.Name,
		p.in.BusinessTypeID, p.keepType, p.linked); err != nil {
		return err
	}

	p.amounts = make([]tax.Line, len(p.lines))
	for i, l := range p.lines {
		if l.itemID != nil {
			var kind, name string
			var itemActive bool
			err := tx.QueryRow(q.ctx, `SELECT kind, name, is_active FROM items WHERE id = $1`, *l.itemID).Scan(&kind, &name, &itemActive)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.description", i): "This item is not in this company's list."})
			}
			if err != nil {
				return err
			}
			if !itemActive && !p.linked {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.description", i): name + " is marked inactive."})
			}
			if p := tax.HSNKindProblem(kind, l.hsn); p != "" {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.hsn", i): p})
			}
		}
		p.amounts[i] = tax.ComputeLineOn(p.date, l.qty, l.rate, l.disc, l.gstBps, p.intra)
	}
	// T40: the group's dated GST references on the document's tax date.
	tl := make([]taxref.Line, len(p.lines))
	for i, l := range p.lines {
		tl[i] = taxref.Line{HSN: l.hsn, Bps: l.gstBps}
	}
	if bad, err := taxref.CheckLines(q.ctx, tx, q.company, p.date, tl, k.purchase && c.GSTIN == "" && !p.in.ReverseCharge); err != nil {
		return err
	} else if bad != nil {
		return invalid(bad)
	}
	p.totals = tax.ComputeTotalsRC(p.amounts, p.in.ReverseCharge)
	return nil
}

func writeLines(q *req, tx pgx.Tx, id uuid.UUID, p *parsedOrder) error {
	for i, l := range p.lines {
		a := p.amounts[i]
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO order_lines (order_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                         discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, $10::numeric, $11::numeric, $12::numeric,
			        $13::numeric, $14::numeric, $15::numeric, $16::numeric)`,
			id, i+1, q.company, l.itemID, l.desc, l.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), l.unit, tax.Money(l.rate),
			tax.FormatFixed(l.disc, tax.ScalePct), tax.Money(a.Taxable), tax.FormatFixed(l.gstBps, tax.ScalePct),
			tax.Money(a.CGST), tax.Money(a.SGST), tax.Money(a.IGST), tax.Money(a.Total)); err != nil {
			return err
		}
	}
	return nil
}

// partyCols for orders: the customer for sales kinds, the supplier for purchase orders.
func partyColumn(k *kind) string {
	if k.purchase {
		return "supplier_id"
	}
	return "customer_id"
}

func (h *Handler) create(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in orderInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		p, fields := in.parse(k)
		if len(fields) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
			return
		}
		v, keyMsg := idem.CreateKey(r)
		if keyMsg != "" {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
				"idempotencyKey": "This document needs a safe request identity. Reload the page and try again.",
			})
			return
		}
		key := &v
		q := begin(r)
		id, err := uuid.NewV7()
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		status := http.StatusCreated
		findKey := func(tx pgx.Tx) error {
			return tx.QueryRow(q.ctx, `SELECT id FROM orders WHERE idempotency_key = $1 AND kind = $2`, *key, k.key).Scan(&id)
		}
		err = h.tx(q, k.resource, authz.Create, func(tx pgx.Tx) error {
			if key != nil {
				replay := func() (bool, error) {
					var kind string
					err := tx.QueryRow(q.ctx, `SELECT id, kind FROM orders WHERE idempotency_key = $1`, *key).Scan(&id, &kind)
					if errors.Is(err, pgx.ErrNoRows) {
						return false, nil
					}
					if err != nil {
						return false, err
					}
					if kind != k.key {
						return false, idem.ErrOtherTarget
					}
					var branch uuid.UUID
					var typ *uuid.UUID
					if err := tx.QueryRow(q.ctx, `SELECT branch_id, business_type_id FROM orders WHERE id = $1`, id).Scan(&branch, &typ); err != nil {
						return false, err
					}
					if !q.perms.CanSeeSaved(k.resource, branch, typ) {
						return false, forbidden("You cannot read this order.")
					}
					status = http.StatusOK
					return true, idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
				}
				if found, err := replay(); err != nil || found {
					return err
				}
				if _, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
					return err
				}
				if found, err := replay(); err != nil || found {
					return err
				}
			}
			if err := h.resolve(q, tx, k, p, authz.Create); err != nil {
				return err
			}
			return insertOrder(q, tx, k, id, p, key, nil)
		})
		var pgErr *pgconn.PgError
		if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
			status = http.StatusOK
			err = h.tx(q, k.resource, authz.Create, func(tx pgx.Tx) error {
				if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
					return err
				}
				return findKey(tx)
			})
		}
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, status, map[string]any{"id": id})
	}
}

func insertOrder(q *req, tx pgx.Tx, k *kind, id uuid.UUID, p *parsedOrder, key *uuid.UUID, source *uuid.UUID) error {
	if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
		return err
	}
	t := p.totals
	if k.key == "sales_order" {
		var hold *string
		if err := tx.QueryRow(q.ctx, `SELECT party_credit_hold($1, $2, $3::date, $4::numeric / 100, $5, false)`,
			q.company, p.in.PartyID, p.date, t.Total, id).Scan(&hold); err != nil {
			return err
		}
		if hold != nil && *hold != "" {
			return conflict("party_held", *hold)
		}
	}
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO orders (id, company_id, branch_id, business_type_id, kind, order_date, until_date, `+partyColumn(k)+`, party,
		       place_of_supply, supply_type, reverse_charge, reference, notes, subtotal, cgst, sgst, igst, round_off, total,
		       idempotency_key, source_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NULLIF($13, ''), NULLIF($14, ''), $15::numeric, $16::numeric,
		        $17::numeric, $18::numeric, $19::numeric, $20::numeric, $21, $22, $23)`,
		id, q.company, p.branch.ID, p.typeID, k.key, p.date, p.until, p.in.PartyID, p.party, p.pos, supply(p.intra),
		p.in.ReverseCharge, p.ref, p.notes, tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST),
		tax.Money(t.RoundOff), tax.Money(t.Total), key, source, q.p.UserID); err != nil {
		return err
	}
	if err := writeLines(q, tx, id, p); err != nil {
		return err
	}
	q.audit(tx, k.resource+"_created", id.String(), map[string]any{"party": p.partyName, "total": tax.Money(t.Total), "branch": p.branch.Name})
	return nil
}

// orderState is an order's state read for a change, under the branch limits of the action.
type orderState struct {
	status   string
	version  int
	branch   uuid.UUID
	branchNm string
	number   *string
	party    string
	total    string
	date     time.Time
	typeID   uuid.UUID
	linked   bool
}

func lockOrder(q *req, tx pgx.Tx, k *kind, id uuid.UUID) (orderState, error) {
	var s orderState
	err := tx.QueryRow(q.ctx, `
		SELECT o.status, o.version, o.branch_id, b.name, o.order_no, o.party->>'name', o.total::text, o.order_date,
		       o.business_type_id, o.source_id IS NOT NULL
		  FROM orders o JOIN branches b ON b.id = o.branch_id
		 WHERE o.id = $1 AND o.kind = $2 AND o.deleted_at IS NULL FOR UPDATE OF o`, id, k.key).
		Scan(&s.status, &s.version, &s.branch, &s.branchNm, &s.number, &s.party, &s.total, &s.date, &s.typeID, &s.linked)
	return s, err
}

func (h *Handler) update(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r)
		if !ok {
			return
		}
		var in orderInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		p, fields := in.parse(k)
		if len(fields) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
			return
		}
		q := begin(r)
		var version int
		err := h.tx(q, k.resource, authz.Edit, func(tx pgx.Tx) error {
			s, err := lockOrder(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Edit, s.branch) {
				return forbidden(fmt.Sprintf("You cannot edit %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "draft" {
				return conflict("not_draft", "Only drafts can be edited. An approved "+k.label+" can be cancelled and made again.")
			}
			if in.Version != s.version {
				return conflict("stale", "Someone else saved this "+k.label+" after you opened it. Reload it to see their changes.")
			}
			// Changing a saved entry needs the right where it is saved, and one made from another
			// document keeps that document's branch.
			if err := opscope.CheckSource(q.perms, k.resource, s.branch, s.branchNm); err != nil {
				return err
			}
			if err := opscope.LinkedBranch(s.linked, s.branch, p.in.BranchID); err != nil {
				return err
			}
			p.keepType, p.linked = &s.typeID, s.linked
			if err := h.resolve(q, tx, k, p, authz.Edit); err != nil {
				return err
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
				return err
			}
			t := p.totals
			if _, err := tx.Exec(q.ctx, `
				UPDATE orders SET branch_id = $2, business_type_id = $3, order_date = $4, until_date = $5, `+partyColumn(k)+` = $6,
				       party = $7, place_of_supply = $8, supply_type = $9, reverse_charge = $10, reference = NULLIF($11, ''),
				       notes = NULLIF($12, ''), subtotal = $13::numeric, cgst = $14::numeric, sgst = $15::numeric, igst = $16::numeric,
				       round_off = $17::numeric, total = $18::numeric, version = version + 1, updated_by = $19, updated_at = now()
				 WHERE id = $1`,
				id, p.branch.ID, p.typeID, p.date, p.until, p.in.PartyID, p.party, p.pos, supply(p.intra), p.in.ReverseCharge,
				p.ref, p.notes, tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff),
				tax.Money(t.Total), q.p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `DELETE FROM order_lines WHERE order_id = $1`, id); err != nil {
				return err
			}
			if err := writeLines(q, tx, id, p); err != nil {
				return err
			}
			version = s.version + 1
			q.audit(tx, k.resource+"_updated", id.String(), map[string]any{"party": p.partyName, "total": tax.Money(t.Total)})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
	}
}

func (h *Handler) approve(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r)
		if !ok {
			return
		}
		q := begin(r)
		var number string
		err := h.tx(q, k.resource, authz.Approve, func(tx pgx.Tx) error {
			s, err := lockOrder(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Approve, s.branch) {
				return forbidden(fmt.Sprintf("You cannot approve %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "draft" {
				return conflict("not_draft", "This "+k.label+" is already approved.")
			}
			partyTable, who := "customers", "customer"
			if k.purchase {
				partyTable, who = "suppliers", "supplier"
			}
			var partyActive bool
			var partyName string
			if err := tx.QueryRow(q.ctx, `SELECT p.is_active, p.name FROM orders o JOIN `+partyTable+` p ON p.id = o.`+partyColumn(k)+` WHERE o.id = $1`, id).Scan(&partyActive, &partyName); err != nil {
				return err
			}
			if !partyActive {
				return conflict("party_inactive", partyName+" is marked inactive. Make the "+who+" active again before approving.")
			}
			if !s.linked {
				var inactive []string
				rows, err := tx.Query(q.ctx, `
					SELECT DISTINCT i.name FROM order_lines l JOIN items i ON i.id = l.item_id
					 WHERE l.order_id = $1 AND NOT i.is_active ORDER BY 1`, id)
				if err != nil {
					return err
				}
				if inactive, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
					return err
				}
				if len(inactive) > 0 {
					return conflict("item_inactive", strings.Join(inactive, ", ")+" is marked inactive. Make the item active again before approving.")
				}
			}
			// The mapping or the user's access may have changed since the draft was saved.
			if err := opscope.Check(q.ctx, tx, q.perms, k.resource, authz.Approve, s.branch, s.branchNm, s.typeID); err != nil {
				return err
			}
			if err := opscope.CheckLimit(q.perms, k.resource, s.branch, s.typeID, s.total); err != nil {
				return err
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, s.date); err != nil {
				return err
			}
			noGST := false
			if k.purchase {
				if err := tx.QueryRow(q.ctx, `SELECT COALESCE(party->>'gstin', '') = '' AND NOT reverse_charge FROM orders WHERE id = $1`, id).Scan(&noGST); err != nil {
					return err
				}
			}
			if problem, err := taxref.SavedProblem(q.ctx, tx, q.company, s.date, noGST,
				`SELECT COALESCE(hsn_code, ''), gst_rate::text FROM order_lines WHERE order_id = $1 ORDER BY line_no`, id); err != nil {
				return err
			} else if problem != "" {
				return conflict("tax_reference", problem)
			}
			var startMonth int
			var branchCode string
			if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
				WHERE c.id = $1 AND b.id = $2`, q.company, s.branch).Scan(&startMonth, &branchCode); err != nil {
				return err
			}
			fy := tax.FiscalYear(s.date, startMonth)
			if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, q.company, s.branch, k.resource, fy); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
				q.company, s.branch, k.resource, fy).Scan(&n); err != nil {
				return err
			}
			issued, nerr := codes.IssueNumber(branchCode, k.prefix, fy, n, s.date, fmt.Sprintf("%s/%s/%s/%04d", branchCode, k.prefix, fy, n))
			if nerr != nil {
				return conflict("number_refused", nerr.Error())
			}
			number = issued
			if _, err := tx.Exec(q.ctx, `UPDATE orders SET status = 'posted', order_no = $2, posted_by = $3, posted_at = now(),
				version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
				return err
			}
			q.audit(tx, k.resource+"_approved", id.String(), map[string]any{"number": number, "party": s.party, "total": s.total})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
	}
}

func (h *Handler) cancel(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r)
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
		if httpx.CharCount(in.Reason) < 3 || httpx.CharCount(in.Reason) > 200 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"reason": "Give a reason of 3 to 200 characters."})
			return
		}
		q := begin(r)
		err := h.tx(q, k.resource, authz.Delete, func(tx pgx.Tx) error {
			s, err := lockOrder(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Delete, s.branch) {
				return forbidden(fmt.Sprintf("You cannot cancel %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "posted" {
				return conflict("not_posted", "Only approved "+k.label+"s can be cancelled. A draft can be deleted.")
			}
			if c, err := converted(q, tx, k, id); err != nil {
				return err
			} else if c != nil {
				return conflict("converted", fmt.Sprintf("This %s became %s. Cancel or delete that first.", k.label, c.describe()))
			}
			if _, err := tx.Exec(q.ctx, `UPDATE orders SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
				cancel_reason = $3, version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
				return err
			}
			q.audit(tx, k.resource+"_cancelled", id.String(), map[string]any{"number": *s.number, "party": s.party, "reason": in.Reason})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) remove(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r)
		if !ok {
			return
		}
		q := begin(r)
		err := h.tx(q, k.resource, authz.Delete, func(tx pgx.Tx) error {
			s, err := lockOrder(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Delete, s.branch) {
				return forbidden(fmt.Sprintf("You cannot delete %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "draft" {
				return conflict("not_draft", "A numbered "+k.label+" cannot be deleted. Cancel it instead.")
			}
			if _, err := tx.Exec(q.ctx, `UPDATE orders SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
				id, q.p.UserID); err != nil {
				return err
			}
			q.audit(tx, k.resource+"_deleted", id.String(), map[string]any{"party": s.party, "total": s.total})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
