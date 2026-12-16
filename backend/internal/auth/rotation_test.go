package auth

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/config"
)

// Key rotation with dummy material only. These keys protect nothing.
func rotationService(jwtKey, mfaKey string) *Service {
	return &Service{cfg: config.Config{
		JWTSecret: []byte(jwtKey),
		MFAKey:    []byte(mfaKey),
		AccessTTL: time.Minute,
	}}
}

// Rotating JWT_SECRET refuses access tokens signed with the old key; new ones work. It does not sign anyone
// out: an unrevoked session's refresh token still gets a new access token (rotation_db_test.go).
func TestRotatingJWTSecretRefusesOldTokens(t *testing.T) {
	oldSvc := rotationService("dummy-old-jwt-key-0123456789abcdefghij", "dummy-mfa-key-0123456789abcdefgh")
	newSvc := rotationService("dummy-new-jwt-key-9876543210zyxwvutsrq", "dummy-mfa-key-0123456789abcdefgh")
	user, session := uuid.New(), uuid.New()

	old, err := oldSvc.issueAccess(user, session)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := newSvc.parseAccess(old); err == nil {
		t.Fatal("a token signed with the old JWT_SECRET was accepted after rotation")
	}
	fresh, err := newSvc.issueAccess(user, session)
	if err != nil {
		t.Fatal(err)
	}
	if u, s, err := newSvc.parseAccess(fresh); err != nil || u != user || s != session {
		t.Fatalf("new token: %v", err)
	}
}

// MFA_ENCRYPTION_KEY cannot simply be replaced: secrets sealed with the old key do not open with a new
// one, so the old key must be kept safe and restored together with the database.
func TestTwoStepSecretsNeedTheSameKey(t *testing.T) {
	keyA := rotationService("dummy-jwt-key-0123456789abcdefghijkl", "dummy-mfa-key-A-0123456789abcdef")
	keyB := rotationService("dummy-jwt-key-0123456789abcdefghijkl", "dummy-mfa-key-B-0123456789abcdef")
	plain := []byte("dummy authenticator secret")

	sealed, err := keyA.sealSecret(plain)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keyB.openSecret(sealed); err == nil {
		t.Fatal("a two-step secret opened with a different MFA_ENCRYPTION_KEY")
	}
	got, err := keyA.openSecret(sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("same key: %v", err)
	}
}
