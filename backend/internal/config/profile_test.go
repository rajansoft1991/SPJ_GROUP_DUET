package config

import (
	"os"
	"strings"
	"testing"
)

// Dummy material only: these values protect nothing.
const (
	dummyJWT  = "dummy-jwt-7f3a9c1e5b8d2f4a6c0e9b7d5f3a1c8e"
	dummyMFA  = "0f1e2d3c4b5a69788796a5b4c3d2e1f000112233445566778899aabbccddeeff"
	dummySMTP = "dummy-smtp-password-4e9b2c7a"
)

// setProfile sets a complete, valid synthetic configuration for one APP_ENV.
func setProfile(t *testing.T, env string) {
	t.Helper()
	t.Setenv("APP_ENV", env)
	t.Setenv("DATABASE_URL", "postgres://u:p@localhost/x_"+env)
	t.Setenv("JWT_SECRET", dummyJWT)
	t.Setenv("MFA_ENCRYPTION_KEY", dummyMFA)
	t.Setenv("SEED_DEMO", "false")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("APP_BASE_URL", "http://localhost:3000")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_PORT", "")
	t.Setenv("SMTP_PASSWORD", dummySMTP)
	t.Setenv("MAIL_FROM", "")
	t.Setenv("ACCESS_TOKEN_TTL", "")
	t.Setenv("REFRESH_TOKEN_TTL", "")
	t.Setenv("REQUIRE_SERVER_PROFILE", "")
	if env == "staging" || env == "production" {
		t.Setenv("COOKIE_SECURE", "true")
		t.Setenv("APP_BASE_URL", "https://"+env+".erp.example.com")
	}
}

func TestEveryProfileLoadsWithValidSettings(t *testing.T) {
	for _, env := range Profiles {
		setProfile(t, env)
		cfg, err := Load("does-not-exist.env")
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		if cfg.Env != env || cfg.DatabaseURL != "postgres://u:p@localhost/x_"+env {
			t.Errorf("%s: got env %q, database %q", env, cfg.Env, cfg.DatabaseURL)
		}
	}
}

func TestUnknownProfileRefused(t *testing.T) {
	setProfile(t, "production")
	t.Setenv("APP_ENV", "prod")
	if _, err := Load("does-not-exist.env"); err == nil || !strings.Contains(err.Error(), "APP_ENV must be one of") {
		t.Fatalf("got %v", err)
	}
}

func TestDeployedProfilesRefuseUnsafeSettings(t *testing.T) {
	mailOn := map[string]string{"SMTP_HOST": "smtp.example.com", "MAIL_FROM": "SPJ Group <erp@example.com>"}
	cases := []struct {
		name, key, value, want string
		extra                  map[string]string
	}{
		{"missing database", "DATABASE_URL", "", "DATABASE_URL is required", nil},
		{"missing sign-in key", "JWT_SECRET", "", "JWT_SECRET must be at least 32", nil},
		{"missing two-step key", "MFA_ENCRYPTION_KEY", "", "MFA_ENCRYPTION_KEY is required", nil},
		{"short two-step key", "MFA_ENCRYPTION_KEY", "abcd", "MFA_ENCRYPTION_KEY must be 32 bytes", nil},
		{"development seed", "SEED_DEMO", "true", "SEED_DEMO must be false", nil},
		{"insecure cookies", "COOKIE_SECURE", "false", "COOKIE_SECURE must be true", nil},
		{"local address", "APP_BASE_URL", "http://localhost:3000", "APP_BASE_URL must be the public https address", nil},
		{"plain http", "APP_BASE_URL", "http://erp.example.com", "APP_BASE_URL must be the public https address", nil},
		{"placeholder sign-in key", "JWT_SECRET", strings.Repeat("x", 40), "JWT_SECRET looks like a placeholder", nil},
		{"placeholder two-step key", "MFA_ENCRYPTION_KEY", strings.Repeat("ab", 32), "MFA_ENCRYPTION_KEY looks like a placeholder", nil},
		{"development sender", "SMTP_HOST", "smtp.example.com", "MAIL_FROM must be a real sender address", nil},
		{"same key twice", "MFA_ENCRYPTION_KEY", "", "", nil},
		{"zero access lifetime", "ACCESS_TOKEN_TTL", "0s", "ACCESS_TOKEN_TTL must be a positive duration", nil},
		{"negative access lifetime", "ACCESS_TOKEN_TTL", "-15m", "ACCESS_TOKEN_TTL must be a positive duration", nil},
		{"unreadable access lifetime", "ACCESS_TOKEN_TTL", "15 minutes", "ACCESS_TOKEN_TTL:", nil},
		{"zero refresh lifetime", "REFRESH_TOKEN_TTL", "0h", "REFRESH_TOKEN_TTL must be a positive duration", nil},
		{"negative refresh lifetime", "REFRESH_TOKEN_TTL", "-168h", "REFRESH_TOKEN_TTL must be a positive duration", nil},
		{"mail port not a number", "SMTP_PORT", "587x", "SMTP_PORT must be a whole number from 1 to 65535", mailOn},
		{"mail port zero", "SMTP_PORT", "0", "SMTP_PORT must be a whole number from 1 to 65535", mailOn},
		{"mail port too high", "SMTP_PORT", "70000", "SMTP_PORT must be a whole number from 1 to 65535", mailOn},
		{"sender not an address", "MAIL_FROM", "erp at example dot com", "MAIL_FROM must be a sender address", map[string]string{"SMTP_HOST": "smtp.example.com"}},
	}
	for _, env := range []string{"staging", "production"} {
		for _, c := range cases {
			setProfile(t, env)
			if c.name == "same key twice" {
				t.Setenv("JWT_SECRET", dummyMFA)
				c.want = "must be different secrets"
			} else {
				for k, v := range c.extra {
					t.Setenv(k, v)
				}
				t.Setenv(c.key, c.value)
			}
			_, err := Load("does-not-exist.env")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s, %s: got %v, want %q", env, c.name, err, c.want)
				continue
			}
			if msg := err.Error(); strings.Contains(msg, dummyJWT) || strings.Contains(msg, dummyMFA) || strings.Contains(msg, dummySMTP) {
				t.Errorf("%s, %s: message shows a secret value", env, c.name)
			}
		}
	}
}

// Development and test keep their local defaults: http on localhost and cookies without Secure.
func TestLocalProfilesKeepLocalDefaults(t *testing.T) {
	for _, env := range []string{"development", "test"} {
		setProfile(t, env)
		if _, err := Load("does-not-exist.env"); err != nil {
			t.Errorf("%s: %v", env, err)
		}
	}
	setProfile(t, "test")
	t.Setenv("SEED_DEMO", "true")
	if _, err := Load("does-not-exist.env"); err == nil {
		t.Error("test must refuse the development seed")
	}
}

// With mail on and valid mail settings, every profile loads; local profiles keep their defaults.
func TestValidMailSettingsLoadInEveryProfile(t *testing.T) {
	for _, env := range Profiles {
		setProfile(t, env)
		t.Setenv("SMTP_HOST", "smtp.example.com")
		t.Setenv("SMTP_PORT", "587")
		t.Setenv("MAIL_FROM", "SPJ Group <erp@example.com>")
		cfg, err := Load("does-not-exist.env")
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		if cfg.SMTP.Port != 587 || cfg.AccessTTL.Minutes() != 15 || cfg.RefreshTTL.Hours() != 8 || cfg.IdleTimeout.Minutes() != 15 {
			t.Errorf("%s: port %d, lifetimes %s and %s", env, cfg.SMTP.Port, cfg.AccessTTL, cfg.RefreshTTL)
		}
	}
}

// On a server (REQUIRE_SERVER_PROFILE=true, set by the API image and deploy/docker-compose.yml) a
// missing, empty or local APP_ENV is refused instead of falling back to development.
func TestServerRequiresStagingOrProduction(t *testing.T) {
	for _, c := range []struct {
		name, env string
		unset     bool
		want      string
	}{
		{"not set", "", true, "it is not set"},
		{"empty", "", false, "it is not set"},
		{"spaces", "  ", false, "it is not set"},
		{"development", "development", false, `not "development"`},
		{"test", "test", false, `not "test"`},
	} {
		setProfile(t, "production")
		t.Setenv("REQUIRE_SERVER_PROFILE", "true")
		t.Setenv("APP_ENV", c.env)
		if c.unset {
			os.Unsetenv("APP_ENV")
		}
		_, err := Load("does-not-exist.env")
		if err == nil || !strings.Contains(err.Error(), "APP_ENV must be staging or production on a server") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
	for _, env := range []string{"staging", "production"} {
		setProfile(t, env)
		t.Setenv("REQUIRE_SERVER_PROFILE", "true")
		if _, err := Load("does-not-exist.env"); err != nil {
			t.Errorf("%s on a server: %v", env, err)
		}
	}
}

// On a developer PC (no REQUIRE_SERVER_PROFILE) a missing APP_ENV still means development.
func TestMissingProfileIsDevelopmentOnAPC(t *testing.T) {
	setProfile(t, "development")
	os.Unsetenv("APP_ENV")
	cfg, err := Load("does-not-exist.env")
	if err != nil || cfg.Env != "development" {
		t.Fatalf("got %q, %v", cfg.Env, err)
	}
}

func TestLegacyLifetimesAreCapped(t *testing.T) {
	setProfile(t, "test")
	t.Setenv("SESSION_IDLE_TIMEOUT", "30m")
	t.Setenv("REFRESH_TOKEN_TTL", "168h")
	cfg, err := Load("does-not-exist.env")
	if err != nil || cfg.RefreshTTL.Hours() != 8 || cfg.IdleTimeout.Minutes() != 15 {
		t.Fatalf("limits %v %v %v", cfg.RefreshTTL, cfg.IdleTimeout, err)
	}
}
