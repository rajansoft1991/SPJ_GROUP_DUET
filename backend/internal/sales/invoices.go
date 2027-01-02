package sales

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/listbranch"
	"spjerp/internal/listcols"
	"spjerp/internal/modguard"
	"spjerp/internal/opscope"
	"spjerp/internal/partysnap"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// Invoices are drafts until approved. Approval gives the next number of the branch's series for
// the financial year and locks the invoice; a numbered invoice can only be cancelled, with a reason.

// ---- Input ----

type lineInput struct {
	ItemID         *uuid.UUID `json:"itemId"`
	Description    string     `json:"description"`
	HSN            string     `json:"hsn"`
	Quantity       tax.Dec    `json:"quantity"`
	Unit           string     `json:"unit"`
	Rate           tax.Dec    `json:"rate"`
	DiscountPct    tax.Dec    `json:"discountPct"`
	GSTRate        tax.Dec    `json:"gstRate"`
	ChallanLineNo  *int       `json:"challanLineNo"`
	GodownID       *uuid.UUID `json:"godownId"`
	ManufacturerID *uuid.UUID `json:"manufacturerId"` // Duet D2.4: the approved manufacturer picked
	PackID         *uuid.UUID `json:"packId"`         // and its pack (a packing size)
}

type invoiceInput struct {
	BranchID       uuid.UUID   `json:"branchId"`
	BusinessTypeID *uuid.UUID  `json:"businessTypeId"`
	CustomerID     uuid.UUID   `json:"customerId"`
	InvoiceDate    string      `json:"invoiceDate"`
	DueDate        string      `json:"dueDate"`
	PlaceOfSupply  string      `json:"placeOfSupply"`
	ChallanID      *uuid.UUID  `json:"challanId"`
	Reference      string      `json:"reference"`
	Notes          string      `json:"notes"`
	Lines          []lineInput `json:"lines"`
	Version        int         `json:"version"`
	TaxTreatment   string      `json:"taxTreatment"`
	ReverseCharge  *bool       `json:"reverseCharge"`
}

type parsedLine struct {
	itemID                  *uuid.UUID
	desc, hsn, unit         string
	qty, rate, disc, gstBps int64
	gstSupply               string
	challanLine             *int
	godown                  *uuid.UUID
	maker, pack             *uuid.UUID
	makerChosen             bool // chosen on the invoice for a challan line saved without one
}

type parsedInvoice struct {
	in        invoiceInput
	date      time.Time
	due       time.Time
	lines     []parsedLine
	pos       string
	ref       string
	notes     string
	typeID    uuid.UUID
	keepType  *uuid.UUID // a draft's stored type: an edit that names none keeps it
	linked    bool       // made from an order: keeps the order's type
	intra     bool
	branch    branchRow
	cust      json.RawMessage
	amounts   []tax.Line
	totals    tax.Totals
	treatment string
	reverse   bool
}

// parse checks what can be checked without the database.
func (in *invoiceInput) parse() (*parsedInvoice, map[string]string) {
	p := &parsedInvoice{in: *in}
	f := map[string]string{}
	var err error
	if in.BranchID == uuid.Nil {
		f["branchId"] = "Choose the branch that issues the invoice."
	}
	if in.CustomerID == uuid.Nil {
		f["customerId"] = "Choose a customer."
	}
	if p.date, err = time.Parse(dateLayout, in.InvoiceDate); err != nil {
		f["invoiceDate"] = "Enter the invoice date."
	} else if p.date.After(tax.Today()) {
		f["invoiceDate"] = "An invoice cannot be dated in the future."
	} else if tax.BeforeBooksStart(p.date) {
		f["invoiceDate"] = "Use a date on or after 1 January 2008."
	}
	if p.due, err = time.Parse(dateLayout, in.DueDate); err != nil {
		f["dueDate"] = "Enter the due date."
	} else if f["invoiceDate"] == "" && p.due.Before(p.date) {
		f["dueDate"] = "The due date cannot be before the invoice date."
	}
	p.pos = strings.TrimSpace(in.PlaceOfSupply)
	if p.pos != "" && tax.StateName(p.pos) == "" {
		f["placeOfSupply"] = "Choose a state."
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
		f["lines"] = "An invoice can have up to 200 lines."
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
		pl.challanLine, pl.godown = l.ChallanLineNo, l.GodownID
		pl.maker, pl.pack = l.ManufacturerID, l.PackID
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

type branchRow struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	StateCode string    `json:"stateCode"`
	address   []byte
}

// resolve checks the parsed invoice against the database: branch, customer, line of business,
// and works out the tax. It runs inside the caller's transaction.
func (h *Handler) resolve(q *req, tx pgx.Tx, p *parsedInvoice, action authz.Action) error {
	var state, branchGSTIN, companyGSTIN string
	var active bool
	err := tx.QueryRow(q.ctx, `
		SELECT b.id, b.code, b.name, COALESCE(b.address->>'state', ''), b.is_active, COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), COALESCE(b.address, '{}')
		  FROM branches b JOIN companies c ON c.id = b.company_id
		 WHERE b.id = $1 AND b.company_id = $2`, p.in.BranchID, q.company).
		Scan(&p.branch.ID, &p.branch.Code, &p.branch.Name, &state, &active, &branchGSTIN, &companyGSTIN, &p.branch.address)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"branchId": "Choose a branch of this company."})
	}
	if err != nil {
		return err
	}
	if !active {
		return invalid(map[string]string{"branchId": p.branch.Name + " is closed."})
	}
	if !q.perms.CanAt(resInvoice, action, p.branch.ID) {
		return forbidden(fmt.Sprintf("You cannot %s invoices at %s.", verb(action), p.branch.Name))
	}
	p.branch.StateCode = tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
	if p.branch.StateCode == "" {
		return invalid(map[string]string{"branchId": "Set the state of " + p.branch.Name + " in Administration › Branches first; GST depends on it."})
	}

	var c customer
	c, err = scanCustomer(tx.QueryRow(q.ctx, `SELECT `+customerCols+customerFrom+` WHERE c.id = $1`, p.in.CustomerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"customerId": "Choose a customer of this company."})
	}
	if err != nil {
		return err
	}
	if !c.IsActive {
		return invalid(map[string]string{"customerId": c.Name + " is marked inactive."})
	}
	p.cust, _ = json.Marshal(map[string]any{"id": c.ID, "code": c.Code, "name": c.Name, "gstin": c.GSTIN,
		"stateCode": c.StateCode, "state": c.State, "address": c.Address, "email": c.Email, "phone": c.Phone})
	// T50: an invoice made from a delivery challan keeps the challan's saved customer details
	// while the customer's GST registration is the one the invoice's tax is worked out on.
	if action == authz.Create && p.in.ChallanID != nil {
		var snap json.RawMessage
		err := tx.QueryRow(q.ctx, `SELECT customer FROM delivery_challans WHERE id = $1 AND company_id = $2 AND customer_id = $3
			AND customer->>'gstin' = $4 AND customer->>'stateCode' = $5`, *p.in.ChallanID, q.company, c.ID, c.GSTIN, c.StateCode).Scan(&snap)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if len(snap) > 0 {
			p.cust = partysnap.Named(snap)
		}
	}
	if p.pos == "" {
		p.pos = c.StateCode
	}
	if c.GSTIN != "" && p.pos != c.StateCode && p.pos != "96" {
		return invalid(map[string]string{"placeOfSupply": fmt.Sprintf("%s is registered in %s; use that as the place of supply.", c.Name, c.State)})
	}
	p.intra = p.pos == p.branch.StateCode

	// The line of business: the one chosen, a draft's own, or (by the common rule) the branch's
	// only one; checked against the branch's mapping and the user's scope when enforced.
	if p.typeID, err = opscope.ResolveType(q.ctx, tx, q.perms, resInvoice, action, p.branch.ID, p.branch.Name,
		p.in.BusinessTypeID, p.keepType, p.linked); err != nil {
		return err
	}

	p.amounts = make([]tax.Line, len(p.lines))
	for i, l := range p.lines {
		if l.itemID != nil {
			var kind, name string
			var itemActive bool
			var hsn, unit, gst string
			err := tx.QueryRow(q.ctx, `SELECT kind, name, is_active, hsn_code, unit, gst_rate::text, gst_supply FROM items WHERE id = $1`, *l.itemID).
				Scan(&kind, &name, &itemActive, &hsn, &unit, &gst, &p.lines[i].gstSupply)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.description", i): "This item is not in this company's list."})
			}
			if err != nil {
				return err
			}
			if !itemActive && !p.linked {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.description", i): name + " is marked inactive."})
			}
			// HSN, unit and GST come from the item master and cannot be changed on the invoice.
			if l.hsn != "" && l.hsn != hsn {
				if p := tax.HSNKindProblem(kind, l.hsn); p != "" {
					return invalid(map[string]string{fmt.Sprintf("lines.%d.hsn", i): p})
				}
				return invalid(map[string]string{fmt.Sprintf("lines.%d.hsn", i): "HSN comes from the item and cannot be changed."})
			}
			p.lines[i].hsn, p.lines[i].unit = hsn, unit
			gstBps, err := tax.ParseFixed(gst, tax.ScalePct)
			if err != nil {
				return err
			}
			p.lines[i].gstBps = gstBps
			l = p.lines[i]
			if p := tax.HSNKindProblem(kind, l.hsn); p != "" {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.hsn", i): p})
			}
		}
		dispatched := false
		// Duet D2.5: a line that bills a challan line carries that line's manufacturer and pack.
		// A challan line saved without them (an older challan, or one saved before the product
		// needed its manufacturer) is left as it is; the invoice line then takes the approved
		// manufacturer and pack the user chooses, checked by the same rule below.
		if p.in.ChallanID != nil && l.challanLine != nil {
			var cm, cp *uuid.UUID
			err := tx.QueryRow(q.ctx, `SELECT manufacturer_id, packing_size_id FROM delivery_challan_lines WHERE challan_id = $1 AND line_no = $2`,
				*p.in.ChallanID, *l.challanLine).Scan(&cm, &cp)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
			case err != nil:
				return err
			case cm == nil && cp == nil:
				p.lines[i].makerChosen = l.maker != nil
			case l.maker == nil && l.pack == nil:
				p.lines[i].maker, p.lines[i].pack = cm, cp
				l = p.lines[i]
				dispatched = true
			case !sameItem(l.maker, cm) || !sameItem(l.pack, cp):
				return invalid(map[string]string{fmt.Sprintf("lines.%d.manufacturerId", i): "Use the manufacturer and pack of the delivery challan line."})
			default:
				dispatched = true
			}
		}
		// The pair the goods were dispatched with is billed as it went out, even if that
		// manufacturer or pack has since been made inactive; anything else needs an active approval.
		if !dispatched {
			if problem, err := lineMakerProblem(q.ctx, tx, l.itemID, l.maker, l.pack); err != nil {
				return err
			} else if problem != "" {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.manufacturerId", i): problem})
			}
		}
		p.amounts[i] = tax.ComputeLineOn(p.date, l.qty, l.rate, l.disc, l.gstBps, p.intra)
	}
	// T40: the group's dated GST references on the document's tax date.
	tl := make([]taxref.Line, len(p.lines))
	for i, l := range p.lines {
		tl[i] = taxref.Line{HSN: l.hsn, Bps: l.gstBps}
	}
	if bad, err := taxref.CheckLines(q.ctx, tx, q.company, p.date, tl, false); err != nil {
		return err
	} else if bad != nil {
		return invalid(bad)
	}
	if err := p.applyTaxTreatment(); err != nil {
		return err
	}
	if err := billingHold(q, tx, p.branch.ID, p.itemIDs()); err != nil {
		return err
	}
	if CreditBill(p.date, p.due) {
		hold, err := PartyCreditHold(q.ctx, tx, q.company, p.in.CustomerID, p.date, p.totals.Total, uuid.Nil, false)
		if err != nil {
			return err
		}
		if hold != "" {
			return conflict("party_held", hold)
		}
	}
	return nil
}

func documentType(treatment string) string {
	switch treatment {
	case "bill_of_supply", "exempt":
		return "bill_of_supply"
	case "mixed":
		return "invoice_cum_bill_of_supply"
	case "reverse_charge":
		return "tax_invoice_reverse_charge"
	default:
		return "tax_invoice"
	}
}

func lineTotal(a tax.Line, exTax bool) int64 {
	if exTax {
		return a.Taxable
	}
	return a.Total
}

func (p *parsedInvoice) lineTreatment(l parsedLine) string {
	return ClassifyLineTreatment(p.treatment, p.reverse, l.gstBps, l.gstSupply)
}

func (p *parsedInvoice) applyTaxTreatment() error {
	want := strings.TrimSpace(p.in.TaxTreatment)
	if want == "" {
		want = "taxable"
		if p.in.ReverseCharge != nil && *p.in.ReverseCharge {
			want = "reverse_charge"
		}
	} else if p.in.ReverseCharge != nil && *p.in.ReverseCharge != (want == "reverse_charge") {
		return invalid(map[string]string{"reverseCharge": "Reverse charge must match the tax treatment."})
	}
	switch want {
	case "taxable", "exempt", "reverse_charge", "bill_of_supply", "mixed":
	default:
		return invalid(map[string]string{"taxTreatment": "Choose taxable, exempt, reverse charge, bill of supply or mixed."})
	}
	if want == "bill_of_supply" || want == "exempt" {
		for i := range p.amounts {
			p.amounts[i].CGST, p.amounts[i].SGST, p.amounts[i].IGST = 0, 0, 0
			p.amounts[i].Total = p.amounts[i].Taxable
			p.lines[i].gstBps = 0
		}
	}
	p.reverse = want == "reverse_charge"
	p.totals = tax.ComputeTotalsRC(p.amounts, p.reverse || want == "bill_of_supply" || want == "exempt")
	if want == "taxable" {
		taxable, other := false, false
		for _, l := range p.lines {
			if l.gstBps > 0 {
				taxable = true
			} else {
				other = true
			}
		}
		if taxable && other {
			want = "mixed"
		} else if other && !taxable {
			want = "exempt"
		}
	}
	p.treatment = want
	return nil
}

func verb(a authz.Action) string {
	switch a {
	case authz.Create:
		return "create"
	case authz.Edit:
		return "edit"
	case authz.Approve:
		return "approve"
	case authz.Delete:
		return "delete or cancel"
	case authz.Print:
		return "print"
	case authz.Import:
		return "import"
	}
	return "open"
}

func (h *Handler) writeLines(q *req, tx pgx.Tx, id uuid.UUID, p *parsedInvoice) error {
	// The challan first, so the line guard can see which dispatch a line's manufacturer came from.
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET challan_id = $2 WHERE id = $1`, id, p.in.ChallanID); err != nil {
		return err
	}
	for i, l := range p.lines {
		a := p.amounts[i]
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total, tax_treatment)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, $10::numeric, $11::numeric, $12::numeric,
			        $13::numeric, $14::numeric, $15::numeric, $16::numeric, $17)`,
			id, i+1, q.company, l.itemID, l.desc, l.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), l.unit, tax.Money(l.rate),
			tax.FormatFixed(l.disc, tax.ScalePct), tax.Money(a.Taxable), tax.FormatFixed(l.gstBps, tax.ScalePct),
			tax.Money(a.CGST), tax.Money(a.SGST), tax.Money(a.IGST), tax.Money(lineTotal(a, p.reverse || p.treatment == "bill_of_supply")), p.lineTreatment(l)); err != nil {
			return err
		}
		if l.challanLine != nil || l.godown != nil {
			if _, err := tx.Exec(q.ctx, `UPDATE sales_invoice_lines SET challan_line_no = $3, godown_id = $4 WHERE invoice_id = $1 AND line_no = $2`,
				id, i+1, l.challanLine, l.godown); err != nil {
				return err
			}
		}
		// After the challan line is set, so the guard sees which dispatch the pair came from.
		if l.maker != nil || l.pack != nil {
			if _, err := tx.Exec(q.ctx, `UPDATE sales_invoice_lines SET manufacturer_id = $3, packing_size_id = $4 WHERE invoice_id = $1 AND line_no = $2`,
				id, i+1, l.maker, l.pack); err != nil {
				return err
			}
		}
		if l.makerChosen && l.challanLine != nil {
			q.audit(tx, "sales.challan_line_manufacturer_chosen", "sales_invoice", id.String(), map[string]any{
				"challanId": p.in.ChallanID, "challanLineNo": *l.challanLine, "manufacturerId": l.maker, "packId": l.pack})
		}
	}
	return nil
}

func (h *Handler) createInvoice(w http.ResponseWriter, r *http.Request) {
	var in invoiceInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, fields := in.parse()
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This invoice needs a safe request identity. Reload the page and try again.",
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
	status := http.StatusCreated
	err = h.tx(q, resInvoice, authz.Create, func(tx pgx.Tx) error {
		if key != nil { // a repeated submit returns the invoice the first one made
			replay := func() (bool, error) {
				err := tx.QueryRow(q.ctx, `SELECT id FROM sales_invoices WHERE idempotency_key = $1`, *key).Scan(&id)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				var branch, typ uuid.UUID
				if err := tx.QueryRow(q.ctx, `SELECT branch_id, business_type_id FROM sales_invoices WHERE id = $1`, id).Scan(&branch, &typ); err != nil {
					return false, err
				}
				if !q.perms.CanSeeSaved(resInvoice, branch, &typ) {
					return false, forbidden("You cannot read this invoice.")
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
		if err := h.resolve(q, tx, p, authz.Create); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		t := p.totals
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
			       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by,
			       tax_treatment, reverse_charge)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), NULLIF($12, ''), $13::numeric, $14::numeric,
			        $15::numeric, $16::numeric, $17::numeric, $18::numeric, $19, $20, $21, $22)`,
			id, q.company, p.branch.ID, p.typeID, p.date, p.due, p.in.CustomerID, p.cust, p.pos, supply(p.intra),
			p.ref, p.notes, tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total),
			key, q.p.UserID, p.treatment, p.reverse); err != nil {
			return err
		}
		if err := h.writeLines(q, tx, id, p); err != nil {
			return err
		}
		q.audit(tx, "sales.invoice_created", "sales_invoice", id.String(), map[string]any{
			"customer": customerName(p.cust), "total": tax.Money(t.Total), "branch": p.branch.Name})
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		// A simultaneous submit with the same key got there first: answer with its invoice.
		status = http.StatusOK
		err = h.tx(q, resInvoice, authz.Create, func(tx pgx.Tx) error {
			if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			if err := tx.QueryRow(q.ctx, `SELECT id FROM sales_invoices WHERE idempotency_key = $1`, *key).Scan(&id); err != nil {
				return err
			}
			var branch, typ uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT branch_id, business_type_id FROM sales_invoices WHERE id = $1`, id).Scan(&branch, &typ); err != nil {
				return err
			}
			if !q.perms.CanSeeSaved(resInvoice, branch, &typ) {
				return forbidden("You cannot read this invoice.")
			}
			return nil
		})
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id})
}

func supply(intra bool) string {
	if intra {
		return "intra"
	}
	return "inter"
}

func customerName(raw json.RawMessage) string {
	var c struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(raw, &c)
	return c.Name
}

// lockInvoice reads an invoice's state for a change, under the branch limits of the action.
type invoiceState struct {
	status   string
	version  int
	branch   uuid.UUID
	branchNm string
	number   *string
	customer string
	total    string
	date     time.Time
	typeID   uuid.UUID
	linked   bool
}

func lockInvoice(q *req, tx pgx.Tx, id uuid.UUID) (invoiceState, error) {
	var s invoiceState
	err := tx.QueryRow(q.ctx, `
		SELECT i.status, i.version, i.branch_id, b.name, i.invoice_no, i.customer->>'name', i.total::text, i.invoice_date,
		       i.business_type_id, i.order_id IS NOT NULL
		  FROM sales_invoices i JOIN branches b ON b.id = i.branch_id
		 WHERE i.id = $1 AND i.deleted_at IS NULL FOR UPDATE OF i`, id).
		Scan(&s.status, &s.version, &s.branch, &s.branchNm, &s.number, &s.customer, &s.total, &s.date, &s.typeID, &s.linked)
	return s, err
}

func (h *Handler) updateInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	var in invoiceInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, fields := in.parse()
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	q := begin(r)
	var version int
	err := h.tx(q, resInvoice, authz.Edit, func(tx pgx.Tx) error {
		s, err := lockInvoice(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resInvoice, authz.Edit, s.branch) {
			return forbidden("You cannot edit invoices at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "Only drafts can be edited. An approved invoice can be cancelled and issued again.")
		}
		if in.Version != s.version {
			return conflict("stale", "Someone else saved this invoice after you opened it. Reload it to see their changes.")
		}
		// Changing a saved entry needs the right where it is saved, and one made from another
		// document keeps that document's branch.
		if err := opscope.CheckSource(q.perms, resInvoice, s.branch, s.branchNm); err != nil {
			return err
		}
		if err := opscope.LinkedBranch(s.linked, s.branch, p.in.BranchID); err != nil {
			return err
		}
		p.keepType, p.linked = &s.typeID, s.linked
		if err := h.resolve(q, tx, p, authz.Edit); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		t := p.totals
		if _, err := tx.Exec(q.ctx, `
			UPDATE sales_invoices SET branch_id = $2, business_type_id = $3, invoice_date = $4, due_date = $5, customer_id = $6,
			       customer = $7, place_of_supply = $8, supply_type = $9, reference = NULLIF($10, ''), notes = NULLIF($11, ''),
			       subtotal = $12::numeric, cgst = $13::numeric, sgst = $14::numeric, igst = $15::numeric,
			       round_off = $16::numeric, total = $17::numeric, version = version + 1, updated_by = $18, updated_at = now(),
			       tax_treatment = $19, reverse_charge = $20
			 WHERE id = $1`,
			id, p.branch.ID, p.typeID, p.date, p.due, p.in.CustomerID, p.cust, p.pos, supply(p.intra), p.ref, p.notes,
			tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total), q.p.UserID,
			p.treatment, p.reverse); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM sales_invoice_lines WHERE invoice_id = $1`, id); err != nil {
			return err
		}
		if err := h.writeLines(q, tx, id, p); err != nil {
			return err
		}
		version = s.version + 1
		q.audit(tx, "sales.invoice_updated", "sales_invoice", id.String(), map[string]any{
			"customer": customerName(p.cust), "total": tax.Money(t.Total)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
}

func (h *Handler) approveInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	var in struct {
		Version               int    `json:"version"`
		OverrideNegativeStock bool   `json:"overrideNegativeStock"`
		NegativeStockReason   string `json:"negativeStockReason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var number string
	err := h.tx(q, resInvoice, authz.Approve, func(tx pgx.Tx) error {
		s, err := lockInvoice(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resInvoice, authz.Approve, s.branch) {
			return forbidden("You cannot approve invoices at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "This invoice is already approved.")
		}
		var partyActive bool
		var partyName string
		if err := tx.QueryRow(q.ctx, `SELECT c.is_active, c.name FROM sales_invoices i JOIN customers c ON c.id = i.customer_id WHERE i.id = $1`, id).Scan(&partyActive, &partyName); err != nil {
			return err
		}
		if !partyActive {
			return conflict("party_inactive", partyName+" is marked inactive. Make the customer active again before approving.")
		}
		if !s.linked {
			var inactive []string
			rows, err := tx.Query(q.ctx, `
				SELECT DISTINCT i.name FROM sales_invoice_lines l JOIN items i ON i.id = l.item_id
				 WHERE l.invoice_id = $1 AND NOT i.is_active ORDER BY 1`, id)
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
		// DUET-FIX 14: a billing switch turned off since the draft was saved holds the approval.
		var items []uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(array_agg(item_id) FILTER (WHERE item_id IS NOT NULL), '{}') FROM sales_invoice_lines WHERE invoice_id = $1`, id).Scan(&items); err != nil {
			return err
		}
		if err := billingHold(q, tx, s.branch, items); err != nil {
			return err
		}
		var customer uuid.UUID
		var due time.Time
		var totalPaise int64
		if err := tx.QueryRow(q.ctx, `SELECT customer_id, due_date, (total * 100)::bigint FROM sales_invoices WHERE id = $1`, id).Scan(&customer, &due, &totalPaise); err != nil {
			return err
		}
		if CreditBill(s.date, due) {
			hold, err := PartyCreditHold(q.ctx, tx, q.company, customer, s.date, totalPaise, id, true)
			if err != nil {
				return err
			}
			if hold != "" {
				return conflict("party_held", hold)
			}
		}
		if hold, err := stock.LooseSaleHold(q.ctx, tx, q.company, s.branch, id); err != nil {
			return err
		} else if hold != "" {
			return conflict("loose_sale_off", hold)
		}
		// The mapping or the user's access may have changed since the draft was saved.
		if err := opscope.Check(q.ctx, tx, q.perms, resInvoice, authz.Approve, s.branch, s.branchNm, s.typeID); err != nil {
			return err
		}
		if err := opscope.CheckLimit(q.perms, resInvoice, s.branch, s.typeID, s.total); err != nil {
			return err
		}
		if problem, err := taxref.SavedProblem(q.ctx, tx, q.company, s.date, false,
			`SELECT COALESCE(hsn_code, ''), gst_rate::text FROM sales_invoice_lines WHERE invoice_id = $1 ORDER BY line_no`, id); err != nil {
			return err
		} else if problem != "" {
			return conflict("tax_reference", problem)
		}
		if s.date.After(tax.Today()) {
			return conflict("future_date", "An invoice dated in the future cannot be approved yet. Change its date or approve it on that day.")
		}
		need, err := stock.InvoiceNeed(q.ctx, tx, id)
		if err != nil {
			return err
		}
		overrode, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: s.branch, BranchName: s.branchNm, TypeID: &s.typeID, On: s.date,
			Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, s.branch),
			Reason: in.NegativeStockReason,
		}, need)
		if err != nil {
			return issueErr(err)
		}
		var startMonth int
		var branchCode string
		if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
			WHERE c.id = $1 AND b.id = $2`, q.company, s.branch).Scan(&startMonth, &branchCode); err != nil {
			return err
		}
		fy := tax.FiscalYear(s.date, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, s.branch, resInvoice, fy); err != nil {
			return err
		}
		var n int
		// The row lock makes concurrent approvals wait, so numbers have no gaps or repeats.
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, s.branch, resInvoice, fy).Scan(&n); err != nil {
			return err
		}
		number, err = codes.IssueNumber(branchCode, "SI", fy, n, s.date, fmt.Sprintf("%s/%s/%04d", branchCode, fy, n))
		if err != nil {
			return conflict("number_refused", err.Error())
		}
		if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = $2, posted_by = $3, posted_at = now(),
			version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		// The goods leave the branch's stock in the same transaction as the approval.
		if err := checkChallanBill(q, tx, id, s.branch, in.OverrideNegativeStock, q.perms.CanAt(stock.NegativeStock, authz.Approve, s.branch), in.NegativeStockReason); err != nil {
			return err
		}
		if line, problem, err := firstSalesLineProblem(q.ctx, tx, id); err != nil {
			return err
		} else if problem != "" {
			return conflict("line_manufacturer", fmt.Sprintf("Line %d: %s", line, problem))
		}
		open, err := stock.BelowZeroOpen(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: s.branch, BranchName: s.branchNm, TypeID: &s.typeID, On: s.date,
			Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, s.branch),
			Reason: in.NegativeStockReason,
		}, items)
		if err != nil {
			return err
		}
		if !open {
			if err := checkInvoiceMakers(q, tx, id, s.branch, s.date); err != nil {
				return err
			}
		}
		if err := allocateChallanCost(q, tx, id); err != nil {
			return err
		}
		if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		if err := stock.PlaceInvoiceMoves(q.ctx, tx, id); err != nil {
			return err
		}
		// And the books: receivable, sales, output GST and the cost of the goods.
		if err := ledger.SalesInvoice(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		details := map[string]any{"number": number, "customer": s.customer, "total": s.total}
		if overrode {
			details["negativeStockOverride"] = true
			details["negativeStockReason"] = strings.TrimSpace(in.NegativeStockReason)
		}
		q.audit(tx, "sales.invoice_approved", "sales_invoice", id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
}

func (h *Handler) cancelInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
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
	err := h.tx(q, resInvoice, authz.Delete, func(tx pgx.Tx) error {
		s, err := lockInvoice(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resInvoice, authz.Delete, s.branch) {
			return forbidden("You cannot cancel invoices at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return conflict("not_posted", "Only approved invoices can be cancelled. A draft can be deleted.")
		}
		if msg, err := modguard.CheckCancel(q.ctx, tx, modguard.SalesInvoice, id); err != nil {
			return err
		} else if msg != "" {
			return conflict("module_owned", msg)
		}
		if irn, err := einvoice.Active(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
			return err
		} else if irn != "" {
			return conflict("einvoice_active", "This invoice has an e-invoice on the GST portal. Cancel the e-invoice first, within 24 hours of generating it; after that, issue a credit note instead.")
		}
		if ewb, err := einvoice.ActiveEWB(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
			return err
		} else if ewb != "" {
			return conflict("ewaybill_active", "This invoice has e-way bill "+ewb+" on the portal. Cancel the e-way bill first, within 24 hours of making it.")
		}
		if paid, err := ledger.Settled(q.ctx, tx, id); err != nil {
			return err
		} else if len(paid) > 0 {
			return conflict("has_payments", "Receipts settle part of this invoice ("+strings.Join(paid, ", ")+
				"). Cancel them, or allocate them elsewhere, before cancelling the invoice.")
		}
		if notes, err := ledger.Notes(q.ctx, tx, id); err != nil {
			return err
		} else if len(notes) > 0 {
			return conflict("has_notes", "Approved notes reduce this invoice ("+strings.Join(notes, ", ")+"). Cancel them before cancelling the invoice.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
			cancel_reason = $3, version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, true); err != nil { // the goods come back
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, ledger.SourceSales, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		q.audit(tx, "sales.invoice_cancelled", "sales_invoice", id.String(), map[string]any{
			"number": *s.number, "customer": s.customer, "total": s.total, "reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deleteInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	q := begin(r)
	err := h.tx(q, resInvoice, authz.Delete, func(tx pgx.Tx) error {
		s, err := lockInvoice(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resInvoice, authz.Delete, s.branch) {
			return forbidden("You cannot delete invoices at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "A numbered invoice cannot be deleted. Cancel it instead.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
			id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "sales.invoice_deleted", "sales_invoice", id.String(), map[string]any{"customer": s.customer, "total": s.total})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Reading ----

type lineView struct {
	ItemID      *uuid.UUID `json:"itemId"`
	Description string     `json:"description"`
	HSN         string     `json:"hsn"`
	Quantity    string     `json:"quantity"`
	Unit        string     `json:"unit"`
	AltUnit     string     `json:"altUnit"`
	AltFactor   string     `json:"altFactor"`
	Rate        string     `json:"rate"`
	DiscountPct string     `json:"discountPct"`
	Taxable     string     `json:"taxable"`
	GSTRate     string     `json:"gstRate"`
	CGST        string     `json:"cgst"`
	SGST        string     `json:"sgst"`
	IGST        string     `json:"igst"`
	Total       string     `json:"total"`
	// Duet D2.5 and D2.4: kept on reopen, so an edit saves the challan line, godown, manufacturer and pack again.
	ChallanLineNo  *int       `json:"challanLineNo"`
	GodownID       *uuid.UUID `json:"godownId"`
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
}

type ref struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}

type invoiceView struct {
	ID             uuid.UUID           `json:"id"`
	Number         *string             `json:"number"`
	Status         string              `json:"status"`
	Branch         ref                 `json:"branch"`
	BusinessType   ref                 `json:"businessType"`
	Linked         bool                `json:"linked"` // made from an order: keeps the order's type of business
	CustomerID     uuid.UUID           `json:"customerId"`
	Customer       json.RawMessage     `json:"customer"`
	InvoiceDate    string              `json:"invoiceDate"`
	DueDate        string              `json:"dueDate"`
	PlaceOfSupply  string              `json:"placeOfSupply"`
	PlaceName      string              `json:"placeOfSupplyName"`
	SupplyType     string              `json:"supplyType"`
	Reference      string              `json:"reference"`
	Notes          string              `json:"notes"`
	ChallanID      *uuid.UUID          `json:"challanId"` // Duet D2.5: kept on reopen so an edit keeps the link
	Lines          []lineView          `json:"lines"`
	Subtotal       string              `json:"subtotal"`
	CGST           string              `json:"cgst"`
	SGST           string              `json:"sgst"`
	IGST           string              `json:"igst"`
	RoundOff       string              `json:"roundOff"`
	Total          string              `json:"total"`
	TaxTreatment   string              `json:"taxTreatment"`
	DocumentType   string              `json:"documentType"`
	ReverseCharge  bool                `json:"reverseCharge"`
	AmountPaid     string              `json:"amountPaid"`
	AmountCredited string              `json:"amountCredited"`
	Balance        string              `json:"balance"`
	PaymentStatus  string              `json:"paymentStatus"` // unpaid | partly_paid | paid, once approved
	Payments       []ledger.Settlement `json:"payments"`
	PrintCount     int                 `json:"printCount"`
	Version        int                 `json:"version"`
	CreatedBy      string              `json:"createdBy"`
	CreatedAt      time.Time           `json:"createdAt"`
	UpdatedBy      *string             `json:"updatedBy"`
	UpdatedAt      *time.Time          `json:"updatedAt"`
	PostedBy       *string             `json:"postedBy"`
	PostedAt       *time.Time          `json:"postedAt"`
	CancelledBy    *string             `json:"cancelledBy"`
	CancelledAt    *time.Time          `json:"cancelledAt"`
	CancelReason   *string             `json:"cancelReason"`
	Emails         []emailRow          `json:"emails"`
	Can            map[string]bool     `json:"can"`
}

func (h *Handler) loadInvoice(q *req, tx pgx.Tx, id uuid.UUID) (*invoiceView, error) {
	v := &invoiceView{}
	var total, paid int64
	err := tx.QueryRow(q.ctx, `
		SELECT i.id, i.invoice_no, i.status, b.id, b.code, b.name, t.id, t.name, i.order_id IS NOT NULL, i.customer_id, i.customer,
		       to_char(i.invoice_date, 'YYYY-MM-DD'), to_char(i.due_date, 'YYYY-MM-DD'), i.place_of_supply, i.supply_type,
		       COALESCE(i.reference, ''), COALESCE(i.notes, ''), i.subtotal::text, i.cgst::text, i.sgst::text, i.igst::text,
		       i.round_off::text, i.total::text, i.amount_paid::text, i.amount_credited::text, (i.total * 100)::bigint, ((i.amount_paid + i.amount_credited) * 100)::bigint,
		       i.print_count, i.version, cu.full_name, i.created_at, uu.full_name, i.updated_at,
		       pu.full_name, i.posted_at, xu.full_name, i.cancelled_at, i.cancel_reason, i.challan_id,
		       i.tax_treatment, i.reverse_charge
		  FROM sales_invoices i
		  JOIN branches b        ON b.id = i.branch_id
		  JOIN business_types t  ON t.id = i.business_type_id
		  JOIN users cu          ON cu.id = i.created_by
		  LEFT JOIN users uu     ON uu.id = i.updated_by
		  LEFT JOIN users pu     ON pu.id = i.posted_by
		  LEFT JOIN users xu     ON xu.id = i.cancelled_by
		 WHERE i.id = $1 AND i.deleted_at IS NULL`, id).
		Scan(&v.ID, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &v.BusinessType.ID, &v.BusinessType.Name, &v.Linked,
			&v.CustomerID, &v.Customer, &v.InvoiceDate, &v.DueDate, &v.PlaceOfSupply, &v.SupplyType, &v.Reference, &v.Notes,
			&v.Subtotal, &v.CGST, &v.SGST, &v.IGST, &v.RoundOff, &v.Total, &v.AmountPaid, &v.AmountCredited, &total, &paid, &v.PrintCount, &v.Version,
			&v.CreatedBy, &v.CreatedAt, &v.UpdatedBy, &v.UpdatedAt, &v.PostedBy, &v.PostedAt, &v.CancelledBy, &v.CancelledAt, &v.CancelReason, &v.ChallanID,
			&v.TaxTreatment, &v.ReverseCharge)
	if err != nil {
		return nil, err
	}
	v.Customer = partysnap.View(v.Customer, q.perms.Can(partysnap.Resource, authz.View))
	v.PlaceName = tax.StateName(v.PlaceOfSupply)
	v.DocumentType = documentType(v.TaxTreatment)
	v.Balance, v.PaymentStatus = tax.Money(max(total-paid, 0)), ledger.PaymentStatus(v.Status, total, paid)
	v.Payments = []ledger.Settlement{}
	if v.Status != "draft" && q.perms.CanAt(resPayment, authz.Read, v.Branch.ID) {
		if v.Payments, err = ledger.Settlements(q.ctx, tx, id); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(q.ctx, `
		SELECT l.item_id, l.description, l.hsn_code, l.quantity::text, l.unit, COALESCE(i.alt_unit, ''), COALESCE(trim_scale(i.alt_factor)::text, ''),
		       l.rate::text, l.discount_pct::text, l.taxable::text,
		       l.gst_rate::text, l.cgst::text, l.sgst::text, l.igst::text, l.total::text, l.challan_line_no, l.godown_id,
		       l.manufacturer_id, l.packing_size_id
		  FROM sales_invoice_lines l LEFT JOIN items i ON i.id = l.item_id
		 WHERE l.invoice_id = $1 ORDER BY l.line_no`, id)
	if err != nil {
		return nil, err
	}
	v.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (lineView, error) {
		var l lineView
		err := row.Scan(&l.ItemID, &l.Description, &l.HSN, &l.Quantity, &l.Unit, &l.AltUnit, &l.AltFactor, &l.Rate, &l.DiscountPct, &l.Taxable,
			&l.GSTRate, &l.CGST, &l.SGST, &l.IGST, &l.Total, &l.ChallanLineNo, &l.GodownID, &l.ManufacturerID, &l.PackID)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	at := func(a authz.Action) bool { return q.perms.CanAt(resInvoice, a, v.Branch.ID) }
	v.Emails = []emailRow{}
	if v.Status != "draft" && at(authz.Print) {
		if v.Emails, err = loadEmails(q, tx, id); err != nil {
			return nil, err
		}
	}
	draft, posted := v.Status == "draft", v.Status == "posted"
	// Edit, approve and a credit note follow the server's own decision for this invoice's branch
	// and type (docs/OPERATIONAL_VIEWS.md, section 5). Off, each is the ordinary right, as before.
	e := opscope.ForEntry(q.ctx, tx, q.perms, v.Branch.ID, v.BusinessType.ID)
	v.Can = map[string]bool{
		"edit": draft && e.Edit(resInvoice, v.Linked), "delete": draft && at(authz.Delete),
		"approve": draft && e.Eligible(resInvoice, authz.Approve),
		"cancel":  posted && at(authz.Delete), "print": at(authz.Print), "email": posted && at(authz.Print),
		"note":    posted && e.Eligible("sales.credit_note", authz.Create),
		"receive": posted && paid < total && q.perms.CanAt(resPayment, authz.Create, v.Branch.ID),
	}
	if e.Err != nil {
		return nil, e.Err
	}
	return v, nil
}

func (h *Handler) getInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	q := begin(r)
	var v *invoiceView
	err := h.tx(q, resInvoice, authz.Read, func(tx pgx.Tx) (err error) {
		v, err = h.loadInvoice(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// printInvoice returns what the printed copy shows.
func (h *Handler) printInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	q := begin(r)
	var d *printData
	err := h.tx(q, resInvoice, authz.Print, func(tx pgx.Tx) (err error) {
		d, err = h.loadPrint(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, d)
}

// recordPrint counts a printed copy of an approved invoice, just before the browser prints it.
func (h *Handler) recordPrint(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	q := begin(r)
	var copyNo int
	err := h.tx(q, resInvoice, authz.Print, func(tx pgx.Tx) error {
		s, err := lockInvoice(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resInvoice, authz.Print, s.branch) {
			return forbidden("You cannot print invoices at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return nil // drafts and cancelled invoices print marked as such, uncounted
		}
		if err := tx.QueryRow(q.ctx, `UPDATE sales_invoices SET print_count = print_count + 1 WHERE id = $1 RETURNING print_count`,
			id).Scan(&copyNo); err != nil {
			return err
		}
		q.audit(tx, "sales.invoice_printed", "sales_invoice", id.String(), map[string]any{"number": *s.number, "copy": copyNo})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": copyNo})
}

// ---- Lists ----

type listFilter struct {
	status, search, from, to string
	branch                   *uuid.UUID
}

func readFilter(r *http.Request, q *req) (listFilter, map[string]string) {
	v := r.URL.Query()
	f := listFilter{status: v.Get("status"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to")}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled":
	default:
		bad["status"] = "Unknown status."
	}
	for k, d := range map[string]string{"from": f.from, "to": f.to} {
		if d != "" {
			if _, err := time.Parse(dateLayout, d); err != nil {
				bad[k] = "Use a date like 2026-04-01."
			}
		}
	}
	if httpx.CharCount(f.search) > 80 {
		f.search = httpx.ClipChars(f.search, 80)
	}
	var branchMsg string
	f.branch, branchMsg = listbranch.Parse(r, q.scope.Branch)
	if branchMsg != "" {
		bad["branch"] = branchMsg
	}
	return f, bad
}

// where builds the filter; $1..$5 are search, from, to, branch, status.
const listWhere = `i.deleted_at IS NULL
	AND ($1 = '' OR search_match($1, i.invoice_no, i.customer->>'name', coalesce(i.customer->>'gstin', ''), i.reference)
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = i.company_id AND r.new_no = i.invoice_no AND search_match($1, r.old_no, '')))
	AND ($2 = '' OR i.invoice_date >= $2::date)
	AND ($3 = '' OR i.invoice_date <= $3::date)
	AND ($4::uuid IS NULL OR i.branch_id = $4)`

func (f listFilter) args() []any { return []any{f.search, f.from, f.to, f.branch} }

type invoiceRow struct {
	ID            uuid.UUID `json:"id"`
	Number        *string   `json:"number"`
	Status        string    `json:"status"`
	InvoiceDate   string    `json:"invoiceDate"`
	DueDate       string    `json:"dueDate"`
	Customer      string    `json:"customer"`
	GSTIN         string    `json:"gstin"`
	Branch        ref       `json:"branch"`
	Subtotal      string    `json:"subtotal"`
	Tax           string    `json:"tax"`
	Total         string    `json:"total"`
	CreatedBy     string    `json:"createdBy"`
	Balance       string    `json:"balance"`
	PaymentStatus string    `json:"paymentStatus"`
	// DUET-FIX 11: quantity per unit, and who last changed it (nil when never changed).
	Quantity  []listcols.UnitQty `json:"quantity"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedBy *string            `json:"updatedBy"`
	UpdatedAt *time.Time         `json:"updatedAt"`
}

var sorts = map[string]string{
	"date": "i.invoice_date, i.created_at", "-date": "i.invoice_date DESC, i.created_at DESC",
	"number": "i.invoice_no NULLS LAST", "-number": "i.invoice_no DESC NULLS LAST",
	"customer": "i.customer->>'name', i.invoice_date DESC", "-customer": "i.customer->>'name' DESC, i.invoice_date DESC",
	"total": "i.total, i.invoice_date DESC", "-total": "i.total DESC, i.invoice_date DESC",
}

func (h *Handler) listInvoices(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	order, ok := sorts[r.URL.Query().Get("sort")]
	if !ok {
		order = sorts["-date"]
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []invoiceRow
	counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0}
	var postedValue, outstanding string
	var total int
	err := h.tx(q, resInvoice, authz.View, func(tx pgx.Tx) error {
		if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT i.status, count(*) FROM sales_invoices i WHERE `+listWhere+` GROUP BY i.status`, f.args()...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s string
			var n int
			if err := rows.Scan(&s, &n); err != nil {
				rows.Close()
				return err
			}
			counts[s] = n
			counts["all"] += n
		}
		rows.Close()
		total = counts["all"]
		if f.status != "" {
			total = counts[f.status]
		}
		args := append(f.args(), f.status)
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(i.total), 0)::numeric(18,2)::text, COALESCE(sum(GREATEST(i.total - i.amount_paid - i.amount_credited, 0)), 0)::numeric(18,2)::text
			FROM sales_invoices i WHERE `+listWhere+` AND i.status = 'posted' AND ($5 = '' OR $5 = 'posted')`, args...).Scan(&postedValue, &outstanding); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `
			SELECT i.id, i.invoice_no, i.status, to_char(i.invoice_date, 'YYYY-MM-DD'), to_char(i.due_date, 'YYYY-MM-DD'),
			       i.customer->>'name', COALESCE(i.customer->>'gstin', ''), b.id, b.code, b.name,
			       i.subtotal::text, (i.cgst + i.sgst + i.igst)::text, i.total::text, u.full_name,
			       GREATEST(i.total - i.amount_paid - i.amount_credited, 0)::text, (i.total * 100)::bigint, ((i.amount_paid + i.amount_credited) * 100)::bigint,
			       i.created_at, uu.full_name, i.updated_at, `+listcols.QtyByUnit("sales_invoice_lines l", "invoice_id", "i", "l.quantity", "l.unit")+`
			  FROM sales_invoices i JOIN branches b ON b.id = i.branch_id JOIN users u ON u.id = i.created_by LEFT JOIN users uu ON uu.id = i.updated_by
			 WHERE `+listWhere+` AND ($5 = '' OR i.status = $5)
			 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), args...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (invoiceRow, error) {
			var x invoiceRow
			var total, paid int64
			err := row.Scan(&x.ID, &x.Number, &x.Status, &x.InvoiceDate, &x.DueDate, &x.Customer, &x.GSTIN,
				&x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &x.Subtotal, &x.Tax, &x.Total, &x.CreatedBy, &x.Balance, &total, &paid,
				&x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt, &x.Quantity)
			x.PaymentStatus = ledger.PaymentStatus(x.Status, total, paid)
			return x, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "postedValue": postedValue, "outstanding": outstanding,
		"can": map[string]bool{
			"create":   opscope.Offered(q.scope, resInvoice, authz.Create),
			"download": anywhere(q.scope, resInvoice, authz.Download),
			"import":   opscope.Offered(q.scope, resInvoice, authz.Import, authz.Create),
		},
	})
}

// ---- Form support ----

func (h *Handler) invoiceOptions(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	type branchOpt struct {
		ID        uuid.UUID `json:"id"`
		Code      string    `json:"code"`
		Name      string    `json:"name"`
		StateCode string    `json:"stateCode"`
		CanCreate bool      `json:"canCreate"`
		CanEdit   bool      `json:"canEdit"`
		// Types are the lines of business mapped to the branch. When the operational scope
		// rule is enforced, only these can be chosen, and canCreate/canEdit count only grants
		// whose place is stated.
		Types []uuid.UUID `json:"types"`
	}
	enforced := opscope.Enforced()
	ids := make([]uuid.UUID, 0, len(q.perms.Company.Branches))
	for _, b := range q.perms.Company.Branches {
		ids = append(ids, b.ID)
	}
	rows, err := h.pool.Query(q.ctx, `
		SELECT b.id, b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, '')
		  FROM branches b JOIN companies c ON c.id = b.company_id
		 WHERE b.id = ANY($1) AND b.is_active ORDER BY (b.kind = 'head_office') DESC, b.name`, ids)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	branches := []branchOpt{}
	for rows.Next() {
		var b branchOpt
		var state, branchGSTIN, companyGSTIN string
		if err := rows.Scan(&b.ID, &b.Code, &b.Name, &state, &branchGSTIN, &companyGSTIN); err != nil {
			rows.Close()
			httpx.Internal(w, r, err)
			return
		}
		b.StateCode = tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
		b.CanCreate = q.perms.CanAt(resInvoice, authz.Create, b.ID)
		b.CanEdit = q.perms.CanAt(resInvoice, authz.Edit, b.ID)
		b.Types = opscope.BranchMapping(q.perms, b.ID)
		if enforced {
			b.CanCreate = b.CanCreate && q.perms.CanScoped(resInvoice, authz.Create, b.ID)
			b.CanEdit = b.CanEdit && q.perms.CanScoped(resInvoice, authz.Edit, b.ID)
		}
		if b.CanCreate || b.CanEdit {
			branches = append(branches, b)
		}
	}
	rows.Close()
	taxRules, err := taxref.GSTOptions(q.ctx, h.pool, q.p.UserID, q.company)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	rates := tax.Rates()
	httpx.JSON(w, http.StatusOK, map[string]any{
		"branches": branches, "businessTypes": opscope.Types(q.perms), "enforced": enforced, "states": tax.States, "gstRates": rates, "taxRules": taxRules,
		"today": tax.Today().Format(dateLayout),
	})
}

type itemRow struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	HSN       string    `json:"hsn"`
	Unit      string    `json:"unit"`
	AltUnit   string    `json:"altUnit"`
	AltFactor string    `json:"altFactor"`
	Rate      string    `json:"rate"`
	GSTRate   string    `json:"gstRate"`
	Kind      string    `json:"kind"`
}

func (h *Handler) lookupItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	var list []itemRow
	err := h.tx(q, resInvoice, anyOf(q, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT id, code, name, hsn_code, unit, COALESCE(alt_unit, ''), COALESCE(trim_scale(alt_factor)::text, ''), sale_price::text, gst_rate::text, kind FROM items
			 WHERE is_active AND ($1 = '' OR search_match($1, code, name, hsn_code))
			 ORDER BY name LIMIT 20`, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[itemRow])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

type vehicleRow struct {
	ID        string `json:"id"`
	VehicleNo string `json:"vehicleNo"`
}

func (h *Handler) lookupVehicles(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	var list []vehicleRow
	err := h.tx(q, resInvoice, anyOf(q, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT vehicle_no, vehicle_no FROM (
				SELECT DISTINCT vehicle_no FROM ewaybills WHERE coalesce(vehicle_no, '') <> ''
				UNION
				SELECT DISTINCT vehicle_no FROM goods_receipts WHERE deleted_at IS NULL AND coalesce(vehicle_no, '') <> ''
			) v
			 WHERE $1 = '' OR search_match($1, vehicle_no, vehicle_no, vehicle_no)
			 ORDER BY vehicle_no LIMIT 20`, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[vehicleRow])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []vehicleRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

// billingHold refuses a bill while billing is held (DUET-FIX 14): the company or the branch has All
// Billing turned off, or a product on the bill has Stop Billing on. Approved bills are untouched.
func billingHold(q *req, tx pgx.Tx, branch uuid.UUID, items []uuid.UUID) error {
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, $3)`, q.company, branch, items).Scan(&hold); err != nil {
		return err
	}
	if hold != nil {
		return conflict("billing_held", *hold)
	}
	return nil
}

// itemIDs are the company items on the parsed invoice's lines.
func (p *parsedInvoice) itemIDs() []uuid.UUID {
	out := []uuid.UUID{}
	for _, l := range p.lines {
		if l.itemID != nil {
			out = append(out, *l.itemID)
		}
	}
	return out
}
