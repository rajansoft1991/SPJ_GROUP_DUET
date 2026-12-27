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
		CustomerID     string `json:"customerId"`
		BusinessTypeID string `json:"businessTypeId"`
		CashAccountID  string `json:"cashAccountId"` // where cash tenders are received
		BankAccountID  string `json:"bankAccountId"` // where UPI and card tenders are received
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
	cashAcc, bankAcc := account(in.CashAccountID, "cashAccountId"), account(in.BankAccountID, "bankAccountId")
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
		for field, acc := range map[string]*uuid.UUID{"cashAccountId": cashAcc, "bankAccountId": bankAcc} {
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
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_branches (branch_id, company_id, customer_id, business_type_id, cash_account_id, bank_account_id, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (branch_id) DO UPDATE SET customer_id = $3, business_type_id = $4, cash_account_id = $5, bank_account_id = $6,
			       updated_by = $7, updated_at = now()`,
			branch, q.company, cust, t, cashAcc, bankAcc, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "branch_set", "branch", branch.String(), map[string]any{"customer": cust, "businessType": t, "cashAccount": cashAcc, "bankAccount": bankAcc})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// postSummarySales posts each summary sale of a shift that is closing as an approved sales invoice
// dated the pump day, one invoice per product, at the pump rate (a retail rate, tax included).
func postSummarySales(q *req, tx pgx.Tx, shift uuid.UUID, branch uuid.UUID, day time.Time) ([]string, error) {
	rows, err := tx.Query(q.ctx, `SELECT id, item_id, (litres * 1000)::bigint, (rate * 100)::bigint, (amount * 100)::bigint, invoice_id
		FROM pump_resolutions WHERE shift_id = $1 AND kind = 'summary_sale' ORDER BY item_id FOR UPDATE`, shift)
	if err != nil {
		return nil, err
	}
	type sale struct {
		id, item             uuid.UUID
		litres, rate, amount int64
		invoice              *uuid.UUID
	}
	sales, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sale, error) {
		var x sale
		return x, r.Scan(&x.id, &x.item, &x.litres, &x.rate, &x.amount, &x.invoice)
	})
	if err != nil || len(sales) == 0 {
		return nil, err
	}
	party, err := loadSummaryParty(q, tx, branch)
	if err != nil {
		return nil, err
	}
	if party == nil {
		return nil, problem(http.StatusConflict, "summary_party_missing", "Choose the party summary sales are billed to in Fuel station setup first.")
	}
	var b struct {
		code, name, state, gstin, companyGSTIN string
		active                                 bool
		startMonth                             int
	}
	if err := tx.QueryRow(q.ctx, `SELECT b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), b.is_active, c.fiscal_year_start
		FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).
		Scan(&b.code, &b.name, &b.state, &b.gstin, &b.companyGSTIN, &b.active, &b.startMonth); err != nil {
		return nil, err
	}
	branchState := tax.BranchTaxState(b.state, b.gstin, b.companyGSTIN)
	if branchState == "" {
		return nil, problem(http.StatusConflict, "branch_state_missing", "Set the state of "+b.name+" in Administration › Branches first; the summary sale invoice needs it.")
	}
	var c struct {
		code, name, gstin, stateCode, state, email, phone string
		address                                           json.RawMessage
		active                                            bool
	}
	if err := tx.QueryRow(q.ctx, `SELECT code, name, COALESCE(gstin, ''), state_code, COALESCE(email, ''), COALESCE(phone, ''),
		COALESCE(address, '{}'), is_active FROM customers WHERE id = $1`, party.customer).
		Scan(&c.code, &c.name, &c.gstin, &c.stateCode, &c.email, &c.phone, &c.address, &c.active); err != nil {
		return nil, err
	}
	c.state = tax.StateName(c.stateCode)
	if !c.active {
		return nil, problem(http.StatusConflict, "summary_party_inactive", c.name+", the summary sale party, is marked inactive. Choose another party in Fuel station setup.")
	}
	if _, err := opscope.ResolveType(q.ctx, tx, q.perms, ResShift, authz.Approve, branch, b.name, &party.businessType, nil, false); err != nil {
		return nil, err
	}
	if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
		return nil, err
	}
	snapshot, _ := json.Marshal(map[string]any{"id": party.customer, "code": c.code, "name": c.name, "gstin": c.gstin,
		"stateCode": c.stateCode, "state": c.state, "address": c.address, "email": c.email, "phone": c.phone})
	pos := branchState // a walk-in sale at the pump is supplied where the pump is
	fy := tax.FiscalYear(day, b.startMonth)
	var numbers []string
	for _, s := range sales {
		if s.invoice != nil { // posted already: a retry adds nothing
			continue
		}
		key := pumpKey("summary", s.id)
		var existing uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT id FROM sales_invoices WHERE company_id = $1 AND idempotency_key = $2`, q.company, key).Scan(&existing); err == nil {
			if _, err := tx.Exec(q.ctx, `UPDATE pump_resolutions SET invoice_id = $2 WHERE id = $1`, s.id, existing); err != nil {
				return nil, err
			}
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		var it struct {
			name, hsn, unit string
			gst             int64
		}
		if err := tx.QueryRow(q.ctx, `SELECT name, hsn_code, unit, (gst_rate * 100)::bigint FROM items WHERE id = $1`, s.item).
			Scan(&it.name, &it.hsn, &it.unit, &it.gst); err != nil {
			return nil, err
		}
		gross := tax.MulDiv(s.litres, s.rate, 1, 1000)
		taxable := tax.MulDiv(gross, 10000, 1, 10000+it.gst)
		var l tax.Line
		l.Taxable = taxable
		gst := gross - taxable
		if pos == branchState {
			l.CGST = gst / 2
			l.SGST = gst - l.CGST
		} else {
			l.IGST = gst
		}
		l.Total = gross
		t := tax.ComputeTotals([]tax.Line{l})
		if t.Total != s.amount {
			return nil, fmt.Errorf("pump: summary sale %s total %d differs from its amount %d", s.id, t.Total, s.amount)
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
			       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8, 'intra', $9, $10, $11::numeric, $12::numeric, $13::numeric, $14::numeric,
			        $15::numeric, $16::numeric, $17, $18)`,
			id, q.company, branch, party.businessType, day, party.customer, snapshot, pos,
			"Fuel station summary sale", fmt.Sprintf("Summary sale of %s L %s", tax.FormatFixed(s.litres, tax.ScaleQty), it.name),
			tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total), key, q.p.UserID); err != nil {
			return nil, err
		}
		rate := tax.MulDiv(s.rate, 10000, 1, 10000+it.gst) // the rate before tax, as a sales line keeps it
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, 1, $2, $3, $4, NULLIF($5, ''), $6::numeric, $7, $8::numeric, 0, $9::numeric, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14::numeric)`,
			id, q.company, s.item, it.name, it.hsn, tax.FormatFixed(s.litres, tax.ScaleQty), it.unit, tax.Money(rate),
			tax.Money(l.Taxable), tax.FormatFixed(it.gst, tax.ScalePct), tax.Money(l.CGST), tax.Money(l.SGST), tax.Money(l.IGST), tax.Money(l.Total)); err != nil {
			return nil, err
		}
		need, err := stock.InvoiceNeed(q.ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: branch, BranchName: b.name, TypeID: &party.businessType, On: day}, need); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, branch, ledger.SourceSales, fy); err != nil {
			return nil, err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, branch, ledger.SourceSales, fy).Scan(&n); err != nil {
			return nil, err
		}
		number, err := codes.IssueNumber(b.code, "SI", fy, n, day, fmt.Sprintf("%s/%s/%04d", b.code, fy, n))
		if err != nil {
			return nil, problem(http.StatusConflict, "number_refused", err.Error())
		}
		if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`,
			id, number, q.p.UserID); err != nil {
			return nil, err
		}
		if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return nil, err
		}
		if err := stock.PlaceInvoiceMoves(q.ctx, tx, id); err != nil {
			return nil, err
		}
		if err := ledger.SalesInvoice(q.ctx, tx, id, q.p.UserID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_resolutions SET invoice_id = $2 WHERE id = $1`, s.id, id); err != nil {
			return nil, err
		}
		q.audit(tx, "summary_sale_posted", "sales_invoice", id.String(), map[string]any{"number": number, "shift": shift,
			"litres": tax.FormatFixed(s.litres, tax.ScaleQty), "total": tax.Money(t.Total), "customer": c.name})
		numbers = append(numbers, number)
	}
	return numbers, nil
}

// postDipAdjustment posts an approved dip difference as a stock adjustment (physical count
// difference) of the tank's product at the branch, dated the day the dip was taken, at cost.
func postDipAdjustment(q *req, tx pgx.Tx, dip uuid.UUID) (string, error) {
	var d struct {
		branch, item, tank uuid.UUID
		tankCode, branchNm string
		diff               int64
		at                 time.Time
		adjustment         *uuid.UUID
	}
	if err := tx.QueryRow(q.ctx, `SELECT t.branch_id, t.item_id, t.id, t.code, b.name, ((p.measured - p.book) * 1000)::bigint, p.measured_at, p.adjustment_id
		FROM pump_dips p JOIN pump_tanks t ON t.id = p.tank_id JOIN branches b ON b.id = t.branch_id WHERE p.id = $1`, dip).
		Scan(&d.branch, &d.item, &d.tank, &d.tankCode, &d.branchNm, &d.diff, &d.at, &d.adjustment); err != nil {
		return "", err
	}
	if d.diff == 0 {
		return "", nil
	}
	if d.adjustment != nil { // posted already
		var no string
		err := tx.QueryRow(q.ctx, `SELECT COALESCE(doc_no, '') FROM stock_docs WHERE id = $1`, *d.adjustment).Scan(&no)
		return no, err
	}
	date := tax.TodayAt(d.at)
	if err := ledger.CheckOpen(q.ctx, tx, q.company, date); err != nil {
		return "", err
	}
	key := pumpKey("dip", dip)
	var id uuid.UUID
	err := tx.QueryRow(q.ctx, `SELECT id FROM stock_docs WHERE company_id = $1 AND idempotency_key = $2`, q.company, key).Scan(&id)
	if err == nil {
		var no string
		if err := tx.QueryRow(q.ctx, `UPDATE pump_dips SET adjustment_id = $2 WHERE id = $1 RETURNING (SELECT COALESCE(doc_no, '') FROM stock_docs WHERE id = $2)`, dip, id).Scan(&no); err != nil {
			return "", err
		}
		return no, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if d.diff < 0 {
		var typ *uuid.UUID
		if p, err := loadSummaryParty(q, tx, d.branch); err != nil {
			return "", err
		} else if p != nil {
			typ = &p.businessType
		}
		if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: d.branch, BranchName: d.branchNm, TypeID: typ, On: date},
			map[uuid.UUID]int64{d.item: -d.diff}); err != nil {
			return "", err
		}
	}
	id = uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(q.ctx, `INSERT INTO stock_docs (id, company_id, kind, branch_id, doc_date, reason, reference, notes, idempotency_key, created_by)
		VALUES ($1, $2, 'adjustment', $3, $4, 'count', $5, $6, $7, $8)`,
		id, q.company, d.branch, date, "Tank dip "+d.tankCode, "Approved tank dip difference, Fuel station", key, q.p.UserID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(q.ctx, `INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value, note)
		VALUES ($1, 1, $2, $3, $4::numeric, 0, 0, $5)`, id, q.company, d.item, signed(d.diff), "Tank "+d.tankCode+" dip difference"); err != nil {
		return "", err
	}
	var code string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, d.branch).Scan(&code, &startMonth); err != nil {
		return "", err
	}
	fy := tax.FiscalYear(date, startMonth)
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, q.company, d.branch, stock.DocAdjustment, fy); err != nil {
		return "", err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
		WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		q.company, d.branch, stock.DocAdjustment, fy).Scan(&n); err != nil {
		return "", err
	}
	number, err := codes.IssueNumber(code, "SA", fy, n, date, fmt.Sprintf("%s/SA/%s/%04d", code, fy, n))
	if err != nil {
		return "", problem(http.StatusConflict, "number_refused", err.Error())
	}
	if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET status = 'posted', doc_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
		return "", err
	}
	if err := stock.Adjustment(q.ctx, tx, id, q.p.UserID, false); err != nil {
		return "", err
	}
	if err := stock.PlaceDocMoves(q.ctx, tx, stock.DocAdjustment, id); err != nil {
		return "", err
	}
	if err := ledger.Post(q.ctx, tx, ledger.SourceAdjustment, id, q.p.UserID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE pump_dips SET adjustment_id = $2 WHERE id = $1`, dip, id); err != nil {
		return "", err
	}
	q.audit(tx, "dip_adjustment_posted", "stock_adjustment", id.String(), map[string]any{"number": number, "tank": d.tankCode, "litres": signed(d.diff)})
	return number, nil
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

// postTenderReceipts posts each cash, UPI and card tender of a shift that is closing as an approved
// receipt from the summary sale party into the branch's cash or bank account, dated the pump day,
// allocated to the shift's summary sale invoices in turn. A credit tender stays owed by the party.
// Each tender keeps the receipt it made, so a retry makes no second one.
func postTenderReceipts(q *req, tx pgx.Tx, shift, branch uuid.UUID, shiftNo int, day time.Time) ([]string, error) {
	rows, err := tx.Query(q.ctx, `SELECT id, mode, (amount * 100)::bigint, COALESCE(reference, '') FROM pump_tenders
		WHERE shift_id = $1 AND mode <> 'credit' AND payment_id IS NULL ORDER BY mode, id FOR UPDATE`, shift)
	if err != nil {
		return nil, err
	}
	type tender struct {
		id        uuid.UUID
		mode, ref string
		amount    int64
	}
	tenders, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tender, error) {
		var x tender
		return x, r.Scan(&x.id, &x.mode, &x.amount, &x.ref)
	})
	if err != nil || len(tenders) == 0 {
		return nil, err
	}
	var party struct {
		customer   uuid.UUID
		name       string
		cash, bank *uuid.UUID
	}
	if err := tx.QueryRow(q.ctx, `SELECT p.customer_id, c.name, p.cash_account_id, p.bank_account_id FROM pump_branches p
		JOIN customers c ON c.id = p.customer_id WHERE p.branch_id = $1`, branch).Scan(&party.customer, &party.name, &party.cash, &party.bank); err != nil {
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
	// The shift's summary sale invoices with what is still owed on each.
	type due struct {
		id   uuid.UUID
		left int64
	}
	rows, err = tx.Query(q.ctx, `SELECT i.id, ((i.total - i.amount_paid - i.amount_credited) * 100)::bigint FROM pump_resolutions r
		JOIN sales_invoices i ON i.id = r.invoice_id WHERE r.shift_id = $1 AND i.status = 'posted' ORDER BY i.invoice_no FOR UPDATE OF i`, shift)
	if err != nil {
		return nil, err
	}
	dues, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var x due
		return x, r.Scan(&x.id, &x.left)
	})
	if err != nil {
		return nil, err
	}
	var code string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).Scan(&code, &startMonth); err != nil {
		return nil, err
	}
	fy := tax.FiscalYear(day, startMonth)
	var numbers []string
	for _, t := range tenders {
		account, which := party.bank, "the bank account for UPI and card"
		if t.mode == "cash" {
			account, which = party.cash, "the cash account"
		}
		if account == nil {
			return nil, problem(http.StatusConflict, "tender_account_missing", "Choose "+which+" in Fuel station setup first; the shift's "+strings.ToUpper(t.mode)+" tender is received there.")
		}
		if msg, err := checkCashAccount(q, tx, *account, branch); err != nil {
			return nil, err
		} else if msg != "" {
			return nil, problem(http.StatusConflict, "tender_account", msg+" Choose another in Fuel station setup.")
		}
		if msg, err := ledger.HoldClosedLedgers(q.ctx, tx, q.company, &branch, []uuid.UUID{*account}); err != nil {
			return nil, err
		} else if msg != "" {
			return nil, problem(http.StatusConflict, "ledger_closed", msg)
		}
		key := pumpKey("tender", t.id)
		var existing uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT id FROM payments WHERE company_id = $1 AND idempotency_key = $2`, q.company, key).Scan(&existing); err == nil {
			if _, err := tx.Exec(q.ctx, `UPDATE pump_tenders SET payment_id = $2 WHERE id = $1`, t.id, existing); err != nil {
				return nil, err
			}
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO payments (id, company_id, branch_id, kind, party_type, party_id, party_name, account_id, payment_date, amount,
			                      mode, instrument_no, narration, idempotency_key, created_by)
			VALUES ($1, $2, $3, 'receipt', 'customer', $4, $5, $6, $7, $8::numeric, $9, NULLIF($10, ''), $11, $12, $13)`,
			id, q.company, branch, party.customer, party.name, *account, day, tax.Money(t.amount), t.mode, t.ref,
			fmt.Sprintf("Fuel station shift %d %s tender", shiftNo, strings.ToUpper(t.mode)), key, q.p.UserID); err != nil {
			return nil, err
		}
		left := t.amount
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
				return nil, err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET amount_paid = amount_paid + $2::numeric WHERE id = $1`, dues[i].id, tax.Money(a)); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO payment_allocation_events (company_id, payment_id, doc_type, doc_id, amount, direction, effective_on, created_by)
				VALUES ($1, $2, $3, $4, $5::numeric, 1, $6, $7)`, q.company, id, ledger.SourceSales, dues[i].id, tax.Money(a), day, q.p.UserID); err != nil {
				return nil, err
			}
			dues[i].left -= a
			left -= a
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, 'finance.receipt', $3)
			ON CONFLICT DO NOTHING`, q.company, branch, fy); err != nil {
			return nil, err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'finance.receipt' AND fiscal_year = $3 RETURNING next_no - 1`,
			q.company, branch, fy).Scan(&n); err != nil {
			return nil, err
		}
		number, err := codes.IssueNumber(code, "RC", fy, n, day, fmt.Sprintf("%s/RV/%s/%04d", code, fy, n))
		if err != nil {
			return nil, problem(http.StatusConflict, "number_refused", err.Error())
		}
		if _, err := tx.Exec(q.ctx, `UPDATE payments SET status = 'posted', payment_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return nil, err
		}
		if err := ledger.Payment(q.ctx, tx, id, q.p.UserID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_tenders SET payment_id = $2 WHERE id = $1`, t.id, id); err != nil {
			return nil, err
		}
		q.audit(tx, "tender_receipt_posted", "payment", id.String(), map[string]any{"number": number, "shift": shift, "mode": t.mode,
			"amount": tax.Money(t.amount), "allocated": tax.Money(t.amount - left)})
		numbers = append(numbers, number)
	}
	return numbers, nil
}
