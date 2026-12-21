package regression

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestG01_A02_AgeingKeepsTheMovementValue buys 9,999 at ₹1 and one at ₹50. The movement report
// valued the stock at ₹10,049. Ageing used the average rate rounded to ₹1 and reported ₹10,000.
func TestG01_A02_AgeingKeepsTheMovementValue(t *testing.T) {
	need(t)
	if !fixPresent(t, "backend/internal/reports/inventory.go", "func allocateBands") {
		baselineA02(t)
		return
	}
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	bhw := br("SPJT", "BHW")
	pun := br("SPJT", "PUN")
	sup := mkSupplier(t, a, "SPJT", "27")
	cust := mkCustomer(t, a, "SPJT", "27")

	item := mkItem(t, a, "SPJT", unique("A2"), "7306", "NOS", "2", "1", "0")
	billOn(t, a, "SPJT", bhw, sup, today(), line{item, "7306", "NOS", "9999", "1", "0"})
	billOn(t, a, "SPJT", bhw, sup, today(), line{item, "7306", "NOS", "1", "50", "0"})
	assertAgeingMatches(t, a, pre, bhw, item, "10049.00")

	// A sale and its return must leave the two reports on the same value.
	inv := a.call("POST", pre+"/sales/invoices", map[string]any{
		"branchId": bhw, "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"lines": lines(line{item, "7306", "NOS", "1", "2", "0"}),
	}, http.StatusCreated)
	approve(t, a, pre+"/sales/invoices/"+inv.P("id").S())
	cn := a.call("POST", pre+"/sales/credit-notes", map[string]any{
		"docId": inv.P("id").S(), "noteDate": today(), "reason": "return", "notes": "Came back",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "2"}},
	}, http.StatusCreated)
	approve(t, a, pre+"/sales/credit-notes/"+cn.P("id").S())
	assertAgeingMatches(t, a, pre, bhw, item, "")

	// Stock in two age bands: the band values still add up to the movement value.
	aged := mkItem(t, a, "SPJT", unique("A2"), "7306", "NOS", "2", "1", "0")
	billOn(t, a, "SPJT", bhw, sup, daysAgo(t, 45), line{aged, "7306", "NOS", "9999", "1", "0"})
	billOn(t, a, "SPJT", bhw, sup, today(), line{aged, "7306", "NOS", "1", "50", "0"})
	assertAgeingMatches(t, a, pre, bhw, aged, "10049.00")
	row := a.get(pre+"/reports/inventory?view=ageing&asOf="+today()+"&branch="+bhw).P("report.rows").Find("itemId", aged)
	if row.P("bands.0.quantity").F() == 0 || row.P("bands.1.quantity").F() == 0 {
		t.Errorf("aged item bands %s and %s, want quantity in 0-30 and 31-60", row.P("bands.0.quantity").S(), row.P("bands.1.quantity").S())
	}

	frac := mkItem(t, a, "SPJT", unique("A2"), "7306", "NOS", "2", "1", "0")
	billOn(t, a, "SPJT", bhw, sup, today(), line{frac, "7306", "NOS", "1.500", "1", "0"})
	billOn(t, a, "SPJT", bhw, sup, today(), line{frac, "7306", "NOS", "0.500", "10", "0"})
	assertAgeingMatches(t, a, pre, bhw, frac, "6.50")

	both := mkItem(t, a, "SPJT", unique("A2"), "7306", "NOS", "2", "1", "0")
	billOn(t, a, "SPJT", bhw, sup, today(), line{both, "7306", "NOS", "2", "1", "0"})
	billOn(t, a, "SPJT", pun, sup, today(), line{both, "7306", "NOS", "2", "3", "0"})
	assertAgeingMatches(t, a, pre, "", both, "8.00")
}

func TestG01_A02_FIFOAgeingKeepsTheMovementValue(t *testing.T) {
	need(t)
	if !fixPresent(t, "backend/internal/reports/inventory.go", "func allocateBands") {
		baselineA02FIFO(t)
		return
	}
	a := login(t, "admin@spj.local")
	pre := co("SPJF")
	before := a.get(pre + "/admin/company").P("company.costingMethod").S()
	ok(t, a, "PUT", pre+"/admin/company/costing", map[string]string{"method": "fifo"})
	t.Cleanup(func() { a.do("PUT", pre+"/admin/company/costing", map[string]string{"method": before}) })
	branch := br("SPJF", "DEP")
	item := mkItem(t, a, "SPJF", unique("A2"), "1006", "BAG", "2", "1", "0")
	sup := mkSupplier(t, a, "SPJF", "27")
	billOn(t, a, "SPJF", branch, sup, today(), line{item, "1006", "BAG", "9999", "1", "0"})
	billOn(t, a, "SPJF", branch, sup, today(), line{item, "1006", "BAG", "1", "50", "0"})
	assertAgeingMatches(t, a, pre, branch, item, "10049.00")
}

func billOn(t *testing.T, a *client, company, branch, supplier, date string, l line) {
	t.Helper()
	pre := co(company)
	id := a.call("POST", pre+"/purchase/bills", map[string]any{
		"branchId": branch, "supplierId": supplier, "supplierInvoiceNo": unique("SI"), "supplierInvoiceDate": date,
		"billDate": date, "dueDate": date, "lines": lines(l),
	}, http.StatusCreated).P("id").S()
	approve(t, a, pre+"/purchase/bills/"+id)
}

func daysAgo(t *testing.T, n int) string {
	t.Helper()
	d, err := time.Parse("2006-01-02", today())
	if err != nil {
		t.Fatal(err)
	}
	return d.AddDate(0, 0, -n).Format("2006-01-02")
}

func assertAgeingMatches(t *testing.T, a *client, pre, branch, item, want string) {
	t.Helper()
	q := "?from=" + today() + "&to=" + today()
	ageQ := "?view=ageing&asOf=" + today()
	if branch != "" {
		q += "&branch=" + branch
		ageQ += "&branch=" + branch
	}
	move := a.get(pre+"/reports/inventory"+q).P("report.rows").Find("itemId", item)
	age := a.get(pre+"/reports/inventory"+ageQ).P("report.rows").Find("itemId", item)
	if !move.Exists() || !age.Exists() {
		t.Fatalf("item missing from movement %v or ageing %v", move.Exists(), age.Exists())
	}
	if move.P("value").S() != age.P("value").S() {
		t.Errorf("movement value %s, ageing value %s", move.P("value").S(), age.P("value").S())
	}
	if want != "" && age.P("value").S() != want {
		t.Errorf("ageing value %s, want %s", age.P("value").S(), want)
	}
	var bands float64
	for _, b := range age.P("bands").Arr() {
		bands += b.P("value").F()
	}
	eqMoney(t, "age bands add up to the ageing value", bands, age.P("value").F())
	_, csv, _ := a.raw("GET", pre+"/reports/inventory/export"+ageQ, nil)
	if !strings.Contains(string(csv), age.P("value").S()) {
		t.Errorf("ageing export does not contain the value %s", age.P("value").S())
	}
}
