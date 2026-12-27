package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestSalesOrderConvertBillingHold is the DUET-FIX-02 proof for gap 2: converting an approved sales
// order into a sales invoice checks Company All Billing, Branch All Billing and Product Stop Billing
// before the draft is made, so a hold writes no invoice row. A retry of a conversion already made
// still returns that same invoice. Synthetic data only.
func TestSalesOrderConvertBillingHold(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	base, br := w.base, w.br.String()
	invoices := func() int { return w.count(`SELECT count(*) FROM sales_invoices`) }
	held := func(st int, b []byte, want string) {
		t.Helper()
		if st != http.StatusConflict || !strings.Contains(string(b), "billing_held") || !strings.Contains(string(b), want) {
			t.Fatalf("want a billing hold naming %q: %d %s", want, st, b)
		}
	}
	order := func() string {
		t.Helper()
		id := w.field(w.must(http.StatusCreated, "POST", base+"/sales/orders", w.salesOrder), "id")
		var doc map[string]any
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/sales/orders/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", base+"/sales/orders/"+id+"/approve", map[string]any{"version": doc["version"]})
		return id
	}
	convert := map[string]any{"documentDate": w.day}
	conv := func(id string) (int, []byte) { return w.call("POST", base+"/sales/orders/"+id+"/convert", convert) }

	// Company All Billing off: no invoice row, and the order stays open for a later conversion.
	so1 := order()
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	before := invoices()
	st, b := conv(so1)
	held(st, b, "Billing is turned off for")
	if invoices() != before || w.count(`SELECT count(*) FROM sales_invoices WHERE order_id = '`+so1+`'`) != 0 {
		t.Fatal("a held conversion wrote an invoice")
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})
	inv := w.field(w.must(http.StatusCreated, "POST", base+"/sales/orders/"+so1+"/convert", convert), "id")

	// A retry of that conversion returns the same draft, even while billing is held again: it makes
	// no new invoice, and the draft itself still meets the hold when it is approved.
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	if again := w.field(w.must(http.StatusOK, "POST", base+"/sales/orders/"+so1+"/convert", convert), "id"); again != inv {
		t.Fatalf("convert retry: %s, want %s", again, inv)
	}
	if w.count(`SELECT count(*) FROM sales_invoices WHERE order_id = '`+so1+`'`) != 1 {
		t.Fatal("a convert retry wrote a second invoice")
	}
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/sales/invoices/"+inv, nil), &doc); err != nil {
		t.Fatal(err)
	}
	st, b = w.call("POST", base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": doc["version"]})
	held(st, b, "Billing is turned off for")
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})

	// Branch All Billing off holds a conversion at that branch.
	so2 := order()
	w.must(http.StatusNoContent, "PUT", base+"/admin/branches/"+br+"/billing", map[string]any{"enabled": false, "reason": "Stock count"})
	before = invoices()
	st, b = conv(so2)
	held(st, b, "Billing is turned off at Identity branch")
	if invoices() != before {
		t.Fatal("a held conversion wrote an invoice")
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/branches/"+br+"/billing", map[string]any{"enabled": true})

	// Product Stop Billing on the order's linked product holds the conversion.
	so3 := order()
	prod := uuid.New()
	w.run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_loose_sale) VALUES ($1, $2, 'SOPROD', 'Synthetic product', 'goods', '8418', 18, 'NOS', 'approved', true)`, prod, w.g)
	func() {
		c, err := w.pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
		tx, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE items SET product_id = $1 WHERE id = $2`, prod, w.item); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}()
	w.must(http.StatusOK, "PUT", base+"/masters/products/"+prod.String()+"/billing", map[string]any{"stopBilling": true, "reason": "Recall"})
	before = invoices()
	st, b = conv(so3)
	held(st, b, "Synthetic product: billing of this product is stopped")
	if invoices() != before {
		t.Fatal("a held conversion wrote an invoice")
	}
	w.must(http.StatusOK, "PUT", base+"/masters/products/"+prod.String()+"/billing", map[string]any{"stopBilling": false})

	// CSV import is held the same way and keeps nothing; it imports once billing is on again.
	csv := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1,DIBR,DICU,," + w.day + ",,,,fix02,BHITEM,,,1,,,,\n"
	imp := func() (int, []byte) {
		return w.callH("POST", base+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, map[string]string{"X-Fiscal-Year": "2627", "Idempotency-Key": uuid.NewString()})
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	before = invoices()
	if st, b := imp(); st != http.StatusOK || !strings.Contains(string(b), `"committed":false`) || !strings.Contains(string(b), "Billing is turned off for") {
		t.Fatalf("held CSV import: %d %s", st, b)
	}
	if invoices() != before {
		t.Fatal("a held CSV import wrote an invoice")
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})
	if st, b := imp(); st != http.StatusOK || !strings.Contains(string(b), `"committed":true`) {
		t.Fatalf("CSV import with billing on: %d %s", st, b)
	}

	// With every switch on again, the held orders convert, and a direct invoice is unchanged.
	w.must(http.StatusCreated, "POST", base+"/sales/orders/"+so2+"/convert", convert)
	w.must(http.StatusCreated, "POST", base+"/sales/orders/"+so3+"/convert", convert)
	w.must(http.StatusCreated, "POST", base+"/sales/invoices", w.invoice)
}
