package masters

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

func (h *Handler) partyAttachmentRoutes(r chi.Router) {
	r.With(authz.Require(ResParty, authz.Edit)).Post("/{partyID}/attachments", h.uploadPartyAttachment)
	r.Get("/{partyID}/attachments", h.listPartyAttachments)
	r.With(authz.ProtectDownload).Get("/{partyID}/attachments/{attachmentID}", h.downloadPartyAttachment)
}

func (h *Handler) uploadPartyAttachment(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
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
	err = h.tx(q, func(tx pgx.Tx) error {
		var group uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT group_id FROM parties WHERE id = $1`, id).Scan(&group); err != nil {
			return err
		}
		if group != q.group {
			return pgx.ErrNoRows
		}
		return tx.QueryRow(q.ctx, `INSERT INTO identity_attachments
			(group_id, owner_kind, owner_id, file_name, content_type, byte_size, content, expires_at, created_by)
			VALUES ($1, 'party', $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			group, id, name, kind, len(body), body, attach.Expires(time.Now()), q.p.UserID).Scan(&saved)
	})
	if err == pgx.ErrNoRows {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": saved, "contentType": kind, "byteSize": len(body)})
}

func (h *Handler) listPartyAttachments(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, err := uuid.Parse(chi.URLParam(r, "partyID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This party was not found.")
		return
	}
	type row struct {
		ID          uuid.UUID `json:"id"`
		FileName    string    `json:"fileName"`
		ContentType string    `json:"contentType"`
		ByteSize    int       `json:"byteSize"`
		ExpiresAt   time.Time `json:"expiresAt"`
	}
	var list []row
	err = h.tx(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT id, file_name, content_type, byte_size, expires_at
			FROM identity_attachments WHERE owner_kind = 'party' AND owner_id = $1 ORDER BY created_at DESC`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item row
			if err := rows.Scan(&item.ID, &item.FileName, &item.ContentType, &item.ByteSize, &item.ExpiresAt); err != nil {
				return err
			}
			list = append(list, item)
		}
		return rows.Err()
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if list == nil {
		list = []row{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"attachments": list})
}

func (h *Handler) downloadPartyAttachment(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	party, err1 := uuid.Parse(chi.URLParam(r, "partyID"))
	file, err2 := uuid.Parse(chi.URLParam(r, "attachmentID"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This file was not found.")
		return
	}
	var name, kind string
	var body []byte
	var expires time.Time
	err := h.tx(q, func(tx pgx.Tx) error {
		return tx.QueryRow(q.ctx, `SELECT file_name, content_type, content, expires_at
			FROM identity_attachments WHERE id = $1 AND owner_kind = 'party' AND owner_id = $2`, file, party).
			Scan(&name, &kind, &body, &expires)
	})
	if err == pgx.ErrNoRows {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This file was not found.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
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
