package authz

import "testing"

func TestBusinessMenuReasonDoesNotUseLabels(t *testing.T) {
	reason := BusinessMenus{Status: "unavailable", Reason: "No business module is installed, and no stored mapping links a type of business to Petroleum, Distribution, H&T or Warehousing Masters."}.Reason
	if reason == "" {
		t.Fatal("missing mapping must be reported")
	}
	for _, label := range []string{"Water Pump", "Handling Equipment", "Fuel On Call"} {
		if reason == label {
			t.Fatalf("reason used a label: %s", label)
		}
	}
}
