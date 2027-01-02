// Package einvoice reports B2B and export sales invoices and credit notes to the GST Invoice
// Registration Portal (IRP) and keeps what it answers: the IRN, the acknowledgement and the signed
// QR code that the printed copy must carry.
//
// The JSON follows the portal's e-invoice schema, version 1.1. Each company chooses how the portal
// is reached: sandbox, which answers here without leaving the server so the whole flow can be tried
// safely, or live, through the company's GST Suvidha Provider (GSP). Passwords and client secrets
// come from the server's environment, never from the database.
package einvoice

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"spjerp/internal/tax"
)

// Document types as the portal names them.
const (
	TypeInvoice    = "INV"
	TypeCreditNote = "CRN"
)

// Doc is what a sales invoice or credit note says, read from the database.
type Doc struct {
	Kind        string // TypeInvoice or TypeCreditNote
	Number      string
	Date        time.Time
	SellerGSTIN string
	SellerName  string
	SellerTrade string
	Seller      Address
	SellerState string // GST state code of the branch
	Buyer       Party
	PlaceOfSup  string
	Intra       bool
	Lines       []Line
	Taxable     string
	CGST        string
	SGST        string
	IGST        string
	RoundOff    string
	Total       string
	RefNumber   string // credit notes: the invoice they reduce
	RefDate     time.Time
	FiscalStart int // month the company's financial year starts
}

// Address is a postal address as kept on branches and customers.
type Address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postalCode"`
}

// Party is the buyer as printed on the document.
type Party struct {
	Name      string  `json:"name"`
	GSTIN     string  `json:"gstin"`
	StateCode string  `json:"stateCode"`
	Address   Address `json:"address"`
}

// Line is one line of the document; amounts are decimal strings as stored.
type Line struct {
	Description string
	HSN         string
	Service     bool
	Quantity    string
	Unit        string
	Rate        string
	Taxable     string
	GSTRate     string
	CGST        string
	SGST        string
	IGST        string
	Total       string
	GSTSupply   string
}

// Payload is the portal's e-invoice JSON, schema 1.1. Field names are the portal's.
type Payload struct {
	Version  string     `json:"Version"`
	TranDtls tranDtls   `json:"TranDtls"`
	DocDtls  docDtls    `json:"DocDtls"`
	Seller   partyDtls  `json:"SellerDtls"`
	Buyer    partyDtls  `json:"BuyerDtls"`
	Items    []itemDtls `json:"ItemList"`
	ValDtls  valDtls    `json:"ValDtls"`
	RefDtls  *refDtls   `json:"RefDtls,omitempty"`
}

type tranDtls struct {
	TaxSch      string `json:"TaxSch"`
	SupTyp      string `json:"SupTyp"`
	RegRev      string `json:"RegRev"`
	IgstOnIntra string `json:"IgstOnIntra"`
}

type docDtls struct {
	Typ string `json:"Typ"`
	No  string `json:"No"`
	Dt  string `json:"Dt"`
}

type partyDtls struct {
	Gstin string `json:"Gstin"`
	LglNm string `json:"LglNm"`
	TrdNm string `json:"TrdNm,omitempty"`
	Pos   string `json:"Pos,omitempty"`
	Addr1 string `json:"Addr1"`
	Addr2 string `json:"Addr2,omitempty"`
	Loc   string `json:"Loc"`
	Pin   int    `json:"Pin"`
	Stcd  string `json:"Stcd"`
}

type itemDtls struct {
	SlNo       string      `json:"SlNo"`
	PrdDesc    string      `json:"PrdDesc"`
	IsServc    string      `json:"IsServc"`
	HsnCd      string      `json:"HsnCd"`
	Qty        json.Number `json:"Qty"`
	Unit       string      `json:"Unit"`
	UnitPrice  json.Number `json:"UnitPrice"`
	TotAmt     json.Number `json:"TotAmt"`
	Discount   json.Number `json:"Discount"`
	AssAmt     json.Number `json:"AssAmt"`
	GstRt      json.Number `json:"GstRt"`
	IgstAmt    json.Number `json:"IgstAmt"`
	CgstAmt    json.Number `json:"CgstAmt"`
	SgstAmt    json.Number `json:"SgstAmt"`
	TotItemVal json.Number `json:"TotItemVal"`
}

type valDtls struct {
	AssVal    json.Number `json:"AssVal"`
	CgstVal   json.Number `json:"CgstVal"`
	SgstVal   json.Number `json:"SgstVal"`
	IgstVal   json.Number `json:"IgstVal"`
	RndOffAmt json.Number `json:"RndOffAmt"`
	TotInvVal json.Number `json:"TotInvVal"`
}

type refDtls struct {
	PrecDocDtls []precDoc `json:"PrecDocDtls"`
}

type precDoc struct {
	InvNo string `json:"InvNo"`
	InvDt string `json:"InvDt"`
}

// Problem is one thing that stops the document being reported, in words for the user.
type Problem struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Export is the state code the portal uses for a buyer outside India.
const Export = "96"

// uqc maps the units used on items to the GST unit quantity codes the portal accepts.
var uqc = map[string]string{
	"NOS": "NOS", "PCS": "PCS", "KGS": "KGS", "GMS": "GMS", "TON": "TON", "QTL": "QTL", "LTR": "LTR", "MLT": "MLT",
	"MTR": "MTR", "CMS": "CMS", "KME": "KME", "SQM": "SQM", "SQF": "SQF", "CBM": "CBM", "BAG": "BAG", "BOX": "BOX",
	"BTL": "BTL", "CAN": "CAN", "CTN": "CTN", "DOZ": "DOZ", "PAC": "PAC", "PKT": "PAC", "PRS": "PRS", "ROL": "ROL",
	"SET": "SET", "UNT": "UNT", "BDL": "BDL", "DRM": "DRM", "TBS": "TBS", "NUMBERS": "NOS",
}

// UQC is the unit code the portal will accept for a unit kept on an item; OTH when it has none.
func UQC(unit string) string {
	if c, ok := uqc[strings.ToUpper(strings.TrimSpace(unit))]; ok {
		return c
	}
	return "OTH"
}

// num turns a stored decimal into a JSON number without trailing zeros: "2.000" → 2, "59.50" → 59.5.
func num(s string) json.Number {
	s = strings.TrimSpace(s)
	if s == "" {
		return "0"
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "" || s == "-" || s == "-0" {
		return "0"
	}
	return json.Number(s)
}

// fixed reads a decimal string at the given scale; malformed reads as 0, since it came from the database.
func fixed(s string, scale int) int64 {
	v, _ := tax.ParseFixed(strings.TrimSpace(s), scale)
	return v
}

// Build turns a document into the portal's JSON, with every problem that would make the portal
// refuse it. A document with problems is not sent.
func Build(d *Doc) (*Payload, []Problem) {
	var probs []Problem
	add := func(field, msg string, a ...any) { probs = append(probs, Problem{field, fmt.Sprintf(msg, a...)}) }

	export := d.Buyer.StateCode == Export || d.PlaceOfSup == Export
	sup := "B2B"
	if export {
		sup = "EXPWOP"
		if fixed(d.IGST, tax.ScaleMoney) > 0 {
			sup = "EXPWP"
		}
	}

	// Seller
	switch {
	case d.SellerGSTIN == "":
		add("seller.gstin", "This document has no saved issuing GSTIN. Generation waits for evidence and approval.")
	case !tax.GSTINPattern.MatchString(d.SellerGSTIN):
		add("seller.gstin", "The seller GSTIN %s is not a valid GSTIN.", d.SellerGSTIN)
	case d.SellerState != "" && d.SellerGSTIN[:2] != d.SellerState:
		add("seller.gstin", "The seller GSTIN %s belongs to %s, but the branch is in %s. Give the branch its own GSTIN under Admin → Branches.",
			d.SellerGSTIN, tax.StateName(d.SellerGSTIN[:2]), tax.StateName(d.SellerState))
	}
	checkAddress(&probs, "seller", "branch", d.Seller)
	sellerState := d.SellerState
	if sellerState == "" && len(d.SellerGSTIN) >= 2 {
		sellerState = d.SellerGSTIN[:2]
	}

	// Buyer
	buyer := partyDtls{LglNm: clip(d.Buyer.Name, 100), Pos: d.PlaceOfSup, Stcd: d.Buyer.StateCode}
	if export {
		buyer.Gstin, buyer.Pos, buyer.Stcd, buyer.Pin = "URP", Export, Export, 999999
		buyer.Addr1, buyer.Loc = clip(orDash(d.Buyer.Address.Line1), 100), clip(orDash(d.Buyer.Address.City), 50)
		buyer.Addr2 = clip(d.Buyer.Address.Line2, 100)
	} else {
		buyer.Gstin = d.Buyer.GSTIN
		switch {
		case d.Buyer.GSTIN == "":
			add("buyer.gstin", "The customer has no GSTIN, so this is a B2C sale: e-invoicing does not apply.")
		case !tax.GSTINPattern.MatchString(d.Buyer.GSTIN):
			add("buyer.gstin", "The customer GSTIN %s is not a valid GSTIN. Correct it under Sales → Customers.", d.Buyer.GSTIN)
		case d.Buyer.GSTIN == d.SellerGSTIN:
			add("buyer.gstin", "The customer GSTIN is the same as the seller's.")
		}
		checkAddress(&probs, "buyer", "customer", d.Buyer.Address)
		buyer.Addr1, buyer.Addr2 = clip(d.Buyer.Address.Line1, 100), clip(d.Buyer.Address.Line2, 100)
		buyer.Loc, buyer.Pin = clip(d.Buyer.Address.City, 50), pin(d.Buyer.Address.PostalCode)
		if buyer.Stcd == "" && len(d.Buyer.GSTIN) >= 2 {
			buyer.Stcd = d.Buyer.GSTIN[:2]
		}
	}

	// Document
	if !docNo(d.Number) {
		add("number", "%s", numberProblem(d.Number))
	}
	if len(d.Lines) == 0 {
		add("lines", "The document has no lines.")
	}
	taxable, outside := false, false
	for _, l := range d.Lines {
		switch l.GSTSupply {
		case "non_gst":
			outside = true
		case "nil", "exempt":
		default:
			if fixed(l.GSTRate, tax.ScalePct) > 0 || fixed(l.CGST, tax.ScaleMoney)+fixed(l.SGST, tax.ScaleMoney)+fixed(l.IGST, tax.ScaleMoney) > 0 {
				taxable = true
			}
		}
	}
	if outside && taxable {
		add("lines", "A non-GST supply is invoiced separately from a taxable supply. Issue the taxable delivery charge on its own invoice.")
	} else if !taxable && len(d.Lines) > 0 {
		add("lines", "This supply has no taxable GST line, so e-invoicing does not apply.")
	}
	if len(d.Lines) > 1000 {
		add("lines", "The portal takes at most 1000 lines per document.")
	}

	p := &Payload{
		Version:  "1.1",
		TranDtls: tranDtls{TaxSch: "GST", SupTyp: sup, RegRev: "N", IgstOnIntra: "N"},
		DocDtls:  docDtls{Typ: d.Kind, No: d.Number, Dt: d.Date.Format("02/01/2006")},
		Seller: partyDtls{
			Gstin: d.SellerGSTIN, LglNm: clip(d.SellerName, 100), TrdNm: clip(d.SellerTrade, 100),
			Addr1: clip(d.Seller.Line1, 100), Addr2: clip(d.Seller.Line2, 100), Loc: clip(d.Seller.City, 50),
			Pin: pin(d.Seller.PostalCode), Stcd: sellerState,
		},
		Buyer: buyer,
		ValDtls: valDtls{
			AssVal: num(d.Taxable), CgstVal: num(d.CGST), SgstVal: num(d.SGST), IgstVal: num(d.IGST),
			RndOffAmt: num(d.RoundOff), TotInvVal: num(d.Total),
		},
	}
	if p.Seller.TrdNm == p.Seller.LglNm {
		p.Seller.TrdNm = ""
	}
	for i, l := range d.Lines {
		if !tax.HSNPattern.MatchString(l.HSN) {
			add(fmt.Sprintf("lines.%d.hsn", i), "Line %d (%s) has HSN %q: the portal needs 4, 6 or 8 digits.", i+1, l.Description, l.HSN)
		}
		qty, rate, taxable := fixed(l.Quantity, tax.ScaleQty), fixed(l.Rate, tax.ScaleMoney), fixed(l.Taxable, tax.ScaleMoney)
		gross := tax.MulDiv(qty, rate, 1, 1000)
		disc := max(gross-taxable, 0)
		service := l.Service || strings.HasPrefix(l.HSN, "99")
		it := itemDtls{
			SlNo: fmt.Sprint(i + 1), PrdDesc: clip(orDash(l.Description), 300), IsServc: yn(service), HsnCd: l.HSN,
			Qty: num(l.Quantity), Unit: UQC(l.Unit), UnitPrice: num(l.Rate),
			TotAmt: num(tax.Money(gross)), Discount: num(tax.Money(disc)), AssAmt: num(l.Taxable), GstRt: num(l.GSTRate),
			IgstAmt: num(l.IGST), CgstAmt: num(l.CGST), SgstAmt: num(l.SGST), TotItemVal: num(l.Total),
		}
		p.Items = append(p.Items, it)
	}
	if d.Kind == TypeCreditNote && d.RefNumber != "" {
		p.RefDtls = &refDtls{PrecDocDtls: []precDoc{{InvNo: d.RefNumber, InvDt: d.RefDate.Format("02/01/2006")}}}
	}
	return p, probs
}

func checkAddress(probs *[]Problem, field, who string, a Address) {
	add := func(f, msg string) { *probs = append(*probs, Problem{field + ".address." + f, msg}) }
	where := "Admin → Branches"
	if who == "customer" {
		where = "Sales → Customers"
	}
	if len(strings.TrimSpace(a.Line1)) < 1 {
		add("line1", fmt.Sprintf("The %s address has no first line. Add it under %s.", who, where))
	}
	if len(strings.TrimSpace(a.City)) < 3 {
		add("city", fmt.Sprintf("The %s address needs a city of at least 3 letters. Add it under %s.", who, where))
	}
	if p := pin(a.PostalCode); p < 100000 || p > 999999 {
		add("postalCode", fmt.Sprintf("The %s address needs a 6-digit PIN code. Add it under %s.", who, where))
	}
}

func pin(s string) int {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if len(s) != 6 {
		return 0
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// numberProblem says why the portal refuses a document number. A 16-character number that starts
// with 0 comes from a branch code that starts with 0 (DUET-FIX 13): that is said plainly, since
// only a change of code or numbering, the owner's choice, makes such numbers reportable.
func numberProblem(n string) string {
	if len(n) == 16 && n[0] == '0' {
		return fmt.Sprintf("The number %s can't be reported: it starts with 0 because its branch code %s does, and the GST portal does not take a number starting with 0. "+
			"Changing the branch code or its numbering needs the owner's written choice; issued numbers stay as they are.", n, n[:4])
	}
	return fmt.Sprintf("The number %s can't be reported: the portal takes up to 16 letters, digits, / and -, not starting with 0, / or -.", n)
}

// docNo follows the portal's rule for document numbers.
func docNo(s string) bool {
	if len(s) < 1 || len(s) > 16 || s[0] == '0' || s[0] == '/' || s[0] == '-' {
		return false
	}
	for _, c := range s {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '/' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func yn(b bool) string {
	if b {
		return "Y"
	}
	return "N"
}

// FiscalYear is the financial year in the form the IRN uses, 2026-27.
func FiscalYear(d time.Time, startMonth int) string {
	if startMonth < 1 || startMonth > 12 {
		startMonth = 4
	}
	y := d.Year()
	if int(d.Month()) < startMonth {
		y--
	}
	if startMonth == 1 {
		return fmt.Sprint(y)
	}
	return fmt.Sprintf("%d-%02d", y, (y+1)%100)
}
