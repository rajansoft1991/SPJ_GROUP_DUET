package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/audit"
	"spjerp/internal/db"
)

// Two-step sign-in. After a correct password, a user with an authenticator app gets a short-lived
// challenge instead of a session, and signs in by sending a code from the app or a recovery code.

var (
	ErrMFACode        = errors.New("the code is not correct")
	ErrMFAChallenge   = errors.New("the sign-in step has expired")
	ErrMFANotStarted  = errors.New("two-step sign-in setup was not started")
	ErrMFAAlreadyOn   = errors.New("two-step sign-in is already on")
	ErrMFAOff         = errors.New("two-step sign-in is off")
	ErrMFARequired    = errors.New("two-step sign-in is required for this account")
	ErrMFACodesNeeded = errors.New("recovery codes are needed")
)

const (
	mfaChallengeTTL   = 5 * time.Minute
	mfaMaxAttempts    = 5
	recoveryCodeCount = 10
)

// ---- Secret encryption ----

func (s *Service) sealSecret(plain []byte) ([]byte, error) {
	return s.sealWith(plain, "spj-mfa-v1")
}

func (s *Service) openSecret(sealed []byte) ([]byte, error) {
	return s.openWith(sealed, "spj-mfa-v1")
}

// SealChannelSecret seals a company email, SMS or WhatsApp secret. The AAD is distinct from
// two-step sign-in, so a sealed MFA secret cannot be opened as a channel secret.
func (s *Service) SealChannelSecret(plain []byte) ([]byte, error) {
	return s.sealWith(plain, "spj-channel-v1")
}

// OpenChannelSecret opens a secret sealed by SealChannelSecret.
func (s *Service) OpenChannelSecret(sealed []byte) ([]byte, error) {
	return s.openWith(sealed, "spj-channel-v1")
}

func (s *Service) sealWith(plain []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(s.cfg.MFAKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, []byte(aad)), nil
}

func (s *Service) openWith(sealed []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(s.cfg.MFAKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("sealed secret too short")
	}
	n := gcm.NonceSize()
	return gcm.Open(nil, sealed[:n], sealed[n:], []byte(aad))
}

// ---- Recovery codes ----

const recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no 0/o, 1/l/i

func newRecoveryCode() (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, 0, 11)
	for i, c := range b {
		if i == 5 {
			out = append(out, '-')
		}
		out = append(out, recoveryAlphabet[int(c)%len(recoveryAlphabet)])
	}
	return string(out), nil
}

func normaliseRecovery(code string) string {
	return strings.ToLower(normaliseOTP(code))
}

// replaceRecoveryCodes deletes the old codes and returns ten new ones, shown once.
func replaceRecoveryCodes(ctx context.Context, tx pgx.Tx, uid uuid.UUID) ([]string, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id = $1`, uid); err != nil {
		return nil, err
	}
	codes := make([]string, 0, recoveryCodeCount)
	for len(codes) < recoveryCodeCount {
		c, err := newRecoveryCode()
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mfa_recovery_codes (user_id, code_hash) VALUES ($1, $2)`,
			uid, hashToken(normaliseRecovery(c))); err != nil {
			return nil, err
		}
		codes = append(codes, c)
	}
	return codes, nil
}

// ---- Checking a code ----

// checkSecondFactor accepts a code from the app (each step only once) or an unused recovery code.
// It runs inside tx with the user row locked, and reports which kind matched.
func (s *Service) checkSecondFactor(ctx context.Context, tx pgx.Tx, uid uuid.UUID, code string) (string, error) {
	var (
		sealed   []byte
		lastStep *int64
	)
	if err := tx.QueryRow(ctx,
		`SELECT mfa_secret, mfa_last_step FROM users WHERE id = $1 AND mfa_enabled_at IS NOT NULL FOR UPDATE`, uid).
		Scan(&sealed, &lastStep); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrMFAOff
		}
		return "", err
	}
	code = strings.TrimSpace(code)
	if otp := normaliseOTP(code); len(otp) == totpDigits && strings.Trim(otp, "0123456789") == "" {
		secret, err := s.openSecret(sealed)
		if err != nil {
			return "", err
		}
		step := matchTOTP(secret, otp, time.Now())
		if step < 0 || (lastStep != nil && step <= *lastStep) {
			return "", ErrMFACode
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET mfa_last_step = $2 WHERE id = $1`, uid, step); err != nil {
			return "", err
		}
		return "totp", nil
	}
	tag, err := tx.Exec(ctx,
		`UPDATE mfa_recovery_codes SET used_at = now()
		  WHERE id = (SELECT id FROM mfa_recovery_codes
		               WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL LIMIT 1)`,
		uid, hashToken(normaliseRecovery(code)))
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", ErrMFACode
	}
	return "recovery", nil
}

// ---- Sign-in step ----

// newChallenge starts the second step after a correct password.
func (s *Service) newChallenge(ctx context.Context, uid uuid.UUID, meta ClientMeta) (string, error) {
	tok, h, err := newOpaqueToken()
	if err != nil {
		return "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	// Only the newest challenge counts.
	if _, err := s.pool.Exec(ctx,
		`UPDATE mfa_challenges SET used_at = now() WHERE user_id = $1 AND used_at IS NULL`, uid); err != nil {
		return "", err
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO mfa_challenges (id, user_id, token_hash, ip, expires_at)
		 VALUES ($1, $2, $3, NULLIF($4, '')::inet, $5)`, id, uid, h, meta.IP, time.Now().Add(mfaChallengeTTL))
	return tok, err
}

// VerifyMFA finishes a sign-in with a code. A wrong code counts towards the account lock too.
func (s *Service) VerifyMFA(ctx context.Context, challenge, code string, meta ClientMeta) (*Tokens, bool, error) {
	if challenge == "" {
		return nil, false, ErrMFAChallenge
	}
	var (
		cid        uuid.UUID
		uid        uuid.UUID
		kind       string
		mustChange bool
		email      string
		name       string
		left       int
	)
	codeErr := error(nil)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var attempts int
		var status string
		var lockedUntil *time.Time
		err := tx.QueryRow(ctx,
			`SELECT c.id, c.user_id, c.attempts, u.status, u.locked_until, u.must_change_password, u.email, u.full_name
			   FROM mfa_challenges c JOIN users u ON u.id = c.user_id
			  WHERE c.token_hash = $1 AND c.used_at IS NULL AND c.expires_at > now()
			    FOR UPDATE OF c`, hashToken(challenge)).
			Scan(&cid, &uid, &attempts, &status, &lockedUntil, &mustChange, &email, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMFAChallenge
		}
		if err != nil {
			return err
		}
		if status != "active" {
			return ErrMFAChallenge
		}
		if lockedUntil != nil && lockedUntil.After(time.Now()) {
			return ErrLocked
		}
		kind, err = s.checkSecondFactor(ctx, tx, uid, code)
		if errors.Is(err, ErrMFACode) {
			codeErr = err
			attempts++
			used := "NULL"
			if attempts >= mfaMaxAttempts {
				used = "now()"
			}
			if _, err := tx.Exec(ctx, `UPDATE mfa_challenges SET attempts = $2, used_at = `+used+` WHERE id = $1`, cid, attempts); err != nil {
				return err
			}
			var failed int
			if err := tx.QueryRow(ctx,
				`UPDATE users
				    SET failed_logins = failed_logins + 1,
				        locked_until  = CASE WHEN failed_logins + 1 >= $2 THEN now() + $3::interval ELSE locked_until END
				  WHERE id = $1 RETURNING failed_logins`, uid, maxFailedLogins, lockDuration.String()).Scan(&failed); err != nil {
				return err
			}
			audit.Write(ctx, tx, audit.Entry{UserID: &uid, Action: "auth.mfa_failed", IP: meta.IP, UserAgent: meta.UserAgent,
				Details: map[string]any{"attempt": attempts, "failed_logins": failed}})
			if failed >= maxFailedLogins {
				codeErr = ErrLocked
			} else if attempts >= mfaMaxAttempts {
				codeErr = ErrMFAChallenge
			}
			return nil // keep the counters
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mfa_challenges SET used_at = now() WHERE id = $1`, cid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE users SET failed_logins = 0, locked_until = NULL, last_login_at = now() WHERE id = $1`, uid); err != nil {
			return err
		}
		if kind == "recovery" {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM mfa_recovery_codes WHERE user_id = $1 AND used_at IS NULL`, uid).Scan(&left)
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	if codeErr != nil {
		return nil, false, codeErr
	}
	tokens, err := s.createSession(ctx, uid, meta)
	if err != nil {
		return nil, false, err
	}
	audit.Write(ctx, s.pool, audit.Entry{UserID: &uid, Action: "auth.login", IP: meta.IP, UserAgent: meta.UserAgent,
		Entity: "session", EntityID: tokens.SessionID.String(), Details: map[string]any{"mfa": kind}})
	if kind == "recovery" {
		s.sendAsync(email, "A recovery code was used for SPJ_GROUP_DUET", fmt.Sprintf(
			"Hello %s,\n\nYou just signed in with one of your recovery codes. %d codes are left.\n"+
				"If you have lost your phone, set up two-step sign-in again from My account.\n\n"+
				"If this was not you, contact your administrator at once.\n", name, left))
	}
	return tokens, mustChange, nil
}

// ---- The user's own settings ----

type MFAStatus struct {
	Enabled           bool       `json:"enabled"`
	EnabledAt         *time.Time `json:"enabledAt"`
	Required          bool       `json:"required"`
	RecoveryCodesLeft int        `json:"recoveryCodesLeft"`
}

func (s *Service) MFAStatus(ctx context.Context, uid uuid.UUID) (*MFAStatus, error) {
	var st MFAStatus
	err := s.pool.QueryRow(ctx,
		`SELECT mfa_enabled_at, `+s.mfaRequiredSQL()+`,
		        (SELECT count(*) FROM mfa_recovery_codes c WHERE c.user_id = u.id AND c.used_at IS NULL)
		   FROM users u WHERE id = $1`, uid).Scan(&st.EnabledAt, &st.Required, &st.RecoveryCodesLeft)
	st.Enabled = st.EnabledAt != nil
	return &st, err
}

// MFASetup is what the user's app needs: a QR code link and the same secret to type by hand.
type MFASetup struct {
	Secret     string `json:"secret"`
	OtpauthURL string `json:"otpauthUrl"`
	Account    string `json:"account"`
}

// confirmPassword checks the password again before a security change.
func (s *Service) confirmPassword(ctx context.Context, tx pgx.Tx, p *Principal, password string, meta ClientMeta) error {
	var hash string
	if err := tx.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1 FOR UPDATE`, p.UserID).Scan(&hash); err != nil {
		return err
	}
	if !VerifyPassword(password, hash) {
		audit.Write(ctx, s.pool, audit.Entry{UserID: &p.UserID, Action: "auth.mfa_password_failed", IP: meta.IP, UserAgent: meta.UserAgent})
		return ErrWrongPassword
	}
	return nil
}

// BeginMFASetup makes a new secret and keeps it aside until the user proves the app has it.
func (s *Service) BeginMFASetup(ctx context.Context, p *Principal, password string, meta ClientMeta) (*MFASetup, error) {
	var setup *MFASetup
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.confirmPassword(ctx, tx, p, password, meta); err != nil {
			return err
		}
		var on bool
		if err := tx.QueryRow(ctx, `SELECT mfa_enabled_at IS NOT NULL FROM users WHERE id = $1`, p.UserID).Scan(&on); err != nil {
			return err
		}
		if on {
			return ErrMFAAlreadyOn
		}
		secret, err := newTOTPSecret()
		if err != nil {
			return err
		}
		sealed, err := s.sealSecret(secret)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET mfa_pending_secret = $2, updated_at = now() WHERE id = $1`, p.UserID, sealed); err != nil {
			return err
		}
		setup = &MFASetup{Secret: groupSecret(secret), OtpauthURL: otpauthURL(secret, p.Email), Account: p.Email}
		return nil
	})
	return setup, err
}

// EnableMFA turns two-step sign-in on once the code from the app matches, signs out the user's
// other devices, and returns ten recovery codes that are shown only this once.
func (s *Service) EnableMFA(ctx context.Context, p *Principal, code string, meta ClientMeta) ([]string, error) {
	var codes []string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var pending []byte
		var on bool
		if err := tx.QueryRow(ctx,
			`SELECT mfa_pending_secret, mfa_enabled_at IS NOT NULL FROM users WHERE id = $1 FOR UPDATE`, p.UserID).
			Scan(&pending, &on); err != nil {
			return err
		}
		if on {
			return ErrMFAAlreadyOn
		}
		if pending == nil {
			return ErrMFANotStarted
		}
		secret, err := s.openSecret(pending)
		if err != nil {
			return err
		}
		step := matchTOTP(secret, code, time.Now())
		if step < 0 {
			return ErrMFACode
		}
		if _, err := tx.Exec(ctx,
			`UPDATE users SET mfa_secret = mfa_pending_secret, mfa_pending_secret = NULL, mfa_enabled_at = now(),
			        mfa_last_step = $2, updated_at = now()
			  WHERE id = $1`, p.UserID, step); err != nil {
			return err
		}
		if codes, err = replaceRecoveryCodes(ctx, tx, p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL`,
			p.UserID, p.SessionID); err != nil {
			return err
		}
		audit.Write(ctx, tx, audit.Entry{UserID: &p.UserID, Action: "auth.mfa_enabled", IP: meta.IP, UserAgent: meta.UserAgent})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.sendAsync(p.Email, "Two-step sign-in is on for SPJ_GROUP_DUET", fmt.Sprintf(
		"Hello %s,\n\nTwo-step sign-in was just turned on for your account. From now on you will enter a code "+
			"from your authenticator app after your password. Your other devices were signed out.\n\n"+
			"If this was not you, contact your administrator at once.\n", p.FullName))
	return codes, nil
}

// DisableMFA turns it off with the password and a current code. Not allowed when required.
func (s *Service) DisableMFA(ctx context.Context, p *Principal, password, code string, meta ClientMeta) error {
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.confirmPassword(ctx, tx, p, password, meta); err != nil {
			return err
		}
		var required bool
		if err := tx.QueryRow(ctx, `SELECT `+s.mfaRequiredSQL()+` FROM users u WHERE u.id = $1`, p.UserID).Scan(&required); err != nil {
			return err
		}
		if required {
			return ErrMFARequired
		}
		if _, err := s.checkSecondFactor(ctx, tx, p.UserID, code); err != nil {
			return err
		}
		if err := clearMFA(ctx, tx, p.UserID); err != nil {
			return err
		}
		audit.Write(ctx, tx, audit.Entry{UserID: &p.UserID, Action: "auth.mfa_disabled", IP: meta.IP, UserAgent: meta.UserAgent})
		return nil
	})
	if err != nil {
		return err
	}
	s.sendAsync(p.Email, "Two-step sign-in is off for SPJ_GROUP_DUET", fmt.Sprintf(
		"Hello %s,\n\nTwo-step sign-in was just turned off for your account. Only your password is needed now.\n\n"+
			"If this was not you, reset your password and contact your administrator at once.\n", p.FullName))
	return nil
}

// NewRecoveryCodes replaces the recovery codes, with the password and a current code.
func (s *Service) NewRecoveryCodes(ctx context.Context, p *Principal, password, code string, meta ClientMeta) ([]string, error) {
	var codes []string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.confirmPassword(ctx, tx, p, password, meta); err != nil {
			return err
		}
		if _, err := s.checkSecondFactor(ctx, tx, p.UserID, code); err != nil {
			return err
		}
		var err error
		if codes, err = replaceRecoveryCodes(ctx, tx, p.UserID); err != nil {
			return err
		}
		audit.Write(ctx, tx, audit.Entry{UserID: &p.UserID, Action: "auth.mfa_recovery_codes_replaced", IP: meta.IP, UserAgent: meta.UserAgent})
		return nil
	})
	return codes, err
}

func clearMFA(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	if _, err := tx.Exec(ctx,
		`UPDATE users SET mfa_secret = NULL, mfa_pending_secret = NULL, mfa_enabled_at = NULL, mfa_last_step = NULL,
		        updated_at = now()
		  WHERE id = $1`, uid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mfa_recovery_codes WHERE user_id = $1`, uid); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE mfa_challenges SET used_at = now() WHERE user_id = $1 AND used_at IS NULL`, uid)
	return err
}

// ---- Administration ----

// adminSQL is true for a privileged user (aliased u), the users the owner made two-step sign-in
// compulsory for (B05 decision 2, 2026-12-17): a super admin, or someone holding today a Group
// Admin or Company Admin role, or a role that can change users or roles, approve payments,
// journals, bank or period entries, change payroll, or change employee records.
const privilegedAction = `(
 (res.code IN ('admin.user','admin.role','hr.employee','payroll.run','payroll.payslip')
  AND ac.code IN ('CREATE','EDIT','DELETE','APPROVE','IMPORT'))
 OR (res.code IN ('finance.payment','finance.journal','finance.bank','finance.period') AND ac.code='APPROVE')
)`

// Apply the same privilege test to direct exceptions. A dormant exception
// conservatively retains MFA until an administrator has reviewed it.
const adminSQL = `(u.is_super_admin OR EXISTS (
 SELECT 1 FROM role_assignments a JOIN roles r ON r.id=a.role_id
 WHERE a.user_id=u.id AND r.deleted_at IS NULL
 AND current_date BETWEEN a.valid_from AND COALESCE(a.valid_to,'infinity')
 AND ((r.is_system AND r.code IN ('GROUP_ADMIN','COMPANY_ADMIN')) OR EXISTS (
 SELECT 1 FROM role_permissions rp JOIN resources res ON res.id=rp.resource_id
 JOIN actions ac ON ac.id=rp.action_id WHERE rp.role_id=r.id AND ` + privilegedAction + `)))
 OR EXISTS (SELECT 1 FROM user_permission_overrides o JOIN resources res ON res.id=o.resource_id
 JOIN actions ac ON ac.id=o.action_id WHERE o.user_id=u.id AND o.effect='allow'
 AND (o.expires_at IS NULL OR o.expires_at>now()) AND ` + privilegedAction + `))`

// mfaRequiredSQL is whether two-step sign-in is compulsory for the user aliased u: switched on
// for them by an admin, or because they are privileged and MFA_FOR_ADMINS is on (the default).
func (s *Service) mfaRequiredSQL() string {
	if s.cfg.MFAForAdmins {
		return `(u.mfa_required OR ` + adminSQL + `)`
	}
	return `u.mfa_required`
}

// AdminMFASQL is true for a user (aliased u) who must use two-step sign-in because of a privileged
// role, whatever their own switch says; false when MFA_FOR_ADMINS=false.
func (s *Service) AdminMFASQL() string {
	if s.cfg.MFAForAdmins {
		return adminSQL
	}
	return "false"
}

// SetMFARequired makes two-step sign-in compulsory for a user, or not. A user who is required but
// has not set it up can sign in with the password only to set it up.
func (s *Service) SetMFARequired(ctx context.Context, tx pgx.Tx, uid uuid.UUID, required bool) error {
	_, err := tx.Exec(ctx, `UPDATE users SET mfa_required = $2, updated_at = now() WHERE id = $1`, uid, required)
	return err
}

// ResetMFA is for a lost phone: it removes the user's app and recovery codes and signs them out
// everywhere. If two-step sign-in is required, they set it up again at their next sign-in.
func (s *Service) ResetMFA(ctx context.Context, tx pgx.Tx, uid uuid.UUID, by string) error {
	var email, name string
	var on bool
	if err := tx.QueryRow(ctx, `SELECT email, full_name, mfa_enabled_at IS NOT NULL FROM users WHERE id = $1 FOR UPDATE`, uid).
		Scan(&email, &name, &on); err != nil {
		return err
	}
	if !on {
		return ErrMFAOff
	}
	if err := clearMFA(ctx, tx, uid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
		return err
	}
	s.sendAsync(email, "Two-step sign-in was reset for SPJ_GROUP_DUET", fmt.Sprintf(
		"Hello %s,\n\n%s removed the authenticator app from your account, and every device was signed out.\n"+
			"Sign in with your password and set up two-step sign-in again from My account.\n\n"+
			"If you did not ask for this, contact your administrator at once.\n", name, by))
	return nil
}

// ErrNoSuchUser is returned by EmergencyResetMFA for an email that matches no active account.
var ErrNoSuchUser = errors.New("no active account has this email")

// EmergencyResetMFA is the controlled emergency recovery for a privileged user who has lost both
// the authenticator app and the recovery codes (B05 decision 2): run on the server console by
// someone with database access, never from the web. It removes the app and recovery codes, signs
// the user out everywhere, records who ran it and why, and mails the user; at the next sign-in a
// privileged user must set two-step sign-in up again before anything else.
func (s *Service) EmergencyResetMFA(ctx context.Context, email, operator, reason string) error {
	reason, operator = strings.TrimSpace(reason), strings.TrimSpace(operator)
	if len(reason) < 10 || operator == "" {
		return errors.New("an operator name and a reason of at least 10 characters are required")
	}
	var uid uuid.UUID
	var name string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`SELECT id, full_name FROM users WHERE lower(email) = lower($1) AND status = 'active' FOR UPDATE`,
			strings.TrimSpace(email)).Scan(&uid, &name); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNoSuchUser
			}
			return err
		}
		if err := clearMFA(ctx, tx, uid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, uid); err != nil {
			return err
		}
		audit.Write(ctx, tx, audit.Entry{UserID: &uid, Action: "auth.mfa_emergency_reset", Entity: "user", EntityID: uid.String(),
			Details: map[string]any{"by": operator, "reason": reason, "via": "server console"}})
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.mail.Send(ctx, email, "Emergency reset of two-step sign-in for SPJ_GROUP_DUET", fmt.Sprintf(
		"Hello %s,\n\n%s removed the authenticator app and recovery codes from your account on the server, "+
			"and every device was signed out.\nSign in with your password and set up two-step sign-in again.\n\n"+
			"If you did not ask for this, contact your administrator at once.\n", name, operator)); err != nil {
		return fmt.Errorf("the reset is done, but the email to the user could not be sent: %w", err)
	}
	return nil
}
