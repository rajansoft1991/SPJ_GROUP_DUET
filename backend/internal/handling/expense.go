package handling

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Expense bills (Rajan, 28 Dec): "Sari posting journal ke through nhi hogi ... expenses ka bhi bill
// generate kiya jayega aur uska posting uske ledger me hoga." Gang wages, truck hire and railway
// charges each become a posted purchase bill to the party (the gang, the transporter or truck owner,
// the railway) through the shared purchase, numbering, stock and ledger engines: the party's ledger
// is credited, the expense debited. The H&T entry keeps the bill's id.

type expenseLine struct {
	item     uuid.UUID
	desc     string
	qty      int64 // scale 3
	rate     int64 // paise
	unitText string
}

type expenseBill struct {
	branch, supplier uuid.UUID
	day              time.Time
	key              uuid.UUID // idempotency: one bill per H&T entry
	supplierRef      string    // shown as the party's bill number: the H&T entry number
	reference, notes string
	lines            []expenseLine
	// gst: "" or "forward" uses the expense item's GST rate; "none" charges none; "rcm" is a GTA's
	// service under reverse charge: 5%, recorded on the bill and paid by us, not owed to the party.
	gst string
}

// postExpenseBill posts the bill and answers its id, number and total.
func postExpenseBill(q *req, tx pgx.Tx, res string, b expenseBill) (uuid.UUID, string, int64, error) {
	var existing uuid.UUID
	var existingNo *string
	var existingTotal int64
	if err := tx.QueryRow(q.ctx, `SELECT id, bill_no, (total * 100)::bigint FROM purchase_bills WHERE company_id = $1 AND idempotency_key = $2`, q.company, b.key).
		Scan(&existing, &existingNo, &existingTotal); err == nil {
		no := ""
		if existingNo != nil {
			no = *existingNo
		}
		return existing, no, existingTotal, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", 0, err
	}
	var code, name, st, gstin, companyGSTIN string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start
		FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, b.branch).Scan(&code, &name, &st, &gstin, &companyGSTIN, &startMonth); err != nil {
		return uuid.Nil, "", 0, err
	}
	state := tax.BranchTaxState(st, gstin, companyGSTIN)
	if state == "" {
		return uuid.Nil, "", 0, problem(http.StatusConflict, "branch_state_missing", "Set the state of "+name+" in Administration › Branches first; its bills need it.")
	}
	typ, err := opscope.ResolveType(q.ctx, tx, q.perms, res, authz.Approve, b.branch, name, nil, nil, false)
	if err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := ledger.CheckOpen(q.ctx, tx, q.company, b.day); err != nil {
		return uuid.Nil, "", 0, err
	}
	var s struct {
		code, name, gstin, stateCode, email, phone string
		address                                    json.RawMessage
		active                                     bool
		creditDays                                 int
	}
	if err := tx.QueryRow(q.ctx, `SELECT code, name, COALESCE(gstin, ''), state_code, COALESCE(email, ''), COALESCE(phone, ''), COALESCE(address, '{}'), is_active, credit_days
		FROM suppliers WHERE id = $1 AND company_id = $2`, b.supplier, q.company).
		Scan(&s.code, &s.name, &s.gstin, &s.stateCode, &s.email, &s.phone, &s.address, &s.active, &s.creditDays); err != nil {
		return uuid.Nil, "", 0, problem(http.StatusConflict, "party_missing", "Link the party's supplier ledger in H&T masters first.")
	}
	if !s.active {
		return uuid.Nil, "", 0, problem(http.StatusConflict, "party_inactive", s.name+" is marked inactive; its bill cannot be posted.")
	}
	snapshot, _ := json.Marshal(map[string]any{"id": b.supplier, "code": s.code, "name": s.name, "gstin": s.gstin, "stateCode": s.stateCode,
		"state": tax.StateName(s.stateCode), "address": s.address, "email": s.email, "phone": s.phone})
	pos := s.stateCode
	if pos == "" || pos == "96" {
		pos = state
	}
	intra := pos == state
	type line struct {
		expenseLine
		hsn, unit string
		gst       int64
		l         tax.Line
	}
	var lines []line
	var tl []tax.Line
	for _, x := range b.lines {
		var ln line
		ln.expenseLine = x
		var kind string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(hsn_code, ''), unit, (gst_rate * 100)::bigint, kind, is_active FROM items WHERE id = $1 AND company_id = $2`, x.item, q.company).
			Scan(&ln.hsn, &ln.unit, &ln.gst, &kind, &active); err != nil || kind != "service" || !active {
			return uuid.Nil, "", 0, problem(http.StatusConflict, "expense_item", "Choose active service items for H&T expenses in H&T masters.")
		}
		if ln.hsn == "" {
			return uuid.Nil, "", 0, problem(http.StatusConflict, "sac_missing", "Give the expense item of "+x.desc+" its SAC code first.")
		}
		if x.unitText != "" {
			ln.unit = x.unitText
		}
		if len([]rune(ln.desc)) > 200 {
			ln.desc = string([]rune(ln.desc)[:200])
		}
		switch b.gst {
		case "none":
			ln.gst = 0
		case "rcm":
			ln.gst = 500
		}
		ln.l = tax.ComputeLineOn(b.day, x.qty, x.rate, 0, ln.gst, intra)
		tl = append(tl, ln.l)
		lines = append(lines, ln)
	}
	if len(lines) == 0 {
		return uuid.Nil, "", 0, problem(http.StatusConflict, "nothing_to_post", "There is nothing to bill.")
	}
	rc := b.gst == "rcm"
	t := tax.ComputeTotalsRC(tl, rc)
	fy := tax.FiscalYear(b.day, startMonth)
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_date, supplier_id, supplier, supplier_invoice_no, supplier_invoice_date,
		       supplier_invoice_fy, due_date, place_of_supply, supply_type, reverse_charge, reference, notes, subtotal, cgst, sgst, igst, round_off, total,
		       idempotency_key, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $5, $9, $10, $11, $12, $23, NULLIF($13, ''), NULLIF($14, ''), $15::numeric, $16::numeric, $17::numeric,
		        $18::numeric, $19::numeric, $20::numeric, $21, $22)`,
		id, q.company, b.branch, typ, b.day, b.supplier, snapshot, b.supplierRef, fy, b.day.AddDate(0, 0, s.creditDays), pos, supply(intra), b.reference, b.notes,
		tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total), b.key, q.p.UserID, rc); err != nil {
		return uuid.Nil, "", 0, err
	}
	for n, x := range lines {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO purchase_bill_lines (bill_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, 0, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14::numeric, $15::numeric)`,
			id, n+1, q.company, x.item, x.desc, x.hsn, tax.FormatFixed(x.qty, tax.ScaleQty), x.unit, tax.Money(x.rate),
			tax.Money(x.l.Taxable), tax.FormatFixed(x.gst, tax.ScalePct), tax.Money(x.l.CGST), tax.Money(x.l.SGST), tax.Money(x.l.IGST), tax.Money(x.l.Total)); err != nil {
			return uuid.Nil, "", 0, err
		}
	}
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		q.company, b.branch, ledger.SourcePurchase, fy); err != nil {
		return uuid.Nil, "", 0, err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1 WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		q.company, b.branch, ledger.SourcePurchase, fy).Scan(&n); err != nil {
		return uuid.Nil, "", 0, err
	}
	number, err := codes.IssueNumber(code, "PI", fy, n, b.day, fmt.Sprintf("%s/PB/%s/%04d", code, fy, n))
	if err != nil {
		return uuid.Nil, "", 0, problem(http.StatusConflict, "number_refused", err.Error())
	}
	if _, err := tx.Exec(q.ctx, `UPDATE purchase_bills SET status = 'posted', bill_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := stock.PurchaseBill(q.ctx, tx, id, q.p.UserID, false); err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := stock.PlacePurchaseMoves(q.ctx, tx, id); err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := ledger.PurchaseBill(q.ctx, tx, id, q.p.UserID); err != nil {
		return uuid.Nil, "", 0, err
	}
	q.audit(tx, "expense_bill_posted", "purchase_bill", id.String(), map[string]any{"number": number, "party": s.name, "total": tax.Money(t.Total), "entry": b.supplierRef})
	return id, number, t.Total, nil
}

// cancelExpenseBill cancels the purchase bill an H&T entry posted, reversed on the cancel date
// (Rajan's D1). A bill already paid, or reduced by a note, is refused: undo those first.
func cancelExpenseBill(q *req, tx pgx.Tx, bill uuid.UUID, reason string) error {
	var status string
	if err := tx.QueryRow(q.ctx, `SELECT status FROM purchase_bills WHERE id = $1 FOR UPDATE`, bill).Scan(&status); err != nil {
		return err
	}
	if status == "cancelled" {
		return nil
	}
	if paid, err := ledger.Settled(q.ctx, tx, bill); err != nil {
		return err
	} else if len(paid) > 0 {
		return problem(http.StatusConflict, "has_payments", "Payments settle part of this bill ("+strings.Join(paid, ", ")+"). Cancel them, or allocate them elsewhere, first.")
	}
	if notes, err := ledger.Notes(q.ctx, tx, bill); err != nil {
		return err
	} else if len(notes) > 0 {
		return problem(http.StatusConflict, "has_notes", "Approved notes reduce this bill ("+strings.Join(notes, ", ")+"). Cancel them first.")
	}
	if _, err := tx.Exec(q.ctx, `UPDATE purchase_bills SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3, version = version + 1 WHERE id = $1`,
		bill, q.p.UserID, reason); err != nil {
		return err
	}
	if err := stock.PurchaseBill(q.ctx, tx, bill, q.p.UserID, true); err != nil {
		return err
	}
	n := time.Now().In(ist)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	return ledger.ReverseOn(q.ctx, tx, ledger.SourcePurchase, bill, q.p.UserID, reason, &today)
}

func supply(intra bool) string {
	if intra {
		return "intra"
	}
	return "inter"
}

// entryKey is the idempotency key of the bill an H&T entry posts.
func entryKey(kind string, id uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("spjerp.handling."+kind+":"+id.String()))
}
