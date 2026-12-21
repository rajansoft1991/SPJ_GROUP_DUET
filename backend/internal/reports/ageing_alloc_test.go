package reports

import "testing"

func TestAllocateBandsKeepsTheStockValue(t *testing.T) {
	// 9,999 at ₹1 and 1 at ₹50 is ₹10,049. Rounding the average rate to ₹1 and multiplying back
	// would report ₹10,000. The whole quantity is in one band here, so that band keeps ₹10,049.
	got := allocateBands(1004900, []int64{10000000, 0, 0, 0, 0})
	if got[0] != 1004900 {
		t.Errorf("one band got %d, want the stock value 1004900", got[0])
	}
	var sum int64
	for _, v := range got {
		sum += v
	}
	if sum != 1004900 {
		t.Errorf("bands sum %d, want 1004900", sum)
	}
}

func TestAllocateBandsSplitsLeftoverPaiseByRemainder(t *testing.T) {
	// 100 paise across quantities 1, 1 and 1: each takes 33, and the leftover paise goes to the
	// earliest band because the remainders tie.
	got := allocateBands(100, []int64{1, 1, 1})
	if got[0] != 34 || got[1] != 33 || got[2] != 33 {
		t.Errorf("split %v, want 34, 33, 33", got)
	}
	// 10 paise across 1 and 2: floors are 3 and 6, remainders 1 and 2, so the second band takes the leftover.
	got = allocateBands(10, []int64{1, 2, 0})
	if got[0] != 3 || got[1] != 7 || got[2] != 0 {
		t.Errorf("split %v, want 3, 7, 0", got)
	}
}
