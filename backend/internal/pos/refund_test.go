package pos

import "testing"

func TestRefundDueKeepsPartialReturnsWithinTheSale(t *testing.T) {
	// 10 units at ₹2.50: each unit's line total is 250 paise. Rounding each return on its own
	// would pay ₹3 nine times and then ask for minus ₹2. Cumulative rounding does not.
	var priorLines, priorRefunds int64
	const saleTotal int64 = 2500
	want := []int64{300, 200, 300, 200, 300, 200, 300, 200, 300, 200}
	var paid int64
	for i, w := range want {
		allBack := i == len(want)-1
		got := refundDue(priorLines, 250, priorRefunds, saleTotal, allBack)
		if got != w {
			t.Errorf("return %d: refund %d, want %d", i+1, got, w)
		}
		if got < 0 {
			t.Errorf("return %d asked for a negative refund %d", i+1, got)
		}
		priorLines += 250
		priorRefunds += got
		paid += got
	}
	if paid != saleTotal {
		t.Errorf("ten single returns paid %d, want the sale total %d", paid, saleTotal)
	}
}

func TestRefundDueRefusesAnAlreadyOverRefundedSale(t *testing.T) {
	// Nine returns of ₹3 on a ₹25 sale: the last unit would need minus ₹2. Do not post that.
	got := refundDue(2250, 250, 2700, 2500, true)
	if got >= 0 {
		t.Errorf("over-refunded sale refund %d, want a negative amount so the caller refuses it", got)
	}
}
