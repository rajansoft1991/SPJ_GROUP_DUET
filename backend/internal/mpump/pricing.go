package mpump

import (
	"fmt"
	"strings"

	"spjerp/internal/tax"
)

// The four rate types of a fuel line, the same rules as the Fixed Pump's: Day Rate is the day's rate
// of the product; Upward and Downward Rounding take it to the next or previous whole rupee (a whole
// rupee rate stays); Manual Rate is typed and needs the right to approve shift entries.
var rateTypes = map[string]string{"day": "Day Rate", "up": "Upward Rounding", "down": "Downward Rounding", "manual": "Manual Rate"}

// rateOf works out a line's rate (paise) from its type, the day's rate and a typed manual rate.
func rateOf(rateType string, dayRate int64, manual tax.Dec, canManual bool) (int64, string) {
	switch rateType {
	case "day":
		return dayRate, ""
	case "up":
		if dayRate%100 != 0 {
			return (dayRate/100 + 1) * 100, ""
		}
		return dayRate, ""
	case "down":
		return dayRate / 100 * 100, ""
	case "manual":
		if !canManual {
			return 0, "A manual rate needs the right to approve shift entries; choose another rate type."
		}
		r, err := tax.ParseFixed(strings.TrimSpace(string(manual)), tax.ScaleMoney)
		if err != nil || r <= 0 {
			return 0, "Give the manual rate a litre."
		}
		return r, ""
	}
	return 0, "Choose Day Rate, Upward Rounding, Downward Rounding or Manual Rate."
}

// amountOf is litres (thousandths) × rate (paise), rounded half up to the paisa.
func amountOf(litres, rate int64) int64 { return tax.MulDiv(litres, rate, 1, 1000) }

// billed works out the billed quantity and amount: with the quantity given the amount is quantity ×
// rate; with only the amount, the quantity is amount ÷ rate to 0.001 L; with both, they must agree
// within a paisa (or what 0.001 L can account for), and both stand as typed.
func billed(qtyIn, amountIn tax.Dec, rate int64) (int64, int64, string) {
	qs, as := strings.TrimSpace(string(qtyIn)), strings.TrimSpace(string(amountIn))
	var q, a int64
	if qs != "" {
		v, err := tax.ParseFixed(qs, tax.ScaleQty)
		if err != nil || v <= 0 {
			return 0, 0, "Give the billed quantity, above zero, up to 3 decimals."
		}
		q = v
	}
	if as != "" {
		v, err := tax.ParseFixed(as, tax.ScaleMoney)
		if err != nil || v <= 0 {
			return 0, 0, "Give the billed amount, above zero, in rupees and paise."
		}
		a = v
	}
	switch {
	case q == 0 && a == 0:
		return 0, 0, "Give the billed quantity or the billed amount."
	case a == 0:
		a = amountOf(q, rate)
	case q == 0:
		q = tax.MulDiv(a, 1000, 1, rate)
		if q <= 0 {
			return 0, 0, "The billed amount is too small for a litre count at this rate."
		}
	default:
		calc := amountOf(q, rate)
		slack := amountOf(1, rate) + 1
		if d := a - calc; d > slack || -d > slack {
			return 0, 0, fmt.Sprintf("%s L at ₹%s is ₹%s, not ₹%s; change the billed quantity or amount.", litres(q), tax.Money(rate), tax.Money(calc), tax.Money(a))
		}
	}
	return q, a, ""
}
