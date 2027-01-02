package receipts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/listbranch"
	"spjerp/internal/listcols"
	"spjerp/internal/opscope"
	"spjerp/internal/partysnap"
	"spjerp/internal/tax"
)

type ref struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}

type docRef struct {
	ID     uuid.UUID `json:"id"`
	Number *string   `json:"number"`
	Date   string    `json:"date"`
	Status string    `json:"status"`
	Total  string    `json:"total,omitempty"`
}

type lineView struct {
	LineNo      int       `json:"lineNo"`
	OrderLineNo int       `json:"orderLineNo"`
	ItemID      uuid.UUID `json:"itemId"`
	Description string    `json:"description"`
	HSN         string    `json:"hsn"`
	Quantity    string    `json:"quantity"`
	Unit        string    `json:"unit"`
	Rate        string    `json:"rate"`
	Value       string    `json:"value"`
	Ordered     string    `json:"ordered"`
	Billed      string    `json:"billed"`   // by approved bills
	OnDrafts    string    `json:"onDrafts"` // on draft bills
	BilledRate  *string   `json:"billedRate"`
}

type receiptView struct {
	ID           uuid.UUID       `json:"id"`
	Number       *string         `json:"number"`
	Status       string          `json:"status"`
	Branch       ref             `json:"branch"`
	BusinessType ref             `json:"businessType"`
	Order        docRef          `json:"order"`
	SupplierID   uuid.UUID       `json:"supplierId"`
	Supplier     json.RawMessage `json:"supplier"`
	ReceiptDate  string          `json:"receiptDate"`
	ChallanNo    string          `json:"challanNo"`
	ChallanDate  string          `json:"challanDate"`
	VehicleNo    string          `json:"vehicleNo"`
	Notes        string          `json:"notes"`
	Lines        []lineView      `json:"lines"`
	TotalValue   string          `json:"totalValue"`
	Billing      string          `json:"billing"` // none | part | full, by approved bills
	Bills        []docRef        `json:"bills"`
	Version      int             `json:"version"`
	CreatedBy    string          `json:"createdBy"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedBy    *string         `json:"updatedBy"`
	UpdatedAt    *time.Time      `json:"updatedAt"`
	PostedBy     *string         `json:"postedBy"`
	PostedAt     *time.Time      `json:"postedAt"`
	CancelledBy  *string         `json:"cancelledBy"`
	CancelledAt  *time.Time      `json:"cancelledAt"`
	CancelReason *string         `json:"cancelReason"`
	Can          map[string]bool `json:"can"`
}

// billingExpr is none, part or full: how much of receipt g approved bills have taken. Bills never
// take more than was received on a line, so comparing the totals is enough.
const billingExpr = `(SELECT CASE WHEN COALESCE(sum(bl.quantity), 0) = 0 THEN 'none'
	  WHEN sum(bl.quantity) >= (SELECT sum(x.quantity) FROM goods_receipt_lines x WHERE x.receipt_id = g.id) THEN 'full' ELSE 'part' END
	  FROM purchase_bills b JOIN purchase_bill_lines bl ON bl.bill_id = b.id AND bl.receipt_line_no IS NOT NULL
	 WHERE b.receipt_id = g.id AND b.status = 'posted' AND b.deleted_at IS NULL)`

func (h *Handler) load(q *req, tx pgx.Tx, id uuid.UUID) (*receiptView, error) {
	v := &receiptView{}
	err := tx.QueryRow(q.ctx, `
		SELECT g.id, g.receipt_no, g.status, b.id, b.code, b.name, t.id, t.name,
		       o.id, o.order_no, to_char(o.order_date, 'YYYY-MM-DD'), o.status, o.total::text,
		       g.supplier_id, g.supplier, to_char(g.receipt_date, 'YYYY-MM-DD'), COALESCE(g.challan_no, ''),
		       COALESCE(to_char(g.challan_date, 'YYYY-MM-DD'), ''), COALESCE(g.vehicle_no, ''), COALESCE(g.notes, ''),
		       g.total_value::text, `+billingExpr+`, g.version, cu.full_name, g.created_at, uu.full_name, g.updated_at,
		       pu.full_name, g.posted_at, xu.full_name, g.cancelled_at, g.cancel_reason
		  FROM goods_receipts g
		  JOIN orders o          ON o.id = g.order_id
		  JOIN branches b        ON b.id = g.branch_id
		  JOIN business_types t  ON t.id = g.business_type_id
		  JOIN users cu          ON cu.id = g.created_by
		  LEFT JOIN users uu     ON uu.id = g.updated_by
		  LEFT JOIN users pu     ON pu.id = g.posted_by
		  LEFT JOIN users xu     ON xu.id = g.cancelled_by
		 WHERE g.id = $1 AND g.deleted_at IS NULL`, id).
		Scan(&v.ID, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &v.BusinessType.ID, &v.BusinessType.Name,
			&v.Order.ID, &v.Order.Number, &v.Order.Date, &v.Order.Status, &v.Order.Total,
			&v.SupplierID, &v.Supplier, &v.ReceiptDate, &v.ChallanNo, &v.ChallanDate, &v.VehicleNo, &v.Notes,
			&v.TotalValue, &v.Billing, &v.Version, &v.CreatedBy, &v.CreatedAt, &v.UpdatedBy, &v.UpdatedAt,
			&v.PostedBy, &v.PostedAt, &v.CancelledBy, &v.CancelledAt, &v.CancelReason)
	if err != nil {
		return nil, err
	}
	v.Supplier = partysnap.View(v.Supplier, q.perms.Can(partysnap.Resource, authz.View))
	rows, err := tx.Query(q.ctx, `
		SELECT g.line_no, g.order_line_no, g.item_id, g.description, g.hsn_code, g.quantity::text, g.unit, g.rate::text, g.value::text,
		       COALESCE(ol.quantity, 0)::numeric(18,3)::text,
		       COALESCE(sum(bl.quantity) FILTER (WHERE b.status = 'posted'), 0)::numeric(18,3)::text,
		       COALESCE(sum(bl.quantity) FILTER (WHERE b.status = 'draft'), 0)::numeric(18,3)::text,
		       (sum(bl.taxable) FILTER (WHERE b.status = 'posted') / NULLIF(sum(bl.quantity) FILTER (WHERE b.status = 'posted'), 0))::numeric(18,2)::text
		  FROM goods_receipt_lines g
		  JOIN goods_receipts r ON r.id = g.receipt_id
		  LEFT JOIN order_lines ol ON ol.order_id = r.order_id AND ol.line_no = g.order_line_no
		  LEFT JOIN purchase_bills b ON b.receipt_id = g.receipt_id AND b.deleted_at IS NULL AND b.status <> 'cancelled'
		  LEFT JOIN purchase_bill_lines bl ON bl.bill_id = b.id AND bl.receipt_line_no = g.line_no
		 WHERE g.receipt_id = $1
		 GROUP BY g.line_no, g.order_line_no, g.item_id, g.description, g.hsn_code, g.quantity, g.unit, g.rate, g.value, ol.quantity
		 ORDER BY g.line_no`, id)
	if err != nil {
		return nil, err
	}
	v.Lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[lineView])
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(q.ctx, `SELECT id, bill_no, to_char(bill_date, 'YYYY-MM-DD'), status, total::text FROM purchase_bills
		WHERE receipt_id = $1 AND deleted_at IS NULL ORDER BY created_at`, id)
	if err != nil {
		return nil, err
	}
	v.Bills, err = pgx.CollectRows(rows, pgx.RowToStructByPos[docRef])
	if err != nil {
		return nil, err
	}
	leftToBill := false
	for _, l := range v.Lines {
		got, _ := tax.ParseFixed(l.Quantity, tax.ScaleQty)
		billed, _ := tax.ParseFixed(l.Billed, tax.ScaleQty)
		drafts, _ := tax.ParseFixed(l.OnDrafts, tax.ScaleQty)
		if got > billed+drafts {
			leftToBill = true
		}
	}
	at := func(a authz.Action) bool { return q.perms.CanAt(resource, a, v.Branch.ID) }
	draft, posted := v.Status == "draft", v.Status == "posted"
	live := false
	for _, b := range v.Bills {
		live = live || b.Status != "cancelled"
	}
	// A goods receipt keeps its order's branch and type, and so does a bill made from it: edit,
	// approve and bill follow the server's own decision there (docs/OPERATIONAL_VIEWS.md,
	// section 5). Off, each is the ordinary right, as before.
	e := opscope.ForEntry(q.ctx, tx, q.perms, v.Branch.ID, v.BusinessType.ID)
	v.Can = map[string]bool{
		"edit": draft && e.Edit(resource, true), "delete": draft && at(authz.Delete),
		"approve": draft && e.Eligible(resource, authz.Approve),
		"cancel":  posted && !live && at(authz.Delete), "print": at(authz.Print),
		"bill":      posted && leftToBill && e.Eligible(resBill, authz.Create),
		"openOrder": q.perms.CanAt(resOrder, authz.Read, v.Branch.ID),
		"openBill":  q.perms.CanAt(resBill, authz.Read, v.Branch.ID),
	}
	if e.Err != nil {
		return nil, e.Err
	}
	return v, nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "receiptID")
	if !ok {
		return
	}
	q := begin(r)
	var v *receiptView
	err := h.tx(q, authz.Read, func(tx pgx.Tx) (err error) {
		v, err = h.load(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func (h *Handler) print(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "receiptID")
	if !ok {
		return
	}
	q := begin(r)
	var v *receiptView
	var company struct {
		LegalName string          `json:"legalName"`
		GSTIN     string          `json:"gstin"`
		Address   json.RawMessage `json:"address"`
	}
	var branch struct {
		Name    string          `json:"name"`
		Address json.RawMessage `json:"address"`
	}
	err := h.tx(q, authz.Print, func(tx pgx.Tx) (err error) {
		if v, err = h.load(q, tx, id); err != nil {
			return err
		}
		if !v.Can["print"] {
			return forbidden("You cannot print goods receipts at " + v.Branch.Name + ".")
		}
		var branchGSTIN, companyGSTIN, state string
		if err := tx.QueryRow(q.ctx, `
			SELECT c.legal_name, COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), COALESCE(b.address->>'state', ''),
			       COALESCE((SELECT h.address FROM branches h WHERE h.company_id = c.id AND h.kind = 'head_office' AND h.is_active LIMIT 1), '{}'),
			       b.name, COALESCE(b.address, '{}')
			  FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, q.company, v.Branch.ID).
			Scan(&company.LegalName, &branchGSTIN, &companyGSTIN, &state, &company.Address, &branch.Name, &branch.Address); err != nil {
			return err
		}
		code := tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
		company.GSTIN = tax.BranchGSTIN(code, branchGSTIN, companyGSTIN)
		if company.GSTIN == "" {
			company.GSTIN = companyGSTIN
		}
		if _, err := tx.Exec(q.ctx, `UPDATE goods_receipts SET print_count = print_count + 1 WHERE id = $1 AND status = 'posted'`, id); err != nil {
			return err
		}
		q.audit(tx, resource+"_printed", id.String(), map[string]any{"number": v.Number})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"receipt": v, "company": company, "branch": branch})
}

// ---- List ----

type listFilter struct {
	status, search, from, to string
	branch, order            *uuid.UUID
}

func readFilter(r *http.Request, q *req) (listFilter, map[string]string) {
	v := r.URL.Query()
	f := listFilter{status: v.Get("status"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to")}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled", "unbilled":
	default:
		bad["status"] = "Unknown status."
	}
	for key, d := range map[string]string{"from": f.from, "to": f.to} {
		if d != "" {
			if _, err := time.Parse(tax.DateLayout, d); err != nil {
				bad[key] = "Use a date like 2026-04-01."
			}
		}
	}
	if httpx.CharCount(f.search) > 80 {
		f.search = httpx.ClipChars(f.search, 80)
	}
	var branchMsg string
	f.branch, branchMsg = listbranch.Parse(r, q.scope.Branch)
	if branchMsg != "" {
		bad["branch"] = branchMsg
	}
	if o := v.Get("order"); o != "" {
		if id, err := uuid.Parse(o); err == nil {
			f.order = &id
		} else {
			bad["order"] = "Unknown order."
		}
	}
	return f, bad
}

// listWhere: $1..$5 are search, from, to, branch, order.
const listWhere = `g.deleted_at IS NULL
	AND ($1 = '' OR g.receipt_no ILIKE '%' || $1 || '%' OR g.supplier->>'name' ILIKE '%' || $1 || '%'
	     OR o.order_no ILIKE '%' || $1 || '%' OR g.challan_no ILIKE '%' || $1 || '%'
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = g.company_id AND r.new_no = g.receipt_no AND r.old_no ILIKE '%' || $1 || '%'))
	AND ($2 = '' OR g.receipt_date >= $2::date)
	AND ($3 = '' OR g.receipt_date <= $3::date)
	AND ($4::uuid IS NULL OR g.branch_id = $4)
	AND ($5::uuid IS NULL OR g.order_id = $5)`

func (f listFilter) args() []any {
	return []any{f.search, f.from, f.to, f.branch, f.order}
}

type receiptRow struct {
	ID          uuid.UUID `json:"id"`
	Number      *string   `json:"number"`
	Status      string    `json:"status"`
	ReceiptDate string    `json:"receiptDate"`
	Order       docRef    `json:"order"`
	Supplier    string    `json:"supplier"`
	ChallanNo   string    `json:"challanNo"`
	Branch      ref       `json:"branch"`
	TotalValue  string    `json:"totalValue"`
	Billing     string    `json:"billing"`
	// DUET-FIX 11: quantity per unit, who made it, and who last changed it (nil when never changed).
	Quantity  []listcols.UnitQty `json:"quantity"`
	CreatedBy string             `json:"createdBy"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedBy *string            `json:"updatedBy"`
	UpdatedAt *time.Time         `json:"updatedAt"`
}

var sorts = map[string]string{
	"date": "g.receipt_date, g.created_at", "-date": "g.receipt_date DESC, g.created_at DESC",
	"number": "g.receipt_no NULLS LAST", "-number": "g.receipt_no DESC NULLS LAST",
	"supplier": "g.supplier->>'name', g.receipt_date DESC", "-supplier": "g.supplier->>'name' DESC, g.receipt_date DESC",
	"value": "g.total_value, g.receipt_date DESC", "-value": "g.total_value DESC, g.receipt_date DESC",
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	order, ok := sorts[r.URL.Query().Get("sort")]
	if !ok {
		order = sorts["-date"]
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	list := []receiptRow{}
	counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0, "unbilled": 0}
	var unbilledValue string
	var total int
	from := `FROM goods_receipts g JOIN orders o ON o.id = g.order_id WHERE ` + listWhere
	err := h.tx(q, authz.View, func(tx pgx.Tx) error {
		if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT g.status, `+billingExpr+` <> 'full', count(*) `+from+` GROUP BY 1, 2`, f.args()...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s string
			var open bool
			var n int
			if err := rows.Scan(&s, &open, &n); err != nil {
				rows.Close()
				return err
			}
			counts[s] += n
			counts["all"] += n
			if s == "posted" && open {
				counts["unbilled"] += n
			}
		}
		rows.Close()
		total = counts["all"]
		if f.status != "" {
			total = counts[f.status]
		}
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(g.total_value), 0)::numeric(18,2)::text `+from+
			` AND g.status = 'posted' AND `+billingExpr+` <> 'full'`, f.args()...).Scan(&unbilledValue); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `
			SELECT g.id, g.receipt_no, g.status, to_char(g.receipt_date, 'YYYY-MM-DD'), o.id, o.order_no,
			       to_char(o.order_date, 'YYYY-MM-DD'), o.status, g.supplier->>'name', COALESCE(g.challan_no, ''),
			       b.id, b.code, b.name, g.total_value::text, `+billingExpr+`,
			       cu.full_name, g.created_at, uu.full_name, g.updated_at, `+listcols.QtyByUnit("goods_receipt_lines l", "receipt_id", "g", "l.quantity", "l.unit")+`
			  FROM goods_receipts g JOIN orders o ON o.id = g.order_id JOIN branches b ON b.id = g.branch_id
			  JOIN users cu ON cu.id = g.created_by LEFT JOIN users uu ON uu.id = g.updated_by
			 WHERE `+listWhere+` AND ($6 = '' OR ($6 = 'unbilled' AND g.status = 'posted' AND `+billingExpr+` <> 'full') OR g.status = $6)
			 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), append(f.args(), f.status)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (receiptRow, error) {
			var x receiptRow
			err := row.Scan(&x.ID, &x.Number, &x.Status, &x.ReceiptDate, &x.Order.ID, &x.Order.Number, &x.Order.Date, &x.Order.Status,
				&x.Supplier, &x.ChallanNo, &x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &x.TotalValue, &x.Billing,
				&x.CreatedBy, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt, &x.Quantity)
			return x, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "unbilledValue": unbilledValue,
		"can": map[string]bool{"create": opscope.Offered(q.scope, resource, authz.Create), "download": anywhere(q.scope, resource, authz.Download)},
	})
}

// ---- Form support ----

func formAction(q *req) authz.Action {
	if anywhere(q.scope, resource, authz.Create) {
		return authz.Create
	}
	return authz.Edit
}

// lookupOrders finds approved purchase orders with goods still to receive, newest first.
func (h *Handler) lookupOrders(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if httpx.CharCount(search) > 80 {
		search = httpx.ClipChars(search, 80)
	}
	type orderOpt struct {
		ID       uuid.UUID `json:"id"`
		Number   string    `json:"number"`
		Date     string    `json:"date"`
		Supplier string    `json:"supplier"`
		Branch   string    `json:"branch"`
		Total    string    `json:"total"`
	}
	list := []orderOpt{}
	a := formAction(q)
	err := h.tx(q, a, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT o.id, o.order_no, to_char(o.order_date, 'YYYY-MM-DD'), COALESCE(o.party->>'name', ''), b.name, o.total::text, o.branch_id
			  FROM orders o JOIN branches b ON b.id = o.branch_id
			 WHERE o.kind = 'purchase_order' AND o.status = 'posted' AND o.deleted_at IS NULL
			   AND NOT EXISTS (SELECT 1 FROM purchase_bills c WHERE c.order_id = o.id AND c.deleted_at IS NULL AND c.status <> 'cancelled')
			   AND EXISTS (SELECT 1 FROM order_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
			                WHERE l.order_id = o.id AND l.quantity > COALESCE((SELECT sum(gl.quantity) FROM goods_receipts g
			                  JOIN goods_receipt_lines gl ON gl.receipt_id = g.id
			                 WHERE g.order_id = o.id AND gl.order_line_no = l.line_no AND g.status = 'posted' AND g.deleted_at IS NULL), 0))
			   AND ($1 = '' OR o.order_no ILIKE '%' || $1 || '%' OR o.party->>'name' ILIKE '%' || $1 || '%')
			 ORDER BY o.order_date DESC, o.order_no DESC LIMIT 20`, search)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var o orderOpt
			var branch uuid.UUID
			if err := rows.Scan(&o.ID, &o.Number, &o.Date, &o.Supplier, &o.Branch, &o.Total, &branch); err != nil {
				return err
			}
			if q.perms.CanAt(resource, a, branch) {
				list = append(list, o)
			}
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

// source returns a purchase order's goods lines with what is left to receive on each, for the
// form. ?receipt= leaves that receipt's own lines out of what is received.
func (h *Handler) source(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "orderID")
	if !ok {
		return
	}
	exclude := uuid.Nil
	if n, err := uuid.Parse(r.URL.Query().Get("receipt")); err == nil {
		exclude = n
	}
	q := begin(r)
	type line struct {
		LineNo      int       `json:"lineNo"`
		ItemID      uuid.UUID `json:"itemId"`
		Description string    `json:"description"`
		HSN         string    `json:"hsn"`
		Unit        string    `json:"unit"`
		Ordered     string    `json:"ordered"`
		Received    string    `json:"received"`
		Left        string    `json:"left"`
		Rate        string    `json:"rate"`
	}
	var out map[string]any
	err := h.tx(q, formAction(q), func(tx pgx.Tx) error {
		o, err := lockOrder(q, tx, id, exclude)
		if err != nil {
			return err
		}
		if msg := o.receivable(); msg != "" {
			return conflict("not_receivable", msg)
		}
		if !q.perms.CanAt(resource, authz.Create, o.branch) && !q.perms.CanAt(resource, authz.Edit, o.branch) {
			return forbidden(fmt.Sprintf("You cannot make goods receipts at %s.", o.branchNm))
		}
		lines := []line{}
		for _, no := range o.order {
			l := o.lines[no]
			lines = append(lines, line{LineNo: l.no, ItemID: l.itemID, Description: l.desc, HSN: l.hsn, Unit: l.unit,
				Ordered: tax.FormatFixed(l.qty, tax.ScaleQty), Received: tax.FormatFixed(l.received, tax.ScaleQty),
				Left: tax.FormatFixed(max(l.qty-l.received, 0), tax.ScaleQty), Rate: tax.Money(l.rate)})
		}
		out = map[string]any{"id": o.id, "number": o.number, "date": o.date.Format(tax.DateLayout), "branch": o.branchNm, "branchId": o.branch,
			"supplier": partysnap.View(o.supplier, q.perms.Can(partysnap.Resource, authz.View)), "lines": lines, "today": tax.Today().Format(tax.DateLayout)}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
