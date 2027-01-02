package mpump

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/plugin"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// The request plumbing of the module: the same rules as every plug-in module (the company scope, the
// branches the module is on at and the user may act at, the module's lock against a switch-off).

type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	perms   *authz.PermissionSet
	company uuid.UUID
	active  map[uuid.UUID]bool
	// corrected: shifts in correction locked by this request; checkKept runs on each before commit (MP-15).
	corrected map[uuid.UUID]bool
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	q := &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), active: activeFrom(r.Context())}
	if s != nil && s.Perms != nil {
		q.perms, q.company = s.Perms, s.Perms.Company.ID
	}
	return q
}

type fieldErrors map[string]string

func (fieldErrors) Error() string { return "validation" }

func problem(status int, code, msg string) error {
	return &httpx.Problem{Status: status, Code: code, Message: msg}
}

var errNoAccess = errors.New("no access")

var errStateChanged = &httpx.Problem{Status: http.StatusConflict, Code: "module_state_changed",
	Message: "The Moving Pump was switched off or removed here just now, so nothing was saved. Reload the page."}

// tx runs fn scoped to the company and to the branches the user may act at for the right that are also
// switched on for the module.
func (h *Handler) tx(q *req, res string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(res, a)
	var on []uuid.UUID
	for b := range q.active {
		if all || contains(ids, b) {
			on = append(on, b)
		}
	}
	if len(on) == 0 {
		return errNoAccess
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, on, func(tx pgx.Tx) error {
		if err := plugin.UseLock(q.ctx, tx, Code, q.company); err != nil {
			return err
		}
		now, reason, err := plugin.ActiveState(q.ctx, tx, Code, q.company, on)
		if err != nil {
			return err
		}
		if reason != "" {
			return errStateChanged
		}
		for _, b := range on {
			if !now[b] {
				return errStateChanged
			}
		}
		if err := fn(tx); err != nil {
			return err
		}
		for shift := range q.corrected {
			if err := checkKept(q, tx, shift); err != nil {
				return err
			}
		}
		return nil
	})
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func reply(w http.ResponseWriter, r *http.Request, err error) {
	var fe fieldErrors
	var pg *pgconn.PgError
	var short *stock.ShortError
	switch {
	case errors.As(err, &fe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fe)
	case errors.Is(err, errNoAccess):
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "This entry was not found.")
	case errors.As(err, &short):
		// A stock-out the stock engine refused is the business's answer, not a server fault.
		httpx.Fail(w, http.StatusConflict, "short_stock", short.Msg)
	case errors.As(err, &pg) && pg.Code == "23505":
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fieldErrors{"code": "This code or entry already exists here."})
	default:
		httpx.Internal(w, r, err)
	}
}

func (q *req) audit(tx pgx.Tx, action, entity, id string, details map[string]any) {
	audit.Write(q.ctx, tx, audit.Entry{UserID: &q.p.UserID, CompanyID: &q.company, Action: "mpump." + action, Entity: entity, EntityID: id,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details})
}

// branchAllowed is true when the module is on at the branch and the person holds the action there.
func (q *req) branchAllowed(res string, a authz.Action, branch uuid.UUID) bool {
	if !q.active[branch] {
		return false
	}
	all, ids := q.perms.Branches(res, a)
	return all || contains(ids, branch)
}

// fixed reads a decimal with scale digits; negative refused unless neg.
func fixed(v tax.Dec, scale int, neg bool, f fieldErrors, field, msg string) int64 {
	s := strings.TrimSpace(string(v))
	sign := int64(1)
	if neg && strings.HasPrefix(s, "-") {
		s, sign = s[1:], -1
	}
	n, err := tax.ParseFixed(s, scale)
	n *= sign
	if err != nil || (!neg && n < 0) {
		f[field] = msg
		return 0
	}
	return n
}

// optDec reads an optional decimal with scale digits, at least zero; empty is nil.
func optDec(v tax.Dec, scale int, f fieldErrors, field, msg string) *string {
	s := strings.TrimSpace(string(v))
	if s == "" {
		return nil
	}
	n, err := tax.ParseFixed(s, scale)
	if err != nil || n < 0 {
		f[field] = msg
		return nil
	}
	x := tax.FormatFixed(n, scale)
	return &x
}

func nilIfBlank(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// MP-07: a line or money entry may carry one Idempotency-Key. The same key with the same body is
// one submission: a retry after a lost answer gets the first answer and saves nothing twice; the
// same key with another body is refused. A request without a key is saved as before.
func optionalKey(r *http.Request) (*uuid.UUID, error) {
	if len(r.Header.Values("Idempotency-Key")) == 0 {
		return nil, nil
	}
	k, msg := idem.CreateKey(r)
	if msg != "" {
		return nil, fieldErrors{"idempotencyKey": msg}
	}
	return &k, nil
}

// replayOf holds the key in the transaction and answers the first submission's id when this is a
// replay of it.
func replayOf(q *req, tx pgx.Tx, key *uuid.UUID) (uuid.UUID, bool, error) {
	held, err := idem.HoldReq(q.ctx, tx, q.company, key, q.r, httpx.Raw(q.r))
	if err != nil || !held {
		return uuid.Nil, false, err
	}
	s, err := idem.Load(q.ctx, tx, q.company, *key)
	if err != nil {
		return uuid.Nil, false, err
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, false, errors.New("the earlier submission left no answer")
	}
	return id, true, nil
}

// keepAnswer saves the new id as the key's answer.
func keepAnswer(q *req, tx pgx.Tx, key *uuid.UUID, id uuid.UUID) error {
	if key == nil {
		return nil
	}
	return idem.Save(q.ctx, tx, q.company, *key, id.String())
}
