package receipts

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
	"spjerp/internal/category"
	"spjerp/internal/codes"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/modguard"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

type lineInput struct {
	OrderLineNo int     `json:"orderLineNo"`
	Quantity    tax.Dec `json:"quantity"`
}

type receiptInput struct {
	OrderID     uuid.UUID   `json:"orderId"`
	ReceiptDate string      `json:"receiptDate"`
	ChallanNo   string      `json:"challanNo"`
	ChallanDate string      `json:"challanDate"`
	VehicleNo   string      `json:"vehicleNo"`
	Notes       string      `json:"notes"`
	Lines       []lineInput `json:"lines"`
	Version     int         `json:"version"`
}

type parsedLine struct {
	orderLine int
	qty       int64
}

type parsedReceipt struct {
	in          receiptInput
	date        time.Time
	challan     string
	challanDate *time.Time
	vehicle     string
	notes       string
	lines       []parsedLine
	order       *orderState
	values      []int64
	total       int64
}

var (
	challanPattern = regexp.MustCompile(`^[A-Z0-9/-]{1,30}$`)
	vehiclePattern = regexp.MustCompile(`^[A-Z0-9 -]{4,15}$`)
)

func (in *receiptInput) parse() (*parsedReceipt, map[string]string) {
	p := &parsedReceipt{in: *in}
	f := map[string]string{}
	today := tax.Today()
	var err error
	if in.OrderID == uuid.Nil {
		f["orderId"] = "Choose the purchase order the goods came against."
	}
	if p.date, err = time.Parse(tax.DateLayout, in.ReceiptDate); err != nil {
		f["receiptDate"] = "Enter the date the goods arrived."
	} else if p.date.After(today) {
		f["receiptDate"] = "It cannot be in the future."
	} else if tax.BeforeBooksStart(p.date) {
		f["receiptDate"] = "Use a date on or after 1 January 2008."
	}
	p.challan = strings.ToUpper(strings.Join(strings.Fields(in.ChallanNo), ""))
	if p.challan != "" && !challanPattern.MatchString(p.challan) {
		f["challanNo"] = "Use up to 30 letters, digits, / or -, as on the challan."
	}
	if strings.TrimSpace(in.ChallanDate) != "" {
		d, err := time.Parse(tax.DateLayout, in.ChallanDate)
		switch {
		case err != nil:
			f["challanDate"] = "Enter the challan's date, or leave it empty."
		case f["receiptDate"] == "" && d.After(p.date):
			f["challanDate"] = "A challan cannot be dated after the goods arrived."
		default:
			p.challanDate = &d
		}
	}
	p.vehicle = strings.ToUpper(strings.Join(strings.Fields(in.VehicleNo), " "))
	if p.vehicle != "" && !vehiclePattern.MatchString(p.vehicle) {
		f["vehicleNo"] = "Use 4 to 15 letters and digits, like MH12AB1234."
	}
	p.notes = strings.TrimSpace(in.Notes)
	if httpx.CharCount(p.notes) > 1000 {
		f["notes"] = "Keep it under 1,000 characters."
	}
	if len(in.Lines) == 0 {
		f["lines"] = "Enter the quantity received on at least one line."
	}
	seen := map[int]bool{}
	for i, l := range in.Lines {
		key := fmt.Sprintf("lines.%d.", i)
		pl := parsedLine{orderLine: l.OrderLineNo}
		if seen[l.OrderLineNo] {
			f[key+"orderLineNo"] = "This line is already on the receipt."
		}
		seen[l.OrderLineNo] = true
		if pl.qty, err = tax.ParseFixed(string(l.Quantity), tax.ScaleQty); err != nil || pl.qty <= 0 {
			f[key+"quantity"] = "Enter a quantity above 0, up to 3 decimals."
		}
		p.lines = append(p.lines, pl)
	}
	return p, f
}

// orderState is the purchase order a receipt is made against, read under a row lock so two
// receipts against the same order are checked one after the other.
type orderState struct {
	id         uuid.UUID
	number     *string
	status     string
	date       time.Time
	branch     uuid.UUID
	branchNm   string
	typeID     uuid.UUID
	supplierID uuid.UUID
	supplier   json.RawMessage
	supName    string
	directBill *string // a live bill made straight from the order
	hasBill    bool
	lines      map[int]orderLine
	order      []int
}

type orderLine struct {
	no              int
	itemID          uuid.UUID
	desc, hsn, unit string
	qty, rate       int64 // rate after discount, in paise
	received        int64 // by other approved receipts
}

func lockOrder(q *req, tx pgx.Tx, id, exclude uuid.UUID) (*orderState, error) {
	o := &orderState{id: id, lines: map[int]orderLine{}}
	err := tx.QueryRow(q.ctx, `
		SELECT o.order_no, o.status, o.order_date, o.branch_id, b.name, o.business_type_id, o.supplier_id, o.party,
		       COALESCE(o.party->>'name', '')
		  FROM orders o JOIN branches b ON b.id = o.branch_id
		 WHERE o.id = $1 AND o.kind = 'purchase_order' AND o.deleted_at IS NULL FOR UPDATE OF o`, id).
		Scan(&o.number, &o.status, &o.date, &o.branch, &o.branchNm, &o.typeID, &o.supplierID, &o.supplier, &o.supName)
	if err != nil {
		return nil, err
	}
	err = tx.QueryRow(q.ctx, `SELECT bill_no FROM purchase_bills WHERE order_id = $1 AND deleted_at IS NULL AND status <> 'cancelled'
		ORDER BY created_at DESC LIMIT 1`, id).Scan(&o.directBill)
	switch {
	case err == nil:
		o.hasBill = true
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `
		SELECT l.line_no, l.item_id, l.description, l.hsn_code, l.unit, (l.quantity * 1000)::bigint,
		       (round(l.taxable / l.quantity, 2) * 100)::bigint,
		       (COALESCE((SELECT sum(gl.quantity) FROM goods_receipts g JOIN goods_receipt_lines gl ON gl.receipt_id = g.id
		                   WHERE g.order_id = l.order_id AND gl.order_line_no = l.line_no
		                     AND g.status = 'posted' AND g.deleted_at IS NULL AND g.id <> $2), 0) * 1000)::bigint
		  FROM order_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.order_id = $1 ORDER BY l.line_no`, id, exclude)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (orderLine, error) {
		var l orderLine
		err := r.Scan(&l.no, &l.itemID, &l.desc, &l.hsn, &l.unit, &l.qty, &l.rate, &l.received)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	for _, l := range list {
		o.lines[l.no] = l
		o.order = append(o.order, l.no)
	}
	return o, nil
}

func (o *orderState) label() string {
	if o.number != nil {
		return "purchase order " + *o.number
	}
	return "the purchase order"
}

// receivable says why goods cannot be received against the order, or "".
func (o *orderState) receivable() string {
	switch {
	case o.status != "posted":
		return "Goods can only be received against an approved purchase order."
	case o.hasBill:
		where := "a draft bill"
		if o.directBill != nil {
			where = "bill " + *o.directBill
		}
		return fmt.Sprintf("This purchase order was billed directly as %s, so its goods came in with the bill.", where)
	case len(o.lines) == 0:
		return "This purchase order has no goods to receive, only services or free-typed lines."
	}
	return ""
}

// check holds the parsed receipt against its order and works out the values. exclude is the
// receipt itself, so its own lines (none while a draft) are not counted twice.
func (h *Handler) check(q *req, tx pgx.Tx, p *parsedReceipt, action authz.Action, exclude uuid.UUID) error {
	o, err := lockOrder(q, tx, p.in.OrderID, exclude)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"orderId": "Choose an approved purchase order of this company."})
	}
	if err != nil {
		return err
	}
	if msg := o.receivable(); msg != "" {
		return invalid(map[string]string{"orderId": msg})
	}
	var partyActive bool
	if err := tx.QueryRow(q.ctx, `SELECT is_active FROM suppliers WHERE id = $1`, o.supplierID).Scan(&partyActive); err != nil {
		return err
	}
	if !partyActive {
		return conflict("party_inactive", o.supName+" is marked inactive. Make the supplier active again before receiving its goods.")
	}
	if !q.perms.CanAt(resource, action, o.branch) {
		return forbidden(fmt.Sprintf("You cannot %s goods receipts at %s.", verb(action), o.branchNm))
	}
	// A goods receipt keeps its order's branch and line of business. When enforced, that
	// combination must still be mapped and the right there must come from a grant whose place is
	// stated, at the receipt's own create, edit and approval.
	if err := opscope.Check(q.ctx, tx, q.perms, resource, action, o.branch, o.branchNm, o.typeID); err != nil {
		return err
	}
	if p.date.Before(o.date) {
		return invalid(map[string]string{"receiptDate": fmt.Sprintf("It cannot be before the order date, %s.", o.date.Format("2 Jan 2006"))})
	}
	p.order = o
	bad := map[string]string{}
	p.values, p.total = make([]int64, len(p.lines)), 0
	for i, l := range p.lines {
		key := fmt.Sprintf("lines.%d.", i)
		ol, ok := o.lines[l.orderLine]
		if !ok {
			bad[key+"orderLineNo"] = "This line is not a goods line of the order."
			continue
		}
		if left := ol.qty - ol.received; l.qty > left {
			bad[key+"quantity"] = fmt.Sprintf("At most %s %s is left to receive on this line.", tax.FormatFixed(max(left, 0), tax.ScaleQty), ol.unit)
		}
		p.values[i] = tax.ComputeLine(l.qty, ol.rate, 0, 0, true).Taxable
		p.total += p.values[i]
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	return nil
}

func writeLines(q *req, tx pgx.Tx, id uuid.UUID, p *parsedReceipt) error {
	for i, l := range p.lines {
		ol := p.order.lines[l.orderLine]
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO goods_receipt_lines (receipt_id, line_no, company_id, order_line_no, item_id, description, hsn_code,
			                                 quantity, unit, rate, value)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10::numeric, $11::numeric)`,
			id, i+1, q.company, l.orderLine, ol.itemID, ol.desc, ol.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), ol.unit,
			tax.Money(ol.rate), tax.Money(p.values[i])); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in receiptInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, fields := in.parse()
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	v, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This goods receipt needs a safe request identity. Reload the page and try again.",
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
		return tx.QueryRow(q.ctx, `SELECT id FROM goods_receipts WHERE idempotency_key = $1`, *key).Scan(&id)
	}
	err = h.tx(q, authz.Create, func(tx pgx.Tx) error {
		if key != nil {
			replay := func() (bool, error) {
				err := findKey(tx)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				var branch uuid.UUID
				if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM goods_receipts WHERE id = $1`, id).Scan(&branch); err != nil {
					return false, err
				}
				if !q.perms.CanSeeSaved(resource, branch, nil) {
					return false, forbidden("You cannot read this goods receipt.")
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
		if err := h.check(q, tx, p, authz.Create, id); err != nil {
			return err
		}
		if err := holdInventory(q, tx, p.order.branch); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		o := p.order
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO goods_receipts (id, company_id, branch_id, business_type_id, receipt_date, order_id, supplier_id, supplier,
			       challan_no, challan_date, vehicle_no, notes, total_value, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10, NULLIF($11, ''), NULLIF($12, ''), $13::numeric, $14, $15)`,
			id, q.company, o.branch, o.typeID, p.date, o.id, o.supplierID, o.supplier, p.challan, p.challanDate, p.vehicle,
			p.notes, tax.Money(p.total), key, q.p.UserID); err != nil {
			return err
		}
		if err := writeLines(q, tx, id, p); err != nil {
			return err
		}
		q.audit(tx, resource+"_created", id.String(), map[string]any{"order": o.number, "supplier": o.supName, "value": tax.Money(p.total)})
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		status = http.StatusOK
		err = h.tx(q, authz.Create, func(tx pgx.Tx) error {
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

type receiptState struct {
	status   string
	version  int
	branch   uuid.UUID
	branchNm string
	number   *string
	orderID  uuid.UUID
	supplier string
	value    string
	date     time.Time
}

func lockReceipt(q *req, tx pgx.Tx, id uuid.UUID) (receiptState, error) {
	var s receiptState
	err := tx.QueryRow(q.ctx, `
		SELECT g.status, g.version, g.branch_id, b.name, g.receipt_no, g.order_id, g.supplier->>'name', g.total_value::text, g.receipt_date
		  FROM goods_receipts g JOIN branches b ON b.id = g.branch_id
		 WHERE g.id = $1 AND g.deleted_at IS NULL FOR UPDATE OF g`, id).
		Scan(&s.status, &s.version, &s.branch, &s.branchNm, &s.number, &s.orderID, &s.supplier, &s.value, &s.date)
	return s, err
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "receiptID")
	if !ok {
		return
	}
	var in receiptInput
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
	err := h.tx(q, authz.Edit, func(tx pgx.Tx) error {
		s, err := lockReceipt(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resource, authz.Edit, s.branch) {
			return forbidden("You cannot edit goods receipts at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "Only drafts can be edited. An approved goods receipt can be cancelled and made again.")
		}
		if in.Version != s.version {
			return conflict("stale", "Someone else saved this goods receipt after you opened it. Reload it to see their changes.")
		}
		if in.OrderID != s.orderID {
			return invalid(map[string]string{"orderId": "The order of a goods receipt cannot be changed. Delete this draft and make a new one."})
		}
		if err := h.check(q, tx, p, authz.Edit, id); err != nil {
			return err
		}
		if err := holdInventory(q, tx, s.branch); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE goods_receipts SET receipt_date = $2, challan_no = NULLIF($3, ''), challan_date = $4, vehicle_no = NULLIF($5, ''),
			       notes = NULLIF($6, ''), total_value = $7::numeric, version = version + 1, updated_by = $8, updated_at = now()
			 WHERE id = $1`,
			id, p.date, p.challan, p.challanDate, p.vehicle, p.notes, tax.Money(p.total), q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM goods_receipt_lines WHERE receipt_id = $1`, id); err != nil {
			return err
		}
		if err := writeLines(q, tx, id, p); err != nil {
			return err
		}
		version = s.version + 1
		q.audit(tx, resource+"_updated", id.String(), map[string]any{"supplier": s.supplier, "value": tax.Money(p.total)})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
}

// storedInput reads a draft receipt back as input, to check it again at approval.
func storedInput(q *req, tx pgx.Tx, id uuid.UUID, s receiptState) (*parsedReceipt, error) {
	p := &parsedReceipt{in: receiptInput{OrderID: s.orderID}, date: s.date}
	rows, err := tx.Query(q.ctx, `SELECT order_line_no, (quantity * 1000)::bigint FROM goods_receipt_lines
		WHERE receipt_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	p.lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (parsedLine, error) {
		var l parsedLine
		err := r.Scan(&l.orderLine, &l.qty)
		return l, err
	})
	return p, err
}

func (h *Handler) approve(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "receiptID")
	if !ok {
		return
	}
	q := begin(r)
	var number string
	err := h.tx(q, authz.Approve, func(tx pgx.Tx) error {
		s, err := lockReceipt(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resource, authz.Approve, s.branch) {
			return forbidden("You cannot approve goods receipts at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "This goods receipt is already approved.")
		}
		if err := holdInventory(q, tx, s.branch); err != nil {
			return err
		}
		if s.date.After(tax.Today()) {
			return conflict("future", "This goods receipt is dated in the future. Edit its date first.")
		}
		// Other receipts may have been approved since this draft was saved, or the order changed.
		p, err := storedInput(q, tx, id, s)
		if err != nil {
			return err
		}
		if err := h.check(q, tx, p, authz.Approve, id); err != nil {
			var ce *clientError
			if errors.As(err, &ce) && ce.code == "validation" {
				msg := "Other receipts approved since this draft was saved leave less to receive on the order. Edit the draft and try again."
				if m := ce.fields["orderId"]; m != "" {
					msg = m
				}
				return conflict("over_limit", msg)
			}
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, s.date); err != nil {
			return err
		}
		var startMonth int
		var branchCode string
		if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
			WHERE c.id = $1 AND b.id = $2`, q.company, s.branch).Scan(&startMonth, &branchCode); err != nil {
			return err
		}
		fy := tax.FiscalYear(s.date, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, s.branch, resource, fy); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, s.branch, resource, fy).Scan(&n); err != nil {
			return err
		}
		issued, nerr := codes.IssueNumber(branchCode, "GR", fy, n, s.date, fmt.Sprintf("%s/GRN/%s/%04d", branchCode, fy, n))
		if nerr != nil {
			return conflict("number_refused", nerr.Error())
		}
		number = issued
		if _, err := tx.Exec(q.ctx, `UPDATE goods_receipts SET status = 'posted', receipt_no = $2, posted_by = $3, posted_at = now(),
			version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		if err := stock.GoodsReceipt(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		if err := ledger.GoodsReceipt(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, resource+"_approved", id.String(), map[string]any{"number": number, "order": p.order.number,
			"supplier": s.supplier, "value": s.value})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
}

// liveBills lists the bills (drafts included) made from a receipt that are not cancelled.
func liveBills(q *req, tx pgx.Tx, id uuid.UUID) ([]string, error) {
	rows, err := tx.Query(q.ctx, `SELECT COALESCE(bill_no, 'a draft bill') FROM purchase_bills
		WHERE receipt_id = $1 AND deleted_at IS NULL AND status <> 'cancelled' ORDER BY created_at`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "receiptID")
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
	err := h.tx(q, authz.Delete, func(tx pgx.Tx) error {
		s, err := lockReceipt(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resource, authz.Delete, s.branch) {
			return forbidden("You cannot cancel goods receipts at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return conflict("not_posted", "Only approved goods receipts can be cancelled. A draft can be deleted.")
		}
		if msg, err := modguard.CheckCancel(q.ctx, tx, modguard.StockDoc, id); err != nil {
			return err
		} else if msg != "" {
			return conflict("module_owned", msg)
		}
		if bills, err := liveBills(q, tx, id); err != nil {
			return err
		} else if len(bills) > 0 {
			return conflict("has_bills", "Bills were made from this goods receipt ("+strings.Join(bills, ", ")+
				"). Delete or cancel them before cancelling the receipt.")
		}
		need, err := stock.ReceiptCancelNeed(q.ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: s.branch, BranchName: s.branchNm, Hard: true, On: s.date,
		}, need); err != nil {
			var short *stock.ShortError
			if errors.As(err, &short) {
				return conflict("short_stock", "This goods receipt cannot be cancelled because the goods are no longer all at "+s.branchNm+".")
			}
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE goods_receipts SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
			cancel_reason = $3, version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := stock.GoodsReceipt(q.ctx, tx, id, q.p.UserID, true); err != nil {
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, resource, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		q.audit(tx, resource+"_cancelled", id.String(), map[string]any{"number": *s.number, "supplier": s.supplier, "reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "receiptID")
	if !ok {
		return
	}
	q := begin(r)
	err := h.tx(q, authz.Delete, func(tx pgx.Tx) error {
		s, err := lockReceipt(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resource, authz.Delete, s.branch) {
			return forbidden("You cannot delete goods receipts at " + s.branchNm + ".")
		}
		if s.status != "draft" {
			return conflict("not_draft", "A numbered goods receipt cannot be deleted. Cancel it instead.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE goods_receipts SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
			id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, resource+"_deleted", id.String(), map[string]any{"supplier": s.supplier, "value": s.value})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Make bill ----

var supplierInvoicePattern = regexp.MustCompile(`^[A-Z0-9/-]{1,16}$`)

// makeBill turns what is left to bill on an approved receipt into a draft purchase bill. Prices,
// discounts and GST come from the purchase order; each bill line points back at its receipt line.
// The draft is checked, edited if the supplier's invoice differs, and approved on the bill screen.
func (h *Handler) makeBill(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "receiptID")
	if !ok {
		return
	}
	var in struct {
		SupplierInvoiceNo   string `json:"supplierInvoiceNo"`
		SupplierInvoiceDate string `json:"supplierInvoiceDate"`
		DocumentDate        string `json:"documentDate"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	today := tax.Today()
	f := map[string]string{}
	invNo := strings.ToUpper(strings.Join(strings.Fields(in.SupplierInvoiceNo), ""))
	if invNo == "" {
		f["supplierInvoiceNo"] = "Enter the number printed on the supplier's invoice."
	} else if !supplierInvoicePattern.MatchString(invNo) {
		f["supplierInvoiceNo"] = "Use up to 16 letters, digits, / or -, as on the supplier's invoice."
	}
	invDate, err := time.Parse(tax.DateLayout, in.SupplierInvoiceDate)
	switch {
	case err != nil:
		f["supplierInvoiceDate"] = "Enter the date of the supplier's invoice."
	case invDate.After(today):
		f["supplierInvoiceDate"] = "A supplier's invoice cannot be dated in the future."
	case tax.BeforeBooksStart(invDate):
		f["supplierInvoiceDate"] = "Use a date on or after 1 January 2008."
	}
	docDate := today
	dateSent := strings.TrimSpace(in.DocumentDate) != ""
	if dateSent {
		parsed, err := time.Parse(tax.DateLayout, strings.TrimSpace(in.DocumentDate))
		switch {
		case err != nil:
			f["documentDate"] = "Enter the bill date."
		case parsed.After(today):
			f["documentDate"] = "A bill cannot be dated in the future."
		case tax.BeforeBooksStart(parsed):
			f["documentDate"] = "Use a date on or after 1 January 2008."
		default:
			docDate = parsed
		}
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	q := begin(r)
	billID, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	replay := false
	err = h.tx(q, authz.Read, func(tx pgx.Tx) error {
		s, err := lockReceipt(q, tx, id)
		if err != nil {
			return err
		}
		if s.status != "posted" {
			return conflict("not_posted", "Approve the goods receipt first.")
		}
		if !q.perms.CanAt(resBill, authz.Create, s.branch) {
			return forbidden("You cannot create purchase bills at " + s.branchNm + ".")
		}
		// The bill keeps the receipt's branch and line of business; when enforced, the pair must
		// still be eligible for creating a bill.
		var typeID uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT business_type_id FROM goods_receipts WHERE id = $1`, id).Scan(&typeID); err != nil {
			return err
		}
		if err := opscope.Check(q.ctx, tx, q.perms, resBill, authz.Create, s.branch, s.branchNm, typeID); err != nil {
			return err
		}
		var reverse, active bool
		var supply string
		var creditDays, startMonth int
		if err := tx.QueryRow(q.ctx, `
			SELECT o.reverse_charge, o.supply_type, s.is_active, COALESCE(s.credit_days, 0), c.fiscal_year_start
			  FROM orders o JOIN suppliers s ON s.id = o.supplier_id JOIN companies c ON c.id = o.company_id
			 WHERE o.id = $1`, s.orderID).Scan(&reverse, &supply, &active, &creditDays, &startMonth); err != nil {
			return err
		}
		if !active {
			return conflict("party_inactive", s.supplier+" is marked inactive. Make the supplier active again before making the bill.")
		}
		// What is left to bill on each line: received less what live bills (drafts too) take.
		rows, err := tx.Query(q.ctx, `
			SELECT g.line_no, g.item_id, g.description, g.hsn_code, g.unit,
			       ((g.quantity - COALESCE((SELECT sum(bl.quantity) FROM purchase_bills b JOIN purchase_bill_lines bl ON bl.bill_id = b.id
			                   WHERE b.receipt_id = g.receipt_id AND bl.receipt_line_no = g.line_no
			                     AND b.status <> 'cancelled' AND b.deleted_at IS NULL), 0)) * 1000)::bigint,
			       (ol.rate * 100)::bigint, (ol.discount_pct * 100)::bigint, (ol.gst_rate * 100)::bigint
			  FROM goods_receipt_lines g
			  JOIN goods_receipts r ON r.id = g.receipt_id
			  JOIN order_lines ol ON ol.order_id = r.order_id AND ol.line_no = g.order_line_no
			 WHERE g.receipt_id = $1 ORDER BY g.line_no`, id)
		if err != nil {
			return err
		}
		type billLine struct {
			receiptLine          int
			itemID               uuid.UUID
			desc, hsn, unit      string
			qty, rate, disc, gst int64
		}
		all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (billLine, error) {
			var l billLine
			err := r.Scan(&l.receiptLine, &l.itemID, &l.desc, &l.hsn, &l.unit, &l.qty, &l.rate, &l.disc, &l.gst)
			return l, err
		})
		if err != nil {
			return err
		}
		var lines []billLine
		var amounts []tax.Line
		for _, l := range all {
			if l.qty > 0 {
				lines = append(lines, l)
				amounts = append(amounts, tax.ComputeLineOn(invDate, l.qty, l.rate, l.disc, l.gst, supply == "intra"))
			}
		}
		if len(lines) == 0 {
			var existing uuid.UUID
			err := tx.QueryRow(q.ctx, `SELECT id FROM purchase_bills
				WHERE receipt_id = $1 AND upper(supplier_invoice_no) = $2 AND deleted_at IS NULL AND status <> 'cancelled'
				ORDER BY created_at DESC LIMIT 1`, id, invNo).Scan(&existing)
			if err == nil {
				var savedDate, savedBill time.Time
				if err := tx.QueryRow(q.ctx, `SELECT supplier_invoice_date, bill_date FROM purchase_bills WHERE id = $1`, existing).Scan(&savedDate, &savedBill); err != nil {
					return err
				}
				if !savedDate.Equal(invDate) {
					return conflict("bill_differs", "This goods receipt was already billed with a different supplier invoice date. Open the bill that was made.")
				}
				if dateSent && !savedBill.Equal(docDate) {
					return conflict("bill_differs", "This goods receipt was already billed on a different bill date. Open the bill that was made.")
				}
				billID, replay = existing, true
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if b, err := liveBills(q, tx, id); err != nil {
				return err
			} else if len(b) > 0 {
				return conflict("billed", "Everything on this goods receipt is already on "+strings.Join(b, ", ")+".")
			}
			return conflict("billed", "Everything on this goods receipt is already billed.")
		}
		t := tax.ComputeTotalsRC(amounts, reverse)
		billDate := docDate
		if !dateSent {
			if working := db.WorkingYear(q.ctx); working != "" && tax.FiscalYear(billDate, startMonth) != working {
				return invalid(map[string]string{"documentDate": "Enter a bill date in the financial year selected on screen."})
			}
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, billDate); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_date, supplier_id, supplier,
			       supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
			       reverse_charge, reference, notes, subtotal, cgst, sgst, igst, round_off, total, receipt_id, created_by)
			SELECT $2, g.company_id, g.branch_id, g.business_type_id, $3, o.supplier_id, o.party, $4, $5, $6, $7,
			       o.place_of_supply, o.supply_type, o.reverse_charge, g.receipt_no, o.notes,
			       $8::numeric, $9::numeric, $10::numeric, $11::numeric, $12::numeric, $13::numeric, g.id, $14
			  FROM goods_receipts g JOIN orders o ON o.id = g.order_id WHERE g.id = $1`,
			id, billID, billDate, invNo, invDate, tax.FiscalYear(invDate, startMonth), invDate.AddDate(0, 0, creditDays),
			tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total),
			q.p.UserID); err != nil {
			return err
		}
		for i, l := range lines {
			a := amounts[i]
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO purchase_bill_lines (bill_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
				                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total, receipt_line_no)
				VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, $10::numeric, $11::numeric, $12::numeric,
				        $13::numeric, $14::numeric, $15::numeric, $16::numeric, $17)`,
				billID, i+1, q.company, l.itemID, l.desc, l.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), l.unit, tax.Money(l.rate),
				tax.FormatFixed(l.disc, tax.ScalePct), tax.Money(a.Taxable), tax.FormatFixed(l.gst, tax.ScalePct),
				tax.Money(a.CGST), tax.Money(a.SGST), tax.Money(a.IGST), tax.Money(a.Total), l.receiptLine); err != nil {
				return err
			}
		}
		q.audit(tx, resource+"_billed", id.String(), map[string]any{"number": s.number, "billId": billID, "supplierInvoice": invNo})
		return nil
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "purchase_bills_supplier_invoice" {
		err = invalid(map[string]string{"supplierInvoiceNo": fmt.Sprintf("Invoice %s from this supplier is already recorded as a bill.", invNo)})
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if replay {
		status = http.StatusOK
	}
	httpx.JSON(w, status, map[string]any{"id": billID, "type": "purchase_bill", "status": "draft"})
}

func holdInventory(q *req, tx pgx.Tx, branch uuid.UUID) error {
	msg, err := category.Hold(q.ctx, tx, q.company, &branch, category.Inventory)
	if err != nil {
		return err
	}
	if msg != "" {
		return conflict("category_held", msg)
	}
	return nil
}
