package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestChallanInvoiceCreditReturn follows a direct sale, a challan billed on an invoice, a partial
// credit return, a retry, a value-only note, and cancellation both while the source godown still
// holds the return and after that quantity has left it. Synthetic data only.
func TestChallanInvoiceCreditReturn(t *testing.T) {
	mw := newMakerWorld(t)
	w, item := mw.billingWorld, mw.item
	maker, pack := mw.makerA.String(), mw.p1k.String()
	from, other := uuid.New(), uuid.New()
	w.run(`INSERT INTO godowns (id, company_id, branch_id, code, name) VALUES ($1, $2, $3, 'GA', 'Source'), ($4, $2, $3, 'GB', 'Other')`,
		from, w.co, w.br, other)

	approve := func(path, id string) {
		t.Helper()
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", path+"/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", path+"/"+id+"/approve", map[string]any{"version": doc.Version})
	}
	qty := func(where string, args ...any) string {
		t.Helper()
		var n string
		if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND `+where, append([]any{item}, args...)...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	text := func(q string, args ...any) string {
		t.Helper()
		var n string
		if err := w.pool.QueryRow(t.Context(), q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	books := func() {
		t.Helper()
		if text(`SELECT trim_scale(COALESCE(sum(l.debit - l.credit), 0))::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE e.company_id = $1 AND e.status <> 'draft'`, w.co) != "0" {
			t.Fatalf("ledger not balanced")
		}
		stock := text(`SELECT trim_scale(COALESCE(sum(value), 0))::text FROM stock_moves WHERE company_id = $1 AND item_id = $2`, w.co, item)
		acct := text(`SELECT trim_scale(COALESCE(sum(l.debit - l.credit), 0))::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id WHERE e.company_id = $1 AND e.status <> 'draft' AND a.system_key IN ('inventory', 'goods_delivered')`, w.co)
		if stock != acct {
			t.Fatalf("stock valuation %s, inventory account %s", stock, acct)
		}
	}
	line := func(n, godown string) map[string]any {
		return map[string]any{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": n, "rate": "100", "gstRate": "0", "godownId": godown, "manufacturerId": maker, "packId": pack}
	}

	open := func(n, godown string) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
			"branchId": w.br.String(), "date": w.day, "reason": "opening",
			"lines": []map[string]any{{"itemId": item, "quantity": n, "rate": "40", "godownId": godown, "manufacturerId": maker, "packId": pack}},
		}), "id")
		approve(w.base+"/inventory/adjustments", id)
	}
	open("4", from.String())
	open("2", other.String())

	direct := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
		"lines": []map[string]any{line("1", from.String())},
	}), "id")
	approve(w.base+"/sales/invoices", direct)
	directNote := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/credit-notes", map[string]any{
		"docId": direct, "noteDate": w.day, "reason": "return", "notes": "Direct return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "100"}},
	}), "id")
	approve(w.base+"/sales/credit-notes", directNote)
	if qty("godown_id = $2", from) != "4" || qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", from, mw.makerA, mw.p1k) != "4" {
		t.Fatalf("direct return godown %s maker %s", qty("godown_id = $2", from), qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", from, mw.makerA, mw.p1k))
	}
	w.must(http.StatusNoContent, "POST", w.base+"/sales/credit-notes/"+directNote+"/cancel", map[string]any{"reason": "Direct return kept"})
	if qty("godown_id = $2", from) != "3" {
		t.Fatalf("direct cancel godown %s", qty("godown_id = $2", from))
	}

	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": item, "quantity": "2", "godownId": from.String(), "manufacturerId": maker, "packId": pack}},
	}), "id")
	approve(w.base+"/sales/delivery-challans", ch)
	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{{"itemId": item, "description": "Synthetic seed", "hsn": "1209", "unit": "KGX", "quantity": "2", "rate": "100", "gstRate": "0", "challanLineNo": 1}},
	}), "id")
	approve(w.base+"/sales/invoices", inv)
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.invoice' AND doc_id = '` + inv + `'`); n != 0 {
		t.Fatalf("challan invoice moved stock again: %d", n)
	}
	if qty("true") != "3" || qty("godown_id = $2", from) != "1" || qty("godown_id = $2", other) != "2" {
		t.Fatalf("after challan branch %s source %s other %s", qty("true"), qty("godown_id = $2", from), qty("godown_id = $2", other))
	}

	key := uuid.NewString()
	body := map[string]any{
		"docId": inv, "noteDate": w.day, "reason": "return", "notes": "Partial challan return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "100"}},
	}
	st, raw := w.callH("POST", w.base+"/sales/credit-notes", body, map[string]string{"Idempotency-Key": key})
	if st != http.StatusCreated {
		t.Fatalf("credit note: %d %s", st, raw)
	}
	cn := w.field(raw, "id")
	st, raw = w.callH("POST", w.base+"/sales/credit-notes", body, map[string]string{"Idempotency-Key": key})
	if (st != http.StatusCreated && st != http.StatusOK) || w.field(raw, "id") != cn {
		t.Fatalf("credit note retry: %d %s", st, raw)
	}
	approve(w.base+"/sales/credit-notes", cn)
	var posted struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/credit-notes/"+cn, nil), &posted); err != nil {
		t.Fatal(err)
	}
	if st, raw = w.call("POST", w.base+"/sales/credit-notes/"+cn+"/approve", map[string]any{"version": posted.Version}); st != http.StatusConflict {
		t.Fatalf("approve retry: %d %s", st, raw)
	}
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.credit_note' AND doc_id = '` + cn + `' AND NOT reversal`); n != 1 {
		t.Fatalf("credit return moves %d", n)
	}
	if qty("true") != "4" || qty("godown_id = $2", from) != "2" || qty("godown_id = $2", other) != "2" {
		t.Fatalf("after return branch %s source %s other %s", qty("true"), qty("godown_id = $2", from), qty("godown_id = $2", other))
	}
	if qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", from, mw.makerA, mw.p1k) != "2" {
		t.Fatalf("return maker/pack %s", qty("godown_id = $2 AND manufacturer_id = $3 AND packing_size_id = $4", from, mw.makerA, mw.p1k))
	}
	if text(`SELECT trim_scale(COALESCE(sum(value), 0))::text FROM stock_moves WHERE doc_type = 'sales.credit_note' AND doc_id = $1 AND NOT reversal`, cn) != "40" {
		t.Fatalf("return cost %s", text(`SELECT trim_scale(COALESCE(sum(value), 0))::text FROM stock_moves WHERE doc_type = 'sales.credit_note' AND doc_id = $1 AND NOT reversal`, cn))
	}
	if text(`SELECT godown_id::text FROM stock_moves WHERE doc_type = 'sales.credit_note' AND doc_id = $1 AND NOT reversal`, cn) != from.String() {
		t.Fatal("return did not keep the challan godown")
	}
	books()

	price := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/credit-notes", map[string]any{
		"docId": inv, "noteDate": w.day, "reason": "price", "notes": "Value only",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "10"}},
	}), "id")
	before := qty("true")
	approve(w.base+"/sales/credit-notes", price)
	if qty("true") != before {
		t.Fatalf("value-only note moved stock: %s -> %s", before, qty("true"))
	}
	books()

	w.must(http.StatusNoContent, "POST", w.base+"/sales/credit-notes/"+cn+"/cancel", map[string]any{"reason": "Return still in source"})
	if qty("godown_id = $2", from) != "1" || qty("true") != "3" {
		t.Fatalf("cancel while source holds return: source %s branch %s", qty("godown_id = $2", from), qty("true"))
	}
	books()

	again := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/credit-notes", map[string]any{
		"docId": inv, "noteDate": w.day, "reason": "return", "notes": "Return then consume",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "100"}},
	}), "id")
	approve(w.base+"/sales/credit-notes", again)
	sale := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
		"lines": []map[string]any{line("2", from.String())},
	}), "id")
	approve(w.base+"/sales/invoices", sale)
	if qty("godown_id = $2", from) != "0" || qty("godown_id = $2", other) != "2" || qty("true") != "2" {
		t.Fatalf("consumed return: source %s other %s branch %s", qty("godown_id = $2", from), qty("godown_id = $2", other), qty("true"))
	}
	st, raw = w.call("POST", w.base+"/sales/credit-notes/"+again+"/cancel", map[string]any{"reason": "Source already used"})
	if st != http.StatusConflict || !strings.Contains(string(raw), "godown_short") && !strings.Contains(string(raw), "maker_short") && !strings.Contains(string(raw), "short_stock") {
		t.Fatalf("cancel after consume: %d %s", st, raw)
	}
	if text(`SELECT status FROM notes WHERE id = $1`, again) != "posted" {
		t.Fatalf("rejected cancel changed status to %s", text(`SELECT status FROM notes WHERE id = $1`, again))
	}
	if qty("godown_id = $2", from) != "0" || qty("godown_id = $2", other) != "2" || qty("true") != "2" {
		t.Fatalf("rejected cancel moved stock: source %s other %s branch %s", qty("godown_id = $2", from), qty("godown_id = $2", other), qty("true"))
	}
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.credit_note' AND doc_id = '` + again + `' AND reversal`); n != 0 {
		t.Fatalf("rejected cancel wrote a reversal: %d", n)
	}
	books()

	bill := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
		"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "CR1", "supplierInvoiceDate": w.day,
		"billDate": w.day, "dueDate": w.day,
		"lines": []map[string]any{{"itemId": item, "hsn": "1209", "unit": "KGX", "quantity": "1", "rate": "40", "gstRate": "0", "description": "Synthetic seed", "manufacturerId": maker, "packId": pack}},
	}), "id")
	approve(w.base+"/purchase/bills", bill)
	w.run(`UPDATE stock_moves SET godown_id = $2 WHERE doc_type = 'purchase.bill' AND doc_id = $1 AND NOT reversal`, bill, from)
	xfer := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/godown-transfers", map[string]any{
		"branchId": w.br.String(), "date": w.day, "fromGodownId": from.String(), "toGodownId": other.String(),
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "manufacturerId": maker, "packId": pack}},
	}), "id")
	approve(w.base+"/inventory/godown-transfers", xfer)
	dn := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/debit-notes", map[string]any{
		"docId": bill, "noteDate": w.day, "reason": "return", "notes": "Bill godown empty",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "40"}},
	}), "id")
	var debit struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/purchase/debit-notes/"+dn, nil), &debit); err != nil {
		t.Fatal(err)
	}
	st, raw = w.call("POST", w.base+"/purchase/debit-notes/"+dn+"/approve", map[string]any{"version": debit.Version})
	if st != http.StatusConflict || !strings.Contains(string(raw), "godown_short") && !strings.Contains(string(raw), "maker_short") {
		t.Fatalf("debit return from empty source godown: %d %s", st, raw)
	}
	if text(`SELECT status FROM notes WHERE id = $1`, dn) != "draft" {
		t.Fatalf("rejected debit return status %s", text(`SELECT status FROM notes WHERE id = $1`, dn))
	}

	added := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "other",
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "40", "godownId": from.String(), "manufacturerId": maker, "packId": pack}},
	}), "id")
	approve(w.base+"/inventory/adjustments", added)
	out := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/godown-transfers", map[string]any{
		"branchId": w.br.String(), "date": w.day, "fromGodownId": from.String(), "toGodownId": other.String(),
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "manufacturerId": maker, "packId": pack}},
	}), "id")
	approve(w.base+"/inventory/godown-transfers", out)
	var adj struct{ Version int }
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+added, nil), &adj); err != nil {
		t.Fatal(err)
	}
	st, raw = w.call("POST", w.base+"/inventory/adjustments/"+added+"/cancel", map[string]any{"reason": "Moved out of source"})
	if st != http.StatusConflict || !strings.Contains(string(raw), "godown_short") && !strings.Contains(string(raw), "maker_short") {
		t.Fatalf("adjustment cancel after godown move: %d %s", st, raw)
	}
	if text(`SELECT status FROM stock_docs WHERE id = $1`, added) != "posted" {
		t.Fatalf("rejected adjustment cancel status %s", text(`SELECT status FROM stock_docs WHERE id = $1`, added))
	}
	books()
}
