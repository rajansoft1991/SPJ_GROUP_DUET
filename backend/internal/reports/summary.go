package reports

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// docKind describes the documents a summary report adds up: approved sales invoices less approved
// credit notes, or approved purchase bills less approved debit notes. A note counts on its own date.
type docKind struct {
	name       string // "sales" or "purchase"
	resource   string
	header     string // table of the documents
	lines      string // table of their lines
	lineFK     string // column of a line naming its document
	dateCol    string
	partyCol   string
	partyTable string
	partyBy    string // groupBy value for the party: customer or supplier
	partyLabel string
	noteKind   string // notes.kind that reduces these documents
	noteLabel  string
}

var salesDocs = docKind{
	name: "sales", resource: resSales, header: "sales_invoices", lines: "sales_invoice_lines", lineFK: "invoice_id",
	dateCol: "invoice_date", partyCol: "customer_id", partyTable: "customers", partyBy: "customer", partyLabel: "Customer",
	noteKind: "credit_note", noteLabel: "Credit notes",
}

var purchaseDocs = docKind{
	name: "purchase", resource: resPurchase, header: "purchase_bills", lines: "purchase_bill_lines", lineFK: "bill_id",
	dateCol: "bill_date", partyCol: "supplier_id", partyTable: "suppliers", partyBy: "supplier", partyLabel: "Supplier",
	noteKind: "debit_note", noteLabel: "Debit notes",
}

// groupings a summary can be broken down by, in the order the screen offers them.
func (k docKind) groupings() []string { return []string{k.partyBy, "item", "branch", "type", "month"} }

func (k docKind) groupLabel(g string) string {
	switch g {
	case k.partyBy:
		return k.partyLabel
	case "item":
		return "Item"
	case "branch":
		return "Branch"
	case "type":
		return "Type of business"
	}
	return "Month"
}

type summaryRow struct {
	Key       string `json:"key"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Unit      string `json:"unit,omitempty"`     // by item
	Quantity  string `json:"quantity,omitempty"` // by item
	Documents int    `json:"documents"`          // invoices or bills
	Notes     int    `json:"notes"`              // credit or debit notes, already taken off the amounts
	Taxable   string `json:"taxable"`
	Tax       string `json:"tax"`
	Total     string `json:"total"`
}

type summary struct {
	From       string       `json:"from"`
	To         string       `json:"to"`
	GroupBy    string       `json:"groupBy"`
	GroupLabel string       `json:"groupLabel"`
	Groupings  []string     `json:"groupings"`
	Rows       []summaryRow `json:"rows"`
	Documents  int          `json:"documents"`  // approved documents in the period, each counted once
	Notes      int          `json:"notes"`      // approved notes in the period
	NotesTotal string       `json:"notesTotal"` // what the notes took off, a positive amount
	NoteLabel  string       `json:"noteLabel"`
	Taxable    string       `json:"taxable"`
	Tax        string       `json:"tax"`
	Total      string       `json:"total"`
}

type summaryQuery struct {
	from, to time.Time
	groupBy  string
	branch   *uuid.UUID
}

func (h *Handler) readSummary(q *req, k docKind) (summaryQuery, map[string]string, error) {
	bad := map[string]string{}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		return summaryQuery{}, bad, err
	}
	s := summaryQuery{branch: branch, groupBy: q.r.URL.Query().Get("groupBy")}
	if s.groupBy == "" {
		s.groupBy = k.partyBy
	}
	ok := false
	for _, g := range k.groupings() {
		ok = ok || g == s.groupBy
	}
	if !ok {
		bad["groupBy"] = "Choose how to break the report down."
	}
	s.from, s.to, err = h.period(q, bad)
	return s, bad, err
}

// docsCTE is the documents and notes of a period, notes negative: $1 company, $2 from, $3 to,
// $4 branch or null. Lines (CTE l) carry what each line adds; a note's quantity counts only when
// goods came back.
func docsCTE(k docKind) string {
	return fmt.Sprintf(`
		WITH d AS (
		  SELECT id, branch_id, business_type_id, %[3]s AS party_id, %[2]s AS doc_date, false AS note,
		         subtotal, cgst + sgst + igst AS tax, total
		    FROM %[1]s
		   WHERE company_id = $1 AND status = 'posted' AND deleted_at IS NULL
		     AND %[2]s BETWEEN $2 AND $3 AND ($4::uuid IS NULL OR branch_id = $4)
		  UNION ALL
		  SELECT id, branch_id, business_type_id, %[3]s, note_date, true, -subtotal, -(cgst + sgst + igst), -total
		    FROM notes
		   WHERE company_id = $1 AND kind = '%[6]s' AND status = 'posted' AND deleted_at IS NULL
		     AND note_date BETWEEN $2 AND $3 AND ($4::uuid IS NULL OR branch_id = $4)),
		l AS (
		  SELECT d.id AS doc_id, d.note, x.item_id, x.quantity, x.taxable, x.cgst + x.sgst + x.igst AS tax, x.total
		    FROM d JOIN %[4]s x ON x.%[5]s = d.id WHERE NOT d.note
		  UNION ALL
		  SELECT d.id, d.note, x.item_id, CASE WHEN n.reason = 'return' THEN -x.quantity ELSE 0 END,
		         -x.taxable, -(x.cgst + x.sgst + x.igst), -x.total
		    FROM d JOIN notes n ON n.id = d.id JOIN note_lines x ON x.note_id = d.id WHERE d.note)`,
		k.header, k.dateCol, k.partyCol, k.lines, k.lineFK, k.noteKind)
}

// sumSQL is the query of a summary: $1 company, $2 from, $3 to, $4 branch or null.
func sumSQL(k docKind, groupBy string) string {
	counts := `count(DISTINCT d.id) FILTER (WHERE NOT d.note)::int, count(DISTINCT d.id) FILTER (WHERE d.note)::int`
	if groupBy == "item" {
		return docsCTE(k) + fmt.Sprintf(`
			SELECT COALESCE(i.id::text, ''), COALESCE(i.code, ''), COALESCE(i.name, 'Lines without an item'), COALESCE(i.unit, ''),
			       sum(l.quantity)::text, %s,
			       sum(l.taxable)::numeric(18,2)::text, sum(l.tax)::numeric(18,2)::text, sum(l.total)::numeric(18,2)::text
			  FROM l JOIN d ON d.id = l.doc_id
			  LEFT JOIN items i ON i.id = l.item_id
			 GROUP BY i.id, i.code, i.name, i.unit
			 ORDER BY sum(l.total) DESC, 3`, counts)
	}
	var key, code, name, join, order string
	switch groupBy {
	case k.partyBy:
		key, code, name = "p.id::text", "p.code", "p.name"
		join = fmt.Sprintf("JOIN %s p ON p.id = d.party_id", k.partyTable)
		order = "sum(d.total) DESC, 3"
	case "branch":
		key, code, name = "b.id::text", "b.code", "b.name"
		join = "JOIN branches b ON b.id = d.branch_id"
		order = "sum(d.total) DESC, 3"
	case "type":
		key, code, name = "t.id::text", "t.code", "t.name"
		join = "JOIN business_types t ON t.id = d.business_type_id"
		order = "sum(d.total) DESC, 3"
	default: // month
		m := "to_char(d.doc_date, 'YYYY-MM')"
		key, code, name = m, m, "to_char(d.doc_date, 'FMMonth YYYY')"
		order = "1"
	}
	return docsCTE(k) + fmt.Sprintf(`
		SELECT %[1]s, %[2]s, %[3]s, '', '', %[4]s,
		       sum(d.subtotal)::numeric(18,2)::text, sum(d.tax)::numeric(18,2)::text, sum(d.total)::numeric(18,2)::text
		  FROM d
		  %[5]s
		 GROUP BY 1, 2, 3
		 ORDER BY %[6]s`, key, code, name, counts, join, order)
}

// loadSummary adds up the approved documents of the period inside the caller's transaction.
func loadSummary(q *req, tx pgx.Tx, k docKind, s summaryQuery) (summary, error) {
	out := summary{From: s.from.Format(tax.DateLayout), To: s.to.Format(tax.DateLayout), GroupBy: s.groupBy,
		GroupLabel: k.groupLabel(s.groupBy), Groupings: k.groupings(), NoteLabel: k.noteLabel, Rows: []summaryRow{}}
	rows, err := tx.Query(q.ctx, sumSQL(k, s.groupBy), q.company, s.from, s.to, s.branch)
	if err != nil {
		return out, err
	}
	out.Rows, err = pgx.CollectRows(rows, pgx.RowToStructByPos[summaryRow])
	if err != nil {
		return out, err
	}
	// Totals come from the documents themselves, so the item view (line amounts, before round-off)
	// still shows what was invoiced or billed, less the notes.
	err = tx.QueryRow(q.ctx, docsCTE(k)+`
		SELECT count(*) FILTER (WHERE NOT note)::int, count(*) FILTER (WHERE note)::int,
		       COALESCE(-sum(total) FILTER (WHERE note), 0)::numeric(18,2)::text,
		       COALESCE(sum(subtotal), 0)::numeric(18,2)::text,
		       COALESCE(sum(tax), 0)::numeric(18,2)::text, COALESCE(sum(total), 0)::numeric(18,2)::text
		  FROM d`,
		q.company, s.from, s.to, s.branch).Scan(&out.Documents, &out.Notes, &out.NotesTotal, &out.Taxable, &out.Tax, &out.Total)
	return out, err
}

func (h *Handler) summary(k docKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		s, bad, err := h.readSummary(q, k)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if len(bad) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
			return
		}
		var out summary
		if err := h.tx(q, k.resource, authz.View, func(tx pgx.Tx) (err error) {
			out, err = loadSummary(q, tx, k, s)
			return err
		}); err != nil {
			fail(w, r, err)
			return
		}
		branches, err := h.visibleBranches(q, k.resource, authz.View)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		docRes := "sales.invoice"
		if k.name == "purchase" {
			docRes = "purchase.bill"
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"report": out, "branches": branches, "branch": s.branch, "today": tax.Today().Format(tax.DateLayout),
			"can": map[string]bool{
				"download":  anywhere(q.scope, k.resource, authz.Download),
				"print":     anywhere(q.scope, k.resource, authz.Print),
				"documents": anywhere(q.scope, docRes, authz.View),
			},
		})
	}
}

func (h *Handler) exportSummary(k docKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		s, bad, err := h.readSummary(q, k)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if len(bad) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
			return
		}
		buf, cw := newCSV()
		title := map[string]string{"sales": "Sales", "purchase": "Purchases"}[k.name] + " by " + lower(k.groupLabel(s.groupBy))
		period := "From " + s.from.Format(tax.DateLayout) + " to " + s.to.Format(tax.DateLayout)
		err = h.tx(q, k.resource, authz.Download, func(tx pgx.Tx) error {
			out, err := loadSummary(q, tx, k, s)
			if err != nil {
				return err
			}
			bn := branchName(q, tx, s.branch)
			_ = cw.Write([]string{title, period, bn})
			head := []string{"Code", k.groupLabel(s.groupBy)}
			if s.groupBy == "item" {
				head = append(head, "Quantity", "Unit")
			}
			head = append(head, "Documents", k.noteLabel, "Taxable value", "GST", "Total")
			_ = cw.Write(head)
			for _, row := range out.Rows {
				rec := []string{tax.SafeCell(row.Code), tax.SafeCell(row.Name)}
				if s.groupBy == "item" {
					rec = append(rec, row.Quantity, row.Unit)
				}
				rec = append(rec, fmt.Sprint(row.Documents), fmt.Sprint(row.Notes), row.Taxable, row.Tax, row.Total)
				_ = cw.Write(rec)
			}
			foot := []string{"", "Total"}
			if s.groupBy == "item" {
				foot = append(foot, "", "")
			}
			_ = cw.Write(append(foot, fmt.Sprint(out.Documents), fmt.Sprint(out.Notes), out.Taxable, out.Tax, out.Total))
			q.audit(tx, "reports.exported", map[string]any{"report": title, "period": period, "branch": bn})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		cw.Flush()
		sendCSV(w, fmt.Sprintf("%s-by-%s-%s.csv", k.name, s.groupBy, s.to.Format("20060102")), buf.Bytes())
	}
}

func lower(s string) string {
	if s == "" {
		return s
	}
	b := []byte(s)
	if b[0] >= 'A' && b[0] <= 'Z' {
		b[0] += 'a' - 'A'
	}
	return string(b)
}
