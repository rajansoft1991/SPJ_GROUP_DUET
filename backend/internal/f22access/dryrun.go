package f22access

import (
	"context"
	"fmt"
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
	Future  = "future"  // starts after the dry-run date: not active on it; its grants are shown with their start
)

// Business is the business time zone (India Standard Time, no daylight saving). A role
// assignment's valid_from and valid_to are dates in it, and valid_to is inclusive: the last day
// it applies. The model's To is exclusive, so a grant ends at 00:00 on the day after valid_to.
var Business = time.FixedZone("IST", 5*3600+1800)

// Line is one existing role assignment or user override and what the dry run proposes for it.
type Line struct {
	Source    string // "assignment" or "override"
	ID        string
	User      string
	Role      string
	Where     string // where it is given today, e.g. "type CAT/SUB/TYPE"
	TodayOpen []string
	Outcome   string
	Proposed  []Grant
	Denies    []Deny
	Note      string
}

// Report is the dry-run result for one group. It is produced in a read-only transaction.
// Branch and type IDs in it are scoped, so codes that repeat elsewhere never collide: a branch
// is "COMPANY/BRANCH" and a type is its path "CATEGORY/SUB_CATEGORY/TYPE".
type Report struct {
	Group  string
	Date   time.Time
	Lines  []Line
	Counts map[string]int
	// Inputs counts the role assignments and user overrides read; Reconcile checks that every
	// one of them has exactly one line and one outcome.
	Inputs int
	// BranchOf maps each open branch (scoped ID) to its company code, to build a Model.
	BranchOf map[string]string
}

// Reconcile checks that every input was given exactly one known outcome.
func (r *Report) Reconcile() error {
	sum := 0
	for o, n := range r.Counts {
		if o != Direct && o != Review && o != Expired && o != Future {
			return fmt.Errorf("unknown outcome %q", o)
		}
		sum += n
	}
	if sum != r.Inputs || len(r.Lines) != r.Inputs {
		return fmt.Errorf("%d inputs, %d lines, %d outcomes", r.Inputs, len(r.Lines), sum)
	}
	return nil
}

// company is one company of the group as the dry run sees it.
type company struct {
	id, code string
	active   bool
	types    []string            // type ids the company has, in path order
	mapped   map[string][]string // type id -> branch ids mapped to it
}

// branch is one branch of the group, open or closed.
type branch struct {
	id, company, code string
	active            bool
}

// btype is one business type of the group with its path.
type btype struct {
	id, cat, sub, path string
}

// businessDay is the start of a date in the business time zone.
func businessDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, Business)
}

// DryRun reads today's role assignments and user overrides of one group and proposes explicit
// grants for each. It runs in a READ ONLY transaction, so it cannot change any row.
func DryRun(ctx context.Context, pool *pgxpool.Pool, groupCode string, date time.Time) (*Report, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only

	rep := &Report{Group: groupCode, Date: date, Counts: map[string]int{}, BranchOf: map[string]string{}}
	var groupID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM company_groups WHERE code = $1`, groupCode).Scan(&groupID); err != nil {
		return nil, fmt.Errorf("group %s: %w", groupCode, err)
	}
	// each runs a query and calls scan for every row, checking the iteration error at the end.
	each := func(scan func(pgx.Rows) error, q string, args ...any) error {
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}

	// The group's companies (open and inactive), types with their paths, branches (open and
	// closed) and branch mappings.
	companies := map[string]*company{}
	var order []string
	if err := each(func(rows pgx.Rows) error {
		c := &company{mapped: map[string][]string{}}
		var status string
		if err := rows.Scan(&c.id, &c.code, &status); err != nil {
			return err
		}
		c.active = status == "active"
		companies[c.id] = c
		order = append(order, c.id)
		return nil
	}, `SELECT id::text, code, status FROM companies WHERE group_id = $1 ORDER BY code`, groupID); err != nil {
		return nil, err
	}
	types := map[string]btype{}
	if err := each(func(rows pgx.Rows) error {
		var t btype
		var cat, sub, code string
		if err := rows.Scan(&t.id, &t.cat, &t.sub, &cat, &sub, &code); err != nil {
			return err
		}
		t.path = cat + "/" + sub + "/" + code
		types[t.id] = t
		return nil
	}, `SELECT t.id::text, k.id::text, s.id::text, k.code, s.code, t.code
		FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id
		JOIN business_categories k ON k.id = s.category_id WHERE k.group_id = $1 ORDER BY k.code, s.code, t.code`, groupID); err != nil {
		return nil, err
	}
	if err := each(func(rows pgx.Rows) error {
		var co, ty string
		if err := rows.Scan(&co, &ty); err != nil {
			return err
		}
		if c := companies[co]; c != nil {
			c.types = append(c.types, ty)
		}
		return nil
	}, `SELECT cbt.company_id::text, cbt.business_type_id::text FROM company_business_types cbt
		JOIN companies c ON c.id = cbt.company_id JOIN business_types t ON t.id = cbt.business_type_id
		WHERE c.group_id = $1 ORDER BY c.code, t.code, t.id`, groupID); err != nil {
		return nil, err
	}
	for _, c := range companies {
		sort.SliceStable(c.types, func(i, j int) bool { return types[c.types[i]].path < types[c.types[j]].path })
	}
	branches := map[string]branch{}
	if err := each(func(rows pgx.Rows) error {
		var b branch
		if err := rows.Scan(&b.id, &b.company, &b.code, &b.active); err != nil {
			return err
		}
		branches[b.id] = b
		if c := companies[b.company]; c != nil && b.active {
			rep.BranchOf[c.code+"/"+b.code] = c.code
		}
		return nil
	}, `SELECT b.id::text, b.company_id::text, b.code, b.is_active FROM branches b JOIN companies c ON c.id = b.company_id
		WHERE c.group_id = $1 ORDER BY b.code`, groupID); err != nil {
		return nil, err
	}
	if err := each(func(rows pgx.Rows) error {
		var co, ty, br string
		if err := rows.Scan(&co, &ty, &br); err != nil {
			return err
		}
		if c := companies[co]; c != nil {
			c.mapped[ty] = append(c.mapped[ty], br)
		}
		return nil
	}, `SELECT bbt.company_id::text, bbt.business_type_id::text, bbt.branch_id::text
		FROM branch_business_types bbt JOIN companies c ON c.id = bbt.company_id WHERE c.group_id = $1`, groupID); err != nil {
		return nil, err
	}
	// scoped names a branch as COMPANY/BRANCH, or reports it unresolved.
	scoped := func(id string) (string, bool) {
		b, ok := branches[id]
		if !ok || companies[b.company] == nil {
			return "branch " + id + " (unresolved)", false
		}
		return companies[b.company].code + "/" + b.code, true
	}

	// Role actions and approval limits (kept in paise, the smallest unit of the rupee).
	roleActions := map[string]map[string][]string{}
	if err := each(func(rows pgx.Rows) error {
		var role, res, act string
		if err := rows.Scan(&role, &res, &act); err != nil {
			return err
		}
		if roleActions[role] == nil {
			roleActions[role] = map[string][]string{}
		}
		roleActions[role][res] = append(roleActions[role][res], act)
		return nil
	}, `SELECT rp.role_id::text, r.code, a.code FROM role_permissions rp
		JOIN resources r ON r.id = rp.resource_id JOIN actions a ON a.id = rp.action_id ORDER BY 1, 2, 3`); err != nil {
		return nil, err
	}
	roleLimits := map[string]map[string]int64{}
	if err := each(func(rows pgx.Rows) error {
		var role, res string
		var paise int64
		if err := rows.Scan(&role, &res, &paise); err != nil {
			return err
		}
		if roleLimits[role] == nil {
			roleLimits[role] = map[string]int64{}
		}
		roleLimits[role][res] = paise
		return nil
	}, `SELECT l.role_id::text, r.code, (l.max_amount * 100)::bigint FROM role_approval_limits l
		JOIN resources r ON r.id = l.resource_id`); err != nil {
		return nil, err
	}

	// Assignments of the group: at the group, a path node of the group, a company or a branch of it.
	type raw struct {
		id, user, roleID, role, group, cat, sub, typ, co, br, node string
		from                                                       time.Time
		to                                                         *time.Time
	}
	var all []raw
	if err := each(func(rows pgx.Rows) error {
		var r raw
		if err := rows.Scan(&r.id, &r.user, &r.roleID, &r.role, &r.group, &r.cat, &r.sub, &r.typ, &r.co, &r.br, &r.node, &r.from, &r.to); err != nil {
			return err
		}
		all = append(all, r)
		return nil
	}, `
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
		ORDER BY u.email, ro.code, ra.id`, groupID); err != nil {
		return nil, err
	}
	rep.Inputs += len(all)
	today := businessDay(date)
	allSet := Set{All: true}
	for _, r := range all {
		l := Line{Source: "assignment", ID: r.id, User: r.user, Role: r.role}
		from := businessDay(r.from)
		var to *time.Time
		if r.to != nil {
			end := businessDay(*r.to).AddDate(0, 0, 1)
			to = &end
		}
		g := func(c *company, br, ty Set) Grant {
			return Grant{ID: r.id + "/" + c.code, User: r.user, Role: r.role, Company: c.code, Branches: br, Types: ty,
				Actions: roleActions[r.roleID], Limits: roleLimits[r.roleID], From: from, To: to}
		}
		switch {
		case r.co != "":
			c := companies[r.co]
			l.Where = "company " + c.code
			if !c.active {
				l.Outcome, l.Note = Review, "company "+c.code+" is inactive; nothing is converted until a person decides"
				break
			}
			l.TodayOpen = []string{c.code + " (all branches, all types)"}
			l.Outcome, l.Proposed = Direct, []Grant{g(c, allSet, allSet)}
		case r.br != "":
			name, ok := scoped(r.br)
			l.Where = "branch " + name
			b := branches[r.br]
			switch {
			case !ok:
				l.Outcome, l.Note = Review, "the branch cannot be resolved in the group; nothing is converted"
			case !b.active:
				l.Outcome, l.Note = Review, "branch "+name+" is closed; nothing is converted, a person decides whether access is still needed"
			case !companies[b.company].active:
				l.Outcome, l.Note = Review, "company "+companies[b.company].code+" is inactive; nothing is converted"
			default:
				l.TodayOpen = []string{name}
				l.Outcome, l.Proposed = Direct, []Grant{g(companies[b.company], Set{IDs: []string{name}}, allSet)}
			}
		case r.group != "":
			l.Where = "group " + groupCode
			var skipped []string
			for _, co := range order {
				c := companies[co]
				if !c.active {
					skipped = append(skipped, c.code)
					continue
				}
				l.TodayOpen = append(l.TodayOpen, c.code+" (all branches, all types)")
				l.Proposed = append(l.Proposed, g(c, allSet, allSet))
			}
			l.Outcome, l.Note = Direct, "listed per company; a company added later is not included until granted"
			if len(skipped) > 0 {
				l.Note += "; inactive companies left out: " + strings.Join(skipped, ", ")
			}
		default:
			level, node := "type", r.typ
			if r.cat != "" {
				level, node = "category", r.cat
			} else if r.sub != "" {
				level, node = "sub-category", r.sub
			}
			l.Where = level + " " + r.node
			if t, ok := types[node]; ok && level == "type" {
				l.Where = level + " " + t.path
			}
			l.Outcome = Review
			var closed []string
			companiesWith := 0
			for _, co := range order {
				c := companies[co]
				has := false
				for _, ty := range c.types {
					t := types[ty]
					if t.cat != node && t.sub != node && t.id != node {
						continue
					}
					has = true
					if !c.active {
						continue
					}
					// One candidate per (company, type) with that type's own open mapped branches:
					// the actual combinations, never every type with every branch.
					var brs []string
					for _, b := range c.mapped[ty] {
						name, ok := scoped(b)
						switch {
						case !ok:
							closed = append(closed, name)
						case !branches[b].active:
							closed = append(closed, name+" (closed)")
						default:
							brs = append(brs, name)
						}
					}
					if len(brs) == 0 {
						continue
					}
					sort.Strings(brs)
					gr := g(c, Set{IDs: brs}, Set{IDs: []string{t.path}})
					gr.ID += "/" + t.path
					l.Proposed = append(l.Proposed, gr)
				}
				if has {
					companiesWith++
					if c.active {
						l.TodayOpen = append(l.TodayOpen, c.code+" (all branches, all types)")
					}
				}
			}
			switch {
			case len(types) > 0 && !known(types, node):
				l.Note = "the " + level + " cannot be resolved in the group; nothing is converted"
			case companiesWith == 0:
				l.Note = "opens no company today; a person decides whether it is still needed"
			case len(l.Proposed) == 0:
				l.Note = "no open branch is mapped to this " + level + "; a person decides whether it is still needed"
			default:
				l.Note = fmt.Sprintf("%d candidate(s) over %d company(ies), one per type with its own mapped branches; today's whole-company reach narrows, so a person confirms it", len(l.Proposed), companiesWith)
			}
			if len(closed) > 0 {
				sort.Strings(closed)
				l.Note += "; left out: " + strings.Join(closed, ", ")
			}
		}
		// Dates last: an ended assignment is not converted, one that has not started is not active.
		switch {
		case r.to != nil && businessDay(*r.to).Before(today):
			l.Outcome, l.Proposed, l.Note = Expired, nil, "ended "+r.to.Format("2006-01-02")
		case from.After(today):
			l.Outcome = Future
			l.Note = strings.TrimSuffix("starts "+r.from.Format("2006-01-02")+"; not active on the dry-run date; "+l.Note, "; ")
		}
		rep.Lines = append(rep.Lines, l)
	}

	// User overrides in the group's companies: denies carry over; allows beyond a role need review.
	// An override's expires_at is an instant, kept as it is.
	if err := each(func(rows pgx.Rows) error {
		var uid, email, co, res, act, effect, reason string
		var exp *time.Time
		if err := rows.Scan(&uid, &email, &co, &res, &act, &effect, &reason, &exp); err != nil {
			return err
		}
		rep.Inputs++
		l := Line{Source: "override", ID: uid + "/" + co + "/" + res + "/" + act, User: email, Where: "company " + co, Note: reason}
		switch {
		case exp != nil && !exp.After(date):
			l.Outcome = Expired
		case effect == "deny":
			l.Outcome, l.Denies = Direct, []Deny{{User: email, Company: co, Resource: res, Action: act, Expires: exp}}
		default:
			l.Outcome = Review
			l.Note = "an allow outside any role (" + res + " " + act + "); a person decides the role or branch it belongs to"
		}
		rep.Lines = append(rep.Lines, l)
		return nil
	}, `SELECT o.user_id::text, u.email, c.code, r.code, a.code, o.effect, o.reason, o.expires_at
		FROM user_permission_overrides o JOIN users u ON u.id = o.user_id JOIN companies c ON c.id = o.company_id
		JOIN resources r ON r.id = o.resource_id JOIN actions a ON a.id = o.action_id
		WHERE c.group_id = $1 ORDER BY u.email, c.code, r.code, a.code`, groupID); err != nil {
		return nil, err
	}
	for _, l := range rep.Lines {
		rep.Counts[l.Outcome]++
	}
	if err := rep.Reconcile(); err != nil {
		return nil, err
	}
	return rep, tx.Commit(ctx)
}

// known reports whether a path node (category, sub-category or type id) is one of the group's.
func known(types map[string]btype, node string) bool {
	for _, t := range types {
		if t.cat == node || t.sub == node || t.id == node {
			return true
		}
	}
	return false
}

// Markdown renders the report for the handoff or a reviewer.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# F22 conversion dry run · group %s · %s\n\nNothing was written. Inputs %d. Counts: direct %d, review %d, expired %d, future %d.\n\n",
		r.Group, r.Date.Format("2006-01-02"), r.Inputs, r.Counts[Direct], r.Counts[Review], r.Counts[Expired], r.Counts[Future])
	b.WriteString("| Source | User | Role | Given today at | Opens today | Outcome | Proposed explicit grants | Note |\n|---|---|---|---|---|---|---|---|\n")
	for _, l := range r.Lines {
		var prop []string
		for _, g := range l.Proposed {
			p := fmt.Sprintf("%s: branches %s, types %s, from %s", g.Company, setText(g.Branches), setText(g.Types), g.From.Format("2006-01-02"))
			if g.To != nil {
				p += ", last day " + g.To.AddDate(0, 0, -1).Format("2006-01-02")
			}
			p += limitsText(g.Limits)
			prop = append(prop, p)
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

func limitsText(l map[string]int64) string {
	if len(l) == 0 {
		return ""
	}
	var out []string
	for res, p := range l {
		out = append(out, fmt.Sprintf("%s %d.%02d", res, p/100, p%100))
	}
	sort.Strings(out)
	return ", approval limit " + strings.Join(out, "; ")
}
