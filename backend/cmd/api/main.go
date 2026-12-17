// Command api runs the SPJ GROUP ERP HTTP API.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"spjerp/internal/admin"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/backup"
	"spjerp/internal/config"
	"spjerp/internal/db"
	"spjerp/internal/dbroles"
	"spjerp/internal/einvoice"
	"spjerp/internal/finance"
	"spjerp/internal/hr"
	"spjerp/internal/httpx"
	"spjerp/internal/inventory"
	"spjerp/internal/mail"
	"spjerp/internal/manufacturing"
	"spjerp/internal/masters"
	"spjerp/internal/notes"
	"spjerp/internal/opscope"
	"spjerp/internal/orders"
	"spjerp/internal/pos"
	"spjerp/internal/purchase"
	"spjerp/internal/readiness"
	"spjerp/internal/receipts"
	"spjerp/internal/recyclebin"
	"spjerp/internal/release"
	"spjerp/internal/reports"
	"spjerp/internal/sales"
	"spjerp/internal/seed"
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
	releaseFlag := flag.Bool("release", false, "apply pending migrations and historical backfills (and the demo seed when SEED_DEMO=true), "+
		"after a safety backup, then exit; ordinary start-up never does this")
	migrateOnly := flag.Bool("migrate-only", false, "older name for -release")
	noBackup := flag.Bool("no-backup", false, "release: skip the safety backup before migrations (only when another backup exists)")
	lockWait := flag.Duration("lock-wait", 15*time.Minute, "release: how long to wait for another release to finish")
	whileServing := flag.Bool("while-serving", false, "release: run even though the API is connected (only when it serves no business requests)")
	schemaVersion := flag.Bool("schema-version", false, "print the highest migration version in this build and exit (used by deploy/restore.sh)")
	setup := flag.Bool("setup", false, "create the first group, company and super admin on an empty database, then exit")
	var in seed.SetupInput
	var types string
	flag.StringVar(&in.GroupCode, "group-code", "SPJ", "setup: group code")
	flag.StringVar(&in.GroupName, "group-name", "SPJ GROUP (Santan Parwati)", "setup: group name")
	flag.StringVar(&in.CompanyCode, "company-code", "", "setup: company code, 2 to 10 capital letters or digits")
	flag.StringVar(&in.LegalName, "legal-name", "", "setup: company's legal name")
	flag.StringVar(&in.ShortName, "short-name", "", "setup: company's short name (defaults to the legal name)")
	flag.StringVar(&in.GSTIN, "gstin", "", "setup: company GSTIN (optional)")
	flag.StringVar(&in.State, "state", "", "setup: the company's GST state, for example Jharkhand or Bihar")
	headOffice := flag.String("head-office", "", "setup: yes to make a head office now, no (the default) for none; asked in a terminal")
	flag.StringVar(&in.City, "city", "", "setup: head office city, used only with -head-office yes")
	flag.StringVar(&types, "types", "", "setup: comma-separated business types, the first is primary")
	flag.StringVar(&in.AdminEmail, "admin-email", "", "setup: super admin's email")
	flag.StringVar(&in.AdminName, "admin-name", "", "setup: super admin's full name")
	flag.Parse()
	*releaseFlag = *releaseFlag || *migrateOnly
	if *schemaVersion {
		v, err := db.MigrationVersions()
		if err != nil {
			return err
		}
		if len(v) == 0 {
			return errors.New("this build has no migrations")
		}
		fmt.Println(v[len(v)-1])
		return nil
	}
	if *setup {
		askSetup(&in, &types, headOffice)
		choice, _, err := seed.ParseHeadOfficeChoice(*headOffice)
		if err != nil {
			return err
		}
		in.HeadOffice = choice
	}
	in.Types = strings.Split(types, ",")

	cfg, err := config.Load(*envFile)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Serving takes its port first, so a busy port stops the start before any database work.
	var ln net.Listener
	if !*setup && !*releaseFlag {
		if ln, err = httpx.Listen(cfg.HTTPAddr); err != nil {
			return err
		}
		defer ln.Close()
	}
	// The release and the setup run as the schema owner (MIGRATION_DATABASE_URL); serving runs as
	// the runtime login (DATABASE_URL). Without MIGRATION_DATABASE_URL both are DATABASE_URL (F10).
	if *setup || *releaseFlag {
		if err := db.Preflight(ctx, cfg.MigrationDatabaseURL); err != nil {
			return fmt.Errorf("MIGRATION_DATABASE_URL (or DATABASE_URL): %w", err)
		}
	} else if err := db.Preflight(ctx, cfg.DatabaseURL); err != nil {
		return err
	}
	// The serving login. The release and the release after an in-app restore grant it its rights
	// and refuse it when it holds more; both do nothing when it is the login they run as. At serve
	// time the grant runs through the maintenance connection (acting as the owner), so the owner's
	// own credentials are never needed by the serving process (F10, R1-5).
	runtimeRole := dbroles.UserOf(cfg.DatabaseURL)
	if *setup || *releaseFlag {
		opts := release.Options{DatabaseURL: cfg.MigrationDatabaseURL, BackupDir: cfg.BackupDir, PGBin: cfg.PGBin, NoBackup: *noBackup,
			LockWait: *lockWait, RuntimeRole: runtimeRole, SeparateRoles: cfg.SeparateRoles(), WhileServing: *whileServing}
		if *releaseFlag && cfg.SeedDemo {
			opts.Seed = seed.Demo
			opts.Note = "with the demo seed"
		}
		if *setup {
			opts.Note = "before setup"
		}
		res, err := release.Run(ctx, opts)
		if err != nil {
			return err
		}
		slog.Info("release finished", "schemaFrom", res.Before.Current(), "schemaTo", res.After.Current(), "migrations", res.Migrations,
			"backfillVersion", release.BackfillVersion, "safetyBackup", res.SafetyBackup)
		if *releaseFlag {
			return nil
		}
	}
	if *setup {
		pool, err := db.Open(ctx, cfg.MigrationDatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		res, err := seed.Setup(ctx, pool, in)
		if err != nil {
			return err
		}
		fmt.Printf("\nSetup done. Sign in at %s with:\n  Email:    %s\n  Password: %s\n\n"+
			"This password is shown only once and must be changed at first sign-in.\n", cfg.AppBaseURL, res.AdminEmail, res.TempPassword)
		if res.HeadOffice {
			fmt.Println("The company has a head office (code HO). Add its other branches from the admin screens.")
		} else {
			fmt.Println("The company has no head office and no branch yet. Add its first branch from the admin screens; it is an ordinary branch.\n" +
				"A head office is optional: an administrator can make one branch the head office later with Make head office.")
		}
		return nil
	}
	// Ordinary start-up changes neither the schema nor historical data: a database that is behind,
	// ahead of or not finished for this build is refused with what to run (F09).
	pool, err := db.OpenServing(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := release.Check(ctx, pool); err != nil {
		return err
	}
	// The serving login must hold row rights only; the owner's login is still accepted, as before
	// F10, and every start says which it is (docs/DATABASE_ROLES.md).
	roles, err := dbroles.Inspect(ctx, pool)
	if err != nil {
		return err
	}
	if err := roles.Problem(cfg.SeparateRoles()); err != nil {
		return err
	}
	if roles.Owner {
		lvl := slog.LevelInfo
		if cfg.IsDeployed() {
			lvl = slog.LevelWarn
		}
		slog.Log(ctx, lvl, "database: the API serves with the schema owner's login; a separate runtime login is recommended (docs/DATABASE_ROLES.md)", "login", roles.Role)
	} else {
		slog.Info("database: the API serves with a runtime login that can read and write rows only", "login", roles.Role)
	}
	if cfg.SeedDemo {
		slog.Warn("SEED_DEMO is set: the demo data is loaded by the release command (api -release), not at start-up")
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
	einvoiceH := einvoice.NewHandler(pool)
	// Backups and restores use the maintenance connection, never the runtime login (F10).
	backupStore, err := backup.NewStore(cfg.BackupDir, cfg.PGBin, cfg.MaintenanceDatabaseURL)
	if err != nil {
		return err
	}
	backupH := backup.NewHandler(pool, backupStore, func(ctx context.Context) error {
		// A backup made by an older version of the app gets the same release steps as an upgrade,
		// under the release lock. The restore already kept a safety copy of what it replaced.
		if _, err := release.Run(ctx, release.Options{DatabaseURL: cfg.MaintenanceDatabaseURL, BackupDir: cfg.BackupDir, PGBin: cfg.PGBin,
			NoBackup: true, LockWait: *lockWait, Note: "after an in-app restore", RuntimeRole: runtimeRole, SeparateRoles: cfg.SeparateRoles(), WhileServing: true}); err != nil {
			return err
		}
		engine.BumpEpoch()
		return nil
	})

	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, httpx.Logger, middleware.Recoverer,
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
			if errors.Is(err, release.ErrRestorePending) {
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
	ready.Check(ctx)
	go ready.Run(ctx, cfg.ReadyInterval)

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
							backupH.Routes(r)
							recycleH.Routes(r)
							mastersH.Routes(r)
						})
					})
				})
			})
		}) // backup guard and readiness gate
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
		errc <- srv.Serve(ln)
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

// askSetup asks on the terminal for whatever the setup flags left empty, so the first company can be
// made by answering questions. Without a terminal nothing is asked and the setup reports what is
// missing; an unanswered head office question then means no head office.
func askSetup(in *seed.SetupInput, types *string, headOffice *string) {
	if st, err := os.Stdin.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return
	}
	r := bufio.NewReader(os.Stdin)
	ask := func(v *string, label string) {
		if strings.TrimSpace(*v) != "" {
			return
		}
		fmt.Print(label + ": ")
		line, _ := r.ReadString('\n')
		*v = strings.TrimSpace(line)
	}
	fmt.Println("Setting up the first company. Press Enter to leave an optional answer blank.")
	ask(&in.CompanyCode, "Company code (2 to 10 capital letters or digits, e.g. SPJT)")
	ask(&in.LegalName, "Company legal name")
	ask(&in.ShortName, "Short name (optional)")
	ask(&in.State, "Company GST state (e.g. Jharkhand or Bihar)")
	ask(&in.GSTIN, "Company GSTIN (optional)")
	// A head office is optional and is never assumed (ORG-01): only a yes makes one. A value given
	// with -head-office is never asked again: an invalid one is refused by the caller, not replaced.
	given := strings.TrimSpace(*headOffice) != ""
	for !given {
		ask(headOffice, "Make a head office now? yes or no (Enter means no; a head office can be chosen later)")
		if _, _, err := seed.ParseHeadOfficeChoice(*headOffice); err == nil {
			break
		}
		fmt.Println("Please answer yes or no.")
		*headOffice = ""
	}
	if yes, _, _ := seed.ParseHeadOfficeChoice(*headOffice); yes {
		ask(&in.City, "Head office city")
	} else if strings.TrimSpace(*headOffice) == "" {
		*headOffice = "no"
	}
	if strings.TrimSpace(*types) == "" {
		fmt.Println("Business types: " + strings.Join(seed.TypeCodes(), ", "))
	}
	ask(types, "Business types, comma-separated, first is main")
	ask(&in.AdminEmail, "Super admin email")
	ask(&in.AdminName, "Super admin full name")
}
