package db

import "testing"

// TestF66BooksPeriods is the F66 proof already held by the period-lock and
// year-close serialisation tests: a locked year stays unchanged, and two
// companies keep separate books.
func TestF66BooksPeriods(t *testing.T) {
	TestPeriodLocks(t)
	TestJournalCloseSerialization(t)
}
