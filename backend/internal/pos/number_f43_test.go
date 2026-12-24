package pos

import (
	"fmt"
	"testing"
)

// TestF43POSNumberLengths records the current counter-sale number length. Live numbers are not
// rewritten. A branch code longer than four characters makes a number longer than 16 characters.
func TestF43POSNumberLengths(t *testing.T) {
	format := func(code string, serial int) string {
		return fmt.Sprintf("%s/%s%s/%0*d", code, "C", "2627", 5, serial)
	}
	cases := []struct {
		code string
		want int
	}{
		{"MH04", 16},
		{"MH042", 17},
		{"MH0421", 18},
	}
	for _, c := range cases {
		got := format(c.code, 1)
		if len(got) != c.want {
			t.Fatalf("%s: %q length %d, want %d", c.code, got, len(got), c.want)
		}
	}
	if got := format("MH04", 99999); len(got) != 16 {
		t.Fatalf("last five-digit serial: %q", got)
	}
	if got := format("MH04", 100000); len(got) <= 16 {
		t.Fatalf("serial overflow stayed within 16 characters: %q", got)
	}
}
