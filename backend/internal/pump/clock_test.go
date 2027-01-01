package pump

import (
	"testing"
	"time"
)

func TestClockAfter(t *testing.T) {
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, istZone)
	at := func(d, clock string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04:05", d+" "+clock, istZone)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, c := range []struct {
		clock, from string
		strict      bool
		want        string
	}{
		{"06:00", "2027-01-01 06:00:00", false, "2027-01-01 06:00:00"}, // the day's first start
		{"06:00", "2027-01-01 06:00:00", true, "2027-01-02 06:00:00"},  // a single shift's end: the next date
		{"06:00", "2027-01-01 22:00:00", true, "2027-01-02 06:00:00"},  // the last shift's end, equal to the day's start clock
		{"14:00", "2027-01-01 06:00:00", true, "2027-01-01 14:00:00"},
		{"00:00", "2027-01-01 22:00:00", true, "2027-01-02 00:00:00"},    // midnight
		{"02:30", "2027-01-01 06:00:00", false, "2027-01-02 02:30:00"},   // a start past midnight
		{"05:59:59", "2027-01-01 06:00:01", true, "2027-01-02 05:59:59"}, // a day saved under the legacy 06:00:01 to 05:59:59
		{"06:00:01", "2027-01-01 06:00:01", false, "2027-01-01 06:00:01"},
	} {
		f := fieldErrors{}
		got := clockAfter(day, c.clock, at(c.from[:10], c.from[11:]), c.strict, f, "x")
		if got == nil || !got.Equal(at(c.want[:10], c.want[11:])) || len(f) != 0 {
			t.Errorf("%s after %s (strict %v): %v %v, want %s", c.clock, c.from, c.strict, got, f, c.want)
		}
	}
	f := fieldErrors{}
	if got := clockAfter(day, "25:00", day, false, f, "x"); got != nil || f["x"] == "" {
		t.Errorf("a bad clock: %v %v", got, f)
	}
}
