package pos

import (
	"testing"

	"spjerp/internal/tax"
)

func TestSaleLineComputeVATAndGST(t *testing.T) {
	vat := tax.GSTStart.AddDate(0, 0, -1)
	gst := tax.GSTStart
	line := func() saleLine {
		return saleLine{qty: 1000, price: 11800, rate: 1800}
	}

	intraVAT := line()
	intraVAT.compute(false, vat)
	if intraVAT.cgst == 0 || intraVAT.sgst != 0 || intraVAT.igst != 0 {
		t.Errorf("VAT intra: cgst=%d sgst=%d igst=%d", intraVAT.cgst, intraVAT.sgst, intraVAT.igst)
	}

	intraGST := line()
	intraGST.compute(false, gst)
	if intraGST.cgst == 0 || intraGST.sgst == 0 || intraGST.igst != 0 {
		t.Errorf("GST intra: cgst=%d sgst=%d igst=%d", intraGST.cgst, intraGST.sgst, intraGST.igst)
	}
	if intraGST.cgst+intraGST.sgst != intraVAT.cgst {
		t.Errorf("GST split %d+%d should equal VAT %d", intraGST.cgst, intraGST.sgst, intraVAT.cgst)
	}

	inter := line()
	inter.compute(true, vat)
	if inter.igst == 0 || inter.cgst != 0 || inter.sgst != 0 {
		t.Errorf("CST inter: cgst=%d sgst=%d igst=%d", inter.cgst, inter.sgst, inter.igst)
	}

}
