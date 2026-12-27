package hr

import (
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/attach"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

func (h *Handler) uploadEmployeeAttachment(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, err := uuid.Parse(chi.URLParam(r, "employeeID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This employee was not found.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, attach.MaxBytes+1))
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	name := attach.SafeName(r.URL.Query().Get("filename"))
	kind, msg := attach.Kind(name, body)
	if msg != "" {
		httpx.Fail(w, http.StatusUnprocessableEntity, "validation", msg)
		return
	}
	var saved uuid.UUID
	err = h.tx(q, resEmployee, authz.Edit, func(tx pgx.Tx) error {
		var group uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT c.group_id FROM employees e JOIN companies c ON c.id = e.company_id
			WHERE e.id = $1 AND e.company_id = $2`, id, q.company).Scan(&group); err != nil {
			return err
		}
		return tx.QueryRow(q.ctx, `INSERT INTO identity_attachments
			(group_id, company_id, owner_kind, owner_id, file_name, content_type, byte_size, content, expires_at, created_by)
			VALUES ($1, $2, 'employee', $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
			group, q.company, id, name, kind, len(body), body, attach.Expires(time.Now()), q.p.UserID).Scan(&saved)
	})
	if err == pgx.ErrNoRows {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This employee was not found.")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": saved, "contentType": kind, "byteSize": len(body)})
}

func (h *Handler) downloadEmployeeAttachment(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	emp, err1 := uuid.Parse(chi.URLParam(r, "employeeID"))
	file, err2 := uuid.Parse(chi.URLParam(r, "attachmentID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This file was not found.")
		return
	}
	var name, kind string
	var body []byte
	var expires time.Time
	err := h.tx(q, resEmployee, authz.View, func(tx pgx.Tx) error {
		return tx.QueryRow(q.ctx, `SELECT file_name, content_type, content, expires_at
			FROM identity_attachments
			WHERE id = $1 AND owner_kind = 'employee' AND owner_id = $2 AND company_id = $3`, file, emp, q.company).
			Scan(&name, &kind, &body, &expires)
	})
	if err == pgx.ErrNoRows {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This file was not found.")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	if time.Now().After(expires) {
		httpx.Fail(w, http.StatusGone, "expired", "This file link has expired. Upload the file again.")
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
