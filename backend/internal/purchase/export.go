package purchase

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

// exportBills writes the filtered bills as CSV, which spreadsheet programs open directly. The
// columns are the ones a GST input-credit reconciliation needs.
func (h *Handler) exportBills(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	header := []string{"Bill number", "Status", "Bill date", "Supplier", "Supplier GSTIN", "Supplier invoice no.",
		"Supplier invoice date", "Due date", "Place of supply", "Reverse charge", "Branch", "Taxable value", "CGST", "SGST",
		"IGST", "Round off", "Total payable", "Reference", "Quantity", "Created by", "Created at", "Updated by", "Updated at"}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // byte order mark, so Excel reads the file as UTF-8
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write(header)
	n := 0
	err := h.tx(q, resBill, authz.Download, func(tx pgx.Tx) error {
		if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT COALESCE(p.bill_no, 'Draft'), p.status, to_char(p.bill_date, 'YYYY-MM-DD'), p.supplier->>'name',
			       COALESCE(p.supplier->>'gstin', ''), p.supplier_invoice_no, to_char(p.supplier_invoice_date, 'YYYY-MM-DD'),
			       to_char(p.due_date, 'YYYY-MM-DD'), p.place_of_supply, CASE WHEN p.reverse_charge THEN 'Yes' ELSE 'No' END, b.name,
			       p.subtotal::text, p.cgst::text, p.sgst::text, p.igst::text, p.round_off::text, p.total::text, COALESCE(p.reference, ''),
			       `+listcols.QtyText("purchase_bill_lines l", "bill_id", "p", "l.quantity", "l.unit")+`, `+listcols.Audit("p")+`
			  FROM purchase_bills p JOIN branches b ON b.id = p.branch_id
			  JOIN users cu ON cu.id = p.created_by LEFT JOIN users uu ON uu.id = p.updated_by
			 WHERE `+listWhere+` AND ($7 = '' OR p.status = $7)
			 ORDER BY p.bill_date, p.bill_no NULLS LAST LIMIT `+fmt.Sprint(exportLimit+1), append(f.args(), f.status)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			rec := make([]string, len(header))
			ptrs := make([]any, len(header))
			for i := range rec {
				ptrs[i] = &rec[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			rec[1] = map[string]string{"draft": "Draft", "posted": "Approved", "cancelled": "Cancelled"}[rec[1]]
			rec[8] = rec[8] + " " + tax.StateName(rec[8])
			for _, i := range []int{3, 5, 10, 17, 19, 21} { // text that came from people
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
		q.audit(tx, "purchase.bills_exported", "purchase_bill", "", map[string]any{"rows": n})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	name := fmt.Sprintf("purchase-bills-%s.csv", tax.Today().Format("20060102"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}
