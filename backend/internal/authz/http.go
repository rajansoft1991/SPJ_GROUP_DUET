package authz

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"spjerp/internal/auth"
	"spjerp/internal/httpx"
)

type scopeKey struct{}

type Scope struct {
	Perms  *PermissionSet
	Branch *uuid.UUID // from X-Branch-ID, already checked
}

func ScopeFrom(ctx context.Context) *Scope {
	s, _ := ctx.Value(scopeKey{}).(*Scope)
	return s
}

// CompanyScope resolves /c/{companyID}: the user must hold a grant on one of the company's
// paths, and an X-Branch-ID header must name a branch they may work in.
func (e *Engine) CompanyScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cid, err := uuid.Parse(chi.URLParam(r, "companyID"))
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", "Company not found.")
			return
		}
		ps, err := e.Load(r.Context(), auth.FromContext(r.Context()), cid)
		if errors.Is(err, ErrNoAccess) {
			httpx.Fail(w, http.StatusForbidden, "no_access", "You do not have access to this company.")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		scope := &Scope{Perms: ps}
		if h := r.Header.Get("X-Branch-ID"); h != "" {
			bid, err := uuid.Parse(h)
			if err != nil || !ps.Company.hasBranch(bid) {
				httpx.Fail(w, http.StatusForbidden, "no_branch_access", "You do not have access to this branch.")
				return
			}
			scope.Branch = &bid
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), scopeKey{}, scope)))
	})
}

// Require allows the request when the action is granted company-wide or at the working branch.
func Require(resource string, a Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := ScopeFrom(r.Context())
			ok := s != nil && s.Perms.Can(resource, a)
			if !ok && s != nil {
				if s.Branch != nil {
					ok = s.Perms.CanAt(resource, a, *s.Branch)
				} else {
					_, ids := s.Perms.Branches(resource, a)
					ok = len(ids) > 0
				}
			}
			if !ok {
				httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type Handler struct {
	engine *Engine
	auth   *auth.Service
}

func NewHandler(engine *Engine, authSvc *auth.Service) *Handler {
	return &Handler{engine: engine, auth: authSvc}
}

// Me returns the profile and the companies (with branches) the user can open.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	p := auth.FromContext(r.Context())
	profile, err := h.auth.Profile(r.Context(), p.UserID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	companies := []Company{}
	if !p.MustChangePassword && !p.MFASetupRequired {
		if companies, err = h.engine.Companies(r.Context(), p); err != nil {
			httpx.Internal(w, r, err)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"user": profile, "companies": companies})
}

// Permissions returns enabled modules, the permission map and allowed branches for one company.
func (h *Handler) Permissions(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, ScopeFrom(r.Context()).Perms.View())
}
