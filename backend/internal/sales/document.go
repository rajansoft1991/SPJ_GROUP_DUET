package sales

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/mail"
	"spjerp/internal/pdfdoc"
	"spjerp/internal/tax"
)

// printData is what a printed copy of an invoice shows, for the browser print view and the PDF.
type printData struct {
	Invoice *invoiceView         `json:"invoice"`
	Company printCompany         `json:"company"`
	Branch  printBranch          `json:"branch"`
	EInv    *einvoice.Printed    `json:"einvoice"`
	EWB     *einvoice.PrintedEWB `json:"ewaybill"`
}

type printCompany struct {
	LegalName string          `json:"legalName"`
	GSTIN     string          `json:"gstin"`
	Address   json.RawMessage `json:"address"`
	Currency  string          `json:"currency"`
}

type printBranch struct {
	Name      string          `json:"name"`
	Address   json.RawMessage `json:"address"`
	StateCode string          `json:"stateCode"`
	State     string          `json:"state"`
}

func (h *Handler) loadPrint(q *req, tx pgx.Tx, id uuid.UUID) (*printData, error) {
	d := &printData{}
	var err error
	if d.Invoice, err = h.loadInvoice(q, tx, id); err != nil {
		return nil, err
	}
	if !d.Invoice.Can["print"] {
		return nil, forbidden("You cannot print invoices at " + d.Invoice.Branch.Name + ".")
	}
	var state string
	if err := tx.QueryRow(q.ctx, `
		SELECT c.legal_name, COALESCE(NULLIF(b.gstin, ''), c.tax_id, ''), c.base_currency,
		       COALESCE((SELECT h.address FROM branches h WHERE h.company_id = c.id AND h.kind = 'head_office' AND h.is_active LIMIT 1), '{}'),
		       b.name, COALESCE(b.address, '{}'), COALESCE(b.address->>'state', '')
		  FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, q.company, d.Invoice.Branch.ID).
		Scan(&d.Company.LegalName, &d.Company.GSTIN, &d.Company.Currency, &d.Company.Address, &d.Branch.Name, &d.Branch.Address, &state); err != nil {
		return nil, err
	}
	d.Branch.StateCode = tax.StateCodeOf(state)
	d.Branch.State = tax.StateName(d.Branch.StateCode)
	if d.EInv, err = einvoice.ForPrint(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
		return nil, err
	}
	if d.EWB, err = einvoice.EWBForPrint(q.ctx, tx, einvoice.DocInvoice, id); err != nil {
		return nil, err
	}
	return d, nil
}

type printAddress struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	PostalCode string `json:"postalCode"`
	State      string `json:"state"`
}

func addressLine(raw json.RawMessage, withState bool) string {
	var a printAddress
	_ = json.Unmarshal(raw, &a)
	city := strings.TrimSpace(strings.Join(nonEmpty(a.City, a.PostalCode), " "))
	parts := nonEmpty(a.Line1, a.Line2, city)
	if withState {
		parts = append(parts, nonEmpty(a.State)...)
	}
	return strings.Join(parts, ", ")
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func showDate(s string) string {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return s
	}
	return t.Format("02 Jan 2006")
}

var ist = time.FixedZone("IST", 5*3600+1800)

// pdfDoc turns the print data into the PDF layout.
func (d *printData) pdfDoc() pdfdoc.Doc {
	inv := d.Invoice
	var c struct {
		Name      string          `json:"name"`
		GSTIN     string          `json:"gstin"`
		StateCode string          `json:"stateCode"`
		State     string          `json:"state"`
		Address   json.RawMessage `json:"address"`
	}
	_ = json.Unmarshal(inv.Customer, &c)
	doc := pdfdoc.Doc{
		Title:  "Tax invoice",
		Seller: pdfdoc.Party{Name: d.Company.LegalName, Address: addressLine(d.Company.Address, true), GSTIN: d.Company.GSTIN},
		BillTo: pdfdoc.Party{Name: c.Name, Address: addressLine(c.Address, false), GSTIN: c.GSTIN,
			Extra: []string{fmt.Sprintf("State: %s, code %s", c.State, c.StateCode)}},
		Intra:  inv.SupplyType == "intra",
		Total:  inv.Total,
		Notes:  inv.Notes,
		Footer: "This is a computer-generated invoice.",
	}
	switch inv.Status {
	case "draft":
		doc.Title, doc.Watermark = "Draft - not a tax invoice", "Draft"
	case "cancelled":
		doc.Title, doc.Watermark = "Tax invoice - cancelled", "Cancelled"
		if inv.CancelReason != nil && inv.CancelledAt != nil {
			doc.Cancelled = fmt.Sprintf("Cancelled on %s: %s", inv.CancelledAt.In(ist).Format("02 Jan 2006"), *inv.CancelReason)
		}
	}
	if inv.PlaceOfSupply == "96" {
		doc.Footer = "Supply meant for export. " + doc.Footer
	}
	number := "-"
	if inv.Number != nil {
		number = *inv.Number
	}
	issued := d.Branch.Name
	if a := addressLine(d.Branch.Address, true); a != "" {
		issued += ", " + a
	}
	doc.Meta = [][2]string{
		{"Invoice no.", number},
		{"Invoice date", showDate(inv.InvoiceDate)},
		{"Due date", showDate(inv.DueDate)},
		{"Place of supply", fmt.Sprintf("%s (%s)", inv.PlaceName, inv.PlaceOfSupply)},
		{"Issued from", issued},
	}
	if inv.Reference != "" {
		doc.Meta = append(doc.Meta, [2]string{"Reference", inv.Reference})
	}
	for _, l := range inv.Lines {
		doc.Lines = append(doc.Lines, pdfdoc.Line{Description: l.Description, HSN: l.HSN, Quantity: l.Quantity, Unit: l.Unit,
			Rate: l.Rate, DiscountPct: l.DiscountPct, Taxable: l.Taxable, GSTRate: l.GSTRate, CGST: l.CGST, SGST: l.SGST,
			IGST: l.IGST, Total: l.Total})
	}
	doc.Totals = [][2]string{{"Taxable value", inv.Subtotal}}
	if doc.Intra {
		doc.Totals = append(doc.Totals, [2]string{"CGST", inv.CGST}, [2]string{"SGST", inv.SGST})
	} else {
		doc.Totals = append(doc.Totals, [2]string{"IGST", inv.IGST})
	}
	doc.Totals = append(doc.Totals, [2]string{"Round off", inv.RoundOff})
	if e := d.EInv; e != nil {
		doc.EInvoice = &pdfdoc.EInvoice{IRN: e.IRN, AckNo: e.AckNo, AckDate: e.AckAt.In(ist).Format("02 Jan 2006 15:04"),
			SignedQR: e.SignedQR, Sandbox: e.Sandbox}
	}
	if e := d.EWB; e != nil {
		line := "E-way bill " + e.EWBNo + ", " + e.EWBAt.In(ist).Format("02 Jan 2006 15:04")
		if e.ValidUpto != nil {
			line += ", valid till " + e.ValidUpto.In(ist).Format("02 Jan 2006 15:04")
		}
		if e.VehicleNo != nil && *e.VehicleNo != "" {
			line += ", vehicle " + *e.VehicleNo
		}
		if e.Sandbox {
			line += " (sandbox)"
		}
		doc.EWayBill = line
	}
	if inv.Status == "posted" && inv.PrintCount > 0 {
		doc.CopyLabel = "Generated copy"
	}
	return doc
}

func (d *printData) fileName() string {
	n := "draft-" + d.Invoice.ID.String()[:8]
	if d.Invoice.Number != nil {
		n = *d.Invoice.Number
	}
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, n)
	return "invoice-" + clean + ".pdf"
}

// invoicePDF answers the invoice as a PDF file made on the server.
func (h *Handler) invoicePDF(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	q := begin(r)
	var d *printData
	err := h.tx(q, resInvoice, authz.Print, func(tx pgx.Tx) (err error) {
		if d, err = h.loadPrint(q, tx, id); err != nil {
			return err
		}
		q.audit(tx, "sales.invoice_pdf", "sales_invoice", id.String(), map[string]any{"status": d.Invoice.Status})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := pdfdoc.Invoice(d.pdfDoc())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+d.fileName()+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

type emailInput struct {
	To      string `json:"to"`
	Cc      string `json:"cc"`
	Subject string `json:"subject"`
	Message string `json:"message"`
}

type emailRow struct {
	To     []string  `json:"to"`
	Cc     []string  `json:"cc"`
	SentBy string    `json:"sentBy"`
	SentAt time.Time `json:"sentAt"`
}

func loadEmails(q *req, tx pgx.Tx, id uuid.UUID) ([]emailRow, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT e.recipients, e.cc, u.full_name, e.sent_at FROM document_emails e JOIN users u ON u.id = e.sent_by
		 WHERE e.doc_type = 'sales.invoice' AND e.doc_id = $1 ORDER BY e.sent_at DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (emailRow, error) {
		var e emailRow
		err := row.Scan(&e.To, &e.Cc, &e.SentBy, &e.SentAt)
		return e, err
	})
}

// emailInvoice sends an approved invoice as a PDF attachment to the addresses given.
func (h *Handler) emailInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "invoiceID")
	if !ok {
		return
	}
	var in emailInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := map[string]string{}
	to, err := mail.ParseList(in.To)
	if err != nil {
		f["to"] = err.Error() + "."
	} else if len(to) == 0 {
		f["to"] = "Enter at least one email address."
	}
	cc, err := mail.ParseList(in.Cc)
	if err != nil {
		f["cc"] = err.Error() + "."
	}
	if len(to)+len(cc) > 10 {
		f["to"] = "Send to at most 10 addresses in all."
	}
	subject, message := strings.TrimSpace(in.Subject), strings.TrimSpace(in.Message)
	if len(subject) > 200 || strings.ContainsAny(subject, "\r\n") {
		f["subject"] = "Keep the subject on one line, under 200 characters."
	}
	if len(message) > 5000 {
		f["message"] = "Keep the message under 5,000 characters."
	}
	if len(f) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
		return
	}
	if !h.mail.Configured() {
		httpx.Fail(w, http.StatusConflict, "email_not_set_up",
			"Email is not set up on this server yet. The administrator needs to fill SMTP_HOST, SMTP_USER, SMTP_PASSWORD and MAIL_FROM.")
		return
	}
	q := begin(r)
	var d *printData
	err = h.tx(q, resInvoice, authz.Print, func(tx pgx.Tx) (err error) {
		if d, err = h.loadPrint(q, tx, id); err != nil {
			return err
		}
		if d.Invoice.Status != "posted" {
			return conflict("not_approved", "Only an approved invoice can be sent by email.")
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := pdfdoc.Invoice(d.pdfDoc())
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	number := *d.Invoice.Number
	if subject == "" {
		subject = fmt.Sprintf("Invoice %s from %s", number, d.Company.LegalName)
	}
	if message == "" {
		message = fmt.Sprintf("Dear %s,\n\nPlease find attached invoice %s dated %s for %s, due on %s.\n\nRegards,\n%s",
			customerName(d.Invoice.Customer), number, showDate(d.Invoice.InvoiceDate), tax.Rupees(mustPaise(d.Invoice.Total)),
			showDate(d.Invoice.DueDate), d.Company.LegalName)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	err = h.mail.Send(ctx, mail.Message{To: to, Cc: cc, ReplyTo: q.p.Email, Subject: subject, Body: message,
		Attachments: []mail.Attachment{{Name: d.fileName(), ContentType: "application/pdf", Data: out}}})
	if err != nil {
		slog.Error("email invoice", "err", err, "invoice", id)
		msg := "The email server did not accept the message. Please check the addresses, or ask the administrator to check the SMTP settings."
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "The email server did not answer in time. Please try again."
		}
		httpx.Fail(w, http.StatusBadGateway, "email_failed", msg)
		return
	}
	emailID, _ := uuid.NewV7()
	err = h.tx(q, resInvoice, authz.Print, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO document_emails (id, company_id, branch_id, doc_type, doc_id, recipients, cc, subject, sent_by)
			VALUES ($1, $2, $3, 'sales.invoice', $4, $5, $6, $7, $8)`,
			emailID, q.company, d.Invoice.Branch.ID, id, to, cc, subject, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "sales.invoice_emailed", "sales_invoice", id.String(), map[string]any{"number": number, "to": to, "cc": cc})
		return nil
	})
	if err != nil {
		// The email went out; only the record failed. Say so rather than invite a second send.
		slog.Error("record invoice email", "err", err, "invoice", id)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"sent": true, "to": to, "cc": cc})
}

func mustPaise(s string) int64 {
	v, _ := tax.ParseFixed(s, tax.ScaleMoney)
	return v
}
