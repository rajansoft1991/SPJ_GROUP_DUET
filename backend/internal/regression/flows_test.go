package regression

// Orders, notes, receipts, documents out, imports, transfers and finance: PRs #3, #16, #17, #18, #19.

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func monthOf(day string) string { return day[:7] }

// importCommit saves a CSV import. The older API still accepts a commit with no key; the
// candidate requires one. A key is sent to both, because the older API ignores a key it does
// not need and the candidate refuses a commit that has none.
func importCommit(t *testing.T, a *client, path, csv string) {
	t.Helper()
	st, raw := a.callKey("POST", path, uuid.NewString(), map[string]any{"csv": csv, "commit": true})
	if st != http.StatusOK {
		t.Fatalf("import commit %s: %d %s", path, st, clip(raw))
	}
}

// #3: quotation -> sales order -> invoice; purchase order -> goods receipt -> bill; credit and debit
// notes reduce the reports as notes; the dashboard loads.
func TestPR03_OrdersReceiptsNotesAndDashboard(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	pun := br("SPJT", "PUN")
	item := mkItem(t, a, "SPJT", unique("R3"), "7306", "NOS", "1000", "600", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	sup := mkSupplier(t, a, "SPJT", "27")
	orderBody := func(party string, rate string) map[string]any {
		return map[string]any{"branchId": pun, "partyId": party, "orderDate": today(), "untilDate": today(),
			"lines": lines(line{item, "7306", "NOS", "4", rate, "18"})}
	}
	// Sales side.
	q := a.call("POST", pre+"/sales/quotations", orderBody(cust, "1000"), http.StatusCreated).P("id").S()
	approve(t, a, pre+"/sales/quotations/"+q)
	so := a.call("POST", pre+"/sales/quotations/"+q+"/convert", map[string]any{}, http.StatusCreated)
	if so.P("type").S() != "sales_order" {
		t.Fatalf("a quotation became %q, want a sales order", so.P("type").S())
	}
	approve(t, a, pre+"/sales/orders/"+so.P("id").S())
	inv := a.call("POST", pre+"/sales/orders/"+so.P("id").S()+"/convert", map[string]any{}, http.StatusCreated)
	if inv.P("type").S() != "sales_invoice" {
		t.Fatalf("a sales order became %q, want a sales invoice", inv.P("type").S())
	}
	// A lost reply retries the same convert. The older API still refuses a second convert;
	// the candidate returns the invoice the first convert made.
	if baselineAPI() {
		if st, code := a.status("POST", pre+"/sales/orders/"+so.P("id").S()+"/convert", map[string]any{}); st != http.StatusConflict {
			t.Errorf("second conversion: %d %s, want 409", st, code)
		}
	} else {
		again := a.call("POST", pre+"/sales/orders/"+so.P("id").S()+"/convert", map[string]any{}, http.StatusOK)
		if again.P("id").S() != inv.P("id").S() {
			t.Errorf("second conversion made %s, want the first invoice %s", again.P("id").S(), inv.P("id").S())
		}
	}
	invPath := pre + "/sales/invoices/" + inv.P("id").S()
	approve(t, a, invPath)
	period := "?from=" + today() + "&to=" + today()
	s0 := a.get(pre + "/reports/sales" + period).P("report")
	cn := a.call("POST", pre+"/sales/credit-notes", map[string]any{"docId": inv.P("id").S(), "noteDate": today(),
		"reason": "return", "notes": "Damaged in transit", "lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "1000"}}}, http.StatusCreated)
	approve(t, a, pre+"/sales/credit-notes/"+cn.P("id").S())
	s1 := a.get(pre + "/reports/sales" + period).P("report")
	eqMoney(t, "credit notes counted as notes", s1.P("notes").F()-s0.P("notes").F(), 1)
	eqMoney(t, "credit note total", s1.P("notesTotal").F()-s0.P("notesTotal").F(), 1180)
	eqMoney(t, "invoices unchanged by a note", s1.P("documents").F()-s0.P("documents").F(), 0)

	// Purchase side.
	po := a.call("POST", pre+"/purchase/orders", orderBody(sup, "600"), http.StatusCreated).P("id").S()
	approve(t, a, pre+"/purchase/orders/"+po)
	before := stockOf(t, a, "SPJT", item).P("total").F()
	gr := a.call("POST", pre+"/purchase/receipts", map[string]any{"orderId": po, "receiptDate": today(), "challanNo": "CH-1",
		"lines": []map[string]any{{"orderLineNo": 1, "quantity": "4"}}}, http.StatusCreated).P("id").S()
	approve(t, a, pre+"/purchase/receipts/"+gr)
	eqMoney(t, "stock after the goods receipt", stockOf(t, a, "SPJT", item).P("total").F()-before, 4)
	received := stockOf(t, a, "SPJT", item)
	eqMoney(t, "stock value matches quantity times average cost", received.P("value").F(), received.P("total").F()*received.P("averageCost").F())
	bill := a.call("POST", pre+"/purchase/receipts/"+gr+"/bill", map[string]any{"supplierInvoiceNo": unique("GR"), "supplierInvoiceDate": today()}, http.StatusCreated)
	billPath := pre + "/purchase/bills/" + bill.P("id").S()
	approve(t, a, billPath)
	// The bill made from a receipt does not add the stock a second time.
	eqMoney(t, "stock after the bill", stockOf(t, a, "SPJT", item).P("total").F()-before, 4)
	dn := a.call("POST", pre+"/purchase/debit-notes", map[string]any{"docId": bill.P("id").S(), "noteDate": today(),
		"reason": "price", "notes": "Rate difference", "lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "600"}}}, http.StatusCreated)
	approve(t, a, pre+"/purchase/debit-notes/"+dn.P("id").S())

	d := a.get(pre + "/dashboard")
	if !d.P("sales").Exists() || !d.P("receivables").Exists() || !d.P("payables").Exists() {
		t.Errorf("dashboard lacks sales, receivables or payables: %s", clip([]byte(d.S())))
	}
}

// #16: invoice PDF and email (to a fake mail server), and invoice CSV import.
func TestPR16_InvoicePDFEmailAndImport(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	ho := br("SPJT", "HO")
	item := mkItem(t, a, "SPJT", unique("R16"), "7306", "NOS", "500", "300", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	path := pre + "/sales/invoices/" + mkInvoice(t, a, "SPJT", ho, cust, line{item, "7306", "NOS", "1", "500", "18"})
	approve(t, a, path)
	st, body, ctype := a.raw("GET", path+"/pdf", nil)
	if st != http.StatusOK || !strings.HasPrefix(ctype, "application/pdf") || !strings.HasPrefix(string(body), "%PDF") {
		t.Fatalf("invoice PDF: %d %s %q", st, ctype, clip(body))
	}
	to := strings.ToLower(unique("buyer")) + "@example.com"
	ok(t, a, "POST", path+"/email", map[string]string{"to": to, "subject": "Your invoice", "message": "Please find the invoice attached."})
	msgs := env.smtp.to(to)
	if len(msgs) != 1 {
		t.Fatalf("mail to %s: %d messages, want 1", to, len(msgs))
	}
	if !strings.Contains(msgs[0].Data, "application/pdf") {
		t.Error("the invoice email has no PDF attachment")
	}
	// CSV import: a preview changes nothing; the commit makes the invoices as drafts.
	items := a.get(pre + "/inventory/items").P("items")
	code := items.Find("id", item).P("code").S()
	custCode := a.get(pre+"/sales/customers").P("items").Find("id", cust).P("code").S()
	csv := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1," + demoCode("SPJT", "HO") + "," + custCode + ",," + today() + ",,,REGR,," + code + ",,,2,,,,\n"
	before := a.get(pre + "/sales/invoices").P("counts.draft").F()
	a.call("POST", pre+"/sales/invoices/import", map[string]any{"csv": csv, "commit": false}, http.StatusOK)
	if n := a.get(pre + "/sales/invoices").P("counts.draft").F(); n != before {
		t.Fatalf("an import preview made %v invoices", n-before)
	}
	importCommit(t, a, pre+"/sales/invoices/import", csv)
	eqMoney(t, "draft invoices after the import", a.get(pre+"/sales/invoices").P("counts.draft").F()-before, 1)
}

// #17: CSV import of customers, suppliers and bills.
func TestPR17_ImportCustomersSuppliersBills(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	cc, sc := unique("IC"), unique("IS")
	head := "Code,Name,GSTIN,State,Address line 1,Address line 2,City,PIN,Email,Phone,Credit days\n"
	importCommit(t, a, pre+"/sales/customers/import", head+cc+",Imported customer,,Jharkhand,Main Road,,Ranchi,834001,,,15\n")
	if !a.get(pre+"/sales/customers").P("items").Find("code", cc).Exists() {
		t.Error("the imported customer is missing")
	}
	g := gstin("20")
	importCommit(t, a, pre+"/purchase/suppliers/import", head+sc+",Imported supplier,"+g+",,Main Road,,Ranchi,834001,,,15\n")
	if !a.get(pre+"/purchase/suppliers").P("items").Find("code", sc).Exists() {
		t.Fatal("the imported supplier is missing")
	}
	item := mkItem(t, a, "SPJT", unique("R17"), "7306", "NOS", "500", "300", "18")
	code := a.get(pre+"/inventory/items").P("items").Find("id", item).P("code").S()
	bills := "Bill key,Branch code,Supplier code,Supplier GSTIN,Supplier invoice no,Supplier invoice date,Bill date,Due date,Place of supply,Reverse charge,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"B1," + demoCode("SPJT", "HO") + "," + sc + ",," + unique("SI") + "," + today() + ",,,,N,,," + code + ",,,3,,300,,18\n"
	before := a.get(pre + "/purchase/bills").P("counts.draft").F()
	importCommit(t, a, pre+"/purchase/bills/import", bills)
	eqMoney(t, "draft bills after the import", a.get(pre+"/purchase/bills").P("counts.draft").F()-before, 1)
}

// #18: stock transfers go through goods in transit and are received; item import; a transfer to a
// branch in another state charges IGST.
func TestPR18_TransfersInTransitItemImportIGST(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	bhw, pun := br("SPJT", "BHW"), br("SPJT", "PUN")
	item := mkItem(t, a, "SPJT", unique("R18"), "7306", "NOS", "500", "300", "18")
	sup := mkSupplier(t, a, "SPJT", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", bhw, sup, line{item, "7306", "NOS", "10", "300", "18"}))
	tr := a.call("POST", pre+"/inventory/transfers", map[string]any{"branchId": bhw, "toBranchId": pun, "date": today(),
		"lines": []map[string]any{{"itemId": item, "quantity": "4"}}}, http.StatusCreated).P("id").S()
	trPath := pre + "/inventory/transfers/" + tr
	approve(t, a, trPath)
	s := stockOf(t, a, "SPJT", item)
	eqMoney(t, "Bhiwandi after dispatch", s.P("byBranch."+bhw).F(), 6)
	eqMoney(t, "Pune before receipt", s.P("byBranch."+pun).F(), 0)
	v := a.get(trPath).P("version").S()
	ok(t, a, "POST", trPath+"/receive", map[string]any{"version": atoi(v), "date": today()})
	s = stockOf(t, a, "SPJT", item)
	eqMoney(t, "Pune after receipt", s.P("byBranch."+pun).F(), 4)
	eqMoney(t, "stock value after the transfer is received", s.P("value").F(), 3000)

	// Item import.
	ic := unique("II")
	importCommit(t, a, pre+"/inventory/items/import", "Code,Name,Kind,HSN/SAC,Unit,Sale price,Purchase price,GST %,Reorder level\n"+
		ic+",Imported pipe,Goods,7306,NOS,450,380,18,20\n")
	if !a.get(pre+"/inventory/items").P("items").Find("code", ic).Exists() {
		t.Error("the imported item is missing")
	}

	// Two new branches with GSTINs, in Maharashtra and Bihar: a transfer between them is an
	// inter-state supply with IGST.
	mkBranch := func(state, stateCode, city string) string {
		code := code4("B")
		return a.call("POST", pre+"/admin/branches", map[string]any{"code": code, "name": "Regression " + city + " " + code, "kind": "branch",
			"address": map[string]string{"line1": "1 Test Road", "city": city, "state": state, "postalCode": "800001"}, "gstin": gstin(stateCode)}, http.StatusCreated).P("id").S()
	}
	mh, bh := mkBranch("Maharashtra", "27", "Nagpur"), mkBranch("Bihar", "10", "Patna")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", mh, sup, line{item, "7306", "NOS", "2", "300", "18"}))
	tr2 := a.call("POST", pre+"/inventory/transfers", map[string]any{"branchId": mh, "toBranchId": bh, "date": today(),
		"lines": []map[string]any{{"itemId": item, "quantity": "1", "rate": "300"}}}, http.StatusCreated).P("id").S()
	approve(t, a, pre+"/inventory/transfers/"+tr2)
	doc := a.get(pre + "/inventory/transfers/" + tr2)
	if igst := doc.P("igst").F(); igst <= 0 {
		t.Errorf("an inter-state transfer shows no IGST: %s", clip([]byte(doc.S())))
	}
}

// #19: journals and journal import, receipts with allocation, bank statement import, TDS report,
// GSTR-1 JSON and the GST credit carried forward.
func TestPR19_FinanceJournalsBankTDSAndGST(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	ho := br("SPJT", "HO")
	accts := a.get(pre + "/finance/accounts").P("accounts")
	acct := func(code string) string {
		id := accts.Find("code", code).P("id").S()
		if id == "" {
			t.Fatalf("no account %s", code)
		}
		return id
	}
	j := a.call("POST", pre+"/finance/journals", map[string]any{"branchId": ho, "date": today(), "narration": "Regression rent",
		"lines": []map[string]any{{"accountId": acct("5200"), "debit": "2500"}, {"accountId": acct("2300"), "credit": "2500"}}}, http.StatusCreated)
	approve(t, a, pre+"/finance/journals/"+j.P("id").S())
	// An unbalanced journal is refused.
	if st, _ := a.status("POST", pre+"/finance/journals", map[string]any{"branchId": ho, "date": today(), "narration": "Unbalanced",
		"lines": []map[string]any{{"accountId": acct("5200"), "debit": "100"}, {"accountId": acct("2300"), "credit": "90"}}}); st != http.StatusUnprocessableEntity {
		t.Errorf("unbalanced journal: %d, want 422", st)
	}
	d := strings.Split(today(), "-")
	dmy := d[2] + "-" + d[1] + "-" + d[0]
	importCommit(t, a, pre+"/finance/journals/import", "Voucher,Date,Branch,Voucher type,Narration,Reference,Account,Party,Debit,Credit,Line note\n"+
		"1,"+dmy+","+demoCode("SPJT", "HO")+",JV,Imported rent,REGR,5200,,100.00,,\n1,,,,,,2300,,,100.00,\n")

	// A receipt from a customer settles an invoice.
	item := mkItem(t, a, "SPJT", unique("R19"), "7306", "NOS", "1000", "600", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	inv := mkInvoice(t, a, "SPJT", ho, cust, line{item, "7306", "NOS", "1", "1000", "18"})
	approve(t, a, pre+"/sales/invoices/"+inv)
	pay := a.call("POST", pre+"/finance/payments", map[string]any{"kind": "receipt", "branchId": ho, "partyId": cust, "accountId": acct("1110"),
		"date": today(), "amount": "1180", "mode": "transfer", "reference": "UTR-REGR",
		"allocations": []map[string]any{{"docId": inv, "amount": "1180"}}}, http.StatusCreated)
	approve(t, a, pre+"/finance/payments/"+pay.P("id").S())
	if bal := a.get(pre + "/sales/invoices/" + inv).P("balance").S(); bal != "" && bal != "0.00" {
		t.Errorf("invoice balance after full receipt: %s", bal)
	}

	// Bank statement import and the TDS report.
	bank := a.call("POST", pre+"/finance/bank/statement/import", map[string]any{"accountId": acct("1110"),
		"csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + ",NEFT CR REGRESSION,UTR-REGR,,1180.00\n"}, http.StatusOK)
	if bank.P("ok").S() != "true" || bank.P("rows").Arr()[0].P("deposit").S() != "1180.00" {
		t.Errorf("bank statement import: %s", clip([]byte(bank.S())))
	}
	tds := a.get(pre + "/finance/tds")
	if !tds.P("rows").Exists() {
		t.Errorf("TDS report has no rows field: %s", clip([]byte(tds.S())))
	}

	// GSTR-1 for this month as JSON. An older API (an F07 baseline run) has one return per state and
	// no attribution hold, and records that behaviour; every other run meets DUET-FIX 07.
	if baselineAPI() {
		st, body, ctype := a.raw("GET", pre+"/reports/gst/export?return=gstr1&format=json&month="+monthOf(today()), nil)
		if st != http.StatusOK || !strings.Contains(ctype, "json") || !strings.Contains(string(body), "b2b") {
			t.Errorf("GSTR-1 JSON (baseline): %d %s %s", st, ctype, clip(body))
		}
		ok(t, a, "PUT", pre+"/reports/gst/opening-credit", map[string]string{"state": "27", "month": monthOf(today()), "igst": "100.00", "cgst": "50.00", "sgst": "50.00"})
		return
	}
	// The candidate: a registration every document of which carries its GSTIN, a new Gujarat
	// branch with its own GSTIN and one B2B invoice. Gujarat is used by no other test.
	month := monthOf(today())
	branch := func(city, state, pin, gst string) string {
		code := code4("G")
		body := map[string]any{"code": code, "name": "Regression " + city + " " + code, "kind": "branch",
			"address": map[string]string{"line1": "1 Test Road", "city": city, "state": state, "postalCode": pin}}
		if gst != "" {
			body["gstin"] = gst
		}
		return a.call("POST", pre+"/admin/branches", body, http.StatusCreated).P("id").S()
	}
	sell := func(br, state string) {
		inv := mkInvoice(t, a, "SPJT", br, mkCustomer(t, a, "SPJT", state), line{item, "7306", "NOS", "1", "1000", "18"})
		approve(t, a, pre+"/sales/invoices/"+inv)
	}
	g1 := gstin("24")
	sell(branch("Surat", "Gujarat", "395003", g1), "24")
	st, body, ctype := a.raw("GET", pre+"/reports/gst/export?return=gstr1&format=json&gstin="+g1+"&month="+month, nil)
	if st != http.StatusOK || !strings.Contains(ctype, "json") || !strings.Contains(string(body), "b2b") || !strings.Contains(string(body), g1) {
		t.Errorf("GSTR-1 JSON: %d %s %s", st, ctype, clip(body))
	}
	// Missing attribution: a second Gujarat GSTIN and a Gujarat branch with none, whose invoice
	// could be either's. The final file of each Gujarat registration waits.
	branch("Vadodara", "Gujarat", "390001", gstin("24"))
	sell(branch("Rajkot", "Gujarat", "360001", ""), "24")
	if st, body, _ := a.raw("GET", pre+"/reports/gst/export?return=gstr1&format=json&gstin="+g1+"&month="+month, nil); st != http.StatusConflict ||
		!strings.Contains(string(body), "attribution_exceptions") {
		t.Errorf("GSTR-1 JSON with an invoice of no known registration: %d %s", st, clip(body))
	}
	// A state with a branch and no GSTIN at all has no file to make.
	sell(branch("Kochi", "Kerala", "682001", ""), "32")
	if st, body, _ := a.raw("GET", pre+"/reports/gst/export?return=gstr1&format=json&state=32&month="+month, nil); st != http.StatusConflict ||
		!strings.Contains(string(body), "no_gstin") {
		t.Errorf("GSTR-1 JSON for a state with no GSTIN: %d %s", st, clip(body))
	}
	ok(t, a, "PUT", pre+"/reports/gst/opening-credit", map[string]string{"state": "27", "month": monthOf(today()), "igst": "100.00", "cgst": "50.00", "sgst": "50.00"})
}
