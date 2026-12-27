package pump

import "testing"

func TestHaversineKm(t *testing.T) {
	// Hariharganj to Aurangabad (Bihar) is about 30 km in a straight line.
	if d := haversineKm("24.537", "84.272", "24.752", "84.374"); d < 25 || d > 30 {
		t.Fatalf("distance: %.1f", d)
	}
	if d := haversineKm("24.5", "84.1", "24.5", "84.1"); d != 0 {
		t.Fatalf("same point: %.3f", d)
	}
}
