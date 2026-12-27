package purchase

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

// Bill import: a CSV file with one row per bill line. Rows that share a bill key make one bill;
// its header (branch, supplier, invoice number, dates ...) is read from its first row. Every bill
// is checked exactly as if it were entered on the screen, including the rule that a supplier
// invoice is booked once, and is saved as a draft to be approved as usual. Nothing is saved
// unless every row is correct.

var importColumns = []string{"Bill key", "Branch code", "Supplier code", "Supplier GSTIN", "Supplier invoice no",
	"Supplier invoice date", "Bill date", "Due date", "Place of supply", "Reverse charge", "Reference", "Notes",
	"Item code", "Description", "HSN/SAC", "Quantity", "Unit", "Rate", "Discount %", "GST %"}

// importHeader are read from a bill's first row; later rows may leave them blank.
var importHeader = []string{"Branch code", "Supplier code", "Supplier GSTIN", "Supplier invoice no", "Supplier invoice date",
	"Bill date", "Due date", "Place of supply", "Reverse charge", "Reference", "Notes"}

// importField maps a field of the bill form to the CSV column it came from.
var importField = map[string]string{
	"branchId": "Branch code", "supplierId": "Supplier code", "supplierInvoiceNo": "Supplier invoice no",
	"supplierInvoiceDate": "Supplier invoice date", "billDate": "Bill date", "dueDate": "Due date",
	"placeOfSupply": "Place of supply", "reference": "Reference", "notes": "Notes", "businessTypeId": "", "lines": "",
	"description": "Description", "hsn": "HSN/SAC", "unit": "Unit", "quantity": "Quantity", "rate": "Rate",
	"discountPct": "Discount %", "gstRate": "GST %",
}

type importError = csvimport.Error

var importLineFields = []string{"Item code", "Description", "HSN/SAC", "Quantity", "Unit", "Rate", "Discount %", "GST %"}

func readBillImport(text string) ([]*csvimport.Group, []importError) {
	norm, herr := csvimport.ExpandHorizontal(text, "Bill key", importHeader, importLineFields)
	if len(herr) > 0 {
		return nil, herr
	}
	return csvimport.Read(norm, importColumns)
}

var errDryRun = errors.New("dry run")
var errImportReplay = errors.New("import replay")

func (h *Handler) importTemplate(w http.ResponseWriter, r *http.Request) {
	day := tax.Today().Format(tax.DateLayout)
	data := csvimport.Template(importColumns,
		[]string{"B-1", "HO", "SUP001", "", "GST/2026/0451", day, "", "", "", "N", "PO 120", "",
			"ITEM001", "", "", "25", "", "", "", ""},
		[]string{"B-1", "", "", "", "", "", "", "", "", "", "", "", "", "Freight", "996511", "1", "NOS", "800", "0", "18"})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="purchase-bill-import-template.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

type importInput struct {
	CSV    string `json:"csv"`
	Commit bool   `json:"commit"`
}

type importedBill struct {
	Key       string     `json:"key"`
	Row       int        `json:"row"`
	Branch    string     `json:"branch"`
	Supplier  string     `json:"supplier"`
	InvoiceNo string     `json:"supplierInvoiceNo"`
	BillDate  string     `json:"billDate"`
	Lines     int        `json:"lines"`
	Taxable   string     `json:"taxable"`
	Tax       string     `json:"tax"`
	Total     string     `json:"total"`
	Reverse   bool       `json:"reverseCharge"`
	ID        *uuid.UUID `json:"id,omitempty"`
}

type importItem struct {
	id                uuid.UUID
	name, hsn, unit   string
	price, gst        string
	active, notExists bool
}

// buildBill turns one bill of the file into the form input, looking up branch, supplier and items.
func buildBill(q *req, tx pgx.Tx, g *csvimport.Group, items map[string]*importItem) (*billInput, []importError, error) {
	first := g.Rows[0]
	errs := csvimport.SameHeader(g, importHeader)
	add := func(row int, col, msg string) { errs = append(errs, importError{Row: row, Column: col, Message: msg}) }
	in := &billInput{SupplierInvoiceNo: first.Fields["Supplier invoice no"], Reference: first.Fields["Reference"], Notes: first.Fields["Notes"]}

	code := first.Fields["Branch code"]
	if code == "" {
		add(first.N, "Branch code", "Enter the code of the branch that received the goods or service.")
	} else if err := tx.QueryRow(q.ctx, `SELECT id FROM branches WHERE company_id = $1 AND lower(code) = lower($2)`,
		q.company, code).Scan(&in.BranchID); errors.Is(err, pgx.ErrNoRows) {
		add(first.N, "Branch code", fmt.Sprintf("No branch has the code %q.", code))
	} else if err != nil {
		return nil, nil, err
	}

	creditDays := 0
	sc, gstin := first.Fields["Supplier code"], strings.ToUpper(first.Fields["Supplier GSTIN"])
	switch {
	case sc != "":
		err := tx.QueryRow(q.ctx, `SELECT id, credit_days FROM suppliers WHERE company_id = $1 AND lower(code) = lower($2)`,
			q.company, sc).Scan(&in.SupplierID, &creditDays)
		if errors.Is(err, pgx.ErrNoRows) {
			add(first.N, "Supplier code", fmt.Sprintf("No supplier has the code %q.", sc))
		} else if err != nil {
			return nil, nil, err
		}
	case gstin != "":
		rows, err := tx.Query(q.ctx, `SELECT id, credit_days FROM suppliers WHERE company_id = $1 AND upper(gstin) = $2 LIMIT 2`,
			q.company, gstin)
		if err != nil {
			return nil, nil, err
		}
		found := 0
		for rows.Next() {
			found++
			if err := rows.Scan(&in.SupplierID, &creditDays); err != nil {
				rows.Close()
				return nil, nil, err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
		if found == 0 {
			add(first.N, "Supplier GSTIN", fmt.Sprintf("No supplier has the GSTIN %s. Add the supplier first.", gstin))
		} else if found > 1 {
			add(first.N, "Supplier GSTIN", "More than one supplier has this GSTIN; use the supplier code instead.")
		}
	default:
		add(first.N, "Supplier code", "Enter the supplier's code or GSTIN.")
	}

	if d, ok := csvimport.Date(first.Fields["Supplier invoice date"]); ok {
		in.SupplierInvoiceDate = d
	} else {
		add(first.N, "Supplier invoice date", "Enter the date as YYYY-MM-DD or DD-MM-YYYY.")
	}
	in.BillDate = in.SupplierInvoiceDate
	if v := first.Fields["Bill date"]; v != "" {
		if d, ok := csvimport.Date(v); ok {
			in.BillDate = d
		} else {
			add(first.N, "Bill date", "Enter the date as YYYY-MM-DD or DD-MM-YYYY, or leave it blank to use the invoice date.")
		}
	}
	if v := first.Fields["Due date"]; v != "" {
		if d, ok := csvimport.Date(v); ok {
			in.DueDate = d
		} else {
			add(first.N, "Due date", "Enter the date as YYYY-MM-DD or DD-MM-YYYY, or leave it blank.")
		}
	} else if in.SupplierInvoiceDate != "" {
		t, _ := time.Parse(tax.DateLayout, in.SupplierInvoiceDate)
		in.DueDate = t.AddDate(0, 0, creditDays).Format(tax.DateLayout)
	}
	if v := first.Fields["Place of supply"]; v != "" {
		if c, ok := csvimport.State(v); ok {
			in.PlaceOfSupply = c
		} else {
			add(first.N, "Place of supply", fmt.Sprintf("%q is not a state name or GST state code.", v))
		}
	}
	if rc, ok := csvimport.Yes(first.Fields["Reverse charge"]); ok {
		in.ReverseCharge = rc
	} else {
		add(first.N, "Reverse charge", "Enter Y or N.")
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
				err := tx.QueryRow(q.ctx, `SELECT id, name, hsn_code, unit, purchase_price::text, gst_rate::text, is_active
					  FROM items WHERE company_id = $1 AND lower(code) = lower($2)`, q.company, ic).
					Scan(&it.id, &it.name, &it.hsn, &it.unit, &it.price, &it.gst, &it.active)
				if errors.Is(err, pgx.ErrNoRows) {
					it.notExists = true
				} else if err != nil {
					return nil, nil, err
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
	return in, errs, nil
}

// importBills checks the file and, with commit, saves its bills as drafts. A commit needs one
// Idempotency-Key. Mistakes in the file come back with status 200 and ok false, row by row, so
// the screen can list them.
func (h *Handler) importBills(w http.ResponseWriter, r *http.Request) {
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
	groups, errs := readBillImport(in.CSV)
	if !csvimport.Usable(groups) { // nothing to check row by row
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": errs, "bills": []importedBill{}})
		return
	}
	q := begin(r)
	var replay string
	var out []importedBill
	err := h.tx(q, resBill, authz.Import, func(tx pgx.Tx) error {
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
		seen := map[string]int{} // supplier + invoice no + FY -> first row, to catch a bill twice in the file
		for _, g := range groups {
			bill, e, err := buildBill(q, tx, g, items)
			if err != nil {
				return err
			}
			p, fields := bill.parse()
			if len(e) > 0 { // report the lines' own mistakes too, so one round of fixes is enough
				errs = append(errs, e...)
				errs = append(errs, csvimport.FieldErrors(g, fields, importField, true)...)
				continue
			}
			if len(fields) > 0 {
				errs = append(errs, csvimport.FieldErrors(g, fields, importField, false)...)
				continue
			}
			if err := h.resolve(q, tx, p, authz.Import, uuid.Nil); err != nil {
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
					errs = append(errs, csvimport.FieldErrors(g, ce.fields, importField, false)...)
				} else {
					errs = append(errs, importError{Row: g.Rows[0].N, Column: "Branch code", Message: ce.message})
				}
				continue
			}
			if !q.perms.CanAt(resBill, authz.Create, p.branch.ID) {
				errs = append(errs, importError{Row: g.Rows[0].N, Column: "Branch code",
					Message: "You cannot create bills at " + p.branch.Name + "."})
				continue
			}
			// An import makes drafts, so under the operational scope rule it needs CREATE as well as
			// IMPORT, both through grants whose place is stated, at the branch this draft goes to.
			if err := opscope.Scoped(q.perms, resBill, authz.Create, p.branch.ID, p.branch.Name); err != nil {
				var oe *opscope.Error
				errors.As(err, &oe)
				errs = append(errs, importError{Row: g.Rows[0].N, Column: "Branch code", Message: oe.Message})
				continue
			}
			k := p.in.SupplierID.String() + "|" + p.invNo + "|" + p.invFY
			if row, dup := seen[k]; dup {
				errs = append(errs, importError{Row: g.Rows[0].N, Column: "Supplier invoice no",
					Message: fmt.Sprintf("Invoice %s from %s is also in row %d of this file.", p.invNo, p.supName, row)})
				continue
			}
			seen[k] = g.Rows[0].N
			if err := ledger.CheckOpen(q.ctx, tx, q.company, p.billDate); err != nil {
				errs = append(errs, importError{Row: g.Rows[0].N, Column: "Bill date", Message: err.Error()})
				continue
			}
			t := p.totals
			item := importedBill{Key: g.Key, Row: g.Rows[0].N, Branch: p.branch.Name, Supplier: p.supName, InvoiceNo: p.invNo,
				BillDate: p.billDate.Format(tax.DateLayout), Lines: len(p.lines), Taxable: tax.Money(t.Subtotal),
				Tax: tax.Money(t.CGST + t.SGST + t.IGST), Total: tax.Money(t.Total), Reverse: p.in.ReverseCharge}
			if in.Commit && len(errs) == 0 {
				id, err := uuid.NewV7()
				if err != nil {
					return err
				}
				if _, err := tx.Exec(q.ctx, `
					INSERT INTO purchase_bills (id, company_id, branch_id, business_type_id, bill_date, supplier_id, supplier,
					       supplier_invoice_no, supplier_invoice_date, supplier_invoice_fy, due_date, place_of_supply, supply_type,
					       reverse_charge, reference, notes, subtotal, cgst, sgst, igst, round_off, total, created_by)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, NULLIF($15, ''), NULLIF($16, ''),
					        $17::numeric, $18::numeric, $19::numeric, $20::numeric, $21::numeric, $22::numeric, $23)`,
					id, q.company, p.branch.ID, p.typeID, p.billDate, p.in.SupplierID, p.supplier,
					p.invNo, p.invDate, p.invFY, p.due, p.pos, supply(p.intra),
					p.in.ReverseCharge, p.ref, p.notes, tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST),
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
		q.audit(tx, "purchase.bills_imported", "purchase_bill", "", map[string]any{"bills": len(out)})
		saved, err := json.Marshal(map[string]any{"ok": true, "committed": true, "errors": []importError{}, "bills": out})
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
	if duplicateInvoice(err) {
		err = errDuplicate
	}
	if err != nil && !errors.Is(err, errDryRun) {
		fail(w, r, err)
		return
	}
	if out == nil {
		out = []importedBill{}
	}
	if len(errs) > 0 {
		for i := range out {
			out[i].ID = nil
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": false, "committed": false, "errors": csvimport.Sorted(errs), "bills": out})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "committed": in.Commit, "errors": []importError{}, "bills": out})
}
