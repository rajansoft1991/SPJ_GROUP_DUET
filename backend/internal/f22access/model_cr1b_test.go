package f22access

import (
	"strings"
	"testing"
)

// CR1b (Codex review of 61c3039, F22 model). The negative cases below passed wrongly on 61c3039;
// the scratch reproduction is recorded in the B04 handoff.

// Business work without its type is refused even under All branches and All types: All is a
// permission selection and never supplies a missing transaction type. Untyped setup work stays
// allowed under All types, and a typed call inside the grant passes.
func TestBusinessWorkNeedsItsType(t *testing.T) {
	acts := map[string][]string{"sales.invoice": {"CREATE"}, "finance.payment": {"APPROVE"}, "masters.unit": {"CREATE"}, "admin.branch": {"EDIT"}}
	m := Model{BranchOf: branchOf, Grants: []Grant{
		{ID: "all", User: "P", Company: "A", Branches: Set{All: true}, Types: Set{All: true}, Actions: acts, From: at.AddDate(0, -1, 0)},
		{ID: "t", User: "Q", Company: "A", Branches: Set{IDs: []string{"X"}}, Types: Set{IDs: []string{"T"}}, Actions: acts, From: at.AddDate(0, -1, 0)},
	}}
	r := func(user, branch, typ, res, act string) Request {
		return Request{User: user, Company: "A", Branch: branch, Type: typ, Resource: res, Action: act, At: at}
	}
	pay := r("P", "X", "", "finance.payment", "APPROVE")
	pay.Amount = amount(1)
	for _, c := range []struct {
		why  string
		req  Request
		want bool
	}{
		{"sales.invoice CREATE at X with no type under All/All", r("P", "X", "", "sales.invoice", "CREATE"), false},
		{"sales.invoice CREATE at company level with no type under All/All", r("P", "", "", "sales.invoice", "CREATE"), false},
		{"finance.payment APPROVE with no type under All/All", pay, false},
		{"sales.invoice CREATE with no type under a typed grant", r("Q", "X", "", "sales.invoice", "CREATE"), false},
		{"positive: sales.invoice CREATE at X with explicit type T under All", r("P", "X", "T", "sales.invoice", "CREATE"), true},
		{"positive: sales.invoice CREATE at X with its granted type T", r("Q", "X", "T", "sales.invoice", "CREATE"), true},
		{"typed call outside the granted type", r("Q", "X", "U", "sales.invoice", "CREATE"), false},
		{"untyped setup: masters.unit CREATE under All types", r("P", "", "", "masters.unit", "CREATE"), true},
		{"untyped setup: admin.branch EDIT at X under All types", r("P", "X", "", "admin.branch", "EDIT"), true},
		{"untyped setup needs All types: grant limited to T", r("Q", "X", "", "admin.branch", "EDIT"), false},
	} {
		if got := m.Allows(c.req); got != c.want {
			t.Errorf("%s: got %v, want %v", c.why, got, c.want)
		}
	}
	if NeedsType("sales.invoice") != true || NeedsType("masters.unit") != false || NeedsType("unknown.resource") != true {
		t.Error("NeedsType: business and unknown resources need a type; listed setup does not")
	}
}

// A malformed exception never widens a grant: a blank, unknown or foreign branch allows nothing,
// at evaluation as well as on the review list. A valid exception at one of the grant's branches
// still allows there, and a deny still wins.
func TestMalformedExceptionNeverAllows(t *testing.T) {
	base := Grant{ID: "p", User: "P", Company: "A", Branches: Set{All: true}, Types: Set{All: true},
		Actions: map[string][]string{"sales.invoice": {"CREATE"}}, From: at.AddDate(0, -1, 0)}
	pay := func(branch string) Request {
		return Request{User: "P", Company: "A", Branch: branch, Type: "T", Resource: "finance.payment", Action: "APPROVE", At: at, Amount: amount(1)}
	}
	for _, c := range []struct {
		name, branch, review string
	}{
		{"blank branch", "", "names no branch"},
		{"unknown branch", "Z9", "not a branch of the grant"},
		{"foreign branch", "Y", "not a branch of the grant"},
	} {
		g := base
		g.Exceptions = []Exception{{Branch: c.branch, Resource: "finance.payment", Allow: []string{"APPROVE"}, Reason: c.name}}
		m := Model{BranchOf: branchOf, Grants: []Grant{g}}
		for _, b := range []string{"", "X", "X2"} {
			if m.Allows(pay(b)) {
				t.Errorf("%s exception allowed a payment approval at %q", c.name, b)
			}
		}
		if got := strings.Join(m.Review(at), "; "); !strings.Contains(got, c.review) {
			t.Errorf("%s: review %q, want %q", c.name, got, c.review)
		}
	}
	// A valid local exception allows at its own branch only; a deny at the same branch wins.
	g := base
	g.Exceptions = []Exception{{Branch: "X", Resource: "finance.payment", Allow: []string{"APPROVE"}, Reason: "valid"}}
	m := Model{BranchOf: branchOf, Grants: []Grant{g}}
	if !m.Allows(pay("X")) {
		t.Error("a valid exception at X did not allow there")
	}
	if m.Allows(pay("X2")) || m.Allows(pay("")) {
		t.Error("a valid exception at X reached another branch or the company level")
	}
	if got := m.Review(at); len(got) != 0 {
		t.Errorf("a valid exception is on the review list: %v", got)
	}
	m.Grants[0].Exceptions = append(m.Grants[0].Exceptions, Exception{Branch: "X", Resource: "finance.payment", Deny: []string{"APPROVE"}, Reason: "deny"})
	if m.Allows(pay("X")) {
		t.Error("a deny at the same branch did not win over the allow")
	}
	// A blank-branch deny still applies to company-level calls (fail closed).
	g = base
	g.Exceptions = []Exception{{Branch: "", Resource: "sales.invoice", Deny: []string{"CREATE"}, Reason: "blank deny"}}
	m = Model{BranchOf: branchOf, Grants: []Grant{g}}
	if m.Allows(Request{User: "P", Company: "A", Type: "T", Resource: "sales.invoice", Action: "CREATE", At: at}) {
		t.Error("a blank-branch deny was dropped for a company-level call")
	}
}
