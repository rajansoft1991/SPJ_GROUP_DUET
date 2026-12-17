package f20matrix

import (
	"reflect"
	"testing"
)

// CR1-4 (Codex Final Correction Round 1, F20). Each test below failed on d94c5ff.

// The owner-approved default: a delegation runs at most 30 days unless the business owner renews
// it. Boundaries match F22 (internal/f22access): a delegation that starts on day 1 is in force on
// day 30 and gone on day 31; revocation takes effect at its instant; when the delegator's own
// holding ends early, the delegation ends with it.
func TestDelegationThirtyDayLimit(t *testing.T) {
	src := Holding{ID: "H2", Person: "P2", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)}
	owner := Holding{Person: "P20", Area: Finance, Duty: BusinessOwner, Scope: alpha, From: day(1)}
	long := Delegation{ID: "D10", Source: "H2", From: "P2", To: "P3", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(45)}
	m := Matrix{Holdings: []Holding{src, owner}, Delegations: []Delegation{long}}
	if got := m.Approvers(day(30), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P3", "P2"}) {
		t.Fatalf("day 30 of a 45-day delegation: %v, want P3 still in force", got)
	}
	if got := m.Approvers(day(35), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("day 35 of an unrenewed 45-day delegation: %v, want P3 gone after day 30", got)
	}
	if got := m.Approvers(day(31), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("day 31 (first day past the limit): %v", got)
	}
	if k := kinds(m.Check(day(5)))["delegation-over-limit"]; !reflect.DeepEqual(k, []string{"P2@finance-treasury@ALP1/DLT1"}) {
		t.Fatalf("over-limit finding: %v", k)
	}

	// Renewal by someone other than the business owner (here the delegator) changes nothing.
	byDelegator := long
	byDelegator.Renewals = []Renewal{{By: "P2", On: day(28), Until: day(45)}}
	m.Delegations = []Delegation{byDelegator}
	if got := m.Approvers(day(35), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("renewed by the delegator: %v, want no effect", got)
	}
	if k := kinds(m.Check(day(5)))["renewal-not-owner"]; len(k) != 1 {
		t.Fatalf("renewal-not-owner finding: %v", k)
	}
	// Renewed by the business owner before it ran out: in force to the new end, never past it.
	byOwner := long
	byOwner.Renewals = []Renewal{{By: "P20", On: day(28), Until: day(45)}}
	m.Delegations = []Delegation{byOwner}
	if got := m.Approvers(day(45), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P3", "P2"}) {
		t.Fatalf("renewed by the business owner, day 45: %v", got)
	}
	if got := m.Approvers(day(46), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("day 46: %v", got)
	}
	if k := kinds(m.Check(day(5))); len(k["delegation-over-limit"])+len(k["renewal-not-owner"]) != 0 {
		t.Fatalf("owner renewal still reported: %v", k)
	}
	// A renewal may add at most another 30 days, and only while the delegation is in force.
	late := long
	late.Expiry = day(90)
	late.Renewals = []Renewal{{By: "P20", On: day(31), Until: day(60)}}
	m.Delegations = []Delegation{late}
	if got := m.Approvers(day(40), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("renewal made after the delegation ran out: %v", got)
	}
	tooLong := long
	tooLong.Expiry = day(90)
	tooLong.Renewals = []Renewal{{By: "P20", On: day(29), Until: day(90)}}
	m.Delegations = []Delegation{tooLong}
	if got := m.Approvers(day(60), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P3", "P2"}) {
		t.Fatalf("day 60 (30 days after the first end): %v", got)
	}
	if got := m.Approvers(day(61), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("day 61 (a renewal adds at most 30 days): %v", got)
	}

	// Revocation: in force the day before, gone from the revocation instant.
	rev := Delegation{ID: "D11", Source: "H2", From: "P2", To: "P3", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(30), Revoked: ptr(day(10))}
	m.Delegations = []Delegation{rev}
	if got := m.Approvers(day(9), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P3", "P2"}) {
		t.Fatalf("day before revocation: %v", got)
	}
	if got := m.Approvers(day(10), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("revocation day: %v", got)
	}
	// Early termination: the delegator's holding ends on day 15, so the delegation ends with it.
	short := src
	short.To = ptr(day(15))
	m = Matrix{Holdings: []Holding{short, owner}, Delegations: []Delegation{{ID: "D12", Source: "H2", From: "P2", To: "P3", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(30)}}}
	if got := m.Approvers(day(15), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P3", "P2"}) {
		t.Fatalf("delegator's last day: %v", got)
	}
	if got := m.Approvers(day(16), Finance, alphaDLT, "PX"); len(got) != 0 {
		t.Fatalf("day after the delegator's holding ended: %v", got)
	}
}

// A transfer ends the old employment, not the person: a holding of the new employment that starts
// the next day is in force, and only the old placement goes to review.
func TestTransferKeepsTheNewPlacement(t *testing.T) {
	m := Matrix{
		Holdings: []Holding{
			{Person: "P30", Employment: "E30-A", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)},
			{Person: "P30", Employment: "E30-B", Area: Finance, Duty: Approver, Scope: beta, From: day(11)},
		},
		Exits: []Exit{{Person: "P30", Employment: "E30-A", On: day(11), Kind: "transfer"}},
	}
	if got := m.Approvers(day(10), Finance, alpha, "PX"); !reflect.DeepEqual(got, []string{"P30"}) {
		t.Fatalf("old placement before the transfer: %v", got)
	}
	if got := m.Approvers(day(11), Finance, alpha, "PX"); len(got) != 0 {
		t.Fatalf("old placement after the transfer: %v", got)
	}
	if got := m.Approvers(day(11), Finance, beta, "PX"); !reflect.DeepEqual(got, []string{"P30"}) {
		t.Fatalf("new placement from the day after: %v, want P30", got)
	}
	if k := kinds(m.Check(day(11)))["exit-review"]; !reflect.DeepEqual(k, []string{"P30@finance-treasury@ALP1"}) {
		t.Fatalf("exit review %v, want only the old placement", k)
	}
	// A delegation given to the person in the old employment stops with it; one in the new does not.
	m.Holdings = append(m.Holdings, Holding{ID: "H31", Person: "P31", Area: Finance, Duty: Approver, Scope: group, From: day(1)})
	m.Delegations = []Delegation{
		{ID: "D13", Source: "H31", From: "P31", To: "P30", ToEmployment: "E30-A", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(5), Expiry: day(20)},
		{ID: "D14", Source: "H31", From: "P31", To: "P30", ToEmployment: "E30-B", Area: Finance, Duty: Approver, Scope: Scope{Company: "BET1", Branch: "RNC1"}, Start: day(11), Expiry: day(20)},
	}
	if got := m.Approvers(day(12), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P31"}) {
		t.Fatalf("delegation to the old employment after the transfer: %v", got)
	}
	if got := m.Approvers(day(12), Finance, Scope{Company: "BET1", Branch: "RNC1"}, "PX"); !reflect.DeepEqual(got, []string{"P30", "P31"}) {
		t.Fatalf("delegation to the new employment: %v", got)
	}
}

// Conflicts come from all the rights a person holds in overlapping scopes of a sensitive area,
// delegated duties included. Separate scopes stay separate.
func TestConflictsAggregateRights(t *testing.T) {
	m := Matrix{
		Holdings: []Holding{
			{Person: "P40", Area: Finance, Duty: Reviewer, Scope: alpha, From: day(1)},
			{Person: "P40", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1)},
			{Person: "P43", Area: Finance, Duty: Reviewer, Scope: beta, From: day(1)},
			{Person: "P43", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)},
			{Person: "P44", Area: Finance, Duty: Checker, Scope: alpha, From: day(1)},
			{ID: "H42", Person: "P42", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)},
			{Person: "P45", Area: SalesService, Duty: Reviewer, Scope: alpha, From: day(1)},
			{Person: "P45", Area: SalesService, Duty: Approver, Scope: alpha, From: day(1)},
		},
		Delegations: []Delegation{{ID: "D15", Source: "H42", From: "P42", To: "P44", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(20)}},
	}
	k := kinds(m.Check(day(5)))
	want := []string{"P40@finance-treasury@ALP1/DLT1", "P44@finance-treasury@ALP1/DLT1"}
	if !reflect.DeepEqual(k["conflict"], want) {
		t.Fatalf("conflicts %v, want %v (reviewer+approver, and a checker given approval by delegation)", k["conflict"], want)
	}
	for _, f := range m.Check(day(5)) {
		if f.Kind == "conflict" && f.Person == "P44" && f.Via != "D15" {
			t.Fatalf("delegated conflict does not name its delegation: %+v", f)
		}
	}
	if k := kinds(m.Check(day(21)))["conflict"]; !reflect.DeepEqual(k, []string{"P40@finance-treasury@ALP1/DLT1"}) {
		t.Fatalf("after the delegation ended: %v", k)
	}
}

// A synthetic decision names the scope, amount, risk, each approver's limit and why it was chosen.
func TestDecisionShowsScopeAmountRiskAndLimits(t *testing.T) {
	m := Matrix{Holdings: []Holding{
		{Person: "P1", Area: Finance, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{ID: "H50", Person: "P50", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1), Limit: ptrAmt(50_000)},
		{Person: "P51", Area: Finance, Duty: Approver, Scope: alpha, From: day(1), Limit: ptrAmt(500_000)},
		{Person: "P52", Area: Finance, Duty: Approver, Scope: group, From: day(1)},
		{Person: "P53", Area: SalesService, Duty: Approver, Scope: alphaDLT, From: day(1), Limit: ptrAmt(10_000)},
	}}
	d := m.Decide(day(5), Finance, "payment", alphaDLT, "P1", 120_000, Policy{})
	if d.Approver != "P51" || d.Risk != "sensitive" || d.Scope != alphaDLT || d.Amount != 120_000 || d.Limit == nil || *d.Limit != 500_000 {
		t.Fatalf("decision %+v, want P51 at company level with limit 500000", d)
	}
	if !reflect.DeepEqual(d.Skipped, []string{"P50: limit 50000 below 120000"}) {
		t.Fatalf("skipped %v", d.Skipped)
	}
	if d := m.Decide(day(5), Finance, "payment", alphaDLT, "P1", 40_000, Policy{}); d.Approver != "P50" {
		t.Fatalf("small amount: %+v", d)
	}
	if d := m.Decide(day(5), Finance, "payment", alphaDLT, "P1", 900_000, Policy{}); d.Approver != "P52" || d.Limit != nil {
		t.Fatalf("above company limit goes to group: %+v", d)
	}
	if d := m.Decide(day(5), SalesService, "quotation", alphaDLT, "P1", 20_000, Policy{}); d.Approver != "" || d.Risk != "routine" || !d.Escalate {
		t.Fatalf("no approver within limit: %+v", d)
	}
	// A delegation carries at most the delegator's limit.
	m.Delegations = []Delegation{{ID: "D16", Source: "H50", From: "P50", To: "P54", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(20), Limit: ptrAmt(900_000)}}
	for _, h := range m.Effective(day(5)) {
		if h.Person == "P54" && (h.Limit == nil || *h.Limit != 50_000) {
			t.Fatalf("delegated limit %v, want the delegator's 50000", h.Limit)
		}
	}
}

func ptrAmt(n int64) *int64 { return &n }
