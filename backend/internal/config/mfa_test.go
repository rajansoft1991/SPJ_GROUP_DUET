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
