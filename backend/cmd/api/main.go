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
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"spjerp/internal/audit"
	"spjerp/internal/config"
	"spjerp/internal/db"
	"spjerp/internal/dbroles"
	"spjerp/internal/httpx"
	"spjerp/internal/masters"
	"spjerp/internal/release"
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
	support := flag.Bool("support", false, "filter API log from stdin into redacted NDJSON on stdout and alerts on stderr, then exit")
	envFile := flag.String("env", ".env", "path to the .env file")
	releaseFlag := flag.Bool("release", false, "apply pending migrations and historical backfills (and the demo seed when SEED_DEMO=true), "+
		"after a safety backup, then exit; ordinary start-up never does this")
	migrateOnly := flag.Bool("migrate-only", false, "older name for -release")
	noBackup := flag.Bool("no-backup", false, "release: skip the safety backup before migrations (only when another backup exists)")
	lockWait := flag.Duration("lock-wait", 15*time.Minute, "release: how long to wait for another release to finish")
	whileServing := flag.Bool("while-serving", false, "release: run even though the API is connected (only when it serves no business requests)")
	codeCheck := flag.Bool("code-check", false, "list identity codes made under older rules and codes used twice in one scope (read-only, CODE-LOCK-01), then exit; exit status 1 when a code is used twice")
	orgCheck := flag.Bool("org-check", false, "list companies without exactly one valid primary type of business (read-only, F16), then exit; exit status 1 when any is listed")
	voucherPreflight := flag.Bool("voucher-preflight", false, "list stored voucher numbers whose rewrite would collide inside one company (read-only), then exit; exit status 1 when any is listed")
	voucherCompany := flag.String("company", "", "voucher-preflight: the company id, or the company code when -group is also given")
	voucherGroup := flag.String("group", "", "voucher-preflight: the group code, required with a company code")
	mfaReset := flag.String("mfa-reset", "", "emergency recovery: remove two-step sign-in from the account with this email, sign it out everywhere and record it (needs -operator and -reason), then exit")
	operator := flag.String("operator", "", "mfa-reset: the name of the person running it, recorded in the audit log")
	auditReconcile := flag.Bool("audit-reconcile", false, "write the audit entries spooled while the audit trail could not be written into the audit log, then exit")
	reason := flag.String("reason", "", "mfa-reset: why, at least 10 characters, recorded in the audit log")
	schemaVersion := flag.Bool("schema-version", false, "print the highest migration version in this build and exit (used by deploy/restore.sh)")
	setup := flag.Bool("setup", false, "create the first group, company and super admin on an empty database, then exit")
	var in seed.SetupInput
	var types string
	geoPreview := flag.String("geography-preview", "", "GEO-01: preview the India geography package (ZIP or folder) for -group, write nothing to the masters, print the summary, then exit")
	geoApply := flag.String("geography-apply", "", "GEO-01: preview and apply the India geography package (ZIP or folder) for -group, then print the summary and live counts and exit; needs -operator")
	geoOperator := flag.String("geography-operator", "", "geography-apply: the name of the operator running it, recorded in the audit log")
	flag.StringVar(&in.GroupCode, "group-code", "", "setup: group code, exactly 4 characters starting with a letter (letters, digits or _)")
	flag.StringVar(&in.GroupName, "group-name", "SPJ GROUP (Santan Parwati)", "setup: group name")
	flag.StringVar(&in.CompanyCode, "company-code", "", "setup: company code, exactly 4 letters or digits")
	flag.StringVar(&in.LegalName, "legal-name", "", "setup: company's legal name")
	flag.StringVar(&in.ShortName, "short-name", "", "setup: company's short name (defaults to the legal name)")
	flag.StringVar(&in.GSTIN, "gstin", "", "setup: company GSTIN (optional)")
	flag.StringVar(&in.State, "state", "", "setup: the company's GST state, for example Jharkhand or Bihar")
	headOffice := flag.String("head-office", "", "setup: yes to make a head office now, no (the default) for none; asked in a terminal")
	flag.StringVar(&in.City, "city", "", "setup: head office city, used only with -head-office yes")
	flag.StringVar(&in.HeadOfficeCode, "head-office-code", "", "setup: head office code, exactly 4 letters or digits, needed with -head-office yes")
	flag.StringVar(&types, "types", "", "setup: comma-separated business types, the first is primary")
	flag.StringVar(&in.AdminEmail, "admin-email", "", "setup: super admin's email")
	flag.StringVar(&in.AdminName, "admin-name", "", "setup: super admin's full name")
	flag.Parse()
	if *support {
		if flag.NFlag() != 1 || flag.NArg() != 0 {
			fmt.Fprintln(os.Stderr, "use -support alone")
			os.Exit(2)
		}
		if err := supportBundle(os.Stdin, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "support collection failed, discard incomplete output")
			os.Exit(1)
		}
		return nil
	}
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

	if *geoPreview != "" || *geoApply != "" {
		return runGeographyImport(ctx, cfg.DatabaseURL, *voucherGroup, *geoPreview, *geoApply, *geoOperator)
	}
	if *codeCheck {
		return runCodeCheck(ctx, cfg.DatabaseURL)
	}
	if *orgCheck {
		return runOrgCheck(ctx, cfg.DatabaseURL)
	}
	if *voucherPreflight {
		return runVoucherPreflight(ctx, cfg.DatabaseURL, *voucherGroup, *voucherCompany)
	}
	if *auditReconcile {
		return runAuditReconcile(ctx, cfg)
	}
	if *mfaReset != "" {
		return runMFAReset(ctx, cfg, *mfaReset, *operator, *reason)
	}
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
			fmt.Printf("The company has a head office (code %s). Add its other branches from the admin screens.\n", res.HeadOfficeCode)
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

	srvParts, err := newServer(cfg, pool, *lockWait, runtimeRole)
	if err != nil {
		return err
	}
	r, ready := srvParts.router, srvParts.ready
	ready.Check(ctx)
	go ready.Run(ctx, cfg.ReadyInterval)
	go observePool(ctx, pool, ready)
	audit.SetSpoolDir(filepath.Join(cfg.BackupDir, "audit-spool"))
	go srvParts.incidents.Run(ctx, time.Minute) // B05 F27: security alerts to the super admins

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
	ask(&in.GroupCode, "Group code (exactly 4 characters starting with a letter, e.g. GRP1)")
	ask(&in.CompanyCode, "Company code (exactly 4 letters or digits, e.g. CO01)")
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
		ask(&in.HeadOfficeCode, "Head office code (exactly 4 letters or digits, e.g. HO01)")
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

// runGeographyImport is the GEO-01 command for the full India package, which is too large for the
// upload screen. The preview writes only the import record; the apply needs the operator's name.
func runGeographyImport(ctx context.Context, url, group, preview, apply, operator string) error {
	if group == "" {
		return errors.New("geography-preview and geography-apply need -group with the group code")
	}
	if apply != "" && len(strings.TrimSpace(operator)) < 3 {
		return errors.New("geography-apply needs -geography-operator with the name of the person running it")
	}
	if preview != "" && apply != "" {
		return errors.New("use geography-preview or geography-apply, not both")
	}
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	pkg := preview
	if apply != "" {
		pkg = apply
	}
	return masters.RunGeographyImport(ctx, pool, group, pkg, strings.TrimSpace(operator), apply != "", os.Stdout)
}
