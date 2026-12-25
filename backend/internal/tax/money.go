// Package tax holds what sales and purchase documents share: exact money arithmetic,
// the Indian GST rules (states, GSTIN, HSN, rates, CGST/SGST/IGST split) and the financial year.
package tax

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Money and quantities are fixed-point integers, never floats:
// amounts in paise (2 decimals), quantities in thousandths (3), percentages in hundredths (2).
const (
	ScaleMoney = 2
	ScaleQty   = 3
	ScalePct   = 2
)

// Dec is a decimal number as sent by the client: a JSON number or a string, kept as text
// so it can be parsed exactly.
type Dec string

func (d *Dec) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*d = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var x string
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
		s = x
	}
	*d = Dec(strings.TrimSpace(s))
	return nil
}

var errDecimal = errors.New("not a number")

// ParseFixed reads a non-negative decimal like "12.5" into an integer at the given scale (12500 at scale 3).
func ParseFixed(s string, scale int) (int64, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, errDecimal
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > scale {
		return 0, fmt.Errorf("use at most %d decimals", scale)
	}
	if len(whole) > 13 {
		return 0, errors.New("too large")
	}
	var v int64
	for _, c := range whole + frac + strings.Repeat("0", scale-len(frac)) {
		if c < '0' || c > '9' {
			return 0, errDecimal
		}
		v = v*10 + int64(c-'0')
	}
	return v, nil
}

// FormatFixed writes an integer at the given scale as decimal text: 12500 at scale 3 is "12.500".
func FormatFixed(v int64, scale int) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	p := int64(1)
	for range scale {
		p *= 10
	}
	if scale == 0 {
		return fmt.Sprintf("%s%d", sign, v)
	}
	return fmt.Sprintf("%s%d.%0*d", sign, v/p, scale, v%p)
}

// Money writes paise as rupees with two decimals.
func Money(v int64) string { return FormatFixed(v, ScaleMoney) }

// MulDiv returns round(a*b*c / d), rounding halves away from zero, without overflow.
func MulDiv(a, b, c, d int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Mul(n, big.NewInt(c))
	den := big.NewInt(d)
	q, r := new(big.Int).QuoRem(n, den, new(big.Int))
	if new(big.Int).Mul(new(big.Int).Abs(r), big.NewInt(2)).Cmp(new(big.Int).Abs(den)) >= 0 {
		if n.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q.Int64()
}

// Line is one worked-out document line, in paise.
type Line struct{ Taxable, CGST, SGST, IGST, Total int64 }

// ComputeLine works out one line. qty in thousandths, rate in paise, discount and GST in
// hundredths of a percent. Intra-state supply splits GST into CGST and SGST; inter-state is IGST.
func ComputeLine(qty, rate, discount, gst int64, intra bool) Line {
	return ComputeLineOn(GSTStart, qty, rate, discount, gst, intra)
}

// ComputeLineOn works out one line for the tax in force on the document date.
// Before 1 July 2017 the same rate is VAT within the state, stored in CGST, or CST to another
// state, stored in IGST. SGST stays zero on a VAT line. From 1 July 2017 the line is GST.
func ComputeLineOn(date time.Time, qty, rate, discount, gst int64, intra bool) Line {
	var l Line
	l.Taxable = MulDiv(qty, rate, 10000-discount, 1000*10000)
	if !UsesGST(date) {
		if intra {
			l.CGST = MulDiv(l.Taxable, gst, 1, 10000)
		} else {
			l.IGST = MulDiv(l.Taxable, gst, 1, 10000)
		}
	} else if intra {
		l.CGST = MulDiv(l.Taxable, gst, 1, 2*10000)
		l.SGST = l.CGST
	} else {
		l.IGST = MulDiv(l.Taxable, gst, 1, 10000)
	}
	l.Total = l.Taxable + l.CGST + l.SGST + l.IGST
	return l
}

// Totals adds up a document's lines; Total is rounded to the nearest rupee.
type Totals struct{ Subtotal, CGST, SGST, IGST, RoundOff, Total int64 }

// Tax is the GST on the document.
func (t Totals) Tax() int64 { return t.CGST + t.SGST + t.IGST }

// ComputeTotals adds up the lines and rounds the total to the nearest rupee.
func ComputeTotals(lines []Line) Totals { return ComputeTotalsRC(lines, false) }

// ComputeTotalsRC is ComputeTotals for a bill under reverse charge: the buyer pays the GST to the
// government, so it is recorded but left out of what is owed to the supplier.
func ComputeTotalsRC(lines []Line, reverseCharge bool) Totals {
	var t Totals
	for _, l := range lines {
		t.Subtotal += l.Taxable
		t.CGST += l.CGST
		t.SGST += l.SGST
		t.IGST += l.IGST
	}
	gross := t.Subtotal + t.Tax()
	if reverseCharge {
		gross = t.Subtotal
	}
	t.Total = MulDiv(gross, 1, 1, 100) * 100
	t.RoundOff = t.Total - gross
	return t
}

// Rupees writes paise as rupees with Indian digit grouping, like ₹1,23,456.00, for messages.
func Rupees(v int64) string {
	s := Money(v)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	if len(whole) > 3 {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		whole = strings.Join(parts, ",") + "," + tail
	}
	out := "₹" + whole
	if frac != "" {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}
