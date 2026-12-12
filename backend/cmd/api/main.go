// Command api runs the SPJ ERP HTTP API.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"spjerp/internal/admin"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/config"
	"spjerp/internal/db"
	"spjerp/internal/einvoice"
	"spjerp/internal/finance"
	"spjerp/internal/hr"
	"spjerp/internal/httpx"
	"spjerp/internal/inventory"
	"spjerp/internal/ledger"
	"spjerp/internal/mail"
	"spjerp/internal/manufacturing"
	"spjerp/internal/notes"
	"spjerp/internal/orders"
	"spjerp/internal/pos"
	"spjerp/internal/purchase"
	"spjerp/internal/receipts"
	"spjerp/internal/reports"
	"spjerp/internal/sales"
	"spjerp/internal/seed"
	"spjerp/internal/stock"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	envFile := flag.String("env", ".env", "path to the .env file")
	migrateOnly := flag.Bool("migrate-only", false, "apply migrations (and demo seed) then exit")
	flag.Parse()

	cfg, err := config.Load(*envFile)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := db.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	// Stock moves written before costing existed get their value at weighted average cost.
	if err := stock.Backfill(ctx, pool); err != nil {
		return err
	}
	if cfg.SeedDemo {
		if err := seed.Demo(ctx, pool); err != nil {
			return err
		}
	}
	// Documents approved before the ledger existed (or by the seed) get their postings now.
	if err := ledger.Backfill(ctx, pool); err != nil {
		return err
	}
	if *migrateOnly {
		slog.Info("migrations applied")
		return nil
	}
	if cfg.RedisURL != "" {
		slog.Warn("REDIS_URL is set but not used yet; permission sets are cached in memory")
	}

	authSvc := auth.NewService(pool, cfg, auth.NewMailer(cfg))
	authH := auth.NewHandler(authSvc, cfg)
	engine := authz.NewEngine(pool)
	authzH := authz.NewHandler(engine, authSvc)
	adminH := admin.NewHandler(pool, engine, authSvc)
	salesH := sales.NewHandler(pool, mail.New(cfg))
	purchaseH := purchase.NewHandler(pool)
	inventoryH := inventory.NewHandler(pool)
	hrH := hr.NewHandler(pool)
	manufacturingH := manufacturing.NewHandler(pool)
	posH := pos.NewHandler(pool)
	financeH := finance.NewHandler(pool)
	reportsH := reports.NewHandler(pool)
	ordersH := orders.NewHandler(pool)
	notesH := notes.NewHandler(pool)
	receiptsH := receipts.NewHandler(pool)
	einvoiceH := einvoice.NewHandler(pool)

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, httpx.Logger, middleware.Recoverer,
		httpx.SecurityHeaders, httpx.RequireXHR)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			if err := pool.Ping(r.Context()); err != nil {
				httpx.Fail(w, http.StatusServiceUnavailable, "db_down", "Database unavailable.")
				return
			}
			httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})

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
						r.Get("/me/permissions", authzH.Permissions)
						adminH.Routes(r)
						salesH.Routes(r)
						purchaseH.Routes(r)
						inventoryH.Routes(r)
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
					})
				})
			})
		})
	})

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		slog.Info("API listening", "addr", cfg.HTTPAddr, "env", cfg.Env)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
	return nil
}
