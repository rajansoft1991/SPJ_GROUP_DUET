package main

import "testing"

// TestF54SignInRevocation is the F54 proof: MFA, recovery, session rotation,
// revocation across instances, audit and current authority at dispatch.
func TestF54SignInRevocation(t *testing.T) {
	TestF25SignInAndRecovery(t)
	TestF26Revocation(t)
	TestF27AuditAndIncidents(t)
}
