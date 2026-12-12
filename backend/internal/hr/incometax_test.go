package hr

import "testing"

func TestAnnualTaxNewRegime(t *testing.T) {
	cases := []struct {
		salary, want int64 // rupees
	}{
		{1275000, 0},       // taxable 12,00,000: rebate covers it
		{1285000, 10400},   // taxable 12,10,000: marginal relief caps tax at 10,000, plus cess
		{2000000, 192400},  // taxable 19,25,000: 1,85,000 plus 4% cess
		{6075000, 1578720}, // taxable 60,00,000: 10% surcharge
		{5085000, 1133600}, // taxable 50,10,000: surcharge limited by marginal relief
	}
	for _, c := range cases {
		got := AnnualTax(2026, RegimeNew, rs(c.salary), 0)
		if got.Annual != rs(c.want) {
			t.Errorf("salary %d: tax %d, want %d (%+v)", c.salary, got.Annual/100, c.want, got)
		}
	}
	if got := AnnualTax(2026, RegimeNew, rs(1000000), rs(500000)); got.Deductions != 0 || got.Taxable != rs(925000) {
		t.Errorf("new regime must ignore deductions: %+v", got)
	}
}

func TestAnnualTaxOldRegime(t *testing.T) {
	// 10,00,000 less 50,000 standard and 1,52,500 declared and PT: 7,97,500 taxable.
	got := AnnualTax(2026, RegimeOld, rs(1000000), rs(152500))
	if got.Taxable != rs(797500) || got.Annual != rs(74880) {
		t.Fatalf("%+v", got)
	}
	if got := AnnualTax(2026, RegimeOld, rs(550000), 0); got.Annual != 0 {
		t.Fatalf("5,00,000 taxable is under the rebate: %+v", got)
	}
}

func TestPTJharkhandAndBihar(t *testing.T) {
	st := DefaultSettings()
	jh := Structure{Basic: rs(30000), HRA: rs(10000), PT: true, State: "20", Regime: RegimeFixed, Joining: date("2025-01-01")}
	// Jharkhand: yearly 4,80,000 falls in 3-5 lakh: 1,200 a year, 100 a month.
	if p := Compute(st, jh, date("2026-11-01"), Days{}, 0, 0, YearToDate{}); p.PT != rs(100) || p.PTState != "20" {
		t.Fatalf("jharkhand pt %d state %q", p.PT, p.PTState)
	}
	jh.Basic = rs(70000) // 9,60,000 a year: 2,100, 175 a month
	if p := Compute(st, jh, date("2026-11-01"), Days{}, 0, 0, YearToDate{}); p.PT != rs(175) {
		t.Fatalf("jharkhand pt %d", p.PT)
	}
	br := Structure{Basic: rs(30000), HRA: rs(10000), PT: true, State: "10", Regime: RegimeFixed, Joining: date("2025-01-01")}
	// Bihar: 4,80,000 a year pays 1,000: 83 a month, March takes the 87 left.
	if p := Compute(st, br, date("2026-11-01"), Days{}, 0, 0, YearToDate{}); p.PT != rs(83) {
		t.Fatalf("bihar pt %d", p.PT)
	}
	if p := Compute(st, br, date("2027-03-01"), Days{}, 0, 0, YearToDate{}); p.PT != rs(87) {
		t.Fatalf("bihar march pt %d", p.PT)
	}
	br.Basic = rs(10000) // 2,40,000 a year: nil
	if p := Compute(st, br, date("2026-11-01"), Days{}, 0, 0, YearToDate{}); p.PT != 0 {
		t.Fatalf("bihar nil slab pt %d", p.PT)
	}
	// Taken once a year, in November.
	st.PTRules[1].Schedule, st.PTRules[1].Month = ScheduleOnce, 11
	br.Basic = rs(50000) // 7,20,000: 2,000
	if p := Compute(st, br, date("2026-11-01"), Days{}, 0, 0, YearToDate{}); p.PT != rs(2000) {
		t.Fatalf("bihar once pt %d", p.PT)
	}
	if p := Compute(st, br, date("2026-12-01"), Days{}, 0, 0, YearToDate{}); p.PT != 0 {
		t.Fatalf("bihar once december pt %d", p.PT)
	}
	// A state with no rule deducts nothing and says so.
	up := Structure{Basic: rs(30000), PT: true, State: "09", Regime: RegimeFixed, Joining: date("2025-01-01")}
	if p := Compute(st, up, date("2026-11-01"), Days{}, 0, 0, YearToDate{}); p.PT != 0 || !p.PTMissing {
		t.Fatalf("no rule: pt %d missing %v", p.PT, p.PTMissing)
	}
}

func TestTDSUnderNewRegime(t *testing.T) {
	st := DefaultSettings()
	s := Structure{Basic: rs(100000), HRA: rs(40000), Special: rs(10000), State: "20", Regime: RegimeNew, Joining: date("2024-06-01")}
	// 18,00,000 a year: 1,50,800 tax, 12,567 a month in April.
	p := Compute(st, s, date("2026-04-01"), Days{}, 0, 0, YearToDate{})
	if p.Tax == nil || p.Tax.Annual != rs(150800) || p.TDS != rs(12567) || p.Tax.MonthsLeft != 11 {
		t.Fatalf("tds %d calc %+v", p.TDS, p.Tax)
	}
	// In January, after nine months at 12,567: the 37,697 left over three months.
	p = Compute(st, s, date("2027-01-01"), Days{}, 0, 0, YearToDate{Gross: rs(150000 * 9), TDS: rs(12567 * 9)})
	if p.TDS != rs(12566) || p.Tax.MonthsLeft != 2 {
		t.Fatalf("january tds %d calc %+v", p.TDS, p.Tax)
	}
	// Joining in the year: a previous employer's salary and TDS count, and only months employed.
	s.Joining = date("2026-10-01")
	s.PrevSalary, s.PrevTDS = rs(900000), rs(50000)
	p = Compute(st, s, date("2026-10-01"), Days{}, 0, 0, YearToDate{})
	// 9,00,000 + 6 x 1,50,000 = 18,00,000: 1,50,800, less 50,000 paid, over 6 months.
	if p.Tax.Salary != rs(1800000) || p.Tax.Paid != rs(50000) || p.TDS != rs(16800) {
		t.Fatalf("joiner tds %d calc %+v", p.TDS, p.Tax)
	}
}
