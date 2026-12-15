package opscope

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/authz"
)

// perms builds a permission set from legacy grants (what CanAt sees) and the part of them whose
// place is stated (what CanScoped sees). A right in legacy but not in scoped came only from a
// category, sub-category or type grant.
func perms(wide, scopedWide map[string]authz.Action, branch, scopedBranch map[uuid.UUID]map[string]authz.Action) *authz.PermissionSet {
	nz := func(m map[string]authz.Action) map[string]authz.Action {
		if m == nil {
			return map[string]authz.Action{}
		}
		return m
	}
	nb := func(m map[uuid.UUID]map[string]authz.Action) map[uuid.UUID]map[string]authz.Action {
		if m == nil {
			return map[uuid.UUID]map[string]authz.Action{}
		}
		return m
	}
	return &authz.PermissionSet{Grants: nz(wide), ScopedGrants: nz(scopedWide), BranchGrants: nb(branch), ScopedBranchGrants: nb(scopedBranch)}
}

// Round 2, item 3: an import needs scoped IMPORT and scoped CREATE at the branch each draft goes to.
func TestImportNeedsBothScopedRights(t *testing.T) {
	ic := authz.Import | authz.Create
	// IMPORT stated at Palamu; CREATE only from a type grant (company-wide, ambiguous).
	importExplicit := perms(map[string]authz.Action{res: authz.Create}, nil,
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Import}},
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Import}})
	// CREATE stated at Palamu; IMPORT only from a type grant.
	createExplicit := perms(map[string]authz.Action{res: authz.Import}, nil,
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Create}},
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Create}})
	// Both stated, but at different branches.
	split := perms(nil, nil,
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Import}, palamuC: {res: authz.Create}},
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Import}, palamuC: {res: authz.Create}})
	// Both stated at Palamu: allowed there.
	same := perms(nil, nil,
		map[uuid.UUID]map[string]authz.Action{palamu: {res: ic}},
		map[uuid.UUID]map[string]authz.Action{palamu: {res: ic}})
	cases := []struct {
		name         string
		ps           *authz.PermissionSet
		branch       uuid.UUID
		importOK     bool // the resolver's scoped IMPORT check
		createOK     bool // the new scoped CREATE check
		offerEnforce bool // list button with no working branch
	}{
		{"explicit IMPORT, ambiguous CREATE", importExplicit, palamu, true, false, false},
		{"ambiguous IMPORT, explicit CREATE", createExplicit, palamu, false, true, false},
		{"IMPORT at Palamu, CREATE at Palamu Cement: Palamu", split, palamu, true, false, false},
		{"IMPORT at Palamu, CREATE at Palamu Cement: Cement", split, palamuC, false, true, false},
		{"both at Palamu", same, palamu, true, true, true},
		{"both at Palamu, draft to Palamu Cement", same, palamuC, false, false, true},
	}
	SetEnforce(true)
	defer SetEnforce(false)
	for _, c := range cases {
		if got := c.ps.CanScoped(res, authz.Import, c.branch); got != c.importOK {
			t.Errorf("%s: scoped IMPORT got %v want %v", c.name, got, c.importOK)
		}
		err := Scoped(c.ps, res, authz.Create, c.branch, "Branch")
		if (err == nil) != c.createOK {
			t.Errorf("%s: Scoped(CREATE) got %v want ok=%v", c.name, err, c.createOK)
		}
		if err != nil && code(err) != "access_review" {
			t.Errorf("%s: want access_review, got %q", c.name, code(err))
		}
		s := &authz.Scope{Perms: c.ps}
		if got := Offered(s, res, authz.Import, authz.Create); got != c.offerEnforce {
			t.Errorf("%s: import button got %v want %v", c.name, got, c.offerEnforce)
		}
	}
	// Working branch chosen: the button follows that branch only.
	pc := palamuC
	if Offered(&authz.Scope{Perms: same, Branch: &pc}, res, authz.Import, authz.Create) {
		t.Error("both rights at Palamu, working branch Palamu Cement: no import button")
	}
	pl := palamu
	if !Offered(&authz.Scope{Perms: same, Branch: &pl}, res, authz.Import, authz.Create) {
		t.Error("both rights at Palamu, working branch Palamu: import button")
	}
}

// Off, the import CREATE check and the list button behave as before (ordinary rights).
func TestImportOffUnchanged(t *testing.T) {
	SetEnforce(false)
	ambiguous := perms(map[string]authz.Action{res: authz.Import | authz.Create}, nil, nil, nil)
	if err := Scoped(ambiguous, res, authz.Create, palamu, "Palamu"); err != nil {
		t.Errorf("off: Scoped should allow, got %v", err)
	}
	split := perms(nil, nil, map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Import}, palamuC: {res: authz.Create}}, nil)
	if !Offered(&authz.Scope{Perms: split}, res, authz.Import, authz.Create) {
		t.Error("off: list button keeps its old rule (each right anywhere)")
	}
}

// Round 2, item 4: detail buttons follow the server's decision at the entry's own branch and type.
func TestEntryDecisions(t *testing.T) {
	ctx := context.Background()
	all := authz.View | authz.Create | authz.Edit | authz.Approve
	explicit := perms(nil, nil,
		map[uuid.UUID]map[string]authz.Action{palamu: {res: all}, closed: {res: all}, unmapped: {res: all}},
		map[uuid.UUID]map[string]authz.Action{palamu: {res: all}, closed: {res: all}, unmapped: {res: all}})
	typeOnly := perms(map[string]authz.Action{res: all}, nil, nil, nil)
	// Edit and approve stated at Palamu Cement only, but the entry is at Palamu: rights elsewhere
	// do not count.
	elsewhereOnly := perms(nil, nil,
		map[uuid.UUID]map[string]authz.Action{palamuC: {res: all}},
		map[uuid.UUID]map[string]authz.Action{palamuC: {res: all}})
	// Ordinary edit at Palamu plus a type-only approve (mixed).
	mixed := perms(map[string]authz.Action{res: authz.Approve}, nil,
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Edit}},
		map[uuid.UUID]map[string]authz.Action{palamu: {res: authz.Edit}})
	cases := []struct {
		name                  string
		ps                    *authz.PermissionSet
		branch, typ           uuid.UUID
		linked                bool
		edit, approve, create bool
	}{
		{"explicit, mapped", explicit, palamu, fert, false, true, true, true},
		{"type-only grant", typeOnly, palamu, fert, false, false, false, false},
		{"rights only at another branch", elsewhereOnly, palamu, fert, false, false, false, false},
		{"mixed: explicit edit, type-only approve", mixed, palamu, fert, false, true, false, false},
		{"closed branch, unlinked draft can still be corrected", explicit, closed, fert, false, true, false, false},
		{"closed branch, linked draft cannot", explicit, closed, fert, true, false, false, false},
		{"type no longer mapped, unlinked can be corrected", explicit, palamu, cement, false, true, false, false},
		{"type no longer mapped, linked cannot", explicit, palamu, cement, true, false, false, false},
		{"branch mapping removed (none left)", explicit, unmapped, fert, false, true, false, false},
	}
	SetEnforce(true)
	for _, c := range cases {
		e := ForEntry(ctx, db(), c.ps, c.branch, c.typ)
		got := [3]bool{e.Edit(res, c.linked), e.Eligible(res, authz.Approve), e.Eligible(res, authz.Create)}
		want := [3]bool{c.edit, c.approve, c.create}
		if got != want || e.Err != nil {
			t.Errorf("enforced %s: got edit/approve/create %v want %v (err %v)", c.name, got, want, e.Err)
		}
	}
	// Off: every answer is the ordinary right at the entry's branch, as before.
	SetEnforce(false)
	for _, c := range cases {
		e := ForEntry(ctx, db(), c.ps, c.branch, c.typ)
		got := [3]bool{e.Edit(res, c.linked), e.Eligible(res, authz.Approve), e.Eligible(res, authz.Create)}
		want := [3]bool{c.ps.CanAt(res, authz.Edit, c.branch), c.ps.CanAt(res, authz.Approve, c.branch), c.ps.CanAt(res, authz.Create, c.branch)}
		if got != want {
			t.Errorf("off %s: got %v want %v", c.name, got, want)
		}
	}
}
