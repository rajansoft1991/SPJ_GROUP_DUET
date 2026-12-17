package regression

// Sales, purchase, stock and reports: PRs #2, #3, #5, #6 and #11.

import (
	"testing"
)

// #2: approved invoices and bills move the sales, purchase and inventory reports by their exact
// totals; drafts move nothing.
func TestPR02_ReportTotalsFollowApprovedDocuments(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	pun := br("SPJT", "PUN")
	item := mkItem(t, a, "SPJT", unique("R2"), "7306", "NOS", "1000", "600", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	sup := mkSupplier(t, a, "SPJT", "27")
	period := "?from=" + today() + "&to=" + today()
	s0 := a.get(pre + "/reports/sales" + period).P("report")
	p0 := a.get(pre + "/reports/purchase" + period).P("report")

	bill := mkBill(t, a, "SPJT", pun, sup, line{item, "7306", "NOS", "5", "600", "18"})
	inv := mkInvoice(t, a, "SPJT", pun, cust, line{item, "7306", "NOS", "2", "1000", "18"})
	draft := mkInvoice(t, a, "SPJT", pun, cust, line{item, "7306", "NOS", "1", "1000", "18"})
	_ = draft
	if s := a.get(pre + "/reports/sales" + period).P("report"); s.P("documents").F() != s0.P("documents").F() {
		t.Fatalf("a draft invoice changed the sales report: %s -> %s", s0.P("documents").S(), s.P("documents").S())
	}
	approve(t, a, pre+"/purchase/bills/"+bill)
	approve(t, a, pre+"/sales/invoices/"+inv)

	s1 := a.get(pre + "/reports/sales" + period).P("report")
	eqMoney(t, "sales documents", s1.P("documents").F()-s0.P("documents").F(), 1)
	eqMoney(t, "sales taxable", s1.P("taxable").F()-s0.P("taxable").F(), 2000)
	eqMoney(t, "sales tax", s1.P("tax").F()-s0.P("tax").F(), 360)
	eqMoney(t, "sales total", s1.P("total").F()-s0.P("total").F(), 2360)
	p1 := a.get(pre + "/reports/purchase" + period).P("report")
	eqMoney(t, "purchase documents", p1.P("documents").F()-p0.P("documents").F(), 1)
	eqMoney(t, "purchase taxable", p1.P("taxable").F()-p0.P("taxable").F(), 3000)
	eqMoney(t, "purchase total", p1.P("total").F()-p0.P("total").F(), 3540)

	row := a.get(pre+"/reports/inventory"+period).P("report.rows").Find("itemId", item)
	if !row.Exists() {
		t.Fatal("the new item is not in the inventory report")
	}
	eqMoney(t, "inventory inward", row.P("inward").F(), 5)
	eqMoney(t, "inventory outward", row.P("outward").F(), 2)
	eqMoney(t, "inventory closing", row.P("closing").F(), 3)
	// The finance trial balance stays balanced after the postings.
	tb := a.get(pre + "/reports/finance/trial-balance").P("statement")
	if d, c := tb.P("debit").F(), tb.P("credit").F(); d == 0 || d != c || tb.P("balanced").S() != "true" {
		t.Errorf("trial balance: debit %.2f, credit %.2f, balanced %s", d, c, tb.P("balanced").S())
	}
}

// #5: weighted average cost.
func TestPR05_WeightedAverageCost(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	bhw := br("SPJT", "BHW")
	if m := a.get(pre + "/inventory/stock").P("costingMethod").S(); m != "weighted_average" {
		t.Fatalf("SPJ Traders costing method %q, want weighted_average", m)
	}
	item := mkItem(t, a, "SPJT", unique("R5"), "7306", "NOS", "300", "100", "18")
	sup := mkSupplier(t, a, "SPJT", "27")
	cust := mkCustomer(t, a, "SPJT", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", bhw, sup, line{item, "7306", "NOS", "10", "100", "18"}))
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", bhw, sup, line{item, "7306", "NOS", "10", "200", "18"}))
	s := stockOf(t, a, "SPJT", item)
	eqMoney(t, "average cost after two receipts", s.P("averageCost").F(), 150)
	eqMoney(t, "stock value after two receipts", s.P("value").F(), 3000)
	approve(t, a, pre+"/sales/invoices/"+mkInvoice(t, a, "SPJT", bhw, cust, line{item, "7306", "NOS", "4", "300", "18"}))
	s = stockOf(t, a, "SPJT", item)
	eqMoney(t, "quantity after the sale", s.P("total").F(), 16)
	eqMoney(t, "stock value after the sale", s.P("value").F(), 2400)
}

// #11: FIFO cost: issues take the oldest layers first.
func TestPR11_FIFOCost(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJF")
	before := a.get(pre + "/admin/company").P("company.costingMethod").S()
	ok(t, a, "PUT", pre+"/admin/company/costing", map[string]string{"method": "fifo"})
	t.Cleanup(func() { a.do("PUT", pre+"/admin/company/costing", map[string]string{"method": before}) })
	branch := br("SPJF", "DEP")
	item := mkItem(t, a, "SPJF", unique("R11"), "1006", "BAG", "300", "100", "5")
	sup := mkSupplier(t, a, "SPJF", "27")
	cust := mkCustomer(t, a, "SPJF", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJF", branch, sup, line{item, "1006", "BAG", "10", "100", "5"}))
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJF", branch, sup, line{item, "1006", "BAG", "10", "200", "5"}))
	approve(t, a, pre+"/sales/invoices/"+mkInvoice(t, a, "SPJF", branch, cust, line{item, "1006", "BAG", "15", "300", "5"}))
	s := stockOf(t, a, "SPJF", item)
	eqMoney(t, "quantity left", s.P("total").F(), 5)
	eqMoney(t, "value left (5 from the 200 layer)", s.P("value").F(), 1000)
	layers := a.get(pre + "/inventory/stock/layers?item=" + item)
	if layers.P("costingMethod").S() != "fifo" {
		t.Errorf("layers costing method %q", layers.P("costingMethod").S())
	}
	if layers.P("layers").Len() == 0 {
		t.Errorf("no open FIFO layers: %s", layers.S())
	}
}

// #6: reorder levels per branch flag low stock at that branch only.
func TestPR06_BranchReorderLevels(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	bhw, pun := br("SPJT", "BHW"), br("SPJT", "PUN")
	code := unique("R6")
	item := mkItem(t, a, "SPJT", code, "7306", "NOS", "300", "100", "18")
	sup := mkSupplier(t, a, "SPJT", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", bhw, sup, line{item, "7306", "NOS", "10", "100", "18"}))
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", pun, sup, line{item, "7306", "NOS", "10", "100", "18"}))
	ok(t, a, "PUT", pre+"/inventory/items/"+item, map[string]any{
		"code": code, "name": "Regression item " + code, "kind": "goods", "hsn": "7306", "unit": "NOS",
		"salePrice": "300", "purchasePrice": "100", "gstRate": "18", "reorderLevel": "0",
		"branchLevels": map[string]string{bhw: "50"},
	})
	s := stockOf(t, a, "SPJT", item)
	low := s.P("lowAt").S()
	if !contains(low, bhw) || contains(low, pun) {
		t.Errorf("low at %s; want Bhiwandi (level 50, 10 in stock) and not Pune (no level)", low)
	}
}

func contains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (stringIndex(s, sub) >= 0)
}

func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
