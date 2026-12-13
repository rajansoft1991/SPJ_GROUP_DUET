package auth

import (
	"errors"
	"net/http"

	"spjerp/internal/httpx"
)

// VerifyMFA is the second sign-in step: the challenge from Login and a code.
func (h *Handler) VerifyMFA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if normaliseOTP(in.Code) == "" {
		httpx.FailFields(w, http.StatusBadRequest, "bad_request", "Enter the code.", map[string]string{"code": "Enter the code."})
		return
	}
	if !h.mfaByIP.Allow(httpx.ClientIP(r)) {
		httpx.Fail(w, http.StatusTooManyRequests, "rate_limited", "Too many attempts. Please wait a few minutes.")
		return
	}
	tokens, mustChange, err := h.svc.VerifyMFA(r.Context(), in.Challenge, in.Code, meta(r))
	switch {
	case errors.Is(err, ErrMFACode):
		httpx.FailFields(w, http.StatusUnauthorized, "invalid_code", "That code is not correct.",
			map[string]string{"code": "That code is not correct. Check the time on your phone, or use a recovery code."})
		return
	case errors.Is(err, ErrMFAChallenge):
		httpx.Fail(w, http.StatusUnauthorized, "challenge_expired", "This sign-in step has expired. Please sign in again.")
		return
	case errors.Is(err, ErrLocked):
		httpx.Fail(w, http.StatusLocked, "account_locked",
			"This account is locked after too many failed attempts. Try again in 15 minutes.")
		return
	case err != nil:
		httpx.Internal(w, r, err)
		return
	}
	h.setCookies(w, tokens)
	httpx.JSON(w, http.StatusOK, map[string]any{"mustChangePassword": mustChange})
}

func (h *Handler) MFAStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.MFAStatus(r.Context(), FromContext(r.Context()).UserID)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, st)
}

func (h *Handler) MFASetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	setup, err := h.svc.BeginMFASetup(r.Context(), FromContext(r.Context()), in.Password, meta(r))
	if h.mfaError(w, r, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, setup)
}

func (h *Handler) MFAEnable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	codes, err := h.svc.EnableMFA(r.Context(), FromContext(r.Context()), in.Code, meta(r))
	if h.mfaError(w, r, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

func (h *Handler) MFADisable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	err := h.svc.DisableMFA(r.Context(), FromContext(r.Context()), in.Password, in.Code, meta(r))
	if h.mfaError(w, r, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) MFARecoveryCodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	codes, err := h.svc.NewRecoveryCodes(r.Context(), FromContext(r.Context()), in.Password, in.Code, meta(r))
	if h.mfaError(w, r, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

// mfaError writes the response for a failed setting change and reports whether it did.
func (h *Handler) mfaError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrWrongPassword):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "wrong_password", "Your password is not correct.",
			map[string]string{"password": "Your password is not correct."})
	case errors.Is(err, ErrMFACode):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "invalid_code", "That code is not correct.",
			map[string]string{"code": "That code is not correct. Check the time on your phone."})
	case errors.Is(err, ErrMFAAlreadyOn):
		httpx.Fail(w, http.StatusConflict, "mfa_on", "Two-step sign-in is already on.")
	case errors.Is(err, ErrMFANotStarted):
		httpx.Fail(w, http.StatusConflict, "mfa_not_started", "Start the setup again to get a new QR code.")
	case errors.Is(err, ErrMFAOff):
		httpx.Fail(w, http.StatusConflict, "mfa_off", "Two-step sign-in is off.")
	case errors.Is(err, ErrMFARequired):
		httpx.Fail(w, http.StatusConflict, "mfa_required",
			"Your administrator requires two-step sign-in for your account, so it cannot be turned off.")
	default:
		httpx.Internal(w, r, err)
	}
	return true
}
