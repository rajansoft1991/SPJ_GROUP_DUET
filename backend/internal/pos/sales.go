package pos

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/listcols"
	"spjerp/internal/opscope"
	"spjerp/internal/partysnap"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// saleRow is a counter sale as lists show it.
type saleRow struct {
	ID            uuid.UUID `json:"id"`
	Number        string    `json:"number"`
	BranchID      uuid.UUID `json:"branchId"`
	Branch        string    `json:"branch"`
	SessionID     uuid.UUID `json:"sessionId"`
	SessionNo     string    `json:"sessionNo"`
	SessionOpen   bool      `json:"sessionOpen"`
	Date          string    `json:"date"`
	CustomerName  string    `json:"customerName"`
	CustomerPhone string    `json:"customerPhone"`
	CustomerGSTIN string    `json:"customerGstin"`
	PlaceOfSupply string    `json:"placeOfSupply"`
	Inter         bool      `json:"inter"`
	Items         int       `json:"items"`
	Subtotal      string    `json:"subtotal"`
	CGST          string    `json:"cgst"`
	SGST          string    `json:"sgst"`
	IGST          string    `json:"igst"`
	Returned      string    `json:"returned"`
	RoundOff      string    `json:"roundOff"`
	Total         string    `json:"total"`
	Cash          string    `json:"cash"`
	UPI           string    `json:"upi"`
	Card          string    `json:"card"`
	Tendered      string    `json:"tendered"`
	Change        string    `json:"change"`
	PaymentRef    string    `json:"paymentRef"`
	Status        string    `json:"status"`
	PrintCount    int       `json:"printCount"`
	CreatedBy     string    `json:"createdBy"`
	CreatedAt     time.Time `json:"createdAt"`
	CancelledBy   *string   `json:"cancelledBy"`
	CancelledAt   *string   `json:"cancelledAt"`
	CancelReason  *string   `json:"cancelReason"`
	// DUET-FIX 11: quantity per unit. Counter documents are never edited, so they have no "updated by".
	Quantity []listcols.UnitQty `json:"quantity"`
	// CustomerSnapshot is the registered buyer saved with a sale that names a GSTIN (T50).
	CustomerSnapshot json.RawMessage `json:"customerSnapshot,omitempty"`
}

var saleCols = `
	d.id, d.sale_no, d.branch_id, b.name, d.session_id, s.session_no, s.status = 'open', d.sale_date::text,
	d.customer_name, d.customer_phone, d.customer_gstin, d.place_of_supply, d.igst <> 0,
	(SELECT count(*)::int FROM pos_sale_lines l WHERE l.sale_id = d.id),
	d.subtotal::text, d.cgst::text, d.sgst::text, d.igst::text,
	(SELECT COALESCE(sum(x.total), 0)::text FROM pos_returns x WHERE x.sale_id = d.id AND x.status = 'posted'), d.round_off::text, d.total::text, d.cash::text, d.upi::text, d.card::text,
	d.tendered::text, d.change_due::text, d.payment_ref, d.status, d.print_count, cu.full_name, d.created_at,
	xu.full_name, to_char(d.cancelled_at, 'YYYY-MM-DD"T"HH24:MI:SSOF'), d.cancel_reason,
	` + listcols.QtyByUnit("pos_sale_lines l", "sale_id", "d", "l.quantity", "l.unit")

const saleFrom = `
	  FROM pos_sales d
	  JOIN branches b ON b.id = d.branch_id
	  JOIN pos_sessions s ON s.id = d.session_id
	  JOIN users cu ON cu.id = d.created_by
	  LEFT JOIN users xu ON xu.id = d.cancelled_by`

func scanSale(row pgx.CollectableRow) (saleRow, error) {
	var x saleRow
	err := row.Scan(&x.ID, &x.Number, &x.BranchID, &x.Branch, &x.SessionID, &x.SessionNo, &x.SessionOpen, &x.Date,
		&x.CustomerName, &x.CustomerPhone, &x.CustomerGSTIN, &x.PlaceOfSupply, &x.Inter, &x.Items, &x.Subtotal, &x.CGST, &x.SGST, &x.IGST,
		&x.Returned, &x.RoundOff, &x.Total, &x.Cash, &x.UPI, &x.Card,
		&x.Tendered, &x.Change, &x.PaymentRef, &x.Status, &x.PrintCount, &x.CreatedBy, &x.CreatedAt, &x.CancelledBy, &x.CancelledAt, &x.CancelReason, &x.Quantity)
	return x, err
}

func (q *req) saleCan(x saleRow) map[string]bool {
	return map[string]bool{
		"cancel": x.Status == "posted" && x.SessionOpen && q.allowedAt(resSale, authz.Delete, x.BranchID),
		"print":  q.allowedAt(resSale, authz.Print, x.BranchID),
		"return": x.Status == "posted" && x.Returned != x.Total && q.allowedAt(resSale, authz.Edit, x.BranchID),
	}
}

func (h *Handler) listSales(w http.ResponseWriter, r *http.Request) {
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
	var sessionID *uuid.UUID
	if id, err := uuid.Parse(v.Get("session")); err == nil {
		sessionID = &id
	}
	page, _ := strconv.Atoi(v.Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []saleRow
	var total int
	var amount string
	counts := map[string]int{}
	err := h.tx(q, resSale, authz.View, func(tx pgx.Tx) error {
		where := ` WHERE ($1 = '' OR d.sale_no ILIKE '%' || $1 || '%' OR d.customer_name ILIKE '%' || $1 || '%' OR d.customer_phone LIKE '%' || $1 || '%'
			OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = d.company_id AND r.new_no = d.sale_no AND r.old_no ILIKE '%' || $1 || '%'))
			AND ($2 = '' OR d.sale_date >= $2::date) AND ($3 = '' OR d.sale_date <= $3::date) AND ($4::uuid IS NULL OR d.branch_id = $4)
			AND ($5::uuid IS NULL OR d.session_id = $5)`
		args := []any{search, from, to, q.pickBranch(v.Get("branch")), sessionID}
		rows, err := tx.Query(q.ctx, `SELECT d.status, count(*)::int FROM pos_sales d`+where+` GROUP BY d.status`, args...)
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
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(d.total), 0)::text FROM pos_sales d`+where+` AND d.status = 'posted'`, args...).Scan(&amount); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT `+saleCols+saleFrom+where+` AND ($6 = '' OR d.status = $6)
			ORDER BY d.created_at DESC LIMIT $7 OFFSET $8`, append(args, status, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanSale)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	type row struct {
		saleRow
		Can map[string]bool `json:"can"`
	}
	out := []row{}
	for _, x := range list {
		out = append(out, row{x, q.saleCan(x)})
	}
	view, err := h.branches(q, resSale, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"sales": out, "total": total, "page": page, "pageSize": size, "counts": counts, "branches": view, "amount": amount,
		"can": map[string]bool{"create": anywhere(q.scope, resSale, authz.Create)},
	})
}

// counter is what the billing screen needs: the caller's open sessions where they may bill, and
// the stores where they may open one.
func (h *Handler) counter(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var mine []session
	states := map[uuid.UUID]string{} // each session's store state: a sale supplied elsewhere is inter-state
	err := h.tx(q, resSale, authz.Create, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+sessionCols+sessionFrom+` WHERE s.opened_by = $1 AND s.status = 'open' ORDER BY s.opened_at`, q.p.UserID)
		if err != nil {
			return err
		}
		if mine, err = pgx.CollectRows(rows, scanSession); err != nil {
			return err
		}
		for _, s := range mine {
			var state, gstin string
			var branchGSTIN string
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, '') FROM branches b
				JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, s.BranchID).Scan(&state, &branchGSTIN, &gstin); err != nil {
				return err
			}
			states[s.BranchID] = tax.BranchTaxState(state, branchGSTIN, gstin)
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	out := []session{}
	for _, s := range mine {
		if q.allowedAt(resSale, authz.Create, s.BranchID) && (q.scope.Branch == nil || *q.scope.Branch == s.BranchID) {
			out = append(out, s)
		}
	}
	open := []branchRef{}
	if anywhere(q.scope, resSession, authz.Create) {
		bs, err := h.branches(q, resSession, authz.Create)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		for _, b := range bs {
			if q.allowedAt(resSale, authz.Create, b.ID) {
				open = append(open, b)
			}
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"sessions": out, "openBranches": open, "today": tax.Today().Format(tax.DateLayout),
		"storeStates": states})
}

// counterItem is an item as the billing screen offers it: the price at the counter includes GST.
type counterItem struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	HSN     string    `json:"hsn"`
	Unit    string    `json:"unit"`
	Kind    string    `json:"kind"`
	GSTRate string    `json:"gstRate"`
	Price   string    `json:"price"`
	OnHand  *string   `json:"onHand"`
}

// lookupItems finds active items for the counter. An exact code (a scanned barcode) comes first.
func (h *Handler) lookupItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	branch, _ := uuid.Parse(r.URL.Query().Get("branchId"))
	var list []counterItem
	err := h.tx(q, resSale, authz.Create, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT id, code, name, hsn_code, unit, kind, gst_rate::text, round(sale_price * (100 + gst_rate) / 100, 2)::text
			  FROM items
			 WHERE is_active AND ($1 = '' OR name ILIKE '%' || $1 || '%' OR code ILIKE $1 || '%')
			 ORDER BY lower(code) = lower($1) DESC, name LIMIT 20`, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (counterItem, error) {
			var it counterItem
			err := row.Scan(&it.ID, &it.Code, &it.Name, &it.HSN, &it.Unit, &it.Kind, &it.GSTRate, &it.Price)
			return it, err
		})
		if err != nil || branch == uuid.Nil || len(list) == 0 {
			return err
		}
		ids := make([]uuid.UUID, 0, len(list))
		for _, it := range list {
			if it.Kind == "goods" {
				ids = append(ids, it.ID)
			}
		}
		have, err := stock.OnHand(q.ctx, tx, branch, ids)
		if err != nil {
			return err
		}
		for i := range list {
			if list[i].Kind == "goods" {
				s := qtyText(have[list[i].ID])
				list[i].OnHand = &s
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []counterItem{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

type saleLineInput struct {
	ItemID   string  `json:"itemId"`
	Qty      tax.Dec `json:"qty"`
	Price    tax.Dec `json:"price"`
	Discount tax.Dec `json:"discountPct"`
}

type saleInput struct {
	IdempotencyKey        string          `json:"idempotencyKey"`
	SessionID             string          `json:"sessionId"`
	CustomerName          string          `json:"customerName"`
	CustomerPhone         string          `json:"customerPhone"`
	CustomerGSTIN         string          `json:"customerGstin"`
	PlaceOfSupply         string          `json:"placeOfSupply"`
	Lines                 []saleLineInput `json:"lines"`
	Cash                  tax.Dec         `json:"cash"`
	UPI                   tax.Dec         `json:"upi"`
	Card                  tax.Dec         `json:"card"`
	Tendered              tax.Dec         `json:"tendered"`
	PaymentRef            string          `json:"paymentRef"`
	OverrideNegativeStock bool            `json:"overrideNegativeStock"`
	NegativeStockReason   string          `json:"negativeStockReason"`
}

type saleLine struct {
	item                 uuid.UUID
	qty, price, discount int64 // thousandths, paise incl. GST, hundredths of a percent
	desc, hsn, unit      string
	rate                 int64 // hundredths of a percent
	taxable, cgst, sgst  int64
	igst                 int64
	total                int64
}

// Compute works a line's tax back out of its tax-inclusive amount: the line total is quantity x
// price less the discount; the taxable value is total x 100 / (100 + rate); the tax is the rest.
// From 1 July 2017 the tax is IGST on an inter-state sale, otherwise split evenly between CGST and
// SGST (CGST takes the odd paisa). Before that day it is CST across states, stored in IGST, or VAT
// within the state, stored in CGST, with SGST zero.
func (l *saleLine) compute(inter bool, date time.Time) {
	gross := tax.MulDiv(l.qty, l.price, 1, 1000)
	l.total = gross - tax.MulDiv(gross, l.discount, 1, 10000)
	l.taxable = tax.MulDiv(l.total, 10000, 1, 10000+l.rate)
	gst := l.total - l.taxable
	if inter {
		l.igst, l.cgst, l.sgst = gst, 0, 0
		return
	}
	l.igst = 0
	if !tax.UsesGST(date) {
		l.cgst, l.sgst = gst, 0
		return
	}
	l.cgst = (gst + 1) / 2
	l.sgst = gst - l.cgst
}

// buyer checks the buyer's GSTIN and the state the goods go to. A counter sale is supplied where
// the store is, since the buyer takes the goods there, even when the buyer is registered in another
// state; only goods sent to another state make the sale inter-state.
func buyer(name, gstin, state string, bad map[string]string) (string, string) {
	gstin = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(gstin), " ", ""))
	if gstin != "" {
		if p := tax.GSTINProblem(gstin); p != "" {
			bad["customerGstin"] = p
		} else if name == "" {
			bad["customerName"] = "Enter the buyer's name as on their GST registration."
		}
	}
	state = strings.TrimSpace(state)
	if state != "" && (tax.StateName(state) == "" || state == tax.Abroad) {
		bad["placeOfSupply"] = "Choose a state in India."
	}
	return gstin, state
}

var phonePattern = func(s string) bool {
	if len(s) < 10 || len(s) > 15 {
		return false
	}
	for i, c := range s {
		if !(c >= '0' && c <= '9') && !(i == 0 && c == '+') {
			return false
		}
	}
	return true
}

func (h *Handler) createSale(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in saleInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	bad := map[string]string{}
	sessionID, err := uuid.Parse(in.SessionID)
	if err != nil {
		bad["sessionId"] = "Open a cash session first."
	}
	var key *uuid.UUID
	k, err := uuid.Parse(strings.TrimSpace(in.IdempotencyKey))
	if err != nil {
		bad["idempotencyKey"] = "This bill needs a safe request identity. Reload the counter and try again."
	} else {
		key = &k
	}
	name := strings.TrimSpace(in.CustomerName)
	phone := strings.ReplaceAll(strings.TrimSpace(in.CustomerPhone), " ", "")
	if httpx.CharCount(name) > 100 {
		bad["customerName"] = "Keep the name under 100 characters."
	}
	if phone != "" && !phonePattern(phone) {
		bad["customerPhone"] = "Enter a mobile number of 10 digits, or leave it blank."
	}
	buyerGSTIN, sendTo := buyer(name, in.CustomerGSTIN, in.PlaceOfSupply, bad)
	if len(in.Lines) == 0 {
		bad["lines"] = "Add at least one item."
	} else if len(in.Lines) > 200 {
		bad["lines"] = "A sale can have up to 200 lines."
	}
	lines := make([]saleLine, len(in.Lines))
	for i, l := range in.Lines {
		f := "lines." + strconv.Itoa(i) + "."
		id, err := uuid.Parse(l.ItemID)
		if err != nil {
			bad[f+"itemId"] = "Choose an item."
		}
		lines[i].item = id
		v, err := tax.ParseFixed(strings.TrimSpace(string(l.Qty)), tax.ScaleQty)
		if err != nil || v <= 0 {
			bad[f+"qty"] = "Enter a quantity above zero, up to 3 decimals."
		}
		lines[i].qty = v
		if strings.TrimSpace(string(l.Price)) == "" {
			bad[f+"price"] = "Enter the price."
		}
		lines[i].price = money(l.Price, f+"price", bad)
		if s := strings.TrimSpace(string(l.Discount)); s != "" {
			d, err := tax.ParseFixed(s, 2)
			if err != nil || d < 0 || d > 10000 {
				bad[f+"discountPct"] = "Enter a discount from 0 to 100%."
			}
			lines[i].discount = d
		}
	}
	cash := money(in.Cash, "cash", bad)
	upi := money(in.UPI, "upi", bad)
	card := money(in.Card, "card", bad)
	tendered := money(in.Tendered, "tendered", bad)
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
	var change int64
	err = h.tx(q, resSale, authz.Create, func(tx pgx.Tx) error {
		if key != nil {
			replay := func() (bool, error) {
				var existing uuid.UUID
				err := tx.QueryRow(q.ctx, `SELECT id, sale_no, total::text, (change_due * 100)::bigint FROM pos_sales WHERE idempotency_key = $1`, *key).
					Scan(&existing, &no, &totalText, &change)
				if err == pgx.ErrNoRows {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				id = existing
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
		var branch, openedBy uuid.UUID
		var status, sessNo, state, branchGSTIN, gstin string
		err := tx.QueryRow(q.ctx, `SELECT s.branch_id, s.opened_by, s.status, s.session_no, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, '')
			FROM pos_sessions s JOIN branches b ON b.id = s.branch_id JOIN companies c ON c.id = s.company_id
			WHERE s.id = $1 FOR UPDATE OF s`, sessionID).Scan(&branch, &openedBy, &status, &sessNo, &state, &branchGSTIN, &gstin)
		if err == pgx.ErrNoRows {
			return invalid(map[string]string{"sessionId": "Open a cash session first."})
		} else if err != nil {
			return err
		}
		if status != "open" {
			return conflict("session_closed", "Session "+sessNo+" is closed. Open a new session to bill.")
		}
		if openedBy != q.p.UserID {
			return forbidden("You can bill only in a cash session you opened.")
		}
		if !q.allowedAt(resSale, authz.Create, branch) {
			return forbidden("You may not make counter sales at this store.")
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, branch, "This store"); err != nil {
			return err
		}
		store := tax.BranchTaxState(state, branchGSTIN, gstin)
		if store == "" {
			return conflict("no_state", "The store has no state in its address, so GST cannot be worked out. Set the branch address first.")
		}
		pos := store
		if sendTo != "" {
			pos = sendTo
		}
		inter := pos != store
		today := tax.Today()
		if err := ledger.CheckOpen(q.ctx, tx, q.company, today); err != nil {
			return err
		}
		// Items, with what the line needs from them.
		fields := map[string]string{}
		var subtotal, cgst, sgst, igst, sum int64
		taxBook, err := taxref.Load(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		for i := range lines {
			l := &lines[i]
			var rate string
			err := tx.QueryRow(q.ctx, `SELECT name, hsn_code, unit, gst_rate::text FROM items WHERE id = $1 AND is_active`, l.item).
				Scan(&l.desc, &l.hsn, &l.unit, &rate)
			if err == pgx.ErrNoRows {
				fields["lines."+strconv.Itoa(i)+".itemId"] = "This item is not active."
				continue
			} else if err != nil {
				return err
			}
			if l.rate, err = tax.ParseFixed(rate, 2); err != nil {
				return err
			}
			if bad := taxBook.LineProblems(today, []taxref.Line{{HSN: l.hsn, Bps: l.rate}}, false); bad != nil {
				fields["lines."+strconv.Itoa(i)+".itemId"] = l.desc + ": " + bad["lines.0.gstRate"]
				continue
			}
			l.compute(inter, today)
			subtotal += l.taxable
			cgst += l.cgst
			sgst += l.sgst
			igst += l.igst
			sum += l.total
		}
		if len(fields) > 0 {
			return invalid(fields)
		}
		// DUET-FIX 14: the company's or the store's All Billing switch, or a product's Stop Billing.
		items := make([]uuid.UUID, 0, len(lines))
		for _, l := range lines {
			items = append(items, l.item)
		}
		var hold *string
		if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, $3)`, q.company, branch, items).Scan(&hold); err != nil {
			return err
		}
		if hold != nil {
			return conflict("billing_held", *hold)
		}
		rounded := (sum + 50) / 100 * 100
		roundOff := rounded - sum
		if cash+upi+card != rounded {
			return invalid(map[string]string{"cash": "The cash, UPI and card amounts must add up to the bill total of ₹" + tax.Money(rounded) + "."})
		}
		if tendered == 0 {
			tendered = cash
		}
		if tendered < cash {
			return invalid(map[string]string{"tendered": "The cash handed over is less than the cash part of the bill."})
		}
		change = tendered - cash
		if no, err = nextNumber(q, tx, branch, resSale, "C", 5, today); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO pos_sales (id, company_id, branch_id, session_id, sale_no, sale_date, place_of_supply, customer_name, customer_phone,
			                       subtotal, cgst, sgst, round_off, total, cash, upi, card, tendered, change_due, payment_ref, idempotency_key, created_by,
			                       customer_gstin, igst)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24)`,
			id, q.company, branch, sessionID, no, today, pos, name, phone, tax.Money(subtotal), tax.Money(cgst), tax.Money(sgst),
			tax.Money(roundOff), tax.Money(rounded), tax.Money(cash), tax.Money(upi), tax.Money(card), tax.Money(tendered), tax.Money(change),
			ref, key, q.p.UserID, buyerGSTIN, tax.Money(igst)); err != nil {
			return err
		}
		for i, l := range lines {
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO pos_sale_lines (sale_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, price, discount_pct,
				                            gst_rate, taxable, cgst, sgst, total, igst)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
				id, i+1, q.company, l.item, l.desc, l.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), l.unit, tax.Money(l.price),
				tax.FormatFixed(l.discount, 2), tax.FormatFixed(l.rate, 2), tax.Money(l.taxable), tax.Money(l.cgst), tax.Money(l.sgst),
				tax.Money(l.total), tax.Money(l.igst)); err != nil {
				return err
			}
		}
		if hold, err := stock.LooseSaleHoldPOS(q.ctx, tx, q.company, branch, id); err != nil {
			return err
		} else if hold != "" {
			return conflict("loose_sale_off", hold)
		}
		need, err := stock.POSNeed(q.ctx, tx, id)
		if err != nil {
			return err
		}
		var branchName string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1`, branch).Scan(&branchName); err != nil {
			return err
		}
		overrode, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: branch, BranchName: branchName, On: today,
			Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, branch),
			Reason: in.NegativeStockReason,
		}, need)
		if err != nil {
			return issueErr(err)
		}
		if err := stock.POSSale(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		if err := ledger.POSSale(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		totalText = tax.Money(rounded)
		details := map[string]any{"number": no, "total": totalText, "lines": len(lines),
			"cash": tax.Money(cash), "upi": tax.Money(upi), "card": tax.Money(card)}
		if overrode {
			details["negativeStockOverride"] = true
			details["negativeStockReason"] = strings.TrimSpace(in.NegativeStockReason)
		}
		q.audit(tx, "pos.sale_created", "pos_sale", id.String(), details)
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		// The same sale was sent twice at once; answer with the one that was saved.
		err = h.tx(q, resSale, authz.Create, func(tx pgx.Tx) error {
			if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			return tx.QueryRow(q.ctx, `SELECT id, sale_no, total::text, (change_due * 100)::bigint FROM pos_sales WHERE idempotency_key = $1`, *key).
				Scan(&id, &no, &totalText, &change)
		})
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "number": no, "total": totalText, "change": tax.Money(change)})
}

type saleLineView struct {
	LineNo   int       `json:"lineNo"`
	ItemID   uuid.UUID `json:"itemId"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	HSN      string    `json:"hsn"`
	Qty      string    `json:"qty"`
	Unit     string    `json:"unit"`
	Price    string    `json:"price"`
	Discount string    `json:"discountPct"`
	GSTRate  string    `json:"gstRate"`
	Taxable  string    `json:"taxable"`
	CGST     string    `json:"cgst"`
	SGST     string    `json:"sgst"`
	IGST     string    `json:"igst"`
	Total    string    `json:"total"`
	Returned string    `json:"returned"` // quantity already taken back
	// ReturnedTotal is what those returns paid back for the line.
	ReturnedTotal string `json:"returnedTotal"`
}

func (h *Handler) getSale(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "saleID")
	if !ok {
		return
	}
	var x saleRow
	var lines []saleLineView
	var entry *string
	var einv *einvoice.Printed
	company := map[string]string{}
	err := h.tx(q, resSale, authz.Read, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+saleCols+saleFrom+` WHERE d.id = $1`, id)
		if err != nil {
			return err
		}
		if x, err = pgx.CollectExactlyOneRow(rows, scanSale); err != nil {
			return err
		}
		if x.CustomerGSTIN != "" {
			var snap json.RawMessage
			if err := tx.QueryRow(q.ctx, `SELECT customer_snapshot FROM pos_sales WHERE id = $1`, id).Scan(&snap); err != nil {
				return err
			}
			x.CustomerSnapshot = partysnap.Whole(snap, q.perms.Can(partysnap.Resource, authz.View))
		}
		rows, err = tx.Query(q.ctx, `
			SELECT l.line_no, l.item_id, i.code, l.description, l.hsn_code, trim_scale(l.quantity)::text, l.unit, l.price::text,
			       trim_scale(l.discount_pct)::text, trim_scale(l.gst_rate)::text, l.taxable::text, l.cgst::text, l.sgst::text, l.igst::text,
			       l.total::text, trim_scale(COALESCE(rt.qty, 0))::text, COALESCE(rt.total, 0)::text
			  FROM pos_sale_lines l JOIN items i ON i.id = l.item_id
			  LEFT JOIN LATERAL (SELECT sum(rl.quantity) AS qty, sum(rl.total) AS total FROM pos_return_lines rl JOIN pos_returns r ON r.id = rl.return_id
			         WHERE r.sale_id = l.sale_id AND r.status = 'posted' AND rl.sale_line_no = l.line_no) rt ON true
			 WHERE l.sale_id = $1 ORDER BY l.line_no`, id)
		if err != nil {
			return err
		}
		if lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[saleLineView]); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT id::text FROM journal_entries WHERE source = 'pos.sale' AND source_id = $1 AND reversal_of IS NULL LIMIT 1`, id).
			Scan(&entry); err != nil && err != pgx.ErrNoRows {
			return err
		}
		if einv, err = einvoice.ForPrint(q.ctx, tx, einvoice.DocPOSSale, id); err != nil {
			return err
		}
		company, err = storeHeader(q, tx, x.BranchID)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"sale": x, "lines": lines, "can": q.saleCan(x), "company": company, "entryId": entry,
		"einvoice": einv})
}

type cancelInput struct {
	Reason                string `json:"reason"`
	OverrideNegativeStock bool   `json:"overrideNegativeStock"`
}

func (h *Handler) cancelSale(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "saleID")
	if !ok {
		return
	}
	var in cancelInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if httpx.CharCount(reason) < 3 || httpx.CharCount(reason) > 200 {
		fail(w, r, invalid(map[string]string{"reason": "Say why the sale is cancelled (3 to 200 characters)."}))
		return
	}
	var no string
	err := h.tx(q, resSale, authz.Delete, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status, sessStatus string
		err := tx.QueryRow(q.ctx, `SELECT d.branch_id, d.status, d.sale_no, s.status FROM pos_sales d JOIN pos_sessions s ON s.id = d.session_id
			WHERE d.id = $1 FOR UPDATE OF d, s`, id).Scan(&branch, &status, &no, &sessStatus)
		if err != nil {
			return err
		}
		if status != "posted" {
			return conflict("cancelled", "Sale "+no+" is already cancelled.")
		}
		if sessStatus != "open" {
			return conflict("session_closed", "The cash session of sale "+no+" is closed, so the sale can no longer be cancelled. Record any goods that came back as a stock adjustment.")
		}
		if !q.allowedAt(resSale, authz.Delete, branch) {
			return forbidden("You may not cancel counter sales at this store.")
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, branch, "This store"); err != nil {
			return err
		}
		var returns int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, id).Scan(&returns); err != nil {
			return err
		}
		if returns > 0 {
			return conflict("returned", "Goods of sale "+no+" have come back on a counter return. Cancel the return first.")
		}
		if irn, err := einvoice.Active(q.ctx, tx, einvoice.DocPOSSale, id); err != nil {
			return err
		} else if irn != "" {
			return conflict("einvoice_active", "Sale "+no+" has an e-invoice on the GST portal. Cancel the e-invoice first, within 24 hours of generating it; after that, take the goods back on a counter return instead.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pos_sales SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3 WHERE id = $1`,
			id, q.p.UserID, reason); err != nil {
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, ledger.SourcePOSSale, id, q.p.UserID, reason); err != nil {
			return err
		}
		if err := stock.POSSale(q.ctx, tx, id, q.p.UserID, true); err != nil {
			return err
		}
		q.audit(tx, "pos.sale_cancelled", "pos_sale", id.String(), map[string]any{"number": no, "reason": reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) printSale(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "saleID")
	if !ok {
		return
	}
	var count int
	err := h.tx(q, resSale, authz.Print, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status, no string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, sale_no FROM pos_sales WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status, &no); err != nil {
			return err
		}
		if !q.allowedAt(resSale, authz.Print, branch) {
			return forbidden("You may not print counter sales at this store.")
		}
		if status != "posted" {
			return nil // a cancelled sale prints marked so, and is not counted
		}
		if err := tx.QueryRow(q.ctx, `UPDATE pos_sales SET print_count = print_count + 1 WHERE id = $1 RETURNING print_count`, id).Scan(&count); err != nil {
			return err
		}
		q.audit(tx, "pos.sale_printed", "pos_sale", id.String(), map[string]any{"number": no, "copy": count})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": count})
}
