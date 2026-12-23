package admin

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// india is the business calendar. A Valid To or expiry of today stays valid through that Indian day.
var india = time.FixedZone("IST", 5*3600+1800)

// expiryDate is the Indian day an exception covers. A stored next midnight belongs to the day before.
// A legacy 23:59:59 value keeps the day it already named.
func expiryDate(t time.Time) string {
	local := t.In(india)
	if local.Hour() == 0 && local.Minute() == 0 && local.Second() == 0 && local.Nanosecond() == 0 {
		local = local.Add(-time.Second)
	}
	return local.Format(dateLayout)
}

type grantView struct {
	ID        uuid.UUID `json:"id"`
	RoleID    uuid.UUID `json:"roleId"`
	Role      string    `json:"role"`
	Level     string    `json:"level"`
	TargetID  uuid.UUID `json:"targetId"`
	At        string    `json:"at"`
	Path      string    `json:"path"`
	ValidFrom string    `json:"validFrom"`
	ValidTo   *string   `json:"validTo"`
	Active    bool      `json:"active"`
	GrantedBy *string   `json:"grantedBy"`
	GrantedAt time.Time `json:"grantedAt"`
	CanRevoke bool      `json:"canRevoke"`
	// Types narrow a company or branch grant to branches mapped to one of them (F24); empty means
	// the whole place.
	Types  []string `json:"types"`
	userID uuid.UUID
}

type userView struct {
	ID                 uuid.UUID   `json:"id"`
	Email              string      `json:"email"`
	FullName           string      `json:"fullName"`
	Status             string      `json:"status"`
	SuperAdmin         bool        `json:"superAdmin"`
	MustChangePassword bool        `json:"mustChangePassword"`
	MFAEnabled         bool        `json:"mfaEnabled"`
	MFARequired        bool        `json:"mfaRequired"`
	MFAByRole          bool        `json:"mfaRequiredByRole"` // an admin role makes it compulsory
	InvitePending      bool        `json:"invitePending"`
	LastLoginAt        *time.Time  `json:"lastLoginAt"`
	CreatedAt          time.Time   `json:"createdAt"`
	Overrides          int         `json:"overrides"`
	Self               bool        `json:"self"`
	Grants             []grantView `json:"grants"`
}

// grants lists role assignments that reach this company, for one user or for everyone.
func (h *Handler) grants(q *req, userID *uuid.UUID) ([]grantView, error) {
	args := append(q.nodes.coverArgs(), userID)
	rows, err := h.pool.Query(q.ctx, `
		SELECT ra.id, ra.user_id, r.id, r.name,
		       ra.group_id, ra.category_id, ra.sub_category_id, ra.business_type_id, ra.company_id, ra.branch_id,
		       ra.valid_from, ra.valid_to,
		       current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity'),
		       gb.full_name, ra.granted_at,
		       ARRAY(SELECT t.name FROM role_assignment_types rat JOIN business_types t ON t.id = rat.business_type_id
		              WHERE rat.assignment_id = ra.id ORDER BY t.name)
		  FROM role_assignments ra
		  JOIN roles r       ON r.id = ra.role_id
		  LEFT JOIN users gb ON gb.id = ra.granted_by
		 WHERE `+coversSQL(1)+` AND ($7::uuid IS NULL OR ra.user_id = $7)
		 ORDER BY ra.granted_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []grantView{}
	for rows.Next() {
		var g grantView
		var cols [6]*uuid.UUID
		var from time.Time
		var to *time.Time
		if err := rows.Scan(&g.ID, &g.userID, &g.RoleID, &g.Role, &cols[0], &cols[1], &cols[2], &cols[3], &cols[4], &cols[5],
			&from, &to, &g.Active, &g.GrantedBy, &g.GrantedAt, &g.Types); err != nil {
			return nil, err
		}
		n, ok := q.nodes.nodeOf(cols)
		if !ok {
			continue
		}
		g.Level, g.TargetID, g.At, g.Path = n.Level, n.ID, n.Name, n.Path
		g.ValidFrom = from.Format(dateLayout)
		if to != nil {
			s := to.Format(dateLayout)
			g.ValidTo = &s
		}
		g.CanRevoke = g.userID != q.p.UserID && q.actor.can(n, "admin.user", authz.Edit)
		out = append(out, g)
	}
	return out, rows.Err()
}

// members returns the users who can reach this company: through a grant, an override, or as
// super admins. With userID set it returns at most that one user.
func (h *Handler) members(q *req, userID *uuid.UUID) ([]userView, error) {
	grants, err := h.grants(q, userID)
	if err != nil {
		return nil, err
	}
	byUser := map[uuid.UUID][]grantView{}
	ids := []uuid.UUID{}
	for _, g := range grants {
		if _, seen := byUser[g.userID]; !seen {
			ids = append(ids, g.userID)
		}
		byUser[g.userID] = append(byUser[g.userID], g)
	}
	rows, err := h.pool.Query(q.ctx, `
		SELECT u.id, u.email, u.full_name, u.status, u.is_super_admin, u.must_change_password,
		       u.mfa_enabled_at IS NOT NULL, u.mfa_required, `+h.auth.AdminMFASQL()+`,
		       u.last_login_at IS NULL AND EXISTS (
		         SELECT 1 FROM password_reset_tokens t
		          WHERE t.user_id = u.id AND t.purpose = 'invite' AND t.used_at IS NULL AND t.expires_at > now()),
		       u.last_login_at, u.created_at,
		       (SELECT count(*) FROM user_permission_overrides o WHERE o.user_id = u.id AND o.company_id = $2)
		  FROM users u
		 WHERE (u.id = ANY($1) OR u.is_super_admin
		        OR EXISTS (SELECT 1 FROM user_permission_overrides o WHERE o.user_id = u.id AND o.company_id = $2))
		   AND ($3::uuid IS NULL OR u.id = $3)
		 ORDER BY u.full_name`, ids, q.company, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (userView, error) {
		var u userView
		err := r.Scan(&u.ID, &u.Email, &u.FullName, &u.Status, &u.SuperAdmin, &u.MustChangePassword,
			&u.MFAEnabled, &u.MFARequired, &u.MFAByRole, &u.InvitePending, &u.LastLoginAt, &u.CreatedAt, &u.Overrides)
		u.Self = u.ID == q.p.UserID
		u.Grants = byUser[u.ID]
		if u.Grants == nil {
			u.Grants = []grantView{}
		}
		return u, err
	})
}

// member loads one user of this company, answering 404 when they have no access here.
func (h *Handler) member(w http.ResponseWriter, q *req, uid uuid.UUID) (*userView, bool) {
	list, err := h.members(q, &uid)
	if err != nil {
		httpx.Internal(w, q.r, err)
		return nil, false
	}
	if len(list) == 0 {
		httpx.Fail(w, http.StatusNotFound, "not_found", "This user has no access to this company.")
		return nil, false
	}
	return &list[0], true
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	users, err := h.members(q, nil)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"users":           users,
		"canInvite":       q.scope.Perms.Can("admin.user", authz.Create),
		"canEdit":         q.scope.Perms.Can("admin.user", authz.Edit),
		"canManageStatus": q.actor.can(q.nodes.group, "admin.user", authz.Edit),
	})
}

type overrideView struct {
	Resource     string    `json:"resource"`
	ResourceName string    `json:"resourceName"`
	Module       string    `json:"module"`
	Action       string    `json:"action"`
	Effect       string    `json:"effect"`
	Reason       string    `json:"reason"`
	ExpiresOn    *string   `json:"expiresOn"`
	GrantedBy    *string   `json:"grantedBy"`
	GrantedAt    time.Time `json:"grantedAt"`
	expires      *time.Time
}

func (h *Handler) getUser(w http.ResponseWriter, r *http.Request) {
	uid, ok := urlID(w, r, "userID")
	if !ok {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	u, ok := h.member(w, q, uid)
	if !ok {
		return
	}

	rows, err := h.pool.Query(q.ctx, `
		SELECT r.code, r.name, m.name, a.code, o.effect, o.reason, o.expires_at, gb.full_name, o.granted_at
		  FROM user_permission_overrides o
		  JOIN resources r   ON r.id = o.resource_id
		  JOIN modules m     ON m.id = r.module_id
		  JOIN actions a     ON a.id = o.action_id
		  LEFT JOIN users gb ON gb.id = o.granted_by
		 WHERE o.user_id = $1 AND o.company_id = $2
		 ORDER BY m.sort_order, r.sort_order, a.id`, uid, q.company)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	overrides, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (overrideView, error) {
		var o overrideView
		err := row.Scan(&o.Resource, &o.ResourceName, &o.Module, &o.Action, &o.Effect, &o.Reason, &o.expires, &o.GrantedBy, &o.GrantedAt)
		if o.expires != nil {
			s := expiryDate(*o.expires)
			o.ExpiresOn = &s
		}
		return o, err
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}

	// What the user can actually do here, computed exactly as their own requests would be.
	var effective map[string]any
	var pv int64
	if err := h.pool.QueryRow(q.ctx, `SELECT perm_version FROM users WHERE id = $1`, uid).Scan(&pv); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	ps, err := h.engine.Load(q.ctx, &auth.Principal{UserID: uid, SuperAdmin: u.SuperAdmin, PermVersion: pv}, q.company)
	switch {
	case errors.Is(err, authz.ErrNoAccess):
	case err != nil:
		httpx.Internal(w, r, err)
		return
	default:
		v := ps.View()
		effective = map[string]any{
			"modules": v["modules"], "permissions": v["permissions"], "branchPermissions": v["branchPermissions"], "ownOnly": v["ownOnly"],
			"branches": ps.Company.Branches, "allBranches": ps.Company.AllBranches,
		}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"user":            u,
		"overrides":       overrides,
		"denyOnly":        true,
		"effective":       effective,
		"canEdit":         !u.Self && q.scope.Perms.Can("admin.user", authz.Edit),
		"canManageStatus": !u.Self && q.actor.can(q.nodes.group, "admin.user", authz.Edit) && (!u.SuperAdmin || q.p.SuperAdmin),
	})
}

// ---- Granting access ----

type grantInput struct {
	RoleID   uuid.UUID `json:"roleId"`
	Level    string    `json:"level"`
	TargetID uuid.UUID `json:"targetId"`
	ValidTo  string    `json:"validTo"`
	// Types narrow a company or branch grant to the branches mapped to one of these types of
	// business of the company (F24, G1). Empty keeps the whole place.
	Types    []uuid.UUID `json:"types"`
	AllTypes bool        `json:"allTypes"`
}

type checkedGrant struct {
	node      node
	roleName  string
	validTo   *time.Time
	types     []uuid.UUID
	typeNames []string
}

// checkGrant applies the granting rules; on failure it has already written the response.
func (h *Handler) checkGrant(w http.ResponseWriter, q *req, in grantInput) (*checkedGrant, bool) {
	n, ok := q.nodes.byKey[key(in.Level, in.TargetID)]
	if !ok {
		invalid(w, map[string]string{"targetId": "Choose where the role applies."})
		return nil, false
	}
	if !q.actor.can(n, "admin.user", authz.Edit) {
		forbidden(w, "You can only grant access at levels you administer.")
		return nil, false
	}
	if authz.AccessScopeEnforced() && n.Level != "group" && n.Level != "company" && n.Level != "branch" {
		invalid(w, map[string]string{"targetId": "Grant a role at the group, the company or a branch. A type of business only narrows a company or branch grant."})
		return nil, false
	}
	if in.AllTypes && len(in.Types) > 0 || (authz.AccessScopeEnforced() && (n.Level == "company" || n.Level == "branch") && !in.AllTypes && len(in.Types) == 0) {
		invalid(w, map[string]string{"types": "Choose at least one business type or explicitly select All types."})
		return nil, false
	}
	var typeNames []string
	for _, t := range in.Types {
		tn, ok := q.nodes.byKey[key("type", t)]
		if !ok {
			invalid(w, map[string]string{"types": "Choose types of business this company has."})
			return nil, false
		}
		typeNames = append(typeNames, tn.Name)
	}
	if len(in.Types) > 0 && n.Level != "company" && n.Level != "branch" {
		invalid(w, map[string]string{"types": "Only a company or branch grant can be narrowed to types of business."})
		return nil, false
	}
	var name string
	var companyRole *uuid.UUID
	err := h.pool.QueryRow(q.ctx, `
		SELECT r.name, r.company_id FROM roles r
		 WHERE r.id = $1 AND r.deleted_at IS NULL AND ((r.group_id IS NULL AND r.company_id IS NULL)
		       OR (r.group_id = $2 AND r.company_id IS NULL) OR r.company_id = $3)`,
		in.RoleID, q.nodes.group.ID, q.company).Scan(&name, &companyRole)
	if errors.Is(err, pgx.ErrNoRows) {
		invalid(w, map[string]string{"roleId": "Choose a role available in this company."})
		return nil, false
	}
	if err != nil {
		httpx.Internal(w, q.r, err)
		return nil, false
	}
	if companyRole != nil && n.Level != "company" && n.Level != "branch" {
		invalid(w, map[string]string{"targetId": "A role made for this company can only be granted in this company or its branches."})
		return nil, false
	}
	perms, own, err := rolePerms(q.ctx, h.pool, in.RoleID)
	if err != nil {
		httpx.Internal(w, q.r, err)
		return nil, false
	}
	caps, err := roleCeilings(q.ctx, h.pool, in.RoleID)
	if err != nil {
		httpx.Internal(w, q.r, err)
		return nil, false
	}
	if ok, missing := q.actor.covers(n, perms, caps, own); !ok {
		forbidden(w, fmt.Sprintf("You cannot grant %s at %s: it includes permissions you do not hold there (%s).", name, n.Name, missing))
		return nil, false
	}
	c := &checkedGrant{node: n, roleName: name, types: in.Types, typeNames: typeNames}
	if in.ValidTo != "" {
		t, err := time.Parse(dateLayout, in.ValidTo)
		if err != nil || t.Before(tax.Today()) {
			invalid(w, map[string]string{"validTo": "Choose today or a later date."})
			return nil, false
		}
		c.validTo = &t
	}
	return c, true
}

// insertGrant adds the assignment unless the same role is already active at the same place.
func insertGrant(q *req, tx pgx.Tx, uid uuid.UUID, roleID uuid.UUID, c *checkedGrant) (bool, error) {
	if err := q.checkRoleTx(tx, c.node, roleID); err != nil {
		return false, err
	}
	col := levelColumn[c.node.Level]
	var exists bool
	if err := tx.QueryRow(q.ctx, fmt.Sprintf(`
		SELECT EXISTS (SELECT 1 FROM role_assignments
		                WHERE user_id = $1 AND role_id = $2 AND %s = $3 AND COALESCE(valid_to, 'infinity') >= current_date)`, col),
		uid, roleID, c.node.ID).Scan(&exists); err != nil || exists {
		return false, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(q.ctx, fmt.Sprintf(
		`INSERT INTO role_assignments (id, user_id, role_id, %s, valid_to, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`, col),
		id, uid, roleID, c.node.ID, c.validTo, q.p.UserID); err != nil {
		return false, err
	}
	for _, t := range c.types {
		if _, err := tx.Exec(q.ctx, `INSERT INTO role_assignment_types (assignment_id, business_type_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, t); err != nil {
			return false, err
		}
	}
	_, err = tx.Exec(q.ctx, `UPDATE users SET perm_version = perm_version + 1 WHERE id = $1`, uid)
	if err != nil {
		return false, err
	}
	return true, q.checkCombined(tx, c.node, roleID, &id, nil)
}

func (h *Handler) grantOptions(w http.ResponseWriter, r *http.Request) {
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	type target struct {
		node
		Allowed bool `json:"allowed"`
	}
	targets := []target{}
	for _, n := range q.nodes.list {
		if authz.AccessScopeEnforced() && n.Level != "company" && n.Level != "branch" && n.Level != "group" {
			continue
		}
		targets = append(targets, target{node: n, Allowed: q.actor.can(n, "admin.user", authz.Edit)})
	}

	roles, err := h.usableRoles(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	type roleOption struct {
		ID          uuid.UUID `json:"id"`
		Name        string    `json:"name"`
		Description string    `json:"description"`
		Scope       string    `json:"scope"`
		AllowedAt   []string  `json:"allowedAt"` // "level:id" keys
	}
	out := []roleOption{}
	for _, role := range roles {
		perms, own, err := rolePerms(q.ctx, h.pool, role.ID)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		caps, err := roleCeilings(q.ctx, h.pool, role.ID)
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		o := roleOption{ID: role.ID, Name: role.Name, Description: role.Description, Scope: role.Scope, AllowedAt: []string{}}
		for _, t := range targets {
			if !t.Allowed || (role.Scope == "company" && t.Level != "company" && t.Level != "branch") {
				continue
			}
			if ok, _ := q.actor.covers(t.node, perms, caps, own); ok {
				o.AllowedAt = append(o.AllowedAt, t.key())
			}
		}
		out = append(out, o)
	}
	types := []node{}
	for _, n := range q.nodes.list {
		if n.Level == "type" {
			types = append(types, n)
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"targets": targets, "roles": out, "businessTypes": types})
}

func (h *Handler) createGrant(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID uuid.UUID `json:"userId"`
		grantInput
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	if in.UserID == q.p.UserID {
		forbidden(w, "You cannot change your own access. Ask another administrator.")
		return
	}
	var name, email string
	if err := h.pool.QueryRow(q.ctx, `SELECT full_name, email FROM users WHERE id = $1`, in.UserID).Scan(&name, &email); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.Fail(w, http.StatusNotFound, "not_found", "User not found.")
			return
		}
		httpx.Internal(w, r, err)
		return
	}
	c, ok := h.checkGrant(w, q, in.grantInput)
	if !ok {
		return
	}
	var added bool
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		var err error
		if added, err = insertGrant(q, tx, in.UserID, in.RoleID, c); err != nil || !added {
			return err
		}
		q.audit(tx, "access.grant_created", "user", in.UserID.String(), map[string]any{
			"user": name, "email": email, "role": c.roleName, "level": c.node.Level, "at": c.node.Name, "types": c.typeNames})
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
	if !added {
		httpx.Fail(w, http.StatusConflict, "exists", fmt.Sprintf("%s already has %s at %s.", name, c.roleName, c.node.Name))
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"message": fmt.Sprintf("%s now has %s at %s.", name, c.roleName, c.node.Name)})
}

func (h *Handler) revokeGrant(w http.ResponseWriter, r *http.Request) {
	gid, ok := urlID(w, r, "grantID")
	if !ok {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	var uid uuid.UUID
	var cols [6]*uuid.UUID
	var role, name, email string
	err := h.pool.QueryRow(q.ctx, `
		SELECT ra.user_id, ra.group_id, ra.category_id, ra.sub_category_id, ra.business_type_id, ra.company_id, ra.branch_id,
		       r.name, u.full_name, u.email
		  FROM role_assignments ra JOIN roles r ON r.id = ra.role_id JOIN users u ON u.id = ra.user_id
		 WHERE ra.id = $1`, gid).Scan(&uid, &cols[0], &cols[1], &cols[2], &cols[3], &cols[4], &cols[5], &role, &name, &email)
	n, found := q.nodes.nodeOf(cols)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !found) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Grant not found.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if uid == q.p.UserID {
		forbidden(w, "You cannot remove your own access. Ask another administrator.")
		return
	}
	if !q.actor.can(n, "admin.user", authz.Edit) {
		forbidden(w, fmt.Sprintf("Only an administrator of %s can remove this grant.", n.Name))
		return
	}
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `DELETE FROM role_assignments WHERE id = $1`, gid); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE users SET perm_version = perm_version + 1 WHERE id = $1`, uid); err != nil {
			return err
		}
		q.audit(tx, "access.grant_revoked", "user", uid.String(), map[string]any{
			"user": name, "email": email, "role": role, "level": n.Level, "at": n.Name})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Invitations, links and sign-in status ----

func (h *Handler) inviteUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		FullName string `json:"fullName"`
		grantInput
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Email = auth.NormaliseEmail(in.Email)
	in.FullName = strings.TrimSpace(in.FullName)
	if !auth.ValidEmail(in.Email) {
		invalid(w, map[string]string{"email": "Enter a valid email address."})
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	c, ok := h.checkGrant(w, q, in.grantInput)
	if !ok {
		return
	}

	var (
		uid     uuid.UUID
		name    string
		created bool
		added   bool
	)
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(q.ctx, `SELECT id, full_name FROM users WHERE email = $1`, in.Email).Scan(&uid, &name)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if httpx.CharCount(in.FullName) < 2 || httpx.CharCount(in.FullName) > 120 {
				return errNeedName
			}
			if uid, err = auth.CreateInvitedUser(q.ctx, tx, in.Email, in.FullName); err != nil {
				return err
			}
			name, created = in.FullName, true
		case err != nil:
			return err
		case uid == q.p.UserID:
			return errSelf
		}
		if added, err = insertGrant(q, tx, uid, in.RoleID, c); err != nil {
			return err
		}
		action := "access.grant_created"
		if created {
			action = "access.user_invited"
		}
		if added {
			q.audit(tx, action, "user", uid.String(), map[string]any{
				"user": name, "email": in.Email, "role": c.roleName, "level": c.node.Level, "at": c.node.Name, "types": c.typeNames})
		}
		return nil
	})
	switch {
	case errors.Is(err, errDelegation):
		forbidden(w, errDelegation.Error())
		return
	case errors.Is(err, errNeedName):
		invalid(w, map[string]string{"fullName": "Enter the person's full name."})
		return
	case errors.Is(err, errSelf):
		forbidden(w, "You cannot change your own access. Ask another administrator.")
		return
	case err != nil:
		httpx.Internal(w, r, err)
		return
	case !added:
		httpx.Fail(w, http.StatusConflict, "exists", fmt.Sprintf("%s already has %s at %s.", name, c.roleName, c.node.Name))
		return
	}

	msg := fmt.Sprintf("%s now has %s at %s.", name, c.roleName, c.node.Name)
	if created {
		if err := h.auth.SendInvite(q.ctx, uid, q.p.FullName, q.nodes.company.Name); err != nil {
			slog.Error("invite email failed", "user", uid)
			msg = fmt.Sprintf("%s was added, but the invitation email failed. Use Send invitation to try again.", name)
		} else {
			msg = fmt.Sprintf("Invitation queued for %s. The link works for 72 hours.", in.Email)
		}
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"userId": uid, "created": created, "message": msg})
}

var (
	errNeedName = errors.New("full name required")
	errSelf     = errors.New("own access")
)

func (h *Handler) sendLink(w http.ResponseWriter, r *http.Request) {
	uid, ok := urlID(w, r, "userID")
	if !ok {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	u, ok := h.member(w, q, uid)
	if !ok {
		return
	}
	switch {
	case u.Self:
		forbidden(w, "Change your own password from My account.")
		return
	case u.SuperAdmin && !q.p.SuperAdmin:
		forbidden(w, "Only a super admin can send a link to another super admin.")
		return
	case u.Status == "disabled":
		httpx.Fail(w, http.StatusConflict, "disabled", "Turn sign-in back on for this user first.")
		return
	}
	kind, err := h.auth.SendAccessLink(q.ctx, uid, q.p.FullName, q.nodes.company.Name)
	if errors.Is(err, auth.ErrTooManyLinks) {
		httpx.Fail(w, http.StatusTooManyRequests, "too_many", "Three links were sent in the last hour. Try again later.")
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	q.audit(h.pool, "access.link_queued", "user", uid.String(), map[string]any{"user": u.FullName, "email": u.Email, "kind": kind})
	msg := fmt.Sprintf("A link to set a new password was queued for %s. It works for 30 minutes.", u.Email)
	if kind == "invite" {
		msg = fmt.Sprintf("A new invitation was queued for %s. It works for 72 hours.", u.Email)
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"kind": kind, "message": msg})
}

func (h *Handler) setStatus(w http.ResponseWriter, r *http.Request) {
	uid, ok := urlID(w, r, "userID")
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Status != "active" && in.Status != "disabled" {
		invalid(w, map[string]string{"status": "Choose active or disabled."})
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	u, ok := h.member(w, q, uid)
	if !ok {
		return
	}
	switch {
	case u.Self:
		forbidden(w, "You cannot turn off your own sign-in.")
		return
	case u.SuperAdmin && !q.p.SuperAdmin:
		forbidden(w, "Only a super admin can change another super admin.")
		return
	case !q.actor.can(q.nodes.group, "admin.user", authz.Edit):
		forbidden(w, "Only group administrators can turn sign-in on or off, because it applies to every company.")
		return
	}
	err := db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		if err := h.auth.SetStatus(q.ctx, tx, uid, in.Status); err != nil {
			return err
		}
		action := "access.user_enabled"
		if in.Status == "disabled" {
			action = "access.user_disabled"
		}
		q.audit(tx, action, "user", uid.String(), map[string]any{"user": u.FullName, "email": u.Email})
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Per-user exceptions ----

func (h *Handler) saveOverrides(w http.ResponseWriter, r *http.Request) {
	uid, ok := urlID(w, r, "userID")
	if !ok {
		return
	}
	var in struct {
		Overrides []struct {
			Resource  string `json:"resource"`
			Action    string `json:"action"`
			Effect    string `json:"effect"`
			Reason    string `json:"reason"`
			ExpiresOn string `json:"expiresOn"`
		} `json:"overrides"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q, ok := h.load(w, r)
	if !ok {
		return
	}
	u, ok := h.member(w, q, uid)
	if !ok {
		return
	}
	if u.Self {
		forbidden(w, "You cannot change your own access. Ask another administrator.")
		return
	}
	if u.SuperAdmin {
		invalid(w, map[string]string{"overrides": "Super admins already have every permission."})
		return
	}

	supported, err := h.supportedActions(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	type row struct {
		resourceID int
		actionID   int16
		effect     string
		reason     string
		expires    *time.Time
	}
	rows := []row{}
	seen := map[string]bool{}
	today := tax.Today()
	for i, o := range in.Overrides {
		field := fmt.Sprintf("overrides.%d", i)
		res, ok := supported[o.Resource]
		act, okAct := authz.ParseAction(o.Action)
		if !ok || !okAct || res.actions&act == 0 {
			invalid(w, map[string]string{field: "This action does not exist on that screen."})
			return
		}
		if o.Effect != "allow" && o.Effect != "deny" {
			invalid(w, map[string]string{field: "Only Deny exceptions can be added. Grant access through a scoped role."})
			return
		}
		reason := strings.TrimSpace(o.Reason)
		if reason == "" || httpx.CharCount(reason) > 200 {
			invalid(w, map[string]string{field: "Give a short reason (up to 200 characters)."})
			return
		}
		k := o.Resource + "/" + o.Action
		if seen[k] {
			invalid(w, map[string]string{field: "This screen and action are listed twice."})
			return
		}
		seen[k] = true
		var expires *time.Time
		if o.ExpiresOn != "" {
			t, err := time.Parse(dateLayout, o.ExpiresOn)
			if err != nil || (t.Before(today) && o.Effect != "allow") {
				invalid(w, map[string]string{field: "Choose today or a later date."})
				return
			}
			day, _ := time.ParseInLocation(dateLayout, o.ExpiresOn, india)
			end := day.Add(24 * time.Hour) // next Indian midnight; the named day stays included
			expires = &end
		}
		rows = append(rows, row{res.id, actionID(act), o.Effect, reason, expires})
	}

	var rejected string
	invalidOverride := errors.New("protected legacy override")
	err = db.WithTx(q.ctx, h.pool, func(tx pgx.Tx) error {
		// Serialize changes to this user. Never update, delete or replace a
		// legacy Allow in either mode, even if a client omits it.
		if _, err := tx.Exec(q.ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", uid); err != nil {
			return err
		}
		writable := make([]row, 0, len(rows))
		for i, x := range rows {
			var reason string
			var expiry *time.Time
			err := tx.QueryRow(q.ctx, `SELECT reason,expires_at FROM user_permission_overrides WHERE user_id=$1 AND company_id=$2 AND resource_id=$3 AND action_id=$4 AND effect='allow' FOR UPDATE`, uid, q.company, x.resourceID, x.actionID).Scan(&reason, &expiry)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil || x.effect == "allow" {
				date := ""
				if expiry != nil {
					date = expiryDate(*expiry)
				}
				if err != nil || x.effect != "allow" || reason != in.Overrides[i].Reason || date != in.Overrides[i].ExpiresOn {
					rejected = fmt.Sprintf("overrides.%d", i)
					return invalidOverride
				}
				continue
			}
			// A deny saved again on the same named day keeps the stored expiry.
			// A legacy 23:59:59 value is not rewritten to the next midnight.
			var stored *time.Time
			err = tx.QueryRow(q.ctx, `SELECT expires_at FROM user_permission_overrides WHERE user_id=$1 AND company_id=$2 AND resource_id=$3 AND action_id=$4 AND effect='deny' FOR UPDATE`, uid, q.company, x.resourceID, x.actionID).Scan(&stored)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil && stored != nil && x.expires != nil && expiryDate(*stored) == expiryDate(*x.expires) {
				x.expires = stored
			}
			writable = append(writable, x)
		}
		rows = writable
		keepRes := make([]int, len(rows))
		keepAct := make([]int16, len(rows))
		for i, x := range rows {
			keepRes[i], keepAct[i] = x.resourceID, x.actionID
		}
		if _, err := tx.Exec(q.ctx, `
			DELETE FROM user_permission_overrides o
			 WHERE o.user_id = $1 AND o.company_id = $2
			   AND o.effect='deny'
			   AND NOT EXISTS (SELECT 1 FROM unnest($3::int[], $4::smallint[]) k(r, a)
			                    WHERE k.r = o.resource_id AND k.a = o.action_id)`,
			uid, q.company, keepRes, keepAct); err != nil {
			return err
		}
		for _, x := range rows {
			tag, err := tx.Exec(q.ctx, `
				INSERT INTO user_permission_overrides AS o
				       (user_id, company_id, resource_id, action_id, effect, reason, expires_at, granted_by)
				VALUES ($1, $2, $3, $4, 'deny', $5, $6, $7)
				ON CONFLICT (user_id, company_id, resource_id, action_id) DO UPDATE
				   SET effect = EXCLUDED.effect, reason = EXCLUDED.reason, expires_at = EXCLUDED.expires_at,
				       granted_by = CASE WHEN (o.effect, o.reason, o.expires_at) IS DISTINCT FROM
				                              (EXCLUDED.effect, EXCLUDED.reason, EXCLUDED.expires_at)
				                         THEN EXCLUDED.granted_by ELSE o.granted_by END,
				       granted_at = CASE WHEN (o.effect, o.reason, o.expires_at) IS DISTINCT FROM
				                              (EXCLUDED.effect, EXCLUDED.reason, EXCLUDED.expires_at)
				                         THEN now() ELSE o.granted_at END
				 WHERE o.effect='deny'`,
				uid, q.company, x.resourceID, x.actionID, x.reason, x.expires, q.p.UserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				rejected = "overrides"
				return invalidOverride
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE users SET perm_version = perm_version + 1 WHERE id = $1`, uid); err != nil {
			return err
		}
		q.audit(tx, "access.overrides_saved", "user", uid.String(), map[string]any{
			"user": u.FullName, "email": u.Email, "count": len(rows)})
		return nil
	})
	if errors.Is(err, invalidOverride) {
		invalid(w, map[string]string{rejected: "Legacy allows are inactive and cannot be changed here. Use a scoped role or choose another action."})
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type resourceInfo struct {
	id      int
	actions authz.Action
}

// supportedActions maps every resource code to its id and the actions it supports.
func (h *Handler) supportedActions(q *req) (map[string]resourceInfo, error) {
	rows, err := h.pool.Query(q.ctx, `
		SELECT r.code, r.id, bit_or(a.bit)
		  FROM resources r JOIN resource_actions ra ON ra.resource_id = r.id JOIN actions a ON a.id = ra.action_id
		 GROUP BY r.code, r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]resourceInfo{}
	for rows.Next() {
		var code string
		var ri resourceInfo
		var bits int64
		if err := rows.Scan(&code, &ri.id, &bits); err != nil {
			return nil, err
		}
		ri.actions = authz.Action(bits)
		out[code] = ri
	}
	return out, rows.Err()
}

// actionID turns a single action bit into its row id in the actions table (1 = VIEW ... 9 = IMPORT).
func actionID(a authz.Action) int16 {
	var id int16 = 1
	for a > 1 {
		a >>= 1
		id++
	}
	return id
}
