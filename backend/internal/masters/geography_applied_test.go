package masters

import "testing"

func TestSplitAppliedCounts(t *testing.T) {
	old := GeoSummary{Review: 22809, Applied: &GeoApplied{Added: 1114600, SkippedConflict: 22809}}
	splitAppliedCounts(&old)
	if old.Applied.SkippedConflicts != 0 || old.Applied.SkippedReview != 22809 || old.Applied.SkippedConflict != 22809 {
		t.Fatalf("old combined summary: %+v", old.Applied)
	}

	mixed := GeoSummary{Review: 1, Applied: &GeoApplied{SkippedConflict: 5}}
	splitAppliedCounts(&mixed)
	if mixed.Applied.SkippedConflicts != 4 || mixed.Applied.SkippedReview != 1 {
		t.Fatalf("old mixed summary: %+v", mixed.Applied)
	}

	fresh := GeoSummary{Review: 1, Applied: &GeoApplied{SkippedConflict: 5, SkippedConflicts: 4, SkippedReview: 1}}
	splitAppliedCounts(&fresh)
	if fresh.Applied.SkippedConflicts != 4 || fresh.Applied.SkippedReview != 1 {
		t.Fatalf("new summary changed: %+v", fresh.Applied)
	}

	none := GeoSummary{Review: 0, Applied: &GeoApplied{Added: 3}}
	splitAppliedCounts(&none)
	if none.Applied.SkippedConflicts != 0 || none.Applied.SkippedReview != 0 {
		t.Fatalf("zero skip: %+v", none.Applied)
	}
}
