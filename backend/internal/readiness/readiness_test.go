package readiness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"spjerp/internal/release"
)

// leaky is the kind of driver error a lost database gives: it names the host, user and port.
var leaky = errors.New(`failed to connect to host=db.internal user=spj_app database=spj: dial tcp 10.0.0.7:5432: password authentication failed for "spj_app" (password=Secret123)`)

type fake struct {
	ping, schema error
	restoring    atomic.Bool
	pings        atomic.Int32
}

func (f *fake) monitor() *Monitor {
	return New(Probes{
		Ping:      func(context.Context) error { f.pings.Add(1); return f.ping },
		Schema:    func(context.Context) error { return f.schema },
		Restoring: f.restoring.Load,
	}, 0)
}

func call(t *testing.T, h http.Handler, path string) (int, map[string]any, http.Header) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body := rec.Body.String()
	for _, secret := range []string{"db.internal", "spj_app", "10.0.0.7", "5432", "Secret123", "password=", "SELECT"} {
		if strings.Contains(body, secret) {
			t.Errorf("%s answer reveals %q: %s", path, secret, body)
		}
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("%s: %v: %s", path, err, body)
	}
	return rec.Code, m, rec.Header()
}

func routes(m *Monitor) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health/live", Live)
	mux.HandleFunc("/health/ready", m.Ready)
	mux.HandleFunc("/health", m.Health)
	mux.Handle("/business", m.Gate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	})))
	return mux
}

func TestReadyWhenEverythingAnswers(t *testing.T) {
	f := &fake{}
	h := routes(f.monitor())
	if code, m, _ := call(t, h, "/health/ready"); code != 200 || m["status"] != "ready" {
		t.Fatalf("ready: %d %v", code, m)
	}
	if code, m, _ := call(t, h, "/health"); code != 200 || m["status"] != "ok" || len(m) != 1 {
		t.Fatalf("health keeps its body {\"status\":\"ok\"}: %d %v", code, m)
	}
	if code, m, _ := call(t, h, "/health/live"); code != 200 || m["status"] != "alive" {
		t.Fatalf("live: %d %v", code, m)
	}
	if code, m, _ := call(t, h, "/business"); code != 200 || m["ok"] != true {
		t.Fatalf("business: %d %v", code, m)
	}
}

func TestEachReason(t *testing.T) {
	for _, c := range []struct {
		name       string
		ping       error
		schema     error
		restoring  bool
		want       string
		healthCode string
	}{
		{"database lost", leaky, nil, false, DatabaseUnavailable, "db_down"},
		{"empty database", nil, fmt.Errorf("%w: the database has no SPJ_GROUP_DUET schema yet. Run ...", release.ErrNotReady), false, SchemaMissing, SchemaMissing},
		{"older schema", nil, fmt.Errorf("%w: the schema is at version 41 and this build needs 42", release.ErrNotReady), false, ReleasePending, ReleasePending},
		{"backfills unfinished", nil, fmt.Errorf("%w: the historical data updates for this build (version 3) have not finished", release.ErrNotReady), false, BackfillPending, BackfillPending},
		{"newer schema", nil, fmt.Errorf("%w: it has migration 99", release.ErrNewerDatabase), false, SchemaNewer, SchemaNewer},
		{"schema read failed", nil, leaky, false, SchemaUnreadable, SchemaUnreadable},
		// The database lost between the ping and the restore record: an outage, not a known restore.
		{"restore record unread", nil, fmt.Errorf("%w: %w: %w: could not read whether a restore is unfinished", release.ErrNotReady, release.ErrRestorePending, release.ErrRestoreUnread), false, SchemaUnreadable, SchemaUnreadable},
		{"restore record pending", nil, fmt.Errorf("%w: %w: the backup x was restored", release.ErrNotReady, release.ErrRestorePending), false, RestoreIncomplete, RestoreIncomplete},
		{"restore running", nil, nil, true, Restoring, Restoring},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{ping: c.ping, schema: c.schema}
			f.restoring.Store(c.restoring)
			h := routes(f.monitor())
			code, m, hdr := call(t, h, "/health/ready")
			if code != 503 || m["status"] != "not_ready" || hdr.Get("Retry-After") == "" {
				t.Fatalf("ready: %d %v", code, m)
			}
			rs := m["reasons"].([]any)
			if len(rs) != 1 || rs[0].(map[string]any)["code"] != c.want || rs[0].(map[string]any)["message"] == "" {
				t.Fatalf("ready reasons: %v, want %s", rs, c.want)
			}
			code, m, _ = call(t, h, "/health")
			if e := m["error"].(map[string]any); code != 503 || e["code"] != c.healthCode {
				t.Fatalf("health: %d %v, want 503 %s", code, m, c.healthCode)
			}
			code, m, _ = call(t, h, "/business")
			if e := m["error"].(map[string]any); code != 503 || e["code"] != "not_ready" {
				t.Fatalf("business while not ready: %d %v", code, m)
			}
			if code, _, _ := call(t, h, "/health/live"); code != 200 {
				t.Fatalf("live while not ready: %d", code)
			}
		})
	}
}

// Liveness never touches the database; a lost database makes the API unready, not dead, and it
// serves again as soon as the database answers.
func TestLiveNeverPingsAndRecoveryNeedsNoRestart(t *testing.T) {
	f := &fake{ping: leaky}
	m := f.monitor()
	h := routes(m)
	for i := 0; i < 5; i++ {
		call(t, h, "/health/live")
	}
	if n := f.pings.Load(); n != 0 {
		t.Fatalf("liveness pinged the database %d times", n)
	}
	m.Check(context.Background())
	if code, _, _ := call(t, h, "/business"); code != 503 {
		t.Fatalf("business while the database is lost: %d", code)
	}
	f.ping = nil
	if code, _, _ := call(t, h, "/health/ready"); code != 200 {
		t.Fatalf("ready after the database came back: %d", code)
	}
	if code, _, _ := call(t, h, "/business"); code != 200 {
		t.Fatalf("business after the database came back: %d", code)
	}
}

// While unready, business requests check again at most once a second.
func TestGateDoesNotFloodTheDatabase(t *testing.T) {
	f := &fake{ping: leaky}
	m := f.monitor()
	m.Check(context.Background())
	h := routes(m)
	before := f.pings.Load()
	for i := 0; i < 50; i++ {
		call(t, h, "/business")
	}
	if n := f.pings.Load() - before; n > 1 {
		t.Fatalf("50 business requests in under a second pinged the database %d times", n)
	}
}

// A probe that started earlier and finishes later never replaces a newer result (R1-6).
func TestOlderProbeDoesNotReplaceNewerResult(t *testing.T) {
	gate := make(chan struct{})
	var calls atomic.Int32
	m := New(Probes{
		Ping: func(context.Context) error { return nil },
		Schema: func(context.Context) error {
			if calls.Add(1) == 1 {
				<-gate // the first check is slow and finds the schema fine
				return nil
			}
			return fmt.Errorf("%w: pending", release.ErrNotReady) // the second, newer check does not
		},
	}, 0)
	done := make(chan struct{})
	go func() { m.Check(context.Background()); close(done) }()
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if st := m.Check(context.Background()); st.Ready {
		t.Fatal("the newer check found the API ready")
	}
	close(gate)
	<-done
	if st := m.Current(); st.Ready {
		t.Error("the older, slower check replaced the newer not-ready result with ready")
	}
}

// A check whose caller went away publishes nothing: a cancelled request is not a lost database.
func TestCancelledCheckKeepsState(t *testing.T) {
	m := New(Probes{
		Ping:   func(ctx context.Context) error { return ctx.Err() },
		Schema: func(context.Context) error { return nil },
	}, 0)
	if st := m.Check(context.Background()); !st.Ready {
		t.Fatal("not ready at first")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.Check(ctx)
	if st := m.Current(); !st.Ready {
		t.Errorf("a cancelled check made the API unready: %+v", st.Reasons)
	}
}
