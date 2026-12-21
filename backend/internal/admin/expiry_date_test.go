package admin

import (
	"testing"
	"time"
)

func TestExpiryDateKeepsTheNamedIndianDay(t *testing.T) {
	legacy := time.Date(2026, 12, 21, 23, 59, 59, 0, india)
	if got := expiryDate(legacy); got != "2026-12-21" {
		t.Fatalf("legacy expiry showed %s", got)
	}
	nextMidnight := time.Date(2026, 12, 22, 0, 0, 0, 0, india)
	if got := expiryDate(nextMidnight); got != "2026-12-21" {
		t.Fatalf("next midnight showed %s", got)
	}
	halfPast := time.Date(2026, 12, 21, 23, 59, 59, 500000000, india)
	if !nextMidnight.After(halfPast) {
		t.Fatal("next midnight does not cover 23:59:59.500")
	}
	if legacy.After(halfPast) {
		t.Fatal("legacy 23:59:59 still covers 23:59:59.500")
	}
	if expiryDate(legacy) != expiryDate(nextMidnight) {
		t.Fatal("a legacy expiry and the next midnight did not name the same day")
	}
}
