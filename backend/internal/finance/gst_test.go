package finance

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSetOff(t *testing.T) {
	cases := []struct {
		name            string
		payable, credit [3]int64
		used            [3][3]int64
		left            [3]int64
	}{
		{"own heads first", [3]int64{100, 50, 50}, [3]int64{100, 50, 50}, [3][3]int64{{100, 0, 0}, {0, 50, 0}, {0, 0, 50}}, [3]int64{}},
		{"integrated credit covers the central and state shortfall", [3]int64{0, 80, 80}, [3]int64{100, 30, 30},
			[3][3]int64{{0, 50, 50}, {0, 30, 0}, {0, 0, 30}}, [3]int64{}},
		{"central credit pays integrated only after integrated credit runs out", [3]int64{100, 0, 0}, [3]int64{40, 100, 0},
			[3][3]int64{{40, 0, 0}, {60, 0, 0}, {0, 0, 0}}, [3]int64{0, 40, 0}},
		{"central and state credit never cross", [3]int64{0, 100, 0}, [3]int64{0, 0, 100},
			[3][3]int64{}, [3]int64{0, 0, 100}},
		// Section 49A: integrated tax credit is used up in full first, even if central tax credit is left over.
		{"integrated credit is used up first", [3]int64{10, 100, 100}, [3]int64{200, 100, 0},
			[3][3]int64{{10, 90, 100}, {0, 10, 0}, {}}, [3]int64{0, 90, 0}},
	}
	for _, c := range cases {
		used, left := setOff(c.payable, c.credit)
		if used != c.used || left != c.left {
			t.Errorf("%s: used %v left %v, want %v %v", c.name, used, left, c.used, c.left)
		}
	}
}

func TestCreditBroughtForward(t *testing.T) {
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	sale := gstLine{date: day, pos: "20", rate: 1800, value: 118_00, amt: amt{taxable: 100_00, cgst: 9_00, sgst: 9_00}}
	r := buildGSTR3BFrom([]gstLine{sale}, nil, [3]int64{50_00, 5_00, 5_00})
	if r.BroughtForward.IGST != "50.00" || r.CreditLeft.IGST != "32.00" || r.CreditLeft.CGST != "5.00" {
		t.Fatalf("brought forward %+v left %+v pay %+v", r.BroughtForward, r.CreditLeft, r.Payment)
	}
}

func TestGSTRSections(t *testing.T) {
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	line := func(gstin, pos string, inter bool, value, taxable, rate int64) gstLine {
		l := gstLine{docID: uuid.New(), number: "X", date: day, partyGSTIN: gstin, pos: pos, inter: inter, value: value, hsn: "7306", unit: "NOS",
			qty: 1000, rate: rate}
		l.taxable = taxable
		g := taxable * rate / 10000
		if inter {
			l.igst = g
		} else {
			l.cgst, l.sgst = g/2, g/2
		}
		return l
	}
	sales := []gstLine{
		line("27AAKFS4521M1Z2", "27", false, 118_00, 100_00, 1800),  // B2B
		line("", "29", true, 1_50_000_00, 1_27_118_64, 1800),        // B2C large: inter-state, above ₹1,00,000
		line("", "29", true, 50_000_00, 42_372_88, 1800),            // B2C small, inter-state
		line("", "27", false, 1_50_000_00, 1_27_118_64, 1800),       // B2C small: intra-state, whatever the value
		line("", "96", true, 10_000_00, 10_000_00, 0),               // export without tax
		line("27AAKFS4521M1Z2", "27", false, 5_000_00, 5_000_00, 0), // nil rated
	}
	r1 := buildGSTR1(sales, nil)
	if len(r1.B2B) != 1 || len(r1.B2CL) != 1 || len(r1.Exports) != 1 || r1.Exports[0].Type != "WOPAY" {
		t.Fatalf("sections: b2b %d b2cl %d exports %v", len(r1.B2B), len(r1.B2CL), r1.Exports)
	}
	if len(r1.B2CS) != 2 || r1.B2CS[0].POS != "27" || r1.B2CS[1].POS != "29" || !r1.B2CS[1].Inter {
		t.Fatalf("b2cs %+v", r1.B2CS)
	}
	if r1.Nil[1].NilRated != "5000.00" { // intra-state, registered
		t.Fatalf("nil %+v", r1.Nil)
	}
	exempt := line("27AAKFS4521M1Z2", "27", false, 2_000_00, 2_000_00, 0)
	exempt.supply = "exempt"
	outside := line("27AAKFS4521M1Z2", "27", false, 3_000_00, 3_000_00, 0)
	outside.supply = "non_gst"
	split := buildGSTR1([]gstLine{exempt, outside, line("27AAKFS4521M1Z2", "27", false, 5_000_00, 5_000_00, 0)}, nil)
	if split.Nil[1].Exempted != "2000.00" || split.Nil[1].NonGST != "3000.00" || split.Nil[1].NilRated != "5000.00" {
		t.Fatalf("table 8 %+v", split.Nil[1])
	}
	b3 := buildGSTR3B([]gstLine{exempt, outside}, nil)
	if b3.Outward[2].Taxable != "2000.00" || b3.Outward[4].Taxable != "3000.00" {
		t.Fatalf("3b %+v", b3.Outward)
	}
	if len(r1.HSN["b2b"]) != 2 || len(r1.HSN["b2c"]) != 2 { // B2B rows at 18% and 0%; B2C at 18% and the export at 0%
		t.Fatalf("hsn %+v", r1.HSN)
	}

	f := buildGSTR1File("27AAACS7788K1Z3", "2026-11", r1)
	if f.FP != "112026" || len(f.B2B) != 1 || f.B2B[0].Ctin != "27AAKFS4521M1Z2" || f.B2B[0].Inv[0].Idt != "10-11-2026" ||
		len(f.B2CL) != 1 || f.B2CL[0].Pos != "29" || len(f.B2CS) != 2 || f.B2CS[1].SplyTy != "INTER" || len(f.Exp) != 1 ||
		f.Nil == nil || f.Nil.Inv[0].SplyTy != "INTRAB2B" || f.Nil.Inv[0].NilAmt != "5000" || len(f.HSN["hsn_b2b"]) != 2 {
		t.Fatalf("gstr1 file %+v", f)
	}
	if it := f.B2B[0].Inv[0].Itms[0].ItmDet; it.Rt != "18" || it.Txval != "100" || it.Camt != "9" {
		t.Fatalf("b2b item %+v", it)
	}
	if jnum("59.50") != "59.5" || jnum("0.00") != "0" || jnum("120.000") != "120" {
		t.Fatal("jnum")
	}

	bill := line("27AAACM1234K1Z9", "27", false, 1180_00, 1000_00, 1800)
	rcm := line("27AAACM1234K1Z9", "27", false, 500_00, 500_00, 500)
	rcm.reverse = true
	r3 := buildGSTR3B(sales, []gstLine{bill, rcm})
	if r3.Outward[0].Taxable != "296710.16" || r3.Outward[1].Taxable != "10000.00" || r3.Outward[2].Taxable != "5000.00" || r3.Outward[3].Taxable != "500.00" {
		t.Fatalf("3.1 %+v", r3.Outward)
	}
	if len(r3.InterStateB2C) != 1 || r3.InterStateB2C[0].Taxable != "169491.52" {
		t.Fatalf("3.2 %+v", r3.InterStateB2C)
	}
	if r3.ITC[2].CGST != "12.50" || r3.ITC[4].CGST != "90.00" {
		t.Fatalf("4 %+v", r3.ITC)
	}
	// Reverse charge tax is paid in cash even though credit for it is claimed in the same return.
	if r3.Payment[1].RCM != "12.50" {
		t.Fatalf("6.1 %+v", r3.Payment)
	}
}

func TestGSTRNotes(t *testing.T) {
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	mk := func(gstin, pos string, inter bool, taxable int64, note bool, origValue int64) gstLine {
		l := gstLine{docID: uuid.New(), number: "N", date: day, partyGSTIN: gstin, pos: pos, inter: inter, value: taxable, hsn: "7306",
			unit: "NOS", qty: 1000, rate: 1800, note: note, origNo: "HO/SI/2627/0001", origDate: day, origValue: origValue}
		l.taxable = taxable
		if inter {
			l.igst = taxable * 18 / 100
		} else {
			l.cgst, l.sgst = taxable*9/100, taxable*9/100
		}
		return l
	}
	sales := []gstLine{
		mk("27AAKFS4521M1Z2", "27", false, 1000_00, false, 0), // invoice to a registered buyer
		mk("27AAKFS4521M1Z2", "27", false, 200_00, true, 0),   // credit note to the same buyer: CDNR
		mk("", "27", false, 500_00, false, 0),                 // B2C small
		mk("", "27", false, 100_00, true, 590_00),             // credit note netted off B2C small
		mk("", "29", true, 300_00, true, 2_00_000_00),         // credit note on a B2C large invoice: CDNUR
	}
	sales[1].number, sales[3].number, sales[4].number = "CN1", "CN2", "CN3"
	r1 := buildGSTR1(sales, nil)
	if len(r1.CDNR) != 1 || r1.CDNR[0].Rows[0].Taxable != "200.00" || r1.CDNR[0].OrigNumber != "HO/SI/2627/0001" {
		t.Fatalf("cdnr %+v", r1.CDNR)
	}
	if len(r1.CDNUR) != 1 || r1.CDNUR[0].URType != "B2CL" {
		t.Fatalf("cdnur %+v", r1.CDNUR)
	}
	if len(r1.B2CS) != 1 || r1.B2CS[0].Taxable != "400.00" {
		t.Fatalf("b2cs %+v", r1.B2CS)
	}
	if r1.Summary["b2cs"].Count != 1 || r1.Summary["cdnr"].Count != 1 {
		t.Fatalf("summary %+v", r1.Summary)
	}
	r3 := buildGSTR3B(sales, nil)
	if r3.Outward[0].Taxable != "900.00" { // 1000 + 500 - 200 - 100 - 300
		t.Fatalf("3.1 %+v", r3.Outward[0])
	}
	bill := mk("27AAACM1234K1Z9", "27", false, 1000_00, false, 0)
	debit := mk("27AAACM1234K1Z9", "27", false, 100_00, true, 0)
	r3 = buildGSTR3B(nil, []gstLine{bill, debit})
	if r3.ITC[4].CGST != "81.00" {
		t.Fatalf("4 %+v", r3.ITC)
	}
}
