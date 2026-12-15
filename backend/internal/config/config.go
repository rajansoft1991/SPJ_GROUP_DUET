// Package config loads the API settings from the environment, with an optional .env file.
package config

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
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
	Env          string
	HTTPAddr     string
	DatabaseURL  string
	RedisURL     string
	JWTSecret    []byte
	AccessTTL    time.Duration
	RefreshTTL   time.Duration
	AppBaseURL   string
	CookieSecure bool
	SMTP         SMTP
	MailFrom     string
	SeedDemo     bool
	// MFAKey encrypts the authenticator secrets kept for two-step sign-in (AES-256-GCM).
	MFAKey []byte
	// MFAForAdmins makes two-step sign-in compulsory for super admins, group admins and company
	// admins (MFA_FOR_ADMINS). Off unless set to true: for now everyone signs in with a password,
	// and two-step sign-in stays optional per user.
	MFAForAdmins bool
	// PGBin is the folder holding pg_dump, pg_restore and psql (PG_BIN). Empty means they are
	// looked up on PATH. Database backups on the Administration screen need them.
	PGBin string
	// BackupDir is where database backups are written and read (BACKUP_DIR, default "backups"
	// next to where the API runs).
	BackupDir string
	// OperationalScope turns on the operational scope rule for sales invoices, purchase bills
	// and orders (OPERATIONAL_SCOPE=enforce): branch mapping and stated grant scope are then
	// required (docs/OPERATIONAL_VIEWS.md). Off unless set, so live data is not restricted before
	// an administrator has reviewed it with scripts/operational-scope-review.sql.
	OperationalScope bool
}

func (c Config) IsDev() bool { return c.Env == "development" }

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

	port, _ := strconv.Atoi(get("SMTP_PORT", "587"))
	cfg := Config{
		Env:          get("APP_ENV", "development"),
		HTTPAddr:     get("HTTP_ADDR", ":8080"),
		DatabaseURL:  get("DATABASE_URL", ""),
		RedisURL:     get("REDIS_URL", ""),
		JWTSecret:    []byte(get("JWT_SECRET", "")),
		AccessTTL:    duration("ACCESS_TOKEN_TTL", "15m"),
		RefreshTTL:   duration("REFRESH_TOKEN_TTL", "168h"),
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
	}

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
	cfg.MFAKey = key
	cfg.MFAForAdmins = get("MFA_FOR_ADMINS", "false") == "true"
	cfg.OperationalScope = get("OPERATIONAL_SCOPE", "off") == "enforce"
	if !cfg.IsDev() && cfg.SeedDemo {
		errs = append(errs, errors.New("SEED_DEMO must be false outside development"))
	}
	return cfg, errors.Join(errs...)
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
