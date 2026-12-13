package config

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestMFAKey(t *testing.T) {
	raw := []byte("0123456789abcdef0123456789abcdef")
	dev := Config{Env: "development", JWTSecret: []byte(strings.Repeat("x", 40))}
	prod := Config{Env: "production", JWTSecret: dev.JWTSecret}

	for _, v := range []string{hex.EncodeToString(raw), base64.StdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw)} {
		k, err := mfaKey(v, prod)
		if err != nil || string(k) != string(raw) {
			t.Errorf("%q: %v", v, err)
		}
	}
	if k, err := mfaKey("", dev); err != nil || len(k) != 32 {
		t.Errorf("development should derive a key: %v", err)
	}
	if _, err := mfaKey("", prod); err == nil {
		t.Error("production must require MFA_ENCRYPTION_KEY")
	}
	if _, err := mfaKey("short", prod); err == nil {
		t.Error("a short key must be refused")
	}
}

// Two-step sign-in is optional for everyone until MFA_FOR_ADMINS is set, in every environment.
func TestMFAForAdminsOffByDefault(t *testing.T) {
	for _, env := range []string{"development", "production"} {
		t.Setenv("APP_ENV", env)
		t.Setenv("DATABASE_URL", "postgres://u:p@localhost/x")
		t.Setenv("JWT_SECRET", strings.Repeat("x", 40))
		t.Setenv("MFA_ENCRYPTION_KEY", strings.Repeat("ab", 32))
		t.Setenv("MFA_FOR_ADMINS", "")
		cfg, err := Load("does-not-exist.env")
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		if cfg.MFAForAdmins {
			t.Errorf("%s: MFA_FOR_ADMINS should be off unless set", env)
		}
		t.Setenv("MFA_FOR_ADMINS", "true")
		if cfg, _ = Load("does-not-exist.env"); !cfg.MFAForAdmins {
			t.Errorf("%s: MFA_FOR_ADMINS=true should turn it on", env)
		}
	}
}
