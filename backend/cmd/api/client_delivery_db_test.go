package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestClientDeliveryStockAndNotes covers godown quantity, the three negative-stock flags,
// a credit-note return that restores the source godown, a value-only note, and a billing hold.
// Synthetic data only.
func TestClientDeliveryStockAndNotes(t *testing.T) {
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

	approve := func(path, id string) {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", path+"/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", path+"/"+id+"/approve", map[string]any{"version": doc["version"]})
	}
	qty := func(where string, args ...any) string {
		t.Helper()
		var n string
		if err := w.pool.QueryRow(t.Context(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND `+where, append([]any{w.item}, args...)...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sale := func(n string) (int, []byte, string) {
		id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
			"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
			"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": n, "rate": "100", "gstRate": "18", "godownId": godown.String()}},
		}), "id")
		var inv map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &inv); err != nil {
			t.Fatal(err)
		}
		st, b := w.call("POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": inv["version"]})
		return st, b, id
	}

	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": w.item, "quantity": "2", "rate": "60", "godownId": godown.String()}},
	}), "id")
	approve(w.base+"/inventory/adjustments", adj)
	if qty("godown_id = $2", godown) != "2" {
		t.Fatalf("opening godown %s", qty("godown_id = $2", godown))
	}

	st, body, inv := sale("1")
	if st != http.StatusOK {
		t.Fatalf("sale within godown: %d %s", st, body)
	}
	if qty("godown_id = $2", godown) != "1" {
		t.Fatalf("after sale godown %s", qty("godown_id = $2", godown))
	}
	st, body, _ = sale("2")
	if st != http.StatusConflict || !strings.Contains(string(body), "godown_short") && !strings.Contains(string(body), "short_stock") {
		t.Fatalf("sale beyond godown with flags No: %d %s", st, body)
	}

	prod := uuid.New()
	w.run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_negative_stock, allow_loose_sale)
		VALUES ($1, $2, 'CDPROD', 'Synthetic product', 'goods', '8418', 18, 'NOS', 'approved', true, true)`, prod, w.g)
	w.run(`UPDATE items SET product_id = $2 WHERE id = $1`, w.item, prod)
	w.must(http.StatusNoContent, "PUT", w.base+"/admin/company/negative-stock-allowed", map[string]any{"enabled": true})
	w.must(http.StatusNoContent, "PUT", w.base+"/admin/branches/"+w.br.String()+"/negative-stock-allowed", map[string]any{"enabled": true})
	st, body, _ = sale("2")
	if st != http.StatusOK {
		t.Fatalf("sale below godown after three Yes flags: %d %s", st, body)
	}
	if qty("godown_id = $2", godown) != "-1" {
		t.Fatalf("godown after allowed negative sale %s", qty("godown_id = $2", godown))
	}

	w.must(http.StatusOK, "PUT", w.base+"/masters/products/"+prod.String()+"/negative-stock", map[string]any{"allowNegativeStock": false, "reason": "Stop below zero"})
	st, body, _ = sale("1")
	if st != http.StatusConflict {
		t.Fatalf("product flag off still allowed a stock-out: %d %s", st, body)
	}

	cn := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/credit-notes", map[string]any{
		"docId": inv, "noteDate": w.day, "reason": "return", "notes": "Synthetic return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "100"}},
	}), "id")
	approve(w.base+"/sales/credit-notes", cn)
	if qty("godown_id = $2", godown) != "0" {
		t.Fatalf("return did not restore the source godown: %s", qty("godown_id = $2", godown))
	}

	w.run(`UPDATE products SET allow_negative_stock = true WHERE id = $1`, prod)
	st, body, priced := sale("1")
	if st != http.StatusOK {
		t.Fatalf("sale for the value-only note: %d %s", st, body)
	}
	before := qty("true")
	price := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/credit-notes", map[string]any{
		"docId": priced, "noteDate": w.day, "reason": "price", "notes": "Synthetic price correction",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "10"}},
	}), "id")
	approve(w.base+"/sales/credit-notes", price)
	if qty("true") != before {
		t.Fatalf("value-only credit note moved stock: %s -> %s", before, qty("true"))
	}

	w.must(http.StatusNoContent, "PUT", w.base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Client batch hold"})
	st, body = w.call("POST", w.base+"/sales/invoices", w.invoice)
	if st != http.StatusConflict || !strings.Contains(string(body), "billing_held") {
		t.Fatalf("billing hold: %d %s", st, body)
	}
	w.must(http.StatusNoContent, "PUT", w.base+"/admin/company/billing", map[string]any{"enabled": true})

	for i := 0; i < 3; i++ {
		w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", w.invoice)
	}
	var page struct {
		Items    []any `json:"items"`
		PageSize int   `json:"pageSize"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices?pageSize=2", nil), &page); err != nil {
		t.Fatal(err)
	}
	if page.PageSize != 2 || len(page.Items) != 2 {
		t.Fatalf("invoice page size %+v", page)
	}

	var saved struct {
		Customer struct {
			Phone string `json:"phone"`
			Name  string `json:"name"`
		} `json:"customer"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+priced, nil), &saved); err != nil {
		t.Fatal(err)
	}
	custUpdated := func() string {
		t.Helper()
		var at string
		if err := w.pool.QueryRow(t.Context(), `SELECT COALESCE(updated_at::text, '') FROM customers WHERE id = $1`, w.cust).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	savedAt := custUpdated()
	w.must(http.StatusNoContent, "PUT", w.base+"/sales/customers/"+w.cust, map[string]any{
		"name": "Synthetic customer", "stateCode": "27", "creditDays": 0,
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"},
	})
	if custUpdated() != savedAt {
		t.Fatal("no-op customer save changed updatedAt")
	}
	w.must(http.StatusNoContent, "PUT", w.base+"/sales/customers/"+w.cust, map[string]any{
		"name": "Synthetic customer", "stateCode": "27", "phone": "9876543210", "creditDays": 0,
		"address": map[string]string{"line1": "1 Synthetic Road", "city": "Mumbai", "postalCode": "400001"},
	})
	if custUpdated() == savedAt {
		t.Fatal("real customer edit left updatedAt empty")
	}
	var live struct {
		Items []struct {
			ID    string `json:"id"`
			Phone string `json:"phone"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/customers?q=DICU&status=all", nil), &live); err != nil {
		t.Fatal(err)
	}
	if len(live.Items) != 1 || live.Items[0].Phone != "9876543210" {
		t.Fatalf("customer phone after edit %+v", live.Items)
	}
	var again struct {
		Customer struct {
			Phone string `json:"phone"`
		} `json:"customer"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+priced, nil), &again); err != nil {
		t.Fatal(err)
	}
	if again.Customer.Phone != saved.Customer.Phone {
		t.Fatalf("invoice customer snapshot changed: %q -> %q", saved.Customer.Phone, again.Customer.Phone)
	}
}
