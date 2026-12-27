package pump

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The assignment's own numbers: meter 1,000 L, 5 L testing returned, 995 L sold; 700 L already on
// bills leave 295 L to resolve. Tanks 600 L + 395 L count the 700 L billed only once.
func TestReconcileAssignmentSample(t *testing.T) {
	hsd := uuid.New()
	name := func(uuid.UUID) string { return "HSD" }
	l := func(v int64) int64 { return v * 1000 }
	closeA, closeB := l(10600), l(20400)
	counted := int64(100000 + 2000000) // ₹1,000 opening + ₹20,000 cash sales
	base := Shift{
		Readings: []Reading{{Nozzle: "N1", Item: hsd, Opening: l(10000), Closing: &closeA, Testing: l(5), Salesman: "Salesman A"},
			{Nozzle: "N2", Item: hsd, Opening: l(20000), Closing: &closeB, Salesman: "Salesman B"}},
		Billed:      map[uuid.UUID]int64{hsd: l(700)},
		Allocations: []Allocation{{Tank: "T1", Item: hsd, Litres: l(600)}, {Tank: "T2", Item: hsd, Litres: l(395)}},
		OpeningCash: 100000,
		Counted:     &counted,
	}
	// Nothing resolved yet: 295 L open, close refused.
	c := Reconcile(base, name)
	if c.Products[0].Sold != "995.000" || c.Products[0].Left != "295.000" || c.Products[0].Open != "295.000" {
		t.Fatalf("picture: %+v", c.Products[0])
	}
	if !strings.Contains(strings.Join(c.Problems, " "), "295.000 L are not resolved") {
		t.Fatalf("problems: %v", c.Problems)
	}
	// 290 L as an authorised summary sale at ₹90/L settled ₹20,000 cash + ₹6,100 UPI, 5 L documented variance.
	base.Resolutions = []Resolution{{Item: hsd, Kind: "summary_sale", Litres: l(290), Amount: 2610000}, {Item: hsd, Kind: "variance", Litres: l(5)}}
	base.Tenders = map[string]int64{"cash": 2000000, "upi": 610000}
	if c := Reconcile(base, name); len(c.Problems) != 0 {
		t.Fatalf("should close: %v", c.Problems)
	}
	// Tanks counting the billed litres twice are refused.
	base.Allocations = append(base.Allocations, Allocation{Tank: "T3", Item: hsd, Litres: l(700)})
	if c := Reconcile(base, name); !strings.Contains(strings.Join(c.Problems, " "), "tanks account for 1695.000 L") {
		t.Fatalf("double count: %v", c.Problems)
	}
	base.Allocations = base.Allocations[:2]
	// A cash difference is never assumed away.
	short := counted - 5000
	base.Counted = &short
	if c := Reconcile(base, name); !strings.Contains(strings.Join(c.Problems, " "), "Counted cash ₹20950.00 differs") {
		t.Fatalf("cash: %v", c.Problems)
	}
	base.Counted = &counted
	// A nozzle that sold with no salesman named, and a dip waiting for its check, hold the close.
	base.Readings[1].Salesman = ""
	base.PendingDips = 1
	c = Reconcile(base, name)
	if p := strings.Join(c.Problems, " "); !strings.Contains(p, "Nozzle N2: name the salesman") || !strings.Contains(p, "1 tank dip(s)") || len(c.Problems) != 2 {
		t.Fatalf("salesman and dip: %v", c.Problems)
	}
}
