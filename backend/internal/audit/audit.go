// Package audit writes the append-only audit log.
package audit

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Execer is satisfied by *pgxpool.Pool and pgx.Tx, so entries can join a transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type Entry struct {
	UserID    *uuid.UUID
	CompanyID *uuid.UUID
	Action    string // auth.login, auth.password_changed, ...
	Entity    string
	EntityID  string
	IP        string
	UserAgent string
	Details   map[string]any
	Result    string    // success, failed or refused; empty: worked out from Action
	At        time.Time // zero: now (set only when an entry is reconciled from the spool)
}

// B05 F27 (docs/F27_AUDIT.md). An entry that cannot be written raises an alert (an error log
// line and the failure count that the incident mailer watches) and goes to the spool file, so it
// can be reconciled later with `api -audit-reconcile`. Inside a transaction the failed insert
// aborts the transaction, so the change it records is not saved either: no partial change.
var (
	failures atomic.Int64
	spoolMu  sync.Mutex
	spoolDir atomic.Pointer[string]
)

// Failures is how many entries could not be written since start-up.
func Failures() int64 { return failures.Load() }

// SetSpoolDir sets the folder of the spool file; empty turns the spool off.
func SetSpoolDir(dir string) { spoolDir.Store(&dir) }

// Write records an entry. Use it where the action has already happened and must not be undone
// (sign-in, sign-out); a failure is alerted and spooled. Inside a transaction a failure still
// stops the transaction.
func Write(ctx context.Context, db Execer, e Entry) { _ = Record(ctx, db, e) }

// Record writes an entry and returns the error, for actions that must not go ahead unrecorded
// (a download or export, a backup deleted): the caller refuses when it fails.
func Record(ctx context.Context, db Execer, e Entry) error {
	if e.Result == "" {
		e.Result = resultOf(e.Action)
	}
	e.Details = redact(e.Details)
	details, _ := json.Marshal(e.Details)
	if e.Details == nil {
		details = []byte("{}")
	}
	var at any
	if !e.At.IsZero() {
		at = e.At
	}
	_, err := db.Exec(ctx,
		`INSERT INTO audit_log (user_id, company_id, action, entity, entity_id, ip, user_agent, details, request_id, result, at)
		 VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, '')::inet, NULLIF($7, ''), $8, NULLIF($9, ''), $10,
		         COALESCE($11::timestamptz, now()))`,
		e.UserID, e.CompanyID, e.Action, e.Entity, e.EntityID, e.IP, truncate(e.UserAgent, 400), details,
		middleware.GetReqID(ctx), e.Result, at)
	if err != nil {
		failures.Add(1)
		_, inTx := db.(pgx.Tx)
		slog.Error("SECURITY ALERT: audit entry not recorded", "err", err, "action", e.Action, "in_transaction", inTx,
			"request_id", middleware.GetReqID(ctx))
		spool(ctx, e, inTx, err)
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// resultOf works out an entry's result from its action name.
func resultOf(action string) string {
	switch {
	case strings.HasSuffix(action, "_failed"):
		return "failed"
	case strings.Contains(action, "_throttled"), strings.Contains(action, "_reuse"),
		strings.HasSuffix(action, "_refused"), strings.HasSuffix(action, "_denied"):
		return "refused"
	}
	return "success"
}

// secretKey reports whether a details key could hold a secret; its value is never stored.
func secretKey(k string) bool {
	k = strings.ToLower(k)
	for _, w := range []string{"password", "secret", "token", "otp", "recoverycode", "recovery_code"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

func redact(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch {
		case secretKey(k):
			out[k] = "[redacted]"
		default:
			if sub, ok := v.(map[string]any); ok {
				v = redact(sub)
			}
			out[k] = v
		}
	}
	return out
}

type spooled struct {
	Entry
	RequestID  string    `json:"requestId,omitempty"`
	SpooledAt  time.Time `json:"spooledAt"`
	RolledBack bool      `json:"rolledBack"` // the entry was in a transaction, so its change was not saved
	Error      string    `json:"error"`
}

const spoolFile = "audit-spool.jsonl"

func spool(ctx context.Context, e Entry, inTx bool, cause error) {
	dir := spoolDir.Load()
	if dir == nil || *dir == "" {
		return
	}
	spoolMu.Lock()
	defer spoolMu.Unlock()
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		slog.Error("SECURITY ALERT: audit spool not writable", "err", err)
		return
	}
	f, err := os.OpenFile(filepath.Join(*dir, spoolFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		slog.Error("SECURITY ALERT: audit spool not writable", "err", err)
		return
	}
	defer f.Close()
	if e.At.IsZero() {
		e.At = time.Now()
	}
	b, _ := json.Marshal(spooled{Entry: e, RequestID: middleware.GetReqID(ctx), SpooledAt: time.Now(), RolledBack: inTx, Error: cause.Error()})
	if _, err := f.Write(append(b, '\n')); err != nil {
		slog.Error("SECURITY ALERT: audit spool not writable", "err", err)
	}
}

// Reconcile writes the spooled entries into the audit log, each marked reconciled (with whether
// its change was rolled back), and keeps the spool as a dated .done file. It stops at the first
// entry that still cannot be written, leaving the spool in place.
func Reconcile(ctx context.Context, db Execer, dir string) (int, error) {
	spoolMu.Lock()
	defer spoolMu.Unlock()
	path := filepath.Join(dir, spoolFile)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var all []spooled
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var s spooled
		if err := json.Unmarshal(sc.Bytes(), &s); err != nil {
			f.Close()
			return 0, fmt.Errorf("spool line %d: %w", len(all)+1, err)
		}
		all = append(all, s)
	}
	f.Close()
	if err := sc.Err(); err != nil {
		return 0, err
	}
	for i, s := range all {
		e := s.Entry
		if e.Details == nil {
			e.Details = map[string]any{}
		}
		e.Details["reconciled"] = map[string]any{"spooledAt": s.SpooledAt, "rolledBack": s.RolledBack, "requestId": s.RequestID}
		if s.RolledBack {
			e.Result = "failed"
		}
		if err := insertOnly(ctx, db, e); err != nil {
			return i, err
		}
	}
	done := filepath.Join(dir, fmt.Sprintf("audit-spool-%s.done.jsonl", time.Now().UTC().Format("20060102T150405Z")))
	return len(all), os.Rename(path, done)
}

// insertOnly writes without alerting or spooling again (used by Reconcile).
func insertOnly(ctx context.Context, db Execer, e Entry) error {
	details, _ := json.Marshal(redact(e.Details))
	_, err := db.Exec(ctx,
		`INSERT INTO audit_log (user_id, company_id, action, entity, entity_id, ip, user_agent, details, result, at)
		 VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, '')::inet, NULLIF($7, ''), $8, $9, $10)`,
		e.UserID, e.CompanyID, e.Action, e.Entity, e.EntityID, e.IP, truncate(e.UserAgent, 400), details, e.Result, e.At)
	return err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Querier is satisfied by *pgxpool.Pool and pgx.Tx.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ExportsPausedUntil is when the temporary pause on the user's exports and downloads ends, after
// an export_burst incident (B05 F27); zero when there is none.
func ExportsPausedUntil(ctx context.Context, db Querier, user uuid.UUID) (time.Time, error) {
	var until *time.Time
	err := db.QueryRow(ctx, `SELECT max(restricted_until) FROM security_incidents
		WHERE user_id = $1 AND kind = 'export_burst' AND restricted_until > now()`, user).Scan(&until)
	if err != nil || until == nil {
		return time.Time{}, err
	}
	return *until, nil
}

// PausedMessage tells the user, in Indian time, when their exports start again.
func PausedMessage(until time.Time) string {
	ist := time.FixedZone("IST", 5*3600+1800)
	return "Too many exports in a short time, so your exports and downloads are paused until " +
		until.In(ist).Format("3:04 PM") + " IST. The administrators have been told."
}
