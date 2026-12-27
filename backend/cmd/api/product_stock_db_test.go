package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestProductStockContract: inward sees zero stock, sale hides a zero unlinked item, transfer
// hides zero, and a missing purpose is validation. Synthetic data only.
func TestProductStockContract(t *testing.T) {
	w := newBillingWorld(t)
	base := w.base + "/inventory/product-stock?branch=" + w.br.String() + "&asOf=" + w.day
	if st, b := w.call("GET", base+"&purpose=sale", nil); st != http.StatusOK || !strings.Contains(string(b), `"rows":[]`) {
		t.Fatalf("sale before stock: %d %s", st, b)
	}
	var inward struct {
		Rows []struct {
			ItemCode string `json:"itemCode"`
			Quantity string `json:"quantity"`
			Linked   bool   `json:"linked"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"&purpose=inward", nil), &inward); err != nil {
		t.Fatal(err)
	}
	if len(inward.Rows) != 1 || inward.Rows[0].ItemCode != "BHITEM" || inward.Rows[0].Quantity != "0" || inward.Rows[0].Linked {
		t.Fatalf("inward zero: %+v", inward.Rows)
	}
	if st, b := w.call("GET", base, nil); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "purpose") {
		t.Fatalf("missing purpose: %d %s", st, b)
	}

	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", w.adjust), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})
	if st, b := w.call("GET", base+"&purpose=sale", nil); st != http.StatusOK || !strings.Contains(string(b), `"quantity":"2"`) {
		t.Fatalf("sale after stock: %d %s", st, b)
	}
	if st, b := w.call("GET", base+"&purpose=transfer", nil); st != http.StatusOK || !strings.Contains(string(b), `"quantity":"2"`) {
		t.Fatalf("transfer after stock: %d %s", st, b)
	}
	godown := w.base + "/inventory/godown-stock?branch=" + w.br.String() + "&asOf=" + w.day
	if st, b := w.call("GET", godown, nil); st != http.StatusOK || !strings.Contains(string(b), `"unassigned":true`) || !strings.Contains(string(b), `"quantity":"2"`) {
		t.Fatalf("godown stock: %d %s", st, b)
	}
	if st, b := w.call("GET", w.base+"/inventory/godown-stock?asOf="+w.day, nil); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "branch") {
		t.Fatalf("godown stock without branch: %d %s", st, b)
	}
}
