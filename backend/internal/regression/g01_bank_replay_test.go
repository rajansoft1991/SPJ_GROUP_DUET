package regression

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestG01_BankReplay checks statement matching after the bank reconciliation decision.
// A row clears only one unambiguous receipt or payment with the same full cheque or UTR,
// account, amount, direction and date window. Amount alone never clears a line.
func TestG01_BankReplay(t *testing.T) {
	need(t)
	if baselineAPI() {
		t.Log("baseline API: bank replay corrections are asserted only on the candidate")
		return
	}
	a := login(t, "admin@spj.local")
	sp := co("SPJT")
	acct := a.get(sp + "/finance/accounts").P("accounts").Find("code", "1110").P("id").S()
	ho := br("SPJT", "HO")
	cust := mkCustomer(t, a, "SPJT", "27")
	d := strings.Split(today(), "-")
	dmy := d[2] + "-" + d[1] + "-" + d[0]

	t.Run("prefix reference both orders", func(t *testing.T) {
		for i, order := range [][2]string{{"UTR-487100", "UTR-4871"}, {"UTR-4871", "UTR-487100"}} {
			longIns, shortIns := order[0], order[1]
			if i == 1 {
				longIns, shortIns = "UTR-587100", "UTR-5871"
			}
			longID := receiptAmount(t, a, sp, ho, cust, acct, "3000", longIns)
			shortID := receiptAmount(t, a, sp, ho, cust, acct, "3000", shortIns)
			stmt := bankStmt(acct, dmy, "NEFT CR PREFIX", longIns, "3540.00", true)
			preview := bankStmt(acct, dmy, "NEFT CR PREFIX", longIns, "3540.00", false)
			a.call("POST", sp+"/finance/bank/statement/import", preview, http.StatusOK)
			if clearedCount(t, longID) != 0 || clearedCount(t, shortID) != 0 {
				t.Fatalf("preview cleared a receipt, order %v", order)
			}
			first := a.call("POST", sp+"/finance/bank/statement/import", stmt, http.StatusOK)
			if clearedCount(t, longID) != 1 || clearedCount(t, shortID) != 0 {
				t.Errorf("first commit order %v cleared long %d short %d, match %s", order, clearedCount(t, longID), clearedCount(t, shortID), first.P("rows").S())
			}
			st, raw := a.do("POST", sp+"/finance/bank/statement/import", stmt)
			if clearedCount(t, longID) != 1 || clearedCount(t, shortID) != 0 {
				t.Errorf("replay order %v cleared long %d short %d; answer %d %s", order, clearedCount(t, longID), clearedCount(t, shortID), st, clip(raw))
			}
		}
	})

	t.Run("blank reference stays uncleared", func(t *testing.T) {
		one := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		two := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		other := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-UNRELATED")
		stmt := bankStmt(acct, dmy, "NEFT CR PLAIN", "", "2360.00", true)
		preview := a.call("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR PLAIN", "", "2360.00", false), http.StatusOK)
		if preview.P("rows").Arr()[0].P("match").S() != "" || !strings.Contains(preview.P("rows").Arr()[0].P("reason").S(), "no cheque number or UTR") {
			t.Errorf("blank preview: %s", preview.P("rows").S())
		}
		if clearedCount(t, one)+clearedCount(t, two) != 0 {
			t.Fatal("preview cleared a blank-reference receipt")
		}
		before := auditCount(t, acct, "finance.bank_statement_matched")
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", stmt)
		if clearedCount(t, one) != 0 || clearedCount(t, two) != 0 {
			t.Errorf("first blank commit cleared one %d two %d; answer %d %s", clearedCount(t, one), clearedCount(t, two), st, clip(raw))
		}
		st, raw = a.do("POST", sp+"/finance/bank/statement/import", stmt)
		if clearedCount(t, one) != 0 || clearedCount(t, two) != 0 || clearedCount(t, other) != 0 {
			t.Errorf("blank replay cleared one %d two %d other %d; answer %d %s", clearedCount(t, one), clearedCount(t, two), clearedCount(t, other), st, clip(raw))
		}
		if auditCount(t, acct, "finance.bank_statement_matched") != before {
			t.Errorf("blank commit wrote a statement-match audit")
		}
	})

	t.Run("unmatched reference stays uncleared", func(t *testing.T) {
		hold := receiptAmount(t, a, sp, ho, cust, acct, "4000", "UTR-HOLD")
		other := receiptAmount(t, a, sp, ho, cust, acct, "4000", "UTR-OTHER")
		stmt := bankStmt(acct, dmy, "NEFT CR DIFFERENT", "UTR-DIFFERENT", "4720.00", true)
		preview := a.call("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR DIFFERENT", "UTR-DIFFERENT", "4720.00", false), http.StatusOK)
		if preview.P("rows").Arr()[0].P("match").S() != "" || !strings.Contains(preview.P("rows").Arr()[0].P("reason").S(), "does not match") {
			t.Errorf("unmatched preview: %s", preview.P("rows").S())
		}
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", stmt)
		if clearedCount(t, hold) != 0 || clearedCount(t, other) != 0 {
			t.Errorf("first unmatched commit cleared hold %d other %d; answer %d %s", clearedCount(t, hold), clearedCount(t, other), st, clip(raw))
		}
		st, raw = a.do("POST", sp+"/finance/bank/statement/import", stmt)
		if clearedCount(t, hold) != 0 || clearedCount(t, other) != 0 {
			t.Errorf("unmatched replay cleared hold %d other %d; answer %d %s", clearedCount(t, hold), clearedCount(t, other), st, clip(raw))
		}
	})

	t.Run("single blank candidate stays uncleared", func(t *testing.T) {
		only := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR ONE", "", "2360.00", true))
		if clearedCount(t, only) != 0 {
			t.Errorf("one blank candidate cleared %d; answer %d %s", clearedCount(t, only), st, clip(raw))
		}
	})

	t.Run("valid match replay and lost response", func(t *testing.T) {
		id := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-VALID")
		stmt := bankStmt(acct, dmy, "NEFT CR VALID", "UTR-VALID", "1180.00", true)
		before := auditCount(t, acct, "finance.bank_statement_matched")
		done := a.call("POST", sp+"/finance/bank/statement/import", stmt, http.StatusOK)
		if done.P("matched").S() != "1" || done.P("rows").Arr()[0].P("match.byReference").S() != "true" {
			t.Errorf("valid match: %s", done.S())
		}
		assertCleared(t, id, 1)
		if auditCount(t, acct, "finance.bank_statement_matched") != before+1 {
			t.Errorf("valid match audit count")
		}
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", stmt)
		assertCleared(t, id, 1)
		if st == http.StatusOK && decode(t, raw).P("rows").Arr()[0].P("match").S() != "" {
			t.Errorf("replay matched again: %s", clip(raw))
		}
	})

	t.Run("duplicate and conflicting references", func(t *testing.T) {
		one := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-DUP")
		two := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-DUP")
		preview := a.call("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR DUP", "UTR-DUP", "1180.00", false), http.StatusOK)
		if !strings.Contains(preview.P("rows").Arr()[0].P("reason").S(), "More than one entry") {
			t.Errorf("duplicate preview: %s", preview.P("rows").S())
		}
		a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR DUP", "UTR-DUP", "1180.00", true))
		if clearedCount(t, one) != 0 || clearedCount(t, two) != 0 {
			t.Errorf("duplicate reference cleared one %d two %d", clearedCount(t, one), clearedCount(t, two))
		}
	})

	t.Run("amount direction date bank and scope", func(t *testing.T) {
		amt := receiptAmount(t, a, sp, ho, cust, acct, "2000", "UTR-AMT")
		a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR AMT", "UTR-AMT", "4720.00", true))
		if clearedCount(t, amt) != 0 {
			t.Errorf("amount mismatch cleared %d", clearedCount(t, amt))
		}

		pay := supplierPayment(t, a, sp, ho, acct, "1000", "UTR-DIR")
		a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR DIR", "UTR-DIR", "1000.00", true))
		if clearedCount(t, pay) != 0 {
			t.Errorf("direction mismatch cleared payment %d", clearedCount(t, pay))
		}
		withdraw := map[string]any{"accountId": acct, "commit": true,
			"csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + ",NEFT DR DIR,UTR-DIR,1000.00,\n"}
		a.call("POST", sp+"/finance/bank/statement/import", withdraw, http.StatusOK)
		if clearedCount(t, pay) != 1 {
			t.Errorf("matching withdrawal cleared payment %d", clearedCount(t, pay))
		}

		late := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-DATE")
		yday := time.Now().In(ist).AddDate(0, 0, -1)
		lateDay := yday.Format("02-01-2006")
		a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, lateDay, "NEFT CR DATE", "UTR-DATE", "1180.00", true))
		if clearedCount(t, late) != 0 {
			t.Errorf("date mismatch cleared %d", clearedCount(t, late))
		}

		otherAcct := otherBank(t, acct)
		if otherAcct == "" {
			t.Fatal("no second bank account")
		}
		elsewhere := receiptAmount(t, a, sp, ho, cust, otherAcct, "1000", "UTR-BANK")
		a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR BANK", "UTR-BANK", "1180.00", true))
		if clearedCount(t, elsewhere) != 0 {
			t.Errorf("other bank receipt cleared %d", clearedCount(t, elsewhere))
		}

		scoped := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-SCOPE")
		st, raw := login(t, "arjun@spj.local").do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR SCOPE", "UTR-SCOPE", "1180.00", true))
		if st != http.StatusForbidden || clearedCount(t, scoped) != 0 {
			t.Errorf("scope mismatch: %d cleared %d %s", st, clearedCount(t, scoped), clip(raw))
		}
	})

	t.Run("manual selection then replay", func(t *testing.T) {
		one := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		two := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		entry, line := bankLine(t, one, acct)
		before := auditCount(t, acct, "finance.bank_cleared")
		a.call("PUT", sp+"/finance/bank/clearances", map[string]any{"accountId": acct, "lines": []map[string]any{
			{"entryId": entry, "lineNo": line, "clearedOn": today()},
		}}, http.StatusOK)
		if clearedCount(t, one) != 1 || clearedCount(t, two) != 0 {
			t.Errorf("manual selection cleared one %d two %d", clearedCount(t, one), clearedCount(t, two))
		}
		if auditCount(t, acct, "finance.bank_cleared") != before+1 {
			t.Errorf("manual clearance audit")
		}
		a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR PLAIN", "", "2360.00", true))
		a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, "NEFT CR PLAIN", "", "2360.00", true))
		if clearedCount(t, one) != 1 || clearedCount(t, two) != 0 {
			t.Errorf("replay after manual selection cleared one %d two %d", clearedCount(t, one), clearedCount(t, two))
		}
	})

	t.Run("concurrent blank and valid commits", func(t *testing.T) {
		one := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		two := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		blank := bankStmt(acct, dmy, "NEFT CR RACE", "", "2360.00", true)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				login(t, "admin@spj.local").do("POST", sp+"/finance/bank/statement/import", blank)
			}()
		}
		wg.Wait()
		if n := clearedCount(t, one) + clearedCount(t, two); n != 0 {
			t.Errorf("concurrent blank commits cleared %d receipts", n)
		}

		named := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-RACE")
		spare := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-SPARE")
		stmt := bankStmt(acct, dmy, "NEFT CR RACE", "UTR-RACE", "1180.00", true)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				login(t, "admin@spj.local").do("POST", sp+"/finance/bank/statement/import", stmt)
			}()
		}
		wg.Wait()
		if clearedCount(t, named) != 1 || clearedCount(t, spare) != 0 {
			t.Errorf("concurrent valid commits named %d spare %d", clearedCount(t, named), clearedCount(t, spare))
		}
	})

	t.Run("similar suffix and two tokens", func(t *testing.T) {
		longID := receiptAmount(t, a, sp, ho, cust, acct, "3000", "UTR-900010")
		shortID := receiptAmount(t, a, sp, ho, cust, acct, "3000", "UTR-90001")
		stmt := bankStmt(acct, dmy, "NEFT CR SUFFIX", "UTR-900010", "3540.00", true)
		a.do("POST", sp+"/finance/bank/statement/import", stmt)
		a.do("POST", sp+"/finance/bank/statement/import", stmt)
		if clearedCount(t, longID) != 1 || clearedCount(t, shortID) != 0 {
			t.Errorf("suffix replay cleared long %d short %d", clearedCount(t, longID), clearedCount(t, shortID))
		}
		both := bankStmt(acct, dmy, "NEFT CR BOTH", "UTR-900010 UTR-90001", "3540.00", true)
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", both)
		if clearedCount(t, shortID) != 0 {
			t.Errorf("two-token row cleared the shorter receipt; answer %d %s", st, clip(raw))
		}
	})

	t.Run("mixed file and separate deposits", func(t *testing.T) {
		named := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-MIXED")
		plain := receiptAmount(t, a, sp, ho, cust, acct, "1000", "")
		other := receiptAmount(t, a, sp, ho, cust, acct, "3000", "UTR-LEFT")
		csv := "Date,Description,Reference,Withdrawal,Deposit\n" +
			dmy + ",NEFT CR MIXED,UTR-MIXED,,1180.00\n" +
			dmy + ",NEFT CR PLAIN,,,1180.00\n"
		body := map[string]any{"accountId": acct, "commit": true, "csv": csv}
		a.do("POST", sp+"/finance/bank/statement/import", body)
		if clearedCount(t, named) != 1 || clearedCount(t, plain) != 0 || clearedCount(t, other) != 0 {
			t.Errorf("mixed file named %d plain %d unrelated %d", clearedCount(t, named), clearedCount(t, plain), clearedCount(t, other))
		}
		a.do("POST", sp+"/finance/bank/statement/import", body)
		if clearedCount(t, named) != 1 || clearedCount(t, plain) != 0 || clearedCount(t, other) != 0 {
			t.Errorf("mixed replay named %d plain %d unrelated %d", clearedCount(t, named), clearedCount(t, plain), clearedCount(t, other))
		}

		left := receiptAmount(t, a, sp, ho, cust, acct, "2000", "UTR-SAME-A")
		right := receiptAmount(t, a, sp, ho, cust, acct, "2000", "UTR-SAME-B")
		both := map[string]any{"accountId": acct, "commit": true, "csv": "Date,Description,Reference,Withdrawal,Deposit\n" +
			dmy + ",NEFT CR A,UTR-SAME-A,,2360.00\n" +
			dmy + ",NEFT CR B,UTR-SAME-B,,2360.00\n"}
		a.call("POST", sp+"/finance/bank/statement/import", both, http.StatusOK)
		if clearedCount(t, left) != 1 || clearedCount(t, right) != 1 {
			t.Errorf("separate equal deposits cleared left %d right %d", clearedCount(t, left), clearedCount(t, right))
		}
		a.do("POST", sp+"/finance/bank/statement/import", both)
		if clearedCount(t, left) != 1 || clearedCount(t, right) != 1 {
			t.Errorf("separate deposit replay cleared left %d right %d", clearedCount(t, left), clearedCount(t, right))
		}
	})
}

func receiptAmount(t *testing.T, a *client, sp, ho, cust, acct, taxable, instrument string) string {
	t.Helper()
	item := mkItem(t, a, "SPJT", unique("BR"), "7306", "NOS", taxable, "600", "18")
	inv := mkInvoice(t, a, "SPJT", ho, cust, line{item, "7306", "NOS", "1", taxable, "18"})
	approve(t, a, sp+"/sales/invoices/"+inv)
	amount := map[string]string{"4000": "4720", "3000": "3540", "2000": "2360", "1000": "1180"}[taxable]
	body := map[string]any{"kind": "receipt", "branchId": ho, "partyId": cust, "accountId": acct,
		"date": today(), "amount": amount, "mode": "transfer",
		"allocations": []map[string]any{{"docId": inv, "amount": amount}}}
	if instrument != "" {
		body["reference"] = instrument
		body["instrumentNo"] = instrument
	}
	pay := a.call("POST", sp+"/finance/payments", body, http.StatusCreated)
	id := pay.P("id").S()
	approve(t, a, sp+"/finance/payments/"+id)
	return id
}

func supplierPayment(t *testing.T, a *client, sp, ho, acct, amount, instrument string) string {
	t.Helper()
	sup := mkSupplier(t, a, "SPJT", "27")
	item := mkItem(t, a, "SPJT", unique("BP"), "7306", "NOS", amount, amount, "0")
	bill := mkBill(t, a, "SPJT", ho, sup, line{item, "7306", "NOS", "1", amount, "0"})
	approve(t, a, sp+"/purchase/bills/"+bill)
	pay := a.call("POST", sp+"/finance/payments", map[string]any{
		"kind": "payment", "branchId": ho, "partyId": sup, "accountId": acct, "date": today(),
		"amount": amount, "mode": "transfer", "reference": instrument, "instrumentNo": instrument,
		"allocations": []map[string]any{{"docId": bill, "amount": amount}},
	}, http.StatusCreated)
	id := pay.P("id").S()
	approve(t, a, sp+"/finance/payments/"+id)
	return id
}

func bankStmt(acct, dmy, desc, ref, deposit string, commit bool) map[string]any {
	return map[string]any{"accountId": acct, "commit": commit,
		"csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + "," + desc + "," + ref + ",," + deposit + "\n"}
}

func bankLine(t *testing.T, payID, acct string) (string, int) {
	t.Helper()
	var entry string
	var line int
	if err := dbPool(t).QueryRow(context.Background(), `
		SELECT e.id::text, l.line_no
		  FROM journal_entries e
		  JOIN journal_lines l ON l.entry_id = e.id
		 WHERE e.source = 'finance.payment' AND e.source_id = $1 AND l.account_id = $2`, payID, acct).Scan(&entry, &line); err != nil {
		t.Fatal(err)
	}
	return entry, line
}

func otherBank(t *testing.T, acct string) string {
	t.Helper()
	var id string
	err := dbPool(t).QueryRow(context.Background(), `
		SELECT id::text FROM accounts
		 WHERE company_id = (SELECT company_id FROM accounts WHERE id = $1)
		   AND group_code = 'cash_bank' AND id <> $1
		   AND system_key IS DISTINCT FROM 'cash'
		 ORDER BY code LIMIT 1`, acct).Scan(&id)
	if err != nil {
		return ""
	}
	return id
}

func auditCount(t *testing.T, acct, action string) int {
	t.Helper()
	var n int
	if err := dbPool(t).QueryRow(context.Background(), `
		SELECT count(*) FROM audit_log WHERE action = $1 AND entity_id = $2`, action, acct).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
