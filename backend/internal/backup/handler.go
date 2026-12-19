package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// The longest a backup, an upload or a restore may take.
const longJob = 30 * time.Minute

// maxUpload is the largest backup file that can be uploaded.
const maxUpload = 2 << 30

type Handler struct {
	pool  *pgxpool.Pool
	store *Store
	// afterRestore brings a restored database up to this version of the app: migrations, the
	// one-off fills run at start, and fresh permission caches.
	afterRestore func(context.Context) error

	mu        sync.Mutex  // one backup or restore at a time
	restoring atomic.Bool // set while a restore runs: every other request waits outside
	// inFlight counts requests inside Guard, the restore request itself included. A restore sets
	// restoring first and then waits for the others to finish, so no write is accepted after the
	// safety copy.
	inFlight atomic.Int64
	// drainWait is how long a restore waits for running requests before giving up unchanged.
	drainWait time.Duration
	// incomplete is set when a restore was committed but its release has not finished: by a
	// failed release after an in-app restore, or when the database carries a restore_pending row
	// (MarkIncomplete). The row is the record that lasts across a restart (R1-6, R2-3); this flag
	// only spares a query on every request. It clears once verify finds the row gone and the
	// database ready, and then onReopen drops every permission cached before the restore.
	incomplete atomic.Bool
	lastVerify atomic.Int64
	verify     func(ctx context.Context) error
	onRestore  func(running bool)
	onReopen   func()
}

func NewHandler(pool *pgxpool.Pool, store *Store, afterRestore func(context.Context) error) *Handler {
	return &Handler{pool: pool, store: store, afterRestore: afterRestore, drainWait: time.Minute}
}

// Restoring reports whether an in-app restore is running (readiness, F11).
func (h *Handler) Restoring() bool { return h.restoring.Load() }

// OnRestore sets what to call when a restore starts (running true: readiness drops its last state
// at once) and when it has ended, however it ended (running false: readiness checks again now).
func (h *Handler) OnRestore(f func(running bool)) { h.onRestore = f }

// SetVerify sets how an unfinished restore is found put right: f returns nil once the database is
// ready for this build and no restore_pending row is left (release.Check).
func (h *Handler) SetVerify(f func(ctx context.Context) error) { h.verify = f }

// OnReopen sets what to call once an unfinished restore has been put right, before any business
// request is let in again: the permission caches are dropped (R2-3).
func (h *Handler) OnReopen(f func()) { h.onReopen = f }

// MarkIncomplete holds business requests back until verify passes; readiness calls it when the
// database carries a restore_pending row, however the restore was made.
func (h *Handler) MarkIncomplete() {
	if !h.incomplete.Swap(true) {
		slog.Warn("restore: the database holds a restore whose release has not finished; business requests wait")
	}
}

// RestoreIncomplete reports whether a restore was committed but its release failed and no
// release has put it right since. It checks again each time and clears itself once verified.
func (h *Handler) RestoreIncomplete(ctx context.Context) bool {
	if !h.incomplete.Load() {
		return false
	}
	// At most one verification a second, however many requests ask.
	now := time.Now().UnixNano()
	last := h.lastVerify.Load()
	if now-last < int64(time.Second) || !h.lastVerify.CompareAndSwap(last, now) {
		return true
	}
	if h.verify == nil || h.verify(ctx) != nil {
		return true
	}
	// Permissions cached before the restore are dropped before the first request goes in.
	if h.onReopen != nil {
		h.onReopen()
	}
	if h.incomplete.CompareAndSwap(true, false) {
		slog.Info("restore: a release has finished on the restored database; serving again")
	}
	return false
}

// Guard turns requests away while a restore replaces the database under them, and after a
// restore whose release failed until a release has put it right.

func (h *Handler) Guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Count the request before looking at the flag: a restore sets the flag before it counts, so
		// one of the two always sees the other.
		h.inFlight.Add(1)
		defer h.inFlight.Add(-1)
		if h.RestoreIncomplete(r.Context()) {
			w.Header().Set("Retry-After", "30")
			httpx.Fail(w, http.StatusServiceUnavailable, "not_ready",
				"The service is not ready: a backup was restored but bringing it up to this version failed. An administrator must run the release on the server.")
			return
		}
		if h.restoring.Load() {
			w.Header().Set("Retry-After", "30")
			httpx.Fail(w, http.StatusServiceUnavailable, "restoring",
				"The database is being restored from a backup. Please try again in a minute.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// drain waits until the restore request is the only one inside Guard. It reports false when other
// requests are still running after drainWait.
func (h *Handler) drain(ctx context.Context) bool {
	deadline := time.Now().Add(h.drainWait)
	for h.inFlight.Load() > 1 {
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// Routes mounts /admin/backups inside /c/{companyID}. Backups hold every company of every
// group, so only super admins may use them.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/admin/backups", func(r chi.Router) {
		r.Use(superAdminOnly)
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Post("/upload", h.upload)
		r.With(authz.ProtectDownload).Get("/{name}/download", h.download)
		r.Post("/{name}/restore", h.restore)
		r.Delete("/{name}", h.delete)
	})
}

func superAdminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := auth.FromContext(r.Context())
		if p == nil || !p.SuperAdmin {
			httpx.Fail(w, http.StatusForbidden, "forbidden", "Only a super admin can work with database backups.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allowLong lifts the server's read and write time limits for one slow request.
func allowLong(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(longJob + time.Minute)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
}

// Never include tool output, filenames or connection details in diagnostics.
func logBackupError(r *http.Request, operation string, err error) {
	slog.Error(operation, "request_id", middleware.GetReqID(r.Context()), "error_type", fmt.Sprintf("%T", err))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	files, err := h.store.List()
	if err != nil {
		logBackupError(r, "list backups", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "The backup folder could not be read.")
		return
	}
	problem := ""
	if err := h.store.Check(); err != nil {
		logBackupError(r, "check backup tools", err)
		problem = "Backup tools are unavailable. Check the server configuration."
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"files": files, "folder": "Private server backup directory", "problem": problem})
}

// note records a backup action. Download and delete record first and are refused when the
// audit trail cannot be written (B05 F27); create and upload record after the file exists, and a
// failed entry is alerted and spooled for reconciliation.
func (h *Handler) note(r *http.Request, action, name string, details map[string]any) error {
	p := auth.FromContext(r.Context())
	e := audit.Entry{Action: action, Entity: "backup", EntityID: name, IP: httpx.ClientIP(r),
		UserAgent: r.UserAgent(), Details: details}
	if p != nil {
		e.UserID = &p.UserID
	}
	if sc := authz.ScopeFrom(r.Context()); sc != nil {
		e.CompanyID = &sc.Perms.Company.ID
	}
	if action == "backup.download_requested" || action == "backup.delete_requested" || action == "backup.restore_requested" {
		return audit.Record(r.Context(), h.pool, e)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	audit.Write(ctx, h.pool, e)
	return nil
}

func auditDown(w http.ResponseWriter) {
	httpx.Fail(w, http.StatusServiceUnavailable, "audit_unavailable",
		"This cannot be done now because the audit trail cannot be written. Nothing was changed. Please try again later.")
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	allowLong(w)
	if !h.mu.TryLock() {
		httpx.Fail(w, http.StatusConflict, "busy", "Another backup or restore is running. Please wait for it to finish.")
		return
	}
	defer h.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), longJob)
	defer cancel()
	f, err := h.store.Create(ctx, "spj_group_duet-")
	if err != nil {
		logBackupError(r, "create backup", err)
		httpx.Fail(w, http.StatusInternalServerError, "backup_failed", "The backup could not be made. Check server storage and backup tools.")
		return
	}
	_ = h.note(r, "backup.created", f.Name, map[string]any{"size": f.Size}) // alerted and spooled on failure
	httpx.JSON(w, http.StatusCreated, f)
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request) {
	allowLong(w)
	if err := h.store.Check(); err != nil {
		logBackupError(r, "check backup tools", err)
		httpx.Fail(w, http.StatusInternalServerError, "backup_failed", "Backup tools are unavailable.")
		return
	}
	original := r.URL.Query().Get("filename")
	if !strings.HasSuffix(strings.ToLower(original), ".dump") {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Choose a backup file ending in .dump.",
			map[string]string{"file": "Choose a backup file ending in .dump."})
		return
	}
	if r.ContentLength > maxUpload {
		httpx.Fail(w, 413, "too_large", "The file is larger than 2 GiB.")
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxUpload)
	ctx, cancel := context.WithTimeout(r.Context(), longJob)
	defer cancel()
	f, err := h.store.Save(ctx, original, body)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		httpx.FailFields(w, http.StatusRequestEntityTooLarge, "too_large", "The file is larger than 2 GiB.",
			map[string]string{"file": "The file is larger than 2 GiB."})
		return
	case errors.Is(err, ErrNotBackup):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "This file is not a database backup made by SPJ GROUP ERP or pg_dump.",
			map[string]string{"file": "This file is not a database backup made by SPJ GROUP ERP or pg_dump."})
		return
	case err != nil:
		logBackupError(r, "upload backup", err)
		httpx.Fail(w, http.StatusInternalServerError, "upload_failed", "The file could not be saved. Please try again.")
		return
	}
	_ = h.note(r, "backup.uploaded", f.Name, map[string]any{"size": f.Size}) // alerted and spooled on failure
	httpx.JSON(w, http.StatusCreated, f)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	allowLong(w)
	name := chi.URLParam(r, "name")
	_, err := h.store.Path(name)
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "That backup is not there any more.")
		return
	}
	f, err := os.OpenInRoot(h.store.Dir(), name)
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "That backup is not there any more.")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		logBackupError(r, "read backup", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "The backup could not be read.")
		return
	}
	if h.note(r, "backup.download_requested", name, nil) != nil {
		auditDown(w)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	sent := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
	http.ServeContent(sent, r, name, info.ModTime(), f)
	length, lengthErr := strconv.ParseInt(w.Header().Get("Content-Length"), 10, 64)
	if (sent.Status() == 200 || sent.Status() == 206) && lengthErr == nil && int64(sent.BytesWritten()) == length && length > 0 {
		_ = h.note(r, "backup.downloaded", name, map[string]any{"bytes": length})
	} else {
		_ = h.note(r, "backup.download_failed", name, nil)
	}
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !h.mu.TryLock() {
		httpx.Fail(w, http.StatusConflict, "busy", "Another backup or restore is running. Please wait for it to finish.")
		return
	}
	defer h.mu.Unlock()
	if _, err := h.store.Path(name); err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "That backup is not there any more.")
		return
	}
	if h.note(r, "backup.delete_requested", name, nil) != nil {
		auditDown(w)
		return
	}
	if err := h.store.Delete(name); err != nil {
		_ = h.note(r, "backup.delete_failed", name, nil)
		if errors.Is(err, os.ErrNotExist) {
			httpx.Fail(w, http.StatusNotFound, "not_found", "That backup is not there any more.")
			return
		}
		logBackupError(r, "delete backup", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "The backup could not be deleted.")
		return
	}
	_ = h.note(r, "backup.deleted", name, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request) {
	allowLong(w)
	var in struct {
		Confirm string `json:"confirm"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Confirm != "RESTORE" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Type RESTORE to confirm.",
			map[string]string{"confirm": "Type RESTORE to confirm."})
		return
	}
	name := chi.URLParam(r, "name")
	if _, err := h.store.Path(name); err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "That backup is not there any more.")
		return
	}
	if !h.mu.TryLock() {
		httpx.Fail(w, http.StatusConflict, "busy", "Another backup or restore is running. Please wait for it to finish.")
		return
	}
	defer h.mu.Unlock()
	// The restore goes on even if the browser goes away: stopping halfway is never wanted.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), longJob)
	defer cancel()

	// Turn new requests away and let running ones finish, so that every write the app accepted is in
	// the safety copy and none is made after it.
	h.restoring.Store(true)
	if h.onRestore != nil {
		h.onRestore(true)
	}
	if !h.drain(ctx) {
		h.endRestore()
		httpx.Fail(w, http.StatusConflict, "busy",
			"Nothing was restored, because other requests were still running. Please try again in a minute.")
		return
	}

	// Require a durable attempt after draining requests and before creating
	// any safety file. An audit outage must also stop a restore before it starts.
	// Request IDs can be supplied by the client. Also correlate each attempt by
	// a server-generated ID retained in the safety copy and the terminal record.
	details := map[string]any{"file": name, "restoreId": uuid.NewString()}
	if p := auth.FromContext(r.Context()); p != nil {
		details["actorId"] = p.UserID.String()
	}
	if err := h.note(r, "backup.restore_requested", name, details); err != nil {
		h.endRestore()
		auditDown(w)
		return
	}
	// A terminal note uses a separate timeout and is spooled on audit failure.
	stop := func(action, stage string) {
		details["stage"], details["committed"] = stage, false
		_ = h.note(r, action, name, details)
		h.endRestore()
	}
	safety, err := h.store.Create(ctx, "before-restore-")
	if err != nil {
		stop("backup.restore_failed", "safety_copy")
		logBackupError(r, "backup before restore", err)
		httpx.Fail(w, http.StatusInternalServerError, "backup_failed",
			"Nothing was restored because the safety copy could not be made.")
		return
	}
	details["safetyCopy"] = safety.Name

	// The safety copy may take minutes. Recheck the live session and rights
	// immediately before handing off to the maintenance process.
	if err := db.WithTx(ctx, h.pool, func(tx pgx.Tx) error {
		if err := auth.RecheckInTx(ctx, tx); err != nil {
			return err
		}
		return auth.CheckDeadline(ctx, tx)
	}); err != nil {
		stop("backup.restore_refused", "authorization")
		httpx.Fail(w, 409, "access_changed", "Unable to confirm current access. Nothing was restored.")
		return
	}
	err = h.store.RestorePending(ctx, name)
	if errors.Is(err, ErrNotBackup) {
		stop("backup.restore_refused", "validation")
		httpx.Fail(w, http.StatusUnprocessableEntity, "validation", "This file is not a database backup, so nothing was restored.")
		return
	}
	if err != nil {
		stop("backup.restore_failed", "restore")
		logBackupError(r, "restore backup", err)
		httpx.Fail(w, http.StatusInternalServerError, "restore_failed", "Nothing was restored. Verify the selected backup and server configuration.")
		return
	}

	// The database has committed. A release failure cannot undo the restore.
	h.pool.Reset()
	err = h.afterRestore(ctx)
	if err != nil {
		h.incomplete.Store(true)
	}
	// The restored database may not know the original actor or company.
	// Keep the actor ID in details even when a foreign key cannot be used.
	noteCtx, done := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer done()
	details["committed"], details["stage"] = true, "complete"
	entry := audit.Entry{Action: "backup.restored", Entity: "backup", EntityID: name,
		IP: httpx.ClientIP(r), UserAgent: r.UserAgent(), Details: details}
	if err != nil {
		entry.Action, entry.Result = "backup.restore_incomplete", "failed"
		details["stage"] = "release"
	}
	if sc := authz.ScopeFrom(r.Context()); sc != nil {
		var known bool
		if h.pool.QueryRow(noteCtx, `SELECT EXISTS (SELECT 1 FROM companies WHERE id = $1)`, sc.Perms.Company.ID).Scan(&known) == nil && known {
			entry.CompanyID = &sc.Perms.Company.ID
		}
	}
	audit.Write(noteCtx, h.pool, entry)
	h.endRestore()
	if err != nil {
		logBackupError(r, "after restore", err)
		httpx.Fail(w, http.StatusInternalServerError, "restore_incomplete",
			"The backup was restored, but bringing it up to this version of the app failed, so the app stays closed to business requests. "+
				"Run api -release -while-serving on the server to finish it.")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"restored": name, "safetyCopy": safety.Name})
}

// endRestore lets requests in again (Guard still holds them back after a failed release) and has
// readiness check again before the answer goes out.
func (h *Handler) endRestore() {
	h.restoring.Store(false)
	if h.onRestore != nil {
		h.onRestore(false)
	}
}
