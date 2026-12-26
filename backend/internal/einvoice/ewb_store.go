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

// DocTransfer is a stock transfer between branches, as the rest of the system names it.
const DocTransfer = "inventory.stock_transfer"

// EWBSettings is a company's e-way bill choice. Secrets are not part of it: see EWBSecretNames.
type EWBSettings struct {
	Enabled   bool   `json:"enabled"`
	Threshold string `json:"threshold"` // consignment value above which an e-way bill is needed
	Mode      string `json:"mode"`
	Provider  string `json:"provider"`
	APIURL    string `json:"apiUrl"`
	ClientID  string `json:"clientId"`
	Username  string `json:"username"`
}

// LoadEWBSettings reads a company's settings; one that never saved any has e-way bills off, in
// sandbox, with the usual ₹50,000 limit.
func LoadEWBSettings(ctx context.Context, tx pgx.Tx, company uuid.UUID) (EWBSettings, error) {
	s := EWBSettings{Mode: ModeSandbox, Threshold: "50000.00"}
	err := tx.QueryRow(ctx, `SELECT enabled, threshold::text, mode, provider, api_url, client_id, username
		FROM ewaybill_settings WHERE company_id = $1`, company).
		Scan(&s.Enabled, &s.Threshold, &s.Mode, &s.Provider, &s.APIURL, &s.ClientID, &s.Username)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	return s, err
}

// Check tidies settings and lists what is wrong with them, by field.
func (s *EWBSettings) Check() map[string]string {
	g := Settings{Mode: s.Mode, Provider: s.Provider, APIURL: s.APIURL, ClientID: s.ClientID, Username: s.Username}
	f := g.Check()
	delete(f, "appliesFrom")
	if f["username"] == "Enter the e-invoice API user name." {
		f["username"] = "Enter the e-way bill API user name."
	}
	s.Provider, s.APIURL, s.ClientID, s.Username = g.Provider, g.APIURL, g.ClientID, g.Username
	v, err := tax.ParseFixed(strings.ReplaceAll(strings.TrimSpace(s.Threshold), ",", ""), tax.ScaleMoney)
	if err != nil || v < 0 {
		f["threshold"] = "Enter the value in rupees, such as 50000."
	} else {
		s.Threshold = tax.FormatFixed(v, tax.ScaleMoney)
	}
	return f
}

// SaveEWBSettings stores a company's settings.
func SaveEWBSettings(ctx context.Context, tx pgx.Tx, company, user uuid.UUID, s EWBSettings) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO ewaybill_settings (company_id, enabled, threshold, mode, provider, api_url, client_id, username, updated_by, updated_at)
		VALUES ($1, $2, $3::numeric, $4, $5, $6, $7, $8, $9, now())
		ON CONFLICT (company_id) DO UPDATE SET enabled = $2, threshold = $3::numeric, mode = $4, provider = $5, api_url = $6,
		       client_id = $7, username = $8, updated_by = $9, updated_at = now()`,
		company, s.Enabled, s.Threshold, s.Mode, s.Provider, s.APIURL, s.ClientID, s.Username, user)
	return err
}

// VehicleEntry is one Part B change, kept on the e-way bill.
type VehicleEntry struct {
	VehicleNo  string    `json:"vehicleNo"`
	TransMode  string    `json:"transMode"`
	TransDocNo string    `json:"transDocNo,omitempty"`
	FromPlace  string    `json:"fromPlace"`
	Reason     string    `json:"reason"`
	Remark     string    `json:"remark,omitempty"`
	At         time.Time `json:"at"`
	By         string    `json:"by"`
}

// EWBRecord is one e-way bill made for a document.
type EWBRecord struct {
	ID              uuid.UUID       `json:"id"`
	Status          string          `json:"status"` // generated | failed | cancelled
	Mode            string          `json:"mode"`
	EWBNo           *string         `json:"ewbNo"`
	EWBAt           *time.Time      `json:"ewbAt"`
	ValidUpto       *time.Time      `json:"validUpto"`
	DistanceKm      int             `json:"distanceKm"`
	TransMode       string          `json:"transMode"`
	VehicleNo       *string         `json:"vehicleNo"`
	VehicleType     *string         `json:"vehicleType"`
	TransporterID   *string         `json:"transporterId"`
	TransporterName *string         `json:"transporterName"`
	TransDocNo      *string         `json:"transDocNo"`
	TransDocDate    *string         `json:"transDocDate"`
	Vehicles        []VehicleEntry  `json:"vehicles"`
	Error           *string         `json:"error"`
	CancelReason    *string         `json:"cancelReason"`
	CancelRemark    *string         `json:"cancelRemark"`
	CancelledAt     *time.Time      `json:"cancelledAt"`
	CancelledBy     *string         `json:"cancelledBy"`
	CreatedBy       string          `json:"createdBy"`
	CreatedAt       time.Time       `json:"createdAt"`
	Payload         json.RawMessage `json:"-"`
}

// loadEWBRecords reads every e-way bill made for a document, newest first.
func loadEWBRecords(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID, lock bool) ([]EWBRecord, error) {
	sql := `SELECT e.id, e.status, e.mode, e.ewb_no, e.ewb_at, e.valid_upto, e.distance_km, e.trans_mode, e.vehicle_no,
		       e.vehicle_type, e.transporter_id, e.transporter_name, e.trans_doc_no, to_char(e.trans_doc_date, 'YYYY-MM-DD'),
		       e.vehicles, e.error, e.cancel_reason, e.cancel_remark, e.cancelled_at, xu.full_name, cu.full_name, e.created_at, e.payload
		  FROM ewaybills e JOIN users cu ON cu.id = e.created_by LEFT JOIN users xu ON xu.id = e.cancelled_by
		 WHERE e.doc_type = $1 AND e.doc_id = $2 ORDER BY e.created_at DESC`
	if lock {
		sql += ` FOR UPDATE OF e`
	}
	rows, err := tx.Query(ctx, sql, docType, docID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (EWBRecord, error) {
		var r EWBRecord
		var vehicles []byte
		err := row.Scan(&r.ID, &r.Status, &r.Mode, &r.EWBNo, &r.EWBAt, &r.ValidUpto, &r.DistanceKm, &r.TransMode, &r.VehicleNo,
			&r.VehicleType, &r.TransporterID, &r.TransporterName, &r.TransDocNo, &r.TransDocDate, &vehicles, &r.Error,
			&r.CancelReason, &r.CancelRemark, &r.CancelledAt, &r.CancelledBy, &r.CreatedBy, &r.CreatedAt, &r.Payload)
		r.Vehicles = []VehicleEntry{}
		_ = json.Unmarshal(vehicles, &r.Vehicles)
		return r, err
	})
}

// ActiveEWB returns the number of a document's e-way bill while it stands on the portal, or "".
// A document with a standing e-way bill cannot be cancelled until the e-way bill is.
func ActiveEWB(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) (string, error) {
	var no string
	err := tx.QueryRow(ctx, `SELECT ewb_no FROM ewaybills WHERE doc_type = $1 AND doc_id = $2 AND status = 'generated'`,
		docType, docID).Scan(&no)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return no, err
}

// PrintedEWB is what a printed copy shows of its e-way bill.
type PrintedEWB struct {
	EWBNo     string     `json:"ewbNo"`
	EWBAt     time.Time  `json:"ewbAt"`
	ValidUpto *time.Time `json:"validUpto"`
	VehicleNo *string    `json:"vehicleNo"`
	Sandbox   bool       `json:"sandbox"`
}

// EWBForPrint returns the standing e-way bill of a document, or nil.
func EWBForPrint(ctx context.Context, tx pgx.Tx, docType string, docID uuid.UUID) (*PrintedEWB, error) {
	p := &PrintedEWB{}
	var mode string
	err := tx.QueryRow(ctx, `SELECT ewb_no, ewb_at, valid_upto, vehicle_no, mode FROM ewaybills
		WHERE doc_type = $1 AND doc_id = $2 AND status = 'generated'`, docType, docID).
		Scan(&p.EWBNo, &p.EWBAt, &p.ValidUpto, &p.VehicleNo, &mode)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	p.Sandbox = mode == ModeSandbox
	return p, err
}

// ewbInfo is a document as the e-way bill screens need it.
type ewbInfo struct {
	doc      EWBDoc
	id       uuid.UUID
	branch   uuid.UUID
	branchNm string
	status   string
	date     time.Time
	value    int64 // consignment value in paise: what the limit is compared with
}

type partyJSON struct {
	Name      string  `json:"name"`
	GSTIN     string  `json:"gstin"`
	StateCode string  `json:"stateCode"`
	State     string  `json:"state"`
	Address   Address `json:"address"`
}

// branchParty reads a branch as one end of a movement, with its own GSTIN or else the company's.
func branchParty(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (EWBParty, string, error) {
	var addr []byte
	var companyGSTIN, branchGSTIN, legal, short, name string
	if err := tx.QueryRow(ctx, `SELECT c.legal_name, COALESCE(c.short_name, ''), COALESCE(c.tax_id, ''), b.name,
		       COALESCE(b.address, '{}'), COALESCE(b.gstin, '')
		  FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, branch).
		Scan(&legal, &short, &companyGSTIN, &name, &addr, &branchGSTIN); err != nil {
		return EWBParty{}, "", err
	}
	p := EWBParty{Name: legal, Who: "branch"}
	_ = json.Unmarshal(addr, &p.Address)
	p.GSTIN = strings.ToUpper(strings.TrimSpace(companyGSTIN))
	if g := strings.ToUpper(strings.TrimSpace(branchGSTIN)); g != "" {
		p.GSTIN = g
	}
	p.StateCode = tax.BranchTaxState(p.Address.State, branchGSTIN, companyGSTIN)
	return p, name, nil
}

// loadEWBDoc reads a sales invoice or stock transfer with what the e-way bill portal needs.
func loadEWBDoc(ctx context.Context, tx pgx.Tx, docType string, id uuid.UUID) (*ewbInfo, error) {
	d := &ewbInfo{id: id}
	var number *string
	if docType == DocInvoice {
		var party []byte
		var pos string
		d.doc.DocType, d.doc.SubSupply = EWBTypeInvoice, SubSupply
		if err := tx.QueryRow(ctx, `SELECT i.invoice_no, i.invoice_date, i.status, i.customer, i.place_of_supply, i.supply_type = 'intra',
		       i.subtotal::text, i.cgst::text, i.sgst::text, i.igst::text, i.round_off::text, i.total::text, i.branch_id
		  FROM sales_invoices i WHERE i.id = $1 AND i.deleted_at IS NULL`, id).
			Scan(&number, &d.date, &d.status, &party, &pos, &d.doc.Intra, &d.doc.Taxable, &d.doc.CGST, &d.doc.SGST, &d.doc.IGST,
				&d.doc.Other, &d.doc.Total, &d.branch); err != nil {
			return nil, err
		}
		var buyer partyJSON
		_ = json.Unmarshal(party, &buyer)
		if buyer.StateCode == "" {
			buyer.StateCode = tax.StateCodeOf(buyer.State)
		}
		d.doc.To = EWBParty{Name: buyer.Name, GSTIN: strings.ToUpper(strings.TrimSpace(buyer.GSTIN)), StateCode: pos,
			Address: buyer.Address, Who: "customer", Abroad: pos == Export || buyer.StateCode == Export}
		if d.doc.To.Abroad {
			d.doc.SubSupply = SubExport
		}
		rows, err := tx.Query(ctx, `SELECT l.description, l.hsn_code, COALESCE(it.kind = 'service', false), l.quantity::text, l.unit,
		       l.rate::text, l.taxable::text, l.gst_rate::text, l.cgst::text, l.sgst::text, l.igst::text, l.total::text
		  FROM sales_invoice_lines l LEFT JOIN items it ON it.id = l.item_id WHERE l.invoice_id = $1 ORDER BY l.line_no`, id)
		if err != nil {
			return nil, err
		}
		if d.doc.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Line, error) {
			var l Line
			err := row.Scan(&l.Description, &l.HSN, &l.Service, &l.Quantity, &l.Unit, &l.Rate, &l.Taxable, &l.GSTRate,
				&l.CGST, &l.SGST, &l.IGST, &l.Total)
			return l, err
		}); err != nil {
			return nil, err
		}
		d.value = fixed(d.doc.Total, tax.ScaleMoney)
		// An invoice of goods and services counts only the goods towards the limit.
		if goods := Goods(d.doc.Lines); len(goods) < len(d.doc.Lines) {
			d.value = 0
			for _, l := range goods {
				d.value += fixed(l.Total, tax.ScaleMoney)
			}
		}
	} else {
		var toBranch uuid.UUID
		var inter bool
		if err := tx.QueryRow(ctx, `SELECT s.doc_no, s.doc_date, s.status, s.branch_id, s.to_branch_id, s.supply_type = 'inter'
		  FROM stock_docs s WHERE s.id = $1 AND s.kind = 'transfer' AND s.deleted_at IS NULL`, id).
			Scan(&number, &d.date, &d.status, &d.branch, &toBranch, &inter); err != nil {
			return nil, err
		}
		// Within a state goods move on a delivery challan for own use; to another state they are a
		// supply on a tax invoice with integrated tax.
		d.doc.DocType, d.doc.SubSupply, d.doc.Intra, d.doc.Transfer = EWBTypeChallan, SubOwnUse, true, true
		if inter {
			d.doc.DocType, d.doc.SubSupply, d.doc.Intra = EWBTypeInvoice, SubSupply, false
		}
		to, _, err := branchParty(ctx, tx, toBranch)
		if err != nil {
			return nil, err
		}
		d.doc.To = to
		rows, err := tx.Query(ctx, `SELECT it.name, COALESCE(l.hsn_code, it.hsn_code), it.kind = 'service', abs(l.qty)::text, it.unit, l.rate::text,
		       abs(l.value)::text, COALESCE(l.gst_rate, 0)::text, '0', '0', l.igst::text, (abs(l.value) + l.igst)::text
		  FROM stock_doc_lines l JOIN items it ON it.id = l.item_id WHERE l.doc_id = $1 ORDER BY l.line_no`, id)
		if err != nil {
			return nil, err
		}
		if d.doc.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Line, error) {
			var l Line
			err := row.Scan(&l.Description, &l.HSN, &l.Service, &l.Quantity, &l.Unit, &l.Rate, &l.Taxable, &l.GSTRate,
				&l.CGST, &l.SGST, &l.IGST, &l.Total)
			return l, err
		}); err != nil {
			return nil, err
		}
		var taxable, igst int64
		for _, l := range d.doc.Lines {
			taxable += fixed(l.Taxable, tax.ScaleMoney)
			igst += fixed(l.IGST, tax.ScaleMoney)
		}
		d.value = taxable + igst
		d.doc.Taxable, d.doc.CGST, d.doc.SGST, d.doc.IGST, d.doc.Other, d.doc.Total = tax.Money(taxable), "0", "0", tax.Money(igst), "0", tax.Money(d.value)
	}
	if number != nil {
		d.doc.Number = *number
	}
	d.doc.Date = d.date
	from, name, err := branchParty(ctx, tx, d.branch)
	if err != nil {
		return nil, err
	}
	d.doc.From, d.branchNm = from, name
	if err := applySavedEWBGSTIN(ctx, tx, docType, id, d); err != nil {
		return nil, err
	}
	return d, nil
}

// applySavedEWBGSTIN uses the GSTIN saved on the invoice, or the transfer's saved source and
// destination. A missing saved GSTIN is left blank so generation stops for evidence and approval.
func applySavedEWBGSTIN(ctx context.Context, tx pgx.Tx, docType string, id uuid.UUID, d *ewbInfo) error {
	if docType == DocInvoice {
		var saved string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(gstin, '') FROM sales_invoices WHERE id = $1`, id).Scan(&saved); err != nil {
			return err
		}
		saved = strings.ToUpper(strings.TrimSpace(saved))
		d.doc.From.GSTIN = saved
		if len(saved) >= 2 {
			d.doc.From.StateCode = saved[:2]
		}
		return nil
	}
	var from, to string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(from_gstin, ''), COALESCE(to_gstin, '') FROM stock_docs WHERE id = $1`, id).Scan(&from, &to); err != nil {
		return err
	}
	from, to = strings.ToUpper(strings.TrimSpace(from)), strings.ToUpper(strings.TrimSpace(to))
	d.doc.From.GSTIN, d.doc.To.GSTIN = from, to
	if len(from) >= 2 {
		d.doc.From.StateCode = from[:2]
	}
	if len(to) >= 2 {
		d.doc.To.StateCode = to[:2]
	}
	return nil
}

// appliesEWB says whether an e-way bill can be made for the document, and whether one is needed.
func appliesEWB(s EWBSettings, d *ewbInfo) (ok, required bool, reason string) {
	limit := fixed(s.Threshold, tax.ScaleMoney)
	switch {
	case !s.Enabled:
		return false, false, "E-way bills are off for this company. An admin can turn them on under Admin → Company settings."
	case d.status == "draft":
		return false, false, "Approve the document first: an e-way bill needs its number."
	case !tax.UsesGST(d.date):
		return false, false, "E-way bills apply from 1 July 2017, when GST started. A document dated before that is a VAT document."
	case d.status == "cancelled":
		return false, false, "The document is cancelled."
	case len(Goods(d.doc.Lines)) == 0:
		return false, false, "Only services: no goods move, so no e-way bill is needed."
	case d.value <= limit:
		return true, false, "The goods are worth ₹" + tax.Money(d.value) + ", within the ₹" + tax.Money(limit) +
			" limit, so an e-way bill is not required. You can still make one."
	}
	return true, true, ""
}
