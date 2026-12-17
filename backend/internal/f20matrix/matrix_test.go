package f20matrix

import (
	"reflect"
	"testing"
	"time"
)

func day(d int) time.Time        { return time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC) }
func ptr(t time.Time) *time.Time { return &t }

var (
	alpha    = Scope{Company: "ALP1"}
	alphaDLT = Scope{Company: "ALP1", Branch: "DLT1"}
	beta     = Scope{Company: "BET1"}
	group    = Scope{Company: "*"}
)

func kinds(fs []Finding) map[string][]string {
	out := map[string][]string{}
	for _, f := range fs {
		out[f.Kind] = append(out[f.Kind], f.Person+"@"+string(f.Area)+"@"+f.Scope.String())
	}
	return out
}

func TestTemplate(t *testing.T) {
	if len(Areas) != 12 {
		t.Fatalf("%d areas, want the guide's 12", len(Areas))
	}
	seen := map[Area]bool{}
	for _, a := range Areas {
		if seen[a] {
			t.Fatalf("area %s twice", a)
		}
		seen[a] = true
	}
	for d, ps := range Template {
		if has(ps, ViewSensitive) {
			t.Errorf("%s template includes view sensitive; it must be explicit", d)
		}
	}
	for _, p := range []Perm{Create, Edit, Approve, Deactivate} {
		if has(Template[Reviewer], p) {
			t.Errorf("reviewer template has %s: consolidated reporting has no entry or approval", p)
		}
	}
	if !reflect.DeepEqual(Template[DepartmentHead], []Perm{View}) {
		t.Errorf("department head template %v: oversight only", Template[DepartmentHead])
	}
	if has(Template[Maker], Approve) || has(Template[Checker], Approve) {
		t.Error("maker or checker can approve")
	}
}

// A small company: one person makes and approves. Routine sales stay simple; sensitive finance work
// needs another approver, found at company or group level, or it escalates.
func TestSmallOrganisationAndEscalation(t *testing.T) {
	m := Matrix{Holdings: []Holding{
		{Person: "P1", Area: Finance, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{Person: "P1", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1)},
		{Person: "P1", Area: SalesService, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{Person: "P1", Area: SalesService, Duty: Approver, Scope: alphaDLT, From: day(1)},
	}}
	k := kinds(m.Check(day(5)))
	if !reflect.DeepEqual(k["self-approval"], []string{"P1@finance-treasury@ALP1/DLT1"}) {
		t.Fatalf("self-approval: %v", k["self-approval"])
	}
	if !reflect.DeepEqual(k["escalate"], []string{"P1@finance-treasury@ALP1/DLT1"}) {
		t.Fatalf("escalate: %v", k["escalate"])
	}
	m.Holdings = append(m.Holdings,
		Holding{Person: "P9", Area: Finance, Duty: Approver, Scope: group, From: day(1)},
		Holding{Person: "P2", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)},
		Holding{Person: "P8", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1)},
	)
	if got := m.Approvers(day(5), Finance, alphaDLT, "P1"); !reflect.DeepEqual(got, []string{"P8", "P2", "P9"}) {
		t.Fatalf("escalation path %v, want branch P8, company P2, group P9", got)
	}
	if k := kinds(m.Check(day(5))); len(k["escalate"]) != 0 || len(k["self-approval"]) != 1 {
		t.Fatalf("with independent approvers: %v", k)
	}
}

func TestDelegation(t *testing.T) {
	base := []Holding{{ID: "H2", Person: "P2", Area: Finance, Duty: Approver, Scope: alpha, From: day(1), To: ptr(day(25))}}
	ok := Delegation{ID: "D1", Source: "H2", From: "P2", To: "P3", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(10), Expiry: day(20)}
	m := Matrix{Holdings: base, Delegations: []Delegation{ok}}
	if got := m.Approvers(day(15), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P3", "P2"}) {
		t.Fatalf("during the delegation: %v", got)
	}
	if got := m.Approvers(day(21), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("after automatic expiry: %v", got)
	}
	if got := m.Approvers(day(9), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("before the start: %v", got)
	}
	revoked := ok
	revoked.Revoked = ptr(day(12))
	m.Delegations = []Delegation{revoked}
	if got := m.Approvers(day(13), Finance, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P2"}) {
		t.Fatalf("after revocation: %v", got)
	}
	if len(m.Check(day(13))) != 0 {
		t.Fatalf("a valid delegation gives no finding: %v", m.Check(day(13)))
	}
	// Beyond the delegator's scope (another company) or dates (after the delegator's holding ends).
	other := Delegation{ID: "D2", Source: "H2", From: "P2", To: "P3", Area: Finance, Duty: Approver, Scope: beta, Start: day(10), Expiry: day(20)}
	late := Delegation{ID: "D3", Source: "H2", From: "P2", To: "P3", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(20), Expiry: day(30)}
	wrongDuty := Delegation{ID: "D4", Source: "H2", From: "P2", To: "P3", Area: Finance, Duty: DataSteward, Scope: alpha, Start: day(10), Expiry: day(20)}
	m.Delegations = []Delegation{other, late, wrongDuty}
	if got := m.Approvers(day(15), Finance, beta, "PX"); len(got) != 0 {
		t.Fatalf("a delegation into another company took effect: %v", got)
	}
	if got := m.Approvers(day(27), Finance, alphaDLT, "PX"); len(got) != 0 {
		t.Fatalf("a delegation outlived the delegator's holding: %v", got)
	}
	if n := len(kinds(m.Check(day(15)))["delegation-beyond-scope"]); n != 3 {
		t.Fatalf("delegation-beyond-scope findings: %d, want 3", n)
	}
}

func TestExitAndTransfer(t *testing.T) {
	m := Matrix{
		Holdings: []Holding{
			{ID: "H4", Person: "P4", Area: Procurement, Duty: Approver, Scope: alpha, From: day(1)},
			{Person: "P4", Area: Procurement, Duty: Maker, Scope: alphaDLT, From: day(1), To: ptr(day(9))},
			{Person: "P6", Area: InventoryStore, Duty: Maker, Scope: alphaDLT, From: day(1)},
		},
		Delegations: []Delegation{{ID: "D5", Source: "H4", From: "P4", To: "P5", Area: Procurement, Duty: Approver, Scope: alphaDLT, Start: day(5), Expiry: day(25)}},
		Exits:       []Exit{{Person: "P4", On: day(10), Kind: "exit"}, {Person: "P6", On: day(10), Kind: "transfer"}},
	}
	if got := m.Approvers(day(8), Procurement, alphaDLT, "PX"); !reflect.DeepEqual(got, []string{"P5", "P4"}) {
		t.Fatalf("before the exit: %v", got)
	}
	if got := m.Approvers(day(11), Procurement, alphaDLT, "PX"); len(got) != 0 {
		t.Fatalf("after the exit the person and their delegate approve nothing: %v", got)
	}
	k := kinds(m.Check(day(11)))
	want := []string{"P4@procurement@ALP1", "P6@inventory-stores@ALP1/DLT1"}
	if !reflect.DeepEqual(k["exit-review"], want) {
		t.Fatalf("exit review %v, want %v (the holding that ended before the exit stays as history)", k["exit-review"], want)
	}
	if len(kinds(m.Check(day(9)))["exit-review"]) != 0 {
		t.Fatal("review before the exit date")
	}
}

func TestCentralReviewAndBroadAccess(t *testing.T) {
	m := Matrix{Holdings: []Holding{
		{Person: "P7", Area: Compliance, Duty: Reviewer, Scope: group, From: day(1)},
		{Person: "P10", Area: HRPayroll, Duty: Maker, Scope: alpha, From: day(1), Extra: []Perm{ViewSensitive}},
		{Person: "P11", Area: Compliance, Duty: Reviewer, Scope: alpha, From: day(1), Extra: []Perm{Edit}},
		{Person: "P12", Area: SalesService, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{Person: "P16", Area: HRPayroll, Duty: Approver, Scope: alpha, From: day(1)},
	}}
	if has(m.Holdings[0].Perms(), Approve) || has(m.Holdings[0].Perms(), Create) {
		t.Fatal("central reviewer can enter or approve")
	}
	k := kinds(m.Check(day(2)))
	if !reflect.DeepEqual(k["broad-access"], []string{"P10@hr-payroll@ALP1", "P7@compliance-reporting-audit@group"}) {
		t.Fatalf("broad access %v", k["broad-access"])
	}
	if !reflect.DeepEqual(k["entry-in-review"], []string{"P11@compliance-reporting-audit@ALP1"}) {
		t.Fatalf("entry in review %v", k["entry-in-review"])
	}
	if len(k) != 2 {
		t.Fatalf("unexpected findings %v", k)
	}
}

// Conflicting holdings in overlapping scopes: an approver at company level who also makes at one of
// its branches conflicts for that branch; at another company it does not.
func TestConflictsFollowScope(t *testing.T) {
	m := Matrix{Holdings: []Holding{
		{Person: "P13", Area: HRPayroll, Duty: Approver, Scope: alpha, From: day(1)},
		{Person: "P13", Area: HRPayroll, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{Person: "P13", Area: HRPayroll, Duty: Maker, Scope: beta, From: day(1)},
		{Person: "P14", Area: HRPayroll, Duty: Approver, Scope: beta, From: day(1)},
		{Person: "P15", Area: HRPayroll, Duty: Approver, Scope: alpha, From: day(1)},
	}}
	k := kinds(m.Check(day(2)))
	if !reflect.DeepEqual(k["self-approval"], []string{"P13@hr-payroll@ALP1/DLT1"}) {
		t.Fatalf("self-approval %v", k["self-approval"])
	}
	if len(k["escalate"]) != 0 {
		t.Fatalf("escalate %v", k["escalate"])
	}
}
