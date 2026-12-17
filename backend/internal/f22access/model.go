// Package f22access is the F22 (G1) explicit access model: a pure Go rehearsal that keeps a
// grant's role, company, eligible branches, business selection, exceptions and expiry together
// as one record, so no grant is ever multiplied across companies or branches it does not name.
// It decides nothing in the running API: today's rules stay in internal/authz until B05 (F24)
// builds enforcement. docs/F22_ACCESS_MODEL.md explains it; DryRun reports how today's grants
// would convert, without writing anything.
package f22access

import (
	"slices"
	"time"
)

// Set is an explicit selection. Empty means none; All must be chosen on purpose (G3).
type Set struct {
	All bool
	IDs []string
}

func (s Set) Has(id string) bool { return s.All || slices.Contains(s.IDs, id) }

// Exception changes one grant at one branch only. A deny removes actions there; an allow adds
// actions there. Neither reaches another branch or company.
type Exception struct {
	Branch  string
	Deny    []string // actions removed at Branch
	Allow   []string // actions added at Branch
	Reason  string
	Expires *time.Time
}

// Grant is one explicit assignment: what (role actions) and where (one company, its eligible
// branches, the business selection), for how long, and who delegated it.
type Grant struct {
	ID         string
	User       string
	Company    string
	Branches   Set
	Types      Set
	Actions    map[string][]string // resource -> actions of the role
	Exceptions []Exception
	From       time.Time
	To         *time.Time
	// DelegatedFrom names the delegator's grant; a delegation never exceeds it.
	DelegatedFrom string
}

// Deny is a user-level deny that beats every grant in its company.
type Deny struct {
	User, Company, Resource, Action string
	Expires                         *time.Time
}

// Request is one call: who, when, and the full context it acts in.
type Request struct {
	User, Company, Branch, Type, Resource, Action string
	At                                            time.Time
}

// Model holds the grants, denies and the organisation they refer to.
type Model struct {
	Grants   []Grant
	Denies   []Deny
	BranchOf map[string]string // branch -> company
}

func active(at time.Time, from time.Time, to *time.Time) bool {
	return !at.Before(from) && (to == nil || at.Before(*to))
}

func (m *Model) grant(id string) *Grant {
	for i := range m.Grants {
		if m.Grants[i].ID == id {
			return &m.Grants[i]
		}
	}
	return nil
}

// valid reports whether a grant may be used at all at time at: active, inside its company, and,
// for a delegation, still covered by an active delegator grant of the same company, branches,
// types and actions.
func (m *Model) valid(g *Grant, at time.Time) bool {
	if !active(at, g.From, g.To) {
		return false
	}
	for _, b := range g.Branches.IDs {
		if m.BranchOf[b] != g.Company {
			return false
		}
	}
	if g.DelegatedFrom == "" {
		return true
	}
	d := m.grant(g.DelegatedFrom)
	if d == nil || d.DelegatedFrom != "" || d.Company != g.Company || !m.valid(d, at) {
		return false
	}
	if !covers(d.Branches, g.Branches) || !covers(d.Types, g.Types) {
		return false
	}
	for r, acts := range g.Actions {
		for _, a := range acts {
			if !slices.Contains(d.Actions[r], a) {
				return false
			}
		}
	}
	return true
}

func covers(outer, inner Set) bool {
	if outer.All {
		return true
	}
	if inner.All {
		return false
	}
	for _, id := range inner.IDs {
		if !slices.Contains(outer.IDs, id) {
			return false
		}
	}
	return true
}

// Allows decides one request. A grant applies only when every part of the request lies inside
// the same grant: its company, one of its branches and one of its types. Exceptions apply at
// their own branch only; a user deny wins over everything in its company.
func (m *Model) Allows(r Request) bool {
	for _, d := range m.Denies {
		if d.User == r.User && d.Company == r.Company && d.Resource == r.Resource && d.Action == r.Action &&
			(d.Expires == nil || r.At.Before(*d.Expires)) {
			return false
		}
	}
	if r.Branch != "" && m.BranchOf[r.Branch] != r.Company {
		return false
	}
	for i := range m.Grants {
		g := &m.Grants[i]
		if g.User != r.User || g.Company != r.Company || !m.valid(g, r.At) {
			continue
		}
		// A company-level call (no branch) needs a grant over all the company's branches; a
		// branch-limited grant answers only at its own branches.
		if (r.Branch == "" && !g.Branches.All) || (r.Branch != "" && !g.Branches.Has(r.Branch)) {
			continue
		}
		if r.Type != "" && !g.Types.Has(r.Type) {
			continue
		}
		ok := slices.Contains(g.Actions[r.Resource], r.Action)
		for _, e := range g.Exceptions {
			if e.Branch != r.Branch || (e.Expires != nil && !r.At.Before(*e.Expires)) {
				continue
			}
			if slices.Contains(e.Deny, r.Action) {
				ok = false
			}
			if slices.Contains(e.Allow, r.Action) {
				ok = true
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// MaxDelegation is the owner-approved default delegation limit (F20 recommendation 3).
const MaxDelegation = 30 * 24 * time.Hour

// Delegate checks a proposed delegation against its delegator's grant and the default limit,
// and returns the reasons it is refused (none when it may be recorded).
func (m *Model) Delegate(d Grant, at time.Time, renewedByOwner bool) []string {
	var why []string
	src := m.grant(d.DelegatedFrom)
	if src == nil {
		return []string{"no delegator grant"}
	}
	if src.DelegatedFrom != "" {
		why = append(why, "a delegation cannot be delegated again")
	}
	if src.User == d.User {
		why = append(why, "a user cannot delegate to themselves")
	}
	if d.To == nil {
		why = append(why, "a delegation needs an end date")
	} else {
		if !renewedByOwner && d.To.Sub(d.From) > MaxDelegation {
			why = append(why, "longer than 30 days without the business owner's renewal")
		}
		if src.To != nil && d.To.After(*src.To) {
			why = append(why, "ends after the delegator's own grant")
		}
	}
	probe := d
	probe.DelegatedFrom = src.ID
	tmp := Model{Grants: append(slices.Clone(m.Grants), probe), BranchOf: m.BranchOf}
	if len(why) == 0 && !tmp.valid(&tmp.Grants[len(tmp.Grants)-1], d.From) {
		why = append(why, "wider than the delegator's grant (company, branches, types or actions)")
	}
	return why
}
