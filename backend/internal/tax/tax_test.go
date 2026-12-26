package tax

import (
	"testing"
	"time"
)

func TestParseFixed(t *testing.T) {
	ok := []struct {
		in    string
		scale int
		want  int64
	}{
		{"12.5", 3, 12500}, {"1,450.00", 2, 145000}, {"0", 2, 0}, {".5", 2, 50}, {"18", 2, 1800}, {"7.5", 2, 750},
	}
	for _, c := range ok {
		if got, err := ParseFixed(c.in, c.scale); err != nil || got != c.want {
			t.Errorf("ParseFixed(%q, %d) = %d, %v; want %d", c.in, c.scale, got, err, c.want)
		}
	}
	for _, in := range []string{"", "-1", "0.125", "1e3", "abc", "12345678901234"} {
		if _, err := ParseFixed(in, 2); err == nil {
			t.Errorf("ParseFixed(%q) should fail", in)
		}
	}
	if got := FormatFixed(12500, 3); got != "12.500" {
		t.Errorf("FormatFixed = %s", got)
	}
	if got := Money(-49); got != "-0.49" {
		t.Errorf("Money(-49) = %s", got)
	}
}

func TestComputeLine(t *testing.T) {
	// 2 x 1,450.00 at 18%, same state: 2,900.00 + 261.00 CGST + 261.00 SGST
	l := ComputeLine(2000, 145000, 0, 1800, true)
	if l.Taxable != 290000 || l.CGST != 26100 || l.SGST != 26100 || l.IGST != 0 || l.Total != 342200 {
		t.Errorf("intra: %+v", l)
	}
	// other state: IGST 522.00
	l = ComputeLine(2000, 145000, 0, 1800, false)
	if l.IGST != 52200 || l.CGST != 0 || l.Total != 342200 {
		t.Errorf("inter: %+v", l)
	}
	// 10% discount
	if l = ComputeLine(2000, 145000, 1000, 1800, true); l.Taxable != 261000 {
		t.Errorf("discount: %+v", l)
	}
	// half a paisa rounds up: 9.99 at 5% gives 24.975 paise each half
	if l = ComputeLine(3000, 333, 0, 500, true); l.Taxable != 999 || l.CGST != 25 || l.SGST != 25 {
		t.Errorf("rounding: %+v", l)
	}
	// fractional quantity: 2.5 kg at 480.00
	if l = ComputeLine(2500, 48000, 0, 500, false); l.Taxable != 120000 || l.IGST != 6000 {
		t.Errorf("fraction: %+v", l)
	}
}

func TestComputeLineVATBeforeGST(t *testing.T) {
	vatDay := time.Date(2017, 6, 30, 0, 0, 0, 0, time.UTC)
	gstDay := time.Date(2017, 7, 1, 0, 0, 0, 0, time.UTC)
	// 2 x 1,450.00 at 18% within the state: VAT 522.00, no SGST split
	l := ComputeLineOn(vatDay, 2000, 145000, 0, 1800, true)
	if l.Taxable != 290000 || l.CGST != 52200 || l.SGST != 0 || l.IGST != 0 || l.Total != 342200 {
		t.Errorf("vat intra: %+v", l)
	}
	l = ComputeLineOn(vatDay, 2000, 145000, 0, 1800, false)
	if l.IGST != 52200 || l.CGST != 0 || l.SGST != 0 || l.Total != 342200 {
		t.Errorf("cst inter: %+v", l)
	}
	l = ComputeLineOn(gstDay, 2000, 145000, 0, 1800, true)
	if l.CGST != 26100 || l.SGST != 26100 || l.IGST != 0 {
		t.Errorf("gst from 1 July 2017: %+v", l)
	}
}

func TestTotalsRoundToRupee(t *testing.T) {
	// 9.99 + 0.25 + 0.25 = 10.49, so 10.00 with -0.49 round off
	tot := ComputeTotals([]Line{ComputeLine(3000, 333, 0, 500, true)})
	if tot.Subtotal != 999 || tot.Total != 1000 || tot.RoundOff != -49 {
		t.Errorf("gross 10.49: %+v", tot)
	}
	tot = ComputeTotals([]Line{{Taxable: 10049, Total: 10049}})
	if tot.Total != 10000 || tot.RoundOff != -49 {
		t.Errorf("down: %+v", tot)
	}
	tot = ComputeTotals([]Line{{Taxable: 10050, Total: 10050}})
	if tot.Total != 10100 || tot.RoundOff != 50 {
		t.Errorf("half: %+v", tot)
	}
}

func TestReverseCharge(t *testing.T) {
	// 1,000.40 taxable at 18% IGST under reverse charge: 180.07 GST is recorded, the supplier
	// is owed 1,000.00 after round off
	tot := ComputeTotalsRC([]Line{ComputeLine(1000, 100040, 0, 1800, false)}, true)
	if tot.Subtotal != 100040 || tot.IGST != 18007 || tot.Total != 100000 || tot.RoundOff != -40 {
		t.Errorf("reverse charge: %+v", tot)
	}
	if tot.Tax() != 18007 {
		t.Errorf("tax: %d", tot.Tax())
	}
}

func TestFiscalYear(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse(DateLayout, s); return v }
	cases := map[string]string{"2026-12-12": "2627", "2027-03-31": "2627", "2027-04-01": "2728", "2000-01-15": "9900"}
	for in, want := range cases {
		if got := FiscalYear(d(in), 4); got != want {
			t.Errorf("FiscalYear(%s) = %s, want %s", in, got, want)
		}
	}
	if got := FiscalYear(d("2026-05-05"), 1); got != "2026" {
		t.Errorf("calendar year: %s", got)
	}
}

func TestGSTIN(t *testing.T) {
	for _, g := range []string{"27AAKFS4521M1Z2", "07AAICN5566R1Z1"} {
		if !GSTINPattern.MatchString(g) {
			t.Errorf("%s should be valid", g)
		}
	}
	for _, g := range []string{"27AAKFS4521M1X2", "2AAKFS4521M1Z2", "27aakfs4521m1z2"} {
		if GSTINPattern.MatchString(g) {
			t.Errorf("%s should be invalid", g)
		}
	}
	if GSTINProblem("27AAKFS4521M1ZT") != "" {
		t.Errorf("valid check character refused: %s", GSTINProblem("27AAKFS4521M1ZT"))
	}
	if GSTINProblem("27AAKFS4521M1Z2") == "" {
		t.Error("wrong check character accepted")
	}
}

func TestHSNKindProblem(t *testing.T) {
	if HSNKindProblem("service", "9983") != "" || HSNKindProblem("goods", "1001") != "" {
		t.Fatal("matching HSN or SAC refused")
	}
	if HSNKindProblem("service", "1001") == "" || HSNKindProblem("goods", "9983") == "" {
		t.Fatal("HSN and SAC mismatch accepted")
	}
}

func TestBranchState(t *testing.T) {
	if got := BranchState("Maharashtra", ""); got != "27" {
		t.Errorf("by name: %s", got)
	}
	if got := BranchState("", "24AAKFS4521M1Z2"); got != "24" {
		t.Errorf("by GSTIN: %s", got)
	}
	if got := BranchState("Nowhere", "XX"); got != "" {
		t.Errorf("unknown: %s", got)
	}
	if got := BranchTaxState("", "29AAKFS4521M1Z2", "27AAKFS4521M1Z2"); got != "29" {
		t.Errorf("branch GSTIN: %s", got)
	}
	if got := BranchTaxState("Maharashtra", "", "24AAKFS4521M1Z2"); got != "27" {
		t.Errorf("address before company GSTIN: %s", got)
	}
	if !ValidRate(1800) || !ValidRate(4000) || ValidRate(1700) || ValidRate(600) || ValidRate(750) || ValidRate(100) {
		t.Error("ValidRate")
	}
}

func TestRupees(t *testing.T) {
	for v, want := range map[int64]string{0: "₹0.00", 5: "₹0.05", 99900: "₹999.00", 123456700: "₹12,34,567.00", -250000000: "-₹25,00,000.00"} {
		if got := Rupees(v); got != want {
			t.Errorf("Rupees(%d) = %q, want %q", v, got, want)
		}
	}
}

// DUET-FIX 06: report dates run to today in Indian time, and the day turns at IST midnight.
func TestReportDateCap(t *testing.T) {
	before := time.Date(2026, 12, 26, 18, 29, 59, 0, time.UTC) // 23:59:59 IST on 26 Dec
	after := before.Add(time.Second)                           // 00:00:00 IST on 27 Dec
	if got := TodayAt(before).Format(DateLayout); got != "2026-12-26" {
		t.Fatalf("before IST midnight: %s", got)
	}
	if got := TodayAt(after).Format(DateLayout); got != "2026-12-27" {
		t.Fatalf("after IST midnight: %s", got)
	}
	cases := []struct {
		in    string
		today time.Time
		ok    bool
	}{
		{"2026-12-26", TodayAt(before), true},
		{"2026-12-27", TodayAt(before), false}, // tomorrow, one second before midnight
		{"2026-12-27", TodayAt(after), true},   // today again, one second later
		{"2025-04-01", TodayAt(before), true},  // history stays readable
		{"26-12-2026", TodayAt(before), false},
	}
	for _, c := range cases {
		_, msg := ParseReportDate(c.in, c.today)
		if (msg == "") != c.ok {
			t.Fatalf("%s on %s: %q", c.in, c.today.Format(DateLayout), msg)
		}
	}
}
