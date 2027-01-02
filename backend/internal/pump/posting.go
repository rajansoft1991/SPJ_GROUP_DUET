package pump

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/category"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Posting (Duet D3.1, Rajan 27 Dec): a closed shift's summary sales and an approved tank dip
// difference reach the books through the ERP's shared engines, the same ones a sales invoice and a
// stock adjustment use: the shared number series, stock.SalesInvoice and stock.Adjustment for the
// stock, ledger.SalesInvoice and ledger.Post for the journal. The pump keeps the voucher each one
// made (pump_resolutions.invoice_id, pump_dips.adjustment_id, both unique) and gives the voucher a
// key derived from its source, so a retry finds the voucher already there and never makes another.

// pumpKey is the idempotency key of the voucher a pump entry posts as: the same entry always gets
// the same key, and the voucher tables refuse a second one with it.
func pumpKey(kind string, id uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("spjerp.pump."+kind+":"+id.String()))
}

// roundKey is pumpKey for a voucher a shift posts in a correction round: round 0 (the first close)
// keeps the plain key, so vouchers posted before the Correction Mode rework keep theirs; a reclose
// after a correction posts under keys of its own round, so it never meets the cancelled vouchers of
// the round before.
func roundKey(kind string, round int, id uuid.UUID) uuid.UUID {
	if round == 0 {
		return pumpKey(kind, id)
	}
	return pumpKey(fmt.Sprintf("%s#%d", kind, round), id)
}

// shiftRound is the correction round a shift is in (0 until it is first reopened).
func shiftRound(q *req, tx pgx.Tx, shift uuid.UUID) (int, error) {
	var r int
	err := tx.QueryRow(q.ctx, `SELECT correction_round FROM pump_shifts WHERE id = $1`, shift).Scan(&r)
	return r, err
}

// summaryParty is the party and line of business a branch's summary sales are billed to.
type summaryParty struct {
	customer, businessType uuid.UUID
}

func loadSummaryParty(q *req, tx pgx.Tx, branch uuid.UUID) (*summaryParty, error) {
	var p summaryParty
	err := tx.QueryRow(q.ctx, `SELECT customer_id, business_type_id FROM pump_branches WHERE branch_id = $1`, branch).Scan(&p.customer, &p.businessType)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// setBranch chooses the party and line of business the branch's summary sales are billed to.
func (h *Handler) setBranch(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		CustomerID     string  `json:"customerId"`
		BusinessTypeID string  `json:"businessTypeId"`
		CashAccountID  string  `json:"cashAccountId"`  // where cash tenders are received
		BankAccountID  string  `json:"bankAccountId"`  // where UPI and card tenders are received
		FleetAccountID string  `json:"fleetAccountId"` // the clearing account fleet card tenders wait in until the oil company pays
		UPIAccountID   string  `json:"upiAccountId"`   // a clearing account UPI tenders wait in until the bank settles; empty: the bank account
		CardAccountID  string  `json:"cardAccountId"`  // a clearing account card tenders wait in until the bank settles; empty: the bank account
		TestingLimit   tax.Dec `json:"testingLimit"`   // testing litres a nozzle may return a shift without approval; empty keeps it
		RoundingLimit  tax.Dec `json:"roundingLimit"`  // the largest rounding off a shift may book (₹10 unless set); empty keeps it
		NetLoadingTDS  tax.Dec `json:"netLoadingTds"`  // the percent of a fleet sale the oil company keeps back as TDS (0.10 unless set); empty keeps it
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	cust, err := uuid.Parse(in.CustomerID)
	if err != nil {
		f["customerId"] = "Choose the party summary sales are billed to, such as a cash sales party."
	}
	var typ *uuid.UUID
	if in.BusinessTypeID != "" {
		t, err := uuid.Parse(in.BusinessTypeID)
		if err != nil {
			f["businessTypeId"] = "Choose one of the company's lines of business."
		}
		typ = &t
	}
	account := func(v, field string) *uuid.UUID {
		if v == "" {
			return nil
		}
		id, err := uuid.Parse(v)
		if err != nil {
			f[field] = "Choose a cash or bank account."
			return nil
		}
		return &id
	}
	cashAcc, bankAcc, fleetAcc := account(in.CashAccountID, "cashAccountId"), account(in.BankAccountID, "bankAccountId"), account(in.FleetAccountID, "fleetAccountId")
	upiAcc, cardAcc := account(in.UPIAccountID, "upiAccountId"), account(in.CardAccountID, "cardAccountId")
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, errNoAccess)
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1 AND company_id = $2`, branch, q.company).Scan(&name); err != nil {
			return err
		}
		var active bool
		var gstin string
		if err := tx.QueryRow(q.ctx, `SELECT is_active, COALESCE(gstin, '') FROM customers WHERE id = $1 AND company_id = $2`, cust, q.company).Scan(&active, &gstin); err != nil {
			return fieldErrors{"customerId": "Choose a customer of this company."}
		}
		if !active {
			return fieldErrors{"customerId": "This party is marked inactive."}
		}
		if gstin != "" {
			return fieldErrors{"customerId": "Summary sales are walk-in sales: choose an unregistered party, such as Cash sales."}
		}
		for field, acc := range map[string]*uuid.UUID{"cashAccountId": cashAcc, "bankAccountId": bankAcc, "fleetAccountId": fleetAcc, "upiAccountId": upiAcc, "cardAccountId": cardAcc} {
			if acc == nil {
				continue
			}
			if msg, err := checkCashAccount(q, tx, *acc, branch); err != nil {
				return err
			} else if msg != "" {
				return fieldErrors{field: msg}
			}
		}
		t, err := opscope.ResolveType(q.ctx, tx, q.perms, ResSetup, authz.Edit, branch, name, typ, nil, false)
		if err != nil {
			var oe *opscope.Error
			if errors.As(err, &oe) {
				return fieldErrors{"businessTypeId": oe.Message}
			}
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_branches (branch_id, company_id, customer_id, business_type_id, cash_account_id, bank_account_id, fleet_account_id, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $8, $7)
			ON CONFLICT (branch_id) DO UPDATE SET customer_id = $3, business_type_id = $4, cash_account_id = $5, bank_account_id = $6, fleet_account_id = $8,
			       updated_by = $7, updated_at = now()`,
			branch, q.company, cust, t, cashAcc, bankAcc, q.p.UserID, fleetAcc); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_branches SET upi_account_id = $2, card_account_id = $3 WHERE branch_id = $1`, branch, upiAcc, cardAcc); err != nil {
			return err
		}
		if strings.TrimSpace(string(in.TestingLimit)) != "" {
			ff := fieldErrors{}
			l := qty(in.TestingLimit, ff, "testingLimit")
			if len(ff) > 0 || l < 0 || l > 50000 {
				return fieldErrors{"testingLimit": "Give the testing litres allowed a nozzle a shift, from 0 to 50."}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE pump_branches SET testing_limit = $2::numeric / 1000 WHERE branch_id = $1`, branch, l); err != nil {
				return err
			}
		}
		if strings.TrimSpace(string(in.RoundingLimit)) != "" {
			l, err := tax.ParseFixed(strings.TrimSpace(string(in.RoundingLimit)), tax.ScaleMoney)
			if err != nil || l < 0 || l > 100000 {
				return fieldErrors{"roundingLimit": "Give the largest rounding off a shift may book, from ₹0 to ₹1000."}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE pump_branches SET rounding_limit = $2::numeric / 100 WHERE branch_id = $1`, branch, l); err != nil {
				return err
			}
		}
		if strings.TrimSpace(string(in.NetLoadingTDS)) != "" {
			l, err := tax.ParseFixed(strings.TrimSpace(string(in.NetLoadingTDS)), 3)
			if err != nil || l < 0 || l > 10000 {
				return fieldErrors{"netLoadingTds": "Give the TDS the oil company keeps back from a fleet sale, from 0% to 10%."}
			}
			if _, err := tx.Exec(q.ctx, `UPDATE pump_branches SET net_loading_tds = $2::numeric / 1000 WHERE branch_id = $1`, branch, l); err != nil {
				return err
			}
		}
		q.audit(tx, "branch_set", "branch", branch.String(), map[string]any{"netLoadingTds": in.NetLoadingTDS, "customer": cust, "businessType": t, "cashAccount": cashAcc, "bankAccount": bankAcc, "fleetAccount": fleetAcc, "upiAccount": upiAcc, "cardAccount": cardAcc, "testingLimit": in.TestingLimit, "roundingLimit": in.RoundingLimit})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// invoicer posts pump sales as approved sales invoices of one branch on one pump day, through the
// shared invoice series and the stock and ledger engines.
type invoicer struct {
	q                    *req
	tx                   pgx.Tx
	branch, businessType uuid.UUID
	code, name, state    string
	day                  time.Time
	fy                   string
}

func newInvoicer(q *req, tx pgx.Tx, branch uuid.UUID, day time.Time) (*invoicer, error) {
	party, err := loadSummaryParty(q, tx, branch)
	if err != nil {
		return nil, err
	}
	if party == nil {
		return nil, problem(http.StatusConflict, "summary_party_missing", "Choose the party summary sales are billed to in Fuel station setup first.")
	}
	in := &invoicer{q: q, tx: tx, branch: branch, businessType: party.businessType, day: day}
	var st, gstin, companyGSTIN string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start
		FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).
		Scan(&in.code, &in.name, &st, &gstin, &companyGSTIN, &startMonth); err != nil {
		return nil, err
	}
	if in.state = tax.BranchTaxState(st, gstin, companyGSTIN); in.state == "" {
		return nil, problem(http.StatusConflict, "branch_state_missing", "Set the state of "+in.name+" in Administration › Branches first; the pump's invoices need it.")
	}
	if _, err := opscope.ResolveType(q.ctx, tx, q.perms, ResShift, authz.Approve, branch, in.name, &party.businessType, nil, false); err != nil {
		return nil, err
	}
	if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
		return nil, err
	}
	in.fy = tax.FiscalYear(day, startMonth)
	return in, nil
}

// pumpSale is one sale the pump bills: litres of a product at the pump rate (tax included) to a customer.
type pumpSale struct {
	customer, item         uuid.UUID
	litres, rate, amount   int64 // amount: the invoice total, to the rupee
	reference, notes, what string
	key                    uuid.UUID
	// A delivery charge billed with the fuel as a second line: paise, tax included, as chargeItem.
	charge     int64
	chargeItem uuid.UUID
}

// post bills one sale and answers its invoice and number. An invoice already made with the sale's
// key is answered as it is, with no second one.
func (in *invoicer) post(s pumpSale) (uuid.UUID, string, error) {
	q, tx := in.q, in.tx
	var id uuid.UUID
	var no *string
	if err := tx.QueryRow(q.ctx, `SELECT id, invoice_no FROM sales_invoices WHERE company_id = $1 AND idempotency_key = $2`, q.company, s.key).Scan(&id, &no); err == nil {
		return id, deref(no), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", err
	}
	var c struct {
		code, name, gstin, stateCode, email, phone string
		address                                    json.RawMessage
		active                                     bool
	}
	if err := tx.QueryRow(q.ctx, `SELECT code, name, COALESCE(gstin, ''), state_code, COALESCE(email, ''), COALESCE(phone, ''),
		COALESCE(address, '{}'), is_active FROM customers WHERE id = $1`, s.customer).
		Scan(&c.code, &c.name, &c.gstin, &c.stateCode, &c.email, &c.phone, &c.address, &c.active); err != nil {
		return uuid.Nil, "", err
	}
	if !c.active {
		return uuid.Nil, "", problem(http.StatusConflict, "party_inactive", c.name+" is marked inactive; "+s.what+" cannot be billed to it.")
	}
	snapshot, _ := json.Marshal(map[string]any{"id": s.customer, "code": c.code, "name": c.name, "gstin": c.gstin,
		"stateCode": c.stateCode, "state": tax.StateName(c.stateCode), "address": c.address, "email": c.email, "phone": c.phone})
	// A registered buyer is supplied in its own state; a walk-in sale where the pump is.
	pos := in.state
	if c.gstin != "" {
		pos = c.stateCode
	}
	supply := "intra"
	if pos != in.state {
		supply = "inter"
	}
	type line struct {
		item            uuid.UUID
		name, hsn, unit string
		gst, qty, rate  int64 // qty in thousandths; rate before tax, paise
		l               tax.Line
	}
	// mk prices one line from its gross (tax included), splitting the tax for the supply.
	mk := func(item uuid.UUID, qty, gross int64) (line, error) {
		x := line{item: item, qty: qty}
		if err := tx.QueryRow(q.ctx, `SELECT name, COALESCE(hsn_code, ''), unit, (gst_rate * 100)::bigint FROM items WHERE id = $1`, item).
			Scan(&x.name, &x.hsn, &x.unit, &x.gst); err != nil {
			return x, err
		}
		x.l.Taxable = tax.MulDiv(gross, 10000, 1, 10000+x.gst)
		gst := gross - x.l.Taxable
		if supply == "intra" {
			x.l.CGST = gst / 2
			x.l.SGST = gst - x.l.CGST
		} else {
			x.l.IGST = gst
		}
		x.l.Total = gross
		x.rate = tax.MulDiv(x.l.Taxable, 1000, 1, qty) // the rate before tax, as a sales line keeps it
		return x, nil
	}
	// The ERP's billing switches hold pump bills too: company or branch billing turned off, or a
	// product whose billing is stopped.
	held := []uuid.UUID{s.item}
	if s.charge > 0 {
		held = append(held, s.chargeItem)
	}
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, $3)`, q.company, in.branch, held).Scan(&hold); err != nil {
		return uuid.Nil, "", err
	}
	if hold != nil {
		return uuid.Nil, "", problem(http.StatusConflict, "billing_held", *hold)
	}
	fuel, err := mk(s.item, s.litres, tax.MulDiv(s.litres, s.rate, 1, 1000))
	if err != nil {
		return uuid.Nil, "", err
	}
	lines := []line{fuel}
	if s.charge > 0 {
		c, err := mk(s.chargeItem, 1000, s.charge)
		if err != nil {
			return uuid.Nil, "", err
		}
		lines = append(lines, c)
	}
	var tl []tax.Line
	for _, x := range lines {
		tl = append(tl, x.l)
	}
	t := tax.ComputeTotals(tl)
	if t.Total != s.amount {
		return uuid.Nil, "", fmt.Errorf("pump: %s total %d differs from its amount %d", s.what, t.Total, s.amount)
	}
	id = uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
		       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by)
		VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8, $9, NULLIF($10, ''), NULLIF($11, ''), $12::numeric, $13::numeric, $14::numeric, $15::numeric,
		        $16::numeric, $17::numeric, $18, $19)`,
		id, q.company, in.branch, in.businessType, in.day, s.customer, snapshot, pos, supply, s.reference, s.notes,
		tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total), s.key, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	for n, x := range lines {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7::numeric, $8, $9::numeric, 0, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14::numeric, $15::numeric)`,
			id, n+1, q.company, x.item, x.name, x.hsn, tax.FormatFixed(x.qty, tax.ScaleQty), x.unit, tax.Money(x.rate),
			tax.Money(x.l.Taxable), tax.FormatFixed(x.gst, tax.ScalePct), tax.Money(x.l.CGST), tax.Money(x.l.SGST), tax.Money(x.l.IGST), tax.Money(x.l.Total)); err != nil {
			return uuid.Nil, "", err
		}
	}
	need, err := stock.InvoiceNeed(q.ctx, tx, id)
	if err != nil {
		return uuid.Nil, "", err
	}
	if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: in.branch, BranchName: in.name, TypeID: &in.businessType, On: in.day}, need); err != nil {
		return uuid.Nil, "", err
	}
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, q.company, in.branch, ledger.SourceSales, in.fy); err != nil {
		return uuid.Nil, "", err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
		WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		q.company, in.branch, ledger.SourceSales, in.fy).Scan(&n); err != nil {
		return uuid.Nil, "", err
	}
	number, err := codes.IssueNumber(in.code, "SI", in.fy, n, in.day, fmt.Sprintf("%s/%s/%04d", in.code, in.fy, n))
	if err != nil {
		return uuid.Nil, "", problem(http.StatusConflict, "number_refused", err.Error())
	}
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`,
		id, number, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, false); err != nil {
		return uuid.Nil, "", err
	}
	if err := stock.PlaceInvoiceMoves(q.ctx, tx, id); err != nil {
		return uuid.Nil, "", err
	}
	if err := ledger.SalesInvoice(q.ctx, tx, id, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	q.audit(tx, "invoice_posted", "sales_invoice", id.String(), map[string]any{"number": number, "what": s.what,
		"litres": tax.FormatFixed(s.litres, tax.ScaleQty), "total": tax.Money(t.Total), "customer": c.name})
	return id, number, nil
}

// postShiftSales posts a closing shift's credit slips, each as an approved sales invoice to its
// customer, and its summary sales, each as an approved sales invoice to the branch's summary party;
// all dated the pump day at the pump rate (a retail rate, tax included). Each keeps its invoice, so a
// retry makes no second one.
func postShiftSales(q *req, tx pgx.Tx, shift uuid.UUID, branch uuid.UUID, day time.Time) ([]string, error) {
	type sale struct {
		id, item, customer           uuid.UUID
		litres, rate, amount, charge int64
		ref, notes, kind             string
		staff                        bool // a credit slip to a staff member: billed to the summary party, then moved to Salary advances
	}
	rows, err := tx.Query(q.ctx, `
		SELECT id, item_id, NULL::uuid, (litres * 1000)::bigint, (rate * 100)::bigint, (amount * 100)::bigint, 0::bigint, '', 'Summary sale of ' || trim_scale(litres)::text || ' L', 'summary'
		  FROM pump_resolutions WHERE shift_id = $1 AND kind = 'summary_sale' AND invoice_id IS NULL
		UNION ALL
		SELECT id, item_id, customer_id, (litres * 1000)::bigint, (rate * 100)::bigint, (amount * 100)::bigint, (charge * 100)::bigint,
		       'Slip ' || slip_no, 'Vehicle ' || vehicle || COALESCE('; delivered at ' || site, ''), 'slip'
		  FROM pump_credit_slips WHERE shift_id = $1 AND invoice_id IS NULL
		UNION ALL
		SELECT id, item_id, NULL::uuid, (qty * 1000)::bigint, (rate * 100)::bigint, (amount * 100)::bigint, 0::bigint, '', 'Counter sale', 'counter'
		  FROM pump_counter_sales WHERE shift_id = $1 AND invoice_id IS NULL
		 ORDER BY 10, 1`, shift)
	if err != nil {
		return nil, err
	}
	sales, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sale, error) {
		var x sale
		var cust *uuid.UUID
		err := r.Scan(&x.id, &x.item, &cust, &x.litres, &x.rate, &x.amount, &x.charge, &x.ref, &x.notes, &x.kind)
		if cust != nil {
			x.customer = *cust
		} else if x.kind == "slip" {
			x.staff = true
		}
		return x, err
	})
	if err != nil || len(sales) == 0 {
		return nil, err
	}
	round, err := shiftRound(q, tx, shift)
	if err != nil {
		return nil, err
	}
	// A credit delivery is billed only to a party Common lets bill on credit now (Cursor contract C-HOLD-1).
	for _, s := range sales {
		if s.kind == "slip" && !s.staff {
			if err := partyHold(q, tx, s.customer); err != nil {
				return nil, err
			}
		}
	}
	in, err := newInvoicer(q, tx, branch, day)
	if err != nil {
		return nil, err
	}
	party, err := loadSummaryParty(q, tx, branch)
	if err != nil {
		return nil, err
	}
	var numbers []string
	for _, s := range sales {
		ps := pumpSale{customer: s.customer, item: s.item, litres: s.litres, rate: s.rate, amount: s.amount, reference: s.ref, notes: s.notes, charge: s.charge}
		if s.charge > 0 {
			if err := tx.QueryRow(q.ctx, `SELECT delivery_item_id FROM pump_branches WHERE branch_id = $1 AND delivery_item_id IS NOT NULL`, branch).Scan(&ps.chargeItem); err != nil {
				return nil, problem(http.StatusConflict, "delivery_item_missing", "Choose the delivery charge item in Fuel station setup first.")
			}
		}
		mark := `UPDATE pump_credit_slips SET invoice_id = $2 WHERE id = $1`
		switch s.kind {
		case "summary":
			ps.customer, ps.reference, ps.what, ps.key = party.customer, "Fuel station summary sale", "the summary sale", roundKey("summary", round, s.id)
			mark = `UPDATE pump_resolutions SET invoice_id = $2 WHERE id = $1`
		case "counter":
			ps.customer, ps.reference, ps.what, ps.key = party.customer, "Fuel station counter sale", "the counter sale", roundKey("counter", round, s.id)
			mark = `UPDATE pump_counter_sales SET invoice_id = $2 WHERE id = $1`
		default:
			ps.what, ps.key = "the credit slip", roundKey("slip", round, s.id)
			if s.staff { // the staff member owes it through Salary advances (the shift's journal)
				ps.customer, ps.reference = party.customer, "Fuel station credit to staff, "+s.ref
			}
		}
		id, no, err := in.post(ps)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, mark, s.id, id); err != nil {
			return nil, err
		}
		numbers = append(numbers, no)
	}
	// An order this shift delivered to reads delivered once the litres of its deliveries on closed
	// shifts reach what is booked (less any given up), and part delivered until then.
	if _, err := tx.Exec(q.ctx, `UPDATE pump_orders o SET status = CASE WHEN d.litres >= o.litres - o.cancelled_litres THEN 'delivered' ELSE 'part_delivered' END
		FROM (SELECT s.order_id, sum(s.litres) AS litres FROM pump_credit_slips s JOIN pump_shifts sh ON sh.id = s.shift_id
		       WHERE s.order_id IN (SELECT order_id FROM pump_credit_slips WHERE shift_id = $1) AND (sh.status IN ('closed', 'correction') OR sh.id = $1) GROUP BY s.order_id) d
		WHERE o.id = d.order_id AND o.status IN ('booked', 'part_delivered')`, shift); err != nil {
		return nil, err
	}
	return numbers, nil
}

// tankAdjustment is a checked difference of litres in a tank that reaches the stock and the books.
type tankAdjustment struct {
	branch, item       uuid.UUID
	tankCode, branchNm string
	diff               int64 // thousandths of a litre; below zero is a loss
	at                 time.Time
	key                uuid.UUID
	reference, notes   string
	lineNote           string
}

// postTankAdjustment posts a tank difference as an approved stock adjustment (physical count
// difference) of the tank's product at the branch, dated the day it was found, at cost, through the
// shared stock and ledger engines. An adjustment already made with the key is answered as it is.
func postTankAdjustment(q *req, tx pgx.Tx, a tankAdjustment) (uuid.UUID, string, error) {
	var id uuid.UUID
	var no string
	if err := tx.QueryRow(q.ctx, `SELECT id, COALESCE(doc_no, '') FROM stock_docs WHERE company_id = $1 AND idempotency_key = $2`, q.company, a.key).Scan(&id, &no); err == nil {
		return id, no, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", err
	}
	date := tax.TodayAt(a.at)
	if err := ledger.CheckOpen(q.ctx, tx, q.company, date); err != nil {
		return uuid.Nil, "", err
	}
	if a.diff < 0 {
		var typ *uuid.UUID
		if p, err := loadSummaryParty(q, tx, a.branch); err != nil {
			return uuid.Nil, "", err
		} else if p != nil {
			typ = &p.businessType
		}
		if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: a.branch, BranchName: a.branchNm, TypeID: typ, On: date},
			map[uuid.UUID]int64{a.item: -a.diff}); err != nil {
			return uuid.Nil, "", err
		}
	}
	id = uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(q.ctx, `INSERT INTO stock_docs (id, company_id, kind, branch_id, doc_date, reason, reference, notes, idempotency_key, created_by)
		VALUES ($1, $2, 'adjustment', $3, $4, 'count', $5, $6, $7, $8)`,
		id, q.company, a.branch, date, a.reference, a.notes, a.key, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	if _, err := tx.Exec(q.ctx, `INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value, note)
		VALUES ($1, 1, $2, $3, $4::numeric, 0, 0, $5)`, id, q.company, a.item, signed(a.diff), a.lineNote); err != nil {
		return uuid.Nil, "", err
	}
	var code string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, a.branch).Scan(&code, &startMonth); err != nil {
		return uuid.Nil, "", err
	}
	fy := tax.FiscalYear(date, startMonth)
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, q.company, a.branch, stock.DocAdjustment, fy); err != nil {
		return uuid.Nil, "", err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
		WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		q.company, a.branch, stock.DocAdjustment, fy).Scan(&n); err != nil {
		return uuid.Nil, "", err
	}
	number, err := codes.IssueNumber(code, "SA", fy, n, date, fmt.Sprintf("%s/SA/%s/%04d", code, fy, n))
	if err != nil {
		return uuid.Nil, "", problem(http.StatusConflict, "number_refused", err.Error())
	}
	if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET status = 'posted', doc_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	if err := stock.Adjustment(q.ctx, tx, id, q.p.UserID, false); err != nil {
		return uuid.Nil, "", err
	}
	if err := stock.PlaceDocMoves(q.ctx, tx, stock.DocAdjustment, id); err != nil {
		return uuid.Nil, "", err
	}
	if err := ledger.Post(q.ctx, tx, ledger.SourceAdjustment, id, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	q.audit(tx, "tank_adjustment_posted", "stock_adjustment", id.String(), map[string]any{"number": number, "tank": a.tankCode, "litres": signed(a.diff), "reference": a.reference})
	return id, number, nil
}

// postDipAdjustment posts an approved dip difference as a stock adjustment, dated the day the dip
// was taken, and keeps it on the dip.
func postDipAdjustment(q *req, tx pgx.Tx, dip uuid.UUID) (string, error) {
	a := tankAdjustment{key: pumpKey("dip", dip), notes: "Approved tank dip difference, Fuel station"}
	var adjustment *uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT t.branch_id, t.item_id, t.code, b.name, ((p.measured - p.book) * 1000)::bigint, p.measured_at, p.adjustment_id
		FROM pump_dips p JOIN pump_tanks t ON t.id = p.tank_id JOIN branches b ON b.id = t.branch_id WHERE p.id = $1`, dip).
		Scan(&a.branch, &a.item, &a.tankCode, &a.branchNm, &a.diff, &a.at, &adjustment); err != nil {
		return "", err
	}
	if a.diff == 0 {
		return "", nil
	}
	if adjustment != nil { // posted already
		var no string
		err := tx.QueryRow(q.ctx, `SELECT COALESCE(doc_no, '') FROM stock_docs WHERE id = $1`, *adjustment).Scan(&no)
		return no, err
	}
	a.reference, a.lineNote = "Tank dip "+a.tankCode, "Tank "+a.tankCode+" dip difference"
	id, no, err := postTankAdjustment(q, tx, a)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE pump_dips SET adjustment_id = $2 WHERE id = $1`, dip, id); err != nil {
		return "", err
	}
	return no, nil
}

// postReceiptAdjustment posts an approved tanker receipt's difference from its bill (the litres the
// tank took less the litres billed) as a stock adjustment, dated the unloading, and keeps it on the
// receipt. The bill itself already brought the billed litres into stock.
func postReceiptAdjustment(q *req, tx pgx.Tx, receipt uuid.UUID) (string, error) {
	a := tankAdjustment{key: pumpKey("receipt", receipt), notes: "Approved tanker receipt difference, Fuel station"}
	var adjustment *uuid.UUID
	var billNo string
	if err := tx.QueryRow(q.ctx, `SELECT t.branch_id, t.item_id, t.code, b.name, ((r.dip_after - r.dip_before - r.billed) * 1000)::bigint, r.received_at,
		       r.adjustment_id, COALESCE(pb.bill_no, st.doc_no, '')
		FROM pump_receipts r JOIN pump_tanks t ON t.id = r.tank_id JOIN branches b ON b.id = t.branch_id
		LEFT JOIN purchase_bills pb ON pb.id = r.bill_id LEFT JOIN stock_docs st ON st.id = r.transfer_id
		WHERE r.id = $1`, receipt).
		Scan(&a.branch, &a.item, &a.tankCode, &a.branchNm, &a.diff, &a.at, &adjustment, &billNo); err != nil {
		return "", err
	}
	if a.diff == 0 {
		return "", nil
	}
	if adjustment != nil {
		var no string
		err := tx.QueryRow(q.ctx, `SELECT COALESCE(doc_no, '') FROM stock_docs WHERE id = $1`, *adjustment).Scan(&no)
		return no, err
	}
	a.reference, a.lineNote = "Tanker receipt "+billNo, "Tank "+a.tankCode+" unloading against "+billNo
	id, no, err := postTankAdjustment(q, tx, a)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE pump_receipts SET adjustment_id = $2 WHERE id = $1`, receipt, id); err != nil {
		return "", err
	}
	return no, nil
}

// postErr turns a refusal from the shared engines into the pump's answer.
func postErr(err error) error {
	var short *stock.ShortError
	var oe *opscope.Error
	var locked *ledger.LockedError
	var year *ledger.YearError
	var closed *ledger.ClosedError
	switch {
	case errors.As(err, &short):
		return problem(http.StatusConflict, "short_stock", short.Msg)
	case errors.As(err, &oe):
		return problem(oe.Status, oe.Code, oe.Message)
	case errors.As(err, &locked):
		return problem(http.StatusConflict, "books_locked", locked.Error())
	case errors.As(err, &year):
		return problem(http.StatusConflict, "year_closed", year.Msg)
	case errors.As(err, &closed):
		return problem(http.StatusConflict, "ledger_closed", closed.Msg)
	}
	return err
}

// checkCashAccount is the rule a receipt's account follows: an active cash or bank account of the
// company, not one kept for another branch.
func checkCashAccount(q *req, tx pgx.Tx, account, branch uuid.UUID) (string, error) {
	var name, group string
	var active bool
	var owner *uuid.UUID
	err := tx.QueryRow(q.ctx, `SELECT code || ' ' || name, group_code, is_active, owner_branch_id FROM accounts WHERE id = $1 AND company_id = $2`, account, q.company).
		Scan(&name, &group, &active, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "Choose an account from this company's chart.", nil
	}
	switch {
	case err != nil:
		return "", err
	case group != "cash_bank":
		return name + " is not a cash or bank account.", nil
	case !active:
		return name + " can no longer take receipts.", nil
	case owner != nil && *owner != branch:
		return name + " belongs to another branch.", nil
	}
	return "", nil
}

// receiptDue is an invoice a receipt may settle, with what is still owed on it.
type receiptDue struct {
	id   uuid.UUID
	left int64
}

// receiptSpec is one receipt the pump posts when a shift closes.
type receiptSpec struct {
	branch, customer, account uuid.UUID
	customerName              string
	day                       time.Time
	amount                    int64
	mode, ref, narration      string
	key                       uuid.UUID
}

// postReceipt posts one approved receipt through the shared receipt series and ledger.Payment,
// allocated to dues in turn (left unallocated, on account, when there are none). It answers the
// receipt, its number and what it allocated; a receipt already made with the key is answered as it
// is, with no second one.
func postReceipt(q *req, tx pgx.Tx, r receiptSpec, dues []receiptDue) (uuid.UUID, string, error) {
	var id uuid.UUID
	var number *string
	if err := tx.QueryRow(q.ctx, `SELECT id, payment_no FROM payments WHERE company_id = $1 AND idempotency_key = $2`, q.company, r.key).Scan(&id, &number); err == nil {
		return id, deref(number), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", err
	}
	if msg, err := checkCashAccount(q, tx, r.account, r.branch); err != nil {
		return uuid.Nil, "", err
	} else if msg != "" {
		return uuid.Nil, "", problem(http.StatusConflict, "tender_account", msg+" Choose another in Fuel station setup.")
	}
	if msg, err := ledger.HoldClosedLedgers(q.ctx, tx, q.company, &r.branch, []uuid.UUID{r.account}); err != nil {
		return uuid.Nil, "", err
	} else if msg != "" {
		return uuid.Nil, "", problem(http.StatusConflict, "ledger_closed", msg)
	}
	id = uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_date, amount,
		                      mode, instrument_no, narration, idempotency_key, created_by)
		VALUES ($1, $2, $3, 'receipt', 'customer', $4, $5, $6, $7, $8::numeric, $9, NULLIF($10, ''), $11, $12, $13)`,
		id, q.company, r.branch, r.customer, r.customerName, r.account, r.day, tax.Money(r.amount), r.mode, r.ref, r.narration, r.key, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	left := r.amount
	for i := range dues {
		if left == 0 {
			break
		}
		a := min(left, dues[i].left)
		if a <= 0 {
			continue
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO payment_allocations (payment_id, company_id, doc_type, doc_id, amount) VALUES ($1, $2, $3, $4, $5::numeric)`,
			id, q.company, ledger.SourceSales, dues[i].id, tax.Money(a)); err != nil {
			return uuid.Nil, "", err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET amount_paid = amount_paid + $2::numeric WHERE id = $1`, dues[i].id, tax.Money(a)); err != nil {
			return uuid.Nil, "", err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO payment_allocation_events (company_id, payment_id, doc_type, doc_id, amount, direction, effective_on, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric, 1, $6, $7)`, q.company, id, ledger.SourceSales, dues[i].id, tax.Money(a), r.day, q.p.UserID); err != nil {
			return uuid.Nil, "", err
		}
		dues[i].left -= a
		left -= a
	}
	var code string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, r.branch).Scan(&code, &startMonth); err != nil {
		return uuid.Nil, "", err
	}
	fy := tax.FiscalYear(r.day, startMonth)
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, 'finance.receipt', $3)
		ON CONFLICT DO NOTHING`, q.company, r.branch, fy); err != nil {
		return uuid.Nil, "", err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
		WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'finance.receipt' AND fiscal_year = $3 RETURNING next_no - 1`,
		q.company, r.branch, fy).Scan(&n); err != nil {
		return uuid.Nil, "", err
	}
	no, err := codes.IssueNumber(code, "RC", fy, n, r.day, fmt.Sprintf("%s/RV/%s/%04d", code, fy, n))
	if err != nil {
		return uuid.Nil, "", problem(http.StatusConflict, "number_refused", err.Error())
	}
	if _, err := tx.Exec(q.ctx, `UPDATE payments SET status = 'posted', payment_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, no, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	if err := ledger.Payment(q.ctx, tx, id, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	q.audit(tx, "receipt_posted", "payment", id.String(), map[string]any{"number": no, "mode": r.mode, "customer": r.customerName,
		"amount": tax.Money(r.amount), "allocated": tax.Money(r.amount - left)})
	return id, no, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// postShiftCash posts what a closing shift took in and paid out besides its summary sales: each
// cash, UPI and card tender as a receipt from the summary sale party into the branch's cash or bank
// account, allocated to the shift's summary sale invoices in turn (a credit tender stays owed by the
// party); each collection as a receipt from its customer into the cash account, on account; and the
// cash paid out (shortages, payments to employees, expenses, returns, transfers) as one entry
// through journalShift. Each source keeps what it made, so a retry makes nothing twice.
func postShiftCash(q *req, tx pgx.Tx, shift, branch uuid.UUID, shiftNo int, day time.Time) ([]string, error) {
	round, err := shiftRound(q, tx, shift)
	if err != nil {
		return nil, err
	}
	type tender struct {
		id        uuid.UUID
		mode, ref string
		amount    int64
		account   *uuid.UUID // the MOP's own account, when it names one
		mop       string
	}
	rows, err := tx.Query(q.ctx, `SELECT t.id, t.mode, (t.amount * 100)::bigint, COALESCE(t.reference, ''), m.account_id, COALESCE(m.name, '') FROM pump_tenders t
		LEFT JOIN pump_mops m ON m.id = t.mop_id
		WHERE t.shift_id = $1 AND t.mode <> 'credit' AND t.payment_id IS NULL ORDER BY t.mode, t.id FOR UPDATE OF t`, shift)
	if err != nil {
		return nil, err
	}
	tenders, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tender, error) {
		var x tender
		return x, r.Scan(&x.id, &x.mode, &x.amount, &x.ref, &x.account, &x.mop)
	})
	if err != nil {
		return nil, err
	}
	type cashLine struct {
		id, customer     uuid.UUID
		name, note, mode string
		amount           int64
		account          *uuid.UUID // the transaction mode's own account
	}
	rows, err = tx.Query(q.ctx, `SELECT l.id, l.customer_id, c.name, l.note, l.mode, (l.amount * 100)::bigint, m.account_id FROM pump_cash_lines l
		JOIN customers c ON c.id = l.customer_id LEFT JOIN pump_mops m ON m.id = l.mop_id
		WHERE l.shift_id = $1 AND l.kind = 'collection' AND l.payment_id IS NULL ORDER BY l.id FOR UPDATE OF l`, shift)
	if err != nil {
		return nil, err
	}
	collections, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cashLine, error) {
		var x cashLine
		return x, r.Scan(&x.id, &x.customer, &x.name, &x.note, &x.mode, &x.amount, &x.account)
	})
	if err != nil {
		return nil, err
	}
	var paidOut, adjusted int
	if err := tx.QueryRow(q.ctx, `SELECT (SELECT count(*) FROM pump_cash_lines WHERE shift_id = $1 AND kind <> 'collection'),
		(SELECT count(*) FROM pump_adjustments WHERE shift_id = $1) + (SELECT count(*) FROM pump_fleet_lines WHERE shift_id = $1 AND kind IN ('own', 'loading', 'reconcile'))
		+ (SELECT count(*) FROM pump_credit_slips WHERE shift_id = $1 AND employee_id IS NOT NULL) + (SELECT count(*) FROM pump_cash_lines WHERE shift_id = $1 AND kind = 'collection' AND employee_id IS NOT NULL)`, shift).Scan(&paidOut, &adjusted); err != nil {
		return nil, err
	}
	// A fleet customer's fuel on the card (Net Loading): a receipt into fleet card clearing, like a
	// fleet card tender, against the summary sales.
	rows, err = tx.Query(q.ctx, `SELECT l.id, 'fleet', (l.amount * 100)::bigint, COALESCE(f.card_no, ''), NULL::uuid, 'Fleet card ' || f.card_name FROM pump_fleet_lines l
		JOIN pump_fleet_cards f ON f.id = l.card_id WHERE l.shift_id = $1 AND l.kind = 'fleet' AND l.payment_id IS NULL ORDER BY l.id FOR UPDATE OF l`, shift)
	if err != nil {
		return nil, err
	}
	fleetSales, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tender, error) {
		var x tender
		return x, r.Scan(&x.id, &x.mode, &x.amount, &x.ref, &x.account, &x.mop)
	})
	if err != nil {
		return nil, err
	}
	if len(tenders) == 0 && len(fleetSales) == 0 && len(collections) == 0 && paidOut == 0 && adjusted == 0 {
		return nil, nil
	}
	var party struct {
		customer          uuid.UUID
		name              string
		cash, bank, fleet *uuid.UUID
		upi, card         *uuid.UUID
	}
	if err := tx.QueryRow(q.ctx, `SELECT p.customer_id, c.name, p.cash_account_id, p.bank_account_id, p.fleet_account_id,
		COALESCE(p.upi_account_id, p.bank_account_id), COALESCE(p.card_account_id, p.bank_account_id) FROM pump_branches p
		JOIN customers c ON c.id = p.customer_id WHERE p.branch_id = $1`, branch).Scan(&party.customer, &party.name, &party.cash, &party.bank, &party.fleet, &party.upi, &party.card); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, problem(http.StatusConflict, "summary_party_missing", "Choose the party summary sales are billed to in Fuel station setup first.")
		}
		return nil, err
	}
	if msg, err := category.Hold(q.ctx, tx, q.company, &branch, category.Accounting); err != nil {
		return nil, err
	} else if msg != "" {
		return nil, problem(http.StatusConflict, "category_held", msg)
	}
	needCash := len(collections) > 0 || paidOut > 0
	for _, t := range tenders {
		if t.account != nil {
			continue // received in the MOP's own account
		}
		if t.mode == "cash" {
			needCash = true
		} else if t.mode == "fleet" {
			if party.fleet == nil {
				return nil, problem(http.StatusConflict, "tender_account_missing", "Choose the fleet card clearing account in Fuel station setup first; the shift's fleet card tender waits there until the oil company pays.")
			}
		} else if t.mode == "upi" && party.upi == nil || t.mode == "card" && party.card == nil {
			return nil, problem(http.StatusConflict, "tender_account_missing", "Choose the bank account for UPI and card in Fuel station setup first; the shift's "+strings.ToUpper(t.mode)+" tender is received there.")
		}
	}
	if needCash && party.cash == nil {
		return nil, problem(http.StatusConflict, "tender_account_missing", "Choose the cash account in Fuel station setup first; the shift's cash is received and paid out there.")
	}
	rows, err = tx.Query(q.ctx, `SELECT i.id, ((i.total - i.amount_paid - i.amount_credited) * 100)::bigint FROM sales_invoices i
		WHERE i.status = 'posted' AND i.id IN (SELECT invoice_id FROM pump_resolutions WHERE shift_id = $1 UNION SELECT invoice_id FROM pump_counter_sales WHERE shift_id = $1)
		ORDER BY i.invoice_no FOR UPDATE OF i`, shift)
	if err != nil {
		return nil, err
	}
	dues, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (receiptDue, error) {
		var x receiptDue
		return x, r.Scan(&x.id, &x.left)
	})
	if err != nil {
		return nil, err
	}
	var numbers []string
	for _, t := range tenders {
		account, mode := party.bank, t.mode
		switch t.mode {
		case "cash":
			account = party.cash
		case "upi":
			account = party.upi
		case "card":
			account = party.card
		case "fleet": // a card the oil company settles later: received into its clearing account
			account, mode = party.fleet, "card"
		case "account": // cash deposited at the oil company's office, a rounding off: straight to its account
			mode = "transfer"
		}
		if t.account != nil {
			account = t.account
		}
		label := strings.ToUpper(t.mode)
		if t.mop != "" {
			label = t.mop
		}
		id, no, err := postReceipt(q, tx, receiptSpec{branch: branch, customer: party.customer, customerName: party.name, account: *account,
			day: day, amount: t.amount, mode: mode, ref: t.ref, key: roundKey("tender", round, t.id),
			narration: fmt.Sprintf("Fuel station shift %d %s tender", shiftNo, label)}, dues)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_tenders SET payment_id = $2 WHERE id = $1`, t.id, id); err != nil {
			return nil, err
		}
		numbers = append(numbers, no)
	}
	if len(fleetSales) > 0 && party.fleet == nil {
		return nil, problem(http.StatusConflict, "tender_account_missing", "Choose the fleet card clearing account in Fuel station setup first; fleet card sales wait there until the oil company pays.")
	}
	for _, t := range fleetSales {
		id, no, err := postReceipt(q, tx, receiptSpec{branch: branch, customer: party.customer, customerName: party.name, account: *party.fleet,
			day: day, amount: t.amount, mode: "card", ref: t.ref, key: roundKey("fleetsale", round, t.id),
			narration: fmt.Sprintf("Fuel station shift %d %s (Net Loading)", shiftNo, t.mop)}, dues)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_fleet_lines SET payment_id = $2 WHERE id = $1`, t.id, id); err != nil {
			return nil, err
		}
		numbers = append(numbers, no)
	}
	for _, c := range collections {
		// Credit Receipt: cash into the drawer's account; UPI, card, cheque or a transfer into the bank's.
		account, mode := party.cash, c.mode
		switch c.mode {
		case "upi":
			account = party.upi
		case "card":
			account = party.card
		case "cheque", "transfer":
			account = party.bank
		}
		if c.account != nil {
			account = c.account
		}
		if account == nil {
			return nil, problem(http.StatusConflict, "tender_account_missing", "Choose the cash and bank accounts in Fuel station setup first; credit receipts are received there.")
		}
		id, no, err := postReceipt(q, tx, receiptSpec{branch: branch, customer: c.customer, customerName: c.name, account: *account,
			day: day, amount: c.amount, mode: mode, key: roundKey("collection", round, c.id),
			narration: fmt.Sprintf("Fuel station shift %d collection: %s", shiftNo, c.note)}, nil)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_cash_lines SET payment_id = $2 WHERE id = $1`, c.id, id); err != nil {
			return nil, err
		}
		numbers = append(numbers, no)
	}
	if paidOut > 0 {
		if msg, err := checkCashAccount(q, tx, *party.cash, branch); err != nil {
			return nil, err
		} else if msg != "" {
			return nil, problem(http.StatusConflict, "tender_account", msg+" Choose another in Fuel station setup.")
		}
	}
	if paidOut > 0 || adjusted > 0 {
		if err := journalShift(q.ctx, tx, shift, q.p.UserID); err != nil {
			return nil, err
		}
	}
	return numbers, nil
}
