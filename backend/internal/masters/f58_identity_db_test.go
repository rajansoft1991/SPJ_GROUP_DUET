package masters_test

import "testing"

// TestF58SharedIdentity is the F58 proof for the group masters already built:
// one unit definition serves two companies, two years and a later branch.
// Company customers, suppliers, items and accounts stay company-owned until
// MASTER-07 is approved.
func TestF58SharedIdentity(t *testing.T) {
	TestUnitSharedAcrossCompaniesYearsAndBranch(t)
}
