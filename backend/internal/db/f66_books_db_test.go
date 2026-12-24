package db

import "testing"

// TestF66BooksPeriods is the F66 proof: period locks, year-close serialisation,
// and posting across the year boundary for two companies.
func TestF66BooksPeriods(t *testing.T) {
	TestPeriodLocks(t)
	TestJournalCloseSerialization(t)
	TestF66YearBoundary(t)
}
