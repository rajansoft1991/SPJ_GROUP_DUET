package einvoice

// E-way bills. Goods worth more than the limit need one from the E-Way Bill portal before they move,
// whether sold on a sales invoice or sent to another branch on a stock transfer. The JSON follows the
// portal's "generate e-way bill" API (version 1.03). Part A is the document, the parties and the
// goods; Part B is how they travel (the vehicle, or the transport document for rail, air or ship),
// which can be given later and changed on the way.

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"spjerp/internal/tax"
)

// E-way bill document types and sub-types as the portal names them.
const (
	EWBTypeInvoice = "INV" // tax invoice
	EWBTypeChallan = "CHL" // delivery challan, for goods sent to one's own branch

	SubSupply   = "1" // supply
	SubExport   = "3" // export
	SubOwnUse   = "5" // for own use: a transfer between branches
	ewbAbroad   = 99  // the e-way bill portal's state code for a party outside India
	maxDistance = 4000
)

// Transport modes and the reasons the portal accepts for a vehicle change and a cancellation.
var (
	TransModes = map[string]string{"1": "Road", "2": "Rail", "3": "Air", "4": "Ship"}
	// VehicleReasons are why Part B changes: 4 is the first time a vehicle is given.
	VehicleReasons = map[string]string{"1": "Breakdown", "2": "Transhipment", "3": "Other", "4": "First time"}
	// EWBCancelReasons are the portal's cancellation reasons, by its codes.
	EWBCancelReasons = map[string]string{"1": "Duplicate", "2": "Order cancelled", "3": "Data entry mistake", "4": "Other"}
)

// EWBDoc is what a sales invoice or stock transfer says, read from the database.
type EWBDoc struct {
	DocType   string // EWBTypeInvoice or EWBTypeChallan
	SubSupply string
	Number    string
	Date      time.Time
	From      EWBParty
	To        EWBParty // bill to; for a transfer, the receiving branch
	Lines     []Line   // services are left out of an e-way bill
	Intra     bool
	Taxable   string
	CGST      string
	SGST      string
	IGST      string
	Other     string // round off
	Total     string
}

// EWBParty is one end of the movement.
type EWBParty struct {
	GSTIN     string
	Name      string
	Address   Address
	StateCode string // GST state code; 96 or empty for abroad
	Abroad    bool
	Who       string // branch | customer, for where to fix it
}

// ShipTo is where the goods actually go when it is not the bill-to address, such as a site or, for
// an export, the port.
type ShipTo struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	PostalCode string `json:"postalCode"`
	StateCode  string `json:"stateCode"`
}

// Trans is Part B: how the goods travel.
type Trans struct {
	Mode            string  `json:"transMode"`  // 1 road, 2 rail, 3 air, 4 ship
	DistanceKm      int     `json:"distanceKm"` // approximate, from the dispatch PIN code to the delivery PIN code
	VehicleNo       string  `json:"vehicleNo"`
	VehicleType     string  `json:"vehicleType"` // R regular, O over-dimensional cargo
	TransporterID   string  `json:"transporterId"`
	TransporterName string  `json:"transporterName"`
	TransDocNo      string  `json:"transDocNo"`
	TransDocDate    *string `json:"transDocDate"`
	ShipTo          *ShipTo `json:"shipTo"`
}

var (
	vehiclePattern     = regexp.MustCompile(`^([A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{4}|TR[A-Z0-9]{6,13}|[A-Z]{2}[0-9]{2}BH[0-9]{4}[A-Z]{1,2})$`)
	transporterPattern = regexp.MustCompile(`^[0-9]{2}[A-Z0-9]{13}$`)
)

// NormVehicle writes a vehicle number the way the portal wants it: capitals, no spaces or dashes.
func NormVehicle(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '.' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(s)))
}

// Check tidies Part B and lists what is wrong with it, by field. docDate is the document's date.
func (t *Trans) Check(docDate time.Time) map[string]string {
	f := map[string]string{}
	t.VehicleNo = NormVehicle(t.VehicleNo)
	t.TransporterID = strings.ToUpper(strings.TrimSpace(t.TransporterID))
	t.TransporterName, t.TransDocNo = strings.TrimSpace(t.TransporterName), strings.TrimSpace(t.TransDocNo)
	if t.VehicleType == "" {
		t.VehicleType = "R"
	}
	if _, ok := TransModes[t.Mode]; !ok {
		f["transMode"] = "Choose road, rail, air or ship."
	}
	if t.DistanceKm < 1 || t.DistanceKm > maxDistance {
		f["distanceKm"] = "Enter the distance in km, from 1 to 4000."
	}
	if t.VehicleType != "R" && t.VehicleType != "O" {
		f["vehicleType"] = "Choose regular or over-dimensional cargo."
	}
	if t.TransporterID != "" && !transporterPattern.MatchString(t.TransporterID) {
		f["transporterId"] = "Enter the transporter's 15-character GSTIN or transporter id."
	}
	if len(t.TransporterName) > 100 {
		f["transporterName"] = "Keep it under 100 characters."
	}
	if len(t.TransDocNo) > 15 {
		f["transDocNo"] = "The portal takes up to 15 characters."
	}
	if t.TransDocDate != nil {
		v := strings.TrimSpace(*t.TransDocDate)
		if v == "" {
			t.TransDocDate = nil
		} else if d, err := time.Parse(tax.DateLayout, v); err != nil {
			f["transDocDate"] = "Enter a date."
		} else if d.Before(docDate) {
			f["transDocDate"] = "It can't be before the document's date."
		} else {
			t.TransDocDate = &v
		}
	}
	switch t.Mode {
	case "1":
		if t.VehicleNo == "" && t.TransporterID == "" {
			f["vehicleNo"] = "Enter the vehicle number, or the transporter id to let the transporter add it later."
		}
		if t.VehicleNo != "" && !vehiclePattern.MatchString(t.VehicleNo) {
			f["vehicleNo"] = "Enter a vehicle number like MH04AB1234."
		}
	case "2", "3", "4":
		if t.TransDocNo == "" {
			f["transDocNo"] = "Enter the railway receipt, airway bill or bill of lading number."
		}
		if t.TransDocDate == nil {
			f["transDocDate"] = "Enter its date."
		}
		t.VehicleNo = ""
	}
	if s := t.ShipTo; s != nil {
		s.Line1, s.Line2, s.City = strings.TrimSpace(s.Line1), strings.TrimSpace(s.Line2), strings.TrimSpace(s.City)
		s.PostalCode, s.StateCode = strings.TrimSpace(s.PostalCode), strings.TrimSpace(s.StateCode)
		if s.Line1 == "" && s.City == "" && s.PostalCode == "" {
			t.ShipTo = nil
		} else {
			if s.Line1 == "" {
				f["shipTo.line1"] = "Enter the delivery address."
			}
			if len(s.City) < 3 {
				f["shipTo.city"] = "Enter the city."
			}
			if pin(s.PostalCode) == 0 {
				f["shipTo.postalCode"] = "Enter a 6-digit PIN code."
			}
			if tax.StateName(s.StateCode) == "" || s.StateCode == Export {
				f["shipTo.stateCode"] = "Choose the state in India the goods go to."
			}
		}
	}
	return f
}

// EWBPayload is the portal's "generate e-way bill" JSON. Field names are the portal's.
type EWBPayload struct {
	SupplyType      string      `json:"supplyType"`
	SubSupplyType   string      `json:"subSupplyType"`
	SubSupplyDesc   string      `json:"subSupplyDesc,omitempty"`
	DocType         string      `json:"docType"`
	DocNo           string      `json:"docNo"`
	DocDate         string      `json:"docDate"`
	FromGstin       string      `json:"fromGstin"`
	FromTrdName     string      `json:"fromTrdName"`
	FromAddr1       string      `json:"fromAddr1"`
	FromAddr2       string      `json:"fromAddr2,omitempty"`
	FromPlace       string      `json:"fromPlace"`
	FromPincode     int         `json:"fromPincode"`
	ActFromState    int         `json:"actFromStateCode"`
	FromStateCode   int         `json:"fromStateCode"`
	ToGstin         string      `json:"toGstin"`
	ToTrdName       string      `json:"toTrdName"`
	ToAddr1         string      `json:"toAddr1"`
	ToAddr2         string      `json:"toAddr2,omitempty"`
	ToPlace         string      `json:"toPlace"`
	ToPincode       int         `json:"toPincode"`
	ActToState      int         `json:"actToStateCode"`
	ToStateCode     int         `json:"toStateCode"`
	TransactionType int         `json:"transactionType"` // 1 regular, 2 bill to and ship to differ
	OtherValue      json.Number `json:"otherValue"`
	TotalValue      json.Number `json:"totalValue"`
	CgstValue       json.Number `json:"cgstValue"`
	SgstValue       json.Number `json:"sgstValue"`
	IgstValue       json.Number `json:"igstValue"`
	CessValue       json.Number `json:"cessValue"`
	TotInvValue     json.Number `json:"totInvValue"`
	TransporterID   string      `json:"transporterId,omitempty"`
	TransporterName string      `json:"transporterName,omitempty"`
	TransDocNo      string      `json:"transDocNo,omitempty"`
	TransMode       string      `json:"transMode"`
	TransDistance   string      `json:"transDistance"`
	TransDocDate    string      `json:"transDocDate,omitempty"`
	VehicleNo       string      `json:"vehicleNo,omitempty"`
	VehicleType     string      `json:"vehicleType,omitempty"`
	ItemList        []ewbItem   `json:"itemList"`
}

type ewbItem struct {
	ProductName   string      `json:"productName"`
	ProductDesc   string      `json:"productDesc"`
	HsnCode       int         `json:"hsnCode"`
	Quantity      json.Number `json:"quantity"`
	QtyUnit       string      `json:"qtyUnit"`
	CgstRate      json.Number `json:"cgstRate"`
	SgstRate      json.Number `json:"sgstRate"`
	IgstRate      json.Number `json:"igstRate"`
	CessRate      json.Number `json:"cessRate"`
	TaxableAmount json.Number `json:"taxableAmount"`
}

// Goods keeps the lines an e-way bill covers: goods, not services.
func Goods(lines []Line) []Line {
	var out []Line
	for _, l := range lines {
		if !l.Service && !strings.HasPrefix(l.HSN, "99") {
			out = append(out, l)
		}
	}
	return out
}

func stateNum(code string) int {
	n, _ := strconv.Atoi(code)
	return n
}

// BuildEWB turns a document and its Part B into the portal's JSON, with every problem in the
// document that would make the portal refuse it. Part B is checked separately, by Trans.Check.
func BuildEWB(d *EWBDoc, t *Trans) (*EWBPayload, []Problem) {
	var probs []Problem
	add := func(field, msg string, a ...any) { probs = append(probs, Problem{field, fmt.Sprintf(msg, a...)}) }

	// From: the dispatching branch. Its own GSTIN state wins over the address.
	fromState := d.From.StateCode
	if tax.StateName(fromState) == "" {
		fromState = tax.BranchState(d.From.Address.State, d.From.GSTIN)
	}
	switch {
	case d.From.GSTIN == "":
		add("from.gstin", "The company has no GSTIN. Add it under Admin → Company settings, or on the branch if it has its own.")
	case !tax.GSTINPattern.MatchString(d.From.GSTIN):
		add("from.gstin", "The GSTIN %s is not a valid GSTIN.", d.From.GSTIN)
	case fromState != "" && d.From.GSTIN[:2] != fromState:
		add("from.gstin", "The GSTIN %s belongs to %s, but the branch is in %s. Give the branch its own GSTIN under Admin → Branches.",
			d.From.GSTIN, tax.StateName(d.From.GSTIN[:2]), tax.StateName(fromState))
	}
	if fromState == "" && len(d.From.GSTIN) >= 2 {
		fromState = d.From.GSTIN[:2]
	}
	checkAddress(&probs, "from", "branch", d.From.Address)

	// To: bill-to party, and where the goods go.
	toGSTIN, toState := d.To.GSTIN, d.To.StateCode
	if d.To.Abroad {
		toGSTIN, toState = "URP", strconv.Itoa(ewbAbroad)
	} else {
		if toGSTIN == "" && d.SubSupply == SubOwnUse {
			add("to.gstin", "The receiving branch has no GSTIN. Add the company's GSTIN under Admin → Company settings, or the branch's own under Admin → Branches.")
		}
		if toGSTIN == "" {
			toGSTIN = "URP"
		} else if !tax.GSTINPattern.MatchString(toGSTIN) {
			add("to.gstin", "The GSTIN %s is not a valid GSTIN.", toGSTIN)
		}
		if toState == "" && len(d.To.GSTIN) >= 2 {
			toState = d.To.GSTIN[:2]
		}
	}
	dest := Address{Line1: d.To.Address.Line1, Line2: d.To.Address.Line2, City: d.To.Address.City, PostalCode: d.To.Address.PostalCode}
	actTo := toState
	txType := 1
	if s := t.ShipTo; s != nil {
		dest = Address{Line1: s.Line1, Line2: s.Line2, City: s.City, PostalCode: s.PostalCode}
		actTo, txType = s.StateCode, 2
	} else if d.To.Abroad {
		add("shipTo", "For an export, enter the port or place in India the goods are taken to, under Delivery address.")
	} else {
		checkAddress(&probs, "to", d.To.Who, d.To.Address)
	}

	if !docNo(d.Number) {
		add("number", "The number %s can't be reported: the portal takes up to 16 letters, digits, / and -, not starting with 0, / or -.", d.Number)
	}
	goods := Goods(d.Lines)
	if len(goods) == 0 {
		add("lines", "The document has no goods: services need no e-way bill.")
	}

	p := &EWBPayload{
		SupplyType: "O", SubSupplyType: d.SubSupply, DocType: d.DocType, DocNo: d.Number, DocDate: d.Date.Format("02/01/2006"),
		FromGstin: d.From.GSTIN, FromTrdName: clip(d.From.Name, 100), FromAddr1: clip(d.From.Address.Line1, 120),
		FromAddr2: clip(d.From.Address.Line2, 120), FromPlace: clip(d.From.Address.City, 50), FromPincode: pin(d.From.Address.PostalCode),
		ActFromState: stateNum(fromState), FromStateCode: stateNum(fromState),
		ToGstin: toGSTIN, ToTrdName: clip(d.To.Name, 100), ToAddr1: clip(orDash(dest.Line1), 120), ToAddr2: clip(dest.Line2, 120),
		ToPlace: clip(orDash(dest.City), 50), ToPincode: pin(dest.PostalCode), ActToState: stateNum(actTo), ToStateCode: stateNum(toState),
		TransactionType: txType,
		OtherValue:      num(d.Other), TotalValue: num(d.Taxable), CgstValue: num(d.CGST), SgstValue: num(d.SGST), IgstValue: num(d.IGST),
		CessValue: "0", TotInvValue: num(d.Total),
		TransporterID: t.TransporterID, TransporterName: clip(t.TransporterName, 100), TransDocNo: t.TransDocNo,
		TransMode: t.Mode, TransDistance: strconv.Itoa(t.DistanceKm), VehicleNo: t.VehicleNo,
	}
	if t.TransDocDate != nil {
		if dt, err := time.Parse(tax.DateLayout, *t.TransDocDate); err == nil {
			p.TransDocDate = dt.Format("02/01/2006")
		}
	}
	if t.VehicleNo != "" {
		p.VehicleType = t.VehicleType
	}
	if p.ToPincode == 0 && d.To.Abroad {
		p.ToPincode = 999999
	}
	for i, l := range goods {
		if !tax.HSNPattern.MatchString(l.HSN) {
			add(fmt.Sprintf("lines.%d.hsn", i), "%s has HSN %q: the portal needs 4, 6 or 8 digits.", orDash(l.Description), l.HSN)
		}
		hsn, _ := strconv.Atoi(l.HSN)
		it := ewbItem{
			ProductName: clip(orDash(l.Description), 100), ProductDesc: clip(orDash(l.Description), 100), HsnCode: hsn,
			Quantity: num(l.Quantity), QtyUnit: UQC(l.Unit), CgstRate: "0", SgstRate: "0", IgstRate: "0", CessRate: "0",
			TaxableAmount: num(l.Taxable),
		}
		if rate := fixed(l.GSTRate, tax.ScaleMoney); rate > 0 {
			if d.Intra {
				half := tax.Money(rate / 2)
				if rate%2 != 0 {
					half = tax.FormatFixed(rate*5, 3) // 0.5 paise-of-percent: keep three places
				}
				it.CgstRate, it.SgstRate = num(half), num(half)
			} else {
				it.IgstRate = num(l.GSTRate)
			}
		}
		p.ItemList = append(p.ItemList, it)
	}
	return p, probs
}

// ist is India Standard Time, in which the portal counts the days an e-way bill is valid.
var ist = time.FixedZone("IST", 5*3600+1800)

// Validity is when an e-way bill stops being valid: one day for each 200 km (20 km for
// over-dimensional cargo) or part of it, where the first day runs to midnight of the day after it
// starts, counted from when Part B is first given.
func Validity(from time.Time, km int, vehicleType string) time.Time {
	per := 200.0
	if vehicleType == "O" {
		per = 20
	}
	days := max(int(math.Ceil(float64(max(km, 1))/per)), 1)
	d := from.In(ist)
	end := time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 0, ist).AddDate(0, 0, days)
	return end.UTC()
}
