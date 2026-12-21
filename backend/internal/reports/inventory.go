package reports

import (
	"fmt"
	"math/big"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Two inventory reports, both over goods only and valued at each item's current purchase price, as
// the stock screens are:
//
//   - movement: for a period, each item's opening stock, what came in, what went out and the closing
//     stock and its value;
//   - ageing: as of a date, how long the stock on hand has been at its branch, first in first out:
//     the quantity on hand is matched to the latest receipts, and each receipt's age is counted
//     from its date.
//
// A cancelled document and its reversal carry the same date and cancel out, so both are left out
// of what came in and went out; the balances are the same either way.

const scaleQty = 3

// notReversed keeps the moves of documents that were not cancelled.
const notReversed = `NOT EXISTS (SELECT 1 FROM stock_moves r WHERE r.reversal AND r.doc_type = m.doc_type AND r.doc_id = m.doc_id)`

type movementRow struct {
	ItemID   uuid.UUID `json:"itemId"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Unit     string    `json:"unit"`
	Price    string    `json:"price"`
	Opening  string    `json:"opening"`
	Inward   string    `json:"inward"`
	Outward  string    `json:"outward"`
	Closing  string    `json:"closing"`
	Value    string    `json:"value"`
	closingQ int64
}

type movementReport struct {
	From  string        `json:"from"`
	To    string        `json:"to"`
	Rows  []movementRow `json:"rows"`
	Value string        `json:"value"` // closing stock, valued
}

// ageBuckets are the upper bounds, in days, of each age band; the last band is open.
var ageBuckets = []int{30, 60, 90, 180}
var ageLabels = []string{"0 to 30 days", "31 to 60 days", "61 to 90 days", "91 to 180 days", "Over 180 days"}

type ageingRow struct {
	ItemID   uuid.UUID `json:"itemId"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Unit     string    `json:"unit"`
	Price    string    `json:"price"`
	Quantity string    `json:"quantity"`
	Value    string    `json:"value"`
	Bands    []ageBand `json:"bands"`
	qty      int64
	value    int64
	bands    []int64 // quantities per band
}

type ageBand struct {
	Quantity string `json:"quantity"`
	Value    string `json:"value"`
}

type ageingReport struct {
	AsOf   string      `json:"asOf"`
	Labels []string    `json:"labels"`
	Rows   []ageingRow `json:"rows"`
	Bands  []string    `json:"bands"` // value per band over every item
	Value  string      `json:"value"`
}

type invQuery struct {
	view     string // movement or ageing
	from, to time.Time
	branch   *uuid.UUID
}

func (h *Handler) readInventory(q *req) (invQuery, map[string]string, error) {
	bad := map[string]string{}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		return invQuery{}, bad, err
	}
	s := invQuery{view: q.r.URL.Query().Get("view"), branch: branch}
	switch s.view {
	case "":
		s.view = "movement"
	case "movement", "ageing":
	default:
		bad["view"] = "Choose a report."
	}
	if s.view == "ageing" {
		s.to = dateParam(q.r, "asOf", tax.Today(), bad)
		return s, bad, nil
	}
	s.from, s.to, err = h.period(q, bad)
	return s, bad, err
}

func value(qty, price int64) int64 { return tax.MulDiv(qty, price, 1, 1000) }

// allocateBands shares a stock value across age bands in whole paise. Each band first takes the
// whole paise of its quantity share. Leftover paise go to the largest remainders, and a tie goes
// to the earlier band, so the shares add up to the value exactly.
func allocateBands(total int64, qtys []int64) []int64 {
	out := make([]int64, len(qtys))
	var sumQ int64
	for _, q := range qtys {
		if q > 0 {
			sumQ += q
		}
	}
	if sumQ == 0 || total == 0 {
		return out
	}
	sign := int64(1)
	if total < 0 {
		sign, total = -1, -total
	}
	type part struct {
		i   int
		rem int64
	}
	parts := make([]part, 0, len(qtys))
	var placed int64
	den := big.NewInt(sumQ)
	for i, q := range qtys {
		if q <= 0 {
			continue
		}
		prod := new(big.Int).Mul(big.NewInt(total), big.NewInt(q))
		div, mod := new(big.Int).QuoRem(prod, den, new(big.Int))
		out[i] = div.Int64()
		placed += out[i]
		parts = append(parts, part{i, mod.Int64()})
	}
	sort.Slice(parts, func(a, b int) bool {
		if parts[a].rem != parts[b].rem {
			return parts[a].rem > parts[b].rem
		}
		return parts[a].i < parts[b].i
	})
	left := total - placed
	for k := int64(0); k < left && int(k) < len(parts); k++ {
		out[parts[k].i]++
	}
	if sign < 0 {
		for i := range out {
			out[i] = -out[i]
		}
	}
	return out
}

func loadMovement(q *req, tx pgx.Tx, s invQuery) (movementReport, error) {
	out := movementReport{From: s.from.Format(tax.DateLayout), To: s.to.Format(tax.DateLayout), Rows: []movementRow{}}
	rows, err := tx.Query(q.ctx, `
		SELECT i.id, i.code, i.name, i.unit, COALESCE(sum(m.value), 0)::text,
		       COALESCE(sum(m.qty) FILTER (WHERE m.move_date < $2), 0)::text,
		       COALESCE(sum(m.qty) FILTER (WHERE m.move_date >= $2 AND m.qty > 0 AND `+notReversed+`), 0)::text,
		       COALESCE(-sum(m.qty) FILTER (WHERE m.move_date >= $2 AND m.qty < 0 AND `+notReversed+`), 0)::text,
		       COALESCE(sum(m.qty), 0)::text
		  FROM items i
		  LEFT JOIN stock_moves m ON m.item_id = i.id AND m.move_date <= $3 AND ($4::uuid IS NULL OR m.branch_id = $4)
		 WHERE i.company_id = $1 AND i.kind = 'goods'
		 GROUP BY i.id, i.code, i.name, i.unit
		HAVING count(m.id) > 0
		 ORDER BY i.name`, q.company, s.from, s.to, s.branch)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var total int64
	for rows.Next() {
		var row movementRow
		var closingValue string
		if err := rows.Scan(&row.ItemID, &row.Code, &row.Name, &row.Unit, &closingValue, &row.Opening, &row.Inward, &row.Outward, &row.Closing); err != nil {
			return out, err
		}
		closing, err1 := signedFixed(row.Closing, scaleQty)
		v, err2 := signedFixed(closingValue, 2)
		if err1 != nil || err2 != nil {
			return out, fmt.Errorf("item %s: bad quantity or value", row.Code)
		}
		// The price shown is the average cost of the closing stock.
		if closing > 0 {
			row.Price = tax.Money(tax.MulDiv(v, 1000, 1, closing))
		} else {
			row.Price = "0.00"
		}
		row.Value, row.closingQ = tax.Money(v), closing
		total += v
		out.Rows = append(out.Rows, row)
	}
	out.Value = tax.Money(total)
	return out, rows.Err()
}

func loadAgeing(q *req, tx pgx.Tx, s invQuery) (ageingReport, error) {
	out := ageingReport{AsOf: s.to.Format(tax.DateLayout), Labels: ageLabels, Rows: []ageingRow{}}
	type key struct{ item, branch uuid.UUID }
	onHand := map[key]int64{}
	items := map[uuid.UUID]*ageingRow{}
	held := map[uuid.UUID][2]int64{} // quantity and value on hand

	rows, err := tx.Query(q.ctx, `
		SELECT m.item_id, m.branch_id, i.code, i.name, i.unit, COALESCE(sum(m.value), 0)::text, sum(m.qty)::text
		  FROM stock_moves m
		  JOIN items i ON i.id = m.item_id
		 WHERE m.company_id = $1 AND m.move_date <= $2 AND ($3::uuid IS NULL OR m.branch_id = $3)
		 GROUP BY m.item_id, m.branch_id, i.code, i.name, i.unit
		HAVING sum(m.qty) > 0`, q.company, s.to, s.branch)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var k key
		var code, name, unit, val, qty string
		if err := rows.Scan(&k.item, &k.branch, &code, &name, &unit, &val, &qty); err != nil {
			rows.Close()
			return out, err
		}
		n, err1 := signedFixed(qty, scaleQty)
		v, err2 := signedFixed(val, 2)
		if err1 != nil || err2 != nil {
			rows.Close()
			return out, fmt.Errorf("item %s: bad quantity or value", code)
		}
		onHand[k] = n
		h := held[k.item]
		held[k.item] = [2]int64{h[0] + n, h[1] + v}
		if items[k.item] == nil {
			items[k.item] = &ageingRow{ItemID: k.item, Code: code, Name: name, Unit: unit, bands: make([]int64, len(ageLabels))}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for id, h := range held {
		// The rate is rounded only for the column. The value below is the stock value itself.
		if h[0] > 0 {
			items[id].Price = tax.Money(tax.MulDiv(h[1], 1000, 1, h[0]))
		}
	}

	// Receipts, latest first, matched against what is on hand at each branch.
	rows, err = tx.Query(q.ctx, `
		SELECT m.item_id, m.branch_id, m.move_date, m.qty::text
		  FROM stock_moves m
		 WHERE m.company_id = $1 AND m.move_date <= $2 AND ($3::uuid IS NULL OR m.branch_id = $3)
		   AND m.qty > 0 AND NOT m.reversal AND `+notReversed+`
		 ORDER BY m.move_date DESC, m.seq DESC`, q.company, s.to, s.branch)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var k key
		var d time.Time
		var qty string
		if err := rows.Scan(&k.item, &k.branch, &d, &qty); err != nil {
			rows.Close()
			return out, err
		}
		left := onHand[k]
		if left <= 0 {
			continue
		}
		n, err := signedFixed(qty, scaleQty)
		if err != nil {
			rows.Close()
			return out, err
		}
		take := min(n, left)
		onHand[k] = left - take
		items[k.item].bands[band(int(s.to.Sub(d).Hours()/24))] += take
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	// Stock with no receipt to match (taken below zero and brought back, for example) counts as oldest.
	for k, left := range onHand {
		if left > 0 {
			items[k.item].bands[len(ageLabels)-1] += left
		}
	}

	bandTotals := make([]int64, len(ageLabels))
	var total int64
	for id, row := range items {
		// Band quantities share the stock value in whole paise. The shares add up to that value.
		vals := allocateBands(held[id][1], row.bands)
		for i, n := range row.bands {
			v := vals[i]
			row.qty += n
			row.value += v
			bandTotals[i] += v
			row.Bands = append(row.Bands, ageBand{Quantity: tax.FormatFixed(n, scaleQty), Value: tax.Money(v)})
		}
		row.Quantity, row.Value = tax.FormatFixed(row.qty, scaleQty), tax.Money(row.value)
		total += row.value
		out.Rows = append(out.Rows, *row)
	}
	sort.Slice(out.Rows, func(i, j int) bool { return out.Rows[i].Name < out.Rows[j].Name })
	for _, v := range bandTotals {
		out.Bands = append(out.Bands, tax.Money(v))
	}
	out.Value = tax.Money(total)
	return out, nil
}

// band is the age band of a receipt that is days old.
func band(days int) int {
	for i, limit := range ageBuckets {
		if days <= limit {
			return i
		}
	}
	return len(ageBuckets)
}

// signedFixed reads a decimal that may be negative.
func signedFixed(s string, scale int) (int64, error) {
	if len(s) > 0 && s[0] == '-' {
		v, err := tax.ParseFixed(s[1:], scale)
		return -v, err
	}
	return tax.ParseFixed(s, scale)
}

// resCost is the field-level right to see purchase prices and stock values. Without it the inventory
// reports show quantities only.
const resCost = "inventory.cost"

func (m *movementReport) hideCost() {
	m.Value = ""
	for i := range m.Rows {
		m.Rows[i].Price, m.Rows[i].Value = "", ""
	}
}

func (a *ageingReport) hideCost() {
	a.Value = ""
	for i := range a.Bands {
		a.Bands[i] = ""
	}
	for i := range a.Rows {
		a.Rows[i].Price, a.Rows[i].Value = "", ""
		for j := range a.Rows[i].Bands {
			a.Rows[i].Bands[j].Value = ""
		}
	}
}

// without drops the columns at the given positions, for an export without costs.
func without(rec []string, drop ...int) []string {
	skip := map[int]bool{}
	for _, d := range drop {
		skip[d] = true
	}
	out := make([]string, 0, len(rec))
	for i, v := range rec {
		if !skip[i] {
			out = append(out, v)
		}
	}
	return out
}

func (h *Handler) inventory(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	s, bad, err := h.readInventory(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var report any
	cost := anywhere(q.scope, resCost, authz.View)
	if err := h.tx(q, resInventory, authz.View, func(tx pgx.Tx) (err error) {
		if s.view == "ageing" {
			rep, err := loadAgeing(q, tx, s)
			if !cost {
				rep.hideCost()
			}
			report = rep
			return err
		}
		rep, err := loadMovement(q, tx, s)
		if !cost {
			rep.hideCost()
		}
		report = rep
		return err
	}); err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.visibleBranches(q, resInventory, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"view": s.view, "report": report, "branches": branches, "branch": s.branch, "today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{
			"download": anywhere(q.scope, resInventory, authz.Download),
			"print":    anywhere(q.scope, resInventory, authz.Print),
			"ledger":   anywhere(q.scope, "inventory.stock_ledger", authz.View),
			"cost":     cost,
		},
	})
}

func (h *Handler) exportInventory(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	s, bad, err := h.readInventory(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	buf, cw := newCSV()
	var title, period string
	cost := anywhere(q.scope, resCost, authz.View)
	write := func(rec []string, costCols ...int) {
		if !cost {
			rec = without(rec, costCols...)
		}
		_ = cw.Write(rec)
	}
	// In the ageing file: purchase price, value and each band's value.
	ageCost := []int{3, 5}
	for i := range ageLabels {
		ageCost = append(ageCost, 7+2*i)
	}
	err = h.tx(q, resInventory, authz.Download, func(tx pgx.Tx) error {
		bn := branchName(q, tx, s.branch)
		if s.view == "ageing" {
			rep, err := loadAgeing(q, tx, s)
			if err != nil {
				return err
			}
			title, period = "Stock ageing", "As of "+rep.AsOf
			_ = cw.Write([]string{title, period, bn})
			head := []string{"Code", "Item", "Unit", "Purchase price", "Quantity", "Value"}
			for _, l := range ageLabels {
				head = append(head, l+" quantity", l+" value")
			}
			write(head, ageCost...)
			for _, row := range rep.Rows {
				rec := []string{tax.SafeCell(row.Code), tax.SafeCell(row.Name), row.Unit, row.Price, row.Quantity, row.Value}
				for _, b := range row.Bands {
					rec = append(rec, b.Quantity, b.Value)
				}
				write(rec, ageCost...)
			}
			if cost { // the total line holds values only
				foot := []string{"", "Total", "", "", "", rep.Value}
				for _, v := range rep.Bands {
					foot = append(foot, "", v)
				}
				_ = cw.Write(foot)
			}
		} else {
			rep, err := loadMovement(q, tx, s)
			if err != nil {
				return err
			}
			title, period = "Stock movement", "From "+rep.From+" to "+rep.To
			_ = cw.Write([]string{title, period, bn})
			write([]string{"Code", "Item", "Unit", "Opening", "In", "Out", "Closing", "Purchase price", "Closing value"}, 7, 8)
			for _, row := range rep.Rows {
				write([]string{tax.SafeCell(row.Code), tax.SafeCell(row.Name), row.Unit, row.Opening, row.Inward, row.Outward, row.Closing, row.Price, row.Value}, 7, 8)
			}
			if cost {
				_ = cw.Write([]string{"", "Total", "", "", "", "", "", "", rep.Value})
			}
		}
		q.audit(tx, "reports.exported", map[string]any{"report": title, "period": period, "branch": bn})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("stock-%s-%s.csv", s.view, s.to.Format("20060102")), buf.Bytes())
}
