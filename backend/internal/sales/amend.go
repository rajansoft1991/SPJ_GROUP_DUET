package sales

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/einvoice"
	"spjerp/internal/ledger"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// AmendLine is one corrected line of a posted sales invoice. The item stays; quantity and rate may change.
type AmendLine struct {
	ItemID uuid.UUID
	Qty    int64 // thousandths
	Rate   int64 // paise
}

// AmendSalesInvoice corrects a posted invoice in place. The id, number, date and party stay.
func AmendSalesInvoice(ctx context.Context, tx pgx.Tx, id uuid.UUID, lines []AmendLine, meta ledger.AmendMeta) (ledger.Amendment, error) {
	if prior, ok, err := ledger.PriorAmendment(ctx, tx, meta, "sales.invoice", id, lines); err != nil || ok {
		return prior, err
	}
	if len(lines) == 0 {
		return ledger.Amendment{}, refuse("validation", "The corrected invoice needs at least one line.")
	}
	var status string
	var version int
	var customer, branch uuid.UUID
	var date, due time.Time
	var number, supply, treatment string
	var reverse bool
	var paid, credited, oldTotal int64
	err := tx.QueryRow(ctx, `
		SELECT status, version, customer_id, branch_id, invoice_date, due_date, COALESCE(invoice_no, ''),
		       (amount_paid * 100)::bigint, (amount_credited * 100)::bigint, supply_type,
		       tax_treatment, reverse_charge, (total * 100)::bigint
		  FROM sales_invoices WHERE id = $1 AND company_id = $2 AND deleted_at IS NULL FOR UPDATE`, id, meta.Company).
		Scan(&status, &version, &customer, &branch, &date, &due, &number, &paid, &credited, &supply, &treatment, &reverse, &oldTotal)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Amendment{}, refuse("not_found", "That invoice is not in this company.")
	}
	if err != nil {
		return ledger.Amendment{}, err
	}
	if status == "cancelled" {
		return ledger.Amendment{}, refuse("cancelled", "A cancelled invoice cannot be corrected.")
	}
	if status != "posted" {
		return ledger.Amendment{}, refuse("not_posted", "Only a posted invoice can be corrected.")
	}
	if version != meta.ExpectedVersion {
		return ledger.Amendment{}, refuse("stale", "This invoice changed since it was read.")
	}
	if err := ledger.CheckOpen(ctx, tx, meta.Company, date); err != nil {
		return ledger.Amendment{}, err
	}
	if irn, err := einvoice.Active(ctx, tx, einvoice.DocInvoice, id); err != nil {
		return ledger.Amendment{}, err
	} else if irn != "" {
		return ledger.Amendment{}, refuse("einvoice_active", "This invoice has an e-invoice on the GST portal. Cancel the e-invoice before correcting it.")
	}
	if ewb, err := einvoice.ActiveEWB(ctx, tx, einvoice.DocInvoice, id); err != nil {
		return ledger.Amendment{}, err
	} else if ewb != "" {
		return ledger.Amendment{}, refuse("ewaybill_active", "This invoice has e-way bill "+ewb+". Cancel the e-way bill before correcting it.")
	}
	stored, err := loadAmendLines(ctx, tx, id)
	if err != nil {
		return ledger.Amendment{}, err
	}
	if len(stored) != len(lines) {
		return ledger.Amendment{}, refuse("unsupported", "A correction keeps the same items. Change quantity or rate only.")
	}
	before, err := invoiceSnapshot(ctx, tx, id)
	if err != nil {
		return ledger.Amendment{}, err
	}
	intra := supply == "intra"
	type built struct {
		stored amendStored
		qty    int64
		rate   int64
		amt    tax.Line
	}
	var out []built
	var taxLines []tax.Line
	zeroTax := reverse || treatment == "bill_of_supply" || treatment == "exempt"
	for i, l := range lines {
		if l.ItemID == uuid.Nil || l.Qty <= 0 || l.Rate < 0 {
			return ledger.Amendment{}, refuse("validation", "Each line needs an item, a quantity and a rate.")
		}
		if stored[i].item != l.ItemID {
			return ledger.Amendment{}, refuse("unsupported", "A correction keeps the same items. Change quantity or rate only.")
		}
		gst := stored[i].gst
		if treatment == "bill_of_supply" || treatment == "exempt" {
			gst = 0
		}
		amt := tax.ComputeLineOn(date, l.Qty, l.Rate, stored[i].disc, gst, intra)
		if zeroTax {
			amt.CGST, amt.SGST, amt.IGST = 0, 0, 0
			amt.Total = amt.Taxable
		}
		out = append(out, built{stored: stored[i], qty: l.Qty, rate: l.Rate, amt: amt})
		taxLines = append(taxLines, amt)
	}
	totals := tax.ComputeTotalsRC(taxLines, zeroTax)
	if paid+credited > totals.Total {
		return ledger.Amendment{}, refuse("over_settled", "Receipts or notes already settle more than the corrected total.")
	}
	if CreditBill(date, due) && totals.Total > oldTotal {
		hold, err := PartyCreditHold(ctx, tx, meta.Company, customer, date, totals.Total-oldTotal, id, true)
		if err != nil {
			return ledger.Amendment{}, err
		}
		if hold != "" {
			return ledger.Amendment{}, refuse("party_held", hold)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sales_invoice_lines WHERE invoice_id = $1`, id); err != nil {
		return ledger.Amendment{}, err
	}
	for i, l := range out {
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total, tax_treatment, gst_supply)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, $10::numeric, $11::numeric, $12::numeric,
			        $13::numeric, $14::numeric, $15::numeric, $16::numeric, $17, $18)`,
			id, i+1, meta.Company, l.stored.item, l.stored.desc, l.stored.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), l.stored.unit, tax.Money(l.rate),
			tax.FormatFixed(l.stored.disc, tax.ScalePct), tax.Money(l.amt.Taxable), tax.FormatFixed(l.stored.gst, tax.ScalePct),
			tax.Money(l.amt.CGST), tax.Money(l.amt.SGST), tax.Money(l.amt.IGST), tax.Money(lineTotal(l.amt, zeroTax)),
			l.stored.treatment, l.stored.supply); err != nil {
			return ledger.Amendment{}, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sales_invoices SET subtotal = $2::numeric, cgst = $3::numeric, sgst = $4::numeric, igst = $5::numeric,
		       round_off = $6::numeric, total = $7::numeric, version = version + 1, updated_by = $8, updated_at = now()
		 WHERE id = $1`, id, tax.Money(totals.Subtotal), tax.Money(totals.CGST), tax.Money(totals.SGST), tax.Money(totals.IGST),
		tax.Money(totals.RoundOff), tax.Money(totals.Total), meta.User); err != nil {
		return ledger.Amendment{}, err
	}
	changed, err := stock.ReplaceSalesInvoiceMoves(ctx, tx, id, meta.User)
	if err != nil {
		return ledger.Amendment{}, err
	}
	if err := ledger.ReplaceSalesInvoiceJournal(ctx, tx, id, meta.User); err != nil {
		return ledger.Amendment{}, err
	}
	for _, c := range changed {
		if c.DocType == stock.DocSales && c.DocID != id {
			if err := ledger.ReplaceSalesInvoiceJournal(ctx, tx, c.DocID, meta.User); err != nil {
				return ledger.Amendment{}, err
			}
		}
	}
	after, err := invoiceSnapshot(ctx, tx, id)
	if err != nil {
		return ledger.Amendment{}, err
	}
	after["number"] = number
	after["customerId"] = customer
	after["branchId"] = branch
	return ledger.RecordAmendment(ctx, tx, meta, "sales.invoice", id, before, after, lines)
}

type amendStored struct {
	item      uuid.UUID
	desc      string
	hsn       string
	unit      string
	disc      int64
	gst       int64
	treatment string
	supply    string
}

func loadAmendLines(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]amendStored, error) {
	rows, err := tx.Query(ctx, `
		SELECT item_id, description, COALESCE(hsn_code, ''), unit, (discount_pct * 100)::bigint, (gst_rate * 100)::bigint,
		       tax_treatment, gst_supply
		  FROM sales_invoice_lines WHERE invoice_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []amendStored
	for rows.Next() {
		var l amendStored
		var item *uuid.UUID
		if err := rows.Scan(&item, &l.desc, &l.hsn, &l.unit, &l.disc, &l.gst, &l.treatment, &l.supply); err != nil {
			return nil, err
		}
		if item == nil {
			return nil, refuse("unsupported", "A line without an item cannot be corrected in place.")
		}
		l.item = *item
		out = append(out, l)
	}
	return out, rows.Err()
}

func invoiceSnapshot(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var number, date, total, status string
	var version int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(invoice_no, ''), invoice_date::text, total::text, status, version FROM sales_invoices WHERE id = $1`, id).
		Scan(&number, &date, &total, &status, &version); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT line_no, item_id, quantity::text, rate::text, total::text, tax_treatment FROM sales_invoice_lines WHERE invoice_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []map[string]any
	for rows.Next() {
		var n int
		var item uuid.UUID
		var qty, rate, lineTotal, treatment string
		if err := rows.Scan(&n, &item, &qty, &rate, &lineTotal, &treatment); err != nil {
			return nil, err
		}
		lines = append(lines, map[string]any{"line": n, "item": item, "qty": qty, "rate": rate, "total": lineTotal, "treatment": treatment})
	}
	return map[string]any{"number": number, "date": date, "total": total, "status": status, "version": version, "lines": lines}, rows.Err()
}
