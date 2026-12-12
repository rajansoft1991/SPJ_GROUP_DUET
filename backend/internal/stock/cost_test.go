package stock

import (
	"testing"

	"github.com/google/uuid"
)

// A production order: two components leave at their average cost, then the finished goods come in
// at what they cost plus the overhead.
func TestValueMadeIn(t *testing.T) {
	b, steel, bolt, bracket := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pos := map[posKey]*position{
		{b, steel}:   {qty: 500_000, value: 3_400_000}, // 500 kg at ₹68
		{b, bolt}:    {qty: 400_000, value: 360_000},   // 400 at ₹9
		{b, bracket}: {},
	}
	moves := value([]Move{
		{Branch: b, Item: steel, LineNo: 1, Qty: -22_500, how: howAtCost},
		{Branch: b, Item: bolt, LineNo: 2, Qty: -20_000, how: howAtCost},
		{Branch: b, Item: bracket, LineNo: 0, Qty: 5_000, Value: 80_000, how: howMadeIn},
	}, pos)
	want := []int64{-153_000, -18_000, 251_000}
	for i, m := range moves {
		if m.Value != want[i] {
			t.Fatalf("move %d: value %d, want %d", i, m.Value, want[i])
		}
	}
	if p := pos[posKey{b, bracket}]; p.qty != 5_000 || p.value != 251_000 {
		t.Fatalf("bracket position %+v", p)
	}
}
