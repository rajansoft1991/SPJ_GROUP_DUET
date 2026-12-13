// Package pdfdoc lays out GST documents (tax invoices today) as PDF files on the server, so they
// can be downloaded or sent by email without a browser. The layout follows the browser print view.
//
// Text is set in DejaVu Sans, embedded in the binary, which covers Latin scripts and the rupee
// sign. Names written in Devanagari or other Indian scripts are not covered by that font.
package pdfdoc

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
	"rsc.io/qr"

	"spjerp/internal/tax"
)

//go:embed fonts/DejaVuSans.ttf
var fontRegular []byte

//go:embed fonts/DejaVuSans-Bold.ttf
var fontBold []byte

// Party is a seller or a buyer as printed.
type Party struct {
	Name    string
	Address string // one line, already joined
	Extra   []string
	GSTIN   string // empty prints "Unregistered" for a buyer
}

// Line is one row of the items table; amounts are decimal strings as the API returns them.
type Line struct {
	Description, HSN, Quantity, Unit, Rate, DiscountPct, Taxable, GSTRate, CGST, SGST, IGST, Total string
}

// EInvoice is the IRN block printed under the header.
type EInvoice struct {
	IRN, AckNo, AckDate, SignedQR string
	Sandbox                       bool
}

// Doc is everything a tax invoice prints.
type Doc struct {
	Title     string // "Tax invoice"
	Watermark string // "Draft" or "Cancelled"; empty for an approved invoice
	CopyLabel string // "Original", "Copy 2"; may be empty
	Seller    Party
	BillTo    Party
	Meta      [][2]string // label, value: invoice number, dates, place of supply ...
	Intra     bool
	Lines     []Line
	Totals    [][2]string // label, amount (decimal string)
	Total     string
	Notes     string
	Cancelled string // the cancellation line, if any
	Footer    string
	EInvoice  *EInvoice
	EWayBill  string // one line, if any
}

const (
	margin = 10.0
	pageW  = 210.0
	pageH  = 297.0
	bodyW  = pageW - 2*margin
)

// Amount formats a decimal string with Indian digit grouping, without the rupee sign.
func Amount(s string) string {
	v, err := tax.ParseFixed(strings.TrimSpace(s), tax.ScaleMoney)
	if err != nil {
		return s
	}
	return strings.Replace(tax.Rupees(v), "₹", "", 1)
}

// TrimZeros drops trailing zeros after the decimal point: "2.500" → "2.5", "18.00" → "18".
func TrimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// Invoice renders a tax invoice.
func Invoice(d Doc) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(false, margin)
	pdf.AddUTF8FontFromBytes("dv", "", fontRegular)
	pdf.AddUTF8FontFromBytes("dv", "B", fontBold)
	pdf.SetTitle(d.Title, true)
	pdf.SetCreator("SPJ GROUP ERP", true)
	pdf.AliasNbPages("{nb}")
	pdf.SetHeaderFuncMode(func() {
		if d.Watermark != "" {
			pdf.SetFont("dv", "B", 64)
			pdf.SetTextColor(225, 225, 225)
			pdf.TransformBegin()
			pdf.TransformRotate(30, pageW/2, pageH/2)
			w := pdf.GetStringWidth(strings.ToUpper(d.Watermark))
			pdf.Text(pageW/2-w/2, pageH/2+8, strings.ToUpper(d.Watermark))
			pdf.TransformEnd()
			pdf.SetTextColor(0, 0, 0)
		}
	}, true)
	pdf.SetFooterFunc(func() {
		pdf.SetY(pageH - 8)
		pdf.SetFont("dv", "", 7)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(bodyW/2, 4, d.Footer, "", 0, "L", false, 0, "")
		pdf.CellFormat(bodyW/2, 4, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()

	r := renderer{pdf: pdf, d: d}
	r.header()
	r.einvoice()
	r.parties()
	r.table()
	r.summary()
	r.signature()

	if err := pdf.Error(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type renderer struct {
	pdf *fpdf.Fpdf
	d   Doc
}

func (r renderer) font(style string, size float64) { r.pdf.SetFont("dv", style, size) }

func (r renderer) gray(on bool) {
	if on {
		r.pdf.SetTextColor(100, 100, 100)
	} else {
		r.pdf.SetTextColor(0, 0, 0)
	}
}

// ensure starts a new page when h millimetres no longer fit; it reports whether it did.
func (r renderer) ensure(h float64) bool {
	if r.pdf.GetY()+h <= pageH-margin-6 {
		return false
	}
	r.pdf.AddPage()
	return true
}

func (r renderer) header() {
	p, d := r.pdf, r.d
	top := p.GetY()
	r.font("B", 13)
	p.SetXY(margin, top)
	p.MultiCell(bodyW*0.62, 6, d.Seller.Name, "", "L", false)
	r.font("", 8.5)
	r.gray(true)
	if d.Seller.Address != "" {
		p.SetX(margin)
		p.MultiCell(bodyW*0.62, 4, d.Seller.Address, "", "L", false)
	}
	r.gray(false)
	if d.Seller.GSTIN != "" {
		p.SetX(margin)
		p.CellFormat(bodyW*0.62, 4.5, "GSTIN "+d.Seller.GSTIN, "", 1, "L", false, 0, "")
	}
	left := p.GetY()

	p.SetXY(margin+bodyW*0.62, top)
	r.font("B", 12)
	p.MultiCell(bodyW*0.38, 6, strings.ToUpper(d.Title), "", "R", false)
	if d.CopyLabel != "" {
		p.SetX(margin + bodyW*0.38)
		r.font("", 7.5)
		r.gray(true)
		p.CellFormat(bodyW*0.62, 4, d.CopyLabel, "", 1, "R", false, 0, "")
		r.gray(false)
	}
	y := max(left, p.GetY()) + 2
	p.SetLineWidth(0.6)
	p.Line(margin, y, margin+bodyW, y)
	p.SetLineWidth(0.2)
	p.SetY(y + 2)
}

func (r renderer) einvoice() {
	p, e := r.pdf, r.d.EInvoice
	if e == nil && r.d.EWayBill == "" {
		return
	}
	y := p.GetY()
	textW := bodyW
	if e != nil && e.SignedQR != "" {
		if code, err := qr.Encode(e.SignedQR, qr.L); err == nil {
			name := "qr-" + e.IRN
			p.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(code.PNG()))
			p.ImageOptions(name, margin+bodyW-30, y, 30, 30, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
			textW = bodyW - 33
		}
	}
	r.font("", 8)
	if e != nil {
		label := "e-Invoice"
		if e.Sandbox {
			label += " (sandbox, not valid for tax)"
		}
		r.font("B", 8)
		p.SetXY(margin, y)
		p.CellFormat(textW, 4.5, label, "", 1, "L", false, 0, "")
		r.font("", 8)
		p.SetX(margin)
		p.MultiCell(textW, 4, "IRN: "+e.IRN, "", "L", false)
		p.SetX(margin)
		p.CellFormat(textW, 4, fmt.Sprintf("Ack no. %s   Ack date %s", e.AckNo, e.AckDate), "", 1, "L", false, 0, "")
	} else {
		p.SetXY(margin, y)
	}
	if r.d.EWayBill != "" {
		p.SetX(margin)
		p.MultiCell(textW, 4, r.d.EWayBill, "", "L", false)
	}
	end := p.GetY()
	if e != nil && e.SignedQR != "" && textW < bodyW {
		end = max(end, y+30)
	}
	p.SetY(end + 2)
	p.SetDrawColor(200, 200, 200)
	p.Line(margin, p.GetY(), margin+bodyW, p.GetY())
	p.SetDrawColor(0, 0, 0)
	p.SetY(p.GetY() + 1)
}

func (r renderer) parties() {
	p, d := r.pdf, r.d
	half := bodyW / 2
	top := p.GetY() + 1

	p.SetXY(margin, top)
	r.font("B", 7)
	r.gray(true)
	p.CellFormat(half-3, 4, "BILL TO", "", 1, "L", false, 0, "")
	r.gray(false)
	r.font("B", 9)
	p.SetX(margin)
	p.MultiCell(half-3, 4.5, d.BillTo.Name, "", "L", false)
	r.font("", 8.5)
	for _, s := range append([]string{d.BillTo.Address}, d.BillTo.Extra...) {
		if s == "" {
			continue
		}
		p.SetX(margin)
		p.MultiCell(half-3, 4, s, "", "L", false)
	}
	p.SetX(margin)
	if d.BillTo.GSTIN != "" {
		p.CellFormat(half-3, 4.5, "GSTIN "+d.BillTo.GSTIN, "", 1, "L", false, 0, "")
	} else {
		p.CellFormat(half-3, 4.5, "Unregistered", "", 1, "L", false, 0, "")
	}
	leftEnd := p.GetY()

	p.SetY(top)
	lw := 28.0
	for _, m := range d.Meta {
		p.SetX(margin + half + 3)
		r.font("", 8.5)
		r.gray(true)
		y := p.GetY()
		p.CellFormat(lw, 4.5, m[0], "", 0, "L", false, 0, "")
		r.gray(false)
		r.font("B", 8.5)
		p.SetXY(margin+half+3+lw, y)
		p.MultiCell(half-3-lw, 4.5, m[1], "", "L", false)
	}
	end := max(leftEnd, p.GetY()) + 2
	p.SetDrawColor(200, 200, 200)
	p.Line(margin+half, top, margin+half, end-1)
	p.Line(margin, end, margin+bodyW, end)
	p.SetDrawColor(0, 0, 0)
	p.SetY(end + 3)
}

type col struct {
	title string
	w     float64
	align string
	get   func(i int, l Line) string
}

func (r renderer) columns() []col {
	cols := []col{
		{"#", 6, "C", func(i int, _ Line) string { return fmt.Sprint(i + 1) }},
		{"Description", 46, "L", func(_ int, l Line) string { return l.Description }},
		{"HSN/SAC", 15, "C", func(_ int, l Line) string { return l.HSN }},
		{"Qty", 17, "R", func(_ int, l Line) string { return TrimZeros(l.Quantity) + " " + l.Unit }},
		{"Rate", 16, "R", func(_ int, l Line) string { return Amount(l.Rate) }},
		{"Disc %", 10, "R", func(_ int, l Line) string {
			if v := TrimZeros(l.DiscountPct); v != "0" && v != "" {
				return v
			}
			return "-"
		}},
		{"Taxable", 18, "R", func(_ int, l Line) string { return Amount(l.Taxable) }},
		{"GST %", 10, "R", func(_ int, l Line) string { return TrimZeros(l.GSTRate) }},
	}
	if r.d.Intra {
		cols = append(cols,
			col{"CGST", 15, "R", func(_ int, l Line) string { return Amount(l.CGST) }},
			col{"SGST", 15, "R", func(_ int, l Line) string { return Amount(l.SGST) }})
	} else {
		cols[1].w += 12
		cols = append(cols, col{"IGST", 18, "R", func(_ int, l Line) string { return Amount(l.IGST) }})
	}
	return append(cols, col{"Amount", 22, "R", func(_ int, l Line) string { return Amount(l.Total) }})
}

func (r renderer) tableHead(cols []col) {
	p := r.pdf
	r.font("B", 7.5)
	p.SetFillColor(240, 240, 240)
	p.SetX(margin)
	for _, c := range cols {
		align := "C"
		if c.align == "L" {
			align = "L"
		}
		p.CellFormat(c.w, 6, c.title, "1", 0, align, true, 0, "")
	}
	p.Ln(6)
}

func (r renderer) table() {
	p := r.pdf
	cols := r.columns()
	r.tableHead(cols)
	const lh = 3.8
	for i, l := range r.d.Lines {
		r.font("", 7.5)
		desc := p.SplitText(cols[1].get(i, l), cols[1].w-2)
		h := float64(max(len(desc), 1))*lh + 2
		if r.ensure(h) {
			r.tableHead(cols)
			r.font("", 7.5)
		}
		y := p.GetY()
		x := margin
		for j, c := range cols {
			p.Rect(x, y, c.w, h, "D")
			if j == 1 {
				for k, s := range desc {
					p.SetXY(x+1, y+1+float64(k)*lh)
					p.CellFormat(c.w-2, lh, s, "", 0, "L", false, 0, "")
				}
			} else {
				if c.title == "Amount" {
					r.font("B", 7.5)
				}
				p.SetXY(x+0.5, y+1)
				p.CellFormat(c.w-1, lh, c.get(i, l), "", 0, c.align, false, 0, "")
				r.font("", 7.5)
			}
			x += c.w
		}
		p.SetXY(margin, y+h)
	}
	p.SetY(p.GetY() + 3)
}

func (r renderer) summary() {
	p, d := r.pdf, r.d
	sumW := 66.0
	leftW := bodyW - sumW - 6
	need := float64(len(d.Totals))*5 + 12
	r.font("", 8.5)
	words := p.SplitText(AmountInWords(d.Total), leftW)
	notes := p.SplitText(d.Notes, leftW)
	if n := float64(len(words)+len(notes))*4 + 14; n > need {
		need = n
	}
	r.ensure(need)
	top := p.GetY()

	p.SetXY(margin, top)
	r.font("B", 7)
	r.gray(true)
	p.CellFormat(leftW, 4, "AMOUNT IN WORDS", "", 1, "L", false, 0, "")
	r.gray(false)
	r.font("", 8.5)
	for _, s := range words {
		p.SetX(margin)
		p.CellFormat(leftW, 4, s, "", 1, "L", false, 0, "")
	}
	if d.Notes != "" {
		p.SetY(p.GetY() + 2)
		p.SetX(margin)
		r.font("B", 7)
		r.gray(true)
		p.CellFormat(leftW, 4, "NOTES", "", 1, "L", false, 0, "")
		r.gray(false)
		r.font("", 8.5)
		p.SetX(margin)
		p.MultiCell(leftW, 4, d.Notes, "", "L", false)
	}
	if d.Cancelled != "" {
		p.SetY(p.GetY() + 2)
		p.SetX(margin)
		r.font("B", 8.5)
		p.MultiCell(leftW, 4, d.Cancelled, "", "L", false)
	}
	leftEnd := p.GetY()

	x := margin + bodyW - sumW
	p.SetY(top)
	r.font("", 8.5)
	for _, t := range d.Totals {
		p.SetX(x)
		p.CellFormat(sumW/2, 5, t[0], "", 0, "L", false, 0, "")
		p.CellFormat(sumW/2, 5, Amount(t[1]), "", 1, "R", false, 0, "")
	}
	p.SetLineWidth(0.5)
	p.Line(x, p.GetY()+0.5, x+sumW, p.GetY()+0.5)
	p.SetLineWidth(0.2)
	p.SetY(p.GetY() + 1)
	p.SetX(x)
	r.font("B", 10.5)
	p.CellFormat(sumW/2, 7, "Total", "", 0, "L", false, 0, "")
	p.CellFormat(sumW/2, 7, "₹"+Amount(d.Total), "", 1, "R", false, 0, "")
	p.SetY(max(leftEnd, p.GetY()) + 6)
}

func (r renderer) signature() {
	p := r.pdf
	r.ensure(28)
	y := p.GetY()
	w := 70.0
	x := margin + bodyW - w
	r.font("B", 8.5)
	p.SetXY(x, y)
	p.MultiCell(w, 4.5, "For "+r.d.Seller.Name, "", "C", false)
	line := p.GetY() + 14
	p.SetDrawColor(120, 120, 120)
	p.Line(x+8, line, x+w-8, line)
	p.SetDrawColor(0, 0, 0)
	p.SetXY(x, line+1)
	r.font("", 7.5)
	r.gray(true)
	p.CellFormat(w, 4, "Authorised signatory", "", 1, "C", false, 0, "")
	r.gray(false)
}
