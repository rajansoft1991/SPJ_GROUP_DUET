package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Account administration used by the admin API: invitations, admin-sent links and sign-in status.

var ErrTooManyLinks = errors.New("too many links sent recently")

// NormaliseEmail trims and lower-cases an address the same way sign-in does.
func NormaliseEmail(e string) string { return normaliseEmail(e) }

// ValidEmail is a light syntax check; delivery proves the rest.
func ValidEmail(e string) bool { return validEmail(e) }

// CreateInvitedUser adds a user who has no usable password yet. They choose one from the
// invitation link, so nobody else ever knows it.
func CreateInvitedUser(ctx context.Context, tx pgx.Tx, email, fullName string) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return uuid.Nil, err
	}
	hash, err := HashPassword(base64.RawURLEncoding.EncodeToString(secret))
	if err != nil {
		return uuid.Nil, err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`,
		id, normaliseEmail(email), strings.TrimSpace(fullName), hash)
	return id, err
}

// SendAccessLink emails a user a link to set their password: an invitation (72 hours) when they
// have never signed in, otherwise a reset link (30 minutes). It returns which one was sent.
func (s *Service) SendAccessLink(ctx context.Context, uid uuid.UUID, sentBy, companyName string) (string, error) {
	var (
		email, name string
		neverIn     bool
		recent      int
	)
	err := s.pool.QueryRow(ctx,
		`SELECT u.email, u.full_name, u.last_login_at IS NULL,
		        (SELECT count(*) FROM password_reset_tokens t
		          WHERE t.user_id = u.id AND t.created_at > now() - interval '1 hour')
		   FROM users u WHERE u.id = $1 AND u.status <> 'disabled'`, uid).Scan(&email, &name, &neverIn, &recent)
	if err != nil {
		return "", err
	}
	if recent >= resetRequestsPerHr {
		return "", ErrTooManyLinks
	}
	if neverIn {
		link, err := s.NewInviteLink(ctx, uid)
		if err != nil {
			return "", err
		}
		s.sendInvite(email, name, sentBy, companyName, link)
		return "invite", nil
	}
	link, err := s.newResetLink(ctx, uid, "reset", resetTokenTTL, "")
	if err != nil {
		return "", err
	}
	s.sendAsync(email, "Set a new SPJ GROUP ERP password", fmt.Sprintf(
		"Hello %s,\n\n%s asked SPJ GROUP ERP to send you a link to set a new password.\n"+
			"Open it within 30 minutes:\n\n%s\n\n"+
			"Your current password keeps working until you choose a new one.\n", name, sentBy, link))
	return "reset", nil
}

// SendInvite emails a newly created user their invitation link.
func (s *Service) SendInvite(ctx context.Context, uid uuid.UUID, sentBy, companyName string) error {
	var email, name string
	if err := s.pool.QueryRow(ctx, `SELECT email, full_name FROM users WHERE id = $1`, uid).Scan(&email, &name); err != nil {
		return err
	}
	link, err := s.NewInviteLink(ctx, uid)
	if err != nil {
		return err
	}
	s.sendInvite(email, name, sentBy, companyName, link)
	return nil
}

func (s *Service) sendInvite(email, name, sentBy, companyName, link string) {
	s.sendAsync(email, "You have been invited to SPJ GROUP ERP", fmt.Sprintf(
		"Hello %s,\n\n%s gave you access to %s in SPJ GROUP ERP.\n"+
			"Open this link within 72 hours to choose your password and sign in:\n\n%s\n", name, sentBy, companyName, link))
}

// SetStatus turns sign-in on or off. Disabling also ends every session at once.
func (s *Service) SetStatus(ctx context.Context, tx pgx.Tx, uid uuid.UUID, status string) error {
	if status != "active" && status != "disabled" {
		return fmt.Errorf("status %q is not allowed", status)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE users SET status = $2, failed_logins = 0, locked_until = NULL, updated_at = now() WHERE id = $1`,
		uid, status); err != nil {
		return err
	}
	if status == "disabled" {
		_, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, uid)
		return err
	}
	return nil
}
