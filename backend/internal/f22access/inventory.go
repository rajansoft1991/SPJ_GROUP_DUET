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

// Flag names a difference between today's reach and the proposed explicit scope.
const (
	FlagLost    = "lost"
	FlagWidened = "widened"
	FlagReview  = "review"
	FlagSame    = "same"
)

// Compared is one existing grant with today's reach, the proposed explicit scope, and
// every newly lost or widened right. Review lines convert nothing until a person chooses.
type Compared struct {
	Line
	Today    []string
	Proposed []string
	Flags    []string
	Lost     []string
	Widened  []string
}

// Inventory is the F46 before-and-after comparison for one group. It is read-only.
type Inventory struct {
	Report
	Compared         []Compared
	UnmappedBranches []string
	HeadOffices      []string
	CompanyOnlyUsers []string
	HeadOfficeUsers  []string
	OverlappingUsers []string
	Owners           []string
	ApprovalLimits   []string
	LostCount        int
	WidenedCount     int
}

// CompareGroup reads today's grants and mappings and compares them with the F22
// explicit-scope proposal. It writes nothing.
func CompareGroup(ctx context.Context, pool *pgxpool.Pool, groupCode string, date time.Time) (*Inventory, error) {
	rep, err := DryRun(ctx, pool, groupCode, date)
	if err != nil {
		return nil, err
	}
	inv := &Inventory{Report: *rep}
	for _, l := range rep.Lines {
		c := compareLine(l)
		inv.Compared = append(inv.Compared, c)
		if len(c.Lost) > 0 {
			inv.LostCount++
		}
		if len(c.Widened) > 0 {
			inv.WidenedCount++
		}
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var groupID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM company_groups WHERE code = $1`, groupCode).Scan(&groupID); err != nil {
		return nil, fmt.Errorf("group %s: %w", groupCode, err)
	}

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

	if err := each(func(rows pgx.Rows) error {
		var company, branch, kind string
		var mapped bool
		if err := rows.Scan(&company, &branch, &kind, &mapped); err != nil {
			return err
		}
		name := company + "/" + branch
		if kind == "head_office" {
			inv.HeadOffices = append(inv.HeadOffices, name)
		}
		if !mapped && kind != "head_office" {
			inv.UnmappedBranches = append(inv.UnmappedBranches, name)
		}
		return nil
	}, `SELECT c.code, b.code, b.kind,
		EXISTS (SELECT 1 FROM branch_business_types m WHERE m.branch_id = b.id)
		FROM branches b JOIN companies c ON c.id = b.company_id
		WHERE c.group_id = $1 AND b.is_active
		ORDER BY c.code, b.code`, groupID); err != nil {
		return nil, err
	}

	type hold struct {
		email string
		kinds map[string]bool
		n     int
	}
	users := map[string]*hold{}
	if err := each(func(rows pgx.Rows) error {
		var email, kind string
		if err := rows.Scan(&email, &kind); err != nil {
			return err
		}
		h := users[email]
		if h == nil {
			h = &hold{email: email, kinds: map[string]bool{}}
			users[email] = h
		}
		h.kinds[kind] = true
		h.n++
		return nil
	}, `SELECT u.email,
		CASE
			WHEN ra.branch_id IS NOT NULL THEN 'branch'
			WHEN ra.company_id IS NOT NULL THEN 'company'
			WHEN ra.group_id IS NOT NULL THEN 'group'
			ELSE 'hierarchy'
		END
		FROM role_assignments ra
		JOIN users u ON u.id = ra.user_id
		LEFT JOIN companies c ON c.id = ra.company_id
		LEFT JOIN branches b ON b.id = ra.branch_id
		LEFT JOIN companies bc ON bc.id = b.company_id
		WHERE (c.group_id = $1 OR bc.group_id = $1 OR ra.group_id = $1
			OR ra.category_id IN (SELECT id FROM business_categories WHERE group_id = $1)
			OR ra.sub_category_id IN (SELECT s.id FROM business_sub_categories s JOIN business_categories k ON k.id = s.category_id WHERE k.group_id = $1)
			OR ra.business_type_id IN (SELECT t.id FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id JOIN business_categories k ON k.id = s.category_id WHERE k.group_id = $1))
		AND (ra.valid_to IS NULL OR ra.valid_to >= $2::date)
		AND ra.valid_from <= $2::date
		ORDER BY u.email, ra.id`, groupID, date); err != nil {
		return nil, err
	}
	for _, h := range users {
		if h.n > 1 {
			inv.OverlappingUsers = append(inv.OverlappingUsers, h.email)
		}
		if h.kinds["company"] && !h.kinds["branch"] && !h.kinds["group"] && !h.kinds["hierarchy"] {
			inv.CompanyOnlyUsers = append(inv.CompanyOnlyUsers, h.email)
		}
	}

	if err := each(func(rows pgx.Rows) error {
		var email string
		if err := rows.Scan(&email); err != nil {
			return err
		}
		inv.HeadOfficeUsers = append(inv.HeadOfficeUsers, email)
		return nil
	}, `SELECT DISTINCT u.email
		FROM role_assignments ra
		JOIN users u ON u.id = ra.user_id
		JOIN branches b ON b.id = ra.branch_id
		JOIN companies c ON c.id = b.company_id
		WHERE c.group_id = $1 AND b.kind = 'head_office' AND b.is_active
		AND (ra.valid_to IS NULL OR ra.valid_to >= $2::date)
		AND ra.valid_from <= $2::date
		ORDER BY u.email`, groupID, date); err != nil {
		return nil, err
	}

	if err := each(func(rows pgx.Rows) error {
		var label string
		if err := rows.Scan(&label); err != nil {
			return err
		}
		inv.Owners = append(inv.Owners, label)
		return nil
	}, `SELECT DISTINCT label FROM (
			SELECT u.email || ' (super admin)' AS label
			FROM users u
			WHERE u.is_super_admin
			UNION
			SELECT u.email || ' (GROUP_ADMIN)'
			FROM role_assignments ra
			JOIN users u ON u.id = ra.user_id
			JOIN roles r ON r.id = ra.role_id
			WHERE r.code = 'GROUP_ADMIN' AND ra.group_id = $1
			AND (ra.valid_to IS NULL OR ra.valid_to >= $2::date)
			AND ra.valid_from <= $2::date
		) s ORDER BY label`, groupID, date); err != nil {
		return nil, err
	}

	if err := each(func(rows pgx.Rows) error {
		var role, res string
		var amount string
		if err := rows.Scan(&role, &res, &amount); err != nil {
			return err
		}
		inv.ApprovalLimits = append(inv.ApprovalLimits, role+" "+res+" "+amount)
		return nil
	}, `SELECT r.code, res.code, l.max_amount::text
		FROM role_approval_limits l
		JOIN roles r ON r.id = l.role_id
		JOIN resources res ON res.id = l.resource_id
		WHERE r.group_id = $1
		ORDER BY r.code, res.code`, groupID); err != nil {
		return nil, err
	}

	sort.Strings(inv.UnmappedBranches)
	sort.Strings(inv.HeadOffices)
	sort.Strings(inv.CompanyOnlyUsers)
	sort.Strings(inv.HeadOfficeUsers)
	sort.Strings(inv.OverlappingUsers)
	sort.Strings(inv.Owners)
	return inv, tx.Commit(ctx)
}

func compareLine(l Line) Compared {
	c := Compared{Line: l, Today: append([]string{}, l.TodayOpen...)}
	for _, g := range l.Proposed {
		c.Proposed = append(c.Proposed, proposedText(g))
	}
	for _, d := range l.Denies {
		c.Proposed = append(c.Proposed, "deny "+d.Resource+" "+d.Action+" in "+d.Company)
	}
	today := reachToday(l)
	proposed := reachProposed(l)
	for _, item := range today {
		if !reachCovers(proposed, item) {
			c.Lost = append(c.Lost, item)
		}
	}
	for _, item := range proposed {
		if !reachCovers(today, item) && !strings.HasPrefix(item, "deny ") {
			c.Widened = append(c.Widened, item)
		}
	}
	switch {
	case l.Outcome == Review:
		c.Flags = append(c.Flags, FlagReview)
	case len(c.Lost) == 0 && len(c.Widened) == 0:
		c.Flags = append(c.Flags, FlagSame)
	}
	if len(c.Lost) > 0 {
		c.Flags = append(c.Flags, FlagLost)
	}
	if len(c.Widened) > 0 {
		c.Flags = append(c.Flags, FlagWidened)
	}
	return c
}

func proposedText(g Grant) string {
	return g.Company + ": branches " + setText(g.Branches) + ", types " + setText(g.Types)
}

func reachToday(l Line) []string {
	var out []string
	for _, open := range l.TodayOpen {
		open = strings.TrimSpace(open)
		if open == "" {
			continue
		}
		if i := strings.Index(open, " ("); i > 0 {
			out = append(out, open[:i]+"/*")
			continue
		}
		out = append(out, open)
	}
	return out
}

func reachProposed(l Line) []string {
	if l.Outcome == Review {
		// A review line converts nothing until a person chooses, so the proposed-after
		// reach of an unconfirmed conversion is empty. The candidates stay on Proposed.
		return nil
	}
	var out []string
	for _, g := range l.Proposed {
		if g.Branches.All {
			out = append(out, g.Company+"/*")
			continue
		}
		out = append(out, g.Branches.IDs...)
	}
	for _, d := range l.Denies {
		out = append(out, "deny "+d.Resource+" "+d.Action+" in "+d.Company)
	}
	return out
}

func reachCovers(have []string, want string) bool {
	for _, h := range have {
		if h == want {
			return true
		}
		if strings.HasSuffix(h, "/*") && strings.HasPrefix(want, strings.TrimSuffix(h, "/*")+"/") {
			return true
		}
		if strings.HasSuffix(want, "/*") && h == want {
			return true
		}
	}
	return false
}

// Markdown renders the F46 comparison. Nothing in it was written.
func (inv *Inventory) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# F46 grant inventory · group %s · %s\n\nNothing was written. Inputs %d. Lost %d. Widened %d.\n\n",
		inv.Group, inv.Date.Format("2006-01-02"), inv.Inputs, inv.LostCount, inv.WidenedCount)
	b.WriteString("| User | Given today at | Opens today | Proposed explicit scope | Flags | Lost | Widened |\n|---|---|---|---|---|---|---|\n")
	for _, c := range inv.Compared {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n",
			c.User, c.Where, strings.Join(c.Today, "; "), strings.Join(c.Proposed, "; "),
			strings.Join(c.Flags, ", "), strings.Join(c.Lost, "; "), strings.Join(c.Widened, "; "))
	}
	fmt.Fprintf(&b, "\nUnmapped operating branches: %s\n", joinOrNone(inv.UnmappedBranches))
	fmt.Fprintf(&b, "Head offices: %s\n", joinOrNone(inv.HeadOffices))
	fmt.Fprintf(&b, "Company-only users: %s\n", joinOrNone(inv.CompanyOnlyUsers))
	fmt.Fprintf(&b, "Head-office users: %s\n", joinOrNone(inv.HeadOfficeUsers))
	fmt.Fprintf(&b, "Overlapping roles: %s\n", joinOrNone(inv.OverlappingUsers))
	fmt.Fprintf(&b, "Owners: %s\n", joinOrNone(inv.Owners))
	fmt.Fprintf(&b, "Approval limits: %s\n", joinOrNone(inv.ApprovalLimits))
	return b.String()
}

func joinOrNone(v []string) string {
	if len(v) == 0 {
		return "none"
	}
	return strings.Join(v, ", ")
}
