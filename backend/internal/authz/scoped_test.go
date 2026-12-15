package authz

import (
	"testing"

	"github.com/google/uuid"
)

func TestCanScoped(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	p := &PermissionSet{
		// The unscoped maps hold more (from a type grant); CanScoped must ignore them.
		Grants:             map[string]Action{"sales.invoice": View | Create | Approve},
		ScopedGrants:       map[string]Action{"sales.invoice": View},
		ScopedBranchGrants: map[uuid.UUID]map[string]Action{a: {"sales.invoice": View | Create}},
	}
	if !p.CanScoped("sales.invoice", View, b) {
		t.Error("company-wide scoped view should apply at any branch")
	}
	if !p.CanScoped("sales.invoice", Create, a) {
		t.Error("branch grant should apply at its branch")
	}
	if p.CanScoped("sales.invoice", Create, b) {
		t.Error("branch grant should not apply at another branch")
	}
	if p.CanScoped("sales.invoice", Approve, a) {
		t.Error("an approve right from an unscoped grant must not count")
	}
}
