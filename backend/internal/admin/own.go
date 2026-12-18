package admin

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// Own records only: a role can grant a document screen for the records its holders created,
// e.g. a salesperson sees only their own orders. Stored as role_permissions.scope = 'own' on
// every action the role grants on the screen.

type ownRow struct {
	Resource string `json:"resource"`
	Label    string `json:"label"`
	CanView  bool   `json:"canView"` // the role lets its holders see the screen
	Own      bool   `json:"own"`
}

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// ownScreens reads the screens a role grants for own records only.
func ownScreens(ctx context.Context, q querier, roleID uuid.UUID) (map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT r.code FROM role_permissions rp JOIN resources r ON r.id = rp.resource_id
		WHERE rp.role_id = $1 AND rp.scope = 'own'`, roleID)
	if err != nil {
		return nil, err
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, c := range codes {
		out[c] = true
	}
	return out, nil
}

// roleOwn lists every screen that can be limited to own records, with the role's setting.
func roleOwn(ctx context.Context, q querier, roleID uuid.UUID, granted map[string]authz.Action) ([]ownRow, error) {
	own, err := ownScreens(ctx, q, roleID)
	if err != nil {
		return nil, err
	}
	out := []ownRow{}
	for res, label := range authz.OwnLabels {
		out = append(out, ownRow{Resource: res, Label: label, CanView: granted[res]&authz.View != 0, Own: own[res]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Resource < out[j].Resource })
	return out, nil
}

// saveRoleOwn sets which screens the role grants for own records only. Body: {"resources": [...]}.
func (h *Handler) saveRoleOwn(w http.ResponseWriter, r *http.Request) {
	rid, ok := urlID(w, r, "roleID")
	if !ok {
		return
	}
	var in struct {
		Resources []string `json:"resources"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	role, ok := h.findRole(w, q, rid)
	if !ok {
		return
	}
	if !role.CanEdit {
		forbidden(w, role.ReadOnlyReason)
		return
	}
	granted, err := rolePerms(q.ctx, h.pool, rid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	prev, err := ownScreens(q.ctx, h.pool, rid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	next := map[string]bool{}
	for _, res := range in.Resources {
		label, ok := authz.OwnLabels[res]
		if !ok {
			invalid(w, map[string]string{"resources": fmt.Sprintf("%q cannot be limited to own records.", res)})
			return
		}
		if granted[res]&authz.View == 0 {
			invalid(w, map[string]string{"resources": fmt.Sprintf("This role cannot see %s, so there is nothing to limit.", label)})
			return
		}
		next[res] = true
	}
	// Lifting the limit gives the role everyone's records; an editor who sees only their own
	// there cannot give more than they hold.
	for res := range prev {
		if !next[res] && q.scope.Perms.OwnOnly(res) {
			forbidden(w, fmt.Sprintf("You see only your own %s, so you cannot let this role see everyone's.", authz.OwnLabels[res]))
			return
		}
	}
	codes := []string{}
	labels := []string{}
	for res := range next {
		codes = append(codes, res)
		labels = append(labels, authz.OwnLabels[res])
	}
	sort.Strings(labels)
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `UPDATE role_permissions rp
			SET scope = CASE WHEN r.code = ANY($2) THEN 'own' ELSE 'all' END
			FROM resources r WHERE r.id = rp.resource_id AND rp.role_id = $1`, rid, codes); err != nil {
			return err
		}
		if err := bumpHolders(q.ctx, tx, rid); err != nil {
			return err
		}
		q.audit(tx, "role.own_records_saved", "role", rid.String(), map[string]any{"role": role.Name, "screens": labels})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	own, err := roleOwn(q.ctx, h.pool, rid, granted)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"own": own})
}
