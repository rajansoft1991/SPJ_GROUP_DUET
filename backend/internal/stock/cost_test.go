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

// FIFO: two receipts at different costs; a sale takes the oldest first, and a sale bigger than the
// first layer takes the rest from the second.
func TestValueFIFO(t *testing.T) {
	b, item := uuid.New(), uuid.New()
	p := &position{fifo: true}
	pos := map[posKey]*position{{b, item}: p}
	moves := value([]Move{
		{Branch: b, Item: item, Qty: 10_000, Value: 100_000, how: howFixed}, // 10 at ₹10
		{Branch: b, Item: item, Qty: 10_000, Value: 150_000, how: howFixed}, // 10 at ₹15
		{Branch: b, Item: item, Qty: -4_000, how: howAtCost},                // 4 from the ₹10 layer
		{Branch: b, Item: item, Qty: -8_000, how: howAtCost},                // 6 at ₹10 and 2 at ₹15
	}, pos)
	if moves[2].Value != -40_000 || moves[3].Value != -90_000 {
		t.Fatalf("values %d %d, want -40000 -90000", moves[2].Value, moves[3].Value)
	}
	if p.qty != 8_000 || p.value != 120_000 || len(p.layers) != 1 || p.layers[0].qty != 8_000 || p.layers[0].value != 120_000 {
		t.Fatalf("position %+v", p)
	}
	// The same under weighted average: ₹12.50 a unit.
	a := &position{}
	moves = value([]Move{
		{Branch: b, Item: item, Qty: 10_000, Value: 100_000, how: howFixed},
		{Branch: b, Item: item, Qty: 10_000, Value: 150_000, how: howFixed},
		{Branch: b, Item: item, Qty: -4_000, how: howAtCost},
	}, map[posKey]*position{{b, item}: a})
	if moves[2].Value != -50_000 {
		t.Fatalf("average value %d, want -50000", moves[2].Value)
	}
}

// FIFO with stock going below zero: the sale past the stock costs the last rate, and the next
// receipt starts one layer holding the whole position.
func TestValueFIFONegative(t *testing.T) {
	b, item := uuid.New(), uuid.New()
	p := &position{fifo: true}
	pos := map[posKey]*position{{b, item}: p}
	value([]Move{
		{Branch: b, Item: item, Qty: 2_000, Value: 20_000, how: howFixed},
		{Branch: b, Item: item, Qty: -3_000, how: howAtCost}, // 2 at ₹10 and 1 at the last rate, ₹10
		{Branch: b, Item: item, Qty: 5_000, Value: 60_000, how: howFixed},
	}, pos)
	if p.qty != 4_000 || p.value != 50_000 || len(p.layers) != 1 || p.layers[0].value != 50_000 {
		t.Fatalf("position %+v", p)
	}
}
