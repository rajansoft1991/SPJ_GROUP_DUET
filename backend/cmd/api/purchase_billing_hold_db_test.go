package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestPurchaseBillingHold: Company and Branch All Billing hold purchase bill create, edit,
// approval, CSV import and purchase-order conversion. Product Stop Billing does not hold intake.
// A retry of a conversion already made still returns that bill. Synthetic data only.
func TestPurchaseBillingHold(t *testing.T) {
	w := newBillingWorld(t)
	base := w.base
	bills := func() int { return w.count(`SELECT count(*) FROM purchase_bills`) }
	held := func(st int, b []byte, want string) {
		t.Helper()
		if st != http.StatusConflict || !strings.Contains(string(b), "billing_held") || !strings.Contains(string(b), want) {
			t.Fatalf("want a billing hold naming %q: %d %s", want, st, b)
		}
	}
	bill := func(inv string) map[string]any {
		b := map[string]any{}
		for k, v := range w.bill {
			b[k] = v
		}
		b["supplierInvoiceNo"] = inv
		return b
	}

	draft := w.field(w.must(http.StatusCreated, "POST", base+"/purchase/bills", bill("DISI1")), "id")
	posted := w.field(w.must(http.StatusCreated, "POST", base+"/purchase/bills", bill("DISI2")), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/purchase/bills/"+posted, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", base+"/purchase/bills/"+posted+"/approve", map[string]any{"version": doc["version"]})

	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	before := bills()
	st, b := w.call("POST", base+"/purchase/bills", bill("DISI3"))
	held(st, b, "Billing is turned off for")
	if bills() != before {
		t.Fatal("a held purchase bill was written")
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/purchase/bills/"+draft, nil), &doc); err != nil {
		t.Fatal(err)
	}
	st, b = w.call("POST", base+"/purchase/bills/"+draft+"/approve", map[string]any{"version": doc["version"]})
	held(st, b, "Billing is turned off for")
	edit := bill("DISI1")
	edit["version"] = doc["version"]
	st, b = w.call("PUT", base+"/purchase/bills/"+draft, edit)
	held(st, b, "Billing is turned off for")
	w.must(http.StatusOK, "GET", base+"/purchase/bills/"+posted, nil)
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})

	w.must(http.StatusNoContent, "PUT", base+"/admin/branches/"+w.br.String()+"/billing", map[string]any{"enabled": false, "reason": "Stock count"})
	st, b = w.call("POST", base+"/purchase/bills", bill("DISI4"))
	held(st, b, "Billing is turned off at Identity branch")
	w.must(http.StatusNoContent, "PUT", base+"/admin/branches/"+w.br.String()+"/billing", map[string]any{"enabled": true})

	prod := uuid.New()
	w.run(`INSERT INTO products (id, group_id, code, name, kind, hsn_code, gst_rate, unit_code, approval_status, allow_loose_sale) VALUES ($1, $2, 'PHPROD', 'Synthetic product', 'goods', '8418', 18, 'NOS', 'approved', true)`, prod, w.g)
	w.run(`UPDATE items SET product_id = $2 WHERE id = $1`, w.item, prod)
	w.must(http.StatusOK, "PUT", base+"/masters/products/"+prod.String()+"/billing", map[string]any{"stopBilling": true, "reason": "Recall"})
	w.must(http.StatusCreated, "POST", base+"/purchase/bills", bill("DISI5"))
	w.must(http.StatusOK, "PUT", base+"/masters/products/"+prod.String()+"/billing", map[string]any{"stopBilling": false})

	po := w.field(w.must(http.StatusCreated, "POST", base+"/purchase/orders", w.purchaseOrder), "id")
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", base+"/purchase/orders/"+po, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", base+"/purchase/orders/"+po+"/approve", map[string]any{"version": doc["version"]})
	conv := map[string]any{"documentDate": w.day, "supplierInvoiceNo": "DISI6", "supplierInvoiceDate": w.day}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	before = bills()
	st, b = w.call("POST", base+"/purchase/orders/"+po+"/convert", conv)
	held(st, b, "Billing is turned off for")
	if bills() != before {
		t.Fatal("a held purchase conversion wrote a bill")
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})
	made := w.field(w.must(http.StatusCreated, "POST", base+"/purchase/orders/"+po+"/convert", conv), "id")
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	st, b = w.call("POST", base+"/purchase/orders/"+po+"/convert", conv)
	if st != http.StatusOK || w.field(b, "id") != made {
		t.Fatalf("retry of a conversion already made: %d %s", st, b)
	}
	if w.count(`SELECT count(*) FROM purchase_bills WHERE order_id = '`+po+`'`) != 1 {
		t.Fatal("a convert retry wrote a second bill")
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})

	csv := "Bill key,Branch code,Supplier code,Supplier GSTIN,Supplier invoice no,Supplier invoice date,Bill date,Due date,Place of supply,Reverse charge,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1,DIBR,DISU,,DISI7," + w.day + "," + w.day + ",,27,N,,,BHITEM,,,1,NOS,60,0,0\n"
	imp := func() (int, []byte) {
		return w.callH("POST", base+"/purchase/bills/import", map[string]any{"csv": csv, "commit": true}, map[string]string{"X-Fiscal-Year": "2627", "Idempotency-Key": uuid.NewString()})
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": false, "reason": "Audit week"})
	before = bills()
	if st, b := imp(); st != http.StatusOK || !strings.Contains(string(b), `"committed":false`) || !strings.Contains(string(b), "Billing is turned off for") {
		t.Fatalf("held purchase CSV import: %d %s", st, b)
	}
	if bills() != before {
		t.Fatal("a held purchase CSV import wrote a bill")
	}
	w.must(http.StatusNoContent, "PUT", base+"/admin/company/billing", map[string]any{"enabled": true})
	if st, b := imp(); st != http.StatusOK || !strings.Contains(string(b), `"committed":true`) {
		t.Fatalf("purchase CSV import with billing on: %d %s", st, b)
	}
}
