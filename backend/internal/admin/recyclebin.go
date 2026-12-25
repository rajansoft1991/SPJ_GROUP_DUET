package admin

import (
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// The group's part of the Recycle Bin: deleted branch locations and deleted business categories,
// sub-categories and types. Only group administrators see it and can put things back.

type groupBinItem struct {
	Level         string     `json:"level"`
	ID            uuid.UUID  `json:"id"`
	Code          string     `json:"code"`
	Name          string     `json:"name"`
	Parent        *string    `json:"parent"`
	ParentDeleted bool       `json:"parentDeleted"`
	When          *time.Time `json:"when"`
	By            *string    `json:"by"`
}

// groupBinTable describes each level: its table, and the query for its parent's name and whether
// the parent is deleted.
var groupBinTable = map[string]struct{ table, label, list string }{
	"location": {"locations", "branch location", `
		SELECT 'location', t.id, t.code, t.name, NULL::text, false, t.deleted_at, (SELECT full_name FROM users WHERE id = t.deleted_by)
		  FROM locations t WHERE t.group_id = $1 AND t.deleted_at IS NOT NULL`},
	"category": {"business_categories", "business category", `
		SELECT 'category', t.id, t.code, t.name, NULL::text, false, t.deleted_at, (SELECT full_name FROM users WHERE id = t.deleted_by)
		  FROM business_categories t WHERE t.group_id = $1 AND t.deleted_at IS NOT NULL`},
	"subCategory": {"business_sub_categories", "business sub-category", `
		SELECT 'subCategory', t.id, t.code, t.name, c.name, c.deleted_at IS NOT NULL, t.deleted_at, (SELECT full_name FROM users WHERE id = t.deleted_by)
		  FROM business_sub_categories t JOIN business_categories c ON c.id = t.category_id
		 WHERE c.group_id = $1 AND t.deleted_at IS NOT NULL`},
	"type": {"business_types", "type of business", `
		SELECT 'type', t.id, t.code, t.name, c.name || ' / ' || s.name, s.deleted_at IS NOT NULL OR c.deleted_at IS NOT NULL,
		       t.deleted_at, (SELECT full_name FROM users WHERE id = t.deleted_by)
		  FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id
		  JOIN business_categories c ON c.id = s.category_id
		 WHERE c.group_id = $1 AND t.deleted_at IS NOT NULL`},
}

var groupBinOrder = []string{"location", "category", "subCategory", "type"}

func (h *Handler) groupBin(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.View)
	if !ok {
		return
	}
	out := []groupBinItem{}
	err := h.inGroup(q, func(tx pgx.Tx) error {
		for _, level := range groupBinOrder {
			rows, err := tx.Query(q.ctx, groupBinTable[level].list+` ORDER BY t.deleted_at DESC LIMIT 500`, q.nodes.group.ID)
			if err != nil {
				return err
			}
			for rows.Next() {
				var it groupBinItem
				if err := rows.Scan(&it.Level, &it.ID, &it.Code, &it.Name, &it.Parent, &it.ParentDeleted, &it.When, &it.By); err != nil {
					rows.Close()
					return err
				}
				out = append(out, it)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) groupBinRestore(w http.ResponseWriter, r *http.Request) {
	q, ok := h.groupLoad(w, r, authz.Edit)
	if !ok {
		return
	}
	level := chi.URLParam(r, "level")
	t, known := groupBinTable[level]
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if !known || err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	var it groupBinItem
	if err := h.inGroup(q, func(tx pgx.Tx) error {
		return tx.QueryRow(q.ctx, t.list+` AND t.id = $2`, q.nodes.group.ID, id).
			Scan(&it.Level, &it.ID, &it.Code, &it.Name, &it.Parent, &it.ParentDeleted, &it.When, &it.By)
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "not_found", "It is no longer in the Recycle Bin.")
			return
		}
		httpx.Internal(w, r, err)
		return
	}
	if it.ParentDeleted {
		httpx.Fail(w, http.StatusConflict, "cannot_restore", "What it sits under is in the Recycle Bin too. Put that back first.")
		return
	}
	err = h.inGroup(q, func(tx pgx.Tx) error {
		// The parent check above ran outside the transaction; lock the parent chain and check it
		// again, as a create does, so a delete of the parent at the same time cannot leave this
		// row restored under a deleted parent (F16).
		if level == "subCategory" || level == "type" {
			var parent uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT `+nodeTable[level].parent+` FROM `+t.table+` WHERE id = $1`, id).Scan(&parent); err != nil {
				return err
			}
			if ok, err := lockParentChain(q, tx, level, parent); err != nil {
				return err
			} else if !ok {
				return errParentGone
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE `+t.table+` SET deleted_at = NULL, deleted_by = NULL WHERE id = $1`, id); err != nil {
			return err
		}
		q.audit(tx, "group."+level+"_restored", level, id.String(), map[string]any{"code": it.Code, "name": it.Name})
		return nil
	})
	if errors.Is(err, errParentGone) {
		httpx.Fail(w, http.StatusConflict, "cannot_restore", "What it sits under is in the Recycle Bin too. Put that back first.")
		return
	}
	if err != nil {
		if isUnique(err) {
			httpx.Fail(w, http.StatusConflict, "cannot_restore", "Another "+t.label+" now uses the same code. Change that code first.")
			return
		}
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}
