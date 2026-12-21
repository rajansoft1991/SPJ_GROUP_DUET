package finance

import "testing"

func TestBankReferenceUsesWholeTokens(t *testing.T) {
	long := &bookLine{}
	long.Instrument = "UTR-487100"
	short := &bookLine{}
	short.Instrument = "UTR-4871"
	ref, why := statementReference(statementRow{Reference: "UTR-487100", Description: "NEFT CR PREFIX"})
	if why != "" || !hasRef(ref, long) || hasRef(ref, short) {
		t.Fatal("exact reference match is wrong")
	}
	if _, why := statementReference(statementRow{Reference: "", Description: "NEFT UTR-487100 received"}); why == "" {
		t.Fatal("narration supplied a missing reference")
	}
	if _, why := statementReference(statementRow{Reference: "UTR-BETA92", Description: "NEFT UTR-487100 credit"}); why == "" {
		t.Fatal("description overrode a different reference")
	}
	if _, why := statementReference(statementRow{Reference: "UTR-487100 UTR-4871", Description: "NEFT"}); why == "" {
		t.Fatal("competing references were accepted")
	}
	ref, why = statementReference(statementRow{Reference: " utr-487100 ", Description: ""})
	if why != "" || !hasRef(ref, long) {
		t.Fatal("normalized reference did not match")
	}
	ref, why = statementReference(statementRow{Reference: "NEFT/UTR-487100", Description: "NEFT CR"})
	if why != "" || !hasRef(ref, long) {
		t.Fatal("full bank reference did not match")
	}
	ref, why = statementReference(statementRow{Reference: "UTR SBIN226309912345", Description: "NEFT CR"})
	if why != "" || ref != "SBIN226309912345" {
		t.Fatalf("template reference %q %q", ref, why)
	}
}
