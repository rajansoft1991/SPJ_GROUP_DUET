// Package audit writes the append-only audit log.
package audit

import (
	"bufio"
	"bytes"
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
func Write(ctx context.Context, db Execer, e Entry) { _ = record(ctx, db, e, false) }

// Record writes an entry and returns the error, for actions that must not go ahead unrecorded
// (a download or export, a backup deleted): the caller refuses when it fails.
func Record(ctx context.Context, db Execer, e Entry) error { return record(ctx, db, e, true) }

func record(ctx context.Context, db Execer, e Entry, mandatory bool) error {
	if e.Result == "" {
		e.Result = resultOf(e.Action)
	}
	e.Details = redact(e.Details)
	details, err := json.Marshal(e.Details)
	if err != nil {
		return err
	}
	if e.Details == nil {
		details = []byte("{}")
	}
	var at any
	if !e.At.IsZero() {
		at = e.At
	}
	_, err = db.Exec(ctx,
		`INSERT INTO audit_log (user_id, company_id, action, entity, entity_id, ip, user_agent, details, request_id, result, at)
		 VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, '')::inet, NULLIF($7, ''), $8, NULLIF($9, ''), $10,
		         COALESCE($11::timestamptz, now()))`,
		e.UserID, e.CompanyID, e.Action, e.Entity, e.EntityID, e.IP, truncate(e.UserAgent, 400), details,
		middleware.GetReqID(ctx), e.Result, at)
	if err != nil {
		failures.Add(1)
		_, inTx := db.(pgx.Tx)
		slog.Error("SECURITY ALERT: audit entry not recorded", "action", e.Action, "in_transaction", inTx,
			"request_id", middleware.GetReqID(ctx))
		if mandatory && !inTx {
			e.Result = "refused"
		}
		spool(ctx, e, inTx)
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
	k = strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(k))
	for _, w := range []string{"password", "secret", "token", "otp", "recoverycode", "apikey", "authorization", "cookie", "passphrase", "privatekey"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// Normalise typed collections before walking them. Never fall back to raw
// input on an unsupported value or retain database error details in the spool.
func redact(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	raw, err := json.Marshal(m)
	var v map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err != nil || dec.Decode(&v) != nil {
		return map[string]any{"details_unavailable": true}
	}
	clean(v)
	return v
}
func clean(value any) {
	switch v := value.(type) {
	case []any:
		for _, x := range v {
			clean(x)
		}
	case map[string]any:
		for k, x := range v {
			if secretKey(k) {
				v[k] = "[redacted]"
			} else {
				clean(x)
			}
		}
	}
}

type spooled struct {
	ID uuid.UUID `json:"eventId"`
	Entry
	RequestID  string    `json:"requestId,omitempty"`
	SpooledAt  time.Time `json:"spooledAt"`
	RolledBack bool      `json:"rolledBack"` // the entry was in a transaction, so its change was not saved
	Error      string    `json:"error"`
}

const spoolFile = "audit-spool.jsonl"

// Publish immutable files with a random name. Another server never appends
// to an open/rotated file. An interrupted .tmp is retained for investigation.
func spool(ctx context.Context, e Entry, inTx bool) {
	dir := spoolDir.Load()
	if dir == nil || *dir == "" {
		slog.Error("SECURITY ALERT: audit spool disabled")
		return
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	ev := spooled{ID: uuid.New(), Entry: e, RequestID: middleware.GetReqID(ctx), SpooledAt: time.Now(), RolledBack: inTx, Error: "audit write failed"}
	if err := publish(*dir, ev); err != nil {
		slog.Error("SECURITY ALERT: audit spool not writable", "err", err)
	}
}

func publish(dir string, s spooled) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	prefix := filepath.Join(dir, "audit-spool-"+s.ID.String())
	f, err := os.OpenFile(prefix+".tmp", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(s)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(prefix+".tmp", prefix+".pending.jsonl")
}

// Reconcile also accepts the legacy multi-line spool after retiring old
// writers. The event ID is stable even if archiving fails after INSERT.
func Reconcile(ctx context.Context, db Execer, dir string) (int, error) {
	spoolMu.Lock()
	defer spoolMu.Unlock()
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	total := 0
	for _, file := range files {
		name := file.Name()
		if name != spoolFile && !(strings.HasPrefix(name, "audit-spool-") && strings.HasSuffix(name, ".pending.jsonl")) {
			continue
		}
		if !file.Type().IsRegular() {
			return total, errors.New("invalid spool file")
		}
		path := filepath.Join(dir, name)
		n, err := replay(ctx, db, path)
		total += n
		if err != nil {
			return total, err
		}
		done := filepath.Join(dir, "audit-spool-"+uuid.NewString()+".done.jsonl")
		if err := os.Rename(path, done); err != nil && !errors.Is(err, os.ErrNotExist) {
			return total, err
		}
	}
	return total, nil
}

func replay(ctx context.Context, db Execer, path string) (int, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 4096), 64<<20)
	n, line := 0, 0
	for sc.Scan() {
		line++
		var s spooled
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.UseNumber()
		if !json.Valid(sc.Bytes()) || dec.Decode(&s) != nil || s.Action == "" || s.At.IsZero() {
			return n, fmt.Errorf("invalid spool line %d", line)
		}
		if s.ID == uuid.Nil {
			s.ID = uuid.NewSHA1(uuid.NameSpaceOID, append([]byte(fmt.Sprintf("legacy:%d:", line)), sc.Bytes()...))
			if s.Action == "backup.deleted" || s.Action == "backup.downloaded" {
				s.Result = "refused"
			}
		}
		if s.Details == nil {
			s.Details = map[string]any{}
		}
		s.Details["reconciled"] = map[string]any{"spooledAt": s.SpooledAt, "rolledBack": s.RolledBack, "requestId": s.RequestID}
		if s.RolledBack {
			s.Result = "failed"
		}
		if s.Result == "" {
			s.Result = resultOf(s.Action)
		}
		details, err := json.Marshal(redact(s.Details))
		if err != nil {
			return n, err
		}
		tag, err := db.Exec(ctx, `INSERT INTO audit_log(user_id,company_id,action,entity,entity_id,ip,user_agent,details,result,at,request_id,spool_id)
 VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,'')::inet,NULLIF($7,''),$8,$9,$10,NULLIF($11,''),$12)
 ON CONFLICT(spool_id) DO NOTHING`, s.UserID, s.CompanyID, s.Action, s.Entity, s.EntityID, s.IP, truncate(s.UserAgent, 400), details, s.Result, s.At, s.RequestID, s.ID)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, sc.Err()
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

// DispatchRecorded checks one exact dispatch without exposing any audit records
// to the caller. Use the same scope for the reservation and outcome checks.
func DispatchRecorded(ctx context.Context, db Querier, e Entry, key string) (bool, error) {
	var recorded bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM audit_log
 WHERE user_id=$1 AND company_id=$2 AND entity_id=$3 AND action=$4
 AND result='success' AND details->>'dispatch'=$5)`, e.UserID, e.CompanyID, e.EntityID, e.Action, key).Scan(&recorded)
	return recorded, err
}
