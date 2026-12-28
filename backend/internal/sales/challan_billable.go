package sales

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/partysnap"
	"spjerp/internal/tax"
)

// Duet D2.5: what is still to bill on a posted delivery challan, for the invoice form's Create
// Invoice. Read only: posting (checkChallanBill, Cursor #122) still refuses an overbilled line.
// Billed counts posted invoices only; a draft against the challan is shown apart, since it bills
// nothing until it is approved.

type billableLine struct {
	LineNo   int        `json:"lineNo"`
	ItemID   *uuid.UUID `json:"itemId"`
	ItemCode string     `json:"itemCode"`
	ItemName string     `json:"itemName"`
	Unit     string     `json:"unit"`
	GodownID *uuid.UUID `json:"godownId"`
	// The manufacturer and pack the challan line was picked with; the invoice line carries them.
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
	Quantity       string     `json:"quantity"`
	Billed         string     `json:"billed"`
	InDrafts       string     `json:"inDrafts"`
	Remaining      string     `json:"remaining"`
}

type billableChallan struct {
	ID           uuid.UUID       `json:"id"`
	Number       *string         `json:"number"`
	Status       string          `json:"status"`
	BranchID     uuid.UUID       `json:"branchId"`
	CustomerID   uuid.UUID       `json:"customerId"`
	CustomerCode string          `json:"customerCode"`
	CustomerName string          `json:"customerName"`
	ChallanDate  string          `json:"challanDate"`
	Lines        []billableLine  `json:"lines"`
	CanBill      bool            `json:"canBill"`
	Customer     json.RawMessage `json:"customer"`
}

func (h *Handler) billableChallan(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "challanID")
	if !ok {
		return
	}
	q := begin(r)
	out := billableChallan{Lines: []billableLine{}}
	err := h.tx(q, resInvoice, authz.Read, func(tx pgx.Tx) error {
		var day time.Time
		if err := tx.QueryRow(q.ctx, `
			SELECT c.id, c.challan_no, c.status, c.branch_id, c.customer_id, cu.code, COALESCE(c.customer->>'name', cu.name), c.challan_date, c.customer
			  FROM delivery_challans c JOIN customers cu ON cu.id = c.customer_id
			 WHERE c.id = $1`, id).Scan(&out.ID, &out.Number, &out.Status, &out.BranchID, &out.CustomerID, &out.CustomerCode, &out.CustomerName, &day, &out.Customer); err != nil {
			return err
		}
		if !q.perms.CanSeeSaved(resInvoice, out.BranchID, nil) {
			return forbidden("You cannot read this delivery challan.")
		}
		out.ChallanDate = day.Format(tax.DateLayout)
		out.Customer = partysnap.Whole(out.Customer, q.perms.Can(partysnap.Resource, authz.View))
		rows, err := tx.Query(q.ctx, `
			SELECT l.line_no, l.item_id, COALESCE(it.code, ''), COALESCE(it.name, ''), COALESCE(it.unit, ''), l.godown_id, l.manufacturer_id, l.packing_size_id,
			       trim_scale(l.quantity)::text,
			       trim_scale(COALESCE(sum(il.quantity) FILTER (WHERE i.status = 'posted'), 0))::text,
			       trim_scale(COALESCE(sum(il.quantity) FILTER (WHERE i.status = 'draft'), 0))::text,
			       trim_scale(GREATEST(l.quantity - COALESCE(sum(il.quantity) FILTER (WHERE i.status = 'posted'), 0), 0))::text
			  FROM delivery_challan_lines l
			  LEFT JOIN items it ON it.id = l.item_id
			  LEFT JOIN sales_invoices i ON i.challan_id = l.challan_id AND i.deleted_at IS NULL
			  LEFT JOIN sales_invoice_lines il ON il.invoice_id = i.id AND il.challan_line_no = l.line_no
			 WHERE l.challan_id = $1
			 GROUP BY l.line_no, l.item_id, it.code, it.name, it.unit, l.godown_id, l.manufacturer_id, l.packing_size_id, l.quantity
			 ORDER BY l.line_no`, id)
		if err != nil {
			return err
		}
		out.Lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (billableLine, error) {
			var b billableLine
			err := row.Scan(&b.LineNo, &b.ItemID, &b.ItemCode, &b.ItemName, &b.Unit, &b.GodownID, &b.ManufacturerID, &b.PackID, &b.Quantity, &b.Billed, &b.InDrafts, &b.Remaining)
			return b, err
		})
		if err != nil {
			return err
		}
		open := false
		for _, l := range out.Lines {
			if l.Remaining != "0" {
				open = true
			}
		}
		out.CanBill = out.Status == "posted" && open && q.perms.CanAt(resInvoice, authz.Create, out.BranchID)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
