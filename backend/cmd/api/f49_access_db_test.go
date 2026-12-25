package main

import "testing"

// TestF49G1Access is the B08 F49 proof. It reuses the F24 four-mode mixed-role,
// own-only Retail and delegation-ceiling cases, which already cover G1 by resource,
// company, branch, type, action, ownership and amount.
func TestF49G1Access(t *testing.T) {
	TestF24CR1Types(t)
}
