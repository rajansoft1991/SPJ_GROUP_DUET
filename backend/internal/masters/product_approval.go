package masters

// PM-06: a separate master approver approves each group product (Rajan, 2026-12-21: "Party/Item/
// Ledger approval by a separate master approver, not group admin"). Approving or rejecting needs
// master.product APPROVE given at the group, and never for a product the same person submitted.

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

func (h *Handler) productApprovalRoutes(r chi.Router) {
	r.Post("/{productID}/approve", h.approveProduct)
	r.Post("/{productID}/reject", h.rejectProduct)
	r.Post("/{productID}/submit", h.submitProduct)
}

// canApprove: master.product APPROVE in this company and given at the group (a super admin holds it).
func (q *req) canApprove(tx pgx.Tx) (bool, error) { return q.canApproveOn(tx, ResProduct) }

// canApproveOn: APPROVE on a group master screen, in this company and given at the group.
func (q *req) canApproveOn(tx pgx.Tx, res string) (bool, error) {
	if !q.perms.Can(res, authz.Approve) {
		return false, nil
	}
	if q.perms.SuperAdmin {
		return true, nil
	}
	held, err := atGroup(q.ctx, tx, q.p.UserID, q.group, res)
	return held&authz.Approve != 0, err
}

// mark fills what depends on who is asking.
func (q *req) mark(p *Product) {
	p.SubmittedByYou = p.submitter != nil && *p.submitter == q.p.UserID
}

type productDecision struct {
	Reason  string `json:"reason"`
	Version *int   `json:"version"`
}

// decide approves or rejects a pending product.
func (h *Handler) decide(w http.ResponseWriter, r *http.Request, approve bool) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in productDecision
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the product again and repeat the change.")
		return
	}
	reason := strings.Join(strings.Fields(in.Reason), " ")
	if !approve {
		if n := utf8.RuneCountInString(reason); n < 3 || n > 200 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
				map[string]string{"reason": "Say why, in 3 to 200 characters, so the person who submitted it can fix it."})
			return
		}
	}
	q := begin(r)
	var now Product
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, id, true)
		if err != nil {
			return err
		}
		ok, err := q.canApprove(tx)
		if err != nil {
			return err
		}
		if !ok {
			return forbidden("Approving a product needs the master approver's right, given at the group.")
		}
		if p.Version != *in.Version {
			return productConflict{now: p}
		}
		if p.Approval != "pending" {
			return fieldErrors{"approval": fmt.Sprintf("%s is %s, not waiting for approval.", p.Code, p.Approval)}
		}
		if p.submitter != nil && *p.submitter == q.p.UserID {
			return forbidden(fmt.Sprintf("You submitted %s, so another master approver decides on it.", p.Code))
		}
		if approve {
			_, err = tx.Exec(q.ctx, `UPDATE products SET approval_status = 'approved', approved_by = $2, approved_at = now(),
				rejection_reason = NULL, version = version + 1 WHERE id = $1`, id, q.p.UserID)
		} else {
			_, err = tx.Exec(q.ctx, `UPDATE products SET approval_status = 'rejected', approved_by = NULL, approved_at = NULL,
				rejection_reason = $2, version = version + 1 WHERE id = $1`, id, reason)
		}
		if err != nil {
			return err
		}
		details := map[string]any{"code": p.Code}
		action := "approved"
		if !approve {
			action, details["reason"] = "rejected", reason
		}
		q.auditProduct(tx, action, id.String(), details)
		now, err = getProduct(q.ctx, tx, q.group, id, false)
		return err
	})
	if replyDecision(w, r, err) {
		return
	}
	q.mark(&now)
	httpx.JSON(w, http.StatusOK, now)
}

func replyDecision(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if pc, ok := err.(productConflict); ok {
		httpx.FailDetails(w, http.StatusConflict, "changed_meanwhile",
			"Someone else changed this product after you opened it. Check how it is now, then decide again.", pc.now)
		return true
	}
	replyProduct(w, r, err)
	return true
}

func (h *Handler) approveProduct(w http.ResponseWriter, r *http.Request) { h.decide(w, r, true) }
func (h *Handler) rejectProduct(w http.ResponseWriter, r *http.Request)  { h.decide(w, r, false) }

// submitProduct sends a rejected product for approval again, as it is.
func (h *Handler) submitProduct(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "productID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This product was not found.")
		return
	}
	var in productDecision
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version == nil || *in.Version < 1 {
		httpx.Fail(w, http.StatusBadRequest, "version_required", "Open the product again and repeat the change.")
		return
	}
	q := begin(r)
	var now Product
	err = h.tx(q, func(tx pgx.Tx) error {
		p, err := getProduct(q.ctx, tx, q.group, id, true)
		if err != nil {
			return err
		}
		can, err := q.rightsOn(tx, ResProduct)
		if err != nil {
			return err
		}
		if !can.Edit {
			return forbidden("Sending a product for approval needs the right to edit products given at the group.")
		}
		if p.Version != *in.Version {
			return productConflict{now: p}
		}
		if p.Approval != "rejected" {
			return fieldErrors{"approval": fmt.Sprintf("%s is %s; only a rejected product is sent again.", p.Code, p.Approval)}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE products SET approval_status = 'pending', submitted_by = $2, submitted_at = now(),
			rejection_reason = NULL, version = version + 1 WHERE id = $1`, id, q.p.UserID); err != nil {
			return err
		}
		q.auditProduct(tx, "submitted", id.String(), map[string]any{"code": p.Code})
		now, err = getProduct(q.ctx, tx, q.group, id, false)
		return err
	})
	if replyDecision(w, r, err) {
		return
	}
	q.mark(&now)
	httpx.JSON(w, http.StatusOK, now)
}
