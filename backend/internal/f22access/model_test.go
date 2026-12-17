package f22access

import (
	"strings"
	"testing"
	"time"
)

// The synthetic organisation: companies A and B in one group, both with type T (and A also U);
// A has branches X and X2, B has branch Y.
var (
	at       = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	branchOf = map[string]string{"X": "A", "X2": "A", "Y": "B"}
	view     = map[string][]string{"inventory.item": {"VIEW", "CREATE"}}
)

func day(d int) *time.Time { t := at.AddDate(0, 0, d); return &t }

func req(user, company, branch, typ, action string) Request {
	return Request{User: user, Company: company, Branch: branch, Type: typ, Resource: "inventory.item", Action: action, At: at}
}

func TestNoCrossProduct(t *testing.T) {
	m := Model{BranchOf: branchOf, Grants: []Grant{
		{ID: "g1", User: "u", Company: "A", Branches: Set{IDs: []string{"X"}}, Types: Set{IDs: []string{"T"}}, Actions: view, From: at.AddDate(0, -1, 0)},
	}}
	cases := []struct {
		r    Request
		want bool
		why  string
	}{
		{req("u", "A", "X", "T", "VIEW"), true, "inside the grant"},
		{req("u", "B", "Y", "T", "VIEW"), false, "same type in company B, branch Y"},
		{req("u", "A", "X2", "T", "VIEW"), false, "another branch of A"},
		{req("u", "A", "X", "U", "VIEW"), false, "another type at X"},
		{req("u", "B", "X", "T", "VIEW"), false, "branch X is not B's"},
		{req("u", "A", "", "", "VIEW"), false, "company level needs all branches"},
		{req("other", "A", "X", "T", "VIEW"), false, "another user"},
	}
	for _, c := range cases {
		if got := m.Allows(c.r); got != c.want {
			t.Errorf("%s: got %v, want %v", c.why, got, c.want)
		}
	}
}

func TestEmptyMeansNoneAndAllIsExplicit(t *testing.T) {
	m := Model{BranchOf: branchOf, Grants: []Grant{
		{ID: "empty", User: "u", Company: "A", Branches: Set{}, Types: Set{All: true}, Actions: view, From: at.AddDate(0, -1, 0)},
		{ID: "notypes", User: "v", Company: "A", Branches: Set{All: true}, Types: Set{}, Actions: view, From: at.AddDate(0, -1, 0)},
		{ID: "all", User: "w", Company: "A", Branches: Set{All: true}, Types: Set{All: true}, Actions: view, From: at.AddDate(0, -1, 0)},
	}}
	if m.Allows(req("u", "A", "X", "T", "VIEW")) {
		t.Error("an empty branch list granted access")
	}
	if m.Allows(req("v", "A", "X", "T", "VIEW")) {
		t.Error("an empty type list granted a typed call")
	}
	if !m.Allows(req("w", "A", "X2", "U", "VIEW")) || !m.Allows(req("w", "A", "", "", "VIEW")) {
		t.Error("an explicit All grant was refused inside its company")
	}
	if m.Allows(req("w", "B", "Y", "T", "VIEW")) {
		t.Error("All branches of A reached company B")
	}
}

func TestBranchExceptionStaysLocal(t *testing.T) {
	m := Model{BranchOf: branchOf, Grants: []Grant{
		{ID: "g", User: "u", Company: "A", Branches: Set{All: true}, Types: Set{All: true}, Actions: map[string][]string{"inventory.item": {"VIEW"}}, From: at.AddDate(0, -1, 0),
			Exceptions: []Exception{
				{Branch: "X", Resource: "inventory.item", Deny: []string{"VIEW"}, Reason: "audit hold"},
				{Branch: "X2", Resource: "inventory.item", Allow: []string{"CREATE"}, Reason: "covers the branch head", Expires: day(5)},
			}},
		{ID: "b", User: "u", Company: "B", Branches: Set{All: true}, Types: Set{All: true}, Actions: map[string][]string{"inventory.item": {"VIEW"}}, From: at.AddDate(0, -1, 0)},
	}}
	if m.Allows(req("u", "A", "X", "T", "VIEW")) {
		t.Error("the deny at X did not apply")
	}
	if !m.Allows(req("u", "A", "X2", "T", "VIEW")) || !m.Allows(req("u", "B", "Y", "T", "VIEW")) {
		t.Error("the deny at X reached another branch or company")
	}
	if !m.Allows(req("u", "A", "X2", "T", "CREATE")) {
		t.Error("the extra right at X2 did not apply")
	}
	if m.Allows(req("u", "A", "X", "T", "CREATE")) || m.Allows(req("u", "B", "Y", "T", "CREATE")) {
		t.Error("the extra right at X2 reached another branch or company")
	}
	later := req("u", "A", "X2", "T", "CREATE")
	later.At = *day(6)
	if m.Allows(later) {
		t.Error("the extra right outlived its expiry")
	}
}

func TestDenyAndExpiry(t *testing.T) {
	m := Model{BranchOf: branchOf,
		Grants: []Grant{
			{ID: "g", User: "u", Company: "A", Branches: Set{All: true}, Types: Set{All: true}, Actions: view, From: at.AddDate(0, -1, 0), To: day(3)},
			{ID: "future", User: "v", Company: "A", Branches: Set{All: true}, Types: Set{All: true}, Actions: view, From: *day(2)},
		},
		Denies: []Deny{{User: "u", Company: "A", Resource: "inventory.item", Action: "CREATE", Expires: day(1)}},
	}
	if m.Allows(req("u", "A", "X", "T", "CREATE")) {
		t.Error("the user deny did not win over the grant")
	}
	if !m.Allows(req("u", "A", "X", "T", "VIEW")) {
		t.Error("the deny removed another action")
	}
	r := req("u", "A", "X", "T", "CREATE")
	r.At = *day(2)
	if !m.Allows(r) {
		t.Error("the expired deny still applied")
	}
	r.At = *day(3)
	if m.Allows(r) {
		t.Error("the grant outlived its end date")
	}
	if m.Allows(req("v", "A", "X", "T", "VIEW")) {
		t.Error("a grant applied before it starts")
	}
}

func TestDelegationLimits(t *testing.T) {
	owner := Grant{ID: "own", User: "head", Company: "A", Branches: Set{IDs: []string{"X"}}, Types: Set{IDs: []string{"T"}}, Actions: view, From: at.AddDate(0, -1, 0), To: day(20)}
	m := Model{BranchOf: branchOf, Grants: []Grant{owner}}
	ok := Grant{ID: "d", User: "deputy", Company: "A", Branches: Set{IDs: []string{"X"}}, Types: Set{IDs: []string{"T"}},
		Actions: map[string][]string{"inventory.item": {"VIEW"}}, From: at, To: day(10), DelegatedFrom: "own"}
	if why := m.Delegate(ok, at, false); len(why) > 0 {
		t.Fatalf("a delegation inside the grant was refused: %v", why)
	}
	bad := map[string]func(g *Grant){
		"wider than":        func(g *Grant) { g.Branches = Set{IDs: []string{"X", "X2"}} },
		"wider than the":    func(g *Grant) { g.Actions = map[string][]string{"inventory.item": {"VIEW", "APPROVE"}} },
		"ends after":        func(g *Grant) { g.To = day(25) },
		"needs an end date": func(g *Grant) { g.To = nil },
		"themselves":        func(g *Grant) { g.User = "head" },
	}
	for want, change := range bad {
		g := ok
		change(&g)
		why := m.Delegate(g, at, false)
		if !strings.Contains(strings.Join(why, "; "), want) {
			t.Errorf("%q: got %v", want, why)
		}
	}
	long := Grant{ID: "long", User: "deputy", Company: "A", Branches: Set{IDs: []string{"X"}}, Types: Set{IDs: []string{"T"}}, Actions: view, From: at, To: day(40), DelegatedFrom: "own2"}
	m.Grants = append(m.Grants, Grant{ID: "own2", User: "head", Company: "A", Branches: Set{IDs: []string{"X"}}, Types: Set{IDs: []string{"T"}}, Actions: view, From: at.AddDate(0, -1, 0)})
	if why := m.Delegate(long, at, false); !strings.Contains(strings.Join(why, ";"), "30 days") {
		t.Errorf("a 40-day delegation without renewal: %v", why)
	}
	if why := m.Delegate(long, at, true); len(why) > 0 {
		t.Errorf("a renewed delegation was refused: %v", why)
	}
	// In use, a delegation answers only inside the delegator's live grant.
	m.Grants = append(m.Grants, ok)
	if !m.Allows(req("deputy", "A", "X", "T", "VIEW")) || m.Allows(req("deputy", "A", "X", "T", "CREATE")) {
		t.Error("the delegation did not answer exactly its own actions")
	}
	r := req("deputy", "A", "X", "T", "VIEW")
	m.Grants[0].To = day(1) // the delegator's grant ends early
	r.At = *day(2)
	if m.Allows(r) {
		t.Error("the delegation outlived the delegator's grant")
	}
	if m.Allows(req("deputy", "B", "Y", "T", "VIEW")) {
		t.Error("the delegation reached company B")
	}
}
