package main

import "testing"

// TestF52ModuleMenus is the F52 proof: one module decision path, both menus over
// the same actions, and a department or designation change that grants nothing.
func TestF52ModuleMenus(t *testing.T) {
	TestF21ModuleDecisionPath(t)
}
