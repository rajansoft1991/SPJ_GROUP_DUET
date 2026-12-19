package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"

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

func roleOwn(granted map[string]authz.Action, own map[string]bool) []ownRow {
	out := []ownRow{}
	for res, label := range authz.OwnLabels {
		out = append(out, ownRow{Resource: res, Label: label, CanView: granted[res]&authz.View != 0, Own: own[res]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Resource < out[j].Resource })
	return out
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
	next := map[string]bool{}
	for _, res := range in.Resources {
		if _, ok := authz.OwnLabels[res]; !ok {
			invalid(w, map[string]string{"resources": fmt.Sprintf("%q cannot be limited to own records.", res)})
			return
		}
		next[res] = true
	}
	codes := []string{}
	labels := []string{}
	for res := range next {
		codes = append(codes, res)
		labels = append(labels, authz.OwnLabels[res])
	}
	sort.Strings(labels)
	var granted map[string]authz.Action
	noView := errors.New("only screens with View can be limited to own records")
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := lockRole(q.ctx, tx, rid); err != nil {
			return err
		}
		var prev map[string]bool
		var err error
		granted, prev, err = rolePerms(q.ctx, tx, rid)
		if err != nil {
			return err
		}
		for res := range next {
			if granted[res]&authz.View == 0 {
				return noView
			}
		}
		// Lifting ownership exposes every existing action and its ceiling.
		// Check the role's level, not whichever branch the editor selected.
		widened := map[string]authz.Action{}
		for res := range prev {
			if !next[res] {
				widened[res] = granted[res]
			}
		}
		caps, err := roleCeilings(q.ctx, tx, rid)
		if err != nil {
			return err
		}
		if ok, _ := q.actor.covers(q.scopeNode(role), widened, caps, next); !ok {
			return errDelegation
		}
		if _, err := tx.Exec(q.ctx, `UPDATE role_permissions rp
			SET scope = CASE WHEN r.code = ANY($2) THEN 'own' ELSE 'all' END
			FROM resources r WHERE r.id = rp.resource_id AND rp.role_id = $1`, rid, codes); err != nil {
			return err
		}
		if err := bumpHolders(q.ctx, tx, rid); err != nil {
			return err
		}
		var changed []string
		for res := range widened {
			changed = append(changed, res)
		}
		if err := q.checkCombined(tx, q.scopeNode(role), rid, nil, changed); err != nil {
			return err
		}
		q.audit(tx, "role.own_records_saved", "role", rid.String(), map[string]any{"role": role.Name, "screens": labels})
		return nil
	})
	if errors.Is(err, noView) {
		invalid(w, map[string]string{"resources": err.Error()})
		return
	}
	if errors.Is(err, errDelegation) {
		forbidden(w, err.Error())
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	own := roleOwn(granted, next)
	httpx.JSON(w, http.StatusOK, map[string]any{"own": own})
}
