package einvoice

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func sample() *Doc {
	d, _ := time.Parse("2006-01-02", "2026-12-12")
	return &Doc{
		Kind: TypeInvoice, Number: "HO/INV/2627/0007", Date: d,
		SellerGSTIN: "27AAKFS4521M1Z2", SellerName: "SPJ Traders Private Limited", SellerTrade: "SPJ Traders",
		Seller:      Address{Line1: "Plot 14, Andheri-Kurla Road", City: "Mumbai", State: "Maharashtra", PostalCode: "400059"},
		SellerState: "27",
		Buyer: Party{Name: "Sharma Distributors", GSTIN: "27AABCS1429B1ZB", StateCode: "27",
			Address: Address{Line1: "12 Lamington Road", City: "Mumbai", PostalCode: "400007"}},
		PlaceOfSup: "27", Intra: true,
		Lines: []Line{{Description: "MS pipe", HSN: "7306", Quantity: "2.000", Unit: "NOS", Rate: "100.00", Taxable: "180.00",
			GSTRate: "18.00", CGST: "16.20", SGST: "16.20", IGST: "0.00", Total: "212.40"}},
		Taxable: "180.00", CGST: "16.20", SGST: "16.20", IGST: "0.00", RoundOff: "-0.40", Total: "212.00", FiscalStart: 4,
	}
}

func TestEInvoiceSupplyClass(t *testing.T) {
	fuel := sample()
	fuel.Lines[0].GSTSupply = "non_gst"
	fuel.Lines[0].GSTRate, fuel.Lines[0].CGST, fuel.Lines[0].SGST = "0.00", "0.00", "0.00"
	if _, probs := Build(fuel); len(probs) == 0 {
		t.Fatal("a wholly non-GST invoice was treated as an e-invoice")
	}
	mixed := sample()
	mixed.Lines = append(mixed.Lines, Line{Description: "Fuel", HSN: "2710", Quantity: "1.000", Unit: "LTR", Rate: "100.00",
		Taxable: "100.00", GSTRate: "0.00", CGST: "0.00", SGST: "0.00", IGST: "0.00", Total: "100.00", GSTSupply: "non_gst"})
	_, probs := Build(mixed)
	found := false
	for _, p := range probs {
		if strings.Contains(p.Message, "separately") {
			found = true
		}
	}
	if !found {
		t.Fatalf("mixed non-GST and taxable lines: %v", probs)
	}
	delivery := sample()
	delivery.Lines[0].Description = "Delivery"
	delivery.Lines[0].GSTSupply = "taxable"
	if _, probs := Build(delivery); len(probs) > 0 {
		t.Fatalf("registered taxable delivery: %v", probs)
	}
}

func TestBuild(t *testing.T) {
	p, probs := Build(sample())
	if len(probs) > 0 {
		t.Fatalf("problems: %v", probs)
	}
	b, _ := json.Marshal(p)
	for _, want := range []string{`"SupTyp":"B2B"`, `"Dt":"12/12/2026"`, `"Qty":2`, `"TotAmt":200`, `"Discount":20`, `"AssAmt":180`,
		`"Pin":400059`, `"Stcd":"27"`, `"RndOffAmt":-0.4`, `"TotInvVal":212`, `"Unit":"NOS"`, `"IsServc":"N"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}
}

func TestBuildProblems(t *testing.T) {
	d := sample()
	d.SellerGSTIN, d.Buyer.Address.PostalCode, d.Lines[0].HSN, d.Number = "24AAKFS4521M1Z2", "4000", "73", "0HO/1"
	_, probs := Build(d)
	got := map[string]bool{}
	for _, p := range probs {
		got[p.Field] = true
	}
	for _, f := range []string{"seller.gstin", "buyer.address.postalCode", "lines.0.hsn", "number"} {
		if !got[f] {
			t.Errorf("expected a problem on %s, got %v", f, probs)
		}
	}
}

func TestExport(t *testing.T) {
	d := sample()
	d.Buyer = Party{Name: "Gulf Trading LLC", StateCode: "96", Address: Address{Line1: "Deira", City: "Dubai"}}
	d.PlaceOfSup = "96"
	p, probs := Build(d)
	if len(probs) > 0 {
		t.Fatalf("problems: %v", probs)
	}
	if p.Buyer.Gstin != "URP" || p.Buyer.Pin != 999999 || p.TranDtls.SupTyp != "EXPWOP" {
		t.Errorf("export buyer: %+v %s", p.Buyer, p.TranDtls.SupTyp)
	}
}

func TestIRNAndSandbox(t *testing.T) {
	if got := FiscalYear(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), 4); got != "2026-27" {
		t.Errorf("fiscal year %s", got)
	}
	irn := IRN("27AAKFS4521M1Z2", "2026-27", "INV", "HO/INV/2627/0007")
	if len(irn) != 64 {
		t.Fatalf("irn %s", irn)
	}
	p, _ := Build(sample())
	s := &sandbox{fiscalStart: 4, now: func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) }}
	res, err := s.Generate(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if res.IRN != irn || len(res.AckNo) != 15 || strings.Count(res.SignedQR, ".") != 2 {
		t.Errorf("result %+v", res)
	}
}

func TestDocumentNumberWidth(t *testing.T) {
	if !docNo("HOMBJV2627000001") {
		t.Fatal("16-character voucher rejected")
	}
	if docNo("HOMB/CN/2627/0001") || docNo("HOMB/DN/2627/0001") {
		t.Fatal("17-character note number accepted")
	}
}

func TestUQC(t *testing.T) {
	if UQC("pkt") != "PAC" || UQC("JOB") != "OTH" || UQC("KGS") != "KGS" {
		t.Error("UQC")
	}
}

// DUET-FIX 13: a number from a branch whose code starts with 0 is refused before any call to the
// portal, with the cause named.
func TestNumberStartingWithZero(t *testing.T) {
	if docNo("0ABCSI2627000001") {
		t.Fatal("the portal's rule refuses a number starting with 0")
	}
	if msg := numberProblem("0ABCSI2627000001"); !strings.Contains(msg, "branch code 0ABC") || !strings.Contains(msg, "owner's written choice") {
		t.Fatalf("message: %s", msg)
	}
	if msg := numberProblem("/BAD"); strings.Contains(msg, "branch code") {
		t.Fatalf("another refusal blamed the branch code: %s", msg)
	}
}
