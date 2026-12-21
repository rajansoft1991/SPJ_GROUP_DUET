package regression

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestG01_BankReferenceIdentity checks that statement matching keeps the full
// cheque or UTR. A slash suffix, a letters-only instrument, or a second named
// instrument must not clear a shorter or competing receipt.
func TestG01_BankReferenceIdentity(t *testing.T) {
	need(t)
	if baselineAPI() {
		t.Log("baseline API: reference identity is asserted only on the candidate")
		return
	}
	a := login(t, "admin@spj.local")
	sp := co("SPJT")
	acct := a.get(sp+"/finance/accounts").P("accounts").Find("code", "1110").P("id").S()
	ho := br("SPJT", "HO")
	cust := mkCustomer(t, a, "SPJT", "27")
	d := strings.Split(today(), "-")
	dmy := d[2] + "-" + d[1] + "-" + d[0]

	assertOpen := func(t *testing.T, ids ...string) {
		t.Helper()
		for _, id := range ids {
			if clearedCount(t, id) != 0 {
				t.Errorf("payment %s cleared %d, want 0", id, clearedCount(t, id))
			}
		}
	}
	previewCommitReplay := func(t *testing.T, desc, ref string, wantMatch string, stayOpen ...string) {
		t.Helper()
		before := auditCount(t, acct, "finance.bank_statement_matched")
		preview := a.call("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, desc, ref, "1180.00", false), http.StatusOK)
		assertOpen(t, stayOpen...)
		if wantMatch == "" {
			if preview.P("matched").S() != "0" || preview.P("rows").Arr()[0].P("match").S() != "" {
				t.Errorf("preview matched %s want none: %s", preview.P("matched").S(), preview.P("rows").S())
			}
			st, raw := a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, desc, ref, "1180.00", true))
			assertOpen(t, stayOpen...)
			if auditCount(t, acct, "finance.bank_statement_matched") != before {
				t.Errorf("unmatched commit wrote an audit; answer %d %s", st, clip(raw))
			}
			st, raw = a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, desc, ref, "1180.00", true))
			assertOpen(t, stayOpen...)
			if auditCount(t, acct, "finance.bank_statement_matched") != before {
				t.Errorf("unmatched replay wrote an audit; answer %d %s", st, clip(raw))
			}
			return
		}
		got := preview.P("rows").Arr()[0].P("match.entryId").S()
		wantEntry, _ := bankLine(t, wantMatch, acct)
		if preview.P("matched").S() != "1" || got != wantEntry {
			t.Errorf("preview matched %s entry %s want %s: %s", preview.P("matched").S(), got, wantEntry, preview.P("rows").S())
		}
		done := a.call("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, desc, ref, "1180.00", true), http.StatusOK)
		if done.P("matched").S() != "1" || clearedCount(t, wantMatch) != 1 {
			t.Errorf("commit matched %s cleared %d: %s", done.P("matched").S(), clearedCount(t, wantMatch), done.S())
		}
		assertOpen(t, stayOpen...)
		if auditCount(t, acct, "finance.bank_statement_matched") != before+1 {
			t.Errorf("commit audit %d want %d", auditCount(t, acct, "finance.bank_statement_matched"), before+1)
		}
		st, raw := a.do("POST", sp+"/finance/bank/statement/import", bankStmt(acct, dmy, desc, ref, "1180.00", true))
		if clearedCount(t, wantMatch) != 1 {
			t.Errorf("replay cleared winner %d; answer %d %s", clearedCount(t, wantMatch), st, clip(raw))
		}
		assertOpen(t, stayOpen...)
		if auditCount(t, acct, "finance.bank_statement_matched") != before+1 {
			t.Errorf("replay audit %d want %d", auditCount(t, acct, "finance.bank_statement_matched"), before+1)
		}
	}

	t.Run("slash suffix both orders", func(t *testing.T) {
		for _, order := range [][2]string{{"long", "short"}, {"short", "long"}} {
			tag := identityTag("DL")
			longIns, shortIns := "UTR-"+tag+"/01", "UTR-"+tag
			var longID, shortID string
			if order[0] == "long" {
				longID = receiptAmount(t, a, sp, ho, cust, acct, "1000", longIns)
				shortID = receiptAmount(t, a, sp, ho, cust, acct, "1000", shortIns)
			} else {
				shortID = receiptAmount(t, a, sp, ho, cust, acct, "1000", shortIns)
				longID = receiptAmount(t, a, sp, ho, cust, acct, "1000", longIns)
			}
			previewCommitReplay(t, "NEFT CR SLASH", longIns, longID, shortID)
		}
	})

	t.Run("numeric slash suffix both orders", func(t *testing.T) {
		for _, order := range [][2]string{{"long", "short"}, {"short", "long"}} {
			digits := identityDigits()
			longIns, shortIns := digits+"/07", digits
			var longID, shortID string
			if order[0] == "long" {
				longID = receiptAmount(t, a, sp, ho, cust, acct, "1000", longIns)
				shortID = receiptAmount(t, a, sp, ho, cust, acct, "1000", shortIns)
			} else {
				shortID = receiptAmount(t, a, sp, ho, cust, acct, "1000", shortIns)
				longID = receiptAmount(t, a, sp, ho, cust, acct, "1000", longIns)
			}
			previewCommitReplay(t, "NEFT CR NUM", longIns, longID, shortID)
		}
	})

	t.Run("only the shorter receipt stays pending", func(t *testing.T) {
		tag := identityTag("SH")
		shortID := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-"+tag)
		previewCommitReplay(t, "NEFT CR SHORT", "UTR-"+tag+"/01", "", shortID)

		digits := identityDigits()
		numShort := receiptAmount(t, a, sp, ho, cust, acct, "1000", digits)
		previewCommitReplay(t, "NEFT CR NSHORT", digits+"/07", "", numShort)
	})

	t.Run("letters-only competing reference clears neither", func(t *testing.T) {
		blue := "UTR-" + identityLetters("BL")
		green := "UTR-" + identityLetters("GR") + "5"
		for _, order := range [][2]string{{blue, green}, {green, blue}} {
			first := receiptAmount(t, a, sp, ho, cust, acct, "1000", order[0])
			second := receiptAmount(t, a, sp, ho, cust, acct, "1000", order[1])
			previewCommitReplay(t, "NEFT CR LETTERS", blue+" "+green, "", first, second)
		}
	})

	t.Run("description names a different letters-only instrument", func(t *testing.T) {
		gold := "UTR-" + identityLetters("GD")
		yellow := "UTR-" + identityLetters("YL") + "23"
		goldID := receiptAmount(t, a, sp, ho, cust, acct, "1000", gold)
		yellowID := receiptAmount(t, a, sp, ho, cust, acct, "1000", yellow)
		previewCommitReplay(t, "NEFT "+gold+" CREDIT", yellow, "", goldID, yellowID)
	})

	t.Run("supported wrapper keeps the longer instrument", func(t *testing.T) {
		tag := identityTag("CY")
		shortIns, longIns := "UTR-"+tag, "UTR-"+tag+"1"
		shortID := receiptAmount(t, a, sp, ho, cust, acct, "1000", shortIns)
		longID := receiptAmount(t, a, sp, ho, cust, acct, "1000", longIns)
		previewCommitReplay(t, "NEFT CR WRAP", "NEFT/"+shortIns, shortID, longID)

		tag = identityTag("WR")
		full := "UTR-" + tag + "/01"
		short := "UTR-" + tag
		fullID := receiptAmount(t, a, sp, ho, cust, acct, "1000", full)
		shortID = receiptAmount(t, a, sp, ho, cust, acct, "1000", short)
		previewCommitReplay(t, "NEFT CR WRAP", "NEFT/"+full, fullID, shortID)
	})

	t.Run("unknown wrapper and extra separator stay pending", func(t *testing.T) {
		tag := identityTag("UK")
		id := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-"+tag)
		previewCommitReplay(t, "NEFT CR UNKNOWN", "BANKREF/UTR-"+tag, "", id)
		previewCommitReplay(t, "NEFT CR EXTRA", "UTR-"+tag+"/99", "", id)
		previewCommitReplay(t, "NEFT CR SEP", "UTR-"+tag+"-99", "", id)
	})

	t.Run("exact shorter reference still matches the shorter receipt", func(t *testing.T) {
		tag := identityTag("EX")
		shortID := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-"+tag)
		longID := receiptAmount(t, a, sp, ho, cust, acct, "1000", "UTR-"+tag+"/01")
		previewCommitReplay(t, "NEFT CR EXACT SHORT", "UTR-"+tag, shortID, longID)
	})
}

func identityTag(prefix string) string {
	return prefix + strings.ToUpper(strings.ReplaceAll(uuid.NewString()[:6], "-", ""))
}

func identityLetters(prefix string) string {
	raw := strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", ""))
	var b strings.Builder
	b.WriteString(prefix)
	for _, r := range raw {
		if r >= 'A' && r <= 'F' {
			b.WriteRune(r)
		}
		if b.Len() >= len(prefix)+6 {
			break
		}
	}
	for b.Len() < len(prefix)+6 {
		b.WriteByte('X')
	}
	return b.String()
}

func identityDigits() string {
	raw := strings.ReplaceAll(uuid.NewString(), "-", "")
	var b strings.Builder
	b.WriteString("67")
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
		if b.Len() >= 8 {
			break
		}
	}
	for b.Len() < 8 {
		b.WriteByte('1')
	}
	return b.String()
}
