package config

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"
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

// Two-step sign-in is compulsory for privileged users unless MFA_FOR_ADMINS=false, in every
// environment (owner decision 2026-12-17, B05 F25).
func TestMFAForAdminsOnByDefault(t *testing.T) {
	for _, env := range []string{"development", "production"} {
		setProfile(t, env)
		t.Setenv("MFA_FOR_ADMINS", "")
		cfg, err := Load("does-not-exist.env")
		if err != nil {
			t.Fatalf("%s: %v", env, err)
		}
		if !cfg.MFAForAdmins {
			t.Errorf("%s: MFA_FOR_ADMINS should be on unless set to false", env)
		}
		if cfg.IdleTimeout != 15*time.Minute || cfg.RefreshTTL != 8*time.Hour {
			t.Errorf("%s: idle %s, longest session %s; want 15m and 8h", env, cfg.IdleTimeout, cfg.RefreshTTL)
		}
		t.Setenv("MFA_FOR_ADMINS", "false")
		if cfg, _ = Load("does-not-exist.env"); cfg.MFAForAdmins {
			t.Errorf("%s: MFA_FOR_ADMINS=false should turn it off", env)
		}
	}
}
