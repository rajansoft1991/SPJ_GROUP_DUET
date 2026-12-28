package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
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
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Stock on hand is the sum of the ledger per item and branch, and its value is the sum of the moves'
// values at the company's costing method (weighted average or FIFO), the same figure as Stock in hand in the accounts.

var docTypeLabel = map[string]string{
	stock.DocSales: "Sales invoice", stock.DocPurchase: "Purchase bill",
	stock.DocAdjustment: "Stock adjustment", stock.DocTransfer: "Stock transfer",
	stock.DocCreditNote: "Credit note", stock.DocDebitNote: "Debit note", stock.DocReceipt: "Goods receipt",
	stock.DocProduction: "Production order", stock.DocPOSSale: "Counter sale", stock.DocPOSReturn: "Counter return",
}

// stockCTE builds one row per goods item over the given branches: $1 search, $2 as-of date, $3 branch ids.
// low_at lists the branches where the item is at or below the reorder level that applies there.
var stockCTE = `
	WITH s AS (
	  SELECT item_id, branch_id, sum(qty) AS q, sum(COALESCE(value, 0)) AS val FROM stock_moves
	   WHERE ($2 = '' OR move_date <= $2::date) AND branch_id = ANY($3)
	   GROUP BY item_id, branch_id),
	r AS (
	  SELECT i.id, i.code, i.name, i.unit, i.reorder_level, i.purchase_price, i.is_active,
	         COALESCE(jsonb_object_agg(s.branch_id::text, s.q::text) FILTER (WHERE s.branch_id IS NOT NULL), '{}'::jsonb) AS by_branch,
	         COALESCE(sum(s.q), 0) AS total,
	         COALESCE(sum(s.val), 0) AS cost,
	         COALESCE(bool_or(s.q < 0), false) AS neg
	    FROM items i LEFT JOIN s ON s.item_id = i.id
	   WHERE i.kind = 'goods' AND ($1 = '' OR i.name ILIKE '%' || $1 || '%' OR i.code ILIKE $1 || '%' OR i.hsn_code LIKE $1 || '%')
	   GROUP BY i.id),
	w AS (
	  SELECT r.*, ` + stock.LowBranches("r.id", "r.reorder_level", "$3::uuid[]", "(r.by_branch->>lb.id::text)::numeric") + ` AS low_at
	    FROM r WHERE r.is_active OR r.total <> 0),
	v AS (
	  SELECT w.*, w.cost AS value, CASE WHEN w.total > 0 THEN round(w.cost / w.total, 2) END AS avg_cost,
	         cardinality(w.low_at) > 0 AS low
	    FROM w)`

var stockFilters = map[string]string{"": "true", "instock": "v.total > 0", "low": "v.low", "negative": "v.neg"}

type stockRow struct {
	ID            uuid.UUID         `json:"id"`
	Code          string            `json:"code"`
	Name          string            `json:"name"`
	Unit          string            `json:"unit"`
	ReorderLevel  string            `json:"reorderLevel"`
	PurchasePrice string            `json:"purchasePrice"`
	AverageCost   *string           `json:"averageCost"` // value ÷ quantity; none when nothing is on hand
	ByBranch      map[string]string `json:"byBranch"`
	Total         string            `json:"total"`
	Value         string            `json:"value"`
	Low           bool              `json:"low"`
	LowAt         []string          `json:"lowAt"` // branches where it is at or below the reorder level
	Negative      bool              `json:"negative"`
	// InTransit is what approved transfers are bringing to these branches that has not been received.
	InTransit string `json:"inTransit,omitempty"`
}

// addInTransit fills InTransit: approved transfers to the branches, dated by asOf (today when
// blank), not received by then.
func addInTransit(q *req, tx pgx.Tx, list []stockRow, branches []uuid.UUID, asOf string) error {
	if len(list) == 0 {
		return nil
	}
	items := make([]uuid.UUID, len(list))
	for i, s := range list {
		items[i] = s.ID
	}
	rows, err := tx.Query(q.ctx, `
		SELECT l.item_id, trim_scale(sum(l.qty))::text
		  FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		 WHERE d.kind = 'transfer' AND d.status = 'posted' AND d.needs_receipt AND d.deleted_at IS NULL
		   AND d.to_branch_id = ANY($1) AND l.item_id = ANY($2)
		   AND d.doc_date <= COALESCE(NULLIF($3, '')::date, current_date)
		   AND (d.received_date IS NULL OR d.received_date > COALESCE(NULLIF($3, '')::date, current_date))
		 GROUP BY l.item_id`, branches, items, asOf)
	if err != nil {
		return err
	}
	got := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var qty string
		if err := rows.Scan(&id, &qty); err != nil {
			rows.Close()
			return err
		}
		got[id] = qty
	}
	rows.Close()
	for i := range list {
		list[i].InTransit = got[list[i].ID]
	}
	return rows.Err()
}

type stockQuery struct {
	search, asOf, filter string
}

func readStockQuery(r *http.Request) (stockQuery, map[string]string) {
	v := r.URL.Query()
	f := stockQuery{search: strings.TrimSpace(v.Get("q")), asOf: v.Get("asOf"), filter: v.Get("filter")}
	bad := map[string]string{}
	if _, ok := stockFilters[f.filter]; !ok {
		f.filter = ""
	}
	if f.asOf != "" {
		if _, err := time.Parse(tax.DateLayout, f.asOf); err != nil {
			bad["asOf"] = "Use a date like 2026-03-31."
		} else if f.asOf > tax.Today().Format(tax.DateLayout) {
			bad["asOf"] = "The date cannot be in the future."
		}
	}
	if httpx.CharCount(f.search) > 80 {
		f.search = httpx.ClipChars(f.search, 80)
	}
	return f, bad
}

func (h *Handler) stockRows(q *req, tx pgx.Tx, f stockQuery, ids []uuid.UUID, limit, offset int) ([]stockRow, error) {
	rows, err := tx.Query(q.ctx, stockCTE+`
		SELECT v.id, v.code, v.name, v.unit, v.reorder_level::text, v.purchase_price::text, v.by_branch, v.total::text, v.value::text, v.avg_cost::text, v.low, v.low_at::text[], v.neg
		  FROM v WHERE `+stockFilters[f.filter]+` ORDER BY v.name LIMIT $4 OFFSET $5`, f.search, f.asOf, ids, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (stockRow, error) {
		var s stockRow
		var by []byte
		err := row.Scan(&s.ID, &s.Code, &s.Name, &s.Unit, &s.ReorderLevel, &s.PurchasePrice, &by, &s.Total, &s.Value, &s.AverageCost, &s.Low, &s.LowAt, &s.Negative)
		_ = json.Unmarshal(by, &s.ByBranch)
		return s, err
	})
}

// badBranch writes the refusal for a branch filter that is not a branch the caller may see.
// It reports whether it wrote a response.
func badBranch(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errBadBranch) {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", map[string]string{"branch": "Choose a branch of this company."})
		return true
	}
	httpx.Internal(w, r, err)
	return true
}

// hideCost blanks the cost columns of stock rows, for a caller who may not see costs.
func hideCost(list []stockRow) {
	for i := range list {
		list[i].PurchasePrice, list[i].AverageCost, list[i].Value = "", nil, ""
	}
}

func (h *Handler) stockSummary(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readStockQuery(r)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 50)
	branches, err := h.stockBranches(q, authz.View, r.URL.Query().Get("branch"))
	if badBranch(w, r, err) {
		return
	}
	ids := branchIDs(branches)
	var list []stockRow
	counts := map[string]int{}
	var value, method string
	err = h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		var err error
		if method, err = stock.CostingMethod(q.ctx, tx, q.company); err != nil {
			return err
		}
		var all, inStock, low, neg int
		if err := tx.QueryRow(q.ctx, stockCTE+`
			SELECT count(*), count(*) FILTER (WHERE v.total > 0), count(*) FILTER (WHERE v.low), count(*) FILTER (WHERE v.neg),
			       COALESCE(sum(v.value), 0)::text FROM v`, f.search, f.asOf, ids).Scan(&all, &inStock, &low, &neg, &value); err != nil {
			return err
		}
		counts = map[string]int{"": all, "instock": inStock, "low": low, "negative": neg}
		if list, err = h.stockRows(q, tx, f, ids, size, (page-1)*size); err != nil {
			return err
		}
		return addInTransit(q, tx, list, ids, f.asOf)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cost := q.seesCost()
	if !cost {
		hideCost(list)
		value = ""
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"branches": branches, "items": list, "total": counts[f.filter], "page": page, "pageSize": size, "counts": counts,
		"value": value, "today": tax.Today().Format(tax.DateLayout), "costingMethod": method,
		"can": map[string]bool{"download": anywhere(q.scope, resLedger, authz.Download), "cost": cost},
	})
}

// costLayer is what one receipt still in stock cost, under FIFO.
type costLayer struct {
	BranchID uuid.UUID `json:"branchId"`
	Branch   string    `json:"branch"`
	Seq      int       `json:"seq"`
	Received string    `json:"received"`
	Qty      string    `json:"qty"`
	Value    string    `json:"value"`
	Rate     string    `json:"rate"`
}

// stockLayers lists the FIFO cost layers of one item at the branches the caller sees, oldest first:
// the next goods to leave take the first layer's cost.
func (h *Handler) stockLayers(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	if !q.seesCost() {
		fail(w, r, noCost())
		return
	}
	item, err := uuid.Parse(r.URL.Query().Get("item"))
	if err != nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Choose an item.", map[string]string{"item": "Choose an item."})
		return
	}
	branches, err := h.stockBranches(q, authz.View, r.URL.Query().Get("branch"))
	if badBranch(w, r, err) {
		return
	}
	var method string
	layers := []costLayer{}
	err = h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		var err error
		if method, err = stock.CostingMethod(q.ctx, tx, q.company); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.branch_id, b.name, l.seq, l.received_on::text, trim_scale(l.qty)::text, l.value::text, round(l.value / l.qty, 2)::text
			  FROM stock_layers l JOIN branches b ON b.id = l.branch_id
			 WHERE l.item_id = $1 AND l.branch_id = ANY($2) ORDER BY b.name, l.seq`, item, branchIDs(branches))
		if err != nil {
			return err
		}
		layers, err = pgx.CollectRows(rows, pgx.RowToStructByPos[costLayer])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if layers == nil {
		layers = []costLayer{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"costingMethod": method, "layers": layers})
}

func (h *Handler) exportStock(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readStockQuery(r)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	branches, err := h.stockBranches(q, authz.Download, r.URL.Query().Get("branch"))
	if badBranch(w, r, err) {
		return
	}
	header := []string{"Code", "Item", "Unit"}
	for _, b := range branches {
		header = append(header, b.Name)
	}
	cost := q.seesCost()
	if cost {
		header = append(header, "Total", "Average cost", "Value", "Reorder level", "Flag")
	} else {
		header = append(header, "Total", "Reorder level", "Flag")
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	asOf := f.asOf
	if asOf == "" {
		asOf = tax.Today().Format(tax.DateLayout)
	}
	_ = cw.Write([]string{"Stock on hand as of " + asOf})
	_ = cw.Write(header)
	n := 0
	err = h.tx(q, resLedger, authz.Download, func(tx pgx.Tx) error {
		list, err := h.stockRows(q, tx, f, branchIDs(branches), exportLimit+1, 0)
		if err != nil {
			return err
		}
		if len(list) > exportLimit {
			return exportcap.ErrTooLarge
		}
		truncated := false
		for _, s := range list {
			rec := []string{tax.SafeCell(s.Code), tax.SafeCell(s.Name), s.Unit}
			for _, b := range branches {
				v := s.ByBranch[b.ID.String()]
				if v == "" {
					v = "0"
				}
				rec = append(rec, v)
			}
			flag := ""
			if s.Negative {
				flag = "Negative stock"
			} else if s.Low {
				flag = "At or below reorder level"
			}
			avg := ""
			if s.AverageCost != nil {
				avg = *s.AverageCost
			}
			if cost {
				rec = append(rec, s.Total, avg, s.Value)
			} else {
				rec = append(rec, s.Total)
			}
			_ = cw.Write(append(rec, s.ReorderLevel, flag))
			n++
		}
		q.audit(tx, "inventory.stock_exported", "stock", "", map[string]any{"rows": n, "asOf": asOf, "truncated": truncated})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("stock-on-hand-%s.csv", strings.ReplaceAll(asOf, "-", "")), buf.Bytes())
}

// lookupLedgerItems feeds the item picker of the ledger: every goods item, active or not.
func (h *Handler) lookupLedgerItems(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	type opt struct {
		ID       uuid.UUID `json:"id"`
		Code     string    `json:"code"`
		Name     string    `json:"name"`
		Unit     string    `json:"unit"`
		IsActive bool      `json:"isActive"`
	}
	var list []opt
	err := h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT id, code, name, unit, is_active FROM items
			 WHERE kind = 'goods' AND ($1 = '' OR name ILIKE '%' || $1 || '%' OR code ILIKE $1 || '%')
			 ORDER BY is_active DESC, name LIMIT 20`, search)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[opt])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

// ---- Ledger ----

type ledgerQuery struct {
	item              *uuid.UUID
	docType, from, to string
}

func readLedgerQuery(r *http.Request) (ledgerQuery, map[string]string) {
	v := r.URL.Query()
	f := ledgerQuery{docType: v.Get("type"), from: v.Get("from"), to: v.Get("to")}
	bad := map[string]string{}
	if id, err := uuid.Parse(v.Get("item")); err == nil {
		f.item = &id
	}
	if _, ok := docTypeLabel[f.docType]; !ok {
		f.docType = ""
	}
	today := tax.Today().Format(tax.DateLayout)
	for k, d := range map[string]string{"from": f.from, "to": f.to} {
		if d != "" {
			if _, err := time.Parse(tax.DateLayout, d); err != nil {
				bad[k] = "Use a date like 2026-04-01."
			} else if d > today {
				bad[k] = "The date cannot be in the future."
			}
		}
	}
	if f.from != "" && f.to != "" && f.from > f.to {
		bad["from"] = "The start comes after the end."
	}
	return f, bad
}

type moveRow struct {
	ID        uuid.UUID `json:"id"`
	Date      string    `json:"date"`
	DocType   string    `json:"docType"`
	DocID     uuid.UUID `json:"docId"`
	DocNo     string    `json:"docNo"`
	Branch    ref       `json:"branch"`
	Item      itemRef   `json:"item"`
	Narration string    `json:"narration"`
	Qty       string    `json:"qty"`
	Rate      string    `json:"rate"`  // cost per unit
	Value     string    `json:"value"` // at cost, + in, - out
	Balance   *string   `json:"balance"`
	Reversal  bool      `json:"reversal"`
}

type itemRef struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Unit string    `json:"unit"`
}

// ledgerSQL: $1 item (or NULL), $2 branch ids, $3 type, $4 from, $5 to. With an item, the running
// balance counts every move of the item up to each row, whatever the type filter, so it is the
// real balance at that point; without one, the latest moves come first and there is no balance.
const ledgerSQL = `
	WITH f AS (
	  SELECT m.*, sum(m.qty) OVER (ORDER BY m.move_date, m.seq) AS run
	    FROM stock_moves m
	   WHERE ($1::uuid IS NULL OR m.item_id = $1) AND m.branch_id = ANY($2) AND ($5 = '' OR m.move_date <= $5::date))
	SELECT f.id, to_char(f.move_date, 'YYYY-MM-DD'), f.doc_type, f.doc_id, f.doc_no, b.id, b.code, b.name,
	       i.id, i.code, i.name, i.unit, f.narration, f.qty::text, f.rate::text, COALESCE(f.value, 0)::text, f.run::text, f.reversal
	  FROM f JOIN branches b ON b.id = f.branch_id JOIN items i ON i.id = f.item_id
	 WHERE ($3 = '' OR f.doc_type = $3) AND ($4 = '' OR f.move_date >= $4::date)`

func scanMove(withBalance bool) func(pgx.CollectableRow) (moveRow, error) {
	return func(row pgx.CollectableRow) (moveRow, error) {
		var m moveRow
		var run string
		err := row.Scan(&m.ID, &m.Date, &m.DocType, &m.DocID, &m.DocNo, &m.Branch.ID, &m.Branch.Code, &m.Branch.Name,
			&m.Item.ID, &m.Item.Code, &m.Item.Name, &m.Item.Unit, &m.Narration, &m.Qty, &m.Rate, &m.Value, &run, &m.Reversal)
		if withBalance {
			m.Balance = &run
		}
		return m, err
	}
}

func ledgerOrder(f ledgerQuery) string {
	if f.item != nil {
		return ` ORDER BY f.move_date, f.seq`
	}
	return ` ORDER BY f.move_date DESC, f.seq DESC`
}

func (h *Handler) ledger(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readLedgerQuery(r)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 50)
	branches, err := h.stockBranches(q, authz.View, r.URL.Query().Get("branch"))
	if badBranch(w, r, err) {
		return
	}
	ids := branchIDs(branches)
	var list []moveRow
	var total int
	var summary map[string]any
	err = h.tx(q, resLedger, authz.View, func(tx pgx.Tx) error {
		args := []any{f.item, ids, f.docType, f.from, f.to}
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM (`+ledgerSQL+`) x`, args...).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, ledgerSQL+ledgerOrder(f)+` LIMIT $6 OFFSET $7`, append(args, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		if list, err = pgx.CollectRows(rows, scanMove(f.item != nil)); err != nil {
			return err
		}
		if f.item == nil {
			return nil
		}
		var it itemRef
		var kind, reorder, price string
		if err := tx.QueryRow(q.ctx, `SELECT id, code, name, unit, kind, reorder_level::text, purchase_price::text FROM items WHERE id = $1`,
			*f.item).Scan(&it.ID, &it.Code, &it.Name, &it.Unit, &kind, &reorder, &price); err != nil {
			return err
		}
		var opening, closing, in, out, closingValue string
		if err := tx.QueryRow(q.ctx, `
			SELECT COALESCE(sum(qty) FILTER (WHERE $3 <> '' AND move_date < $3::date), 0)::text,
			       COALESCE(sum(qty), 0)::text, COALESCE(sum(value), 0)::text,
			       COALESCE(sum(qty) FILTER (WHERE qty > 0 AND ($3 = '' OR move_date >= $3::date) AND ($5 = '' OR doc_type = $5)), 0)::text,
			       COALESCE(-sum(qty) FILTER (WHERE qty < 0 AND ($3 = '' OR move_date >= $3::date) AND ($5 = '' OR doc_type = $5)), 0)::text
			  FROM stock_moves WHERE item_id = $1 AND branch_id = ANY($2) AND ($4 = '' OR move_date <= $4::date)`,
			*f.item, ids, f.from, f.to, f.docType).Scan(&opening, &closing, &closingValue, &in, &out); err != nil {
			return err
		}
		summary = map[string]any{"item": it, "kind": kind, "reorderLevel": reorder, "purchasePrice": price,
			"opening": opening, "closing": closing, "closingValue": closingValue, "in": in, "out": out}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cost := q.seesCost()
	if !cost {
		for i := range list {
			list[i].Rate, list[i].Value = "", ""
		}
		if summary != nil {
			summary["purchasePrice"], summary["closingValue"] = "", ""
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"branches": branches, "items": list, "total": total, "page": page, "pageSize": size, "summary": summary,
		"docTypes": docTypeLabel, "can": map[string]bool{"download": anywhere(q.scope, resLedger, authz.Download), "cost": cost},
	})
}

func (h *Handler) exportLedger(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readLedgerQuery(r)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	branches, err := h.stockBranches(q, authz.Download, r.URL.Query().Get("branch"))
	if badBranch(w, r, err) {
		return
	}
	header := []string{"Date", "Document", "Type", "Branch", "Item code", "Item", "Unit", "Narration", "In", "Out", "Cost rate", "Value"}
	cost := q.seesCost()
	if !cost {
		header = header[:len(header)-2]
	}
	if f.item != nil {
		header = append(header, "Balance")
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write(header)
	n := 0
	err = h.tx(q, resLedger, authz.Download, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, ledgerSQL+ledgerOrder(f)+` LIMIT `+strconv.Itoa(exportLimit+1),
			f.item, branchIDs(branches), f.docType, f.from, f.to)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, scanMove(f.item != nil))
		if err != nil {
			return err
		}
		if len(list) > exportLimit {
			return exportcap.ErrTooLarge
		}
		truncated := false
		for _, m := range list {
			in, out := m.Qty, ""
			if strings.HasPrefix(m.Qty, "-") {
				in, out = "", strings.TrimPrefix(m.Qty, "-")
			} else if isZero(m.Qty) {
				in = "" // a change of value only
			}
			typ := docTypeLabel[m.DocType]
			if m.Reversal {
				typ += " (cancelled)"
			}
			rec := []string{m.Date, tax.SafeCell(m.DocNo), typ, m.Branch.Name, tax.SafeCell(m.Item.Code), tax.SafeCell(m.Item.Name), m.Item.Unit,
				tax.SafeCell(m.Narration), in, out}
			if cost {
				rec = append(rec, m.Rate, m.Value)
			}
			if m.Balance != nil {
				rec = append(rec, *m.Balance)
			}
			_ = cw.Write(rec)
			n++
		}
		q.audit(tx, "inventory.ledger_exported", "stock", "", map[string]any{"rows": n, "truncated": truncated})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("stock-ledger-%s.csv", tax.Today().Format("20060102")), buf.Bytes())
}

// isZero reports whether a decimal quantity is zero, such as "0.000".
func isZero(v string) bool { return strings.Trim(v, "0.") == "" }
