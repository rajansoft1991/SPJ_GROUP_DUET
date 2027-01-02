// Package ledger posts documents to the general ledger. Every document that changes the books calls
// it in the same transaction as its approval, and again when it is cancelled, so the books and the
// documents never disagree. Entries are only ever added: a cancellation adds an entry with the
// opposite lines of the original, dated like it, and marks the original cancelled.
//
// Inventory is perpetual. A purchase bill's goods go to Stock in hand at their taxable value; a sales
// invoice moves the cost of its goods (the item's purchase price when the invoice is approved) from
// Stock in hand to Cost of goods sold; adjustments write stock up or down; a transfer moves stock
// between branches through an inter-branch account, so each branch's books balance on their own.
//
// The chart of accounts is created for a company the first time it is needed. The accounts that
// postings use carry a system key; their group cannot change and they cannot be closed.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/tax"
)

// Sources of journal entries. All but Manual match the permission resource of the document posted.
const (
	SourceManual     = "manual"
	SourceSales      = "sales.invoice"
	SourcePurchase   = "purchase.bill"
	SourceAdjustment = "inventory.stock_adjustment"
	SourceTransfer   = "inventory.stock_transfer"
	// SourceTransferReceipt is the receiving branch confirming that the goods of a transfer arrived.
	SourceTransferReceipt = "inventory.stock_transfer_receipt"
	SourcePayment         = "finance.payment"
	SourceClosing         = "finance.closing"
	SourceCreditNote      = "sales.credit_note"
	SourceDebitNote       = "purchase.debit_note"
	SourceReceipt         = "purchase.goods_receipt"
	SourceChallan         = "sales.delivery_challan"
	SourcePayroll         = "payroll.run"
	SourceProduction      = "manufacturing.production_order"
	SourcePOSSale         = "pos.sale"
	SourcePOSSession      = "pos.session"
	SourcePOSReturn       = "pos.return"
	SourceAllocation      = "finance.allocation"
)

// Group is a fixed heading of the chart of accounts.
type Group struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Nature string `json:"nature"` // asset | liability | equity | income | expense
}

// Groups in the order the chart and the statements show them.
var Groups = []Group{
	{"fixed_assets", "Fixed assets", "asset"},
	{"cash_bank", "Cash and bank", "asset"},
	{"receivables", "Trade receivables", "asset"},
	{"stock", "Stock in hand", "asset"},
	{"tax_assets", "GST input credit", "asset"},
	{"current_assets", "Other current assets", "asset"},
	{"capital", "Capital and reserves", "equity"},
	{"loans", "Loans", "liability"},
	{"payables", "Trade payables", "liability"},
	{"tax_liabilities", "GST and duties payable", "liability"},
	{"current_liabilities", "Other current liabilities", "liability"},
	{"sales", "Revenue from operations", "income"},
	{"other_income", "Other income", "income"},
	{"direct_expenses", "Cost of sales", "expense"},
	{"indirect_expenses", "Operating expenses", "expense"},
}

// GroupOf finds a group by code.
func GroupOf(code string) (Group, bool) {
	for _, g := range Groups {
		if g.Code == code {
			return g, true
		}
	}
	return Group{}, false
}

// DebitNature: the natures whose balance normally sits on the debit side.
func DebitNature(nature string) bool { return nature == "asset" || nature == "expense" }

// System keys of the accounts postings use.
const (
	KeyCash              = "cash"
	KeyBank              = "bank"
	KeyReceivables       = "receivables"
	KeyInventory         = "inventory"
	KeyGoodsInTransit    = "goods_in_transit"
	KeyInputCGST         = "input_cgst"
	KeyInputSGST         = "input_sgst"
	KeyInputIGST         = "input_igst"
	KeyInputVAT          = "input_vat"
	KeyInputCST          = "input_cst"
	KeyBranchTransfers   = "branch_transfers"
	KeyOpening           = "opening"
	KeyPayables          = "payables"
	KeyGoodsNotBilled    = "goods_not_billed"
	KeyGoodsDelivered    = "goods_delivered"
	KeyOutputCGST        = "output_cgst"
	KeyOutputSGST        = "output_sgst"
	KeyOutputIGST        = "output_igst"
	KeyOutputVAT         = "output_vat"
	KeyOutputCST         = "output_cst"
	KeyRCMPayable        = "rcm_payable"
	KeySalesGoods        = "sales_goods"
	KeySalesServices     = "sales_services"
	KeyCOGS              = "cogs"
	KeyStockDifferences  = "stock_differences"
	KeyStockLosses       = "stock_losses"
	KeyPurchaseExpenses  = "purchase_expenses"
	KeyRoundOff          = "round_off"
	KeyRetained          = "retained_earnings"
	KeySalaries          = "salaries"
	KeyEmployerContrib   = "employer_contributions"
	KeySalariesPayable   = "salaries_payable"
	KeyPFPayable         = "pf_payable"
	KeyESIPayable        = "esi_payable"
	KeyPTPayable         = "pt_payable"
	KeyTDSPayable        = "tds_payable"
	KeyTDSReceivable     = "tds_receivable"
	KeySalaryAdvances    = "salary_advances"
	KeyOverheadsAbsorbed = "overheads_absorbed"
	KeyPOSClearing       = "pos_clearing"
	KeyCashDifferences   = "cash_differences"
)

// PartyType of the control accounts whose lines carry a customer or supplier.
func PartyType(systemKey string) string {
	switch systemKey {
	case KeyReceivables:
		return "customer"
	case KeyPayables:
		return "supplier"
	}
	return ""
}

type chartAccount struct{ code, name, group, key string }

// StandardChart is the chart every company starts with, numbered 1 assets, 2 liabilities,
// 3 capital, 4 income, 5 expenses.
var StandardChart = []chartAccount{
	{"1100", "Cash in hand", "cash_bank", KeyCash},
	{"1110", "Bank account", "cash_bank", KeyBank},
	{"1120", "Card and UPI receipts to settle", "cash_bank", KeyPOSClearing},
	{"1200", "Trade receivables", "receivables", KeyReceivables},
	{"1300", "Stock in hand", "stock", KeyInventory},
	{"1310", "Goods in transit", "stock", KeyGoodsInTransit},
	{"1320", "Goods delivered, not billed", "stock", KeyGoodsDelivered},
	{"1400", "Input CGST", "tax_assets", KeyInputCGST},
	{"1401", "Input SGST", "tax_assets", KeyInputSGST},
	{"1402", "Input IGST", "tax_assets", KeyInputIGST},
	{"1403", "Input VAT", "tax_assets", KeyInputVAT},
	{"1404", "Input CST", "tax_assets", KeyInputCST},
	{"1410", "TDS receivable", "tax_assets", KeyTDSReceivable},
	{"1500", "Advances and deposits", "current_assets", ""},
	{"1510", "Inter-branch stock transfers", "current_assets", KeyBranchTransfers},
	{"1520", "Salary advances", "current_assets", KeySalaryAdvances},
	{"1600", "Furniture and equipment", "fixed_assets", ""},
	{"2100", "Trade payables", "payables", KeyPayables},
	{"2110", "Goods received, not billed", "current_liabilities", KeyGoodsNotBilled},
	{"2200", "Output CGST", "tax_liabilities", KeyOutputCGST},
	{"2201", "Output SGST", "tax_liabilities", KeyOutputSGST},
	{"2202", "Output IGST", "tax_liabilities", KeyOutputIGST},
	{"2203", "Output VAT", "tax_liabilities", KeyOutputVAT},
	{"2204", "Output CST", "tax_liabilities", KeyOutputCST},
	{"2210", "GST payable under reverse charge", "tax_liabilities", KeyRCMPayable},
	{"2300", "Expenses payable", "current_liabilities", ""},
	{"2310", "Salaries payable", "current_liabilities", KeySalariesPayable},
	{"2320", "PF payable", "current_liabilities", KeyPFPayable},
	{"2321", "ESI payable", "current_liabilities", KeyESIPayable},
	{"2322", "Professional tax payable", "tax_liabilities", KeyPTPayable},
	{"2323", "TDS payable", "tax_liabilities", KeyTDSPayable},
	{"2400", "Loans", "loans", ""},
	{"3000", "Capital account", "capital", ""},
	{"3100", "Opening balances", "capital", KeyOpening},
	{"3200", "Reserves and surplus", "capital", KeyRetained},
	{"4000", "Sales of goods", "sales", KeySalesGoods},
	{"4010", "Sales of services", "sales", KeySalesServices},
	{"4900", "Other income", "other_income", ""},
	{"5000", "Cost of goods sold", "direct_expenses", KeyCOGS},
	{"5010", "Stock differences", "direct_expenses", KeyStockDifferences},
	{"5020", "Stock losses", "direct_expenses", KeyStockLosses},
	{"5030", "Production overheads absorbed", "direct_expenses", KeyOverheadsAbsorbed},
	{"5100", "Purchased services and expenses", "indirect_expenses", KeyPurchaseExpenses},
	{"5200", "Rent", "indirect_expenses", ""},
	{"5210", "Salaries and wages", "indirect_expenses", KeySalaries},
	{"5220", "Electricity and utilities", "indirect_expenses", ""},
	{"5230", "Office and administration", "indirect_expenses", ""},
	{"5240", "Employer PF and ESI contributions", "indirect_expenses", KeyEmployerContrib},
	{"5900", "Round off", "indirect_expenses", KeyRoundOff},
	{"5910", "Cash short and excess", "indirect_expenses", KeyCashDifferences},
}

// EnsureChart adds the standard accounts a company does not have yet. Accounts are matched by
// code and by system key, so renamed or renumbered accounts are kept as they are.
func EnsureChart(ctx context.Context, tx pgx.Tx, companyID uuid.UUID) error {
	for _, a := range StandardChart {
		g, _ := GroupOf(a.group)
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, '')) ON CONFLICT DO NOTHING`,
			id, companyID, a.code, a.name, a.group, g.Nature, a.key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 || a.key == "" {
			continue
		}
		// A company that has used the standard code for an account of its own still needs the
		// account postings rely on: it gets the code with -S added.
		if _, err := tx.Exec(ctx, `
			INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key)
			SELECT $1, $2, $3 || '-S', $4, $5, $6, $7
			 WHERE NOT EXISTS (SELECT 1 FROM accounts WHERE company_id = $2 AND system_key = $7)
			ON CONFLICT DO NOTHING`, id, companyID, a.code, a.name, a.group, g.Nature, a.key); err != nil {
			return err
		}
	}
	return nil
}

// accountIDs maps system keys to the company's accounts, creating the chart if a key is missing.
func accountIDs(ctx context.Context, tx pgx.Tx, companyID uuid.UUID) (map[string]uuid.UUID, error) {
	load := func() (map[string]uuid.UUID, error) {
		rows, err := tx.Query(ctx, `SELECT system_key, id FROM accounts WHERE company_id = $1 AND system_key IS NOT NULL`, companyID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		m := map[string]uuid.UUID{}
		for rows.Next() {
			var k string
			var id uuid.UUID
			if err := rows.Scan(&k, &id); err != nil {
				return nil, err
			}
			m[k] = id
		}
		return m, rows.Err()
	}
	m, err := load()
	if err != nil {
		return nil, err
	}
	for _, a := range StandardChart {
		if _, ok := m[a.key]; a.key != "" && !ok {
			if err := EnsureChart(ctx, tx, companyID); err != nil {
				return nil, err
			}
			return load()
		}
	}
	return m, nil
}

// line is one side of a posting, in paise. A negative amount goes to the other side.
type line struct {
	key       string
	account   uuid.UUID // set instead of key for an account chosen by the user (a bank account)
	branch    uuid.UUID
	partyType string
	partyID   *uuid.UUID
	debit     int64
	credit    int64
	narration string
}

func dr(key string, branch uuid.UUID, amount int64) line {
	return line{key: key, branch: branch, debit: amount}
}

func cr(key string, branch uuid.UUID, amount int64) line {
	return line{key: key, branch: branch, credit: amount}
}

func (l line) party(kind string, id uuid.UUID, name string) line {
	l.partyType, l.partyID, l.narration = kind, &id, name
	return l
}

type entry struct {
	company, branch uuid.UUID
	toBranch        *uuid.UUID
	source          string
	sourceID        uuid.UUID
	number          string
	date            time.Time
	narration       string
	lines           []line
}

func nilUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// ErrUnbalanced means a posting's debits and credits differ: a bug, never a user's mistake.
var ErrUnbalanced = errors.New("ledger: posting does not balance")

// ClosedError refuses a new posting that uses a group ledger closed for this company or branch.
type ClosedError struct{ Msg string }

func (e *ClosedError) Error() string { return e.Msg }

// LockedError refuses a posting or a cancellation dated in a closed financial year.
type LockedError struct{ Through time.Time }

func (e *LockedError) Error() string {
	return fmt.Sprintf("The books are closed up to %s, so nothing dated on or before that day can be posted or cancelled. "+
		"Use a later date, or reopen that year first.", e.Through.Format("2 Jan 2006"))
}

// LockDate is the last day of the latest closed financial year, or nil while no year is closed.
func LockDate(ctx context.Context, tx pgx.Tx, company uuid.UUID) (*time.Time, error) {
	var d *time.Time
	err := tx.QueryRow(ctx, `SELECT max(end_date) FROM fiscal_closings WHERE company_id = $1 AND reopened_at IS NULL`, company).Scan(&d)
	return d, err
}

// CheckOpen refuses a date on or before the end of the latest closed year, a date whose
// financial year has not been started, and a date outside the working year named on the request.
func CheckOpen(ctx context.Context, tx pgx.Tx, company uuid.UUID, date time.Time) error {
	d, err := LockDate(ctx, tx, company)
	if err != nil {
		return err
	}
	if d != nil && !date.After(*d) {
		return &LockedError{Through: *d}
	}
	return CheckYear(ctx, tx, company, date)
}

// post writes an approved document's entry. A document whose lines are all zero posts nothing.
func post(ctx context.Context, tx pgx.Tx, e entry, userID uuid.UUID) error {
	if err := knownSource(ctx, tx, e.source); err != nil {
		return err
	}
	if err := CheckOpen(ctx, tx, e.company, e.date); err != nil {
		return err
	}
	var lines []line
	var debits, credits int64
	for _, l := range e.lines {
		net := l.debit - l.credit
		switch {
		case net == 0:
			continue
		case net > 0:
			l.debit, l.credit = net, 0
		default:
			l.debit, l.credit = 0, -net
		}
		debits += l.debit
		credits += l.credit
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return nil
	}
	if debits != credits {
		return fmt.Errorf("%w: %s %s debits %d credits %d", ErrUnbalanced, e.source, e.number, debits, credits)
	}
	accounts, err := accountIDs(ctx, tx, e.company)
	if err != nil {
		return err
	}
	used := make([]uuid.UUID, 0, len(lines))
	for _, l := range lines {
		acc, ok := l.account, l.account != uuid.Nil
		if !ok {
			acc, ok = accounts[l.key]
		}
		if !ok {
			return fmt.Errorf("ledger: the chart of accounts has no %q account", l.key)
		}
		used = append(used, acc)
	}
	var at *uuid.UUID
	if e.branch != uuid.Nil {
		branch := e.branch
		at = &branch
	}
	if msg, err := HoldClosedLedgers(ctx, tx, e.company, at, used); err != nil {
		return err
	} else if msg != "" {
		return &ClosedError{Msg: msg}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO journal_entries (id, company_id, branch_id, to_branch_id, source, source_id, entry_no, entry_date, narration,
		                             total, status, created_by, posted_by, posted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, 'posted', $11, $11, now())`,
		id, e.company, nilUUID(e.branch), e.toBranch, e.source, e.sourceID, e.number, e.date, e.narration, tax.Money(debits), userID); err != nil {
		return err
	}
	for i, l := range lines {
		acc, ok := l.account, l.account != uuid.Nil
		if !ok {
			acc, ok = accounts[l.key]
		}
		if !ok {
			return fmt.Errorf("ledger: the chart of accounts has no %q account", l.key)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, debit, credit, narration)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8::numeric, $9::numeric, NULLIF($10, ''))`,
			id, i+1, e.company, nilUUID(l.branch), acc, l.partyType, l.partyID, tax.Money(l.debit), tax.Money(l.credit), l.narration); err != nil {
			return err
		}
	}
	return nil
}

// Reverse cancels the entry a document posted: the original is marked cancelled and an entry with
// its lines on the opposite sides is added, dated like it. It reverses exactly what was posted, even
// if prices have changed since. A document that posted nothing reverses nothing.
func Reverse(ctx context.Context, tx pgx.Tx, source string, sourceID, userID uuid.UUID, reason string) error {
	return ReverseOn(ctx, tx, source, sourceID, userID, reason, nil)
}

// ReverseOn is Reverse with the reversal dated on, the day the cancellation takes effect (a cheque
// bounce, OD6), instead of the original date; nil keeps the original date. The period lock and
// working year are checked on that day, so a reversal dated in an open year is accepted even when
// the original year is closed.
func ReverseOn(ctx context.Context, tx pgx.Tx, source string, sourceID, userID uuid.UUID, reason string, on *time.Time) error {
	var orig uuid.UUID
	err := tx.QueryRow(ctx, `
		UPDATE journal_entries SET status = 'cancelled', cancelled_by = $3, cancelled_at = now(), cancel_reason = $4,
		       version = version + 1
		 WHERE source = $1 AND source_id = $2 AND reversal_of IS NULL AND status = 'posted' RETURNING id`,
		source, sourceID, userID, reason).Scan(&orig)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return ReverseEntryOn(ctx, tx, orig, userID, on)
}

// ReverseEntry adds the entry that undoes orig: same date, number and branches, sides swapped.
func ReverseEntry(ctx context.Context, tx pgx.Tx, orig, userID uuid.UUID) error {
	return ReverseEntryOn(ctx, tx, orig, userID, nil)
}

// ReverseEntryOn is ReverseEntry dated on; nil keeps the original date.
func ReverseEntryOn(ctx context.Context, tx pgx.Tx, orig, userID uuid.UUID, on *time.Time) error {
	var company uuid.UUID
	var date time.Time
	if err := tx.QueryRow(ctx, `SELECT company_id, entry_date FROM journal_entries WHERE id = $1`, orig).Scan(&company, &date); err != nil {
		return err
	}
	if on != nil {
		date = *on
	}
	if err := CheckOpen(ctx, tx, company, date); err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO journal_entries (id, company_id, branch_id, to_branch_id, source, source_id, entry_no, entry_date, narration,
		                             reference, total, status, reversal_of, created_by, posted_by, posted_at, company_common, voucher_type)
		SELECT $1, company_id, branch_id, to_branch_id, source, source_id, entry_no, $4::date,
		       'Reversal: ' || narration, reference, total, 'posted', id, $3, $3, now(), company_common, voucher_type
		  FROM journal_entries WHERE id = $2`, id, orig, userID, date); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, party_type, party_id, debit, credit, narration)
		SELECT $1, line_no, company_id, branch_id, account_id, party_type, party_id, credit, debit, narration
		  FROM journal_lines WHERE entry_id = $2`, id, orig)
	return err
}

// SalesInvoice posts an approved invoice: the customer owes the total; sales, output GST and round
// off are credited; the cost of the goods moves from Stock in hand to Cost of goods sold, at the
// weighted average cost the stock ledger took them out at (so stock is moved before this posts).
func SalesInvoice(ctx context.Context, tx pgx.Tx, invoiceID, userID uuid.UUID) error {
	var e entry
	var customerID uuid.UUID
	var customer string
	var reverse bool
	var cgst, sgst, igst, roundOff, total, goods, services, cost, delivered int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.invoice_no, d.invoice_date, d.customer_id, COALESCE(d.customer->>'name', ''),
		       d.reverse_charge, (d.cgst * 100)::bigint, (d.sgst * 100)::bigint, (d.igst * 100)::bigint, (d.round_off * 100)::bigint, (d.total * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind IS DISTINCT FROM 'service'), 0) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind = 'service'), 0) * 100)::bigint,
		       (SELECT (COALESCE(-sum(m.value), 0) * 100)::bigint FROM stock_moves m
		         WHERE m.doc_type = 'sales.invoice' AND m.doc_id = d.id AND NOT m.reversal),
		       (SELECT (COALESCE(sum(l2.challan_cost), 0) * 100)::bigint
		          FROM sales_invoice_lines l2 WHERE l2.invoice_id = d.id)
		  FROM sales_invoices d
		  JOIN sales_invoice_lines l ON l.invoice_id = d.id
		  LEFT JOIN items i ON i.id = l.item_id
		 WHERE d.id = $1
		 GROUP BY d.id`, invoiceID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &customerID, &customer, &reverse, &cgst, &sgst, &igst, &roundOff, &total, &goods, &services, &cost, &delivered)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourceSales, invoiceID
	e.narration = fmt.Sprintf("Sales invoice %s to %s", e.number, customer)
	if reverse {
		e.narration += ", reverse charge"
		cgst, sgst, igst = 0, 0, 0
	}
	e.lines = []line{
		dr(KeyReceivables, b, total).party("customer", customerID, customer),
		cr(KeySalesGoods, b, goods),
		cr(KeySalesServices, b, services),
		cr(outCGST(e.date), b, cgst),
		cr(KeyOutputSGST, b, sgst),
		cr(outIGST(e.date), b, igst),
		cr(KeyRoundOff, b, roundOff),
		dr(KeyCOGS, b, cost+delivered),
		cr(KeyInventory, b, cost),
		cr(KeyGoodsDelivered, b, delivered),
	}
	return post(ctx, tx, e, userID)
}

// DeliveryChallan posts an approved challan: stock leaves at cost and waits in Goods delivered,
// not billed until the sales invoice. The invoice clears that account and does not move stock again.
func DeliveryChallan(ctx context.Context, tx pgx.Tx, challanID, userID uuid.UUID) error {
	var e entry
	var cost int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.challan_no, d.challan_date,
		       (SELECT (COALESCE(-sum(m.value), 0) * 100)::bigint FROM stock_moves m
		         WHERE m.doc_type = 'sales.delivery_challan' AND m.doc_id = d.id AND NOT m.reversal)
		  FROM delivery_challans d WHERE d.id = $1`, challanID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &cost)
	if err != nil {
		return err
	}
	e.source, e.sourceID = SourceChallan, challanID
	e.narration = fmt.Sprintf("Delivery challan %s", e.number)
	e.lines = []line{dr(KeyGoodsDelivered, e.branch, cost), cr(KeyInventory, e.branch, cost)}
	return post(ctx, tx, e, userID)
}

// outCGST and the matching helpers post VAT before 1 July 2017 and GST from that day.
// A VAT line stores the tax in the CGST amount; a CST line stores it in the IGST amount.
func outCGST(d time.Time) string {
	if tax.UsesGST(d) {
		return KeyOutputCGST
	}
	return KeyOutputVAT
}
func outIGST(d time.Time) string {
	if tax.UsesGST(d) {
		return KeyOutputIGST
	}
	return KeyOutputCST
}
func inCGST(d time.Time) string {
	if tax.UsesGST(d) {
		return KeyInputCGST
	}
	return KeyInputVAT
}
func inIGST(d time.Time) string {
	if tax.UsesGST(d) {
		return KeyInputIGST
	}
	return KeyInputCST
}

// Production posts a completed production order: the finished goods and any by-products come
// into Stock in hand at their cost, the components leave it at theirs, and the overhead added to the cost is credited to
// Production overheads absorbed, against the expenses (wages, power) already booked.
func Production(ctx context.Context, tx pgx.Tx, orderID, userID uuid.UUID) error {
	var e entry
	var item string
	var total, material, byproducts, overhead int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.order_no, d.order_date, i.name,
		       (d.total_cost * 100)::bigint, (d.material_cost * 100)::bigint, (d.byproduct_value * 100)::bigint
		  FROM production_orders d JOIN items i ON i.id = d.item_id
		 WHERE d.id = $1`, orderID).Scan(&e.company, &e.branch, &e.number, &e.date, &item, &total, &material, &byproducts)
	if err != nil {
		return err
	}
	overhead = total + byproducts - material
	b := e.branch
	e.source, e.sourceID = SourceProduction, orderID
	e.narration = fmt.Sprintf("Production order %s: %s", e.number, item)
	e.lines = []line{
		{key: KeyInventory, branch: b, debit: total, narration: "Finished goods made"},
		{key: KeyInventory, branch: b, debit: byproducts, narration: "By-products and scrap"},
		{key: KeyInventory, branch: b, credit: material, narration: "Components used"},
		cr(KeyOverheadsAbsorbed, b, overhead),
	}
	return post(ctx, tx, e, userID)
}

// POSSale posts a counter sale: the cash kept goes to Cash in hand and the UPI and card amounts to
// Card and UPI receipts to settle (cleared when the bank credits them); sales, output GST and
// round off are credited; the cost of the goods moves from Stock in hand to Cost of goods sold.
func POSSale(ctx context.Context, tx pgx.Tx, saleID, userID uuid.UUID) error {
	var e entry
	var cgst, sgst, igst, roundOff, cash, digital, goods, services, cost int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.sale_no, d.sale_date,
		       (d.cgst * 100)::bigint, (d.sgst * 100)::bigint, (d.igst * 100)::bigint, (d.round_off * 100)::bigint,
		       (d.cash * 100)::bigint, ((d.upi + d.card) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind IS DISTINCT FROM 'service'), 0) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind = 'service'), 0) * 100)::bigint,
		       (SELECT (COALESCE(-sum(m.value), 0) * 100)::bigint FROM stock_moves m
		         WHERE m.doc_type = 'pos.sale' AND m.doc_id = d.id AND NOT m.reversal)
		  FROM pos_sales d
		  JOIN pos_sale_lines l ON l.sale_id = d.id
		  LEFT JOIN items i ON i.id = l.item_id
		 WHERE d.id = $1
		 GROUP BY d.id`, saleID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &cgst, &sgst, &igst, &roundOff, &cash, &digital, &goods, &services, &cost)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourcePOSSale, saleID
	e.narration = "Counter sale " + e.number
	e.lines = []line{
		dr(KeyCash, b, cash),
		dr(KeyPOSClearing, b, digital),
		cr(KeySalesGoods, b, goods),
		cr(KeySalesServices, b, services),
		cr(KeyOutputCGST, b, cgst),
		cr(KeyOutputSGST, b, sgst),
		cr(KeyOutputIGST, b, igst),
		cr(KeyRoundOff, b, roundOff),
		dr(KeyCOGS, b, cost),
		cr(KeyInventory, b, cost),
	}
	return post(ctx, tx, e, userID)
}

// POSReturn posts goods taken back at the counter: sales and output GST are reduced by the part
// returned, the money goes back out of Cash in hand or Card and UPI receipts to settle, and the
// goods go back into Stock in hand at the cost the sale took them out at.
func POSReturn(ctx context.Context, tx pgx.Tx, returnID, userID uuid.UUID) error {
	var e entry
	var cgst, sgst, igst, roundOff, cash, digital, goods, services, cost int64
	var saleNo string
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.return_no, d.return_date, s.sale_no,
		       (d.cgst * 100)::bigint, (d.sgst * 100)::bigint, (d.igst * 100)::bigint, (d.round_off * 100)::bigint,
		       (d.cash * 100)::bigint, ((d.upi + d.card) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind IS DISTINCT FROM 'service'), 0) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind = 'service'), 0) * 100)::bigint,
		       (SELECT (COALESCE(sum(m.value), 0) * 100)::bigint FROM stock_moves m
		         WHERE m.doc_type = 'pos.return' AND m.doc_id = d.id AND NOT m.reversal)
		  FROM pos_returns d
		  JOIN pos_sales s ON s.id = d.sale_id
		  JOIN pos_return_lines l ON l.return_id = d.id
		  LEFT JOIN items i ON i.id = l.item_id
		 WHERE d.id = $1
		 GROUP BY d.id, s.sale_no`, returnID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &saleNo, &cgst, &sgst, &igst, &roundOff, &cash, &digital, &goods, &services, &cost)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourcePOSReturn, returnID
	e.narration = "Counter return " + e.number + " against sale " + saleNo
	e.lines = []line{
		dr(KeySalesGoods, b, goods),
		dr(KeySalesServices, b, services),
		dr(KeyOutputCGST, b, cgst),
		dr(KeyOutputSGST, b, sgst),
		dr(KeyOutputIGST, b, igst),
		dr(KeyRoundOff, b, roundOff),
		cr(KeyCash, b, cash),
		cr(KeyPOSClearing, b, digital),
		dr(KeyInventory, b, cost),
		cr(KeyCOGS, b, cost),
	}
	return post(ctx, tx, e, userID)
}

// POSSessionClose posts the difference found when a cash session is closed: cash short is an
// expense taken out of Cash in hand, cash over is put into it. A session that balances posts nothing.
func POSSessionClose(ctx context.Context, tx pgx.Tx, sessionID, userID uuid.UUID) error {
	var e entry
	var diff int64
	err := tx.QueryRow(ctx, `
		SELECT company_id, branch_id, session_no, (closed_at AT TIME ZONE 'Asia/Kolkata')::date, (difference * 100)::bigint
		  FROM pos_sessions WHERE id = $1 AND status = 'closed'`, sessionID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &diff)
	if err != nil || diff == 0 {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourcePOSSession, sessionID
	if diff < 0 {
		e.narration = "Cash short at closing of session " + e.number
		e.lines = []line{dr(KeyCashDifferences, b, -diff), cr(KeyCash, b, -diff)}
	} else {
		e.narration = "Cash over at closing of session " + e.number
		e.lines = []line{dr(KeyCash, b, diff), cr(KeyCashDifferences, b, diff)}
	}
	return post(ctx, tx, e, userID)
}

// PayrollRun posts an approved payroll run: gross salaries and the employer's PF and ESI are
// expenses; the net pay is owed to the employees, PF, ESI, professional tax and TDS (employee and
// employer shares) are owed to the authorities, and other deductions recover salary advances.
func PayrollRun(ctx context.Context, tx pgx.Tx, runID, userID uuid.UUID) error {
	var e entry
	var gross, pfEE, pfER, esiEE, esiER, pt, tds, other, net int64
	var period time.Time
	err := tx.QueryRow(ctx, `
		SELECT r.company_id, r.branch_id, r.run_no, r.pay_date, r.period,
		       (COALESCE(sum(p.gross), 0) * 100)::bigint, (COALESCE(sum(p.pf_employee), 0) * 100)::bigint,
		       (COALESCE(sum(p.pf_employer), 0) * 100)::bigint, (COALESCE(sum(p.esi_employee), 0) * 100)::bigint,
		       (COALESCE(sum(p.esi_employer), 0) * 100)::bigint, (COALESCE(sum(p.pt), 0) * 100)::bigint,
		       (COALESCE(sum(p.tds), 0) * 100)::bigint, (COALESCE(sum(p.other_deductions + p.recovery_deduction), 0) * 100)::bigint,
		       (COALESCE(sum(p.net), 0) * 100)::bigint
		  FROM payroll_runs r LEFT JOIN payslips p ON p.run_id = r.id
		 WHERE r.id = $1
		 GROUP BY r.id`, runID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &period, &gross, &pfEE, &pfER, &esiEE, &esiER, &pt, &tds, &other, &net)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourcePayroll, runID
	e.narration = fmt.Sprintf("Payroll %s for %s", e.number, period.Format("January 2006"))
	e.lines = []line{
		dr(KeySalaries, b, gross),
		dr(KeyEmployerContrib, b, pfER+esiER),
		cr(KeySalariesPayable, b, net),
		cr(KeyPFPayable, b, pfEE+pfER),
		cr(KeyESIPayable, b, esiEE+esiER),
		cr(KeyPTPayable, b, pt),
		cr(KeyTDSPayable, b, tds),
		cr(KeySalaryAdvances, b, other),
	}
	return post(ctx, tx, e, userID)
}

// GoodsReceipt posts an approved goods receipt: the goods go to Stock in hand at the order's rate,
// owed under Goods received, not billed until the supplier's bill arrives.
func GoodsReceipt(ctx context.Context, tx pgx.Tx, receiptID, userID uuid.UUID) error {
	var e entry
	var supplier, challan string
	var value int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.receipt_no, d.receipt_date, COALESCE(d.supplier->>'name', ''), COALESCE(d.challan_no, ''),
		       (COALESCE(sum(l.value) FILTER (WHERE i.kind = 'goods'), 0) * 100)::bigint
		  FROM goods_receipts d
		  JOIN goods_receipt_lines l ON l.receipt_id = d.id
		  JOIN items i ON i.id = l.item_id
		 WHERE d.id = $1
		 GROUP BY d.id`, receiptID).Scan(&e.company, &e.branch, &e.number, &e.date, &supplier, &challan, &value)
	if err != nil {
		return err
	}
	e.source, e.sourceID = SourceReceipt, receiptID
	e.narration = fmt.Sprintf("Goods receipt %s from %s", e.number, supplier)
	if challan != "" {
		e.narration += ", their challan " + challan
	}
	e.lines = []line{dr(KeyInventory, e.branch, value), cr(KeyGoodsNotBilled, e.branch, value)}
	return post(ctx, tx, e, userID)
}

// PurchaseBill posts an approved bill: goods go to Stock in hand, services and free-typed lines to
// Purchased services and expenses, GST to input credit, and the supplier is owed the total. Under
// reverse charge the GST is owed to the government instead, so it is credited to GST payable under
// reverse charge and left out of what the supplier is owed.
func PurchaseBill(ctx context.Context, tx pgx.Tx, billID, userID uuid.UUID) error {
	var e entry
	var supplierID uuid.UUID
	var supplier, invNo string
	var rc bool
	var taxDate time.Time
	var cgst, sgst, igst, roundOff, total, goods, other, received, tds int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.bill_no, d.bill_date, d.supplier_invoice_date, d.supplier_id, COALESCE(d.supplier->>'name', ''), d.supplier_invoice_no,
		       d.reverse_charge, (d.cgst * 100)::bigint, (d.sgst * 100)::bigint, (d.igst * 100)::bigint,
		       (d.round_off * 100)::bigint, (d.total * 100)::bigint, (d.tds_amount * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind = 'goods'), 0) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind IS DISTINCT FROM 'goods'), 0) * 100)::bigint,
		       (COALESCE(sum(round(l.quantity * g.rate, 2)), 0) * 100)::bigint
		  FROM purchase_bills d
		  JOIN purchase_bill_lines l ON l.bill_id = d.id
		  LEFT JOIN items i ON i.id = l.item_id
		  LEFT JOIN goods_receipt_lines g ON g.receipt_id = d.receipt_id AND g.line_no = l.receipt_line_no
		 WHERE d.id = $1
		 GROUP BY d.id`, billID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &taxDate, &supplierID, &supplier, &invNo, &rc, &cgst, &sgst, &igst, &roundOff, &total, &tds, &goods, &other, &received)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourcePurchase, billID
	e.narration = fmt.Sprintf("Purchase bill %s from %s, their invoice %s", e.number, supplier, invNo)
	// Goods billed from a goods receipt are already in Stock in hand at the receipt's value: that
	// value clears Goods received, not billed, and only a price difference adjusts the stock.
	e.lines = []line{
		dr(KeyGoodsNotBilled, b, received),
		dr(KeyInventory, b, goods-received),
	}
	expense, err := serviceExpenseLines(ctx, tx, e.company, e.branch, billID, false)
	if err != nil {
		return err
	}
	e.lines = append(e.lines, expense...)
	e.lines = append(e.lines,
		dr(inCGST(taxDate), b, cgst),
		dr(KeyInputSGST, b, sgst),
		dr(inIGST(taxDate), b, igst),
		dr(KeyRoundOff, b, roundOff),
		cr(KeyPayables, b, total-tds).party("supplier", supplierID, supplier),
	)
	_ = other
	if tds > 0 {
		e.lines = append(e.lines, cr(KeyTDSPayable, b, tds).party("supplier", supplierID, supplier))
		e.narration += fmt.Sprintf(", tax %s withheld", tax.Rupees(tds))
	}
	if rc {
		e.narration += ", reverse charge"
		e.lines = append(e.lines, cr(KeyRCMPayable, b, cgst+sgst+igst))
	}
	return post(ctx, tx, e, userID)
}

// CreditNote posts an approved credit note, the mirror of the invoice it reduces: sales, output
// GST and round off are debited and the customer owes the total less. Returned goods go back to
// Stock in hand at the cost the stock ledger brought them back at: what the invoice took them out at.
func CreditNote(ctx context.Context, tx pgx.Tx, noteID, userID uuid.UUID) error {
	var e entry
	var customerID uuid.UUID
	var customer, invoiceNo string
	var taxDate time.Time
	var reverse bool
	var cgst, sgst, igst, roundOff, total, goods, services, cost int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.note_no, d.note_date, inv.invoice_date, d.customer_id, COALESCE(d.party->>'name', ''), COALESCE(inv.invoice_no, ''),
		       d.reverse_charge, (d.cgst * 100)::bigint, (d.sgst * 100)::bigint, (d.igst * 100)::bigint, (d.round_off * 100)::bigint, (d.total * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind IS DISTINCT FROM 'service'), 0) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind = 'service'), 0) * 100)::bigint,
		       (SELECT (COALESCE(sum(m.value), 0) * 100)::bigint FROM stock_moves m
		         WHERE m.doc_type = 'sales.credit_note' AND m.doc_id = d.id AND NOT m.reversal)
		  FROM notes d
		  JOIN sales_invoices inv ON inv.id = d.invoice_id
		  JOIN note_lines l ON l.note_id = d.id
		  LEFT JOIN items i ON i.id = l.item_id
		 WHERE d.id = $1
		 GROUP BY d.id, inv.invoice_no, inv.invoice_date`, noteID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &taxDate, &customerID, &customer, &invoiceNo, &reverse, &cgst, &sgst, &igst, &roundOff, &total, &goods, &services, &cost)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourceCreditNote, noteID
	e.narration = fmt.Sprintf("Credit note %s to %s against invoice %s", e.number, customer, invoiceNo)
	if reverse {
		e.narration += ", reverse charge"
		cgst, sgst, igst = 0, 0, 0
	}
	e.lines = []line{
		cr(KeyReceivables, b, total).party("customer", customerID, customer),
		dr(KeySalesGoods, b, goods),
		dr(KeySalesServices, b, services),
		dr(outCGST(taxDate), b, cgst),
		dr(KeyOutputSGST, b, sgst),
		dr(outIGST(taxDate), b, igst),
		dr(KeyRoundOff, b, roundOff),
		dr(KeyInventory, b, cost),
		cr(KeyCOGS, b, cost),
	}
	return post(ctx, tx, e, userID)
}

// DebitNote posts an approved debit note, the mirror of the bill it reduces: the supplier is owed
// the total less, and stock (goods), expenses and input GST are credited. Under reverse charge the
// GST comes off what is owed to the government instead.
func DebitNote(ctx context.Context, tx pgx.Tx, noteID, userID uuid.UUID) error {
	var e entry
	var supplierID uuid.UUID
	var supplier, billNo string
	var rc bool
	var taxDate time.Time
	var cgst, sgst, igst, roundOff, total, goods, other int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.note_no, d.note_date, b.supplier_invoice_date, d.supplier_id, COALESCE(d.party->>'name', ''), COALESCE(b.bill_no, ''),
		       d.reverse_charge, (d.cgst * 100)::bigint, (d.sgst * 100)::bigint, (d.igst * 100)::bigint,
		       (d.round_off * 100)::bigint, (d.total * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind = 'goods'), 0) * 100)::bigint,
		       (COALESCE(sum(l.taxable) FILTER (WHERE i.kind IS DISTINCT FROM 'goods'), 0) * 100)::bigint
		  FROM notes d
		  JOIN purchase_bills b ON b.id = d.bill_id
		  JOIN note_lines l ON l.note_id = d.id
		  LEFT JOIN items i ON i.id = l.item_id
		 WHERE d.id = $1
		 GROUP BY d.id, b.bill_no, b.supplier_invoice_date`, noteID).
		Scan(&e.company, &e.branch, &e.number, &e.date, &taxDate, &supplierID, &supplier, &billNo, &rc, &cgst, &sgst, &igst, &roundOff, &total, &goods, &other)
	if err != nil {
		return err
	}
	b := e.branch
	e.source, e.sourceID = SourceDebitNote, noteID
	e.narration = fmt.Sprintf("Debit note %s to %s against bill %s", e.number, supplier, billNo)
	e.lines = []line{
		dr(KeyPayables, b, total).party("supplier", supplierID, supplier),
		cr(KeyInventory, b, goods),
	}
	expense, err := serviceExpenseLines(ctx, tx, e.company, e.branch, noteID, true)
	if err != nil {
		return err
	}
	for i := range expense {
		expense[i].debit, expense[i].credit = expense[i].credit, expense[i].debit
	}
	e.lines = append(e.lines, expense...)
	e.lines = append(e.lines,
		cr(inCGST(taxDate), b, cgst),
		cr(KeyInputSGST, b, sgst),
		cr(inIGST(taxDate), b, igst),
		cr(KeyRoundOff, b, roundOff),
	)
	if rc {
		e.narration += ", reverse charge"
		e.lines = append(e.lines, dr(KeyRCMPayable, b, cgst+sgst+igst))
	}
	return post(ctx, tx, e, userID)
}

// serviceExpenseLines debits each service line to its item's expense account, or to Purchased
// services and expenses when the item has no mapping. A mapped account that is closed, missing
// or not an expense is refused. Goods lines are left out.
func serviceExpenseLines(ctx context.Context, tx pgx.Tx, company, branch, docID uuid.UUID, note bool) ([]line, error) {
	table, col := "purchase_bill_lines", "bill_id"
	if note {
		table, col = "note_lines", "note_id"
	}
	q := "SELECT (l.taxable * 100)::bigint, i.expense_account_id, COALESCE(a.is_active, false), COALESCE(a.nature, ''), COALESCE(a.company_id = $2, false) FROM " + table + " l LEFT JOIN items i ON i.id = l.item_id LEFT JOIN accounts a ON a.id = i.expense_account_id WHERE l." + col + " = $1 AND i.kind IS DISTINCT FROM 'goods'"
	rows, err := tx.Query(ctx, q, docID, company)

	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sums := map[uuid.UUID]int64{}
	fallback := int64(0)
	for rows.Next() {
		var taxable int64
		var account *uuid.UUID
		var active, same bool
		var nature string
		if err := rows.Scan(&taxable, &account, &active, &nature, &same); err != nil {
			return nil, err
		}
		if account == nil {
			fallback += taxable
			continue
		}
		if !same || !active || (nature != "expense") {
			return nil, fmt.Errorf("ledger: the expense account mapped to this service is missing, closed or not an expense")
		}
		sums[*account] += taxable
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []line{dr(KeyPurchaseExpenses, branch, fallback)}
	for id, amount := range sums {
		out = append(out, line{account: id, branch: branch, debit: amount})
	}
	return out, nil
}

// adjustmentAccount is where the other side of a stock adjustment goes, by reason.
func adjustmentAccount(reason string) string {
	switch reason {
	case "opening":
		return KeyOpening
	case "damage", "expiry", "loss":
		return KeyStockLosses
	}
	return KeyStockDifferences
}

// Adjustment posts an approved stock adjustment at the value of its lines: stock added is debited
// to Stock in hand, stock removed credited, against opening balances, stock losses or stock differences.
func Adjustment(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID) error {
	var e entry
	var reason string
	var in, out int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.doc_no, d.doc_date, d.reason,
		       (COALESCE(sum(l.value) FILTER (WHERE l.value > 0), 0) * 100)::bigint,
		       (COALESCE(-sum(l.value) FILTER (WHERE l.value < 0), 0) * 100)::bigint
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		 WHERE d.id = $1 AND d.kind = 'adjustment'
		 GROUP BY d.id`, docID).Scan(&e.company, &e.branch, &e.number, &e.date, &reason, &in, &out)
	if err != nil {
		return err
	}
	b, other := e.branch, adjustmentAccount(reason)
	e.source, e.sourceID = SourceAdjustment, docID
	e.narration = fmt.Sprintf("Stock adjustment %s: %s", e.number, reasonLabel(reason))
	e.lines = []line{
		dr(KeyInventory, b, in), cr(other, b, in),
		dr(other, b, out), cr(KeyInventory, b, out),
	}
	return post(ctx, tx, e, userID)
}

func reasonLabel(r string) string {
	switch r {
	case "opening":
		return "opening stock"
	case "count":
		return "physical count difference"
	case "damage":
		return "damaged or spoiled"
	case "expiry":
		return "expired"
	case "loss":
		return "lost or stolen"
	}
	return "other"
}

// Transfer posts an approved stock transfer at its value: Stock in hand leaves the sending branch,
// each side against the inter-branch account, which nets to zero for the company. A transfer with a
// receipt step reaches the receiving branch as Goods in transit until TransferReceipt; an older one
// reaches its Stock in hand at once. A transfer to another state is a supply on a tax invoice: the
// sending branch owes integrated tax on it and the receiving branch carries it, with the goods, until
// it takes the credit on receipt.
func Transfer(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID) error {
	var e entry
	var to uuid.UUID
	var fromName, toName string
	var value, igst int64
	var needsReceipt bool
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.branch_id, d.to_branch_id, d.doc_no, d.doc_date, fb.name, tb.name,
		       (COALESCE(sum(l.value), 0) * 100)::bigint, d.needs_receipt, (COALESCE(sum(l.igst), 0) * 100)::bigint
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		  JOIN branches fb ON fb.id = d.branch_id JOIN branches tb ON tb.id = d.to_branch_id
		 WHERE d.id = $1 AND d.kind = 'transfer'
		 GROUP BY d.id, fb.name, tb.name`, docID).Scan(&e.company, &e.branch, &to, &e.number, &e.date, &fromName, &toName, &value, &needsReceipt, &igst)
	if err != nil {
		return err
	}
	e.toBranch = &to
	e.source, e.sourceID = SourceTransfer, docID
	e.narration = fmt.Sprintf("Stock transfer %s from %s to %s", e.number, fromName, toName)
	arrives := KeyInventory
	if needsReceipt {
		arrives = KeyGoodsInTransit
	}
	e.lines = []line{
		dr(KeyBranchTransfers, e.branch, value+igst), cr(KeyInventory, e.branch, value), cr(outIGST(e.date), e.branch, igst),
		dr(arrives, to, value+igst), cr(KeyBranchTransfers, to, value+igst),
	}
	return post(ctx, tx, e, userID)
}

// TransferReceipt posts the receiving branch confirming a transfer arrived: its goods move from Goods
// in transit to Stock in hand, on the date of receipt, and the integrated tax of a transfer from another
// state becomes input credit.
func TransferReceipt(ctx context.Context, tx pgx.Tx, docID, userID uuid.UUID) error {
	var e entry
	var fromName string
	var taxDate time.Time
	var value, igst int64
	err := tx.QueryRow(ctx, `
		SELECT d.company_id, d.to_branch_id, d.doc_no, d.received_date, d.doc_date, fb.name, (COALESCE(sum(l.value), 0) * 100)::bigint,
		       (COALESCE(sum(l.igst), 0) * 100)::bigint
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		  JOIN branches fb ON fb.id = d.branch_id
		 WHERE d.id = $1 AND d.kind = 'transfer' AND d.needs_receipt AND d.received_date IS NOT NULL
		 GROUP BY d.id, fb.name`, docID).Scan(&e.company, &e.branch, &e.number, &e.date, &taxDate, &fromName, &value, &igst)
	if err != nil {
		return err
	}
	e.source, e.sourceID = SourceTransferReceipt, docID
	e.narration = fmt.Sprintf("Stock transfer %s from %s received", e.number, fromName)
	e.lines = []line{dr(KeyInventory, e.branch, value), dr(inIGST(taxDate), e.branch, igst), cr(KeyGoodsInTransit, e.branch, value+igst)}
	return post(ctx, tx, e, userID)
}

// Post posts an approved document of the given source.
func Post(ctx context.Context, tx pgx.Tx, source string, docID, userID uuid.UUID) error {
	switch source {
	case SourceSales:
		return SalesInvoice(ctx, tx, docID, userID)
	case SourceChallan:
		return DeliveryChallan(ctx, tx, docID, userID)
	case SourcePurchase:
		return PurchaseBill(ctx, tx, docID, userID)
	case SourceAdjustment:
		return Adjustment(ctx, tx, docID, userID)
	case SourceTransfer:
		return Transfer(ctx, tx, docID, userID)
	case SourceTransferReceipt:
		return TransferReceipt(ctx, tx, docID, userID)
	case SourceCreditNote:
		return CreditNote(ctx, tx, docID, userID)
	case SourceDebitNote:
		return DebitNote(ctx, tx, docID, userID)
	case SourceReceipt:
		return GoodsReceipt(ctx, tx, docID, userID)
	case SourceProduction:
		return Production(ctx, tx, docID, userID)
	case SourcePOSSale:
		return POSSale(ctx, tx, docID, userID)
	case SourcePOSSession:
		return POSSessionClose(ctx, tx, docID, userID)
	}
	return fmt.Errorf("ledger: unknown source %q", source)
}

// Backfill gives every company its chart of accounts and posts the approved documents that have
// no entry yet: those approved before the ledger existed. Cancelled ones are posted and reversed.
// Release runs it. An ordinary start does not. It does nothing once everything is posted.
func Backfill(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `SELECT id FROM companies`)
	if err != nil {
		return err
	}
	companies, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	posted := 0
	for _, cid := range companies {
		err := db.InCompanyTx(ctx, pool, uuid.Nil, []uuid.UUID{cid}, nil, func(tx pgx.Tx) error {
			if err := EnsureChart(ctx, tx, cid); err != nil {
				return err
			}
			type doc struct {
				id, postedBy uuid.UUID
				cancelledBy  *uuid.UUID
				reason       *string
			}
			queries := map[string]string{
				SourceSales:      `SELECT id, posted_by, cancelled_by, cancel_reason FROM sales_invoices d WHERE status <> 'draft' AND deleted_at IS NULL`,
				SourcePurchase:   `SELECT id, posted_by, cancelled_by, cancel_reason FROM purchase_bills d WHERE status <> 'draft' AND deleted_at IS NULL`,
				SourceAdjustment: `SELECT id, posted_by, cancelled_by, cancel_reason FROM stock_docs d WHERE kind = 'adjustment' AND status <> 'draft' AND deleted_at IS NULL`,
				SourceTransfer:   `SELECT id, posted_by, cancelled_by, cancel_reason FROM stock_docs d WHERE kind = 'transfer' AND status <> 'draft' AND deleted_at IS NULL`,
				SourceTransferReceipt: `SELECT id, received_by, cancelled_by, cancel_reason FROM stock_docs d
				                         WHERE kind = 'transfer' AND needs_receipt AND received_by IS NOT NULL AND deleted_at IS NULL`,
			}
			for _, source := range []string{SourcePurchase, SourceAdjustment, SourceTransfer, SourceTransferReceipt, SourceSales} {
				rows, err := tx.Query(ctx, queries[source]+`
					AND posted_by IS NOT NULL
					AND NOT EXISTS (SELECT 1 FROM journal_entries e WHERE e.source_id = d.id AND e.source = $1) ORDER BY posted_at`, source)
				if err != nil {
					return err
				}
				docs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (doc, error) {
					var d doc
					err := r.Scan(&d.id, &d.postedBy, &d.cancelledBy, &d.reason)
					return d, err
				})
				if err != nil {
					return err
				}
				for _, d := range docs {
					var locked *LockedError
					if err := Post(ctx, tx, source, d.id, d.postedBy); errors.As(err, &locked) {
						continue // a document that posts nothing, dated in a closed year
					} else if err != nil {
						return err
					}
					if d.cancelledBy != nil {
						reason := ""
						if d.reason != nil {
							reason = *d.reason
						}
						if err := Reverse(ctx, tx, source, d.id, *d.cancelledBy, reason); err != nil {
							return err
						}
					}
					posted++
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if posted > 0 {
		slog.Info("ledger: posted documents approved before the ledger existed", "documents", posted)
	}
	return nil
}
