package pdfdoc

import (
	"strings"

	"spjerp/internal/tax"
)

var ones = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve",
	"Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
var tens = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}

func upTo99(n int64) string {
	if n < 20 {
		return ones[n]
	}
	if n%10 == 0 {
		return tens[n/10]
	}
	return tens[n/10] + "-" + ones[n%10]
}

func upTo999(n int64) string {
	h, rest := n/100, n%100
	var parts []string
	if h > 0 {
		parts = append(parts, ones[h]+" Hundred")
	}
	if rest > 0 {
		parts = append(parts, upTo99(rest))
	}
	return strings.Join(parts, " ")
}

// indianWords spells a whole number in the Indian system: crore, lakh, thousand.
func indianWords(n int64) string {
	if n == 0 {
		return "Zero"
	}
	var parts []string
	if cr := n / 10000000; cr > 0 {
		parts = append(parts, indianWords(cr)+" Crore")
		n %= 10000000
	}
	if l := n / 100000; l > 0 {
		parts = append(parts, upTo99(l)+" Lakh")
		n %= 100000
	}
	if t := n / 1000; t > 0 {
		parts = append(parts, upTo99(t)+" Thousand")
		n %= 1000
	}
	if n > 0 {
		parts = append(parts, upTo999(n))
	}
	return strings.Join(parts, " ")
}

// AmountInWords: "3776.00" → "Rupees Three Thousand Seven Hundred Seventy-Six only", as on the print view.
func AmountInWords(amount string) string {
	paise, err := tax.ParseFixed(strings.TrimPrefix(strings.TrimSpace(amount), "-"), tax.ScaleMoney)
	if err != nil {
		return ""
	}
	out := "Rupees " + indianWords(paise/100)
	if p := paise % 100; p > 0 {
		out += " and " + upTo99(p) + " Paise"
	}
	return out + " only"
}
