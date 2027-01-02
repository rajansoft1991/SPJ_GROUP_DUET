package pump

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ---------- Credit customer discounts ----------

// A credit customer may get a discount a litre off the pump rate on a product (a fleet owner's
// agreed rate). Its credit slips bill at the pump rate less that discount.

type discountRow struct {
	ItemID   uuid.UUID `json:"itemId"`
	Item     string    `json:"item"`
	Discount string    `json:"discount"` // rupees a litre, tax included
}

func (h *Handler) customerDiscounts(w http.ResponseWriter, r *http.Request) {
	cust, err := uuid.Parse(r.URL.Query().Get("customer"))
	if err != nil {
		reply(w, r, fieldErrors{"customer": "Choose a customer."})
		return
	}
	q := begin(r)
	out := []discountRow{}
	err = h.tx(q, ResSetup, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT d.item_id, i.name, d.discount::text FROM pump_customer_discounts d JOIN items i ON i.id = d.item_id
			WHERE d.customer_id = $1 ORDER BY i.name`, cust)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (discountRow, error) {
			var x discountRow
			return x, r.Scan(&x.ItemID, &x.Item, &x.Discount)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// setCustomerDiscount sets a customer's discount a litre on a product; zero removes it.
func (h *Handler) setCustomerDiscount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CustomerID string  `json:"customerId"`
		ItemID     string  `json:"itemId"`
		Discount   tax.Dec `json:"discount"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	cust, err := uuid.Parse(in.CustomerID)
	if err != nil {
		f["customerId"] = "Choose a customer."
	}
	item, err := uuid.Parse(in.ItemID)
	if err != nil {
		f["itemId"] = "Choose a product."
	}
	d := money(in.Discount, f, "discount")
	if _, bad := f["discount"]; !bad && (d < 0 || d > 2000) {
		f["discount"] = "Give a discount from ₹0 to ₹20 a litre."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2)
			AND EXISTS (SELECT 1 FROM pump_tanks WHERE item_id = $3 AND company_id = $2)`, cust, q.company, item).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fieldErrors{"itemId": "Choose a customer of this company and a fuel its tanks hold."}
		}
		if d == 0 {
			_, err := tx.Exec(q.ctx, `DELETE FROM pump_customer_discounts WHERE customer_id = $1 AND item_id = $2`, cust, item)
			if err == nil {
				q.audit(tx, "customer_discount_removed", "customer", cust.String(), map[string]any{"item": item})
			}
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_customer_discounts (company_id, customer_id, item_id, discount, updated_by) VALUES ($1, $2, $3, $4::numeric / 100, $5)
			ON CONFLICT (customer_id, item_id) DO UPDATE SET discount = EXCLUDED.discount, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			q.company, cust, item, d, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "customer_discount_set", "customer", cust.String(), map[string]any{"item": item, "discount": tax.Money(d)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
