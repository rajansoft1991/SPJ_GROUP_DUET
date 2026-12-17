// Package f20matrix is the executable form of the F20 responsibility matrix
// (docs/F20_RESPONSIBILITY_MATRIX.md): one reusable template over the Foundation Guide's twelve
// responsibility areas, the duties a person can hold in an area (Rajan's owner policy of 2026-12-17,
// docs/B04_OWNER_POLICY.md), and the checks a set of synthetic holdings must pass: no self-approval
// of sensitive work, delegation only inside the delegator's own scope and dates, review on exit or
// transfer, escalation when no independent approver is left, and broad access that needs individual
// approval.
//
// It is a design model, not enforcement. Nothing in the running application reads it; enforcement
// belongs to B05 (F24). It holds no names: people are synthetic placeholders.
package f20matrix

import (
	"fmt"
	"sort"
	"time"
)

// Area is one of the twelve responsibility areas of the Foundation Guide worksheet.
type Area string

const (
	GroupAdmin     Area = "group-administration"
	CompanyAdmin   Area = "company-branch-administration"
	HRPayroll      Area = "hr-payroll"
	MasterData     Area = "master-data-stewardship"
	SalesService   Area = "sales-customer-service"
	Procurement    Area = "procurement"
	InventoryStore Area = "inventory-stores"
	Production     Area = "production-operations"
	CounterField   Area = "counter-field-teams"
	Finance        Area = "finance-treasury"
	Compliance     Area = "compliance-reporting-audit"
	ITIdentity     Area = "it-identity-recovery"
)

// Areas lists the twelve areas in the guide's order.
var Areas = []Area{GroupAdmin, CompanyAdmin, HRPayroll, MasterData, SalesService, Procurement,
	InventoryStore, Production, CounterField, Finance, Compliance, ITIdentity}

// Duty is a responsibility a person may hold in an area.
type Duty string

const (
	DepartmentHead Duty = "department-head"
	BusinessOwner  Duty = "business-owner"
	DataSteward    Duty = "data-steward"
	Maker          Duty = "maker"
	Checker        Duty = "checker"
	Approver       Duty = "approver"
	Reviewer       Duty = "reviewer"
)

// Perm is one of the separate permissions the owner policy names.
type Perm string

const (
	View          Perm = "view"
	Create        Perm = "create"
	Edit          Perm = "edit"
	Deactivate    Perm = "delete-or-deactivate"
	Verify        Perm = "verify"
	Approve       Perm = "approve"
	Reverse       Perm = "cancel-or-reverse"
	Print         Perm = "print"
	Export        Perm = "export"
	ViewSensitive Perm = "view-sensitive"
)

// Template is the default permission set of a duty. View sensitive is in no template: it is always
// granted explicitly. A Department Head's oversight is view only: it approves nothing by itself.
var Template = map[Duty][]Perm{
	DepartmentHead: {View},
	BusinessOwner:  {View, Approve},
	DataSteward:    {View, Create, Edit, Deactivate},
	Maker:          {View, Create, Edit, Print},
	Checker:        {View, Verify},
	Approver:       {View, Approve, Reverse},
	Reviewer:       {View, Print, Export},
}

// Sensitive lists, per area, the work that needs an independent approver (owner policy F20 point 5
// and 9). An area not listed keeps routine single-level work; one person may hold several duties.
var Sensitive = map[Area][]string{
	GroupAdmin:     {"privilege escalation", "shared definition retirement"},
	CompanyAdmin:   {"head office designation", "branch closure"},
	HRPayroll:      {"salary change", "payroll approval"},
	MasterData:     {"critical master change", "duplicate merge"},
	Procurement:    {"purchase cost change", "supplier bank details"},
	InventoryStore: {"stock write-off", "cost visibility"},
	Finance:        {"payment", "bank account change", "journal reversal"},
	ITIdentity:     {"role change", "emergency access", "restore"},
}

// Scope is where a duty applies: one branch, a whole company (Branch "") or the whole group
// (Company "*", central management).
type Scope struct {
	Company string
	Branch  string
}

// Covers says whether s includes o.
func (s Scope) Covers(o Scope) bool {
	if s.Company == "*" {
		return true
	}
	return s.Company == o.Company && (s.Branch == "" || s.Branch == o.Branch)
}

func (s Scope) String() string {
	switch {
	case s.Company == "*":
		return "group"
	case s.Branch == "":
		return s.Company
	}
	return s.Company + "/" + s.Branch
}

// Holding is one duty a person holds in an area and scope, with dates (To nil: open). Extra holds
// permissions granted on top of the template, such as View sensitive.
type Holding struct {
	Person string
	Area   Area
	Duty   Duty
	Scope  Scope
	From   time.Time
	To     *time.Time
	Extra  []Perm
	Via    string // "" for a direct holding, or the delegation that gave it
}

func (h Holding) activeOn(at time.Time) bool {
	return !at.Before(h.From) && (h.To == nil || !at.After(*h.To))
}

// Perms is the holding's permissions.
func (h Holding) Perms() []Perm { return append(append([]Perm{}, Template[h.Duty]...), h.Extra...) }

// Delegation hands one duty to a substitute for a scope and dates. It never gives more than the
// delegator holds on each day, and it stops by itself at Expiry or when revoked.
type Delegation struct {
	ID      string
	From    string
	To      string
	Area    Area
	Duty    Duty
	Scope   Scope
	Start   time.Time
	Expiry  time.Time
	Revoked *time.Time
}

// Exit is the end of an employment by leaving or by transfer. From that date the person's holdings
// in the old placement need review; history stays.
type Exit struct {
	Person string
	On     time.Time
	Kind   string // "exit" or "transfer"
}

// Matrix is a set of synthetic holdings, delegations and exits.
type Matrix struct {
	Holdings    []Holding
	Delegations []Delegation
	Exits       []Exit
}

// Finding is something the matrix check reports for a person to decide. Nothing is changed by it.
type Finding struct {
	Kind   string // self-approval, delegation-beyond-scope, exit-review, broad-access, escalate, entry-in-review
	Person string
	Area   Area
	Scope  Scope
	Detail string
}

func (m Matrix) exitOf(person string, at time.Time) (Exit, bool) {
	for _, e := range m.Exits {
		if e.Person == person && !at.Before(e.On) {
			return e, true
		}
	}
	return Exit{}, false
}

// Effective is every holding in force on the date: direct holdings of people still in place, and
// delegations that are started, not expired, not revoked and inside a direct holding of the
// delegator on that date. A person who has left holds nothing, so their delegations stop too.
func (m Matrix) Effective(at time.Time) []Holding {
	var out []Holding
	for _, h := range m.Holdings {
		if _, gone := m.exitOf(h.Person, at); h.activeOn(at) && !gone {
			out = append(out, h)
		}
	}
	direct := append([]Holding{}, out...)
	for _, d := range m.Delegations {
		if at.Before(d.Start) || at.After(d.Expiry) || (d.Revoked != nil && !at.Before(*d.Revoked)) {
			continue
		}
		if _, gone := m.exitOf(d.To, at); gone {
			continue
		}
		for _, h := range direct {
			if h.Person == d.From && h.Area == d.Area && h.Duty == d.Duty && h.Scope.Covers(d.Scope) {
				to := d.Expiry
				out = append(out, Holding{Person: d.To, Area: d.Area, Duty: d.Duty, Scope: d.Scope, From: d.Start, To: &to, Via: d.ID})
				break
			}
		}
	}
	return out
}

// Approvers is the escalation path for sensitive work in an area and scope done by maker: approvers
// at the branch, then the company, then the group (central review), never the maker.
func (m Matrix) Approvers(at time.Time, area Area, s Scope, maker string) []string {
	levels := []Scope{s, {Company: s.Company}, {Company: "*"}}
	seen, out := map[string]bool{}, []string{}
	for i, l := range levels {
		if i > 0 && l == levels[i-1] {
			continue
		}
		for _, h := range m.Effective(at) {
			if h.Area == area && h.Duty == Approver && h.Scope == l && h.Person != maker && !seen[h.Person] {
				seen[h.Person] = true
				out = append(out, h.Person)
			}
		}
	}
	return out
}

func has(ps []Perm, p Perm) bool {
	for _, x := range ps {
		if x == p {
			return true
		}
	}
	return false
}

// Check reports the findings on a date.
func (m Matrix) Check(at time.Time) []Finding {
	var out []Finding
	eff := m.Effective(at)
	// Self-approval: in a sensitive area a person who makes and approves in overlapping scopes needs
	// another approver for their own work; when none is left at any level, it escalates.
	for _, mk := range eff {
		if mk.Duty != Maker || len(Sensitive[mk.Area]) == 0 {
			continue
		}
		for _, ap := range eff {
			if ap.Person == mk.Person && ap.Area == mk.Area && ap.Duty == Approver && (ap.Scope.Covers(mk.Scope) || mk.Scope.Covers(ap.Scope)) {
				out = append(out, Finding{"self-approval", mk.Person, mk.Area, mk.Scope, "makes and approves sensitive work here; their own entries go to another approver"})
			}
		}
		if len(m.Approvers(at, mk.Area, mk.Scope, mk.Person)) == 0 {
			out = append(out, Finding{"escalate", mk.Person, mk.Area, mk.Scope, "no independent approver at branch, company or group level"})
		}
	}
	// Delegations that would go beyond the delegator's own holding never take effect.
	for _, d := range m.Delegations {
		ok := false
		for _, h := range m.Holdings {
			if h.Person == d.From && h.Area == d.Area && h.Duty == d.Duty && h.Scope.Covers(d.Scope) &&
				!d.Start.Before(h.From) && (h.To == nil || !d.Expiry.After(*h.To)) {
				ok = true
			}
		}
		if !ok {
			out = append(out, Finding{"delegation-beyond-scope", d.From, d.Area, d.Scope, fmt.Sprintf("delegation %s to %s gives more than the delegator holds", d.ID, d.To)})
		}
	}
	// Exit or transfer: holdings that are still open after the date go to an access review.
	for _, e := range m.Exits {
		if at.Before(e.On) {
			continue
		}
		for _, h := range m.Holdings {
			if h.Person == e.Person && (h.To == nil || h.To.After(e.On)) {
				out = append(out, Finding{"exit-review", h.Person, h.Area, h.Scope, fmt.Sprintf("%s on %s: end this %s holding; its history stays", e.Kind, e.On.Format("2006-01-02"), h.Duty)})
			}
		}
	}
	for _, h := range eff {
		// Broad access needs individual approval: group-wide approval or export, or sensitive views.
		if (h.Scope.Company == "*" && (has(h.Perms(), Approve) || has(h.Perms(), Export) || has(h.Perms(), Deactivate))) || has(h.Perms(), ViewSensitive) {
			out = append(out, Finding{"broad-access", h.Person, h.Area, h.Scope, "needs individual approval and periodic review"})
		}
		// A reviewer never enters, edits or approves.
		if h.Duty == Reviewer && (has(h.Extra, Create) || has(h.Extra, Edit) || has(h.Extra, Approve)) {
			out = append(out, Finding{"entry-in-review", h.Person, h.Area, h.Scope, "a reviewer's holding may not add entry or approval rights"})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Person < out[j].Person
	})
	return out
}
