package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestNegativeStockFlags: an unlinked item stays blocked. Two counters selling 6 each against
// 10 cannot both post when negative stock is No. With the three Yes flags and the seeded
// branch Type, one of the two concurrent sales may take the branch below zero and the other
// still sees the committed balance. Synthetic data only.
func TestNegativeStockFlags(t *testing.T) {
	w := newBillingWorld(t)
	base := w.base
	adj := w.field(w.must(http.StatusCreated, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": w.br.String(), "date": w.day, "reason": "opening",
		"lines": []map[string]any{{"itemId": w.item, "quantity": "10", "rate": "60"}},
	}), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	sale := func(qty string) (int, []byte) {
		id := w.field(w.must(http.StatusCreated, "POST", base+"/sales/invoices", map[string]any{
			"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day,
			"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": qty, "rate": "100", "gstRate": "18"}},
		}), "id")
		var inv map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/sales/invoices/"+id, nil), &inv); err != nil {
			t.Fatal(err)
		}
		return w.call("POST", base+"/sales/invoices/"+id+"/approve", map[string]any{"version": inv["version"]})
	}

	if st, b := sale("11"); st != http.StatusConflict {
		t.Fatalf("unlinked item below zero: %d %s", st, b)
	}

	var wg sync.WaitGroup
	results := make([]int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, _ := sale("6")
			results[i] = st
		}(i)
	}
	wg.Wait()
	ok, short := 0, 0
	for _, st := range results {
		if st == http.StatusOK {
			ok++
		}
		if st == http.StatusConflict {
			short++
		}
	}
	if ok != 1 || short != 1 {
		t.Fatalf("two counters against 10 with flags No: %v", results)
	}

	prod := uuid.New()
	w.run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_negative_stock, allow_loose_sale)
		VALUES ($1, $2, 'NFPROD', 'Synthetic product', 'goods', '8418', 18, 'NOS', 'approved', true, true)`, prod, w.g)
	w.run(`UPDATE items SET product_id = $2 WHERE id = $1`, w.item, prod)
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/negative-stock-allowed", map[string]any{"enabled": true})
	w.must(http.StatusNoContent, "PUT", base+"/admin/branches/"+w.br.String()+"/negative-stock-allowed", map[string]any{"enabled": true})
	if st, b := sale("6"); st != http.StatusOK {
		t.Fatalf("sale after three Yes flags: %d %s", st, b)
	}
}
