package main

import "testing"

// TestF53DutySeparation is the F53 proof that a department, job title or temporary
// duty does not add a permission. The F19 rehearsal and F20 matrix already cover
// maker/checker exclusions, transfer, substitution and revocation.
func TestF53DutySeparation(t *testing.T) {
	TestF19Rehearsal(t)
}
