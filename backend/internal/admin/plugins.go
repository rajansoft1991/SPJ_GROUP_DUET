package admin

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/plugin"
)

func (h *Handler) listPlugins(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	rows, err := plugin.List(q.ctx, h.pool)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"plugins":          rows,
		"canManageModules": q.actor.can(q.nodes.group, "admin.company", authz.Edit),
		"canInstall":       q.p.SuperAdmin,
	})
}

func (h *Handler) installPlugin(w http.ResponseWriter, r *http.Request) {
	h.changePlugin(w, r, true)
}

func (h *Handler) removePlugin(w http.ResponseWriter, r *http.Request) {
	h.changePlugin(w, r, false)
}

func (h *Handler) changePlugin(w http.ResponseWriter, r *http.Request, install bool) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	if !q.p.SuperAdmin {
		forbidden(w, "Only a project-wide administrator can install or remove a business module.")
		return
	}
	code := chi.URLParam(r, "code")
	var err error
	if install {
		err = plugin.Install(q.ctx, h.pool, code, q.p.UserID)
	} else {
		err = plugin.Remove(q.ctx, h.pool, code, q.p.UserID)
	}
	if err != nil {
		switch err.Error() {
		case "unknown":
			invalid(w, map[string]string{"code": "This build has no business module with that code."})
		case "common":
			invalid(w, map[string]string{"code": "A common module stays in the project. Switch it off for this company instead."})
		case "removed":
			invalid(w, map[string]string{"code": "That business module is already removed."})
		case "on":
			invalid(w, map[string]string{"code": "Switch this business module off in every company, then remove it."})
		case "backup":
			invalid(w, map[string]string{"code": "This module keeps its own records: remove it on its Business Modules page, which checks the backup taken first."})
		case "newer":
			invalid(w, map[string]string{"code": "The database holds a newer schema of this module than this build carries; deploy that version or later."})
		default:
			httpx.Internal(w, r, err)
		}
		return
	}
	action := "plugin.removed"
	if install {
		action = "plugin.installed"
	}
	q.audit(h.pool, action, "plugin", code, map[string]any{"code": code})
	h.engine.BumpEpoch()
	w.WriteHeader(http.StatusNoContent)
}
