package finance

import (
	"testing"
	"time"
)

func TestGSTReturnMonth(t *testing.T) {
	day := func(s string) time.Time {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	cases := []struct {
		today, want string
	}{
		{"2026-03-31", "2026-02"},
		{"2026-05-31", "2026-04"},
		{"2028-03-30", "2028-02"},
		{"2028-03-31", "2028-02"},
		{"2028-02-29", "2028-01"},
		{"2026-01-31", "2025-12"},
		{"2026-01-01", "2025-12"},
		{"2026-04-30", "2026-03"},
		{"2026-04-01", "2026-03"},
		{"2026-12-31", "2026-11"},
		{"2026-03-01", "2026-02"},
	}
	for _, c := range cases {
		month, start, err := gstReturnMonth(day(c.today), "")
		if err != nil || month != c.want || start.Format("2006-01") != c.want {
			t.Errorf("%s omitted month %s %v, want %s", c.today, month, err, c.want)
		}
	}

	month, _, err := gstReturnMonth(day("2026-03-31"), "2026-01")
	if err != nil || month != "2026-01" {
		t.Fatalf("explicit month %s %v", month, err)
	}
	if _, _, err := gstReturnMonth(day("2026-03-31"), "2026-04"); err == nil {
		t.Fatal("future month accepted")
	}
	if _, _, err := gstReturnMonth(day("2026-03-31"), "March"); err == nil {
		t.Fatal("invalid month accepted")
	}
	month, _, err = gstReturnMonth(day("2026-03-31"), "2026-03")
	if err != nil || month != "2026-03" {
		t.Fatalf("current month %s %v", month, err)
	}

	ist := time.FixedZone("IST", 5*3600+1800)
	beforeMidnight := time.Date(2026, 3, 31, 23, 30, 0, 0, ist)
	afterMidnight := time.Date(2026, 4, 1, 0, 30, 0, 0, ist)
	y, m, d := beforeMidnight.Date()
	month, _, err = gstReturnMonth(time.Date(y, m, d, 0, 0, 0, 0, time.UTC), "")
	if err != nil || month != "2026-02" {
		t.Fatalf("31 Mar 23:30 IST default %s %v", month, err)
	}
	y, m, d = afterMidnight.Date()
	month, _, err = gstReturnMonth(time.Date(y, m, d, 0, 0, 0, 0, time.UTC), "")
	if err != nil || month != "2026-03" {
		t.Fatalf("1 Apr 00:30 IST default %s %v", month, err)
	}
}
