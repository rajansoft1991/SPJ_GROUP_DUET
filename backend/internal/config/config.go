// Package config loads the API settings from the environment, with an optional .env file.
package config

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type SMTP struct {
	Host     string
	Port     int
	User     string
	Password string
}

type Config struct {
	Env         string
	HTTPAddr    string
	DatabaseURL string
	RedisURL    string
	JWTSecret   []byte
	AccessTTL   time.Duration
	// RefreshTTL is the longest a session can last from sign-in (REFRESH_TOKEN_TTL, default 8h,
	// owner decision 2026-12-17): renewing the access token never extends it.
	RefreshTTL time.Duration
	// IdleTimeout ends a session after this long with no request (SESSION_IDLE_TIMEOUT, default
	// 15m, owner decision 2026-12-17).
	IdleTimeout  time.Duration
	AppBaseURL   string
	CookieSecure bool
	SMTP         SMTP
	MailFrom     string
	SeedDemo     bool
	// MFAKey encrypts the authenticator secrets kept for two-step sign-in (AES-256-GCM).
	MFAKey []byte
	// MFAForAdmins makes two-step sign-in compulsory for privileged users (MFA_FOR_ADMINS): super
	// admins, group and company admins, user and role administrators, financial approvers, payroll
	// and sensitive HR administrators. On unless set to false (owner decision 2026-12-17, B05 F25);
	// two-step sign-in stays optional for everyone else.
	MFAForAdmins bool
	// PGBin is the folder holding pg_dump, pg_restore and psql (PG_BIN). Empty means they are
	// looked up on PATH. Database backups on the Administration screen need them.
	PGBin string
	// BackupDir is where database backups are written and read (BACKUP_DIR, default "backups"
	// next to where the API runs).
	BackupDir string
	// ReadyInterval is how often readiness is checked in the background (F11).
	ReadyInterval time.Duration
	// OperationalScope turns on the operational scope rule for sales invoices, purchase bills
	// and orders (OPERATIONAL_SCOPE=enforce): branch mapping and stated grant scope are then
	// required (docs/OPERATIONAL_VIEWS.md). Off unless set, so live data is not restricted before
	// an administrator has reviewed it with scripts/operational-scope-review.sql.
	OperationalScope bool
	// AccessScope (ACCESS_SCOPE=enforce, B05 F24) counts only grants whose place is stated: a
	// grant at a category, sub-category or type of business alone then opens no company and gives
	// no rights (G1). Off by default, so live access does not change until the owner switches it
	// on after reviewing the F22 dry run (docs/F24_ACCESS_ENFORCEMENT.md).
	AccessScope bool
	// MigrationDatabaseURL is the schema owner's connection, used only by "api -release" and
	// "api -setup" (MIGRATION_DATABASE_URL). Empty means DATABASE_URL: one login does everything,
	// as before F10 (docs/DATABASE_ROLES.md).
	MigrationDatabaseURL string
	// MaintenanceDatabaseURL is the connection for backups and restores (MAINTENANCE_DATABASE_URL),
	// normally the maintenance login acting as the owner (options=-c role=<owner>). Empty means
	// MIGRATION_DATABASE_URL, then DATABASE_URL.
	MaintenanceDatabaseURL string
}

// SeparateRoles reports whether the logins are separate: an owner (MIGRATION_DATABASE_URL) or a
// maintenance connection (MAINTENANCE_DATABASE_URL) other than DATABASE_URL is configured. Serving
// needs only DATABASE_URL and MAINTENANCE_DATABASE_URL (docs/DATABASE_ROLES.md).
func (c Config) SeparateRoles() bool {
	return c.MigrationDatabaseURL != c.DatabaseURL || c.MaintenanceDatabaseURL != c.DatabaseURL
}

func (c Config) IsDev() bool { return c.Env == "development" }

// Profiles are the allowed APP_ENV values. Staging and production run on a server for real people,
// so their settings are checked harder (see checkDeployed).
var Profiles = []string{"development", "test", "staging", "production"}

// IsDeployed reports whether the profile runs on a server: staging or production.
func (c Config) IsDeployed() bool { return c.Env == "staging" || c.Env == "production" }

// Load reads .env (if present) without overriding variables already set, then builds the config.
func Load(envFile string) (Config, error) {
	if err := loadDotEnv(envFile); err != nil {
		return Config{}, err
	}

	var errs []error
	duration := func(key, def string) time.Duration {
		d, err := time.ParseDuration(get(key, def))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
		}
		return d
	}

	port, portErr := strconv.Atoi(get("SMTP_PORT", "587"))
	cfg := Config{
		Env:          get("APP_ENV", "development"),
		HTTPAddr:     get("HTTP_ADDR", ":8080"),
		DatabaseURL:  get("DATABASE_URL", ""),
		RedisURL:     get("REDIS_URL", ""),
		JWTSecret:    []byte(get("JWT_SECRET", "")),
		AccessTTL:    duration("ACCESS_TOKEN_TTL", "15m"),
		RefreshTTL:   duration("REFRESH_TOKEN_TTL", "8h"),
		IdleTimeout:  duration("SESSION_IDLE_TIMEOUT", "15m"),
		AppBaseURL:   strings.TrimRight(get("APP_BASE_URL", "http://localhost:3000"), "/"),
		CookieSecure: get("COOKIE_SECURE", "false") == "true",
		SMTP: SMTP{
			Host:     get("SMTP_HOST", ""),
			Port:     port,
			User:     get("SMTP_USER", ""),
			Password: get("SMTP_PASSWORD", ""),
		},
		MailFrom:  get("MAIL_FROM", "SPJ GROUP ERP <no-reply@spj.local>"),
		SeedDemo:  get("SEED_DEMO", "false") == "true",
		PGBin:     get("PG_BIN", ""),
		BackupDir: get("BACKUP_DIR", "backups"),
		// ReadyInterval is how often the API checks database and schema readiness in the
		// background (READY_CHECK_INTERVAL, default 5s; F11).
		ReadyInterval: duration("READY_CHECK_INTERVAL", "5s"),
	}
	cfg.MigrationDatabaseURL = get("MIGRATION_DATABASE_URL", cfg.DatabaseURL)
	cfg.MaintenanceDatabaseURL = get("MAINTENANCE_DATABASE_URL", cfg.MigrationDatabaseURL)

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if len(cfg.JWTSecret) < 32 || string(cfg.JWTSecret) == "CHANGE_ME" {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 random characters"))
	}
	key, err := mfaKey(get("MFA_ENCRYPTION_KEY", ""), cfg)
	if err != nil {
		errs = append(errs, err)
	}
	// A pre-upgrade .env may specify 168h. Shorter limits remain valid.
	cfg.RefreshTTL = min(cfg.RefreshTTL, 8*time.Hour)
	cfg.IdleTimeout = min(cfg.IdleTimeout, 15*time.Minute)
	cfg.MFAKey = key
	cfg.MFAForAdmins = get("MFA_FOR_ADMINS", "true") != "false"
	cfg.OperationalScope = get("OPERATIONAL_SCOPE", "off") == "enforce"
	cfg.AccessScope = get("ACCESS_SCOPE", "off") == "enforce"
	if !slices.Contains(Profiles, cfg.Env) {
		errs = append(errs, fmt.Errorf("APP_ENV must be one of %s, not %q", strings.Join(Profiles, ", "), cfg.Env))
	}
	// The server images set REQUIRE_SERVER_PROFILE=true, so an APP_ENV that is missing or empty there
	// cannot fall back to development.
	if get("REQUIRE_SERVER_PROFILE", "false") == "true" {
		if raw := strings.TrimSpace(os.Getenv("APP_ENV")); raw != "staging" && raw != "production" {
			shown := "it is not set"
			if raw != "" {
				shown = fmt.Sprintf("not %q", raw)
			}
			errs = append(errs, fmt.Errorf("APP_ENV must be staging or production on a server (REQUIRE_SERVER_PROFILE=true); %s", shown))
		}
	}
	if cfg.AccessTTL <= 0 && !hasErr(errs, "ACCESS_TOKEN_TTL") {
		errs = append(errs, errors.New("ACCESS_TOKEN_TTL must be a positive duration, for example 15m"))
	}
	if cfg.RefreshTTL <= 0 && !hasErr(errs, "REFRESH_TOKEN_TTL") {
		errs = append(errs, errors.New("REFRESH_TOKEN_TTL must be a positive duration, for example 8h"))
	}
	if cfg.IdleTimeout <= 0 && !hasErr(errs, "SESSION_IDLE_TIMEOUT") {
		errs = append(errs, errors.New("SESSION_IDLE_TIMEOUT must be a positive duration, for example 15m"))
	}
	if cfg.SMTP.Host != "" {
		if portErr != nil || port < 1 || port > 65535 {
			errs = append(errs, errors.New("SMTP_PORT must be a whole number from 1 to 65535 when SMTP_HOST is set"))
		}
		if _, err := mail.ParseAddress(cfg.MailFrom); err != nil {
			errs = append(errs, errors.New("MAIL_FROM must be a sender address such as SPJ Group <erp@example.com> when SMTP_HOST is set"))
		}
	}
	if !cfg.IsDev() && cfg.SeedDemo {
		errs = append(errs, errors.New("SEED_DEMO must be false outside development"))
	}
	if cfg.IsDeployed() {
		errs = append(errs, checkDeployed(cfg, get("MFA_ENCRYPTION_KEY", ""))...)
	}
	return cfg, errors.Join(errs...)
}

func hasErr(errs []error, key string) bool {
	for _, e := range errs {
		if strings.HasPrefix(e.Error(), key+":") {
			return true
		}
	}
	return false
}

// checkDeployed refuses development defaults and placeholder secrets in staging and production. It
// names the setting, never its value.
func checkDeployed(cfg Config, mfaRaw string) []error {
	var errs []error
	if !cfg.CookieSecure {
		errs = append(errs, fmt.Errorf("COOKIE_SECURE must be true in %s", cfg.Env))
	}
	u, err := url.Parse(cfg.AppBaseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || isLocalHost(u.Hostname()) {
		errs = append(errs, fmt.Errorf("APP_BASE_URL must be the public https address in %s, not a local or http one", cfg.Env))
	}
	if len(cfg.JWTSecret) >= 32 && looksLikePlaceholder(cfg.JWTSecret) {
		errs = append(errs, fmt.Errorf("JWT_SECRET looks like a placeholder: make a random one (openssl rand -hex 32)"))
	}
	if len(cfg.MFAKey) == 32 && looksLikePlaceholder(cfg.MFAKey) {
		errs = append(errs, fmt.Errorf("MFA_ENCRYPTION_KEY looks like a placeholder: make a random one (openssl rand -hex 32)"))
	}
	if cfg.SMTP.Host != "" && strings.Contains(strings.ToLower(cfg.MailFrom), ".local>") {
		errs = append(errs, fmt.Errorf("MAIL_FROM must be a real sender address when mail is on in %s", cfg.Env))
	}
	if mfaRaw != "" && mfaRaw == string(cfg.JWTSecret) {
		errs = append(errs, errors.New("MFA_ENCRYPTION_KEY and JWT_SECRET must be different secrets"))
	}
	return errs
}

func isLocalHost(h string) bool {
	h = strings.ToLower(h)
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") ||
		h == "127.0.0.1" || h == "::1" || h == "0.0.0.0"
}

// looksLikePlaceholder catches typed or repeated values such as CHANGE_ME, xxxx… or abab…: a random
// secret of 32 bytes or more almost always holds many more than 8 different bytes.
func looksLikePlaceholder(b []byte) bool {
	seen := map[byte]bool{}
	for _, c := range b {
		seen[c] = true
	}
	return len(seen) < 8
}

// mfaKey reads MFA_ENCRYPTION_KEY: 32 bytes written as 64 hex characters or as base64.
// In development, when it is not set, a key is derived from JWT_SECRET so the demo works;
// elsewhere it is required, because changing JWT_SECRET must not lock everyone out.
func mfaKey(v string, cfg Config) ([]byte, error) {
	if v == "" {
		if cfg.IsDev() {
			sum := sha256.Sum256(append([]byte("spj-mfa-key:"), cfg.JWTSecret...))
			return sum[:], nil
		}
		return nil, errors.New("MFA_ENCRYPTION_KEY is required outside development (32 random bytes as 64 hex characters)")
	}
	if b, err := hex.DecodeString(v); err == nil && len(b) == 32 {
		return b, nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(v); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, errors.New("MFA_ENCRYPTION_KEY must be 32 bytes, as 64 hex characters or base64")
}

func get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), string(rune(0xFEFF))))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, set := os.LookupEnv(key); !set {
			os.Setenv(key, val)
		}
	}
	return sc.Err()
}
