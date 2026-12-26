package einvoice

import (
	"context"
	"strings"
	"testing"
	"time"
)

func ewbSample() *EWBDoc {
	d, _ := time.Parse("2006-01-02", "2026-12-12")
	return &EWBDoc{
		DocType: EWBTypeInvoice, SubSupply: SubSupply, Number: "HO/INV/2627/0007", Date: d, Intra: true,
		From: EWBParty{Name: "SPJ Traders Private Limited", GSTIN: "27AAKFS4521M1Z2", StateCode: "27", Who: "branch",
			Address: Address{Line1: "Plot 14, Andheri-Kurla Road", City: "Mumbai", State: "Maharashtra", PostalCode: "400059"}},
		To: EWBParty{Name: "Sharma Distributors", GSTIN: "27AABCS1429B1ZB", StateCode: "27", Who: "customer",
			Address: Address{Line1: "12 Lamington Road", City: "Pune", PostalCode: "411001"}},
		Lines: []Line{
			{Description: "MS pipe", HSN: "7306", Quantity: "200.000", Unit: "NOS", Rate: "500.00", Taxable: "100000.00",
				GSTRate: "18.00", CGST: "9000.00", SGST: "9000.00", IGST: "0.00", Total: "118000.00"},
			{Description: "Installation", HSN: "998719", Service: true, Quantity: "1.000", Unit: "NOS", Rate: "1000.00",
				Taxable: "1000.00", GSTRate: "18.00", CGST: "90.00", SGST: "90.00", IGST: "0.00", Total: "1180.00"},
		},
		Taxable: "101000.00", CGST: "9090.00", SGST: "9090.00", IGST: "0.00", Other: "0.00", Total: "119180.00",
	}
}

func road() *Trans { return &Trans{Mode: "1", DistanceKm: 150, VehicleNo: "mh 04-ab 1234"} }

func TestBuildEWBIntra(t *testing.T) {
	d, tr := ewbSample(), road()
	if f := tr.Check(d.Date); len(f) > 0 {
		t.Fatalf("check: %v", f)
	}
	p, probs := BuildEWB(d, tr)
	if len(probs) > 0 {
		t.Fatalf("problems: %v", probs)
	}
	if p.VehicleNo != "MH04AB1234" || p.VehicleType != "R" || p.TransDistance != "150" {
		t.Errorf("part B: %+v", p)
	}
	if p.DocDate != "12/12/2026" || p.FromStateCode != 27 || p.ToStateCode != 27 || p.ToPincode != 411001 || p.TransactionType != 1 {
		t.Errorf("header: %+v", p)
	}
	if len(p.ItemList) != 1 {
		t.Fatalf("services must be left out, got %d items", len(p.ItemList))
	}
	it := p.ItemList[0]
	if it.CgstRate != "9" || it.SgstRate != "9" || it.IgstRate != "0" || it.HsnCode != 7306 {
		t.Errorf("item: %+v", it)
	}
}

func TestBuildEWBInterAndExport(t *testing.T) {
	d := ewbSample()
	d.Intra, d.To.GSTIN, d.To.StateCode = false, "29AABCS1429B1ZF", "29"
	d.Lines[0].IGST, d.Lines[0].CGST, d.Lines[0].SGST = "18000.00", "0.00", "0.00"
	p, probs := BuildEWB(d, road())
	if len(probs) > 0 {
		t.Fatalf("problems: %v", probs)
	}
	if p.ItemList[0].IgstRate != "18" || p.ItemList[0].CgstRate != "0" || p.ToStateCode != 29 {
		t.Errorf("inter: %+v", p.ItemList[0])
	}

	d.To.Abroad, d.SubSupply = true, SubExport
	if _, probs := BuildEWB(d, road()); len(probs) != 1 || probs[0].Field != "shipTo" {
		t.Fatalf("export without a port should ask for it, got %v", probs)
	}
	tr := road()
	tr.ShipTo = &ShipTo{Line1: "JNPT gate 2", City: "Navi Mumbai", PostalCode: "400707", StateCode: "27"}
	if f := tr.Check(d.Date); len(f) > 0 {
		t.Fatalf("check: %v", f)
	}
	p, probs = BuildEWB(d, tr)
	if len(probs) > 0 {
		t.Fatalf("problems: %v", probs)
	}
	if p.ToGstin != "URP" || p.ToStateCode != 99 || p.ActToState != 27 || p.TransactionType != 2 || p.SubSupplyType != "3" {
		t.Errorf("export: %+v", p)
	}
}

func TestBuildEWBUsesBranchRegistrationState(t *testing.T) {
	d := ewbSample()
	d.From.GSTIN, d.From.StateCode = "29AAKFS4521M1Z2", "29"
	d.From.Address.State = "Maharashtra"
	p, probs := BuildEWB(d, road())
	if len(probs) > 0 {
		t.Fatalf("branch GSTIN state should win over the address: %v", probs)
	}
	if p.FromStateCode != 29 || p.ActFromState != 29 || p.FromGstin != "29AAKFS4521M1Z2" {
		t.Errorf("from: %+v", p)
	}
}

func TestBuildEWBTransferAndProblems(t *testing.T) {
	d := ewbSample()
	d.DocType, d.SubSupply = EWBTypeChallan, SubOwnUse
	d.To = d.From
	d.To.Address.City = "Pune"
	d.Lines = d.Lines[:1]
	p, probs := BuildEWB(d, road())
	if len(probs) > 0 || p.DocType != "CHL" || p.SubSupplyType != "5" {
		t.Fatalf("transfer: %v %+v", probs, p)
	}

	d = ewbSample()
	d.Transfer, d.Intra, d.To.GSTIN, d.To.StateCode = true, false, "", "10"
	d.DocType, d.SubSupply = EWBTypeInvoice, SubSupply
	_, probs = BuildEWB(d, road())
	found := false
	for _, pr := range probs {
		if pr.Field == "to.gstin" && strings.Contains(pr.Message, "saved destination GSTIN") {
			found = true
		}
	}
	if !found {
		t.Fatalf("interstate transfer without a saved destination GSTIN: %v", probs)
	}

	d = ewbSample()
	d.To.GSTIN = ""
	p, probs = BuildEWB(d, road())
	if len(probs) > 0 || p.ToGstin != "URP" {
		t.Fatalf("unregistered invoice: %v to %s", probs, p.ToGstin)
	}

	d = ewbSample()
	d.From.GSTIN, d.Number = "", "0BAD"
	d.Lines = d.Lines[1:]
	_, probs = BuildEWB(d, road())
	want := map[string]bool{"from.gstin": false, "number": false, "lines": false}
	for _, pr := range probs {
		if _, ok := want[pr.Field]; ok {
			want[pr.Field] = true
		}
	}
	for f, seen := range want {
		if !seen {
			t.Errorf("expected a problem on %s, got %v", f, probs)
		}
	}
}

func TestTransCheck(t *testing.T) {
	day, _ := time.Parse("2006-01-02", "2026-12-12")
	cases := []struct {
		name  string
		tr    Trans
		field string
	}{
		{"no mode", Trans{DistanceKm: 10, VehicleNo: "MH04AB1234"}, "transMode"},
		{"too far", Trans{Mode: "1", DistanceKm: 4001, VehicleNo: "MH04AB1234"}, "distanceKm"},
		{"road without vehicle or transporter", Trans{Mode: "1", DistanceKm: 10}, "vehicleNo"},
		{"bad vehicle", Trans{Mode: "1", DistanceKm: 10, VehicleNo: "1234"}, "vehicleNo"},
		{"bad transporter", Trans{Mode: "1", DistanceKm: 10, TransporterID: "XYZ"}, "transporterId"},
		{"rail without receipt", Trans{Mode: "2", DistanceKm: 10}, "transDocNo"},
		{"doc date too early", Trans{Mode: "2", DistanceKm: 10, TransDocNo: "RR1", TransDocDate: ptr("2026-12-01")}, "transDocDate"},
	}
	for _, c := range cases {
		if f := c.tr.Check(day); f[c.field] == "" {
			t.Errorf("%s: expected %s, got %v", c.name, c.field, f)
		}
	}
	ok := Trans{Mode: "1", DistanceKm: 10, TransporterID: "27aakfs4521m1z2"}
	if f := ok.Check(day); len(f) > 0 {
		t.Errorf("transporter alone should do by road: %v", f)
	}
	rail := Trans{Mode: "2", DistanceKm: 900, VehicleNo: "MH04AB1234", TransDocNo: "RR1", TransDocDate: ptr("2026-12-12")}
	if f := rail.Check(day); len(f) > 0 || rail.VehicleNo != "" {
		t.Errorf("rail: %v, vehicle %q", f, rail.VehicleNo)
	}
}

func ptr(s string) *string { return &s }

func TestValidity(t *testing.T) {
	// 10:00 IST on 12 December.
	from := time.Date(2026, 12, 12, 4, 30, 0, 0, time.UTC)
	cases := []struct {
		km   int
		typ  string
		want string
	}{
		{150, "R", "2026-12-13T23:59:59+05:30"},
		{200, "R", "2026-12-13T23:59:59+05:30"},
		{450, "R", "2026-12-15T23:59:59+05:30"},
		{30, "O", "2026-12-14T23:59:59+05:30"},
	}
	for _, c := range cases {
		if got := Validity(from, c.km, c.typ).In(ist).Format(time.RFC3339); got != c.want {
			t.Errorf("%d km %s: got %s, want %s", c.km, c.typ, got, c.want)
		}
	}
}

func TestEWBSandbox(t *testing.T) {
	now := time.Date(2026, 12, 12, 4, 30, 0, 0, time.UTC)
	s := &ewbSandbox{now: func() time.Time { return now }}
	res, err := s.GenerateEWB(context.Background(), &EWBPayload{TransMode: "1", TransDistance: "150", VehicleNo: "MH04AB1234", VehicleType: "R"})
	if err != nil || len(res.No) != 12 || res.ValidUpto == nil {
		t.Fatalf("generate: %+v %v", res, err)
	}
	res, _ = s.GenerateEWB(context.Background(), &EWBPayload{TransMode: "1", TransDistance: "150", TransporterID: "27AAKFS4521M1Z2"})
	if res.ValidUpto != nil {
		t.Errorf("Part B pending should leave validity empty")
	}
	v, _ := s.UpdateVehicle(context.Background(), res.No, VehicleUpdate{First: true, DistanceKm: 150, VehicleType: "R"})
	if v == nil {
		t.Errorf("first vehicle should start validity")
	}
	if _, err := ForEWB(EWBSettings{Mode: ModeLive}).GenerateEWB(context.Background(), &EWBPayload{}); err != ErrEWBLiveNotReady {
		t.Errorf("live: %v", err)
	}
}

func TestNormVehicle(t *testing.T) {
	if got := NormVehicle(" mh-04 ab.1234 "); got != "MH04AB1234" {
		t.Errorf("got %q", got)
	}
}
