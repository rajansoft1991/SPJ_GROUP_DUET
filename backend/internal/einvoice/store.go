package einvoice

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// Modes of reaching the portal.
const (
	ModeSandbox = "sandbox"
	ModeLive    = "live"
)

// Document types as the rest of the system names them.
const (
	DocInvoice    = "sales.invoice"
	DocCreditNote = "sales.credit_note"
	DocPOSSale    = "pos.sale"
)

// Settings is a company's e-invoicing choice. Secrets are not part of it: see SecretNames.
type Settings struct {
	Enabled     bool    `json:"enabled"`
	AppliesFrom *string `json:"appliesFrom"`
	Mode        string  `json:"mode"`
	Provider    string  `json:"provider"`
	APIURL      string  `json:"apiUrl"`
	ClientID    string  `json:"clientId"`
	Username    string  `json:"username"`
}

// LoadSettings reads a company's settings; a company that never saved any has e-invoicing off, in sandbox.
func LoadSettings(ctx context.Context, tx pgx.Tx, company uuid.UUID) (Settings, error) {
	s := Settings{Mode: ModeSandbox}
	err := tx.QueryRow(ctx, `SELECT enabled, to_char(applies_from, 'YYYY-MM-DD'), mode, provider, api_url, client_id, username
		FROM einvoice_settings WHERE company_id = $1`, company).
		Scan(&s.Enabled, &s.AppliesFrom, &s.Mode, &s.Provider, &s.APIURL, &s.ClientID, &s.Username)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	return s, err
}

// Check tidies settings and lists what is wrong with them, by field.
func (s *Settings) Check() map[string]string {
	f := map[string]string{}
	s.Provider, s.APIURL = strings.TrimSpace(s.Provider), strings.TrimSpace(s.APIURL)
	s.ClientID, s.Username = strings.TrimSpace(s.ClientID), strings.TrimSpace(s.Username)
	if s.Mode != ModeSandbox && s.Mode != ModeLive {
		f["mode"] = "Choose sandbox or live."
	}
	if s.AppliesFrom != nil {
		v := strings.TrimSpace(*s.AppliesFrom)
		if v == "" {
			s.AppliesFrom = nil
		} else if _, err := time.Parse(tax.DateLayout, v); err != nil {
			f["appliesFrom"] = "Enter a date."
		} else {
			s.AppliesFrom = &v
		}
	}
	if s.Enabled && s.AppliesFrom == nil {
		f["appliesFrom"] = "Choose the date from which invoices are e-invoiced."
	}
	for k, v := range map[string]string{"provider": s.Provider, "clientId": s.ClientID, "username": s.Username} {
		if len(v) > 120 {
			f[k] = "Keep it under 120 characters."
		}
	}
	if s.APIURL != "" && !strings.HasPrefix(s.APIURL, "https://") {
		f["apiUrl"] = "Use the https address your GSP gave you."
	} else if len(s.APIURL) > 300 {
		f["apiUrl"] = "Keep it under 300 characters."
	}
	if s.Mode == ModeLive {
		if s.Provider == "" {
			f["provider"] = "Name your GST Suvidha Provider."
		}
		if s.APIURL == "" {
			f["apiUrl"] = "Enter your GSP's API address."
		}
		if s.Username == "" {
			f["username"] = "Enter the e-invoice API user name."
		}
	}
	return f
}

// SaveSettings stores a company's settings.
func SaveSettings(ctx context.Context, tx pgx.Tx, company, user uuid.UUID, s Settings) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO einvoice_settings (company_id, enabled, applies_from, mode, provider, api_url, client_id, username, updated_by, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
		ON CONFLICT (company_id) DO UPDATE SET enabled = $2, applies_from = $3, mode = $4, provider = $5, api_url = $6,
		       client_id = $7, username = $8, updated_by = $9, updated_at = now()`,
		company, s.Enabled, s.AppliesFrom, s.Mode, s.Provider, s.APIURL, s.ClientID, s.Username, user)
	return err
}

// Record is what was reported for one document.
type Record struct {
	ID           uuid.UUID       `json:"id"`
	Status       string          `json:"status"` // generated | failed | cancelled
	Mode         string          `json:"mode"`
	IRN          *string         `json:"irn"`
	AckNo        *string         `json:"ackNo"`
	AckAt        *time.Time      `json:"ackAt"`
	SignedQR     *string         `json:"signedQr"`
	Error        *string         `json:"error"`
	CancelReason *string         `json:"cancelReason"`
	CancelRemark *string         `json:"cancelRemark"`
	CancelledAt  *time.Time      `json:"cancelledAt"`
	CancelledBy  *string         `json:"cancelledBy"`
	CreatedBy    string          `json:"createdBy"`
	CreatedAt    time.Time       `json:"createdAt"`
	Payload      json.RawMessage `json:"-"`
}

func loadRecord(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID, lock bool) (*Record, error) {
	sql := `SELECT e.id, e.status, e.mode, e.irn, e.ack_no, e.ack_at, e.signed_qr, e.error, e.cancel_reason, e.cancel_remark,
		       e.cancelled_at, xu.full_name, cu.full_name, e.created_at, e.payload
		  FROM einvoices e JOIN users cu ON cu.id = e.created_by LEFT JOIN users xu ON xu.id = e.cancelled_by
		 WHERE e.doc_type = $1 AND e.doc_id = $2`
	if lock {
		sql += ` FOR UPDATE OF e`
	}
	r := &Record{}
	err := tx.QueryRow(ctx, sql, docType, docID).Scan(&r.ID, &r.Status, &r.Mode, &r.IRN, &r.AckNo, &r.AckAt, &r.SignedQR, &r.Error,
		&r.CancelReason, &r.CancelRemark, &r.CancelledAt, &r.CancelledBy, &r.CreatedBy, &r.CreatedAt, &r.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if r.IRN != nil {
		t := strings.TrimSpace(*r.IRN)
		r.IRN = &t
	}
	return r, err
}

// Active returns the IRN of a document's e-invoice while it stands on the portal, or "". A document
// with a standing e-invoice cannot be cancelled until the e-invoice is.
func Active(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) (string, error) {
	var irn string
	err := tx.QueryRow(ctx, `SELECT irn FROM einvoices WHERE doc_type = $1 AND doc_id = $2 AND status = 'generated'`,
		docType, docID).Scan(&irn)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return strings.TrimSpace(irn), err
}

// Printed is what the printed copy of a document shows of its e-invoice.
type Printed struct {
	IRN      string    `json:"irn"`
	AckNo    string    `json:"ackNo"`
	AckAt    time.Time `json:"ackAt"`
	SignedQR string    `json:"signedQr"`
	Sandbox  bool      `json:"sandbox"`
}

// ForPrint returns the standing e-invoice of a document, or nil.
func ForPrint(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) (*Printed, error) {
	p := &Printed{}
	var mode string
	err := tx.QueryRow(ctx, `SELECT irn, ack_no, ack_at, signed_qr, mode FROM einvoices
		WHERE doc_type = $1 AND doc_id = $2 AND status = 'generated'`, docType, docID).
		Scan(&p.IRN, &p.AckNo, &p.AckAt, &p.SignedQR, &mode)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	p.IRN, p.Sandbox = strings.TrimSpace(p.IRN), mode == ModeSandbox
	return p, err
}

// docInfo is a document as the e-invoice screens need it, beside what goes to the portal.
type docInfo struct {
	doc      Doc
	id       uuid.UUID
	branch   uuid.UUID
	branchNm string
	status   string // draft | posted | cancelled
	gstin    string // buyer's, as kept on the document
	date     time.Time
}

// loadDoc reads an invoice or credit note with what the portal needs: the seller from the company and
// branch, the buyer as printed on the document, and its lines.
func loadDoc(ctx context.Context, tx pgx.Tx, company uuid.UUID, docType string, id uuid.UUID) (*docInfo, error) {
	d := &docInfo{id: id}
	var party []byte
	var number *string
	var branchAddr []byte
	var companyGSTIN, branchGSTIN string
	var refNo *string
	var refDate *time.Time
	var src, lines string
	if docType == DocInvoice {
		d.doc.Kind = TypeInvoice
		src = `SELECT i.invoice_no, i.invoice_date, i.status, i.customer, i.place_of_supply, i.supply_type = 'intra',
		       i.subtotal::text, i.cgst::text, i.sgst::text, i.igst::text, i.round_off::text, i.total::text, i.branch_id,
		       NULL::text, NULL::date
		  FROM sales_invoices i WHERE i.id = $1 AND i.deleted_at IS NULL`
		lines = `SELECT l.description, l.hsn_code, COALESCE(it.kind = 'service', false), l.quantity::text, l.unit, l.rate::text,
		       l.taxable::text, l.gst_rate::text, l.cgst::text, l.sgst::text, l.igst::text, l.total::text, l.gst_supply
		  FROM sales_invoice_lines l LEFT JOIN items it ON it.id = l.item_id WHERE l.invoice_id = $1 ORDER BY l.line_no`
	} else if docType == DocPOSSale {
		// A counter sale keeps GST-inclusive prices; the unit rate before tax is rounded up so that
		// quantity × rate never falls below the taxable value, and the rest shows as discount.
		d.doc.Kind = TypeInvoice
		src = `SELECT s.sale_no, s.sale_date, s.status,
		       jsonb_build_object('name', COALESCE(NULLIF(s.customer_name, ''), cu.name, ''), 'gstin', s.customer_gstin,
		         'stateCode', COALESCE(NULLIF(cu.state_code, ''), substr(s.customer_gstin, 1, 2)),
		         'address', COALESCE(cu.address, '{}')),
		       s.place_of_supply, s.igst = 0,
		       s.subtotal::text, s.cgst::text, s.sgst::text, s.igst::text, s.round_off::text, s.total::text, s.branch_id,
		       NULL::text, NULL::date
		  FROM pos_sales s
		  LEFT JOIN LATERAL (SELECT s.customer_snapshot->>'name' AS name, s.customer_snapshot->>'stateCode' AS state_code,
		                            s.customer_snapshot->'address' AS address
		         WHERE s.customer_snapshot IS NOT NULL
		         UNION ALL
		         -- A sale saved before T50 has no snapshot and is read as before.
		         (SELECT c.name, c.state_code, c.address FROM customers c
		         WHERE s.customer_snapshot IS NULL AND c.company_id = s.company_id AND upper(c.gstin) = upper(s.customer_gstin)
		         ORDER BY c.is_active DESC, c.created_at LIMIT 1)) cu ON s.customer_gstin <> ''
		 WHERE s.id = $1`
		lines = `SELECT l.description, l.hsn_code, COALESCE(it.kind = 'service', false), l.quantity::text, l.unit,
		       (ceil(l.price * 10000 / (100 + l.gst_rate)) / 100)::numeric(18,2)::text,
		       l.taxable::text, l.gst_rate::text, l.cgst::text, l.sgst::text, l.igst::text, l.total::text, l.gst_supply
		  FROM pos_sale_lines l LEFT JOIN items it ON it.id = l.item_id WHERE l.sale_id = $1 ORDER BY l.line_no`
	} else {
		d.doc.Kind = TypeCreditNote
		src = `SELECT n.note_no, n.note_date, n.status, n.party, n.place_of_supply, n.supply_type = 'intra',
		       n.subtotal::text, n.cgst::text, n.sgst::text, n.igst::text, n.round_off::text, n.total::text, n.branch_id,
		       i.invoice_no, i.invoice_date
		  FROM notes n JOIN sales_invoices i ON i.id = n.invoice_id
		 WHERE n.id = $1 AND n.kind = 'credit_note' AND n.deleted_at IS NULL`
		lines = `SELECT l.description, l.hsn_code, COALESCE(it.kind = 'service', false), l.quantity::text, l.unit, l.rate::text,
		       l.taxable::text, l.gst_rate::text, l.cgst::text, l.sgst::text, l.igst::text, l.total::text, l.gst_supply
		  FROM note_lines l LEFT JOIN items it ON it.id = l.item_id WHERE l.note_id = $1 ORDER BY l.line_no`
	}
	if err := tx.QueryRow(ctx, src, id).Scan(&number, &d.date, &d.status, &party, &d.doc.PlaceOfSup, &d.doc.Intra,
		&d.doc.Taxable, &d.doc.CGST, &d.doc.SGST, &d.doc.IGST, &d.doc.RoundOff, &d.doc.Total, &d.branch, &refNo, &refDate); err != nil {
		return nil, err
	}
	if number != nil {
		d.doc.Number = *number
	}
	d.doc.Date = d.date
	if refNo != nil && refDate != nil {
		d.doc.RefNumber, d.doc.RefDate = *refNo, *refDate
	}
	var buyer struct {
		Name      string  `json:"name"`
		GSTIN     string  `json:"gstin"`
		StateCode string  `json:"stateCode"`
		State     string  `json:"state"`
		Address   Address `json:"address"`
	}
	_ = json.Unmarshal(party, &buyer)
	if buyer.StateCode == "" {
		buyer.StateCode = tax.StateCodeOf(buyer.State)
	}
	d.doc.Buyer = Party{Name: buyer.Name, GSTIN: strings.ToUpper(strings.TrimSpace(buyer.GSTIN)), StateCode: buyer.StateCode, Address: buyer.Address}
	d.gstin = d.doc.Buyer.GSTIN

	if err := tx.QueryRow(ctx, `
		SELECT c.legal_name, COALESCE(c.short_name, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start,
		       b.name, COALESCE(b.address, '{}'), COALESCE(b.gstin, '')
		  FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, company, d.branch).
		Scan(&d.doc.SellerName, &d.doc.SellerTrade, &companyGSTIN, &d.doc.FiscalStart, &d.branchNm, &branchAddr, &branchGSTIN); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(branchAddr, &d.doc.Seller)
	d.doc.SellerState = tax.BranchTaxState(d.doc.Seller.State, branchGSTIN, companyGSTIN)
	var saved string
	table := map[string]string{DocInvoice: "sales_invoices", DocPOSSale: "pos_sales"}[docType]
	if table == "" {
		table = "notes"
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(gstin, '') FROM `+table+` WHERE id = $1`, id).Scan(&saved); err != nil {
		return nil, err
	}
	// The issuing GSTIN is the one saved on the document. A blank historical GSTIN is not filled
	// from today's branch or company GSTIN.
	saved = strings.ToUpper(strings.TrimSpace(saved))
	d.doc.SellerGSTIN = saved
	if len(saved) >= 2 {
		d.doc.SellerState = saved[:2]
	}

	rows, err := tx.Query(ctx, lines, id)
	if err != nil {
		return nil, err
	}
	d.doc.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Line, error) {
		var l Line
		err := row.Scan(&l.Description, &l.HSN, &l.Service, &l.Quantity, &l.Unit, &l.Rate, &l.Taxable, &l.GSTRate,
			&l.CGST, &l.SGST, &l.IGST, &l.Total, &l.GSTSupply)
		return l, err
	})
	return d, err
}

// applies says whether e-invoicing covers the document, and if not, why.
func applies(s Settings, d *docInfo) (bool, string) {
	switch {
	case !s.Enabled:
		return false, "E-invoicing is off for this company. An admin can turn it on under Admin → Company settings."
	case d.status == "draft":
		return false, "Approve the document first: only numbered documents are reported."
	case d.doc.Buyer.GSTIN == "" && d.doc.Buyer.StateCode != Export && d.doc.PlaceOfSup != Export:
		return false, "The customer has no GSTIN, so this is a B2C sale: e-invoicing does not apply."
	case !tax.UsesGST(d.date):
		return false, "E-invoicing applies from 1 July 2017, when GST started. A document dated before that is a VAT document."
	case s.AppliesFrom != nil && d.date.Format(tax.DateLayout) < *s.AppliesFrom:
		return false, "The document is dated before e-invoicing started for this company (" + *s.AppliesFrom + ")."
	}
	return true, ""
}
