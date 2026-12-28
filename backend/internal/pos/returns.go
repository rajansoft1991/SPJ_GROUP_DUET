package pos

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/listcols"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// resReturn is the series name of counter returns: AND/R2627/00001. Returns are rights on POS
// sales: taking goods back needs Edit, cancelling a return Delete.
const resReturn = "pos.return"

// returnRow is a counter return as lists show it.
type returnRow struct {
	ID            uuid.UUID `json:"id"`
	Number        string    `json:"number"`
	BranchID      uuid.UUID `json:"branchId"`
	Branch        string    `json:"branch"`
	SessionID     uuid.UUID `json:"sessionId"`
	SessionNo     string    `json:"sessionNo"`
	SessionOpen   bool      `json:"sessionOpen"`
	SaleID        uuid.UUID `json:"saleId"`
	SaleNo        string    `json:"saleNo"`
	SaleDate      string    `json:"saleDate"`
	Date          string    `json:"date"`
	PlaceOfSupply string    `json:"placeOfSupply"`
	CustomerGSTIN string    `json:"customerGstin"`
	CustomerName  string    `json:"customerName"`
	CustomerPhone string    `json:"customerPhone"`
	Reason        string    `json:"reason"`
	Items         int       `json:"items"`
	Subtotal      string    `json:"subtotal"`
	CGST          string    `json:"cgst"`
	SGST          string    `json:"sgst"`
	IGST          string    `json:"igst"`
	RoundOff      string    `json:"roundOff"`
	Total         string    `json:"total"`
	Cash          string    `json:"cash"`
	UPI           string    `json:"upi"`
	Card          string    `json:"card"`
	PaymentRef    string    `json:"paymentRef"`
	Status        string    `json:"status"`
	CreatedBy     string    `json:"createdBy"`
	CreatedAt     time.Time `json:"createdAt"`
	CancelledBy   *string   `json:"cancelledBy"`
	CancelledAt   *string   `json:"cancelledAt"`
	CancelReason  *string   `json:"cancelReason"`
	// DUET-FIX 11: quantity per unit. Counter documents are never edited, so they have no "updated by".
	Quantity []listcols.UnitQty `json:"quantity"`
}

var returnCols = `
	d.id, d.return_no, d.branch_id, b.name, d.session_id, s.session_no, s.status = 'open', d.sale_id, x.sale_no, x.sale_date::text,
	d.return_date::text, d.place_of_supply, d.customer_gstin, d.customer_name, d.customer_phone, d.reason,
	(SELECT count(*)::int FROM pos_return_lines l WHERE l.return_id = d.id),
	d.subtotal::text, d.cgst::text, d.sgst::text, d.igst::text, d.round_off::text, d.total::text, d.cash::text, d.upi::text, d.card::text,
	d.payment_ref, d.status, cu.full_name, d.created_at, xu.full_name, to_char(d.cancelled_at, 'YYYY-MM-DD"T"HH24:MI:SSOF'), d.cancel_reason,
	` + listcols.QtyByUnit("pos_return_lines l", "return_id", "d", "l.quantity", "l.unit")

const returnFrom = `
	  FROM pos_returns d
	  JOIN branches b ON b.id = d.branch_id
	  JOIN pos_sessions s ON s.id = d.session_id
	  JOIN pos_sales x ON x.id = d.sale_id
	  JOIN users cu ON cu.id = d.created_by
	  LEFT JOIN users xu ON xu.id = d.cancelled_by`

func scanReturn(row pgx.CollectableRow) (returnRow, error) {
	var x returnRow
	err := row.Scan(&x.ID, &x.Number, &x.BranchID, &x.Branch, &x.SessionID, &x.SessionNo, &x.SessionOpen, &x.SaleID, &x.SaleNo, &x.SaleDate,
		&x.Date, &x.PlaceOfSupply, &x.CustomerGSTIN, &x.CustomerName, &x.CustomerPhone, &x.Reason, &x.Items,
		&x.Subtotal, &x.CGST, &x.SGST, &x.IGST, &x.RoundOff, &x.Total, &x.Cash, &x.UPI, &x.Card,
		&x.PaymentRef, &x.Status, &x.CreatedBy, &x.CreatedAt, &x.CancelledBy, &x.CancelledAt, &x.CancelReason, &x.Quantity)
	return x, err
}

func (q *req) returnCan(x returnRow) map[string]bool {
	return map[string]bool{
		"cancel": x.Status == "posted" && x.SessionOpen && q.allowedAt(resSale, authz.Delete, x.BranchID),
		"print":  q.allowedAt(resSale, authz.Print, x.BranchID),
	}
}

func (h *Handler) listReturns(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	if status != "posted" && status != "cancelled" {
		status = ""
	}
	search := strings.TrimSpace(v.Get("q"))
	from, to := strings.TrimSpace(v.Get("from")), strings.TrimSpace(v.Get("to"))
	if _, err := time.Parse(tax.DateLayout, from); err != nil {
		from = ""
	}
	if _, err := time.Parse(tax.DateLayout, to); err != nil {
		to = ""
	}
	var sessionID, saleID *uuid.UUID
	if id, err := uuid.Parse(v.Get("session")); err == nil {
		sessionID = &id
	}
	if id, err := uuid.Parse(v.Get("sale")); err == nil {
		saleID = &id
	}
	page, _ := strconv.Atoi(v.Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []returnRow
	var total int
	var amount string
	counts := map[string]int{}
	err := h.tx(q, resSale, authz.View, func(tx pgx.Tx) error {
		where := ` WHERE ($1 = '' OR d.return_no ILIKE '%' || $1 || '%' OR x.sale_no ILIKE '%' || $1 || '%' OR d.customer_name ILIKE '%' || $1 || '%'
			OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = d.company_id AND r.new_no = d.return_no AND r.old_no ILIKE '%' || $1 || '%')
			  OR d.customer_phone LIKE '%' || $1 || '%')
			AND ($2 = '' OR d.return_date >= $2::date) AND ($3 = '' OR d.return_date <= $3::date) AND ($4::uuid IS NULL OR d.branch_id = $4)
			AND ($5::uuid IS NULL OR d.session_id = $5) AND ($6::uuid IS NULL OR d.sale_id = $6)`
		args := []any{search, from, to, q.pickBranch(v.Get("branch")), sessionID, saleID}
		from := ` FROM pos_returns d JOIN pos_sales x ON x.id = d.sale_id`
		rows, err := tx.Query(q.ctx, `SELECT d.status, count(*)::int`+from+where+` GROUP BY d.status`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var st string
			var n int
			if err := rows.Scan(&st, &n); err != nil {
				rows.Close()
				return err
			}
			counts[st] = n
			if status == "" || status == st {
				total += n
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(d.total), 0)::text`+from+where+` AND d.status = 'posted'`, args...).Scan(&amount); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT `+returnCols+returnFrom+where+` AND ($7 = '' OR d.status = $7)
			ORDER BY d.created_at DESC LIMIT $8 OFFSET $9`, append(args, status, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanReturn)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []returnRow{}
	}
	branches, err := h.branches(q, resSale, authz.View)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"returns": list, "total": total, "page": page, "pageSize": size, "counts": counts,
		"amount": amount, "branches": branches})
}

type returnLineInput struct {
	SaleLineNo int     `json:"saleLineNo"`
	Qty        tax.Dec `json:"qty"`
}

type returnInput struct {
	IdempotencyKey string            `json:"idempotencyKey"`
	SessionID      string            `json:"sessionId"`
	Reason         string            `json:"reason"`
	Lines          []returnLineInput `json:"lines"`
	Cash           tax.Dec           `json:"cash"`
	UPI            tax.Dec           `json:"upi"`
	Card           tax.Dec           `json:"card"`
	PaymentRef     string            `json:"paymentRef"`
}

// returnLine is a line of the sale with what was already taken back of it.
type returnLine struct {
	saleLine
	saleLineNo                                int
	soldQty, backQty                          int64 // thousandths
	soldTaxable, soldCGST, soldSGST, soldIGST int64 // the sale line's amounts
	soldTotal                                 int64
	backTaxable, backCGST, backSGST, backIGST int64 // already returned of them
	backTotal                                 int64
}

// share works out the part of a sale line taken back. The entitlement is the original line's
// posted amounts for everything returned so far, less what earlier returns already took.
// The last of the line takes whatever of the sale line is left, so parts add back to the sale.
func (l *returnLine) share(qty int64) {
	l.qty = qty
	cum := l.backQty + qty
	taxable, cgst, sgst, igst := l.soldTaxable, l.soldCGST, l.soldSGST, l.soldIGST
	if cum != l.soldQty && l.soldQty > 0 {
		// Each posted component is allocated on its own. Rounding the line total and the
		// taxable value separately can make cumulative GST fall, and the next part is then refused.
		taxable = tax.MulDiv(l.soldTaxable, cum, 1, l.soldQty)
		cgst = tax.MulDiv(l.soldCGST, cum, 1, l.soldQty)
		sgst = tax.MulDiv(l.soldSGST, cum, 1, l.soldQty)
		igst = tax.MulDiv(l.soldIGST, cum, 1, l.soldQty)
	}
	total := taxable + cgst + sgst + igst
	if cum == l.soldQty || l.soldQty <= 0 {
		total = l.soldTotal
	}
	l.taxable = taxable - l.backTaxable
	l.cgst, l.sgst, l.igst = cgst-l.backCGST, sgst-l.backSGST, igst-l.backIGST
	l.total = total - l.backTotal
}

func (h *Handler) createReturn(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	saleID, ok := urlID(w, r, "saleID")
	if !ok {
		return
	}
	var in returnInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	sessionID, err := uuid.Parse(in.SessionID)
	if err != nil {
		bad["sessionId"] = "Open a cash session first: the money goes back from its drawer."
	}
	var key *uuid.UUID
	k, err := uuid.Parse(strings.TrimSpace(in.IdempotencyKey))
	if err != nil {
		bad["idempotencyKey"] = "This return needs a safe request identity. Close this window and try again."
	} else {
		key = &k
	}
	reason := strings.TrimSpace(in.Reason)
	if httpx.CharCount(reason) < 3 || httpx.CharCount(reason) > 200 {
		bad["reason"] = "Say why the goods came back (3 to 200 characters)."
	}
	asked := map[int]int64{}
	var order []int
	for i, l := range in.Lines {
		f := "lines." + strconv.Itoa(i) + ".qty"
		s := strings.TrimSpace(string(l.Qty))
		if s == "" || s == "0" {
			continue
		}
		v, err := tax.ParseFixed(s, tax.ScaleQty)
		if err != nil || v < 0 {
			bad[f] = "Enter a quantity, up to 3 decimals."
			continue
		}
		if v == 0 {
			continue
		}
		if _, dup := asked[l.SaleLineNo]; dup {
			bad[f] = "This line is listed twice."
			continue
		}
		asked[l.SaleLineNo] = v
		order = append(order, l.SaleLineNo)
	}
	if len(asked) == 0 && len(bad) == 0 {
		bad["lines"] = "Enter the quantity that came back of at least one item."
	}
	cash := money(in.Cash, "cash", bad)
	upi := money(in.UPI, "upi", bad)
	card := money(in.Card, "card", bad)
	ref := strings.TrimSpace(in.PaymentRef)
	if httpx.CharCount(ref) > 60 {
		bad["paymentRef"] = "Keep the reference under 60 characters."
	}
	if len(bad) > 0 {
		fail(w, r, invalid(bad))
		return
	}
	id := uuid.Must(uuid.NewV7())
	var no, totalText string
	err = h.tx(q, resSale, authz.Edit, func(tx pgx.Tx) error {
		if key != nil {
			replay := func() (bool, error) {
				var owner uuid.UUID
				err := tx.QueryRow(q.ctx, `SELECT id, sale_id, return_no, total::text FROM pos_returns WHERE idempotency_key = $1`, *key).Scan(&id, &owner, &no, &totalText)
				if err == pgx.ErrNoRows {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				if owner != saleID {
					return false, idem.ErrOtherTarget
				}
				return true, idem.SameTarget(q.ctx, tx, q.company, key, saleID, httpx.Raw(r))
			}
			if found, err := replay(); err != nil || found {
				return err
			}
			if _, err := idem.HoldTarget(q.ctx, tx, q.company, key, saleID, httpx.Raw(r)); err != nil {
				return err
			}
			if found, err := replay(); err != nil || found {
				return err
			}
		}
		// The sale, locked so two returns of it cannot both take the same goods back.
		var saleBranch uuid.UUID
		var saleNo, saleStatus, pos, gstin, name, phone, branchName string
		var saleTotal int64
		err := tx.QueryRow(q.ctx, `SELECT d.branch_id, b.name, d.sale_no, d.status, d.place_of_supply, d.customer_gstin, d.customer_name,
			d.customer_phone, (d.total * 100)::bigint
			FROM pos_sales d JOIN branches b ON b.id = d.branch_id WHERE d.id = $1 FOR UPDATE OF d`, saleID).
			Scan(&saleBranch, &branchName, &saleNo, &saleStatus, &pos, &gstin, &name, &phone, &saleTotal)
		if err != nil {
			return err
		}
		if saleStatus != "posted" {
			return conflict("cancelled", "Sale "+saleNo+" is cancelled, so nothing of it can come back.")
		}
		if !q.allowedAt(resSale, authz.Edit, saleBranch) {
			return forbidden("You may not take goods back at this store.")
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, saleBranch, branchName); err != nil {
			return err
		}
		var sessBranch, openedBy uuid.UUID
		var sessStatus, sessNo string
		var opening int64
		err = tx.QueryRow(q.ctx, `SELECT branch_id, opened_by, status, session_no, (opening_cash * 100)::bigint
			FROM pos_sessions WHERE id = $1 FOR UPDATE`, sessionID).Scan(&sessBranch, &openedBy, &sessStatus, &sessNo, &opening)
		if err == pgx.ErrNoRows {
			return invalid(map[string]string{"sessionId": "Open a cash session first: the money goes back from its drawer."})
		} else if err != nil {
			return err
		}
		if sessStatus != "open" {
			return conflict("session_closed", "Session "+sessNo+" is closed. Open a new session to take goods back.")
		}
		if openedBy != q.p.UserID {
			return forbidden("You can pay money back only from a cash session you opened.")
		}
		if sessBranch != saleBranch {
			return conflict("other_store", "Sale "+saleNo+" was made at "+branchName+". Take the goods back there, from a session at that store.")
		}
		today := tax.Today()
		if err := ledger.CheckOpen(q.ctx, tx, q.company, today); err != nil {
			return err
		}
		// The sale's lines with what has come back of each so far.
		rows, err := tx.Query(q.ctx, `
			SELECT l.line_no, l.item_id, l.description, l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.price * 100)::bigint,
			       (l.discount_pct * 100)::bigint, (l.gst_rate * 100)::bigint,
			       (l.taxable * 100)::bigint, (l.cgst * 100)::bigint, (l.sgst * 100)::bigint, (l.igst * 100)::bigint, (l.total * 100)::bigint,
			       (COALESCE(sum(rl.quantity), 0) * 1000)::bigint, (COALESCE(sum(rl.taxable), 0) * 100)::bigint,
			       (COALESCE(sum(rl.cgst), 0) * 100)::bigint, (COALESCE(sum(rl.sgst), 0) * 100)::bigint,
			       (COALESCE(sum(rl.igst), 0) * 100)::bigint, (COALESCE(sum(rl.total), 0) * 100)::bigint
			  FROM pos_sale_lines l
			  LEFT JOIN (pos_return_lines rl JOIN pos_returns r ON r.id = rl.return_id AND r.status = 'posted')
			         ON r.sale_id = l.sale_id AND rl.sale_line_no = l.line_no
			 WHERE l.sale_id = $1
			 GROUP BY l.line_no, l.item_id, l.description, l.hsn_code, l.unit, l.quantity, l.price, l.discount_pct, l.gst_rate,
			          l.taxable, l.cgst, l.sgst, l.igst, l.total
			 ORDER BY l.line_no`, saleID)
		if err != nil {
			return err
		}
		sale := map[int]*returnLine{}
		var allBack = true
		for rows.Next() {
			l := &returnLine{}
			if err := rows.Scan(&l.saleLineNo, &l.item, &l.desc, &l.hsn, &l.unit, &l.soldQty, &l.price, &l.discount, &l.rate,
				&l.soldTaxable, &l.soldCGST, &l.soldSGST, &l.soldIGST, &l.soldTotal,
				&l.backQty, &l.backTaxable, &l.backCGST, &l.backSGST, &l.backIGST, &l.backTotal); err != nil {
				rows.Close()
				return err
			}
			sale[l.saleLineNo] = l
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		fields := map[string]string{}
		var lines []*returnLine
		for i, n := range order {
			f := "lines." + strconv.Itoa(i) + ".qty"
			for j, l := range in.Lines {
				if l.SaleLineNo == n {
					f = "lines." + strconv.Itoa(j) + ".qty"
				}
			}
			l, ok := sale[n]
			if !ok {
				fields[f] = "This line is not on sale " + saleNo + "."
				continue
			}
			left := l.soldQty - l.backQty
			if asked[n] > left {
				if left == 0 {
					fields[f] = "All of this item has already come back."
				} else {
					fields[f] = "Only " + qtyText(left) + " " + l.unit + " of this item can still come back."
				}
				continue
			}
			l.share(asked[n])
			lines = append(lines, l)
		}
		if len(fields) > 0 {
			return invalid(fields)
		}
		for n, l := range sale {
			if l.backQty+asked[n] != l.soldQty {
				allBack = false
			}
		}
		var subtotal, cgst, sgst, igst, sum int64
		for _, l := range lines {
			if l.taxable < 0 || l.cgst < 0 || l.sgst < 0 || l.igst < 0 || l.total < 0 {
				return conflict("over_refunded", "Sale "+saleNo+" has already been refunded for more than it cost. Reconcile it manually. This return was not saved.")
			}
			subtotal += l.taxable
			cgst += l.cgst
			sgst += l.sgst
			igst += l.igst
			sum += l.total
		}
		// Line totals are the unrounded entitlement. Header totals are what was actually paid back.
		var priorLines, before int64
		if err := tx.QueryRow(q.ctx, `SELECT (COALESCE(sum(rl.total), 0) * 100)::bigint
			FROM pos_return_lines rl JOIN pos_returns r ON r.id = rl.return_id
			WHERE r.sale_id = $1 AND r.status = 'posted'`, saleID).Scan(&priorLines); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT (COALESCE(sum(total), 0) * 100)::bigint FROM pos_returns
			WHERE sale_id = $1 AND status = 'posted'`, saleID).Scan(&before); err != nil {
			return err
		}
		rounded := refundDue(priorLines, sum, before, saleTotal, allBack)
		if rounded < 0 {
			return conflict("over_refunded", "Sale "+saleNo+" has already been refunded for more than it cost. Reconcile it manually. This return was not saved.")
		}
		roundOff := rounded - sum
		if cash+upi+card != rounded {
			return invalid(map[string]string{"cash": "The cash, UPI and card amounts must add up to the refund of ₹" + tax.Money(rounded) + "."})
		}
		if cash > 0 {
			drawer, err := drawerCash(q, tx, sessionID, opening)
			if err != nil {
				return err
			}
			if cash > drawer {
				return invalid(map[string]string{"cash": "Only ₹" + tax.Money(drawer) + " should be in the drawer of session " + sessNo +
					". Pay the rest back by UPI or card."})
			}
		}
		if no, err = nextNumber(q, tx, saleBranch, resReturn, "R", 5, today); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO pos_returns (id, company_id, branch_id, session_id, sale_id, return_no, return_date, place_of_supply, customer_gstin,
			                         customer_name, customer_phone, reason, subtotal, cgst, sgst, igst, round_off, total, cash, upi, card,
			                         payment_ref, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24)`,
			id, q.company, saleBranch, sessionID, saleID, no, today, pos, gstin, name, phone, reason,
			tax.Money(subtotal), tax.Money(cgst), tax.Money(sgst), tax.Money(igst), tax.Money(roundOff), tax.Money(rounded),
			tax.Money(cash), tax.Money(upi), tax.Money(card), ref, key, q.p.UserID); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO pos_return_lines (return_id, line_no, company_id, sale_line_no, item_id, description, hsn_code, quantity, unit,
				                              price, discount_pct, gst_rate, taxable, cgst, sgst, igst, total)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
				id, i+1, q.company, l.saleLineNo, l.item, l.desc, l.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), l.unit, tax.Money(l.price),
				tax.FormatFixed(l.discount, 2), tax.FormatFixed(l.rate, 2), tax.Money(l.taxable), tax.Money(l.cgst), tax.Money(l.sgst),
				tax.Money(l.igst), tax.Money(l.total)); err != nil {
				return err
			}
		}
		if err := stock.POSReturn(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		if err := ledger.POSReturn(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		totalText = tax.Money(rounded)
		q.audit(tx, "pos.return_created", "pos_return", id.String(), map[string]any{"number": no, "sale": saleNo, "total": totalText,
			"lines": len(lines), "cash": tax.Money(cash), "upi": tax.Money(upi), "card": tax.Money(card), "reason": reason})
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		err = h.tx(q, resSale, authz.Edit, func(tx pgx.Tx) error {
			var owner uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT id, sale_id, return_no, total::text FROM pos_returns WHERE idempotency_key = $1`, *key).Scan(&id, &owner, &no, &totalText); err != nil {
				return err
			}
			if owner != saleID {
				return idem.ErrOtherTarget
			}
			return idem.SameTarget(q.ctx, tx, q.company, key, saleID, httpx.Raw(r))
		})
	}
	if err != nil {
		var ce *clientError
		if errors.As(err, &ce) && ce.code == "over_refunded" {
			// The posted returns stay as they are. The refusal itself is the reconciliation flag.
			q.audit(h.pool, "pos.return_over_refunded_refused", "pos_sale", saleID.String(), map[string]any{
				"sale": saleID.String()})
		}
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "number": no, "total": totalText})
}

// refundDue is the money to pay back for this return, in paise. Rounding is applied once to the
// cumulative line entitlement of everything returned so far, then earlier posted refunds are
// subtracted, so separate partial returns cannot add up to more than the sale. When the whole
// sale is back, the refund is whatever of the sale total has not already been paid back. A
// negative result means the sale was already refunded for more than it cost.
func refundDue(priorLineTotals, thisLineTotals, priorRefunds, saleTotal int64, allBack bool) int64 {
	if allBack {
		return saleTotal - priorRefunds
	}
	cumulative := priorLineTotals + thisLineTotals
	return (cumulative+50)/100*100 - priorRefunds
}

// drawerCash is the cash that should be in a session's drawer now: the float, plus cash kept from
// sales, less cash paid back on returns.
func drawerCash(q *req, tx pgx.Tx, sessionID uuid.UUID, opening int64) (int64, error) {
	var in, out int64
	err := tx.QueryRow(q.ctx, `SELECT
		(SELECT (COALESCE(sum(cash), 0) * 100)::bigint FROM pos_sales WHERE session_id = $1 AND status = 'posted'),
		(SELECT (COALESCE(sum(cash), 0) * 100)::bigint FROM pos_returns WHERE session_id = $1 AND status = 'posted')`, sessionID).Scan(&in, &out)
	return opening + in - out, err
}

type returnLineView struct {
	LineNo     int       `json:"lineNo"`
	SaleLineNo int       `json:"saleLineNo"`
	ItemID     uuid.UUID `json:"itemId"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	HSN        string    `json:"hsn"`
	Qty        string    `json:"qty"`
	Unit       string    `json:"unit"`
	Price      string    `json:"price"`
	Discount   string    `json:"discountPct"`
	GSTRate    string    `json:"gstRate"`
	Taxable    string    `json:"taxable"`
	CGST       string    `json:"cgst"`
	SGST       string    `json:"sgst"`
	IGST       string    `json:"igst"`
	Total      string    `json:"total"`
}

func (h *Handler) getReturn(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "returnID")
	if !ok {
		return
	}
	var x returnRow
	var lines []returnLineView
	var entry *string
	company := map[string]string{}
	err := h.tx(q, resSale, authz.Read, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+returnCols+returnFrom+` WHERE d.id = $1`, id)
		if err != nil {
			return err
		}
		if x, err = pgx.CollectExactlyOneRow(rows, scanReturn); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `
			SELECT l.line_no, l.sale_line_no, l.item_id, i.code, l.description, l.hsn_code, trim_scale(l.quantity)::text, l.unit, l.price::text,
			       trim_scale(l.discount_pct)::text, trim_scale(l.gst_rate)::text, l.taxable::text, l.cgst::text, l.sgst::text, l.igst::text,
			       l.total::text
			  FROM pos_return_lines l JOIN items i ON i.id = l.item_id WHERE l.return_id = $1 ORDER BY l.line_no`, id)
		if err != nil {
			return err
		}
		if lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[returnLineView]); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT id::text FROM journal_entries WHERE source = 'pos.return' AND source_id = $1 AND reversal_of IS NULL LIMIT 1`, id).
			Scan(&entry); err != nil && err != pgx.ErrNoRows {
			return err
		}
		company, err = storeHeader(q, tx, x.BranchID)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"return": x, "lines": lines, "can": q.returnCan(x), "company": company, "entryId": entry})
}

// storeHeader is what a printed counter document shows about the seller.
func storeHeader(q *req, tx pgx.Tx, branch uuid.UUID) (map[string]string, error) {
	var name, address, companyGSTIN, branchGSTIN, state string
	if err := tx.QueryRow(q.ctx, `SELECT c.legal_name, COALESCE(concat_ws(', ', NULLIF(b.address->>'line1', ''), NULLIF(b.address->>'city', ''),
		NULLIF(b.address->>'postalCode', '')), ''), COALESCE(c.tax_id, ''), COALESCE(b.gstin, ''), COALESCE(b.address->>'state', '')
		FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, q.company, branch).
		Scan(&name, &address, &companyGSTIN, &branchGSTIN, &state); err != nil {
		return nil, err
	}
	code := tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
	gstin := tax.BranchGSTIN(code, branchGSTIN, companyGSTIN)
	if gstin == "" {
		gstin = companyGSTIN
	}
	return map[string]string{"name": name, "address": address, "gstin": gstin, "phone": "", "state": state, "stateCode": code}, nil
}

func (h *Handler) cancelReturn(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "returnID")
	if !ok {
		return
	}
	var in cancelInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if httpx.CharCount(reason) < 3 || httpx.CharCount(reason) > 200 {
		fail(w, r, invalid(map[string]string{"reason": "Say why the return is cancelled (3 to 200 characters)."}))
		return
	}
	var no string
	err := h.tx(q, resSale, authz.Delete, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status, sessStatus string
		var on time.Time
		err := tx.QueryRow(q.ctx, `SELECT d.branch_id, d.status, d.return_no, s.status, d.return_date FROM pos_returns d JOIN pos_sessions s ON s.id = d.session_id
			WHERE d.id = $1 FOR UPDATE OF d, s`, id).Scan(&branch, &status, &no, &sessStatus, &on)
		if err != nil {
			return err
		}
		if status != "posted" {
			return conflict("cancelled", "Return "+no+" is already cancelled.")
		}
		if sessStatus != "open" {
			return conflict("session_closed", "The cash session of return "+no+" is closed, so the return can no longer be cancelled.")
		}
		if !q.allowedAt(resSale, authz.Delete, branch) {
			return forbidden("You may not cancel counter returns at this store.")
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, branch, "This store"); err != nil {
			return err
		}
		need, err := stock.POSReturnNeed(q.ctx, tx, id)
		if err != nil {
			return err
		}
		var branchName string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1`, branch).Scan(&branchName); err != nil {
			return err
		}
		overrode, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: branch, BranchName: branchName, On: on,
			Hard: true, Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, branch),
		}, need)
		if err != nil {
			return issueErr(err)
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pos_returns SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3 WHERE id = $1`,
			id, q.p.UserID, reason); err != nil {
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, ledger.SourcePOSReturn, id, q.p.UserID, reason); err != nil {
			return err
		}
		if err := stock.POSReturn(q.ctx, tx, id, q.p.UserID, true); err != nil {
			return err
		}
		details := map[string]any{"number": no, "reason": reason}
		if overrode {
			details["negativeStockOverride"] = true
		}
		q.audit(tx, "pos.return_cancelled", "pos_return", id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
