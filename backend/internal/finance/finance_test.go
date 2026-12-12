package finance

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/tax"
)

func voucher(lines ...journalLineInput) *journalInput {
	return &journalInput{BranchID: uuid.New(), Date: tax.Today().Format(tax.DateLayout), Narration: "Rent for the month", Lines: lines}
}

func line(debit, credit string) journalLineInput {
	return journalLineInput{AccountID: uuid.New(), Debit: tax.Dec(debit), Credit: tax.Dec(credit)}
}

func TestParseJournal(t *testing.T) {
	p, f := parseJournal(voucher(line("45000", ""), line("", "45000.00")))
	if len(f) > 0 {
		t.Fatalf("balanced voucher refused: %v", f)
	}
	if p.total != 4500000 {
		t.Fatalf("total = %d paise, want 4500000", p.total)
	}

	cases := []struct {
		name  string
		in    *journalInput
		field string
		want  string
	}{
		{"unbalanced", voucher(line("100", ""), line("", "99.50")), "lines", "differ by 0.50"},
		{"one line", voucher(line("100", "")), "lines", "at least two lines"},
		{"both sides", voucher(line("100", "100"), line("", "100")), "lines.0.credit", "not both"},
		{"empty line", voucher(line("", ""), line("", "100")), "lines.0.debit", "debit or a credit"},
		{"negative", voucher(line("-5", ""), line("", "5")), "lines.0.debit", "amount"},
		{"three decimals", voucher(line("1.005", ""), line("", "1.005")), "lines.0.debit", "2 decimals"},
	}
	for _, c := range cases {
		_, f := parseJournal(c.in)
		if !strings.Contains(f[c.field], c.want) {
			t.Errorf("%s: %s = %q, want it to mention %q (all: %v)", c.name, c.field, f[c.field], c.want, f)
		}
	}

	in := voucher(line("1", ""), line("", "1"))
	in.Narration = " "
	in.BranchID = uuid.Nil
	in.Date = "12/04/2026"
	_, f = parseJournal(in)
	for _, k := range []string{"narration", "branchId", "date"} {
		if f[k] == "" {
			t.Errorf("%s not checked: %v", k, f)
		}
	}
}

func acct(code, group, nature string, dr, cr int64) account {
	return account{ID: uuid.New(), Code: code, Name: code, Group: group, Nature: nature, dr: dr, cr: cr}
}

// The books of a small trader: capital in, stock bought on credit, half of it sold for cash.
func sampleBooks() []account {
	return []account{
		acct("1110", "cash_bank", "asset", 100000+59000, 0),
		acct("1300", "stock", "asset", 40000, 20000),
		acct("1400", "tax_assets", "asset", 7200, 0),
		acct("2100", "payables", "liability", 0, 47200),
		acct("2200", "tax_liabilities", "liability", 0, 9000),
		acct("3000", "capital", "equity", 0, 100000),
		acct("4000", "sales", "income", 0, 50000),
		acct("5000", "direct_expenses", "expense", 20000, 0),
		acct("5200", "indirect_expenses", "expense", 0, 0),
	}
}

func TestStatements(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	tb := buildTrialBalance(sampleBooks(), day)
	if !tb.Balanced || tb.Debit != "2062.00" {
		t.Fatalf("trial balance: debit %s credit %s balanced %v", tb.Debit, tb.Credit, tb.Balanced)
	}
	p := buildProfitLoss(sampleBooks(), day.AddDate(0, -8, 0), day)
	if p.GrossProfit != "300.00" || p.NetProfit != "300.00" {
		t.Fatalf("profit and loss: gross %s net %s", p.GrossProfit, p.NetProfit)
	}
	if len(p.Expenses) != 0 {
		t.Fatalf("accounts at zero should be left out: %+v", p.Expenses)
	}
	b := buildBalanceSheet(sampleBooks(), day)
	if !b.Balanced || b.TotalAssets != "1862.00" || b.ProfitToDate != "300.00" {
		t.Fatalf("balance sheet: assets %s equity+liabilities %s profit %s", b.TotalAssets, b.TotalEquityLiab, b.ProfitToDate)
	}
}
