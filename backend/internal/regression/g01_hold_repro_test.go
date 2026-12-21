package regression

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestG01_HoldCorrections checks the PR #48 hold corrections on the API under test.
// Finding 4, a commit with no import key, stays open until the owner decides the contract.
func TestG01_HoldCorrections(t *testing.T) {
	need(t)
	if baselineAPI() {
		t.Log("baseline API: hold corrections are asserted only on the candidate")
		return
	}
	a := login(t, "admin@spj.local")

	pre := co("SPJR")
	branch := br("SPJR", "AND")
	item := mkItem(t, a, "SPJR", unique("HF"), "8516", "NOS", "1.49", "1.00", "0")
	sup := mkSupplier(t, a, "SPJR", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", branch, sup, line{item, "8516", "NOS", "5", "1.00", "0"}))
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": branch, "openingCash": "500"}, http.StatusCreated).P("id").S()
	closePOS(t, a, pre, ses)
	saleID := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "1.001", "price": "1.49"}},
		"cash":  "1.00", "tendered": "1.00",
	}, http.StatusCreated).P("id").S()

	postReturn := func(qty, cash string) (int, []byte) {
		return a.do("POST", pre+"/pos/sales/"+saleID+"/returns", map[string]any{
			"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Fractional return",
			"lines": []map[string]any{{"saleLineNo": 1, "qty": qty}}, "cash": cash,
		})
	}
	var refunds []string
	for i := 1; i <= 10; i++ {
		st, raw := postReturn("0.100", "0.00")
		if st == http.StatusUnprocessableEntity {
			// A wrong amount is refused and nothing is saved. The message names the refund due.
			var n int
			if err := dbPool(t).QueryRow(context.Background(), `SELECT count(*) FROM pos_returns WHERE sale_id=$1`, saleID).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != i-1 {
				t.Fatalf("wrong cash on return %d saved a row: %d", i, n)
			}
			msg := string(raw)
			cash := "1.00"
			if strings.Contains(msg, "₹0.00") {
				cash = "0.00"
			}
			st, raw = postReturn("0.100", cash)
		}
		if st != http.StatusCreated {
			t.Fatalf("return %d: %d %s", i, st, clip(raw))
		}
		refunds = append(refunds, decode(t, raw).P("total").S())
	}
	st, raw := postReturn("0.001", "0.00")
	if st != http.StatusCreated {
		t.Fatalf("final residual: %d %s", st, clip(raw))
	}
	var sum, lineAmt string
	if err := dbPool(t).QueryRow(context.Background(), `SELECT COALESCE(sum(total),0)::text FROM pos_returns WHERE sale_id=$1 AND status='posted'`, saleID).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	if err := dbPool(t).QueryRow(context.Background(), `SELECT COALESCE(sum(rl.total),0)::text FROM pos_return_lines rl JOIN pos_returns r ON r.id=rl.return_id WHERE r.sale_id=$1`, saleID).Scan(&lineAmt); err != nil {
		t.Fatal(err)
	}
	if sum != "1.00" {
		t.Errorf("posted refunds %s, want 1.00; parts %v", sum, refunds)
	}
	if lineAmt != "1.49" {
		t.Errorf("returned line amounts %s, want the sale line 1.49", lineAmt)
	}

	sp := co("SPJT")
	pun, bhw := br("SPJT", "PUN"), br("SPJT", "BHW")
	itemT := mkItem(t, a, "SPJT", unique("HB"), "7306", "NOS", "100", "60", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	mkInvoice(t, a, "SPJT", pun, cust, line{itemT, "7306", "NOS", "1", "100", "18"})
	mkInvoice(t, a, "SPJT", bhw, cust, line{itemT, "7306", "NOS", "1", "100", "18"})
	// Export checks use another company admin. Twenty downloads in ten minutes pause that user,
	// and the shared administrator still has to download payroll files later in the suite.
	ex := login(t, "priya@spj.local")
	for _, path := range []string{
		sp + "/sales/invoices/export?branch=not-a-uuid",
		sp + "/sales/invoices?branch=not-a-uuid",
		sp + "/sales/invoices/export?branch=" + pun + "&branch=" + bhw,
		sp + "/reports/sales?branch=not-a-uuid",
	} {
		st, body, _ := ex.raw("GET", path, nil)
		if st != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s, want 422", path, st, clip(body))
		}
	}
	var body []byte
	st, body, _ = ex.at(pun).raw("GET", sp+"/sales/invoices/export?branch="+bhw, nil)
	if st != http.StatusUnprocessableEntity {
		t.Errorf("conflicting branch export: %d %s, want 422", st, clip(body))
	}
	st, body, _ = ex.raw("GET", sp+"/sales/invoices/export?branch="+pun, nil)
	if st != http.StatusOK || csvDataRows(string(body)) < 1 {
		t.Errorf("PUN export: %d rows %d", st, csvDataRows(string(body)))
	}

	// A missing import key is still accepted. Requiring one is a contract change for the owner.
	// Codes come from the saved rows: the item and customer lists show only the first page.
	var code, custCode string
	if err := dbPool(t).QueryRow(context.Background(), `SELECT code FROM items WHERE id=$1`, itemT).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if err := dbPool(t).QueryRow(context.Background(), `SELECT code FROM customers WHERE id=$1`, cust).Scan(&custCode); err != nil {
		t.Fatal(err)
	}
	csv := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1," + demoCode("SPJT", "HO") + "," + custCode + ",," + today() + ",,,,hold," + code + ",,,1,,,,\n"
	before := a.get(sp + "/sales/invoices").P("counts.draft").F()
	firstImp := a.call("POST", sp+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, http.StatusOK)
	secondImp := a.call("POST", sp+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, http.StatusOK)
	if firstImp.P("ok").S() != "true" || firstImp.P("committed").S() != "true" || secondImp.P("ok").S() != "true" || secondImp.P("committed").S() != "true" {
		t.Errorf("import without a key did not save: %s / %s", clip([]byte(firstImp.S())), clip([]byte(secondImp.S())))
	}
	after := a.get(sp + "/sales/invoices").P("counts.draft").F()
	t.Logf("HOLD 4 open: two commits without a key added %v drafts", after-before)
	if after-before != 2 {
		t.Errorf("import retry observation: drafts changed by %v, want the open duplicate of 2", after-before)
	}
	st, raw = a.do("POST", sp+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true})
	_ = st
	st, raw = a.callKey("POST", sp+"/sales/invoices/import", "not-a-key", map[string]any{"csv": csv, "commit": true})
	if st != http.StatusUnprocessableEntity {
		t.Errorf("malformed import key: %d %s, want 422", st, clip(raw))
	}

	item10 := mkItem(t, a, "SPJR", unique("H10"), "8516", "NOS", "10.00", "5.00", "0")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", branch, sup, line{item10, "8516", "NOS", "5", "5.00", "0"}))
	mk := func() string {
		return a.call("POST", pre+"/pos/sales", map[string]any{
			"idempotencyKey": uuid.NewString(), "sessionId": ses,
			"lines": []map[string]string{{"itemId": item10, "qty": "1", "price": "10.00"}},
			"cash":  "10.00", "tendered": "10.00",
		}, http.StatusCreated).P("id").S()
	}
	saleA, saleB := mk(), mk()
	key := uuid.NewString()
	bodyRet := map[string]any{
		"idempotencyKey": key, "sessionId": ses, "reason": "One unit back",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "10.00",
	}
	first := a.call("POST", pre+"/pos/sales/"+saleA+"/returns", bodyRet, http.StatusCreated)
	again := a.call("POST", pre+"/pos/sales/"+saleA+"/returns", bodyRet, http.StatusCreated)
	if again.P("id").S() != first.P("id").S() {
		t.Errorf("same sale replay returned %s, want %s", again.P("id").S(), first.P("id").S())
	}
	st, raw = a.do("POST", pre+"/pos/sales/"+saleB+"/returns", bodyRet)
	if st != http.StatusConflict {
		t.Errorf("return key on sale B: %d %s, want 409", st, clip(raw))
	}
	var nB int
	if err := dbPool(t).QueryRow(context.Background(), `SELECT count(*) FROM pos_returns WHERE sale_id=$1`, saleB).Scan(&nB); err != nil {
		t.Fatal(err)
	}
	if nB != 0 {
		t.Errorf("sale B has %d returns after a refused replay", nB)
	}

	invBody := map[string]any{"branchId": br("SPJT", "HO"), "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"lines": lines(line{itemT, "7306", "NOS", "1", "100", "18"})}
	legacy := uuid.NewString()
	st, raw = a.callKey("POST", sp+"/sales/invoices", legacy, invBody)
	if st != http.StatusCreated {
		t.Fatalf("legacy setup: %d %s", st, clip(raw))
	}
	invID := decode(t, raw).P("id").S()
	if _, err := dbPool(t).Exec(context.Background(), `DELETE FROM request_keys WHERE key=$1`, legacy); err != nil {
		t.Fatal(err)
	}
	changed := map[string]any{"branchId": br("SPJT", "HO"), "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"lines": lines(line{itemT, "7306", "NOS", "2", "100", "18"})}
	st, raw = a.callKey("POST", sp+"/sales/invoices", legacy, changed)
	if st != http.StatusConflict || !strings.Contains(string(raw), "idempotency_unverified") {
		t.Errorf("changed legacy retry: %d %s", st, clip(raw))
	}
	st, raw = a.callKey("POST", sp+"/sales/invoices", legacy, invBody)
	if st != http.StatusConflict {
		t.Errorf("original legacy retry: %d %s, want a safe conflict", st, clip(raw))
	}
	var keys int
	if err := dbPool(t).QueryRow(context.Background(), `SELECT count(*) FROM request_keys WHERE key=$1`, legacy).Scan(&keys); err != nil {
		t.Fatal(err)
	}
	if keys != 0 {
		t.Errorf("legacy retry bound a fingerprint for invoice %s", invID)
	}
	var qty string
	if err := dbPool(t).QueryRow(context.Background(), `SELECT quantity::text FROM sales_invoice_lines WHERE invoice_id=$1`, invID).Scan(&qty); err != nil {
		t.Fatal(err)
	}
	if qty != "1.000" && qty != "1" {
		t.Errorf("legacy invoice quantity changed to %s", qty)
	}

	// Sales export refuses a selection past the row cap and writes no partial file.
	company := strings.TrimPrefix(sp, "/c/")
	var user, typeID, custJSON string
	p := dbPool(t)
	if err := p.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email='admin@spj.local'`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := p.QueryRow(context.Background(), `SELECT business_type_id::text, customer::text FROM sales_invoices WHERE company_id=$1 LIMIT 1`, company).Scan(&typeID, &custJSON); err != nil {
		t.Fatal(err)
	}
	var have int
	if err := p.QueryRow(context.Background(), `SELECT count(*) FROM sales_invoices WHERE company_id=$1 AND deleted_at IS NULL`, company).Scan(&have); err != nil {
		t.Fatal(err)
	}
	addInv := func(n int) {
		if n <= 0 {
			return
		}
		if _, err := p.Exec(context.Background(), `
			INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
			  place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, created_by)
			SELECT gen_random_uuid(), $1, $2, $3, CURRENT_DATE, CURRENT_DATE, $4, $5::jsonb,
			  '27', 'intra', 1, 0, 0, 0, 0, 1, $6
			FROM generate_series(1, $7)`, company, br("SPJT", "HO"), typeID, cust, custJSON, user, n); err != nil {
			t.Fatal(err)
		}
	}
	addInv(19999 - have)
	st, body, _ = ex.raw("GET", sp+"/sales/invoices/export", nil)
	if st != http.StatusOK || csvDataRows(string(body)) != 19999 {
		t.Errorf("19999 invoices: %d rows %d", st, csvDataRows(string(body)))
	}
	addInv(1)
	st, body, _ = ex.raw("GET", sp+"/sales/invoices/export", nil)
	if st != http.StatusOK || csvDataRows(string(body)) != 20000 {
		t.Errorf("20000 invoices: %d rows %d", st, csvDataRows(string(body)))
	}
	addInv(1)
	st, body, _ = ex.raw("GET", sp+"/sales/invoices/export", nil)
	if st != http.StatusUnprocessableEntity || strings.Contains(string(body), "Draft") {
		t.Errorf("20001 invoices: %d %s, want refusal and no file", st, clip(body))
	}
	addInv(1)
	st, body, _ = ex.raw("GET", sp+"/sales/invoices/export", nil)
	if st != http.StatusUnprocessableEntity {
		t.Errorf("20002 invoices: %d %s, want refusal", st, clip(body))
	}

	// Bank preview does not clear. Commit clears the matched receipt once.
	acct := a.get(sp+"/finance/accounts").P("accounts").Find("code", "1110").P("id").S()
	if acct == "" {
		t.Fatal("no bank account 1110")
	}
	ho := br("SPJT", "HO")
	payItem := mkItem(t, a, "SPJT", unique("BK"), "7306", "NOS", "1000", "600", "18")
	inv := mkInvoice(t, a, "SPJT", ho, cust, line{payItem, "7306", "NOS", "1", "1000", "18"})
	approve(t, a, sp+"/sales/invoices/"+inv)
	pay := a.call("POST", sp+"/finance/payments", map[string]any{"kind": "receipt", "branchId": ho, "partyId": cust, "accountId": acct,
		"date": today(), "amount": "1180", "mode": "transfer", "reference": "UTR-HOLD", "instrumentNo": "UTR-HOLD",
		"allocations": []map[string]any{{"docId": inv, "amount": "1180"}}}, http.StatusCreated)
	payID := pay.P("id").S()
	approve(t, a, sp+"/finance/payments/"+payID)
	d := strings.Split(today(), "-")
	dmy := d[2] + "-" + d[1] + "-" + d[0]
	stmt := map[string]any{"accountId": acct, "csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + ",NEFT CR HOLD,UTR-HOLD,,1180.00\n"}
	clearedFor := func() (int, string) {
		t.Helper()
		var n int
		var amount string
		if err := p.QueryRow(context.Background(), `
			SELECT count(*), COALESCE(max((l.debit - l.credit)::text), '')
			  FROM bank_clearances k
			  JOIN journal_entries e ON e.id = k.entry_id
			  JOIN journal_lines l ON l.entry_id = k.entry_id AND l.line_no = k.line_no
			 WHERE e.source = 'finance.payment' AND e.source_id = $1`, payID).Scan(&n, &amount); err != nil {
			t.Fatal(err)
		}
		return n, amount
	}
	preview := a.call("POST", sp+"/finance/bank/statement/import", stmt, http.StatusOK)
	if preview.P("committed").S() != "false" {
		t.Errorf("bank preview committed: %s", preview.S())
	}
	if n, _ := clearedFor(); n != 0 {
		t.Errorf("preview cleared the receipt %d times", n)
	}
	stmt["commit"] = true
	done := a.call("POST", sp+"/finance/bank/statement/import", stmt, http.StatusOK)
	if done.P("committed").S() != "true" || done.P("matched").S() != "1" {
		t.Errorf("bank commit: %s", clip([]byte(done.S())))
	}
	var entryID string
	if err := p.QueryRow(context.Background(), `SELECT id::text FROM journal_entries WHERE source='finance.payment' AND source_id=$1`, payID).Scan(&entryID); err != nil {
		t.Fatal(err)
	}
	if got := done.P("rows").Arr()[0].P("match.entryId").S(); got != entryID || done.P("rows").Arr()[0].P("match.byReference").S() != "true" {
		t.Errorf("bank commit matched %s, want receipt entry %s by reference", got, entryID)
	}
	if n, amount := clearedFor(); n != 1 || amount != "1180.00" {
		t.Errorf("commit cleared the receipt %d times for %s, want once for 1180.00", n, amount)
	}
	st, raw = a.do("POST", sp+"/finance/bank/statement/import", stmt)
	if n, amount := clearedFor(); n != 1 || amount != "1180.00" {
		t.Errorf("bank retry cleared the receipt %d times for %s; answer %d %s", n, amount, st, clip(raw))
	}
	if st == http.StatusOK {
		t.Logf("bank retry answer %d matched %s", st, decode(t, raw).P("rows").S())
	}

	sale := a.get(pre + "/pos/sales/" + saleID)
	var lineSum int64
	for _, ln := range sale.P("lines").Arr() {
		lineSum += moneyPaise(t, ln.P("total").S())
	}
	if sale.P("sale.total").S() != "1.00" || lineSum != 149 {
		t.Errorf("receipt sale total %s line paise %d", sale.P("sale.total").S(), lineSum)
	}
	supT := mkSupplier(t, a, "SPJT", "27")
	bill := mkBill(t, a, "SPJT", ho, supT, line{payItem, "7306", "NOS", "1", "1000", "0"})
	approve(t, a, sp+"/purchase/bills/"+bill)
	tdsPay := a.call("POST", sp+"/finance/payments", map[string]any{
		"kind": "payment", "branchId": ho, "partyId": supT, "accountId": acct, "date": today(),
		"amount": "1000", "mode": "transfer", "reference": "TDS-HOLD",
		"tdsSection": "194C", "tdsRate": "2", "tdsBase": "1000", "tdsAmount": "20",
		"allocations": []map[string]any{{"docId": bill, "amount": "980"}},
	}, http.StatusCreated)
	approve(t, a, sp+"/finance/payments/"+tdsPay.P("id").S())
	tds := a.get(sp + "/finance/tds?from=" + today() + "&to=" + today())
	row := tds.P("rows").Find("paymentId", tdsPay.P("id").S())
	if row.P("tds").S() != "20.00" || row.P("section").S() != "194C" {
		t.Errorf("TDS row: %s", clip([]byte(tds.S())))
	}
	none := a.get(sp + "/finance/tds?from=2020-01-01&to=2020-01-02")
	if none.P("rows").Find("paymentId", tdsPay.P("id").S()).P("paymentId").S() != "" {
		t.Errorf("TDS negative control still listed the payment")
	}
}

func moneyPaise(t *testing.T, s string) int64 {
	t.Helper()
	parts := strings.SplitN(s, ".", 2)
	var rupees, paise int64
	for _, c := range parts[0] {
		rupees = rupees*10 + int64(c-'0')
	}
	if len(parts) == 2 {
		frac := parts[1] + "00"
		paise = int64(frac[0]-'0')*10 + int64(frac[1]-'0')
	}
	return rupees*100 + paise
}

func csvDataRows(body string) int {
	n := 0
	for i, line := range strings.Split(strings.TrimSpace(body), "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		n++
	}
	return n
}
