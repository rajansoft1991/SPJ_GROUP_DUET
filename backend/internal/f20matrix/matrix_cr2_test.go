package f20matrix

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// CR2 (Codex review of def14e0, F20). Each test below failed on def14e0; the failing output is
// recorded in the B04 handoff.

func refused(d Decision) bool {
	return d.Risk == "refused" && d.Approver == "" && len(d.Approvers) == 0 && d.Escalate
}

// One stable kind identity decides risk and policy. Finance, company A, branch X, amount 500;
// maker P also holds Approver at X; the company policy asks two approvals for "payment".
func TestKindIdentityDecidesRiskAndPolicy(t *testing.T) {
	m := Matrix{Holdings: []Holding{
		{ID: "P-M", Person: "P", Area: Finance, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{ID: "P-A", Person: "P", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1)},
		{ID: "B-A", Person: "B", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1)},
		{ID: "C-A", Person: "C", Area: Finance, Duty: Approver, Scope: alpha, From: day(1)},
		{ID: "P-GM", Person: "P", Area: GroupAdmin, Duty: Maker, Scope: alpha, From: day(1)},
		{ID: "P-GA", Person: "P", Area: GroupAdmin, Duty: Approver, Scope: alpha, From: day(1)},
		{ID: "G-GA", Person: "G", Area: GroupAdmin, Duty: Approver, Scope: Scope{Company: "*"}, From: day(1)},
		{ID: "P-SM", Person: "P", Area: SalesService, Duty: Maker, Scope: alphaDLT, From: day(1)},
		{ID: "P-SA", Person: "P", Area: SalesService, Duty: Approver, Scope: alphaDLT, From: day(1)},
	}}
	two := Policy{Levels: map[string]int{"payment": 2}}

	// The valid two-person control: two distinct approvers, neither of them the maker.
	d := m.Decide(day(5), Finance, "payment", alphaDLT, "P", 500, two)
	if d.Risk != "sensitive" || d.Needed != 2 || !reflect.DeepEqual(d.Approvers, []string{"B", "C"}) || d.Escalate {
		t.Fatalf("payment, two levels: %+v, want B and C", d)
	}
	// Variants of the identity never become routine and never let the maker approve.
	for _, k := range []string{"Payment", "PAYMENT", "payment ", " payment", "pay ment", "payment\t"} {
		if d := m.Decide(day(5), Finance, k, alphaDLT, "P", 500, two); !refused(d) {
			t.Errorf("kind %q: %+v, want refused with no approver", k, d)
		}
	}
	// The owner matrix wording and the old model label are not identifiers; the identifier is
	// sensitive and keeps the maker out.
	for _, k := range []string{"retiring a shared definition", "shared definition retirement"} {
		if d := m.Decide(day(5), GroupAdmin, k, alpha, "P", 0, Policy{}); !refused(d) {
			t.Errorf("group administration kind %q: %+v, want refused", k, d)
		}
	}
	if d := m.Decide(day(5), GroupAdmin, "shared-definition-retirement", alpha, "P", 0, Policy{}); d.Risk != "sensitive" || d.Approver != "G" {
		t.Errorf("shared-definition-retirement: %+v, want sensitive, approver G", d)
	}
	// Unrecognised kind, a kind of another area, and a missing kind (also in an area with no
	// sensitive work) are refused.
	for _, c := range []struct {
		area Area
		kind string
	}{{Finance, "bonus-payout"}, {Finance, "quotation"}, {Finance, ""}, {SalesService, ""}, {SalesService, "payment"}} {
		if d := m.Decide(day(5), c.area, c.kind, alphaDLT, "P", 500, Policy{}); !refused(d) {
			t.Errorf("%s kind %q: %+v, want refused", c.area, c.kind, d)
		}
	}
	// A policy with conflicting or invalid keys or levels is refused, never read loosely.
	for _, p := range []Policy{
		{Levels: map[string]int{"payment": 2, "Payment": 1}},
		{Levels: map[string]int{"payment": 2, "payment ": 1}},
		{Levels: map[string]int{"PAYMENT": 1}},
		{Levels: map[string]int{"payment": 0}},
		{Levels: map[string]int{"payment": -1}},
		{Levels: map[string]int{"bonus-payout": 2}},
	} {
		if d := m.Decide(day(5), Finance, "payment", alphaDLT, "P", 500, p); !refused(d) {
			t.Errorf("policy %v: %+v, want refused", p.Levels, d)
		}
		if d := m.Decide(day(5), Finance, "petty-expense", alphaDLT, "P", 500, p); !refused(d) {
			t.Errorf("policy %v on petty-expense: %+v, want refused", p.Levels, d)
		}
	}
	// The approved routine examples keep working.
	if d := m.Decide(day(5), Finance, "petty-expense", alphaDLT, "P", 500, two); d.Risk != "routine" || !reflect.DeepEqual(d.Approvers, []string{"P"}) {
		t.Errorf("routine petty expense: %+v, want the maker P alone", d)
	}
	if d := m.Decide(day(5), SalesService, "quotation", alphaDLT, "P", 500, Policy{}); d.Risk != "routine" || d.Approver != "P" {
		t.Errorf("routine quotation: %+v, want P", d)
	}
	if r := fmt.Sprintf("%+v", m.Decide(day(5), Finance, "Payment", alphaDLT, "P", 500, two)); !strings.Contains(r, "not a known kind identifier") {
		t.Errorf("refusal gives no reason: %s", r)
	}
}

// Every sensitive kind the owner matrix names is a model identifier and is sensitive; the model
// names no sensitive kind the matrix lacks.
func TestOwnerMatrixKindsAreSensitive(t *testing.T) {
	b, err := os.ReadFile("../../../docs/F20_RESPONSIBILITY_MATRIX.md")
	if err != nil {
		t.Fatal(err)
	}
	label := map[string]Area{
		"Group administration": GroupAdmin, "Company and branch administration": CompanyAdmin,
		"HR and payroll": HRPayroll, "Master data stewardship": MasterData,
		"Sales and customer service": SalesService, "Procurement": Procurement,
		"Inventory and stores": InventoryStore, "Production and operations": Production,
		"Counter and field teams": CounterField, "Finance and treasury": Finance,
		"Compliance, reporting and audit": Compliance, "IT, identity and recovery": ITIdentity,
	}
	id := regexp.MustCompile("`([^`]+)`")
	doc := map[Area][]string{}
	rows := 0
	for _, line := range strings.Split(string(b), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 10 {
			continue
		}
		area, ok := label[strings.TrimSpace(cells[1])]
		if !ok {
			continue
		}
		rows++
		for _, mt := range id.FindAllStringSubmatch(cells[5], -1) {
			doc[area] = append(doc[area], mt[1])
		}
	}
	if rows != 12 {
		t.Fatalf("matrix rows found %d, want 12", rows)
	}
	for _, a := range Areas {
		ds := append([]string{}, doc[a]...)
		ms := append([]string{}, Sensitive[a]...)
		sort.Strings(ds)
		sort.Strings(ms)
		if !reflect.DeepEqual(ds, ms) && !(len(ds) == 0 && len(ms) == 0) {
			t.Errorf("%s: owner matrix %v, model %v", a, ds, ms)
		}
		for _, k := range ds {
			if r := RiskOf(a, k); r != "sensitive" {
				t.Errorf("%s %q: risk %s, want sensitive", a, k, r)
			}
		}
	}
}

func viaD(m Matrix, at int) []string {
	var out []string
	for _, h := range m.Effective(day(at)) {
		if h.Person == "Q" {
			l := "none"
			if h.Limit != nil {
				l = fmt.Sprint(*h.Limit)
			}
			out = append(out, fmt.Sprintf("%s@%s:%s", h.Via, h.Scope, l))
		}
	}
	sort.Strings(out)
	return out
}

func sourceFindings(m Matrix, at int) []string {
	var out []string
	for _, f := range m.Check(day(at)) {
		if f.Via == "D" && strings.HasPrefix(f.Kind, "delegation-") {
			out = append(out, f.Kind+": "+f.Detail)
		}
	}
	return out
}

// A delegation's source is resolved only when exactly one holding has its ID. Two active Finance
// Approver holdings of P at A/X in different employments share ID H1 (limits 500 and 50); the
// delegation to Q names H1. In either row order Q gets nothing through it, Check reports it, the
// records stay, and Q's own direct right elsewhere is untouched.
func TestDelegationSourceMustBeUnique(t *testing.T) {
	h500 := Holding{ID: "H1", Person: "P", Employment: "E1", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1), Limit: ptrAmt(500)}
	h50 := Holding{ID: "H1", Person: "P", Employment: "E2", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1), Limit: ptrAmt(50)}
	qOwn := Holding{ID: "Q-OWN", Person: "Q", Area: Finance, Duty: Approver, Scope: Scope{Company: "ALP1", Branch: "YYY1"}, From: day(1), Limit: ptrAmt(10)}
	d := Delegation{ID: "D", Source: "H1", From: "P", To: "Q", Area: Finance, Duty: Approver, Scope: alphaDLT, Start: day(1), Expiry: day(10)}
	own := []string{"@ALP1/YYY1:10"}
	for _, order := range [][]Holding{{h500, h50, qOwn}, {h50, h500, qOwn}} {
		m := Matrix{Holdings: order, Delegations: []Delegation{d}}
		if got := viaD(m, 5); !reflect.DeepEqual(got, own) {
			t.Errorf("order %s first: Q holds %v, want only own %v", order[0].Employment, got, own)
		}
		fs := sourceFindings(m, 5)
		if len(fs) != 1 || !strings.Contains(fs[0], "matches 2 holdings") {
			t.Errorf("order %s first: findings %v, want one ambiguous-source finding", order[0].Employment, fs)
		}
		if len(m.Holdings) != 3 || len(m.Delegations) != 1 {
			t.Errorf("records changed")
		}
	}
	// Missing source.
	m := Matrix{Holdings: []Holding{qOwn}, Delegations: []Delegation{d}}
	if got := viaD(m, 5); !reflect.DeepEqual(got, own) {
		t.Errorf("missing source: Q holds %v", got)
	}
	if fs := sourceFindings(m, 5); len(fs) != 1 || !strings.Contains(fs[0], "not bound to one holding") {
		t.Errorf("missing source findings %v", fs)
	}
	// A valid unique source, in either order: Q gets the 50 ceiling of that one holding.
	h500b := h500
	h500b.ID = "H0"
	for _, order := range [][]Holding{{h500b, h50, qOwn}, {qOwn, h50, h500b}} {
		m := Matrix{Holdings: order, Delegations: []Delegation{d}}
		if got := viaD(m, 5); !reflect.DeepEqual(got, []string{"@ALP1/YYY1:10", "D@ALP1/DLT1:50"}) {
			t.Errorf("unique source: Q holds %v", got)
		}
		if fs := sourceFindings(m, 5); len(fs) != 0 {
			t.Errorf("unique source findings %v", fs)
		}
	}
	// Replacement employment: E1 ends on day 4 (transfer on day 5), E2 starts on day 8 with the
	// same duty and scope. With its own ID, D keeps its history (days 1 to 4) and never returns.
	old := Holding{ID: "H1", Person: "P", Employment: "E1", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(1), To: ptr(day(4)), Limit: ptrAmt(50)}
	repl := Holding{ID: "H2", Person: "P", Employment: "E2", Area: Finance, Duty: Approver, Scope: alphaDLT, From: day(8), Limit: ptrAmt(500)}
	exit := []Exit{{Person: "P", Employment: "E1", On: day(5), Kind: "transfer"}}
	m = Matrix{Holdings: []Holding{old, repl}, Delegations: []Delegation{d}, Exits: exit}
	if got := viaD(m, 3); !reflect.DeepEqual(got, []string{"D@ALP1/DLT1:50"}) {
		t.Errorf("replacement, day 3: %v", got)
	}
	if got := viaD(m, 9); len(got) != 0 {
		t.Errorf("replacement, day 9: %v", got)
	}
	// The replacement reusing the old ID makes the source ambiguous: D gives nothing on any day.
	repl.ID = "H1"
	for _, order := range [][]Holding{{old, repl}, {repl, old}} {
		m := Matrix{Holdings: order, Delegations: []Delegation{d}, Exits: exit}
		for _, at := range []int{3, 9} {
			if got := viaD(m, at); len(got) != 0 {
				t.Errorf("reused ID, day %d: Q holds %v", at, got)
			}
		}
		if fs := sourceFindings(m, 9); len(fs) != 1 || !strings.Contains(fs[0], "matches 2 holdings") {
			t.Errorf("reused ID findings %v", fs)
		}
	}
}
