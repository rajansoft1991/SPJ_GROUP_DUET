package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
)

// Principal is the signed-in user, loaded fresh on every request.
type Principal struct {
	UserID             uuid.UUID
	SessionID          uuid.UUID
	Email              string
	FullName           string
	SuperAdmin         bool
	MustChangePassword bool
	MFASetupRequired   bool // two-step sign-in is required but not set up yet
	PermVersion        int64
	AuthorityKey       string    `json:"-"`
	AccessDeadline     time.Time `json:"-"`
}

type ctxKey struct{}

func FromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

// WithPrincipal returns ctx carrying p, as Authenticate does after checking a token. Database
// tests of other packages use it to drive real handlers as a given user.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

const (
	accessCookie  = "access_token"
	refreshCookie = "refresh_token"
	hintCookie    = "spj_auth" // not secret: tells the web app's middleware a session may exist
)

// Authenticate checks the access token and that its session is still active, so a
// password change or a revoked device takes effect at once rather than at token expiry.
func (s *Service) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := bearerOrCookie(r)
		if tok == "" {
			httpx.Fail(w, http.StatusUnauthorized, "unauthenticated", "Please sign in.")
			return
		}
		uid, sid, err := s.parseAccess(tok)
		if err != nil {
			httpx.Fail(w, http.StatusUnauthorized, "token_expired", "Your session token has expired.")
			return
		}
		p := &Principal{UserID: uid, SessionID: sid}
		var status string
		var idleSecs float64
		err = s.pool.QueryRow(r.Context(),
			`SELECT u.email, u.full_name, u.is_super_admin, u.must_change_password,
			        `+s.mfaRequiredSQL()+` AND u.mfa_enabled_at IS NULL, u.perm_version, u.status,
			        extract(epoch FROM now() - s.last_used_at)::float8,
           COALESCE(active.signature,''),
           LEAST(s.expires_at, s.created_at + interval '8 hours', active.deadline)
			   FROM users u JOIN sessions s ON s.user_id = u.id
          LEFT JOIN LATERAL (
            SELECT string_agg(k,',' ORDER BY k) AS signature,min(until_at) AS deadline FROM (
               SELECT ra.id::text AS k, (ra.valid_to+1)::timestamptz AS until_at
               FROM role_assignments ra WHERE ra.user_id=u.id AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to,'infinity')
               UNION ALL
               SELECT concat_ws('/',o.company_id,o.resource_id,o.action_id,o.effect), o.expires_at
               FROM user_permission_overrides o WHERE o.user_id=u.id AND (o.expires_at IS NULL OR o.expires_at>now())
            ) active_rights
          ) active ON true
			  WHERE u.id = $1 AND s.id = $2 AND s.revoked_at IS NULL AND s.expires_at > now() AND s.created_at + interval '8 hours' > now()`, uid, sid).
			Scan(&p.Email, &p.FullName, &p.SuperAdmin, &p.MustChangePassword, &p.MFASetupRequired, &p.PermVersion, &status, &idleSecs, &p.AuthorityKey, &p.AccessDeadline)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
			httpx.Fail(w, http.StatusUnauthorized, "session_ended", "Your session has ended. Please sign in again.")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		idle := time.Duration(idleSecs * float64(time.Second))
		if s.idleExpired(idle) {
			s.endIdle(r.Context(), uid, sid, meta(r))
			httpx.Fail(w, http.StatusUnauthorized, "session_ended", "You were signed out after a period without activity. Please sign in again.")
			return
		}
		if idle > activityTouch {
			// Throttled: at most one write per session every activityTouch.
			if _, err := s.pool.Exec(r.Context(),
				`UPDATE sessions SET last_used_at = now() WHERE id = $1 AND last_used_at < now() - $2::interval`,
				sid, activityTouch.String()); err != nil {
				httpx.Internal(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

// RequirePasswordCurrent blocks everything except the change-password flow while a change is pending.
func RequirePasswordCurrent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := FromContext(r.Context()); p != nil && p.MustChangePassword {
			httpx.Fail(w, http.StatusForbidden, "password_change_required", "Please change your password to continue.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireMFAReady blocks everything except My account's two-step sign-in setup while a user who
// must use two-step sign-in has not set it up.
func RequireMFAReady(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := FromContext(r.Context()); p != nil && p.MFASetupRequired {
			httpx.Fail(w, http.StatusForbidden, "mfa_setup_required", "Please set up two-step sign-in to continue.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearerOrCookie(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	if c, err := r.Cookie(accessCookie); err == nil {
		return c.Value
	}
	return ""
}

// RecheckInTx is the database transaction guard (db.TxGuard, B05 F26). In a signed-in request it
// reads the user's rights version, status and session again inside the transaction, with a share
// lock on the user and session rows, before any change is made. A grant, role or account change committed on
// any server since the request started stops the write with nothing saved; a change made while
// this transaction runs waits for it to finish. Outside a signed-in request it does nothing.
func RecheckInTx(ctx context.Context, tx pgx.Tx) error {
	p := FromContext(ctx)
	if p == nil {
		return nil
	}
	var version int64
	var live bool
	err := tx.QueryRow(ctx,
		`SELECT u.perm_version, u.status = 'active' AND s.revoked_at IS NULL AND s.expires_at > now() AND s.created_at + interval '8 hours' > now()
		   FROM users u JOIN sessions s ON s.user_id = u.id
		  WHERE u.id = $1 AND s.id = $2
		    FOR SHARE OF u,s`, p.UserID, p.SessionID).Scan(&version, &live)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !live) {
		return &httpx.Problem{Status: http.StatusUnauthorized, Code: "session_ended", Message: "Your session has ended. Please sign in again."}
	}
	if err != nil {
		return err
	}
	if version != p.PermVersion {
		return &httpx.Problem{Status: http.StatusConflict, Code: "access_changed",
			Message: "Your access changed while this was being saved. Nothing was saved. Please reload the page."}
	}
	return nil
}

// CheckDeadline runs after the handler but before commit. Row locks serialize
// revocations, but time can still pass during a long transaction.
func CheckDeadline(ctx context.Context, tx pgx.Tx) error {
	p := FromContext(ctx)
	if p == nil || p.AccessDeadline.IsZero() {
		return nil
	}
	var current bool
	if err := tx.QueryRow(ctx, "SELECT clock_timestamp() < $1::timestamptz", p.AccessDeadline).Scan(&current); err != nil {
		return err
	}
	if !current {
		return &httpx.Problem{Status: 409, Code: "access_changed", Message: "Access expired during this operation. Nothing was saved."}
	}
	return nil
}
