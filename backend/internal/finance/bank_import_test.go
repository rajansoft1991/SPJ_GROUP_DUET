package finance

import "testing"

func TestMoneyCell(t *testing.T) {
	for in, want := range map[string]int64{"1,18,000.00": 11800000, "59000": 5900000, "₹ 236.00 Dr": 23600, "": 0, "-": 0} {
		if got, ok := moneyCell(in); !ok || got != want {
			t.Errorf("moneyCell(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"abc", "-5", "1.234"} {
		if _, ok := moneyCell(in); ok {
			t.Errorf("moneyCell(%q) accepted", in)
		}
	}
}
