package masters

import "testing"

// GSTINs from public GST documentation and examples, with the check character they carry.
func TestGSTINCheck(t *testing.T) {
	for _, g := range []string{"27AAPFU0939F1ZV", "29AAGCB7383J1Z4"} {
		if c := GSTINCheck(g[:14]); c != g[14] {
			t.Errorf("%s: check %c", g, c)
		}
	}
	for g, want := range map[string]bool{
		"27AAPFU0939F1ZV": true,
		"27AAPFU0939F1ZW": false, // wrong check character
		"40AAPFU0939F1ZV": false, // no such state
		"27AAPXU0939F1ZV": false, // 4th PAN letter is not a holder type
		"27aapfu0939f1zv": false,
		"27AAPFU0939F1Z":  false,
	} {
		if got := gstinProblem(g) == ""; got != want {
			t.Errorf("%s: valid %v, want %v (%s)", g, got, want, gstinProblem(g))
		}
	}
}
