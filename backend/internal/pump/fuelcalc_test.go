package pump

import (
	"testing"

	"spjerp/internal/tax"
)

// TestFuelCalc: the shared rate and quantity engine of the fuel sale forms (Correction Mode rework).
func TestFuelCalc(t *testing.T) {
	one := []shiftRate{{Rate: 9045}}                             // ₹90.45 a litre
	two := []shiftRate{{Rate: 9000}, {Rate: 9150, Change: true}} // a rate change inside the shift
	cases := []struct {
		name         string
		rates        []shiftRate
		in           fuelLine
		manual       bool
		litres, rate int64
		amount       int64
		msg          bool
	}{
		{"day rate, litres", one, fuelLine{RateType: "day", Litres: "10"}, false, 10000, 9045, 90450, false},
		{"empty rate type is the day rate", one, fuelLine{Litres: "2.5"}, false, 2500, 9045, 22613, false}, // 226.125 rounds half up
		{"upward rounding", one, fuelLine{RateType: "up", Litres: "10"}, false, 10000, 9100, 91000, false},
		{"downward rounding", one, fuelLine{RateType: "down", Litres: "10"}, false, 10000, 9000, 90000, false},
		{"whole rupee stays when rounded", []shiftRate{{Rate: 9000}}, fuelLine{RateType: "up", Litres: "1"}, false, 1000, 9000, 9000, false},
		{"amount gives litres", one, fuelLine{RateType: "day", Amount: "1000"}, false, 11056, 9045, 100000, false}, // 1000 / 90.45 = 11.0558
		{"both within a paisa", one, fuelLine{Litres: "10", Amount: "904.50"}, false, 10000, 9045, 90450, false},
		{"both disagree", one, fuelLine{Litres: "10", Amount: "950"}, false, 0, 0, 0, true},
		{"manual needs the right", one, fuelLine{RateType: "manual", Rate: "89", Litres: "1"}, false, 0, 0, 0, true},
		{"manual", one, fuelLine{RateType: "manual", Rate: "89", Amount: "890"}, true, 10000, 8900, 89000, false},
		{"unknown rate type", one, fuelLine{RateType: "party", Litres: "1"}, false, 0, 0, 0, true},
		{"nothing given", one, fuelLine{}, false, 0, 0, 0, true},
		{"rate change: day rate must be chosen", two, fuelLine{Litres: "1"}, false, 0, 0, 0, true},
		{"rate change: a rate of the shift", two, fuelLine{Rate: "91.50", Litres: "1"}, false, 1000, 9150, 9150, false},
		{"rate change: rounding uses the rate in force", two, fuelLine{RateType: "down", Litres: "1"}, false, 1000, 9100, 9100, false},
		{"negative litres", one, fuelLine{Litres: "-1"}, false, 0, 0, 0, true},
		{"four decimals of litres", one, fuelLine{Litres: "1.0005"}, false, 0, 0, 0, true},
	}
	for _, c := range cases {
		l, r, a, msg := fuelCalc(c.rates, c.in, c.manual)
		if (msg != "") != c.msg || !c.msg && (l != c.litres || r != c.rate || a != c.amount) {
			t.Errorf("%s: got %s L at %s = %s (%q), want %s L at %s = %s", c.name, tax.FormatFixed(l, tax.ScaleQty), tax.Money(r), tax.Money(a), msg,
				tax.FormatFixed(c.litres, tax.ScaleQty), tax.Money(c.rate), tax.Money(c.amount))
		}
	}
}
