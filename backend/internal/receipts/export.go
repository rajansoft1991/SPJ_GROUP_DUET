package receipts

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

// exportReceipts writes the filtered goods receipts as CSV. ?format=xlsx is handled by the
// shared export middleware.
func (h *Handler) exportReceipts(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	f, bad := readFilter(r, q)
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	header := []string{"Receipt number", "Status", "Receipt date", "Order number", "Supplier", "Challan",
		"Branch", "Value", "Billing", "Quantity", "Created by", "Created at", "Updated by", "Updated at"}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	_ = cw.Write(header)
	n := 0
	err := h.tx(q, authz.Download, func(tx pgx.Tx) error {
		if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT COALESCE(g.receipt_no, 'Draft'), g.status, to_char(g.receipt_date, 'YYYY-MM-DD'), COALESCE(o.order_no, ''),
			       g.supplier->>'name', COALESCE(g.challan_no, ''), b.name, g.total_value::text, `+billingExpr+`,
			       `+listcols.QtyText("goods_receipt_lines l", "receipt_id", "g", "l.quantity", "l.unit")+`, `+listcols.Audit("g")+`
			  FROM goods_receipts g JOIN orders o ON o.id = g.order_id JOIN branches b ON b.id = g.branch_id
			  JOIN users cu ON cu.id = g.created_by LEFT JOIN users uu ON uu.id = g.updated_by
			 WHERE `+listWhere+` AND ($6 = '' OR ($6 = 'unbilled' AND g.status = 'posted' AND `+billingExpr+` <> 'full') OR g.status = $6)
			 ORDER BY g.receipt_date, g.receipt_no NULLS LAST LIMIT `+fmt.Sprint(exportLimit+1), append(f.args(), f.status)...)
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
			for _, i := range []int{4, 5, 6, 10, 12} {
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
		q.audit(tx, "purchase.receipts_exported", "", map[string]any{"rows": n})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	name := fmt.Sprintf("goods-receipts-%s.csv", tax.Today().Format("20060102"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}
