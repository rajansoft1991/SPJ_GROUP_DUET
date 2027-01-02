package purchase

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/listbranch"
	"spjerp/internal/listcols"
	"spjerp/internal/opscope"
	"spjerp/internal/partysnap"
	"spjerp/internal/tax"
	"spjerp/internal/taxref"
)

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
	// The goods receipt line this line bills, on a bill made from a receipt.
	ReceiptLineNo *int `json:"receiptLineNo,omitempty"`
	// Duet D2.4: kept on reopen.
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
}

// receiptRef is the goods receipt a bill was made from.
type receiptRef struct {
	ID     uuid.UUID `json:"id"`
	Number *string   `json:"number"`
	Date   string    `json:"date"`
}

type ref struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}

type billView struct {
	ID                  uuid.UUID           `json:"id"`
	Number              *string             `json:"number"`
	Status              string              `json:"status"`
	Branch              ref                 `json:"branch"`
	BusinessType        ref                 `json:"businessType"`
	Linked              bool                `json:"linked"` // made from an order or a goods receipt: keeps its type of business
	BillDate            string              `json:"billDate"`
	SupplierID          uuid.UUID           `json:"supplierId"`
	Supplier            json.RawMessage     `json:"supplier"`
	SupplierInvoiceNo   string              `json:"supplierInvoiceNo"`
	SupplierInvoiceDate string              `json:"supplierInvoiceDate"`
	DueDate             string              `json:"dueDate"`
	PlaceOfSupply       string              `json:"placeOfSupply"`
	PlaceName           string              `json:"placeOfSupplyName"`
	SupplyType          string              `json:"supplyType"`
	ReverseCharge       bool                `json:"reverseCharge"`
	Reference           string              `json:"reference"`
	Notes               string              `json:"notes"`
	SupplierIRN         string              `json:"supplierIrn"`
	SupplierIRNDate     string              `json:"supplierIrnDate"`
	SupplierEWBNo       string              `json:"supplierEwbNo"`
	SupplierEWBDate     string              `json:"supplierEwbDate"`
	Lines               []lineView          `json:"lines"`
	Receipt             *receiptRef         `json:"receipt"`
	Subtotal            string              `json:"subtotal"`
	CGST                string              `json:"cgst"`
	SGST                string              `json:"sgst"`
	IGST                string              `json:"igst"`
	RoundOff            string              `json:"roundOff"`
	Total               string              `json:"total"`
	AmountPaid          string              `json:"amountPaid"`
	AmountCredited      string              `json:"amountCredited"`
	Balance             string              `json:"balance"`
	PaymentStatus       string              `json:"paymentStatus"` // unpaid | partly_paid | paid, once approved
	Payments            []ledger.Settlement `json:"payments"`
	PrintCount          int                 `json:"printCount"`
	Version             int                 `json:"version"`
	CreatedBy           string              `json:"createdBy"`
	CreatedAt           time.Time           `json:"createdAt"`
	UpdatedBy           *string             `json:"updatedBy"`
	UpdatedAt           *time.Time          `json:"updatedAt"`
	PostedBy            *string             `json:"postedBy"`
	PostedAt            *time.Time          `json:"postedAt"`
	CancelledBy         *string             `json:"cancelledBy"`
	CancelledAt         *time.Time          `json:"cancelledAt"`
	CancelReason        *string             `json:"cancelReason"`
	Can                 map[string]bool     `json:"can"`
}

func (h *Handler) loadBill(q *req, tx pgx.Tx, id uuid.UUID) (*billView, error) {
	v := &billView{}
	var total, paid int64
	err := tx.QueryRow(q.ctx, `
		SELECT p.id, p.bill_no, p.status, b.id, b.code, b.name, t.id, t.name, (p.order_id IS NOT NULL OR p.receipt_id IS NOT NULL), to_char(p.bill_date, 'YYYY-MM-DD'),
		       p.supplier_id, p.supplier, p.supplier_invoice_no, to_char(p.supplier_invoice_date, 'YYYY-MM-DD'),
		       to_char(p.due_date, 'YYYY-MM-DD'), p.place_of_supply, p.supply_type, p.reverse_charge,
		       COALESCE(p.reference, ''), COALESCE(p.notes, ''),
		       COALESCE(p.supplier_irn, ''), COALESCE(to_char(p.supplier_irn_date, 'YYYY-MM-DD'), ''),
		       COALESCE(p.supplier_ewb_no, ''), COALESCE(to_char(p.supplier_ewb_date, 'YYYY-MM-DD'), ''),
		       p.subtotal::text, p.cgst::text, p.sgst::text, p.igst::text,
		       p.round_off::text, p.total::text, p.amount_paid::text, p.amount_credited::text, (p.total * 100)::bigint, ((p.amount_paid + p.amount_credited + p.tds_amount) * 100)::bigint,
		       p.print_count, p.version, cu.full_name, p.created_at, uu.full_name, p.updated_at,
		       pu.full_name, p.posted_at, xu.full_name, p.cancelled_at, p.cancel_reason
		  FROM purchase_bills p
		  JOIN branches b        ON b.id = p.branch_id
		  JOIN business_types t  ON t.id = p.business_type_id
		  JOIN users cu          ON cu.id = p.created_by
		  LEFT JOIN users uu     ON uu.id = p.updated_by
		  LEFT JOIN users pu     ON pu.id = p.posted_by
		  LEFT JOIN users xu     ON xu.id = p.cancelled_by
		 WHERE p.id = $1 AND p.deleted_at IS NULL`, id).
		Scan(&v.ID, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &v.BusinessType.ID, &v.BusinessType.Name, &v.Linked,
			&v.BillDate, &v.SupplierID, &v.Supplier, &v.SupplierInvoiceNo, &v.SupplierInvoiceDate, &v.DueDate,
			&v.PlaceOfSupply, &v.SupplyType, &v.ReverseCharge, &v.Reference, &v.Notes,
			&v.SupplierIRN, &v.SupplierIRNDate, &v.SupplierEWBNo, &v.SupplierEWBDate,
			&v.Subtotal, &v.CGST, &v.SGST, &v.IGST, &v.RoundOff, &v.Total, &v.AmountPaid, &v.AmountCredited, &total, &paid, &v.PrintCount, &v.Version,
			&v.CreatedBy, &v.CreatedAt, &v.UpdatedBy, &v.UpdatedAt, &v.PostedBy, &v.PostedAt, &v.CancelledBy, &v.CancelledAt, &v.CancelReason)
	if err != nil {
		return nil, err
	}
	v.Supplier = partysnap.View(v.Supplier, q.perms.Can(partysnap.Resource, authz.View))
	v.PlaceName = tax.StateName(v.PlaceOfSupply)
	v.Balance, v.PaymentStatus = tax.Money(max(total-paid, 0)), ledger.PaymentStatus(v.Status, total, paid)
	v.Payments = []ledger.Settlement{}
	if v.Status != "draft" && q.perms.CanAt(resPayment, authz.Read, v.Branch.ID) {
		if v.Payments, err = ledger.Settlements(q.ctx, tx, id); err != nil {
			return nil, err
		}
	}
	var rr receiptRef
	switch err := tx.QueryRow(q.ctx, `SELECT g.id, g.receipt_no, to_char(g.receipt_date, 'YYYY-MM-DD')
		FROM purchase_bills p JOIN goods_receipts g ON g.id = p.receipt_id WHERE p.id = $1`, id).Scan(&rr.ID, &rr.Number, &rr.Date); {
	case err == nil:
		v.Receipt = &rr
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `
		SELECT item_id, description, hsn_code, quantity::text, unit, rate::text, discount_pct::text, taxable::text,
		       gst_rate::text, cgst::text, sgst::text, igst::text, total::text, receipt_line_no, manufacturer_id, packing_size_id
		  FROM purchase_bill_lines WHERE bill_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	v.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (lineView, error) {
		var l lineView
		err := row.Scan(&l.ItemID, &l.Description, &l.HSN, &l.Quantity, &l.Unit, &l.Rate, &l.DiscountPct, &l.Taxable,
			&l.GSTRate, &l.CGST, &l.SGST, &l.IGST, &l.Total, &l.ReceiptLineNo, &l.ManufacturerID, &l.PackID)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	at := func(a authz.Action) bool { return q.perms.CanAt(resBill, a, v.Branch.ID) }
	draft, posted := v.Status == "draft", v.Status == "posted"
	// Edit, approve and a debit note follow the server's own decision for this bill's branch and
	// type (docs/OPERATIONAL_VIEWS.md, section 5). Off, each is the ordinary right, as before.
	e := opscope.ForEntry(q.ctx, tx, q.perms, v.Branch.ID, v.BusinessType.ID)
	v.Can = map[string]bool{
		"edit": draft && e.Edit(resBill, v.Linked), "delete": draft && at(authz.Delete),
		"approve": draft && e.Eligible(resBill, authz.Approve),
		"cancel":  posted && at(authz.Delete), "print": at(authz.Print),
		"note": posted && e.Eligible("purchase.debit_note", authz.Create),
		"pay":  posted && paid < total && q.perms.CanAt(resPayment, authz.Create, v.Branch.ID),
	}
	if e.Err != nil {
		return nil, e.Err
	}
	return v, nil
}

func (h *Handler) getBill(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "billID")
	if !ok {
		return
	}
	q := begin(r)
	var v *billView
	err := h.tx(q, resBill, authz.Read, func(tx pgx.Tx) (err error) {
		v, err = h.loadBill(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// printBill returns what the printed purchase voucher shows.
func (h *Handler) printBill(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "billID")
	if !ok {
		return
	}
	q := begin(r)
	var v *billView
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
	err := h.tx(q, resBill, authz.Print, func(tx pgx.Tx) (err error) {
		if v, err = h.loadBill(q, tx, id); err != nil {
			return err
		}
		if !v.Can["print"] {
			return forbidden("You cannot print bills at " + v.Branch.Name + ".")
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
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bill": v, "company": company, "branch": branch})
}

// recordPrint counts a printed copy of an approved bill, just before the browser prints it.
func (h *Handler) recordPrint(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "billID")
	if !ok {
		return
	}
	q := begin(r)
	var copyNo int
	err := h.tx(q, resBill, authz.Print, func(tx pgx.Tx) error {
		s, err := lockBill(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(resBill, authz.Print, s.branch) {
			return forbidden("You cannot print bills at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return nil // drafts and cancelled bills print marked as such, uncounted
		}
		if err := tx.QueryRow(q.ctx, `UPDATE purchase_bills SET print_count = print_count + 1 WHERE id = $1 RETURNING print_count`,
			id).Scan(&copyNo); err != nil {
			return err
		}
		q.audit(tx, "purchase.bill_printed", "purchase_bill", id.String(), map[string]any{"number": *s.number, "copy": copyNo})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": copyNo})
}

// ---- Lists ----

type listFilter struct {
	status, search, from, to string
	branch, supplier         *uuid.UUID
	overdue                  bool
}

func readFilter(r *http.Request, q *req) (listFilter, map[string]string) {
	v := r.URL.Query()
	f := listFilter{status: v.Get("status"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to"),
		overdue: v.Get("overdue") == "1"}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled":
	default:
		bad["status"] = "Unknown status."
	}
	for k, d := range map[string]string{"from": f.from, "to": f.to} {
		if d != "" {
			if _, err := time.Parse(tax.DateLayout, d); err != nil {
				bad[k] = "Use a date like 2026-04-01."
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
	if s := v.Get("supplier"); s != "" {
		if id, err := uuid.Parse(s); err == nil {
			f.supplier = &id
		}
	}
	return f, bad
}

// listWhere: $1..$7 are search, from, to, branch, supplier, overdue as of, status.
const listWhere = `p.deleted_at IS NULL
	AND ($1 = '' OR p.bill_no ILIKE '%' || $1 || '%' OR p.supplier->>'name' ILIKE '%' || $1 || '%'
	     OR p.supplier_invoice_no ILIKE '%' || $1 || '%' OR p.reference ILIKE '%' || $1 || '%'
	     OR p.supplier->>'gstin' ILIKE $1 || '%'
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = p.company_id AND r.new_no = p.bill_no AND r.old_no ILIKE '%' || $1 || '%'))
	AND ($2 = '' OR p.bill_date >= $2::date)
	AND ($3 = '' OR p.bill_date <= $3::date)
	AND ($4::uuid IS NULL OR p.branch_id = $4)
	AND ($5::uuid IS NULL OR p.supplier_id = $5)
	AND ($6::date IS NULL OR (p.status = 'posted' AND p.due_date < $6 AND p.total > p.amount_paid + p.amount_credited + p.tds_amount))`

func (f listFilter) args() []any {
	var asOf *time.Time
	if f.overdue {
		t := tax.Today()
		asOf = &t
	}
	return []any{f.search, f.from, f.to, f.branch, f.supplier, asOf}
}

type billRow struct {
	ID                uuid.UUID `json:"id"`
	Number            *string   `json:"number"`
	Status            string    `json:"status"`
	BillDate          string    `json:"billDate"`
	DueDate           string    `json:"dueDate"`
	Supplier          string    `json:"supplier"`
	GSTIN             string    `json:"gstin"`
	SupplierInvoiceNo string    `json:"supplierInvoiceNo"`
	SupplierInvDate   string    `json:"supplierInvoiceDate"`
	Branch            ref       `json:"branch"`
	ReverseCharge     bool      `json:"reverseCharge"`
	Subtotal          string    `json:"subtotal"`
	Tax               string    `json:"tax"`
	Total             string    `json:"total"`
	Balance           string    `json:"balance"`
	PaymentStatus     string    `json:"paymentStatus"`
	CreatedBy         string    `json:"createdBy"`
	// DUET-FIX 11: quantity per unit, and who last changed it (nil when never changed).
	Quantity  []listcols.UnitQty `json:"quantity"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedBy *string            `json:"updatedBy"`
	UpdatedAt *time.Time         `json:"updatedAt"`
}

var sorts = map[string]string{
	"date": "p.bill_date, p.created_at", "-date": "p.bill_date DESC, p.created_at DESC",
	"number": "p.bill_no NULLS LAST", "-number": "p.bill_no DESC NULLS LAST",
	"supplier": "p.supplier->>'name', p.bill_date DESC", "-supplier": "p.supplier->>'name' DESC, p.bill_date DESC",
	"due": "p.due_date, p.bill_date", "-due": "p.due_date DESC, p.bill_date DESC",
	"total": "p.total, p.bill_date DESC", "-total": "p.total DESC, p.bill_date DESC",
}

func (h *Handler) listBills(w http.ResponseWriter, r *http.Request) {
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
	var list []billRow
	counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0}
	var postedValue, outstanding string
	var total int
	err := h.tx(q, resBill, authz.View, func(tx pgx.Tx) error {
		if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT p.status, count(*) FROM purchase_bills p WHERE `+listWhere+` GROUP BY p.status`, f.args()...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s string
			var n int
			if err := rows.Scan(&s, &n); err != nil {
				rows.Close()
				return err
			}
			counts[s] = n
			counts["all"] += n
		}
		rows.Close()
		total = counts["all"]
		if f.status != "" {
			total = counts[f.status]
		}
		args := append(f.args(), f.status)
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(p.total), 0)::numeric(18,2)::text, COALESCE(sum(GREATEST(p.total - p.amount_paid - p.amount_credited - p.tds_amount, 0)), 0)::numeric(18,2)::text
			FROM purchase_bills p WHERE `+listWhere+` AND p.status = 'posted' AND ($7 = '' OR $7 = 'posted')`, args...).Scan(&postedValue, &outstanding); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `
			SELECT p.id, p.bill_no, p.status, to_char(p.bill_date, 'YYYY-MM-DD'), to_char(p.due_date, 'YYYY-MM-DD'),
			       p.supplier->>'name', COALESCE(p.supplier->>'gstin', ''), p.supplier_invoice_no,
			       to_char(p.supplier_invoice_date, 'YYYY-MM-DD'), b.id, b.code, b.name, p.reverse_charge,
			       p.subtotal::text, (p.cgst + p.sgst + p.igst)::text, p.total::text, u.full_name,
			       GREATEST(p.total - p.amount_paid - p.amount_credited - p.tds_amount, 0)::text, (p.total * 100)::bigint, ((p.amount_paid + p.amount_credited + p.tds_amount) * 100)::bigint,
			       p.created_at, uu.full_name, p.updated_at, `+listcols.QtyByUnit("purchase_bill_lines l", "bill_id", "p", "l.quantity", "l.unit")+`
			  FROM purchase_bills p JOIN branches b ON b.id = p.branch_id JOIN users u ON u.id = p.created_by LEFT JOIN users uu ON uu.id = p.updated_by
			 WHERE `+listWhere+` AND ($7 = '' OR p.status = $7)
			 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), args...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (billRow, error) {
			var x billRow
			var total, paid int64
			err := row.Scan(&x.ID, &x.Number, &x.Status, &x.BillDate, &x.DueDate, &x.Supplier, &x.GSTIN, &x.SupplierInvoiceNo,
				&x.SupplierInvDate, &x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &x.ReverseCharge, &x.Subtotal, &x.Tax, &x.Total,
				&x.CreatedBy, &x.Balance, &total, &paid, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt, &x.Quantity)
			x.PaymentStatus = ledger.PaymentStatus(x.Status, total, paid)
			return x, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "postedValue": postedValue, "outstanding": outstanding,
		"today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{
			"create":   opscope.Offered(q.scope, resBill, authz.Create),
			"download": anywhere(q.scope, resBill, authz.Download),
			"import":   opscope.Offered(q.scope, resBill, authz.Import, authz.Create),
		},
	})
}

// ---- Form support ----

func (h *Handler) billOptions(w http.ResponseWriter, r *http.Request) {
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
		b.CanCreate = q.perms.CanAt(resBill, authz.Create, b.ID)
		b.CanEdit = q.perms.CanAt(resBill, authz.Edit, b.ID)
		b.Types = opscope.BranchMapping(q.perms, b.ID)
		if enforced {
			b.CanCreate = b.CanCreate && q.perms.CanScoped(resBill, authz.Create, b.ID)
			b.CanEdit = b.CanEdit && q.perms.CanScoped(resBill, authz.Edit, b.ID)
		}
		if b.CanCreate || b.CanEdit {
			branches = append(branches, b)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		httpx.Internal(w, r, err)
		return
	}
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

type itemRow struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	HSN     string    `json:"hsn"`
	Unit    string    `json:"unit"`
	Rate    string    `json:"rate"`
	GSTRate string    `json:"gstRate"`
}

// lookupItems feeds the line picker of the bill form, with the purchase price as the rate.
func (h *Handler) lookupItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	var list []itemRow
	err := h.tx(q, resBill, anyOf(q, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT id, code, name, hsn_code, unit, purchase_price::text, gst_rate::text FROM items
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
