package authz

import (
	"context"
	"errors"
	"github.com/go-chi/chi/v5/middleware"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

type scopeKey struct{}

type Scope struct {
	pool   *pgxpool.Pool
	Perms  *PermissionSet
	Branch *uuid.UUID // from X-Branch-ID, already checked
	// FiscalYear is the working year from X-Fiscal-Year, when the client sent one.
	FiscalYear string
	// Companies is set by GroupScope: the companies of that group the user may open.
	// Empty on a company request.
	Companies []uuid.UUID
	Group     uuid.UUID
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
		// Audit the resolved template only. Never capture URLs, query strings,
		// response bodies or user-supplied object names.
		rw := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		w = rw
		defer func() {
			status := rw.Status()
			route := chi.RouteContext(r.Context()).RoutePattern()
			denied := status == 403 || status == 429
			read := r.Method == http.MethodGet && status >= 200 && status < 300 && sensitiveRoute(route)
			if !denied && !read {
				return
			}
			principal := auth.FromContext(r.Context())
			if principal == nil {
				return
			}
			entry := audit.Entry{UserID: &principal.UserID, CompanyID: &cid, Action: "access.sensitive_read", Entity: "route", Details: map[string]any{"method": r.Method, "route": route, "status": status}}
			if denied {
				entry.Action = "access.request_denied"
				entry.Result = "refused"
			}
			if bid, err := uuid.Parse(r.Header.Get("X-Branch-ID")); err == nil {
				entry.Details["requestedBranch"] = bid.String()
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
			defer cancel()
			audit.Write(ctx, e.pool, entry)
		}()
		ps, err := e.Load(r.Context(), auth.FromContext(r.Context()), cid)
		if errors.Is(err, ErrNoAccess) {
			httpx.Fail(w, http.StatusForbidden, "no_access", "You do not have access to this company.")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		scope := &Scope{Perms: ps, pool: e.pool}
		ctx := r.Context()
		if h := r.Header.Get("X-Branch-ID"); h != "" {
			bid, err := uuid.Parse(h)
			if err != nil || !ps.Company.hasBranch(bid) {
				httpx.Fail(w, http.StatusForbidden, "no_branch_access", "You do not have access to this branch.")
				return
			}
			scope.Branch = &bid
		}
		if h := r.Header.Get("X-Fiscal-Year"); h != "" {
			if len(h) != 4 || h[0] < '0' || h[0] > '9' || h[1] < '0' || h[1] > '9' || h[2] < '0' || h[2] > '9' || h[3] < '0' || h[3] > '9' {
				httpx.Fail(w, http.StatusBadRequest, "bad_fiscal_year", "Choose a financial year.")
				return
			}
			scope.FiscalYear = h
			ctx = db.WithWorkingYear(ctx, h)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, scopeKey{}, scope)))
	})
}

// GroupScope resolves /g/{groupID}: the user must be able to open at least one company of that
// group. No company, branch or financial year is chosen. Master View is the union of the user's
// View rights in those companies; create and edit still need the right held at the group itself.
func (e *Engine) GroupScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gid, err := uuid.Parse(chi.URLParam(r, "groupID"))
		if err != nil {
			httpx.Fail(w, http.StatusNotFound, "not_found", "Group not found.")
			return
		}
		p := auth.FromContext(r.Context())
		companies, err := e.Companies(r.Context(), p)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		var ids []uuid.UUID
		for _, c := range companies {
			if c.GroupID == gid {
				ids = append(ids, c.ID)
			}
		}
		if len(ids) == 0 {
			httpx.Fail(w, http.StatusForbidden, "no_access", "You do not have access to this group.")
			return
		}
		ps, err := e.Load(r.Context(), p, ids[0])
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		merged := copyPerms(ps)
		for _, id := range ids[1:] {
			other, err := e.Load(r.Context(), p, id)
			if err != nil {
				httpx.Internal(w, r, err)
				return
			}
			for res, act := range other.Grants {
				if strings.HasPrefix(res, "master.") {
					merged.Grants[res] |= act
				}
			}
		}
		scope := &Scope{Perms: merged, pool: e.pool, Companies: ids, Group: gid}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), scopeKey{}, scope)))
	})
}

func copyPerms(ps *PermissionSet) *PermissionSet {
	out := *ps
	out.Grants = make(map[string]Action, len(ps.Grants))
	for k, v := range ps.Grants {
		out.Grants[k] = v
	}
	return &out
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
			if a == Download || a == Print {
				ProtectDownload(next).ServeHTTP(w, r)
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
	body := ScopeFrom(r.Context()).Perms.View()
	menus, err := h.engine.BusinessMenus(r.Context(), ScopeFrom(r.Context()).Perms.Company.ID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	body["businessMenus"] = menus
	httpx.JSON(w, http.StatusOK, body)
}

// ProtectDownload is shared by Download, Print (including PDF), and backup routes.
func ProtectDownload(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, s := auth.FromContext(r.Context()), ScopeFrom(r.Context())
		if s == nil || s.pool == nil || p == nil {
			httpx.Fail(w, 403, "forbidden", "Access is required.")
			return
		}
		until, err := audit.ExportsPausedUntil(r.Context(), s.pool, p.UserID)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if !until.IsZero() {
			httpx.Fail(w, 429, "exports_paused", audit.PausedMessage(until))
			return
		}
		next.ServeHTTP(&releaseWriter{ResponseWriter: w, r: r, pool: s.pool}, r)
	})
}

// A session may end while a report is being built. Recheck before the first
// successful byte, including implicit WriteHeader. Never buffer a backup.
type releaseWriter struct {
	http.ResponseWriter
	r                *http.Request
	pool             *pgxpool.Pool
	started, blocked bool
}

func (w *releaseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *releaseWriter) WriteHeader(code int) {
	if w.started {
		return
	}
	w.started = true
	if code >= 200 && code < 300 {
		ctx := w.r.Context()
		if err := db.WithTx(ctx, w.pool, func(pgx.Tx) error { return nil }); err != nil {
			w.blocked = true
			for _, k := range []string{"Content-Type", "Content-Disposition", "Content-Length", "Content-Range", "Content-Encoding", "Last-Modified"} {
				w.Header().Del(k)
			}
			httpx.Fail(w.ResponseWriter, 409, "access_changed", "Download cancelled. Check your access and try again.")
			return
		}
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *releaseWriter) Write(b []byte) (int, error) {
	if !w.started {
		w.WriteHeader(200)
	}
	if w.blocked {
		return 0, errors.New("download refused")
	}
	return w.ResponseWriter.Write(b)
}

func sensitiveRoute(route string) bool {
	for _, part := range []string{"/admin/", "/hr/", "/payroll/", "/finance/", "/reports/", "/sales/", "/purchase/", "/inventory/", "/pos/", "/manufacturing/", "/dashboard"} {
		if strings.Contains(route, part) {
			return true
		}
	}
	return false
}
