package orders

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/exportcap"
	"spjerp/internal/httpx"
	"spjerp/internal/listbranch"
	"spjerp/internal/listcols"
	"spjerp/internal/opscope"
	"spjerp/internal/partysnap"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

// link points to another document: the quotation a sales order came from, or what an order became.
type link struct {
	Type   string    `json:"type"` // sales_order | sales_invoice | purchase_bill | goods_receipt | quotation
	ID     uuid.UUID `json:"id"`
	Number *string   `json:"number"`
	Status string    `json:"status"`
}

func (l *link) describe() string {
	name := map[string]string{"sales_order": "sales order", "sales_invoice": "sales invoice", "purchase_bill": "purchase bill",
		"goods_receipt": "goods receipt"}[l.Type]
	if l.Number != nil {
		return name + " " + *l.Number
	}
	return "a draft " + name
}

// convertedSQL finds the live document an order became, per kind. A purchase order becomes either a
// bill straight away or one or more goods receipts; a bill made straight from it comes first.
func convertedSQL(k *kind) string {
	switch k {
	case quotation:
		return `SELECT 'sales_order', id, order_no, status FROM orders WHERE source_id = $1 AND kind = 'sales_order'
			AND deleted_at IS NULL AND status <> 'cancelled' ORDER BY created_at DESC LIMIT 1`
	case salesOrder:
		return `SELECT 'sales_invoice', id, invoice_no, status FROM sales_invoices WHERE order_id = $1
			AND deleted_at IS NULL AND status <> 'cancelled' ORDER BY created_at DESC LIMIT 1`
	}
	return `SELECT typ, id, no, status FROM (
		SELECT 'purchase_bill' AS typ, id, bill_no AS no, status, 1 AS pref, created_at FROM purchase_bills
		 WHERE order_id = $1 AND deleted_at IS NULL AND status <> 'cancelled'
		UNION ALL
		SELECT 'goods_receipt', id, receipt_no, status, 2, created_at FROM goods_receipts
		 WHERE order_id = $1 AND deleted_at IS NULL AND status <> 'cancelled') x
		ORDER BY pref, created_at DESC LIMIT 1`
}

// converted returns the live (not cancelled, not deleted) document the order became, if any.
func converted(q *req, tx pgx.Tx, k *kind, id uuid.UUID) (*link, error) {
	l := &link{}
	err := tx.QueryRow(q.ctx, convertedSQL(k), id).Scan(&l.Type, &l.ID, &l.Number, &l.Status)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return l, nil
}

// targetResource is the permission needed to turn an order into the next document.
func targetResource(k *kind) string {
	switch k {
	case quotation:
		return salesOrder.resource
	case salesOrder:
		return resInvoice
	}
	return resBill
}

// ---- One order ----

type lineView struct {
	ItemID      *uuid.UUID `json:"itemId"`
	Description string     `json:"description"`
	HSN         string     `json:"hsn"`
	Quantity    string     `json:"quantity"`
	Unit        string     `json:"unit"`
	Rate        string     `json:"rate"`
	DiscountPct string     `json:"discountPct"`
	Taxable     string     `json:"taxable"`
	GSTRate     string     `json:"gstRate"`
	CGST        string     `json:"cgst"`
	SGST        string     `json:"sgst"`
	IGST        string     `json:"igst"`
	Total       string     `json:"total"`
}

type ref struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}

type orderView struct {
	ID            uuid.UUID       `json:"id"`
	Kind          string          `json:"kind"`
	Number        *string         `json:"number"`
	Status        string          `json:"status"`
	Branch        ref             `json:"branch"`
	BusinessType  ref             `json:"businessType"`
	PartyID       uuid.UUID       `json:"partyId"`
	Party         json.RawMessage `json:"party"`
	OrderDate     string          `json:"orderDate"`
	UntilDate     string          `json:"untilDate"`
	PlaceOfSupply string          `json:"placeOfSupply"`
	PlaceName     string          `json:"placeOfSupplyName"`
	SupplyType    string          `json:"supplyType"`
	ReverseCharge bool            `json:"reverseCharge"`
	Reference     string          `json:"reference"`
	Notes         string          `json:"notes"`
	Lines         []lineView      `json:"lines"`
	Subtotal      string          `json:"subtotal"`
	CGST          string          `json:"cgst"`
	SGST          string          `json:"sgst"`
	IGST          string          `json:"igst"`
	RoundOff      string          `json:"roundOff"`
	Total         string          `json:"total"`
	Source        *link           `json:"source"`
	ConvertedTo   *link           `json:"convertedTo"`
	Receipts      []link          `json:"receipts,omitempty"`
	Version       int             `json:"version"`
	CreatedBy     string          `json:"createdBy"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedBy     *string         `json:"updatedBy"`
	UpdatedAt     *time.Time      `json:"updatedAt"`
	PostedBy      *string         `json:"postedBy"`
	PostedAt      *time.Time      `json:"postedAt"`
	CancelledBy   *string         `json:"cancelledBy"`
	CancelledAt   *time.Time      `json:"cancelledAt"`
	CancelReason  *string         `json:"cancelReason"`
	Can           map[string]bool `json:"can"`
}

func (h *Handler) load(q *req, tx pgx.Tx, k *kind, id uuid.UUID) (*orderView, error) {
	v := &orderView{}
	var sourceID *uuid.UUID
	err := tx.QueryRow(q.ctx, `
		SELECT o.id, o.kind, o.order_no, o.status, b.id, b.code, b.name, t.id, t.name, COALESCE(o.customer_id, o.supplier_id), o.party,
		       to_char(o.order_date, 'YYYY-MM-DD'), to_char(o.until_date, 'YYYY-MM-DD'), o.place_of_supply, o.supply_type, o.reverse_charge,
		       COALESCE(o.reference, ''), COALESCE(o.notes, ''), o.subtotal::text, o.cgst::text, o.sgst::text, o.igst::text,
		       o.round_off::text, o.total::text, o.source_id, o.version, cu.full_name, o.created_at, uu.full_name, o.updated_at,
		       pu.full_name, o.posted_at, xu.full_name, o.cancelled_at, o.cancel_reason
		  FROM orders o
		  JOIN branches b       ON b.id = o.branch_id
		  JOIN business_types t ON t.id = o.business_type_id
		  JOIN users cu         ON cu.id = o.created_by
		  LEFT JOIN users uu    ON uu.id = o.updated_by
		  LEFT JOIN users pu    ON pu.id = o.posted_by
		  LEFT JOIN users xu    ON xu.id = o.cancelled_by
		 WHERE o.id = $1 AND o.kind = $2 AND o.deleted_at IS NULL`, id, k.key).
		Scan(&v.ID, &v.Kind, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &v.BusinessType.ID, &v.BusinessType.Name,
			&v.PartyID, &v.Party, &v.OrderDate, &v.UntilDate, &v.PlaceOfSupply, &v.SupplyType, &v.ReverseCharge, &v.Reference, &v.Notes,
			&v.Subtotal, &v.CGST, &v.SGST, &v.IGST, &v.RoundOff, &v.Total, &sourceID, &v.Version,
			&v.CreatedBy, &v.CreatedAt, &v.UpdatedBy, &v.UpdatedAt, &v.PostedBy, &v.PostedAt, &v.CancelledBy, &v.CancelledAt, &v.CancelReason)
	if err != nil {
		return nil, err
	}
	v.Party = partysnap.View(v.Party, q.perms.Can(partysnap.Resource, authz.View))
	v.PlaceName = tax.StateName(v.PlaceOfSupply)
	if sourceID != nil {
		s := &link{Type: "quotation", ID: *sourceID}
		if err := tx.QueryRow(q.ctx, `SELECT order_no, status FROM orders WHERE id = $1`, *sourceID).Scan(&s.Number, &s.Status); err == nil {
			v.Source = s
		} else if err != pgx.ErrNoRows {
			return nil, err
		}
	}
	if v.Status == "posted" {
		if v.ConvertedTo, err = converted(q, tx, k, id); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(q.ctx, `
		SELECT item_id, description, hsn_code, quantity::text, unit, rate::text, discount_pct::text, taxable::text,
		       gst_rate::text, cgst::text, sgst::text, igst::text, total::text
		  FROM order_lines WHERE order_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	v.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (lineView, error) {
		var l lineView
		err := row.Scan(&l.ItemID, &l.Description, &l.HSN, &l.Quantity, &l.Unit, &l.Rate, &l.DiscountPct, &l.Taxable,
			&l.GSTRate, &l.CGST, &l.SGST, &l.IGST, &l.Total)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	at := func(a authz.Action) bool { return q.perms.CanAt(k.resource, a, v.Branch.ID) }
	draft, posted := v.Status == "draft", v.Status == "posted"
	open := posted && v.ConvertedTo == nil
	// Edit, approve, convert and receive follow the server's own decision for this entry's branch
	// and type (docs/OPERATIONAL_VIEWS.md, section 5). Off, each is the ordinary right, as before.
	e := opscope.ForEntry(q.ctx, tx, q.perms, v.Branch.ID, v.BusinessType.ID)
	linked := false
	if draft && opscope.Enforced() {
		if err := tx.QueryRow(q.ctx, `SELECT source_id IS NOT NULL FROM orders WHERE id = $1`, id).Scan(&linked); err != nil {
			return nil, err
		}
	}
	v.Can = map[string]bool{
		"edit": draft && e.Edit(k.resource, linked), "delete": draft && at(authz.Delete),
		"approve": draft && e.Eligible(k.resource, authz.Approve),
		"cancel":  open && at(authz.Delete), "print": at(authz.Print),
		"convert": open && e.Eligible(targetResource(k), authz.Create),
	}
	// A purchase order can also be received in parts, until every goods line has come in.
	if k == purchaseOrder {
		v.Receipts = []link{}
		rows, err := tx.Query(q.ctx, `SELECT 'goods_receipt', id, receipt_no, status FROM goods_receipts
			WHERE order_id = $1 AND deleted_at IS NULL ORDER BY created_at`, id)
		if err != nil {
			return nil, err
		}
		if v.Receipts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[link]); err != nil {
			return nil, err
		}
		var left bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM order_lines l JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
			WHERE l.order_id = $1 AND l.quantity > COALESCE((SELECT sum(gl.quantity) FROM goods_receipts g
			  JOIN goods_receipt_lines gl ON gl.receipt_id = g.id
			 WHERE g.order_id = $1 AND gl.order_line_no = l.line_no AND g.status = 'posted' AND g.deleted_at IS NULL), 0))`, id).
			Scan(&left); err != nil {
			return nil, err
		}
		v.Can["receive"] = posted && left && (v.ConvertedTo == nil || v.ConvertedTo.Type == "goods_receipt") &&
			e.Eligible(resReceipt, authz.Create)
	}
	if e.Err != nil {
		return nil, e.Err
	}
	return v, nil
}

func (h *Handler) get(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r)
		if !ok {
			return
		}
		q := begin(r)
		var v *orderView
		err := h.tx(q, k.resource, authz.Read, func(tx pgx.Tx) (err error) {
			v, err = h.load(q, tx, k, id)
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, v)
	}
}

// print returns what the printed copy shows.
func (h *Handler) print(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r)
		if !ok {
			return
		}
		q := begin(r)
		var v *orderView
		var company struct {
			LegalName string          `json:"legalName"`
			GSTIN     string          `json:"gstin"`
			Address   json.RawMessage `json:"address"`
		}
		var branch struct {
			Name      string          `json:"name"`
			Address   json.RawMessage `json:"address"`
			StateCode string          `json:"stateCode"`
			State     string          `json:"state"`
		}
		err := h.tx(q, k.resource, authz.Print, func(tx pgx.Tx) (err error) {
			if v, err = h.load(q, tx, k, id); err != nil {
				return err
			}
			if !v.Can["print"] {
				return forbidden(fmt.Sprintf("You cannot print %ss at %s.", k.label, v.Branch.Name))
			}
			var state, branchGSTIN, companyGSTIN string
			if err := tx.QueryRow(q.ctx, `
				SELECT c.legal_name, COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''),
				       COALESCE((SELECT h.address FROM branches h WHERE h.company_id = c.id AND h.kind = 'head_office' AND h.is_active LIMIT 1), '{}'),
				       b.name, COALESCE(b.address, '{}'), COALESCE(b.address->>'state', '')
				  FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, q.company, v.Branch.ID).
				Scan(&company.LegalName, &branchGSTIN, &companyGSTIN, &company.Address, &branch.Name, &branch.Address, &state); err != nil {
				return err
			}
			branch.StateCode = tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
			company.GSTIN = tax.BranchGSTIN(branch.StateCode, branchGSTIN, companyGSTIN)
			if company.GSTIN == "" {
				company.GSTIN = companyGSTIN
			}
			branch.State = tax.StateName(branch.StateCode)
			q.audit(tx, k.resource+"_printed", id.String(), map[string]any{"number": v.Number})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"order": v, "company": company, "branch": branch})
	}
}

// ---- Lists ----

type listFilter struct {
	status, search, from, to string
	branch                   *uuid.UUID
}

func readFilter(r *http.Request, q *req) (listFilter, map[string]string) {
	v := r.URL.Query()
	f := listFilter{status: v.Get("status"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to")}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled", "open", "converted":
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
	return f, bad
}

// listWhere: $1..$5 are kind, search, from, to, branch.
const listWhere = `o.kind = $1 AND o.deleted_at IS NULL
	AND ($2 = '' OR o.order_no ILIKE '%' || $2 || '%' OR o.party->>'name' ILIKE '%' || $2 || '%'
	     OR o.reference ILIKE '%' || $2 || '%' OR o.party->>'gstin' ILIKE $2 || '%'
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = o.company_id AND r.new_no = o.order_no AND r.old_no ILIKE '%' || $2 || '%'))
	AND ($3 = '' OR o.order_date >= $3::date)
	AND ($4 = '' OR o.order_date <= $4::date)
	AND ($5::uuid IS NULL OR o.branch_id = $5)`

func (f listFilter) args(k *kind) []any { return []any{k.key, f.search, f.from, f.to, f.branch} }

// convertedExpr is true for an approved order that became a live document.
func convertedExpr(k *kind) string {
	switch k {
	case quotation:
		return `EXISTS (SELECT 1 FROM orders c WHERE c.source_id = o.id AND c.kind = 'sales_order' AND c.deleted_at IS NULL AND c.status <> 'cancelled')`
	case salesOrder:
		return `EXISTS (SELECT 1 FROM sales_invoices c WHERE c.order_id = o.id AND c.deleted_at IS NULL AND c.status <> 'cancelled')`
	}
	return `(EXISTS (SELECT 1 FROM purchase_bills c WHERE c.order_id = o.id AND c.deleted_at IS NULL AND c.status <> 'cancelled')
		OR EXISTS (SELECT 1 FROM goods_receipts c WHERE c.order_id = o.id AND c.deleted_at IS NULL AND c.status <> 'cancelled'))`
}

// statusWhere narrows to a status tab; $6 is the status.
func statusWhere(k *kind) string {
	c := convertedExpr(k)
	return ` AND ($6 = '' OR ($6 IN ('draft', 'posted', 'cancelled') AND o.status = $6)
		OR ($6 = 'open' AND o.status = 'posted' AND NOT ` + c + `)
		OR ($6 = 'converted' AND o.status = 'posted' AND ` + c + `))`
}

type orderRow struct {
	ID        uuid.UUID `json:"id"`
	Number    *string   `json:"number"`
	Status    string    `json:"status"`
	Converted bool      `json:"converted"`
	OrderDate string    `json:"orderDate"`
	UntilDate string    `json:"untilDate"`
	Party     string    `json:"party"`
	GSTIN     string    `json:"gstin"`
	Branch    ref       `json:"branch"`
	Subtotal  string    `json:"subtotal"`
	Tax       string    `json:"tax"`
	Total     string    `json:"total"`
	CreatedBy string    `json:"createdBy"`
	// DUET-FIX 11: quantity per unit, and who last changed it (nil when never changed).
	Quantity  []listcols.UnitQty `json:"quantity"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedBy *string            `json:"updatedBy"`
	UpdatedAt *time.Time         `json:"updatedAt"`
}

var sorts = map[string]string{
	"date": "o.order_date, o.created_at", "-date": "o.order_date DESC, o.created_at DESC",
	"number": "o.order_no NULLS LAST", "-number": "o.order_no DESC NULLS LAST",
	"party": "o.party->>'name', o.order_date DESC", "-party": "o.party->>'name' DESC, o.order_date DESC",
	"total": "o.total, o.order_date DESC", "-total": "o.total DESC, o.order_date DESC",
}

func (h *Handler) list(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		var list []orderRow
		counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0, "open": 0, "converted": 0}
		var openValue string
		var total int
		conv := convertedExpr(k)
		err := h.tx(q, k.resource, authz.View, func(tx pgx.Tx) error {
			if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `SELECT o.status, `+conv+`, count(*) FROM orders o WHERE `+listWhere+` GROUP BY 1, 2`, f.args(k)...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var s string
				var c bool
				var n int
				if err := rows.Scan(&s, &c, &n); err != nil {
					rows.Close()
					return err
				}
				counts[s] += n
				counts["all"] += n
				if s == "posted" {
					if c {
						counts["converted"] += n
					} else {
						counts["open"] += n
					}
				}
			}
			rows.Close()
			total = counts["all"]
			if f.status != "" {
				total = counts[f.status]
			}
			args := append(f.args(k), f.status)
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(o.total), 0)::numeric(18,2)::text FROM orders o
				WHERE `+listWhere+` AND o.status = 'posted' AND NOT `+conv, f.args(k)...).Scan(&openValue); err != nil {
				return err
			}
			rows, err = tx.Query(q.ctx, `
				SELECT o.id, o.order_no, o.status, `+conv+`, to_char(o.order_date, 'YYYY-MM-DD'), to_char(o.until_date, 'YYYY-MM-DD'),
				       o.party->>'name', COALESCE(o.party->>'gstin', ''), b.id, b.code, b.name,
				       o.subtotal::text, (o.cgst + o.sgst + o.igst)::text, o.total::text, u.full_name,
				       o.created_at, uu.full_name, o.updated_at, `+listcols.QtyByUnit("order_lines l", "order_id", "o", "l.quantity", "l.unit")+`
				  FROM orders o JOIN branches b ON b.id = o.branch_id JOIN users u ON u.id = o.created_by LEFT JOIN users uu ON uu.id = o.updated_by
				 WHERE `+listWhere+statusWhere(k)+`
				 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), args...)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (orderRow, error) {
				var x orderRow
				err := row.Scan(&x.ID, &x.Number, &x.Status, &x.Converted, &x.OrderDate, &x.UntilDate, &x.Party, &x.GSTIN,
					&x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &x.Subtotal, &x.Tax, &x.Total, &x.CreatedBy,
					&x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt, &x.Quantity)
				x.Converted = x.Converted && x.Status == "posted"
				return x, err
			})
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "openValue": openValue,
			"can": map[string]bool{
				"create":   opscope.Offered(q.scope, k.resource, authz.Create),
				"download": anywhere(q.scope, k.resource, authz.Download),
			},
		})
	}
}

const exportLimit = 20000

func (h *Handler) export(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		f, bad := readFilter(r, q)
		if len(bad) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
			return
		}
		var buf bytes.Buffer
		buf.Write([]byte{0xEF, 0xBB, 0xBF})
		cw := tax.NewCSVWriter(&buf)
		partyHead := "Customer"
		if k.purchase {
			partyHead = "Supplier"
		}
		_ = cw.Write([]string{"Number", "Status", "Date", strings.ToUpper(untilLabel(k)[:1]) + untilLabel(k)[1:], partyHead, partyHead + " GSTIN",
			"Place of supply", "Branch", "Taxable value", "CGST", "SGST", "IGST", "Round off", "Total", "Reference",
			"Quantity", "Created by", "Created at", "Updated by", "Updated at"})
		n := 0
		conv := convertedExpr(k)
		err := h.tx(q, k.resource, authz.Download, func(tx pgx.Tx) error {
			if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `
				SELECT COALESCE(o.order_no, 'Draft'), o.status, `+conv+`, to_char(o.order_date, 'YYYY-MM-DD'), to_char(o.until_date, 'YYYY-MM-DD'),
				       o.party->>'name', COALESCE(o.party->>'gstin', ''), o.place_of_supply, b.name,
				       o.subtotal::text, o.cgst::text, o.sgst::text, o.igst::text, o.round_off::text, o.total::text, COALESCE(o.reference, ''),
				       `+listcols.QtyText("order_lines l", "order_id", "o", "l.quantity", "l.unit")+`, `+listcols.Audit("o")+`
				  FROM orders o JOIN branches b ON b.id = o.branch_id
				  JOIN users cu ON cu.id = o.created_by LEFT JOIN users uu ON uu.id = o.updated_by
				 WHERE `+listWhere+statusWhere(k)+`
				 ORDER BY o.order_date, o.order_no NULLS LAST LIMIT `+fmt.Sprint(exportLimit+1), append(f.args(k), f.status)...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				rec := make([]string, 20)
				var status string
				var conv bool
				ptrs := []any{&rec[0], &status, &conv}
				for i := 2; i < 20; i++ {
					ptrs = append(ptrs, &rec[i])
				}
				if err := rows.Scan(ptrs...); err != nil {
					return err
				}
				rec[1] = map[string]string{"draft": "Draft", "posted": "Approved", "cancelled": "Cancelled"}[status]
				if status == "posted" && conv {
					rec[1] = "Converted"
				}
				rec[6] = rec[6] + " " + tax.StateName(rec[6])
				for _, i := range []int{4, 7, 14, 16, 18} {
					rec[i] = tax.SafeCell(rec[i])
				}
				_ = cw.Write(rec)
				n++
				if n > exportLimit {
					return exportcap.ErrTooLarge
				}
			}
			if err := rows.Err(); err != nil {
				return err
			}
			q.audit(tx, k.resource+"s_exported", "", map[string]any{"rows": n})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		cw.Flush()
		name := fmt.Sprintf("%s-%s.csv", strings.ReplaceAll(k.label, " ", "-")+"s", tax.Today().Format("20060102"))
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(buf.Bytes())
	}
}

// ---- Form support ----

func (h *Handler) options(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		type branchOpt struct {
			ID        uuid.UUID `json:"id"`
			Code      string    `json:"code"`
			Name      string    `json:"name"`
			StateCode string    `json:"stateCode"`
			CanCreate bool      `json:"canCreate"`
			CanEdit   bool      `json:"canEdit"`
			// Types are the lines of business mapped to the branch (see the sales invoice options).
			Types []uuid.UUID `json:"types"`
		}
		enforced := opscope.Enforced()
		ids := make([]uuid.UUID, 0, len(q.perms.Company.Branches))
		for _, b := range q.perms.Company.Branches {
			ids = append(ids, b.ID)
		}
		rows, err := h.pool.Query(q.ctx, `
			SELECT b.id, b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, '')
			  FROM branches b JOIN companies c ON c.id = b.company_id
			 WHERE b.id = ANY($1) AND b.is_active ORDER BY (b.kind = 'head_office') DESC, b.name`, ids)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		branches := []branchOpt{}
		for rows.Next() {
			var b branchOpt
			var state, branchGSTIN, companyGSTIN string
			if err := rows.Scan(&b.ID, &b.Code, &b.Name, &state, &branchGSTIN, &companyGSTIN); err != nil {
				rows.Close()
				httpx.Internal(w, r, err)
				return
			}
			b.StateCode = tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
			b.CanCreate = q.perms.CanAt(k.resource, authz.Create, b.ID)
			b.CanEdit = q.perms.CanAt(k.resource, authz.Edit, b.ID)
			b.Types = opscope.BranchMapping(q.perms, b.ID)
			if enforced {
				b.CanCreate = b.CanCreate && q.perms.CanScoped(k.resource, authz.Create, b.ID)
				b.CanEdit = b.CanEdit && q.perms.CanScoped(k.resource, authz.Edit, b.ID)
			}
			if b.CanCreate || b.CanEdit {
				branches = append(branches, b)
			}
		}
		rows.Close()
		taxRules, err := taxref.GSTOptions(q.ctx, h.pool, q.p.UserID, q.company)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"branches": branches, "businessTypes": opscope.Types(q.perms), "enforced": enforced, "states": tax.States, "gstRates": tax.Rates(), "taxRules": taxRules,
			"today": tax.Today().Format(tax.DateLayout),
		})
	}
}

// formAction is Create or Edit, whichever the caller holds, for lookups that serve either.
func formAction(q *req, k *kind) authz.Action {
	if anywhere(q.scope, k.resource, authz.Create) {
		return authz.Create
	}
	return authz.Edit
}

func (h *Handler) lookupParties(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		search := strings.TrimSpace(r.URL.Query().Get("q"))
		list := []party{}
		err := h.tx(q, k.resource, formAction(q, k), func(tx pgx.Tx) error {
			rows, err := tx.Query(q.ctx, `
				SELECT `+partyCols+` FROM `+partyTable(k)+` p
				 WHERE p.is_active AND ($1 = '' OR p.name ILIKE '%' || $1 || '%' OR p.code ILIKE $1 || '%' OR p.gstin ILIKE '%' || $1 || '%' OR party_alias_matches(p.party_id, p.company_id, $1))
				 ORDER BY p.name LIMIT 20`, search)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (party, error) { return scanParty(row) })
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
	}
}

type itemRow struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	HSN     string    `json:"hsn"`
	Unit    string    `json:"unit"`
	Rate    string    `json:"rate"`
	GSTRate string    `json:"gstRate"`
}

func (h *Handler) lookupItems(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		search := strings.TrimSpace(r.URL.Query().Get("q"))
		price := "sale_price"
		if k.purchase {
			price = "purchase_price"
		}
		list := []itemRow{}
		err := h.tx(q, k.resource, formAction(q, k), func(tx pgx.Tx) error {
			rows, err := tx.Query(q.ctx, `
				SELECT id, code, name, hsn_code, unit, `+price+`::text, gst_rate::text FROM items
				 WHERE is_active AND ($1 = '' OR name ILIKE '%' || $1 || '%' OR code ILIKE $1 || '%' OR hsn_code LIKE $1 || '%')
				 ORDER BY name LIMIT 20`, search)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[itemRow])
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
	}
}
