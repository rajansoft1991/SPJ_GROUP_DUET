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
	PTState        string
	PTSlabs        []Slab
}

// Slab is one professional tax slab: up to UpTo of earned gross (0 for the top slab), Amount a
// month and February in February (states like Maharashtra collect more that month).
type Slab struct {
	UpTo, Amount, February int64
}

// Structure is an employee's monthly salary and what applies to them, as used by the calculation.
type Structure struct {
	Basic, HRA, Special int64
	PF, ESI, PT         bool
	TDS                 int64
	Joining             time.Time
	Leaving             *time.Time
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
	TDS          int64
	OtherDed     int64 // other deductions typed into the draft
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
// rupee as ESIC does. Professional tax goes by the month's earned gross. TDS is the fixed monthly
// amount, never more than what is left to pay.
func Compute(st Settings, s Structure, period time.Time, d Days, other, otherDed int64) Slip {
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
	if s.PT && p.Gross > 0 {
		p.PT = professionalTax(st.PTSlabs, p.Gross, period.Month() == time.February)
	}
	p.OtherDed = otherDed
	left := p.Gross - p.PFEmployee - p.ESIEmployee - p.PT - p.OtherDed
	p.TDS = min(s.TDS, max(left, 0))
	p.Deductions = p.PFEmployee + p.ESIEmployee + p.PT + p.TDS + p.OtherDed
	p.Net = p.Gross - p.Deductions
	return p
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
