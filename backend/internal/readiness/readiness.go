// Package readiness keeps process liveness apart from database and schema readiness (F11).
//
//	GET /api/v1/health/live   200 while the process serves HTTP. Never touches the database.
//	GET /api/v1/health/ready  200 when the database answers, the schema and historical updates
//	                          match this build and no restore is running; 503 with the reasons
//	                          otherwise.
//	GET /api/v1/health        unchanged for its callers (the Docker health check, scripts): 200
//	                          {"status":"ok"} when ready, 503 with an error code otherwise
//	                          ("db_down" when the database cannot be reached, as before).
//
// A Monitor checks readiness in the background and after every readiness request; Gate answers
// business requests with 503 while the last check found the API not ready. Start-up checks (F05
// preflight, F09 compatibility, F10 login rights) still stop the process before it serves: a
// failed start is a stopped process, a database lost after start is a live but unready one.
//
// Answers never include connection details, user names, SQL text or driver errors: only a fixed
// code and a sentence an operator can act on.
package readiness

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"spjerp/internal/httpx"
	"spjerp/internal/release"
)

// Reason codes. Every reason has a fixed message; see messages.
const (
	DatabaseUnavailable = "database_unavailable"
	SchemaMissing       = "schema_missing"
	ReleasePending      = "release_pending"
	BackfillPending     = "backfill_pending"
	SchemaNewer         = "schema_newer"
	SchemaUnreadable    = "schema_unreadable"
	Restoring           = "restoring"
	RestoreIncomplete   = "restore_incomplete"
)

var messages = map[string]string{
	DatabaseUnavailable: "The database cannot be reached. Check that PostgreSQL is running and reachable from the API; the API keeps running and becomes ready again by itself.",
	SchemaMissing:       "The database has no SPJ_GROUP_DUET schema. Run \"api -release\" (or \"api -setup\" for the first company).",
	ReleasePending:      "The database schema is older than this build. Run \"api -release\"; it takes a safety backup first (docs/RELEASE.md).",
	BackfillPending:     "The historical data updates for this build have not finished. Run \"api -release\" to finish them.",
	SchemaNewer:         "The database was upgraded by a newer build. Start that build, or restore the safety backup taken before the upgrade (docs/RELEASE.md).",
	SchemaUnreadable:    "The API could not read the schema version. See the API log.",
	Restoring:           "The database is being restored from a backup. Try again in a minute.",
	RestoreIncomplete:   "A backup was restored but bringing it up to this build failed. Run \"api -release -while-serving\" on the server (docs/RECOVERY.md); business requests stay refused until it succeeds.",
}

// Reason is one thing that keeps the API from being ready.
type Reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func reason(code string) Reason { return Reason{Code: code, Message: messages[code]} }

// State is the result of one readiness check.
type State struct {
	Ready   bool
	Reasons []Reason
	Checked time.Time
}

// Probes are the checks a Monitor runs. Ping must fail when the database cannot be reached;
// Schema returns release.Check's answer; Restoring reports an in-app restore; Incomplete reports
// a restore whose release failed and has not been put right yet (it checks again itself).
type Probes struct {
	Ping       func(context.Context) error
	Schema     func(context.Context) error
	Restoring  func() bool
	Incomplete func(context.Context) bool
}

// Monitor holds the last readiness state.
type Monitor struct {
	probes  Probes
	timeout time.Duration
	mu      sync.RWMutex
	state   State
	known   bool
	// started numbers every check and invalidation; stored is the number of the state kept. A
	// check numbered below stored started before a newer result or an invalidation and is dropped.
	started, stored uint64
}

// New returns a Monitor; it starts unready until the first check.
func New(p Probes, timeout time.Duration) *Monitor {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &Monitor{probes: p, timeout: timeout, state: State{Reasons: []Reason{reason(DatabaseUnavailable)}}}
}

// Invalidate makes the API unready at once with the given reason, before any probe runs, and
// drops every check already running (an in-app restore calls it before it starts).
func (m *Monitor) Invalidate(code string) {
	m.mu.Lock()
	m.started++
	m.stored = m.started
	m.state, m.known = State{Reasons: []Reason{reason(code)}, Checked: time.Now()}, true
	m.mu.Unlock()
	slog.Warn("readiness: not ready", "reasons", code)
}

// Check runs the probes now, keeps the result unless a newer one is already kept, and returns
// the state kept. A check whose caller went away keeps nothing.
func (m *Monitor) Check(ctx context.Context) State {
	m.mu.Lock()
	m.started++
	seq := m.started
	m.mu.Unlock()
	st := State{Checked: time.Now()}
	switch {
	case m.probes.Restoring != nil && m.probes.Restoring():
		st.Reasons = append(st.Reasons, reason(Restoring))
	case m.probes.Incomplete != nil && m.probes.Incomplete(ctx):
		st.Reasons = append(st.Reasons, reason(RestoreIncomplete))
	default:
		cctx, cancel := context.WithTimeout(ctx, m.timeout)
		defer cancel()
		if err := m.probes.Ping(cctx); err != nil {
			st.Reasons = append(st.Reasons, reason(DatabaseUnavailable))
			break
		}
		if err := m.probes.Schema(cctx); err != nil {
			st.Reasons = append(st.Reasons, reason(schemaCode(err)))
		}
	}
	st.Ready = len(st.Reasons) == 0
	if ctx.Err() != nil {
		return m.Current()
	}
	m.mu.Lock()
	if seq < m.stored {
		cur := m.state
		m.mu.Unlock()
		return cur
	}
	prev, known := m.state, m.known
	m.state, m.known, m.stored = st, true, seq
	m.mu.Unlock()
	if !known || prev.Ready != st.Ready || codes(prev) != codes(st) {
		if st.Ready {
			slog.Info("readiness: ready")
		} else {
			slog.Warn("readiness: not ready", "reasons", codes(st))
		}
	}
	return st
}

// schemaCode maps release.Check's error to a reason code without passing its text on.
func schemaCode(err error) string {
	msg := err.Error()
	switch {
	case errors.Is(err, release.ErrRestoreUnread):
		return SchemaUnreadable
	case errors.Is(err, release.ErrRestorePending):
		return RestoreIncomplete
	case errors.Is(err, release.ErrNewerDatabase):
		return SchemaNewer
	case errors.Is(err, release.ErrNotReady) && strings.Contains(msg, "no SPJ_GROUP_DUET schema"):
		return SchemaMissing
	case errors.Is(err, release.ErrNotReady) && strings.Contains(msg, "historical data updates"):
		return BackfillPending
	case errors.Is(err, release.ErrNotReady):
		return ReleasePending
	}
	return SchemaUnreadable
}

func codes(s State) string {
	c := make([]string, len(s.Reasons))
	for i, r := range s.Reasons {
		c[i] = r.Code
	}
	return strings.Join(c, ",")
}

// Current returns the last state without checking again.
func (m *Monitor) Current() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// Run checks every interval until ctx ends.
func (m *Monitor) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.Check(ctx)
		}
	}
}

// Live answers GET /health/live: the process serves HTTP. It never touches the database.
func Live(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "alive"})
}

// Ready answers GET /health/ready after a fresh check.
func (m *Monitor) Ready(w http.ResponseWriter, r *http.Request) {
	st := m.Check(r.Context())
	if st.Ready {
		httpx.JSON(w, http.StatusOK, map[string]any{"status": "ready", "checked_at": st.Checked.UTC().Format(time.RFC3339)})
		return
	}
	w.Header().Set("Retry-After", "5")
	httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{
		"status":     "not_ready",
		"reasons":    st.Reasons,
		"checked_at": st.Checked.UTC().Format(time.RFC3339),
	})
}

// Health answers the original GET /health after a fresh check, with the same body and codes its
// callers already read: 200 {"status":"ok"}, or 503 {"error":{"code","message"}} where the code
// is "db_down" when the database cannot be reached, as before F11, or the readiness reason.
func (m *Monitor) Health(w http.ResponseWriter, r *http.Request) {
	st := m.Check(r.Context())
	if st.Ready {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	w.Header().Set("Retry-After", "5")
	first := st.Reasons[0]
	switch first.Code {
	case DatabaseUnavailable:
		httpx.Fail(w, http.StatusServiceUnavailable, "db_down", "Database unavailable.")
	default:
		httpx.Fail(w, http.StatusServiceUnavailable, first.Code, first.Message)
	}
}

// Gate refuses business requests with 503 while the last check found the API not ready. A
// request that arrives while it is not ready checks again first, so the API serves again as
// soon as the database is back rather than at the next background check.
func (m *Monitor) Gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := m.Current()
		if !st.Ready && time.Since(st.Checked) > time.Second {
			st = m.Check(r.Context()) // at most one extra check a second while unready
		}
		if !st.Ready {
			w.Header().Set("Retry-After", "5")
			httpx.JSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]any{
				"code":    "not_ready",
				"message": "The service is not ready: " + st.Reasons[0].Message,
				"reasons": st.Reasons,
			}})
			return
		}
		next.ServeHTTP(w, r)
	})
}
