package pdfdoc

import (
	"bytes"
	"fmt"
	"os"
	"testing"
)

func TestAmountInWords(t *testing.T) {
	cases := map[string]string{
		"3776.00":     "Rupees Three Thousand Seven Hundred Seventy-Six only",
		"0.50":        "Rupees Zero and Fifty Paise only",
		"12345678.05": "Rupees One Crore Twenty-Three Lakh Forty-Five Thousand Six Hundred Seventy-Eight and Five Paise only",
		"100000.00":   "Rupees One Lakh only",
	}
	for in, want := range cases {
		if got := AmountInWords(in); got != want {
			t.Errorf("AmountInWords(%s) = %q, want %q", in, got, want)
		}
	}
	if got := Amount("1234567.50"); got != "12,34,567.50" {
		t.Errorf("Amount = %q", got)
	}
	if got := TrimZeros("18.00"); got != "18" {
		t.Errorf("TrimZeros = %q", got)
	}
}

func TestInvoiceRenders(t *testing.T) {
	d := Doc{Title: "Tax invoice", Watermark: "Draft",
		Seller: Party{Name: "SPJ Traders Pvt Ltd", Address: "Main Road, Ranchi 834001, Jharkhand", GSTIN: "20AAACS1234A1Z5"},
		BillTo: Party{Name: "Bihar Steel Works", Address: "Patna", GSTIN: "10AAACB1234B1Z2", Extra: []string{"State: Bihar, code 10"}},
		Meta:   [][2]string{{"Invoice no.", "HO/2627/0001"}, {"Invoice date", "12 Dec 2026"}},
		Totals: [][2]string{{"Taxable value", "100000.00"}, {"IGST", "18000.00"}, {"Round off", "0.00"}},
		Total:  "118000.00", Notes: "Thank you ₹",
		EInvoice: &EInvoice{IRN: "abc123", AckNo: "1", AckDate: "12 Dec 2026", SignedQR: "eyJhbGciOiJSUzI1NiJ9.test", Sandbox: true},
		EWayBill: "E-way bill 123456789012"}
	for i := 0; i < 60; i++ { // enough rows to spill onto more pages
		d.Lines = append(d.Lines, Line{Description: fmt.Sprintf("Steel rod %d mm, a long description that wraps over two lines in the table", i),
			HSN: "7214", Quantity: "10.000", Unit: "NOS", Rate: "1000.00", DiscountPct: "0.00", Taxable: "10000.00",
			GSTRate: "18.00", IGST: "1800.00", Total: "11800.00"})
	}
	out, err := Invoice(d)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-")) || len(out) < 5000 {
		t.Fatalf("not a PDF: %d bytes", len(out))
	}
	if f := os.Getenv("PDF_OUT"); f != "" {
		_ = os.WriteFile(f, out, 0o644)
	}
	d.Intra, d.Watermark, d.EInvoice = true, "", nil
	if _, err := Invoice(d); err != nil {
		t.Fatal(err)
	}
}
