package taxref

import (
	"testing"
	"time"
)

func TestAmbiguousSelection(t *testing.T) {
	d := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	r := Rule{Kind: TDSSection, Code: "194C", Rate: "3.00", bps: 300, from: d}
	if _, err := (Book{Rules: []Rule{r, r}}).TDS("194C", d); err == nil {
		t.Fatal("two matching references were not refused")
	}
	r.Inactive = true
	if _, err := (Book{Rules: []Rule{r}}).TDS("194C", d); err == nil {
		t.Fatal("a reference of an inactive entry was not refused")
	}
	if p := (Book{}).SlabProblem(1800, d); p != "" {
		t.Fatalf("no references changed a slab: %s", p)
	}
}
