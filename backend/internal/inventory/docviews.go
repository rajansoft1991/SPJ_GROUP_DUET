package inventory

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/listbranch"
	"spjerp/internal/listcols"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

type docLineView struct {
	ItemID   uuid.UUID `json:"itemId"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	HSN      string    `json:"hsn"`
	Unit     string    `json:"unit"`
	Quantity string    `json:"quantity"`
	Rate     string    `json:"rate"`
	Value    string    `json:"value"`
	GSTRate  *string   `json:"gstRate"` // transfers to another state, once approved
	IGST     string    `json:"igst"`
	Note     string    `json:"note"`
	OnHand   *string   `json:"onHand"` // drafts: stock at the (sending) branch now
	// Duet D2.4: kept on reopen.
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
}

type docView struct {
	ID           uuid.UUID     `json:"id"`
	Kind         string        `json:"kind"`
	Number       *string       `json:"number"`
	Status       string        `json:"status"`
	Branch       ref           `json:"branch"`
	ToBranch     *ref          `json:"toBranch"`
	Date         string        `json:"date"`
	Reason       *string       `json:"reason"`
	ReasonLabel  string        `json:"reasonLabel"`
	Reference    string        `json:"reference"`
	Notes        string        `json:"notes"`
	Lines        []docLineView `json:"lines"`
	Value        string        `json:"value"`
	PrintCount   int           `json:"printCount"`
	Version      int           `json:"version"`
	CreatedBy    string        `json:"createdBy"`
	CreatedAt    time.Time     `json:"createdAt"`
	UpdatedBy    *string       `json:"updatedBy"`
	UpdatedAt    *time.Time    `json:"updatedAt"`
	PostedBy     *string       `json:"postedBy"`
	PostedAt     *time.Time    `json:"postedAt"`
	CancelledBy  *string       `json:"cancelledBy"`
	CancelledAt  *time.Time    `json:"cancelledAt"`
	CancelReason *string       `json:"cancelReason"`
	// Transfers: in transit until the receiving branch confirms the goods arrived.
	InTransit    bool       `json:"inTransit"`
	ReceivedDate *string    `json:"receivedDate"`
	ReceivedBy   *string    `json:"receivedBy"`
	ReceivedAt   *time.Time `json:"receivedAt"`
	ReceiptNote  *string    `json:"receiptNote"`
	// Transfers to another state: a tax invoice between the two registrations, with integrated tax.
	SupplyType string          `json:"supplyType"`
	IGST       string          `json:"igst"`
	Total      string          `json:"total"`
	FromGSTIN  string          `json:"fromGstin"`
	ToGSTIN    string          `json:"toGstin"`
	Can        map[string]bool `json:"can"`
}

func (d *docs) load(q *req, tx pgx.Tx, id uuid.UUID) (*docView, error) {
	v := &docView{}
	var toID *uuid.UUID
	var toCode, toName *string
	err := tx.QueryRow(q.ctx, `
		SELECT x.id, x.kind, x.doc_no, x.status, b.id, b.code, b.name, tb.id, tb.code, tb.name, to_char(x.doc_date, 'YYYY-MM-DD'),
		       x.reason, COALESCE(x.reference, ''), COALESCE(x.notes, ''),
		       (SELECT COALESCE(sum(l.value), 0)::text FROM stock_doc_lines l WHERE l.doc_id = x.id),
		       x.print_count, x.version, cu.full_name, x.created_at, uu.full_name, x.updated_at,
		       pu.full_name, x.posted_at, xu.full_name, x.cancelled_at, x.cancel_reason,
		       x.needs_receipt AND x.status = 'posted' AND x.received_at IS NULL,
		       to_char(x.received_date, 'YYYY-MM-DD'), ru.full_name, x.received_at, x.receipt_note,
		       x.supply_type, x.igst::text, COALESCE(x.from_gstin, ''), COALESCE(x.to_gstin, '')
		  FROM stock_docs x
		  JOIN branches b       ON b.id = x.branch_id
		  LEFT JOIN branches tb ON tb.id = x.to_branch_id
		  JOIN users cu         ON cu.id = x.created_by
		  LEFT JOIN users uu    ON uu.id = x.updated_by
		  LEFT JOIN users pu    ON pu.id = x.posted_by
		  LEFT JOIN users xu    ON xu.id = x.cancelled_by
		  LEFT JOIN users ru    ON ru.id = x.received_by
		 WHERE x.id = $1 AND x.kind = $2 AND x.deleted_at IS NULL`, id, d.k.name).
		Scan(&v.ID, &v.Kind, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &toID, &toCode, &toName, &v.Date,
			&v.Reason, &v.Reference, &v.Notes, &v.Value, &v.PrintCount, &v.Version, &v.CreatedBy, &v.CreatedAt,
			&v.UpdatedBy, &v.UpdatedAt, &v.PostedBy, &v.PostedAt, &v.CancelledBy, &v.CancelledAt, &v.CancelReason,
			&v.InTransit, &v.ReceivedDate, &v.ReceivedBy, &v.ReceivedAt, &v.ReceiptNote,
			&v.SupplyType, &v.IGST, &v.FromGSTIN, &v.ToGSTIN)
	if err != nil {
		return nil, err
	}
	v.Total = v.Value
	if gross, err := tax.ParseFixed(v.Value, tax.ScaleMoney); err == nil {
		if t, err := tax.ParseFixed(v.IGST, tax.ScaleMoney); err == nil {
			v.Total = tax.Money(gross + t)
		}
	}
	if toID != nil {
		v.ToBranch = &ref{ID: *toID, Code: *toCode, Name: *toName}
	}
	if v.Reason != nil {
		v.ReasonLabel = stock.Reasons[*v.Reason]
	}
	rows, err := tx.Query(q.ctx, `
		SELECT l.item_id, i.code, i.name, COALESCE(l.hsn_code, i.hsn_code), i.unit, l.qty::text, l.rate::text, l.value::text,
		       l.gst_rate::text, l.igst::text, COALESCE(l.note, ''), l.manufacturer_id, l.packing_size_id
		  FROM stock_doc_lines l JOIN items i ON i.id = l.item_id WHERE l.doc_id = $1 ORDER BY l.line_no`, id)
	if err != nil {
		return nil, err
	}
	v.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (docLineView, error) {
		var l docLineView
		err := row.Scan(&l.ItemID, &l.Code, &l.Name, &l.HSN, &l.Unit, &l.Quantity, &l.Rate, &l.Value, &l.GSTRate, &l.IGST, &l.Note, &l.ManufacturerID, &l.PackID)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	if v.Status == "draft" && len(v.Lines) > 0 {
		ids := make([]uuid.UUID, len(v.Lines))
		for i, l := range v.Lines {
			ids[i] = l.ItemID
		}
		have, err := stock.OnHand(q.ctx, tx, v.Branch.ID, ids)
		if err != nil {
			return nil, err
		}
		for i := range v.Lines {
			s := tax.FormatFixed(have[v.Lines[i].ItemID], tax.ScaleQty)
			v.Lines[i].OnHand = &s
		}
	}
	at := func(a authz.Action) bool { return q.perms.CanAt(d.k.resource, a, v.Branch.ID) }
	draft, posted := v.Status == "draft", v.Status == "posted"
	canPrint := at(authz.Print) || (v.ToBranch != nil && q.perms.CanAt(d.k.resource, authz.Print, v.ToBranch.ID))
	v.Can = map[string]bool{
		"edit": draft && at(authz.Edit), "delete": draft && at(authz.Delete), "approve": draft && at(authz.Approve),
		"cancel": posted && at(authz.Delete), "print": canPrint,
		"receive": v.InTransit && v.ToBranch != nil && canReceive(q, d.k.resource, v.ToBranch.ID),
	}
	return v, nil
}

// hideCost blanks the rates and values of a document, for a caller who may not see costs. A transfer
// to another state keeps its integrated tax off too, as the tax gives the value away.
func (v *docView) hideCost() {
	v.Value, v.IGST, v.Total = "", "", ""
	for i := range v.Lines {
		v.Lines[i].Rate, v.Lines[i].Value, v.Lines[i].IGST = "", "", ""
	}
}

func (d *docs) get(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	q := begin(r)
	var v *docView
	err := d.h.tx(q, d.k.resource, authz.Read, func(tx pgx.Tx) (err error) {
		v, err = d.load(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cost := q.seesCost()
	if !cost {
		v.hideCost()
	}
	v.Can["cost"] = cost
	httpx.JSON(w, http.StatusOK, v)
}

type printBranch struct {
	Name      string          `json:"name"`
	Address   json.RawMessage `json:"address"`
	StateCode string          `json:"stateCode"`
	State     string          `json:"state"`
}

// print returns what the printed voucher or delivery challan shows.
func (d *docs) print(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	q := begin(r)
	var v *docView
	var company struct {
		LegalName string          `json:"legalName"`
		GSTIN     string          `json:"gstin"`
		Address   json.RawMessage `json:"address"`
	}
	var from printBranch
	var to *printBranch
	var ewb *einvoice.PrintedEWB
	err := d.h.tx(q, d.k.resource, authz.Print, func(tx pgx.Tx) (err error) {
		if v, err = d.load(q, tx, id); err != nil {
			return err
		}
		if !v.Can["print"] {
			return forbidden("You cannot print " + d.plural() + " at " + v.Branch.Name + ".")
		}
		if !q.seesCost() {
			if v.SupplyType == "inter" { // a tax invoice must show its values
				return forbidden("This transfer is a tax invoice, which shows values. Printing it needs permission to see cost prices.")
			}
			v.hideCost()
		}
		if err := tx.QueryRow(q.ctx, `
			SELECT c.legal_name, COALESCE(c.tax_id, ''),
			       COALESCE((SELECT h.address FROM branches h WHERE h.company_id = c.id AND h.kind = 'head_office' AND h.is_active LIMIT 1), '{}')
			  FROM companies c WHERE c.id = $1`, q.company).Scan(&company.LegalName, &company.GSTIN, &company.Address); err != nil {
			return err
		}
		branch := func(id uuid.UUID) (printBranch, error) {
			var b printBranch
			var state string
			var own string
			err := tx.QueryRow(q.ctx, `SELECT name, COALESCE(address, '{}'), COALESCE(address->>'state', ''), COALESCE(gstin, '') FROM branches WHERE id = $1`, id).
				Scan(&b.Name, &b.Address, &state, &own)
			b.StateCode = tax.BranchTaxState(state, own, company.GSTIN)
			b.State = tax.StateName(b.StateCode)
			return b, err
		}
		if from, err = branch(v.Branch.ID); err != nil {
			return err
		}
		if v.ToBranch != nil {
			b, err := branch(v.ToBranch.ID)
			if err != nil {
				return err
			}
			to = &b
		}
		if d.k.resource == einvoice.DocTransfer {
			ewb, err = einvoice.EWBForPrint(q.ctx, tx, einvoice.DocTransfer, id)
		}
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"doc": v, "company": company, "branch": from, "toBranch": to, "ewaybill": ewb})
}

// recordPrint counts a printed copy of an approved document, just before the browser prints it.
func (d *docs) recordPrint(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	q := begin(r)
	var copyNo int
	err := d.h.tx(q, d.k.resource, authz.Print, func(tx pgx.Tx) error {
		s, err := d.lock(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(d.k.resource, authz.Print, s.branch) && (s.to == nil || !q.perms.CanAt(d.k.resource, authz.Print, *s.to)) {
			return forbidden("You cannot print " + d.plural() + " at " + s.branchNm + ".")
		}
		if s.status != "posted" {
			return nil // drafts and cancelled documents print marked as such, uncounted
		}
		if err := tx.QueryRow(q.ctx, `UPDATE stock_docs SET print_count = print_count + 1 WHERE id = $1 RETURNING print_count`,
			id).Scan(&copyNo); err != nil {
			return err
		}
		q.audit(tx, "inventory."+d.k.entity+"_printed", d.k.entity, id.String(), map[string]any{"number": *s.number, "copy": copyNo})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": copyNo})
}

// ---- List ----

type docFilter struct {
	status, search, from, to, reason string
	branch                           *uuid.UUID
}

func (d *docs) readFilter(r *http.Request, q *req) (docFilter, map[string]string) {
	v := r.URL.Query()
	f := docFilter{status: v.Get("status"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to"), reason: v.Get("reason")}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled":
	case "in_transit": // approved transfers the receiving branch has not received yet
		if d.k.name != "transfer" {
			bad["status"] = "Unknown status."
		}
	default:
		bad["status"] = "Unknown status."
	}
	if _, ok := stock.Reasons[f.reason]; !ok || d.k.name != "adjustment" {
		f.reason = ""
	}
	today := tax.Today().Format(tax.DateLayout)
	for k, dt := range map[string]string{"from": f.from, "to": f.to} {
		if dt != "" {
			if _, err := time.Parse(tax.DateLayout, dt); err != nil {
				bad[k] = "Use a date like 2026-04-01."
			} else if dt > today {
				bad[k] = "The date cannot be in the future."
			}
		}
	}
	if f.from != "" && f.to != "" && f.from > f.to {
		bad["from"] = "The start comes after the end."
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

// docWhere: $1 kind, $2 search, $3 from, $4 to, $5 branch (either end), $6 reason.
const docWhere = `x.kind = $1 AND x.deleted_at IS NULL
	AND ($2 = '' OR x.doc_no ILIKE '%' || $2 || '%' OR x.reference ILIKE '%' || $2 || '%' OR x.notes ILIKE '%' || $2 || '%'
	     OR EXISTS (SELECT 1 FROM stock_doc_lines l JOIN items i ON i.id = l.item_id
	                 WHERE l.doc_id = x.id AND (i.name ILIKE '%' || $2 || '%' OR i.code ILIKE $2 || '%'))
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = x.company_id AND r.new_no = x.doc_no AND r.old_no ILIKE '%' || $2 || '%'))
	AND ($3 = '' OR x.doc_date >= $3::date)
	AND ($4 = '' OR x.doc_date <= $4::date)
	AND ($5::uuid IS NULL OR x.branch_id = $5 OR x.to_branch_id = $5)
	AND ($6 = '' OR x.reason = $6)`

func (d *docs) args(f docFilter) []any {
	return []any{d.k.name, f.search, f.from, f.to, f.branch, f.reason}
}

type docRow struct {
	ID          uuid.UUID `json:"id"`
	Number      *string   `json:"number"`
	Status      string    `json:"status"`
	Date        string    `json:"date"`
	Branch      ref       `json:"branch"`
	ToBranch    *ref      `json:"toBranch"`
	Reason      *string   `json:"reason"`
	ReasonLabel string    `json:"reasonLabel"`
	Reference   string    `json:"reference"`
	Lines       int       `json:"lines"`
	Value       string    `json:"value"`
	CreatedBy   string    `json:"createdBy"`
	InTransit   bool      `json:"inTransit"`
	// DUET-FIX 11: quantity per unit (an adjustment's net change, signed), and who last changed it.
	Quantity  []listcols.UnitQty `json:"quantity"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedBy *string            `json:"updatedBy"`
	UpdatedAt *time.Time         `json:"updatedAt"`
}

// inTransit is true of an approved transfer whose goods the receiving branch has not received.
const inTransit = `(x.needs_receipt AND x.status = 'posted' AND x.received_at IS NULL)`

var docSorts = map[string]string{
	"date": "x.doc_date, x.created_at", "-date": "x.doc_date DESC, x.created_at DESC",
	"number": "x.doc_no NULLS LAST", "-number": "x.doc_no DESC NULLS LAST",
	"value": "v.value, x.doc_date DESC", "-value": "v.value DESC, x.doc_date DESC",
}

func (d *docs) list(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := d.readFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	order, ok := docSorts[r.URL.Query().Get("sort")]
	if !ok {
		order = docSorts["-date"]
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []docRow
	counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0}
	var total, n int
	err := d.h.tx(q, d.k.resource, authz.View, func(tx pgx.Tx) error {
		if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT x.status, count(*) FROM stock_docs x WHERE `+docWhere+` GROUP BY x.status`, d.args(f)...)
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
		if d.k.name == "transfer" {
			if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM stock_docs x WHERE `+docWhere+` AND `+inTransit, d.args(f)...).
				Scan(&n); err != nil {
				return err
			}
			counts["in_transit"] = n
		}
		total = counts["all"]
		if f.status != "" {
			total = counts[f.status]
		}
		rows, err = tx.Query(q.ctx, `
			SELECT x.id, x.doc_no, x.status, to_char(x.doc_date, 'YYYY-MM-DD'), b.id, b.code, b.name, tb.id, tb.code, tb.name,
			       x.reason, COALESCE(x.reference, ''), v.lines, v.value::text, u.full_name, `+inTransit+`,
			       x.created_at, uu.full_name, x.updated_at, `+listcols.QtyByUnit("stock_doc_lines l JOIN items it ON it.id = l.item_id", "doc_id", "x", "l.qty", "it.unit")+`
			  FROM stock_docs x
			  JOIN branches b ON b.id = x.branch_id
			  LEFT JOIN branches tb ON tb.id = x.to_branch_id
			  JOIN users u ON u.id = x.created_by
			  LEFT JOIN users uu ON uu.id = x.updated_by
			  CROSS JOIN LATERAL (SELECT count(*)::int AS lines, COALESCE(sum(l.value), 0) AS value FROM stock_doc_lines l WHERE l.doc_id = x.id) v
			 WHERE `+docWhere+` AND ($7 = '' OR x.status = $7 OR ($7 = 'in_transit' AND `+inTransit+`))
			 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), append(d.args(f), f.status)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (docRow, error) {
			var x docRow
			var toID *uuid.UUID
			var toCode, toName *string
			err := row.Scan(&x.ID, &x.Number, &x.Status, &x.Date, &x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &toID, &toCode, &toName,
				&x.Reason, &x.Reference, &x.Lines, &x.Value, &x.CreatedBy, &x.InTransit, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt, &x.Quantity)
			if toID != nil {
				x.ToBranch = &ref{ID: *toID, Code: *toCode, Name: *toName}
			}
			if x.Reason != nil {
				x.ReasonLabel = stock.Reasons[*x.Reason]
			}
			return x, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cost := q.seesCost()
	if !cost {
		for i := range list {
			list[i].Value = ""
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "reasons": reasonList(),
		"today": tax.Today().Format(tax.DateLayout),
		"can":   map[string]bool{"create": anywhere(q.scope, d.k.resource, authz.Create), "cost": cost},
	})
}

func reasonList() []map[string]string {
	out := make([]map[string]string, 0, len(stock.ReasonOrder))
	for _, r := range stock.ReasonOrder {
		out = append(out, map[string]string{"value": r, "label": stock.Reasons[r]})
	}
	return out
}

// ---- Form support ----

func (d *docs) options(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	type branchOpt struct {
		ID        uuid.UUID `json:"id"`
		Code      string    `json:"code"`
		Name      string    `json:"name"`
		StateCode string    `json:"stateCode"`
		HasGSTIN  bool      `json:"hasGstin"`
		CanCreate bool      `json:"canCreate"`
		CanEdit   bool      `json:"canEdit"`
	}
	all, err := d.h.companyBranches(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	branches, receivers := []branchOpt{}, []branchOpt{}
	for _, b := range all {
		if !b.Active {
			continue
		}
		o := branchOpt{ID: b.ID, Code: b.Code, Name: b.Name, StateCode: b.StateCode, HasGSTIN: b.GSTIN != "",
			CanCreate: q.perms.CanAt(d.k.resource, authz.Create, b.ID), CanEdit: q.perms.CanAt(d.k.resource, authz.Edit, b.ID)}
		if o.CanCreate || o.CanEdit {
			branches = append(branches, o)
		}
		receivers = append(receivers, o) // any branch of the company may receive a transfer
	}
	out := map[string]any{"branches": branches, "states": tax.States, "today": tax.Today().Format(tax.DateLayout)}
	if d.k.name == "transfer" {
		out["toBranches"] = receivers
	} else {
		out["reasons"] = reasonList()
	}
	httpx.JSON(w, http.StatusOK, out)
}

type lookupItem struct {
	ID     uuid.UUID `json:"id"`
	Code   string    `json:"code"`
	Name   string    `json:"name"`
	HSN    string    `json:"hsn"`
	Unit   string    `json:"unit"`
	Rate   string    `json:"rate"`
	OnHand string    `json:"onHand"`
}

// lookupItems feeds the line picker: active goods, at the purchase price, with the stock at the branch.
func (d *docs) lookupItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	var branch *uuid.UUID
	if id, err := uuid.Parse(r.URL.Query().Get("branch")); err == nil {
		branch = &id
	}
	var list []lookupItem
	err := d.h.tx(q, d.k.resource, anyOf(q, d.k.resource, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT i.id, i.code, i.name, i.hsn_code, i.unit, i.purchase_price::text,
			       COALESCE((SELECT sum(m.qty) FROM stock_moves m WHERE m.item_id = i.id AND m.branch_id = $2), 0)::text
			  FROM items i
			 WHERE i.is_active AND i.kind = 'goods'
			   AND ($1 = '' OR i.name ILIKE '%' || $1 || '%' OR i.code ILIKE $1 || '%' OR i.hsn_code LIKE $1 || '%')
			 ORDER BY i.name LIMIT 20`, search, branch)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[lookupItem])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if !q.seesCost() {
		for i := range list {
			list[i].Rate = ""
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}
