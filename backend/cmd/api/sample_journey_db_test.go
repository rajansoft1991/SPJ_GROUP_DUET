package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// TestCommonSampleJourney is the common business sample of the final UAT assignment (D2 part 5), on
// a synthetic tax-free fixture through the ordinary APIs and reports:
//
//	opening stock zero and ₹1,000 opening capital in cash; buy 10 × ₹100 on credit; sell 4 × ₹150;
//	receive ₹400 against the invoice; pay ₹700 against the bill; take one unit back at ₹150
//	(original cost ₹100).
//
// It ends at stock 7 units worth ₹700, receivable ₹50, payable ₹300, gross profit ₹150 and net cash
// out ₹300. Sending the same bill again with the same request key gives the same bill, and another
// branch of the company keeps no entry.
func TestCommonSampleJourney(t *testing.T) {
	w := newBillingWorld(t, "finance", "reports")
	base, br, day := w.base, w.br.String(), w.day

	// A second branch, which must stay untouched.
	loc2, br2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'SJB2', 'Sample second branch')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'SJB2', 'Sample second branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br2, w.co, loc2)
	w.run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) SELECT $1, $2, business_type_id FROM branch_business_types WHERE branch_id = $3`, br2, w.co, w.br)

	item := w.field(w.must(201, "POST", base+"/inventory/items", map[string]any{
		"code": "SJITEM", "name": "Sample goods", "kind": "goods", "hsn": "8418", "unit": "NOS",
		"salePrice": "150", "purchasePrice": "100", "gstRate": "0", "reorderLevel": "0"}), "id")
	cash, capital := uuid.New(), uuid.New()
	w.run(`INSERT INTO accounts (id, company_id, code, name, group_code, nature) VALUES ($1, $3, '1199', 'Sample cash', 'cash_bank', 'asset'), ($2, $3, '3099', 'Sample capital', 'capital', 'equity')`, cash, capital, w.co)
	approve := func(path, id string) {
		t.Helper()
		var d map[string]any
		if err := json.Unmarshal(w.must(200, "GET", base+path+"/"+id, nil), &d); err != nil {
			t.Fatal(err)
		}
		w.must(200, "POST", base+path+"/"+id+"/approve", map[string]any{"version": d["version"]})
	}
	line := func(qty, rate string) []map[string]any {
		return []map[string]any{{"itemId": item, "description": "Sample goods", "hsn": "8418", "unit": "NOS", "quantity": qty, "rate": rate, "gstRate": "0"}}
	}

	approve("/finance/journals", w.field(w.must(201, "POST", base+"/finance/journals", map[string]any{"branchId": br, "date": day, "narration": "Opening capital",
		"lines": []map[string]any{{"accountId": cash.String(), "debit": "1000"}, {"accountId": capital.String(), "credit": "1000"}}}), "id"))

	billBody := map[string]any{"branchId": br, "supplierId": w.sup, "supplierInvoiceNo": "SJ1", "supplierInvoiceDate": day, "billDate": day, "dueDate": day, "lines": line("10", "100")}
	key := map[string]string{"Idempotency-Key": uuid.NewString()}
	st, b := w.callH("POST", base+"/purchase/bills", billBody, key)
	if st != 201 {
		t.Fatalf("bill: %d %s", st, b)
	}
	bill := w.field(b, "id")
	if st, again := w.callH("POST", base+"/purchase/bills", billBody, key); (st != 201 && st != 200) || w.field(again, "id") != bill {
		t.Fatalf("retry gave another bill: %d %s", st, again)
	}
	if n := w.count(`SELECT count(*) FROM purchase_bills WHERE supplier_invoice_no = 'SJ1'`); n != 1 {
		t.Fatalf("bills after retry: %d", n)
	}
	approve("/purchase/bills", bill)

	inv := w.field(w.must(201, "POST", base+"/sales/invoices", map[string]any{"branchId": br, "customerId": w.cust, "invoiceDate": day, "dueDate": day, "lines": line("4", "150")}), "id")
	approve("/sales/invoices", inv)
	approve("/finance/payments", w.field(w.must(201, "POST", base+"/finance/payments", map[string]any{"kind": "receipt", "branchId": br, "partyId": w.cust,
		"accountId": cash.String(), "date": day, "amount": "400", "mode": "cash", "allocations": []map[string]any{{"docId": inv, "amount": "400"}}}), "id"))
	approve("/finance/payments", w.field(w.must(201, "POST", base+"/finance/payments", map[string]any{"kind": "payment", "branchId": br, "partyId": w.sup,
		"accountId": cash.String(), "date": day, "amount": "700", "mode": "cash", "allocations": []map[string]any{{"docId": bill, "amount": "700"}}}), "id"))
	approve("/sales/credit-notes", w.field(w.must(201, "POST", base+"/sales/credit-notes", map[string]any{"docId": inv, "noteDate": day, "reason": "return",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "150"}}}), "id"))

	get := func(path string, v any) {
		t.Helper()
		if err := json.Unmarshal(w.must(200, "GET", base+path, nil), v); err != nil {
			t.Fatal(err)
		}
	}
	var stock struct {
		Report struct {
			Rows []struct{ Code, Closing, Value string }
		}
	}
	get("/reports/inventory", &stock)
	if len(stock.Report.Rows) != 1 || stock.Report.Rows[0].Closing != "7.000" || stock.Report.Rows[0].Value != "700.00" {
		t.Fatalf("stock: %+v", stock.Report.Rows)
	}
	var pl struct{ Statement struct{ GrossProfit string } }
	get("/reports/finance/profit-loss?from=2026-04-01&to=2026-06-30", &pl)
	if pl.Statement.GrossProfit != "150.00" {
		t.Fatalf("gross profit: %s", pl.Statement.GrossProfit)
	}
	// MIS: sales 600 less the 150 credit note, purchase 1,000; the spread is the difference by month.
	var mis struct {
		Months []struct {
			SalesTaxable, PurchaseTaxable, Spread *string
		}
		TopCustomers []struct{ Taxable string }
		TopItems     []struct{ Taxable string }
	}
	get("/reports/mis?from=2026-04-01&to=2026-06-30", &mis)
	var salesSum, purSum, spreadSum float64
	for _, m := range mis.Months {
		if m.SalesTaxable == nil || m.PurchaseTaxable == nil || m.Spread == nil {
			t.Fatalf("mis side missing: %+v", m)
		}
		var a, b, c float64
		fmt.Sscan(*m.SalesTaxable, &a)
		fmt.Sscan(*m.PurchaseTaxable, &b)
		fmt.Sscan(*m.Spread, &c)
		salesSum, purSum, spreadSum = salesSum+a, purSum+b, spreadSum+c
	}
	if len(mis.Months) != 3 || salesSum != 450 || purSum != 1000 || spreadSum != -550 ||
		len(mis.TopCustomers) != 1 || mis.TopCustomers[0].Taxable != "450.00" || len(mis.TopItems) != 1 {
		t.Fatalf("mis: %+v", mis)
	}
	ageing := func(side string) (string, string) {
		var a struct {
			Report struct {
				Totals struct{ Total, Advance string }
			}
		}
		get("/reports/"+side+"-ageing", &a)
		return a.Report.Totals.Total, a.Report.Totals.Advance
	}
	if total, adv := ageing("receivable"); total != "50.00" || adv != "0.00" {
		t.Fatalf("receivable: %s advance %s", total, adv)
	}
	if total, adv := ageing("payable"); total != "300.00" || adv != "0.00" {
		t.Fatalf("payable: %s advance %s", total, adv)
	}
	var tb struct {
		Statement struct {
			Groups []struct {
				Code          string
				Debit, Credit string
			}
		}
	}
	get("/reports/finance/trial-balance?from=2026-04-01&to=2026-06-30", &tb)
	cashNow := ""
	for _, g := range tb.Statement.Groups {
		if g.Code == "cash_bank" {
			cashNow = g.Debit
		}
	}
	if cashNow != "700.00" { // 1,000 opening + 400 received - 700 paid: ₹300 net out
		t.Fatalf("cash: %s", cashNow)
	}
	// The journey's branch has its moves and lines; the other branch keeps none.
	if n := w.count(fmt.Sprintf(`SELECT (SELECT count(*) FROM stock_moves WHERE branch_id = '%s') * (SELECT count(*) FROM journal_lines WHERE branch_id = '%s')`, br, br)); n == 0 {
		t.Fatal("the journey's branch has no stock move or ledger line")
	}
	if n := w.count(fmt.Sprintf(`SELECT (SELECT count(*) FROM stock_moves WHERE branch_id = '%s') + (SELECT count(*) FROM journal_lines WHERE branch_id = '%s')`, br2, br2)); n != 0 {
		t.Fatalf("other branch has %d entries", n)
	}
}
