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
	p     *auth.Principal
	nodes *orgNodes
	held  map[string]map[string]authz.Action // node key -> resource -> actions
}

func loadActor(ctx context.Context, db *pgxpool.Pool, p *auth.Principal, nodes *orgNodes) (*actor, error) {
	a := &actor{p: p, nodes: nodes, held: map[string]map[string]authz.Action{}}
	if p.SuperAdmin {
		return a, nil
	}
	rows, err := db.Query(ctx,
		`SELECT ra.group_id, ra.category_id, ra.sub_category_id, ra.business_type_id, ra.company_id, ra.branch_id,
		        r.code, bit_or(ac.bit)
		   FROM role_assignments ra
		   JOIN role_permissions rp ON rp.role_id = ra.role_id
		   JOIN resources r         ON r.id = rp.resource_id
		   JOIN actions ac          ON ac.id = rp.action_id
		  WHERE ra.user_id = $1 AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')
		    AND NOT EXISTS (SELECT 1 FROM role_assignment_types rat WHERE rat.assignment_id = ra.id)
		  GROUP BY 1, 2, 3, 4, 5, 6, 7`, p.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cols [6]*uuid.UUID
		var resource string
		var bits int64
		if err := rows.Scan(&cols[0], &cols[1], &cols[2], &cols[3], &cols[4], &cols[5], &resource, &bits); err != nil {
			return nil, err
		}
		if authz.AccessScopeEnforced() && (cols[1] != nil || cols[2] != nil || cols[3] != nil) {
			continue // ACCESS_SCOPE=enforce: a category, sub-category or type grant gives nothing (G1)
		}
		n, ok := nodes.nodeOf(cols)
		if !ok {
			continue // a grant elsewhere in the group; it gives no rights here
		}
		if a.held[n.key()] == nil {
			a.held[n.key()] = map[string]authz.Action{}
		}
		a.held[n.key()][resource] |= authz.Action(bits)
	}
	return a, rows.Err()
}

// heldAt merges what the actor holds at n and at every node above it.
func (a *actor) heldAt(n node) map[string]authz.Action {
	out := map[string]authz.Action{}
	for _, k := range append([]string{n.key()}, n.ancestors...) {
		for r, bits := range a.held[k] {
			out[r] |= bits
		}
	}
	return out
}

// can reports whether the actor holds the action on the resource at n (or above it).
func (a *actor) can(n node, resource string, act authz.Action) bool {
	return a.p.SuperAdmin || a.heldAt(n)[resource]&act == act
}

// covers reports whether the actor already holds every permission of a role at n, so handing
// the role out (or adding to it) cannot give anyone more than the actor has. It returns the
// first missing permission for the error message.
func (a *actor) covers(n node, perms map[string]authz.Action) (bool, string) {
	if a.p.SuperAdmin {
		return true, ""
	}
	held := a.heldAt(n)
	for r, bits := range perms {
		if missing := bits &^ held[r]; missing != 0 {
			return false, fmt.Sprintf("%s %s", r, missing.Names()[0])
		}
	}
	return true, ""
}

// rolePerms returns a role's permissions as resource -> actions.
func rolePerms(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, roleID uuid.UUID) (map[string]authz.Action, error) {
	rows, err := q.Query(ctx,
		`SELECT r.code, bit_or(a.bit)
		   FROM role_permissions rp JOIN resources r ON r.id = rp.resource_id JOIN actions a ON a.id = rp.action_id
		  WHERE rp.role_id = $1 GROUP BY r.code`, roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]authz.Action{}
	for rows.Next() {
		var r string
		var bits int64
		if err := rows.Scan(&r, &bits); err != nil {
			return nil, err
		}
		out[r] = authz.Action(bits)
	}
	return out, rows.Err()
}
