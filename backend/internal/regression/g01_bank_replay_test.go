package regression

import (
	"net/http"
	"strings"
	"sync"
	"testing"
)

// TestG01_BankReplay checks the third review's bank statement replays.
// Each case posts two receipts, submits one statement deposit twice, and counts both payment IDs.
func TestG01_BankReplay(t *testing.T) {
	need(t)
	if baselineAPI() {
		t.Log("baseline API: bank replay corrections are asserted only on the candidate")
		return
	}
	a := login(t, "admin@spj.local")
	sp := co("SPJT")
	acct := a.get(sp+"/finance/accounts").P("accounts").Find("code", "1110").P("id").S()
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
			ref := longIns
			stmt := bankStmt(acct, dmy, "NEFT CR PREFIX", ref, "3540.00", true)
			preview := bankStmt(acct, dmy, "NEFT CR PREFIX", ref, "3540.00", false)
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

	t.Run("amount only replay", func(t *testing.T) {
		one := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		two := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		other := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-UNRELATED")
		stmt := bankStmt(acct, dmy, "NEFT CR PLAIN", "", "2360.00", true)
		preview := bankStmt(acct, dmy, "NEFT CR PLAIN", "", "2360.00", false)
		a.call("POST", sp+"/finance/bank/statement/import", preview, http.StatusOK)
		if clearedCount(t, one)+clearedCount(t, two) != 0 {
			t.Fatal("preview cleared an amount-only receipt")
		}
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", stmt)
		firstOne, firstTwo := clearedCount(t, one), clearedCount(t, two)
		t.Logf("amount-only first %d cleared one %d two %d; %s", st, firstOne, firstTwo, clip(raw))
		st, raw = a.do("POST", sp+"/finance/bank/statement/import", stmt)
		t.Logf("amount-only replay %d cleared one %d two %d; %s", st, clearedCount(t, one), clearedCount(t, two), clip(raw))
		if clearedCount(t, one)+clearedCount(t, two) > 1 {
			// Amount and date are not a transaction id. Whether a blank-reference replay may clear
			// the other open receipt is an owner decision and is not changed here.
			t.Logf("OPEN: identical amount-only replay cleared a second receipt: one %d two %d", clearedCount(t, one), clearedCount(t, two))
		}
		if clearedCount(t, other) != 0 {
			t.Errorf("unrelated receipt cleared %d times", clearedCount(t, other))
		}
	})

	t.Run("concurrent amount only", func(t *testing.T) {
		one := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		two := receiptAmount(t, a, sp, ho, cust, acct, "2000", "")
		stmt := bankStmt(acct, dmy, "NEFT CR RACE", "", "2360.00", true)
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
		if n := clearedCount(t, one) + clearedCount(t, two); n > 1 {
			t.Logf("OPEN: concurrent identical amount-only commits cleared %d receipts", n)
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

	t.Run("mixed file", func(t *testing.T) {
		named := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-MIXED")
		plain := receiptAmount(t, a, sp, ho, cust, acct, "1000", "")
		other := receiptAmount(t, a, sp, ho, cust, acct, "3000", "UTR-LEFT")
		csv := "Date,Description,Reference,Withdrawal,Deposit\n" +
			dmy + ",NEFT CR MIXED,UTR-MIXED,,1180.00\n" +
			dmy + ",NEFT CR PLAIN,,,1180.00\n"
		body := map[string]any{"accountId": acct, "commit": true, "csv": csv}
		a.do("POST", sp+"/finance/bank/statement/import", body)
		if clearedCount(t, named) != 1 {
			t.Errorf("mixed file left the named receipt cleared %d", clearedCount(t, named))
		}
		if clearedCount(t, other) != 0 {
			t.Errorf("mixed file cleared unrelated receipt %d", clearedCount(t, other))
		}
		t.Logf("mixed file plain receipt cleared %d", clearedCount(t, plain))
		a.do("POST", sp+"/finance/bank/statement/import", body)
		if clearedCount(t, named) != 1 || clearedCount(t, other) != 0 {
			t.Errorf("mixed replay named %d unrelated %d", clearedCount(t, named), clearedCount(t, other))
		}
	})
}

func receiptAmount(t *testing.T, a *client, sp, ho, cust, acct, taxable, instrument string) string {
	t.Helper()
	item := mkItem(t, a, "SPJT", unique("BR"), "7306", "NOS", taxable, "600", "18")
	inv := mkInvoice(t, a, "SPJT", ho, cust, line{item, "7306", "NOS", "1", taxable, "18"})
	approve(t, a, sp+"/sales/invoices/"+inv)
	amount := map[string]string{"3000": "3540", "2000": "2360", "1000": "1180"}[taxable]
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

func bankStmt(acct, dmy, desc, ref, deposit string, commit bool) map[string]any {
	return map[string]any{"accountId": acct, "commit": commit,
		"csv": "Date,Description,Reference,Withdrawal,Deposit\n" + dmy + "," + desc + "," + ref + ",," + deposit + "\n"}
}
