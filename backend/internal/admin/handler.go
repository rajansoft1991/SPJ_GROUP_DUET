package admin

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

type Handler struct {
	pool   *pgxpool.Pool
	engine *authz.Engine
	auth   *auth.Service
}

func NewHandler(pool *pgxpool.Pool, engine *authz.Engine, authSvc *auth.Service) *Handler {
	return &Handler{pool: pool, engine: engine, auth: authSvc}
}

// Routes mounts /admin inside /c/{companyID}; CompanyScope has already checked access to the company.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/admin", func(r chi.Router) {
		r.With(need("admin.user", authz.View)).Get("/users", h.listUsers)
		r.With(need("admin.user", authz.View)).Get("/users/{userID}", h.getUser)
		r.With(need("admin.user", authz.Create)).Post("/users", h.inviteUser)
		r.With(need("admin.user", authz.Edit)).Post("/users/{userID}/send-link", h.sendLink)
		r.With(need("admin.user", authz.Edit)).Put("/users/{userID}/status", h.setStatus)
		r.With(need("admin.user", authz.Edit)).Put("/users/{userID}/overrides", h.saveOverrides)
		r.With(need("admin.user", authz.Edit)).Put("/users/{userID}/mfa", h.setMFARequired)
		r.With(need("admin.user", authz.Edit)).Post("/users/{userID}/mfa/reset", h.resetMFA)
		r.With(need("admin.user", authz.View)).Get("/grant-options", h.grantOptions)
		r.With(need("admin.user", authz.View)).Get("/catalogue", h.catalogue)
		r.With(need("admin.user", authz.Edit)).Post("/grants", h.createGrant)
		r.With(need("admin.user", authz.Edit)).Delete("/grants/{grantID}", h.revokeGrant)

		r.With(need("admin.role", authz.View)).Get("/roles", h.listRoles)
		r.With(need("admin.role", authz.View)).Get("/roles/{roleID}", h.getRole)
		r.With(need("admin.role", authz.Create)).Post("/roles", h.createRole)
		r.With(need("admin.role", authz.Edit)).Put("/roles/{roleID}", h.updateRole)
		r.With(need("admin.role", authz.Edit)).Put("/roles/{roleID}/permissions", h.saveRolePermissions)
		r.With(need("admin.role", authz.Edit)).Put("/roles/{roleID}/limits", h.saveRoleLimits)
		r.With(need("admin.role", authz.Edit)).Put("/roles/{roleID}/own", h.saveRoleOwn)
		r.With(need("admin.role", authz.Delete)).Delete("/roles/{roleID}", h.deleteRole)

		r.With(need("admin.branch", authz.View)).Get("/branches", h.listBranches)
		r.With(need("admin.branch", authz.Create)).Post("/branches", h.createBranch)
		r.With(need("admin.branch", authz.Create)).Get("/branches/code-available", h.branchCodeAvailable)
		r.With(need("admin.branch", authz.Edit)).Put("/branches/{branchID}", h.updateBranch)
		r.With(need("admin.company", authz.Edit)).Put("/branches/{branchID}/classification", h.classifyBranch)

		r.With(need("admin.company", authz.View)).Get("/company", h.getCompany)
		r.With(need("admin.company", authz.Edit)).Put("/company", h.updateCompany)
		r.With(need("admin.company", authz.Edit)).Put("/company/modules", h.saveModules)
		r.With(need("admin.company", authz.View)).Get("/plugins", h.listPlugins)
		r.With(need("admin.company", authz.Edit)).Post("/plugins/{code}/install", h.installPlugin)
		r.With(need("admin.company", authz.Edit)).Post("/plugins/{code}/remove", h.removePlugin)
		r.With(need("admin.company", authz.Edit)).Put("/company/costing", h.saveCosting)
		r.With(need("admin.company", authz.Edit)).Put("/company/billing", h.saveCompanyBilling)
		r.With(need("admin.branch", authz.Edit)).Put("/branches/{branchID}/billing", h.saveBranchBilling)
		r.With(need("admin.company", authz.Edit)).Put("/company/negative-stock", h.saveNegativeStock)
		r.With(need("admin.company", authz.Edit)).Put("/company/negative-stock-allowed", h.saveCompanyNegativeAllowed)
		r.With(need("admin.branch", authz.Edit)).Put("/branches/{branchID}/negative-stock-allowed", h.saveBranchNegativeAllowed)
		r.With(need("admin.company", authz.Edit)).Put("/company/voucher-category", h.saveCompanyCategory)
		r.With(need("admin.branch", authz.Edit)).Put("/branches/{branchID}/voucher-category", h.saveBranchCategory)
		r.With(need("admin.company", authz.Edit)).Put("/company/einvoice", h.saveEInvoice)
		r.With(need("admin.company", authz.Edit)).Put("/company/ewaybill", h.saveEWayBill)
		r.With(need("admin.company", authz.View)).Get("/channels", h.getChannels)
		r.With(need("admin.company", authz.Edit)).Put("/channels/email", h.saveEmailChannel)
		r.With(need("admin.company", authz.Edit)).Put("/channels/sms", h.saveSMSChannel)
		r.With(need("admin.company", authz.Edit)).Put("/channels/whatsapp", h.saveWhatsAppChannel)

		r.With(need("admin.audit", authz.View)).Get("/audit", h.listAudit)

		r.Group(func(r chi.Router) {
			r.Use(need("admin.company", authz.View))
			h.groupRoutes(r)
		})
	})
}

// need allows a request only with the permission company-wide: administration is never
// limited to one branch, because users, roles and settings belong to the whole company.
func need(resource string, a authz.Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := authz.ScopeFrom(r.Context())
			if s == nil || !s.Perms.Can(resource, a) {
				httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// req bundles what most handlers need: the company, its tree, and the acting admin.
type req struct {
	ctx     context.Context
	p       *auth.Principal
	scope   *authz.Scope
	company uuid.UUID
	nodes   *orgNodes
	actor   *actor
	r       *http.Request
}

func (h *Handler) load(w http.ResponseWriter, r *http.Request) (*req, bool) {
	ctx := r.Context()
	scope := authz.ScopeFrom(ctx)
	p := auth.FromContext(ctx)
	cid := scope.Perms.Company.ID
	nodes, err := loadNodes(ctx, h.pool, cid)
	if err != nil {
		httpx.Internal(w, r, err)
		return nil, false
	}
	a, err := loadActor(ctx, h.pool, p, nodes)
	if err != nil {
		httpx.Internal(w, r, err)
		return nil, false
	}
	return &req{ctx: ctx, p: p, scope: scope, company: cid, nodes: nodes, actor: a, r: r}, true
}

// audit records an admin action against this company.
func (q *req) audit(db audit.Execer, action, entity, entityID string, details map[string]any) {
	audit.Write(q.ctx, db, audit.Entry{
		UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: entity, EntityID: entityID,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
	})
}

func urlID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return uuid.Nil, false
	}
	return id, true
}

func forbidden(w http.ResponseWriter, msg string) {
	httpx.Fail(w, http.StatusForbidden, "forbidden", msg)
}

func invalid(w http.ResponseWriter, fields map[string]string) {
	httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
}

const dateLayout = "2006-01-02"
