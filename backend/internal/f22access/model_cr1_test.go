package f22access

import (
	"strings"
	"testing"
)

// CR1-5 (Codex Final Correction Round 1, F22 model). Each test below failed on d94c5ff.

func amount(n int64) *int64 { return &n }

// An exception is bound to one resource at one branch of its grant. Denies win over allows whatever
// their order, and an exception that names no resource widens nothing.
func TestExceptionsAreBoundToResourceAndBranch(t *testing.T) {
	acts := map[string][]string{"inventory.item": {"VIEW"}, "finance.payment": {"VIEW"}}
	m := Model{BranchOf: branchOf, Grants: []Grant{
		{ID: "g", User: "u", Company: "A", Branches: Set{All: true}, Types: Set{All: true}, Actions: acts, From: at.AddDate(0, -1, 0),
			Exceptions: []Exception{
				{Branch: "X2", Resource: "inventory.item", Allow: []string{"CREATE"}, Reason: "covers the branch head"},
				{Branch: "X2", Allow: []string{"APPROVE"}, Reason: "no resource named"},
				{Branch: "X", Resource: "inventory.item", Allow: []string{"CREATE"}, Reason: "allow first"},
				{Branch: "X", Resource: "inventory.item", Deny: []string{"CREATE"}, Reason: "deny second"},
				{Branch: "Y", Resource: "inventory.item", Allow: []string{"CREATE"}, Reason: "a branch of another company"},
			}},
	}}
	pay := Request{User: "u", Company: "A", Branch: "X2", Type: "T", Resource: "finance.payment", Action: "CREATE", At: at}
	if m.Allows(pay) {
		t.Error("an inventory exception allowed a payment action at the same branch")
	}
	pay.Action = "APPROVE"
	if m.Allows(pay) {
		t.Error("an exception that names no resource allowed an action")
	}
	if !m.Allows(req("u", "A", "X2", "T", "CREATE")) {
		t.Error("the bound exception did not apply to its own resource")
	}
	if m.Allows(req("u", "A", "X", "T", "CREATE")) {
		t.Error("an allow listed before a deny won: deny must win")
	}
	if got := strings.Join(m.Review(at), "; "); !strings.Contains(got, "names no resource") || !strings.Contains(got, "not a branch of the grant") {
		t.Errorf("review list %q, want the unbound exception and the other company's branch", got)
	}
}

// A delegation is held to the source's effective limits at creation and at every use: denies,
// exceptions, expiry, revocation and the approval limit.
func TestDelegationKeepsTheSourceLimits(t *testing.T) {
	src := Grant{ID: "src", User: "head", Company: "A", Branches: Set{All: true}, Types: Set{All: true},
		Actions: map[string][]string{"inventory.item": {"VIEW", "APPROVE"}}, From: at.AddDate(0, -1, 0), ApprovalLimit: amount(50_000),
		Exceptions: []Exception{{Branch: "X", Resource: "inventory.item", Deny: []string{"VIEW"}, Reason: "audit hold"}}}
	sub := Grant{ID: "sub", User: "deputy", Company: "A", Branches: Set{All: true}, Types: Set{All: true},
		Actions: map[string][]string{"inventory.item": {"VIEW", "APPROVE"}}, From: at, To: day(10), DelegatedFrom: "src", ApprovalLimit: amount(900_000),
		Exceptions: []Exception{{Branch: "X2", Resource: "inventory.item", Allow: []string{"CREATE"}, Reason: "own widening"}}}
	m := Model{BranchOf: branchOf, Grants: []Grant{src, sub}}

	if m.Allows(req("deputy", "A", "X", "T", "VIEW")) {
		t.Error("the source is denied VIEW at X, yet the substitute views there")
	}
	if !m.Allows(req("deputy", "A", "X2", "T", "VIEW")) {
		t.Error("the substitute cannot view where the source can")
	}
	if m.Allows(req("deputy", "A", "X2", "T", "CREATE")) {
		t.Error("the substitute widened the delegation with its own exception")
	}
	r := req("deputy", "A", "X2", "T", "APPROVE")
	r.Amount = amount(60_000)
	if m.Allows(r) {
		t.Error("the substitute approved above the source's limit of 50000")
	}
	r.Amount = amount(40_000)
	if !m.Allows(r) {
		t.Error("the substitute cannot approve within the source's limit")
	}
	r.Amount = nil
	if m.Allows(r) {
		t.Error("an approval without an amount passed a grant with a limit")
	}
	// A restriction added to the source after the delegation applies at once.
	m.Denies = append(m.Denies, Deny{User: "head", Company: "A", Resource: "inventory.item", Action: "VIEW"})
	if m.Allows(req("deputy", "A", "X2", "T", "VIEW")) {
		t.Error("a deny added to the source later did not reach the substitute")
	}
	// At creation, a delegation of an action the source is denied is refused.
	if why := strings.Join(m.Delegate(Grant{ID: "d2", User: "deputy2", Company: "A", Branches: Set{IDs: []string{"X2"}}, Types: Set{All: true},
		Actions: map[string][]string{"inventory.item": {"VIEW"}}, From: at, To: day(5), DelegatedFrom: "src"}, at, false), "; "); !strings.Contains(why, "denied") {
		t.Errorf("delegating a denied action: %q", why)
	}
	// Same boundaries as F20: a delegation from day 0 to day 30 (exclusive end) is in force on day 29
	// and gone on day 30; revocation ends it at its instant.
	m.Denies = nil
	m.Grants[1].To = day(30)
	v := req("deputy", "A", "X2", "T", "VIEW")
	v.At = *day(29)
	if !m.Allows(v) {
		t.Error("last day of the delegation")
	}
	v.At = *day(30)
	if m.Allows(v) {
		t.Error("first day after the delegation")
	}
	m.Grants[1].Revoked = day(5)
	v.At = *day(4)
	if !m.Allows(v) {
		t.Error("before revocation")
	}
	v.At = *day(5)
	if m.Allows(v) {
		t.Error("at revocation")
	}
}

// A call that lacks its business-type context is refused unless the grant explicitly covers All
// types; the grant is reported for review instead of being widened.
func TestMissingTypeContextFailsClosed(t *testing.T) {
	m := Model{BranchOf: branchOf, Grants: []Grant{
		{ID: "t", User: "u", Company: "A", Branches: Set{All: true}, Types: Set{IDs: []string{"T"}}, Actions: view, From: at.AddDate(0, -1, 0)},
		{ID: "all", User: "w", Company: "A", Branches: Set{All: true}, Types: Set{All: true}, Actions: view, From: at.AddDate(0, -1, 0)},
	}}
	if m.Allows(req("u", "A", "X", "", "VIEW")) {
		t.Error("a call without type context passed a grant limited to type T")
	}
	if !m.Allows(req("u", "A", "X", "T", "VIEW")) {
		t.Error("the typed call was refused")
	}
	if !m.Allows(req("w", "A", "X", "", "VIEW")) {
		t.Error("an explicit All-types grant refused a call without type context")
	}
}
