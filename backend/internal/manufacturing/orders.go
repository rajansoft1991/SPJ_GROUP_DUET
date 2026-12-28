package manufacturing

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/category"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// A production order makes a quantity of a finished item at one branch. Its components start as
// the BOM's, scaled to the quantity, and can be changed while it is a draft to what was really
// used. Completing it checks the branch has the components, numbers it, moves the stock at cost and
// posts to Finance; cancelling a completed order undoes both, if the finished goods are still there.

type order struct {
	ID           uuid.UUID  `json:"id"`
	Number       *string    `json:"number"`
	BranchID     uuid.UUID  `json:"branchId"`
	Branch       string     `json:"branch"`
	BOMID        *uuid.UUID `json:"bomId"`
	BOMCode      *string    `json:"bomCode"`
	BOMName      *string    `json:"bomName"`
	Item         itemRef    `json:"item"`
	Qty          string     `json:"qty"`
	Date         string     `json:"date"`
	Reference    string     `json:"reference"`
	Notes        string     `json:"notes"`
	Overhead     string     `json:"overhead"`
	MaterialCost string     `json:"materialCost"`
	TotalCost    string     `json:"totalCost"`
	Byproducts   string     `json:"byproductValue"`
	Status       string     `json:"status"`
	Version      int        `json:"version"`
	PrintCount   int        `json:"printCount"`
	CreatedBy    string     `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	CompletedBy  *string    `json:"completedBy"`
	CompletedAt  *time.Time `json:"completedAt"`
	CancelledAt  *time.Time `json:"cancelledAt"`
	CancelReason *string    `json:"cancelReason"`
	EntryID      *uuid.UUID `json:"entryId"`
}

const orderCols = `o.id, o.order_no, o.branch_id, br.name, o.bom_id, bm.code, bm.name, i.id, i.code, i.name, i.unit, ` + itemRate + `,
	trim_scale(o.qty)::text, o.order_date, o.reference, o.notes, o.overhead::text, o.material_cost::text, o.total_cost::text, o.byproduct_value::text, o.status,
	o.version, o.print_count, cu.full_name, o.created_at, pu.full_name, o.completed_at, o.cancelled_at, o.cancel_reason,
	(SELECT j.id FROM journal_entries j WHERE j.source = 'manufacturing.production_order' AND j.source_id = o.id AND j.reversal_of IS NULL LIMIT 1)`

// A deleted draft is in the Recycle Bin only; the join leaves it out of every read.
const orderFrom = ` FROM production_orders o JOIN branches br ON br.id = o.branch_id AND o.deleted_at IS NULL JOIN items i ON i.id = o.item_id
	LEFT JOIN boms bm ON bm.id = o.bom_id JOIN users cu ON cu.id = o.created_by LEFT JOIN users pu ON pu.id = o.completed_by`

func scanOrder(row pgx.CollectableRow) (order, error) {
	var x order
	var date time.Time
	err := row.Scan(&x.ID, &x.Number, &x.BranchID, &x.Branch, &x.BOMID, &x.BOMCode, &x.BOMName, &x.Item.ID, &x.Item.Code, &x.Item.Name,
		&x.Item.Unit, &x.Item.Rate, &x.Qty, &date, &x.Reference, &x.Notes, &x.Overhead, &x.MaterialCost, &x.TotalCost, &x.Byproducts, &x.Status,
		&x.Version, &x.PrintCount, &x.CreatedBy, &x.CreatedAt, &x.CompletedBy, &x.CompletedAt, &x.CancelledAt, &x.CancelReason, &x.EntryID)
	x.Date = date.Format(tax.DateLayout)
	return x, err
}

func (q *req) orderCan(x order) map[string]bool {
	at := func(a authz.Action) bool { return q.allowedAt(resOrder, a, x.BranchID) }
	return map[string]bool{
		"edit":     x.Status == "draft" && at(authz.Edit),
		"delete":   x.Status == "draft" && at(authz.Delete),
		"complete": x.Status == "draft" && at(authz.Approve),
		"cancel":   x.Status == "completed" && at(authz.Delete),
		"print":    at(authz.Print),
	}
}

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	status := v.Get("status")
	if status != "draft" && status != "completed" && status != "cancelled" {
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
	page, _ := strconv.Atoi(v.Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 25)
	var list []order
	var total int
	counts := map[string]int{}
	err := h.tx(q, resOrder, authz.View, func(tx pgx.Tx) error {
		where := ` WHERE ($1 = '' OR o.order_no ILIKE '%' || $1 || '%' OR i.name ILIKE '%' || $1 || '%' OR i.code ILIKE '%' || $1 || '%'
			  OR o.reference ILIKE '%' || $1 || '%')
			AND ($2 = '' OR o.order_date >= $2::date) AND ($3 = '' OR o.order_date <= $3::date) AND ($4::uuid IS NULL OR o.branch_id = $4)`
		args := []any{search, from, to, q.pickBranch(v.Get("branch"))}
		rows, err := tx.Query(q.ctx, `SELECT o.status, count(*)::int`+orderFrom+where+` GROUP BY o.status`, args...)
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
			if status == "" || status == s {
				total += n
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT `+orderCols+orderFrom+where+` AND ($5 = '' OR o.status = $5)
			ORDER BY o.order_date DESC, o.created_at DESC LIMIT $6 OFFSET $7`, append(args, status, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanOrder)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	type row struct {
		order
		Can map[string]bool `json:"can"`
	}
	out := []row{}
	for _, x := range list {
		if !q.seesCost() {
			hideOrder(&x)
		}
		out = append(out, row{x, q.orderCan(x)})
	}
	view, err := h.branches(q, resOrder, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"orders": out, "total": total, "page": page, "pageSize": size, "counts": counts, "branches": view,
		"can": map[string]bool{"create": anywhere(q.scope, resOrder, authz.Create)},
	})
}

type bomOption struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Item      itemRef   `json:"item"`
	OutputQty string    `json:"outputQty"`
	Overhead  string    `json:"overhead"`
	Lines     []bomLine `json:"lines"`
}

// orderOptions gives the order form its branches and the active BOMs with their components.
func (h *Handler) orderOptions(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	a := anyOf(q, resOrder, authz.Create, authz.Edit)
	boms := []bomOption{}
	err := h.tx(q, resOrder, a, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT b.id, b.code, b.name, i.id, i.code, i.name, i.unit, `+itemRate+`, trim_scale(b.output_qty)::text, b.overhead::text
			FROM boms b JOIN items i ON i.id = b.item_id WHERE b.is_active AND b.deleted_at IS NULL ORDER BY b.code LIMIT 500`)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (bomOption, error) {
			var b bomOption
			err := row.Scan(&b.ID, &b.Code, &b.Name, &b.Item.ID, &b.Item.Code, &b.Item.Name, &b.Item.Unit, &b.Item.Rate, &b.OutputQty, &b.Overhead)
			return b, err
		})
		if err != nil {
			return err
		}
		for _, b := range list {
			if b.Lines, err = loadBOMLines(q, tx, b.ID); err != nil {
				return err
			}
			if !q.seesCost() {
				hideBOMOption(&b)
			}
			boms = append(boms, b)
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	create, err := h.branches(q, resOrder, authz.Create)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"branches": create, "boms": boms, "today": tax.Today().Format(tax.DateLayout)})
}

func (h *Handler) lookupOrderItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var items []itemRef
	err := h.tx(q, resOrder, anyOf(q, resOrder, authz.Create, authz.Edit), func(tx pgx.Tx) error {
		var err error
		items, err = findGoods(q, tx, r.URL.Query().Get("q"))
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if !q.seesCost() {
		hideItems(items)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

type orderLine struct {
	LineNo int     `json:"lineNo"`
	Item   itemRef `json:"item"`
	Qty    string  `json:"qty"`
	Value  string  `json:"value"`
	Note   string  `json:"note"`
	OnHand *string `json:"onHand"` // at the branch, for a draft
}

// outputLine is a by-product or scrap the order brings into stock: its quantity, the rate per unit
// it is valued at, and the value (worked out on completion).
type outputLine struct {
	LineNo int     `json:"lineNo"`
	Item   itemRef `json:"item"`
	Qty    string  `json:"qty"`
	Rate   string  `json:"rate"`
	Value  string  `json:"value"`
	Note   string  `json:"note"`
}

func loadOutputs(q *req, tx pgx.Tx, id uuid.UUID) ([]outputLine, error) {
	rows, err := tx.Query(q.ctx, `SELECT o.line_no, i.id, i.code, i.name, i.unit, `+itemRate+`, trim_scale(o.qty)::text, o.rate::text,
		CASE WHEN p.status = 'draft' THEN round(o.qty * o.rate, 2) ELSE o.value END::text, o.note
		FROM production_order_outputs o JOIN items i ON i.id = o.item_id JOIN production_orders p ON p.id = o.order_id
		WHERE o.order_id = $1 ORDER BY o.line_no`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (outputLine, error) {
		var l outputLine
		err := row.Scan(&l.LineNo, &l.Item.ID, &l.Item.Code, &l.Item.Name, &l.Item.Unit, &l.Item.Rate, &l.Qty, &l.Rate, &l.Value, &l.Note)
		return l, err
	})
	if out == nil {
		out = []outputLine{}
	}
	return out, err
}

func (h *Handler) loadOrder(q *req, tx pgx.Tx, id uuid.UUID) (order, []orderLine, error) {
	rows, err := tx.Query(q.ctx, `SELECT `+orderCols+orderFrom+` WHERE o.id = $1`, id)
	if err != nil {
		return order{}, nil, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, scanOrder)
	if err != nil {
		return x, nil, err
	}
	rows, err = tx.Query(q.ctx, `SELECT l.line_no, i.id, i.code, i.name, i.unit, `+itemRate+`, trim_scale(l.qty)::text, l.value::text, l.note,
		CASE WHEN $2 = 'draft' THEN COALESCE((SELECT trim_scale(sum(m.qty))::text FROM stock_moves m WHERE m.branch_id = $3 AND m.item_id = l.item_id), '0') END
		FROM production_order_lines l JOIN items i ON i.id = l.item_id WHERE l.order_id = $1 ORDER BY l.line_no`, id, x.Status, x.BranchID)
	if err != nil {
		return x, nil, err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (orderLine, error) {
		var l orderLine
		err := row.Scan(&l.LineNo, &l.Item.ID, &l.Item.Code, &l.Item.Name, &l.Item.Unit, &l.Item.Rate, &l.Qty, &l.Value, &l.Note, &l.OnHand)
		return l, err
	})
	return x, lines, err
}

func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "orderID")
	if !ok {
		return
	}
	var x order
	var lines []orderLine
	var outputs []outputLine
	var company map[string]string
	err := h.tx(q, resOrder, authz.Read, func(tx pgx.Tx) error {
		var err error
		if x, lines, err = h.loadOrder(q, tx, id); err != nil {
			return err
		}
		if outputs, err = loadOutputs(q, tx, id); err != nil {
			return err
		}
		var name, address, branchGSTIN, companyGSTIN, state string
		if err := tx.QueryRow(q.ctx, `SELECT c.legal_name, COALESCE(concat_ws(', ', NULLIF(b.address->>'line1', ''), NULLIF(b.address->>'city', ''),
			NULLIF(b.address->>'state', '')), ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), COALESCE(b.address->>'state', '')
			FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, q.company, x.BranchID).
			Scan(&name, &address, &branchGSTIN, &companyGSTIN, &state); err != nil {
			return err
		}
		code := tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
		gstin := tax.BranchGSTIN(code, branchGSTIN, companyGSTIN)
		if gstin == "" {
			gstin = companyGSTIN
		}
		company = map[string]string{"name": name, "address": address, "gstin": gstin}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if !q.seesCost() {
		hideOrder(&x)
		for i := range lines {
			hideOrderLine(&lines[i])
		}
		for i := range outputs {
			hideOutput(&outputs[i])
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"order": x, "lines": lines, "outputs": outputs, "can": q.orderCan(x), "company": company})
}

type orderInput struct {
	Version   int           `json:"version"`
	BranchID  string        `json:"branchId"`
	BOMID     string        `json:"bomId"`
	ItemID    string        `json:"itemId"`
	Qty       tax.Dec       `json:"qty"`
	Date      string        `json:"date"`
	Reference string        `json:"reference"`
	Notes     string        `json:"notes"`
	Overhead  *tax.Dec      `json:"overhead"`
	Lines     []lineInput   `json:"lines"`
	Outputs   []outputInput `json:"outputs"`
}

type outputInput struct {
	ItemID string  `json:"itemId"`
	Qty    tax.Dec `json:"qty"`
	Rate   tax.Dec `json:"rate"`
	Note   string  `json:"note"`
}

type parsedOutput struct {
	item      uuid.UUID
	qty, rate int64 // thousandths, paise per unit
	note      string
}

type parsedOrder struct {
	branch, item     uuid.UUID
	bom              *uuid.UUID
	qty, overhead    int64
	overheadGiven    bool
	date             time.Time
	reference, notes string
	lines            []parsedLine
	outputs          []parsedOutput
}

// parseOutputs reads the by-products and scrap: an item, a quantity and a rate each, no item
// twice. The field names in errors are outputs.N.itemId, outputs.N.qty and outputs.N.rate.
func parseOutputs(in []outputInput, bad map[string]string) []parsedOutput {
	if len(in) > 20 {
		bad["outputs"] = "Use at most 20 by-products."
		return nil
	}
	seen := map[uuid.UUID]bool{}
	out := make([]parsedOutput, 0, len(in))
	for i, l := range in {
		f := fmt.Sprintf("outputs.%d.", i)
		var p parsedOutput
		id, err := uuid.Parse(l.ItemID)
		if err != nil {
			bad[f+"itemId"] = "Choose an item."
		} else if seen[id] {
			bad[f+"itemId"] = "This item is already listed."
		}
		seen[id] = true
		p.item = id
		p.qty = qty(l.Qty, f+"qty", bad)
		p.rate = money(l.Rate, f+"rate", bad)
		p.note = strings.TrimSpace(l.Note)
		if httpx.CharCount(p.note) > 200 {
			bad[f+"note"] = "Use at most 200 characters."
		}
		out = append(out, p)
	}
	return out
}

func parseOrder(in orderInput) (parsedOrder, map[string]string) {
	bad := map[string]string{}
	var p parsedOrder
	var err error
	if p.branch, err = uuid.Parse(in.BranchID); err != nil {
		bad["branchId"] = "Choose the branch that makes it."
	}
	if strings.TrimSpace(in.BOMID) != "" {
		id, err := uuid.Parse(in.BOMID)
		if err != nil {
			bad["bomId"] = "Choose a bill of materials."
		}
		p.bom = &id
	} else if p.item, err = uuid.Parse(in.ItemID); err != nil {
		bad["bomId"] = "Choose a bill of materials, or the item to make."
	}
	p.qty = qty(in.Qty, "qty", bad)
	if p.date, err = time.Parse(tax.DateLayout, strings.TrimSpace(in.Date)); err != nil {
		bad["date"] = "Enter the production date."
	} else if p.date.After(tax.Today()) {
		bad["date"] = "The production date cannot be in the future."
	} else if tax.BeforeBooksStart(p.date) {
		bad["date"] = "Use a date on or after 1 January 2008."
	}
	p.reference, p.notes = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Notes)
	if httpx.CharCount(p.reference) > 60 {
		bad["reference"] = "Use at most 60 characters."
	}
	if httpx.CharCount(p.notes) > 1000 {
		bad["notes"] = "Use at most 1000 characters."
	}
	if in.Overhead != nil && strings.TrimSpace(string(*in.Overhead)) != "" {
		p.overhead, p.overheadGiven = money(*in.Overhead, "overhead", bad), true
	}
	if len(in.Lines) > 0 || p.bom == nil {
		p.lines = parseLines(in.Lines, bad)
	}
	p.outputs = parseOutputs(in.Outputs, bad)
	return p, bad
}

// resolve fills what the order takes from its BOM (the item, and the components and overhead when
// the form sent none, scaled to the quantity), then checks the items and the branch.
func (h *Handler) resolve(q *req, tx pgx.Tx, p *parsedOrder) error {
	if p.bom != nil {
		var output, overhead int64
		var active bool
		err := tx.QueryRow(q.ctx, `SELECT item_id, (output_qty * 1000)::bigint, (overhead * 100)::bigint, is_active FROM boms WHERE id = $1 AND deleted_at IS NULL`, *p.bom).
			Scan(&p.item, &output, &overhead, &active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return invalid(map[string]string{"bomId": "Choose an active bill of materials."})
		}
		if err != nil {
			return err
		}
		if !p.overheadGiven {
			p.overhead = tax.MulDiv(overhead, p.qty, 1, output)
		}
		if len(p.lines) == 0 {
			rows, err := tx.Query(q.ctx, `SELECT item_id, (qty * 1000)::bigint, note FROM bom_lines WHERE bom_id = $1 ORDER BY line_no`, *p.bom)
			if err != nil {
				return err
			}
			lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (parsedLine, error) {
				var l parsedLine
				err := row.Scan(&l.item, &l.qty, &l.note)
				return l, err
			})
			if err != nil {
				return err
			}
			for i := range lines {
				lines[i].qty = max(tax.MulDiv(lines[i].qty, p.qty, 1, output), 1)
			}
			p.lines = lines
		}
	}
	bad := map[string]string{}
	used := map[uuid.UUID]bool{}
	for i, l := range p.lines {
		used[l.item] = true
		if l.item == p.item {
			bad[fmt.Sprintf("lines.%d.itemId", i)] = "A component cannot be the item being made."
		}
	}
	for i, o := range p.outputs {
		switch {
		case o.item == p.item:
			bad[fmt.Sprintf("outputs.%d.itemId", i)] = "The item being made cannot also be a by-product."
		case used[o.item]:
			bad[fmt.Sprintf("outputs.%d.itemId", i)] = "A component cannot also be a by-product."
		}
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	if err := checkGoods(q, tx, p.item, p.lines, "bomId"); err != nil {
		return err
	}
	if err := checkOutputs(q, tx, p.outputs); err != nil {
		return err
	}
	var active bool
	var branchName string
	err := tx.QueryRow(q.ctx, `SELECT is_active, name FROM branches WHERE id = $1 AND company_id = $2`, p.branch, q.company).Scan(&active, &branchName)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return invalid(map[string]string{"branchId": "Choose an open branch of this company."})
	}
	if err != nil {
		return err
	}
	return opscope.CheckReady(q.ctx, tx, q.company, p.branch, branchName)
}

// checkOutputs makes sure every by-product is an active goods item of the company.
func checkOutputs(q *req, tx pgx.Tx, outputs []parsedOutput) error {
	if len(outputs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(outputs))
	for _, o := range outputs {
		ids = append(ids, o.item)
	}
	rows, err := tx.Query(q.ctx, `SELECT id FROM items WHERE id = ANY($1) AND kind = 'goods' AND is_active`, ids)
	if err != nil {
		return err
	}
	okIDs, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	ok := map[uuid.UUID]bool{}
	for _, id := range okIDs {
		ok[id] = true
	}
	bad := map[string]string{}
	for i, o := range outputs {
		if !ok[o.item] {
			bad[fmt.Sprintf("outputs.%d.itemId", i)] = "Choose an active goods item."
		}
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	return nil
}

func writeOrderOutputs(q *req, tx pgx.Tx, id uuid.UUID, outputs []parsedOutput) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM production_order_outputs WHERE order_id = $1`, id); err != nil {
		return err
	}
	b := &pgx.Batch{}
	for i, o := range outputs {
		b.Queue(`INSERT INTO production_order_outputs (order_id, line_no, company_id, item_id, qty, rate, note)
			VALUES ($1, $2, $3, $4, $5::bigint / 1000.0, $6::bigint / 100.0, $7)`, id, i+1, q.company, o.item, o.qty, o.rate, o.note)
	}
	return tx.SendBatch(q.ctx, b).Close()
}

func writeOrderLines(q *req, tx pgx.Tx, id uuid.UUID, lines []parsedLine) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM production_order_lines WHERE order_id = $1`, id); err != nil {
		return err
	}
	b := &pgx.Batch{}
	for i, l := range lines {
		b.Queue(`INSERT INTO production_order_lines (order_id, line_no, company_id, item_id, qty, note) VALUES ($1, $2, $3, $4, $5::bigint / 1000.0, $6)`,
			id, i+1, q.company, l.item, l.qty, l.note)
	}
	return tx.SendBatch(q.ctx, b).Close()
}

func (p parsedOrder) details() map[string]any {
	d := map[string]any{"qty": qtyText(p.qty), "date": p.date.Format(tax.DateLayout), "components": len(p.lines), "overhead": tax.Money(p.overhead)}
	if len(p.outputs) > 0 {
		d["byproducts"] = len(p.outputs)
	}
	return d
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in orderInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, bad := parseOrder(in)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	if !q.allowedAt(resOrder, authz.Create, p.branch) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You may not make production orders at this branch.")
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This production order needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	status := http.StatusCreated
	var replay string
	err = h.tx(q, resOrder, authz.Create, func(tx pgx.Tx) error {
		if key != nil {
			held, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
			if err != nil {
				return err
			}
			if held {
				replay, err = idem.Load(q.ctx, tx, q.company, *key)
				if err != nil {
					return err
				}
				if replay == "" {
					return errors.New("the earlier production order left no answer")
				}
				status = http.StatusOK
				return errReplay
			}
		}
		if !q.seesCost() {
			p.overheadGiven = false
		}
		if err := h.resolve(q, tx, &p); err != nil {
			return err
		}
		if err := keepOrderCosts(q, tx, nil, &p); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO production_orders (id, company_id, branch_id, bom_id, item_id, qty, order_date, reference, notes, overhead, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::bigint / 1000.0, $7, $8, $9, $10::bigint / 100.0, $11)`,
			id, q.company, p.branch, p.bom, p.item, p.qty, p.date, p.reference, p.notes, p.overhead, q.p.UserID); err != nil {
			return err
		}
		if err := writeOrderLines(q, tx, id, p.lines); err != nil {
			return err
		}
		if err := writeOrderOutputs(q, tx, id, p.outputs); err != nil {
			return err
		}
		q.audit(tx, "manufacturing.production_order_created", "production_order", id.String(), p.details())
		if key != nil {
			return idem.Save(q.ctx, tx, q.company, *key, id.String())
		}
		return nil
	})
	if errors.Is(err, errReplay) {
		httpx.JSON(w, status, map[string]any{"id": replay})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id})
}

var errReplay = errors.New("repeated request")

type lockedOrder struct {
	branch uuid.UUID
	status string
	number *string
	date   time.Time
}

func lockOrder(q *req, tx pgx.Tx, id uuid.UUID, version int) (lockedOrder, error) {
	var x lockedOrder
	var v int
	err := tx.QueryRow(q.ctx, `SELECT branch_id, status, order_no, order_date, version FROM production_orders WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).
		Scan(&x.branch, &x.status, &x.number, &x.date, &v)
	if err != nil {
		return x, err
	}
	if version != 0 && version != v {
		return x, conflict("stale", "Someone else changed this production order. Reload it and try again.")
	}
	return x, nil
}

func (h *Handler) updateOrder(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "orderID")
	if !ok {
		return
	}
	var in orderInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, bad := parseOrder(in)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	err := h.tx(q, resOrder, authz.Edit, func(tx pgx.Tx) error {
		x, err := lockOrder(q, tx, id, in.Version)
		if err != nil {
			return err
		}
		if x.status != "draft" {
			return conflict("not_draft", "Only a draft production order can be changed.")
		}
		if !q.allowedAt(resOrder, authz.Edit, x.branch) || !q.allowedAt(resOrder, authz.Edit, p.branch) {
			return forbidden("You may not change production orders at this branch.")
		}
		if err := h.resolve(q, tx, &p); err != nil {
			return err
		}
		if err := keepOrderCosts(q, tx, &id, &p); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE production_orders SET branch_id = $2, bom_id = $3, item_id = $4, qty = $5::bigint / 1000.0, order_date = $6,
			reference = $7, notes = $8, overhead = $9::bigint / 100.0, updated_by = $10, updated_at = now(), version = version + 1 WHERE id = $1`,
			id, p.branch, p.bom, p.item, p.qty, p.date, p.reference, p.notes, p.overhead, q.p.UserID); err != nil {
			return err
		}
		if err := writeOrderLines(q, tx, id, p.lines); err != nil {
			return err
		}
		if err := writeOrderOutputs(q, tx, id, p.outputs); err != nil {
			return err
		}
		q.audit(tx, "manufacturing.production_order_updated", "production_order", id.String(), p.details())
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *Handler) deleteOrder(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "orderID")
	if !ok {
		return
	}
	err := h.tx(q, resOrder, authz.Delete, func(tx pgx.Tx) error {
		x, err := lockOrder(q, tx, id, 0)
		if err != nil {
			return err
		}
		if x.status != "draft" {
			return conflict("not_draft", "Only a draft can be deleted. Cancel a completed production order instead.")
		}
		if !q.allowedAt(resOrder, authz.Delete, x.branch) {
			return forbidden("You may not delete production orders at this branch.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE production_orders SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "manufacturing.production_order_deleted", "production_order", id.String(), nil)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type actionInput struct {
	Version               int    `json:"version"`
	Reason                string `json:"reason"`
	OverrideNegativeStock bool   `json:"overrideNegativeStock"`
}

// shortage lists what the branch lacks: each item with what it has and what is needed.
func shortage(q *req, tx pgx.Tx, branch uuid.UUID, need map[uuid.UUID]int64) ([]string, error) {
	ids := make([]uuid.UUID, 0, len(need))
	for id := range need {
		ids = append(ids, id)
	}
	// Lock the items so two completions at once cannot both use the same stock.
	if _, err := tx.Exec(q.ctx, `SELECT 1 FROM items WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids); err != nil {
		return nil, err
	}
	have, err := stock.OnHand(q.ctx, tx, branch, ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(q.ctx, `SELECT id, name, unit FROM items WHERE id = ANY($1) ORDER BY name`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var short []string
	for rows.Next() {
		var id uuid.UUID
		var name, unit string
		if err := rows.Scan(&id, &name, &unit); err != nil {
			return nil, err
		}
		if have[id] < need[id] {
			short = append(short, fmt.Sprintf("%s has %s %s, %s needed", name, qtyText(have[id]), unit, qtyText(need[id])))
		}
	}
	return short, rows.Err()
}

func (h *Handler) completeOrder(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "orderID")
	if !ok {
		return
	}
	var in actionInput
	if r.ContentLength > 0 && !httpx.Decode(w, r, &in) {
		return
	}
	var number, total string
	err := h.tx(q, resOrder, authz.Approve, func(tx pgx.Tx) error {
		x, err := lockOrder(q, tx, id, in.Version)
		if err != nil {
			return err
		}
		if x.status != "draft" {
			return conflict("not_draft", "This production order is already "+x.status+".")
		}
		msg, err := category.Hold(q.ctx, tx, q.company, &x.branch, category.Inventory)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("category_held", msg)
		}
		if !q.allowedAt(resOrder, authz.Approve, x.branch) {
			return forbidden("You may not complete production orders at this branch.")
		}
		var completeName string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1`, x.branch).Scan(&completeName); err != nil {
			return err
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, x.branch, completeName); err != nil {
			return err
		}
		if x.date.After(tax.Today()) {
			return conflict("future_date", "The production date is in the future. Change it to today or earlier first.")
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, x.date); err != nil {
			return err
		}
		var inactive []string
		inactiveRows, err := tx.Query(q.ctx, `
			SELECT DISTINCT i.name FROM items i
			 WHERE NOT i.is_active AND i.id IN (
				SELECT item_id FROM production_orders WHERE id = $1
				UNION SELECT item_id FROM production_order_lines WHERE order_id = $1
				UNION SELECT item_id FROM production_order_outputs WHERE order_id = $1)
			 ORDER BY 1`, id)
		if err != nil {
			return err
		}
		if inactive, err = pgx.CollectRows(inactiveRows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(inactive) > 0 {
			return conflict("item_inactive", strings.Join(inactive, ", ")+" is marked inactive. Make the item active again before completing.")
		}
		rows, err := tx.Query(q.ctx, `SELECT item_id, (sum(qty) * 1000)::bigint FROM production_order_lines WHERE order_id = $1 GROUP BY item_id`, id)
		if err != nil {
			return err
		}
		need := map[uuid.UUID]int64{}
		for rows.Next() {
			var item uuid.UUID
			var n int64
			if err := rows.Scan(&item, &n); err != nil {
				rows.Close()
				return err
			}
			need[item] = n
		}
		rows.Close()
		if len(need) == 0 {
			return conflict("no_components", "Add the components used before completing the order.")
		}
		var branchName, branchCode string
		var startMonth int
		if err := tx.QueryRow(q.ctx, `SELECT b.name, b.code, c.fiscal_year_start FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`,
			x.branch).Scan(&branchName, &branchCode, &startMonth); err != nil {
			return err
		}
		overrode, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: x.branch, BranchName: branchName, On: x.date,
			Hard: true, Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, x.branch),
		}, need)
		if err != nil {
			return issueErr(err)
		}
		fy := tax.FiscalYear(x.date, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, x.branch, resOrder, fy); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, x.branch, resOrder, fy).Scan(&n); err != nil {
			return err
		}
		issued, nerr := codes.IssueNumber(branchCode, "PD", fy, n, x.date, fmt.Sprintf("%s/PRD/%s/%04d", branchCode, fy, n))
		if nerr != nil {
			return conflict("number_refused", nerr.Error())
		}
		number = issued
		if _, err := tx.Exec(q.ctx, `UPDATE production_orders SET status = 'completed', order_no = $2, completed_by = $3, completed_at = now(),
			version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		if err := stock.Production(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		var left int64
		if err := tx.QueryRow(q.ctx, `SELECT total_cost::text, (total_cost * 100)::bigint FROM production_orders WHERE id = $1`, id).
			Scan(&total, &left); err != nil {
			return err
		}
		if left <= 0 {
			return conflict("byproducts_too_high", "The by-products are valued at "+
				"as much as the components and overhead together, which would leave the finished goods with no cost. Lower their rates first.")
		}
		if err := ledger.Production(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		details := map[string]any{"number": number, "cost": total}
		if overrode {
			details["negativeStockOverride"] = true
		}
		q.audit(tx, "manufacturing.production_order_completed", "production_order", id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	out := map[string]any{"id": id, "number": number}
	if q.seesCost() {
		out["totalCost"] = total
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) cancelOrder(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "orderID")
	if !ok {
		return
	}
	var in actionInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || httpx.CharCount(in.Reason) > 300 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"reason": "Say why the production order is cancelled."})
		return
	}
	err := h.tx(q, resOrder, authz.Delete, func(tx pgx.Tx) error {
		x, err := lockOrder(q, tx, id, in.Version)
		if err != nil {
			return err
		}
		if x.status != "completed" {
			return conflict("not_completed", "Only a completed production order can be cancelled. Delete a draft instead.")
		}
		if !q.allowedAt(resOrder, authz.Delete, x.branch) {
			return forbidden("You may not cancel production orders at this branch.")
		}
		var cancelName string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1`, x.branch).Scan(&cancelName); err != nil {
			return err
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, x.branch, cancelName); err != nil {
			return err
		}
		// The finished goods go back out, so they must still be at the branch.
		var item uuid.UUID
		var made int64
		var branchName string
		if err := tx.QueryRow(q.ctx, `SELECT o.item_id, (o.qty * 1000)::bigint, b.name FROM production_orders o JOIN branches b ON b.id = o.branch_id
			WHERE o.id = $1`, id).Scan(&item, &made, &branchName); err != nil {
			return err
		}
		back := map[uuid.UUID]int64{item: made}
		rows, err := tx.Query(q.ctx, `SELECT item_id, (qty * 1000)::bigint FROM production_order_outputs WHERE order_id = $1`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it uuid.UUID
			var n int64
			if err := rows.Scan(&it, &n); err != nil {
				rows.Close()
				return err
			}
			back[it] += n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		short, err := shortage(q, tx, x.branch, back)
		if err != nil {
			return err
		}
		if len(short) > 0 {
			return conflict("short_stock", fmt.Sprintf("The finished goods or by-products are no longer all at %s (%s), so the order cannot be cancelled. "+
				"Adjust the stock first, or leave the order as it is.", branchName, strings.Join(short, "; ")))
		}
		if err := ledger.Reverse(q.ctx, tx, ledger.SourceProduction, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := stock.Production(q.ctx, tx, id, q.p.UserID, true); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE production_orders SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), cancel_reason = $3,
			version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		number := ""
		if x.number != nil {
			number = *x.number
		}
		q.audit(tx, "manufacturing.production_order_cancelled", "production_order", id.String(), map[string]any{"number": number, "reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
}

func (h *Handler) printOrder(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "orderID")
	if !ok {
		return
	}
	var count int
	err := h.tx(q, resOrder, authz.Print, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `UPDATE production_orders SET print_count = print_count + 1 WHERE id = $1 RETURNING print_count, branch_id`, id).
			Scan(&count, &branch); err != nil {
			return err
		}
		if !q.allowedAt(resOrder, authz.Print, branch) {
			return forbidden("You may not print production orders at this branch.")
		}
		q.audit(tx, "manufacturing.production_order_printed", "production_order", id.String(), map[string]any{"copy": count})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"printCount": count})
}
