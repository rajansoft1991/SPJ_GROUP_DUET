// Package admin is the administration API of one company: users and their grants, roles and
// their permission matrix, branches, company settings and modules, and the audit log.
//
// The rule throughout is "admin of that level": a change at a node of the organisation tree
// (group, category, sub-category, type of business, company or branch) needs the admin
// permission held at that node or above it, and a role can only be handed out by someone who
// already holds every permission in it there. Nobody can change their own access.
package admin

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/authz"
)

// Levels of the organisation tree, from widest to narrowest.
var levelOrder = []string{"group", "category", "subCategory", "type", "company", "branch"}

var levelColumn = map[string]string{
	"group": "group_id", "category": "category_id", "subCategory": "sub_category_id",
	"type": "business_type_id", "company": "company_id", "branch": "branch_id",
}

// node is one place in the tree that matters to this company.
type node struct {
	Level     string    `json:"level"`
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"` // ancestors' names, for display
	ancestors []string  // keys of every node above this one
}

func key(level string, id uuid.UUID) string { return level + ":" + id.String() }

func (n node) key() string { return key(n.Level, n.ID) }

// orgNodes is the company, its branches, and every group / category / sub-category / type
// on one of its paths: exactly the places where a grant reaches this company.
type orgNodes struct {
	list    []node
	byKey   map[string]node
	company node
	group   node
	ids     map[string][]uuid.UUID // level -> ids, for "= ANY($n)" filters
}

func loadNodes(ctx context.Context, db *pgxpool.Pool, companyID uuid.UUID) (*orgNodes, error) {
	o := &orgNodes{byKey: map[string]node{}, ids: map[string][]uuid.UUID{}}
	add := func(n node) {
		if _, ok := o.byKey[n.key()]; ok {
			return
		}
		o.list = append(o.list, n)
		o.byKey[n.key()] = n
		o.ids[n.Level] = append(o.ids[n.Level], n.ID)
	}

	var gID uuid.UUID
	var gName, cName string
	if err := db.QueryRow(ctx,
		`SELECT g.id, g.name, c.short_name FROM companies c JOIN company_groups g ON g.id = c.group_id WHERE c.id = $1`,
		companyID).Scan(&gID, &gName, &cName); err != nil {
		return nil, err
	}
	o.group = node{Level: "group", ID: gID, Name: gName}
	add(o.group)
	gKey := o.group.key()

	rows, err := db.Query(ctx,
		`SELECT k.id, k.name, s.id, s.name, t.id, t.name
		   FROM company_business_types cbt
		   JOIN business_types t          ON t.id = cbt.business_type_id
		   JOIN business_sub_categories s ON s.id = t.sub_category_id
		   JOIN business_categories k     ON k.id = s.category_id
		  WHERE cbt.company_id = $1
		  ORDER BY cbt.is_primary DESC, k.sort_order, s.sort_order, t.sort_order`, companyID)
	if err != nil {
		return nil, err
	}
	var companyAncestors []string
	companyAncestors = append(companyAncestors, gKey)
	for rows.Next() {
		var kID, sID, tID uuid.UUID
		var kName, sName, tName string
		if err := rows.Scan(&kID, &kName, &sID, &sName, &tID, &tName); err != nil {
			rows.Close()
			return nil, err
		}
		k := node{Level: "category", ID: kID, Name: kName, Path: gName, ancestors: []string{gKey}}
		s := node{Level: "subCategory", ID: sID, Name: sName, Path: gName + " › " + kName, ancestors: []string{gKey, k.key()}}
		t := node{Level: "type", ID: tID, Name: tName, Path: gName + " › " + kName + " › " + sName, ancestors: []string{gKey, k.key(), s.key()}}
		add(k)
		add(s)
		add(t)
		companyAncestors = append(companyAncestors, k.key(), s.key(), t.key())
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	o.company = node{Level: "company", ID: companyID, Name: cName, Path: gName, ancestors: companyAncestors}
	add(o.company)

	rows, err = db.Query(ctx,
		`SELECT id, name FROM branches WHERE company_id = $1 ORDER BY (kind = 'head_office') DESC, name`, companyID)
	if err != nil {
		return nil, err
	}
	branchAncestors := append(append([]string{}, companyAncestors...), o.company.key())
	for rows.Next() {
		var b node
		if err := rows.Scan(&b.ID, &b.Name); err != nil {
			rows.Close()
			return nil, err
		}
		b.Level, b.Path, b.ancestors = "branch", cName, branchAncestors
		add(b)
	}
	rows.Close()
	return o, rows.Err()
}

// coversSQL is a WHERE fragment matching role_assignments (alias ra) that reach the company.
// It takes six arrays starting at placeholder $n, in levelOrder.
func coversSQL(n int) string {
	return fmt.Sprintf(`(ra.group_id = ANY($%d) OR ra.category_id = ANY($%d) OR ra.sub_category_id = ANY($%d)
	    OR ra.business_type_id = ANY($%d) OR ra.company_id = ANY($%d) OR ra.branch_id = ANY($%d))`,
		n, n+1, n+2, n+3, n+4, n+5)
}

func (o *orgNodes) coverArgs() []any {
	args := make([]any, 0, len(levelOrder))
	for _, l := range levelOrder {
		ids := o.ids[l]
		if ids == nil {
			ids = []uuid.UUID{}
		}
		args = append(args, ids)
	}
	return args
}

// nodeOf finds the tree node a role_assignments row points at.
func (o *orgNodes) nodeOf(cols [6]*uuid.UUID) (node, bool) {
	for i, l := range levelOrder {
		if cols[i] != nil {
			n, ok := o.byKey[key(l, *cols[i])]
			return n, ok
		}
	}
	return node{}, false
}

// actor is the signed-in admin, with every permission they hold at each node of this company's tree.
type actor struct {
	p      *auth.Principal
	nodes  *orgNodes
	grants map[string]map[string][]authority
}

// Keep the amount with the record scope that supplied it. A full VIEW in
// another role cannot turn an own-only APPROVE into a full approval ceiling.
type authority struct {
	bits  authz.Action
	own   bool
	limit *int64
}

func loadActor(ctx context.Context, db *pgxpool.Pool, p *auth.Principal, nodes *orgNodes) (*actor, error) {
	a := &actor{p: p, nodes: nodes, grants: map[string]map[string][]authority{}}
	if p.SuperAdmin {
		return a, nil
	}
	rows, err := db.Query(ctx,
		`SELECT ra.group_id, ra.category_id, ra.sub_category_id, ra.business_type_id, ra.company_id, ra.branch_id,
		        r.code, EXISTS (
                    SELECT 1 FROM role_permissions restricted
                    WHERE restricted.role_id=rp.role_id AND restricted.resource_id=rp.resource_id
                      AND restricted.scope='own'), bit_or(ac.bit),
		        CASE WHEN bool_or(l.role_id IS NULL) FILTER (WHERE ac.code = 'APPROVE') THEN -1
		             ELSE max((l.max_amount * 100)::bigint) FILTER (WHERE ac.code = 'APPROVE') END
		   FROM role_assignments ra
		   JOIN role_permissions rp ON rp.role_id = ra.role_id
		   JOIN resources r ON r.id = rp.resource_id
		   JOIN actions ac ON ac.id = rp.action_id
		   LEFT JOIN role_approval_limits l ON l.role_id = ra.role_id AND l.resource_id = rp.resource_id
		  WHERE ra.user_id = $1 AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')
		    AND NOT EXISTS (SELECT 1 FROM user_permission_overrides o
		                     WHERE o.user_id = $1 AND o.company_id = $2 AND o.resource_id = rp.resource_id
		                       AND o.action_id = ac.id AND o.effect = 'deny'
		                       AND (o.expires_at IS NULL OR o.expires_at > now()))
		    AND NOT EXISTS (SELECT 1 FROM role_assignment_types rat WHERE rat.assignment_id = ra.id)
		  GROUP BY 1, 2, 3, 4, 5, 6, 7, 8`, p.UserID, nodes.company.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cols [6]*uuid.UUID
		var resource string
		var own bool
		var bits int64
		var limit *int64
		if err := rows.Scan(&cols[0], &cols[1], &cols[2], &cols[3], &cols[4], &cols[5], &resource, &own, &bits, &limit); err != nil {
			return nil, err
		}
		if authz.AccessScopeEnforced() && (cols[1] != nil || cols[2] != nil || cols[3] != nil) {
			continue // ACCESS_SCOPE=enforce: a category, sub-category or type grant gives nothing (G1)
		}
		n, ok := nodes.nodeOf(cols)
		if !ok {
			continue // a grant elsewhere in the group; it gives no rights here
		}
		if a.grants[n.key()] == nil {
			a.grants[n.key()] = map[string][]authority{}
		}
		if n.Level != "group" && n.Level != "company" && n.Level != "branch" {
			limit = nil
		}
		byResource := a.grants[n.key()]
		byResource[resource] = append(byResource[resource], authority{bits: authz.Action(bits), own: own, limit: limit})
	}
	return a, rows.Err()
}

// at combines only grants covering the requested record scope at this
// node or an ancestor. An absent approval is distinct from a zero ceiling.
func (a *actor) at(n node, resource string, own bool) authority {
	if a.p.SuperAdmin {
		unlimited := int64(authz.NoLimit)
		return authority{bits: ^authz.Action(0), limit: &unlimited}
	}
	var result authority
	for _, k := range append([]string{n.key()}, n.ancestors...) {
		for _, g := range a.grants[k][resource] {
			if g.own && !own {
				continue
			}
			result.bits |= g.bits
			if g.limit != nil && !result.allows(*g.limit) {
				result.limit = g.limit
			}
		}
	}
	if _, scoped := authz.OwnLabels[resource]; scoped && result.bits&authz.View == 0 {
		return authority{}
	}
	return result
}

func (g authority) allows(requested int64) bool {
	return g.limit != nil && (*g.limit == authz.NoLimit || (requested != authz.NoLimit && requested <= *g.limit))
}

func (a *actor) can(n node, resource string, act authz.Action) bool {
	return a.at(n, resource, false).bits&act == act
}

// covers reports whether the actor already holds every permission of a role at n, so handing
// the role out (or adding to it) cannot give anyone more than the actor has. It returns the
// first missing permission for the error message.
func (a *actor) covers(n node, perms map[string]authz.Action, caps ceilings, own map[string]bool) (bool, string) {
	if a.p.SuperAdmin {
		return true, ""
	}
	for r, bits := range perms {
		held := a.at(n, r, own[r])
		if bits&authz.Approve != 0 && !held.allows(caps.amount(r)) {
			return false, r + " approval limit"
		}
		if missing := bits &^ held.bits; missing != 0 {
			return false, fmt.Sprintf("%s %s", r, missing.Names()[0])
		}
	}
	return true, ""
}

// Read scope and bits in one snapshot. Match authz.ownTail: the VIEW row
// controls the screen even if older action rows have inconsistent scopes.
// A missing VIEW cannot qualify an own-only delegation.
func rolePerms(ctx context.Context, q querier, roleID uuid.UUID) (map[string]authz.Action, map[string]bool, error) {
	rows, err := q.Query(ctx, `SELECT r.code,bit_or(a.bit),bool_or(rp.scope='own' AND a.code='VIEW')
        FROM role_permissions rp JOIN resources r ON r.id=rp.resource_id JOIN actions a ON a.id=rp.action_id
        WHERE rp.role_id=$1 GROUP BY r.code`, roleID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := map[string]authz.Action{}
	own := map[string]bool{}
	for rows.Next() {
		var r string
		var bits int64
		var restricted bool
		if err := rows.Scan(&r, &bits, &restricted); err != nil {
			return nil, nil, err
		}
		out[r] = authz.Action(bits)
		if _, ok := authz.OwnLabels[r]; ok && restricted {
			own[r] = true
		}
	}
	return out, own, rows.Err()
}

// A ceiling belongs to one resource and one place. A company ceiling cannot
// be raised by a role at a sibling branch or a grant narrowed by business type.
type ceilings map[string]int64

func (c ceilings) amount(resource string) int64 {
	if v, ok := c[resource]; ok {
		return v
	}
	return authz.NoLimit
}

func roleCeilings(ctx context.Context, q querier, id uuid.UUID) (ceilings, error) {
	rows, err := q.Query(ctx, `SELECT r.code,(l.max_amount*100)::bigint FROM role_approval_limits l
		JOIN resources r ON r.id=l.resource_id WHERE l.role_id=$1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := ceilings{}
	for rows.Next() {
		var res string
		var amount int64
		if err := rows.Scan(&res, &amount); err != nil {
			return nil, err
		}
		out[res] = amount
	}
	return out, rows.Err()
}

// Runtime ownership uses VIEW across roles. An own-only approval can
// therefore become unrestricted when combined with another role's full
// VIEW, in either assignment order. Check affected holders after their
// perm_version update (the shared user-row lock), before committing.
// For a grant restrict this to the new assignment. For edits restrict it
// to changed screens. Copies have no holders until they are assigned.
func (q *req) checkCombined(tx pgx.Tx, n node, role uuid.UUID, assignment *uuid.UUID, changed []string) error {
	if q.p.SuperAdmin || (assignment == nil && len(changed) == 0) {
		return nil
	}
	rows, err := tx.Query(q.ctx, `
        SELECT DISTINCT r.code, a.bit, (lim.max_amount*100)::bigint
          FROM role_assignments x
          JOIN role_assignments y ON y.user_id=x.user_id AND y.role_id<>x.role_id
          JOIN role_permissions p ON p.role_id=x.role_id
          JOIN role_permissions own_view ON own_view.role_id=p.role_id AND own_view.resource_id=p.resource_id
            AND own_view.scope='own'
          JOIN actions a ON a.id=p.action_id
          JOIN resources r ON r.id=p.resource_id
          JOIN role_permissions v ON v.role_id=y.role_id AND v.resource_id=p.resource_id AND v.scope='all'
          JOIN actions view_action ON view_action.id=v.action_id AND view_action.code='VIEW' AND own_view.action_id=view_action.id
          LEFT JOIN role_approval_limits lim ON lim.role_id=p.role_id AND lim.resource_id=p.resource_id
          LEFT JOIN branches bx ON bx.id=x.branch_id
          LEFT JOIN branches by_branch ON by_branch.id=y.branch_id
          LEFT JOIN companies cx ON cx.id=COALESCE(x.company_id,bx.company_id)
          LEFT JOIN companies cy ON cy.id=COALESCE(y.company_id,by_branch.company_id)
         WHERE ($1=x.role_id OR $1=y.role_id)
           AND ($2::uuid IS NULL OR x.id=$2 OR y.id=$2)
           AND ($3::text[] IS NULL OR r.code=ANY($3))
           AND GREATEST(current_date,x.valid_from,y.valid_from)<=LEAST(
                COALESCE(x.valid_to,'infinity'),COALESCE(y.valid_to,'infinity'))
           AND (x.branch_id IS NULL OR y.branch_id IS NULL OR x.branch_id=y.branch_id)
           AND (cx.id IS NULL OR cy.id IS NULL OR cx.id=cy.id)
           AND COALESCE(COALESCE(x.group_id,cx.group_id)=COALESCE(y.group_id,cy.group_id),true)
           AND (NOT EXISTS(SELECT 1 FROM role_assignment_types WHERE assignment_id=x.id)
             OR NOT EXISTS(SELECT 1 FROM role_assignment_types WHERE assignment_id=y.id)
             OR EXISTS(SELECT 1 FROM role_assignment_types tx JOIN role_assignment_types ty USING(business_type_id)
                       WHERE tx.assignment_id=x.id AND ty.assignment_id=y.id))`, role, assignment, changed)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var res string
		var bit int64
		var limit *int64
		if err := rows.Scan(&res, &bit, &limit); err != nil {
			return err
		}
		if _, ok := authz.OwnLabels[res]; !ok {
			continue
		}
		full := q.actor.at(n, res, false)
		amount := int64(authz.NoLimit)
		if limit != nil {
			amount = *limit
		}
		if full.bits&authz.Action(bit) == 0 || (authz.Action(bit) == authz.Approve && !full.allows(amount)) {
			return errDelegation
		}
	}
	return rows.Err()
}

var errDelegation = errors.New("the role would exceed your permissions, record scope or approval limit at this level")

// Permission and limit replacements use this same lock. Never rely on the
// options shown in an earlier request when copying or assigning a role.
func lockRole(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var found uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return errDelegation
	}
	return err
}

func (q *req) checkRoleTx(tx pgx.Tx, n node, id uuid.UUID) error {
	if err := lockRole(q.ctx, tx, id); err != nil {
		return err
	}
	perms, own, err := rolePerms(q.ctx, tx, id)
	if err != nil {
		return err
	}
	caps, err := roleCeilings(q.ctx, tx, id)
	if err != nil {
		return err
	}
	if ok, _ := q.actor.covers(n, perms, caps, own); !ok {
		return errDelegation
	}
	return nil
}
