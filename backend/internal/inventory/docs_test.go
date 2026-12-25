package inventory

import (
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/tax"
)

func TestParseSigned(t *testing.T) {
	for in, want := range map[string]int64{"5": 5000, "+2.5": 2500, "-0.125": -125, " -12 ": -12000} {
		got, err := parseSigned(in)
		if err != nil || got != want {
			t.Errorf("parseSigned(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "-", "1.2345", "--1", "abc"} {
		if _, err := parseSigned(in); err == nil {
			t.Errorf("parseSigned(%q) should fail", in)
		}
	}
}

func TestQtyText(t *testing.T) {
	for in, want := range map[int64]string{12500: "12.5", 120000: "120", 1: "0.001", 0: "0", -2500: "-2.5"} {
		if got := qtyText(in); got != want {
			t.Errorf("qtyText(%d) = %q; want %q", in, got, want)
		}
	}
}

func TestParseDocument(t *testing.T) {
	a, b, item := uuid.New(), uuid.New(), uuid.New()
	today := tax.Today().Format(tax.DateLayout)
	line := func(q string) []docLineInput { return []docLineInput{{ItemID: item, Quantity: tax.Dec(q)}} }

	cases := []struct {
		name  string
		k     kind
		in    docInput
		field string // "" when the input is valid
	}{
		{"adjustment ok", adjustments, docInput{BranchID: a, Date: today, Reason: "damage", Lines: line("-2")}, ""},
		{"adjustment needs reason", adjustments, docInput{BranchID: a, Date: today, Lines: line("1")}, "reason"},
		{"opening cannot remove", adjustments, docInput{BranchID: a, Date: today, Reason: "opening", Lines: line("-1")}, "lines.0.quantity"},
		{"zero quantity", adjustments, docInput{BranchID: a, Date: today, Reason: "count", Lines: line("0")}, "lines.0.quantity"},
		{"transfer ok", transfers, docInput{BranchID: a, ToBranchID: &b, Date: today, Lines: line("3")}, ""},
		{"transfer to itself", transfers, docInput{BranchID: a, ToBranchID: &a, Date: today, Lines: line("3")}, "toBranchId"},
		{"transfer negative", transfers, docInput{BranchID: a, ToBranchID: &b, Date: today, Lines: line("-3")}, "lines.0.quantity"},
		{"no lines", transfers, docInput{BranchID: a, ToBranchID: &b, Date: today}, "lines"},
		{"duplicate item", adjustments, docInput{BranchID: a, Date: today, Reason: "count",
			Lines: []docLineInput{{ItemID: item, Quantity: "1"}, {ItemID: item, Quantity: "2"}}}, "lines.1.itemId"},
		{"bad date", adjustments, docInput{BranchID: a, Date: "12/12/2026", Reason: "count", Lines: line("1")}, "date"},
	}
	for _, c := range cases {
		d := &docs{k: c.k}
		_, fields := d.parse(&c.in, true)
		switch {
		case c.field == "" && len(fields) > 0:
			t.Errorf("%s: unexpected errors %v", c.name, fields)
		case c.field != "" && fields[c.field] == "":
			t.Errorf("%s: want an error on %s, got %v", c.name, c.field, fields)
		}
	}
}

func TestTransferRoute(t *testing.T) {
	ran := branchInfo{Name: "Ranchi", StateCode: "20", GSTIN: "20AAACS7788K1Z3", Active: true}
	jam := branchInfo{Name: "Jamshedpur", StateCode: "20", GSTIN: "20AAACS7788K1Z3", Active: true}
	pat := branchInfo{Name: "Patna", StateCode: "10", GSTIN: "10AAACS7788K1Z9", Active: true}
	gst := tax.GSTStart
	vat := tax.GSTStart.AddDate(0, 0, -1)
	if inter, err := transferRoute(ran, jam, gst); err != nil || inter {
		t.Errorf("same state: %v %v", inter, err)
	}
	if inter, err := transferRoute(ran, pat, gst); err != nil || !inter {
		t.Errorf("another state with GSTINs is a tax invoice: %v %v", inter, err)
	}
	noGSTIN := pat
	noGSTIN.GSTIN = ""
	if _, err := transferRoute(ran, noGSTIN, gst); err == nil {
		t.Error("another state without a GSTIN must be refused")
	}
	if inter, err := transferRoute(ran, noGSTIN, vat); err != nil || inter {
		t.Errorf("before GST an interstate transfer needs no GSTIN and is not a tax invoice: %v %v", inter, err)
	}
	if _, err := transferRoute(ran, branchInfo{Name: "New", Active: true}, gst); err == nil {
		t.Error("a branch without a state must be refused")
	}
	if _, err := transferRoute(ran, branchInfo{Name: "Closed", StateCode: "20"}, gst); err == nil {
		t.Error("a closed branch must be refused")
	}
}
