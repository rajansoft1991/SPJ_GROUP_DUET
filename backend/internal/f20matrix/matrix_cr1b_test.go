package f20matrix

import (
	"reflect"
	"testing"
)

// CR1b (Codex review of 61c3039, F20). Each test below failed on 61c3039; the output of the
// scratch reproduction is recorded in the B04 handoff.

// A delegation stays with the holding it was made from. Finance Approver P at company ALP1
// delegates to Q on day 1; P's placement ends on day 4 (transfer on day 5); P starts a new placement
// with the same duty and scope on day 8. The old delegation does not come back on day 8 and does
// not take the new holding's ceiling; P approves with the new holding and Q needs a new delegation.
func TestDelegationStaysWithItsSourceHolding(t *testing.T) {
	m := Matrix{
		Holdings: []Holding{
			{ID: "H-OLD", Person: "P", Employment: "E1", Area: Finance, Duty: Approver, Scope: alpha, From: day(1), To: ptr(day(4)), Limit: ptrAmt(50_000)},
			{ID: "H-NEW", Person: "P", Employment: "E2", Area: Finance, Duty: Approver, Scope: alpha, From: day(8), Limit: ptrAmt(500_000)},
		},
		Delegations: []Delegation{{ID: "D", Source: "H-OLD", From: "P", To: "Q", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(20)}},
		Exits:       []Exit{{Person: "P", Employment: "E1", On: day(5), Kind: "transfer"}},
	}
	q := func(at int) (string, *int64) {
		for _, h := range m.Effective(day(at)) {
			if h.Person == "Q" {
				return h.Via, h.Limit
			}
		}
		return "", nil
	}
	// History: in force with the old holding's ceiling while that holding is.
	for _, at := range []int{1, 4} {
		if via, lim := q(at); via != "D" || lim == nil || *lim != 50_000 {
			t.Fatalf("day %d: Q via %q limit %v, want D with 50000", at, via, lim)
		}
	}
	// The gap and the replacement day: D never comes back.
	for _, at := range []int{5, 7, 8, 12, 20} {
		if via, _ := q(at); via != "" {
			t.Fatalf("day %d: Q still holds via %s after the source holding ended", at, via)
		}
	}
	if got := m.Approvers(day(6), Finance, alphaDLT, "PX"); len(got) != 0 {
		t.Fatalf("day 6 (gap): approvers %v", got)
	}
	if got := m.Approvers(day(8), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P"}) {
		t.Fatalf("day 8: approvers %v, want P with the new holding", got)
	}
	if d := m.Decide(day(8), Finance, "payment", alphaDLT, "PX", 100_000, Policy{}); d.Approver != "P" || d.Limit == nil || *d.Limit != 500_000 {
		t.Fatalf("day 8 decision %+v, want P within the new 500000 ceiling", d)
	}
	// Q needs a fresh delegation from the new holding; it carries the new ceiling.
	m.Delegations = append(m.Delegations, Delegation{ID: "D2", Source: "H-NEW", From: "P", To: "Q", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(9), Expiry: day(20)})
	if via, lim := q(9); via != "D2" || lim == nil || *lim != 500_000 {
		t.Fatalf("fresh delegation: Q via %q limit %v", via, lim)
	}
	if via, _ := q(8); via != "" {
		t.Fatalf("day 8, before the fresh delegation: Q via %s", via)
	}

	// A delegation bound to nothing, or to a holding that is not the delegator's, gives nothing
	// and is reported.
	m = Matrix{
		Holdings: []Holding{{ID: "H-P", Person: "P", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)},
			{ID: "H-R", Person: "R", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)}},
		Delegations: []Delegation{
			{ID: "D-NONE", From: "P", To: "Q", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(10)},
			{ID: "D-UNKNOWN", Source: "H-X", From: "P", To: "Q", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(10)},
			{ID: "D-OTHER", Source: "H-R", From: "P", To: "Q", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(10)},
		},
	}
	if via, _ := q(2); via != "" {
		t.Fatalf("an unbound delegation took effect via %s", via)
	}
	if n := len(kinds(m.Check(day(2)))["delegation-beyond-scope"]); n != 3 {
		t.Fatalf("unbound delegations reported %d times, want 3", n)
	}
}

// Conflicts come from what a person can do, whichever duty or extra permission supplied it.
func TestConflictsFromEffectiveRights(t *testing.T) {
	m := Matrix{
		Holdings: []Holding{
			// Reviewer and Business Owner (which approves) in overlapping Finance scope.
			{Person: "R1", Area: Finance, Duty: Reviewer, Scope: alpha, From: day(1)},
			{Person: "R1", Area: Finance, Duty: BusinessOwner, Scope: alphaDLT, From: day(1)},
			// A checker given Approve as an extra permission.
			{Person: "R2", Area: Finance, Duty: Checker, Scope: alpha, From: day(1), Extra: []Perm{Approve}},
			// A data steward (create and edit) who is also business owner: makes and approves.
			{Person: "R3", Area: Procurement, Duty: DataSteward, Scope: alphaDLT, From: day(1)},
			{Person: "R3", Area: Procurement, Duty: BusinessOwner, Scope: alpha, From: day(1)},
			{Person: "R9", Area: Procurement, Duty: Approver, Scope: group, From: day(1)},
			// A reviewer given business-owner approval by delegation.
			{Person: "R4", Area: Finance, Duty: Reviewer, Scope: alphaDLT, From: day(1)},
			{ID: "H-R5", Person: "R5", Area: Finance, Duty: BusinessOwner, Scope: alpha, From: day(1)},
			// Separate scopes stay valid: reviewer in BET1, business owner in ALP1.
			{Person: "R6", Area: Finance, Duty: Reviewer, Scope: beta, From: day(1)},
			{Person: "R6", Area: Finance, Duty: BusinessOwner, Scope: alpha, From: day(1)},
			// Not a sensitive area: no conflict.
			{Person: "R7", Area: SalesService, Duty: Reviewer, Scope: alpha, From: day(1)},
			{Person: "R7", Area: SalesService, Duty: BusinessOwner, Scope: alpha, From: day(1)},
		},
		Delegations: []Delegation{{ID: "D-R", Source: "H-R5", From: "R5", To: "R4", Area: Finance, Duty: BusinessOwner, Scope: alphaDLT, Start: day(1), Expiry: day(10)}},
	}
	k := kinds(m.Check(day(5)))
	want := []string{"R1@finance-treasury@ALP1/DLT1", "R2@finance-treasury@ALP1", "R4@finance-treasury@ALP1/DLT1"}
	if !reflect.DeepEqual(k["conflict"], want) {
		t.Fatalf("conflicts %v, want %v", k["conflict"], want)
	}
	if !reflect.DeepEqual(k["self-approval"], []string{"R3@procurement@ALP1/DLT1"}) {
		t.Fatalf("self-approval %v", k["self-approval"])
	}
	for _, f := range m.Check(day(5)) {
		if f.Kind == "conflict" && f.Person == "R4" && f.Via != "D-R" {
			t.Fatalf("delegated conflict does not name its delegation: %+v", f)
		}
	}
	if k := kinds(m.Check(day(11)))["conflict"]; !reflect.DeepEqual(k, []string{"R1@finance-treasury@ALP1/DLT1", "R2@finance-treasury@ALP1"}) {
		t.Fatalf("after the delegation ended: %v", k)
	}
}

// The same scope, maker and amount give different decisions for different kinds of work: the
// kind sets the risk, the risk decides whether the maker may approve, and the company's synthetic
// policy decides how many approvals the kind needs.
func TestDecisionFollowsKindAndRisk(t *testing.T) {
	m := Matrix{Holdings: []Holding{
		{Person: "M1", Area: Finance, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{Person: "M1", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1), Limit: ptrAmt(100_000)},
		{Person: "B1", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1), Limit: ptrAmt(100_000)},
		{Person: "C1", Area: Finance, Duty: Approver, Scope: alpha, From: day(1), Limit: ptrAmt(500_000)},
	}}
	const amount = 40_000
	routine := m.Decide(day(5), Finance, "petty-expense", alphaDLT, "M1", amount, Policy{})
	if routine.Risk != "routine" || routine.Approver != "M1" || routine.Needed != 1 || routine.Escalate {
		t.Fatalf("routine petty expense: %+v, want the maker M1 alone", routine)
	}
	sensitive := m.Decide(day(5), Finance, "payment", alphaDLT, "M1", amount, Policy{})
	if sensitive.Risk != "sensitive" || sensitive.Approver != "B1" || !reflect.DeepEqual(sensitive.Skipped, []string{"M1: maker of sensitive work"}) {
		t.Fatalf("sensitive payment: %+v, want B1 with M1 passed over", sensitive)
	}
	twoLevel := m.Decide(day(5), Finance, "payment", alphaDLT, "M1", amount, Policy{Levels: map[string]int{"payment": 2}})
	if !reflect.DeepEqual(twoLevel.Approvers, []string{"B1", "C1"}) || twoLevel.Needed != 2 || twoLevel.Escalate {
		t.Fatalf("payment with the company's two-level policy: %+v, want B1 then C1", twoLevel)
	}
	if d := m.Decide(day(5), Finance, "petty-expense", alphaDLT, "M1", amount, Policy{Levels: map[string]int{"payment": 2}}); !reflect.DeepEqual(d.Approvers, []string{"M1"}) {
		t.Fatalf("the payment policy changed a routine kind: %+v", d)
	}
	// CR2 made this stricter: a missing kind is refused (no approver at all), so it can never be
	// approved by the maker or with fewer levels than the real kind needs.
	if d := m.Decide(day(5), Finance, "", alphaDLT, "M1", amount, Policy{}); d.Risk != "refused" || d.Approver != "" || !d.Escalate {
		t.Fatalf("unnamed kind in a sensitive area: %+v, want refused", d)
	}
	if d := m.Decide(day(5), Finance, "payment", alphaDLT, "M1", amount, Policy{Levels: map[string]int{"payment": 4}}); !d.Escalate {
		t.Fatalf("more levels than approvers: %+v, want escalate", d)
	}
}
