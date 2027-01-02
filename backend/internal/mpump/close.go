package mpump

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
	"spjerp/internal/codes"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Stage 4: Shift Final Reconciliation, shift close with posting, day close and Day and Shift Correction
// Mode. A shift closes only when every tanker's Difference Qty is zero and every rupee of its Net Sale is
// accounted for; the close then moves the units' stock and posts through the shared engines, keeping
// each document with its correction round. A correction reverses exactly what its round posted, on the
// correction date, and the reclose posts afresh.

// SourceShift is a closed Moving Pump shift's journal (money vouchers, rate difference, stock reclasses).
const SourceShift = "mpump.shift"

func init() { ledger.RegisterSource(SourceShift, "Moving Pump shift") }

func shiftKey(kind string, round int, id uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.MustParse("5b0b6f0e-4f0e-4c8e-9d8e-6d0d3c1a7a10"), []byte(fmt.Sprintf("%s#%d#%s", kind, round, id)))
}

type reconciliation struct {
	Tankers     []tankerRow       `json:"tankers"`
	Money       map[string]string `json:"money"`
	Totals      map[string]string `json:"totals"`
	Unaccounted string            `json:"unaccounted"`
	Missing     []string          `json:"missing"`
	Blockers    []string          `json:"blockers"`
	Postings    []postingRow      `json:"postings"`
	Corrections []correctionRow   `json:"corrections"`
	// Version is the shift revision these figures were worked out from (MP-08): a close names it.
	Version int `json:"version"`
}

type postingRow struct {
	Round    int        `json:"round"`
	Kind     string     `json:"kind"`
	DocNo    *string    `json:"docNo"`
	What     string     `json:"what"`
	Amount   *string    `json:"amount"`
	Reversed *time.Time `json:"reversedAt"`
}

type correctionRow struct {
	Round    int             `json:"round"`
	Reason   string          `json:"reason"`
	By       *string         `json:"by"`
	At       time.Time       `json:"at"`
	Reversed json.RawMessage `json:"reversed"`
	Reclosed *time.Time      `json:"reclosedAt"`
}

// reconcile works out the shift's Final Reconciliation and what stops it closing.
func reconcile(q *req, tx pgx.Tx, shift, branch uuid.UUID) (*reconciliation, *plan, error) {
	out := &reconciliation{Blockers: []string{}}
	var err error
	if out.Tankers, err = tankerGrid(q, tx, shift); err != nil {
		return nil, nil, err
	}
	for _, t := range out.Tankers {
		if t.Closing == nil {
			out.Blockers = append(out.Blockers, "Enter the closing meter of "+t.Code+" on Tanker Detail.")
			continue
		}
		if d, _ := tax.ParseFixed(strings.TrimPrefix(t.Difference, "-"), tax.ScaleQty); d != 0 {
			out.Blockers = append(out.Blockers, fmt.Sprintf("%s has a Difference Qty of %s L; account for it as Net Sale, transfer, test, shortage or excess.", t.Code, t.Difference))
		}
	}
	if out.Money, err = moneyTotals(q, tx, shift); err != nil {
		return nil, nil, err
	}
	p, err := buildPlan(q, tx, shift, branch)
	if err != nil {
		return nil, nil, err
	}
	out.Missing = p.missing
	if out.Missing == nil {
		out.Missing = []string{}
	}
	if len(p.missing) > 0 {
		out.Blockers = append(out.Blockers, "Set in Moving Pump money masters: "+strings.Join(p.missing, ", ")+".")
	}
	out.Unaccounted = tax.FormatFixed(p.summary, tax.ScaleMoney)
	if p.summary > 0 {
		out.Blockers = append(out.Blockers, fmt.Sprintf("₹%s of the Net Sale is not accounted for yet: enter it in Sales By MOP, fleet, Apna Card, DSM Shortage, Shift Expenses or Net Loading.", tax.Money(p.summary)))
	} else if p.summary < 0 {
		out.Blockers = append(out.Blockers, fmt.Sprintf("₹%s more is accounted for than the Net Sale; check the money vouchers, or book it with an adjustment mode such as Rounding Off.", tax.Money(-p.summary)))
	}
	totals := map[string]int64{}
	rows, err := tx.Query(q.ctx, `SELECT kind, (sum(amount) * 100)::bigint FROM mpump_entries WHERE shift_id = $1 AND status = 'active' GROUP BY kind`, shift)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var k string
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			return nil, nil, err
		}
		totals[k] = n
	}
	out.Totals = map[string]string{}
	for k := range entryKinds {
		out.Totals[k] = tax.FormatFixed(totals[k], tax.ScaleMoney)
	}
	rows, err = tx.Query(q.ctx, `SELECT round, kind, doc_no, what, amount::text, reversed_at FROM mpump_postings WHERE shift_id = $1 ORDER BY round, created_at, kind`, shift)
	if err != nil {
		return nil, nil, err
	}
	if out.Postings, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (postingRow, error) {
		var x postingRow
		return x, r.Scan(&x.Round, &x.Kind, &x.DocNo, &x.What, &x.Amount, &x.Reversed)
	}); err != nil {
		return nil, nil, err
	}
	if out.Corrections, err = corrections(q, tx, "shift", shift); err != nil {
		return nil, nil, err
	}
	if out.Postings == nil {
		out.Postings = []postingRow{}
	}
	return out, p, nil
}

func corrections(q *req, tx pgx.Tx, level string, id uuid.UUID) ([]correctionRow, error) {
	rows, err := tx.Query(q.ctx, `SELECT c.round, c.reason, u.full_name, c.opened_at, c.reversed, c.reclosed_at FROM mpump_corrections c LEFT JOIN users u ON u.id = c.opened_by
		WHERE c.level = $1 AND c.record_id = $2 ORDER BY c.round`, level, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (correctionRow, error) {
		var x correctionRow
		return x, r.Scan(&x.Round, &x.Reason, &x.By, &x.At, &x.Reversed, &x.Reclosed)
	})
	if out == nil {
		out = []correctionRow{}
	}
	return out, err
}

// shiftReconciliation answers GET /mpump/shifts/{shiftID}/reconciliation.
func (h *Handler) shiftReconciliation(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var out *reconciliation
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		branch, _, _, _, err := shiftOf(q, tx, shift, authz.View, false)
		if err != nil {
			return err
		}
		// MP-08: hold the shift row (shared) while the figures are read, so no line or entry lands
		// between the version and the figures, and answer both as one revision.
		var version int
		if err := tx.QueryRow(q.ctx, `SELECT version FROM mpump_shifts WHERE id = $1 FOR SHARE`, shift).Scan(&version); err != nil {
			return err
		}
		out, _, err = reconcile(q, tx, shift, branch)
		if out != nil {
			out.Version = version
		}
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// closeShift answers POST /mpump/shifts/{shiftID}/close: the Final Reconciliation must have nothing
// open; then the units' stock moves and every voucher of the plan posts, dated the shift's day.
func (h *Handler) closeShift(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Version int `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var posted []string
	err = h.tx(q, ResShift, authz.Approve, func(tx pgx.Tx) error {
		branch, day, status, version, err := shiftOf(q, tx, shift, authz.Approve, true)
		if err != nil {
			return err
		}
		if !shiftEditable(status) {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed already.")
		}
		if in.Version != version {
			return problem(http.StatusConflict, "version_conflict", "Someone changed this shift since you opened it; reload it and check again.")
		}
		var dayStatus string
		var dayDate time.Time
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT d.status, d.day, s.correction_round FROM mpump_days d JOIN mpump_shifts s ON s.day_id = d.id WHERE s.id = $1 FOR UPDATE OF d`, shift).
			Scan(&dayStatus, &dayDate, &round); err != nil {
			return err
		}
		if dayStatus == "closed" {
			return problem(http.StatusConflict, "day_closed", "The day is closed; open it for correction first.")
		}
		rec, p, err := reconcile(q, tx, shift, branch)
		if err != nil {
			return err
		}
		if len(rec.Blockers) > 0 {
			return problem(http.StatusConflict, "not_reconciled", strings.Join(rec.Blockers, " "))
		}
		if posted, err = postPlan(q, tx, shift, branch, day, dayDate, round, p); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_shifts SET status = 'closed', closed_by = $2, closed_at = now(), version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`,
			shift, q.p.UserID); err != nil {
			return err
		}
		if round > 0 {
			if _, err := tx.Exec(q.ctx, `UPDATE mpump_corrections SET reclosed_by = $3, reclosed_at = now() WHERE level = 'shift' AND record_id = $1 AND round = $2`, shift, round, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "shift_closed", "mpump_shift", shift.String(), map[string]any{"round": round, "posted": posted})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"posted": posted})
}

func record(q *req, tx pgx.Tx, branch, shift uuid.UUID, round int, kind string, doc uuid.UUID, no string, source *uuid.UUID, what string, amount *int64) error {
	var amt *string
	if amount != nil {
		s := tax.FormatFixed(*amount, tax.ScaleMoney)
		amt = &s
	}
	_, err := tx.Exec(q.ctx, `INSERT INTO mpump_postings (company_id, branch_id, shift_id, round, kind, doc_id, doc_no, source_id, what, amount, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9, $10::numeric, $11)`, q.company, branch, shift, round, kind, doc, no, source, trimTo(what, 250), amt, q.p.UserID)
	return err
}

// postPlan moves the units' stock and posts the plan: sales invoices, stock adjustments with their
// reclass to the rule's account, and the shift journal.
func postPlan(q *req, tx pgx.Tx, shift, branch, day uuid.UUID, date time.Time, round int, p *plan) ([]string, error) {
	posted := []string{}
	if err := ledger.CheckOpen(q.ctx, tx, q.company, date); err != nil {
		return nil, err
	}
	var code, name, st, gstin, companyGSTIN string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start
		FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).Scan(&code, &name, &st, &gstin, &companyGSTIN, &startMonth); err != nil {
		return nil, err
	}
	typ, err := opscope.ResolveType(q.ctx, tx, q.perms, ResShift, authz.Approve, branch, name, nil, nil, false)
	if err != nil {
		var oe *opscope.Error
		if errors.As(err, &oe) {
			return nil, problem(oe.Status, "business_type", oe.Message)
		}
		return nil, err
	}
	fy := tax.FiscalYear(date, startMonth)
	next := func(docType, prefix string) (string, error) {
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, q.company, branch, docType, fy); err != nil {
			return "", err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1 WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, branch, docType, fy).Scan(&n); err != nil {
			return "", err
		}
		no, err := codes.IssueNumber(code, prefix, fy, n, date, fmt.Sprintf("%s/%s/%s/%04d", code, prefix, fy, n))
		if err != nil {
			return "", problem(http.StatusConflict, "number_refused", err.Error())
		}
		return no, nil
	}
	// Unit stock: each Net Sale, shortage and flush leaves its unit by actual litres; an excess comes in.
	rows, err := tx.Query(q.ctx, `SELECT id, unit_id, item_id, (qty * 1000)::bigint, kind FROM mpump_lines WHERE shift_id = $1 AND status = 'active'
		AND (kind IN ('delivery', 'shortage', 'excess') OR (kind = 'test' AND disposal = 'flush'))`, shift)
	if err != nil {
		return nil, err
	}
	type mv struct {
		id, unit, item uuid.UUID
		qty            int64
		kind           string
	}
	moves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (mv, error) {
		var x mv
		return x, r.Scan(&x.id, &x.unit, &x.item, &x.qty, &x.kind)
	})
	if err != nil {
		return nil, err
	}
	for _, m := range moves {
		kind, qty := map[string]string{"delivery": "sale", "shortage": "shortage", "excess": "excess", "test": "test"}[m.kind], -m.qty
		if m.kind == "excess" {
			qty = m.qty
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_unit_moves (company_id, branch_id, unit_id, item_id, qty, kind, source, source_id, day_id, round, created_by)
			VALUES ($1, $2, $3, $4, $5::numeric, $6, 'mpump_close', $7, $8, $9, $10)`, q.company, branch, m.unit, m.item, tax.FormatFixed(qty, tax.ScaleQty), kind, m.id, day, round, q.p.UserID); err != nil {
			return nil, err
		}
	}
	// Rule 1: each Net Sale as an approved sales invoice at billed quantity and rate.
	state := tax.BranchTaxState(st, gstin, companyGSTIN)
	if state == "" {
		return nil, problem(http.StatusConflict, "branch_state_missing", "Set the state of "+name+" in Administration › Branches first; the Moving Pump's invoices need it.")
	}
	for _, i := range p.invoices {
		id, no, err := postInvoice(q, tx, branch, typ, state, name, date, i, shiftKey("invoice", round, i.line), next)
		if err != nil {
			return nil, err
		}
		amt := i.total
		if err := record(q, tx, branch, shift, round, "invoice", id, no, &i.line, fmt.Sprintf("Net Sale %s, %s, vehicle %s", i.unit, i.itemName, i.vehicle), &amt); err != nil {
			return nil, err
		}
		posted = append(posted, no)
	}
	// Rules 1 to 3: stock adjustments at cost, then their value moved from Stock differences to the rule's account.
	var reclass []ledger.JournalLine
	for _, a := range p.adjs {
		id, no, value, err := postAdjustment(q, tx, branch, typ, name, date, a, shiftKey("adj#"+a.kind, round, a.source), next)
		if err != nil {
			return nil, err
		}
		if err := record(q, tx, branch, shift, round, "adjustment", id, no, &a.source, a.what, &value); err != nil {
			return nil, err
		}
		posted = append(posted, no)
		what := a.what + " (" + no + ")"
		switch {
		case value < 0:
			reclass = append(reclass, ledger.JournalLine{Account: *a.acct.id, Branch: branch, Debit: -value, Narration: what},
				ledger.JournalLine{Key: ledger.KeyStockDifferences, Branch: branch, Credit: -value, Narration: what})
		case value > 0:
			reclass = append(reclass, ledger.JournalLine{Key: ledger.KeyStockDifferences, Branch: branch, Debit: value, Narration: what},
				ledger.JournalLine{Account: *a.acct.id, Branch: branch, Credit: value, Narration: what})
		}
	}
	// The shift journal: the money vouchers, the rate difference, fuel to staff and the reclasses.
	lines := append(p.journalLines(branch), reclass...)
	if len(lines) > 0 {
		var ref string
		if err := tx.QueryRow(q.ctx, `SELECT ref_no FROM mpump_shifts WHERE id = $1`, shift).Scan(&ref); err != nil {
			return nil, err
		}
		if round > 0 {
			ref += fmt.Sprintf("/C%d", round)
		}
		src := shiftKey("journal", round, shift)
		if err := ledger.PostJournal(q.ctx, tx, ledger.Journal{Company: q.company, Branch: branch, Source: SourceShift, SourceID: src, Number: ref, Date: date,
			Narration: "Moving Pump shift " + ref + ": money vouchers and stock differences", Lines: lines}, q.p.UserID); err != nil {
			return nil, err
		}
		var total int64
		for _, l := range lines {
			total += l.Debit
		}
		if err := record(q, tx, branch, shift, round, "journal", src, ref, nil, "Shift journal", &total); err != nil {
			return nil, err
		}
		posted = append(posted, ref)
	}
	return posted, nil
}

type numberer func(docType, prefix string) (string, error)

// postInvoice bills one Net Sale through the shared invoice, stock and ledger engines; an invoice already
// made with the key is answered as it is.
func postInvoice(q *req, tx pgx.Tx, branch, typ uuid.UUID, state, branchName string, date time.Time, s planInvoice, key uuid.UUID, next numberer) (uuid.UUID, string, error) {
	var id uuid.UUID
	var no *string
	if err := tx.QueryRow(q.ctx, `SELECT id, invoice_no FROM sales_invoices WHERE company_id = $1 AND idempotency_key = $2`, q.company, key).Scan(&id, &no); err == nil {
		return id, deref(no), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", err
	}
	var c struct {
		code, name, gstin, stateCode, email, phone string
		address                                    json.RawMessage
		active                                     bool
	}
	if err := tx.QueryRow(q.ctx, `SELECT code, name, COALESCE(gstin, ''), state_code, COALESCE(email, ''), COALESCE(phone, ''), COALESCE(address, '{}'), is_active FROM customers WHERE id = $1`, s.customer).
		Scan(&c.code, &c.name, &c.gstin, &c.stateCode, &c.email, &c.phone, &c.address, &c.active); err != nil {
		return uuid.Nil, "", err
	}
	if !c.active {
		return uuid.Nil, "", problem(http.StatusConflict, "party_inactive", c.name+" is marked inactive; its Net Sale cannot be billed.")
	}
	snapshot, _ := json.Marshal(map[string]any{"id": s.customer, "code": c.code, "name": c.name, "gstin": c.gstin, "stateCode": c.stateCode, "state": tax.StateName(c.stateCode),
		"address": c.address, "email": c.email, "phone": c.phone})
	pos := state
	if c.gstin != "" {
		pos = c.stateCode
	}
	supply := "intra"
	if pos != state {
		supply = "inter"
	}
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, $3)`, q.company, branch, []uuid.UUID{s.item}).Scan(&hold); err != nil {
		return uuid.Nil, "", err
	}
	if hold != nil {
		return uuid.Nil, "", problem(http.StatusConflict, "billing_held", *hold)
	}
	var itemName, hsn, unit string
	var gst int64
	if err := tx.QueryRow(q.ctx, `SELECT name, COALESCE(hsn_code, ''), unit, (gst_rate * 100)::bigint FROM items WHERE id = $1`, s.item).Scan(&itemName, &hsn, &unit, &gst); err != nil {
		return uuid.Nil, "", err
	}
	var l tax.Line
	l.Taxable = tax.MulDiv(s.billedAmt, 10000, 1, 10000+gst)
	g := s.billedAmt - l.Taxable
	if supply == "intra" {
		l.CGST = g / 2
		l.SGST = g - l.CGST
	} else {
		l.IGST = g
	}
	l.Total = s.billedAmt
	rate := tax.MulDiv(l.Taxable, 1000, 1, s.billedQty)
	t := tax.ComputeTotals([]tax.Line{l})
	id = uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
		       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by)
		VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8, $9, $10, $11, $12::numeric, $13::numeric, $14::numeric, $15::numeric, $16::numeric, $17::numeric, $18, $19)`,
		id, q.company, branch, typ, date, s.customer, snapshot, pos, supply, trimTo("Vehicle "+s.vehicle, 80), trimTo("Moving Pump Net Sale from "+s.unit, 250),
		tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total), key, q.p.UserID); err != nil {
		return uuid.Nil, "", err
	}
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate, discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
		VALUES ($1, 1, $2, $3, $4, NULLIF($5, ''), $6::numeric, $7, $8::numeric, 0, $9::numeric, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14::numeric)`,
		id, q.company, s.item, itemName, hsn, tax.FormatFixed(s.billedQty, tax.ScaleQty), unit, tax.Money(rate), tax.Money(l.Taxable), tax.FormatFixed(gst, tax.ScalePct),
		tax.Money(l.CGST), tax.Money(l.SGST), tax.Money(l.IGST), tax.Money(l.Total)); err != nil {
		return uuid.Nil, "", err
	}
	need, err := stock.InvoiceNeed(q.ctx, tx, id)
	if err != nil {
		return uuid.Nil, "", err
	}
	if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: branch, BranchName: branchName, TypeID: &typ, On: date}, need); err != nil {
		return uuid.Nil, "", err
	}
	number, err := next(ledger.SourceSales, "SI")
	if err != nil {
		return uuid.Nil, "", err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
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
	q.audit(tx, "invoice_posted", "sales_invoice", id.String(), map[string]any{"number": number, "litres": tax.FormatFixed(s.billedQty, tax.ScaleQty), "total": tax.Money(t.Total), "customer": c.name})
	return id, number, nil
}

// postAdjustment posts one stock adjustment at cost (count reason) and answers its value (paise, − out).
func postAdjustment(q *req, tx pgx.Tx, branch, typ uuid.UUID, branchName string, date time.Time, a planAdj, key uuid.UUID, next numberer) (uuid.UUID, string, int64, error) {
	var id uuid.UUID
	var no string
	var value int64
	if err := tx.QueryRow(q.ctx, `SELECT d.id, COALESCE(d.doc_no, ''), COALESCE((SELECT (sum(value) * 100)::bigint FROM stock_doc_lines WHERE doc_id = d.id), 0)
		FROM stock_docs d WHERE d.company_id = $1 AND d.idempotency_key = $2`, q.company, key).Scan(&id, &no, &value); err == nil {
		return id, no, value, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", 0, err
	}
	if a.qty < 0 {
		if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: branch, BranchName: branchName, TypeID: &typ, On: date}, map[uuid.UUID]int64{a.item: -a.qty}); err != nil {
			return uuid.Nil, "", 0, err
		}
	}
	id = uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(q.ctx, `INSERT INTO stock_docs (id, company_id, kind, branch_id, doc_date, reason, reference, notes, idempotency_key, created_by)
		VALUES ($1, $2, 'adjustment', $3, $4, 'count', $5, $6, $7, $8)`, id, q.company, branch, date, trimTo(a.unitCode, 80), trimTo("Moving Pump: "+a.what, 250), key, q.p.UserID); err != nil {
		return uuid.Nil, "", 0, err
	}
	if _, err := tx.Exec(q.ctx, `INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value, note) VALUES ($1, 1, $2, $3, $4::numeric, 0, 0, $5)`,
		id, q.company, a.item, tax.FormatFixed(a.qty, tax.ScaleQty), trimTo(a.what, 250)); err != nil {
		return uuid.Nil, "", 0, err
	}
	number, err := next(stock.DocAdjustment, "SA")
	if err != nil {
		return uuid.Nil, "", 0, err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET status = 'posted', doc_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := stock.Adjustment(q.ctx, tx, id, q.p.UserID, false); err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := stock.PlaceDocMoves(q.ctx, tx, stock.DocAdjustment, id); err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := ledger.Post(q.ctx, tx, ledger.SourceAdjustment, id, q.p.UserID); err != nil {
		return uuid.Nil, "", 0, err
	}
	if err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(value) * 100)::bigint, 0) FROM stock_doc_lines WHERE doc_id = $1`, id).Scan(&value); err != nil {
		return uuid.Nil, "", 0, err
	}
	q.audit(tx, "adjustment_posted", "stock_adjustment", id.String(), map[string]any{"number": number, "unit": a.unitCode, "litres": tax.FormatFixed(a.qty, tax.ScaleQty)})
	return id, number, value, nil
}

// reopenShift answers POST /mpump/shifts/{shiftID}/reopen: Shift Correction Mode. The shift's posted
// documents of its round are reversed on today's date (never deleted), its unit moves are reversed,
// and the shift opens as Correction with the next round; the reclose posts afresh.
func (h *Handler) reopenShift(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 250 {
		reply(w, r, fieldErrors{"reason": "Give the reason for the correction, 3 to 250 characters."})
		return
	}
	q := begin(r)
	var reversed map[string]any
	err = h.tx(q, ResShift, authz.Approve, func(tx pgx.Tx) error {
		branch, _, status, _, err := shiftOf(q, tx, shift, authz.Approve, true)
		if err != nil {
			return err
		}
		if status != "closed" {
			return problem(http.StatusConflict, "not_closed", "Only a closed shift is opened for correction.")
		}
		var dayStatus string
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT d.status, s.correction_round FROM mpump_days d JOIN mpump_shifts s ON s.day_id = d.id WHERE s.id = $1 FOR UPDATE OF d`, shift).Scan(&dayStatus, &round); err != nil {
			return err
		}
		if dayStatus == "closed" {
			return problem(http.StatusConflict, "day_closed", "The day is closed; open the day for correction first.")
		}
		today := tax.TodayAt(time.Now())
		if reversed, err = reverseRound(q, tx, shift, branch, round, reason, today); err != nil {
			return err
		}
		next := round + 1
		raw, _ := json.Marshal(reversed)
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_corrections (company_id, branch_id, level, record_id, round, reason, opened_by, reversed) VALUES ($1, $2, 'shift', $3, $4, $5, $6, $7)`,
			q.company, branch, shift, next, reason, q.p.UserID, raw); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_shifts SET status = 'correction', correction_round = $2, closed_by = NULL, closed_at = NULL, version = version + 1, updated_by = $3, updated_at = now()
			WHERE id = $1`, shift, next, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "shift_correction_opened", "mpump_shift", shift.String(), map[string]any{"round": next, "reason": reason, "reversed": reversed})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"reversed": reversed})
}

// reverseRound reverses what a shift's close posted in one round, on the given date.
func reverseRound(q *req, tx pgx.Tx, shift, branch uuid.UUID, round int, reason string, on time.Time) (map[string]any, error) {
	why := trimTo("Moving Pump shift correction: "+reason, 200)
	rows, err := tx.Query(q.ctx, `SELECT id, kind, doc_id, COALESCE(doc_no, '') FROM mpump_postings WHERE shift_id = $1 AND round = $2 AND reversed_at IS NULL ORDER BY created_at DESC, id`, shift, round)
	if err != nil {
		return nil, err
	}
	type pr struct {
		id, doc   uuid.UUID
		kind, num string
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pr, error) {
		var x pr
		return x, r.Scan(&x.id, &x.kind, &x.doc, &x.num)
	})
	if err != nil {
		return nil, err
	}
	invoices, adjustments, journals := []string{}, []string{}, []string{}
	for _, p := range ps {
		switch p.kind {
		case "journal":
			if posted, err := ledger.Posted(q.ctx, tx, SourceShift, p.doc); err != nil {
				return nil, err
			} else if posted {
				if err := ledger.ReverseOn(q.ctx, tx, SourceShift, p.doc, q.p.UserID, why, &on); err != nil {
					return nil, err
				}
			}
			journals = append(journals, p.num)
		case "invoice":
			if err := cancelInvoice(q, tx, p.doc, why, on); err != nil {
				return nil, err
			}
			invoices = append(invoices, p.num)
		case "adjustment":
			if err := cancelAdjustment(q, tx, p.doc, why, on); err != nil {
				return nil, err
			}
			adjustments = append(adjustments, p.num)
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_postings SET reversed_at = now(), reversed_by = $2 WHERE id = $1`, p.id, q.p.UserID); err != nil {
			return nil, err
		}
	}
	// The units' close moves of the round come back with the same kinds and the opposite sign.
	tag, err := tx.Exec(q.ctx, `INSERT INTO mpump_unit_moves (company_id, branch_id, unit_id, item_id, qty, kind, source, source_id, day_id, round, remarks, created_by)
		SELECT company_id, branch_id, unit_id, item_id, -qty, kind, 'mpump_reverse', source_id, day_id, round, $3, $4 FROM mpump_unit_moves
		 WHERE source = 'mpump_close' AND round = $2 AND source_id IN (SELECT id FROM mpump_lines WHERE shift_id = $1)`, shift, round, trimTo(why, 250), q.p.UserID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"invoices": invoices, "adjustments": adjustments, "journals": journals, "unitMoves": tag.RowsAffected(), "on": on.Format(tax.DateLayout)}, nil
}

// cancelInvoice cancels a posted Moving Pump invoice the way Common's own cancel does: refused while an
// e-invoice or e-way bill is live, a receipt settles it or a note reduces it; its stock comes back by the
// stock engine and its journal is reversed on the given date.
func cancelInvoice(q *req, tx pgx.Tx, id uuid.UUID, reason string, on time.Time) error {
	var status string
	var no *string
	if err := tx.QueryRow(q.ctx, `SELECT status, invoice_no FROM sales_invoices WHERE id = $1 FOR UPDATE`, id).Scan(&status, &no); err != nil {
		return err
	}
	if status != "posted" {
		return nil
	}
	if irn, err := einvoice.Active(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
		return err
	} else if irn != "" {
		return problem(http.StatusConflict, "einvoice_active", "Invoice "+deref(no)+" has an e-invoice on the GST portal; cancel it there first.")
	}
	if ewb, err := einvoice.ActiveEWB(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
		return err
	} else if ewb != "" {
		return problem(http.StatusConflict, "ewaybill_active", "Invoice "+deref(no)+" has e-way bill "+ewb+"; cancel it first.")
	}
	if paid, err := ledger.Settled(q.ctx, tx, id); err != nil {
		return err
	} else if len(paid) > 0 {
		return problem(http.StatusConflict, "has_payments", "Receipts settle part of invoice "+deref(no)+" ("+strings.Join(paid, ", ")+"); cancel them, or allocate them elsewhere, first.")
	}
	if notes, err := ledger.Notes(q.ctx, tx, id); err != nil {
		return err
	} else if len(notes) > 0 {
		return problem(http.StatusConflict, "has_notes", "Approved notes reduce invoice "+deref(no)+" ("+strings.Join(notes, ", ")+"); cancel them first.")
	}
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3, version = version + 1 WHERE id = $1`,
		id, q.p.UserID, reason); err != nil {
		return err
	}
	if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, true); err != nil {
		return err
	}
	if err := ledger.ReverseOn(q.ctx, tx, ledger.SourceSales, id, q.p.UserID, reason, &on); err != nil {
		return err
	}
	q.audit(tx, "invoice_cancelled", "sales_invoice", id.String(), map[string]any{"number": deref(no), "reason": reason, "effectiveDate": on.Format(tax.DateLayout)})
	return nil
}

// cancelAdjustment cancels a posted Moving Pump stock adjustment: its stock reversed by the stock engine
// and its journal reversed on the given date.
func cancelAdjustment(q *req, tx pgx.Tx, id uuid.UUID, reason string, on time.Time) error {
	var status string
	var no *string
	if err := tx.QueryRow(q.ctx, `SELECT status, doc_no FROM stock_docs WHERE id = $1 FOR UPDATE`, id).Scan(&status, &no); err != nil {
		return err
	}
	if status != "posted" {
		return nil
	}
	if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3 WHERE id = $1`, id, q.p.UserID, reason); err != nil {
		return err
	}
	if err := stock.Adjustment(q.ctx, tx, id, q.p.UserID, true); err != nil {
		return err
	}
	if err := ledger.ReverseOn(q.ctx, tx, ledger.SourceAdjustment, id, q.p.UserID, reason, &on); err != nil {
		return err
	}
	q.audit(tx, "adjustment_cancelled", "stock_adjustment", id.String(), map[string]any{"number": deref(no), "reason": reason})
	return nil
}

// closeDay answers POST /mpump/days/{dayID}/close: every shift of the day closed, at least one.
func (h *Handler) closeDay(w http.ResponseWriter, r *http.Request) {
	day, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, correction_round FROM mpump_days WHERE id = $1 FOR UPDATE`, day).Scan(&branch, &status, &round); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, branch) {
			return pgx.ErrNoRows
		}
		if status == "closed" {
			return problem(http.StatusConflict, "day_closed", "This day is closed already.")
		}
		var shifts, open int
		if err := tx.QueryRow(q.ctx, `SELECT count(*), count(*) FILTER (WHERE status <> 'closed') FROM mpump_shifts WHERE day_id = $1`, day).Scan(&shifts, &open); err != nil {
			return err
		}
		if shifts == 0 {
			return problem(http.StatusConflict, "no_shift", "No shift was run this day; open and close its shift first.")
		}
		if open > 0 {
			return problem(http.StatusConflict, "shift_open", fmt.Sprintf("%d shift(s) of this day are open or in correction; close them first.", open))
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_days SET status = 'closed', closed_by = $2, closed_at = now(), version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1`, day, q.p.UserID); err != nil {
			return err
		}
		if round > 0 {
			if _, err := tx.Exec(q.ctx, `UPDATE mpump_corrections SET reclosed_by = $3, reclosed_at = now() WHERE level = 'day' AND record_id = $1 AND round = $2`, day, round, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "day_closed", "mpump_day", day.String(), map[string]any{"round": round})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reopenDay answers POST /mpump/days/{dayID}/reopen: Day Correction Mode. The day opens as Correction
// with its reason; its shifts stay closed until each is opened for correction on its own, and the day
// recloses once they are closed again. No new day can start at the branch while it is in correction.
func (h *Handler) reopenDay(w http.ResponseWriter, r *http.Request) {
	day, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 250 {
		reply(w, r, fieldErrors{"reason": "Give the reason for the correction, 3 to 250 characters."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, correction_round FROM mpump_days WHERE id = $1 FOR UPDATE`, day).Scan(&branch, &status, &round); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, branch) {
			return pgx.ErrNoRows
		}
		if status != "closed" {
			return problem(http.StatusConflict, "not_closed", "Only a closed day is opened for correction.")
		}
		var other int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM mpump_days WHERE branch_id = $1 AND id <> $2 AND status <> 'closed'`, branch, day).Scan(&other); err != nil {
			return err
		}
		if other > 0 {
			return problem(http.StatusConflict, "other_day_open", "Another day of this branch is open or in correction; close it first.")
		}
		next := round + 1
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_corrections (company_id, branch_id, level, record_id, round, reason, opened_by) VALUES ($1, $2, 'day', $3, $4, $5, $6)`,
			q.company, branch, day, next, reason, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_days SET status = 'correction', correction_round = $2, closed_by = NULL, closed_at = NULL, version = version + 1, updated_by = $3, updated_at = now()
			WHERE id = $1`, day, next, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "day_correction_opened", "mpump_day", day.String(), map[string]any{"round": next, "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
