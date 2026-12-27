package orders

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/tax"
)

// Converting copies an approved order, its party, prices and tax, into a new draft of the next
// document: quotation → sales order, sales order → sales invoice, purchase order → purchase bill.
// The draft is then checked, edited if needed and approved on its own screen. An order becomes
// one live document at a time; if that document is deleted or cancelled, the order can be
// converted again.

var supplierInvoicePattern = regexp.MustCompile(`^[A-Z0-9/-]{1,16}$`)

type convertInput struct {
	SupplierInvoiceNo   string `json:"supplierInvoiceNo"`
	SupplierInvoiceDate string `json:"supplierInvoiceDate"`
	DocumentDate        string `json:"documentDate"`
}

func (h *Handler) convert(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r)
		if !ok {
			return
		}
		var in convertInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		today := tax.Today()
		docDate := today
		if strings.TrimSpace(in.DocumentDate) != "" {
			parsed, err := time.Parse(tax.DateLayout, strings.TrimSpace(in.DocumentDate))
			if err != nil {
				httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
					"documentDate": "Enter the document date.",
				})
				return
			}
			if parsed.After(today) {
				httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
					"documentDate": "A document cannot be dated in the future.",
				})
				return
			}
			if tax.BeforeBooksStart(parsed) {
				httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
					"documentDate": "Use a date on or after 1 January 2008.",
				})
				return
			}
			docDate = parsed
		}
		var invNo string
		var invDate time.Time
		if k == purchaseOrder {
			f := map[string]string{}
			invNo = strings.ToUpper(strings.Join(strings.Fields(in.SupplierInvoiceNo), ""))
			if invNo == "" {
				f["supplierInvoiceNo"] = "Enter the number printed on the supplier's invoice."
			} else if !supplierInvoicePattern.MatchString(invNo) {
				f["supplierInvoiceNo"] = "Use up to 16 letters, digits, / or -, as on the supplier's invoice."
			}
			var err error
			if invDate, err = time.Parse(tax.DateLayout, in.SupplierInvoiceDate); err != nil {
				f["supplierInvoiceDate"] = "Enter the date of the supplier's invoice."
			} else if invDate.After(today) {
				f["supplierInvoiceDate"] = "A supplier's invoice cannot be dated in the future."
			} else if tax.BeforeBooksStart(invDate) {
				f["supplierInvoiceDate"] = "Use a date on or after 1 January 2008."
			}
			if len(f) > 0 {
				httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", f)
				return
			}
		}
		q := begin(r)
		newID, err := uuid.NewV7()
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		var target link
		replay := false
		err = h.tx(q, k.resource, authz.Read, func(tx pgx.Tx) error {
			s, err := lockOrder(q, tx, k, id)
			if err != nil {
				return err
			}
			if s.status != "posted" {
				return conflict("not_posted", "Approve the "+k.label+" first.")
			}
			res := targetResource(k)
			if !q.perms.CanAt(res, authz.Create, s.branch) {
				return forbidden(fmt.Sprintf("You cannot create %s at %s.", map[string]string{
					salesOrder.resource: "sales orders", resInvoice: "sales invoices", resBill: "purchase bills"}[res], s.branchNm))
			}
			if c, err := converted(q, tx, k, id); err != nil {
				return err
			} else if c != nil && c.Type == "goods_receipt" {
				return conflict("received", fmt.Sprintf("The goods of this %s came in on %s. Make the bill from the goods receipt.", k.label, c.describe()))
			} else if c != nil {
				if err := sameConversion(q, tx, k, *c, docDate, strings.TrimSpace(in.DocumentDate) != "", invNo, invDate); err != nil {
					return err
				}
				// A lost reply retries the same convert: return the document the first one made.
				target = *c
				replay = true
				return nil
			}
			// The new draft keeps this document's branch and line of business; when enforced, the
			// pair must still be eligible for creating it.
			if err := opscope.Check(q.ctx, tx, q.perms, res, authz.Create, s.branch, s.branchNm, s.typeID); err != nil {
				return err
			}
			var partyID uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(customer_id, supplier_id) FROM orders WHERE id = $1`, id).Scan(&partyID); err != nil {
				return err
			}
			p, err := h.loadParty(q, tx, k, partyID)
			if err != nil {
				return err
			}
			if !p.isActive {
				return conflict("party_inactive", p.Name+" is marked inactive. Make it active again before converting.")
			}
			target.ID, target.Status = newID, "draft"
			if strings.TrimSpace(in.DocumentDate) == "" {
				var startMonth int
				if err := tx.QueryRow(q.ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, q.company).Scan(&startMonth); err != nil {
					return err
				}
				if working := db.WorkingYear(q.ctx); working != "" && tax.FiscalYear(docDate, startMonth) != working {
					return invalid(map[string]string{"documentDate": "Enter a document date in the financial year selected on screen."})
				}
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, docDate); err != nil {
				return err
			}
			switch k {
			case quotation:
				target.Type = "sales_order"
				err = h.toSalesOrder(q, tx, id, newID, docDate)
			case salesOrder:
				target.Type = "sales_invoice"
				if err := salesBillingHold(q, tx, id, s.branch); err != nil {
					return err
				}
				err = h.toInvoice(q, tx, id, newID, docDate, docDate.AddDate(0, 0, p.CreditDays))
			default:
				target.Type = "purchase_bill"
				if err := purchaseBillingHold(q, tx, s.branch); err != nil {
					return err
				}
				var startMonth int
				if err := tx.QueryRow(q.ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, q.company).Scan(&startMonth); err != nil {
					return err
				}
				due := invDate.AddDate(0, 0, p.CreditDays)
				err = h.toBill(q, tx, id, newID, docDate, invNo, invDate, tax.FiscalYear(invDate, startMonth), due)
			}
			if err != nil {
				return err
			}
			q.audit(tx, k.resource+"_converted", id.String(), map[string]any{"number": s.number, "to": target.Type, "toId": newID})
			return nil
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "purchase_bills_supplier_invoice" {
			err = invalid(map[string]string{"supplierInvoiceNo": fmt.Sprintf("Invoice %s from this supplier is already recorded as a bill.", invNo)})
		}
		if err != nil {
			fail(w, r, err)
			return
		}
		status := http.StatusCreated
		if replay {
			status = http.StatusOK
		}
		httpx.JSON(w, status, target)
	}
}

// salesBillingHold refuses a new sales invoice from an order while billing is held (DUET-FIX-02):
// the company or the order's branch has All Billing turned off, or a product on the order's lines
// has Stop Billing on. It runs before the draft is written, so a hold leaves no invoice row. A
// retry of a conversion already made returns that invoice without coming here.
func salesBillingHold(q *req, tx pgx.Tx, order, branch uuid.UUID) error {
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2,
		COALESCE((SELECT array_agg(item_id) FROM order_lines WHERE order_id = $3 AND item_id IS NOT NULL), '{}'))`,
		q.company, branch, order).Scan(&hold); err != nil {
		return err
	}
	if hold != nil {
		return conflict("billing_held", *hold)
	}
	return nil
}

// purchaseBillingHold refuses a new purchase bill from an order while the company or the branch
// has All Billing off. Product Stop Billing does not hold purchase intake.
func purchaseBillingHold(q *req, tx pgx.Tx, branch uuid.UUID) error {
	var hold *string
	if err := tx.QueryRow(q.ctx, `SELECT billing_hold($1, $2, '{}')`, q.company, branch).Scan(&hold); err != nil {
		return err
	}
	if hold != nil {
		return conflict("billing_held", *hold)
	}
	return nil
}

// sameConversion refuses a retry whose date or supplier invoice is not the one already saved.
func sameConversion(q *req, tx pgx.Tx, k *kind, c link, docDate time.Time, dateSent bool, invNo string, invDate time.Time) error {
	var saved time.Time
	var savedNo string
	var savedInv time.Time
	switch c.Type {
	case "sales_order":
		if err := tx.QueryRow(q.ctx, `SELECT order_date FROM orders WHERE id = $1`, c.ID).Scan(&saved); err != nil {
			return err
		}
	case "sales_invoice":
		if err := tx.QueryRow(q.ctx, `SELECT invoice_date FROM sales_invoices WHERE id = $1`, c.ID).Scan(&saved); err != nil {
			return err
		}
	case "purchase_bill":
		if err := tx.QueryRow(q.ctx, `SELECT bill_date, supplier_invoice_no, supplier_invoice_date FROM purchase_bills WHERE id = $1`, c.ID).Scan(&saved, &savedNo, &savedInv); err != nil {
			return err
		}
		if k == purchaseOrder && (savedNo != invNo || !savedInv.Equal(invDate)) {
			return conflict("convert_differs", "This order was already converted with a different supplier invoice number or date. Open the bill that was made.")
		}
	default:
		return nil
	}
	if dateSent && !saved.Equal(docDate) {
		return conflict("convert_differs", "This order was already converted on a different document date. Open the document that was made.")
	}
	return nil
}

const amountCols = `subtotal, cgst, sgst, igst, round_off, total`

const lineCols = `company_id, item_id, description, hsn_code, quantity, unit, rate, discount_pct, taxable, gst_rate, cgst, sgst, igst, total`

func (h *Handler) toSalesOrder(q *req, tx pgx.Tx, from, to uuid.UUID, today time.Time) error {
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO orders (id, company_id, branch_id, business_type_id, kind, order_date, until_date, customer_id, party,
		       place_of_supply, supply_type, reference, notes, `+amountCols+`, source_id, created_by)
		SELECT $2, company_id, branch_id, business_type_id, 'sales_order', $3, $3, customer_id, party,
		       place_of_supply, supply_type, reference, notes, `+amountCols+`, id, $4
		  FROM orders WHERE id = $1`, from, to, today, q.p.UserID); err != nil {
		return err
	}
	_, err := tx.Exec(q.ctx, `INSERT INTO order_lines (order_id, line_no, `+lineCols+`)
		SELECT $2, line_no, `+lineCols+` FROM order_lines WHERE order_id = $1`, from, to)
	return err
}

func (h *Handler) toInvoice(q *req, tx pgx.Tx, from, to uuid.UUID, today, due time.Time) error {
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
		       place_of_supply, supply_type, reference, notes, `+amountCols+`, order_id, created_by)
		SELECT $2, company_id, branch_id, business_type_id, $3, $4, customer_id, party,
		       place_of_supply, supply_type, COALESCE(reference, order_no), notes, `+amountCols+`, id, $5
		  FROM orders WHERE id = $1`, from, to, today, due, q.p.UserID); err != nil {
		return err
	}
	_, err := tx.Exec(q.ctx, `INSERT INTO sales_invoice_lines (invoice_id, line_no, `+lineCols+`)
		SELECT $2, line_no, `+lineCols+` FROM order_lines WHERE order_id = $1`, from, to)
	return err
}

func (h *Handler) toBill(q *req, tx pgx.Tx, from, to uuid.UUID, today time.Time, invNo string, invDate time.Time, invFY string, due time.Time) error {
	if _, err := tx.Exec(q.ctx, `
		INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_date, supplier_id, supplier,
		       supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
		       reverse_charge, reference, notes, `+amountCols+`, order_id, created_by)
		SELECT $2, company_id, branch_id, business_type_id, $3, supplier_id, party, $4, $5, $6, $7, place_of_supply, supply_type,
		       reverse_charge, order_no, notes, `+amountCols+`, id, $8
		  FROM orders WHERE id = $1`, from, to, today, invNo, invDate, invFY, due, q.p.UserID); err != nil {
		return err
	}
	_, err := tx.Exec(q.ctx, `INSERT INTO purchase_bill_lines (bill_id, line_no, `+lineCols+`)
		SELECT $2, line_no, `+lineCols+` FROM order_lines WHERE order_id = $1`, from, to)
	return err
}
