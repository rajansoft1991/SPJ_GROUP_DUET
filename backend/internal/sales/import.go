package sales

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Invoice import: a CSV file with one row per invoice line. Rows that share an invoice key make
// one invoice; its header (branch, customer, dates ...) is read from its first row. Every invoice
// is checked exactly as if it were entered on the screen, and is saved as a draft to be approved
// as usual. Nothing is saved unless every row is correct.

var importColumns = []string{"Invoice key", "Branch code", "Customer code", "Customer GSTIN", "Invoice date", "Due date",
	"Place of supply", "Reference", "Notes", "Item code", "Description", "HSN/SAC", "Quantity", "Unit", "Rate",
	"Discount %", "GST %"}

const (
	importMaxRows     = 3000
	importMaxInvoices = 500
)

func (h *Handler) importTemplate(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(&buf)
	_ = cw.Write(importColumns)
	_ = cw.Write([]string{"INV-1", "HO", "CUST001", "", tax.Today().Format(dateLayout), "", "", "PO 4512", "",
		"ITEM001", "", "", "10", "", "", "", ""})
	_ = cw.Write([]string{"INV-1", "", "", "", "", "", "", "", "", "", "Installation charges", "998719", "1", "NOS", "1500", "0", "18"})
	cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sales-invoice-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

type importInput struct {
	CSV    string `json:"csv"`
	Commit bool   `json:"commit"`
}

type importError struct {
	Row     int    `json:"row"` // row number in the file, the heading being row 1; 0 for the whole file
	Column  string `json:"column,omitempty"`
	Message string `json:"message"`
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

type importRow struct {
	n      int
	fields map[string]string
}

// importGroup is one invoice of the file.
type importGroup struct {
	key  string
	rows []importRow
}

var errDryRun = errors.New("dry run")

func parseImportDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{dateLayout, "02-01-2006", "02/01/2006", "2/1/2006", "2-1-2006", "02.01.2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format(dateLayout), true
		}
	}
	return "", false
}

// readImport parses the CSV into invoices, checking the columns.
func readImport(text string) ([]*importGroup, []importError) {
	text = strings.TrimPrefix(text, "\uFEFF")
	cr := csv.NewReader(strings.NewReader(text))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	head, err := cr.Read()
	if err != nil {
		return nil, []importError{{Message: "The file is empty or is not a CSV file."}}
	}
	index := map[string]int{}
	for i, h := range head {
		index[strings.ToLower(strings.TrimSpace(h))] = i
	}
	var errs []importError
	for _, c := range importColumns {
		if _, ok := index[strings.ToLower(c)]; !ok {
			errs = append(errs, importError{Column: c, Message: fmt.Sprintf("The column %q is missing. Start from the template.", c)})
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	var groups []*importGroup
	byKey := map[string]*importGroup{}
	n := 1
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		n++
		if err != nil {
			return nil, []importError{{Row: n, Message: "This row cannot be read: " + err.Error()}}
		}
		if n-1 > importMaxRows {
			return nil, []importError{{Message: fmt.Sprintf("A file can have up to %d rows. Split it into smaller files.", importMaxRows)}}
		}
		row := importRow{n: n, fields: map[string]string{}}
		blank := true
		for _, c := range importColumns {
			i := index[strings.ToLower(c)]
			if i < len(rec) {
				v := strings.TrimSpace(rec[i])
				row.fields[c] = v
				if v != "" && c != "Invoice key" {
					blank = false
				}
			}
		}
		if blank { // nothing but perhaps a key
			continue
		}
		key := row.fields["Invoice key"]
		if key == "" {
			errs = append(errs, importError{Row: n, Column: "Invoice key", Message: "Give each row the key of its invoice."})
			continue
		}
		g := byKey[key]
		if g == nil {
			g = &importGroup{key: key}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.rows = append(g.rows, row)
	}
	if len(groups) == 0 && len(errs) == 0 {
		errs = append(errs, importError{Message: "The file has no rows below the headings."})
	}
	if len(groups) > importMaxInvoices {
		errs = append(errs, importError{Message: fmt.Sprintf("A file can have up to %d invoices.", importMaxInvoices)})
	}
	return groups, errs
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
func (h *Handler) build(q *req, tx pgx.Tx, g *importGroup, items map[string]*importItem) (*invoiceInput, []importError) {
	first := g.rows[0]
	var errs []importError
	add := func(row int, col, msg string) { errs = append(errs, importError{Row: row, Column: col, Message: msg}) }
	for _, r := range g.rows[1:] {
		for _, f := range headerFields {
			if v := r.fields[f]; v != "" && v != first.fields[f] {
				add(r.n, f, fmt.Sprintf("Differs from row %d of the same invoice; leave it blank or repeat %q.", first.n, first.fields[f]))
			}
		}
	}
	in := &invoiceInput{Reference: first.fields["Reference"], Notes: first.fields["Notes"]}

	code := first.fields["Branch code"]
	if code == "" {
		add(first.n, "Branch code", "Enter the code of the branch that issues the invoice.")
	} else if err := tx.QueryRow(q.ctx, `SELECT id FROM branches WHERE company_id = $1 AND lower(code) = lower($2)`,
		q.company, code).Scan(&in.BranchID); errors.Is(err, pgx.ErrNoRows) {
		add(first.n, "Branch code", fmt.Sprintf("No branch has the code %q.", code))
	} else if err != nil {
		return nil, []importError{{Row: first.n, Message: err.Error()}}
	}

	var creditDays int
	var custState string
	cc, gstin := first.fields["Customer code"], strings.ToUpper(first.fields["Customer GSTIN"])
	switch {
	case cc != "":
		err := tx.QueryRow(q.ctx, `SELECT id, credit_days, state_code FROM customers WHERE company_id = $1 AND lower(code) = lower($2)`,
			q.company, cc).Scan(&in.CustomerID, &creditDays, &custState)
		if errors.Is(err, pgx.ErrNoRows) {
			add(first.n, "Customer code", fmt.Sprintf("No customer has the code %q.", cc))
		} else if err != nil {
			return nil, []importError{{Row: first.n, Message: err.Error()}}
		}
	case gstin != "":
		rows, err := tx.Query(q.ctx, `SELECT id, credit_days, state_code FROM customers WHERE company_id = $1 AND upper(gstin) = $2 LIMIT 2`,
			q.company, gstin)
		if err != nil {
			return nil, []importError{{Row: first.n, Message: err.Error()}}
		}
		found := 0
		for rows.Next() {
			found++
			if err := rows.Scan(&in.CustomerID, &creditDays, &custState); err != nil {
				rows.Close()
				return nil, []importError{{Row: first.n, Message: err.Error()}}
			}
		}
		rows.Close()
		if found == 0 {
			add(first.n, "Customer GSTIN", fmt.Sprintf("No customer has the GSTIN %s. Add the customer first.", gstin))
		} else if found > 1 {
			add(first.n, "Customer GSTIN", "More than one customer has this GSTIN; use the customer code instead.")
		}
	default:
		add(first.n, "Customer code", "Enter the customer's code or GSTIN.")
	}

	if d, ok := parseImportDate(first.fields["Invoice date"]); ok {
		in.InvoiceDate = d
	} else {
		add(first.n, "Invoice date", "Enter the date as YYYY-MM-DD or DD-MM-YYYY.")
	}
	if v := first.fields["Due date"]; v != "" {
		if d, ok := parseImportDate(v); ok {
			in.DueDate = d
		} else {
			add(first.n, "Due date", "Enter the date as YYYY-MM-DD or DD-MM-YYYY, or leave it blank.")
		}
	} else if in.InvoiceDate != "" {
		t, _ := time.Parse(dateLayout, in.InvoiceDate)
		in.DueDate = t.AddDate(0, 0, creditDays).Format(dateLayout)
	}
	if v := first.fields["Place of supply"]; v != "" {
		switch {
		case tax.StateName(v) != "":
			in.PlaceOfSupply = v
		case len(v) == 1 && tax.StateName("0"+v) != "":
			in.PlaceOfSupply = "0" + v
		case tax.StateCodeOf(v) != "":
			in.PlaceOfSupply = tax.StateCodeOf(v)
		default:
			add(first.n, "Place of supply", fmt.Sprintf("%q is not a state name or GST state code.", v))
		}
	}

	for _, r := range g.rows {
		l := lineInput{Description: r.fields["Description"], HSN: r.fields["HSN/SAC"], Unit: r.fields["Unit"],
			Quantity: tax.Dec(r.fields["Quantity"]), Rate: tax.Dec(strings.ReplaceAll(r.fields["Rate"], ",", "")),
			DiscountPct: tax.Dec(strings.TrimSuffix(r.fields["Discount %"], "%")),
			GSTRate:     tax.Dec(strings.TrimSuffix(r.fields["GST %"], "%"))}
		if ic := r.fields["Item code"]; ic != "" {
			it, ok := items[strings.ToLower(ic)]
			if !ok {
				it = &importItem{}
				err := tx.QueryRow(q.ctx, `SELECT id, name, hsn_code, unit, sale_price::text, gst_rate::text, is_active
					  FROM items WHERE company_id = $1 AND lower(code) = lower($2)`, q.company, ic).
					Scan(&it.id, &it.name, &it.hsn, &it.unit, &it.price, &it.gst, &it.active)
				if errors.Is(err, pgx.ErrNoRows) {
					it.notExists = true
				} else if err != nil {
					return nil, []importError{{Row: r.n, Message: err.Error()}}
				}
				items[strings.ToLower(ic)] = it
			}
			switch {
			case it.notExists:
				add(r.n, "Item code", fmt.Sprintf("No item has the code %q.", ic))
			case !it.active:
				add(r.n, "Item code", it.name+" is marked inactive.")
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

// rowErrors maps the form's field errors onto file rows and columns.
func rowErrors(g *importGroup, fields map[string]string) []importError {
	var errs []importError
	for k, msg := range fields {
		row, col := g.rows[0].n, ""
		if strings.HasPrefix(k, "lines.") {
			var i int
			var f string
			if _, err := fmt.Sscanf(k, "lines.%d.%s", &i, &f); err == nil && i < len(g.rows) {
				row, col = g.rows[i].n, fieldColumn[f]
			}
		} else {
			col = fieldColumn[k]
		}
		errs = append(errs, importError{Row: row, Column: col, Message: msg})
	}
	return errs
}

// importInvoices checks the file and, with commit, saves its invoices as drafts. Mistakes in the
// file come back with status 200 and ok false, row by row, so the screen can list them.
func (h *Handler) importInvoices(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	groups, errs := readImport(in.CSV)
	if len(groups) == 0 || len(groups) > importMaxInvoices { // nothing to check row by row
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "invoices": []importedInvoice{}})
		return
	}
	q := begin(r)
	var out []importedInvoice
	err := h.tx(q, resInvoice, authz.Import, func(tx pgx.Tx) error {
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
				var ce *clientError
				if !errors.As(err, &ce) {
					return err
				}
				if len(ce.fields) > 0 {
					errs = append(errs, rowErrors(g, ce.fields)...)
				} else {
					errs = append(errs, importError{Row: g.rows[0].n, Message: ce.message})
				}
				continue
			}
			if !q.perms.CanAt(resInvoice, authz.Create, p.branch.ID) {
				errs = append(errs, importError{Row: g.rows[0].n, Column: "Branch code",
					Message: "You cannot create invoices at " + p.branch.Name + "."})
				continue
			}
			if p.ref != "" {
				var dup *string
				err := tx.QueryRow(q.ctx, `SELECT COALESCE(invoice_no, 'a draft') FROM sales_invoices
					 WHERE customer_id = $1 AND lower(reference) = lower($2) AND deleted_at IS NULL AND status <> 'cancelled' LIMIT 1`,
					p.in.CustomerID, p.ref).Scan(&dup)
				if err == nil {
					errs = append(errs, importError{Row: g.rows[0].n, Column: "Reference",
						Message: fmt.Sprintf("This customer already has %s with the reference %q; it may have been imported before.", *dup, p.ref)})
					continue
				} else if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
			}
			t := p.totals
			item := importedInvoice{Key: g.key, Row: g.rows[0].n, Branch: p.branch.Name, Customer: customerName(p.cust),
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
		return nil
	})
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
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": sortErrors(errs), "invoices": out})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []importError{}, "invoices": out})
}

func sortErrors(errs []importError) []importError {
	for i := 1; i < len(errs); i++ {
		for j := i; j > 0 && (errs[j].Row < errs[j-1].Row || errs[j].Row == errs[j-1].Row && errs[j].Column < errs[j-1].Column); j-- {
			errs[j], errs[j-1] = errs[j-1], errs[j]
		}
	}
	if len(errs) > 200 {
		errs = errs[:200]
	}
	return errs
}
