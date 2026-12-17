package f22access

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Outcome of one existing grant in the dry run.
const (
	Direct  = "direct"  // converts to explicit grants with the same reach
	Review  = "review"  // reach is unclear or would change: a person decides; nothing is converted
	Expired = "expired" // ended before the dry-run date: not converted
)

// Line is one existing role assignment or user override and what the dry run proposes for it.
type Line struct {
	Source    string // "assignment" or "override"
	ID        string
	User      string
	Role      string
	Where     string // where it is given today, e.g. "type GOODS_TRADER"
	TodayOpen []string
	Outcome   string
	Proposed  []Grant
	Denies    []Deny
	Note      string
}

// Report is the dry-run result for one group. It is produced in a read-only transaction.
type Report struct {
	Group  string
	Date   time.Time
	Lines  []Line
	Counts map[string]int
}

// company is one company of the group as the dry run sees it.
type company struct {
	id, code string
	types    map[string][3]string // type id -> category, sub-category, type
	typeCode map[string]string
	branches []string
	mapped   map[string][]string // type id -> branch ids mapped to it
}

// DryRun reads today's role assignments and user overrides of one group and proposes explicit
// grants for each. It runs in a READ ONLY transaction, so it cannot change any row.
func DryRun(ctx context.Context, pool *pgxpool.Pool, groupCode string, date time.Time) (*Report, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only

	rep := &Report{Group: groupCode, Date: date, Counts: map[string]int{}}
	var groupID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM company_groups WHERE code = $1`, groupCode).Scan(&groupID); err != nil {
		return nil, fmt.Errorf("group %s: %w", groupCode, err)
	}

	// The group's companies, their types (with the type's path), branches and branch mappings.
	companies := map[string]*company{}
	var order []string
	rows, err := tx.Query(ctx, `SELECT id::text, code FROM companies WHERE group_id = $1 ORDER BY code`, groupID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		c := &company{types: map[string][3]string{}, typeCode: map[string]string{}, mapped: map[string][]string{}}
		if err := rows.Scan(&c.id, &c.code); err != nil {
			rows.Close()
			return nil, err
		}
		companies[c.id] = c
		order = append(order, c.id)
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT cbt.company_id::text, t.id::text, s.category_id::text, t.sub_category_id::text, t.code
		FROM company_business_types cbt JOIN business_types t ON t.id = cbt.business_type_id
		JOIN business_sub_categories s ON s.id = t.sub_category_id
		JOIN companies c ON c.id = cbt.company_id WHERE c.group_id = $1`, groupID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var co, ty, cat, sub, code string
		if err := rows.Scan(&co, &ty, &cat, &sub, &code); err != nil {
			rows.Close()
			return nil, err
		}
		companies[co].types[ty] = [3]string{cat, sub, ty}
		companies[co].typeCode[ty] = code
	}
	rows.Close()
	branchCode := map[string]string{}
	rows, err = tx.Query(ctx, `SELECT b.id::text, b.company_id::text, b.code FROM branches b JOIN companies c ON c.id = b.company_id
		WHERE c.group_id = $1 AND b.is_active ORDER BY b.code`, groupID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, co, code string
		if err := rows.Scan(&id, &co, &code); err != nil {
			rows.Close()
			return nil, err
		}
		companies[co].branches = append(companies[co].branches, id)
		branchCode[id] = code
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT bbt.company_id::text, bbt.business_type_id::text, bbt.branch_id::text
		FROM branch_business_types bbt JOIN companies c ON c.id = bbt.company_id WHERE c.group_id = $1`, groupID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var co, ty, br string
		if err := rows.Scan(&co, &ty, &br); err != nil {
			rows.Close()
			return nil, err
		}
		companies[co].mapped[ty] = append(companies[co].mapped[ty], br)
	}
	rows.Close()

	// Role actions.
	roleActions := map[string]map[string][]string{}
	rows, err = tx.Query(ctx, `SELECT rp.role_id::text, r.code, a.code FROM role_permissions rp
		JOIN resources r ON r.id = rp.resource_id JOIN actions a ON a.id = rp.action_id ORDER BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var role, res, act string
		if err := rows.Scan(&role, &res, &act); err != nil {
			rows.Close()
			return nil, err
		}
		if roleActions[role] == nil {
			roleActions[role] = map[string][]string{}
		}
		roleActions[role][res] = append(roleActions[role][res], act)
	}
	rows.Close()

	// Assignments of the group: at the group, a path node of the group, a company or a branch of it.
	rows, err = tx.Query(ctx, `
		SELECT ra.id::text, u.email, ro.id::text, ro.code,
		       COALESCE(ra.group_id::text, ''), COALESCE(ra.category_id::text, ''), COALESCE(ra.sub_category_id::text, ''),
		       COALESCE(ra.business_type_id::text, ''), COALESCE(ra.company_id::text, ''), COALESCE(ra.branch_id::text, ''),
		       COALESCE(cat.code, sub.code, typ.code, ''), ra.valid_from, ra.valid_to
		FROM role_assignments ra
		JOIN users u ON u.id = ra.user_id
		JOIN roles ro ON ro.id = ra.role_id
		LEFT JOIN business_categories cat ON cat.id = ra.category_id
		LEFT JOIN business_sub_categories sub ON sub.id = ra.sub_category_id
		LEFT JOIN business_types typ ON typ.id = ra.business_type_id
		WHERE ra.group_id = $1
		   OR ra.company_id IN (SELECT id FROM companies WHERE group_id = $1)
		   OR ra.branch_id IN (SELECT b.id FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.group_id = $1)
		   OR cat.group_id = $1
		   OR sub.category_id IN (SELECT id FROM business_categories WHERE group_id = $1)
		   OR typ.sub_category_id IN (SELECT s.id FROM business_sub_categories s JOIN business_categories k ON k.id = s.category_id WHERE k.group_id = $1)
		ORDER BY u.email, ro.code, ra.id`, groupID)
	if err != nil {
		return nil, err
	}
	type raw struct {
		id, user, roleID, role, group, cat, sub, typ, co, br, node string
		from                                                       time.Time
		to                                                         *time.Time
	}
	var all []raw
	for rows.Next() {
		var r raw
		if err := rows.Scan(&r.id, &r.user, &r.roleID, &r.role, &r.group, &r.cat, &r.sub, &r.typ, &r.co, &r.br, &r.node, &r.from, &r.to); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, r)
	}
	rows.Close()
	branchCompany := map[string]string{}
	for _, c := range companies {
		for _, b := range c.branches {
			branchCompany[b] = c.id
		}
	}
	allSet := Set{All: true}
	for _, r := range all {
		l := Line{Source: "assignment", ID: r.id, User: r.user, Role: r.role}
		g := func(co string, br, ty Set) Grant {
			return Grant{ID: r.id + "/" + companies[co].code, User: r.user, Company: companies[co].code, Branches: br, Types: ty,
				Actions: roleActions[r.roleID], From: r.from, To: r.to}
		}
		switch {
		case r.to != nil && r.to.Before(date):
			l.Outcome, l.Where, l.Note = Expired, where(r.group, r.node, r.co, r.br, companies, branchCode, branchCompany), "ended "+r.to.Format("2006-01-02")
		case r.co != "":
			l.Where = "company " + companies[r.co].code
			l.TodayOpen = []string{companies[r.co].code + " (all branches, all types)"}
			l.Outcome, l.Proposed = Direct, []Grant{g(r.co, allSet, allSet)}
		case r.br != "":
			co := branchCompany[r.br]
			l.Where = "branch " + companies[co].code + "/" + branchCode[r.br]
			l.TodayOpen = []string{companies[co].code + "/" + branchCode[r.br]}
			l.Outcome, l.Proposed = Direct, []Grant{g(co, Set{IDs: []string{branchCode[r.br]}}, allSet)}
		case r.group != "":
			l.Where = "group " + groupCode
			for _, co := range order {
				l.TodayOpen = append(l.TodayOpen, companies[co].code+" (all branches, all types)")
				l.Proposed = append(l.Proposed, g(co, allSet, allSet))
			}
			l.Outcome, l.Note = Direct, "listed per company; a company added later is not included until granted"
		default:
			level, node := "type", r.typ
			if r.cat != "" {
				level, node = "category", r.cat
			} else if r.sub != "" {
				level, node = "sub-category", r.sub
			}
			l.Where = level + " " + r.node
			for _, co := range order {
				c := companies[co]
				var types, branches []string
				for ty, path := range c.types {
					if path[0] == node || path[1] == node || path[2] == node {
						types = append(types, c.typeCode[ty])
						for _, b := range c.mapped[ty] {
							if !slices.Contains(branches, branchCode[b]) {
								branches = append(branches, branchCode[b])
							}
						}
					}
				}
				if len(types) == 0 {
					continue
				}
				sort.Strings(branches)
				sort.Strings(types)
				l.TodayOpen = append(l.TodayOpen, c.code+" (all branches, all types)")
				gr := g(co, Set{IDs: branches}, Set{IDs: types})
				l.Proposed = append(l.Proposed, gr)
			}
			l.Outcome = Review
			switch len(l.Proposed) {
			case 0:
				l.Note = "opens no company today; a person decides whether it is still needed"
			case 1:
				l.Note = "one company has this " + level + "; the candidate narrows today's whole-company reach to the mapped branches, so a person confirms it"
			default:
				l.Note = fmt.Sprintf("%d companies share this %s; a person picks the company and branches (no cross-product)", len(l.Proposed), level)
			}
		}
		rep.Lines = append(rep.Lines, l)
	}

	// User overrides in the group's companies: denies carry over; allows beyond a role need review.
	rows, err = tx.Query(ctx, `SELECT o.user_id::text, u.email, c.code, r.code, a.code, o.effect, o.reason, o.expires_at
		FROM user_permission_overrides o JOIN users u ON u.id = o.user_id JOIN companies c ON c.id = o.company_id
		JOIN resources r ON r.id = o.resource_id JOIN actions a ON a.id = o.action_id
		WHERE c.group_id = $1 ORDER BY u.email, c.code, r.code, a.code`, groupID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid, email, co, res, act, effect, reason string
		var exp *time.Time
		if err := rows.Scan(&uid, &email, &co, &res, &act, &effect, &reason, &exp); err != nil {
			rows.Close()
			return nil, err
		}
		l := Line{Source: "override", ID: uid + "/" + co + "/" + res + "/" + act, User: email, Where: "company " + co, Note: reason}
		switch {
		case exp != nil && exp.Before(date):
			l.Outcome = Expired
		case effect == "deny":
			l.Outcome, l.Denies = Direct, []Deny{{User: email, Company: co, Resource: res, Action: act, Expires: exp}}
		default:
			l.Outcome = Review
			l.Note = "an allow outside any role (" + res + " " + act + "); a person decides the role or branch it belongs to"
		}
		rep.Lines = append(rep.Lines, l)
	}
	rows.Close()
	for _, l := range rep.Lines {
		rep.Counts[l.Outcome]++
	}
	return rep, tx.Commit(ctx)
}

// where names the place an expired assignment was given, for the report.
func where(group, node, co, br string, companies map[string]*company, branchCode, branchCompany map[string]string) string {
	switch {
	case co != "":
		return "company " + companies[co].code
	case br != "":
		return "branch " + companies[branchCompany[br]].code + "/" + branchCode[br]
	case group != "":
		return "group"
	}
	return "path " + node
}

// Markdown renders the report for the handoff or a reviewer.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# F22 conversion dry run · group %s · %s\n\nNothing was written. Counts: direct %d, review %d, expired %d.\n\n",
		r.Group, r.Date.Format("2006-01-02"), r.Counts[Direct], r.Counts[Review], r.Counts[Expired])
	b.WriteString("| Source | User | Role | Given today at | Opens today | Outcome | Proposed explicit grants | Note |\n|---|---|---|---|---|---|---|---|\n")
	for _, l := range r.Lines {
		var prop []string
		for _, g := range l.Proposed {
			prop = append(prop, fmt.Sprintf("%s: branches %s, types %s", g.Company, setText(g.Branches), typesText(g.Types)))
		}
		for _, d := range l.Denies {
			prop = append(prop, fmt.Sprintf("deny %s %s in %s", d.Resource, d.Action, d.Company))
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s | %s |\n", l.Source, l.User, l.Role, l.Where,
			strings.Join(l.TodayOpen, "; "), l.Outcome, strings.Join(prop, "; "), l.Note)
	}
	return b.String()
}

func setText(s Set) string {
	if s.All {
		return "all"
	}
	if len(s.IDs) == 0 {
		return "none"
	}
	return strings.Join(s.IDs, ", ")
}

func typesText(s Set) string {
	if s.All {
		return "all"
	}
	if len(s.IDs) == 0 {
		return "none"
	}
	return strings.Join(s.IDs, ", ")
}
