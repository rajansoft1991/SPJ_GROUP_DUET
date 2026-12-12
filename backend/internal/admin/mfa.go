package admin

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// Two-step sign-in for other users. Like turning sign-in on or off, it applies to every company,
// so only group administrators may change it.

// mfaTarget loads the user and applies the shared rules; on failure it has written the response.
func (h *Handler) mfaTarget(w http.ResponseWriter, r *http.Request) (*req, *userView, bool) {
	uid, ok := urlID(w, r, "userID")
	if !ok {
		return nil, nil, false
	}
	q, ok := h.load(w, r)
	if !ok {
		return nil, nil, false
	}
	u, ok := h.member(w, q, uid)
	if !ok {
		return nil, nil, false
	}
	switch {
	case u.Self:
		forbidden(w, "Change your own two-step sign-in from My account.")
		return nil, nil, false
	case u.SuperAdmin && !q.p.SuperAdmin:
		forbidden(w, "Only a super admin can change another super admin.")
		return nil, nil, false
	case !q.actor.can(q.nodes.group, "admin.user", authz.Edit):
		forbidden(w, "Only group administrators can change two-step sign-in, because it applies to every company.")
		return nil, nil, false
	}
	return q, u, true
}

func (h *Handler) setMFARequired(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Required *bool `json:"required"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Required == nil {
		invalid(w, map[string]string{"required": "Choose whether two-step sign-in is required."})
		return
	}
	q, u, ok := h.mfaTarget(w, r)
	if !ok {
		return
	}
	if u.MFARequired == *in.Required {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := h.auth.SetMFARequired(q.ctx, tx, u.ID, *in.Required); err != nil {
			return err
		}
		action := "access.mfa_required"
		if !*in.Required {
			action = "access.mfa_optional"
		}
		q.audit(tx, action, "user", u.ID.String(), map[string]any{"user": u.FullName, "email": u.Email, "enabled": u.MFAEnabled})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) resetMFA(w http.ResponseWriter, r *http.Request) {
	q, u, ok := h.mfaTarget(w, r)
	if !ok {
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := h.auth.ResetMFA(q.ctx, tx, u.ID, q.p.FullName); err != nil {
			return err
		}
		q.audit(tx, "access.mfa_reset", "user", u.ID.String(), map[string]any{"user": u.FullName, "email": u.Email})
		return nil
	})
	if errors.Is(err, auth.ErrMFAOff) {
		httpx.Fail(w, http.StatusConflict, "mfa_off", "This user has not set up two-step sign-in.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{
		"message": "Two-step sign-in was reset and " + u.FullName + " was signed out everywhere.",
	})
}
