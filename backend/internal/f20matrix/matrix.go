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
	"regexp"
	"sort"
	"strings"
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

// Sensitive lists, per area, the identifiers of the work that needs an independent approver (owner
// policy F20 point 5 and 9; the owner matrix in docs/F20_RESPONSIBILITY_MATRIX.md shows the same
// identifiers). An area not listed has no sensitive work; one person may hold several duties.
var Sensitive = map[Area][]string{
	GroupAdmin:     {"privilege-escalation", "shared-definition-retirement"},
	CompanyAdmin:   {"head-office-designation", "branch-closure"},
	HRPayroll:      {"salary-change", "payroll-approval"},
	MasterData:     {"critical-master-change", "duplicate-merge"},
	Procurement:    {"purchase-cost-change", "supplier-bank-details"},
	InventoryStore: {"stock-write-off", "cost-visibility"},
	Finance:        {"payment", "bank-account-change", "journal-reversal"},
	ITIdentity:     {"role-change", "emergency-access", "restore"},
}

// Routine lists, per area, the identifiers of known routine work (CR2): single level, and the maker
// may approve it. Any other kind is not routine: a kind that is on neither list is refused.
var Routine = map[Area][]string{
	Finance:      {"petty-expense"},
	SalesService: {"quotation"},
}

// kindID is the one accepted form of a kind identifier: lower case letters and digits in words
// joined by single hyphens. It is matched exactly; nothing is trimmed or folded, so "Payment",
// "PAYMENT" or "payment " is not "payment" and is refused rather than read as some other kind.
var kindID = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

func in(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// known says whether id is a sensitive or routine kind of any area.
func known(id string) bool {
	for _, a := range Areas {
		if in(Sensitive[a], id) || in(Routine[a], id) {
			return true
		}
	}
	return false
}

// Classify is the one place a kind of work gets its risk (CR2): "sensitive" or "routine" when the
// kind is exactly one of the area's identifiers, otherwise "refused" with the reason. A missing,
// malformed, unknown or other-area kind is refused, never treated as routine.
func Classify(area Area, kind string) (risk, reason string) {
	switch {
	case kind == "":
		return "refused", "no kind of work given"
	case !kindID.MatchString(kind):
		return "refused", fmt.Sprintf("%q is not a known kind identifier (lower case words joined by hyphens, matched exactly)", kind)
	case in(Sensitive[area], kind):
		return "sensitive", ""
	case in(Routine[area], kind):
		return "routine", ""
	case known(kind):
		return "refused", fmt.Sprintf("%q is not a kind of work in %s", kind, area)
	}
	return "refused", fmt.Sprintf("%q is not a known kind identifier in %s", kind, area)
}

// CheckPolicy lists what is wrong with a policy (CR2): a key that is not exactly a known kind
// identifier, or a level below one. A policy with any problem is not used.
func CheckPolicy(p Policy) []string {
	var out []string
	for k, n := range p.Levels {
		if !kindID.MatchString(k) || !known(k) {
			out = append(out, fmt.Sprintf("policy key %q is not a known kind identifier", k))
		}
		if n < 1 {
			out = append(out, fmt.Sprintf("policy level %d for %q is below one", n, k))
		}
	}
	sort.Strings(out)
	return out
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
	// ID names this one holding of one placement, so a delegation can be bound to it (CR1b). A
	// later holding with the same duty and scope is a different holding with another ID.
	ID     string
	Person string
	// Employment names the employment or placement the holding belongs to, so an exit or transfer
	// ends only that one. "" belongs to every employment of the person.
	Employment string
	Area       Area
	Duty       Duty
	Scope      Scope
	From       time.Time
	To         *time.Time
	Extra      []Perm
	// Limit is the largest amount the holding may approve; nil sets no amount limit in this model.
	Limit *int64
	Via   string // "" for a direct holding, or the delegation that gave it
}

func (h Holding) activeOn(at time.Time) bool {
	return !at.Before(h.From) && (h.To == nil || !at.After(*h.To))
}

// Perms is the holding's permissions.
func (h Holding) Perms() []Perm { return append(append([]Perm{}, Template[h.Duty]...), h.Extra...) }

// MaxDelegationDays is the owner-approved default (F20 recommendation 3): a delegation is in force
// for at most 30 days from its start (day 1 to day 30) unless the business owner renews it.
const MaxDelegationDays = 30

// Delegation hands one duty to a substitute for a scope and dates. It never gives more than the
// delegator holds on each day, and it stops by itself at Expiry (its last day), after 30 days
// without a renewal by the business owner, when revoked (from that instant), or when the
// delegator's own holding or the substitute's employment ends.
type Delegation struct {
	ID string
	// Source is the ID of the delegator's holding the delegation is made from (CR1b). It is in
	// force only while that holding is; a replacement holding, even with the same duty and scope,
	// never brings it back or changes its amount ceiling. No source, or an unknown one, gives
	// nothing.
	Source string
	From   string
	To     string
	// ToEmployment is the substitute's employment the delegation is given to; "" stops it at any
	// exit or transfer of the substitute.
	ToEmployment string
	Area         Area
	Duty         Duty
	Scope        Scope
	Start        time.Time
	Expiry       time.Time
	Revoked      *time.Time
	Renewals     []Renewal
	// Limit can lower the delegator's amount limit; it never raises it.
	Limit *int64
}

// Renewal extends a delegation by at most another 30 days. It counts only when made by a business
// owner of the area whose holding covers the delegation's scope, while the delegation is in force.
type Renewal struct {
	By    string
	On    time.Time
	Until time.Time
}

// Exit is the end of an employment by leaving or by transfer. From that date the person's holdings
// in the old placement need review; history stays.
type Exit struct {
	Person string
	// Employment is the employment or placement that ends; "" ends every employment of the person.
	Employment string
	On         time.Time
	Kind       string // "exit" or "transfer"
}

// Matrix is a set of synthetic holdings, delegations and exits.
type Matrix struct {
	Holdings    []Holding
	Delegations []Delegation
	Exits       []Exit
}

// Finding is something the matrix check reports for a person to decide. Nothing is changed by it.
type Finding struct {
	Kind   string // self-approval, conflict, delegation-beyond-scope, delegation-ambiguous-source, delegation-over-limit, renewal-not-owner, exit-review, broad-access, escalate, entry-in-review
	Person string
	Area   Area
	Scope  Scope
	Detail string
	Via    string // the delegation behind the finding, if any
}

// left says whether an exit of person, on or before at, ends the given employment.
func (m Matrix) left(person, employment string, at time.Time) bool {
	for _, e := range m.Exits {
		if e.Person == person && !at.Before(e.On) && (e.Employment == "" || employment == "" || e.Employment == employment) {
			return true
		}
	}
	return false
}

func (m Matrix) isOwner(person string, d Delegation, at time.Time) bool {
	for _, h := range m.Holdings {
		if h.Person == person && h.Area == d.Area && h.Duty == BusinessOwner && h.Scope.Covers(d.Scope) &&
			h.activeOn(at) && !m.left(h.Person, h.Employment, at) {
			return true
		}
	}
	return false
}

// End is the last day the delegation can be in force under the 30-day default and the business
// owner's renewals (before revocation and the delegator's own dates), the renewals that did not
// count because their maker is not a business owner, and whether Expiry asks for longer.
func (m Matrix) End(d Delegation) (end time.Time, notOwner []Renewal, overLimit bool) {
	end = d.Start.AddDate(0, 0, MaxDelegationDays-1)
	if d.Expiry.Before(end) {
		end = d.Expiry
	}
	rs := append([]Renewal{}, d.Renewals...)
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].On.Before(rs[j].On) })
	for _, r := range rs {
		if !m.isOwner(r.By, d, r.On) {
			notOwner = append(notOwner, r)
			continue
		}
		if r.On.Before(d.Start) || r.On.After(end) {
			continue // made before the start or after it ran out: no effect
		}
		next := r.Until
		if max := end.AddDate(0, 0, MaxDelegationDays); next.After(max) {
			next = max
		}
		if next.After(d.Expiry) {
			next = d.Expiry
		}
		if next.After(end) {
			end = next
		}
	}
	return end, notOwner, d.Expiry.After(end)
}

func minLimit(a, b *int64) *int64 {
	switch {
	case a == nil:
		return b
	case b == nil || *a <= *b:
		return a
	}
	return b
}

// Source outcomes of a delegation (CR2).
const (
	SourceOK        = "ok"
	SourceMissing   = "missing"   // no source named, or no holding has the ID
	SourceAmbiguous = "ambiguous" // more than one holding has the ID
	SourceMismatch  = "mismatch"  // the holding is not the delegator's with the same area, duty and scope
)

// source resolves the delegator's holding a delegation is bound to. It is resolved only when
// exactly one holding has the ID (CR2), so the result never depends on the order of the holdings;
// two or more make the source ambiguous and the delegation gives nothing. The holding must belong
// to the delegator, have the same area and duty and cover the delegation's scope. It also returns
// how many holdings have the ID.
func (m Matrix) source(d Delegation) (Holding, string, int) {
	if d.Source == "" {
		return Holding{}, SourceMissing, 0
	}
	var h Holding
	n := 0
	for _, x := range m.Holdings {
		if x.ID == d.Source {
			h = x
			n++
		}
	}
	switch {
	case n == 0:
		return Holding{}, SourceMissing, 0
	case n > 1:
		return Holding{}, SourceAmbiguous, n
	case h.Person != d.From || h.Area != d.Area || h.Duty != d.Duty || !h.Scope.Covers(d.Scope):
		return h, SourceMismatch, 1
	}
	return h, SourceOK, 1
}

// Effective is every holding in force on the date: direct holdings of people still in place, and
// delegations that are started, not expired, not revoked and whose own source holding is in force
// on that date. A person who has left holds nothing, so their delegations stop too.
func (m Matrix) Effective(at time.Time) []Holding {
	var out []Holding
	for _, h := range m.Holdings {
		if h.activeOn(at) && !m.left(h.Person, h.Employment, at) {
			out = append(out, h)
		}
	}
	for _, d := range m.Delegations {
		end, _, _ := m.End(d)
		if at.Before(d.Start) || at.After(end) || (d.Revoked != nil && !at.Before(*d.Revoked)) {
			continue
		}
		if m.left(d.To, d.ToEmployment, at) {
			continue
		}
		src, st, _ := m.source(d)
		if st != SourceOK || !src.activeOn(at) || m.left(src.Person, src.Employment, at) {
			continue
		}
		out = append(out, Holding{Person: d.To, Employment: d.ToEmployment, Area: d.Area, Duty: d.Duty, Scope: d.Scope, From: d.Start, To: &end, Limit: minLimit(src.Limit, d.Limit), Via: d.ID})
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

// Policy is a synthetic company approval policy (F20: approval authority is configurable by
// transaction type, amount and risk; routine work stays single level and a company turns on
// multi-level approval only where it chooses). Levels gives, per transaction kind, how many
// independent approvals the company chose; a kind not listed needs one.
type Policy struct {
	Levels map[string]int
}

// RiskOf is the risk Classify gives: "sensitive", "routine" or "refused".
func RiskOf(area Area, kind string) string {
	r, _ := Classify(area, kind)
	return r
}

// Decision is a synthetic approval decision: the work's area, kind, scope, amount and risk, the
// approvers chosen on the escalation path with the first one's level and limit, who was passed
// over and why, and whether it has to escalate beyond the group. It decides nothing in the running
// application.
type Decision struct {
	Area      Area
	Kind      string
	Scope     Scope
	Amount    int64
	Risk      string // "sensitive", "routine" or "refused", from the kind (Classify)
	Reason    string // why the decision was refused (CR2)
	Needed    int    // approvals the policy asks for
	Approver  string
	Approvers []string
	Level     Scope
	Limit     *int64
	Skipped   []string
	Escalate  bool
}

// Decide walks the escalation path (branch, company, group) and picks approvers whose limit covers
// the amount, as many as the company policy asks for the kind, each a different person. Sensitive
// work is never approved by its maker; routine work may be, because one person may make and
// approve routine work (owner policy F20 point 5). A kind Classify refuses, or a policy with any
// problem (CheckPolicy), gives no approver and escalates with the reason (CR2).
func (m Matrix) Decide(at time.Time, area Area, kind string, s Scope, maker string, amount int64, p Policy) Decision {
	d := Decision{Area: area, Kind: kind, Scope: s, Amount: amount, Needed: 1}
	d.Risk, d.Reason = Classify(area, kind)
	if probs := CheckPolicy(p); d.Risk != "refused" && len(probs) > 0 {
		d.Risk, d.Reason = "refused", strings.Join(probs, "; ")
	}
	if d.Risk == "refused" {
		d.Needed, d.Escalate = 0, true
		return d
	}
	if n, ok := p.Levels[kind]; ok {
		d.Needed = n
	}
	levels := []Scope{s, {Company: s.Company}, {Company: "*"}}
	eff := m.Effective(at)
	chosen := map[string]bool{}
	for i, l := range levels {
		if i > 0 && l == levels[i-1] {
			continue
		}
		for _, h := range eff {
			if h.Area != area || h.Duty != Approver || h.Scope != l || chosen[h.Person] {
				continue
			}
			if h.Person == maker && d.Risk == "sensitive" {
				d.Skipped = append(d.Skipped, fmt.Sprintf("%s: maker of sensitive work", h.Person))
				continue
			}
			if h.Limit != nil && *h.Limit < amount {
				d.Skipped = append(d.Skipped, fmt.Sprintf("%s: limit %d below %d", h.Person, *h.Limit, amount))
				continue
			}
			if len(d.Approvers) == 0 {
				d.Approver, d.Level, d.Limit = h.Person, l, h.Limit
			}
			chosen[h.Person] = true
			d.Approvers = append(d.Approvers, h.Person)
			if len(d.Approvers) == d.Needed {
				return d
			}
			break // one approval per level
		}
	}
	d.Escalate = true
	return d
}

// Function is what a set of rights lets a person do with sensitive work, whichever duty or extra
// permission supplied it (CR1b): make (create or edit), check (verify), approve, or review (the
// reviewer duty, an independent look at the work).
type Function string

const (
	Make     Function = "make"
	Check    Function = "check"
	Approves Function = "approve"
	Review   Function = "review"
)

// Functions is what a holding lets its holder do, from its effective permissions.
func (h Holding) Functions() []Function {
	ps := h.Perms()
	var out []Function
	if has(ps, Create) || has(ps, Edit) {
		out = append(out, Make)
	}
	if has(ps, Verify) {
		out = append(out, Check)
	}
	if has(ps, Approve) {
		out = append(out, Approves)
	}
	if h.Duty == Reviewer {
		out = append(out, Review)
	}
	return out
}

// Conflicts are pairs of functions one person may not have in overlapping scopes of a sensitive
// area, from any holdings in force, delegated ones included; making and approving is reported as
// self-approval.
var Conflicts = [][2]Function{{Review, Approves}, {Check, Approves}, {Make, Check}, {Make, Review}}

func hasF(fs []Function, f Function) bool {
	for _, x := range fs {
		if x == f {
			return true
		}
	}
	return false
}

func narrower(a, b Scope) Scope {
	if a.Covers(b) {
		return b
	}
	return a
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
	// Self-approval: in a sensitive area a person who can make and approve in overlapping scopes,
	// from any holdings, needs another approver for their own work; when none is left at any
	// level, it escalates.
	overlap := func(a, b Holding) bool {
		return a.Person == b.Person && a.Area == b.Area && (a.Scope.Covers(b.Scope) || b.Scope.Covers(a.Scope))
	}
	via := func(a, b Holding) string {
		if a.Via != "" {
			return a.Via
		}
		return b.Via
	}
	seen := map[string]bool{}
	for _, mk := range eff {
		if !hasF(mk.Functions(), Make) || len(Sensitive[mk.Area]) == 0 {
			continue
		}
		for _, ap := range eff {
			if !overlap(mk, ap) || !hasF(ap.Functions(), Approves) {
				continue
			}
			sc := narrower(mk.Scope, ap.Scope)
			key := "self|" + mk.Person + "|" + string(mk.Area) + "|" + sc.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Finding{"self-approval", mk.Person, mk.Area, sc, "makes and approves sensitive work here; their own entries go to another approver", via(mk, ap)})
		}
		key := "esc|" + mk.Person + "|" + string(mk.Area) + "|" + mk.Scope.String()
		if !seen[key] && len(m.Approvers(at, mk.Area, mk.Scope, mk.Person)) == 0 {
			seen[key] = true
			out = append(out, Finding{"escalate", mk.Person, mk.Area, mk.Scope, "no independent approver at branch, company or group level", ""})
		}
	}
	// Other conflicting functions, from every holding in force, delegated ones included, whichever
	// duty or extra permission supplied them.
	for _, a := range eff {
		if len(Sensitive[a.Area]) == 0 {
			continue
		}
		for _, b := range eff {
			if !overlap(a, b) {
				continue
			}
			for _, c := range Conflicts {
				if !hasF(a.Functions(), c[0]) || !hasF(b.Functions(), c[1]) {
					continue
				}
				sc := narrower(a.Scope, b.Scope)
				key := a.Person + "|" + string(a.Area) + "|" + sc.String() + "|" + string(c[0]) + "|" + string(c[1])
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, Finding{"conflict", a.Person, a.Area, sc, fmt.Sprintf("can %s and %s here; one of them goes to another person", c[0], c[1]), via(a, b)})
			}
		}
	}
	// The 30-day default and renewals by the business owner only.
	for _, d := range m.Delegations {
		end, notOwner, over := m.End(d)
		if over {
			out = append(out, Finding{"delegation-over-limit", d.From, d.Area, d.Scope, fmt.Sprintf("delegation %s to %s asks for %s; in force only to %s unless the business owner renews it", d.ID, d.To, d.Expiry.Format("2006-01-02"), end.Format("2006-01-02")), d.ID})
		}
		for _, r := range notOwner {
			out = append(out, Finding{"renewal-not-owner", r.By, d.Area, d.Scope, fmt.Sprintf("renewal of delegation %s on %s has no effect: only the business owner renews", d.ID, r.On.Format("2006-01-02")), d.ID})
		}
	}
	// Delegations that would go beyond the delegator's own holding never take effect.
	for _, d := range m.Delegations {
		h, st, n := m.source(d)
		switch {
		case st == SourceMissing:
			out = append(out, Finding{"delegation-beyond-scope", d.From, d.Area, d.Scope, fmt.Sprintf("delegation %s to %s is not bound to one holding of the delegator; it gives nothing", d.ID, d.To), d.ID})
		case st == SourceAmbiguous:
			out = append(out, Finding{"delegation-ambiguous-source", d.From, d.Area, d.Scope, fmt.Sprintf("delegation %s to %s names source %s, which matches %d holdings; it gives nothing until the source is one holding", d.ID, d.To, d.Source, n), d.ID})
		case st == SourceMismatch || d.Start.Before(h.From) || (h.To != nil && d.Expiry.After(*h.To)):
			out = append(out, Finding{"delegation-beyond-scope", d.From, d.Area, d.Scope, fmt.Sprintf("delegation %s to %s gives more than the delegator holds", d.ID, d.To), d.ID})
		}
	}
	// Exit or transfer: holdings that are still open after the date go to an access review.
	for _, e := range m.Exits {
		if at.Before(e.On) {
			continue
		}
		for _, h := range m.Holdings {
			if h.Person == e.Person && (e.Employment == "" || h.Employment == "" || h.Employment == e.Employment) && !h.From.After(e.On) && (h.To == nil || !h.To.Before(e.On)) {
				out = append(out, Finding{"exit-review", h.Person, h.Area, h.Scope, fmt.Sprintf("%s on %s: end this %s holding; its history stays", e.Kind, e.On.Format("2006-01-02"), h.Duty), ""})
			}
		}
	}
	for _, h := range eff {
		// Broad access needs individual approval: group-wide approval or export, or sensitive views.
		if (h.Scope.Company == "*" && (has(h.Perms(), Approve) || has(h.Perms(), Export) || has(h.Perms(), Deactivate))) || has(h.Perms(), ViewSensitive) {
			out = append(out, Finding{"broad-access", h.Person, h.Area, h.Scope, "needs individual approval and periodic review", h.Via})
		}
		// A reviewer never enters, edits or approves.
		if h.Duty == Reviewer && (has(h.Extra, Create) || has(h.Extra, Edit) || has(h.Extra, Approve)) {
			out = append(out, Finding{"entry-in-review", h.Person, h.Area, h.Scope, "a reviewer's holding may not add entry or approval rights", h.Via})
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
