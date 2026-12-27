package pos

import (
	"testing"
	"time"

	"spjerp/internal/codes"
)

// TestF43POSNumberLengths is T16: a four-character branch issues the approved 16-character series.
// A retained branch code that is not four characters stays on its current series.
func TestF43POSNumberLengths(t *testing.T) {
	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	got, err := codes.IssueNumber("MH04", "PS", "2627", 1, day, "MH04/C2627/00001")
	if err != nil || got != "MH04PS2627000001" || len(got) != 16 {
		t.Fatalf("four-character POS number %q %v", got, err)
	}
	got, err = codes.IssueNumber("MH04", "PS", "2627", 999999, day, "MH04/C2627/999999")
	if err != nil || got != "MH04PS2627999999" || len(got) != 16 {
		t.Fatalf("last serial %q %v", got, err)
	}
	if _, err := codes.IssueNumber("MH04", "PS", "2627", 1000000, day, "MH04/C2627/1000000"); err == nil {
		t.Fatal("serial 1000000 was issued")
	}
	got, err = codes.IssueNumber("MH042", "PS", "2627", 1, day, "MH042/C2627/00001")
	if err != nil || got != "MH042/C2627/00001" || len(got) != 17 {
		t.Fatalf("five-character POS number %q %v", got, err)
	}
}
