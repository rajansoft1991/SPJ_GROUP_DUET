package opscope

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// limitCode is "approval_limit" when err is the limit refusal, "" when nil.
func limitCode(err error) string {
	var p *httpx.Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return code(err)
}

// Correction 3: under enforcement the limit comes only from grants whose place is stated.
func TestCheckLimitScoped(t *testing.T) {
	const r = "sales.invoice"
	// Branch grant at Palamu limited to ₹10,000; a type-only grant approves without limit
	// (legacy Limits has NoLimit company-wide, so the legacy limit is lifted).
	finitePlusType := &authz.PermissionSet{
		Limits:       map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, uuid.Nil: authz.NoLimit}},
		ScopedLimits: map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000}},
	}
	// The same plus a type-only grant with a higher finite limit (₹50,000).
	finitePlusHigher := &authz.PermissionSet{
		Limits:       map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, uuid.Nil: 5_000_000}},
		ScopedLimits: map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000}},
	}
	// A legitimate wider explicit grant: company-wide, ₹50,000.
	wider := &authz.PermissionSet{
		Limits:       map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, uuid.Nil: 5_000_000}},
		ScopedLimits: map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, uuid.Nil: 5_000_000}},
	}
	// An unlimited grant at another branch does not lift Palamu's limit.
	otherBranch := &authz.PermissionSet{
		Limits:       map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, palamuC: authz.NoLimit}},
		ScopedLimits: map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, palamuC: authz.NoLimit}},
	}
	// An allow exception to approve is unlimited, in both maps (it is stated in the company).
	exception := &authz.PermissionSet{
		Limits:       map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, uuid.Nil: authz.NoLimit}},
		ScopedLimits: map[string]map[uuid.UUID]int64{r: {palamu: 1_000_000, uuid.Nil: authz.NoLimit}},
	}
	cases := []struct {
		name    string
		ps      *authz.PermissionSet
		enforce bool
		amount  string
		want    string
	}{
		{"enforced: unlimited type-only grant does not lift the branch limit", finitePlusType, true, "15000.00", "approval_limit"},
		{"enforced: higher type-only limit does not lift the branch limit", finitePlusHigher, true, "15000.00", "approval_limit"},
		{"enforced: within the branch limit", finitePlusType, true, "9999.99", ""},
		{"enforced: legitimate wider explicit grant", wider, true, "15000.00", ""},
		{"enforced: wider explicit grant still has its own limit", wider, true, "60000.00", "approval_limit"},
		{"enforced: unlimited at another branch does not count here", otherBranch, true, "15000.00", "approval_limit"},
		{"enforced: allow exception is unlimited", exception, true, "15000.00", ""},
		{"off: legacy behaviour, type-only unlimited lifts it", finitePlusType, false, "15000.00", ""},
		{"off: legacy higher limit counts", finitePlusHigher, false, "15000.00", ""},
	}
	for _, c := range cases {
		SetEnforce(c.enforce)
		got := limitCode(CheckLimit(c.ps, r, palamu, uuid.Nil, c.amount))
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	SetEnforce(false)
}

// Correction 4: a destination right does not stand in for the right where the entry is saved.
func TestCheckSource(t *testing.T) {
	const r = "sales.invoice"
	destOnly := &authz.PermissionSet{ // explicit edit at Palamu Cement; at Palamu only via a type grant
		Grants:             map[string]authz.Action{r: authz.Edit},
		ScopedGrants:       map[string]authz.Action{},
		ScopedBranchGrants: map[uuid.UUID]map[string]authz.Action{palamuC: {r: authz.Edit}},
	}
	SetEnforce(true)
	if got := code(CheckSource(destOnly, r, palamu, "Palamu")); got != "access_review" {
		t.Errorf("saved at Palamu, right only at destination: got %q", got)
	}
	if got := code(CheckSource(destOnly, r, palamuC, "Palamu Cement")); got != "" {
		t.Errorf("saved where the right is stated: got %q", got)
	}
	SetEnforce(false)
	if got := code(CheckSource(destOnly, r, palamu, "Palamu")); got != "" {
		t.Errorf("off: got %q", got)
	}
}

func TestLinkedBranch(t *testing.T) {
	cases := []struct {
		linked           bool
		saved, requested uuid.UUID
		want             string
	}{
		{true, palamu, palamuC, "validation"},
		{true, palamu, palamu, ""},
		{true, palamu, uuid.Nil, ""},
		{false, palamu, palamuC, ""},
	}
	for _, enforce := range []bool{false, true} { // the lock holds in both modes
		SetEnforce(enforce)
		for i, c := range cases {
			if got := code(LinkedBranch(c.linked, c.saved, c.requested)); got != c.want {
				t.Errorf("enforce=%v case %d: got %q, want %q", enforce, i, got, c.want)
			}
		}
	}
	SetEnforce(false)
}
