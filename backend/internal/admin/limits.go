package admin

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

// Approval limits: the most a role lets its holders approve on a screen, e.g. purchase orders up
// to ₹50,000. A screen with no limit set means no limit.

type limitRow struct {
	Resource   string  `json:"resource"`
	Label      string  `json:"label"`
	CanApprove bool    `json:"canApprove"` // the role grants Approve on the screen
	MaxAmount  *string `json:"maxAmount"`  // rupees; null = no limit
}

// roleLimits lists every screen that can carry a limit, with the role's limit and whether the
// role lets its holders approve there at all.
func roleLimits(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, roleID uuid.UUID, granted map[string]authz.Action) ([]limitRow, error) {
	rows, err := q.Query(ctx, `SELECT r.code, l.max_amount::text FROM role_approval_limits l JOIN resources r ON r.id = l.resource_id
		WHERE l.role_id = $1`, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	set := map[string]string{}
	for rows.Next() {
		var res, amt string
		if err := rows.Scan(&res, &amt); err != nil {
			return nil, err
		}
		set[res] = amt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []limitRow{}
	for res, label := range authz.LimitLabels {
		row := limitRow{Resource: res, Label: label, CanApprove: granted[res]&authz.Approve != 0}
		if v, ok := set[res]; ok {
			row.MaxAmount = &v
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Resource < out[j].Resource })
	return out, nil
}

// saveRoleLimits replaces a role's approval limits. The body maps each screen to an amount in
// rupees, or to "" (or leaves it out) for no limit.
func (h *Handler) saveRoleLimits(w http.ResponseWriter, r *http.Request) {
	rid, ok := urlID(w, r, "roleID")
	if !ok {
		return
	}
	var in struct {
		Limits map[string]string `json:"limits"`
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
	supported, err := h.supportedActions(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	bad := map[string]string{}
	next := map[string]int64{}
	for res, v := range in.Limits {
		if _, ok := authz.LimitLabels[res]; !ok {
			bad["limits"] = fmt.Sprintf("%q cannot carry an approval limit.", res)
			continue
		}
		v = strings.ReplaceAll(strings.TrimSpace(v), ",", "")
		if v == "" {
			continue
		}
		p, ok := parseRupees(v)
		if !ok {
			bad["limits."+res] = "Enter an amount in rupees, up to 2 decimals, or leave it empty for no limit."
			continue
		}
		next[res] = p
	}
	if len(bad) > 0 {
		invalid(w, bad)
		return
	}
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `DELETE FROM role_approval_limits WHERE role_id = $1`, rid); err != nil {
			return err
		}
		if err := bumpHolders(q.ctx, tx, rid); err != nil {
			return err
		}
		set := map[string]string{}
		for res, p := range next {
			if _, err := tx.Exec(q.ctx, `INSERT INTO role_approval_limits (role_id, resource_id, max_amount, updated_by)
				VALUES ($1, $2, $3::bigint / 100.0, $4)`, rid, supported[res].id, p, q.p.UserID); err != nil {
				return err
			}
			set[authz.LimitLabels[res]] = formatPaise(p)
		}
		q.audit(tx, "role.approval_limits_saved", "role", rid.String(), map[string]any{"role": role.Name, "limits": set})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	granted, err := rolePerms(q.ctx, h.pool, rid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	limits, err := roleLimits(q.ctx, h.pool, rid, granted)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"limits": limits})
}

// parseRupees reads a non-negative amount with up to two decimals, as paise.
func parseRupees(s string) (int64, bool) {
	whole, frac, dot := strings.Cut(s, ".")
	if whole == "" || len(frac) > 2 || (dot && frac == "") || len(whole) > 15 {
		return 0, false
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 || strings.HasPrefix(whole, "+") {
		return 0, false
	}
	var f int64
	if frac != "" {
		if f, err = strconv.ParseInt((frac + "0")[:2], 10, 64); err != nil || strings.HasPrefix(frac, "+") || strings.HasPrefix(frac, "-") {
			return 0, false
		}
	}
	return w*100 + f, true
}

func formatPaise(p int64) string { return fmt.Sprintf("%d.%02d", p/100, p%100) }
