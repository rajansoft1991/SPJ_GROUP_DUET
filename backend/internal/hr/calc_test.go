package hr

import (
	"testing"
	"time"
)

func date(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func rs(v int64) int64 { return v * 100 }

func TestComputeFullMonth(t *testing.T) {
	st := DefaultSettings()
	s := Structure{Basic: rs(10000), HRA: rs(4000), Special: rs(2000), PF: true, ESI: true, PT: true, TDS: rs(500), Joining: date("2025-01-01"), State: "27"}
	p := Compute(st, s, date("2026-11-01"), Days{}, 0, 0, YearToDate{})
	if p.DaysInMonth != 30 || p.PaidDays != 300 || p.Gross != rs(16000) {
		t.Fatalf("days %d paid %d gross %d", p.DaysInMonth, p.PaidDays, p.Gross)
	}
	// PF 12% of basic 10000; ESI 0.75% of 16000 = 120, employer 3.25% = 520; PT 200 above 10000.
	if p.PFEmployee != rs(1200) || p.PFEmployer != rs(1200) || p.ESIEmployee != rs(120) || p.ESIEmployer != rs(520) || p.PT != rs(200) {
		t.Fatalf("pf %d/%d esi %d/%d pt %d", p.PFEmployee, p.PFEmployer, p.ESIEmployee, p.ESIEmployer, p.PT)
	}
	if p.TDS != rs(500) || p.Deductions != rs(2020) || p.Net != rs(13980) {
		t.Fatalf("tds %d ded %d net %d", p.TDS, p.Deductions, p.Net)
	}
}

func TestComputeCeilingsAndFebruary(t *testing.T) {
	st := DefaultSettings()
	s := Structure{Basic: rs(30000), HRA: rs(10000), PF: true, ESI: true, PT: true, Joining: date("2025-01-01"), State: "27"}
	p := Compute(st, s, date("2027-02-01"), Days{}, 0, 0, YearToDate{})
	// PF capped at the 15000 ceiling, no ESI above 21000, PT 300 in February.
	if p.PFEmployee != rs(1800) || p.ESIEmployee != 0 || p.PT != rs(300) {
		t.Fatalf("pf %d esi %d pt %d", p.PFEmployee, p.ESIEmployee, p.PT)
	}
}

func TestComputeProrated(t *testing.T) {
	st := DefaultSettings()
	// Joins on the 11th of a 30-day month: 20 days employed, 2 absent and 1 half day: 17.5 paid.
	s := Structure{Basic: rs(9000), PF: true, ESI: true, PT: true, Joining: date("2026-11-11"), State: "27"}
	p := Compute(st, s, date("2026-11-01"), Days{Absent: 2, HalfDays: 1}, rs(100), rs(50), YearToDate{})
	if p.EmployedDays != 200 || p.LOPDays != 25 || p.PaidDays != 175 {
		t.Fatalf("employed %d lop %d paid %d", p.EmployedDays, p.LOPDays, p.PaidDays)
	}
	if p.Basic != rs(5250) || p.Gross != rs(5350) {
		t.Fatalf("basic %d gross %d", p.Basic, p.Gross)
	}
	// PF 12% of 5250 = 630; ESI 0.75% of 5350 = 40.125, rounded up to 41; PT nil up to 7500.
	if p.PFEmployee != rs(630) || p.ESIEmployee != rs(41) || p.PT != 0 || p.Net != rs(5350-630-41-50) {
		t.Fatalf("pf %d esi %d pt %d net %d", p.PFEmployee, p.ESIEmployee, p.PT, p.Net)
	}
}

func TestComputeNotEmployedAndTDSCap(t *testing.T) {
	st := DefaultSettings()
	left := date("2026-10-31")
	p := Compute(st, Structure{Basic: rs(5000), Joining: date("2025-01-01"), Leaving: &left, State: "27"}, date("2026-11-01"), Days{}, 0, 0, YearToDate{})
	if p.Gross != 0 || p.EmployedDays != 0 {
		t.Fatalf("not employed but gross %d", p.Gross)
	}
	p = Compute(st, Structure{Basic: rs(1000), TDS: rs(5000), Joining: date("2025-01-01"), State: "27"}, date("2026-11-01"), Days{}, 0, 0, YearToDate{})
	if p.TDS != rs(1000) || p.Net != 0 {
		t.Fatalf("tds %d net %d", p.TDS, p.Net)
	}
}

func TestPensionStopped(t *testing.T) {
	d := func(s string) *time.Time { v, _ := time.Parse("2006-01-02", s); return &v }
	cases := []struct {
		birth *time.Time
		month string
		want  bool
	}{
		{nil, "2026-11", false},
		{d("1968-11-15"), "2026-11", false}, // turns 58 during the month: pays in full
		{d("1968-11-15"), "2026-12", true},
		{d("1968-11-01"), "2026-11", true}, // 58 on the first day of the month
		{d("1990-05-10"), "2026-11", false},
	}
	for _, c := range cases {
		if got := pensionStopped(c.birth, c.month); got != c.want {
			t.Errorf("pensionStopped(%v, %s) = %v", c.birth, c.month, got)
		}
	}
	if AgeOn(*d("2000-02-29"), *d("2026-02-28")) != 25 || AgeOn(*d("2000-02-29"), *d("2026-03-01")) != 26 {
		t.Error("AgeOn around a leap-day birthday")
	}
}
