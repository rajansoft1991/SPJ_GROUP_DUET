package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestDeliveryChallanAndGodown: a posted challan moves stock once, the later invoice does not
// move it again, and a godown transfer is refused until godown masters exist. Synthetic data only.
func TestDeliveryChallanAndGodown(t *testing.T) {
	w := newBillingWorld(t)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", w.adjust), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}), "id")
	var saved map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &saved); err != nil {
		t.Fatal(err)
	}
	if lines, _ := saved["lines"].([]any); len(lines) != 1 {
		t.Fatalf("challan lines %v", saved["lines"])
	}
	w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans", nil)
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": saved["version"]})
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.delivery_challan' AND NOT reversal`); n != 1 {
		t.Fatalf("challan moves %d", n)
	}
	inv := map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18", "challanLineNo": 1}},
	}
	id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	var invoice map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &invoice); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": invoice["version"]})
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.invoice' AND doc_id = '` + id + `'`); n != 0 {
		t.Fatalf("invoice moved stock again: %d", n)
	}
	if st, b := w.call("POST", w.base+"/sales/delivery-challans/"+ch+"/cancel", map[string]any{}); st != http.StatusConflict || !strings.Contains(string(b), "challan_billed") {
		t.Fatalf("cancel billed challan: %d %s", st, b)
	}

	assertChallanBooks(t, w, "1", "118.00", "60.00", "0.00")

	if st, b := w.call("POST", w.base+"/inventory/godown-transfers", map[string]any{
		"branchId": w.br.String(), "date": w.day, "fromGodownId": uuid.NewString(), "toGodownId": uuid.NewString(),
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "godown") {
		t.Fatalf("godown transfer before masters: %d %s", st, b)
	}
}

// TestChallanBillOnce: one challan unit can be approved on only one invoice. Duplicate lines and
// concurrent approvals cannot bill more than the challan line. The approved invoice and its
// cancellation keep stock, receivable and cost in step. Synthetic data only.
func TestChallanBillOnce(t *testing.T) {
	w := newBillingWorld(t)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", w.adjust), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}), "id")
	var saved map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &saved); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": saved["version"]})
	assertChallanBooks(t, w, "1", "0.00", "0.00", "60.00")

	line := map[string]any{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18", "challanLineNo": 1}
	dup := map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{line, line},
	}
	dupID := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", dup), "id")
	var dupDoc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+dupID, nil), &dupDoc); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/sales/invoices/"+dupID+"/approve", map[string]any{"version": dupDoc["version"]}); st != http.StatusConflict || !strings.Contains(string(b), "challan_overbilled") {
		t.Fatalf("duplicate lines: %d %s", st, b)
	}

	inv := map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{line},
	}
	first := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	second := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	approve := func(id string) (int, []byte) {
		var body map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &body); err != nil {
			t.Fatal(err)
		}
		return w.call("POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": body["version"]})
	}
	var wg sync.WaitGroup
	results := make([]int, 2)
	bodies := make([][]byte, 2)
	ids := []string{first, second}
	for i, id := range ids {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			results[i], bodies[i] = approve(id)
		}(i, id)
	}
	wg.Wait()
	ok, refused := 0, 0
	winner := ""
	for i, st := range results {
		switch st {
		case http.StatusOK:
			ok++
			winner = ids[i]
		case http.StatusConflict:
			if !strings.Contains(string(bodies[i]), "challan_overbilled") {
				t.Fatalf("concurrent refuse: %d %s", st, bodies[i])
			}
			refused++
		default:
			t.Fatalf("concurrent approve: %d %s", st, bodies[i])
		}
	}
	if ok != 1 || refused != 1 || winner == "" {
		t.Fatalf("concurrent approvals ok=%d refused=%d", ok, refused)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE challan_id = '` + ch + `' AND status = 'posted'`); n != 1 {
		t.Fatalf("posted invoices %d", n)
	}
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.invoice' AND doc_id = '` + winner + `'`); n != 0 {
		t.Fatalf("invoice moved stock again: %d", n)
	}
	assertChallanBooks(t, w, "1", "118.00", "60.00", "0.00")

	third := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	if st, b := approve(third); st != http.StatusConflict || !strings.Contains(string(b), "challan_overbilled") {
		t.Fatalf("second invoice: %d %s", st, b)
	}

	w.must(http.StatusNoContent, "POST", w.base+"/sales/invoices/"+winner+"/cancel", map[string]any{"reason": "Wrong customer"})
	assertChallanBooks(t, w, "1", "0.00", "0.00", "60.00")
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.delivery_challan' AND NOT reversal`); n != 1 {
		t.Fatalf("challan moves after invoice cancel %d", n)
	}

	again := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	if st, b := approve(again); st != http.StatusOK {
		t.Fatalf("invoice after cancel: %d %s", st, b)
	}
	assertChallanBooks(t, w, "1", "118.00", "60.00", "0.00")
}

// TestChallanPartialCost bills one unit costing 60.01 as two half quantities.
// The two invoices together take the original challan cost, and Goods Delivered returns to zero.
// Cancel and rebill use the stored share. Synthetic data only.
func TestChallanPartialCost(t *testing.T) {
	w := newBillingWorld(t)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1", "rate": "60.01"}},
	}), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}), "id")
	var saved map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &saved); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": saved["version"]})
	assertChallanBooks(t, w, "0", "0.00", "0.00", "60.01")

	half := func() string {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
			"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
			"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "0.5", "rate": "100", "gstRate": "18", "challanLineNo": 1}},
		}), "id")
		var body map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &body); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": body["version"]})
		return id
	}
	first := half()
	assertChallanBooks(t, w, "0", "59.00", "30.01", "30.00")
	second := half()
	assertChallanBooks(t, w, "0", "118.00", "60.01", "0.00")

	w.must(http.StatusNoContent, "POST", w.base+"/sales/invoices/"+second+"/cancel", map[string]any{"reason": "Wrong half"})
	assertChallanBooks(t, w, "0", "59.00", "30.01", "30.00")
	half()
	assertChallanBooks(t, w, "0", "118.00", "60.01", "0.00")

	w.must(http.StatusNoContent, "POST", w.base+"/sales/invoices/"+first+"/cancel", map[string]any{"reason": "Wrong first half"})
	assertChallanBooks(t, w, "0", "59.00", "30.00", "30.01")
	half()
	assertChallanBooks(t, w, "0", "118.00", "60.01", "0.00")
}

// TestGodownTransferDemand checks the source godown and item together on approval.
// Two lines of one item cannot each pass against the same quantity, and two transfers
// cannot both take the last unit. Synthetic data only.
func TestGodownTransferDemand(t *testing.T) {
	w := newBillingWorld(t)
	var godowns bool
	if err := w.pool.QueryRow(t.Context(), `SELECT to_regclass('public.godowns') IS NOT NULL`).Scan(&godowns); err != nil {
		t.Fatal(err)
	}
	if !godowns {
		w.run(`CREATE TABLE godowns (
			id uuid PRIMARY KEY, company_id uuid NOT NULL, branch_id uuid NOT NULL,
			code text NOT NULL, name text NOT NULL, is_active boolean NOT NULL DEFAULT true)`)
	}
	from, to := uuid.New(), uuid.New()
	w.run(`INSERT INTO godowns (id, company_id, branch_id, code, name) VALUES ($1, $2, $3, 'GA', 'Source'), ($4, $2, $3, 'GB', 'Dest')`,
		from, w.co, w.br, to)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1", "rate": "60", "godownId": from.String()}},
	}), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	dup := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/godown-transfers", map[string]any{
		"branchId": w.br.String(), "date": w.day, "fromGodownId": from.String(), "toGodownId": to.String(),
		"lines": []map[string]any{{"itemId": w.item, "quantity": "0.6"}, {"itemId": w.item, "quantity": "0.6"}},
	}), "id")
	var dupDoc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/godown-transfers/"+dup, nil), &dupDoc); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/inventory/godown-transfers/"+dup+"/approve", map[string]any{"version": dupDoc["version"]}); st != http.StatusConflict || !strings.Contains(string(b), "godown_short") {
		t.Fatalf("two lines of one item: %d %s", st, b)
	}

	makeDraft := func() string {
		return w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/godown-transfers", map[string]any{
			"branchId": w.br.String(), "date": w.day, "fromGodownId": from.String(), "toGodownId": to.String(),
			"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
		}), "id")
	}
	first, second := makeDraft(), makeDraft()
	approve := func(id string) (int, []byte) {
		var body map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/godown-transfers/"+id, nil), &body); err != nil {
			t.Fatal(err)
		}
		return w.call("POST", w.base+"/inventory/godown-transfers/"+id+"/approve", map[string]any{"version": body["version"]})
	}
	var wg sync.WaitGroup
	results := make([]int, 2)
	bodies := make([][]byte, 2)
	ids := []string{first, second}
	for i, id := range ids {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			results[i], bodies[i] = approve(id)
		}(i, id)
	}
	wg.Wait()
	ok, refused := 0, 0
	for i, st := range results {
		switch st {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
			if !strings.Contains(string(bodies[i]), "godown_short") {
				t.Fatalf("concurrent refuse: %d %s", st, bodies[i])
			}
			refused++
		default:
			t.Fatalf("concurrent transfer: %d %s", st, bodies[i])
		}
	}
	if ok != 1 || refused != 1 {
		t.Fatalf("concurrent transfers ok=%d refused=%d", ok, refused)
	}
	var left string
	if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND godown_id = $2`, w.item, from).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "0" {
		t.Fatalf("source godown left %s", left)
	}
}

// TestChallanCancelRestoresGodown puts 2 units in one godown, dispatches 1 and cancels the challan.
// Quantity and cost return to that godown. An unassigned movement stays unassigned, and cancelling
// a godown-tagged adjustment uses the same reversal. Synthetic data only.
func TestChallanCancelRestoresGodown(t *testing.T) {
	w := newBillingWorld(t)
	var godowns bool
	if err := w.pool.QueryRow(t.Context(), `SELECT to_regclass('public.godowns') IS NOT NULL`).Scan(&godowns); err != nil {
		t.Fatal(err)
	}
	if !godowns {
		w.run(`CREATE TABLE godowns (
			id uuid PRIMARY KEY, company_id uuid NOT NULL, branch_id uuid NOT NULL,
			code text NOT NULL, name text NOT NULL, is_active boolean NOT NULL DEFAULT true)`)
	}
	godown := uuid.New()
	w.run(`INSERT INTO godowns (id, company_id, branch_id, code, name) VALUES ($1, $2, $3, 'GA', 'Source')`, godown, w.co, w.br)

	place := func(qty, rate string, godownID *uuid.UUID) string {
		t.Helper()
		line := map[string]any{"itemId": w.item, "quantity": qty, "rate": rate}
		if godownID != nil {
			line["godownId"] = godownID.String()
		}
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
			"branchId": w.br.String(), "date": w.day, "reason": "opening",
			"lines": []map[string]any{line},
		}), "id")
		var doc map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+id+"/approve", map[string]any{"version": doc["version"]})
		return id
	}
	qty := func(where string, args ...any) string {
		t.Helper()
		var n string
		if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND `+where, append([]any{w.item}, args...)...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	value := func(godownID uuid.UUID) string {
		t.Helper()
		var n string
		if err := w.pool.QueryRow(t.Context(), `SELECT to_char(COALESCE(sum(value), 0), 'FM999999990.00') FROM stock_moves WHERE item_id = $1 AND godown_id = $2`, w.item, godownID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	adj := place("2", "30", &godown)
	if qty("godown_id = $2", godown) != "2" || qty("godown_id IS NULL") != "0" || value(godown) != "60.00" {
		t.Fatalf("opening godown %s unassigned %s value %s", qty("godown_id = $2", godown), qty("godown_id IS NULL"), value(godown))
	}

	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1", "godownId": godown.String()}},
	}), "id")
	var saved map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &saved); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": saved["version"]})
	if qty("godown_id = $2", godown) != "1" || qty("true") != "1" {
		t.Fatalf("after dispatch godown %s branch %s", qty("godown_id = $2", godown), qty("true"))
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/cancel", map[string]any{})
	if qty("godown_id = $2", godown) != "2" || qty("true") != "2" || qty("godown_id IS NULL") != "0" || value(godown) != "60.00" {
		t.Fatalf("after cancel godown %s branch %s unassigned %s value %s", qty("godown_id = $2", godown), qty("true"), qty("godown_id IS NULL"), value(godown))
	}
	var reversalGodown *uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT godown_id FROM stock_moves WHERE doc_type = 'sales.delivery_challan' AND doc_id = $1 AND reversal`, ch).Scan(&reversalGodown); err != nil {
		t.Fatal(err)
	}
	if reversalGodown == nil || *reversalGodown != godown {
		t.Fatalf("challan reversal godown %v", reversalGodown)
	}

	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18", "godownId": godown.String()}},
	}), "id")
	var invoice map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &invoice); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": invoice["version"]})
	w.must(http.StatusNoContent, "POST", w.base+"/sales/invoices/"+inv+"/cancel", map[string]any{"reason": "Wrong godown sale"})
	if qty("godown_id = $2", godown) != "2" || qty("true") != "2" || qty("godown_id IS NULL") != "0" || value(godown) != "60.00" {
		t.Fatalf("invoice cancel godown %s branch %s unassigned %s value %s", qty("godown_id = $2", godown), qty("true"), qty("godown_id IS NULL"), value(godown))
	}

	w.must(http.StatusNoContent, "POST", w.base+"/inventory/adjustments/"+adj+"/cancel", map[string]any{"reason": "Undo opening"})
	if qty("godown_id = $2", godown) != "0" || qty("true") != "0" || qty("godown_id IS NULL") != "0" {
		t.Fatalf("adjustment cancel godown %s branch %s unassigned %s", qty("godown_id = $2", godown), qty("true"), qty("godown_id IS NULL"))
	}

	place("1", "40", nil)
	plain := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+plain, nil), &saved); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+plain+"/approve", map[string]any{"version": saved["version"]})
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+plain+"/cancel", map[string]any{})
	var plainGodown *uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT godown_id FROM stock_moves WHERE doc_type = 'sales.delivery_challan' AND doc_id = $1 AND reversal`, plain).Scan(&plainGodown); err != nil {
		t.Fatal(err)
	}
	if plainGodown != nil || qty("godown_id IS NULL") != "1" || qty("true") != "1" {
		t.Fatalf("unassigned reversal godown %v unassigned %s branch %s", plainGodown, qty("godown_id IS NULL"), qty("true"))
	}
}

func assertChallanBooks(t *testing.T, w *billingWorld, stock, receivable, cogs, delivered string) {
	t.Helper()
	var gotStock, gotRecv, gotCOGS, gotDel string
	if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1`, w.item).Scan(&gotStock); err != nil {
		t.Fatal(err)
	}
	bal := func(key string) string {
		t.Helper()
		var n string
		if err := w.pool.QueryRow(t.Context(), `
			SELECT to_char(COALESCE(sum(l.debit - l.credit), 0), 'FM999999990.00')
			  FROM journal_lines l
			  JOIN journal_entries e ON e.id = l.entry_id
			  JOIN accounts a ON a.id = l.account_id
			 WHERE e.company_id = $1 AND e.status IN ('posted', 'cancelled') AND a.system_key = $2`, w.co, key).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	gotRecv, gotCOGS, gotDel = bal("receivables"), bal("cogs"), bal("goods_delivered")
	if gotStock != stock || gotRecv != receivable || gotCOGS != cogs || gotDel != delivered {
		t.Fatalf("stock %s receivable %s cogs %s delivered %s, want %s %s %s %s", gotStock, gotRecv, gotCOGS, gotDel, stock, receivable, cogs, delivered)
	}
}

// TestGroupLedgerHoldContract installs the Duet hold function on a synthetic database and checks
// create and approve. A posted journal stays readable after the ledger is closed.
func TestGroupLedgerHoldContract(t *testing.T) {
	w := newBillingWorld(t)
	w.must(http.StatusOK, "GET", w.base+"/finance/accounts", nil)
	var rent, cash uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT id FROM accounts WHERE company_id = $1 AND code = '5200'`, w.co).Scan(&rent); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(t.Context(), `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co).Scan(&cash); err != nil {
		t.Fatal(err)
	}
	ledgerID := uuid.New()
	// On the combined build (#121 applied) the real group ledger tables and group_ledger_open exist:
	// close and open a real ledger through the company's scope. Before #121, a stand-in function.
	var real bool
	if err := w.pool.QueryRow(t.Context(), `SELECT to_regclass('public.group_ledgers') IS NOT NULL`).Scan(&real); err != nil {
		t.Fatal(err)
	}
	setOpen := func(open bool) {
		t.Helper()
		if real {
			w.run(`INSERT INTO company_ledger_scopes (company_id, group_ledger_id, enabled, reason) VALUES ($1, $2, $3, 'Synthetic hold check')
				ON CONFLICT (company_id, group_ledger_id) DO UPDATE SET enabled = EXCLUDED.enabled`, w.co, ledgerID, open)
			return
		}
		w.run(fmt.Sprintf(`CREATE OR REPLACE FUNCTION group_ledger_open(uuid, uuid, uuid) RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT %v $$`, open))
	}
	if real {
		w.run(`INSERT INTO group_ledgers (id, group_id, code, name, group_code, kind) VALUES ($1, $2, 'HOLDRENT', 'Hold check rent', 'indirect_expenses', 'optional')`, ledgerID, w.g)
	} else {
		w.run(`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS group_ledger_id uuid`)
	}
	setOpen(false)
	w.run(`UPDATE accounts SET group_ledger_id = $1 WHERE id = $2`, ledgerID, rent)
	journal := map[string]any{
		"branchId": w.br.String(), "date": w.day, "narration": "Closed ledger",
		"lines": []map[string]any{
			{"accountId": rent.String(), "debit": "10.00"},
			{"accountId": cash.String(), "credit": "10.00"},
		},
	}
	if st, b := w.call("POST", w.base+"/finance/journals", journal); st != http.StatusConflict || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("create on closed ledger: %d %s", st, b)
	}
	setOpen(true)
	draft := w.field(w.must(http.StatusCreated, "POST", w.base+"/finance/journals", journal), "id")
	setOpen(false)
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/journals/"+draft, nil), &doc); err != nil {
		t.Fatal(err)
	}
	edit := map[string]any{
		"branchId": w.br.String(), "date": w.day, "narration": "Closed ledger edit", "version": doc["version"],
		"lines": journal["lines"],
	}
	if st, b := w.call("PUT", w.base+"/finance/journals/"+draft, edit); st != http.StatusConflict || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("edit on closed ledger: %d %s", st, b)
	}
	if st, b := w.call("POST", w.base+"/finance/journals/"+draft+"/approve", map[string]any{"version": doc["version"]}); st != http.StatusConflict || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("approve on closed ledger: %d %s", st, b)
	}
	setOpen(true)
	w.must(http.StatusOK, "POST", w.base+"/finance/journals/"+draft+"/approve", map[string]any{"version": doc["version"]})
	setOpen(false)
	w.must(http.StatusOK, "GET", w.base+"/finance/journals/"+draft, nil)
}
