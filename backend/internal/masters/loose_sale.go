package masters

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
)

type looseSaleInput struct {
	AllowLooseSale *bool  `json:"allowLooseSale"`
	Reason         string `json:"reason"`
}

func (h *Handler) setProductLooseSale(w http.ResponseWriter, r *http.Request) {
	pid, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in looseSaleInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.AllowLooseSale == nil {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"allowLooseSale": "Choose whether loose sale is allowed."})
		return
	}
	if !*in.AllowLooseSale && in.Reason == "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"reason": "Say why loose sale is turned off."})
		return
	}
	q := begin(r)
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
			return forbidden("Allow Loose Sale applies in every company of the group, so it needs the right to edit products given at the group.")
		}
		if !*in.AllowLooseSale {
			var open bool
			if err := tx.QueryRow(q.ctx, `SELECT loose_stock_open($1, $2)`, q.group, pid).Scan(&open); err != nil {
				return err
			}
			if open {
				return &httpx.Problem{Status: http.StatusConflict, Code: "loose_stock", Message: "Allow Loose Sale can be turned off only when every company and branch has zero loose stock of this product."}
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE products SET allow_loose_sale = $2 WHERE id = $1`, pid, *in.AllowLooseSale); err != nil {
			return err
		}
		q.auditProduct(tx, "loose_sale", pid.String(), map[string]any{"code": p.Code, "allowed": *in.AllowLooseSale, "reason": in.Reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": pid, "allowLooseSale": *in.AllowLooseSale})
}
