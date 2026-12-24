package masters_test

import "testing"

// TestF59DuplicateAndLockedCode is the F59 proof for the group masters already
// built: a simultaneous duplicate is refused, similar names are not merged, and
// a protected code stays locked after creation.
func TestF59DuplicateAndLockedCode(t *testing.T) {
	TestProductGroupDuplicatesAndLockedCode(t)
	TestUnitSharedInGroupOnly(t)
}
