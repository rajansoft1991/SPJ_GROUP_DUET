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

// Exception changes one grant for one resource at one branch only. A deny removes actions there;
// an allow adds actions there. Neither reaches another resource, branch or company. A deny wins
// over an allow whatever their order. An exception that names no resource widens nothing: its
// allows are ignored and its denies apply to every resource at the branch (fail closed), and
// Review lists it.
type Exception struct {
	Branch   string
	Resource string
	Deny     []string // actions removed at Branch
	Allow    []string // actions added at Branch
	Reason   string
	Expires  *time.Time
}

// Grant is one explicit assignment: what (role actions) and where (one company, its eligible
// branches, the business selection), for how long, and who delegated it.
type Grant struct {
	ID         string
	User       string
	Role       string // the role the grant came from, kept for review and audit
	Company    string
	Branches   Set
	Types      Set
	Actions    map[string][]string // resource -> actions of the role
	Exceptions []Exception
	From       time.Time
	To         *time.Time // exclusive: the first instant the grant no longer applies
	Revoked    *time.Time // the grant stops at this instant
	// ApprovalLimit is the largest amount an APPROVE under this grant may carry; nil sets none.
	ApprovalLimit *int64
	// Limits are the role's approval limits per resource (the smallest unit, e.g. paise); a
	// resource listed here uses its own limit in place of ApprovalLimit.
	Limits map[string]int64
	// DelegatedFrom names the delegator's grant; a delegation never exceeds it, at creation or
	// at any use.
	DelegatedFrom string
}

// UntypedSetup lists the setup resources of this model that legitimately take no business type,
// such as masters and administration (CR1b). Every other resource is business work: a call to it
// must carry its business type. All types is a permission selection; it never supplies a missing
// type.
var UntypedSetup = []string{"admin.company", "admin.branch", "admin.user", "admin.role", "masters.unit", "inventory.item", "finance.account"}

// NeedsType reports whether a call to resource must carry a business type.
func NeedsType(resource string) bool { return !slices.Contains(UntypedSetup, resource) }

// Deny is a user-level deny that beats every grant in its company.
type Deny struct {
	User, Company, Resource, Action string
	Expires                         *time.Time
}

// Request is one call: who, when, and the full context it acts in.
type Request struct {
	User, Company, Branch, Type, Resource, Action string
	At                                            time.Time
	Amount                                        *int64 // for APPROVE under a grant with a limit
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
	if !active(at, g.From, g.To) || (g.Revoked != nil && !at.Before(*g.Revoked)) {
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
// the same grant: its company, one of its branches and one of its types. Business work without
// its type is refused even under All types; untyped setup work (UntypedSetup) needs a grant over
// All types (fail closed). Exceptions apply to their own resource at
// their own branch only; a user deny wins over everything in its company. A delegation answers
// only what its source grant would answer for the delegator at that moment.
func (m *Model) Allows(r Request) bool {
	if r.Branch != "" && m.BranchOf[r.Branch] != r.Company {
		return false
	}
	for i := range m.Grants {
		g := &m.Grants[i]
		if g.User == r.User && m.grantAllows(g, r) {
			return true
		}
	}
	return false
}

func (m *Model) denied(user string, r Request) bool {
	for _, d := range m.Denies {
		if d.User == user && d.Company == r.Company && d.Resource == r.Resource && d.Action == r.Action &&
			(d.Expires == nil || r.At.Before(*d.Expires)) {
			return true
		}
	}
	return false
}

// limit is the approval limit of g for one resource: the role's limit for it, else ApprovalLimit.
func (g *Grant) limit(resource string) *int64 {
	if v, ok := g.Limits[resource]; ok {
		return &v
	}
	return g.ApprovalLimit
}

// limitAbove reports whether a delegation's approval limit is above its source's, for the grant
// as a whole or for any resource it carries.
func limitAbove(g, src *Grant) bool {
	if src.ApprovalLimit != nil && (g.ApprovalLimit == nil || *g.ApprovalLimit > *src.ApprovalLimit) {
		return true
	}
	for res := range g.Actions {
		if s, l := src.limit(res), g.limit(res); s != nil && (l == nil || *l > *s) {
			return true
		}
	}
	return false
}

// grantAllows says whether grant g, held by its own user, answers r.
func (m *Model) grantAllows(g *Grant, r Request) bool {
	if m.denied(g.User, r) || g.Company != r.Company || !m.valid(g, r.At) {
		return false
	}
	// A company-level call (no branch) needs a grant over all the company's branches; a
	// branch-limited grant answers only at its own branches.
	if (r.Branch == "" && !g.Branches.All) || (r.Branch != "" && !g.Branches.Has(r.Branch)) {
		return false
	}
	if r.Type == "" && (NeedsType(r.Resource) || !g.Types.All) {
		return false
	}
	if r.Type != "" && !g.Types.Has(r.Type) {
		return false
	}
	ok := slices.Contains(g.Actions[r.Resource], r.Action)
	allow, deny := false, false
	for _, e := range g.Exceptions {
		if e.Branch != r.Branch || (e.Expires != nil && !r.At.Before(*e.Expires)) {
			continue
		}
		if e.Resource != "" && e.Resource != r.Resource {
			continue
		}
		if slices.Contains(e.Deny, r.Action) {
			deny = true
		}
		// Only a well-formed exception can allow: it names a resource and one branch of this
		// grant in its company. A blank, unknown or foreign branch never allows (CR1b).
		if m.exceptionValid(g, e) && slices.Contains(e.Allow, r.Action) {
			allow = true
		}
	}
	// A delegation cannot widen itself with an exception of its own.
	if allow && g.DelegatedFrom == "" {
		ok = true
	}
	if deny {
		ok = false
	}
	if lim := g.limit(r.Resource); ok && r.Action == "APPROVE" && lim != nil && (r.Amount == nil || *r.Amount > *lim) {
		ok = false
	}
	if !ok {
		return false
	}
	if g.DelegatedFrom != "" {
		return m.grantAllows(m.grant(g.DelegatedFrom), r)
	}
	return true
}

// exceptionValid reports whether an exception may add actions: it names a resource and a branch
// that belongs to the grant's company and is one of the grant's branches.
func (m *Model) exceptionValid(g *Grant, e Exception) bool {
	return e.Resource != "" && e.Branch != "" && m.BranchOf[e.Branch] == g.Company && g.Branches.Has(e.Branch)
}

// Review lists what needs an administrator's review instead of being widened: exceptions that
// name no resource or lie outside the grant's branches, delegations whose source is gone or no
// longer covers them, and delegated approval limits above the source's.
func (m *Model) Review(at time.Time) []string {
	var out []string
	for i := range m.Grants {
		g := &m.Grants[i]
		for _, e := range g.Exceptions {
			if e.Resource == "" {
				out = append(out, "grant "+g.ID+": exception at "+e.Branch+" names no resource; it only denies until reviewed")
			}
			switch {
			case e.Branch == "":
				out = append(out, "grant "+g.ID+": exception names no branch; it allows nothing")
			case m.BranchOf[e.Branch] != g.Company || !g.Branches.Has(e.Branch):
				out = append(out, "grant "+g.ID+": exception at "+e.Branch+" is not a branch of the grant; it has no effect")
			}
		}
		if g.DelegatedFrom != "" {
			src := m.grant(g.DelegatedFrom)
			if src == nil || (active(at, g.From, g.To) && !m.valid(g, at)) {
				out = append(out, "grant "+g.ID+": its delegator grant is gone or no longer covers it")
			} else if limitAbove(g, src) {
				out = append(out, "grant "+g.ID+": approval limit above the delegator's; the delegator's applies")
			}
		}
	}
	return out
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
	if limitAbove(&d, src) {
		why = append(why, "approval limit above the delegator's")
	}
	// The source's own restrictions at the start: user denies and its exception denies.
	for res, acts := range d.Actions {
		for _, a := range acts {
			probeReq := Request{Company: d.Company, Resource: res, Action: a, At: d.From}
			if m.denied(src.User, probeReq) {
				why = append(why, "the delegator is denied "+a+" on "+res)
				continue
			}
			for _, e := range src.Exceptions {
				if (e.Resource == "" || e.Resource == res) && slices.Contains(e.Deny, a) && d.Branches.Has(e.Branch) &&
					(e.Expires == nil || d.From.Before(*e.Expires)) {
					why = append(why, "the delegator is denied "+a+" on "+res+" at "+e.Branch)
				}
			}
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
