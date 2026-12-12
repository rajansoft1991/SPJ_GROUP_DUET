// Package authz decides which companies and branches a user can open, and what they may do there.
package authz

import (
	"strings"

	"github.com/google/uuid"
)

// Action is a bitmask; one role permission grants one bit on one resource.
type Action uint32

const (
	View Action = 1 << iota
	Read
	Create
	Edit
	Delete
	Download
	Print
	Approve
	Import
)

var actionNames = []struct {
	a    Action
	name string
}{
	{View, "VIEW"}, {Read, "READ"}, {Create, "CREATE"}, {Edit, "EDIT"}, {Delete, "DELETE"},
	{Download, "DOWNLOAD"}, {Print, "PRINT"}, {Approve, "APPROVE"}, {Import, "IMPORT"},
}

func (a Action) Names() []string {
	out := []string{}
	for _, n := range actionNames {
		if a&n.a != 0 {
			out = append(out, n.name)
		}
	}
	return out
}

func ParseAction(s string) (Action, bool) {
	for _, n := range actionNames {
		if strings.EqualFold(n.name, s) {
			return n.a, true
		}
	}
	return 0, false
}

// ---- Organisation view of one company, as the user sees it ----

type Branch struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Kind string    `json:"kind"`
}

// TypePath is one of the company's types of business with its place in the tree.
type TypePath struct {
	CategoryID    uuid.UUID `json:"categoryId"`
	Category      string    `json:"category"`
	SubCategoryID uuid.UUID `json:"subCategoryId"`
	SubCategory   string    `json:"subCategory"`
	TypeID        uuid.UUID `json:"typeId"`
	Type          string    `json:"type"`
	Primary       bool      `json:"primary"`
}

// Grant explains where a role that applies to this company was granted.
type Grant struct {
	Role  string `json:"role"`
	Level string `json:"level"` // platform | group | category | subCategory | type | company | branch
	At    string `json:"at"`
}

type Company struct {
	ID          uuid.UUID  `json:"id"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	LegalName   string     `json:"legalName"`
	Currency    string     `json:"currency"`
	GroupID     uuid.UUID  `json:"groupId"`
	Group       string     `json:"group"`
	Types       []TypePath `json:"types"`
	Branches    []Branch   `json:"branches"`    // the branches this user may work in
	AllBranches bool       `json:"allBranches"` // true when a company-wide grant applies
	Grants      []Grant    `json:"grants"`
}

func (c *Company) hasBranch(id uuid.UUID) bool {
	for _, b := range c.Branches {
		if b.ID == id {
			return true
		}
	}
	return false
}

// ---- Permission set of one user in one company ----

type PermissionSet struct {
	UserID       uuid.UUID
	Company      Company
	Version      string
	SuperAdmin   bool
	GroupAdmin   bool // holds admin.company at the group itself: may open the group setup
	Modules      []string
	Grants       map[string]Action               // company-wide
	BranchGrants map[uuid.UUID]map[string]Action // limited to one branch
}

// Can reports whether the action is allowed company-wide.
func (p *PermissionSet) Can(resource string, a Action) bool {
	return p.Grants[resource]&a == a
}

// CanAt reports whether the action is allowed at a branch (company-wide grants count too).
func (p *PermissionSet) CanAt(resource string, a Action, branch uuid.UUID) bool {
	return p.Can(resource, a) || p.BranchGrants[branch][resource]&a == a
}

// Branches returns where the action is allowed: all=true for the whole company,
// otherwise the list of branches (empty = nowhere). Used to set app.branch_ids for RLS.
func (p *PermissionSet) Branches(resource string, a Action) (all bool, ids []uuid.UUID) {
	if p.Can(resource, a) {
		return true, nil
	}
	for b, g := range p.BranchGrants {
		if g[resource]&a == a {
			ids = append(ids, b)
		}
	}
	return false, ids
}

// View is the JSON returned to the web app.
func (p *PermissionSet) View() map[string]any {
	perms := map[string][]string{}
	for r, a := range p.Grants {
		perms[r] = a.Names()
	}
	branchPerms := map[string]map[string][]string{}
	for b, g := range p.BranchGrants {
		m := map[string][]string{}
		for r, a := range g {
			m[r] = a.Names()
		}
		branchPerms[b.String()] = m
	}
	return map[string]any{
		"company":           p.Company,
		"version":           p.Version,
		"superAdmin":        p.SuperAdmin,
		"groupAdmin":        p.GroupAdmin,
		"modules":           p.Modules,
		"permissions":       perms,
		"branchPermissions": branchPerms,
	}
}
