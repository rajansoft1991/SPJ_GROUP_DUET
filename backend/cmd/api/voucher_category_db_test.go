package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestVoucherCategories: a disabled category holds a new independent stock document and leaves
// an earlier draft readable. A sales invoice still posts after accounting vouchers are off,
// because its books are the bill's own transaction. Synthetic data only.
func TestVoucherCategories(t *testing.T) {
	w := newBillingWorld(t)
	base := w.base
	draft := w.field(w.must(http.StatusCreated, "POST", base+"/inventory/adjustments", w.adjust), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/inventory/adjustments/"+draft, nil), &doc); err != nil {
		t.Fatal(err)
	}
	posted := w.field(w.must(http.StatusCreated, "POST", base+"/inventory/adjustments", w.adjust), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/inventory/adjustments/"+posted, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", base+"/inventory/adjustments/"+posted+"/approve", map[string]any{"version": doc["version"]})

	if st, b := w.call("PUT", base+"/admin/company/voucher-category", map[string]any{"category": "adjustment", "enabled": false}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "reason") {
		t.Fatalf("disable without reason: %d %s", st, b)
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/voucher-category", map[string]any{"category": "adjustment", "enabled": false, "reason": "Count closed"})
	before := w.count(`SELECT count(*) FROM stock_docs`)
	st, b := w.call("POST", base+"/inventory/adjustments", w.adjust)
	if st != http.StatusConflict || !strings.Contains(string(b), "category_held") || !strings.Contains(string(b), "Adjustment entries are turned off") {
		t.Fatalf("held adjustment: %d %s", st, b)
	}
	if w.count(`SELECT count(*) FROM stock_docs`) != before {
		t.Fatal("a held adjustment was written")
	}
	w.must(http.StatusOK, "GET", base+"/inventory/adjustments/"+draft, nil)
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/inventory/adjustments/"+draft, nil), &doc); err != nil {
		t.Fatal(err)
	}
	st, b = w.call("POST", base+"/inventory/adjustments/"+draft+"/approve", map[string]any{"version": doc["version"]})
	if st != http.StatusConflict || !strings.Contains(string(b), "category_held") {
		t.Fatalf("held adjustment approval: %d %s", st, b)
	}

	w.must(http.StatusNoContent, "PUT", base+"/admin/company/voucher-category", map[string]any{"category": "accounting", "enabled": false, "reason": "Close books"})
	inv := w.field(w.must(http.StatusCreated, "POST", base+"/sales/invoices", w.invoice), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": doc["version"]})
	var hold string
	if err := w.pool.QueryRow(t.Context(), `SELECT category_hold($1, $2, 'accounting')`, w.co, w.br).Scan(&hold); err != nil || !strings.Contains(hold, "Accounting vouchers are turned off") {
		t.Fatalf("accounting hold: %q %v", hold, err)
	}
}
