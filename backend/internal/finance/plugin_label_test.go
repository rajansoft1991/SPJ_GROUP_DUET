package finance

import "testing"

// A voucher of a business module this build does not carry keeps a readable label.
func TestSourceLabelOfModuleNotCarried(t *testing.T) {
	if got := sourceLabel("pump_shift_not_in_this_build"); got != "Business module entry (pump_shift_not_in_this_build)" {
		t.Fatalf("label: %q", got)
	}
	if got := sourceLabel("manual"); got == "" || got[0] == 'B' {
		t.Fatalf("manual label: %q", got)
	}
}
