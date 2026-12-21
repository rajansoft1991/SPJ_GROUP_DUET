package finance

import "testing"

func TestBankReferenceUsesWholeTokens(t *testing.T) {
	row := statementRow{Reference: "UTR-487100", Description: "NEFT CR PREFIX"}
	long := &bookLine{}
	long.Instrument = "UTR-487100"
	short := &bookLine{}
	short.Instrument = "UTR-4871"
	if !hasRef(row, long) {
		t.Fatal("exact reference did not match")
	}
	if hasRef(row, short) {
		t.Fatal("prefix instrument matched a longer reference")
	}
	narration := statementRow{Reference: "", Description: "NEFT UTR-487100 received"}
	if !hasRef(narration, long) || hasRef(narration, short) {
		t.Fatal("narration token match is wrong")
	}
	both := statementRow{Reference: "UTR-487100 UTR-4871", Description: "NEFT"}
	if !hasRef(both, long) || !hasRef(both, short) {
		t.Fatal("two whole tokens should each match their own instrument")
	}
	folded := statementRow{Reference: " utr-487100 ", Description: ""}
	if !hasRef(folded, long) {
		t.Fatal("normalized reference did not match")
	}
}
