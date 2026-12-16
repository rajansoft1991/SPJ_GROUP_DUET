package config

import (
	"strings"
	"testing"
)

// Dummy material only: these values protect nothing.
const (
	dummyJWT = "dummy-jwt-7f3a9c1e5b8d2f4a6c0e9b7d5f3a1c8e"
	dummyMFA = "0f1e2d3c4b5a69788796a5b4c3d2e1f000112233445566778899aabbccddeeff"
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
	t.Setenv("MAIL_FROM", "")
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
	cases := []struct {
		name, key, value, want string
	}{
		{"missing database", "DATABASE_URL", "", "DATABASE_URL is required"},
		{"missing sign-in key", "JWT_SECRET", "", "JWT_SECRET must be at least 32"},
		{"missing two-step key", "MFA_ENCRYPTION_KEY", "", "MFA_ENCRYPTION_KEY is required"},
		{"short two-step key", "MFA_ENCRYPTION_KEY", "abcd", "MFA_ENCRYPTION_KEY must be 32 bytes"},
		{"development seed", "SEED_DEMO", "true", "SEED_DEMO must be false"},
		{"insecure cookies", "COOKIE_SECURE", "false", "COOKIE_SECURE must be true"},
		{"local address", "APP_BASE_URL", "http://localhost:3000", "APP_BASE_URL must be the public https address"},
		{"plain http", "APP_BASE_URL", "http://erp.example.com", "APP_BASE_URL must be the public https address"},
		{"placeholder sign-in key", "JWT_SECRET", strings.Repeat("x", 40), "JWT_SECRET looks like a placeholder"},
		{"placeholder two-step key", "MFA_ENCRYPTION_KEY", strings.Repeat("ab", 32), "MFA_ENCRYPTION_KEY looks like a placeholder"},
		{"development sender", "SMTP_HOST", "smtp.example.com", "MAIL_FROM must be a real sender address"},
		{"same key twice", "MFA_ENCRYPTION_KEY", "", ""},
	}
	for _, env := range []string{"staging", "production"} {
		for _, c := range cases {
			setProfile(t, env)
			if c.name == "same key twice" {
				t.Setenv("JWT_SECRET", dummyMFA)
				c.want = "must be different secrets"
			} else {
				t.Setenv(c.key, c.value)
			}
			_, err := Load("does-not-exist.env")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s, %s: got %v, want %q", env, c.name, err, c.want)
				continue
			}
			if strings.Contains(err.Error(), dummyJWT) || strings.Contains(err.Error(), dummyMFA) {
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
