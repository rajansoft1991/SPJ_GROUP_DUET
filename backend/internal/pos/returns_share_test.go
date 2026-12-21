package pos

import "testing"

func TestReturnShareKeepsTaxMonotone(t *testing.T) {
	// Sale of 1.000 at ₹1.49 including 18% GST: taxable 1.26, CGST 0.12, SGST 0.11.
	line := returnLine{
		soldQty: 1000, soldTaxable: 126, soldCGST: 12, soldSGST: 11, soldTotal: 149,
	}
	parts := []int64{240, 10, 750}
	var prevTax, prevCGST, prevSGST, prevTotal int64
	for _, qty := range parts {
		line.share(qty)
		if line.taxable < 0 || line.cgst < 0 || line.sgst < 0 || line.total < 0 {
			t.Fatalf("negative part at %d: %+v", qty, line)
		}
		line.backQty += qty
		line.backTaxable += line.taxable
		line.backCGST += line.cgst
		line.backSGST += line.sgst
		line.backTotal += line.total
		if line.backTaxable < prevTax || line.backCGST < prevCGST || line.backSGST < prevSGST || line.backTotal < prevTotal {
			t.Fatalf("cumulative tax fell after %d", qty)
		}
		prevTax, prevCGST, prevSGST, prevTotal = line.backTaxable, line.backCGST, line.backSGST, line.backTotal
	}
	if line.backTaxable != 126 || line.backCGST != 12 || line.backSGST != 11 || line.backTotal != 149 {
		t.Fatalf("full return %d %d %d %d", line.backTaxable, line.backCGST, line.backSGST, line.backTotal)
	}
}
