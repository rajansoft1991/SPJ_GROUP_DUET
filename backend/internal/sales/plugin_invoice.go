package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/codes"
	"spjerp/internal/einvoice"
	"spjerp/internal/ledger"
	"spjerp/internal/modguard"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// PluginLine is one line a business module asks Common to invoice.
type PluginLine struct {
	ItemID      uuid.UUID
	Description string
	Qty         int64 // thousandths
	Rate        int64 // paise
}

// PluginInvoice is a sales invoice a plug-in posts inside its own transaction.
type PluginInvoice struct {
	Company        uuid.UUID
	Branch         uuid.UUID
	BusinessType   uuid.UUID
	Customer       uuid.UUID
	User           uuid.UUID
	Date           time.Time
	Notes          string
	Reference      string
	IdempotencyKey uuid.UUID
	Lines          []PluginLine
	TaxTreatment   string
}

// PostedInvoice is the invoice PostPluginInvoice wrote, or the one a repeated key already wrote.
type PostedInvoice struct {
	ID     uuid.UUID
	Number string
	Total  int64
	Status string
	Replay bool
}

// InvoiceStatus is the safe status of one plug-in invoice for a business caller.
type InvoiceStatus struct {
	ID     uuid.UUID
	Number string
	Status string
	Total  int64
}

// InvoiceError is a refusal the module can show. The transaction is left for the caller to roll back.
type InvoiceError struct {
	Code string
	Msg  string
}

func (e *InvoiceError) Error() string { return e.Msg }

func refuse(code, msg string) error { return &InvoiceError{Code: code, Msg: msg} }

func wrapAmend(err error) error {
	var a *ledger.AmendError
	if errors.As(err, &a) {
		return refuse(a.Code, a.Msg)
	}
	return err
}

// PostPluginInvoice creates, numbers and posts one sales invoice in the caller's transaction.
// A repeated idempotency key returns the invoice already posted and writes nothing more.
// Service lines do not move stock. Goods lines use the same stock and ledger engines as a
// Common sales invoice.
func PostPluginInvoice(ctx context.Context, tx pgx.Tx, in PluginInvoice) (PostedInvoice, error) {
	if in.IdempotencyKey == uuid.Nil || in.Company == uuid.Nil || in.Branch == uuid.Nil || in.Customer == uuid.Nil || in.User == uuid.Nil {
		return PostedInvoice{}, refuse("validation", "The invoice needs a company, branch, customer, user and request identity.")
	}
	if len(in.Lines) == 0 {
		return PostedInvoice{}, refuse("validation", "The invoice needs at least one line.")
	}
	day := in.Date
	if day.IsZero() {
		day = tax.Today()
	}
	treatment := strings.TrimSpace(in.TaxTreatment)
	if treatment == "" {
		treatment = "taxable"
	}
	typeID, err := resolvePluginType(ctx, tx, in)
	if err != nil {
		return PostedInvoice{}, err
	}
	payload := pluginPayload{Branch: in.Branch, Customer: in.Customer, BusinessType: typeID, Date: day.Format("2006-01-02"), Treatment: treatment, Lines: pluginLineKeys(in.Lines)}
	hash := ledger.RequestHash(payload)
	if prior, ok, err := ledger.PriorOperation(ctx, tx, in.Company, in.IdempotencyKey, ledger.Operation{
		Name: "sales.plugin_invoice", Branch: in.Branch, Party: in.Customer, Hash: hash,
	}); err != nil {
		return PostedInvoice{}, wrapAmend(err)
	} else if ok {
		return replayPluginInvoice(ctx, tx, in, prior.Target)
	}
	if existing, ok, err := lookupPluginKey(ctx, tx, in); err != nil || ok {
		return existing, err
	}
	if day.After(tax.Today()) {
		return PostedInvoice{}, refuse("future_date", "An invoice dated in the future cannot be approved yet.")
	}
	if err := ledger.CheckOpen(ctx, tx, in.Company, day); err != nil {
		return PostedInvoice{}, err
	}

	var branchCode, branchName, state, gstin, companyGSTIN string
	var startMonth int
	if err := tx.QueryRow(ctx, `
		SELECT b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start
		  FROM branches b JOIN companies c ON c.id = b.company_id
		 WHERE b.id = $1 AND b.company_id = $2`, in.Branch, in.Company).
		Scan(&branchCode, &branchName, &state, &gstin, &companyGSTIN, &startMonth); err != nil {
		return PostedInvoice{}, err
	}
	branchState := tax.BranchTaxState(state, gstin, companyGSTIN)
	if branchState == "" {
		return PostedInvoice{}, refuse("branch_state_missing", "Set the state of "+branchName+" before invoicing.")
	}

	var cust struct {
		code, name, gstin, state, email, phone string
		address                                json.RawMessage
		active                                 bool
		creditDays                             int
	}
	if err := tx.QueryRow(ctx, `
		SELECT code, name, COALESCE(gstin, ''), state_code, COALESCE(email, ''), COALESCE(phone, ''),
		       COALESCE(address, '{}'), is_active, credit_days
		  FROM customers WHERE id = $1 AND company_id = $2`, in.Customer, in.Company).
		Scan(&cust.code, &cust.name, &cust.gstin, &cust.state, &cust.email, &cust.phone, &cust.address, &cust.active, &cust.creditDays); err != nil {
		return PostedInvoice{}, err
	}
	if !cust.active {
		return PostedInvoice{}, refuse("party_inactive", cust.name+" is marked inactive.")
	}
	snapshot, err := json.Marshal(map[string]any{
		"id": in.Customer, "code": cust.code, "name": cust.name, "gstin": cust.gstin,
		"stateCode": cust.state, "address": cust.address, "email": cust.email, "phone": cust.phone,
	})
	if err != nil {
		return PostedInvoice{}, err
	}
	pos := cust.state
	if pos == "" {
		pos = branchState
	}
	intra := pos == branchState

	type built struct {
		line   PluginLine
		hsn    string
		unit   string
		gst    int64
		supply string
		amt    tax.Line
	}
	var lines []built
	var taxLines []tax.Line
	var items []uuid.UUID
	for _, l := range in.Lines {
		if l.ItemID == uuid.Nil || l.Qty <= 0 || l.Rate < 0 {
			return PostedInvoice{}, refuse("validation", "Each line needs an item, a quantity and a rate.")
		}
		var hsn, unit, kind, supply string
		var gst int64
		var active bool
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(hsn_code, ''), unit, kind, (gst_rate * 100)::bigint, is_active, gst_supply
			  FROM items WHERE id = $1 AND company_id = $2`, l.ItemID, in.Company).
			Scan(&hsn, &unit, &kind, &gst, &active, &supply); err != nil {
			return PostedInvoice{}, err
		}
		if !active {
			return PostedInvoice{}, refuse("item_inactive", "An item on this invoice is marked inactive.")
		}
		if hsn == "" {
			return PostedInvoice{}, refuse("hsn_missing", "Give the item its HSN or SAC code first.")
		}
		desc := l.Description
		if desc == "" {
			desc = kind
		}
		amt := tax.ComputeLineOn(day, l.Qty, l.Rate, 0, gst, intra)
		lines = append(lines, built{line: PluginLine{ItemID: l.ItemID, Description: desc, Qty: l.Qty, Rate: l.Rate}, hsn: hsn, unit: unit, gst: gst, supply: supply, amt: amt})
		taxLines = append(taxLines, amt)
		items = append(items, l.ItemID)
	}
	var hold *string
	if err := tx.QueryRow(ctx, `SELECT billing_hold($1, $2, $3)`, in.Company, in.Branch, items).Scan(&hold); err != nil {
		return PostedInvoice{}, err
	}
	if hold != nil {
		return PostedInvoice{}, refuse("billing_held", *hold)
	}
	reverse := treatment == "reverse_charge"
	if treatment == "bill_of_supply" || treatment == "exempt" {
		for i := range lines {
			lines[i].amt.CGST, lines[i].amt.SGST, lines[i].amt.IGST = 0, 0, 0
			lines[i].amt.Total = lines[i].amt.Taxable
			lines[i].gst = 0
			taxLines[i] = lines[i].amt
		}
	}
	if treatment != "taxable" && treatment != "exempt" && treatment != "reverse_charge" && treatment != "bill_of_supply" && treatment != "mixed" {
		return PostedInvoice{}, refuse("validation", "Choose taxable, exempt, reverse charge, bill of supply or mixed.")
	}
	totals := tax.ComputeTotalsRC(taxLines, reverse || treatment == "bill_of_supply" || treatment == "exempt")
	due := day.AddDate(0, 0, cust.creditDays)
	if CreditBill(day, due) {
		hold, err := PartyCreditHold(ctx, tx, in.Company, in.Customer, day, totals.Total, in.IdempotencyKey, true)
		if err != nil {
			return PostedInvoice{}, err
		}
		if hold != "" {
			return PostedInvoice{}, refuse("party_held", hold)
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return PostedInvoice{}, err
	}
	supply := "inter"
	if intra {
		supply = "intra"
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
		       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by,
		       tax_treatment, reverse_charge)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), NULLIF($12, ''), $13::numeric, $14::numeric,
		        $15::numeric, $16::numeric, $17::numeric, $18::numeric, $19, $20, $21, $22)`,
		id, in.Company, in.Branch, typeID, day, due, in.Customer, snapshot, pos, supply, in.Reference, in.Notes,
		tax.Money(totals.Subtotal), tax.Money(totals.CGST), tax.Money(totals.SGST), tax.Money(totals.IGST), tax.Money(totals.RoundOff), tax.Money(totals.Total),
		in.IdempotencyKey, in.User, treatment, reverse); err != nil {
		return PostedInvoice{}, err
	}
	for i, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total, tax_treatment)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, 0, $10::numeric, $11::numeric,
			        $12::numeric, $13::numeric, $14::numeric, $15::numeric, $16)`,
			id, i+1, in.Company, l.line.ItemID, l.line.Description, l.hsn, tax.FormatFixed(l.line.Qty, tax.ScaleQty), l.unit, tax.Money(l.line.Rate),
			tax.Money(l.amt.Taxable), tax.FormatFixed(l.gst, tax.ScalePct),
			tax.Money(l.amt.CGST), tax.Money(l.amt.SGST), tax.Money(l.amt.IGST), tax.Money(lineTotal(l.amt, reverse || treatment == "bill_of_supply" || treatment == "exempt")),
			ClassifyLineTreatment(treatment, reverse, l.gst, l.supply)); err != nil {
			return PostedInvoice{}, err
		}
	}

	need, err := stock.InvoiceNeed(ctx, tx, id)
	if err != nil {
		return PostedInvoice{}, err
	}
	if _, err := stock.CheckIssue(ctx, tx, stock.Issue{Company: in.Company, Branch: in.Branch, BranchName: branchName, TypeID: &typeID, On: day}, need); err != nil {
		return PostedInvoice{}, err
	}
	fy := tax.FiscalYear(day, startMonth)
	if _, err := tx.Exec(ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, 'sales.invoice', $3) ON CONFLICT DO NOTHING`, in.Company, in.Branch, fy); err != nil {
		return PostedInvoice{}, err
	}
	var n int
	if err := tx.QueryRow(ctx, `UPDATE number_series SET next_no = next_no + 1
		WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'sales.invoice' AND fiscal_year = $3 RETURNING next_no - 1`,
		in.Company, in.Branch, fy).Scan(&n); err != nil {
		return PostedInvoice{}, err
	}
	issued, err := codes.IssueNumber(branchCode, "SI", fy, n, day, fmt.Sprintf("%s/%s/%04d", branchCode, fy, n))
	if err != nil {
		return PostedInvoice{}, refuse("number_refused", err.Error())
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = $2, posted_by = $3, posted_at = now(), version = version + 1 WHERE id = $1`, id, issued, in.User); err != nil {
		return PostedInvoice{}, err
	}
	if err := stock.SalesInvoice(ctx, tx, id, in.User, false); err != nil {
		return PostedInvoice{}, err
	}
	if err := stock.PlaceInvoiceMoves(ctx, tx, id); err != nil {
		return PostedInvoice{}, err
	}
	if err := ledger.SalesInvoice(ctx, tx, id, in.User); err != nil {
		return PostedInvoice{}, err
	}
	result, _ := json.Marshal(map[string]any{"id": id, "number": issued, "total": totals.Total, "status": "posted"})
	if err := ledger.RecordOperation(ctx, tx, in.Company, in.IdempotencyKey, ledger.Operation{
		Name: "sales.plugin_invoice", Target: id, Branch: in.Branch, Party: in.Customer, Hash: hash, Result: result,
	}); err != nil {
		return PostedInvoice{}, err
	}
	return PostedInvoice{ID: id, Number: issued, Total: totals.Total, Status: "posted"}, nil
}

// CancelPluginInvoice cancels a posted sales invoice inside the caller's transaction, on the
// invoice's own date unless an effective date is given. A module cancel guard still applies
// unless the caller is the owning workflow and passes skipGuard.
func CancelPluginInvoice(ctx context.Context, tx pgx.Tx, company, id, user uuid.UUID, reason string, on time.Time, skipGuard bool) error {
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 3 || n > 200 {
		return refuse("validation", "Give a reason of 3 to 200 characters.")
	}
	var status string
	var branch uuid.UUID
	var date time.Time
	err := tx.QueryRow(ctx, `SELECT status, branch_id, invoice_date FROM sales_invoices WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL FOR UPDATE`, id, company).Scan(&status, &branch, &date)
	if err != nil {
		return err
	}
	if status == "cancelled" {
		return nil
	}
	if status != "posted" {
		return refuse("not_posted", "Only approved invoices can be cancelled.")
	}
	if !skipGuard {
		if msg, err := modguard.CheckCancel(ctx, tx, modguard.SalesInvoice, id); err != nil {
			return err
		} else if msg != "" {
			return refuse("module_owned", msg)
		}
	}
	if irn, err := einvoice.Active(ctx, tx, einvoice.DocInvoice, id); err != nil {
		return err
	} else if irn != "" {
		return refuse("einvoice_active", "This invoice has an e-invoice on the GST portal.")
	}
	if ewb, err := einvoice.ActiveEWB(ctx, tx, einvoice.DocInvoice, id); err != nil {
		return err
	} else if ewb != "" {
		return refuse("ewaybill_active", "This invoice has e-way bill "+ewb+". Cancel the e-way bill first.")
	}
	if paid, err := ledger.Settled(ctx, tx, id); err != nil {
		return err
	} else if len(paid) > 0 {
		return refuse("has_payments", "Receipts settle part of this invoice.")
	}
	if notes, err := ledger.Notes(ctx, tx, id); err != nil {
		return err
	} else if len(notes) > 0 {
		return refuse("has_notes", "Approved notes reduce this invoice.")
	}
	effective := date
	if !on.IsZero() {
		effective = on
	}
	if effective.Before(date) || effective.After(tax.Today()) {
		return refuse("cancel_date", "The cancellation date must be on or after the invoice date and not after today.")
	}
	if err := ledger.CheckOpen(ctx, tx, company, effective); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE sales_invoices SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3, version = version + 1 WHERE id = $1`, id, user, reason); err != nil {
		return err
	}
	if err := stock.SalesInvoice(ctx, tx, id, user, true); err != nil {
		return err
	}
	return ledger.ReverseOn(ctx, tx, ledger.SourceSales, id, user, reason, &effective)
}

// PluginInvoiceStatus returns the stored status of one invoice in this company.
func PluginInvoiceStatus(ctx context.Context, tx pgx.Tx, company, id uuid.UUID) (InvoiceStatus, error) {
	var out InvoiceStatus
	var number *string
	var totalText string
	err := tx.QueryRow(ctx, `SELECT id, invoice_no, status, total::text FROM sales_invoices WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL`, id, company).
		Scan(&out.ID, &number, &out.Status, &totalText)
	if errors.Is(err, pgx.ErrNoRows) {
		return InvoiceStatus{}, refuse("not_found", "That invoice is not in this company.")
	}
	if err != nil {
		return InvoiceStatus{}, err
	}
	if number != nil {
		out.Number = *number
	}
	out.Total, _ = tax.ParseFixed(totalText, tax.ScaleMoney)
	return out, nil
}

type pluginPayload struct {
	Branch       uuid.UUID
	Customer     uuid.UUID
	BusinessType uuid.UUID
	Date         string
	Treatment    string
	Lines        []pluginLineKey
}

// resolvePluginType uses the type the caller named, or the company's primary type.
// The type must belong to the company. A branch that already has business mappings
// accepts only a type mapped to that branch.
func resolvePluginType(ctx context.Context, tx pgx.Tx, in PluginInvoice) (uuid.UUID, error) {
	typeID := in.BusinessType
	if typeID == uuid.Nil {
		if err := tx.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`, in.Company).Scan(&typeID); err != nil {
			return uuid.Nil, err
		}
	}
	var companyOK bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM company_business_types WHERE company_id = $1 AND business_type_id = $2)`, in.Company, typeID).Scan(&companyOK); err != nil {
		return uuid.Nil, err
	}
	if !companyOK {
		return uuid.Nil, refuse("validation", "That business type is not on this company.")
	}
	var mapped, branchOK bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM branch_business_types WHERE branch_id = $1),
		       EXISTS (SELECT 1 FROM branch_business_types WHERE branch_id = $1 AND business_type_id = $2)`, in.Branch, typeID).Scan(&mapped, &branchOK); err != nil {
		return uuid.Nil, err
	}
	if mapped && !branchOK {
		return uuid.Nil, refuse("validation", "That business type is not mapped to this branch.")
	}
	return typeID, nil
}

type pluginLineKey struct {
	Item uuid.UUID
	Qty  int64
	Rate int64
}

func pluginLineKeys(lines []PluginLine) []pluginLineKey {
	out := make([]pluginLineKey, len(lines))
	for i, l := range lines {
		out[i] = pluginLineKey{Item: l.ItemID, Qty: l.Qty, Rate: l.Rate}
	}
	return out
}

func replayPluginInvoice(ctx context.Context, tx pgx.Tx, in PluginInvoice, id uuid.UUID) (PostedInvoice, error) {
	st, err := PluginInvoiceStatus(ctx, tx, in.Company, id)
	if err != nil {
		return PostedInvoice{}, err
	}
	if st.Status == "cancelled" {
		return PostedInvoice{}, refuse("cancelled", "This request already posted an invoice that is now cancelled.")
	}
	if st.Status != "posted" {
		return PostedInvoice{}, refuse("not_posted", "This request belongs to an invoice that is not posted.")
	}
	return PostedInvoice{ID: st.ID, Number: st.Number, Total: st.Total, Status: st.Status, Replay: true}, nil
}

func lookupPluginKey(ctx context.Context, tx pgx.Tx, in PluginInvoice) (PostedInvoice, bool, error) {
	var id, branch, customer, storedType uuid.UUID
	var number *string
	var totalText, status, treatment string
	var date time.Time
	err := tx.QueryRow(ctx, `
		SELECT id, branch_id, customer_id, business_type_id, invoice_no, total::text, status, invoice_date, tax_treatment
		  FROM sales_invoices WHERE idempotency_key = $1 AND company_id = $2`, in.IdempotencyKey, in.Company).
		Scan(&id, &branch, &customer, &storedType, &number, &totalText, &status, &date, &treatment)
	if errors.Is(err, pgx.ErrNoRows) {
		return PostedInvoice{}, false, nil
	}
	if err != nil {
		return PostedInvoice{}, false, err
	}
	day := in.Date
	if day.IsZero() {
		day = tax.Today()
	}
	want := strings.TrimSpace(in.TaxTreatment)
	if want == "" {
		want = "taxable"
	}
	typeID, err := resolvePluginType(ctx, tx, in)
	if err != nil {
		return PostedInvoice{}, false, err
	}
	if branch != in.Branch || customer != in.Customer || storedType != typeID || date.Format("2006-01-02") != day.Format("2006-01-02") || (treatment != want && !(want == "taxable" && treatment == "mixed")) {
		return PostedInvoice{}, false, refuse("idempotency_conflict", "This request identity already belongs to a different invoice.")
	}
	stored, err := loadPluginLineKeys(ctx, tx, id)
	if err != nil {
		return PostedInvoice{}, false, err
	}
	if !samePluginLines(stored, pluginLineKeys(in.Lines)) {
		return PostedInvoice{}, false, refuse("idempotency_conflict", "This request identity already belongs to a different invoice.")
	}
	if status == "cancelled" {
		return PostedInvoice{}, false, refuse("cancelled", "This request already posted an invoice that is now cancelled.")
	}
	if status != "posted" {
		return PostedInvoice{}, false, refuse("not_posted", "This request belongs to an invoice that is not posted.")
	}
	got := ""
	if number != nil {
		got = *number
	}
	total, _ := tax.ParseFixed(totalText, tax.ScaleMoney)
	return PostedInvoice{ID: id, Number: got, Total: total, Status: status, Replay: true}, true, nil
}

func loadPluginLineKeys(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]pluginLineKey, error) {
	rows, err := tx.Query(ctx, `SELECT item_id, (quantity * 1000)::bigint, (rate * 100)::bigint FROM sales_invoice_lines WHERE invoice_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pluginLineKey
	for rows.Next() {
		var l pluginLineKey
		var item *uuid.UUID
		if err := rows.Scan(&item, &l.Qty, &l.Rate); err != nil {
			return nil, err
		}
		if item != nil {
			l.Item = *item
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func samePluginLines(a, b []pluginLineKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func nilUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
