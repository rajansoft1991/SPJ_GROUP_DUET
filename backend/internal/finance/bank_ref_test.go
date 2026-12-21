package finance

import "testing"

func TestBankReferenceUsesWholeTokens(t *testing.T) {
	long := &bookLine{}
	long.Instrument = "UTR-487100"
	short := &bookLine{}
	short.Instrument = "UTR-4871"
	book := []*bookLine{long, short}
	ref, why := statementReference(statementRow{Reference: "UTR-487100", Description: "NEFT CR PREFIX"}, book)
	if why != "" || !hasRef(ref, long) || hasRef(ref, short) {
		t.Fatal("exact reference match is wrong")
	}
	if _, why := statementReference(statementRow{Reference: "", Description: "NEFT UTR-487100 received"}, book); why == "" {
		t.Fatal("narration supplied a missing reference")
	}
	if _, why := statementReference(statementRow{Reference: "UTR-BETA92", Description: "NEFT UTR-487100 credit"}, book); why == "" {
		t.Fatal("description overrode a different reference")
	}
	if _, why := statementReference(statementRow{Reference: "UTR-487100 UTR-4871", Description: "NEFT"}, book); why == "" {
		t.Fatal("competing references were accepted")
	}
	ref, why = statementReference(statementRow{Reference: " utr-487100 ", Description: ""}, book)
	if why != "" || !hasRef(ref, long) {
		t.Fatal("normalized reference did not match")
	}
	ref, why = statementReference(statementRow{Reference: "NEFT/UTR-487100", Description: "NEFT CR"}, book)
	if why != "" || !hasRef(ref, long) {
		t.Fatal("full bank reference did not match")
	}
	ref, why = statementReference(statementRow{Reference: "UTR SBIN226309912345", Description: "NEFT CR"}, nil)
	if why != "" || ref != "SBIN226309912345" {
		t.Fatalf("template reference %q %q", ref, why)
	}
}

func TestBankReferenceKeepsFullIdentity(t *testing.T) {
	slash := &bookLine{}
	slash.Instrument = "UTR-DELTA95/01"
	plain := &bookLine{}
	plain.Instrument = "UTR-DELTA95"
	book := []*bookLine{slash, plain}
	ref, why := statementReference(statementRow{Reference: "UTR-DELTA95/01", Description: "NEFT CR"}, book)
	if why != "" || !hasRef(ref, slash) || hasRef(ref, plain) {
		t.Fatalf("slash identity %q %q", ref, why)
	}
	ref, why = statementReference(statementRow{Reference: "UTR-DELTA95/01", Description: "NEFT CR"}, []*bookLine{plain})
	if why == "" && hasRef(ref, plain) {
		t.Fatal("shorter instrument matched a longer reference")
	}
	blue := &bookLine{}
	blue.Instrument = "UTR-BLUE"
	green := &bookLine{}
	green.Instrument = "UTR-GREEN5"
	if _, why := statementReference(statementRow{Reference: "UTR-BLUE UTR-GREEN5", Description: "NEFT"}, []*bookLine{blue, green}); why == "" {
		t.Fatal("letters-only competing reference was accepted")
	}
	gold := &bookLine{}
	gold.Instrument = "UTR-GOLD"
	yellow := &bookLine{}
	yellow.Instrument = "UTR-YELLOW23"
	if _, why := statementReference(statementRow{Reference: "UTR-YELLOW23", Description: "NEFT UTR-GOLD CREDIT"}, []*bookLine{gold, yellow}); why == "" {
		t.Fatal("letters-only description conflict was accepted")
	}
	cyan := &bookLine{}
	cyan.Instrument = "UTR-CYAN72"
	longer := &bookLine{}
	longer.Instrument = "UTR-CYAN721"
	ref, why = statementReference(statementRow{Reference: "NEFT/UTR-CYAN72", Description: "NEFT CR"}, []*bookLine{cyan, longer})
	if why != "" || !hasRef(ref, cyan) || hasRef(ref, longer) {
		t.Fatalf("wrapper control %q %q", ref, why)
	}
	numLong := &bookLine{}
	numLong.Instrument = "671234/07"
	numShort := &bookLine{}
	numShort.Instrument = "671234"
	ref, why = statementReference(statementRow{Reference: "671234/07", Description: "NEFT CR"}, []*bookLine{numLong, numShort})
	if why != "" || !hasRef(ref, numLong) || hasRef(ref, numShort) {
		t.Fatalf("numeric slash identity %q %q", ref, why)
	}
	ref, why = statementReference(statementRow{Reference: "BANKREF/UTR-CYAN72", Description: "NEFT CR"}, []*bookLine{cyan})
	if why == "" && hasRef(ref, cyan) {
		t.Fatal("unknown wrapper discarded a reference component")
	}
}
