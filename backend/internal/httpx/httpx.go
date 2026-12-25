// Package httpx holds JSON helpers, error responses and shared HTTP middleware.
package httpx

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgconn"
)

// Error is the body of every error response: {"error": {"code": "...", "message": "..."}}.
type Error struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
	// Details carries structured facts a person must see before deciding, such as the exact head
	// office designations a change would take away.
	Details any `json:"details,omitempty"`
}

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func Fail(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]Error{"error": {Code: code, Message: message}})
}

// FailDetails is Fail with structured details for the client to show and send back.
func FailDetails(w http.ResponseWriter, status int, code, message string, details any) {
	JSON(w, status, map[string]Error{"error": {Code: code, Message: message, Details: details}})
}

func FailFields(w http.ResponseWriter, status int, code, message string, fields map[string]string) {
	JSON(w, status, map[string]Error{"error": {Code: code, Message: message, Fields: fields}})
}

// Problem is an error that carries its own answer to the client. Internal sends it as it is, so a
// package can return one from deep inside a transaction without its own error type.
type Problem struct {
	Status        int
	Code, Message string
}

func (p *Problem) Error() string { return p.Message }

// Internal logs the error and returns a generic 500, unless the error is a Problem
// or a known database refusal that the caller can correct.
func Internal(w http.ResponseWriter, r *http.Request, err error) {
	var pr *Problem
	if errors.As(err, &pr) {
		Fail(w, pr.Status, pr.Code, pr.Message)
		return
	}
	if status, code, msg, ok := databaseRefusal(err); ok {
		Fail(w, status, code, msg)
		return
	}
	slog.Error("request failed", "error_type", fmt.Sprintf("%T", err), "path", routeName(r), "request_id", middleware.GetReqID(r.Context()))
	Fail(w, http.StatusInternalServerError, "internal", "Something went wrong. Please try again.")
}

// databaseRefusal maps a database check that protects posted books to a conflict.
// The public message does not repeat the database text.
func databaseRefusal(err error) (int, string, string, bool) {
	msg := databaseMessage(err)
	switch {
	case strings.Contains(msg, "GST period is filed"):
		return http.StatusConflict, "gst_period_filed", "This GST period is filed. The voucher cannot be changed.", true
	case strings.Contains(msg, "filed GST history cannot be edited"):
		return http.StatusConflict, "gst_period_filed", "This GST period is filed. The voucher cannot be changed.", true
	case strings.Contains(msg, "posted GSTIN cannot be changed"):
		return http.StatusConflict, "gstin_locked", "The GSTIN on a posted voucher cannot be changed.", true
	case strings.Contains(msg, "dated in a closed financial year"), strings.Contains(msg, "closed books refuse"):
		return http.StatusConflict, "period_closed", "The books are closed for that date. The voucher cannot be changed.", true
	}
	return 0, "", "", false
}

func databaseMessage(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Message
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

type rawBodyKey struct{}

// Raw is the JSON body Decode read, so a repeated request can be compared with the first one.
func Raw(r *http.Request) []byte {
	b, _ := r.Context().Value(rawBodyKey{}).([]byte)
	return b
}

func keepRaw(r *http.Request, raw []byte) {
	*r = *r.WithContext(context.WithValue(r.Context(), rawBodyKey{}, raw))
}

// Decode reads a JSON body of at most 1 MiB and rejects unknown fields.
func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	limited := http.MaxBytesReader(w, r.Body, 1<<20)
	// The CSV endpoints accept text inside a single, bounded UTF-8 JSON envelope.
	// Read to EOF so trailing bytes cannot escape the limit on chunked requests.
	importPath := strings.HasSuffix(strings.TrimRight(r.URL.Path, "/"), "/import")
	if importPath {
		kind, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || kind != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
			Fail(w, 415, "unsupported_type", "Submit the CSV as UTF-8 JSON.")
			return false
		}
	}
	raw, err := io.ReadAll(limited)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		if importPath {
			Fail(w, 413, "too_large", "The import request exceeds 1 MiB. Split the file.")
			return false
		}
		Fail(w, http.StatusBadRequest, "bad_request", "The request body is not valid JSON.")
		return false
	}
	if err != nil {
		Fail(w, http.StatusBadRequest, "bad_request", "The request body is not valid JSON.")
		return false
	}
	if importPath && (!utf8.Valid(raw) || !json.Valid(raw) || len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{') {
		Fail(w, 400, "bad_request", "Expected a single UTF-8 JSON object.")
		return false
	}
	keepRaw(r, raw)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		Fail(w, http.StatusBadRequest, "bad_request", "The request body is not valid JSON.")
		return false
	}
	return true
}

// CharCount is the number of characters in s. Field limits that say "characters" use this,
// so a Hindi letter counts as one character rather than its UTF-8 bytes.
func CharCount(s string) int { return utf8.RuneCountInString(s) }

// ClipChars keeps the first n characters of s, without splitting a character.
func ClipChars(s string, n int) string {
	if n < 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for count := 0; count < n; count++ {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return s[:i]
}

// ClientIP returns the caller's IP (chi's RealIP middleware has already applied proxy headers).
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// RequireXHR blocks cross-site form posts: unsafe methods must carry X-Requested-With,
// which a browser only sends cross-origin after a CORS preflight that this API never allows.
func RequireXHR(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get("X-Requested-With") == "" {
				Fail(w, http.StatusForbidden, "csrf", "Missing X-Requested-With header.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// SecurityHeaders sets conservative headers on every API response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func routeName(r *http.Request) string {
	if c := chi.RouteContext(r.Context()); c != nil && c.RoutePattern() != "" {
		return c.RoutePattern()
	}
	return "unmatched"
}

// A method is a client-supplied token, not necessarily a standard HTTP verb.
func logMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return "OTHER"
	}
}

// Logger writes one structured log line per request.
func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A caller-provided ID could contain credentials or impersonate another request.
		id := rand.Text()
		r = r.WithContext(context.WithValue(r.Context(), middleware.RequestIDKey, id))
		w.Header().Set("X-Request-ID", id)
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		next.ServeHTTP(ww, r)
		status := ww.Status()
		if status == 0 {
			status = http.StatusOK
		}
		slog.Info("http", "area", requestArea(r.URL.Path), "status", status,
			"ms", time.Since(start).Milliseconds(), "request_id", id,
			"method", logMethod(r.Method), "path", routeName(r))
	})
}

// Keep tenant IDs, file names and user-supplied path segments out of access logs.
func requestArea(path string) string {
	switch path {
	case "/api/v1/auth/login", "/api/v1/auth/mfa/verify":
		return "signin"
	case "/api/v1/health/ready", "/api/v1/health":
		return "readiness"
	}
	if tail, ok := strings.CutPrefix(path, "/api/v1/c/"); ok {
		_, route, found := strings.Cut(tail, "/")
		if found && (route == "admin/backups" || strings.HasPrefix(route, "admin/backups/")) {
			return "backup"
		}
	}
	return "other"
}

// RateLimiter is a small fixed-window limiter keyed by any string (IP, email, ...).
type RateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string]*bucket
}

type bucket struct {
	count int
	reset time.Time
}

// ListDates reads optional from/to query dates (YYYY-MM-DD). A missing or invalid
// value is empty, so lookups that send no dates stay unfiltered.
func ListDates(r *http.Request) (from, to string) {
	from = strings.TrimSpace(r.URL.Query().Get("from"))
	to = strings.TrimSpace(r.URL.Query().Get("to"))
	if from != "" {
		if _, err := time.Parse("2006-01-02", from); err != nil {
			from = ""
		}
	}
	if to != "" {
		if _, err := time.Parse("2006-01-02", to); err != nil {
			to = ""
		}
	}
	return from, to
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{limit: limit, window: window, hits: map[string]*bucket{}}
}

// Allow records a hit for key and reports whether it is within the limit.
func (l *RateLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.hits) > 10000 { // drop expired buckets now and then
		for k, b := range l.hits {
			if now.After(b.reset) {
				delete(l.hits, k)
			}
		}
	}
	b, ok := l.hits[key]
	if !ok || now.After(b.reset) {
		l.hits[key] = &bucket{count: 1, reset: now.Add(l.window)}
		return true
	}
	b.count++
	return b.count <= l.limit
}
