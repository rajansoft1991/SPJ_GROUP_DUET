package masters

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
)

// DUET-FIX 14: Product Stop Billing. A person with the right to edit products at the group turns
// it on, with a reason, or off. It holds new bills and changes to unposted bills of the product in
// every company (billing_hold, migration 00087); approved bills, stock and the product's other
// fields are untouched, and it needs no new approval because it is a temporary hold.

type billingInput struct {
	StopBilling *bool  `json:"stopBilling"`
	Reason      string `json:"reason"`
}

func (h *Handler) setProductBilling(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in billingInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.StopBilling == nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"stopBilling": "Choose whether billing is stopped."})
		return
	}
	if *in.StopBilling && in.Reason == "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"reason": "Say why billing of this product is stopped."})
		return
	}
	q := begin(r)
	var out Product
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, pid, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Stop Billing holds the product in every company of the group, so it needs the right to edit products given at the group.")
		}
		if p.StopBilling != *in.StopBilling {
			var reason any
			if *in.StopBilling {
				reason = in.Reason
			}
			if _, err := tx.Exec(q.ctx, `UPDATE products SET stop_billing = $2, stop_billing_reason = $3 WHERE id = $1`, pid, *in.StopBilling, reason); err != nil {
				return err
			}
			action := "billing_resumed"
			if *in.StopBilling {
				action = "billing_stopped"
			}
			q.auditProduct(tx, action, pid.String(), map[string]any{"code": p.Code, "reason": in.Reason})
		}
		got, err := getProduct(q.ctx, tx, q.group, pid, false)
		if err != nil {
			return err
		}
		out = got
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type negativeStockInput struct {
	AllowNegativeStock *bool  `json:"allowNegativeStock"`
	Reason             string `json:"reason"`
}

func (h *Handler) setProductNegativeStock(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in negativeStockInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.AllowNegativeStock == nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"allowNegativeStock": "Choose whether negative stock is allowed."})
		return
	}
	if !*in.AllowNegativeStock && in.Reason == "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"reason": "Say why negative stock is turned off."})
		return
	}
	q := begin(r)
	var out Product
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, pid, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Allow Negative Stock applies in every company of the group, so it needs the right to edit products given at the group.")
		}
		if p.AllowNegativeStock != *in.AllowNegativeStock {
			if _, err := tx.Exec(q.ctx, `UPDATE products SET allow_negative_stock = $2 WHERE id = $1`, pid, *in.AllowNegativeStock); err != nil {
				return err
			}
			q.auditProduct(tx, "negative_stock", pid.String(), map[string]any{"code": p.Code, "allowed": *in.AllowNegativeStock, "reason": in.Reason})
		}
		got, err := getProduct(q.ctx, tx, q.group, pid, false)
		if err != nil {
			return err
		}
		out = got
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
