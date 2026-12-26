package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"spjerp/internal/config"
	"spjerp/internal/httpx"
)

type Handler struct {
	svc          *Service
	cfg          config.Config
	loginByIP    *httpx.RateLimiter
	loginByEmail *httpx.RateLimiter
	forgotByIP   *httpx.RateLimiter
	mfaByIP      *httpx.RateLimiter
}

func NewHandler(svc *Service, cfg config.Config) *Handler {
	return &Handler{
		svc:          svc,
		cfg:          cfg,
		loginByIP:    httpx.NewRateLimiter(20, time.Minute),
		loginByEmail: httpx.NewRateLimiter(10, 15*time.Minute),
		forgotByIP:   httpx.NewRateLimiter(5, 15*time.Minute),
		mfaByIP:      httpx.NewRateLimiter(20, time.Minute),
	}
}

func meta(r *http.Request) ClientMeta {
	return ClientMeta{IP: httpx.ClientIP(r), UserAgent: r.UserAgent()}
}

// ---- Cookies ----

func (h *Handler) setCookies(w http.ResponseWriter, t *Tokens) {
	http.SetCookie(w, &http.Cookie{
		Name: accessCookie, Value: t.Access, Path: "/api",
		HttpOnly: true, Secure: h.cfg.CookieSecure, SameSite: http.SameSiteStrictMode,
		MaxAge: int(h.cfg.AccessTTL.Seconds()),
	})
	if t.Refresh == "" {
		return
	}
	maxAge := int(time.Until(t.RefreshExpires).Seconds())
	http.SetCookie(w, &http.Cookie{
		Name: refreshCookie, Value: t.Refresh, Path: "/api/v1/auth",
		HttpOnly: true, Secure: h.cfg.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge,
	})
	http.SetCookie(w, &http.Cookie{
		Name: hintCookie, Value: "1", Path: "/",
		Secure: h.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: maxAge,
	})
}

func (h *Handler) clearCookies(w http.ResponseWriter) {
	for _, c := range []struct{ name, path string }{
		{accessCookie, "/api"}, {refreshCookie, "/api/v1/auth"}, {hintCookie, "/"},
	} {
		http.SetCookie(w, &http.Cookie{Name: c.name, Value: "", Path: c.path, MaxAge: -1,
			HttpOnly: c.name != hintCookie, Secure: h.cfg.CookieSecure})
	}
}

func refreshFrom(r *http.Request) string {
	if c, err := r.Cookie(refreshCookie); err == nil {
		return c.Value
	}
	return ""
}

func validEmail(e string) bool {
	e = strings.TrimSpace(e)
	at := strings.Index(e, "@")
	return len(e) <= 254 && at > 0 && at < len(e)-1
}

// ---- Handlers ----

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !validEmail(in.Email) || in.Password == "" {
		httpx.Fail(w, http.StatusBadRequest, "bad_request", "Enter your email and password.")
		return
	}
	if !h.loginByIP.Allow(httpx.ClientIP(r)) || !h.loginByEmail.Allow(normaliseEmail(in.Email)) {
		httpx.Fail(w, http.StatusTooManyRequests, "rate_limited", "Too many sign-in attempts. Please wait a few minutes.")
		return
	}
	res, err := h.svc.Login(r.Context(), in.Email, in.Password, meta(r))
	switch {
	case errors.Is(err, ErrInvalidCredentials):
		httpx.Fail(w, http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect.")
		return
	case errors.Is(err, ErrLocked):
		httpx.Fail(w, http.StatusLocked, "account_locked",
			"This account is locked after too many failed attempts. Try again in 15 minutes or reset your password.")
		return
	case err != nil:
		httpx.Internal(w, r, err)
		return
	}
	if res.Challenge != "" {
		httpx.JSON(w, http.StatusOK, map[string]any{"mfaRequired": true, "challenge": res.Challenge})
		return
	}
	h.setCookies(w, res.Tokens)
	httpx.JSON(w, http.StatusOK, map[string]any{"mustChangePassword": res.MustChange})
}

func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	tokens, err := h.svc.Refresh(r.Context(), refreshFrom(r), meta(r))
	if errors.Is(err, ErrInvalidToken) {
		h.clearCookies(w)
		httpx.Fail(w, http.StatusUnauthorized, "session_ended", "Your session has ended. Please sign in again.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.setCookies(w, tokens)
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	h.svc.Logout(r.Context(), refreshFrom(r), bearerOrCookie(r), meta(r))
	h.clearCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

const forgotReply = "If an account exists for that email, we have sent a link to reset the password. The link works for 30 minutes."

func (h *Handler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !validEmail(in.Email) {
		httpx.FailFields(w, http.StatusBadRequest, "bad_request", "Enter a valid email address.",
			map[string]string{"email": "Enter a valid email address."})
		return
	}
	if !h.forgotByIP.Allow(httpx.ClientIP(r)) {
		httpx.Fail(w, http.StatusTooManyRequests, "rate_limited", "Too many requests. Please wait a few minutes.")
		return
	}
	if err := h.svc.ForgotPassword(r.Context(), in.Email, meta(r)); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]string{"message": forgotReply})
}

func (h *Handler) VerifyReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	purpose, email, err := h.svc.VerifyResetToken(r.Context(), in.Token)
	if errors.Is(err, ErrInvalidToken) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_token", "This link is invalid or has expired. Request a new one.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"purpose": purpose, "email": email})
}

func (h *Handler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	err := h.svc.ResetPassword(r.Context(), in.Token, in.Password, meta(r))
	if h.passwordError(w, r, err, "password") {
		return
	}
	h.clearCookies(w)
	httpx.JSON(w, http.StatusOK, map[string]string{"message": "Your password has been set. Please sign in."})
}

func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	err := h.svc.ChangePassword(r.Context(), FromContext(r.Context()), in.CurrentPassword, in.NewPassword, meta(r))
	if h.passwordError(w, r, err, "newPassword") {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"message": "Password changed. Your other devices were signed out."})
}

// passwordError writes the response for a failed reset or change and reports whether it did.
func (h *Handler) passwordError(w http.ResponseWriter, r *http.Request, err error, field string) bool {
	var pe *PolicyError
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrInvalidToken):
		httpx.Fail(w, http.StatusBadRequest, "invalid_token", "This link is invalid or has expired. Request a new one.")
	case errors.Is(err, ErrWrongPassword):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "wrong_password", "Your current password is not correct.",
			map[string]string{"currentPassword": "Your current password is not correct."})
	case errors.Is(err, ErrPasswordReused):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "password_reused", "Choose a password you have not used recently.",
			map[string]string{field: "Choose a password you have not used recently."})
	case errors.As(err, &pe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "weak_password", "The new password does not meet the policy.",
			map[string]string{field: strings.Join(pe.Problems, " ")})
	default:
		httpx.Internal(w, r, err)
	}
	return true
}

func (h *Handler) SavePreferences(w http.ResponseWriter, r *http.Request) {
	var in Preferences
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.Validate(); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err := h.svc.SavePreferences(r.Context(), FromContext(r.Context()).UserID, in); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, in)
}

func (h *Handler) Sessions(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Sessions(r.Context(), FromContext(r.Context()))
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"sessions": list})
}

func (h *Handler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	sid, err := uuid.Parse(chi.URLParam(r, "sessionID"))
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Session not found.")
		return
	}
	ok, err := h.svc.RevokeSession(r.Context(), FromContext(r.Context()), sid, meta(r))
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Session not found.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
