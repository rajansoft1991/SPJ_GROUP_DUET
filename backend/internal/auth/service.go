// Package auth handles sign-in, sessions, and the forgot / reset / change password flows.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/config"
	"spjerp/internal/db"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrLocked             = errors.New("account locked")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrWrongPassword      = errors.New("current password is wrong")
	ErrPasswordReused     = errors.New("password used recently")
)

// PolicyError lists the password rules that were not met.
type PolicyError struct{ Problems []string }

func (e *PolicyError) Error() string { return strings.Join(e.Problems, " ") }

const (
	maxFailedLogins    = 5
	lockDuration       = 15 * time.Minute
	resetTokenTTL      = 30 * time.Minute
	inviteTokenTTL     = 72 * time.Hour
	resetRequestsPerHr = 3
	refreshGraceWindow = 30 * time.Second // parallel tabs may present the just-rotated token
)

type Service struct {
	pool *pgxpool.Pool
	cfg  config.Config
	mail Mailer
}

func NewService(pool *pgxpool.Pool, cfg config.Config, mail Mailer) *Service {
	return &Service{pool: pool, cfg: cfg, mail: mail}
}

// ClientMeta describes the caller for sessions and the audit log.
type ClientMeta struct {
	IP        string
	UserAgent string
}

// Tokens are the credentials handed to the browser as cookies. Refresh is empty when unchanged.
type Tokens struct {
	Access         string
	Refresh        string
	SessionID      uuid.UUID
	RefreshExpires time.Time
}

func normaliseEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// ---- Sign in, refresh, sign out ----

// LoginResult is a session, or, for a user with two-step sign-in, the challenge for the next step.
type LoginResult struct {
	Tokens     *Tokens
	MustChange bool
	Challenge  string
}

func (s *Service) Login(ctx context.Context, email, password string, meta ClientMeta) (*LoginResult, error) {
	email = normaliseEmail(email)
	var (
		id          uuid.UUID
		hash        string
		status      string
		lockedUntil *time.Time
		mustChange  bool
		mfaOn       bool
	)
	err := s.pool.QueryRow(ctx,
		`SELECT id, password_hash, status, locked_until, must_change_password, mfa_enabled_at IS NOT NULL
		   FROM users WHERE email = $1`, email).
		Scan(&id, &hash, &status, &lockedUntil, &mustChange, &mfaOn)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status == "disabled") {
		VerifyPassword(password, dummyHash)
		audit.Write(ctx, s.pool, audit.Entry{Action: "auth.login_failed", IP: meta.IP, UserAgent: meta.UserAgent,
			Details: map[string]any{"email": email, "reason": "unknown_or_disabled"}})
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if status == "locked" || (lockedUntil != nil && lockedUntil.After(time.Now())) {
		return nil, ErrLocked
	}

	if !VerifyPassword(password, hash) {
		var failed int
		err := s.pool.QueryRow(ctx,
			`UPDATE users
			    SET failed_logins = failed_logins + 1,
			        locked_until  = CASE WHEN failed_logins + 1 >= $2 THEN now() + $3::interval ELSE locked_until END
			  WHERE id = $1
			RETURNING failed_logins`, id, maxFailedLogins, lockDuration.String()).Scan(&failed)
		if err != nil {
			return nil, err
		}
		audit.Write(ctx, s.pool, audit.Entry{UserID: &id, Action: "auth.login_failed", IP: meta.IP, UserAgent: meta.UserAgent,
			Details: map[string]any{"failed_logins": failed}})
		if failed >= maxFailedLogins {
			return nil, ErrLocked
		}
		return nil, ErrInvalidCredentials
	}

	if mfaOn {
		// The password was right; the session waits for the code. Failed counts stay until then.
		tok, err := s.newChallenge(ctx, id, meta)
		if err != nil {
			return nil, err
		}
		audit.Write(ctx, s.pool, audit.Entry{UserID: &id, Action: "auth.mfa_challenge", IP: meta.IP, UserAgent: meta.UserAgent})
		return &LoginResult{Challenge: tok}, nil
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE users SET failed_logins = 0, locked_until = NULL, last_login_at = now() WHERE id = $1`, id); err != nil {
		return nil, err
	}
	tokens, err := s.createSession(ctx, id, meta)
	if err != nil {
		return nil, err
	}
	audit.Write(ctx, s.pool, audit.Entry{UserID: &id, Action: "auth.login", IP: meta.IP, UserAgent: meta.UserAgent,
		Entity: "session", EntityID: tokens.SessionID.String()})
	return &LoginResult{Tokens: tokens, MustChange: mustChange}, nil
}

func (s *Service) createSession(ctx context.Context, userID uuid.UUID, meta ClientMeta) (*Tokens, error) {
	sid, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	refresh, refreshHash, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	expires := time.Now().Add(min(s.cfg.RefreshTTL, 8*time.Hour))
	_, err = s.pool.Exec(ctx,
		`INSERT INTO sessions (id, user_id, refresh_hash, user_agent, ip, expires_at)
		 VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, '')::inet, $6)`,
		sid, userID, refreshHash, truncate(meta.UserAgent, 400), meta.IP, expires)
	if err != nil {
		return nil, err
	}
	access, err := s.issueAccess(userID, sid)
	if err != nil {
		return nil, err
	}
	return &Tokens{Access: access, Refresh: refresh, SessionID: sid, RefreshExpires: expires}, nil
}

// Refresh rotates the refresh token and issues a new access token.
func (s *Service) Refresh(ctx context.Context, refresh string, meta ClientMeta) (*Tokens, error) {
	if refresh == "" {
		return nil, ErrInvalidToken
	}
	h := hashToken(refresh)
	var (
		sid, uid uuid.UUID
		expires  time.Time
		revoked  *time.Time
		status   string
		idleSecs float64
	)
	err := s.pool.QueryRow(ctx,
		`SELECT s.id, s.user_id, LEAST(s.expires_at,s.created_at+interval '8 hours'), s.revoked_at, u.status,
		        extract(epoch FROM now() - s.last_used_at)::float8
		   FROM sessions s JOIN users u ON u.id = s.user_id
		  WHERE s.refresh_hash = $1`, h).Scan(&sid, &uid, &expires, &revoked, &status, &idleSecs)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.refreshWithPrevious(ctx, h, meta)
	}
	if err != nil {
		return nil, err
	}
	if revoked != nil || time.Now().After(expires) || status != "active" {
		return nil, ErrInvalidToken
	}
	if s.idleExpired(time.Duration(idleSecs * float64(time.Second))) {
		s.endIdle(ctx, uid, sid, meta)
		return nil, ErrInvalidToken
	}

	next, nextHash, err := newOpaqueToken()
	if err != nil {
		return nil, err
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE sessions
		    SET previous_hash = refresh_hash, refresh_hash = $2, rotated_at = now(), last_used_at = now(),
		        ip = COALESCE(NULLIF($4, '')::inet, ip)
		  WHERE id = $1 AND refresh_hash = $3 AND revoked_at IS NULL AND expires_at > now() AND created_at + interval '8 hours' > now()`,
		sid, nextHash, h, meta.IP)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 { // another request rotated it first
		return s.refreshWithPrevious(ctx, h, meta)
	}
	access, err := s.issueAccess(uid, sid)
	if err != nil {
		return nil, err
	}
	return &Tokens{Access: access, Refresh: next, SessionID: sid, RefreshExpires: expires}, nil
}

// refreshWithPrevious handles a token that was already rotated. Within a short grace window
// (parallel tabs) it issues an access token only; later, it is treated as theft and the session ends.
func (s *Service) refreshWithPrevious(ctx context.Context, h []byte, meta ClientMeta) (*Tokens, error) {
	var (
		sid, uid uuid.UUID
		rotated  *time.Time
		expires  time.Time
		revoked  *time.Time
	)
	err := s.pool.QueryRow(ctx,
		`SELECT s.id, s.user_id, s.rotated_at, LEAST(s.expires_at,s.created_at+interval '8 hours'), s.revoked_at FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.previous_hash = $1 AND u.status='active'`, h).
		Scan(&sid, &uid, &rotated, &expires, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	if revoked != nil || time.Now().After(expires) {
		return nil, ErrInvalidToken
	}
	if rotated != nil && time.Since(*rotated) <= refreshGraceWindow {
		access, err := s.issueAccess(uid, sid)
		if err != nil {
			return nil, err
		}
		return &Tokens{Access: access, SessionID: sid}, nil
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE id = $1`, sid); err != nil {
		return nil, err
	}
	audit.Write(ctx, s.pool, audit.Entry{UserID: &uid, Action: "auth.refresh_token_reuse", IP: meta.IP,
		UserAgent: meta.UserAgent, Entity: "session", EntityID: sid.String()})
	return nil, ErrInvalidToken
}

// Logout ends the session the browser holds. The refresh cookie names it; when that cookie is
// missing or names no live session, a valid access token ends its own session instead, so signing
// out works even after the refresh cookie was lost (DUET-FIX 12, F28 observation). Other sessions
// of the same user, on other devices, go on.
func (s *Service) Logout(ctx context.Context, refresh, access string, meta ClientMeta) {
	var uid, sid uuid.UUID
	err := pgx.ErrNoRows
	if refresh != "" {
		err = s.pool.QueryRow(ctx,
			`UPDATE sessions SET revoked_at = now()
			  WHERE refresh_hash = $1 AND revoked_at IS NULL RETURNING user_id, id`, hashToken(refresh)).Scan(&uid, &sid)
	}
	via := "refresh"
	if errors.Is(err, pgx.ErrNoRows) && access != "" {
		if u, sess, perr := s.parseAccess(access); perr == nil {
			err = s.pool.QueryRow(ctx,
				`UPDATE sessions SET revoked_at = now()
				  WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL RETURNING user_id, id`, sess, u).Scan(&uid, &sid)
			via = "access"
		}
	}
	if err == nil {
		audit.Write(ctx, s.pool, audit.Entry{UserID: &uid, Action: "auth.logout", IP: meta.IP,
			UserAgent: meta.UserAgent, Entity: "session", EntityID: sid.String(), Details: map[string]any{"via": via}})
	}
}

// ---- Forgot / reset password ----

// ForgotPassword emails a reset link when the address belongs to an active user.
// It returns nil either way, so the caller cannot learn which emails exist.
func (s *Service) ForgotPassword(ctx context.Context, email string, meta ClientMeta) error {
	email = normaliseEmail(email)
	var (
		uid    uuid.UUID
		name   string
		recent int
	)
	err := s.pool.QueryRow(ctx,
		`SELECT u.id, u.full_name,
		        (SELECT count(*) FROM password_reset_tokens t
		          WHERE t.user_id = u.id AND t.purpose = 'reset' AND t.created_at > now() - interval '1 hour')
		   FROM users u WHERE u.email = $1 AND u.status <> 'disabled'`, email).Scan(&uid, &name, &recent)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if recent >= resetRequestsPerHr {
		audit.Write(ctx, s.pool, audit.Entry{UserID: &uid, Action: "auth.password_reset_throttled", IP: meta.IP, UserAgent: meta.UserAgent})
		return nil
	}

	link, err := s.newResetLink(ctx, uid, "reset", resetTokenTTL, meta.IP)
	if err != nil {
		// Do not disclose whether the email matched an account on audit outage.
		if errors.Is(err, errLinkAudit) {
			return nil
		}
		return err
	}
	s.sendAsync(email, "Reset your SPJ GROUP ERP password", fmt.Sprintf(
		"Hello %s,\n\nWe received a request to reset your SPJ GROUP ERP password.\n"+
			"Open this link within 30 minutes to choose a new password:\n\n%s\n\n"+
			"If you did not ask for this, you can ignore this email; your password stays the same.\n", name, link))
	return nil
}

// NewInviteLink creates a 72-hour link a new user opens to set their first password.
func (s *Service) NewInviteLink(ctx context.Context, userID uuid.UUID) (string, error) {
	return s.newResetLink(ctx, userID, "invite", inviteTokenTTL, "")
}

var errLinkAudit = errors.New("access link audit unavailable")

func (s *Service) newResetLink(ctx context.Context, uid uuid.UUID, purpose string, ttl time.Duration, ip string) (string, error) {
	tok, h, err := newOpaqueToken()
	if err != nil {
		return "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO password_reset_tokens (id,user_id,token_hash,purpose,requested_ip,expires_at)
 VALUES ($1,$2,$3,$4,NULLIF($5,'')::inet,$6)`, id, uid, h, purpose, ip, time.Now().Add(ttl)); err != nil {
			return err
		}
		e := audit.Entry{UserID: &uid, Action: "auth.password_reset_requested", IP: ip, Entity: "user", EntityID: uid.String()}
		if actor := FromContext(ctx); actor != nil {
			e.UserID = &actor.UserID
			e.Action = "auth.access_link_requested"
			e.Details = map[string]any{"kind": purpose}
		}
		if err := audit.Record(ctx, tx, e); err != nil {
			return fmt.Errorf("%w: %w", errLinkAudit, err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return s.cfg.AppBaseURL + "/reset-password?token=" + tok, nil
}

// VerifyResetToken checks a link before the form is shown; it returns the purpose and a masked email.
func (s *Service) VerifyResetToken(ctx context.Context, tok string) (purpose, maskedEmail string, err error) {
	var email string
	err = s.pool.QueryRow(ctx,
		`SELECT t.purpose, u.email
		   FROM password_reset_tokens t JOIN users u ON u.id = t.user_id
		  WHERE t.token_hash = $1 AND t.used_at IS NULL AND t.expires_at > now() AND u.status <> 'disabled'`,
		hashToken(tok)).Scan(&purpose, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrInvalidToken
	}
	return purpose, maskEmail(email), err
}

// ResetPassword sets a new password from a reset or invite link, then ends every session.
func (s *Service) ResetPassword(ctx context.Context, tok, newPassword string, meta ClientMeta) error {
	var (
		uid     uuid.UUID
		email   string
		name    string
		purpose string
		tokenID uuid.UUID
		current string
	)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx,
			`SELECT t.id, t.purpose, u.id, u.email, u.full_name, u.password_hash
			   FROM password_reset_tokens t JOIN users u ON u.id = t.user_id
			  WHERE t.token_hash = $1 AND t.used_at IS NULL AND t.expires_at > now() AND u.status <> 'disabled'
			    FOR UPDATE OF t`, hashToken(tok)).Scan(&tokenID, &purpose, &uid, &email, &name, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidToken
		}
		if err != nil {
			return err
		}
		if p := PolicyProblems(newPassword, email); len(p) > 0 {
			return &PolicyError{Problems: p}
		}
		if err := checkHistory(ctx, tx, uid, current, newPassword); err != nil {
			return err
		}
		if err := setPassword(ctx, tx, uid, current, newPassword); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE password_reset_tokens SET used_at = now() WHERE user_id = $1 AND used_at IS NULL`, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
			return err
		}
		audit.Write(ctx, tx, audit.Entry{UserID: &uid, Action: "auth.password_reset", IP: meta.IP, UserAgent: meta.UserAgent,
			Details: map[string]any{"purpose": purpose}})
		return nil
	})
	if err != nil {
		return err
	}
	s.sendAsync(email, "Your SPJ GROUP ERP password was changed", fmt.Sprintf(
		"Hello %s,\n\nThe password for your SPJ GROUP ERP account was just set using an emailed link, "+
			"and every device was signed out.\n\nIf this was not you, contact your administrator at once.\n", name))
	return nil
}

// ChangePassword changes the signed-in user's password and signs out their other devices.
func (s *Service) ChangePassword(ctx context.Context, p *Principal, currentPassword, newPassword string, meta ClientMeta) error {
	var current string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1 FOR UPDATE`, p.UserID).Scan(&current); err != nil {
			return err
		}
		if !VerifyPassword(currentPassword, current) {
			audit.Write(ctx, tx, audit.Entry{UserID: &p.UserID, Action: "auth.password_change_failed", IP: meta.IP, UserAgent: meta.UserAgent})
			return ErrWrongPassword
		}
		if problems := PolicyProblems(newPassword, p.Email); len(problems) > 0 {
			return &PolicyError{Problems: problems}
		}
		if err := checkHistory(ctx, tx, p.UserID, current, newPassword); err != nil {
			return err
		}
		if err := setPassword(ctx, tx, p.UserID, current, newPassword); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL`,
			p.UserID, p.SessionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE password_reset_tokens SET used_at = now() WHERE user_id = $1 AND used_at IS NULL`, p.UserID); err != nil {
			return err
		}
		audit.Write(ctx, tx, audit.Entry{UserID: &p.UserID, Action: "auth.password_changed", IP: meta.IP, UserAgent: meta.UserAgent})
		return nil
	})
	if err != nil {
		return err
	}
	s.sendAsync(p.Email, "Your SPJ GROUP ERP password was changed", fmt.Sprintf(
		"Hello %s,\n\nYour SPJ GROUP ERP password was just changed, and your other devices were signed out.\n\n"+
			"If this was not you, reset your password and contact your administrator at once.\n", p.FullName))
	return nil
}

// checkHistory refuses the current password and the ones before it.
func checkHistory(ctx context.Context, tx pgx.Tx, uid uuid.UUID, current, candidate string) error {
	if VerifyPassword(candidate, current) {
		return ErrPasswordReused
	}
	rows, err := tx.Query(ctx,
		`SELECT password_hash FROM password_history WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2`,
		uid, PasswordHistory-1)
	if err != nil {
		return err
	}
	hashes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, h := range hashes {
		if VerifyPassword(candidate, h) {
			return ErrPasswordReused
		}
	}
	return nil
}

func setPassword(ctx context.Context, tx pgx.Tx, uid uuid.UUID, oldHash, newPassword string) error {
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO password_history (user_id, password_hash) VALUES ($1, $2)`, uid, oldHash); err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`UPDATE users SET password_hash = $2, password_changed_at = now(), must_change_password = false,
		        failed_logins = 0, locked_until = NULL, updated_at = now()
		  WHERE id = $1`, uid, newHash)
	return err
}

// ---- Profile, preferences and sessions ----

type Profile struct {
	ID                 uuid.UUID       `json:"id"`
	Email              string          `json:"email"`
	FullName           string          `json:"fullName"`
	Phone              *string         `json:"phone"`
	IsSuperAdmin       bool            `json:"isSuperAdmin"`
	MustChangePassword bool            `json:"mustChangePassword"`
	PasswordChangedAt  time.Time       `json:"passwordChangedAt"`
	LastLoginAt        *time.Time      `json:"lastLoginAt"`
	DefaultCompanyID   *uuid.UUID      `json:"defaultCompanyId"`
	Preferences        json.RawMessage `json:"preferences"`
	MFAEnabled         bool            `json:"mfaEnabled"`
	MFARequired        bool            `json:"mfaRequired"`
	MFASetupRequired   bool            `json:"mfaSetupRequired"`
}

func (s *Service) Profile(ctx context.Context, uid uuid.UUID) (*Profile, error) {
	var p Profile
	err := s.pool.QueryRow(ctx,
		`SELECT id, email, full_name, phone, is_super_admin, must_change_password, password_changed_at,
		        last_login_at, default_company_id, preferences, mfa_enabled_at IS NOT NULL, `+s.mfaRequiredSQL()+`
		   FROM users u WHERE id = $1`, uid).
		Scan(&p.ID, &p.Email, &p.FullName, &p.Phone, &p.IsSuperAdmin, &p.MustChangePassword,
			&p.PasswordChangedAt, &p.LastLoginAt, &p.DefaultCompanyID, &p.Preferences, &p.MFAEnabled, &p.MFARequired)
	p.MFASetupRequired = p.MFARequired && !p.MFAEnabled
	return &p, err
}

// Preferences are the user's UI settings, kept on the server so they follow the user across devices.
type Preferences struct {
	Theme            string `json:"theme"`  // light | dark | system
	Accent           string `json:"accent"` // blue | indigo | violet | emerald | teal | rose | orange | slate
	Layout           string `json:"layout"` // vertical | horizontal
	SidebarCollapsed bool   `json:"sidebarCollapsed"`
	Density          string `json:"density"` // comfortable | compact
	Radius           string `json:"radius"`  // none | small | medium | large
}

var allowedPrefs = map[string][]string{
	"theme":   {"light", "dark", "system"},
	"accent":  {"blue", "indigo", "violet", "emerald", "teal", "rose", "orange", "slate"},
	"layout":  {"vertical", "horizontal"},
	"density": {"comfortable", "compact"},
	"radius":  {"none", "small", "medium", "large"},
}

func (p Preferences) Validate() error {
	vals := map[string]string{"theme": p.Theme, "accent": p.Accent, "layout": p.Layout, "density": p.Density, "radius": p.Radius}
	for k, v := range vals {
		ok := false
		for _, a := range allowedPrefs[k] {
			if v == a {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("%s: %q is not allowed", k, v)
		}
	}
	return nil
}

func (s *Service) SavePreferences(ctx context.Context, uid uuid.UUID, p Preferences) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE users SET preferences = $2, updated_at = now() WHERE id = $1`, uid, b)
	return err
}

type SessionInfo struct {
	ID         uuid.UUID `json:"id"`
	UserAgent  *string   `json:"userAgent"`
	IP         *string   `json:"ip"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	Current    bool      `json:"current"`
}

func (s *Service) Sessions(ctx context.Context, p *Principal) ([]SessionInfo, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, user_agent, host(ip), created_at, last_used_at
		   FROM sessions
		  WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now()
		  ORDER BY last_used_at DESC`, p.UserID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SessionInfo, error) {
		var si SessionInfo
		err := r.Scan(&si.ID, &si.UserAgent, &si.IP, &si.CreatedAt, &si.LastUsedAt)
		si.Current = si.ID == p.SessionID
		return si, err
	})
	return list, err
}

func (s *Service) RevokeSession(ctx context.Context, p *Principal, sid uuid.UUID, meta ClientMeta) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE sessions SET revoked_at = now() WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL`, sid, p.UserID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() > 0 {
		audit.Write(ctx, s.pool, audit.Entry{UserID: &p.UserID, Action: "auth.session_revoked", IP: meta.IP,
			UserAgent: meta.UserAgent, Entity: "session", EntityID: sid.String()})
	}
	return tag.RowsAffected() > 0, nil
}

func maskEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok {
		return "***"
	}
	if len(local) <= 2 {
		return local[:1] + "***@" + domain
	}
	return local[:2] + "***@" + domain
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Only authenticated activity touches this clock. It cannot reopen refresh grace.
const activityTouch = time.Second

// idleExpired is whether a session left this long without a request has passed the idle limit.
func (s *Service) idleExpired(idle time.Duration) bool {
	return s.cfg.IdleTimeout > 0 && idle >= min(s.cfg.IdleTimeout, 15*time.Minute)
}

// endIdle ends a session that passed the idle limit, so neither its access token nor its refresh
// token works again, and records it once.
func (s *Service) endIdle(ctx context.Context, uid, sid uuid.UUID, meta ClientMeta) {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, sid)
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	audit.Write(ctx, s.pool, audit.Entry{UserID: &uid, Action: "auth.session_idle_timeout", IP: meta.IP,
		UserAgent: meta.UserAgent, Entity: "session", EntityID: sid.String(),
		Details: map[string]any{"idleLimitMinutes": int(s.cfg.IdleTimeout.Minutes())}})
}

// SuperAdminEmails lists the active super admins, who get security alerts (B05 F27).
func (s *Service) SuperAdminEmails(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT email FROM users WHERE is_super_admin AND status = 'active' ORDER BY email`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
