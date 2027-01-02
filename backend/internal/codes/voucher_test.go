package codes

import (
	"strings"
	"testing"
	"time"

	"spjerp/internal/tax"
)

func TestFormatVoucher(t *testing.T) {
	got, err := FormatVoucher("HOMB", "JV", "2627", 1)
	if err != nil || got != "HOMBJV2627000001" || len(got) != 16 {
		t.Fatalf("got %q %v", got, err)
	}
	for _, serial := range []int{1, 10, 1000, 100000, 999999} {
		got, err := FormatVoucher("HOMB", "SI", "2627", serial)
		if err != nil || len(got) != 16 {
			t.Fatalf("serial %d: %q %v", serial, got, err)
		}
	}
	if _, err := FormatVoucher("HOMB", "SI", "2627", 1000000); err == nil {
		t.Fatal("overflow was formatted")
	}
	if _, err := FormatVoucher("HOME", "SI", "2627", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := FormatVoucher("HOMBX", "SI", "2627", 1); err == nil {
		t.Fatal("a 5-character branch was accepted")
	}
	if _, err := FormatVoucher("HOMB", "XX", "2627", 1); err == nil {
		t.Fatal("an unknown type was accepted")
	}
	seen := map[string]bool{}
	for code := range VoucherTypes {
		if seen[code] || len(code) != 2 {
			t.Fatalf("registry collision or width: %s", code)
		}
		seen[code] = true
	}
	if !VoucherNearExhaustion(999000) || VoucherExhausted(999999) || !VoucherExhausted(1000000) {
		t.Fatal("exhaustion bounds")
	}
}

func TestVoucherFiscalYearBoundary(t *testing.T) {
	before := time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)
	after := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	if tax.FiscalYear(before, 4) != "2627" || tax.FiscalYear(after, 4) != "2728" {
		t.Fatalf("fy %s %s", tax.FiscalYear(before, 4), tax.FiscalYear(after, 4))
	}
	a, _ := FormatVoucher("HOMB", "SI", tax.FiscalYear(before, 4), 9999)
	b, _ := FormatVoucher("HOMB", "SI", tax.FiscalYear(after, 4), 1)
	if a == b || a[6:10] != "2627" || b[6:10] != "2728" {
		t.Fatalf("%s %s", a, b)
	}
}

func TestIssueNumberFromTheStart(t *testing.T) {
	day := time.Date(2008, 4, 1, 0, 0, 0, 0, time.UTC)
	got, err := IssueNumber("HOMB", "SI", "0809", 1, day, "HOMB/0809/0001")
	if err != nil || got != "HOMBSI0809000001" {
		t.Fatalf("2008 issue: %q %v", got, err)
	}
	got, err = IssueNumber("MH3", "TI", "2627", 1, day, "MH3/TI/2627/0001")
	if err != nil || got != "MH3/TI/2627/0001" {
		t.Fatalf("legacy branch: %q %v", got, err)
	}
	got, err = IssueNumber("CO", "JV", "2627", 1, day, "CO/JV/2627/0001")
	if err != nil || got != "CO/JV/2627/0001" {
		t.Fatalf("company common: %q %v", got, err)
	}
	for _, typ := range []string{"WR", "GP", "LC", "PK", "WA"} {
		got, err = IssueNumber("DIBR", typ, "2627", 1, day, "DIBR/"+typ+"/2627/1")
		if err != nil || got != "DIBR"+typ+"2627000001" {
			t.Fatalf("CNF %s: %q %v", typ, got, err)
		}
	}
	if _, err := IssueNumber("HOMB", "SI", "2627", 1000000, day, "HOMB/2627/1000000"); err == nil {
		t.Fatal("overflow was issued")
	}
}

func TestRewriteLegacy(t *testing.T) {
	cases := map[string]string{
		"HOMB/2627/0001":     "HOMBSI2627000001",
		"HOMB/CN/2627/0001":  "HOMBCN2627000001",
		"HOMB/DN/2627/0001":  "HOMBDN2627000001",
		"HOMB/TI/2627/0001":  "HOMBTI2627000001",
		"HOMB/ST/2627/0001":  "HOMBST2627000001",
		"HOMB/PB/2627/0001":  "HOMBPI2627000001",
		"HOMB/GRN/2627/0001": "HOMBGR2627000001",
		"HOMB/RV/2627/0001":  "HOMBRC2627000001",
		"HOMB/PV/2627/0001":  "HOMBPY2627000001",
		"HOMB/JV/2627/0001":  "HOMBJV2627000001",
		"HOMB/C2627/00001":   "HOMBPS2627000001",
		"HOMB/R2627/00001":   "HOMBPR2627000001",
		"HOMB/S2627/0001":    "HOMBSE2627000001",
		"HOMB/YE/2627":       "HOMBYE2627000001",
		"DIBR/WR/2627/1":     "DIBRWR2627000001",
		"DIBR/GP/2627/1":     "DIBRGP2627000001",
		"DIBR/LC/2627/1":     "DIBRLC2627000001",
		"DIBR/PK/2627/1":     "DIBRPK2627000001",
		"DIBR/WA/2627/1":     "DIBRWA2627000001",
		"HOMB/2627/10000":    "HOMBSI2627010000",
	}
	for old, want := range cases {
		got, ok := RewriteLegacy(old)
		if !ok || got != want {
			t.Fatalf("%s: %q %v", old, got, ok)
		}
	}
	if _, ok := RewriteLegacy("MH3/TI/2627/0001"); ok {
		t.Fatal("legacy three-character branch was rewritten")
	}
	if got, ok := RewriteLegacy("HOMBSI2627000001"); ok || got != "HOMBSI2627000001" {
		t.Fatalf("already new: %q %v", got, ok)
	}
}

func TestPreflightRewrite(t *testing.T) {
	if issues := PreflightRewrite([]string{"HOMB/2627/0001", "HOMBSI2627000002"}); len(issues) != 0 {
		t.Fatalf("clean set: %+v", issues)
	}
	issues := PreflightRewrite([]string{"HOMB/2627/0001", "HOMBSI2627000001"})
	if len(issues) == 0 {
		t.Fatal("a rewrite onto a stored number was not reported")
	}
	issues = PreflightRewrite([]string{"HOMB/2627/0000"})
	if len(issues) == 0 || issues[0].Problem == "" {
		t.Fatal("serial zero was not reported")
	}
	issues = PreflightRewrite([]string{"0ABCSI2627000001"})
	if len(issues) == 0 || !strings.Contains(issues[0].Problem, "leading zero") {
		t.Fatalf("formatted leading zero: %+v", issues)
	}
	issues = PreflightRewrite([]string{"HOMBSI2627000000"})
	if len(issues) == 0 || !strings.Contains(issues[0].Problem, "serial zero") {
		t.Fatalf("formatted serial zero: %+v", issues)
	}
	issues = PreflightRewrite([]string{"HOMB/2627/1000000"})
	if len(issues) == 0 || !strings.Contains(issues[0].Problem, "overflow") {
		t.Fatalf("legacy overflow: %+v", issues)
	}
	issues = PreflightRewrite([]string{"HOMBSI2627000001", "HOMBSI2627000001"})
	if len(issues) == 0 || !strings.Contains(issues[0].Problem, "collision") {
		t.Fatalf("stored collision: %+v", issues)
	}
	if issues := PreflightRewrite([]string{"HOMBSI2627000001", "HOMB/2627/0002"}); len(issues) != 0 {
		t.Fatalf("clean formatted and legacy: %+v", issues)
	}
}

func TestCurrentNoteNumbersAreSeventeen(t *testing.T) {
	if len("HOMB/CN/2627/0001") != 17 || len("HOMB/DN/2627/0001") != 17 {
		t.Fatal("current note numbers")
	}
	if len("HOMB/2627/9999") != 14 || len("HOMB/2627/10000") != 15 {
		t.Fatal("current invoice width grows past 9999")
	}
}

// DUET-FIX 13: a branch code may start with 0, so its 16-character numbers do too, which the GST
// portal refuses. The preflight names such a branch; the code rule and the format are unchanged.
func TestEDocumentNoteForLeadingZero(t *testing.T) {
	n, err := FormatVoucher("0ABC", "SI", "2627", 1)
	if err != nil || n != "0ABCSI2627000001" {
		t.Fatalf("a code starting with 0 still formats as before: %q %v", n, err)
	}
	if note := EDocumentNote("0abc"); !strings.Contains(note, "0ABC") || !strings.Contains(note, "owner's written choice") {
		t.Fatalf("note: %q", note)
	}
	for _, ok := range []string{"HOMB", "A0BC", "1ABC", "LONGCODE", ""} {
		if note := EDocumentNote(ok); note != "" {
			t.Fatalf("%q got a note: %q", ok, note)
		}
	}
}
