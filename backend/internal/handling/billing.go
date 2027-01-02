package handling

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Billing: a closed job is billed to the contract's client as one approved sales invoice, one
// line per service at the contract rate (before GST; GST and SAC from the service's item), through
// the shared invoice series and the stock and ledger engines. The job keeps its invoice (unique),
// and the invoice's key comes from the job, so billing again makes no second invoice.

func jobKey(id uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("spjerp.handling.job:"+id.String()))
}

type billOut struct {
	InvoiceID uuid.UUID `json:"invoiceId"`
	InvoiceNo string    `json:"invoiceNo"`
	Total     string    `json:"total"`
	// The separate transport bill, when the contract puts transport under reverse charge (GTA, RCM).
	TransportInvoiceID *uuid.UUID `json:"transportInvoiceId,omitempty"`
	TransportInvoiceNo string     `json:"transportInvoiceNo,omitempty"`
	TransportTotal     string     `json:"transportTotal,omitempty"`
}

// rcmNote is printed on a transport bill under reverse charge: the vendor pays the GST.
const rcmNote = "GTA service: GST at 5% on this bill is payable by the recipient under reverse charge (RCM); no tax is charged by us."

// exemptNote names the exempt lines of a bill, for the vendor and the GST return.
func exemptNote(bill []billLine) string {
	var names []string
	for _, b := range bill {
		if b.Exempt {
			names = append(names, b.Service)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return ". Exempt from GST under Notification 12/2017-Central Tax (Rate): " + strings.Join(names, ", ") + "."
}

func (h *Handler) billJob(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "jobID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var out billOut
	err = h.tx(q, ResBill, authz.Approve, func(tx pgx.Tx) error {
		var branch, contract, customer uuid.UUID
		var status string
		var no int
		var ref, site, gstMode string
		if err := tx.QueryRow(q.ctx, `SELECT j.branch_id, j.contract_id, c.customer_id, j.status, j.job_no, j.rr_no, s.name, c.transport_gst
			FROM handling_jobs j JOIN handling_contracts c ON c.id = j.contract_id JOIN handling_sites s ON s.id = j.site_id
			WHERE j.id = $1 FOR UPDATE OF j`, id).Scan(&branch, &contract, &customer, &status, &no, &ref, &site, &gstMode); err != nil {
			return err
		}
		if !q.branchAllowed(ResBill, authz.Approve, branch) {
			return errNoAccess
		}
		switch status {
		case "closed":
		case "billed":
			return problem(http.StatusConflict, "job_billed", "This rake is already billed.")
		default:
			return problem(http.StatusConflict, "job_not_closed", "Close the rake before billing it.")
		}
		n := time.Now().In(ist)
		day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
		v, err := loadJob(q, tx, id)
		if err != nil {
			return err
		}
		// Under reverse charge the transport goes on its own bill with no tax; everything else, and
		// transport under forward charge, on the handling bill with GST.
		main, gta := v.Bill, []billLine(nil)
		if gstMode == "rcm" {
			main = nil
			for _, b := range v.Bill {
				if b.Kind == "transport" {
					gta = append(gta, b)
				} else {
					main = append(main, b)
				}
			}
		}
		var wo *string
		if err := tx.QueryRow(q.ctx, `SELECT work_order_no FROM handling_contracts WHERE id = $1`, contract).Scan(&wo); err != nil {
			return err
		}
		reference := "RR " + ref
		if wo != nil {
			reference += ", WO " + *wo
		}
		base := jobInvoice{job: id, no: no, branch: branch, contract: contract, customer: customer, day: day, reference: reference}
		var first *uuid.UUID
		if len(main) > 0 {
			x := base
			x.notes, x.bill = fmt.Sprintf("Handling of rake %d (RR %s) at %s", no, ref, site)+exemptNote(main), main
			inv, num, total, err := postJobInvoice(q, tx, x)
			if err != nil {
				return postErr(err)
			}
			first, out.InvoiceID, out.InvoiceNo, out.Total = &inv, inv, num, total
		}
		if len(gta) > 0 {
			x := base
			x.part, x.rcm, x.bill = "transport", true, gta
			x.notes = fmt.Sprintf("Transport of rake %d (RR %s) from %s. %s", no, ref, site, rcmNote)
			inv, num, total, err := postJobInvoice(q, tx, x)
			if err != nil {
				return postErr(err)
			}
			out.TransportInvoiceID, out.TransportInvoiceNo, out.TransportTotal = &inv, num, total
			if first == nil { // only transport was done: its bill is the rake's bill
				first, out.InvoiceID, out.InvoiceNo, out.Total = &inv, inv, num, total
				out.TransportInvoiceID, out.TransportInvoiceNo, out.TransportTotal = nil, "", ""
			}
		}
		if first == nil {
			return problem(http.StatusConflict, "job_empty", "The rake has nothing rated to bill.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE handling_jobs SET status = 'billed', invoice_id = $2, transport_invoice_id = $3, billed_by = $4, version = version + 1 WHERE id = $1`,
			id, *first, out.TransportInvoiceID, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "job_billed", "handling_job", id.String(), map[string]any{"no": no, "invoice": out.InvoiceNo, "total": out.Total, "transportInvoice": out.TransportInvoiceNo})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type jobInvoice struct {
	job                        uuid.UUID
	no                         int
	branch, contract, customer uuid.UUID
	day                        time.Time
	reference, notes           string
	bill                       []billLine
	part                       string // "" for the rake's bill, "transport" for its separate GTA bill
	rcm                        bool   // reverse charge: no tax on the bill, the recipient pays it
}

func postJobInvoice(q *req, tx pgx.Tx, j jobInvoice) (uuid.UUID, string, string, error) {
	key := jobKey(j.job)
	if j.part != "" {
		key = uuid.NewSHA1(uuid.NameSpaceOID, []byte("spjerp.handling.job:"+j.job.String()+":"+j.part))
	}
	var existing uuid.UUID
	var existingNo *string
	var existingTotal string
	if err := tx.QueryRow(q.ctx, `SELECT id, invoice_no, total::text FROM sales_invoices WHERE company_id = $1 AND idempotency_key = $2`, q.company, key).
		Scan(&existing, &existingNo, &existingTotal); err == nil {
		no := ""
		if existingNo != nil {
			no = *existingNo
		}
		return existing, no, existingTotal, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, "", "", err
	}
	var code, name, st, gstin, companyGSTIN string
	var startMonth int
	if err := tx.QueryRow(q.ctx, `SELECT b.code, b.name, COALESCE(b.address->>'state', ''), COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''), c.fiscal_year_start
		FROM branches b JOIN companies c ON c.id = b.company_id WHERE b.id = $1`, j.branch).Scan(&code, &name, &st, &gstin, &companyGSTIN, &startMonth); err != nil {
		return uuid.Nil, "", "", err
	}
	state := tax.BranchTaxState(st, gstin, companyGSTIN)
	if state == "" {
		return uuid.Nil, "", "", problem(http.StatusConflict, "branch_state_missing", "Set the state of "+name+" in Administration › Branches first; its invoices need it.")
	}
	typ, err := opscope.ResolveType(q.ctx, tx, q.perms, ResBill, authz.Approve, j.branch, name, nil, nil, false)
	if err != nil {
		return uuid.Nil, "", "", err
	}
	if err := ledger.CheckOpen(q.ctx, tx, q.company, j.day); err != nil {
		return uuid.Nil, "", "", err
	}
	fy := tax.FiscalYear(j.day, startMonth)
	var c struct {
		code, name, gstin, stateCode, email, phone string
		address                                    json.RawMessage
		active                                     bool
		creditDays                                 int
	}
	if err := tx.QueryRow(q.ctx, `SELECT code, name, COALESCE(gstin, ''), state_code, COALESCE(email, ''), COALESCE(phone, ''),
		COALESCE(address, '{}'), is_active, credit_days FROM customers WHERE id = $1`, j.customer).
		Scan(&c.code, &c.name, &c.gstin, &c.stateCode, &c.email, &c.phone, &c.address, &c.active, &c.creditDays); err != nil {
		return uuid.Nil, "", "", err
	}
	if !c.active {
		return uuid.Nil, "", "", problem(http.StatusConflict, "party_inactive", c.name+" is marked inactive; the rake cannot be billed to it.")
	}
	snapshot, _ := json.Marshal(map[string]any{"id": j.customer, "code": c.code, "name": c.name, "gstin": c.gstin,
		"stateCode": c.stateCode, "state": tax.StateName(c.stateCode), "address": c.address, "email": c.email, "phone": c.phone})
	// A service is supplied where the client is.
	pos := c.stateCode
	if pos == "" {
		pos = state
	}
	supply := "intra"
	if pos != state {
		supply = "inter"
	}
	type line struct {
		item            uuid.UUID
		desc, hsn, unit string
		qty, rate, gst  int64
		l               tax.Line
	}
	var lines []line
	for _, b := range j.bill {
		if b.svc == uuid.Nil {
			continue
		}
		var x line
		if err := tx.QueryRow(q.ctx, `SELECT i.id, COALESCE(i.hsn_code, ''), i.unit, (i.gst_rate * 100)::bigint FROM handling_services s JOIN items i ON i.id = s.item_id WHERE s.id = $1`,
			b.svc).Scan(&x.item, &x.hsn, &x.unit, &x.gst); err != nil {
			return uuid.Nil, "", "", err
		}
		x.desc = b.Service
		if j.rcm || b.Exempt {
			x.gst = 0
		}
		x.qty, _ = tax.ParseFixed(b.Quantity, tax.ScaleQty)
		x.rate = b.rate
		lines = append(lines, x)
	}
	if len(lines) == 0 {
		return uuid.Nil, "", "", problem(http.StatusConflict, "job_empty", "The rake has nothing rated to bill.")
	}
	var items []uuid.UUID
	var tl []tax.Line
	for i := range lines {
		if j.no > 0 {
			lines[i].desc = fmt.Sprintf("%s, rake %d (%s)", lines[i].desc, j.no, j.reference)
		} else {
			lines[i].desc = fmt.Sprintf("%s, %s", lines[i].desc, j.reference)
		}
		if len([]rune(lines[i].desc)) > 200 {
			lines[i].desc = string([]rune(lines[i].desc)[:200])
		}
		if lines[i].hsn == "" {
			return uuid.Nil, "", "", problem(http.StatusConflict, "sac_missing", "Give the service item of "+lines[i].desc+" its SAC code first.")
		}
		lines[i].l = tax.ComputeLineOn(j.day, lines[i].qty, lines[i].rate, 0, lines[i].gst, supply == "intra")
		tl = append(tl, lines[i].l)
		items = append(items, lines[i].item)
	}
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, $3)`, q.company, j.branch, items).Scan(&hold); err != nil {
		return uuid.Nil, "", "", err
	}
	if hold != nil {
		return uuid.Nil, "", "", problem(http.StatusConflict, "billing_held", *hold)
	}
	t := tax.ComputeTotals(tl)
	id := uuid.Must(uuid.NewV7())
	due := j.day.AddDate(0, 0, c.creditDays)
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
		       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, idempotency_key, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), NULLIF($12, ''), $13::numeric, $14::numeric, $15::numeric, $16::numeric,
		        $17::numeric, $18::numeric, $19, $20)`,
		id, q.company, j.branch, typ, j.day, due, j.customer, snapshot, pos, supply, j.reference, j.notes,
		tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST), tax.Money(t.RoundOff), tax.Money(t.Total), key, q.p.UserID); err != nil {
		return uuid.Nil, "", "", err
	}
	for n, x := range lines {
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO sales_invoice_lines (invoice_id, line_no, company_id, item_id, description, hsn_code, quantity, unit, rate,
			                                 discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9::numeric, 0, $10::numeric, $11::numeric, $12::numeric, $13::numeric, $14::numeric, $15::numeric)`,
			id, n+1, q.company, x.item, x.desc, x.hsn, tax.FormatFixed(x.qty, tax.ScaleQty), x.unit, tax.Money(x.rate),
			tax.Money(x.l.Taxable), tax.FormatFixed(x.gst, tax.ScalePct), tax.Money(x.l.CGST), tax.Money(x.l.SGST), tax.Money(x.l.IGST), tax.Money(x.l.Total)); err != nil {
			return uuid.Nil, "", "", err
		}
	}
	need, err := stock.InvoiceNeed(q.ctx, tx, id)
	if err != nil {
		return uuid.Nil, "", "", err
	}
	if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{Company: q.company, Branch: j.branch, BranchName: name, TypeID: &typ, On: j.day}, need); err != nil {
		return uuid.Nil, "", "", err
	}
	if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		q.company, j.branch, ledger.SourceSales, fy); err != nil {
		return uuid.Nil, "", "", err
	}
	var n int
	if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1 WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
		q.company, j.branch, ledger.SourceSales, fy).Scan(&n); err != nil {
		return uuid.Nil, "", "", err
	}
	number, err := codes.IssueNumber(code, "SI", fy, n, j.day, fmt.Sprintf("%s/%s/%04d", code, fy, n))
	if err != nil {
		return uuid.Nil, "", "", problem(http.StatusConflict, "number_refused", err.Error())
	}
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoices SET status = 'posted', invoice_no = $2, posted_by = $3, posted_at = now() WHERE id = $1`, id, number, q.p.UserID); err != nil {
		return uuid.Nil, "", "", err
	}
	if err := stock.SalesInvoice(q.ctx, tx, id, q.p.UserID, false); err != nil {
		return uuid.Nil, "", "", err
	}
	if err := stock.PlaceInvoiceMoves(q.ctx, tx, id); err != nil {
		return uuid.Nil, "", "", err
	}
	if err := ledger.SalesInvoice(q.ctx, tx, id, q.p.UserID); err != nil {
		return uuid.Nil, "", "", err
	}
	q.audit(tx, "invoice_posted", "sales_invoice", id.String(), map[string]any{"number": number, "job": j.no, "total": tax.Money(t.Total), "customer": c.name})
	return id, number, tax.Money(t.Total), nil
}
