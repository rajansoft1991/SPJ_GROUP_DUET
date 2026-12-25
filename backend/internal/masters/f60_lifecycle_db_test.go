package masters_test

import "testing"

// TestF60DeactivateRestore is the F60 proof for the group masters already built:
// deactivate and restore keep history, a stale version is refused, and a used
// unit stays on the item that already saved it.
func TestF60DeactivateRestore(t *testing.T) {
	TestProductGroupLifecycle(t)
	TestItemFormUsesUnits(t)
	TestUnitStaleStatusAfterRename(t)
}
