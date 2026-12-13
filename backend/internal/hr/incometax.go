package hr

import "fmt"

// Income tax on salary, as an employer estimates it to deduct TDS each month. Amounts here are
// whole rupees unless a name says paise.

// Tax regimes an employee can be under. Fixed is not a regime: the employee's monthly TDS is a set
// amount, as typed on their record.
const (
	RegimeNew   = "new"
	RegimeOld   = "old"
	RegimeFixed = "fixed"
)

type band struct{ upTo, pct int64 } // upTo 0 for the top band

type taxRules struct {
	bands        []band
	stdDed       int64
	rebateUpTo   int64 // section 87A: taxable income up to this pays no tax...
	rebateMax    int64 // ...up to this much rebate
	rebateRelief bool  // above the limit, tax is at most the income above it (new regime)
}

// rulesFor gives the slabs of a financial year (by the year it starts in) and regime. The new
// regime's slabs, standard deduction and rebate changed in the years starting 2024 and 2025;
// Budget 2026 kept those of 2025-26 for 2026-27. Earlier years use 2023-24's.
func rulesFor(fyStart int, regime string) taxRules {
	if regime == RegimeOld {
		return taxRules{bands: []band{{250000, 0}, {500000, 5}, {1000000, 20}, {0, 30}}, stdDed: 50000,
			rebateUpTo: 500000, rebateMax: 12500}
	}
	switch {
	case fyStart >= 2025:
		return taxRules{bands: []band{{400000, 0}, {800000, 5}, {1200000, 10}, {1600000, 15}, {2000000, 20}, {2400000, 25}, {0, 30}},
			stdDed: 75000, rebateUpTo: 1200000, rebateMax: 60000, rebateRelief: true}
	case fyStart == 2024:
		return taxRules{bands: []band{{300000, 0}, {700000, 5}, {1000000, 10}, {1200000, 15}, {1500000, 20}, {0, 30}},
			stdDed: 75000, rebateUpTo: 700000, rebateMax: 25000, rebateRelief: true}
	default:
		return taxRules{bands: []band{{300000, 0}, {600000, 5}, {900000, 10}, {1200000, 15}, {1500000, 20}, {0, 30}},
			stdDed: 50000, rebateUpTo: 700000, rebateMax: 25000, rebateRelief: true}
	}
}

func slabTax(bands []band, income int64) int64 {
	var tax, from int64
	for _, b := range bands {
		if income <= from {
			break
		}
		to := income
		if b.upTo > 0 && b.upTo < to {
			to = b.upTo
		}
		tax += (to - from) * b.pct / 100
		if b.upTo == 0 {
			break
		}
		from = b.upTo
	}
	return tax
}

// surcharge on the tax of a high income, with marginal relief: tax and surcharge together never
// go up by more than the income above the threshold crossed. The new regime stops at 25%.
func surcharge(bands []band, regime string, income, tax int64) int64 {
	levels := []band{{5000000, 10}, {10000000, 15}, {20000000, 25}, {50000000, 37}}
	if regime != RegimeOld {
		levels = levels[:3]
	}
	at := -1
	for i, l := range levels {
		if income > l.upTo {
			at = i
		}
	}
	if at < 0 {
		return 0
	}
	l := levels[at]
	s := tax * l.pct / 100
	var below int64
	if at > 0 {
		below = levels[at-1].pct
	}
	t := slabTax(bands, l.upTo)
	limit := t + t*below/100 + (income - l.upTo)
	if tax+s > limit {
		s = max(limit-tax, 0)
	}
	return s
}

// TaxCalc is how a month's TDS was worked out, kept on the payslip. Amounts are paise.
type TaxCalc struct {
	Regime     string
	FY         string // 2026-27
	Salary     int64  // the year's salary: paid so far, this month, the months left, a previous employer's
	StdDed     int64
	Deductions int64 // old regime: professional tax and the declared deductions
	Taxable    int64
	Tax        int64 // on the slabs
	Rebate     int64
	Surcharge  int64
	Cess       int64
	Annual     int64 // the year's tax
	Paid       int64 // TDS deducted earlier in the year, here and by a previous employer
	MonthsLeft int   // after this month
	Monthly    int64 // this month's share of what is left
}

// AnnualTax works out the year's income tax on a salary (paise) under a regime, with the
// deductions the old regime allows (paise; the new regime ignores them). Taxable income is
// rounded to the nearest ten rupees, and so is the tax, as the Act says.
func AnnualTax(fyStart int, regime string, salary, deductions int64) TaxCalc {
	r := rulesFor(fyStart, regime)
	c := TaxCalc{Regime: regime, FY: fmt.Sprintf("%d-%02d", fyStart, (fyStart+1)%100), Salary: salary, StdDed: r.stdDed * 100}
	if regime == RegimeOld {
		c.Deductions = deductions
	}
	income := max(salary/100-r.stdDed-c.Deductions/100, 0)
	income = (income + 5) / 10 * 10
	tax := slabTax(r.bands, income)
	var rebate int64
	if income <= r.rebateUpTo {
		rebate = min(tax, r.rebateMax)
	} else if r.rebateRelief && tax > income-r.rebateUpTo {
		rebate = tax - (income - r.rebateUpTo)
	}
	sur := surcharge(r.bands, regime, income, tax-rebate)
	cess := (tax - rebate + sur) * 4 / 100
	total := (tax - rebate + sur + cess + 5) / 10 * 10
	c.Taxable, c.Tax, c.Rebate, c.Surcharge, c.Cess, c.Annual = income*100, tax*100, rebate*100, sur*100, cess*100, total*100
	return c
}

// FYStart is the year the financial year of a month starts in (April to March).
func FYStart(month int, year int) int {
	if month < 4 {
		return year - 1
	}
	return year
}
