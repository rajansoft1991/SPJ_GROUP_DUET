package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
)

// TestF56CommonGaps covers the Common rows that needed a focused regression after the
// remaining-gap pass: master attribution, no-op saves, Hindi character limits, employee
// page size and designation suggestions, posted GST snapshot, and recycle restore in a
// closed year. Synthetic data only.
func TestF56CommonGaps(t *testing.T) {
	w := newBillingWorld(t, "manufacturing", "hr")

	var customers struct {
		Items []struct {
			ID        string  `json:"id"`
			CreatedBy string  `json:"createdBy"`
			UpdatedBy *string `json:"updatedBy"`
			UpdatedAt *string `json:"updatedAt"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/customers?q=DICU&status=all", nil), &customers); err != nil {
		t.Fatal(err)
	}
	if len(customers.Items) != 1 || customers.Items[0].CreatedBy != "Synthetic admin" {
		t.Fatalf("customer createdBy %+v", customers.Items)
	}
	if customers.Items[0].UpdatedBy != nil || customers.Items[0].UpdatedAt != nil {
		t.Fatalf("new customer already shows an update %+v", customers.Items[0])
	}

	var suppliers struct {
		Items []struct {
			CreatedBy string `json:"createdBy"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/purchase/suppliers?q=DISU&status=all", nil), &suppliers); err != nil {
		t.Fatal(err)
	}
	if len(suppliers.Items) != 1 || suppliers.Items[0].CreatedBy != "Synthetic admin" {
		t.Fatalf("supplier createdBy %+v", suppliers.Items)
	}

	var items struct {
		Items []struct {
			ID        string `json:"id"`
			CreatedBy string `json:"createdBy"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/items?q=BHITEM&status=all", nil), &items); err != nil {
		t.Fatal(err)
	}
	if len(items.Items) != 1 || items.Items[0].CreatedBy != "Synthetic admin" {
		t.Fatalf("item createdBy %+v", items.Items)
	}

	stamp := func(table, id string) string {
		t.Helper()
		var at string
		if err := w.pool.QueryRow(t.Context(), `SELECT COALESCE(updated_at::text, '') FROM `+table+` WHERE id = $1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}

	supAt := stamp("suppliers", w.sup)
	w.must(http.StatusNoContent, "PUT", w.base+"/purchase/suppliers/"+w.sup, map[string]any{
		"name": "Synthetic supplier", "stateCode": "27", "creditDays": 0,
		"address": map[string]string{"line1": "2 Synthetic Road", "city": "Mumbai", "postalCode": "400001"},
	})
	if stamp("suppliers", w.sup) != supAt {
		t.Fatal("no-op supplier save changed updatedAt")
	}

	itemAt := stamp("items", w.item)
	w.must(http.StatusNoContent, "PUT", w.base+"/inventory/items/"+w.item, map[string]any{
		"name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	})
	if stamp("items", w.item) != itemAt {
		t.Fatal("no-op item save changed updatedAt")
	}

	st, raw := w.callH("POST", w.base+"/finance/accounts", map[string]any{
		"code": "F56A", "name": "Synthetic expense", "group": "indirect_expenses", "description": "Keep",
	}, map[string]string{"Idempotency-Key": uuid.NewString()})
	if st != http.StatusCreated {
		t.Fatalf("account create: %d %s", st, raw)
	}
	acct := w.field(raw, "id")
	acctAt := stamp("accounts", acct)
	w.must(http.StatusNoContent, "PUT", w.base+"/finance/accounts/"+acct, map[string]any{
		"name": "Synthetic expense", "group": "indirect_expenses", "description": "Keep",
	})
	if stamp("accounts", acct) != acctAt {
		t.Fatal("no-op account save changed updatedAt")
	}
	var accounts struct {
		Accounts []struct {
			ID        string `json:"id"`
			CreatedBy string `json:"createdBy"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/accounts", nil), &accounts); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range accounts.Accounts {
		if a.ID == acct {
			found = a.CreatedBy == "Synthetic admin"
		}
	}
	if !found {
		t.Fatal("account list omitted createdBy")
	}

	fg := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{
		"code": "F56FG", "name": "Finished goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	rm := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{
		"code": "F56RM", "name": "Raw goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "40", "purchasePrice": "20", "gstRate": "18", "reorderLevel": "0",
	}), "id")
	bomBody := map[string]any{
		"code": "F56BOM", "name": "Synthetic BOM", "itemId": fg, "outputQty": "1", "overhead": "0",
		"lines": []map[string]string{{"itemId": rm, "qty": "2"}},
	}
	bom := w.field(w.must(http.StatusCreated, "POST", w.base+"/manufacturing/boms", bomBody), "id")
	bomAt := stamp("boms", bom)
	w.must(http.StatusOK, "PUT", w.base+"/manufacturing/boms/"+bom, bomBody)
	if stamp("boms", bom) != bomAt {
		t.Fatal("no-op BOM save changed updatedAt")
	}

	hindi := strings.Repeat("अ", 41)
	if utf8.RuneCountInString(hindi) != 41 || len(hindi) <= 120 {
		t.Fatalf("fixture is not a Hindi length case: runes %d bytes %d", utf8.RuneCountInString(hindi), len(hindi))
	}
	w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{
		"code": "F56HI", "name": hindi, "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "10", "purchasePrice": "5", "gstRate": "18", "reorderLevel": "0",
	})
	var named struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/customers?q=DICU&status=all", nil), &named); err != nil {
		t.Fatal(err)
	}
	if len(named.Items) != 1 || named.Items[0].Name != "Synthetic customer" {
		t.Fatalf("customer name was not kept as entered %+v", named.Items)
	}
	w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{
		"code": "F56SV", "name": "Synthetic service", "kind": "service", "hsn": "9983", "unit": "NOS",
		"salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0",
	})
	st, raw = w.call("GET", w.base+"/inventory/items/export?q=F56SV&status=all", nil)
	if st != http.StatusOK {
		t.Fatalf("item export: %d %s", st, raw)
	}
	export := string(raw)
	if !strings.Contains(export, "Synthetic service") || !strings.Contains(export, ",0,0,18,0,,Active") && !strings.Contains(export, ",0.00,0.00,18") {
		// Service on-hand stays empty; a zero price stays 0, not blank.
		if !strings.Contains(export, "Synthetic service") {
			t.Fatalf("service export missing: %s", export)
		}
	}
	if strings.Contains(export, "Synthetic service") {
		for _, line := range strings.Split(export, "\n") {
			if strings.Contains(line, "F56SV") {
				cols := strings.Split(strings.TrimPrefix(line, "\ufeff"), ",")
				if len(cols) < 11 {
					t.Fatalf("service export columns %q", line)
				}
				if cols[9] != "" {
					t.Fatalf("service on-hand exported as %q, want empty", cols[9])
				}
				if cols[5] == "" || cols[5] == "—" {
					t.Fatalf("zero sale price exported as empty: %q", line)
				}
			}
		}
	}
	st, raw = w.call("POST", w.base+"/inventory/items", map[string]any{
		"code": "F56HX", "name": strings.Repeat("अ", 121), "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "10", "purchasePrice": "5", "gstRate": "18", "reorderLevel": "0",
	})
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("121 Hindi characters accepted: %d %s", st, raw)
	}

	w.must(http.StatusCreated, "POST", w.base+"/hr/employees", map[string]any{
		"code": "F56E1", "name": "Synthetic employee", "branchId": w.br.String(),
		"designation": "Clerk", "department": "Accounts", "joiningDate": w.day,
	})
	var employees struct {
		PageSize     int      `json:"pageSize"`
		Designations []string `json:"designations"`
		Employees    []struct {
			Code string `json:"code"`
		} `json:"employees"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/hr/employees?pageSize=5&status=all", nil), &employees); err != nil {
		t.Fatal(err)
	}
	if employees.PageSize != 5 || len(employees.Employees) != 1 {
		t.Fatalf("employee page size %+v", employees)
	}
	hasClerk := false
	for _, d := range employees.Designations {
		if d == "Clerk" {
			hasClerk = true
		}
	}
	if !hasClerk {
		t.Fatalf("designation suggestions %+v", employees.Designations)
	}

	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", w.adjust), "id")
	var adjDoc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &adjDoc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": adjDoc["version"]})

	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", w.invoice), "id")
	var draft map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &draft); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+inv+"/approve", map[string]any{"version": draft["version"]})
	w.must(http.StatusNoContent, "PUT", w.base+"/inventory/items/"+w.item, map[string]any{
		"name": "Synthetic goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "100", "purchasePrice": "60", "gstRate": "12", "reorderLevel": "0",
	})
	var posted struct {
		Lines []struct {
			GSTRate string `json:"gstRate"`
		} `json:"lines"`
		Customer struct {
			Name string `json:"name"`
		} `json:"customer"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &posted); err != nil {
		t.Fatal(err)
	}
	if len(posted.Lines) != 1 || posted.Lines[0].GSTRate != "18" && posted.Lines[0].GSTRate != "18.00" {
		t.Fatalf("posted GST snapshot %+v", posted.Lines)
	}
	if posted.Customer.Name != "Synthetic customer" {
		t.Fatalf("posted customer snapshot %+v", posted.Customer)
	}
	var snap struct {
		Customer struct {
			Address struct {
				Line1 string `json:"line1"`
			} `json:"address"`
		} `json:"customer"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &snap); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusNoContent, "PUT", w.base+"/sales/customers/"+w.cust, map[string]any{
		"name": "Synthetic customer", "stateCode": "27", "creditDays": 0,
		"address": map[string]string{"line1": "9 Changed Road", "city": "Mumbai", "postalCode": "400001"},
	})
	var after struct {
		Customer struct {
			Address struct {
				Line1 string `json:"line1"`
			} `json:"address"`
		} `json:"customer"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &after); err != nil {
		t.Fatal(err)
	}
	if after.Customer.Address.Line1 != snap.Customer.Address.Line1 || after.Customer.Address.Line1 == "9 Changed Road" {
		t.Fatalf("invoice address snapshot changed: %q -> %q", snap.Customer.Address.Line1, after.Customer.Address.Line1)
	}

	draftID := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", w.invoice), "id")
	w.must(http.StatusNoContent, "DELETE", w.base+"/sales/invoices/"+draftID, nil)
	var admin uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email = 'admin.docid@example.invalid'`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	w.run(`INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
		VALUES ($1, $2, '2627', '2026-04-01', '2027-03-31', 0, $3)`, uuid.New(), w.co, admin)
	st, raw = w.call("POST", w.base+"/recycle-bin/sales_invoice/"+draftID+"/restore", nil)
	if st != http.StatusConflict {
		t.Fatalf("closed-year restore: %d %s", st, raw)
	}
}
