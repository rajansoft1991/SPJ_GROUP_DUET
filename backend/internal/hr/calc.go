package hr

import (
	"time"

	"spjerp/internal/tax"
)

// Settings are a company's payroll rules. Amounts are paise; percentages are hundredths of a
// percent (12% is 1200).
type Settings struct {
	PFEmployeePct  int64
	PFEmployerPct  int64
	PFWageCeiling  int64 // 0: PF on the whole earned basic
	ESIEmployeePct int64
	ESIEmployerPct int64
	ESIWageLimit   int64 // ESI applies when the full-month gross is at most this
	PTRules        []PTRule
}

// How a professional tax rule's slabs are read and its tax taken.
const (
	BasisMonthly    = "monthly" // slabs on the month's earned gross; amounts are a month's tax
	BasisYearly     = "yearly"  // slabs on the yearly salary; amounts are a year's tax
	ScheduleMonthly = "monthly" // a yearly amount in equal monthly parts, March taking what is left
	ScheduleOnce    = "once"    // a yearly amount all in one month
)

// PTRule is the professional tax of one state, by its GST state code.
type PTRule struct {
	State    string
	Basis    string
	Schedule string // for yearly slabs
	Month    int    // for ScheduleOnce: 1 to 12
	Slabs    []Slab
}

// Slab is one professional tax slab: up to UpTo (0 for the top slab), Amount, and February in
// February for monthly slabs (states like Maharashtra collect more that month).
type Slab struct {
	UpTo, Amount, February int64
}

// rule finds the professional tax rule of a state.
func (st Settings) rule(state string) (PTRule, bool) {
	for _, r := range st.PTRules {
		if r.State == state {
			return r, true
		}
	}
	return PTRule{}, false
}

// amount is the professional tax for a month: on the earned gross for monthly slabs, else the
// month's part of the tax on the yearly salary (the full-month structure times twelve).
func (r PTRule) amount(s Structure, gross int64, month time.Month) int64 {
	if r.Basis != BasisYearly {
		return professionalTax(r.Slabs, gross, month == time.February)
	}
	yearly := professionalTax(r.Slabs, (s.Basic+s.HRA+s.Special)*12, false)
	if r.Schedule == ScheduleOnce {
		if int(month) == r.Month {
			return yearly
		}
		return 0
	}
	part := rupee(yearly / 12)
	if month == time.March {
		return max(yearly-11*part, 0)
	}
	return part
}

// Structure is an employee's monthly salary and what applies to them, as used by the calculation.
type Structure struct {
	Basic, HRA, Special int64
	PF, ESI, PT         bool
	State               string // GST state code of the employee's branch, for professional tax
	Regime              string // RegimeNew, RegimeOld or RegimeFixed ("" is fixed)
	TDS                 int64  // the fixed monthly amount
	OldDeductions       int64  // yearly deductions declared under the old regime
	PrevSalary, PrevTDS int64  // from a previous employer, in the financial year of joining
	Joining             time.Time
	Leaving             *time.Time
}

// YearToDate is what approved payroll runs paid the employee earlier in the financial year.
type YearToDate struct {
	Gross, TDS, PT int64
}

// Days counts the employee's attendance in the month, within their employment, in tenths of a day.
type Days struct {
	Absent, HalfDays, Unpaid int
}

// Slip is one worked-out payslip, in paise; days are in tenths.
type Slip struct {
	DaysInMonth  int
	EmployedDays int64 // tenths
	LOPDays      int64 // tenths: absent days, half of half days, unpaid leave
	PaidDays     int64 // tenths
	Basic, HRA   int64
	Special      int64
	Other        int64 // other earnings typed into the draft
	Gross        int64
	PFEmployee   int64
	ESIEmployee  int64
	PT           int64
	PTState      string // the state whose rule applied
	PTMissing    bool   // under professional tax, but no rule for the branch's state
	TDS          int64
	Tax          *TaxCalc // how TDS was worked out, under a regime
	OtherDed     int64    // other deductions typed into the draft
	Recovery     int64    // approved shortage recovery taken by this payslip
	Deductions   int64
	Net          int64
	PFEmployer   int64
	ESIEmployer  int64
}

// Employed returns the first and last day of the month on which the employee was employed, and false
// if they were not employed at all that month.
func Employed(s Structure, period time.Time) (from, to time.Time, ok bool) {
	from = period
	to = period.AddDate(0, 1, -1)
	if s.Joining.After(from) {
		from = s.Joining
	}
	if s.Leaving != nil && s.Leaving.Before(to) {
		to = *s.Leaving
	}
	return from, to, !from.After(to)
}

// Compute works out a payslip. Earnings are the monthly structure times paid days over the days in
// the month, so a full month earns exactly the structure. PF is on the earned basic, up to the wage
// ceiling. ESI applies when the full-month gross is within the limit, and is rounded up to the
// rupee as ESIC does. Professional tax follows the rule of the branch's state. TDS is the fixed
// monthly amount, or under a regime this month's share of the year's tax still to pay; never more
// than what is left to pay.
func Compute(st Settings, s Structure, period time.Time, d Days, other, otherDed int64, ytd YearToDate) Slip {
	var p Slip
	days := period.AddDate(0, 1, -1).Day()
	p.DaysInMonth = days
	from, to, ok := Employed(s, period)
	if !ok {
		return p
	}
	p.EmployedDays = int64(to.Sub(from).Hours()/24+1) * 10
	p.LOPDays = int64(d.Absent*10 + d.HalfDays*5 + d.Unpaid*10)
	p.PaidDays = max(p.EmployedDays-p.LOPDays, 0)

	earn := func(monthly int64) int64 { return tax.MulDiv(monthly, p.PaidDays, 1, int64(days)*10) }
	p.Basic, p.HRA, p.Special = earn(s.Basic), earn(s.HRA), earn(s.Special)
	p.Other = other
	p.Gross = p.Basic + p.HRA + p.Special + p.Other

	if s.PF {
		wage := p.Basic
		if st.PFWageCeiling > 0 {
			wage = min(wage, st.PFWageCeiling)
		}
		p.PFEmployee = rupee(tax.MulDiv(wage, st.PFEmployeePct, 1, 10000))
		p.PFEmployer = rupee(tax.MulDiv(wage, st.PFEmployerPct, 1, 10000))
	}
	if s.ESI && s.Basic+s.HRA+s.Special <= st.ESIWageLimit && p.Gross > 0 {
		p.ESIEmployee = ceilRupee(p.Gross, st.ESIEmployeePct)
		p.ESIEmployer = ceilRupee(p.Gross, st.ESIEmployerPct)
	}
	rule, hasRule := st.rule(s.State)
	if s.PT && p.Gross > 0 {
		p.PTState = s.State
		if hasRule {
			p.PT = rule.amount(s, p.Gross, period.Month())
		} else {
			p.PTMissing = true
		}
	}
	p.OtherDed = otherDed
	left := p.Gross - p.PFEmployee - p.ESIEmployee - p.PT - p.OtherDed
	want := s.TDS
	if s.Regime == RegimeNew || s.Regime == RegimeOld {
		c := planTDS(s, p, period, ytd, func(m time.Time) int64 {
			if !s.PT || !hasRule {
				return 0
			}
			return rule.amount(s, s.Basic+s.HRA+s.Special, m.Month())
		})
		p.Tax = &c
		want = c.Monthly
	}
	p.TDS = min(want, max(left, 0))
	p.Deductions = p.PFEmployee + p.ESIEmployee + p.PT + p.TDS + p.OtherDed
	p.Net = p.Gross - p.Deductions
	return p
}

// planTDS estimates the year's salary (paid so far this financial year, this month, the full
// structure for each month left while employed, and a previous employer's salary in the year of
// joining), works out its tax and spreads what is still to pay over this month and the months left.
// futurePT gives a later month's professional tax, which the old regime deducts.
func planTDS(s Structure, p Slip, period time.Time, ytd YearToDate, futurePT func(time.Time) int64) TaxCalc {
	fy := FYStart(int(period.Month()), period.Year())
	fyFrom := time.Date(fy, time.April, 1, 0, 0, 0, 0, time.UTC)
	fyLast := time.Date(fy+1, time.March, 1, 0, 0, 0, 0, time.UTC)
	full := s.Basic + s.HRA + s.Special
	salary, pt, left := ytd.Gross+p.Gross, ytd.PT+p.PT, 0
	for m := period.AddDate(0, 1, 0); !m.After(fyLast); m = m.AddDate(0, 1, 0) {
		if _, _, ok := Employed(s, m); ok {
			left++
			salary += full
			pt += futurePT(m)
		}
	}
	paid := ytd.TDS
	if !s.Joining.Before(fyFrom) {
		salary += s.PrevSalary
		paid += s.PrevTDS
	}
	c := AnnualTax(fy, s.Regime, salary, pt+s.OldDeductions)
	c.Paid, c.MonthsLeft = paid, left
	c.Monthly = rupee(max(c.Annual-paid, 0) / int64(left+1))
	return c
}

func professionalTax(slabs []Slab, gross int64, february bool) int64 {
	for _, s := range slabs {
		if s.UpTo == 0 || gross <= s.UpTo {
			if february {
				return s.February
			}
			return s.Amount
		}
	}
	return 0
}

// rupee rounds paise to the nearest rupee, as PF is paid.
func rupee(v int64) int64 { return (v + 50) / 100 * 100 }

// ceilRupee is pct (hundredths of a percent) of v paise, rounded up to the next rupee.
func ceilRupee(v, pct int64) int64 {
	const div = 10000 * 100 // percentage scale, then paise to rupees
	return (v*pct + div - 1) / div * 100
}
