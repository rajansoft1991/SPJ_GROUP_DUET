package regression

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestG01_ReviewHold2 asserts the second independent review of draft PR #48.
// On the API before the correction, the taxed fractional return and the bank retry fail.
func TestG01_ReviewHold2(t *testing.T) {
	need(t)
	if baselineAPI() {
		t.Log("baseline API: second-review corrections are asserted only on the candidate")
		return
	}
	a := login(t, "admin@spj.local")
	pre := co("SPJR")
	branch := br("SPJR", "AND")

	t.Run("taxed fractional returns", func(t *testing.T) {
		item := stockedItem(t, a, "SPJR", branch, "18")
		ses := openStore(t, a, pre, branch)
		saleID := sell(t, a, pre, ses, item, "1.000", "1.49", "", "")
		assertReturnParts(t, a, pre, ses, saleID, item, []string{"0.240", "0.010", "0.750"})
		assertFullReturnBooks(t, a, pre, ses, saleID, item, "20")
	})

	t.Run("igst fractional returns", func(t *testing.T) {
		item := stockedItem(t, a, "SPJR", branch, "18")
		ses := openStore(t, a, pre, branch)
		saleID := sell(t, a, pre, ses, item, "1.000", "1.49", gstin("29"), "29")
		var igst string
		if err := dbPool(t).QueryRow(context.Background(), `SELECT igst::text FROM pos_sales WHERE id=$1`, saleID).Scan(&igst); err != nil {
			t.Fatal(err)
		}
		if igst == "0.00" || igst == "0" {
			t.Fatalf("inter-state sale saved IGST %s", igst)
		}
		assertReturnParts(t, a, pre, ses, saleID, item, []string{"0.240", "0.010", "0.750"})
		assertFullReturnBooks(t, a, pre, ses, saleID, item, "20")
	})

	t.Run("random partitions", func(t *testing.T) {
		item := stockedItem(t, a, "SPJR", branch, "18")
		ses := openStore(t, a, pre, branch)
		saleID := sell(t, a, pre, ses, item, "1.000", "1.49", "", "")
		// Fixed thousandths that sum to the sold quantity, including the reviewed 0.240 then 0.010.
		assertReturnParts(t, a, pre, ses, saleID, item, []string{"0.240", "0.010", "0.125", "0.333", "0.292"})
		assertFullReturnBooks(t, a, pre, ses, saleID, item, "20")
	})

	t.Run("zero tax fractional returns stay whole", func(t *testing.T) {
		item := stockedItem(t, a, "SPJR", branch, "0")
		ses := openStore(t, a, pre, branch)
		saleID := sell(t, a, pre, ses, item, "1.001", "1.49", "", "")
		parts := make([]string, 10)
		for i := range parts {
			parts[i] = "0.100"
		}
		parts = append(parts, "0.001")
		assertReturnParts(t, a, pre, ses, saleID, item, parts)
		var refunds, lines string
		p := dbPool(t)
		if err := p.QueryRow(context.Background(), `SELECT COALESCE(sum(total),0)::text FROM pos_returns WHERE sale_id=$1 AND status='posted'`, saleID).Scan(&refunds); err != nil {
			t.Fatal(err)
		}
		if err := p.QueryRow(context.Background(), `SELECT COALESCE(sum(rl.total),0)::text FROM pos_return_lines rl JOIN pos_returns r ON r.id=rl.return_id WHERE r.sale_id=$1 AND r.status='posted'`, saleID).Scan(&lines); err != nil {
			t.Fatal(err)
		}
		if refunds != "1.00" || lines != "1.49" {
			t.Errorf("zero-tax returns paid %s on lines %s, want 1.00 and 1.49", refunds, lines)
		}
	})

	t.Run("bank retry stays on the named receipt", func(t *testing.T) {
		sp := co("SPJT")
		acct := a.get(sp+"/finance/accounts").P("accounts").Find("code", "1110").P("id").S()
		ho := br("SPJT", "HO")
		cust := mkCustomer(t, a, "SPJT", "27")
		holdID, holdEntry := receipt1180(t, a, sp, ho, cust, acct, "UTR-HOLD2")
		otherID, otherEntry := receipt1180(t, a, sp, ho, cust, acct, "UTR-OTHER2")
		d := strings.Split(today(), "-")
		dmy := d[2] + "-" + d[1] + "-" + d[0]
		stmt := map[string]any{"accountId": acct, "commit": true, "csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + ",NEFT CR HOLD,UTR-HOLD2,,1180.00\n"}
		first := a.call("POST", sp+"/finance/bank/statement/import", stmt, http.StatusOK)
		if first.P("rows").Arr()[0].P("match.entryId").S() != holdEntry {
			t.Errorf("first import matched %s, want HOLD entry %s", first.P("rows").Arr()[0].P("match.entryId").S(), holdEntry)
		}
		assertCleared(t, holdID, 1)
		assertCleared(t, otherID, 0)
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", stmt)
		assertCleared(t, holdID, 1)
		assertCleared(t, otherID, 0)
		if st == http.StatusOK {
			got := decode(t, raw).P("rows").Arr()
			if len(got) > 0 && got[0].P("match.entryId").S() == otherEntry {
				t.Errorf("retry matched the other receipt %s", otherEntry)
			}
		}
		// A separate deposit named by its own instrument still clears that receipt.
		otherStmt := map[string]any{"accountId": acct, "commit": true, "csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + ",NEFT CR OTHER,UTR-OTHER2,,1180.00\n"}
		st, raw = a.do("POST", sp+"/finance/bank/statement/import", otherStmt)
		if st != http.StatusOK {
			t.Errorf("separate UTR-OTHER deposit: %d %s", st, clip(raw))
		}
		assertCleared(t, holdID, 1)
		assertCleared(t, otherID, 1)

		// Reopened attempt of the first statement still leaves both clearances as they are.
		a.do("POST", sp+"/finance/bank/statement/import", stmt)
		assertCleared(t, holdID, 1)
		assertCleared(t, otherID, 1)

		// Two concurrent retries of an already cleared named deposit do not clear a third receipt.
		thirdID, _ := receipt1180(t, a, sp, ho, cust, acct, "UTR-THIRD")
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := login(t, "admin@spj.local")
				b.do("POST", sp+"/finance/bank/statement/import", stmt)
			}()
		}
		wg.Wait()
		assertCleared(t, holdID, 1)
		assertCleared(t, otherID, 1)
		assertCleared(t, thirdID, 0)

		// An amount-only row with two open receipts of that amount is left as the existing matcher decides.
		// The assertion is that one statement row clears at most one receipt.
		ambA, _ := receipt1180(t, a, sp, ho, cust, acct, "")
		ambB, _ := receipt1180(t, a, sp, ho, cust, acct, "")
		plain := map[string]any{"accountId": acct, "commit": true, "csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + ",NEFT CR PLAIN,,,1180.00\n"}
		a.do("POST", sp+"/finance/bank/statement/import", plain)
		n := clearedCount(t, ambA) + clearedCount(t, ambB)
		if n > 1 {
			t.Errorf("one amount-only row cleared %d receipts", n)
		}
		t.Logf("amount-only row cleared %d of the two unnamed receipts", n)
	})

	t.Run("receipt payload matches persisted lines", func(t *testing.T) {
		itemA := stockedItem(t, a, "SPJR", branch, "18")
		itemB := stockedItem(t, a, "SPJR", branch, "5")
		ses := openStore(t, a, pre, branch)
		body := map[string]any{
			"idempotencyKey": uuid.NewString(), "sessionId": ses,
			"lines": []map[string]string{
				{"itemId": itemA, "qty": "1.250", "price": "10.05", "discountPct": "10"},
				{"itemId": itemB, "qty": "0.333", "price": "2.50"},
			},
			"cash": "12.00", "tendered": "12.00",
		}
		st, raw := a.do("POST", pre+"/pos/sales", body)
		if st == http.StatusUnprocessableEntity {
			msg := string(raw)
			if i := strings.Index(msg, "₹"); i >= 0 {
				amt := msg[i+len("₹"):]
				if j := strings.IndexAny(amt, `". `); j >= 0 {
					amt = amt[:j]
				}
				body["cash"], body["tendered"] = amt, amt
				body["idempotencyKey"] = uuid.NewString()
				st, raw = a.do("POST", pre+"/pos/sales", body)
			}
		}
		if st != http.StatusCreated {
			t.Fatalf("multi-line sale: %d %s", st, clip(raw))
		}
		sale := decode(t, raw)
		id := sale.P("id").S()
		got := a.get(pre + "/pos/sales/" + id)
		p := dbPool(t)
		rows, err := p.Query(context.Background(), `
			SELECT line_no, quantity::text, price::text, discount_pct::text, gst_rate::text,
			       taxable::text, cgst::text, sgst::text, igst::text, total::text
			  FROM pos_sale_lines WHERE sale_id=$1 ORDER BY line_no`, id)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var lineSum int64
		n := 0
		for rows.Next() {
			var no int
			var qty, price, disc, rate, taxable, cgst, sgst, igst, total string
			if err := rows.Scan(&no, &qty, &price, &disc, &rate, &taxable, &cgst, &sgst, &igst, &total); err != nil {
				t.Fatal(err)
			}
			ln := got.P("lines").Arr()[n]
			if ln.P("qty").S() != trimQty(qty) && ln.P("qty").S() != qty {
				t.Errorf("line %d qty view %s saved %s", no, ln.P("qty").S(), qty)
			}
			for _, pair := range [][2]string{{"taxable", taxable}, {"cgst", cgst}, {"sgst", sgst}, {"igst", igst}, {"total", total}, {"discountPct", disc}} {
				if ln.P(pair[0]).S() != pair[1] && moneyPaise(t, ln.P(pair[0]).S()) != moneyPaise(t, pair[1]) {
					t.Errorf("line %d %s view %s saved %s", no, pair[0], ln.P(pair[0]).S(), pair[1])
				}
			}
			lineSum += moneyPaise(t, total)
			n++
		}
		if n != 2 {
			t.Fatalf("saved lines %d", n)
		}
		var header, roundOff, cash, cgst, sgst string
		if err := p.QueryRow(context.Background(), `SELECT total::text, round_off::text, cash::text, cgst::text, sgst::text FROM pos_sales WHERE id=$1`, id).Scan(&header, &roundOff, &cash, &cgst, &sgst); err != nil {
			t.Fatal(err)
		}
		if got.P("sale.total").S() != header || got.P("sale.roundOff").S() != roundOff {
			t.Errorf("receipt view total %s round off %s, saved %s %s", got.P("sale.total").S(), got.P("sale.roundOff").S(), header, roundOff)
		}
		if moneyPaise(t, header) != lineSum+signedPaise(t, roundOff) {
			t.Errorf("saved total %s, lines %d paise, round off %s", header, lineSum, roundOff)
		}
		t.Logf("receipt sale %s", got.S())
		if cash != header {
			t.Errorf("cash %s, total %s", cash, header)
		}
		var debit, credit string
		if err := p.QueryRow(context.Background(), `
			SELECT COALESCE(sum(l.debit),0)::text, COALESCE(sum(l.credit),0)::text
			  FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
			 WHERE e.source='pos.sale' AND e.source_id=$1 AND e.status='posted'`, id).Scan(&debit, &credit); err != nil {
			t.Fatal(err)
		}
		if debit != credit || debit == "0.00" || debit == "0" {
			t.Errorf("sale journal debit %s credit %s", debit, credit)
		}
		_ = cgst
		_ = sgst
	})
}

func stockedItem(t *testing.T, a *client, company, branch, gst string) string {
	t.Helper()
	pre := co(company)
	item := mkItem(t, a, company, unique("R2"), "8516", "NOS", "1.49", "1.00", gst)
	sup := mkSupplier(t, a, company, "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, company, branch, sup, line{item, "8516", "NOS", "20", "1.00", gst}))
	return item
}

func openStore(t *testing.T, a *client, pre, branch string) string {
	t.Helper()
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": branch, "openingCash": "500"}, http.StatusCreated).P("id").S()
	closePOS(t, a, pre, ses)
	return ses
}

func sell(t *testing.T, a *client, pre, ses, item, qty, price, buyer, place string) string {
	t.Helper()
	body := map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": qty, "price": price}},
		"cash":  "1.00", "tendered": "1.00",
	}
	if place != "" {
		body["customerName"] = "Other state buyer"
		body["customerGstin"] = buyer
		body["placeOfSupply"] = place
	}
	return a.call("POST", pre+"/pos/sales", body, http.StatusCreated).P("id").S()
}

func assertReturnParts(t *testing.T, a *client, pre, ses, saleID, item string, parts []string) {
	t.Helper()
	_ = item
	var prevTax, prevCGST, prevSGST, prevIGST, prevTotal int64
	for i, qty := range parts {
		st, raw := postReturnTryingCash(t, a, pre, ses, saleID, qty)
		if st != http.StatusCreated {
			t.Fatalf("return %d qty %s: %d %s", i+1, qty, st, clip(raw))
		}
		var tax, cgst, sgst, igst, total int64
		if err := dbPool(t).QueryRow(context.Background(), `
			SELECT (COALESCE(sum(rl.taxable),0)*100)::bigint, (COALESCE(sum(rl.cgst),0)*100)::bigint,
			       (COALESCE(sum(rl.sgst),0)*100)::bigint, (COALESCE(sum(rl.igst),0)*100)::bigint,
			       (COALESCE(sum(rl.total),0)*100)::bigint
			  FROM pos_return_lines rl JOIN pos_returns r ON r.id=rl.return_id
			 WHERE r.sale_id=$1 AND r.status='posted'`, saleID).Scan(&tax, &cgst, &sgst, &igst, &total); err != nil {
			t.Fatal(err)
		}
		if tax < prevTax || cgst < prevCGST || sgst < prevSGST || igst < prevIGST || total < prevTotal {
			t.Errorf("return %d cumulative tax fell: taxable %d cgst %d sgst %d igst %d total %d, before %d %d %d %d %d",
				i+1, tax, cgst, sgst, igst, total, prevTax, prevCGST, prevSGST, prevIGST, prevTotal)
		}
		var neg int
		if err := dbPool(t).QueryRow(context.Background(), `
			SELECT count(*) FROM pos_return_lines rl JOIN pos_returns r ON r.id=rl.return_id
			 WHERE r.sale_id=$1 AND (rl.taxable < 0 OR rl.cgst < 0 OR rl.sgst < 0 OR rl.igst < 0 OR rl.total < 0)`, saleID).Scan(&neg); err != nil {
			t.Fatal(err)
		}
		if neg != 0 {
			t.Errorf("return %d saved a negative component", i+1)
		}
		prevTax, prevCGST, prevSGST, prevIGST, prevTotal = tax, cgst, sgst, igst, total
	}
	var saleTax, saleCGST, saleSGST, saleIGST, saleTotal string
	var retTax, retCGST, retSGST, retIGST, retTotal string
	p := dbPool(t)
	if err := p.QueryRow(context.Background(), `SELECT taxable::text, cgst::text, sgst::text, igst::text, total::text FROM pos_sale_lines WHERE sale_id=$1`, saleID).
		Scan(&saleTax, &saleCGST, &saleSGST, &saleIGST, &saleTotal); err != nil {
		t.Fatal(err)
	}
	if err := p.QueryRow(context.Background(), `
		SELECT COALESCE(sum(rl.taxable),0)::text, COALESCE(sum(rl.cgst),0)::text, COALESCE(sum(rl.sgst),0)::text,
		       COALESCE(sum(rl.igst),0)::text, COALESCE(sum(rl.total),0)::text
		  FROM pos_return_lines rl JOIN pos_returns r ON r.id=rl.return_id
		 WHERE r.sale_id=$1 AND r.status='posted'`, saleID).Scan(&retTax, &retCGST, &retSGST, &retIGST, &retTotal); err != nil {
		t.Fatal(err)
	}
	if saleTax != retTax || saleCGST != retCGST || saleSGST != retSGST || saleIGST != retIGST || saleTotal != retTotal {
		t.Errorf("full return tax %s/%s/%s/%s total %s, sale %s/%s/%s/%s total %s",
			retTax, retCGST, retSGST, retIGST, retTotal, saleTax, saleCGST, saleSGST, saleIGST, saleTotal)
	}
}

func postReturnTryingCash(t *testing.T, a *client, pre, ses, saleID, qty string) (int, []byte) {
	t.Helper()
	body := map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Fractional return",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": qty}}, "cash": "0.00",
	}
	st, raw := a.do("POST", pre+"/pos/sales/"+saleID+"/returns", body)
	if st == http.StatusUnprocessableEntity {
		msg := string(raw)
		if i := strings.Index(msg, "₹"); i >= 0 {
			amt := msg[i+len("₹"):]
			if j := strings.IndexAny(amt, `". `); j >= 0 {
				amt = amt[:j]
			}
			body["cash"] = amt
			body["idempotencyKey"] = uuid.NewString()
			st, raw = a.do("POST", pre+"/pos/sales/"+saleID+"/returns", body)
		}
	}
	return st, raw
}

func assertFullReturnBooks(t *testing.T, a *client, pre, ses, saleID, item, sold string) {
	t.Helper()
	_ = pre
	p := dbPool(t)
	var refunds, saleTotal string
	if err := p.QueryRow(context.Background(), `SELECT COALESCE(sum(total),0)::text FROM pos_returns WHERE sale_id=$1 AND status='posted'`, saleID).Scan(&refunds); err != nil {
		t.Fatal(err)
	}
	if err := p.QueryRow(context.Background(), `SELECT total::text FROM pos_sales WHERE id=$1`, saleID).Scan(&saleTotal); err != nil {
		t.Fatal(err)
	}
	if refunds != saleTotal {
		t.Errorf("refunds %s, sale total %s", refunds, saleTotal)
	}
	var debit, credit string
	if err := p.QueryRow(context.Background(), `
		SELECT COALESCE(sum(l.debit),0)::text, COALESCE(sum(l.credit),0)::text
		  FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
		 WHERE e.status='posted' AND e.source='pos.return' AND e.source_id IN (SELECT id FROM pos_returns WHERE sale_id=$1)`, saleID).Scan(&debit, &credit); err != nil {
		t.Fatal(err)
	}
	if debit != credit {
		t.Errorf("return journal debit %s credit %s", debit, credit)
	}
	var drawer string
	if err := p.QueryRow(context.Background(), `SELECT (s.opening_cash
		+ COALESCE((SELECT sum(cash) FROM pos_sales WHERE session_id=s.id AND status='posted'),0)
		- COALESCE((SELECT sum(cash) FROM pos_returns WHERE session_id=s.id AND status='posted'),0))::text
		FROM pos_sessions s WHERE s.id=$1`, ses).Scan(&drawer); err != nil {
		t.Fatal(err)
	}
	if drawer != "500.00" {
		t.Errorf("drawer %s, want opening 500.00 after the sale and its returns", drawer)
	}
	left := stockOf(t, a, "SPJR", item).P("total").S()
	if left != sold && left != sold+".000" && left != sold+".00" {
		t.Errorf("stock after full return %s, want %s", left, sold)
	}
}

func receipt1180(t *testing.T, a *client, sp, ho, cust, acct, instrument string) (string, string) {
	t.Helper()
	item := mkItem(t, a, "SPJT", unique("BK"), "7306", "NOS", "1000", "600", "18")
	inv := mkInvoice(t, a, "SPJT", ho, cust, line{item, "7306", "NOS", "1", "1000", "18"})
	approve(t, a, sp+"/sales/invoices/"+inv)
	body := map[string]any{"kind": "receipt", "branchId": ho, "partyId": cust, "accountId": acct,
		"date": today(), "amount": "1180", "mode": "transfer",
		"allocations": []map[string]any{{"docId": inv, "amount": "1180"}}}
	if instrument != "" {
		body["reference"] = instrument
		body["instrumentNo"] = instrument
	}
	pay := a.call("POST", sp+"/finance/payments", body, http.StatusCreated)
	id := pay.P("id").S()
	approve(t, a, sp+"/finance/payments/"+id)
	var entry string
	if err := dbPool(t).QueryRow(context.Background(), `SELECT id::text FROM journal_entries WHERE source='finance.payment' AND source_id=$1`, id).Scan(&entry); err != nil {
		t.Fatal(err)
	}
	return id, entry
}

func clearedCount(t *testing.T, payID string) int {
	t.Helper()
	var n int
	if err := dbPool(t).QueryRow(context.Background(), `
		SELECT count(*) FROM bank_clearances k
		  JOIN journal_entries e ON e.id=k.entry_id
		 WHERE e.source='finance.payment' AND e.source_id=$1`, payID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertCleared(t *testing.T, payID string, want int) {
	t.Helper()
	if n := clearedCount(t, payID); n != want {
		t.Errorf("receipt %s cleared %d times, want %d", payID, n, want)
	}
	var amount string
	if err := dbPool(t).QueryRow(context.Background(), `
		SELECT COALESCE(max((l.debit-l.credit)::text),'')
		  FROM bank_clearances k
		  JOIN journal_entries e ON e.id=k.entry_id
		  JOIN journal_lines l ON l.entry_id=k.entry_id AND l.line_no=k.line_no
		 WHERE e.source='finance.payment' AND e.source_id=$1`, payID).Scan(&amount); err != nil {
		t.Fatal(err)
	}
	if want == 1 && amount != "1180.00" {
		t.Errorf("receipt %s cleared amount %s, want 1180.00", payID, amount)
	}
	if want == 0 && amount != "" {
		t.Errorf("receipt %s has clearance amount %s", payID, amount)
	}
}

func signedPaise(t *testing.T, s string) int64 {
	t.Helper()
	if strings.HasPrefix(s, "-") {
		return -moneyPaise(t, strings.TrimPrefix(s, "-"))
	}
	return moneyPaise(t, s)
}

func trimQty(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}
