package sales

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/csvimport"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/tax"
)

var errImportReplay = errors.New("import replay")

// Invoice import: a CSV file with one row per invoice line. Rows that share an invoice key make
// one invoice; its header (branch, customer, dates ...) is read from its first row. Every invoice
// is checked exactly as if it were entered on the screen, and is saved as a draft to be approved
// as usual. Nothing is saved unless every row is correct.

var importColumns = []string{"Invoice key", "Branch code", "Customer code", "Customer GSTIN", "Invoice date", "Due date",
	"Place of supply", "Reference", "Notes", "Item code", "Description", "HSN/SAC", "Quantity", "Unit", "Rate",
	"Discount %", "GST %"}

type importError = csvimport.Error

func (h *Handler) importTemplate(w http.ResponseWriter, r *http.Request) {
	data := csvimport.Template(importColumns,
		[]string{"INV-1", "HO", "CUST001", "", tax.Today().Format(dateLayout), "", "", "PO 4512", "",
			"ITEM001", "", "", "10", "", "", "", ""},
		[]string{"INV-1", "", "", "", "", "", "", "", "", "", "Installation charges", "998719", "1", "NOS", "1500", "0", "18"})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sales-invoice-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

type importInput struct {
	CSV    string `json:"csv"`
	Commit bool   `json:"commit"`
}

type importedInvoice struct {
	Key      string     `json:"key"`
	Row      int        `json:"row"`
	Branch   string     `json:"branch"`
	Customer string     `json:"customer"`
	Date     string     `json:"invoiceDate"`
	Lines    int        `json:"lines"`
	Taxable  string     `json:"taxable"`
	Tax      string     `json:"tax"`
	Total    string     `json:"total"`
	ID       *uuid.UUID `json:"id,omitempty"`
}

var errDryRun = errors.New("dry run")

var importLineFields = []string{"Item code", "Description", "HSN/SAC", "Quantity", "Unit", "Rate", "Discount %", "GST %"}

// readImport parses the CSV into invoices, checking the columns. A horizontal file, one row per
// invoice with Item code 1, Quantity 1 and so on, is expanded to the same vertical rows first.
func readImport(text string) ([]*csvimport.Group, []importError) {
	norm, herr := csvimport.ExpandHorizontal(text, "Invoice key", headerFields, importLineFields)
	if len(herr) > 0 {
		return nil, herr
	}
	return csvimport.Read(norm, importColumns)
}

// headerFields are read from an invoice's first row; later rows may leave them blank.
var headerFields = []string{"Branch code", "Customer code", "Customer GSTIN", "Invoice date", "Due date", "Place of supply", "Reference", "Notes"}

// fieldColumn maps a field name of the invoice form to the CSV column it came from.
var fieldColumn = map[string]string{
	"branchId": "Branch code", "customerId": "Customer code", "invoiceDate": "Invoice date", "dueDate": "Due date",
	"placeOfSupply": "Place of supply", "reference": "Reference", "notes": "Notes", "businessTypeId": "",
	"description": "Description", "hsn": "HSN/SAC", "unit": "Unit", "quantity": "Quantity", "rate": "Rate",
	"discountPct": "Discount %", "gstRate": "GST %", "lines": "",
}

type importItem struct {
	id                  uuid.UUID
	name, hsn, unit     string
	price, gst          string
	active              bool
	resolved, notExists bool
}

// build turns one invoice of the file into the form input, looking up branch, customer and items.
func (h *Handler) build(q *req, tx pgx.Tx, g *csvimport.Group, items map[string]*importItem) (*invoiceInput, []importError) {
	first := g.Rows[0]
	var errs []importError
	add := func(row int, col, msg string) { errs = append(errs, importError{Row: row, Column: col, Message: msg}) }
	errs = append(errs, csvimport.SameHeader(g, headerFields)...)
	in := &invoiceInput{Reference: first.Fields["Reference"], Notes: first.Fields["Notes"]}

	code := first.Fields["Branch code"]
	if code == "" {
		add(first.N, "Branch code", "Enter the code of the branch that issues the invoice.")
	} else if err := tx.QueryRow(q.ctx, `SELECT id FROM branches WHERE company_id = $1 AND lower(code) = lower($2)`,
		q.company, code).Scan(&in.BranchID); errors.Is(err, pgx.ErrNoRows) {
		add(first.N, "Branch code", fmt.Sprintf("No branch has the code %q.", code))
	} else if err != nil {
		return nil, []importError{{Row: first.N, Message: err.Error()}}
	}

	var creditDays int
	var custState string
	cc, gstin := first.Fields["Customer code"], strings.ToUpper(first.Fields["Customer GSTIN"])
	switch {
	case cc != "":
		err := tx.QueryRow(q.ctx, `SELECT id, credit_days, state_code FROM customers WHERE company_id = $1 AND lower(code) = lower($2)`,
			q.company, cc).Scan(&in.CustomerID, &creditDays, &custState)
		if errors.Is(err, pgx.ErrNoRows) {
			add(first.N, "Customer code", fmt.Sprintf("No customer has the code %q.", cc))
		} else if err != nil {
			return nil, []importError{{Row: first.N, Message: err.Error()}}
		}
	case gstin != "":
		rows, err := tx.Query(q.ctx, `SELECT id, credit_days, state_code FROM customers WHERE company_id = $1 AND upper(gstin) = $2 LIMIT 2`,
			q.company, gstin)
		if err != nil {
			return nil, []importError{{Row: first.N, Message: err.Error()}}
		}
		found := 0
		for rows.Next() {
			found++
			if err := rows.Scan(&in.CustomerID, &creditDays, &custState); err != nil {
				rows.Close()
				return nil, []importError{{Row: first.N, Message: err.Error()}}
			}
		}
		rows.Close()
		if found == 0 {
			add(first.N, "Customer GSTIN", fmt.Sprintf("No customer has the GSTIN %s. Add the customer first.", gstin))
		} else if found > 1 {
			add(first.N, "Customer GSTIN", "More than one customer has this GSTIN; use the customer code instead.")
		}
	default:
		add(first.N, "Customer code", "Enter the customer's code or GSTIN.")
	}

	if d, ok := csvimport.Date(first.Fields["Invoice date"]); ok {
		in.InvoiceDate = d
	} else {
		add(first.N, "Invoice date", "Enter the date as YYYY-MM-DD or DD-MM-YYYY.")
	}
	if v := first.Fields["Due date"]; v != "" {
		if d, ok := csvimport.Date(v); ok {
			in.DueDate = d
		} else {
			add(first.N, "Due date", "Enter the date as YYYY-MM-DD or DD-MM-YYYY, or leave it blank.")
		}
	} else if in.InvoiceDate != "" {
		t, _ := time.Parse(dateLayout, in.InvoiceDate)
		in.DueDate = t.AddDate(0, 0, creditDays).Format(dateLayout)
	}
	if v := first.Fields["Place of supply"]; v != "" {
		if code, ok := csvimport.State(v); ok {
			in.PlaceOfSupply = code
		} else {
			add(first.N, "Place of supply", fmt.Sprintf("%q is not a state name or GST state code.", v))
		}
	}

	for _, r := range g.Rows {
		l := lineInput{Description: r.Fields["Description"], HSN: r.Fields["HSN/SAC"], Unit: r.Fields["Unit"],
			Quantity: tax.Dec(r.Fields["Quantity"]), Rate: tax.Dec(strings.ReplaceAll(r.Fields["Rate"], ",", "")),
			DiscountPct: tax.Dec(strings.TrimSuffix(r.Fields["Discount %"], "%")),
			GSTRate:     tax.Dec(strings.TrimSuffix(r.Fields["GST %"], "%"))}
		if ic := r.Fields["Item code"]; ic != "" {
			it, ok := items[strings.ToLower(ic)]
			if !ok {
				it = &importItem{}
				err := tx.QueryRow(q.ctx, `SELECT id, name, hsn_code, unit, sale_price::text, gst_rate::text, is_active
					  FROM items WHERE company_id = $1 AND lower(code) = lower($2)`, q.company, ic).
					Scan(&it.id, &it.name, &it.hsn, &it.unit, &it.price, &it.gst, &it.active)
				if errors.Is(err, pgx.ErrNoRows) {
					it.notExists = true
				} else if err != nil {
					return nil, []importError{{Row: r.N, Message: err.Error()}}
				}
				items[strings.ToLower(ic)] = it
			}
			switch {
			case it.notExists:
				add(r.N, "Item code", fmt.Sprintf("No item has the code %q.", ic))
			case !it.active:
				add(r.N, "Item code", it.name+" is marked inactive.")
			default:
				id := it.id
				l.ItemID = &id
				if l.Description == "" {
					l.Description = it.name
				}
				if l.HSN == "" {
					l.HSN = it.hsn
				}
				if l.Unit == "" {
					l.Unit = it.unit
				}
				if l.Rate == "" {
					l.Rate = tax.Dec(it.price)
				}
				if l.GSTRate == "" {
					l.GSTRate = tax.Dec(it.gst)
				}
			}
		}
		in.Lines = append(in.Lines, l)
	}
	return in, errs
}

func rowErrors(g *csvimport.Group, fields map[string]string) []importError {
	return csvimport.FieldErrors(g, fields, fieldColumn, false)
}

// importInvoices checks the file and, with commit, saves its invoices as drafts. A commit needs
// one Idempotency-Key. Mistakes in the file come back with status 200 and ok false, row by row,
// so the screen can list them.
func (h *Handler) importInvoices(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	var key uuid.UUID
	if in.Commit {
		k, msg := idem.CommitKey(r)
		if msg != "" {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"idempotencyKey": msg})
			return
		}
		key = k
	}
	groups, errs := readImport(in.CSV)
	if !csvimport.Usable(groups) { // nothing to check row by row
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "invoices": []importedInvoice{}})
		return
	}
	q := begin(r)
	var replay string
	var out []importedInvoice
	err := h.tx(q, resInvoice, authz.Import, func(tx pgx.Tx) error {
		if in.Commit {
			held, err := idem.HoldOp(q.ctx, tx, q.company, key, r.URL.Path, httpx.Raw(r))
			if err != nil {
				return err
			}
			if held {
				replay, err = idem.Load(q.ctx, tx, q.company, key)
				if err != nil {
					return err
				}
				if replay == "" {
					return errors.New("the earlier import left no answer")
				}
				return errImportReplay
			}
		}
		items := map[string]*importItem{}
		for _, g := range groups {
			inv, e := h.build(q, tx, g, items)
			if inv == nil {
				errs = append(errs, e...)
				continue
			}
			if len(e) > 0 { // report the lines' own mistakes too, so one round of fixes is enough
				errs = append(errs, e...)
				_, fields := inv.parse()
				lineFields := map[string]string{}
				for k, v := range fields {
					if strings.HasPrefix(k, "lines.") {
						lineFields[k] = v
					}
				}
				errs = append(errs, rowErrors(g, lineFields)...)
				continue
			}
			p, fields := inv.parse()
			if len(fields) > 0 {
				errs = append(errs, rowErrors(g, fields)...)
				continue
			}
			if err := h.resolve(q, tx, p, authz.Import); err != nil {
				var oe *opscope.Error
				if errors.As(err, &oe) { // the operational scope rule, when enforced
					errs = append(errs, importError{Row: g.Rows[0].N, Message: oe.Message})
					continue
				}
				var ce *clientError
				if !errors.As(err, &ce) {
					return err
				}
				if len(ce.fields) > 0 {
					errs = append(errs, rowErrors(g, ce.fields)...)
				} else {
					errs = append(errs, importError{Row: g.Rows[0].N, Message: ce.message})
				}
				continue
			}
			if !q.perms.CanAt(resInvoice, authz.Create, p.branch.ID) {
				errs = append(errs, importError{Row: g.Rows[0].N, Column: "Branch code",
					Message: "You cannot create invoices at " + p.branch.Name + "."})
				continue
			}
			// An import makes drafts, so under the operational scope rule it needs CREATE as well as
			// IMPORT, both through grants whose place is stated, at the branch this draft goes to.
			if err := opscope.Scoped(q.perms, resInvoice, authz.Create, p.branch.ID, p.branch.Name); err != nil {
				var oe *opscope.Error
				errors.As(err, &oe)
				errs = append(errs, importError{Row: g.Rows[0].N, Column: "Branch code", Message: oe.Message})
				continue
			}
			if p.ref != "" {
				var dup *string
				err := tx.QueryRow(q.ctx, `SELECT COALESCE(invoice_no, 'a draft') FROM sales_invoices
					 WHERE customer_id = $1 AND lower(reference) = lower($2) AND deleted_at IS NULL AND status <> 'cancelled' LIMIT 1`,
					p.in.CustomerID, p.ref).Scan(&dup)
				if err == nil {
					errs = append(errs, importError{Row: g.Rows[0].N, Column: "Reference",
						Message: fmt.Sprintf("This customer already has %s with the reference %q; it may have been imported before.", *dup, p.ref)})
					continue
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
				errs = append(errs, importError{Row: g.Rows[0].N, Column: "Invoice date", Message: err.Error()})
				continue
			}
			t := p.totals
			item := importedInvoice{Key: g.Key, Row: g.Rows[0].N, Branch: p.branch.Name, Customer: customerName(p.cust),
				Date: p.in.InvoiceDate, Lines: len(p.lines), Taxable: tax.Money(t.Subtotal), Tax: tax.Money(t.Tax()), Total: tax.Money(t.Total)}
			if in.Commit && len(errs) == 0 {
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				if _, err := tx.Exec(q.ctx, `
					INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
					       place_of_supply, supply_type, reference, notes, subtotal, cgst, sgst, igst, round_off, total, created_by)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), NULLIF($12, ''), $13::numeric, $14::numeric,
					        $15::numeric, $16::numeric, $17::numeric, $18::numeric, $19)`,
					id, q.company, p.branch.ID, p.typeID, p.date, p.due, p.in.CustomerID, p.cust, p.pos, supply(p.intra),
					p.ref, p.notes, tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST),
					tax.Money(t.RoundOff), tax.Money(t.Total), q.p.UserID); err != nil {
					return err
				}
				if err := h.writeLines(q, tx, id, p); err != nil {
					return err
				}
				item.ID = &id
			}
			out = append(out, item)
		}
		if !in.Commit || len(errs) > 0 {
			return errDryRun // nothing is kept
		}
		q.audit(tx, "sales.invoices_imported", "sales_invoice", "", map[string]any{"invoices": len(out)})
		saved, err := json.Marshal(map[string]any{"ok": true, "committed": true, "errors": []importError{}, "invoices": out})
		if err != nil {
			return err
		}
		return idem.Save(q.ctx, tx, q.company, key, string(saved))
	})
	if errors.Is(err, errImportReplay) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(replay))
		return
	}
	if err != nil && !errors.Is(err, errDryRun) {
		fail(w, r, err)
		return
	}
	if out == nil {
		out = []importedInvoice{}
	}
	if len(errs) > 0 {
		for i := range out {
			out[i].ID = nil
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": csvimport.Sorted(errs), "invoices": out})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []importError{}, "invoices": out})
}
