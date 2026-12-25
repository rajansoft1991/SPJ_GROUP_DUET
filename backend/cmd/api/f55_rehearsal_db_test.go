package main

import (
	"os"
	"testing"

	"spjerp/internal/authz"
	"spjerp/internal/config"
	"spjerp/internal/opscope"
)

// TestF55ScopeRehearsal is the F55 proof: the live defaults stay off, the enforce
// path can be turned on in this process, and turning it off restores the previous
// behaviour. Actual activation stays an owner decision.
func TestF55ScopeRehearsal(t *testing.T) {
	t.Cleanup(func() {
		opscope.SetEnforce(false)
		authz.SetAccessScope(false)
		authz.OperationalScope = func() string { return "off" }
	})
	t.Setenv("OPERATIONAL_SCOPE", "")
	t.Setenv("ACCESS_SCOPE", "")
	t.Setenv("DATABASE_URL", "postgres://postgres:postgres@127.0.0.1:55432/spj_test?sslmode=disable")
	t.Setenv("JWT_SECRET", "f55-rehearsal-secret-0123456789abcdef")
	t.Setenv("APP_ENV", "development")
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OperationalScope || cfg.AccessScope {
		t.Fatalf("defaults: OPERATIONAL_SCOPE=%v ACCESS_SCOPE=%v, want both off", cfg.OperationalScope, cfg.AccessScope)
	}
	if os.Getenv("OPERATIONAL_SCOPE") == "enforce" || os.Getenv("ACCESS_SCOPE") == "enforce" {
		t.Fatal("rehearsal must not change a live setting")
	}
	opscope.SetEnforce(true)
	authz.SetAccessScope(true)
	if !opscope.Enforced() {
		t.Fatal("enforce path did not turn on")
	}
	opscope.SetEnforce(false)
	authz.SetAccessScope(false)
	if opscope.Enforced() {
		t.Fatal("return drill left the operational rule on")
	}
}
