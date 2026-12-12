// Package config loads the API settings from the environment, with an optional .env file.
package config

import (
	"bufio"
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
		MailFrom: get("MAIL_FROM", "SPJ ERP <no-reply@spj.local>"),
		SeedDemo: get("SEED_DEMO", "false") == "true",
	}

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if len(cfg.JWTSecret) < 32 || string(cfg.JWTSecret) == "CHANGE_ME" {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 random characters"))
	}
	if !cfg.IsDev() && cfg.SeedDemo {
		errs = append(errs, errors.New("SEED_DEMO must be false outside development"))
	}
	return cfg, errors.Join(errs...)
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
