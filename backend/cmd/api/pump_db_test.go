//go:build !commononly

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
	"spjerp/internal/backup"
	"spjerp/internal/pump"
)

// TestFixedPumpShift is the Duet D3 proof of the Fixed Pump full flow on synthetic data (Rajan,
// 27 Dec): HSD from two tanks and MS from a third, sold by two salesmen. 700 L HSD and 48 L MS are
// already on two approved sales invoices; those lines are counted once, and a later shift cannot
// count them again. The rest is an authorised summary sale at the pump rate (or a documented
// variance); the shift refuses to close until stock, tanks, tenders and cash agree. Closing posts
// each summary sale as an approved sales invoice to the branch's cash party through the shared
// stock and ledger engines, and its cash and UPI tenders as approved receipts into the cash and bank
// accounts against those invoices; a retry makes no second voucher. A dip that differs from the book
// waits for a second person and holds every close until checked; approving it posts a stock
// adjustment once. The next shift and the next dip carry on from there, and the Salesman Wise
// drill-down shows who sold what. The module is off unless enabled.
func TestFixedPumpShift(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	item := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "goods", "hsn": "2710",
			"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	}
	hsd, ms := item("HSD", "High speed diesel"), item("MS", "Motor spirit")
	lube := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "LUBE1", "name": "Engine oil 1 L", "kind": "goods", "hsn": "2710",
		"unit": "NOS", "salePrice": "250", "purchasePrice": "200", "gstRate": "18", "reorderLevel": "0"}), "id")
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	approve := func(path string) string {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal(w.must(200, "GET", path, nil), &doc); err != nil {
			t.Fatal(err)
		}
		b := w.must(200, "POST", path+"/approve", map[string]any{"version": doc["version"]})
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		n, _ := out["number"].(string)
		return n
	}
	// Opening stock of the tanks, through an ordinary stock adjustment.
	adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": br, "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": hsd, "quantity": "20000", "rate": "85"}, {"itemId": ms, "quantity": "10000", "rate": "95"}, {"itemId": lube, "quantity": "20", "rate": "200"}}}), "id")
	approve(w.base + "/inventory/adjustments/" + adj)
	onHand := func(id string) string {
		t.Helper()
		var v string
		if err := w.pool.QueryRow(context.Background(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND branch_id = $2`, id, w.br).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	t1 := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank 1", "itemId": hsd, "capacity": "15000"}), "id")
	t2 := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T2", "name": "HSD tank 2", "itemId": hsd, "capacity": "15000"}), "id")
	t3 := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T3", "name": "MS tank", "itemId": ms, "capacity": "15000"}), "id")
	n1 := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": t1}), "id")
	n2 := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N2", "tankId": t2}), "id")
	n3 := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N3", "tankId": t3}), "id")
	// The Dispenser master (schema 3): D1 holds the two HSD nozzles; a code is once per branch.
	d1 := w.field(w.must(201, "POST", base+"/dispensers", map[string]any{"branchId": br, "code": "D1", "name": "Dispenser 1", "make": "Synthetic make", "serialNo": "SYN-001"}), "id")
	if st, b := w.call("POST", base+"/dispensers", map[string]any{"branchId": br, "code": "d1"}); st != 422 || !strings.Contains(string(b), "already has a dispenser") {
		t.Fatalf("duplicate dispenser: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/nozzles/"+n1+"/dispenser", map[string]any{"dispenserId": d1})
	w.must(204, "PUT", base+"/nozzles/"+n2+"/dispenser", map[string]any{"dispenserId": d1})
	if st, b := w.call("PUT", base+"/nozzles/"+n3+"/dispenser", map[string]any{"dispenserId": uuid.NewString()}); st != 422 {
		t.Fatalf("unknown dispenser: %d %s", st, b)
	}
	{
		var setup struct {
			Dispensers []struct {
				Code    string `json:"code"`
				Nozzles int    `json:"nozzles"`
			} `json:"dispensers"`
			Nozzles []struct {
				Code      string  `json:"code"`
				Dispenser *string `json:"dispenser"`
			} `json:"nozzles"`
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/setup?branch="+br, nil), &setup); err != nil {
			t.Fatal(err)
		}
		if len(setup.Dispensers) != 1 || setup.Dispensers[0].Nozzles != 2 || setup.Nozzles[0].Dispenser == nil || *setup.Nozzles[0].Dispenser != "D1" || setup.Nozzles[2].Dispenser != nil {
			t.Fatalf("dispensers in setup: %+v", setup)
		}
	}
	from := time.Now().Add(-24 * time.Hour).Format(time.RFC3339)
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": from})
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": ms, "rate": "100", "from": from})
	// Summary sales are billed to an unregistered cash party.
	cash := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Pump forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	if st, b := w.call("PUT", base+"/branches/"+br, map[string]any{"customerId": w.cust}); st != 204 {
		t.Fatalf("party: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash})
	accountID := func(key string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = $2`, w.co, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	cashAcc, bankAcc := accountID("cash"), accountID("bank")
	if st, b := w.call("PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": accountID("receivables")}); st != 422 || !strings.Contains(string(b), "not a cash or bank account") {
		t.Fatalf("tender account: %d %s", st, b)
	}
	// Cash first; the bank account for UPI and card comes later.
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc})

	// Two ordinary invoices made during the shift: 500 L HSD + 48 L MS, and 200 L HSD.
	invoice := func(lines ...map[string]any) (string, string) {
		id := w.field(w.must(201, "POST", w.base+"/sales/invoices", map[string]any{"branchId": br, "customerId": w.cust, "invoiceDate": today, "dueDate": today, "lines": lines}), "id")
		return id, approve(w.base + "/sales/invoices/" + id)
	}
	fuel := func(id, name, litres, rate string) map[string]any {
		return map[string]any{"itemId": id, "description": name, "hsn": "2710", "unit": "LTR", "quantity": litres, "rate": rate, "gstRate": "0"}
	}
	invA, _ := invoice(fuel(hsd, "High speed diesel", "500", "90"), fuel(ms, "Motor spirit", "48", "100"))
	invB, _ := invoice(fuel(hsd, "High speed diesel", "200", "90"))

	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 2)), "id")
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "at least one shift") {
		t.Fatalf("day without shift closed: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "1000"}); st != 422 || !strings.Contains(string(b), "first meter reading") {
		t.Fatalf("first readings missing: %d %s", st, b)
	}
	shift := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "1000", "openings": map[string]string{n1: "10000", n2: "20000", n3: "5000"}}), "id")
	type shiftView struct {
		Version     int
		CashCount   map[string]int
		Settlement  []struct{ Salesman, Litres, Value, Tendered, Slips, Difference string }
		Handovers   []struct{ Stage, From string }
		RateChanges []struct{ RateID, Rate string }
		Check       struct {
			Products []struct{ Sold, Billed, Left, Open, Tanks string }
			Problems []string
		}
		Resolutions []struct {
			Kind, Amount string
			InvoiceNo    *string
		}
	}
	var v shiftView
	save := func(id string, body map[string]any) {
		t.Helper()
		body["version"] = shiftVersion(t, w, base, id) // approvals move the version too (FP-19)
		if err := json.Unmarshal(w.must(200, "PUT", base+"/shifts/"+id, body), &v); err != nil {
			t.Fatal(err)
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift, nil), &v); err != nil {
		t.Fatal(err)
	}
	// The shift screen offers the day's invoice lines of its products.
	var lines []struct {
		InvoiceID string
		LineNo    int
		Litres    string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift+"/bill-lines", nil), &lines); err != nil || len(lines) != 3 {
		t.Fatalf("bill lines: %v %+v", err, lines)
	}
	bills := []map[string]any{{"invoiceId": invA, "lineNo": 1}, {"invoiceId": invA, "lineNo": 2}, {"invoiceId": invB, "lineNo": 1}}
	// A salesman on the payroll, for a cash shortage charged to him.
	emp := uuid.New()
	w.run(`INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by)
		SELECT $1, $2, $3, 'E001', 'Synthetic salesman A', DATE '2026-01-01', id FROM users LIMIT 1`, emp, w.co, w.br)
	body := map[string]any{
		"readings": []map[string]any{
			{"nozzleId": n1, "closing": "10600", "testing": "5", "operator": "Synthetic salesman A"},
			{"nozzleId": n2, "closing": "20400", "operator": "Synthetic salesman B"},
			{"nozzleId": n3, "closing": "5300", "testing": "2"},
		},
		"bills":       bills,
		"allocations": []map[string]any{{"tankId": t1, "litres": "600"}, {"tankId": t2, "litres": "395"}, {"tankId": t3, "litres": "298"}},
		// Cash in and out besides sales: a ₹500 collection from a credit customer, ₹30,000 sent to
		// the bank, and a ₹50 shortage charged to the salesman. Expected cash: 1,000 + 40,000 +
		// 500 - 30,000 - 50 = 11,450.
		"cashLines": []map[string]any{
			{"kind": "collection", "amount": "500", "note": "Old dues", "customerId": w.cust},
			{"kind": "transfer_out", "amount": "30000", "note": "Deposited at bank", "accountId": bankAcc},
			{"kind": "shortage", "amount": "50", "note": "Short in drawer", "employeeId": emp.String()},
		},
		"countedCash": "11450",
	}
	// A line given twice counts once: refused.
	body["bills"] = append(bills, map[string]any{"invoiceId": invB, "lineNo": 1})
	body["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift, body); st != 422 || !strings.Contains(string(b), "given twice") {
		t.Fatalf("double line: %d %s", st, b)
	}
	body["bills"] = bills
	// A shortage names its employee; an expense never goes to the drawer's own cash account.
	cashLines := body["cashLines"]
	body["cashLines"] = []map[string]any{{"kind": "shortage", "amount": "50", "note": "Short"}, {"kind": "expense", "amount": "10", "note": "Tea", "accountId": cashAcc}}
	body["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift, body); st != 422 || !strings.Contains(string(b), "Choose the employee") || !strings.Contains(string(b), "own cash account") {
		t.Fatalf("cash line refs: %d %s", st, b)
	}
	body["cashLines"] = cashLines
	save(shift, body)
	hsd0, ms0 := v.Check.Products[0], v.Check.Products[1] // by product name: High speed diesel, Motor spirit
	if hsd0.Sold != "995.000" || hsd0.Billed != "700.000" || hsd0.Left != "295.000" || hsd0.Tanks != "995.000" ||
		ms0.Sold != "298.000" || ms0.Billed != "48.000" || ms0.Left != "250.000" {
		t.Fatalf("picture: %+v %+v", hsd0, ms0)
	}
	if p := strings.Join(v.Check.Problems, " "); !strings.Contains(p, "295.000 L are not resolved") || !strings.Contains(p, "250.000 L are not resolved") ||
		!strings.Contains(p, "Nozzle N3: name the salesman") {
		t.Fatalf("problems: %v", v.Check.Problems)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift+"/close", closeBody(t, w, base, shift)); st != 409 || !strings.Contains(string(b), "not resolved") {
		t.Fatalf("unresolved close: %d %s", st, b)
	}
	body["readings"].([]map[string]any)[2]["operator"] = "Synthetic salesman A"
	// A summary sale must use the pump rate.
	body["resolutions"] = []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "290", "rate": "95", "reason": "Walk-in cash sales"}}
	body["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift, body); st != 422 || !strings.Contains(string(b), "pump rate in effect") {
		t.Fatalf("wrong rate: %d %s", st, b)
	}
	body["resolutions"] = []map[string]any{
		{"itemId": hsd, "kind": "summary_sale", "litres": "290", "rate": "90", "reason": "Walk-in sales without bills"},
		{"itemId": hsd, "kind": "variance", "litres": "5", "reason": "Meter drift, under review"},
		{"itemId": ms, "kind": "summary_sale", "litres": "250", "rate": "100", "reason": "Walk-in sales without bills"},
	}
	body["tenders"] = []map[string]any{{"mode": "cash", "amount": "40000"}, {"mode": "upi", "amount": "10000", "reference": "UPI batch 1"}}
	save(shift, body)
	if p := strings.Join(v.Check.Problems, " "); !strings.Contains(p, "Tenders total ₹50000.00 but summary sales total ₹51100.00") {
		t.Fatalf("tender gap: %v", v.Check.Problems)
	}
	body["tenders"] = []map[string]any{{"mode": "cash", "amount": "40000"}, {"mode": "upi", "amount": "11100", "reference": "UPI batch 1"}}
	save(shift, body)
	// Testing above the branch's 5 L limit waits for approval too; back at 5 L it does not.
	body["readings"].([]map[string]any)[0]["testing"] = "6"
	body["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift, body); st != 200 || !strings.Contains(string(b), "returned 6 L for testing, above the 5 L allowed") {
		t.Fatalf("testing above the limit: %d %.300s", st, b)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift, nil), &v); err != nil {
		t.Fatal(err)
	}
	body["readings"].([]map[string]any)[0]["testing"] = "5"
	save(shift, body)
	// The drawer's ₹11,450 is what the shift manager took from the salesmen: A handed over ₹6,000 but
	// it counted ₹5,950 (the ₹50 shortage), B handed over ₹5,500. A count that differs needs a reason;
	// a name not on the readings is refused.
	if !strings.Contains(strings.Join(v.Check.Problems, " "), "adds up to ₹0.00; the counted cash is ₹11450.00") {
		t.Fatalf("handovers missing: %v", v.Check.Problems)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman A", "amount": "6000", "counted": "5950"}); st != 422 || !strings.Contains(string(b), "say why") {
		t.Fatalf("handover difference without a reason: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift+"/cash-handovers", map[string]any{"salesman": "Someone else", "amount": "1", "counted": "1"}); st != 422 || !strings.Contains(string(b), "salesman given") {
		t.Fatalf("handover from an unknown salesman: %d %s", st, b)
	}
	w.must(201, "POST", base+"/shifts/"+shift+"/cash-handovers", map[string]any{"salesman": "synthetic salesman a", "amount": "6000", "counted": "5950", "note": "₹50 short, charged to the salesman"})
	w.must(201, "POST", base+"/shifts/"+shift+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman B", "amount": "5500", "counted": "5500"})
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift, nil), &v); err != nil {
		t.Fatal(err)
	}
	// The 5 L variance and the salesman's ₹50 shortage wait for someone other than who entered them.
	if p := strings.Join(v.Check.Problems, " "); len(v.Check.Problems) != 2 || !strings.Contains(p, "variance of 5 L of High speed diesel waits for approval") ||
		!strings.Contains(p, "shortage of ₹50.00 of Synthetic salesman A waits for approval") {
		t.Fatalf("variance waits: %v", v.Check.Problems)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift+"/approve", map[string]any{"version": shiftVersion(t, w, base, shift)}); st != 403 || !strings.Contains(string(b), "someone else approves it") {
		t.Fatalf("own variance approved: %d %s", st, b)
	}
	other := secondPumpUser(t, w)
	if st, b := other("POST", base+"/shifts/"+shift+"/approve", map[string]any{"version": shiftVersion(t, w, base, shift)}); st != 200 {
		t.Fatalf("variance approval: %d %s", st, b)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift, nil), &v); err != nil {
		t.Fatal(err)
	}
	save(shift, body) // saved again unchanged, the approval stays
	if len(v.Check.Problems) != 0 {
		t.Fatalf("should reconcile: %v", v.Check.Problems)
	}
	// The UPI tender needs the bank account it is received in: nothing posts until it is set.
	if st, b := w.call("POST", base+"/shifts/"+shift+"/close", closeBody(t, w, base, shift)); st != 409 || !strings.Contains(string(b), "bank account for UPI and card") {
		t.Fatalf("no bank account: %d %s", st, b)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices WHERE customer_id = '%s'`, cash)); n != 0 {
		t.Fatalf("refused close left %d invoices", n)
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc, "bankAccountId": bankAcc})
	if err := json.Unmarshal(w.must(200, "POST", base+"/shifts/"+shift+"/close", closeBody(t, w, base, shift)), &v); err != nil {
		t.Fatal(err)
	}
	// Each summary sale is now an approved sales invoice to the cash party, posted to stock and books.
	var posted []string
	for _, r := range v.Resolutions {
		if r.Kind == "summary_sale" {
			if r.InvoiceNo == nil {
				t.Fatalf("summary sale not posted: %+v", v.Resolutions)
			}
			posted = append(posted, *r.InvoiceNo)
		}
	}
	summaryInvoices := func() int {
		return w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices i JOIN pump_resolutions r ON r.invoice_id = i.id
			WHERE i.company_id = '%s' AND i.status = 'posted' AND i.customer_id = '%s'`, w.co, cash))
	}
	if len(posted) != 2 || summaryInvoices() != 2 {
		t.Fatalf("summary invoices: %v %d", posted, summaryInvoices())
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices WHERE customer_id = '%s' AND total IN (26100, 25000)`, cash)); n != 2 {
		t.Fatalf("summary totals: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries j JOIN pump_resolutions r ON r.invoice_id = j.source_id WHERE j.source = 'sales.invoice' AND j.company_id = '%s'`, w.co)); n != 2 {
		t.Fatalf("summary journals: %d", n)
	}
	if h, m := onHand(hsd), onHand(ms); h != "19010" || m != "9702" {
		t.Fatalf("stock after shift 1: HSD %s MS %s", h, m)
	}
	// The cash and UPI tenders are approved receipts into the cash and bank accounts, settling the
	// two summary invoices in full (₹40,000 + ₹11,100 = ₹51,100).
	receipts := func() int {
		return w.count(fmt.Sprintf(`SELECT count(*) FROM payments p JOIN pump_tenders t ON t.payment_id = p.id WHERE p.company_id = '%s' AND p.status = 'posted'`, w.co))
	}
	if n := receipts(); n != 2 {
		t.Fatalf("receipts: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM payments WHERE party_id = '%s' AND ((account_id = '%s' AND amount = 40000 AND mode = 'cash') OR (account_id = '%s' AND amount = 11100 AND mode = 'upi'))`, cash, cashAcc, bankAcc)); n != 2 {
		t.Fatalf("receipt accounts: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices WHERE customer_id = '%s' AND amount_paid = total`, cash)); n != 2 {
		t.Fatalf("summary invoices not settled: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries j JOIN pump_tenders t ON t.payment_id = j.source_id WHERE j.source = 'finance.payment' AND j.company_id = '%s'`, w.co)); n != 2 {
		t.Fatalf("receipt journals: %d", n)
	}
	// The collection is a receipt from the credit customer, on account; the transfer and the
	// shortage are one entry: Dr Bank 30,000 and Salary advances 50, Cr Cash 30,050.
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM payments p JOIN pump_cash_lines l ON l.payment_id = p.id WHERE p.party_id = '%s' AND p.amount = 500 AND p.status = 'posted' AND p.account_id = '%s'`, w.cust, cashAcc)); n != 1 {
		t.Fatalf("collection receipt: %d", n)
	}
	cashOut := func() int {
		return w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries WHERE source = 'pump.shift' AND company_id = '%s'`, w.co))
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE j.source = 'pump.shift' AND j.company_id = '%s' AND ((a.system_key = 'bank' AND l.debit = 30000) OR (a.system_key = 'salary_advances' AND l.debit = 50)
		OR (a.system_key = 'cash' AND l.credit = 30050))`, w.co)); n != 3 || cashOut() != 1 {
		t.Fatalf("cash paid out entry: %d lines, %d entries", n, cashOut())
	}
	// A retry makes no second voucher.
	if st, _ := w.call("POST", base+"/shifts/"+shift+"/close", closeBody(t, w, base, shift)); st != 409 {
		t.Fatalf("closed again: %d", st)
	}
	// The day lists each voucher the close posted once, with the shift and what posted it, so a
	// report row opens the shift and the shift its source vouchers.
	{
		var dv struct {
			Vouchers []struct {
				Kind    string  `json:"kind"`
				ID      string  `json:"id"`
				No      *string `json:"no"`
				Status  string  `json:"status"`
				Shift   *int    `json:"shift"`
				ShiftID *string `json:"shiftId"`
				From    string  `json:"from"`
			} `json:"vouchers"`
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/days/"+day+"/vouchers", nil), &dv); err != nil {
			t.Fatal(err)
		}
		by := map[string]int{}
		seen := map[string]bool{}
		for _, x := range dv.Vouchers {
			if x.No == nil || x.Status != "posted" || x.Shift == nil || *x.Shift != 1 || x.ShiftID == nil || *x.ShiftID != shift || seen[x.Kind+x.ID] {
				t.Fatalf("day voucher: %+v", x)
			}
			seen[x.Kind+x.ID] = true
			by[x.Kind+":"+strings.Fields(x.From)[0]]++
		}
		if by["invoice:Summary"] != 2 || by["receipt:Tender"] != 2 || by["receipt:Collection"] != 1 || by["journal:Shift"] != 1 || by["invoice:Bill"] < 1 {
			t.Fatalf("day vouchers by kind: %v", by)
		}
		var rep struct {
			Rows []struct {
				Shift   int    `json:"shift"`
				ShiftID string `json:"shiftId"`
				DayID   string `json:"dayId"`
			} `json:"rows"`
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/report?branch="+br+"&from="+today+"&to="+today, nil), &rep); err != nil {
			t.Fatal(err)
		}
		if len(rep.Rows) == 0 || rep.Rows[0].ShiftID != shift || rep.Rows[0].DayID != day {
			t.Fatalf("report row drill-down: %+v", rep.Rows)
		}
	}
	if st, _ := w.call("PUT", base+"/shifts/"+shift, body); st != 409 {
		t.Fatalf("closed shift changed: %d", st)
	}
	if summaryInvoices() != 2 || receipts() != 2 || cashOut() != 1 {
		t.Fatalf("retry made a voucher: %d %d %d", summaryInvoices(), receipts(), cashOut())
	}
	var short struct {
		Rows   []struct{ Employee, Amount string }
		Totals []struct{ Employee, Amount string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/shortages?branch="+br+"&from="+today+"&to="+today, nil), &short); err != nil ||
		len(short.Rows) != 1 || short.Totals[0].Amount != "50.00" || !strings.Contains(short.Totals[0].Employee, "Synthetic salesman A") {
		t.Fatalf("shortages: %v %+v", err, short)
	}

	// The register shows the closed shift by product, tank and tender; the drill-down by salesman.
	var rep struct {
		Rows    []struct{ Product, Sold, Billed, Summary, Variance, SummaryAmount string }
		Tanks   []struct{ Tank, Litres string }
		Tenders []struct{ Mode, Amount string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report?branch="+br+"&from="+today+"&to="+today, nil), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Rows) != 2 || len(rep.Tanks) != 3 || len(rep.Tenders) != 2 {
		t.Fatalf("register: %+v", rep)
	}
	var sm struct {
		Rows []struct {
			Shift                                     int
			Salesman, Product, Nozzles, Litres, Value string
		}
		Totals []struct{ Salesman, Litres, Value string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/salesmen?branch="+br+"&from="+today+"&to="+today, nil), &sm); err != nil {
		t.Fatal(err)
	}
	if len(sm.Rows) != 3 || len(sm.Totals) != 2 || sm.Totals[0].Salesman != "Synthetic salesman A" || sm.Totals[0].Litres != "893.000" ||
		sm.Totals[0].Value != "83350.00" || sm.Totals[1].Litres != "400.000" || sm.Totals[1].Value != "36000.00" {
		t.Fatalf("salesmen: %+v", sm)
	}

	// Dips: the first sets the book; a later one that differs waits for a second person.
	// HSD is held in two tanks, so the first dip of each waits until the product's opening stock is
	// allocated across them by one person and approved by another; a waiting dip opens nothing.
	var first1, first2 struct{ ID, Status string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Add(-2 * time.Hour).Format(time.RFC3339), "measured": "8000"}), &first1); err != nil || first1.Status != "pending" {
		t.Fatalf("first dip of a two-tank product: %v %+v", err, first1)
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": t2, "measuredAt": time.Now().Add(-2 * time.Hour).Format(time.RFC3339), "measured": "9995"}), &first2); err != nil || first2.Status != "pending" {
		t.Fatalf("first dip of T2: %v %+v", err, first2)
	}
	if st, b := other("POST", base+"/dips/"+first1.ID+"/check", map[string]any{"approve": true, "reason": "Looks right", "cause": "measuring_error"}); st != 409 || !strings.Contains(string(b), "allocate the product's opening stock") {
		t.Fatalf("first dip checked without an allocation: %d %s", st, b)
	}
	var sc0 []struct {
		Item       string
		Difference *string
		Lines      []struct {
			Tank string
			Book *string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/stock-check?branch="+br, nil), &sc0); err != nil || sc0[0].Lines[0].Book != nil || sc0[0].Difference != nil {
		t.Fatalf("stock check with waiting first dips: %v %+v", err, sc0)
	}
	if st, b := w.call("POST", base+"/opening-allocations", map[string]any{"branchId": br, "itemId": hsd, "lines": []map[string]any{{"tankId": t1, "dipId": first1.ID}}}); st != 422 {
		t.Fatalf("allocation of one tank: %d %s", st, b)
	}
	alloc := map[string]any{"branchId": br, "itemId": hsd, "lines": []map[string]any{{"tankId": t1, "dipId": first1.ID}, {"tankId": t2, "dipId": first2.ID}}}
	w.must(201, "POST", base+"/opening-allocations", alloc)
	if st, b := w.call("POST", base+"/opening-allocations", alloc); st != 409 {
		t.Fatalf("second allocation: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/opening-allocations/check", map[string]any{"branchId": br, "itemId": hsd, "approve": true, "reason": "Dips taken together"}); st != 403 {
		t.Fatalf("allocation checked by its proposer: %d %s", st, b)
	}
	if st, b := other("POST", base+"/opening-allocations/check", map[string]any{"branchId": br, "itemId": hsd, "approve": true, "reason": "Both dips seen at the tanks"}); st != 204 {
		t.Fatalf("allocation approved: %d %s", st, b)
	}
	var allocs []struct{ Tank, Litres, Status, BookLitres string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/opening-allocations?branch="+br, nil), &allocs); err != nil || len(allocs) != 2 || allocs[0].Status != "approved" {
		t.Fatalf("allocations: %v %+v", err, allocs)
	}
	var dip struct{ ID, Book, Status, Difference string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "7390"}), &dip); err != nil {
		t.Fatal(err)
	}
	if dip.Book != "7400.000" || dip.Status != "pending" || dip.Difference != "-10.000" {
		t.Fatalf("dip: %+v", dip)
	}
	if st, b := w.call("POST", base+"/dips/"+dip.ID+"/check", map[string]any{"approve": true, "reason": "Suspected evaporation", "cause": "evaporation"}); st != 403 || !strings.Contains(string(b), "other than") {
		t.Fatalf("self check: %d %s", st, b)
	}
	// The next shift: 100 L HSD through N1 and 5 L of testing fuel from it poured back into T2, not T1;
	// nothing through N2 and N3.
	shift2 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w)}), "id")
	// A dip is not taken while a shift is running: it counts each shift wholly before or after it.
	if st, b := w.call("POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "7390"}); st != 422 || !strings.Contains(string(b), "was running at that time") {
		t.Fatalf("dip during a shift: %d %s", st, b)
	}
	// With no opening cash given, the float of ₹1,000 carries over from shift 1.
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM pump_shifts WHERE id = '%s' AND opening_cash = 1000`, shift2)); n != 1 {
		t.Fatalf("float carried to shift 2: %d", n)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift2, nil), &v); err != nil {
		t.Fatal(err)
	}
	body2 := map[string]any{
		"readings":    []map[string]any{{"nozzleId": n1, "closing": "10705", "testing": "5", "testingTankId": t2, "operator": "Synthetic salesman B"}, {"nozzleId": n2, "closing": "20400"}, {"nozzleId": n3, "closing": "5300"}},
		"bills":       []map[string]any{{"invoiceId": invA, "lineNo": 1}},
		"allocations": []map[string]any{{"tankId": t1, "litres": "100"}},
		"countedCash": "6800",
	}
	// The diesel rate changes to ₹92 while shift 2 is open; a rate never reaches back into shift 1.
	if st, b := w.call("POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "95", "from": time.Now().Add(-6 * time.Hour).Format(time.RFC3339)}); st != 422 || !strings.Contains(string(b), "after the last closed shift") {
		t.Fatalf("backdated rate: %d %s", st, b)
	}
	// ₹9.20 for ₹92 is a typing mistake: more than 10% off goes in only once confirmed.
	if st, b := w.call("POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "9.20", "from": time.Now().Format(time.RFC3339Nano)}); st != 409 || !strings.Contains(string(b), "more than 10% off") {
		t.Fatalf("rate far off: %d %s", st, b)
	}
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "92", "from": time.Now().Format(time.RFC3339Nano)})
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift2, nil), &v); err != nil || len(v.RateChanges) != 1 || v.RateChanges[0].Rate != "92.00" {
		t.Fatalf("rate change in shift 2: %v %+v", err, v.RateChanges)
	}
	if p := strings.Join(v.Check.Problems, " "); !strings.Contains(p, "Nozzle N1: give the meter reading when the rate changed to ₹92.00") || !strings.Contains(p, "Nozzle N2") {
		t.Fatalf("rate change readings asked: %v", v.Check.Problems)
	}
	rid := v.RateChanges[0].RateID
	body2["rateReadings"] = []map[string]any{{"nozzleId": n1, "rateId": rid, "reading": "10800"}}
	body2["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "between the opening and closing") {
		t.Fatalf("rate reading outside the shift: %d %s", st, b)
	}
	// 50 L of the 100 L through N1 went before the change; N2 pumped nothing.
	body2["rateReadings"] = []map[string]any{{"nozzleId": n1, "rateId": rid, "reading": "10650"}, {"nozzleId": n2, "rateId": rid, "reading": "20400"}}
	body2["slips"] = []map[string]any{{"slipNo": "S-100", "customerId": w.cust, "vehicle": "JH01AB0001", "itemId": hsd, "litres": "1"}}
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "choose ₹90.00 or ₹92.00") {
		t.Fatalf("slip rate after a change: %d %s", st, b)
	}
	delete(body2, "slips")
	body2["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "already counted in shift 1") {
		t.Fatalf("bill counted twice: %d %s", st, b)
	}
	body2["bills"] = []map[string]any{}
	// 30 L went on a credit slip to the customer's vehicle; a slip number is used once.
	// The customer has an agreed ₹1.50 a litre off diesel: its slip bills at ₹88.50.
	if st, b := w.call("PUT", base+"/customer-discounts", map[string]any{"customerId": w.cust, "itemId": hsd, "discount": "25"}); st != 422 || !strings.Contains(string(b), "₹0 to ₹20") {
		t.Fatalf("discount too large: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/customer-discounts", map[string]any{"customerId": w.cust, "itemId": hsd, "discount": "1.50"})
	var discs []struct{ Item, Discount string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/customer-discounts?customer="+w.cust, nil), &discs); err != nil || len(discs) != 1 || discs[0].Discount != "1.50" {
		t.Fatalf("customer discounts: %v %+v", err, discs)
	}
	slip := map[string]any{"slipNo": "S-101", "customerId": w.cust, "vehicle": "jh01ab1234", "itemId": hsd, "litres": "30", "rate": "90"}
	body2["slips"] = []map[string]any{slip, slip}
	body2["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "Slip S-101 is already used") {
		t.Fatalf("slip twice: %d %s", st, b)
	}
	body2["slips"] = []map[string]any{slip}
	body2["resolutions"] = []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "70", "rate": "90", "reason": "Walk-in sales without bills"}}
	// ₹1,000 of it came on an oil company's fleet card, settled to the pump later.
	// Two bottles of engine oil sold over the counter; the fuel's nozzles cannot be sold that way.
	body2["counterSales"] = []map[string]any{{"itemId": hsd, "qty": "1", "rate": "90"}}
	body2["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "sold through the meters") {
		t.Fatalf("fuel over the counter: %d %s", st, b)
	}
	body2["counterSales"] = []map[string]any{{"itemId": lube, "qty": "2", "rate": "250"}}
	body2["tenders"] = []map[string]any{{"mode": "cash", "amount": "5300"}, {"mode": "fleet", "amount": "1000", "reference": "FC-77"}}
	save(shift2, body2)
	if p := strings.Join(v.Check.Problems, " "); !strings.Contains(p, "summary and counter sales total ₹6800.00") {
		t.Fatalf("counter sale in the tenders: %v", v.Check.Problems)
	}
	// ₹250 is below the oil's price of ₹295 with its GST: someone other than who entered it approves it.
	if p := strings.Join(v.Check.Problems, " "); !strings.Contains(p, "Engine oil 1 L sold over the counter at ₹250.00, below its price of ₹295.00") {
		t.Fatalf("counter sale below its price: %v", v.Check.Problems)
	}
	if st, b := other("POST", base+"/shifts/"+shift2+"/approve", map[string]any{"version": shiftVersion(t, w, base, shift2)}); st != 200 {
		t.Fatalf("counter sale approval: %d %s", st, b)
	}
	// Credit goes on a slip to its customer, never as an unnamed tender.
	body2["tenders"] = []map[string]any{{"mode": "credit", "amount": "500"}}
	body2["version"] = shiftVersion(t, w, base, shift2) // the approval moved the version (FP-19)
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "credit slip to the customer") {
		t.Fatalf("credit tender: %d %s", st, b)
	}
	// Salesman B hands in the cash; a name not on the readings is refused.
	body2["tenders"] = []map[string]any{{"mode": "cash", "amount": "5800", "salesman": "Nobody"}, {"mode": "fleet", "amount": "1000", "reference": "FC-77"}}
	body2["version"] = shiftVersion(t, w, base, shift2)
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "salesman given on this shift") {
		t.Fatalf("tender by an unknown salesman: %d %s", st, b)
	}
	body2["tenders"] = []map[string]any{{"mode": "cash", "amount": "5800", "salesman": "synthetic salesman b"}, {"mode": "fleet", "amount": "1000", "reference": "FC-77"}}
	// The cash is counted note by note; the notes must add up to the counted cash.
	body2["cashCount"] = map[string]int{"500": 11, "100": 2}
	body2["version"] = shiftVersion(t, w, base, shift2)
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "add up to ₹5700.00") {
		t.Fatalf("cash count off: %d %s", st, b)
	}
	body2["cashCount"] = map[string]int{"3": 1}
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "notes and coins of") {
		t.Fatalf("odd denomination: %d %s", st, b)
	}
	// ₹100 more than expected is in the drawer: it goes to an income account as cash over.
	var overAcc string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND group_code = 'other_income' AND is_active ORDER BY code LIMIT 1`, w.co).Scan(&overAcc); err != nil {
		t.Fatal(err)
	}
	body2["cashLines"] = []map[string]any{{"kind": "excess", "amount": "100", "note": "Drawer over at close", "accountId": cashAcc}}
	body2["version"] = shiftVersion(t, w, base, shift2)
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "cashLines.0") {
		t.Fatalf("cash over to the cash account: %d %s", st, b)
	}
	body2["cashLines"] = []map[string]any{{"kind": "excess", "amount": "100", "note": "Drawer over at close", "accountId": overAcc}}
	body2["countedCash"] = "6900"
	body2["cashCount"] = map[string]int{"500": 13, "100": 3, "50": 2}
	slip["rate"] = "88.50" // the screen gives back the slip's own, discounted rate
	body2["slips"] = []map[string]any{slip}
	save(shift2, body2)
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM pump_credit_slips WHERE shift_id = '%s' AND rate = 88.50 AND amount = 2655`, shift2)); n != 1 {
		t.Fatalf("discounted slip: %d", n)
	}
	if len(v.Settlement) != 2 || v.Settlement[0].Salesman != "Synthetic salesman B" || v.Settlement[0].Tendered != "5800.00" ||
		v.Settlement[1].Salesman != "" || v.Settlement[1].Tendered != "1000.00" {
		t.Fatalf("salesman settlement: %+v", v.Settlement)
	}
	if st := v.Settlement[0]; parseMoney(st.Difference) != parseMoney(st.Tendered)+parseMoney(st.Slips)-parseMoney(st.Value) {
		t.Fatalf("settlement difference: %+v", st)
	}
	// Salesman C took nozzle N1 over at 10650: of its 105 L on the meter, B's stretch has 50 less the
	// 5 L of testing (45 L) and C's 55 L; a handover above the closing is refused.
	rd0 := body2["readings"].([]map[string]any)[0]
	rd0["handovers"] = []map[string]any{{"atReading": "10755", "salesman": "Synthetic salesman C"}}
	body2["version"] = v.Version
	if st, b := w.call("PUT", base+"/shifts/"+shift2, body2); st != 422 || !strings.Contains(string(b), "below the closing") {
		t.Fatalf("handover above the closing: %d %s", st, b)
	}
	rd0["handovers"] = []map[string]any{{"atReading": "10650", "salesman": "Synthetic salesman C"}}
	save(shift2, body2)
	litres := map[string]string{}
	for _, st := range v.Settlement {
		litres[st.Salesman] = st.Litres
	}
	if litres["Synthetic salesman B"] != "45" || litres["Synthetic salesman C"] != "55" {
		t.Fatalf("settlement split at the handover: %+v", v.Settlement)
	}
	delete(rd0, "handovers")
	body2["version"] = v.Version
	save(shift2, body2)
	w.must(201, "POST", base+"/shifts/"+shift2+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman B", "amount": "6900", "counted": "6900"})
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+shift2, nil), &v); err != nil || len(v.Handovers) != 1 {
		t.Fatalf("shift handovers: %v %+v", err, v.Handovers)
	}
	if v.CashCount["500"] != 13 || v.CashCount["50"] != 2 {
		t.Fatalf("cash count kept: %v", v.CashCount)
	}
	if p := strings.Join(v.Check.Problems, " "); len(v.Check.Problems) != 1 || !strings.Contains(p, "1 tank dip(s)") {
		t.Fatalf("dip should hold the close: %v", v.Check.Problems)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift2+"/close", closeBody(t, w, base, shift2)); st != 409 || !strings.Contains(string(b), "tank dip") {
		t.Fatalf("close over a pending dip: %d %s", st, b)
	}
	// A second person approves the dip: the 10 L shortage posts once as a stock adjustment.
	// The dip reads 10 L less than the book: an approval names a cause that fits it.
	if st, b := other("POST", base+"/dips/"+dip.ID+"/check", map[string]any{"approve": true, "reason": "Suspected evaporation"}); st != 422 || !strings.Contains(string(b), "Choose the cause") {
		t.Fatalf("dip approved without a cause: %d %s", st, b)
	}
	if st, b := other("POST", base+"/dips/"+dip.ID+"/check", map[string]any{"approve": true, "reason": "More fuel", "cause": "excess"}); st != 422 || !strings.Contains(string(b), "reads less") {
		t.Fatalf("excess on a short dip: %d %s", st, b)
	}
	st, b := other("POST", base+"/dips/"+dip.ID+"/check", map[string]any{"approve": true, "reason": "Suspected evaporation", "cause": "evaporation"})
	var checked struct{ Status, AdjustmentNo string }
	if st != 200 || json.Unmarshal(b, &checked) != nil || checked.Status != "approved" || checked.AdjustmentNo == "" {
		t.Fatalf("check: %d %s", st, b)
	}
	if st, _ := other("POST", base+"/dips/"+dip.ID+"/check", map[string]any{"approve": true, "reason": "Again", "cause": "evaporation"}); st != 409 {
		t.Fatalf("checked twice: %d", st)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM stock_docs s JOIN pump_dips d ON d.adjustment_id = s.id WHERE s.status = 'posted' AND s.company_id = '%s'`, w.co)); n != 1 {
		t.Fatalf("adjustments: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries j JOIN pump_dips d ON d.adjustment_id = j.source_id WHERE j.source = 'inventory.stock_adjustment' AND j.company_id = '%s'`, w.co)); n != 1 {
		t.Fatalf("adjustment journal: %d", n)
	}
	if h := onHand(hsd); h != "19000" {
		t.Fatalf("stock after dip: %s", h)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift2+"/close", closeBody(t, w, base, shift2)); st != 409 || !strings.Contains(string(b), "fleet card clearing account") {
		t.Fatalf("fleet tender without its account: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc, "bankAccountId": bankAcc, "fleetAccountId": bankAcc})
	w.must(200, "POST", base+"/shifts/"+shift2+"/close", closeBody(t, w, base, shift2))
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM payments WHERE party_id = '%s' AND account_id = '%s' AND amount = 1000 AND mode = 'card' AND instrument_no = 'FC-77'`, cash, bankAcc)); n != 1 {
		t.Fatalf("fleet card receipt: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM pump_counter_sales c JOIN sales_invoices i ON i.id = c.invoice_id
		WHERE c.shift_id = '%s' AND i.status = 'posted' AND i.total = 500 AND i.cgst + i.sgst = 76.27 AND i.amount_paid = 500`, shift2)); n != 1 {
		t.Fatalf("counter sale invoice: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id
		WHERE j.source = 'pump.shift' AND j.source_id = '%s' AND l.account_id = '%s' AND l.credit = 100`, shift2, overAcc)); n != 1 {
		t.Fatalf("cash over posted: %d", n)
	}
	if h := onHand(lube); h != "18" {
		t.Fatalf("engine oil on hand: %s", h)
	}
	// What the closed shift posted cannot be cancelled behind its back from Sales, Finance or Inventory.
	var slipInv, tenderPay string
	if err := w.pool.QueryRow(context.Background(), `SELECT invoice_id::text FROM pump_credit_slips WHERE shift_id = $1`, shift2).Scan(&slipInv); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT payment_id::text FROM pump_tenders WHERE shift_id = $1 AND mode = 'cash'`, shift2).Scan(&tenderPay); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/sales/invoices/"+slipInv+"/cancel", map[string]any{"reason": "Wrong slip"}); st != 409 || !strings.Contains(string(b), "Fuel station shift 2") || !strings.Contains(string(b), "credit note") {
		t.Fatalf("cancel a pump bill from Sales: %d %s", st, b)
	}
	if st, b := w.call("POST", w.base+"/finance/payments/"+tenderPay+"/cancel", map[string]any{"reason": "Wrong", "date": today}); st != 409 || !strings.Contains(string(b), "Fuel station shift 2") {
		t.Fatalf("cancel a pump receipt from Finance: %d %s", st, b)
	}
	if h := onHand(hsd); h != "18900" || summaryInvoices() != 3 || receipts() != 4 {
		t.Fatalf("after shift 2: %s %d %d", h, summaryInvoices(), receipts())
	}
	// Salesman B's 100 L in shift 2: 45 L at ₹90 (the 5 L of testing came off the first stretch) and
	// 55 L at ₹92 after the change.
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/salesmen?branch="+br+"&from="+today+"&to="+today, nil), &sm); err != nil {
		t.Fatal(err)
	}
	if b := sm.Rows[len(sm.Rows)-1]; b.Shift != 2 || b.Litres != "100" || b.Value != "9110.00" {
		t.Fatalf("salesman across the rate change: %+v", sm.Rows)
	}
	// The slip is an approved invoice to the customer: 30 L at ₹90, the vehicle on it.
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices i JOIN pump_credit_slips s ON s.invoice_id = i.id
		WHERE i.customer_id = '%s' AND i.status = 'posted' AND i.total = 2655 AND i.reference = 'Slip S-101' AND i.notes = 'Vehicle JH01AB1234'`, w.cust)); n != 1 {
		t.Fatalf("credit slip invoice: %d", n)
	}
	// The next dip carries on from the checked level: 7,390 L less the 100 L shift 2 sold and the 5 L
	// of its testing fuel poured into T2, the same calculation the DSR and the stock check use.
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "7285"}), &dip); err != nil {
		t.Fatal(err)
	}
	if dip.Book != "7285.000" || dip.Status != "matched" {
		t.Fatalf("next dip: %+v", dip)
	}
	// A tanker of 4,000 L on an approved purchase bill unloads into T1: the dips give 3,990 L, 10 L short.
	billID := w.field(w.must(201, "POST", w.base+"/purchase/bills", map[string]any{"branchId": br, "supplierId": w.sup, "supplierInvoiceNo": "OMC-4001",
		"supplierInvoiceDate": today, "billDate": today, "dueDate": today, "lines": []map[string]any{fuel(hsd, "High speed diesel", "4000", "85")}}), "id")
	approve(w.base + "/purchase/bills/" + billID)
	if h := onHand(hsd); h != "22900" {
		t.Fatalf("stock after the bill: %s", h)
	}
	var open []struct {
		BillID string
		LineNo int
		Litres string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/receipt-lines?tank="+t1, nil), &open); err != nil || len(open) != 1 || open[0].BillID != billID || open[0].Litres != "4000" {
		t.Fatalf("receipt lines: %v %+v", err, open)
	}
	unload := map[string]any{"tankId": t1, "billId": billID, "lineNo": 1, "vehicle": "jh02c5678", "receivedAt": time.Now().Format(time.RFC3339Nano),
		"dipBefore": "7285", "dipAfter": "7200", "densityChallan": "830.0", "densityMeasured": "829.0", "temperature": "31.5"}
	if st, b := w.call("POST", base+"/receipts", unload); st != 422 || !strings.Contains(string(b), "above the dip before") {
		t.Fatalf("dip after below before: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/receipts", map[string]any{"tankId": t3, "billId": billID, "lineNo": 1, "vehicle": "X1", "receivedAt": unload["receivedAt"],
		"dipBefore": "1", "dipAfter": "2", "densityChallan": "830", "densityMeasured": "830"}); st != 422 || !strings.Contains(string(b), "not the product of tank") {
		t.Fatalf("wrong tank: %d %s", st, b)
	}
	unload["dipAfter"] = "11275"
	var rec struct{ ID, Billed, Received, Difference, Status string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/receipts", unload), &rec); err != nil || rec.Status != "pending" || rec.Received != "3990.000" || rec.Difference != "-10.000" {
		t.Fatalf("receipt: %v %+v", err, rec)
	}
	if st, b := w.call("POST", base+"/receipts", unload); st != 422 || !strings.Contains(string(b), "already unloaded") {
		t.Fatalf("unloaded twice: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "tanker receipt") {
		t.Fatalf("day close over a pending receipt: %d %s", st, b)
	}
	if st, _ := w.call("POST", base+"/receipts/"+rec.ID+"/check", map[string]any{"approve": true, "reason": "Mine"}); st != 403 {
		t.Fatalf("self check of a receipt: %d", st)
	}
	st, b = other("POST", base+"/receipts/"+rec.ID+"/check", map[string]any{"approve": true, "reason": "Transit loss noted with the transporter"})
	if st != 200 || json.Unmarshal(b, &checked) != nil || checked.Status != "approved" || checked.AdjustmentNo == "" {
		t.Fatalf("receipt check: %d %s", st, b)
	}
	if h := onHand(hsd); h != "22890" {
		t.Fatalf("stock after the receipt: %s", h)
	}
	var recAdj string
	if err := w.pool.QueryRow(context.Background(), `SELECT adjustment_id::text FROM pump_receipts WHERE id = $1`, rec.ID).Scan(&recAdj); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/inventory/adjustments/"+recAdj+"/cancel", map[string]any{"reason": "Wrong"}); st != 409 || !strings.Contains(string(b), "tanker receipt stands on") {
		t.Fatalf("cancel a pump adjustment from Inventory: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "15001"}); st != 422 || !strings.Contains(string(b), "Tank holds 15000.000 L") {
		t.Fatalf("dip above capacity: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "1", "waterMm": "-3"}); st != 422 || !strings.Contains(string(b), "water at the bottom") {
		t.Fatalf("negative water: %d %s", st, b)
	}
	// The 10 L short is claimed from the transporter: ₹850 at the bill's rate, recovered later.
	claim := w.field(w.must(201, "POST", base+"/claims", map[string]any{"receiptId": rec.ID, "against": "Synthetic Transport Co", "reference": "CLM-1"}), "id")
	if st, b := w.call("POST", base+"/claims", map[string]any{"receiptId": rec.ID, "against": "Again"}); st != 409 || !strings.Contains(string(b), "already raised") {
		t.Fatalf("claim twice: %d %s", st, b)
	}
	var claims []struct{ Litres, Amount, Status string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/claims?branch="+br, nil), &claims); err != nil || len(claims) != 1 || claims[0].Litres != "10" || claims[0].Amount != "850.00" || claims[0].Status != "raised" {
		t.Fatalf("claims: %v %+v", err, claims)
	}
	var incomeAcc string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND group_code = 'other_income' AND is_active ORDER BY code LIMIT 1`, w.co).Scan(&incomeAcc); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", base+"/claims/"+claim+"/recover", map[string]any{"day": today, "amount": "900", "accountId": cashAcc, "recoveryAccount": incomeAcc}); st != 422 || !strings.Contains(string(b), "was claimed") {
		t.Fatalf("recovered more than claimed: %d %s", st, b)
	}
	w.must(204, "POST", base+"/claims/"+claim+"/recover", map[string]any{"day": today, "amount": "850", "accountId": cashAcc, "recoveryAccount": incomeAcc})
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries WHERE source = 'pump.claim' AND source_id = '%s' AND status = 'posted' AND total = 850`, claim)); n != 1 {
		t.Fatalf("claim recovery journal: %d", n)
	}
	if st, b := w.call("POST", base+"/claims/"+claim+"/drop", map[string]any{"reason": "late"}); st != 409 || !strings.Contains(string(b), "already recovered") {
		t.Fatalf("drop a recovered claim: %d %s", st, b)
	}
	// The tank's book now counts the 3,990 L the tank took.
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": t1, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "11275", "waterMm": "12"}), &dip); err != nil {
		t.Fatal(err)
	}
	if dip.Book != "11275.000" || dip.Status != "matched" {
		t.Fatalf("dip after the tanker: %+v", dip)
	}
	var dl []struct{ WaterMM *string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/dips?branch="+br, nil), &dl); err != nil || len(dl) == 0 || dl[0].WaterMM == nil || *dl[0].WaterMM != "12" {
		t.Fatalf("water in the dip list: %v %+v", err, dl)
	}
	var recs []struct{ Status, AdjustmentNo, Difference string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/receipts?branch="+br, nil), &recs); err != nil || len(recs) != 1 || recs[0].AdjustmentNo != checked.AdjustmentNo || recs[0].Difference != "-10.000" {
		t.Fatalf("receipt list: %v %+v", err, recs)
	}
	// The day closes only on a closing dip of every active tank, taken after its last shift.
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "closing dip of tank T2, T3") {
		t.Fatalf("day close without closing dips: %d %s", st, b)
	}
	w.must(201, "POST", base+"/dips", map[string]any{"tankId": t2, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "9605"})
	w.must(201, "POST", base+"/dips", map[string]any{"tankId": t3, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "9702"})
	// The oil companies' daily records: each tank's density, then each nozzle's 5-litre check.
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "density register") {
		t.Fatalf("day close without densities: %d %s", st, b)
	}
	for _, tk := range []string{t1, t2, t3} {
		w.must(201, "POST", base+"/densities", map[string]any{"tankId": tk, "day": today, "observed": "830.0", "temperature": "30.0", "at15": "840.0"})
	}
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "5-litre measure check of nozzle N1") {
		t.Fatalf("day close without measure checks: %d %s", st, b)
	}
	for _, nz := range []string{n1, n2, n3} {
		w.must(201, "POST", base+"/measure-checks", map[string]any{"nozzleId": nz, "measuredMl": 5005})
	}
	// Each closed shift's cash goes from the shift manager to the day manager, who accepts it with a count.
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "not accepted the cash of shift 1, 2") {
		t.Fatalf("day close before cash is accepted: %d %s", st, b)
	}
	var dayMgr string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email = 'checker.pump@example.invalid'`).Scan(&dayMgr); err != nil {
		t.Fatal(err)
	}
	var meID string
	if err := w.pool.QueryRow(context.Background(), `SELECT h.to_user::text FROM pump_cash_handovers h WHERE h.stage = 'salesman' LIMIT 1`).Scan(&meID); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", base+"/shifts/"+shift+"/cash-handovers/day", map[string]any{"amount": "11450", "toUserId": meID}); st != 422 || !strings.Contains(string(b), "someone else") {
		t.Fatalf("handover to oneself: %d %s", st, b)
	}
	h1 := w.field(w.must(201, "POST", base+"/shifts/"+shift+"/cash-handovers/day", map[string]any{"amount": "11450", "toUserId": dayMgr}), "id")
	h2 := w.field(w.must(201, "POST", base+"/shifts/"+shift2+"/cash-handovers/day", map[string]any{"amount": "6900", "toUserId": dayMgr}), "id")
	if st, b := w.call("POST", base+"/cash-handovers/"+h1+"/accept", map[string]any{"counted": "11450"}); st != 403 || !strings.Contains(string(b), "Only the day manager") {
		t.Fatalf("accepted by the sender: %d %s", st, b)
	}
	if st, b := other("POST", base+"/cash-handovers/"+h2+"/accept", map[string]any{"counted": "6800"}); st != 422 || !strings.Contains(string(b), "say why") {
		t.Fatalf("short count without a reason: %d %s", st, b)
	}
	if st, b := other("POST", base+"/cash-handovers/"+h1+"/accept", map[string]any{"counted": "11450"}); st != 204 {
		t.Fatalf("accept shift 1 cash: %d %s", st, b)
	}
	// A difference names who answers for it.
	if st, b := other("POST", base+"/cash-handovers/"+h2+"/accept", map[string]any{"counted": "6800", "note": "₹100 short in the bundle"}); st != 422 || !strings.Contains(string(b), "who answers") {
		t.Fatalf("short count without a responsible person: %d %s", st, b)
	}
	if st, b := other("POST", base+"/cash-handovers/"+h2+"/accept", map[string]any{"counted": "6800", "note": "₹100 short in the bundle", "employeeId": emp.String()}); st != 204 {
		t.Fatalf("accept shift 2 cash: %d %s", st, b)
	}
	// The day manager's view: both shifts, their cash, and the handovers with the ₹100 difference.
	var sum struct {
		Shifts []struct {
			No           int
			Cash         string
			AcceptedCash *string
		}
		Handovers []struct {
			Stage      string
			Difference *string
		}
		Totals struct{ Counted, Accepted string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/days/"+day+"/summary", nil), &sum); err != nil || len(sum.Shifts) != 2 || sum.Totals.Counted != "18350.00" || sum.Totals.Accepted != "18250.00" {
		t.Fatalf("day summary: %v %+v", err, sum)
	}
	diff := false
	for _, h := range sum.Handovers {
		if h.Stage == "day" && h.Difference != nil && *h.Difference == "-100.00" {
			diff = true
		}
	}
	if !diff || len(sum.Handovers) != 5 {
		t.Fatalf("day handovers: %+v", sum.Handovers)
	}
	// The ₹100 difference holds the day until another manager approves how it is settled: recovered
	// from the employee responsible, owed under Salary advances for payroll to recover.
	if st, b := w.call("POST", base+"/days/"+day+"/close", nil); st != 409 || !strings.Contains(string(b), "cash difference at handover of shift 2 (-100.00)") {
		t.Fatalf("day close with an unresolved difference: %d %s", st, b)
	}
	if st, b := other("POST", base+"/cash-handovers/"+h2+"/resolve", map[string]any{"resolution": "recover", "note": "Recover from salary"}); st != 403 || !strings.Contains(string(b), "Another manager") {
		t.Fatalf("resolved by the day manager who counted it: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/cash-handovers/"+h2+"/resolve", map[string]any{"resolution": "excess_income", "accountId": cashAcc, "note": "Wrong way"}); st != 422 || !strings.Contains(string(b), "recover it or write it off") {
		t.Fatalf("shortage taken as income: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/cash-handovers/"+h1+"/resolve", map[string]any{"resolution": "recover", "note": "Nothing to settle"}); st != 409 || !strings.Contains(string(b), "no difference") {
		t.Fatalf("resolve without a difference: %d %s", st, b)
	}
	w.must(204, "POST", base+"/cash-handovers/"+h2+"/resolve", map[string]any{"resolution": "recover", "note": "Recover ₹100 from E001's next salary"})
	if st, b := w.call("POST", base+"/cash-handovers/"+h2+"/resolve", map[string]any{"resolution": "recover", "note": "Again"}); st != 409 {
		t.Fatalf("resolve twice: %d %s", st, b)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries j WHERE j.source = 'pump.cashdiff' AND j.source_id = '%s' AND j.status = 'posted' AND j.total = 100
		AND EXISTS (SELECT 1 FROM journal_lines l JOIN accounts a ON a.id = l.account_id WHERE l.entry_id = j.id AND a.system_key = 'salary_advances' AND l.debit = 100)
		AND EXISTS (SELECT 1 FROM journal_lines l WHERE l.entry_id = j.id AND l.account_id = '%s' AND l.credit = 100)`, h2, cashAcc)); n != 1 {
		t.Fatalf("cash difference journal: %d", n)
	}
	var hv []struct {
		ID                               string
		Responsible, Resolution, EntryNo *string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/days/"+day+"/summary", nil), &struct {
		Handovers *[]struct {
			ID                               string
			Responsible, Resolution, EntryNo *string
		}
	}{&hv}); err != nil {
		t.Fatal(err)
	}
	for _, h := range hv {
		if h.ID == h2 && (h.Responsible == nil || !strings.Contains(*h.Responsible, "E001") || h.Resolution == nil || *h.Resolution != "recover" || h.EntryNo == nil) {
			t.Fatalf("resolved handover view: %+v", h)
		}
	}
	// Payroll's list of what to recover (Cursor contract C-PAY-1): E001 owes the ₹50 shift shortage and
	// the ₹100 handover shortage, ₹150 together.
	var owed struct {
		Rows   []struct{ Employee, Amount string }
		Totals []struct{ Employee, Amount string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/shortages?branch="+br+"&from="+today+"&to="+today, nil), &owed); err != nil ||
		len(owed.Rows) != 2 || len(owed.Totals) != 1 || owed.Totals[0].Amount != "150.00" {
		t.Fatalf("recoverables: %v %+v", err, owed)
	}
	w.must(204, "POST", base+"/days/"+day+"/close", nil)
	// The stock check sets the shared stock of each fuel against its tanks' books.
	var sc []struct {
		Item, Stock, Tanks string
		Difference         *string
		Lines              []struct {
			Tank string
			Book *string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/stock-check?branch="+br, nil), &sc); err != nil || len(sc) != 2 || sc[0].Item != "High speed diesel" || len(sc[0].Lines) != 2 || sc[0].Difference == nil {
		t.Fatalf("stock check: %v %+v", err, sc)
	}
	var dips []struct {
		Status       string
		AdjustmentNo *string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/dips?branch="+br, nil), &dips); err != nil || len(dips) != 7 {
		t.Fatalf("dip list: %v %+v", err, dips)
	}
	// The Daily Stock Register: an earlier day's dip opens T1; the tanker, the two shifts and the 5 L
	// of testing fuel poured into T2 make the book, and the day's last dip (11,275 L) closes it. T2's
	// row takes the 5 L in.
	w.run(`INSERT INTO pump_dips (company_id, tank_id, measured_at, measured, book, status) VALUES ($1, $2, now() - interval '3 days', 9000, 9000, 'matched')`, w.co, t1)
	var dsr struct {
		Rows []struct {
			Tank, Receipts, Sales, Testing, Meter string
			TestingTransfer                       string
			Opening, Book, Closing, Variation     *string
			LimitPct                              *string
			Beyond                                bool
		}
		Totals []struct {
			Tank, Receipts, Sales, Variation string
			Beyond                           bool
		}
	}
	// HSD may lose 0.60% of its sales; T1's 1,010 L short is far beyond it.
	if st, b := w.call("PUT", base+"/branches/"+br+"/loss-limits", map[string]any{"itemId": hsd, "pct": "12"}); st != 422 || !strings.Contains(string(b), "from 0 to 10") {
		t.Fatalf("loss limit above 10: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/branches/"+br+"/loss-limits", map[string]any{"itemId": hsd, "pct": "0.6"})
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/dsr?branch="+br+"&from="+today+"&to="+today, nil), &dsr); err != nil || len(dsr.Rows) != 3 || len(dsr.Totals) != 3 {
		t.Fatalf("dsr: %v %+v", err, dsr)
	}
	r1 := dsr.Rows[0]
	if !r1.Beyond || r1.LimitPct == nil || *r1.LimitPct != "0.60" || !dsr.Totals[0].Beyond {
		t.Fatalf("dsr limit: %+v %+v", r1, dsr.Totals[0])
	}
	if r1.Tank != "T1" || r1.Receipts != "3990.000" || r1.Sales != "700.000" || r1.TestingTransfer != "-5.000" || r1.Opening == nil || r1.Closing == nil || *r1.Closing != "11275.000" || r1.Book == nil || r1.Variation == nil {
		t.Fatalf("dsr T1: %+v", r1)
	}
	parse := func(s string) float64 { var f float64; fmt.Sscan(s, &f); return f }
	if b := parse(*r1.Opening) + 3990 - 700 - 5; parse(*r1.Book) != b || parse(*r1.Variation) != 11275-b {
		t.Fatalf("dsr T1 sums: %+v", r1)
	}
	if r2 := dsr.Rows[1]; r2.Tank != "T2" || r2.TestingTransfer != "5.000" {
		t.Fatalf("dsr T2 takes the testing fuel in: %+v", r2)
	}
	if st, _ := w.call("GET", base+"/report/dsr?branch="+br+"&from="+today+"&to=2020-01-01", nil); st != 422 {
		t.Fatalf("dsr dates: %d", st)
	}

	// The bank settles the UPI tenders, which wait in the bank account: ₹985 arrives, ₹15 kept as its fee.
	var feeAcc, otherIncome string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND group_code = 'indirect_expenses' AND is_active ORDER BY code LIMIT 1`, w.co).Scan(&feeAcc); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM accounts WHERE company_id = $1 AND group_code = 'other_income' AND is_active ORDER BY code LIMIT 1`, w.co).Scan(&otherIncome); err != nil {
		t.Fatal(err)
	}
	// Money that has nothing to do with the pump arrives in the same bank account: ₹50,000.
	unrelated := w.field(w.must(201, "POST", w.base+"/finance/journals", map[string]any{"branchId": br, "date": today, "narration": "Synthetic unrelated receipt into the shared bank account",
		"lines": []map[string]any{{"accountId": bankAcc, "debit": "50000.00"}, {"accountId": otherIncome, "credit": "50000.00"}}}), "id")
	w.must(200, "POST", w.base+"/finance/journals/"+unrelated+"/approve", nil)
	set := map[string]any{"branchId": br, "day": today, "mode": "upi", "requestKey": "6f1c2a8e-0d4b-4d1f-9a1e-1a2b3c4d5e6f", "fromAccountId": bankAcc, "toAccountId": cashAcc, "gross": "1000", "charges": "15", "chargeAccountId": cashAcc, "reference": "UPI-SET-1"}
	if st, b := w.call("POST", base+"/settlements", set); st != 422 || !strings.Contains(string(b), "expense account") {
		t.Fatalf("settlement charges to a cash account: %d %s", st, b)
	}
	set["chargeAccountId"] = feeAcc
	// The limit is the UPI tenders still unsettled (₹11,100), not the bank balance (₹61,100).
	set["gross"] = "11100.01"
	if st, b := w.call("POST", base+"/settlements", set); st != 422 || !strings.Contains(string(b), "₹11100.00; a settlement takes no more than that") {
		t.Fatalf("settlement above the UPI tenders, under the bank balance: %d %s", st, b)
	}
	// Card tenders are none, so a card settlement may take nothing, though the bank holds UPI money.
	if st, b := w.call("POST", base+"/settlements", map[string]any{"branchId": br, "day": today, "mode": "card", "toAccountId": cashAcc, "gross": "10", "reference": "CARD-0"}); st != 422 || !strings.Contains(string(b), "₹0.00") {
		t.Fatalf("card settlement with no card tenders: %d %s", st, b)
	}
	set["gross"] = "1000"
	if st, b := w.call("POST", base+"/settlements", map[string]any{"branchId": br, "day": today, "mode": "card", "toAccountId": cashAcc, "gross": "10", "reference": ""}); st != 422 || !strings.Contains(string(b), "settlement number") {
		t.Fatalf("settlement without a reference: %d %s", st, b)
	}
	setID := w.field(w.must(201, "POST", base+"/settlements", set), "id")
	// A retry of the same submit gets the same settlement and posts nothing more; the same bank
	// number under a new submit is refused; the same key with other figures is refused.
	if id := w.field(w.must(200, "POST", base+"/settlements", set), "id"); id != setID {
		t.Fatalf("settlement retry: %s %s", id, setID)
	}
	set2 := map[string]any{}
	for k, v := range set {
		set2[k] = v
	}
	delete(set2, "requestKey")
	if st, b := w.call("POST", base+"/settlements", set2); st != 422 || !strings.Contains(string(b), "already posted") {
		t.Fatalf("settlement re-submitted under the same number: %d %s", st, b)
	}
	// The same key with another amount, day, destination account or number is a conflict.
	for field, v := range map[string]any{"gross": "900", "day": yesterdayOf(today), "toAccountId": feeAcc, "reference": "UPI-SET-OTHER"} {
		changed := map[string]any{}
		for k, x := range set {
			changed[k] = x
		}
		changed[field] = v
		if st, b := w.call("POST", base+"/settlements", changed); st != 409 || !strings.Contains(string(b), "already used for a settlement with another") {
			t.Fatalf("settlement key reused with another %s: %d %s", field, st, b)
		}
	}
	if n := w.count(`SELECT count(*) FROM journal_entries WHERE source = 'pump.settlement'`); n != 1 {
		t.Fatalf("settlement journals after retries: %d", n)
	}
	// Two submits at once with different numbers cannot both take UPI money that is not left:
	// ₹10,100 is unsettled, each asks for just over half.
	held := 10100.0
	half := fmt.Sprintf("%.2f", held/2+1)
	codes := make(chan int, 2)
	for _, ref := range []string{"RACE-A", "RACE-B"} {
		go func(ref string) {
			st, _ := w.call("POST", base+"/settlements", map[string]any{"branchId": br, "day": today, "mode": "upi", "toAccountId": cashAcc, "gross": half, "reference": ref})
			codes <- st
		}(ref)
	}
	if a, b := <-codes, <-codes; a+b != 201+422 {
		t.Fatalf("concurrent settlements over the unsettled UPI money: %d %d", a, b)
	}
	var raced string
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM pump_settlements WHERE reference LIKE 'RACE-%'`).Scan(&raced); err != nil {
		t.Fatal(err)
	}
	// A wrong settlement is reversed by a linked journal; the row stays, and its number may be used again.
	if st, b := w.call("POST", base+"/settlements/"+raced+"/reverse", map[string]any{"reason": "x"}); st != 422 {
		t.Fatalf("reverse without a reason: %d %s", st, b)
	}
	w.must(204, "POST", base+"/settlements/"+raced+"/reverse", map[string]any{"reason": "Posted against the wrong bank line"})
	if st, b := w.call("POST", base+"/settlements/"+raced+"/reverse", map[string]any{"reason": "Again"}); st != 409 {
		t.Fatalf("reverse twice: %d %s", st, b)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries r JOIN journal_entries o ON o.id = r.reversal_of WHERE o.source = 'pump.settlement' AND o.source_id = '%s'`, raced)); n != 1 {
		t.Fatalf("settlement reversal journal: %d", n)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM journal_entries j WHERE j.source = 'pump.settlement' AND j.source_id = '%s' AND j.status = 'posted' AND j.total = 1000
		AND (SELECT count(*) FROM journal_lines l WHERE l.entry_id = j.id) = 3`, setID)); n != 1 {
		t.Fatalf("settlement journal: %d", n)
	}
	var sets struct {
		Rows []struct {
			Net, EntryNo, Mode string
			Reversed           *string
		}
		Pending []struct{ Mode, Tendered, Settled, Outstanding, Reversed, Balance string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/settlements?branch="+br+"&from="+today+"&to="+today, nil), &sets); err != nil || len(sets.Rows) != 2 ||
		sets.Rows[0].Net != "985.00" || sets.Rows[0].EntryNo == "" || sets.Rows[0].Mode != "upi" || sets.Rows[1].Reversed == nil || len(sets.Pending) < 2 {
		t.Fatalf("settlements: %v %+v", err, sets)
	}
	// UPI: tendered 11,100, settled 1,000 (the reversed one does not count), outstanding 10,100,
	// reversed shown apart; the bank balance carries the unrelated money too.
	for _, p := range sets.Pending {
		if p.Mode == "upi" && (p.Tendered != "11100.00" || p.Settled != "1000.00" || p.Outstanding != "10100.00" || p.Reversed != "5051.00" || parseMoney(p.Balance) <= parseMoney(p.Outstanding)) {
			t.Fatalf("upi pending: %+v", sets.Pending)
		}
	}

	// The customer's credit statement for the period lists its slip with the invoice and what is owed.
	var stmt struct {
		Rows []struct {
			SlipNo, Vehicle, Amount, Due string
			InvoiceNo                    *string
		}
		Products []struct{ Product, Litres, Amount string }
		Total    string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/statement?customer="+w.cust+"&from="+today+"&to="+today, nil), &stmt); err != nil || len(stmt.Rows) != 1 ||
		stmt.Rows[0].SlipNo != "S-101" || stmt.Rows[0].Amount != "2655.00" || stmt.Rows[0].InvoiceNo == nil || stmt.Total != "2655.00" || len(stmt.Products) != 1 || stmt.Products[0].Litres != "30.000" {
		t.Fatalf("credit statement: %v %+v", err, stmt)
	}

	// The DSR, the margin and the statement download as CSV or Excel.
	if st, b := w.call("GET", base+"/report/dsr?branch="+br+"&from="+today+"&to="+today+"&format=csv", nil); st != 200 || !strings.HasPrefix(string(b), "Day,Tank,Product,Opening,Receipts,Meter,Testing,Testing between tanks") {
		t.Fatalf("dsr csv: %d %.80s", st, b)
	}
	if st, b := w.call("GET", base+"/report/statement?customer="+w.cust+"&from="+today+"&to="+today+"&format=xlsx", nil); st != 200 || !bytes.HasPrefix(b, []byte("PK")) {
		t.Fatalf("statement xlsx: %d %.20q", st, b)
	}
	if st, b := w.call("GET", base+"/report/margin?branch="+br+"&from="+today+"&to="+today+"&format=csv", nil); st != 200 || !strings.Contains(string(b), "High speed diesel") {
		t.Fatalf("margin csv: %d %.80s", st, b)
	}

	// Margin a litre: what the pump billed against what the branch paid for the fuel.
	var margin []struct {
		Product, Litres, Sales, CostFrom string
		SaleRate, CostRate, MarginRate   *string
		Margin                           *string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/margin?branch="+br+"&from="+today+"&to="+today, nil), &margin); err != nil || len(margin) == 0 {
		t.Fatalf("margin: %v %d", err, len(margin))
	}
	var hsdRow = -1
	for i, m := range margin {
		if m.Product == "High speed diesel" {
			hsdRow = i
		}
	}
	if hsdRow < 0 || margin[hsdRow].CostRate == nil || *margin[hsdRow].CostRate != "85.00" || margin[hsdRow].CostFrom != "dates" || margin[hsdRow].Margin == nil {
		t.Fatalf("diesel margin: %+v", margin)
	}
	m := margin[hsdRow]
	if d := parse(*m.Margin) - (parse(m.Sales) - 85*parse(m.Litres)); d > 0.02 || d < -0.02 {
		t.Fatalf("diesel margin sum: %+v", m)
	}

	// Compliance register: licences, stamping per nozzle, with what falls due.
	if st, b := w.call("POST", base+"/compliance", map[string]any{"branchId": br, "kind": "stamping", "reference": "LM-1", "validUntil": today}); st != 422 || !strings.Contains(string(b), "one nozzle") {
		t.Fatalf("stamping without nozzle: %d %s", st, b)
	}
	soon := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	later := time.Now().AddDate(1, 0, 0).Format("2006-01-02")
	past := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
	w.must(201, "POST", base+"/compliance", map[string]any{"branchId": br, "kind": "explosives_licence", "reference": "PESO/P/123", "validUntil": later})
	stamp := w.field(w.must(201, "POST", base+"/compliance", map[string]any{"branchId": br, "kind": "stamping", "nozzleId": n1, "reference": "LM-77", "validUntil": past}), "id")
	w.must(201, "POST", base+"/compliance", map[string]any{"branchId": br, "kind": "fire_safety", "reference": "FS-9", "validUntil": soon})
	var reg []struct {
		ID, Kind, Status, Reference string
		Nozzle                      *string
		DaysLeft                    int
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/compliance?branch="+br, nil), &reg); err != nil || len(reg) != 3 ||
		reg[0].Status != "overdue" || reg[0].Nozzle == nil || *reg[0].Nozzle != "N1" || reg[1].Status != "due" || reg[2].Status != "valid" {
		t.Fatalf("compliance register: %v %+v", err, reg)
	}
	w.must(200, "PUT", base+"/compliance/"+stamp, map[string]any{"branchId": br, "kind": "stamping", "nozzleId": n1, "reference": "LM-78", "validUntil": later})
	if err := json.Unmarshal(w.must(200, "GET", base+"/compliance?branch="+br, nil), &reg); err != nil || reg[0].Status != "due" || reg[2].Reference != "LM-78" && reg[1].Reference != "LM-78" {
		t.Fatalf("stamping renewed: %v %+v", err, reg)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE company_id = '%s' AND action LIKE 'pump.%%'`, w.co)); n < 20 {
		t.Fatalf("audit rows: %d", n)
	}

	// The module switched off for the company and removed from the deployment (after a verified
	// backup), then reinstalled: the Common ledger reads its posted vouchers all along.
	postedN := w.count(`SELECT count(*) FROM journal_entries WHERE source LIKE 'pump%' AND status = 'posted'`)
	if postedN == 0 {
		t.Fatal("no pump vouchers to read")
	}
	readLedger := func(stage string) {
		t.Helper()
		b := w.must(200, "GET", w.base+"/finance/day-book?from="+today+"&to="+today, nil)
		if !strings.Contains(string(b), "Fuel station shift") {
			t.Fatalf("day book %s: no Fuel station shift voucher: %.300s", stage, b)
		}
	}
	readLedger("with the module on")
	w.run(`UPDATE pump_days SET status = 'closed', closed_at = COALESCE(closed_at, now()) WHERE company_id = $1`, w.co)
	if st, b := w.call("PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": false}}); st != 204 {
		t.Fatalf("off: %d %s", st, b)
	}
	readLedger("with the module off")
	store, err := backup.NewStore(w.backupDir, os.Getenv("SPJ_PG_BIN"), w.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	bk, err := store.Create(context.Background(), "manual-")
	if err != nil {
		t.Fatal(err)
	}
	w.must(204, "POST", w.base+"/business-modules/pump/remove", map[string]any{"backupName": bk.Name})
	readLedger("after the remove")
	w.must(200, "POST", w.base+"/business-modules/pump/install", nil)
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": true}})
	readLedger("after the reinstall")
	if n := w.count(`SELECT count(*) FROM journal_entries WHERE source LIKE 'pump%' AND status = 'posted'`); n != postedN {
		t.Fatalf("pump vouchers %d, then %d", postedN, n)
	}
}

// secondPumpUser signs in a second synthetic super admin, the checker of a dip someone else took.
func secondPumpUser(t *testing.T, w *billingWorld) func(method, path string, body any) (int, []byte) {
	t.Helper()
	hash, err := auth.HashPassword("Synthetic-Pump-Checker-1")
	if err != nil {
		t.Fatal(err)
	}
	w.run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin) VALUES ($1, 'checker.pump@example.invalid', 'Synthetic checker', $2, true)`, uuid.New(), hash)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": "checker.pump@example.invalid", "password": "Synthetic-Pump-Checker-1"}, nil); st != 200 {
		t.Fatalf("checker login: %d %s", st, b)
	}
	return func(method, path string, body any) (int, []byte) {
		return call(t, cl, w.baseURL, method, path, body, nil)
	}
}

// TestFuelOnCallDelivery is the Duet D3 proof for Fuel On Call Delivery on synthetic data: a
// separate branch runs a bowser (a mobile tank on a vehicle) filled from the pump by an ordinary
// stock transfer, which the bowser records as its receipt once the branch confirms the transfer
// arrived. Its trips run as shifts, and each delivery is a credit slip that names the customer, the
// vehicle or machine filled and the site; closing posts each as an approved invoice to its customer.
func TestFuelOnCallDelivery(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	approve := func(path string) {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal(w.must(200, "GET", path, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(200, "POST", path+"/approve", map[string]any{"version": doc["version"]})
	}
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": br, "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": hsd, "quantity": "10000", "rate": "85"}}}), "id")
	approve(w.base + "/inventory/adjustments/" + adj)

	// The delivery branch: its own location and branch, the same line of business.
	loc, focd := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIFO', 'Fuel on call')`, loc, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIFO', 'Fuel on call', 'branch', '{"state":"Maharashtra"}'::jsonb)`, focd, w.co, loc)
	w.run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) SELECT $1, company_id, business_type_id FROM branch_business_types WHERE branch_id = $2`, focd, w.br)
	// The Fuel station opens at the new branch only once it is switched on there.
	if st, b := w.call("GET", base+"/setup?branch="+focd.String(), nil); st != 403 {
		t.Fatalf("setup at a branch the module is off at: %d %s", st, b)
	}
	w.must(204, "PUT", w.base+"/business-modules/pump/branches/"+focd.String(), map[string]any{"enabled": true})
	fb := focd.String()
	onHand := func(branch uuid.UUID) string {
		t.Helper()
		var v string
		if err := w.pool.QueryRow(context.Background(), `SELECT trim_scale(COALESCE(sum(qty), 0))::text FROM stock_moves WHERE item_id = $1 AND branch_id = $2`, hsd, branch).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	if st, b := w.call("POST", base+"/tanks", map[string]any{"branchId": fb, "code": "B1", "name": "Bowser", "itemId": hsd, "capacity": "4000", "kind": "bowser"}); st != 422 || !strings.Contains(string(b), "registration") {
		t.Fatalf("bowser without vehicle: %d %s", st, b)
	}
	bowser := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": fb, "code": "B1", "name": "Bowser", "itemId": hsd, "capacity": "4000",
		"kind": "bowser", "vehicle": "jh03b4000"}), "id")
	var setup struct {
		Tanks []struct {
			Kind    string
			Vehicle *string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/setup?branch="+fb, nil), &setup); err != nil || len(setup.Tanks) != 1 || setup.Tanks[0].Kind != "bowser" || *setup.Tanks[0].Vehicle != "JH03B4000" {
		t.Fatalf("setup: %v %+v", err, setup)
	}
	meter := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": fb, "code": "BM1", "tankId": bowser}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": fb, "itemId": hsd, "rate": "90", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})
	cash := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASHF", "name": "Synthetic delivery cash", "stateCode": "27",
		"address": map[string]string{"line1": "Depot", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	w.must(204, "PUT", base+"/branches/"+fb, map[string]any{"customerId": cash})

	// 2,000 L go from the pump to the delivery branch by an ordinary stock transfer.
	tr := w.field(w.must(201, "POST", w.base+"/inventory/transfers", map[string]any{"branchId": br, "toBranchId": fb, "date": today,
		"lines": []map[string]any{{"itemId": hsd, "quantity": "2000", "rate": "85"}}}), "id")
	approve(w.base + "/inventory/transfers/" + tr)
	fill := map[string]any{"tankId": bowser, "transferId": tr, "lineNo": 1, "vehicle": "jh03b4000", "receivedAt": time.Now().Format(time.RFC3339Nano),
		"dipBefore": "0", "dipAfter": "2000", "densityChallan": "830", "densityMeasured": "830.5"}
	if st, b := w.call("POST", base+"/receipts", fill); st != 422 || !strings.Contains(string(b), "Confirm receipt") {
		t.Fatalf("fill before the transfer arrived: %d %s", st, b)
	}
	var tv map[string]any
	if err := json.Unmarshal(w.must(200, "GET", w.base+"/inventory/transfers/"+tr, nil), &tv); err != nil {
		t.Fatal(err)
	}
	w.must(200, "POST", w.base+"/inventory/transfers/"+tr+"/receive", map[string]any{"date": today, "version": tv["version"]})
	var lines []struct {
		TransferID *string
		LineNo     int
		Litres     string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/receipt-lines?tank="+bowser, nil), &lines); err != nil || len(lines) != 1 || lines[0].TransferID == nil || *lines[0].TransferID != tr {
		t.Fatalf("bowser fill lines: %v %+v", err, lines)
	}
	var rec struct{ Status, Received string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/receipts", fill), &rec); err != nil || rec.Status != "matched" || rec.Received != "2000.000" {
		t.Fatalf("bowser fill: %v %+v", err, rec)
	}
	if st, b := w.call("POST", base+"/receipts", fill); st != 422 || !strings.Contains(string(b), "already unloaded") {
		t.Fatalf("filled twice: %d %s", st, b)
	}
	if a, b := onHand(w.br), onHand(focd); a != "8000" || b != "2000" {
		t.Fatalf("stock after the fill: pump %s, delivery %s", a, b)
	}

	// Delivery charges are billed as a service item at ₹1.18 a litre, tax included.
	if st, b := w.call("PUT", base+"/branches/"+fb+"/delivery", map[string]any{"itemId": hsd, "rate": "1.18"}); st != 422 || !strings.Contains(string(b), "service item") {
		t.Fatalf("goods as delivery charge: %d %s", st, b)
	}
	charge := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "DELCH", "name": "Fuel delivery charge", "kind": "service", "hsn": "996519",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"}), "id")
	w.must(204, "PUT", base+"/branches/"+fb+"/delivery", map[string]any{"itemId": charge, "rate": "1.18"})

	// Orders booked before the trip, numbered per branch; one is cancelled.
	order := map[string]any{"branchId": fb, "customerId": w.cust, "site": "Synthetic brick kiln, Hariharganj road", "vehicle": "dg set 1", "itemId": hsd,
		"litres": "500", "wantedAt": time.Now().Add(2 * time.Hour).Format(time.RFC3339)}
	if st, b := w.call("POST", base+"/orders", map[string]any{"branchId": br, "customerId": w.cust, "site": "X", "vehicle": "Y", "itemId": hsd, "litres": "1",
		"wantedAt": time.Now().Format(time.RFC3339)}); st != 422 || !strings.Contains(string(b), "no active bowser") {
		t.Fatalf("order at a branch without a bowser: %d %s", st, b)
	}
	// A party Common holds from credit billing (Cursor contract C-HOLD-1, registered here as Common
	// will) is booked no order; with the hold gone it is.
	pump.SetPartyHold(func(ctx context.Context, tx pgx.Tx, company, customer uuid.UUID) (string, error) {
		if customer.String() == w.cust {
			return "Synthetic hold: a bill of this party is overdue more than 60 days.", nil
		}
		return "", nil
	})
	if st, b := w.call("POST", base+"/orders", order); st != 409 || !strings.Contains(string(b), "overdue more than 60 days") {
		pump.SetPartyHold(nil)
		t.Fatalf("order for a held party: %d %s", st, b)
	}
	pump.SetPartyHold(nil)
	var o1, o2 struct {
		ID string
		No int
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/orders", order), &o1); err != nil || o1.No != 1 {
		t.Fatalf("order: %v %+v", err, o1)
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/orders", order), &o2); err != nil || o2.No != 2 {
		t.Fatalf("second order: %v %+v", err, o2)
	}
	w.must(204, "POST", base+"/orders/"+o2.ID+"/cancel", map[string]any{"reason": "Customer called off"})
	if st, _ := w.call("POST", base+"/orders/"+o2.ID+"/cancel", map[string]any{"reason": "Again"}); st != 409 {
		t.Fatalf("cancelled twice: %d", st)
	}

	// A trip: 300 L delivered on credit to a customer's machine at a site.
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, fb, today, 4)), "id")
	trip := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0", "openings": map[string]string{meter: "0"}}), "id")
	var v struct {
		Version  int
		Delivery bool
		Check    struct{ Problems []string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+trip, nil), &v); err != nil || !v.Delivery || !strings.Contains(strings.Join(v.Check.Problems, " "), "trip's driver") {
		t.Fatalf("trip: %v %+v", err, v)
	}
	slip := map[string]any{"slipNo": "D-1", "customerId": w.cust, "vehicle": "dg set 1", "itemId": hsd, "litres": "300"}
	body := map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": meter, "closing": "300", "operator": "Synthetic driver"}},
		"slips": []map[string]any{slip}, "allocations": []map[string]any{{"tankId": bowser, "litres": "300"}}, "countedCash": "0",
		"trip": map[string]any{"driver": "Synthetic driver", "helper": "Synthetic helper", "kmStart": "12000", "kmEnd": "12046.5"}}
	if st, b := w.call("PUT", base+"/shifts/"+trip, body); st != 422 || !strings.Contains(string(b), "site the bowser delivered to") {
		t.Fatalf("delivery without site: %d %s", st, b)
	}
	// The delivery fulfils order 1: its customer, product, site and vehicle come from the order, and the
	// charge from the branch's rate. A cancelled order cannot be delivered.
	body["slips"] = []map[string]any{{"slipNo": "D-1", "orderId": o2.ID, "litres": "300"}}
	if st, b := w.call("PUT", base+"/shifts/"+trip, body); st != 422 || !strings.Contains(string(b), "order is cancelled") {
		t.Fatalf("delivery for a cancelled order: %d %s", st, b)
	}
	// Order 1 books 500 L: a delivery of 600 L is more than it has left; 300 L is a part delivery.
	body["slips"] = []map[string]any{{"slipNo": "D-1", "orderId": o1.ID, "litres": "600"}}
	if st, b := w.call("PUT", base+"/shifts/"+trip, body); st != 422 || !strings.Contains(string(b), "500 L left to deliver") {
		t.Fatalf("delivery beyond the order: %d %s", st, b)
	}
	body["slips"] = []map[string]any{{"slipNo": "D-1", "orderId": o1.ID, "litres": "300", "latitude": "24.512345", "longitude": "84.123456", "pinnedAt": time.Now().Format(time.RFC3339),
		"machine": "DG set 1, 125 kVA", "receivedBy": "Synthetic site supervisor"}}
	if err := json.Unmarshal(w.must(200, "PUT", base+"/shifts/"+trip, body), &v); err != nil || len(v.Check.Problems) != 0 {
		t.Fatalf("trip save: %v %+v", err, v.Check.Problems)
	}
	// A second drop on the same trip found the site shut: recorded as failed, it bills nothing.
	if st, b := w.call("POST", base+"/orders/"+o1.ID+"/attempts", map[string]any{"shiftId": trip, "outcome": "returned", "reason": "Site shut"}); st != 422 || !strings.Contains(string(b), "came back") {
		t.Fatalf("returned with no litres: %d %s", st, b)
	}
	w.must(201, "POST", base+"/orders/"+o1.ID+"/attempts", map[string]any{"shiftId": trip, "outcome": "failed", "reason": "Second DG set site shut at 4 PM"})
	// Branch billing turned off holds the trip's bills: the close check says so and the close is refused.
	w.run(`UPDATE branches SET billing_enabled = false WHERE id = $1`, focd)
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+trip, nil), &v); err != nil || len(v.Check.Problems) != 1 || !strings.Contains(v.Check.Problems[0], "Billing is turned off at Fuel on call") {
		t.Fatalf("billing hold in the close check: %v %+v", err, v.Check.Problems)
	}
	if st, b := w.call("POST", base+"/shifts/"+trip+"/close", closeBody(t, w, base, trip)); st != 409 || !strings.Contains(string(b), "Billing is turned off") {
		t.Fatalf("close while billing is held: %d %s", st, b)
	}
	w.run(`UPDATE branches SET billing_enabled = true WHERE id = $1`, focd)
	w.must(200, "POST", base+"/shifts/"+trip+"/close", closeBody(t, w, base, trip))
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices i JOIN pump_credit_slips s ON s.invoice_id = i.id
		WHERE i.branch_id = '%s' AND i.customer_id = '%s' AND i.status = 'posted' AND i.total = 27354 AND i.notes = 'Vehicle DG SET 1; delivered at Synthetic brick kiln, Hariharganj road'`, fb, w.cust)); n != 1 {
		t.Fatalf("delivery invoice: %d", n)
	}
	// The charge is the invoice's second line: ₹354 with 18% GST inside it (₹300 + ₹54).
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoice_lines l JOIN pump_credit_slips s ON s.invoice_id = l.invoice_id
		WHERE l.line_no = 2 AND l.item_id = '%s' AND l.taxable = 300 AND l.cgst + l.sgst + l.igst = 54 AND l.total = 354`, charge)); n != 1 {
		t.Fatalf("delivery charge line: %d", n)
	}
	type orderRow struct {
		No                                                               int
		Status                                                           string
		DeliveredLitres, PendingLitres, CancelledLitres, RemainingLitres string
		Attempts                                                         int
		InvoiceNos                                                       []string
	}
	var orders []orderRow
	if err := json.Unmarshal(w.must(200, "GET", base+"/orders?branch="+fb, nil), &orders); err != nil || len(orders) != 2 {
		t.Fatalf("orders: %v %+v", err, orders)
	}
	for _, o := range orders {
		if (o.No == 1 && (o.Status != "part_delivered" || o.DeliveredLitres != "300" || o.RemainingLitres != "200" || o.Attempts != 1 || len(o.InvoiceNos) != 1)) ||
			(o.No == 2 && (o.Status != "cancelled" || o.CancelledLitres != "500" || o.RemainingLitres != "0")) {
			t.Fatalf("order states: %+v", orders)
		}
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices WHERE branch_id = '%s'`, fb)); n != 1 {
		t.Fatalf("invoices after a part and a failed delivery: %d", n)
	}
	// The order is amended (never below what is delivered), then the rest is closed short with a reason.
	if st, b := w.call("POST", base+"/orders/"+o1.ID+"/amend", map[string]any{"litres": "250", "reason": "Customer needs less"}); st != 422 || !strings.Contains(string(b), "already hold 300") {
		t.Fatalf("amend below delivered: %d %s", st, b)
	}
	w.must(204, "POST", base+"/orders/"+o1.ID+"/amend", map[string]any{"litres": "400", "reason": "Customer needs 100 L less"})
	if st, _ := w.call("POST", base+"/orders/"+o2.ID+"/close-short", map[string]any{"reason": "Not part delivered"}); st != 409 {
		t.Fatalf("close short a cancelled order: %d", st)
	}
	w.must(204, "POST", base+"/orders/"+o1.ID+"/close-short", map[string]any{"reason": "Second machine moved to another site"})
	if err := json.Unmarshal(w.must(200, "GET", base+"/orders?branch="+fb, nil), &orders); err != nil {
		t.Fatal(err)
	}
	for _, o := range orders {
		if o.No == 1 && (o.Status != "short_closed" || o.CancelledLitres != "100" || o.RemainingLitres != "0") {
			t.Fatalf("order closed short: %+v", orders)
		}
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM pump_order_amendments WHERE order_id = '%s' AND old_litres = 500 AND new_litres = 400`, o1.ID)); n != 1 {
		t.Fatalf("order amendment history: %d", n)
	}
	if b := onHand(focd); b != "1700" {
		t.Fatalf("delivery stock after the trip: %s", b)
	}
	// The bowser's next dip carries on from the fill less the trip.
	var dip struct{ Book, Status string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": bowser, "measuredAt": time.Now().Add(-time.Hour).Format(time.RFC3339), "measured": "0"}), &dip); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": bowser, "measuredAt": time.Now().Format(time.RFC3339Nano), "measured": "1700"}), &dip); err != nil || dip.Book != "1700.000" || dip.Status != "matched" {
		t.Fatalf("bowser dip: %v %+v", err, dip)
	}
	// The bowser's calibration chart: a dip in millimetres converts straight-line between readings.
	if st, b := w.call("POST", base+"/dips", map[string]any{"tankId": bowser, "measuredAt": time.Now().Format(time.RFC3339Nano), "dipMm": "850"}); st != 422 || !strings.Contains(string(b), "no calibration chart") {
		t.Fatalf("dip in mm without a chart: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/tanks/"+bowser+"/chart", map[string]any{"rows": []map[string]any{{"dipMm": "0", "litres": "0"}, {"dipMm": "1000", "litres": "2000"}, {"dipMm": "1500", "litres": "1900"}}}); st != 422 || !strings.Contains(string(b), "never fall") {
		t.Fatalf("falling chart: %d %s", st, b)
	}
	if st, b := w.call("PUT", base+"/tanks/"+bowser+"/chart", map[string]any{"rows": []map[string]any{{"dipMm": "0", "litres": "0"}, {"dipMm": "2100", "litres": "4200"}}}); st != 422 || !strings.Contains(string(b), "holds 4000") {
		t.Fatalf("chart above capacity: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/tanks/"+bowser+"/chart", map[string]any{"rows": []map[string]any{{"dipMm": "2000", "litres": "4000"}, {"dipMm": "0", "litres": "0"}, {"dipMm": "1000", "litres": "2000"}}})
	var chart []struct{ DipMM, Litres string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/tanks/"+bowser+"/chart", nil), &chart); err != nil || len(chart) != 3 || chart[0].DipMM != "0.0" || chart[2].Litres != "4000" {
		t.Fatalf("chart: %v %+v", err, chart)
	}
	var mmDip struct{ Measured, Book, Status string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/dips", map[string]any{"tankId": bowser, "measuredAt": time.Now().Format(time.RFC3339Nano), "dipMm": "850"}), &mmDip); err != nil ||
		mmDip.Measured != "1700.000" || mmDip.Status != "matched" {
		t.Fatalf("dip by chart: %v %+v", err, mmDip)
	}
	if st, b := w.call("POST", base+"/dips", map[string]any{"tankId": bowser, "measuredAt": time.Now().Format(time.RFC3339Nano), "dipMm": "2500"}); st != 422 || !strings.Contains(string(b), "outside this tank's calibration chart") {
		t.Fatalf("dip beyond the chart: %d %s", st, b)
	}

	// A second trip in which the bowser's meter was replaced: 50 L on the old meter (300 to 350) and
	// 100 L on the new one (0 to 100) make 150 L.
	trip2 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+trip2, nil), &v); err != nil {
		t.Fatal(err)
	}
	change := map[string]any{"oldReading": "350", "newReading": "0", "reason": ""}
	body2 := map[string]any{"version": v.Version,
		"readings":    []map[string]any{{"nozzleId": meter, "closing": "100", "operator": "Synthetic driver", "meterChange": change}},
		"slips":       []map[string]any{{"slipNo": "D-2", "customerId": w.cust, "vehicle": "truck 9", "site": "Synthetic site 2", "itemId": hsd, "litres": "150", "charge": "0"}},
		"allocations": []map[string]any{{"tankId": bowser, "litres": "150"}}, "countedCash": "0",
		"trip": map[string]any{"driver": "Synthetic driver", "kmStart": "12046.5", "kmEnd": "12000"}}
	if st, b := w.call("PUT", base+"/shifts/"+trip2, body2); st != 422 || !strings.Contains(string(b), "km not below") {
		t.Fatalf("trip km falling: %d %s", st, b)
	}
	body2["trip"] = map[string]any{"driver": "Synthetic driver", "kmStart": "12046.5", "kmEnd": "12080"}
	if st, b := w.call("PUT", base+"/shifts/"+trip2, body2); st != 422 || !strings.Contains(string(b), "Say why the meter") {
		t.Fatalf("meter change without reason: %d %s", st, b)
	}
	change["oldReading"], change["reason"] = "250", "Meter replaced by the oil company"
	if st, b := w.call("PUT", base+"/shifts/"+trip2, body2); st != 422 || !strings.Contains(string(b), "old meter's last reading") {
		t.Fatalf("old meter below the opening: %d %s", st, b)
	}
	change["oldReading"] = "350"
	// The meter change waits for someone other than who entered it.
	if err := json.Unmarshal(w.must(200, "PUT", base+"/shifts/"+trip2, body2), &v); err != nil || len(v.Check.Problems) != 1 || !strings.Contains(v.Check.Problems[0], "meter change waits for approval") {
		t.Fatalf("meter change waits: %v %+v", err, v.Check.Problems)
	}
	checker := secondPumpUser(t, w)
	if st, b := checker("POST", base+"/shifts/"+trip2+"/approve", map[string]any{"version": shiftVersion(t, w, base, trip2)}); st != 200 {
		t.Fatalf("meter change approval: %d %s", st, b)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+trip2, nil), &v); err != nil || len(v.Check.Problems) != 0 {
		t.Fatalf("trip across a meter change: %v %+v", err, v.Check.Problems)
	}
	w.must(200, "POST", base+"/shifts/"+trip2+"/close", closeBody(t, w, base, trip2))
	if b := onHand(focd); b != "1550" {
		t.Fatalf("delivery stock after the second trip: %s", b)
	}

	// A third trip: order 3 (200 L) is refused at the site, and its fuel comes back on the bowser. The
	// trip shows it brought back and not yet in a pump tank; nothing is billed.
	o3 := w.field(w.must(201, "POST", base+"/orders", order), "id")
	returnTrip := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+returnTrip, nil), &v); err != nil {
		t.Fatal(err)
	}
	attempt := w.field(w.must(201, "POST", base+"/orders/"+o3+"/attempts", map[string]any{"shiftId": returnTrip, "outcome": "returned", "litres": "200", "reason": "Customer refused the drop: site closed for audit"}), "id")
	failed := w.field(w.must(201, "POST", base+"/orders/"+o3+"/attempts", map[string]any{"shiftId": returnTrip, "outcome": "failed", "reason": "Second try, gate locked"}), "id")
	w.must(200, "PUT", base+"/shifts/"+returnTrip, map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": meter, "closing": "100", "operator": "Synthetic driver"}},
		"countedCash": "0", "trip": map[string]any{"driver": "Synthetic driver", "kmStart": "12080", "kmEnd": "12110"}})
	w.must(200, "POST", base+"/shifts/"+returnTrip+"/close", closeBody(t, w, base, returnTrip))
	type tripView struct {
		Slips, Invoices, FailedAttempts int
		Tanks                           []struct {
			Tank, Filled, Delivered, ReturnedOn, Returned, StillOn string
			Start, Remaining                                       *string
		}
	}
	var tv3 tripView
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+returnTrip+"/trip", nil), &tv3); err != nil || tv3.Invoices != 0 || tv3.FailedAttempts != 1 || len(tv3.Tanks) != 1 ||
		tv3.Tanks[0].Delivered != "0.000" || tv3.Tanks[0].ReturnedOn != "200.000" || tv3.Tanks[0].Returned != "0.000" || tv3.Tanks[0].StillOn != "200.000" ||
		tv3.Tanks[0].Start == nil || *tv3.Tanks[0].Start != "1550.000" || tv3.Tanks[0].Remaining == nil || *tv3.Tanks[0].Remaining != "1550.000" {
		t.Fatalf("trip 3 before the return: %v %+v", err, tv3)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM sales_invoices WHERE branch_id = '%s'`, fb)); n != 2 {
		t.Fatalf("a returned or failed delivery made an invoice: %d", n)
	}
	// The driver drains the 200 L into the pump's tank R1: an ordinary stock transfer from the delivery
	// branch, received into R1 as a tank receipt, linked once to the returned delivery.
	r1 := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "R1", "name": "HSD tank", "itemId": hsd, "capacity": "20000"}), "id")
	back := w.field(w.must(201, "POST", w.base+"/inventory/transfers", map[string]any{"branchId": fb, "toBranchId": br, "date": today,
		"lines": []map[string]any{{"itemId": hsd, "quantity": "200", "rate": "85"}}}), "id")
	approve(w.base + "/inventory/transfers/" + back)
	if err := json.Unmarshal(w.must(200, "GET", w.base+"/inventory/transfers/"+back, nil), &tv); err != nil {
		t.Fatal(err)
	}
	w.must(200, "POST", w.base+"/inventory/transfers/"+back+"/receive", map[string]any{"date": today, "version": tv["version"]})
	var backRec struct{ ID, Status, Received string }
	if err := json.Unmarshal(w.must(201, "POST", base+"/receipts", map[string]any{"tankId": r1, "transferId": back, "lineNo": 1, "vehicle": "jh03b4000", "receivedAt": time.Now().Format(time.RFC3339Nano),
		"dipBefore": "0", "dipAfter": "200", "densityChallan": "830", "densityMeasured": "830.2"}), &backRec); err != nil || backRec.Received != "200.000" {
		t.Fatalf("return receipt into R1: %v %+v", err, backRec)
	}
	if st, b := w.call("POST", base+"/attempts/"+failed+"/return", map[string]any{"receiptId": backRec.ID, "litres": "200"}); st != 409 || !strings.Contains(string(b), "brought fuel back") {
		t.Fatalf("failed delivery linked: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/attempts/"+attempt+"/return", map[string]any{"receiptId": backRec.ID, "litres": "250"}); st != 422 || !strings.Contains(string(b), "brought back 200.000 L") {
		t.Fatalf("more returned than brought back: %d %s", st, b)
	}
	w.must(201, "POST", base+"/attempts/"+attempt+"/return", map[string]any{"receiptId": backRec.ID, "litres": "200"})
	if st, b := w.call("POST", base+"/attempts/"+attempt+"/return", map[string]any{"receiptId": backRec.ID, "litres": "200"}); st != 409 || !strings.Contains(string(b), "already linked") {
		t.Fatalf("linked twice: %d %s", st, b)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+returnTrip+"/trip", nil), &tv3); err != nil || tv3.Tanks[0].Returned != "200.000" || tv3.Tanks[0].StillOn != "0.000" {
		t.Fatalf("trip 3 after the return: %v %+v", err, tv3)
	}
	// The bowser's book loses the 200 L the transfer took; the pump's stock holds them once.
	var fsc []struct {
		Lines []struct {
			Tank string
			Book *string
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/stock-check?branch="+fb, nil), &fsc); err != nil || len(fsc) != 1 || fsc[0].Lines[0].Book == nil || *fsc[0].Lines[0].Book != "1350.000" {
		t.Fatalf("bowser book after the return: %v %+v", err, fsc)
	}
	if b := onHand(focd); b != "1350" {
		t.Fatalf("delivery stock after the return: %s", b)
	}
	var trips []struct {
		Shift      int
		Km         *string
		Deliveries int
		Litres     string
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/trips?branch="+fb+"&from="+today+"&to="+today, nil), &trips); err != nil || len(trips) != 3 ||
		*trips[0].Km != "46.5" || trips[0].Litres != "300" || trips[1].Deliveries != 1 {
		t.Fatalf("trips: %v %+v", err, trips)
	}
	// The daily density register: 838.4 at 15 °C is more than 3 kg/m³ off the 830.0 of the last fill.
	dens := map[string]any{"tankId": bowser, "day": today, "observed": "828.0", "temperature": "30.0", "at15": "838.4"}
	var dv struct {
		Challan *string
		Off     bool
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/densities", dens), &dv); err != nil || dv.Challan == nil || *dv.Challan != "830.0" || !dv.Off {
		t.Fatalf("density: %v %+v", err, dv)
	}
	if st, b := w.call("POST", base+"/densities", dens); st != 422 || !strings.Contains(string(b), "already recorded") {
		t.Fatalf("density twice: %d %s", st, b)
	}
	var dl []struct {
		At15 string
		Off  bool
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/densities?branch="+fb+"&from="+today+"&to="+today, nil), &dl); err != nil || len(dl) != 1 || dl[0].At15 != "838.4" || !dl[0].Off {
		t.Fatalf("density list: %v %+v", err, dl)
	}
	var route struct {
		Stops    []struct{ SlipNo, Latitude string }
		Unpinned int
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/report/route?shift="+trip, nil), &route); err != nil || len(route.Stops) != 1 || route.Stops[0].Latitude != "24.512345" || route.Unpinned != 0 {
		t.Fatalf("route: %v %+v", err, route)
	}
	var trip3 struct {
		Readings []struct{ Opening string }
	}
	t3 := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"supervisorId": pumpSup(t, w), "openingCash": "0"}), "id")
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+t3, nil), &trip3); err != nil || len(trip3.Readings) != 1 || trip3.Readings[0].Opening != "100" {
		t.Fatalf("next trip opens on the new meter: %v %+v", err, trip3)
	}
	// The bowser meter fails its 5-litre measure check: the trip cannot sell through it until a check passes.
	var mc struct {
		Passed bool
		OffMl  int
	}
	if err := json.Unmarshal(w.must(201, "POST", base+"/measure-checks", map[string]any{"nozzleId": meter, "measuredMl": 4950}), &mc); err != nil || mc.Passed || mc.OffMl != -50 {
		t.Fatalf("failed measure check: %v %+v", err, mc)
	}
	var v3 struct {
		Version int
		Check   struct{ Problems []string }
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+t3, nil), &v3); err != nil {
		t.Fatal(err)
	}
	b3 := map[string]any{"version": v3.Version, "readings": []map[string]any{{"nozzleId": meter, "closing": "110", "operator": "Synthetic driver"}}}
	if err := json.Unmarshal(w.must(200, "PUT", base+"/shifts/"+t3, b3), &v3); err != nil || !strings.Contains(strings.Join(v3.Check.Problems, " "), "failed its 5-litre measure check") {
		t.Fatalf("failed check in the close check: %v %+v", err, v3.Check.Problems)
	}
	w.must(201, "POST", base+"/measure-checks", map[string]any{"nozzleId": meter, "measuredMl": 5010})
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+t3, nil), &v3); err != nil || strings.Contains(strings.Join(v3.Check.Problems, " "), "5-litre") {
		t.Fatalf("passed check clears it: %v %+v", err, v3.Check.Problems)
	}
	// The bowser meter's stamping ran out yesterday: it sells again only once the stamping is renewed.
	stamp := w.field(w.must(201, "POST", base+"/compliance", map[string]any{"branchId": fb, "kind": "stamping", "nozzleId": meter, "reference": "LM-B1",
		"validUntil": time.Now().AddDate(0, 0, -1).Format("2006-01-02")}), "id")
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+t3, nil), &v3); err != nil || !strings.Contains(strings.Join(v3.Check.Problems, " "), "stamping ran out") {
		t.Fatalf("overdue stamping in the close check: %v %+v", err, v3.Check.Problems)
	}
	w.must(200, "PUT", base+"/compliance/"+stamp, map[string]any{"branchId": fb, "kind": "stamping", "nozzleId": meter, "reference": "LM-B2",
		"validUntil": time.Now().AddDate(1, 0, 0).Format("2006-01-02")})
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+t3, nil), &v3); err != nil || strings.Contains(strings.Join(v3.Check.Problems, " "), "stamping") {
		t.Fatalf("renewed stamping clears it: %v %+v", err, v3.Check.Problems)
	}
	// A customer's vehicle list: an order or slip names one of its vehicles once the list is kept.
	w.must(204, "PUT", base+"/customer-vehicles", map[string]any{"customerId": w.cust, "vehicles": []string{"truck 9", "TRUCK9", "jh 03 c 1111"}})
	var vehicles []string
	if err := json.Unmarshal(w.must(200, "GET", base+"/customer-vehicles?customer="+w.cust, nil), &vehicles); err != nil || len(vehicles) != 2 || vehicles[0] != "JH03C1111" {
		t.Fatalf("vehicle list: %v %+v", err, vehicles)
	}
	order["vehicle"] = "x 1"
	if st, b := w.call("POST", base+"/orders", order); st != 422 || !strings.Contains(string(b), "not on this customer's vehicle list") {
		t.Fatalf("order for an unlisted vehicle: %d %s", st, b)
	}
	order["vehicle"] = "Truck 9"
	w.must(201, "POST", base+"/orders", order)
	b3["slips"] = []map[string]any{{"slipNo": "D-9", "customerId": w.cust, "vehicle": "x1", "site": "S", "itemId": hsd, "litres": "10"}}
	b3["version"] = v3.Version
	if st, b := w.call("PUT", base+"/shifts/"+t3, b3); st != 422 || !strings.Contains(string(b), "not on this customer's vehicle list") {
		t.Fatalf("slip for an unlisted vehicle: %d %s", st, b)
	}
	w.must(204, "PUT", base+"/customer-vehicles", map[string]any{"customerId": w.cust, "vehicles": []string{}})
	var checks []struct{ Passed bool }
	if err := json.Unmarshal(w.must(200, "GET", base+"/measure-checks?branch="+fb+"&from="+today+"&to="+today, nil), &checks); err != nil || len(checks) != 2 || !checks[0].Passed {
		t.Fatalf("measure checks: %v %+v", err, checks)
	}
}

// TestPumpModuleSwitch is the Petroleum plug-in proof on synthetic data: the Fuel station module
// switches off from the company's module settings, its screens and routes go, and switching it on
// again shows every pump record as before. While a day is open it refuses to switch off.
func TestPumpModuleSwitch(t *testing.T) {
	w := newBillingWorld(t, "pump")
	base := w.base + "/pump"
	br := w.br.String()
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	modules := func(on bool) (int, []byte) {
		return w.call("PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": on}})
	}
	// The day opens only under a valid explosives (PESO) licence.
	yesterday := time.Now().In(time.FixedZone("IST", 5*3600+1800)).AddDate(0, 0, -1).Format("2006-01-02")
	lic := w.field(w.must(201, "POST", base+"/compliance", map[string]any{"branchId": br, "kind": "explosives_licence", "reference": "PESO/P/9", "validUntil": yesterday}), "id")
	if st, b := w.call("POST", base+"/days", map[string]any{"branchId": br, "day": today}); st != 409 || !strings.Contains(string(b), "PESO) licence ran out") {
		t.Fatalf("day under an expired licence: %d %s", st, b)
	}
	w.must(200, "PUT", base+"/compliance/"+lic, map[string]any{"branchId": br, "kind": "explosives_licence", "reference": "PESO/P/9", "validUntil": today})
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 1)), "id")
	// The complaint register: a complaint is closed with the action taken.
	comp := w.field(w.must(201, "POST", base+"/complaints", map[string]any{"branchId": br, "kind": "quantity", "customer": "Synthetic walk-in", "details": "Felt short by half a litre"}), "id")
	if st, b := w.call("POST", base+"/complaints/"+comp+"/close", map[string]any{"action": " "}); st != 422 || !strings.Contains(string(b), "action taken") {
		t.Fatalf("close without action: %d %s", st, b)
	}
	w.must(204, "POST", base+"/complaints/"+comp+"/close", map[string]any{"action": "5-litre measure check done in front of the customer; it passed"})
	var comps []struct{ Status, Action string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/complaints?branch="+br, nil), &comps); err != nil || len(comps) != 1 || comps[0].Status != "closed" {
		t.Fatalf("complaints: %v %+v", err, comps)
	}
	// Days run in order: yesterday cannot be opened behind today.
	if st, b := w.call("POST", base+"/days", map[string]any{"branchId": br, "day": yesterday}); st != 422 || !strings.Contains(string(b), "Days run in order") {
		t.Fatalf("day behind the latest: %d %s", st, b)
	}
	if st, b := modules(false); st != 409 || !strings.Contains(string(b), "1 open day(s)") {
		t.Fatalf("off with an open day: %d %s", st, b)
	}
	// The day closes (its full close is TestFixedPumpShift's); then the module may go.
	w.run(`UPDATE pump_days SET status = 'closed' WHERE id = $1`, day)
	if st, b := modules(false); st != 204 {
		t.Fatalf("off: %d %s", st, b)
	}
	if st, _ := w.call("GET", base+"/compliance?branch="+br, nil); st != 403 && st != 404 {
		t.Fatalf("pump route with the module off: %d", st)
	}
	if st, b := modules(true); st != 204 {
		t.Fatalf("on: %d %s", st, b)
	}
	var reg []struct{ Reference string }
	if err := json.Unmarshal(w.must(200, "GET", base+"/compliance?branch="+br, nil), &reg); err != nil || len(reg) != 1 || reg[0].Reference != "PESO/P/9" {
		t.Fatalf("records after switching on again: %v %+v", err, reg)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE company_id = '%s' AND action = 'settings.modules_saved'`, w.co)); n < 2 {
		t.Fatalf("module switch audit: %d", n)
	}
}

// parseMoney reads a rupee amount the API gives ("1234.50") as paise.
func parseMoney(s string) int64 {
	neg := strings.HasPrefix(s, "-")
	var r, p int64
	fmt.Sscanf(strings.TrimPrefix(s, "-"), "%d.%d", &r, &p)
	if neg {
		return -(r*100 + p)
	}
	return r*100 + p
}

func yesterdayOf(day string) string {
	d, _ := time.Parse("2006-01-02", day)
	return d.AddDate(0, 0, -1).Format("2006-01-02")
}
