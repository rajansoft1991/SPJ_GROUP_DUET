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
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/tax"
)

// A bill of materials lists what goes into one batch of a finished item. Production orders copy its
// components, scaled to the quantity made, so changing a BOM never changes an order already made.

type itemRef struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Unit string    `json:"unit"`
	Rate string    `json:"rate"` // average cost across the company's branches, else the purchase price
}

// itemRate is the SQL for an item's cost per unit now: the average of what the company holds,
// else the last average, else the purchase price. It needs the item as i.
const itemRate = `COALESCE((SELECT CASE WHEN sum(c.qty) > 0 THEN round(sum(c.value) / sum(c.qty), 2) END
	FROM stock_costs c WHERE c.item_id = i.id), NULLIF((SELECT max(c.last_rate) FROM stock_costs c WHERE c.item_id = i.id), 0),
	i.purchase_price)::text`

type bomRow struct {
	ID         uuid.UUID  `json:"id"`
	Code       string     `json:"code"`
	Name       string     `json:"name"`
	Item       itemRef    `json:"item"`
	OutputQty  string     `json:"outputQty"`
	Overhead   string     `json:"overhead"`
	Notes      string     `json:"notes"`
	IsActive   bool       `json:"isActive"`
	Components int        `json:"components"`
	Orders     int        `json:"orders"`
	CreatedBy  string     `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedBy  *string    `json:"updatedBy"`
	UpdatedAt  *time.Time `json:"updatedAt"`
}

const bomCols = `b.id, b.code, b.name, i.id, i.code, i.name, i.unit, ` + itemRate + `, trim_scale(b.output_qty)::text, b.overhead::text,
	b.notes, b.is_active, (SELECT count(*) FROM bom_lines l WHERE l.bom_id = b.id)::int,
	(SELECT count(*) FROM production_orders o WHERE o.bom_id = b.id AND o.deleted_at IS NULL)::int, cu.full_name, b.created_at, uu.full_name, b.updated_at`

// A deleted BOM is in the Recycle Bin only; the join leaves it out of every read.
const bomFrom = ` FROM boms b JOIN items i ON i.id = b.item_id AND b.deleted_at IS NULL JOIN users cu ON cu.id = b.created_by LEFT JOIN users uu ON uu.id = b.updated_by`

func scanBOM(row pgx.CollectableRow) (bomRow, error) {
	var x bomRow
	err := row.Scan(&x.ID, &x.Code, &x.Name, &x.Item.ID, &x.Item.Code, &x.Item.Name, &x.Item.Unit, &x.Item.Rate, &x.OutputQty,
		&x.Overhead, &x.Notes, &x.IsActive, &x.Components, &x.Orders, &x.CreatedBy, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt)
	return x, err
}

type bomLine struct {
	LineNo int     `json:"lineNo"`
	Item   itemRef `json:"item"`
	Qty    string  `json:"qty"`
	Note   string  `json:"note"`
}

func (q *req) bomCan() map[string]bool {
	return map[string]bool{
		"create": anywhere(q.scope, resBOM, authz.Create),
		"edit":   anywhere(q.scope, resBOM, authz.Edit),
		"delete": anywhere(q.scope, resBOM, authz.Delete),
	}
}

func (h *Handler) listBOMs(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	search := strings.TrimSpace(v.Get("q"))
	status := v.Get("status") // active (default) | inactive | all
	from, to := httpx.ListDates(r)
	page, _ := strconv.Atoi(v.Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 50)
	var list []bomRow
	var total int
	err := h.companyTx(q, resBOM, authz.View, func(tx pgx.Tx) error {
		where := bomFrom + `
			WHERE ($1 = '' OR b.code ILIKE '%' || $1 || '%' OR b.name ILIKE '%' || $1 || '%' OR i.name ILIKE '%' || $1 || '%' OR i.code ILIKE '%' || $1 || '%')
			  AND ($2 = 'all' OR ($2 = 'inactive') = NOT b.is_active)
			  AND ($3 = '' OR (b.created_at AT TIME ZONE 'Asia/Kolkata')::date >= $3::date)
			  AND ($4 = '' OR (b.created_at AT TIME ZONE 'Asia/Kolkata')::date <= $4::date)`
		if err := tx.QueryRow(q.ctx, `SELECT count(*)`+where, search, status, from, to).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT `+bomCols+where+` ORDER BY b.code LIMIT $5 OFFSET $6`,
			search, status, from, to, size, (page-1)*size)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanBOM)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []bomRow{}
	}
	if !q.seesCost() {
		for i := range list {
			hideBOM(&list[i])
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"boms": list, "total": total, "page": page, "pageSize": size, "can": q.bomCan()})
}

func loadBOMLines(q *req, tx pgx.Tx, id uuid.UUID) ([]bomLine, error) {
	rows, err := tx.Query(q.ctx, `SELECT l.line_no, i.id, i.code, i.name, i.unit, `+itemRate+`, trim_scale(l.qty)::text, l.note
		FROM bom_lines l JOIN items i ON i.id = l.item_id WHERE l.bom_id = $1 ORDER BY l.line_no`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (bomLine, error) {
		var l bomLine
		err := row.Scan(&l.LineNo, &l.Item.ID, &l.Item.Code, &l.Item.Name, &l.Item.Unit, &l.Item.Rate, &l.Qty, &l.Note)
		return l, err
	})
}

func (h *Handler) getBOM(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "bomID")
	if !ok {
		return
	}
	var x bomRow
	var lines []bomLine
	err := h.companyTx(q, resBOM, authz.Read, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT `+bomCols+bomFrom+` WHERE b.id = $1`, id)
		if err != nil {
			return err
		}
		if x, err = pgx.CollectExactlyOneRow(rows, scanBOM); err != nil {
			return err
		}
		lines, err = loadBOMLines(q, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if !q.seesCost() {
		hideBOM(&x)
		for i := range lines {
			hideBOMLine(&lines[i])
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bom": x, "lines": lines, "can": q.bomCan()})
}

// lookupBOMItems finds active goods for a BOM: the finished item or a component.
func (h *Handler) lookupBOMItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var items []itemRef
	err := h.companyTx(q, resBOM, anyOf(q, resBOM, authz.Create, authz.Edit), func(tx pgx.Tx) error {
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

func findGoods(q *req, tx pgx.Tx, search string) ([]itemRef, error) {
	search = strings.TrimSpace(search)
	rows, err := tx.Query(q.ctx, `SELECT i.id, i.code, i.name, i.unit, `+itemRate+` FROM items i
		WHERE i.is_active AND i.kind = 'goods' AND ($1 = '' OR i.code ILIKE '%' || $1 || '%' OR i.name ILIKE '%' || $1 || '%')
		ORDER BY (i.code ILIKE $1 || '%') DESC, i.name LIMIT 20`, search)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[itemRef])
	if out == nil {
		out = []itemRef{}
	}
	return out, err
}

// anyOf picks the first of the actions the caller holds somewhere.
func anyOf(q *req, resource string, actions ...authz.Action) authz.Action {
	for _, a := range actions {
		if anywhere(q.scope, resource, a) {
			return a
		}
	}
	return actions[0]
}

type lineInput struct {
	ItemID string  `json:"itemId"`
	Qty    tax.Dec `json:"qty"`
	Note   string  `json:"note"`
}

type bomInput struct {
	Code      string      `json:"code"`
	Name      string      `json:"name"`
	ItemID    string      `json:"itemId"`
	OutputQty tax.Dec     `json:"outputQty"`
	Overhead  tax.Dec     `json:"overhead"`
	Notes     string      `json:"notes"`
	IsActive  *bool       `json:"isActive"`
	Lines     []lineInput `json:"lines"`
}

type parsedLine struct {
	item uuid.UUID
	qty  int64
	note string
}

type parsedBOM struct {
	code, name, notes string
	item              uuid.UUID
	output, overhead  int64
	active            bool
	lines             []parsedLine
}

// parseLines reads component lines: an item and a quantity each, no item twice. The field names
// in errors are lines.N.itemId and lines.N.qty.
func parseLines(in []lineInput, bad map[string]string) []parsedLine {
	if len(in) == 0 {
		bad["lines"] = "Add at least one component."
		return nil
	}
	if len(in) > 100 {
		bad["lines"] = "Use at most 100 components."
		return nil
	}
	seen := map[uuid.UUID]bool{}
	out := make([]parsedLine, 0, len(in))
	for i, l := range in {
		f := fmt.Sprintf("lines.%d.", i)
		var p parsedLine
		id, err := uuid.Parse(l.ItemID)
		if err != nil {
			bad[f+"itemId"] = "Choose an item."
		} else if seen[id] {
			bad[f+"itemId"] = "This item is already listed."
		}
		seen[id] = true
		p.item = id
		p.qty = qty(l.Qty, f+"qty", bad)
		p.note = strings.TrimSpace(l.Note)
		if httpx.CharCount(p.note) > 200 {
			bad[f+"note"] = "Use at most 200 characters."
		}
		out = append(out, p)
	}
	return out
}

func parseBOM(in bomInput) (parsedBOM, map[string]string) {
	bad := map[string]string{}
	p := parsedBOM{code: strings.ToUpper(strings.TrimSpace(in.Code)), name: strings.TrimSpace(in.Name), notes: strings.TrimSpace(in.Notes), active: true}
	if in.IsActive != nil {
		p.active = *in.IsActive
	}
	if len(p.code) > 30 {
		bad["code"] = "Use at most 30 characters."
	}
	if p.name == "" || httpx.CharCount(p.name) > 120 {
		bad["name"] = "Give the BOM a name, up to 120 characters."
	}
	id, err := uuid.Parse(in.ItemID)
	if err != nil {
		bad["itemId"] = "Choose the item this BOM makes."
	}
	p.item = id
	p.output = qty(in.OutputQty, "outputQty", bad)
	p.overhead = money(in.Overhead, "overhead", bad)
	if httpx.CharCount(p.notes) > 1000 {
		bad["notes"] = "Use at most 1000 characters."
	}
	p.lines = parseLines(in.Lines, bad)
	for i, l := range p.lines {
		if l.item == p.item && p.item != uuid.Nil {
			bad[fmt.Sprintf("lines.%d.itemId", i)] = "A component cannot be the item being made."
		}
	}
	return p, bad
}

// checkGoods makes sure every item is an active goods item of the company.
func checkGoods(q *req, tx pgx.Tx, finished uuid.UUID, lines []parsedLine, finishedField string) error {
	ids := []uuid.UUID{finished}
	for _, l := range lines {
		ids = append(ids, l.item)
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
	if !ok[finished] {
		bad[finishedField] = "Choose an active goods item."
	}
	for i, l := range lines {
		if !ok[l.item] {
			bad[fmt.Sprintf("lines.%d.itemId", i)] = "Choose an active goods item."
		}
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	return nil
}

func bomUnchanged(q *req, tx pgx.Tx, id uuid.UUID, p parsedBOM) (bool, error) {
	var name, notes string
	var item uuid.UUID
	var output, overhead string
	var active bool
	if err := tx.QueryRow(q.ctx, `SELECT name, item_id, trim_scale(output_qty)::text, overhead::text, notes, is_active FROM boms WHERE id = $1`, id).
		Scan(&name, &item, &output, &overhead, &notes, &active); err != nil {
		return false, err
	}
	if name != p.name || item != p.item || notes != p.notes || active != p.active {
		return false, nil
	}
	outQty, err := tax.ParseFixed(output, tax.ScaleQty)
	if err != nil {
		return false, err
	}
	over, err := tax.ParseFixed(overhead, tax.ScaleMoney)
	if err != nil {
		return false, err
	}
	if outQty != p.output || over != p.overhead {
		return false, nil
	}
	rows, err := tx.Query(q.ctx, `SELECT item_id, trim_scale(qty)::text, note FROM bom_lines WHERE bom_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var lineItem uuid.UUID
		var qty, note string
		if err := rows.Scan(&lineItem, &qty, &note); err != nil {
			return false, err
		}
		lineQty, err := tax.ParseFixed(qty, tax.ScaleQty)
		if err != nil {
			return false, err
		}
		if i >= len(p.lines) || p.lines[i].item != lineItem || lineQty != p.lines[i].qty || note != p.lines[i].note {
			return false, nil
		}
		i++
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return i == len(p.lines), nil
}

func writeBOMLines(q *req, tx pgx.Tx, id uuid.UUID, lines []parsedLine) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM bom_lines WHERE bom_id = $1`, id); err != nil {
		return err
	}
	b := &pgx.Batch{}
	for i, l := range lines {
		b.Queue(`INSERT INTO bom_lines (bom_id, line_no, company_id, item_id, qty, note) VALUES ($1, $2, $3, $4, $5::bigint / 1000.0, $6)`,
			id, i+1, q.company, l.item, l.qty, l.note)
	}
	return tx.SendBatch(q.ctx, b).Close()
}

func duplicateBOM(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return invalid(map[string]string{"code": "Another BOM has this code."})
	}
	return err
}

func nextBOMCode(q *req, tx pgx.Tx) (string, error) {
	var n int64
	err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(substring(code FROM '^BOM([0-9]{1,9})$')::bigint), 0) FROM boms`).Scan(&n)
	return fmt.Sprintf("BOM%03d", n+1), err
}

func (p parsedBOM) details() map[string]any {
	return map[string]any{"code": p.code, "name": p.name, "components": len(p.lines), "outputQty": qtyText(p.output),
		"overhead": tax.Money(p.overhead), "active": p.active}
}

func (h *Handler) createBOM(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in bomInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, bad := parseBOM(in)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This bill of materials needs a safe request identity. Reload the page and try again.",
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
	err = h.companyTx(q, resBOM, authz.Create, func(tx pgx.Tx) error {
		held, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
		if err != nil {
			return err
		}
		if held {
			replay, err := idem.Load(q.ctx, tx, q.company, *key)
			if err != nil {
				return err
			}
			if replay == "" {
				return errors.New("the earlier bill of materials left no answer")
			}
			parsed, err := uuid.Parse(replay)
			if err != nil {
				return err
			}
			id = parsed
			if err := tx.QueryRow(q.ctx, `SELECT code FROM boms WHERE id = $1`, id).Scan(&p.code); err != nil {
				return err
			}
			status = http.StatusOK
			return errReplay
		}
		if !q.seesCost() {
			p.overhead = 0
		}
		if err := checkGoods(q, tx, p.item, p.lines, "itemId"); err != nil {
			return err
		}
		if p.code == "" {
			var err error
			if p.code, err = nextBOMCode(q, tx); err != nil {
				return err
			}
		}
		_, err = tx.Exec(q.ctx, `INSERT INTO boms (id, company_id, code, name, item_id, output_qty, overhead, notes, is_active, created_by)
			VALUES ($1, $2, $3, $4, $5, $6::bigint / 1000.0, $7::bigint / 100.0, $8, $9, $10)`,
			id, q.company, p.code, p.name, p.item, p.output, p.overhead, p.notes, p.active, q.p.UserID)
		if err != nil {
			return duplicateBOM(err)
		}
		if err := writeBOMLines(q, tx, id, p.lines); err != nil {
			return err
		}
		q.audit(tx, "manufacturing.bom_created", "bom", id.String(), p.details())
		return idem.Save(q.ctx, tx, q.company, *key, id.String())
	})
	if errors.Is(err, errReplay) {
		httpx.JSON(w, status, map[string]any{"id": id, "code": p.code})
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "code": p.code})
}

func (h *Handler) updateBOM(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "bomID")
	if !ok {
		return
	}
	// The code field is read as sent: left out, null or a string (CR1-2).
	var sent struct {
		bomInput
		Code codes.Sent `json:"code"`
	}
	if !httpx.Decode(w, r, &sent) {
		return
	}
	in := sent.bomInput
	in.Code = sent.Code.Value
	p, bad := parseBOM(in)
	delete(bad, "code") // a code is never re-checked on edit; it is locked
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	err := h.companyTx(q, resBOM, authz.Edit, func(tx pgx.Tx) error {
		var stored string
		if err := tx.QueryRow(q.ctx, `SELECT code FROM boms WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&stored); err != nil {
			return err
		}
		// A code is locked once created (CODE-LOCK-01): the edit may only repeat it.
		if !sent.Code.Keeps(stored) {
			return invalid(map[string]string{"code": codes.MsgLocked})
		}
		p.code = stored
		if err := keepBOMOverhead(q, tx, id, &p); err != nil {
			return err
		}
		if err := checkGoods(q, tx, p.item, p.lines, "itemId"); err != nil {
			return err
		}
		same, err := bomUnchanged(q, tx, id, p)
		if err != nil {
			return err
		}
		if same {
			return nil
		}
		_, err = tx.Exec(q.ctx, `UPDATE boms SET code = $2, name = $3, item_id = $4, output_qty = $5::bigint / 1000.0, overhead = $6::bigint / 100.0,
			notes = $7, is_active = $8, updated_by = $9, updated_at = now() WHERE id = $1`,
			id, p.code, p.name, p.item, p.output, p.overhead, p.notes, p.active, q.p.UserID)
		if err != nil {
			return duplicateBOM(err)
		}
		if err := writeBOMLines(q, tx, id, p.lines); err != nil {
			return err
		}
		q.audit(tx, "manufacturing.bom_updated", "bom", id.String(), p.details())
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *Handler) deleteBOM(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "bomID")
	if !ok {
		return
	}
	err := h.companyTx(q, resBOM, authz.Delete, func(tx pgx.Tx) error {
		var code string
		var used bool
		if err := tx.QueryRow(q.ctx, `SELECT code, EXISTS (SELECT 1 FROM production_orders o WHERE o.bom_id = b.id AND o.deleted_at IS NULL) FROM boms b WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).
			Scan(&code, &used); err != nil {
			return err
		}
		if used {
			return conflict("bom_used", "Production orders were made from this BOM, so it cannot be deleted. Mark it inactive instead.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE boms SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "manufacturing.bom_deleted", "bom", id.String(), map[string]any{"code": code})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
