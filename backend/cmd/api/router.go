package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/admin"
	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/backup"
	"spjerp/internal/config"
	"spjerp/internal/db"
	"spjerp/internal/einvoice"
	"spjerp/internal/finance"
	"spjerp/internal/hr"
	"spjerp/internal/httpx"
	"spjerp/internal/intercompany"
	"spjerp/internal/inventory"
	"spjerp/internal/mail"
	"spjerp/internal/manufacturing"
	"spjerp/internal/masters"
	"spjerp/internal/moduleadmin"
	"spjerp/internal/navigation"
	"spjerp/internal/notes"
	"spjerp/internal/opscope"
	"spjerp/internal/orders"
	"spjerp/internal/places"
	"spjerp/internal/plugin"
	"spjerp/internal/pos"
	"spjerp/internal/purchase"
	"spjerp/internal/readiness"
	"spjerp/internal/receipts"
	"spjerp/internal/recyclebin"
	"spjerp/internal/release"
	"spjerp/internal/reports"
	"spjerp/internal/sales"
	"spjerp/internal/xlsx"
)

// server is the API's router and the readiness monitor that run starts. newServer registers every
// route; the F13 route inventory and contract tests build the same router.
type server struct {
	router    *chi.Mux
	ready     *readiness.Monitor
	incidents *audit.Notifier
}

// newServer builds the handlers and the versioned router. It opens nothing and starts nothing.
func newServer(cfg config.Config, pool *pgxpool.Pool, lockWait time.Duration, runtimeRole string) (*server, error) {
	authSvc := auth.NewService(pool, cfg, auth.NewMailer(cfg))
	// Every transaction in a signed-in request rechecks the user's rights first (B05 F26).
	db.SetTxGuard(pool, auth.RecheckInTx, auth.CheckDeadline)
	authH := auth.NewHandler(authSvc, cfg)
	engine := authz.NewEngine(pool)
	authzH := authz.NewHandler(engine, authSvc)
	navH := navigation.New(pool, engine)
	placesH := places.New(pool) // Duet D2.5: godowns, bins, cost centres
	adminH := admin.NewHandler(pool, engine, authSvc)
	salesH := sales.NewHandler(pool, mail.New(cfg))
	purchaseH := purchase.NewHandler(pool)
	inventoryH := inventory.NewHandler(pool)
	intercompanyH := intercompany.NewHandler(pool)
	hrH := hr.NewHandler(pool)
	manufacturingH := manufacturing.NewHandler(pool)
	posH := pos.NewHandler(pool)
	financeH := finance.NewHandler(pool)
	reportsH := reports.NewHandler(pool)
	reportsH.UseEngine(engine)
	ordersH := orders.NewHandler(pool)
	notesH := notes.NewHandler(pool)
	receiptsH := receipts.NewHandler(pool)
	recycleH := recyclebin.NewHandler(pool)
	mastersH := masters.NewHandler(pool)
	opscope.SetEnforce(cfg.OperationalScope)
	authz.OperationalScope = func() string {
		if opscope.Enforced() {
			return "enforce"
		}
		return "off"
	}
	if cfg.OperationalScope {
		slog.Info("operational scope rule enforced for invoices, bills and orders")
	}
	authz.SetAccessScope(cfg.AccessScope)
	if cfg.AccessScope {
		slog.Info("access scope rule enforced: category, sub-category and type grants alone give no rights")
	}
	einvoiceH := einvoice.NewHandler(pool)
	// Backups and restores use the maintenance connection, never the runtime login (F10).
	backupStore, err := backup.NewStore(cfg.BackupDir, cfg.PGBin, cfg.MaintenanceDatabaseURL)
	if err != nil {
		return nil, err
	}
	backupH := backup.NewHandler(pool, backupStore, func(ctx context.Context) error {
		// A backup made by an older version of the app gets the same release steps as an upgrade,
		// under the release lock. The restore already kept a safety copy of what it replaced.
		if _, err := release.Run(ctx, release.Options{DatabaseURL: cfg.MaintenanceDatabaseURL, BackupDir: cfg.BackupDir, PGBin: cfg.PGBin,
			NoBackup: true, LockWait: lockWait, Note: "after an in-app restore", RuntimeRole: runtimeRole, SeparateRoles: cfg.SeparateRoles(), WhileServing: true}); err != nil {
			return err
		}
		engine.BumpEpoch()
		return nil
	})

	r := chi.NewRouter()
	r.Use(middleware.RealIP, httpx.Logger, middleware.Recoverer,
		httpx.SecurityHeaders, httpx.RequireXHR)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
	})

	// Liveness and readiness are separate (F11, docs/HEALTH.md): /health/live never touches the
	// database, /health/ready and the original /health check the database, the schema and any
	// restore, and business requests wait outside while the API is not ready.
	// An unfinished restore (a restore_pending row) keeps business requests out until a release
	// has finished on the database, however the restore was made; when it has, every permission
	// cached before the restore is dropped before the first request goes in (R2-3).
	backupH.SetVerify(func(ctx context.Context) error { return release.Check(ctx, pool) })
	backupH.OnReopen(engine.BumpEpoch)
	ready := readiness.New(readiness.Probes{
		Ping: pool.Ping,
		Schema: func(ctx context.Context) error {
			err := release.Check(ctx, pool)
			// Only a restore record actually read holds requests back until a release; a read
			// that failed (the database lost mid-check) is the outage itself, reported as such.
			if errors.Is(err, release.ErrRestorePending) && !errors.Is(err, release.ErrRestoreUnread) {
				backupH.MarkIncomplete()
			}
			return err
		},
		Restoring:  backupH.Restoring,
		Incomplete: backupH.RestoreIncomplete,
	}, 3*time.Second)
	// A restore makes the API unready before it starts, so no earlier green answer is reused.
	// When it ends, however it ended, readiness checks again at once.
	backupH.OnRestore(func(running bool) {
		if running {
			ready.Invalidate(readiness.Restoring)
		} else {
			ready.Check(context.Background())
		}
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health/live", readiness.Live)
		r.Get("/health/ready", ready.Ready)
		r.Get("/health", ready.Health)
		r.Group(func(r chi.Router) {
			r.Use(backupH.Guard, ready.Gate)

			r.Route("/auth", func(r chi.Router) {
				r.Post("/login", authH.Login)
				r.Post("/refresh", authH.Refresh)
				r.Post("/logout", authH.Logout)
				r.Post("/forgot-password", authH.ForgotPassword)
				r.Post("/reset-password/verify", authH.VerifyReset)
				r.Post("/reset-password", authH.ResetPassword)
				r.Post("/mfa/verify", authH.VerifyMFA)
				r.With(authSvc.Authenticate).Post("/change-password", authH.ChangePassword)
			})

			r.Group(func(r chi.Router) {
				r.Use(authSvc.Authenticate)
				r.Get("/me", authzH.Me)
				r.Get("/me/navigation", navH.Get) // views 08 and 09 (Duet D2)
				r.Put("/me/preferences", authH.SavePreferences)

				r.Group(func(r chi.Router) {
					r.Use(auth.RequirePasswordCurrent)
					r.Get("/me/mfa", authH.MFAStatus)
					r.Post("/me/mfa/setup", authH.MFASetup)
					r.Post("/me/mfa/enable", authH.MFAEnable)
					r.Post("/me/mfa/disable", authH.MFADisable)
					r.Post("/me/mfa/recovery-codes", authH.MFARecoveryCodes)

					r.Group(func(r chi.Router) {
						r.Use(auth.RequireMFAReady)
						r.Get("/me/sessions", authH.Sessions)
						r.Delete("/me/sessions/{sessionID}", authH.RevokeSession)

						r.Route("/c/{companyID}", func(r chi.Router) {
							r.Use(engine.CompanyScope)
							// Every CSV export can also answer as XLSX (?format=xlsx), with the same check and audit.
							r.Use(xlsx.Middleware)
							r.Get("/me/permissions", authzH.Permissions)
							adminH.Routes(r)
							salesH.Routes(r)
							purchaseH.Routes(r)
							inventoryH.Routes(r)
							intercompanyH.Routes(r)
							hrH.Routes(r)
							manufacturingH.Routes(r)
							posH.Routes(r)
							financeH.Routes(r)
							reportsH.Routes(r)
							ordersH.Routes(r)
							notesH.Routes(r)
							receiptsH.Routes(r)
							einvoiceH.Routes(r)
							einvoiceH.EWBRoutes(r)
							backupH.Routes(r)
							recycleH.Routes(r)
							mastersH.Routes(r)
							mastersH.PickRoutes(r) // Duet D2.4: picker options for any voucher user
							placesH.Routes(r)
							plugin.MountAll(pool, r) // Duet D3: the plug-in business modules this build carries
							moduleadmin.New(pool, backupStore).Routes(r)
						})
						r.Route("/g/{groupID}", func(r chi.Router) {
							r.Use(engine.GroupScope)
							r.Use(xlsx.Middleware)
							mastersH.GroupRoutes(r)
							reportsH.GroupRoutes(r)
						})
					})
				})
			})
		}) // backup guard and readiness gate
	})
	return &server{router: r, ready: ready, incidents: &audit.Notifier{Pool: pool, Mail: auth.NewMailer(cfg), Admins: authSvc.SuperAdminEmails}}, nil
}
