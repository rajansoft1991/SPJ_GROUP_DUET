package auth

// Key rotation against a real, throwaway PostgreSQL database with one synthetic user. It records how
// sign-in behaves today; it does not change it. It needs TEST_DATABASE_URL and is skipped without it.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/config"
	"spjerp/internal/db"
)

func rotationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func rotationDBService(pool *pgxpool.Pool, jwtKey string) *Service {
	return NewService(pool, config.Config{
		JWTSecret:  []byte(jwtKey),
		MFAKey:     []byte("dummy-mfa-key-0123456789abcdefgh"),
		AccessTTL:  time.Minute,
		RefreshTTL: time.Hour,
	}, nil)
}

// status sends the access token to a page behind Authenticate and returns the HTTP status.
func status(svc *Service, access string) int {
	h := svc.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	r := httptest.NewRequest(http.MethodGet, "/me", nil)
	r.Header.Set("Authorization", "Bearer "+access)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

// Routine rotation of JWT_SECRET refuses old access tokens, but a session that was not revoked
// continues: its refresh token gets a new access token signed with the new key. Only an explicit
// revocation ends the session.
func TestJWTSecretRotationKeepsUnrevokedSessions(t *testing.T) {
	pool := rotationPool(t)
	ctx := context.Background()
	uid := uuid.New()
	email := "rotation-" + uid.String() + "@example.test"
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic rotation user', 'not-a-real-hash')`,
		uid, email); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, uid) })

	oldSvc := rotationDBService(pool, "dummy-old-jwt-key-0123456789abcdefghij")
	newSvc := rotationDBService(pool, "dummy-new-jwt-key-9876543210zyxwvutsrq")
	meta := ClientMeta{IP: "127.0.0.1", UserAgent: "rotation test"}

	before, err := oldSvc.createSession(ctx, uid, meta)
	if err != nil {
		t.Fatal(err)
	}
	if got := status(oldSvc, before.Access); got != http.StatusOK {
		t.Fatalf("before rotation the access token got %d", got)
	}

	// 1. After rotation the old access token is refused.
	if got := status(newSvc, before.Access); got != http.StatusUnauthorized {
		t.Fatalf("old access token after rotation got %d, want 401", got)
	}

	// 2. The same session's refresh token still works and yields a valid access token under the new key.
	after, err := newSvc.Refresh(ctx, before.Refresh, meta)
	if err != nil {
		t.Fatalf("unrevoked session could not refresh after rotation: %v", err)
	}
	if after.SessionID != before.SessionID {
		t.Fatalf("refresh started a different session")
	}
	if got := status(newSvc, after.Access); got != http.StatusOK {
		t.Fatalf("new access token after rotation got %d, want 200", got)
	}

	// 3. Explicit revocation ends the session: its access token and its refresh token are both refused.
	if _, err := newSvc.RevokeSession(ctx, &Principal{UserID: uid, SessionID: after.SessionID}, after.SessionID, meta); err != nil {
		t.Fatal(err)
	}
	if got := status(newSvc, after.Access); got != http.StatusUnauthorized {
		t.Fatalf("access token of a revoked session got %d, want 401", got)
	}
	if _, err := newSvc.Refresh(ctx, after.Refresh, meta); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("refresh of a revoked session: %v, want ErrInvalidToken", err)
	}
}
