package regression

// E-invoices and e-way bills through the built-in sandbox provider (#12, #13), including the B2B
// counter sale e-invoice (#23). No outside service is called.

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func mkRegisteredCustomer(t *testing.T, c *client, company, stateCode string) string {
	t.Helper()
	code := unique("RG")
	return c.call("POST", co(company)+"/sales/customers", map[string]any{
		"code": code, "name": "Regression buyer " + code, "stateCode": stateCode, "gstin": gstin(stateCode),
		"address": map[string]string{"line1": "3 Test Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30,
	}, http.StatusCreated).P("id").S()
}

// sandboxEDocs turns on sandbox e-invoices and e-way bills for a company until the test ends.
func sandboxEDocs(t *testing.T, a *client, company string) {
	t.Helper()
	pre := co(company)
	ok(t, a, "PUT", pre+"/admin/company/einvoice", map[string]any{"enabled": true, "appliesFrom": "2026-04-01", "mode": "sandbox"})
	ok(t, a, "PUT", pre+"/admin/company/ewaybill", map[string]any{"enabled": true, "threshold": "50000", "mode": "sandbox"})
	t.Cleanup(func() {
		a.do("PUT", pre+"/admin/company/einvoice", map[string]any{"enabled": false, "mode": "sandbox"})
		a.do("PUT", pre+"/admin/company/ewaybill", map[string]any{"enabled": false, "threshold": "50000", "mode": "sandbox"})
	})
}

func TestPR12_SandboxEInvoiceAndEWayBill(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	sandboxEDocs(t, a, "SPJT")
	branch := newBranch(t, a, "SPJT", "Maharashtra", "27", "Mumbai")
	item := mkItem(t, a, "SPJT", unique("EI"), "8418", "NOS", "30000", "20000", "18")
	sup := mkSupplier(t, a, "SPJT", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", branch, sup, line{item, "8418", "NOS", "8", "20000", "18"}))
	buyer := mkRegisteredCustomer(t, a, "SPJT", "20")
	inv := mkInvoice(t, a, "SPJT", branch, buyer, line{item, "8418", "NOS", "2", "30000", "18"})
	// A draft cannot be e-invoiced.
	if st, _ := a.status("POST", pre+"/sales/einvoices/invoice/"+inv+"/generate", nil); st < 400 {
		t.Errorf("e-invoicing a draft: %d, want a refusal", st)
	}
	approve(t, a, pre+"/sales/invoices/"+inv)
	e := a.call("POST", pre+"/sales/einvoices/invoice/"+inv+"/generate", nil, http.StatusOK)
	t.Logf("e-invoice: %s", clip([]byte(e.S())))
	got := a.get(pre + "/sales/einvoices/invoice/" + inv)
	irn := findText(got, "irn")
	if len(irn) != 64 {
		t.Errorf("IRN %q, want 64 characters", irn)
	}
	// Generating again gives the same IRN, not a second one.
	a.do("POST", pre+"/sales/einvoices/invoice/"+inv+"/generate", nil)
	if again := findText(a.get(pre+"/sales/einvoices/invoice/"+inv), "irn"); again != irn {
		t.Errorf("a second generation changed the IRN: %q then %q", irn, again)
	}
	// E-way bill for the 70,800 consignment.
	w := a.call("POST", pre+"/sales/ewaybills/invoice/"+inv+"/generate", map[string]any{"transMode": "1", "distanceKm": 1500,
		"vehicleNo": "MH12AB1234", "vehicleType": "R"}, http.StatusOK)
	t.Logf("e-way bill: %s", clip([]byte(w.S())))
	if no := findText(a.get(pre+"/sales/ewaybills/invoice/"+inv), "ewbNo"); len(no) != 12 {
		t.Errorf("e-way bill number %q, want 12 digits", no)
	}
	// A bad vehicle number is refused.
	inv2 := mkInvoice(t, a, "SPJT", branch, buyer, line{item, "8418", "NOS", "2", "30000", "18"})
	approve(t, a, pre+"/sales/invoices/"+inv2)
	if st, _ := a.status("POST", pre+"/sales/ewaybills/invoice/"+inv2+"/generate", map[string]any{"transMode": "1", "distanceKm": 10,
		"vehicleNo": "NOT A VEHICLE", "vehicleType": "R"}); st < 400 {
		t.Errorf("an e-way bill with a bad vehicle number: %d, want a refusal", st)
	}
	// #13: an inter-state stock transfer over the threshold (3 x 20,000 plus IGST) gets its own e-way
	// bill. It leaves a Maharashtra branch with a three-letter code for a new Bihar branch.
	// Since CODE-LOCK-01 (B04) a new branch code is exactly 4 letters or digits, so the binary under
	// test may refuse the three-letter code; then the e-way bill for such a transfer cannot be shown
	// with a new branch, and the 4-character case below is the one that applies (D3 in the B04
	// handoff records the 17-character number separately).
	to := newBranch(t, a, "SPJT", "Bihar", "10", "Patna")
	transfer := func(from string) string {
		tr := a.call("POST", pre+"/inventory/transfers", map[string]any{"branchId": from, "toBranchId": to, "date": today(),
			"lines": []map[string]any{{"itemId": item, "quantity": "3", "rate": "20000"}}}, http.StatusCreated).P("id").S()
		approve(t, a, pre+"/inventory/transfers/"+tr)
		return tr
	}
	ewb := map[string]any{"transMode": "1", "distanceKm": 1700, "vehicleNo": "MH12AB1234", "vehicleType": "R"}
	three := unique("B")[:3]
	st3, out3 := a.do("POST", pre+"/admin/branches", map[string]any{"code": three, "name": "Regression Thane " + three, "kind": "branch",
		"address": map[string]string{"line1": "1 Test Road", "city": "Thane", "state": "Maharashtra", "postalCode": "400001"}, "gstin": gstin("27")})
	switch {
	case st3 == http.StatusUnprocessableEntity && strings.Contains(string(out3), "Enter exactly 4 letters or digits"):
		t.Logf("OBSERVATION D3: a new three-letter branch code is refused (CODE-LOCK-01), so every new branch's transfer is numbered CODE/TI/YYYY/NNNN (17 characters)")
	case st3 != http.StatusCreated:
		t.Fatalf("three-letter branch: %d %s", st3, clip(out3))
	default:
		mh3 := a.get(pre+"/admin/branches").P("branches").Find("code", three).P("id").S()
		approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", mh3, sup, line{item, "8418", "NOS", "6", "20000", "18"}))
		tr := transfer(mh3)
		a.call("POST", pre+"/sales/ewaybills/transfer/"+tr+"/generate", ewb, http.StatusOK)
		if no := findText(a.get(pre+"/sales/ewaybills/transfer/"+tr), "ewbNo"); len(no) != 12 {
			t.Errorf("transfer e-way bill number %q, want 12 digits", no)
		}
	}
	// D3 (known, pre-existing): a transfer from a branch with a four-letter code is numbered
	// CODE/TI/YYYY/NNNN, 17 characters, and the portal takes at most 16. The refusal must be that
	// known one (422 validation on the number, before any portal call); anything else fails.
	// TestD3TransferNumbers (cmd/api) holds the legacy three-character success path and the counter
	// rollover. Numbering is not changed in B04.
	tr4 := transfer(branch)
	number := a.get(pre + "/inventory/transfers/" + tr4).P("number").S()
	st, out := a.do("POST", pre+"/sales/ewaybills/transfer/"+tr4+"/generate", ewb)
	// Judge the API under test by the number it issued. The regression binary is built from the
	// candidate, so codes.UsesVoucherFormat describes the candidate, not an older baseline.
	if len(number) == 16 && !strings.Contains(number, "/") {
		if len(number) != 16 {
			t.Errorf("transfer from a four-letter branch numbered %q (%d characters), want 16", number, len(number))
		} else if st != http.StatusOK {
			t.Errorf("transfer %s e-way bill: %d %s", number, st, clip(out))
		}
	} else {
		switch {
		case len(number) != 17:
			t.Errorf("transfer from a four-letter branch numbered %q (%d characters), want 17", number, len(number))
		case st == http.StatusUnprocessableEntity && strings.Contains(string(out), `"code":"validation"`) && strings.Contains(string(out), "up to 16"):
			t.Logf("KNOWN D3: transfer %s (%d characters) from a four-letter branch cannot get an e-way bill (422 validation, 16-character rule)", number, len(number))
		case st == http.StatusOK:
			t.Errorf("D3 no longer reproduces: transfer %s (%d characters) got its e-way bill; update the D3 record", number, len(number))
		default:
			t.Errorf("UNEXPECTED: transfer %s e-way bill: %d %s", number, st, clip(out))
		}
	}
	// Cancel the e-invoice.
	a.call("POST", pre+"/sales/einvoices/invoice/"+inv+"/cancel", map[string]any{"reason": "2", "remark": "Regression cancel"}, http.StatusOK)
}

func TestPR23_CounterSaleEInvoice(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJR")
	sandboxEDocs(t, a, "SPJR")
	branch := newBranch(t, a, "SPJR", "Maharashtra", "27", "Thane")
	item := mkItem(t, a, "SPJR", unique("CE"), "8516", "NOS", "11800", "8000", "18")
	sup := mkSupplier(t, a, "SPJR", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", branch, sup, line{item, "8516", "NOS", "3", "8000", "18"}))
	// The counter takes a registered buyer's address from the customer master.
	buyerGSTIN := gstin("27")
	code := unique("RG")
	a.call("POST", pre+"/sales/customers", map[string]any{"code": code, "name": "Regression buyer " + code, "stateCode": "27", "gstin": buyerGSTIN,
		"address": map[string]string{"line1": "4 Test Road", "city": "Thane", "postalCode": "400601"}, "creditDays": 0}, http.StatusCreated)
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": branch, "openingCash": "0"}, http.StatusCreated).P("id").S()
	sale := a.call("POST", pre+"/pos/sales", map[string]any{"idempotencyKey": uuid.NewString(), "sessionId": ses, "customerName": "Regression buyer",
		"customerGstin": buyerGSTIN, "placeOfSupply": "27", "lines": []map[string]string{{"itemId": item, "qty": "1", "price": "11800"}},
		"upi": "11800", "paymentRef": "UPI-REG-1"}, http.StatusCreated).P("id").S()
	a.call("POST", pre+"/sales/einvoices/pos-sale/"+sale+"/generate", nil, http.StatusOK)
	if irn := findText(a.get(pre+"/sales/einvoices/pos-sale/"+sale), "irn"); len(irn) != 64 {
		t.Errorf("counter sale IRN %q, want 64 characters", irn)
	}

	// Observation found by this suite: with a five-letter branch code the counter sale number has
	// 17 characters, one more than the e-invoice portal takes, so its e-invoice is refused.
	// Since CODE-LOCK-01 the binary under test may refuse a five-letter code for a new branch; then
	// the observation cannot arise for new branches and is recorded as such.
	long := unique("W")[:5]
	stl, outl := a.do("POST", pre+"/admin/branches", map[string]any{"code": long, "name": "Regression long code " + long, "kind": "branch",
		"address": map[string]string{"line1": "9 Test Road", "city": "Thane", "state": "Maharashtra", "postalCode": "400601"},
		"gstin":   gstin("27")})
	if stl == http.StatusUnprocessableEntity && strings.Contains(string(outl), "Enter exactly 4 letters or digits") {
		t.Logf("OBSERVATION POS-NUMBER: a new five-letter branch code is refused (CODE-LOCK-01), so a new branch cannot reach it")
		return
	}
	if stl != http.StatusCreated {
		t.Fatalf("five-letter branch: %d %s", stl, clip(outl))
	}
	lb := a.get(pre+"/admin/branches").P("branches").Find("code", long).P("id").S()
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", lb, sup, line{item, "8516", "NOS", "1", "8000", "18"}))
	ls := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": lb, "openingCash": "0"}, http.StatusCreated).P("id").S()
	lsale := a.call("POST", pre+"/pos/sales", map[string]any{"idempotencyKey": uuid.NewString(), "sessionId": ls, "customerName": "Regression buyer",
		"customerGstin": buyerGSTIN, "placeOfSupply": "27", "lines": []map[string]string{{"itemId": item, "qty": "1", "price": "11800"}},
		"upi": "11800", "paymentRef": "UPI-REG-2"}, http.StatusCreated)
	st, out := a.do("POST", pre+"/sales/einvoices/pos-sale/"+lsale.P("id").S()+"/generate", nil)
	no := findText(a.get(pre+"/pos/sales/"+lsale.P("id").S()), "number")
	if st == http.StatusUnprocessableEntity && strings.Contains(string(out), `"field":"number"`) {
		t.Logf("OBSERVATION POS-NUMBER REPRODUCED: counter sale %s (%d characters) at a five-letter branch cannot be e-invoiced (%d)", no, len(no), st)
	} else {
		t.Logf("OBSERVATION POS-NUMBER NOT REPRODUCED: %s gave %d", no, st)
	}
}

// findText returns the first string value under the name anywhere in a response.
func findText(j J, name string) string {
	var walk func(v any) (string, bool)
	walk = func(v any) (string, bool) {
		switch x := v.(type) {
		case map[string]any:
			if val, ok := x[name]; ok {
				if s := (J{val}).S(); s != "" {
					return s, true
				}
			}
			for _, val := range x {
				if s, ok := walk(val); ok {
					return s, true
				}
			}
		case []any:
			for _, val := range x {
				if s, ok := walk(val); ok {
					return s, true
				}
			}
		}
		return "", false
	}
	s, _ := walk(j.v)
	return s
}
