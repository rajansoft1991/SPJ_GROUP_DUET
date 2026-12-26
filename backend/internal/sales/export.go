package sales

import (
	"bytes"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/exportcap"
	"spjerp/internal/httpx"
	"spjerp/internal/listbranch"
	"spjerp/internal/listcols"
	"spjerp/internal/tax"
)

const exportLimit = 20000

// exportInvoices writes the filtered invoices as CSV, which spreadsheet programs open directly.
func (h *Handler) exportInvoices(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // byte order mark, so Excel reads the file as UTF-8
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write([]string{"Invoice number", "Status", "Invoice date", "Due date", "Customer", "Customer GSTIN",
		"Place of supply", "Branch", "Taxable value", "CGST", "SGST", "IGST", "Round off", "Total", "Reference",
		"Quantity", "Created by", "Created at", "Updated by", "Updated at"})
	n := 0
	err := h.tx(q, resInvoice, authz.Download, func(tx pgx.Tx) error {
		if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT COALESCE(i.invoice_no, 'Draft'), i.status, to_char(i.invoice_date, 'YYYY-MM-DD'), to_char(i.due_date, 'YYYY-MM-DD'),
			       i.customer->>'name', COALESCE(i.customer->>'gstin', ''), i.place_of_supply, b.name,
			       i.subtotal::text, i.cgst::text, i.sgst::text, i.igst::text, i.round_off::text, i.total::text, COALESCE(i.reference, ''),
			       `+listcols.QtyText("sales_invoice_lines l", "invoice_id", "i", "l.quantity", "l.unit")+`, `+listcols.Audit("i")+`
			  FROM sales_invoices i JOIN branches b ON b.id = i.branch_id
			  JOIN users cu ON cu.id = i.created_by LEFT JOIN users uu ON uu.id = i.updated_by
			 WHERE `+listWhere+` AND ($5 = '' OR i.status = $5)
			 ORDER BY i.invoice_date, i.invoice_no NULLS LAST LIMIT `+fmt.Sprint(exportLimit+1), append(f.args(), f.status)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			rec := make([]string, 20)
			ptrs := make([]any, 20)
			for i := range rec {
				ptrs[i] = &rec[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			rec[1] = map[string]string{"draft": "Draft", "posted": "Approved", "cancelled": "Cancelled"}[rec[1]]
			rec[6] = rec[6] + " " + tax.StateName(rec[6])
			for _, i := range []int{4, 7, 14, 16, 18} {
				rec[i] = tax.SafeCell(rec[i])
			}
			_ = cw.Write(rec)
			n++
			if n > exportLimit {
				return exportcap.ErrTooLarge
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		q.audit(tx, "sales.invoices_exported", "sales_invoice", "", map[string]any{"rows": n})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	name := fmt.Sprintf("sales-invoices-%s.csv", tax.Today().Format("20060102"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}
