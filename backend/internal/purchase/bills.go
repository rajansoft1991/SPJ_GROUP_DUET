package purchase

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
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
	"spjerp/internal/modguard"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// A purchase bill records an invoice a supplier sent us. It is a draft until approved; approval
// gives it the next number of the branch's purchase series for the financial year and locks it.
// A numbered bill can only be cancelled, with a reason. Each supplier invoice can be booked once:
// a second live bill for the same supplier, invoice number and financial year is refused.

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
	// On a bill made from a goods receipt: the receipt line this line bills. Kept as the form sends
	// it back; such a line moves no stock again.
	ReceiptLineNo *int `json:"receiptLineNo,omitempty"`
	// Duet D2.4: the approved manufacturer and pack (a packing size) picked for the line.
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
}

type billInput struct {
	BranchID            uuid.UUID   `json:"branchId"`
	BusinessTypeID      *uuid.UUID  `json:"businessTypeId"`
	SupplierID          uuid.UUID   `json:"supplierId"`
	SupplierInvoiceNo   string      `json:"supplierInvoiceNo"`
	SupplierInvoiceDate string      `json:"supplierInvoiceDate"`
	BillDate            string      `json:"billDate"`
	DueDate             string      `json:"dueDate"`
	PlaceOfSupply       string      `json:"placeOfSupply"`
	ReverseCharge       bool        `json:"reverseCharge"`
	Reference           string      `json:"reference"`
	Notes               string      `json:"notes"`
	SupplierIRN         string      `json:"supplierIrn"`
	SupplierIRNDate     string      `json:"supplierIrnDate"`
	SupplierEWBNo       string      `json:"supplierEwbNo"`
	SupplierEWBDate     string      `json:"supplierEwbDate"`
	Lines               []lineInput `json:"lines"`
	Version             int         `json:"version"`
}

type parsedLine struct {
	itemID                  *uuid.UUID
	desc, hsn, unit         string
	qty, rate, disc, gstBps int64
	receiptLine             *int
	maker, pack             *uuid.UUID
}

type parsedBill struct {
	in        billInput
	invNo     string
	invDate   time.Time
	billDate  time.Time
	due       time.Time
	lines     []parsedLine
	pos       string
	ref       string
	notes     string
	typeID    uuid.UUID
	keepType  *uuid.UUID // a draft's stored type: an edit that names none keeps it
	linked    bool       // made from an order or a goods receipt: keeps the source's type
	intra     bool
	branch    branchRow
	supplier  json.RawMessage
	supName   string
	invFY     string
	amounts   []tax.Line
	totals    tax.Totals
	supplierS string     // the supplier's state code
	receipt   *uuid.UUID // the goods receipt the bill was made from
	irn       string
	irnDate   *time.Time
	ewbNo     string
	ewbDate   *time.Time
}

// GST invoice numbers are at most 16 characters: letters, digits, / and -.
var invoiceNoPattern = regexp.MustCompile(`^[A-Z0-9/-]{1,16}$`)
var supplierIRNPattern = regexp.MustCompile(`^[0-9A-F]{64}$`)
var supplierEWBPattern = regexp.MustCompile(`^[0-9]{12}$`)

// parse checks what can be checked without the database.
func (in *billInput) parse() (*parsedBill, map[string]string) {
	p := &parsedBill{in: *in}
	f := map[string]string{}
	today := tax.Today()
	var err error
	if in.BranchID == uuid.Nil {
		f["branchId"] = "Choose the branch that received the goods or service."
	}
	if in.SupplierID == uuid.Nil {
		f["supplierId"] = "Choose a supplier."
	}
	p.invNo = strings.ToUpper(strings.Join(strings.Fields(in.SupplierInvoiceNo), ""))
	if p.invNo == "" {
		f["supplierInvoiceNo"] = "Enter the number printed on the supplier's invoice."
	} else if !invoiceNoPattern.MatchString(p.invNo) {
		f["supplierInvoiceNo"] = "Use up to 16 letters, digits, / or -, as on the supplier's invoice."
	}
	if p.invDate, err = time.Parse(tax.DateLayout, in.SupplierInvoiceDate); err != nil {
		f["supplierInvoiceDate"] = "Enter the date of the supplier's invoice."
	} else if p.invDate.After(today) {
		f["supplierInvoiceDate"] = "A supplier's invoice cannot be dated in the future."
	} else if tax.BeforeBooksStart(p.invDate) {
		f["supplierInvoiceDate"] = "Use a date on or after 1 January 2008."
	}
	if p.billDate, err = time.Parse(tax.DateLayout, in.BillDate); err != nil {
		f["billDate"] = "Enter the date to book the bill on."
	} else if p.billDate.After(today) {
		f["billDate"] = "A bill cannot be booked on a future date."
	} else if tax.BeforeBooksStart(p.billDate) {
		f["billDate"] = "Use a date on or after 1 January 2008."
	} else if f["supplierInvoiceDate"] == "" && p.billDate.Before(p.invDate) {
		f["billDate"] = "A bill cannot be booked before the date of the supplier's invoice."
	}
	if p.due, err = time.Parse(tax.DateLayout, in.DueDate); err != nil {
		f["dueDate"] = "Enter the due date."
	} else if f["supplierInvoiceDate"] == "" && p.due.Before(p.invDate) {
		f["dueDate"] = "The due date cannot be before the supplier's invoice date."
	}
	p.pos = strings.TrimSpace(in.PlaceOfSupply)
	if p.pos != "" && (tax.StateName(p.pos) == "" || p.pos == tax.Abroad) {
		f["placeOfSupply"] = "Choose the state where the goods or service are received."
	}
	p.ref, p.notes = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Notes)
	if httpx.CharCount(p.ref) > 40 {
		f["reference"] = "Keep it under 40 characters."
	}
	if httpx.CharCount(p.notes) > 1000 {
		f["notes"] = "Keep it under 1,000 characters."
	}
	in.applyEvidence(p, f, today)
	if len(in.Lines) == 0 {
		f["lines"] = "Add at least one line."
	}
	if len(in.Lines) > 200 {
		f["lines"] = "A bill can have up to 200 lines."
	}
	for i, l := range in.Lines {
		key := fmt.Sprintf("lines.%d.", i)
		pl := parsedLine{itemID: l.ItemID, desc: strings.TrimSpace(l.Description), hsn: strings.TrimSpace(l.HSN),
			unit: strings.ToUpper(strings.TrimSpace(l.Unit)), receiptLine: l.ReceiptLineNo,
			maker: l.ManufacturerID, pack: l.PackID}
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

type evidenceKeys struct {
	irn, irnDate, ewb, ewbDate bool
}

func readEvidenceKeys(raw []byte) evidenceKeys {
	var keys map[string]json.RawMessage
	_ = json.Unmarshal(raw, &keys)
	_, irn := keys["supplierIrn"]
	_, irnDate := keys["supplierIrnDate"]
	_, ewb := keys["supplierEwbNo"]
	_, ewbDate := keys["supplierEwbDate"]
	return evidenceKeys{irn: irn, irnDate: irnDate, ewb: ewb, ewbDate: ewbDate}
}

// keepOmittedEvidence leaves a saved supplier IRN or e-way bill in place when an older
// request format does not send that field. An explicit empty value still clears it.
func dropOmittedEvidenceErrors(fields map[string]string, keys evidenceKeys) {
	if !keys.irn {
		delete(fields, "supplierIrn")
	}
	if !keys.irnDate {
		delete(fields, "supplierIrnDate")
	}
	if !keys.ewb {
		delete(fields, "supplierEwbNo")
	}
	if !keys.ewbDate {
		delete(fields, "supplierEwbDate")
	}
}

func (in *billInput) keepOmittedEvidence(keys evidenceKeys, irn, irnDate, ewb, ewbDate string) {
	if !keys.irn {
		in.SupplierIRN = irn
	}
	if !keys.irnDate {
		in.SupplierIRNDate = irnDate
	}
	if !keys.ewb {
		in.SupplierEWBNo = ewb
	}
	if !keys.ewbDate {
		in.SupplierEWBDate = ewbDate
	}
}

func (in *billInput) applyEvidence(p *parsedBill, f map[string]string, today time.Time) {
	p.irn = strings.ToUpper(strings.Join(strings.Fields(in.SupplierIRN), ""))
	p.irnDate = nil
	if p.irn != "" && !supplierIRNPattern.MatchString(p.irn) {
		f["supplierIrn"] = "Enter the 64-character IRN from the supplier's e-invoice."
	}
	if d := strings.TrimSpace(in.SupplierIRNDate); d != "" {
		t, err := time.Parse(tax.DateLayout, d)
		if err != nil {
			f["supplierIrnDate"] = "Enter the IRN date."
		} else if t.After(today) {
			f["supplierIrnDate"] = "An IRN cannot be dated in the future."
		} else if tax.BeforeBooksStart(t) {
			f["supplierIrnDate"] = "Use a date on or after 1 January 2008."
		} else {
			p.irnDate = &t
		}
	}
	if p.irn != "" && strings.TrimSpace(in.SupplierIRNDate) == "" {
		f["supplierIrnDate"] = "Enter the IRN date."
	}
	if p.irn == "" && strings.TrimSpace(in.SupplierIRNDate) != "" {
		f["supplierIrn"] = "Enter the IRN that belongs to this date."
	}
	p.ewbNo = strings.Join(strings.Fields(in.SupplierEWBNo), "")
	p.ewbDate = nil
	if p.ewbNo != "" && !supplierEWBPattern.MatchString(p.ewbNo) {
		f["supplierEwbNo"] = "Enter the 12-digit e-way bill number."
	}
	if d := strings.TrimSpace(in.SupplierEWBDate); d != "" {
		t, err := time.Parse(tax.DateLayout, d)
		if err != nil {
			f["supplierEwbDate"] = "Enter the e-way bill date."
		} else if t.After(today) {
			f["supplierEwbDate"] = "An e-way bill cannot be dated in the future."
		} else if tax.BeforeBooksStart(t) {
			f["supplierEwbDate"] = "Use a date on or after 1 January 2008."
		} else {
			p.ewbDate = &t
		}
	}
	if p.ewbNo != "" && strings.TrimSpace(in.SupplierEWBDate) == "" {
		f["supplierEwbDate"] = "Enter the e-way bill date."
	}
	if p.ewbNo == "" && strings.TrimSpace(in.SupplierEWBDate) != "" {
		f["supplierEwbNo"] = "Enter the e-way bill number that belongs to this date."
	}
}

type branchRow struct {
	ID        uuid.UUID
	Code      string
	Name      string
	StateCode string
}

// resolve checks the parsed bill against the database: branch, supplier, line of business, the
// duplicate rule, and works out the tax. It runs inside the caller's transaction; self is the
// bill being edited, uuid.Nil for a new one.
func (h *Handler) resolve(q *req, tx pgx.Tx, p *parsedBill, action authz.Action, self uuid.UUID) error {
	var state, branchGSTIN, companyGSTIN string
	var active bool
	var startMonth int
	err := tx.QueryRow(q.ctx, `
		SELECT b.id, b.code, b.name, COALESCE(b.address->>'state', ''), b.is_active, COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start
		  FROM branches b JOIN companies c ON c.id = b.company_id
		 WHERE b.id = $1 AND b.company_id = $2`, p.in.BranchID, q.company).
		Scan(&p.branch.ID, &p.branch.Code, &p.branch.Name, &state, &active, &branchGSTIN, &companyGSTIN, &startMonth)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"branchId": "Choose a branch of this company."})
	}
	if err != nil {
		return err
	}
	if !active {
		return invalid(map[string]string{"branchId": p.branch.Name + " is closed."})
	}
	if !q.perms.CanAt(resBill, action, p.branch.ID) {
		return forbidden(fmt.Sprintf("You cannot %s bills at %s.", verb(action), p.branch.Name))
	}
	p.branch.StateCode = tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
	if p.branch.StateCode == "" {
		return invalid(map[string]string{"branchId": "Set the state of " + p.branch.Name + " in Administration › Branches first; GST depends on it."})
	}

	s, err := scanSupplier(tx.QueryRow(q.ctx, `SELECT `+supplierCols+supplierFrom+` WHERE s.id = $1`, p.in.SupplierID))
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"supplierId": "Choose a supplier of this company."})
	}
	if err != nil {
		return err
	}
	if !s.IsActive {
		return invalid(map[string]string{"supplierId": s.Name + " is marked inactive."})
	}
	p.supName, p.supplierS = s.Name, s.StateCode
	p.supplier, _ = json.Marshal(map[string]any{"id": s.ID, "code": s.Code, "name": s.Name, "gstin": s.GSTIN,
		"stateCode": s.StateCode, "state": s.State, "address": s.Address, "email": s.Email, "phone": s.Phone})
	if p.pos == "" {
		p.pos = p.branch.StateCode
	}
	// Tax is decided by where the supplier is and where the supply is received.
	p.intra = s.StateCode == p.pos

	// Only a registered Indian supplier charges GST on its invoice. Otherwise GST is either nil
	// or, under reverse charge, paid by us.
	if s.GSTIN == "" && !p.in.ReverseCharge {
		msg := "An unregistered supplier cannot charge GST. Use 0%, or tick reverse charge."
		if s.StateCode == tax.Abroad {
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

	p.invFY = tax.FiscalYear(p.invDate, startMonth)
	var dupNo *string
	err = tx.QueryRow(q.ctx, `
		SELECT bill_no FROM purchase_bills
		 WHERE supplier_id = $1 AND upper(supplier_invoice_no) = $2 AND supplier_invoice_fy = $3
		   AND status <> 'cancelled' AND deleted_at IS NULL AND id <> $4 LIMIT 1`,
		s.ID, p.invNo, p.invFY, self).Scan(&dupNo)
	if err == nil {
		where := "a draft bill"
		if dupNo != nil {
			where = "bill " + *dupNo
		}
		return invalid(map[string]string{"supplierInvoiceNo": fmt.Sprintf("Invoice %s from %s is already recorded as %s.", p.invNo, s.Name, where)})
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err := matchSupplierEvidence(q, tx, p, self); err != nil {
		return err
	}

	// The line of business: the one chosen, a draft's own (fixed when it came from an order or a
	// goods receipt), or by the common rule the branch's only one; checked when enforced.
	if p.typeID, err = opscope.ResolveType(q.ctx, tx, q.perms, resBill, action, p.branch.ID, p.branch.Name,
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
		if problem, err := lineMakerProblem(q.ctx, tx, l.itemID, l.maker, l.pack); err != nil {
			return err
		} else if problem != "" {
			return invalid(map[string]string{fmt.Sprintf("lines.%d.manufacturerId", i): problem})
		}
		p.amounts[i] = tax.ComputeLineOn(p.invDate, l.qty, l.rate, l.disc, l.gstBps, p.intra)
	}
	// T40: the group's dated GST references on the document's tax date.
	tl := make([]taxref.Line, len(p.lines))
	for i, l := range p.lines {
		tl[i] = taxref.Line{HSN: l.hsn, Bps: l.gstBps}
	}
	if bad, err := taxref.CheckLines(q.ctx, tx, q.company, p.invDate, tl, s.GSTIN == "" && !p.in.ReverseCharge); err != nil {
		return err
	} else if bad != nil {
		return invalid(bad)
	}
	p.totals = tax.ComputeTotalsRC(p.amounts, p.in.ReverseCharge)
	if err := checkReceipt(q, tx, p, self); err != nil {
		return err
	}
	// Company or branch All Billing off holds a new or changed purchase bill. Product Stop Billing
	// is sale-side only, so intake stays possible: the hold is asked with no items.
	return purchaseBillingHold(q, tx, p.branch.ID)
}

// purchaseBillingHold refuses a purchase bill while the company or the branch has All Billing off.
func purchaseBillingHold(q *req, tx pgx.Tx, branch uuid.UUID) error {
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, '{}')`, q.company, branch).Scan(&hold); err != nil {
		return err
	}
	if hold != nil {
		return conflict("billing_held", *hold)
	}
	return nil
}

// duplicateInvoice reports a supplier-invoice clash caught by the unique index: a bill this user
// cannot see (at another branch) or a simultaneous save.
func duplicateInvoice(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "purchase_bills_supplier_invoice"
}

var errDuplicate = invalid(map[string]string{"supplierInvoiceNo": "This supplier invoice is already recorded in another bill."})

func matchSupplierEvidence(q *req, tx pgx.Tx, p *parsedBill, self uuid.UUID) error {
	if p.irn != "" {
		where, found, err := evidenceOwner(q, tx, `
			SELECT bill_no, branch_id, business_type_id FROM purchase_bills
			 WHERE company_id = $1 AND supplier_irn = $2 AND status <> 'cancelled' AND deleted_at IS NULL AND id <> $3
			 LIMIT 1`, q.company, p.irn, self)
		if err != nil {
			return err
		}
		if found {
			return invalid(map[string]string{"supplierIrn": "This IRN is already recorded on " + where + "."})
		}
	}
	if p.ewbNo != "" {
		where, found, err := evidenceOwner(q, tx, `
			SELECT bill_no, branch_id, business_type_id FROM purchase_bills
			 WHERE company_id = $1 AND supplier_ewb_no = $2 AND status <> 'cancelled' AND deleted_at IS NULL AND id <> $3
			 LIMIT 1`, q.company, p.ewbNo, self)
		if err != nil {
			return err
		}
		if found {
			return invalid(map[string]string{"supplierEwbNo": "This e-way bill is already recorded on " + where + "."})
		}
	}
	return nil
}

func evidenceOwner(q *req, tx pgx.Tx, query string, args ...any) (string, bool, error) {
	var number *string
	var branch, typ uuid.UUID
	err := tx.QueryRow(q.ctx, query, args...).Scan(&number, &branch, &typ)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !q.perms.CanSeeSaved(resBill, branch, &typ) {
		return "another bill", true, nil
	}
	if number != nil {
		return "bill " + *number, true, nil
	}
	return "a draft bill", true, nil
}

func duplicateEvidence(err error) map[string]string {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return nil
	}
	switch pgErr.ConstraintName {
	case "purchase_bills_supplier_irn":
		return map[string]string{"supplierIrn": "This IRN is already recorded on another bill."}
	case "purchase_bills_supplier_ewb":
		return map[string]string{"supplierEwbNo": "This e-way bill is already recorded on another bill."}
	}
	return nil
}

func dateOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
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

func (h *Handler) writeLines(q *req, tx pgx.Tx, id uuid.UUID, p *parsedBill) error {
	for i, l := range p.lines {
		a := p.amounts[i]
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO purchase_bill_lines (bill_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total, receipt_line_no)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, $10::numeric, $11::numeric, $12::numeric,
			        $13::numeric, $14::numeric, $15::numeric, $16::numeric, $17)`,
			id, i+1, q.company, l.itemID, l.desc, l.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), l.unit, tax.Money(l.rate),
			tax.FormatFixed(l.disc, tax.ScalePct), tax.Money(a.Taxable), tax.FormatFixed(l.gstBps, tax.ScalePct),
			tax.Money(a.CGST), tax.Money(a.SGST), tax.Money(a.IGST), tax.Money(a.Total), l.receiptLine); err != nil {
			return err
		}
		if l.maker != nil || l.pack != nil {
			if _, err := tx.Exec(q.ctx, `UPDATE purchase_bill_lines SET manufacturer_id = $3, packing_size_id = $4 WHERE bill_id = $1 AND line_no = $2`,
				id, i+1, l.maker, l.pack); err != nil {
				return err
			}
		}
	}
	return nil
}

func supply(intra bool) string {
	if intra {
		return "intra"
	}
	return "inter"
}

func (h *Handler) createBill(w http.ResponseWriter, r *http.Request) {
	var in billInput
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
			"idempotencyKey": "This bill needs a safe request identity. Reload the page and try again.",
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
	err = h.tx(q, resBill, authz.Create, func(tx pgx.Tx) error {
		if key != nil { // a repeated submit returns the bill the first one made
			replay := func() (bool, error) {
				err := tx.QueryRow(q.ctx, `SELECT id FROM purchase_bills WHERE idempotency_key = $1`, *key).Scan(&id)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				var branch, typ uuid.UUID
				if err := tx.QueryRow(q.ctx, `SELECT branch_id, business_type_id FROM purchase_bills WHERE id = $1`, id).Scan(&branch, &typ); err != nil {
					return false, err
				}
				if !q.perms.CanSeeSaved(resBill, branch, &typ) {
					return false, forbidden("You cannot read this bill.")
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
		if err := h.resolve(q, tx, p, authz.Create, uuid.Nil); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.billDate); err != nil {
			return err
		}
		t := p.totals
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_date, supplier_id, supplier,
			       supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
			       reverse_charge, reference, notes, supplier_irn, supplier_irn_date, supplier_ewb_no, supplier_ewb_date,
			       subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, NULLIF($15, ''), NULLIF($16, ''),
			        NULLIF($17, ''), $18, NULLIF($19, ''), $20,
			        $21::numeric, $22::numeric, $23::numeric, $24::numeric, $25::numeric, $26::numeric, $27, $28)`,
			id, q.company, p.branch.ID, p.typeID, p.billDate, p.in.SupplierID, p.supplier,
			p.invNo, p.invDate, p.invFY, p.due, p.pos, supply(p.intra),
			p.in.ReverseCharge, p.ref, p.notes, p.irn, dateOrNil(p.irnDate), p.ewbNo, dateOrNil(p.ewbDate),
			tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST),
			tax.Money(t.RoundOff), tax.Money(t.Total), key, q.p.UserID); err != nil {
			return err
		}
		if err := h.writeLines(q, tx, id, p); err != nil {
			return err
		}
		q.audit(tx, "purchase.bill_created", "purchase_bill", id.String(), map[string]any{
			"supplier": p.supName, "supplierInvoice": p.invNo, "total": tax.Money(t.Total), "branch": p.branch.Name})
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		// A simultaneous submit with the same key got there first: answer with its bill.
		status = http.StatusOK
		err = h.tx(q, resBill, authz.Create, func(tx pgx.Tx) error {
			if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			return tx.QueryRow(q.ctx, `SELECT id FROM purchase_bills WHERE idempotency_key = $1`, *key).Scan(&id)
		})
	}
	if duplicateInvoice(err) {
		err = errDuplicate
	}
	if fields := duplicateEvidence(err); fields != nil {
		err = invalid(fields)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id})
}

// billState is what a change needs to know about a bill, read under a row lock.
type billState struct {
	status   string
	version  int
	branch   uuid.UUID
	branchNm string
	number   *string
	supplier string
	invNo    string
	total    string
	date     time.Time
	receipt  *uuid.UUID
	typeID   uuid.UUID
	linked   bool
}

func lockBill(q *req, tx pgx.Tx, id uuid.UUID) (billState, error) {
	var s billState
	err := tx.QueryRow(q.ctx, `
		SELECT p.status, p.version, p.branch_id, b.name, p.bill_no, p.supplier->>'name', p.supplier_invoice_no, p.total::text, p.bill_date,
		       p.receipt_id, p.business_type_id, (p.order_id IS NOT NULL OR p.receipt_id IS NOT NULL)
		  FROM purchase_bills p JOIN branches b ON b.id = p.branch_id
		 WHERE p.id = $1 AND p.deleted_at IS NULL FOR UPDATE OF p`, id).
		Scan(&s.status, &s.version, &s.branch, &s.branchNm, &s.number, &s.supplier, &s.invNo, &s.total, &s.date, &s.receipt,
			&s.typeID, &s.linked)
	return s, err
}

func (h *Handler) updateBill(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "billID")
	if !ok {
		return
	}
	var in billInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	keys := readEvidenceKeys(httpx.Raw(r))
	p, fields := in.parse()
	dropOmittedEvidenceErrors(fields, keys)
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	q := begin(r)
	var version int
	err := h.tx(q, resBill, authz.Edit, func(tx pgx.Tx) error {
		s, err := lockBill(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resBill, authz.Edit, s.branch) {
			return forbidden("You cannot edit bills at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "Only drafts can be edited. An approved bill can be cancelled and booked again.")
		}
		if in.Version != s.version {
			return conflict("stale", "Someone else saved this bill after you opened it. Reload it to see their changes.")
		}
		var savedIRN, savedIRNDate, savedEWB, savedEWBDate string
		if err := tx.QueryRow(q.ctx, `
			SELECT COALESCE(supplier_irn, ''), COALESCE(to_char(supplier_irn_date, 'YYYY-MM-DD'), ''),
			       COALESCE(supplier_ewb_no, ''), COALESCE(to_char(supplier_ewb_date, 'YYYY-MM-DD'), '')
			  FROM purchase_bills WHERE id = $1`, id).Scan(&savedIRN, &savedIRNDate, &savedEWB, &savedEWBDate); err != nil {
			return err
		}
		in.keepOmittedEvidence(keys, savedIRN, savedIRNDate, savedEWB, savedEWBDate)
		evidence := map[string]string{}
		in.applyEvidence(p, evidence, tax.Today())
		if len(evidence) > 0 {
			return invalid(evidence)
		}
		p.receipt = s.receipt
		// Changing a saved entry needs the right where it is saved, and one made from another
		// document keeps that document's branch.
		if err := opscope.CheckSource(q.perms, resBill, s.branch, s.branchNm); err != nil {
			return err
		}
		if err := opscope.LinkedBranch(s.linked, s.branch, p.in.BranchID); err != nil {
			return err
		}
		p.keepType, p.linked = &s.typeID, s.linked
		if err := h.resolve(q, tx, p, authz.Edit, id); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.billDate); err != nil {
			return err
		}
		t := p.totals
		if _, err := tx.Exec(q.ctx, `
			UPDATE purchase_bills SET branch_id = $2, business_type_id = $3, bill_date = $4, supplier_id = $5, supplier = $6,
			       supplier_invoice_no = $7, supplier_invoice_date = $8, supplier_invoice_fy = $9, due_date = $10,
			       place_of_supply = $11, supply_type = $12, reverse_charge = $13, reference = NULLIF($14, ''), notes = NULLIF($15, ''),
			       supplier_irn = NULLIF($16, ''), supplier_irn_date = $17, supplier_ewb_no = NULLIF($18, ''), supplier_ewb_date = $19,
			       subtotal = $20::numeric, cgst = $21::numeric, sgst = $22::numeric, igst = $23::numeric,
			       round_off = $24::numeric, total = $25::numeric, version = version + 1, updated_by = $26, updated_at = now()
			 WHERE id = $1`,
			id, p.branch.ID, p.typeID, p.billDate, p.in.SupplierID, p.supplier, p.invNo, p.invDate, p.invFY, p.due,
			p.pos, supply(p.intra), p.in.ReverseCharge, p.ref, p.notes, p.irn, dateOrNil(p.irnDate), p.ewbNo, dateOrNil(p.ewbDate),
			tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total),
			q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM purchase_bill_lines WHERE bill_id = $1`, id); err != nil {
			return err
		}
		if err := h.writeLines(q, tx, id, p); err != nil {
			return err
		}
		version = s.version + 1
		q.audit(tx, "purchase.bill_updated", "purchase_bill", id.String(), map[string]any{
			"supplier": p.supName, "supplierInvoice": p.invNo, "total": tax.Money(t.Total)})
		return nil
	})
	if duplicateInvoice(err) {
		err = errDuplicate
	}
	if fields := duplicateEvidence(err); fields != nil {
		err = invalid(fields)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
}

func (h *Handler) approveBill(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "billID")
	if !ok {
		return
	}
	q := begin(r)
	var number string
	err := h.tx(q, resBill, authz.Approve, func(tx pgx.Tx) error {
		s, err := lockBill(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resBill, authz.Approve, s.branch) {
			return forbidden("You cannot approve bills at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "This bill is already approved.")
		}
		var partyActive bool
		var partyName string
		if err := tx.QueryRow(q.ctx, `SELECT s.is_active, s.name FROM purchase_bills p JOIN suppliers s ON s.id = p.supplier_id WHERE p.id = $1`, id).Scan(&partyActive, &partyName); err != nil {
			return err
		}
		if !partyActive {
			return conflict("party_inactive", partyName+" is marked inactive. Make the supplier active again before approving.")
		}
		if !s.linked {
			var inactive []string
			rows, err := tx.Query(q.ctx, `
				SELECT DISTINCT i.name FROM purchase_bill_lines l JOIN items i ON i.id = l.item_id
				 WHERE l.bill_id = $1 AND NOT i.is_active ORDER BY 1`, id)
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
		if line, problem, err := firstLineMakerProblem(q.ctx, tx, "purchase_bill_lines", "bill_id", id); err != nil {
			return err
		} else if problem != "" {
			return conflict("line_manufacturer", fmt.Sprintf("Line %d: %s", line, problem))
		}
		// The mapping or the user's access may have changed since the draft was saved.
		if err := opscope.Check(q.ctx, tx, q.perms, resBill, authz.Approve, s.branch, s.branchNm, s.typeID); err != nil {
			return err
		}
		if err := opscope.CheckLimit(q.perms, resBill, s.branch, s.typeID, s.total); err != nil {
			return err
		}
		var taxDate time.Time
		var noGST bool
		if err := tx.QueryRow(q.ctx, `SELECT supplier_invoice_date, COALESCE(supplier->>'gstin', '') = '' AND NOT reverse_charge FROM purchase_bills WHERE id = $1`, id).Scan(&taxDate, &noGST); err != nil {
			return err
		}
		if problem, err := taxref.SavedProblem(q.ctx, tx, q.company, taxDate, noGST,
			`SELECT COALESCE(hsn_code, ''), gst_rate::text FROM purchase_bill_lines WHERE bill_id = $1 ORDER BY line_no`, id); err != nil {
			return err
		} else if problem != "" {
			return conflict("tax_reference", problem)
		}
		if s.date.After(tax.Today()) {
			return conflict("future_date", "A bill booked on a future date cannot be approved yet. Change its date or approve it on that day.")
		}
		// Other bills from the same goods receipt may have been approved since this draft was saved.
		if err := recheckReceipt(q, tx, id, s.receipt); err != nil {
			return err
		}
		if err := purchaseBillingHold(q, tx, s.branch); err != nil {
			return err
		}
		if err := checkBillWithholding(q.ctx, tx, q.company, id); err != nil {
			return conflict("withholding", err.Error())
		}
		var startMonth int
		var branchCode string
		if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
			WHERE c.id = $1 AND b.id = $2`, q.company, s.branch).Scan(&startMonth, &branchCode); err != nil {
			return err
		}
		fy := tax.FiscalYear(s.date, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, s.branch, resBill, fy); err != nil {
			return err
		}
		var n int
		// The row lock makes concurrent approvals wait, so numbers have no gaps or repeats.
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, s.branch, resBill, fy).Scan(&n); err != nil {
			return err
		}
		number, err = codes.IssueNumber(branchCode, "PI", fy, n, s.date, fmt.Sprintf("%s/PB/%s/%04d", branchCode, fy, n))
		if err != nil {
			return conflict("number_refused", err.Error())
		}
		if _, err := tx.Exec(q.ctx, `UPDATE purchase_bills SET status = 'posted', bill_no = $2, posted_by = $3, posted_at = now(),
			version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		// The goods enter the receiving branch's stock in the same transaction as the approval.
		if err := stock.PurchaseBill(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		if err := stock.PlacePurchaseMoves(q.ctx, tx, id); err != nil {
			return err
		}
		// And the books: stock or expenses, input GST, and what the supplier is owed.
		if err := ledger.PurchaseBill(q.ctx, tx, id, q.p.UserID); err != nil {
			if strings.Contains(err.Error(), "expense account mapped") {
				return conflict("expense_mapping", "The expense account mapped to a service on this bill is missing, closed or not an expense.")
			}
			return err
		}
		q.audit(tx, "purchase.bill_approved", "purchase_bill", id.String(), map[string]any{
			"number": number, "supplier": s.supplier, "supplierInvoice": s.invNo, "total": s.total})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
}

func (h *Handler) cancelBill(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "billID")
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
	err := h.tx(q, resBill, authz.Delete, func(tx pgx.Tx) error {
		s, err := lockBill(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resBill, authz.Delete, s.branch) {
			return forbidden("You cannot cancel bills at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return conflict("not_posted", "Only approved bills can be cancelled. A draft can be deleted.")
		}
		if msg, err := modguard.CheckCancel(q.ctx, tx, modguard.PurchaseBill, id); err != nil {
			return err
		} else if msg != "" {
			return conflict("module_owned", msg)
		}
		if paid, err := ledger.Settled(q.ctx, tx, id); err != nil {
			return err
		} else if len(paid) > 0 {
			return conflict("has_payments", "Payments settle part of this bill ("+strings.Join(paid, ", ")+
				"). Cancel them, or allocate them elsewhere, before cancelling the bill.")
		}
		if notes, err := ledger.Notes(q.ctx, tx, id); err != nil {
			return err
		} else if len(notes) > 0 {
			return conflict("has_notes", "Approved notes reduce this bill ("+strings.Join(notes, ", ")+"). Cancel them before cancelling the bill.")
		}
		need, err := stock.BillCancelNeed(q.ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: s.branch, BranchName: s.branchNm, TypeID: &s.typeID, Hard: true, On: s.date,
		}, need); err != nil {
			var short *stock.ShortError
			if errors.As(err, &short) {
				return conflict("short_stock", "This bill cannot be cancelled because the goods are no longer all at "+s.branchNm+". Correct it with a debit note.")
			}
			return err
		}
		if err := checkBillMakers(q, tx, id, s.branch, s.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE purchase_bills SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
			cancel_reason = $3, version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := stock.PurchaseBill(q.ctx, tx, id, q.p.UserID, true); err != nil { // the goods go back out
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, ledger.SourcePurchase, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		q.audit(tx, "purchase.bill_cancelled", "purchase_bill", id.String(), map[string]any{
			"number": *s.number, "supplier": s.supplier, "supplierInvoice": s.invNo, "total": s.total, "reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func checkBillMakers(q *req, tx pgx.Tx, bill, branch uuid.UUID, on time.Time) error {
	rows, err := tx.Query(q.ctx, `
		SELECT item_id, (quantity * 1000)::bigint, manufacturer_id, packing_size_id
		  FROM purchase_bill_lines WHERE bill_id = $1`, bill)
	if err != nil {
		return err
	}
	defer rows.Close()
	type need struct {
		item  uuid.UUID
		qty   int64
		maker *uuid.UUID
		pack  *uuid.UUID
	}
	grouped := map[string]need{}
	for rows.Next() {
		var n need
		if err := rows.Scan(&n.item, &n.qty, &n.maker, &n.pack); err != nil {
			return err
		}
		k := n.item.String()
		if n.maker != nil {
			k += n.maker.String()
		}
		if n.pack != nil {
			k += n.pack.String()
		}
		g := grouped[k]
		g.item, g.maker, g.pack = n.item, n.maker, n.pack
		g.qty += n.qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range grouped {
		msg, err := stock.MakerShort(q.ctx, tx, branch, n.item, nil, n.maker, n.pack, n.qty, on)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("maker_short", msg)
		}
	}
	return nil
}

func (h *Handler) deleteBill(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "billID")
	if !ok {
		return
	}
	q := begin(r)
	err := h.tx(q, resBill, authz.Delete, func(tx pgx.Tx) error {
		s, err := lockBill(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resBill, authz.Delete, s.branch) {
			return forbidden("You cannot delete bills at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "A numbered bill cannot be deleted. Cancel it instead.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE purchase_bills SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
			id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "purchase.bill_deleted", "purchase_bill", id.String(), map[string]any{
			"supplier": s.supplier, "supplierInvoice": s.invNo, "total": s.total})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
