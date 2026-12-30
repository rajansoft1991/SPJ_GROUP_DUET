package finance

import (
	"testing"

	"spjerp/internal/taxref"
)

func TestTaxRefTDSCodesMatchPayments(t *testing.T) {
	if len(taxref.TDSCodes) != len(tdsSections) {
		t.Fatalf("taxref has %d TDS sections, payments %d", len(taxref.TDSCodes), len(tdsSections))
	}
	for i, s := range tdsSections {
		if taxref.TDSCodes[i] != s.Code {
			t.Fatalf("TDS section %d: %s, want %s", i, taxref.TDSCodes[i], s.Code)
		}
	}
}
