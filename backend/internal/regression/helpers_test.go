package regression

import (
	"net/http"
	"strings"
	"testing"
)

// docs: small builders for synthetic masters and documents through the API.

func mkItem(t *testing.T, c *client, company, code, hsn, unit, sale, purchase, gst string) string {
	t.Helper()
	r := c.call("POST", co(company)+"/inventory/items", map[string]any{
		"code": code, "name": "Regression item " + code, "kind": "goods", "hsn": hsn, "unit": unit,
		"salePrice": sale, "purchasePrice": purchase, "gstRate": gst, "reorderLevel": "0",
	}, http.StatusCreated)
	return r.P("id").S()
}

func mkCustomer(t *testing.T, c *client, company, stateCode string) string {
	t.Helper()
	code := unique("RC")
	r := c.call("POST", co(company)+"/sales/customers", map[string]any{
		"code": code, "name": "Regression customer " + code, "stateCode": stateCode,
		"address": map[string]string{"line1": "1 Test Road", "city": "Ranchi", "postalCode": "834001"}, "creditDays": 30,
	}, http.StatusCreated)
	return r.P("id").S()
}

func mkSupplier(t *testing.T, c *client, company, stateCode string) string {
	t.Helper()
	code := unique("RS")
	r := c.call("POST", co(company)+"/purchase/suppliers", map[string]any{
		"code": code, "name": "Regression supplier " + code, "stateCode": stateCode, "gstin": gstin(stateCode),
		"address": map[string]string{"line1": "2 Test Road", "city": "Patna", "postalCode": "800001"}, "creditDays": 30,
	}, http.StatusCreated)
	return r.P("id").S()
}

type line struct {
	item, hsn, unit, qty, rate, gst string
}

func lines(ls ...line) []map[string]any {
	out := []map[string]any{}
	for _, l := range ls {
		out = append(out, map[string]any{"itemId": l.item, "description": "Regression line", "hsn": l.hsn, "unit": l.unit,
			"quantity": l.qty, "rate": l.rate, "gstRate": l.gst})
	}
	return out
}

func mkInvoice(t *testing.T, c *client, company, branch, customer string, ls ...line) string {
	t.Helper()
	r := c.call("POST", co(company)+"/sales/invoices", map[string]any{
		"branchId": branch, "customerId": customer, "invoiceDate": today(), "dueDate": today(), "lines": lines(ls...),
	}, http.StatusCreated)
	return r.P("id").S()
}

// ensureStockAt adds opening stock on the invoice date when that date does not already hold qty.
func ensureStockAt(t *testing.T, c *client, prefix, branch, item, qty, on string) {
	t.Helper()
	if item == "" || branch == "" {
		return
	}
	if on == "" {
		on = today()
	}
	c = login(t, "admin@spj.local")
	need := 0.0
	for _, r := range qty {
		if r == '.' {
			break
		}
		if r >= '0' && r <= '9' {
			need = need*10 + float64(r-'0')
		}
	}
	have := 0.0
	row := c.get(prefix+"/inventory/stock?asOf="+on).P("items").Find("id", item)
	if row.Exists() {
		have = row.P("byBranch." + branch).F()
	}
	if have+1e-9 >= need {
		return
	}
	id := c.call("POST", prefix+"/inventory/adjustments", map[string]any{
		"branchId": branch, "date": on, "reason": "opening",
		"lines": []map[string]any{{"itemId": item, "quantity": qty, "rate": "1"}},
	}, http.StatusCreated).P("id").S()
	approve(t, c, prefix+"/inventory/adjustments/"+id)
}

var billSeq int

func mkBill(t *testing.T, c *client, company, branch, supplier string, ls ...line) string {
	t.Helper()
	r := c.call("POST", co(company)+"/purchase/bills", map[string]any{
		"branchId": branch, "supplierId": supplier, "supplierInvoiceNo": unique("SI"), "supplierInvoiceDate": today(),
		"billDate": today(), "dueDate": today(), "lines": lines(ls...),
	}, http.StatusCreated)
	return r.P("id").S()
}

// approve reads the document's version and approves it; path is the document's own URL.
func approve(t *testing.T, c *client, path string) J {
	t.Helper()
	if i := strings.Index(path, "/sales/invoices/"); i >= 0 {
		inv := c.get(path)
		branch := inv.P("branch.id").S()
		prefix := path[:i]
		on := inv.P("invoiceDate").S()
		for _, line := range inv.P("lines").Arr() {
			item := line.P("itemId").S()
			if item == "" {
				item = line.P("item.id").S()
			}
			ensureStockAt(t, c, prefix, branch, item, line.P("quantity").S(), on)
		}
	}
	v := c.get(path).P("version").S()
	if v == "" {
		v = "1"
	}
	return c.call("POST", path+"/approve", map[string]any{"version": atoi(v)}, http.StatusOK)
}

func atoi(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// stockOf returns an item's row in the stock summary.
func stockOf(t *testing.T, c *client, company, item string) J {
	t.Helper()
	return c.get(co(company)+"/inventory/stock").P("items").Find("id", item)
}

var gstinSeq int

// gstin makes a synthetic GSTIN with a valid check character for a state: two state digits, a
// made-up PAN, entity 1, Z and the check character. It belongs to no real business.
func gstin(state string) string {
	gstinSeq++
	const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	n := gstinSeq % 10000
	pan := "AAAPZ" + string(rune('0'+n/1000%10)) + string(rune('0'+n/100%10)) + string(rune('0'+n/10%10)) + string(rune('0'+n%10)) + "Q"
	body := state + pan + "1Z"
	sum := 0
	for i, c := range body {
		v := strings.IndexRune(chars, c)
		f := 1
		if i%2 == 1 {
			f = 2
		}
		p := v * f
		sum += p/36 + p%36
	}
	return body + string(chars[(36-sum%36)%36])
}

// ok accepts 200 or 204 from a request that changes a setting.
func ok(t *testing.T, c *client, method, path string, body any) {
	t.Helper()
	st, out := c.do(method, path, body)
	if st != http.StatusOK && st != http.StatusNoContent {
		t.Fatalf("%s %s: %d %s", method, path, st, clip(out))
	}
}
