package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

type roleRow struct {
	ID             uuid.UUID `json:"id"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	System         bool      `json:"system"`
	Scope          string    `json:"scope"` // template | group | company
	Permissions    int       `json:"permissions"`
	Users          int       `json:"users"` // people holding it in this company
	CanEdit        bool      `json:"canEdit"`
	CanDelete      bool      `json:"canDelete"`
	ReadOnlyReason string    `json:"readOnlyReason,omitempty"`
}

// usableRoles lists the roles that can be granted in this company: platform templates,
// the group's roles and the company's own roles.
func (h *Handler) usableRoles(q *req) ([]roleRow, error) {
	args := append([]any{q.nodes.group.ID, q.company}, q.nodes.coverArgs()...)
	rows, err := h.pool.Query(q.ctx, `
		SELECT r.id, r.code, r.name, COALESCE(r.description, ''), r.is_system,
		       CASE WHEN r.company_id IS NOT NULL THEN 'company' WHEN r.group_id IS NOT NULL THEN 'group' ELSE 'template' END,
		       (SELECT count(*) FROM role_permissions rp WHERE rp.role_id = r.id),
		       (SELECT count(DISTINCT ra.user_id) FROM role_assignments ra WHERE ra.role_id = r.id AND `+coversSQL(3)+`)
		  FROM roles r
		 WHERE r.deleted_at IS NULL
		   AND ((r.group_id IS NULL AND r.company_id IS NULL) OR (r.group_id = $1 AND r.company_id IS NULL) OR r.company_id = $2)
		 ORDER BY r.is_system DESC, (r.company_id IS NOT NULL), r.name`, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (roleRow, error) {
		var x roleRow
		err := r.Scan(&x.ID, &x.Code, &x.Name, &x.Description, &x.System, &x.Scope, &x.Permissions, &x.Users)
		return x, err
	})
	for i := range list {
		q.roleAccess(&list[i])
	}
	return list, err
}

// roleAccess decides who may change a role: built-in roles never; templates only super admins;
// group roles only group administrators (they apply to every company); company roles the company's admins.
func (q *req) roleAccess(x *roleRow) {
	switch {
	case x.System:
		x.ReadOnlyReason = "Built-in role. It always includes every permission."
	case x.Scope == "template":
		x.CanEdit = q.p.SuperAdmin
		x.ReadOnlyReason = "Platform template. Only a super admin can change it."
	case x.Scope == "group":
		x.CanEdit = q.actor.can(q.nodes.group, "admin.role", authz.Edit)
		x.ReadOnlyReason = "Shared by every company in " + q.nodes.group.Name + ". Only group administrators can change it."
	default:
		x.CanEdit = q.actor.can(q.nodes.company, "admin.role", authz.Edit)
		x.CanDelete = q.actor.can(q.nodes.company, "admin.role", authz.Delete)
		x.ReadOnlyReason = "You need permission to edit roles in this company."
	}
	if x.CanEdit {
		x.ReadOnlyReason = ""
	}
}

// scopeNode is where a role's permissions are checked against the editor's own.
func (q *req) scopeNode(x *roleRow) node {
	if x.Scope == "company" {
		return q.nodes.company
	}
	return q.nodes.group
}

func (h *Handler) findRole(w http.ResponseWriter, q *req, id uuid.UUID) (*roleRow, bool) {
	roles, err := h.usableRoles(q)
	if err != nil {
		httpx.Internal(w, q.r, err)
		return nil, false
	}
	for i := range roles {
		if roles[i].ID == id {
			return &roles[i], true
		}
	}
	httpx.Fail(w, http.StatusNotFound, "not_found", "Role not found.")
	return nil, false
}

func (h *Handler) listRoles(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	roles, err := h.usableRoles(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"roles":     roles,
		"canCreate": q.actor.can(q.nodes.company, "admin.role", authz.Create),
	})
}

type matrixResource struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Supported []string `json:"supported"`
	Granted   []string `json:"granted"`
	Grantable []string `json:"grantable"` // what this editor may add (their own permissions)
}

type matrixModule struct {
	Code      string           `json:"code"`
	Name      string           `json:"name"`
	Enabled   bool             `json:"enabled"` // switched on for this company
	Resources []matrixResource `json:"resources"`
}

func (h *Handler) getRole(w http.ResponseWriter, r *http.Request) {
	rid, ok := urlID(w, r, "roleID")
	if !ok {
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
	granted, scopes, err := rolePerms(q.ctx, h.pool, rid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	caps, err := roleCeilings(q.ctx, h.pool, rid)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	place := q.scopeNode(role)
	modules, err := h.screens(q, func(res string, supported authz.Action) (authz.Action, authz.Action) {
		grantable := supported
		if !q.p.SuperAdmin {
			held := q.actor.at(place, res, scopes[res])
			grantable &= held.bits
			if !held.allows(caps.amount(res)) {
				grantable &^= authz.Approve
			}
		}
		return granted[res] & supported, grantable
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	limits := q.roleLimits(role, granted, caps, scopes)
	own := roleOwn(granted, scopes)
	httpx.JSON(w, http.StatusOK, map[string]any{"role": role, "modules": modules, "limits": limits, "own": own})
}

// catalogue lists every module and screen with the actions it supports, for pickers.
func (h *Handler) catalogue(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	modules, err := h.screens(q, nil)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"modules": modules})
}

// screens lists every module and its screens with the actions each supports, marking the
// modules switched on for this company. fill, when given, supplies the granted and grantable actions.
func (h *Handler) screens(q *req, fill func(res string, supported authz.Action) (granted, grantable authz.Action)) ([]matrixModule, error) {
	rows, err := h.pool.Query(q.ctx, `
		SELECT m.code, m.name,
		       EXISTS (SELECT 1 FROM company_enabled_modules em WHERE em.company_id = $1 AND em.module_id = m.id),
		       r.code, r.name, bit_or(a.bit)
		  FROM resources r
		  JOIN modules m           ON m.id = r.module_id
		  JOIN resource_actions ra ON ra.resource_id = r.id
		  JOIN actions a           ON a.id = ra.action_id
		 GROUP BY m.code, m.name, m.sort_order, m.id, r.code, r.name, r.sort_order
		 ORDER BY m.sort_order, r.sort_order`, q.company)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	modules := []matrixModule{}
	for rows.Next() {
		var mCode, mName, rCode, rName string
		var enabled bool
		var bits int64
		if err := rows.Scan(&mCode, &mName, &enabled, &rCode, &rName, &bits); err != nil {
			return nil, err
		}
		if len(modules) == 0 || modules[len(modules)-1].Code != mCode {
			modules = append(modules, matrixModule{Code: mCode, Name: mName, Enabled: enabled, Resources: []matrixResource{}})
		}
		supported := authz.Action(bits)
		var granted, grantable authz.Action
		if fill != nil {
			granted, grantable = fill(rCode, supported)
		}
		m := &modules[len(modules)-1]
		m.Resources = append(m.Resources, matrixResource{Code: rCode, Name: rName, Supported: supported.Names(),
			Granted: granted.Names(), Grantable: grantable.Names()})
	}
	return modules, rows.Err()
}

var roleCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,39}$`)

type roleInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (in *roleInput) check() map[string]string {
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	f := map[string]string{}
	if httpx.CharCount(in.Name) < 2 || httpx.CharCount(in.Name) > 60 {
		f["name"] = "Use 2 to 60 characters."
	}
	if httpx.CharCount(in.Description) > 200 {
		f["description"] = "Keep it under 200 characters."
	}
	return f
}

func (h *Handler) createRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
		roleInput
		CopyFrom *uuid.UUID `json:"copyFrom"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	fields := in.check()
	if !roleCode.MatchString(in.Code) {
		fields["code"] = "Use 2 to 40 capital letters, digits or _, starting with a letter."
	}
	if len(fields) > 0 {
		invalid(w, fields)
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	if !q.actor.can(q.nodes.company, "admin.role", authz.Create) {
		forbidden(w, "You do not have permission to create roles in this company.")
		return
	}
	roles, err := h.usableRoles(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	for _, x := range roles {
		if x.Code == in.Code {
			invalid(w, map[string]string{"code": "A role with this code already exists here."})
			return
		}
	}
	var copyName string
	if in.CopyFrom != nil {
		found := false
		for _, x := range roles {
			if x.ID == *in.CopyFrom {
				found, copyName = true, x.Name
			}
		}
		if !found {
			invalid(w, map[string]string{"copyFrom": "Choose a role available in this company."})
			return
		}
		copied, own, err := rolePerms(q.ctx, h.pool, *in.CopyFrom)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		caps, err := roleCeilings(q.ctx, h.pool, *in.CopyFrom)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if ok, missing := q.actor.covers(q.nodes.company, copied, caps, own); !ok {
			forbidden(w, fmt.Sprintf("You cannot copy %s: it includes permissions you do not hold (%s).", copyName, missing))
			return
		}
	}

	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx,
			`INSERT INTO roles (id, group_id, company_id, code, name, description) VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))`,
			id, q.nodes.group.ID, q.company, in.Code, in.Name, in.Description); err != nil {
			return err
		}
		if in.CopyFrom != nil {
			if err := q.checkRoleTx(tx, q.nodes.company, *in.CopyFrom); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO role_approval_limits(role_id,resource_id,max_amount,updated_by) SELECT $1,resource_id,max_amount,$3 FROM role_approval_limits WHERE role_id=$2`, id, *in.CopyFrom, q.p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx,
				`INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
				 SELECT $1, resource_id, action_id, scope FROM role_permissions WHERE role_id = $2`, id, *in.CopyFrom); err != nil {
				return err
			}
		}
		details := map[string]any{"role": in.Name, "code": in.Code}
		if copyName != "" {
			details["copiedFrom"] = copyName
		}
		q.audit(tx, "role.created", "role", id.String(), details)
		return nil
	})
	if errors.Is(err, errDelegation) {
		forbidden(w, errDelegation.Error())
		return
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		invalid(w, map[string]string{"code": "A role with this code already exists here."})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *Handler) updateRole(w http.ResponseWriter, r *http.Request) {
	rid, ok := urlID(w, r, "roleID")
	if !ok {
		return
	}
	var in roleInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if f := in.check(); len(f) > 0 {
		invalid(w, f)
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
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `UPDATE roles SET name = $2, description = NULLIF($3, '') WHERE id = $1`,
			rid, in.Name, in.Description); err != nil {
			return err
		}
		q.audit(tx, "role.updated", "role", rid.String(), map[string]any{"role": in.Name, "previousName": role.Name})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch() // role names appear in every user's grant list
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) saveRolePermissions(w http.ResponseWriter, r *http.Request) {
	rid, ok := urlID(w, r, "roleID")
	if !ok {
		return
	}
	var in struct {
		Permissions map[string][]string `json:"permissions"`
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
	next := map[string]authz.Action{}
	for res, names := range in.Permissions {
		info, ok := supported[res]
		if !ok {
			invalid(w, map[string]string{"permissions": fmt.Sprintf("Unknown screen %q.", res)})
			return
		}
		for _, n := range names {
			a, ok := authz.ParseAction(n)
			if !ok || info.actions&a == 0 {
				invalid(w, map[string]string{"permissions": fmt.Sprintf("%s does not support %s.", res, n)})
				return
			}
			next[res] |= a
		}
	}
	addedN, removedN := 0, 0
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := lockRole(q.ctx, tx, rid); err != nil {
			return err
		}
		prev, own, err := rolePerms(q.ctx, tx, rid)
		if err != nil {
			return err
		}
		caps, err := roleCeilings(q.ctx, tx, rid)
		if err != nil {
			return err
		}
		added := map[string]authz.Action{}
		for res, bits := range next {
			// Without VIEW, the runtime cannot enforce ownership. Never
			// strand actions by removing just the VIEW of an own screen.
			if own[res] && bits != 0 && bits&authz.View == 0 {
				return errDelegation
			}
			if extra := bits &^ prev[res]; extra != 0 {
				added[res] = bits
				addedN += len(extra.Names())
			}
		}
		for res, bits := range prev {
			removedN += len((bits &^ next[res]).Names())
		}
		if ok, _ := q.actor.covers(q.scopeNode(role), added, caps, own); !ok {
			return errDelegation
		}

		if _, err := tx.Exec(q.ctx, `DELETE FROM role_permissions WHERE role_id = $1`, rid); err != nil {
			return err
		}
		if err := bumpHolders(q.ctx, tx, rid); err != nil {
			return err
		}
		for res, bits := range next {
			for _, n := range bits.Names() {
				a, _ := authz.ParseAction(n)
				scope := "all"
				if own[res] {
					scope = "own"
				}
				if _, err := tx.Exec(q.ctx,
					`INSERT INTO role_permissions (role_id, resource_id, action_id, scope) VALUES ($1, $2, $3, $4)`,
					rid, supported[res].id, actionID(a), scope); err != nil {
					return err
				}
			}
		}
		var changed []string
		for res := range added {
			if own[res] || prev[res]&authz.View == 0 && next[res]&authz.View != 0 {
				changed = append(changed, res)
			}
		}
		if err := q.checkCombined(tx, q.scopeNode(role), rid, nil, changed); err != nil {
			return err
		}
		q.audit(tx, "role.permissions_saved", "role", rid.String(), map[string]any{
			"role": role.Name, "added": addedN, "removed": removedN})
		return nil
	})
	if errors.Is(err, errDelegation) {
		forbidden(w, errDelegation.Error())
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	h.engine.BumpEpoch()
	httpx.JSON(w, http.StatusOK, map[string]any{"added": addedN, "removed": removedN})
}

func (h *Handler) deleteRole(w http.ResponseWriter, r *http.Request) {
	rid, ok := urlID(w, r, "roleID")
	if !ok {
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
	if role.Scope != "company" || !role.CanDelete {
		forbidden(w, "Only roles made for this company can be deleted here.")
		return
	}
	var n int
	if err := h.pool.QueryRow(q.ctx, `SELECT count(*) FROM role_assignments WHERE role_id = $1`, rid).Scan(&n); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if n > 0 {
		httpx.Fail(w, http.StatusConflict, "in_use", fmt.Sprintf("%s is granted %d times. Remove those grants first.", role.Name, n))
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `UPDATE roles SET deleted_at = now(), deleted_by = $2 WHERE id = $1`, rid, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "role.deleted", "role", rid.String(), map[string]any{"role": role.Name, "code": role.Code})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// bumpHolders makes every user who holds the role reload their rights on their next request, on
// every server (B05 F26): perm_version is read from the database per request, whereas BumpEpoch
// only clears this server's cache. It runs in the same transaction as the role change.
func bumpHolders(ctx context.Context, tx pgx.Tx, rid uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE users SET perm_version = perm_version + 1
		WHERE id IN (SELECT user_id FROM role_assignments WHERE role_id = $1)`, rid)
	return err
}
